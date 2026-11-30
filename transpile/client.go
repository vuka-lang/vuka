package transpile

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
)

// Client components (docs/rfc/client-components.md). @ui.Client on a
// .vuka.html file's struct declares its markup client-rendered: each spot —
// a hole, an attribute's value — reading the struct's props (its exported
// fields), its states or registered helpers lowers twice, as the Go render
// writes it and as an expression of the component's program, data the
// browser evaluates again when a state or prop it reads changes:
//
//	@ui.Client
//	type Totals struct {
//		Total int
//		open  ui.State[bool]
//	}
//	<p hidden={!open}>{Total * 2}</p>
//
//	<p data-vk-c={uigen.ClientMount(vukaClientTotals, t.Total, t.open)}
//	   hidden={uigen.ClientSpot(1, !t.open.Get())}>{uigen.ClientSpot(0, t.Total*2)}</p>
//	var vukaClientTotals = uigen.ClientProgram(`{"v":1,"p":["Total"],"st":["open"],"s":[["x",["*",["p","Total"],2]],["x",["!",["st","open"]]]]}`)
//
// The program (ui's ClientVersion) is a list of slots, each tagged with its
// kind: "x", an expression, is this step's; frames (branches, keyed
// ranges) take kinds of their own. An expression is derive.go's —
// literals, {"v": value}, operators ["op", operands…] — with a prop
// ["p", key], a state ["st", name, field…], a field [".", x, key, zero], an
// index ["idx", x, i, zero], a helper ["call", name, args…], and Go's
// numbers: "idiv", "%", "int", "itoa", "ftoa", "fixed". A read of anything
// else is E0372, naming the ladder; markup the program can't follow yet
// (an if or for over props, a prop in part of a value, a component given a
// prop) is E0373.

// clientComp is a @ui.Client component's lowering: its program's slots,
// in the order they were bound, and its inputs.
type clientComp struct {
	typ        string
	attr       *Attr
	root       *jsxElem
	slots      []string // each slot, JSON
	props      []clientInput
	states     []clientInput
	helpers    []string
	derived    map[string]string // the derived twins of the helpers it calls, by name: [params, body] (clienthelper.go)
	failed     bool
	normalized bool         // the markup's checked as the HTML parser reads it (clientnorm.go)
	ready      bool         // every spot is bound: the mount and the program are written
	reported   map[int]bool // spots whose refusal is reported, by offset

	// frames (clientframe.go)
	frames   []*clientFrame
	byBlock  map[*jsxBlock]*clientFrame
	itemKeys map[*jsxAttr]bool       // the key of each for's item
	listKeys map[string][]string     // the keyed list props: their items' key field paths (lk); nil for a prop keyed two ways
	holes    []string                // each hole's expression, by its ClientHole id
	tpls     []clientTpl             // the frames' templates, as the last write captured them
	ks       []string                // the Go of each value the mount renders on the server
	written  string                  // tplKey of what the trailer was made with
	events   map[*jsxAttr]*clientEnv // the markup's event attributes, each with the frames around it (clienteffects.go)

	// client components inside frames (clientin.go)
	fed        map[int]map[string]bool // each such slot's fields the browser computes, by Go name
	inFrame    map[int]*jsxElem        // and its tag
	locals     map[string]bool         // the frames' locals, by Go name
	scopeVar   string                  // the write's Scope variable
	protos     []string                // the write's ClientProto values, for the mount
	noRoot     string                  // why the browser can't make an instance of c, "" when it can
	noRootBind string                  // the reason its binding found
	rootTpl    int                     // the template of c's own markup, -1 for none
	rootH      []string                // and its values to the browser
}

// clientInput is a prop (by its JSON key) or a state (by name) the program
// reads, and the Go its mount reads it with.
type clientInput struct{ key, expr string }

// clientAttr is f's @ui.Client on its struct, or nil.
func (e *engine) clientAttr(f *fileState) *Attr {
	for _, a := range f.attrs {
		q, name, ok := strings.Cut(a.Name, ".")
		if !ok || name != "Client" || a.Field || a.Param {
			continue
		}
		if pkg := e.importedAs(f, q); pkg != nil && declaresState(pkg) {
			return a
		}
	}
	return e.assumedClient(f)
}

// clientOf is the client component tree t is the markup of, or nil.
func (e *engine) clientOf(f *fileState, t *jsxTree) *clientComp {
	if t.client != nil || f.client == nil && f.clientChecked {
		return t.client
	}
	if !f.clientChecked {
		f.clientChecked = true
		a := e.clientAttr(f)
		if a == nil {
			return nil
		}
		switch {
		case f.html == nil || f.html.recvType == "" || a.Decl != f.html.recvType:
			e.errs.add("E0373", a.Pos, "@%s is a .vuka.html component's: put it on the struct above the markup", a.Name).
				help("a client component is a .vuka.html file's struct and markup")
			return nil
		case f.html.shape != nil && f.html.shape.Live:
			e.errs.add("E0373", a.Pos, "%s is live: a client component renders in the browser, a live one on the server", a.Decl).
				help("drop @%s, or move the server state and events to a live parent that renders it", a.Name)
			return nil
		}
		f.client = &clientComp{typ: a.Decl, attr: a, reported: map[int]bool{}, byBlock: map[*jsxBlock]*clientFrame{}, itemKeys: map[*jsxAttr]bool{}, rootTpl: -1}
	}
	if f.client == nil || t.root == nil || !f.inMarkupOff(t.root.start, t.root.end) {
		return nil
	}
	t.client = f.client
	return t.client
}

// inMarkupOff reports whether the span from start to end meets f's markup.
func (f *fileState) inMarkupOff(start, end int) bool {
	return f.html != nil && start < f.html.end && end > f.html.start
}

// clientRoot is the one element markup ns renders, or nil.
func clientRoot(ns []jsxNode) *jsxElem {
	var root *jsxElem
	for _, n := range flatten(ns) {
		switch n := n.(type) {
		case *jsxText:
			if strings.TrimSpace(n.val) == "" {
				continue
			}
		case *jsxElem:
			if n.asset {
				continue
			}
			if root == nil && n.comp == nil && !n.isSlot() && !n.fallback {
				root = n
				continue
			}
		}
		return nil
	}
	return root
}

// bindClient binds a client component's spots to its program. It reports
// false while a type a spot needs is unknown.
func (e *engine) bindClient(f *fileState, t *jsxTree, c *clientComp) bool {
	if c.root == nil {
		if c.root = clientRoot(t.root.kids); c.root == nil {
			c.failed = true
			e.errs.add("E0373", f.at(t.root.start), "a client component renders one element: %s's markup is its root's", c.typ).
				help("wrap the markup in one element, <div>…</div>")
		}
	}
	if c.failed {
		return true
	}
	ok := true
	spot := func(sp span) *stateBind {
		x := e.exprAt(f, sp)
		if x == nil {
			return nil
		}
		if e.clientUnknown(x) {
			if e.progress || e.pendingLowering(f) {
				ok = false
			}
			return nil
		}
		b, err := e.clientSpot(f, c, x)
		if err != nil {
			if !c.reported[err.off] {
				c.reported[err.off] = true
				e.errs.add(err.codeOr("E0372"), f.at(err.off), "%s", err.msg).help("%s", err.ladder())
			}
			return nil
		}
		return b
	}
	var walk func(ns []jsxNode, text string)
	walk = func(ns []jsxNode, text string) {
		for _, n := range ns {
			switch n := n.(type) {
			case *jsxHole:
				if text != "" {
					// text of a <title> or a <textarea>: the server's
					if x := e.exprAt(f, n.expr); x != nil && e.clientReads(f, c, x) && !c.reported[n.expr.start] {
						c.reported[n.expr.start] = true
						e.errs.add("E0373", f.at(n.expr.start), "<%s> reads %s in its text: a client component's spot is an element's child or an attribute's value", text, f.src[n.expr.start:n.expr.end]).
							help("set it as an attribute (a textarea's value={…}), or render it from a component without @ui.Client")
					}
					continue
				}
				if n.bind == nil && n.inner == nil && !n.json {
					n.bind = spot(n.expr)
				}
			case *jsxBlock:
				if _, done := c.byBlock[n]; done {
					continue
				}
				if !n.stmt && e.clientHeadReads(f, c, n, nil) {
					if text != "" {
						if !c.reported[n.heads[0].start] {
							c.reported[n.heads[0].start] = true
							e.errs.add("E0373", f.at(n.heads[0].start), "<%s>'s text is the server's: a client component's frame is an element's children", text)
						}
						continue
					}
					e.bindFrame(f, c, n, nil, func(ns []jsxNode, env *clientEnv) { e.bindFrameMarkup(f, c, ns, env, "") })
					continue
				}
				for _, b := range n.bodies {
					walk(b, text)
				}
				for _, cs := range n.cases {
					walk(cs, text)
				}
			case *jsxElem:
				if n.comp != nil {
					if !e.clientCompArgs(f, c, n) && (e.progress || e.pendingLowering(f)) {
						ok = false
					}
				} else if !n.frag {
					for _, a := range n.attrs {
						e.serverReadsInputs(f, c, a)
						e.clientElemAttr(f, c, a, func() {
							if a.bind == nil {
								a.bind = spot(a.expr)
							}
						})
					}
				}
				inner := text
				if n.tag == "title" || n.tag == "textarea" {
					inner = n.tag
				}
				walk(n.kids, inner)
			}
		}
	}
	walk([]jsxNode{t.root}, "")
	if !c.normalized {
		c.normalized = true
		e.checkNormalized(f, c, c.root)
	}
	if ok && !c.ready {
		c.ready = true
		f.makeTrailer(e.bare) // the program
		e.progress = true
	}
	return ok
}

// serverReadsInputs notes, for an event attribute a of c's markup reading
// its props or helpers on the server, that the browser can't make an
// instance of c: the handler would be the prototype's, not the instance's.
// A statement list's and a push's reads are the event's (uigen.Fire).
func (e *engine) serverReadsInputs(f *fileState, c *clientComp, a *jsxAttr) {
	if !a.event || a.stmts || a.kind != 'e' || c.noRootBind != "" {
		return
	}
	if x := e.exprAt(f, a.expr); x != nil {
		if call, ok := ast.Unparen(x).(*ast.CallExpr); ok {
			if _, fn := e.serverFunc(call.Fun); fn != nil {
				return // its arguments are read when the event fires (clienteffects.go)
			}
			if v, _ := e.actionField(f, call); v != nil {
				return
			}
		}
		if what := e.clientInputName(f, c, x); what != "" {
			c.noRootBind = "its " + htmlName(a.name) + " reads " + what + " on the server"
		}
	}
}

// clientUnknown reports whether a name x reads has no type yet; a
// builtin's and a package's have none to have.
func (e *engine) clientUnknown(x ast.Node) bool {
	unknown := false
	ast.Inspect(x, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name != "_" {
			switch o := e.info.Uses[id].(type) {
			case nil:
				unknown = e.info.Defs[id] == nil
			case *types.Builtin, *types.PkgName:
			default:
				unknown = isInvalid(o.Type())
			}
		}
		return !unknown
	})
	return unknown
}

const clientLadder = "register a helper (ui.RegisterHelper), move it behind a prop or a Push, or drop @ui.Client"

// clientElemAttr binds an element's attribute as a spot when its value
// may be one, and refuses a read of the program's inputs where it can't.
func (e *engine) clientElemAttr(f *fileState, c *clientComp, a *jsxAttr, bind func()) {
	if a.event || a.stmts {
		c.event(a, nil)
	}
	switch {
	case a.event || a.stmts || a.name == "key" || a.ref || a.model || a.name == "bind:value":
		return
	case a.kind == 'e' && !strings.HasPrefix(a.name, "style:"):
		bind()
		return
	}
	var reads []span
	switch {
	case a.kind == 'e':
		reads = append(reads, a.expr)
	case a.kind == 'p':
		for _, pt := range a.parts {
			if pt.expr.end != 0 {
				reads = append(reads, pt.expr)
			}
		}
	}
	for _, sp := range reads {
		if x := e.exprAt(f, sp); x != nil && e.clientReads(f, c, x) && !c.reported[sp.start] {
			c.reported[sp.start] = true
			if a.kind == 'p' {
				e.errs.add("E0373", f.at(sp.start), "%s reads %s in part of its value: a client component's attribute reads its inputs as its whole value", htmlName(a.name), f.src[sp.start:sp.end]).
					help("write the value as one expression: %s={\"…\" + %s}", htmlName(a.name), f.src[sp.start:sp.end])
			} else {
				e.errs.add("E0373", f.at(sp.start), "%s reads %s: a client component's style properties are the server's", a.name, f.src[sp.start:sp.end]).
					help("set the style attribute from one expression, or a class")
			}
		}
	}
}

// clientCompArgs lowers a component tag inside a client component. A
// client component's tag given the outer's props, states or helpers is
// nested (client-components.md §11): the props reading them make one
// "comp" slot of the outer's program, an expression per prop, and the tag
// renders in ClientChild, whose mount names the slot, so the browser
// feeds them to the inner as the outer's inputs change. A state passed as
// a state is the same state on both sides and needs no slot. Any other
// component given the outer's inputs is refused. It reports false while a
// type an expression needs is unknown.
func (e *engine) clientCompArgs(f *fileState, c *clientComp, el *jsxElem) bool {
	if el.comp.clientSlot != 0 {
		return true
	}
	var inner *types.Struct
	innerName := ""
	if t := e.clientCompType(f, el.comp); t != nil {
		inner, _ = t.Underlying().(*types.Struct)
		innerName = t.Obj().Name()
	}
	var names []string
	if inner != nil {
		for i := range inner.NumFields() {
			names = append(names, inner.Field(i).Name())
		}
	}
	var props []string
	for _, a := range el.attrs {
		if a.kind != 'e' || a.event || a.stmts || a.name == "key" || c.reported[a.expr.start] {
			continue
		}
		x := e.exprAt(f, a.expr)
		if x == nil {
			continue
		}
		if e.clientUnknown(x) {
			return false
		}
		what := e.clientInputName(f, c, x)
		if what == "" && !e.readsState(x) {
			continue
		}
		fail := func(code, help, format string, args ...any) {
			c.reported[a.expr.start] = true
			e.errs.add(diag.Code(code), f.at(a.expr.start), format, args...).help("%s", help)
		}
		if inner == nil {
			if what != "" {
				fail("E0373", "make it a client component (@ui.Client), pass it a constant or a state, or render it from a component without @ui.Client",
					"<%s %s={…}> reads %s: a component inside a client component takes the outer's props only when it is a client component itself", el.tag, a.name, what)
			}
			continue
		}
		i := bindName(names, a.name)
		if i < 0 {
			continue // the tag's own binding reports it
		}
		fv, tag := inner.Field(i), inner.Tag(i)
		if _, ok := stateOf(fv.Type()); ok {
			continue
		}
		key, why := jsonKey(fv, tag)
		if why != "" {
			fail("E0373", clientLadder, "<%s %s={…}>: %s.%s %s", el.tag, a.name, innerName, fv.Name(), why)
			continue
		}
		ce := &clientExpr{e: e, f: f, c: c}
		j := ce.expr(x)
		if why := ce.data(ce.vt(x)); why != "" && ce.err == nil {
			ce.fail(x, "%s is %s, which the browser can't pass as a prop: %s", ce.text(x), e.display(ce.vt(x)), why)
		}
		if ce.err != nil {
			if !c.reported[ce.err.off] {
				c.reported[ce.err.off] = true
				e.errs.add(ce.err.codeOr("E0372"), f.at(ce.err.off), "%s", ce.err.msg).help("%s", ce.err.ladder())
			}
			continue
		}
		props = append(props, jsonString(key)+":"+j)
		if a.bind == nil && e.readsState(x) {
			a.bind = &stateBind{start: f.orig(x.Pos()), end: f.orig(x.End()), pieces: e.gotPieces(f, x)} // the server reads its states' values
		}
	}
	if len(props) > 0 {
		el.comp.clientSlot = len(c.slots) + 1
		c.slots = append(c.slots, `["comp",{`+strings.Join(props, ",")+`}]`)
	} else {
		el.comp.clientSlot = -1
	}
	return true
}

// clientNested reports whether c is a client component's tag inside
// another client component's markup.
func (e *engine) clientNested(f *fileState, c *jsxComp) bool {
	return e.clientAttr(f) != nil && f.inMarkupOff(c.el.start, c.el.end) && e.clientCompType(f, c) != nil
}

// clientCompType is the struct type of a client component tag c names,
// nil when it names something else: a .vuka.html component of this package
// with @ui.Client, or another package's with its program (vukaClient<T>).
func (e *engine) clientCompType(f *fileState, c *jsxComp) *types.Named {
	x := e.compExpr(f, c)
	if x == nil {
		return nil
	}
	n, ok := types.Unalias(deref(e.info.TypeOf(x))).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return nil
	}
	if _, ok := n.Underlying().(*types.Struct); !ok {
		return nil
	}
	if n.Obj().Pkg() == e.pkg {
		for _, g := range e.files {
			if g.html != nil && g.html.recvType == n.Obj().Name() && e.clientAttr(g) != nil {
				return n
			}
		}
		return nil
	}
	// the program's variable: a name ending in the tag's, which the
	// source writes (KeepUnnamed keeps what a name ends)
	program := "vukaClient" + n.Obj().Name()
	if v, ok := n.Obj().Pkg().Scope().Lookup(program).(*types.Var); ok && v != nil {
		return n
	}
	return nil
}

// clientReads reports whether x reads a prop, a state or a helper.
func (e *engine) clientReads(f *fileState, c *clientComp, x ast.Expr) bool {
	return e.clientInputName(f, c, x) != "" || e.readsState(x)
}

// clientInputName is the first prop or helper x reads, "" for none.
func (e *engine) clientInputName(f *fileState, c *clientComp, x ast.Node) string {
	found := ""
	ast.Inspect(x, func(n ast.Node) bool {
		if found != "" {
			return false
		}
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if e.receiverField(f, n) != nil {
				found = n.Sel.Name
			}
		case *ast.CallExpr:
			if fn := calledFunc(e.info, n); fn != nil && e.isHelper(fn) {
				found = fn.Name() + "()"
			}
		}
		return found == ""
	})
	return found
}

// receiverField is the field of the markup's receiver sel selects, or nil;
// never the Fallthrough the compiler adds (forward.go), which is the
// server's attributes of the tag.
func (e *engine) receiverField(f *fileState, sel *ast.SelectorExpr) *types.Var {
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok || f.html == nil || id.Name != f.html.recv {
		return nil
	}
	s := e.info.Selections[sel]
	if s == nil || s.Kind() != types.FieldVal {
		return nil
	}
	if v, ok := e.info.Uses[id].(*types.Var); !ok || v.Parent() == e.pkg.Scope() {
		return nil
	}
	if isFallthrough(s.Obj().Type()) {
		return nil
	}
	return s.Obj().(*types.Var)
}

// isFallthrough reports whether t is a JSX target's Fallthrough.
func isFallthrough(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Name() == "Fallthrough" && n.Obj().Pkg() != nil && declaresState(n.Obj().Pkg())
}

// calledFunc is the package-level function call calls, or nil.
func calledFunc(info *types.Info, call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch fn := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = fn
	case *ast.SelectorExpr:
		id = fn.Sel
	}
	if id == nil {
		return nil
	}
	fn, ok := info.Uses[id].(*types.Func)
	if !ok || fn.Type().(*types.Signature).Recv() != nil || fn.Pkg() == nil || fn.Parent() != fn.Pkg().Scope() {
		return nil
	}
	return fn
}

// clientSpot lowers x, a spot of a client component, to its slot of the
// program and the Go the server renders it with: x, its states read with
// Get. A spot reading none of the program's inputs stays as written.
func (e *engine) clientSpot(f *fileState, c *clientComp, x ast.Expr) (*stateBind, *bindError) {
	t, node := e.info.TypeOf(x), e.nodeType(f.target)
	if t != nil && !isInvalid(t) && node != nil {
		if types.AssignableTo(t, node) || types.Identical(t, node) {
			return nil, nil // markup: the server's
		}
		if s, ok := t.Underlying().(*types.Slice); ok && types.AssignableTo(s.Elem(), node) {
			return nil, nil
		}
	}
	if !e.clientReads(f, c, x) {
		if tv := e.info.Types[x]; tv.Value != nil {
			return nil, nil
		}
		if what := e.clientServerRead(f, c, x); what != "" {
			return nil, &bindError{f.orig(x.Pos()), "a client component reads only its props, states and helpers; " + what, ""}
		}
		return nil, nil
	}
	b := &stateBind{start: f.orig(x.Pos()), end: f.orig(x.End())}
	if err := e.clientPieces(f, c, x, &b.pieces); err != nil {
		return nil, err
	}
	return b, nil
}

// clientPieces writes spot x: one slot of the program, rendered as the
// server's value of x; a ui.Class a slot per name its inputs switch, as
// ui.Classes; the arguments of the Fallthrough's merge of the root's class
// (forward.go) each so.
func (e *engine) clientPieces(f *fileState, c *clientComp, x ast.Expr, out *[]jsxPiece) *bindError {
	keep := func(from, to int) { *out = append(*out, jsxPiece{keep: span{from, to}}) }
	gen := func(s string) { *out = append(*out, jsxPiece{text: s, keep: span{-1, -1}}) }
	if call, ok := ast.Unparen(x).(*ast.CallExpr); ok {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && isFallthrough(e.info.TypeOf(sel.X)) {
			prev := f.orig(x.Pos())
			for _, a := range call.Args {
				if !e.clientReads(f, c, a) {
					continue
				}
				if _, lit := ast.Unparen(a).(*ast.CompositeLit); !lit || !isClass(e.info.TypeOf(a)) {
					return &bindError{f.orig(a.Pos()), "class={" + strings.TrimPrefix(string(f.src[f.orig(a.Pos()):f.orig(a.End())]), f.html.recv+".") + "} on a client component's root merges the caller's classes into text the browser can't follow; switch names with a ui.Class or class:name={…}", "E0373"}
				}
				keep(prev, f.orig(a.Pos()))
				if err := e.clientPieces(f, c, a, out); err != nil {
					return err
				}
				prev = f.orig(a.End())
			}
			keep(prev, f.orig(x.End()))
			return nil
		}
	}
	if lit, ok := ast.Unparen(x).(*ast.CompositeLit); ok && isClass(e.info.TypeOf(x)) {
		gen(f.target.q + "Classes{")
		for _, el := range lit.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if tv := e.info.Types[kv.Key]; !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
				return &bindError{f.orig(el.Pos()), "a ui.Class takes constant class names", ""}
			}
			keep(f.orig(kv.Key.Pos()), f.orig(kv.Key.End()))
			gen(": ")
			if e.clientReads(f, c, kv.Value) {
				if err := e.clientPieces(f, c, kv.Value, out); err != nil {
					return err
				}
			} else {
				keep(f.orig(kv.Value.Pos()), f.orig(kv.Value.End()))
			}
			gen(", ")
		}
		gen("}")
		return nil
	}
	ce := &clientExpr{e: e, f: f, c: c}
	j := ce.spot(x)
	if ce.err != nil {
		return ce.err
	}
	slot := len(c.slots)
	c.slots = append(c.slots, `["x",`+j+`]`)
	gen(f.genQual(stateGenPath(f.target.pkg)) + "ClientSpot(" + strconv.Itoa(slot) + ", ")
	*out = append(*out, e.gotPieces(f, x)...)
	gen(")")
	return nil
}

// clientServerRead names what x reads on the server, as the refusal puts
// it, or "" when it reads nothing (constants only).
func (e *engine) clientServerRead(f *fileState, c *clientComp, x ast.Expr) string {
	what := ""
	ast.Inspect(x, func(n ast.Node) bool {
		if what != "" {
			return false
		}
		if x, ok := n.(ast.Expr); ok && (e.info.Types[x].Value != nil || isFallthrough(e.info.TypeOf(x))) {
			return false
		}
		switch n := n.(type) {
		case *ast.CallExpr:
			if s, ok := n.Fun.(*ast.SelectorExpr); ok && isFallthrough(e.info.TypeOf(s.X)) {
				return false
			}
			if tv := e.info.Types[n.Fun]; tv.IsType() {
				return true
			}
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok {
				if _, ok := e.info.Uses[id].(*types.Builtin); ok {
					return true
				}
			}
			what = strings.TrimPrefix(string(f.src[f.orig(n.Fun.Pos()):f.orig(n.Fun.End())]), f.html.recv+".") + "() runs on the server"
		case *ast.SelectorExpr:
			if v := e.receiverField(f, n); v != nil && !v.Exported() {
				what = n.Sel.Name + " is server state (unexported, not a ui.State)"
			}
		case *ast.Ident:
			switch o := e.info.Uses[n].(type) {
			case *types.Var:
				if o.Name() == f.html.recv {
					return false
				}
				if o.Parent() == e.pkg.Scope() || o.Pkg() != e.pkg {
					what = n.Name + " is a variable of the server's"
				} else if !o.IsField() {
					what = n.Name + " is a local of the markup's"
				}
			}
		}
		return what == ""
	})
	return what
}

// gotPieces is x as the server reads it: each state read with its Get.
func (e *engine) gotPieces(f *fileState, x ast.Expr) []jsxPiece {
	var ins []int
	ast.Inspect(x, func(n ast.Node) bool {
		y, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if c, ok := y.(*ast.CallExpr); ok {
			if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Get" && len(c.Args) == 0 {
				if _, st := readOf(e.info.TypeOf(s.X)); st {
					return false
				}
			}
		}
		if base, _, _ := e.stateField(y); base != nil {
			ins = append(ins, f.orig(base.End()))
			return false
		}
		return true
	})
	start, end := f.orig(x.Pos()), f.orig(x.End())
	var out []jsxPiece
	for _, at := range ins {
		out = append(out, jsxPiece{keep: span{start, at}}, jsxPiece{text: ".Get()", keep: span{-1, -1}})
		start = at
	}
	return append(out, jsxPiece{keep: span{start, end}})
}

// clientExpr compiles one spot's expression.
type clientExpr struct {
	e   *engine
	f   *fileState
	c   *clientComp
	env *clientEnv // the locals of the frames around, clientframe.go
	err *bindError

	defs map[types.Object]string // a derived twin's locals, each its value (clienthelper.go)
}

func (ce *clientExpr) fail(n ast.Node, format string, args ...any) string {
	if ce.err == nil {
		msg := fmt.Sprintf(format, args...)
		if ce.f.html != nil {
			msg = strings.ReplaceAll(msg, ce.f.html.recv+".", "")
		}
		ce.err = &bindError{ce.f.orig(n.Pos()), msg, ""}
	}
	return "null"
}

func (ce *clientExpr) text(n ast.Node) string {
	s := string(ce.f.src[ce.f.orig(n.Pos()):ce.f.orig(n.End())])
	if ce.f.html != nil {
		s = strings.TrimPrefix(s, ce.f.html.recv+".")
	}
	return s
}

// spot is a spot's expression: x as the page shows it, a float as fmt
// prints it.
func (ce *clientExpr) spot(x ast.Expr) string {
	t := ce.vt(x)
	j := ce.expr(x)
	if why := ce.shown(t); why != "" && ce.err == nil {
		return ce.fail(x, "%s is %s, which a client component's spot can't show: %s", ce.text(x), ce.e.display(t), why)
	}
	if t != nil && isFloat(t) {
		j = `["ftoa",` + j + `]`
	}
	return j
}

// vt is the type x has with each state it reads read as its value: the
// Go the server renders it with (gotPieces) — x itself doesn't type-check
// where a state is an operand (!open).
func (ce *clientExpr) vt(x ast.Expr) types.Type {
	e := ce.e
	if base, _, t := e.stateField(x); base != nil {
		return t
	}
	switch x := x.(type) {
	case *ast.ParenExpr:
		return ce.vt(x.X)
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			return types.Typ[types.Bool]
		}
		return ce.vt(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND, token.LOR, token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			return types.Typ[types.Bool]
		}
		if t := ce.vt(x.X); t != nil {
			if b, ok := t.(*types.Basic); !ok || b.Info()&types.IsUntyped == 0 {
				return t
			}
		}
		return ce.vt(x.Y)
	case *ast.IndexExpr:
		switch u := deref(ce.vt(x.X)).Underlying().(type) {
		case *types.Slice:
			return u.Elem()
		case *types.Array:
			return u.Elem()
		case *types.Map:
			return u.Elem()
		}
	case *ast.SelectorExpr:
		if e.info.Selections[x] == nil {
			if v, _ := ce.field(x); v != nil {
				return v.Type()
			}
		}
	}
	return e.info.TypeOf(x)
}

// field is the field x selects of the value it reads, and its struct's
// tag for it.
func (ce *clientExpr) field(x *ast.SelectorExpr) (*types.Var, string) {
	bt := ce.vt(x.X)
	if bt == nil {
		return nil, ""
	}
	obj, index, _ := types.LookupFieldOrMethod(bt, true, ce.e.pkg, x.Sel.Name)
	v, ok := obj.(*types.Var)
	if !ok || len(index) != 1 {
		return nil, ""
	}
	st, _ := deref(bt).Underlying().(*types.Struct)
	_, tag := structField(st, v.Name())
	return v, tag
}

// shown is why a spot can't show a value of type t, "" when it can: a
// string, number or bool, a ui.Class.
func (ce *clientExpr) shown(t types.Type) string {
	if t == nil {
		return "its type isn't known"
	}
	if isClass(t) {
		return ""
	}
	if why := ce.data(t); why != "" {
		return why
	}
	if stringer(t) {
		return "its String method runs on the server"
	}
	if b, ok := t.Underlying().(*types.Basic); !ok || b.Info()&(types.IsBoolean|types.IsNumeric|types.IsString) == 0 {
		return "a spot shows a string, a number or a bool"
	}
	return ""
}

var (
	stringerIface = types.NewInterfaceType([]*types.Func{types.NewFunc(token.NoPos, nil, "String", types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.String])), false))}, nil).Complete()
	marshalIface  = types.NewInterfaceType([]*types.Func{types.NewFunc(token.NoPos, nil, "MarshalJSON", types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, nil, "", types.NewSlice(types.Typ[types.Byte])), types.NewVar(token.NoPos, nil, "", types.Universe.Lookup("error").Type())), false))}, nil).Complete()
	textIface     = types.NewInterfaceType([]*types.Func{types.NewFunc(token.NoPos, nil, "MarshalText", types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, nil, "", types.NewSlice(types.Typ[types.Byte])), types.NewVar(token.NoPos, nil, "", types.Universe.Lookup("error").Type())), false))}, nil).Complete()
)

func stringer(t types.Type) bool {
	return types.Implements(t, stringerIface) || types.Implements(types.NewPointer(t), stringerIface) && !types.IsInterface(t)
}

// data is why the browser can't read a value of type t as its JSON, ""
// when it can: booleans, strings, ints and float64, and structs, slices,
// arrays, maps and pointers of them.
func (ce *clientExpr) data(t types.Type) string {
	if t == nil || isInvalid(t) {
		return "its type isn't known"
	}
	for _, m := range []*types.Interface{marshalIface, textIface} {
		if types.Implements(t, m) || types.Implements(types.NewPointer(t), m) {
			return "it writes its own JSON; give the component the text or numbers it shows as props"
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Kind() == types.Float32 || u.Info()&types.IsComplex != 0:
			return "the browser computes in float64: make it a float64"
		case u.Kind() == types.Uintptr || u.Kind() == types.UnsafePointer || u.Kind() == types.UntypedNil:
			return "the browser has no such value"
		}
		return ""
	case *types.Struct, *types.Slice, *types.Array, *types.Pointer:
		return ""
	case *types.Map:
		if k, ok := u.Key().Underlying().(*types.Basic); ok && k.Info()&(types.IsString|types.IsInteger) != 0 {
			return ""
		}
		return "a map's keys are strings or ints in JSON"
	}
	return "the browser reads data — strings, numbers, bools, and structs, slices and maps of them"
}

func isFloat(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsFloat != 0
}

func isInt(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}

// zeroJSON is the zero value of t as JSON: what a field or an index reads
// where the JSON has none, as Go reads its zero.
func zeroJSON(t types.Type) string {
	if b, ok := t.Underlying().(*types.Basic); ok {
		switch {
		case b.Info()&types.IsBoolean != 0:
			return "false"
		case b.Info()&types.IsNumeric != 0:
			return "0"
		case b.Info()&types.IsString != 0:
			return `""`
		}
	}
	return "null"
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

var clientOps = map[token.Token]string{
	token.LAND: "&&", token.LOR: "||", token.EQL: "==", token.NEQ: "!=", token.LSS: "<", token.LEQ: "<=",
	token.GTR: ">", token.GEQ: ">=", token.ADD: "+", token.SUB: "-", token.MUL: "*", token.QUO: "/", token.REM: "%",
}

// expr is x as an expression of the program.
func (ce *clientExpr) expr(x ast.Expr) string {
	e := ce.e
	if tv := e.info.Types[x]; tv.Value != nil {
		return constJSON(tv.Value)
	}
	if base, path, _ := e.stateField(x); base != nil {
		return ce.state(base, path)
	}
	switch x := x.(type) {
	case *ast.ParenExpr:
		return ce.expr(x.X)
	case *ast.SelectorExpr:
		return ce.selector(x)
	case *ast.Ident:
		if n := ce.env.local(e.info.Uses[x]); n != "" {
			return `["l",` + jsonString(n) + `]`
		}
		if j, ok := ce.defs[e.info.Uses[x]]; ok {
			return j
		}
		if ce.f.html == nil {
			return ce.fail(x, "%s is a variable of the server's", x.Name)
		}
		if o, ok := e.info.Uses[x].(*types.Var); ok && o.Parent() != e.pkg.Scope() && o.Pkg() == e.pkg && !o.IsField() && o.Name() != ce.f.html.recv {
			return ce.fail(x, "a client component reads only its props, states and helpers; %s is a local of the markup's", x.Name)
		}
		return ce.fail(x, "a client component reads only its props, states and helpers; %s is a variable of the server's", x.Name)
	case *ast.IndexExpr:
		return ce.index(x)
	case *ast.SliceExpr:
		return ce.slice(x)
	case *ast.UnaryExpr:
		switch x.Op {
		case token.NOT:
			return `["!",` + ce.expr(x.X) + `]`
		case token.SUB:
			return `["neg",` + ce.expr(x.X) + `]`
		case token.ADD:
			return ce.expr(x.X)
		}
	case *ast.BinaryExpr:
		op, ok := clientOps[x.Op]
		if !ok {
			break
		}
		t := ce.vt(x.X)
		if b, ok := t.(*types.Basic); ok && b.Info()&types.IsUntyped != 0 {
			t = ce.vt(x.Y)
		}
		switch {
		case op == "/" && isInt(t):
			op = "idiv"
		case op == "%" && !isInt(t):
			return ce.fail(x, "%% on %s can't run in the browser", e.display(t))
		case op == "+" && !isString(t) && !isNumeric(t):
			return ce.fail(x, "+ on %s can't run in the browser", e.display(t))
		}
		return `["` + op + `",` + ce.expr(x.X) + `,` + ce.expr(x.Y) + `]`
	case *ast.CallExpr:
		return ce.call(x)
	case *ast.CompositeLit:
		if isClass(e.info.TypeOf(x)) {
			var b strings.Builder
			b.WriteString(`["class",{`)
			for i, el := range x.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if tv := e.info.Types[kv.Key]; !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
					return ce.fail(el, "a ui.Class takes constant class names")
				}
				if i > 0 {
					b.WriteByte(',')
				}
				b.WriteString(jsonString(constant.StringVal(e.info.Types[kv.Key].Value)) + ":" + ce.expr(kv.Value))
			}
			b.WriteString(`}]`)
			return b.String()
		}
	}
	return ce.fail(x, "%s can't run in the browser", ce.text(x))
}

func isNumeric(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsNumeric != 0
}

// constJSON is a constant's value as JSON.
func constJSON(v constant.Value) string {
	switch v.Kind() {
	case constant.Bool:
		return strconv.FormatBool(constant.BoolVal(v))
	case constant.String:
		return jsonString(constant.StringVal(v))
	case constant.Int:
		if i, ok := constant.Int64Val(v); ok {
			return strconv.FormatInt(i, 10)
		}
	}
	f, _ := constant.Float64Val(constant.ToFloat(v))
	b, _ := json.Marshal(f)
	return string(b)
}

// state is a state the program reads, its field at path: one of the
// mount's inputs, by name.
func (ce *clientExpr) state(base ast.Expr, path []string) string {
	e, f, c := ce.e, ce.f, ce.c
	name := ""
	switch b := ast.Unparen(base).(type) {
	case *ast.SelectorExpr:
		if e.receiverField(f, b) != nil {
			name = b.Sel.Name
		}
	case *ast.Ident:
		if o, ok := e.info.Uses[b].(*types.Var); ok && o.Parent() == e.pkg.Scope() {
			name = b.Name
		}
	}
	if name == "" {
		return ce.fail(base, "a client component reads its own states and the page's; %s is neither", ce.text(base))
	}
	key, expr := name, types.ExprString(base)
	for i, in := range c.states {
		if in.key == key && in.expr != expr {
			key = name + "_" + strconv.Itoa(i)
		}
	}
	if !hasInput(c.states, key) {
		c.states = append(c.states, clientInput{key, expr})
	}
	out := `["st",` + jsonString(key)
	t, _ := readOf(e.info.TypeOf(base))
	for _, p := range path {
		st, _ := deref(t).Underlying().(*types.Struct)
		fl, tag := structField(st, p)
		if fl == nil {
			return ce.fail(base, "%s has no field %s", e.display(t), p)
		}
		k, why := jsonKey(fl, tag)
		if why != "" {
			return ce.fail(base, "%s.%s %s", ce.text(base), p, why)
		}
		out += "," + jsonString(k)
		t = fl.Type()
	}
	if why := ce.data(t); why != "" {
		return ce.fail(base, "%s is %s, which the browser can't read: %s", ce.text(base), e.display(t), why)
	}
	return out + "]"
}

func hasInput(ins []clientInput, key string) bool {
	for _, in := range ins {
		if in.key == key {
			return true
		}
	}
	return false
}

// structField is st's field named name and its tag.
func structField(st *types.Struct, name string) (*types.Var, string) {
	if st == nil {
		return nil, ""
	}
	for i := range st.NumFields() {
		if st.Field(i).Name() == name {
			return st.Field(i), st.Tag(i)
		}
	}
	return nil, ""
}

// jsonKey is the key encoding/json writes field f under, or why the
// browser doesn't get it.
func jsonKey(f *types.Var, tag string) (string, string) {
	if !f.Exported() {
		return "", "is unexported: the browser gets a struct's exported fields"
	}
	st := reflectTag(tag)
	name, opts, _ := strings.Cut(st.get("json"), ",")
	switch {
	case name == "-" && opts == "":
		return "", `is tagged json:"-": the browser never gets it`
	case strings.Contains(opts, "string"):
		return "", `is tagged json:",string": the browser reads it as JSON writes it, a string`
	}
	switch st.get("input") {
	case "password", "new-password", "current-password", "one-time-code":
		return "", "is a secret (its input tag): it never leaves the server"
	}
	if name == "" {
		name = f.Name()
	}
	return name, ""
}

// reflectTag reads a struct tag as reflect.StructTag does.
type reflectTag string

func (t reflectTag) get(key string) string {
	s := string(t)
	for s != "" {
		i := 0
		for i < len(s) && s[i] == ' ' {
			i++
		}
		s = s[i:]
		i = 0
		for i < len(s) && s[i] > ' ' && s[i] != ':' && s[i] != '"' {
			i++
		}
		if i == 0 || i+1 >= len(s) || s[i] != ':' || s[i+1] != '"' {
			return ""
		}
		name := s[:i]
		s = s[i+1:]
		i = 1
		for i < len(s) && s[i] != '"' {
			if s[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(s) {
			return ""
		}
		q := s[:i+1]
		s = s[i+1:]
		if name == key {
			v, err := strconv.Unquote(q)
			if err != nil {
				return ""
			}
			return v
		}
	}
	return ""
}

// selector is a prop (the receiver's field) or a field of a value.
func (ce *clientExpr) selector(x *ast.SelectorExpr) string {
	e, c := ce.e, ce.c
	if v := e.receiverField(ce.f, x); v != nil {
		s := e.info.Selections[x]
		if len(s.Index()) > 1 {
			return ce.fail(x, "%s is promoted from an embedded field: name the field it is in", x.Sel.Name)
		}
		if !v.Exported() {
			return ce.fail(x, "a client component reads only its props, states and helpers; %s is server state (unexported, not a ui.State)", x.Sel.Name)
		}
		st, _ := deref(s.Recv()).Underlying().(*types.Struct)
		_, tag := structField(st, v.Name())
		key, why := jsonKey(v, tag)
		if why != "" {
			return ce.fail(x, "%s %s", x.Sel.Name, why)
		}
		if why := ce.data(v.Type()); why != "" {
			return ce.fail(x, "%s is %s, which the browser can't read: %s", x.Sel.Name, e.display(v.Type()), why)
		}
		if !hasInput(c.props, key) {
			c.props = append(c.props, clientInput{key, types.ExprString(x)})
		}
		return `["p",` + jsonString(key) + `]`
	}
	if s := e.info.Selections[x]; s != nil && s.Kind() != types.FieldVal {
		return ce.fail(x, "a client component reads only its props, states and helpers; %s() runs on the server", ce.text(x))
	}
	if id, ok := ast.Unparen(x.X).(*ast.Ident); ok {
		if _, pkg := e.info.Uses[id].(*types.PkgName); pkg {
			return ce.fail(x, "a client component reads only its props, states and helpers; %s is a variable of the server's", ce.text(x))
		}
	}
	v, tag := ce.field(x)
	if v == nil {
		return ce.fail(x, "a client component reads only its props, states and helpers; %s isn't a field the browser can read (a method, or promoted from an embedded field)", ce.text(x))
	}
	key, why := jsonKey(v, tag)
	if why != "" {
		return ce.fail(x, "%s %s", ce.text(x), why)
	}
	if why := ce.data(v.Type()); why != "" {
		return ce.fail(x, "%s is %s, which the browser can't read: %s", ce.text(x), e.display(v.Type()), why)
	}
	return `[".",` + ce.expr(x.X) + `,` + jsonString(key) + `,` + zeroJSON(v.Type()) + `]`
}

// index is a slice's, an array's or a map's element.
func (ce *clientExpr) index(x *ast.IndexExpr) string {
	t := ce.vt(x.X)
	var elem types.Type
	switch u := deref(t).Underlying().(type) {
	case *types.Slice:
		elem = u.Elem()
	case *types.Array:
		elem = u.Elem()
	case *types.Map:
		elem = u.Elem()
	default:
		return ce.fail(x, "%s can't run in the browser: a client component indexes slices, arrays and maps", ce.text(x))
	}
	if why := ce.data(elem); why != "" {
		return ce.fail(x, "%s is %s, which the browser can't read: %s", ce.text(x), ce.e.display(elem), why)
	}
	return `["idx",` + ce.expr(x.X) + `,` + ce.expr(x.Index) + `,` + zeroJSON(elem) + `]`
}

// call is a builtin's, a conversion's, a formatting function's or a
// helper's call.
func (ce *clientExpr) call(x *ast.CallExpr) string {
	e := ce.e
	if tv := e.info.Types[x.Fun]; tv.IsType() && len(x.Args) == 1 {
		from, to := ce.vt(x.Args[0]), tv.Type
		switch {
		case isInt(to) && isFloat(from):
			return `["int",` + ce.expr(x.Args[0]) + `]`
		case isRunes(to) && isString(from):
			return `["runes",` + ce.expr(x.Args[0]) + `]`
		case isString(to) && isRunes(from):
			return `["rstr",` + ce.expr(x.Args[0]) + `]`
		case isString(to) && isInt(from):
			return `["chr",` + ce.expr(x.Args[0]) + `]`
		case isNumeric(to) && isNumeric(from), isString(to) && isString(from), types.Identical(to.Underlying(), from.Underlying()):
			if why := ce.data(to); why != "" {
				return ce.fail(x, "%s can't run in the browser: %s", ce.text(x), why)
			}
			return ce.expr(x.Args[0])
		}
		return ce.fail(x, "%s can't run in the browser", ce.text(x))
	}
	if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok {
		if b, ok := e.info.Uses[id].(*types.Builtin); ok && b.Name() == "len" && len(x.Args) == 1 {
			return `["len",` + ce.expr(x.Args[0]) + `]`
		}
	}
	fn := calledFunc(e.info, x)
	if fn == nil {
		return ce.fail(x, "a client component reads only its props, states and helpers; %s() runs on the server", ce.text(x.Fun))
	}
	arg := func(i int) ast.Expr { return x.Args[i] }
	constArg := func(i int) (constant.Value, bool) {
		v := e.info.Types[x.Args[i]].Value
		return v, v != nil
	}
	switch fn.Pkg().Path() + "." + fn.Name() {
	case "strconv.Itoa":
		return `["itoa",` + ce.expr(arg(0)) + `]`
	case "strconv.FormatInt":
		if b, ok := constArg(1); ok && b.String() == "10" {
			return `["itoa",` + ce.expr(arg(0)) + `]`
		}
		return ce.fail(x, "strconv.FormatInt runs in the browser in base 10 only")
	case "strconv.FormatFloat":
		fm, ok1 := constArg(1)
		prec, ok2 := constArg(2)
		size, ok3 := constArg(3)
		if !ok1 || !ok2 || !ok3 || size.String() != "64" {
			return ce.fail(x, "strconv.FormatFloat runs in the browser with constant arguments and bitSize 64")
		}
		p, _ := constant.Int64Val(prec)
		f, _ := constant.Int64Val(fm)
		switch {
		case f == 'f' && p >= 0:
			return `["fixed",` + ce.expr(arg(0)) + `,` + strconv.FormatInt(p, 10) + `]`
		case f == 'g' && p == -1:
			return `["ftoa",` + ce.expr(arg(0)) + `]`
		}
		return ce.fail(x, "strconv.FormatFloat runs in the browser as 'f' with a precision, or 'g' with -1")
	case "fmt.Sprint":
		if len(x.Args) == 1 {
			t := ce.vt(arg(0))
			switch {
			case isFloat(t):
				return `["ftoa",` + ce.expr(arg(0)) + `]`
			case isInt(t):
				return `["itoa",` + ce.expr(arg(0)) + `]`
			case isString(t) && !stringer(t):
				return ce.expr(arg(0))
			}
		}
		return ce.fail(x, "fmt.Sprint runs in the browser with one number or string")
	}
	if !e.isHelper(fn) {
		return ce.fail(x, "a client component reads only its props, states and helpers; %s() runs on the server", ce.text(x.Fun))
	}
	sig := fn.Type().(*types.Signature)
	if sig.Variadic() || sig.Results().Len() != 1 || sig.TypeParams().Len() > 0 {
		return ce.fail(x, "%s is a helper the browser can't call: a helper takes fixed arguments and returns one value", fn.Name())
	}
	var b strings.Builder
	name := e.helperName(fn)
	if !e.handTwin(fn) && !ce.derive(x, fn, name) {
		return "null"
	}
	b.WriteString(`["call",` + jsonString(name))
	for i, a := range x.Args {
		if why := ce.data(sig.Params().At(i).Type()); why != "" {
			return ce.fail(a, "%s takes %s, which the browser can't pass: %s", fn.Name(), e.display(sig.Params().At(i).Type()), why)
		}
		b.WriteString("," + ce.expr(a))
	}
	b.WriteString("]")
	if !slicesContains(ce.c.helpers, name) {
		ce.c.helpers = append(ce.c.helpers, name)
	}
	return b.String()
}

func slicesContains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// helperName is fn's name as the runtime spells it (runtime.FuncForPC):
// its package path, the last element's dots escaped, then its name.
func (e *engine) helperName(fn *types.Func) string {
	path := fn.Pkg().Path()
	switch {
	case fn.Pkg().Name() == "main":
		path = "main"
	case fn.Pkg() == e.pkg && e.importPath != "":
		path = e.importPath
	}
	var b strings.Builder
	slash := strings.LastIndexByte(path, '/')
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c <= ' ' || c == '%' || c == '"' || c >= 0x7f || c == '.' && i > slash {
			b.WriteString("%" + strconv.FormatUint(uint64(c)|0x100, 16)[1:])
			continue
		}
		b.WriteByte(c)
	}
	return b.String() + "." + fn.Name()
}

// isHelper reports whether fn's package registers it as a helper:
// ui.RegisterHelper(fn, …) in its source.
func (e *engine) isHelper(fn *types.Func) bool {
	if e.helpers == nil {
		e.helpers = map[string]map[string]bool{}
	}
	pkg := fn.Pkg().Path()
	names, ok := e.helpers[pkg]
	if !ok {
		var srcs [][]byte
		if fn.Pkg() == e.pkg || pkg == e.importPath {
			for _, s := range e.srcs {
				srcs = append(srcs, s.Src)
			}
		} else if dir := e.packageDir(fn); !inGoroot(dir) {
			srcs = packageSources(dir) // the standard library registers none
		}
		names = map[string]bool{}
		for _, src := range srcs {
			for _, m := range registerHelper.FindAllSubmatch(src, -1) {
				names[string(m[1])] = names[string(m[1])] || string(m[2]) == ","
			}
		}
		e.helpers[pkg] = names
	}
	_, ok = names[fn.Name()]
	return ok
}

// handTwin reports whether fn, a helper, is registered with its twin
// written by hand; one registered without is the compiler's to derive.
func (e *engine) handTwin(fn *types.Func) bool {
	return e.isHelper(fn) && e.helpers[fn.Pkg().Path()][fn.Name()]
}

// registerHelper is a helper's registration in Go: RegisterHelper(F, …),
// or RegisterHelper(F) for a twin derived from F's body.
var registerHelper = regexp.MustCompile(`\bRegisterHelper\(\s*(?:\w+\.)?(\w+)\s*([,)])`)

// packageDir is the directory of fn's package, "" when it can't be found.
func (e *engine) packageDir(fn *types.Func) string {
	if e.impFset != nil {
		if p := e.impFset.Position(fn.Pos()); p.Filename != "" {
			return filepath.Dir(p.Filename)
		}
	}
	dir := e.dir
	if dir == "" {
		dir = "."
	}
	p, err := build.Default.Import(fn.Pkg().Path(), dir, build.FindOnly)
	if err != nil {
		return ""
	}
	return p.Dir
}

func inGoroot(dir string) bool {
	root := build.Default.GOROOT
	return root != "" && dir != "" && strings.HasPrefix(dir, filepath.Join(root, "src")+string(filepath.Separator))
}

// packageSources are the Go and Vuka files of the package in dir.
func packageSources(dir string) [][]byte {
	if dir == "" {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out [][]byte
	for _, d := range ents {
		n := d.Name()
		if d.IsDir() || strings.HasSuffix(n, "_test.go") || !(strings.HasSuffix(n, ".go") || strings.HasSuffix(n, ".vuka") || strings.HasSuffix(n, ".vuka.html")) {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
			out = append(out, b)
		}
	}
	return out
}

// clientMount is a client component's mount attribute's value: its
// program and its inputs' Go, in the program's order.
func (c *clientComp) mount(gen string) string {
	var b strings.Builder
	b.WriteString(gen + "ClientMount(" + c.varName())
	if c.scopeVar != "" {
		b.WriteString(", " + c.scopeVar)
	}
	for _, in := range c.props {
		b.WriteString(", " + in.expr)
	}
	for _, in := range c.states {
		b.WriteString(", " + in.expr)
	}
	for _, k := range c.ks {
		b.WriteString(", " + k)
	}
	for _, p := range c.protos {
		b.WriteString(", " + p)
	}
	b.WriteString(")")
	return b.String()
}

func (c *clientComp) varName() string { return "vukaClient" + c.typ }

// program is the client component's program, as ui's ClientProgram takes
// it.
func (c *clientComp) program() string {
	keys := func(ins []clientInput) string {
		out := make([]string, len(ins))
		for i, in := range ins {
			out[i] = jsonString(in.key)
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	hs := append([]string(nil), c.helpers...)
	sort.Strings(hs)
	h := make([]string, len(hs))
	for i, n := range hs {
		h[i] = jsonString(n)
	}
	slots := append([]string(nil), c.slots...)
	for _, fr := range c.frames {
		slots[fr.slot] = c.frameJSON(fr)
	}
	lk := ""
	if len(c.listKeys) > 0 {
		ps := make([]string, 0, len(c.listKeys))
		for p, path := range c.listKeys {
			if path != nil {
				ps = append(ps, p)
			}
		}
		sort.Strings(ps)
		for i, p := range ps {
			fs := make([]string, len(c.listKeys[p]))
			for j, f := range c.listKeys[p] {
				fs[j] = jsonString(f)
			}
			ps[i] = jsonString(p) + ":[" + strings.Join(fs, ",") + "]"
		}
		if len(ps) > 0 {
			lk = `,"lk":{` + strings.Join(ps, ",") + `}`
		}
	}
	hd := ""
	if len(c.derived) > 0 {
		ns := make([]string, 0, len(c.derived))
		for n := range c.derived {
			ns = append(ns, n)
		}
		sort.Strings(ns)
		for i, n := range ns {
			ns[i] = jsonString(n) + ":" + c.derived[n]
		}
		hd = `,"hd":{` + strings.Join(ns, ",") + `}`
	}
	r := ""
	switch {
	case c.noRoot != "":
		r = `,"rx":` + jsonString(c.noRoot)
	case c.rootTpl >= 0:
		r = `,"r":{"tpl":` + strconv.Itoa(c.rootTpl) + `,"h":[` + strings.Join(c.rootH, ",") + `]}`
	}
	return `{"v":1,"p":` + keys(c.props) + `,"st":` + keys(c.states) + `,"h":[` + strings.Join(h, ",") + `],"s":[` + strings.Join(slots, ",") + `]` + lk + hd + r + `}`
}

// renderClient writes the client component's program into the trailer.
func (f *fileState) renderClient(w *genWriter) {
	c := f.client
	if c == nil || !c.ready || c.failed {
		return
	}
	gen := f.genQual(stateGenPath(f.target.pkg))
	var b strings.Builder
	b.WriteString("\nvar " + c.varName() + " = " + gen + "ClientProgram(" + rawString(c.program()))
	for _, t := range c.tpls {
		b.WriteString(",\n\t" + rawString(t.src))
	}
	b.WriteString(")")
	b.WriteString(c.view(f, gen))
	b.WriteString("\n")
	c.written = c.tplKey()
	w.gen(b.String(), c.attr.start)
}

// view is the program's View: how the server makes the component from a
// mount's values, for the dev verifier; "" when a state isn't a field of
// the component's.
func (c *clientComp) view(f *fileState, gen string) string {
	recv := f.html.recv + "."
	var b strings.Builder
	b.WriteString(".View(func(in *" + gen + "ClientInputs) " + f.target.q + "Node {\n\tc := new(" + c.typ + ")\n")
	if len(c.props) > 0 {
		b.WriteString("\t" + gen + "ClientProps(in, c)\n")
	}
	for _, in := range c.states {
		field, ok := strings.CutPrefix(in.expr, recv)
		if !ok || strings.ContainsAny(field, ".[(") {
			return ""
		}
		b.WriteString("\t" + gen + "ClientSetState(in, " + jsonString(in.key) + ", &c." + field + ")\n")
	}
	b.WriteString("\treturn c\n})")
	return b.String()
}
