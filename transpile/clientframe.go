package transpile

import (
	"encoding/json"
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Frames of a client component (client-components.md §5, step 2). An if
// or a for of its markup whose header reads the program's inputs is a
// frame: a slot of the program the browser renders whole, its markup as
// the template the Go render fills (ui's clientframe.go compiles it):
//
//	if Open { <p>{Name}</p> } else { <p>shut</p> }
//	→ ["if", [[["p","Open"], T0], [null, T1]]]
//	for _, r := range Rows { <li key={r.ID}>{r.Name}</li> }
//	→ ["for", ["p","Rows"], null, "r#1", T2]
//
// A branch's arms never morph into each other: each arm's elements carry
// data-vk-br, its frame and arm, so one replaces the other whole. A for is
// a keyed range: each item is one element with a key, which the Go render
// writes as data-vk-key beside it, so an item keeps its element however
// the list moves. Inside a frame, a spot reading the inputs or the loop's
// locals is a hole of the template, uigen.ClientHole(id, x); a value
// reading neither — a handler, a constant, markup — is the server's, sent
// with the mount; anything else is refused.

// clientFrame is a frame of a client component's program.
type clientFrame struct {
	slot  int
	loop  bool
	conds []string // an if's arms' conditions, null for an else
	list  string   // a for's list
	key   string   // a for's locals, "" for none
	val   string
	kj    string // a for's item key, as the program reads it
	tpls  []int  // each arm's template, -1 for an empty one
}

// event notes a, an event attribute of c's markup, in env.
func (c *clientComp) event(a *jsxAttr, env *clientEnv) {
	if c.events == nil {
		c.events = map[*jsxAttr]*clientEnv{}
	}
	c.events[a] = env
}

// clientTpl is a frame's template: the source of its ui.HTML call and what
// each of its values is to the browser (ui's clientframe.go).
type clientTpl struct {
	src  string
	vals []string
}

// clientEnv is the locals a frame's markup reads: the loops' around it.
type clientEnv struct {
	locals map[types.Object]string
	offs   map[int]string // the same by where each is declared: a later round's objects are others
	f      *fileState
	parent *clientEnv
	keyJ   string // a for's: its item's key, as the program reads it
	keyGo  string // and as the Go render reads it
}

// keys are the keys of the rows around env, outermost first: the program's
// and the Go's.
func (env *clientEnv) keys() (js, gos []string) {
	for ; env != nil; env = env.parent {
		if env.keyJ != "" {
			js, gos = append([]string{env.keyJ}, js...), append([]string{env.keyGo}, gos...)
		}
	}
	return js, gos
}

func (env *clientEnv) local(o types.Object) string {
	for ; env != nil; env = env.parent {
		if n, ok := env.locals[o]; ok {
			return n
		}
		if o != nil && o.Pos().IsValid() && env.f != nil && env.f.tf != nil && env.f.tf.Base() <= int(o.Pos()) && int(o.Pos()) <= env.f.tf.Base()+env.f.tf.Size() {
			if n, ok := env.offs[env.f.orig(o.Pos())]; ok {
				return n
			}
		}
	}
	return ""
}

// readsLocal reports whether x reads a local of env.
func (e *engine) readsLocal(x ast.Node, env *clientEnv) bool {
	if env == nil {
		return false
	}
	found := false
	ast.Inspect(x, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && env.local(e.info.Uses[id]) != "" {
			found = true
		}
		return !found
	})
	return found
}

// headStmt is the if or range statement of head h, in the file's Go: the
// one whose condition or list is in h.
func (e *engine) headStmt(f *fileState, h span) ast.Stmt {
	var out ast.Stmt
	in := func(x ast.Node) bool {
		if x == nil {
			return false
		}
		start, end := f.orig(x.Pos()), f.orig(x.End())
		return start >= h.start && end <= h.end && start < end
	}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		if n == nil || out != nil {
			return false
		}
		switch s := n.(type) {
		case *ast.IfStmt:
			if in(s.Cond) {
				out = s
			}
		case *ast.RangeStmt:
			if in(s.X) {
				out = s
			}
		case *ast.ForStmt:
			if in(s.Cond) || in(s.Init) || in(s.Post) {
				out = s
			}
		}
		return out == nil
	})
	return out
}

// clientHeadReads reports whether a block's header reads the program's
// inputs or env's locals: the block is a frame.
func (e *engine) clientHeadReads(f *fileState, c *clientComp, n *jsxBlock, env *clientEnv) bool {
	for _, h := range n.heads {
		reads := false
		ast.Inspect(f.ast, func(nd ast.Node) bool {
			if nd == nil || reads {
				return false
			}
			start, end := f.orig(nd.Pos()), f.orig(nd.End())
			if end <= h.start || start >= h.end {
				return start < h.end
			}
			x, ok := nd.(ast.Expr)
			if !ok || start < h.start || end > h.end {
				return true
			}
			if e.clientReads(f, c, x) || e.readsLocal(x, env) {
				reads = true
			}
			return !reads
		})
		if reads {
			return true
		}
	}
	return false
}

// bindFrame binds block n of client component c as a frame, its markup's
// spots as walk binds them in env. It reports false when n is refused.
func (e *engine) bindFrame(f *fileState, c *clientComp, n *jsxBlock, env *clientEnv, walk func([]jsxNode, *clientEnv)) {
	head := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(string(f.src[n.heads[0].start:n.heads[0].end])), "{"))
	refuse := func(off int, format string, args ...any) {
		if !c.reported[off] {
			c.reported[off] = true
			e.errs.add("E0373", f.at(off), format, args...).help("keep the structure on the server, in a component without @ui.Client")
		}
	}
	if n.stmt || n.sw || n.m != nil {
		refuse(n.heads[0].start, "%s reads the component's inputs: a client component's frames are if … else and for … range", head)
		return
	}
	fr := &clientFrame{slot: len(c.slots)}
	ce := &clientExpr{e: e, f: f, c: c, env: env}
	if strings.HasPrefix(head, "for") {
		rs, ok := e.headStmt(f, n.heads[0]).(*ast.RangeStmt)
		if !ok {
			refuse(n.heads[0].start, "%s: a client component's for ranges over a list, for _, x := range Items", head)
			return
		}
		t := ce.vt(rs.X)
		if t == nil {
			return
		}
		switch t.Underlying().(type) {
		case *types.Slice, *types.Array:
		default:
			refuse(f.orig(rs.X.Pos()), "%s ranges over %s: a client component's for ranges over a slice or an array, in order", head, e.display(t))
			return
		}
		fr.loop, fr.list = true, ce.expr(rs.X)
		defer func() {
			if c.byBlock[n] == fr {
				e.headGets(f, rs.X)
			}
		}()
		inner := &clientEnv{locals: map[types.Object]string{}, offs: map[int]string{}, f: f, parent: env}
		name := func(x ast.Expr) string {
			id, ok := x.(*ast.Ident)
			if !ok || id.Name == "_" {
				return ""
			}
			o := e.info.Defs[id]
			if o == nil {
				o = e.info.Uses[id]
			}
			if o == nil {
				return ""
			}
			n := id.Name + "#" + strconv.Itoa(fr.slot)
			inner.locals[o] = n
			inner.offs[f.orig(o.Pos())] = n
			return n
		}
		fr.key, fr.val = name(rs.Key), name(rs.Value)
		item := clientItem(n.bodies[0])
		var key *jsxAttr
		if item != nil {
			key = attrNamed(item, "key")
		}
		if item == nil || key == nil || key.kind != 'e' {
			refuse(n.heads[0].start, "%s: each item of a client component's for is one element with a key, <li key={…}>…</li>", head)
			return
		}
		kx := e.exprAt(f, key.expr)
		if kx == nil {
			return
		}
		ke := &clientExpr{e: e, f: f, c: c, env: inner}
		kj := ke.expr(kx)
		if kt := ke.vt(kx); ke.err == nil && kt != nil && !isString(kt) && !isInt(kt) {
			refuse(key.expr.start, "the key %s is %s: a client component's item key is a string or an int", f.src[key.expr.start:key.expr.end], e.display(kt))
			return
		}
		if ke.err == nil && e.readsState(kx) {
			refuse(key.expr.start, "the key %s reads a state: an item's key is its own", f.src[key.expr.start:key.expr.end])
			return
		}
		if ce.err == nil && ke.err != nil {
			ce.err = ke.err
		}
		if ce.err != nil {
			e.clientRefused(f, c, ce.err)
			return
		}
		fr.kj = kj
		c.keyedList(fr, kj)
		inner.keyJ, inner.keyGo = kj, types.ExprString(kx)
		c.slots = append(c.slots, "")
		c.frames = append(c.frames, fr)
		c.byBlock[n] = fr
		gen := f.genQual(stateGenPath(f.target.pkg))
		id := c.hole(kj)
		key.bind = &stateBind{start: key.expr.start, end: key.expr.end, pieces: append(append([]jsxPiece{{text: gen + "ClientHole(" + strconv.Itoa(id) + ", ", keep: span{-1, -1}}}, e.gotPieces(f, kx)...), jsxPiece{text: ")", keep: span{-1, -1}})}
		if attrNamed(item, "data-vk-key") == nil {
			kid := c.hole(kj)
			item.attrs = append(item.attrs, &jsxAttr{name: "data-vk-key", off: key.off, kind: 'e', expr: key.expr,
				bind: &stateBind{start: key.expr.start, end: key.expr.end, pieces: []jsxPiece{{text: gen + "ClientHole(" + strconv.Itoa(kid) + ", " + types.ExprString(kx) + ")", keep: span{-1, -1}}}}})
		}
		c.itemKeys[key] = true
		walk(n.bodies[0], inner)
		return
	}
	stmt := e.headStmt(f, n.heads[0])
	var conds []string
	var heads []ast.Expr
	for i, h := range n.heads {
		words := strings.Fields(string(f.src[h.start:h.end]))
		if i > 0 && len(words) > 0 && words[0] == "else" && (len(words) == 1 || words[1] != "if") {
			conds = append(conds, "null")
			continue
		}
		is, ok := stmt.(*ast.IfStmt)
		if !ok {
			refuse(h.start, "%s: a client component's frames are if … else and for … range", head)
			return
		}
		if is.Init != nil {
			refuse(f.orig(is.Init.Pos()), "%s declares in its header: a client component's if reads one condition", head)
			return
		}
		if t := ce.vt(is.Cond); t != nil && !isBool(t) {
			refuse(f.orig(is.Cond.Pos()), "%s is %s: a client component's if reads a bool", f.src[f.orig(is.Cond.Pos()):f.orig(is.Cond.End())], e.display(t))
			return
		}
		conds = append(conds, ce.expr(is.Cond))
		heads = append(heads, is.Cond)
		stmt = is.Else
	}
	if ce.err != nil {
		e.clientRefused(f, c, ce.err)
		return
	}
	fr.conds = conds
	for _, x := range heads {
		e.headGets(f, x)
	}
	c.slots = append(c.slots, "")
	c.frames = append(c.frames, fr)
	c.byBlock[n] = fr
	for i, b := range n.bodies {
		for _, k := range flatten(b) {
			if el, ok := k.(*jsxElem); ok && el.comp != nil && !c.reported[el.start] {
				c.reported[el.start] = true
				e.errs.add("E0373", f.at(el.start), "<%s> is the whole of an arm of %s: an arm's elements are the arm's, which the browser swaps whole", el.tag, head).
					help("wrap it in an element: <div><%s …/></div>", el.tag)
			}
			if el, ok := k.(*jsxElem); ok && !el.asset && el.comp == nil && attrNamed(el, "data-vk-br") == nil {
				el.attrs = append(el.attrs, &jsxAttr{name: "data-vk-br", off: el.tagEnd, kind: 's', val: "c" + strconv.Itoa(fr.slot) + "." + strconv.Itoa(i)})
			}
		}
		walk(b, env)
	}
}

// headGets makes the Go of a frame's header read each state in x with
// Get, as the server renders it.
func (e *engine) headGets(f *fileState, x ast.Expr) {
	at := -1
	for _, p := range e.gotPieces(f, x) {
		if p.keep.start >= 0 {
			at = p.keep.end
		} else if at >= 0 {
			f.fixed = append(f.fixed, edit{start: at, end: at, text: p.text})
		}
	}
}

func isBool(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsBoolean != 0
}

// clientItem is a loop body's one element, or nil.
func clientItem(ns []jsxNode) *jsxElem {
	var el *jsxElem
	for _, n := range flatten(ns) {
		switch n := n.(type) {
		case *jsxText:
			if strings.TrimSpace(n.val) == "" {
				continue
			}
		case *jsxElem:
			if el == nil && n.comp == nil && !n.asset && !n.isSlot() && !n.fallback && len(n.parts) == 0 {
				el = n
				continue
			}
		}
		return nil
	}
	return el
}

// hole adds expression j to the program's holes, its id.
func (c *clientComp) hole(j string) int {
	c.holes = append(c.holes, j)
	return len(c.holes) - 1
}

// clientRefused reports err, once.
func (e *engine) clientRefused(f *fileState, c *clientComp, err *bindError) {
	if !c.reported[err.off] {
		c.reported[err.off] = true
		e.errs.add(err.codeOr("E0372"), f.at(err.off), "%s", err.msg).help("%s", err.ladder())
	}
}

var (
	clientHoleLabel  = regexp.MustCompile(`^(?:\w+\.)?ClientHole\((\d+), `)
	clientFrameLabel = regexp.MustCompile(`^(?:\w+\.)?ClientFrame\((\d+), `)
)

// clientVal is what a frame template's value labelled label, its Go text
// text, is to the browser: a hole, a frame, or a value the mount renders.
func (c *clientComp) clientVal(text string) (string, bool) {
	if m := clientHoleLabel.FindStringSubmatch(text); m != nil {
		i, _ := strconv.Atoi(m[1])
		if i < len(c.holes) {
			return `["h",` + c.holes[i] + `]`, true
		}
		return "", false
	}
	if m := clientFrameLabel.FindStringSubmatch(text); m != nil {
		return `["f",` + m[1] + `]`, true
	}
	c.ks = append(c.ks, text)
	return `["k",` + strconv.Itoa(len(c.ks)-1) + `]`, true
}

// frameJSON is frame fr as the program writes it.
func (c *clientComp) frameJSON(fr *clientFrame) string {
	tpl := func(i int) string {
		if i < 0 || fr.tpls == nil || i >= len(fr.tpls) || fr.tpls[i] < 0 || fr.tpls[i] >= len(c.tpls) {
			return "null"
		}
		return `{"tpl":` + strconv.Itoa(fr.tpls[i]) + `,"h":[` + strings.Join(c.tpls[fr.tpls[i]].vals, ",") + `]}`
	}
	str := func(s string) string {
		if s == "" {
			return "null"
		}
		return jsonString(s)
	}
	if fr.loop {
		return `["for",` + fr.list + `,` + str(fr.key) + `,` + str(fr.val) + `,` + tpl(0) + `]`
	}
	arms := make([]string, len(fr.conds))
	for i, cond := range fr.conds {
		arms[i] = `[` + cond + `,` + tpl(i) + `]`
	}
	return `["if",[` + strings.Join(arms, ",") + `]]`
}

// frameBinds binds what a frame's markup holds that isn't a block or an
// element: a spot reading the inputs or env's locals is a hole; one
// reading neither stays the server's, refused when it reads the server.
func (e *engine) frameSpot(f *fileState, c *clientComp, env *clientEnv, sp span, attr bool) *stateBind {
	x := e.exprAt(f, sp)
	if x == nil {
		return nil
	}
	if !e.clientReads(f, c, x) && !e.readsLocal(x, env) {
		if _, err := e.clientSpot(f, c, x); err != nil {
			e.clientRefused(f, c, err)
		}
		return nil
	}
	t, node := e.info.TypeOf(x), e.nodeType(f.target)
	if t != nil && node != nil && (types.AssignableTo(t, node) || types.Identical(t, node)) {
		e.clientRefused(f, c, &bindError{f.orig(x.Pos()), "a client component's frame renders its markup itself; " + strings.TrimPrefix(types.ExprString(x), f.html.recv+".") + " is markup the server renders", "E0373"})
		return nil
	}
	ce := &clientExpr{e: e, f: f, c: c, env: env}
	var j string
	if attr {
		j = ce.expr(x)
		if why := ce.shown(ce.vt(x)); why != "" && ce.err == nil {
			ce.fail(x, "%s is %s, which a client component's attribute can't take: %s", ce.text(x), e.display(ce.vt(x)), why)
		}
		if isFloat(ce.vt(x)) {
			j = `["ftoa",` + j + `]`
		}
	} else {
		j = ce.spot(x)
	}
	if ce.err != nil {
		e.clientRefused(f, c, ce.err)
		return nil
	}
	id := c.hole(j)
	gen := f.genQual(stateGenPath(f.target.pkg))
	b := &stateBind{start: f.orig(x.Pos()), end: f.orig(x.End())}
	b.pieces = append(b.pieces, jsxPiece{text: gen + "ClientHole(" + strconv.Itoa(id) + ", ", keep: span{-1, -1}})
	b.pieces = append(b.pieces, e.gotPieces(f, x)...)
	b.pieces = append(b.pieces, jsxPiece{text: ")", keep: span{-1, -1}})
	return b
}

// frameAttr binds an attribute of an element in a frame.
func (e *engine) frameAttr(f *fileState, c *clientComp, env *clientEnv, el *jsxElem, a *jsxAttr) {
	reads := func(sp span) bool {
		x := e.exprAt(f, sp)
		return x != nil && (e.clientReads(f, c, x) || e.readsLocal(x, env))
	}
	refuse := func(off int, format string, args ...any) {
		if !c.reported[off] {
			c.reported[off] = true
			e.errs.add("E0373", f.at(off), format, args...).help("keep it outside the if or for, or render it from a component without @ui.Client")
		}
	}
	switch {
	case c.itemKeys[a] || a.bind != nil && a.name == "data-vk-key":
	case a.event || a.stmts:
		c.event(a, env) // its reads of the loop's values are read when the event fires (clienteffects.go)
		e.serverReadsInputs(f, c, a)
	case a.ref || a.model || a.name == "bind:value" || a.kind == 'r':
		refuse(a.off, "%s inside a client component's if or for: a form binding is the server's markup", htmlName(a.name))
	case strings.HasPrefix(a.name, "class:") || strings.HasPrefix(a.name, "style:"):
		if a.kind == 'e' && reads(a.expr) {
			refuse(a.expr.start, "%s inside a client component's if or for: switch names with class={ui.Class{…}}", a.name)
		}
	case a.name == "key":
		if a.kind == 'e' && reads(a.expr) {
			refuse(a.expr.start, "key inside a client component's for is the item's own, on its one element")
		}
	case a.kind == 'p':
		for _, pt := range a.parts {
			if pt.expr.end != 0 && reads(pt.expr) {
				refuse(pt.expr.start, "%s reads %s in part of its value: a client component's attribute reads its inputs as its whole value", htmlName(a.name), f.src[pt.expr.start:pt.expr.end])
			}
		}
	case a.name == "style" && a.kind == 'e' && reads(a.expr):
		refuse(a.expr.start, "style inside a client component's if or for is the server's: set a class")
	case a.kind == 'e' && a.bind == nil:
		a.bind = e.frameSpot(f, c, env, a.expr, true)
	}
}

// bindFrameMarkup binds the markup of a frame in env.
func (e *engine) bindFrameMarkup(f *fileState, c *clientComp, ns []jsxNode, env *clientEnv, text string) {
	refuse := func(off int, format string, args ...any) {
		if !c.reported[off] {
			c.reported[off] = true
			e.errs.add("E0373", f.at(off), format, args...).help("keep it outside the if or for, or render it from a component without @ui.Client")
		}
	}
	for _, n := range ns {
		switch n := n.(type) {
		case *jsxHole:
			if n.inner != nil || n.json {
				refuse(n.expr.start, "inside a client component's if or for, a hole is text or an attribute's value")
				continue
			}
			if text != "" {
				if x := e.exprAt(f, n.expr); x != nil && (e.clientReads(f, c, x) || e.readsLocal(x, env)) {
					refuse(n.expr.start, "<%s> reads %s in its text: a client component's spot is an element's child or an attribute's value", text, f.src[n.expr.start:n.expr.end])
				}
				continue
			}
			if n.bind == nil {
				n.bind = e.frameSpot(f, c, env, n.expr, false)
			}
		case *jsxBlock:
			if e.clientHeadReads(f, c, n, env) {
				e.bindFrame(f, c, n, env, func(ns []jsxNode, env *clientEnv) { e.bindFrameMarkup(f, c, ns, env, text) })
				continue
			}
			refuse(n.heads[0].start, "%s inside a client component's if or for reads none of its inputs: compute it outside, or read a prop", strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(string(f.src[n.heads[0].start:n.heads[0].end])), "{")))
		case *jsxElem:
			switch {
			case n.asset:
				continue
			case n.comp != nil:
				if e.clientCompType(f, n.comp) == nil {
					refuse(n.start, "<%s> inside a client component's if or for isn't a client component: the browser makes what a frame shows, and makes only client components (@ui.Client)", n.tag)
					continue
				}
				e.clientFrameComp(f, c, n, env)
				continue
			case len(n.parts) > 0 || n.isSlot() || n.fallback || n.isAwait(f) || n.isSuspense(f):
				refuse(n.start, "<%s> inside a client component's if or for: a frame holds elements, text and holes", n.tag)
				continue
			}
			if !n.frag {
				for _, a := range n.attrs {
					e.frameAttr(f, c, env, n, a)
				}
			}
			inner := text
			if n.tag == "title" || n.tag == "textarea" {
				inner = n.tag
			}
			e.bindFrameMarkup(f, c, n.kids, env, inner)
		}
	}
}

// frameOf is the frame block n is of the tree being written, or nil.
func (w *jsxWriter) frameOf(n *jsxBlock) *clientFrame {
	c := w.t.client
	if c == nil || !c.ready || c.failed {
		return nil
	}
	return c.byBlock[n]
}

// clientCap is a frame's arm being written: the template its markup
// becomes is the arm's.
type clientCap struct {
	fr   *clientFrame
	arm  int
	root bool // the component's own markup (clientin.go)
}

// captured records the template tp of the frame arm cap.
func (w *jsxWriter) captured(cp *clientCap, src string, tp *tmpl) {
	c := w.t.client
	vals := make([]string, len(tp.args))
	if cp.root {
		if c.noRoot != "" {
			return
		}
		k := 0
		for i, a := range tp.args {
			text, ok := a.label, true
			if text != w.mount && !clientFrameLabel.MatchString(text) {
				text, ok = w.labelText(w.expr(a.write))
			}
			if vals[i] = c.rootVal(text, w.mount, ok, &k); vals[i] == "" {
				return
			}
		}
		c.rootTpl, c.rootH = len(c.tpls), vals
		c.tpls = append(c.tpls, clientTpl{src: src, vals: vals})
		return
	}
	for i, a := range tp.args {
		text, ok := a.label, true
		if !clientHoleLabel.MatchString(text) && !clientFrameLabel.MatchString(text) {
			text, ok = w.labelText(w.expr(a.write))
		}
		if slot, in := w.inLabels[a.label]; in {
			vals[i] = `["c",` + strconv.Itoa(slot) + `]`
			continue
		}
		if !ok {
			if w.final {
				w.f.eng.errs.add("E0373", w.f.at(0), "a value inside %s's if or for is too long for the browser to take from the server (%s): give it a name before the markup", c.typ, a.label)
			}
			text = "nil"
		}
		v, _ := c.clientVal(text)
		vals[i] = v
	}
	for len(cp.fr.tpls) <= cp.arm {
		cp.fr.tpls = append(cp.fr.tpls, -1)
	}
	cp.fr.tpls[cp.arm] = len(c.tpls)
	c.tpls = append(c.tpls, clientTpl{src: src, vals: vals})
}

// beginClient readies a write of client tree t: its frames' templates are
// captured again.
func (c *clientComp) beginWrite() {
	c.tpls, c.ks, c.protos = nil, nil, nil
	c.noRoot, c.rootTpl, c.rootH = c.noRootBind, -1, nil
	for _, fr := range c.frames {
		fr.tpls = nil
	}
}

// hasFrames reports whether c's program has frames: its mount is
// written after them, with the values they take from the server.
func (c *clientComp) hasFrames() bool { return c != nil && c.ready && !c.failed && len(c.frames) > 0 }

// tplKey is c's templates, to tell a write that changed them.
func (c *clientComp) tplKey() string {
	var b strings.Builder
	for _, t := range c.tpls {
		b.WriteString(t.src + "\x00" + strings.Join(t.vals, ",") + "\x01")
	}
	b.WriteString(strings.Join(c.ks, "\x02") + "\x03" + strings.Join(c.protos, "\x02") + "\x03" + c.noRoot + "\x03" + strconv.Itoa(c.rootTpl))
	return b.String()
}

var _ = token.NoPos

// keyedList notes a for over a prop keyed by a field of its item, kj its
// key's expression: the program's lk names the prop and the field's path,
// so a live parent's patch of the prop ships keyed steps (§11). A prop
// two ranges key differently has none.
func (c *clientComp) keyedList(fr *clientFrame, kj string) {
	var list []any
	if json.Unmarshal([]byte(fr.list), &list) != nil || len(list) != 2 || list[0] != "p" || fr.val == "" {
		return
	}
	prop, _ := list[1].(string)
	var x any
	if json.Unmarshal([]byte(kj), &x) != nil {
		return
	}
	var path []string
	for {
		a, ok := x.([]any)
		if !ok {
			return
		}
		if len(a) == 2 && a[0] == "l" && a[1] == fr.val {
			break
		}
		k, ok := "", false
		if len(a) == 4 && a[0] == "." {
			k, ok = a[2].(string)
		}
		if !ok {
			return
		}
		path, x = append([]string{k}, path...), a[1]
	}
	if len(path) == 0 {
		return
	}
	if c.listKeys == nil {
		c.listKeys = map[string][]string{}
	}
	if old, ok := c.listKeys[prop]; ok && !slices.Equal(old, path) {
		c.listKeys[prop] = nil
		return
	}
	c.listKeys[prop] = path
}
