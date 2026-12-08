package transpile

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host build's JS command chains and signals (docs/design/host-engine.md,
// "Chains and signals"). An on… attribute holding a chain of ui.JS
// commands — or statements writing the page's signals and calling its
// events — compiles to a js node: the op list the Go backend encodes for
// the same chain, the browser runtime's own, with what only a render knows
// left for the engine (a push's handler, a signal's key). A signal is a
// field the host declared browser-owned (vuka.State in Python): markup
// reads it in text and attributes, which compile to bindings the browser
// keeps up to date, and writes it in on… attributes, with no round trip.
//
// A chain step the host build can't compile — one naming a Go value, a
// push of what isn't an event, a ref no element has — is E0376. A signal
// read where the server renders (an if, a loop, an event's or a
// component's argument, a class) is E0377: the host never sees a signal.
// A write the browser can't run — of state that isn't a signal, or of a
// value reading one — is E0378.

// jsStep is a step of a chain as it is built: an op, or a push whose
// hooks are still open.
type jsStep struct {
	op   hostir.Op
	push *jsPush
	when int // on the end closing a When: 1, or 2 once it has its Else
}

type jsPush struct {
	event   string
	args    []json.RawMessage
	hooks   map[string][]jsStep // before, on_ok, on_error, after
	timeout int64
	keep    bool
}

// chainC compiles one on… attribute's chain.
type chainC struct {
	w      *irWriter
	base   int // the offset in the file of what positions count from, less one
	failed bool
	signal bool // it writes a signal
	pushes bool // it pushes an event
}

func (c *chainC) at(n ast.Node) int { return c.base + int(n.Pos()) - 1 }

func (c *chainC) text(n ast.Node) string {
	return string(c.w.f.src[c.at(n) : c.base+int(n.End())-1])
}

// fail reports E0376 at n, once per chain.
func (c *chainC) fail(n ast.Node, help, format string, args ...any) {
	if c.failed {
		return
	}
	c.failed = true
	e := c.w.errs.add("E0376", c.w.f.at(c.at(n)), "%s can't be compiled for a host build: "+format, append([]any{c.text(n)}, args...)...)
	e.Help = help
}

// jsChain compiles the on… attribute a's value, x, a chain of ui.JS
// commands, to a js node; nil after reporting it.
func (w *irWriter) jsChain(a *jsxAttr, on string, x ast.Expr) *hostir.JS {
	c := &chainC{w: w, base: a.expr.start}
	steps := c.chain(x)
	if c.failed || !c.layoutFits(a) {
		return nil
	}
	return &hostir.JS{On: on, Ops: finish(steps)}
}

// jsWrites compiles an on… attribute's statements — writes of the page's
// signals, calls of its events — to a js node; nil after reporting it.
func (w *irWriter) jsWrites(a *jsxAttr, on string) *hostir.JS {
	text := w.text(a.expr)
	const pre = "package p\nfunc _() {\n"
	f, err := parser.ParseFile(token.NewFileSet(), "", pre+text+"\n}", 0)
	if err != nil {
		w.unfit(a.expr.start, "E0378", "%s={%s} can't be compiled for a host build: its statements don't parse", a.name, strings.TrimSpace(text))
		return nil
	}
	c := &chainC{w: w, base: a.expr.start - len(pre)}
	var steps []jsStep
	for _, st := range f.Decls[0].(*ast.FuncDecl).Body.List {
		s, ok := c.write(st)
		if !ok {
			return nil
		}
		steps = append(steps, s...)
	}
	if !c.layoutFits(a) {
		return nil
	}
	return &hostir.JS{On: on, Ops: finish(steps)}
}

// layoutFits reports whether a layout may hold the chain: one changing the
// page alone, pushing no event and writing no signal.
func (c *chainC) layoutFits(a *jsxAttr) bool {
	if c.w.layout && (c.pushes || c.signal) {
		c.w.unsupported(a.off, "an event binding in a layout, "+a.name+"={…},", "a host layout is stateless in template IR v0: bind the event in the page; a layout's chains change the page alone (ui.JS.Toggle(ui.Ref(\"menu\")))")
		return false
	}
	return true
}

// write is a statement of an on… attribute: a signal's write, or a call of
// an event, a push.
func (c *chainC) write(st ast.Stmt) ([]jsStep, bool) {
	bad := func(n ast.Node, format string, args ...any) ([]jsStep, bool) {
		e := c.w.errs.add("E0378", c.w.f.at(c.at(n)), format, args...)
		e.Help = "write a signal (open = !open, tab = \"env\", n++) or call an event (Save(), Add(item.id)); change server state in the host's handler"
		return nil, false
	}
	switch st := st.(type) {
	case *ast.AssignStmt:
		if len(st.Lhs) != 1 || len(st.Rhs) != 1 {
			return bad(st, "%s can't be compiled for a host build: a write sets one signal", c.text(st))
		}
		sig, ok := c.signalOf(st.Lhs[0], st)
		if !ok {
			return nil, false
		}
		if st.Tok != token.ASSIGN {
			return bad(st, "%s can't be compiled for a host build: a signal is written with =, ++ or --", c.text(st))
		}
		c.signal = true
		if u, ok := ast.Unparen(st.Rhs[0]).(*ast.UnaryExpr); ok && u.Op == token.NOT && c.text(ast.Unparen(u.X)) == c.text(st.Lhs[0]) {
			return []jsStep{{op: hostir.NewOp("state_toggle", "sig", sig)}}, true
		}
		v, ok := c.setValue(st.Rhs[0])
		if !ok {
			return nil, false
		}
		return []jsStep{{op: hostir.NewOp("state_set", "sig", sig, "v", v)}}, true
	case *ast.IncDecStmt:
		sig, ok := c.signalOf(st.X, st)
		if !ok {
			return nil, false
		}
		c.signal = true
		by := 1
		if st.Tok == token.DEC {
			by = -1
		}
		return []jsStep{{op: hostir.NewOp("state_inc", "sig", sig, "by", by)}}, true
	case *ast.ExprStmt:
		call, ok := st.X.(*ast.CallExpr)
		if !ok {
			return bad(st, "%s can't be compiled for a host build: an on… attribute's statements are writes of signals and calls of events", c.text(st))
		}
		if _, ok := ast.Unparen(call.Fun).(*ast.Ident); !ok {
			return bad(st, "%s can't be compiled for a host build: a call among an on… attribute's statements is an event's, Save() or Add(item.id)", c.text(st))
		}
		p, ok := c.pushOf(call.Fun, call.Args, true)
		if !ok {
			return nil, false
		}
		return []jsStep{{push: p}}, true
	}
	return bad(st, "%s can't be compiled for a host build: an on… attribute's statements are writes of signals and calls of events", c.text(st))
}

// signalOf is the signal path x writes, or reports E0378 when x is no
// signal.
func (c *chainC) signalOf(x ast.Expr, st ast.Node) (hostir.Path, bool) {
	p, why := irPath(x)
	if why == "" && c.w.signals[p[0]] && !slices.Contains(c.w.loops, p[0]) {
		return p, true
	}
	c.failed = true
	e := c.w.errs.add("E0378", c.w.f.at(c.at(x)), "%s can't be compiled for a host build: %s isn't a signal, and an on… attribute writes signals alone", c.text(st), c.text(x))
	e.Help = "change server state in the host's handler and send its event: onClick={Toggle()}; or declare the field a signal (vuka.State in Python)"
	if why == "" && len(c.w.signals) > 0 {
		if s := closestName(p[0], c.w.signalNames()); s != "" {
			e.Suggest = s
		}
	}
	return nil, false
}

// setValue is what a signal is set to: a literal or a state path, as an
// operand, never a read of a signal (E0378).
func (c *chainC) setValue(x ast.Expr) (hostir.Operand, bool) {
	if c.w.readsSignal(x) {
		c.failed = true
		e := c.w.errs.add("E0378", c.w.f.at(c.at(x)), "%s can't be compiled for a host build: a signal is set to a literal or a state path, and this reads a signal", c.text(x))
		e.Help = "flip a bool (open = !open), count (n++), or set a value the server rendered (tab = \"env\", tab = item.id)"
		return hostir.Operand{}, false
	}
	return c.operandAt(x, "a signal's value")
}

// operandAt is x, an expression of the chain, as a path or a literal; a
// signal there is E0377.
func (c *chainC) operandAt(x ast.Expr, where string) (hostir.Operand, bool) {
	sp := span{c.at(x), c.base + int(x.End()) - 1}
	var op hostir.Operand
	var ok bool
	if u, isU := ast.Unparen(x).(*ast.UnaryExpr); isU && u.Op == token.AND || isComposite(x) || hasPseudo(x) {
		op, ok = c.w.exprOperand(sp, where) // a struct or a list, built where the chain renders
	} else {
		op, ok = c.w.operand(sp, where)
	}
	if !ok {
		c.failed = true
	}
	return op, ok
}

// chain is the steps of x, a ui.JS chain.
func (c *chainC) chain(x ast.Expr) []jsStep {
	calls, ok := c.calls(x)
	if !ok {
		return nil
	}
	b := &chainB{c: c}
	for _, k := range calls {
		if c.failed {
			return nil
		}
		b.step(k)
	}
	if c.failed {
		return nil
	}
	return b.steps
}

// call is a method call of a chain: its name and its arguments.
type call struct {
	at   ast.Node
	name string
	args []ast.Expr
	dots bool
}

// calls unwinds x, ui.JS.A(…).B(…), into its calls in order.
func (c *chainC) calls(x ast.Expr) ([]call, bool) {
	var out []call
	whole := x
	for {
		x = ast.Unparen(x)
		if isUI(x, "JS") {
			slices.Reverse(out)
			return out, true
		}
		ce, ok := x.(*ast.CallExpr)
		var sel *ast.SelectorExpr
		if ok {
			sel, ok = ce.Fun.(*ast.SelectorExpr)
		}
		if !ok {
			c.fail(whole, "start the chain at ui.JS, onClick={ui.JS.Toggle(ui.Ref(\"menu\"))}, or send an event by its name: onClick={Save()}", "a chain starts at ui.JS and calls its commands")
			return nil, false
		}
		out = append(out, call{at: ce, name: sel.Sel.Name, args: ce.Args, dots: ce.Ellipsis.IsValid()})
		x = sel.X
	}
}

// isUI reports whether x is ui.name.
func isUI(x ast.Expr, name string) bool {
	sel, ok := ast.Unparen(x).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "ui"
}

// uiCall is x as a call of ui.<name>: its name and arguments.
func uiCall(x ast.Expr) (string, []ast.Expr, bool) {
	ce, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok {
		return "", nil, false
	}
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", nil, false
	}
	if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "ui" {
		return "", nil, false
	}
	return sel.Sel.Name, ce.Args, true
}

// chainB builds a chain's steps.
type chainB struct {
	c     *chainC
	steps []jsStep
	on    json.RawMessage // the target of On; nil for This
	onSet bool
}

func (b *chainB) add(name string, kv ...any) {
	b.steps = append(b.steps, jsStep{op: hostir.NewOp(name, kv...)})
}

// to is the "to" argument for target t, none for This, before kv.
func to(t json.RawMessage, kv ...any) []any {
	if t == nil {
		return kv
	}
	return append([]any{"to", t}, kv...)
}

// chainNoTarget are the commands naming no target of their own (a Call's,
// a PushFocus's and a Busy's are On's, or optional).
var chainNoTarget = setOf("PopFocus CopyText Patch PatchReplace Navigate Reload Debounce Throttle Key Prevent Stop Once Confirm If ElseIf Else End When Push Timeout Before Success OnSuccess Error OnError After Then Set On Commands Call PushFocus Busy")

// unsupportedSteps are Commands steps a host build has no form of, and why.
var unsupportedSteps = map[string]string{
	"Into":    "a push's result goes into a target, and a host's event returns its state, no result",
	"Options": "it loads options from a Go method",
	"Closed":  "it follows a component a Call opened",
	"Close":   "it closes a component a Call opened",
}

var hostPushHooks = map[string]string{"Before": "before", "Success": "on_ok", "OnSuccess": "on_ok", "Error": "on_error", "OnError": "on_error", "After": "after"}

func (b *chainB) step(k call) {
	c := b.c
	if k.name == "Optimistic" {
		if len(k.args) > 0 {
			c.fail(k.at, "write Optimistic() alone: the signals the chain writes before a push are its predictions", "Optimistic's effects are a Go component's: it has no host form")
			return
		}
		b.add("optimistic")
		return
	}
	if why, ok := unsupportedSteps[k.name]; ok {
		c.fail(k.at, "", "%s has no host form: %s", k.name, why)
		return
	}
	if k.dots {
		c.fail(k.at, "list the arguments", "a command's arguments are written out, not spread")
		return
	}
	args := k.args
	var t json.RawMessage
	switch {
	case b.onSet:
		t = b.on
	case !chainNoTarget[k.name]:
		if len(args) == 0 {
			c.fail(k.at, "name the element: ui.This, ui.Ref(\"menu\"), ui.Sel(\"#cart\")", "%s takes a target", k.name)
			return
		}
		var ok bool
		if t, ok = b.target(args[0]); !ok {
			return
		}
		args = args[1:]
	}
	n := func(want int) bool {
		if len(args) != want {
			c.fail(k.at, "", "%s takes %d argument(s) here", k.name, want)
			return false
		}
		return true
	}
	switch k.name {
	case "AddClass", "RemoveClass", "ToggleClass":
		names, ok := b.strings(args)
		if !ok {
			return
		}
		var v any = names
		if names == nil {
			v = nil
		}
		b.add(snake(k.name), to(t, "names", v)...)
	case "SetAttr":
		if !n(2) {
			return
		}
		name := b.str(args[0])
		if name == nil || !b.attrName(args[0], *name) {
			return
		}
		v := b.str(args[1])
		if v == nil {
			return
		}
		b.add("set_attr", to(t, "name", *name, "value", *v)...)
	case "RemoveAttr":
		if !n(1) {
			return
		}
		name := b.str(args[0])
		if name == nil || !b.attrName(args[0], *name) {
			return
		}
		b.add("remove_attr", to(t, "name", *name)...)
	case "ToggleAttr":
		if !n(3) {
			return
		}
		vals, ok := b.strings(args)
		if !ok || !b.attrName(args[0], vals[0]) {
			return
		}
		b.add("toggle_attr", to(t, "name", vals[0], "values", vals[1:])...)
	case "Show", "Hide", "Toggle":
		opts, ok := b.showOpts(args)
		if !ok {
			return
		}
		b.add(strings.ToLower(k.name), to(t, opts...)...)
	case "Transition":
		if len(args) < 3 {
			n(3)
			return
		}
		tr, ok := b.strings(args[:3])
		if !ok {
			return
		}
		opts, ok := b.showOpts(args[3:])
		if !ok {
			return
		}
		b.add("transition", to(t, append([]any{"transition", tr}, opts...)...)...)
	case "Remove", "Focus", "FocusFirst", "Copy", "ScrollTo":
		if !n(0) {
			return
		}
		b.add(snake(k.name), to(t)...)
	case "Exec":
		if !n(1) {
			return
		}
		attr := b.str(args[0])
		if attr == nil {
			return
		}
		b.add("exec", to(t, "attr", *attr)...)
	case "Busy":
		var targets []json.RawMessage
		if b.onSet {
			targets = append(targets, t)
		}
		var ms int64
		for _, a := range args {
			if name, oargs, ok := uiCall(a); ok && name == "Timeout" && len(oargs) == 1 {
				d, ok := b.duration(oargs[0])
				if !ok {
					return
				}
				ms = d
				continue
			}
			if b.onSet {
				c.fail(a, "", "On(…).Busy takes ui.Timeout alone")
				return
			}
			tt, ok := b.target(a)
			if !ok {
				return
			}
			targets = append(targets, tt)
		}
		if len(targets) == 0 {
			targets = append(targets, nil)
		}
		for _, tt := range targets {
			kv := to(tt)
			if ms > 0 {
				kv = append(kv, "timeout", ms)
			}
			b.add("busy", kv...)
		}
	case "PushFocus":
		switch {
		case b.onSet:
			if !n(0) {
				return
			}
		case len(args) == 1:
			var ok bool
			if t, ok = b.target(args[0]); !ok {
				return
			}
		case !n(0):
			return
		}
		b.add("push_focus", to(t)...)
	case "PopFocus", "Prevent", "Stop", "Once", "End":
		if !n(0) {
			return
		}
		if k.name == "End" && !b.branch(k, "End") {
			return
		}
		b.add(snake(k.name))
	case "Dispatch":
		if len(args) == 0 {
			n(1)
			return
		}
		ev := b.str(args[0])
		if ev == nil {
			return
		}
		kv := to(t, "event", *ev, "bubbles", true)
		bubbles := len(kv) - 1
		for _, o := range args[1:] {
			name, oargs, ok := uiCall(o)
			switch {
			case ok && name == "NoBubble" && len(oargs) == 0:
				kv[bubbles] = false
			case ok && name == "Detail" && len(oargs) == 1:
				lit, ok := irLiteral(ast.Unparen(oargs[0]))
				if !ok {
					c.fail(oargs[0], "pass a literal, ui.Detail(\"saved\"), or send an event", "an event's detail is a literal")
					return
				}
				kv = append(kv, "detail", lit)
			default:
				c.fail(o, "", "Dispatch takes ui.Detail(literal) and ui.NoBubble()")
				return
			}
		}
		b.add("dispatch", kv...)
	case "CopyText":
		if !n(1) {
			return
		}
		s := b.str(args[0])
		if s == nil {
			return
		}
		b.add("copy_text", "text", *s)
	case "SetValue", "SetText":
		if !n(1) {
			return
		}
		v, ok := b.valueArg(args[0], k.name == "SetValue")
		if !ok {
			return
		}
		key := "value"
		if k.name == "SetText" {
			key = "text"
		}
		b.add(snake(k.name), to(t, key, v)...)
	case "Patch", "PatchReplace", "Navigate":
		if !n(1) {
			return
		}
		s := b.str(args[0])
		if s == nil {
			return
		}
		name := "patch"
		if k.name == "Navigate" {
			name = "navigate"
		}
		kv := []any{"href", *s}
		if k.name == "PatchReplace" {
			kv = append(kv, "replace", true)
		}
		b.add(name, kv...)
	case "Reload":
		switch len(args) {
		case 0:
			b.add("reload")
		case 1:
			if _, lit := irLiteral(ast.Unparen(args[0])); !lit {
				// a region named by an expression: "#" + the id of the tag
				sp := span{b.c.at(args[0]), b.c.base + int(args[0].End()) - 1}
				op, ok := b.c.w.exprOperand(sp, "a region's id")
				if !ok {
					b.c.failed = true
					return
				}
				v, _ := op.MarshalJSON()
				b.add("reload", "sel", json.RawMessage(v))
				return
			}
			s := b.str(args[0])
			if s == nil {
				return
			}
			if id, ok := strings.CutPrefix(*s, "#"); !ok || id == "" || strings.ContainsAny(id, " \t\n\f\r") {
				c.fail(args[0], "name the region by its element's id: ui.JS.Reload(\"#orders\")", "Reload takes one region, an element's id")
				return
			}
			b.add("reload", "sel", *s)
		default:
			n(1)
		}
	case "Debounce", "Throttle":
		if !n(1) {
			return
		}
		ms, ok := b.duration(args[0])
		if !ok {
			return
		}
		b.add(snake(k.name), "ms", ms)
	case "Key":
		keys, ok := b.strings(args)
		if !ok {
			return
		}
		var v any = keys
		if keys == nil {
			v = nil
		}
		b.add("key", "keys", v)
	case "Confirm":
		if len(args) == 0 {
			n(1)
			return
		}
		msg := b.str(args[0])
		if msg == nil {
			return
		}
		kv := []any{"msg", *msg}
		for _, o := range args[1:] {
			if name, oargs, ok := uiCall(o); !ok || name != "NativeConfirm" || len(oargs) != 0 {
				c.fail(o, "", "Confirm takes ui.NativeConfirm()")
				return
			}
			kv = append(kv, "native", true)
		}
		b.add("confirm", kv...)
	case "If", "ElseIf":
		if !n(1) {
			return
		}
		cond, ok := b.cond(args[0])
		if !ok {
			return
		}
		if k.name == "ElseIf" && !b.branch(k, "ElseIf") {
			return
		}
		b.add(snake(k.name), "cond", cond)
	case "Else":
		switch len(args) {
		case 0:
			if !b.branch(k, "Else") {
				return
			}
			b.add("else")
		case 1:
			m := len(b.steps)
			if m == 0 || b.steps[m-1].when != 1 {
				c.fail(k.at, "write Else(chain) right after When(cond, chain), once", "Else(chain) goes right after a When")
				return
			}
			inner := c.sub(args[0])
			if c.failed {
				return
			}
			b.steps = append(b.steps[:m-1], jsStep{op: hostir.NewOp("else")})
			b.steps = append(b.steps, closedSteps(inner)...)
			b.steps = append(b.steps, jsStep{op: hostir.NewOp("end"), when: 2})
		default:
			n(1)
		}
	case "When":
		if !n(2) {
			return
		}
		cond, ok := b.cond(args[0])
		if !ok {
			return
		}
		inner := c.sub(args[1])
		if c.failed {
			return
		}
		b.add("if", "cond", cond)
		b.steps = append(b.steps, closedSteps(inner)...)
		b.steps = append(b.steps, jsStep{op: hostir.NewOp("end"), when: 1})
	case "Then":
		if !n(1) {
			return
		}
		b.steps = append(b.steps, c.sub(args[0])...)
	case "Push":
		if len(args) == 0 {
			c.fail(k.at, "name the event: ui.JS.Push(Save)", "Push takes an event")
			return
		}
		p, ok := c.pushOf(args[0], args[1:], false)
		if !ok {
			return
		}
		b.steps = append(b.steps, jsStep{push: p})
	case "Timeout":
		if !n(1) {
			return
		}
		ms, ok := b.duration(args[0])
		if !ok {
			return
		}
		if p := b.lastPush(k); p != nil {
			p.timeout = ms
		}
	case "Before", "Success", "OnSuccess", "Error", "OnError", "After":
		if !n(1) {
			return
		}
		p := b.lastPush(k)
		if p == nil {
			return
		}
		steps, ok := c.action(args[0])
		if !ok {
			return
		}
		if p.hooks == nil {
			p.hooks = map[string][]jsStep{}
		}
		h := hostPushHooks[k.name]
		p.hooks[h] = append(p.hooks[h], steps...)
	case "Call":
		if len(args) == 0 {
			n(1)
			return
		}
		fn := b.str(args[0])
		if fn == nil {
			return
		}
		if !jsFnName.MatchString(*fn) {
			c.fail(args[0], "name a function of the page's script: ui.JS.Call(\"confetti\")", "Call names a function, or a dotted path of them")
			return
		}
		kv := append([]any{"fn", *fn}, to(t)...)
		if len(args) > 1 {
			var list []json.RawMessage
			for _, a := range args[1:] {
				v, ok := b.argOf(a, "a call's argument")
				if !ok {
					return
				}
				list = append(list, v)
			}
			kv = append(kv, "args", list)
		}
		b.add("call", kv...)
	case "Set":
		if !n(2) {
			return
		}
		sig, ok := c.signalOf(args[0], k.at)
		if !ok {
			return
		}
		v, ok := c.setValue(args[1])
		if !ok {
			return
		}
		c.signal = true
		b.add("state_set", "sig", sig, "v", v)
	case "On":
		if !n(1) {
			return
		}
		var ok bool
		if t, ok = b.target(args[0]); !ok {
			return
		}
		b.on, b.onSet = t, true
	case "Commands":
		if !n(0) {
			return
		}
		b.on, b.onSet = nil, false
	default:
		c.fail(k.at, "a host build's chains take the page's commands: Show, Hide, Toggle, AddClass, SetAttr, Focus, Push, Debounce, If…", "%s is no command of ui.JS a host build compiles", k.name)
	}
}

var jsFnName = regexp.MustCompile(`^[A-Za-z_$][\w$]*(\.[A-Za-z_$][\w$]*)*$`)

// sub is the steps of a chain given as an argument (Then, When, Else, a
// hook), its failures, writes and pushes c's.
func (c *chainC) sub(x ast.Expr) []jsStep {
	in := &chainC{w: c.w, base: c.base}
	steps := in.chain(x)
	c.failed = c.failed || in.failed
	c.signal = c.signal || in.signal
	c.pushes = c.pushes || in.pushes
	return steps
}

// action is a push hook's action: a chain, or an event (Save, Save(x)).
func (c *chainC) action(x ast.Expr) ([]jsStep, bool) {
	switch y := ast.Unparen(x).(type) {
	case *ast.Ident:
		p, ok := c.pushOf(y, nil, false)
		return []jsStep{{push: p}}, ok
	case *ast.CallExpr:
		if id, ok := y.Fun.(*ast.Ident); ok {
			p, ok := c.pushOf(id, y.Args, true)
			return []jsStep{{push: p}}, ok
		}
	}
	steps := c.sub(x)
	return steps, !c.failed
}

// closedSteps is a When's or an Else's chain, its open Ifs ended.
func closedSteps(steps []jsStep) []jsStep {
	open := 0
	for _, s := range steps {
		switch s.op.Name {
		case "if":
			open++
		case "end":
			open--
		}
	}
	out := slices.Clone(steps)
	if n := len(out); n > 0 && out[n-1].when != 0 {
		out[n-1].when = 0
	}
	for ; open > 0; open-- {
		out = append(out, jsStep{op: hostir.NewOp("end")})
	}
	return out
}

// branch reports whether step (ElseIf, Else, End) has an If open to take
// it.
func (b *chainB) branch(k call, step string) bool {
	var open []bool
	for _, s := range b.steps {
		switch s.op.Name {
		case "if":
			open = append(open, false)
		case "else":
			open[len(open)-1] = true
		case "end":
			open = open[:len(open)-1]
		}
	}
	switch {
	case len(open) == 0:
		b.c.fail(k.at, "open the branch with If(cond) first", "%s has no If before it", step)
		return false
	case open[len(open)-1] && step != "End":
		b.c.fail(k.at, "an If has one Else, last", "%s comes after the If's Else", step)
		return false
	}
	return true
}

func (b *chainB) lastPush(k call) *jsPush {
	for i := len(b.steps) - 1; i >= 0; i-- {
		if b.steps[i].push != nil {
			return b.steps[i].push
		}
	}
	b.c.fail(k.at, "write it after the Push it applies to: ui.JS.Push(Save).Timeout(5*time.Second)", "%s applies to a Push, and none comes before it", k.name)
	return nil
}

// pushOf is a push of the event fn names with args: an event of the page,
// its arguments state paths, literals or element reads, its options
// ui.Timeout and ui.KeepOnError. bare is a call written as a statement or
// a hook, Save(x), whose args take no options.
func (c *chainC) pushOf(fn ast.Expr, args []ast.Expr, bare bool) (*jsPush, bool) {
	id, ok := ast.Unparen(fn).(*ast.Ident)
	if !ok {
		c.fail(fn, "push an event of the page by its name: ui.JS.Push(Save), ui.JS.Push(Add, item.id)", "a push names an event of the page")
		return nil, false
	}
	if c.w.signals[id.Name] {
		c.fail(fn, "push an event of the page by its name: ui.JS.Push(Save)", "%s is a signal, not an event", id.Name)
		return nil, false
	}
	c.pushes = true
	p := &jsPush{event: id.Name}
	b := &chainB{c: c}
	for _, a := range args {
		if name, oargs, ok := uiCall(a); ok && !bare {
			switch {
			case name == "Timeout" && len(oargs) == 1:
				ms, ok := b.duration(oargs[0])
				if !ok {
					return nil, false
				}
				p.timeout = ms
				continue
			case name == "KeepOnError" && len(oargs) == 0:
				p.keep = true
				continue
			case name == "Read" || name == "Cache" || name == "Value":
				c.fail(a, "pass the value as an argument: ui.JS.Push(Pick, item.id)", "ui.%s calls a Go method over HTTP, and a host's events go over the page's socket", name)
				return nil, false
			}
		}
		v, ok := b.argOf(a, "an event's argument")
		if !ok {
			return nil, false
		}
		p.args = append(p.args, v)
	}
	return p, true
}

// argOf is an argument read when the event fires or rendered: an element
// read ({"$read": …}), or a state path or literal as an operand.
func (b *chainB) argOf(x ast.Expr, where string) (json.RawMessage, bool) {
	if isRead(x) {
		cond, ok := b.cond(x)
		if !ok {
			return nil, false
		}
		return json.RawMessage(`{"$read":` + string(cond) + `}`), true
	}
	op, ok := b.c.operandAt(x, where)
	if !ok {
		return nil, false
	}
	j, _ := op.MarshalJSON()
	return j, true
}

// valueArg is SetValue's or SetText's value: an element read, a state path
// or a literal (a string; a bool for SetValue).
func (b *chainB) valueArg(x ast.Expr, bools bool) (json.RawMessage, bool) {
	if lit, ok := irLiteral(ast.Unparen(x)); ok {
		var v any
		json.Unmarshal(lit, &v)
		switch v.(type) {
		case string:
		case bool:
			if !bools {
				b.c.fail(x, "pass a string", "SetText takes a string, a state path or a read")
				return nil, false
			}
		default:
			b.c.fail(x, "pass a string: ui.JS.SetText(ui.Ref(\"n\"), \"8\")", "it takes a string, a state path or a read")
			return nil, false
		}
	}
	return b.argOf(x, "a command's value")
}

// isRead reports whether x reads an element: T.Value(), T.Checked(),
// T.Attr(n), …, ui.LoadError, or a join of reads.
func isRead(x ast.Expr) bool {
	if isUI(x, "LoadError") {
		return true
	}
	if name, _, ok := uiCall(x); ok && (name == "All" || name == "Any") {
		return true
	}
	ce, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch sel.Sel.Name {
	case "Value", "Checked", "Attr", "Is", "Exists", "Eq", "Some", "And", "Or", "Not":
		// a method of a target or a read; ui.Value(v) is a push's option
		id, ok := sel.X.(*ast.Ident)
		return !ok || id.Name != "ui"
	}
	return false
}

// target is a command's target: nil for This, else its JSON.
func (b *chainB) target(x ast.Expr) (json.RawMessage, bool) {
	c := b.c
	bad := func() (json.RawMessage, bool) {
		c.fail(x, "ui.This, ui.Ref(\"menu\"), ui.Sel(\"#cart\"), ui.Closest(\"li\"), ui.Inner(\".x\"), ui.GetAttr(\"name\", \"q\") or a selector \"#cart\"", "a target is an element the browser finds")
		return nil, false
	}
	if isUI(x, "This") {
		return nil, true
	}
	if lit, ok := irLiteral(ast.Unparen(x)); ok {
		var s string
		if json.Unmarshal(lit, &s) != nil {
			return bad()
		}
		if s == "" {
			return nil, true
		}
		return jsonOf(map[string]string{"sel": s}), true
	}
	if ce, ok := ast.Unparen(x).(*ast.CallExpr); ok {
		if sel, ok := ce.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Page" && len(ce.Args) == 0 {
			if name, _, ok := uiCall(sel.X); ok && name == "GetAttr" {
				spec, ok := b.attrSpec(sel.X)
				if !ok {
					return nil, false
				}
				spec.page = true
				return spec.json(), true
			}
			c.fail(x, "", "Page widens a ui.GetAttr target alone")
			return nil, false
		}
	}
	name, args, ok := uiCall(x)
	if !ok {
		return bad()
	}
	switch name {
	case "Ref", "Sel":
		strs, ok := b.strings(args)
		if !ok {
			return nil, false
		}
		if len(strs) == 0 {
			c.fail(x, "", "ui.%s takes a name", name)
			return nil, false
		}
		key := strings.ToLower(name)
		if name == "Ref" {
			for _, s := range strs {
				c.w.refUses = append(c.w.refUses, refUse{name: s, off: c.at(x)})
			}
		}
		if name == "Sel" && len(strs) == 1 && strs[0] == "" {
			return nil, true
		}
		if len(strs) == 1 {
			return jsonOf(map[string]string{key: strs[0]}), true
		}
		return jsonOf(map[string][]string{key: strs}), true
	case "Closest", "Inner":
		if len(args) != 1 {
			return bad()
		}
		s := b.str(args[0])
		if s == nil {
			return nil, false
		}
		return jsonOf(map[string]string{strings.ToLower(name): *s}), true
	case "GetAttr":
		spec, ok := b.attrSpec(x)
		if !ok {
			return nil, false
		}
		return spec.json(), true
	}
	return bad()
}

type attrSpecB struct {
	name string
	is   []any
	page bool
}

func (s attrSpecB) json() json.RawMessage {
	var b strings.Builder
	b.WriteString(`{"attr":{"name":`)
	b.Write(jsonOf(s.name))
	if len(s.is) > 0 {
		b.WriteString(`,"is":`)
		b.Write(jsonOf(s.is))
	}
	if s.page {
		b.WriteString(`,"page":true`)
	}
	b.WriteString("}}")
	return json.RawMessage(b.String())
}

// attrSpec is a ui.GetAttr(name, values…) target.
func (b *chainB) attrSpec(x ast.Expr) (attrSpecB, bool) {
	_, args, _ := uiCall(x)
	if len(args) == 0 {
		b.c.fail(x, "", "ui.GetAttr takes an attribute's name")
		return attrSpecB{}, false
	}
	name := b.str(args[0])
	if name == nil {
		return attrSpecB{}, false
	}
	if *name == "" || strings.ContainsAny(*name, " \t\n\f\r\"'>/=\x00") {
		b.c.fail(args[0], "", "%q isn't an attribute's name", *name)
		return attrSpecB{}, false
	}
	spec := attrSpecB{name: *name}
	for _, a := range args[1:] {
		if m, margs, ok := uiCall(a); ok && (m == "Prefix" || m == "Suffix" || m == "Contains" || m == "Word") && len(margs) == 1 {
			s := b.str(margs[0])
			if s == nil {
				return attrSpecB{}, false
			}
			if *s == "" {
				b.c.fail(a, "", "ui.%s(\"\") matches no value", m)
				return attrSpecB{}, false
			}
			spec.is = append(spec.is, map[string]string{strings.ToLower(m): *s})
			continue
		}
		s := b.str(a)
		if s == nil {
			return attrSpecB{}, false
		}
		spec.is = append(spec.is, *s)
	}
	return spec, true
}

// jsonOf is v's JSON, compact, markup's < > & as they are.
func jsonOf(v any) json.RawMessage {
	o := hostir.Literal(v)
	return o.Lit
}

// cnd is a condition as it is built: a read of a target, or a join.
type cnd struct {
	op   string // "and", "or", "not"; "" for a read
	of   []cnd
	to   json.RawMessage
	key  string
	val  any
	some bool
}

func (k cnd) json() json.RawMessage {
	switch k.op {
	case "and", "or":
		parts := []string{}
		for _, o := range k.of {
			parts = append(parts, string(o.json()))
		}
		return json.RawMessage(`{"` + k.op + `":[` + strings.Join(parts, ",") + `]}`)
	case "not":
		return json.RawMessage(`{"not":` + string(k.of[0].json()) + `}`)
	}
	var b strings.Builder
	b.WriteByte('{')
	if k.to != nil {
		b.WriteString(`"to":`)
		b.Write(k.to)
		b.WriteByte(',')
	}
	b.Write(jsonOf(k.key))
	b.WriteByte(':')
	b.Write(jsonOf(k.val))
	if k.some {
		b.WriteString(`,"some":true`)
	}
	b.WriteByte('}')
	return json.RawMessage(b.String())
}

func joinCnd(op string, ks ...cnd) cnd {
	j := cnd{op: op, of: []cnd{}}
	for _, k := range ks {
		if k.op == op {
			j.of = append(j.of, k.of...)
		} else {
			j.of = append(j.of, k)
		}
	}
	return j
}

// cond is a condition's JSON: reads of targets the browser makes when the
// step runs, joined.
func (b *chainB) cond(x ast.Expr) (json.RawMessage, bool) {
	k, ok := b.cnd(x)
	if !ok {
		return nil, false
	}
	return k.json(), true
}

func (b *chainB) cnd(x ast.Expr) (cnd, bool) {
	c := b.c
	bad := func() (cnd, bool) {
		c.fail(x, "read an element: ui.Ref(\"agree\").Checked(), ui.Sel(\"#q\").Value().Eq(\"a\"), ui.This.Is(\".open\")", "a condition reads elements when the step runs")
		return cnd{}, false
	}
	x = ast.Unparen(x)
	if isUI(x, "LoadError") {
		return cnd{key: "error", val: true}, true
	}
	if name, args, ok := uiCall(x); ok && (name == "All" || name == "Any") {
		var ks []cnd
		for _, a := range args {
			k, ok := b.cnd(a)
			if !ok {
				return cnd{}, false
			}
			ks = append(ks, k)
		}
		op := "and"
		if name == "Any" {
			op = "or"
		}
		return joinCnd(op, ks...), true
	}
	ce, ok := x.(*ast.CallExpr)
	if !ok {
		return bad()
	}
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	if !ok {
		return bad()
	}
	recv := sel.X
	switch m := sel.Sel.Name; m {
	case "Checked", "Value", "Exists", "Attr", "Is":
		t, ok := b.target(recv)
		if !ok {
			return cnd{}, false
		}
		switch m {
		case "Checked", "Value", "Exists":
			if len(ce.Args) != 0 {
				return bad()
			}
			return cnd{to: t, key: strings.ToLower(m), val: true}, true
		}
		if len(ce.Args) != 1 {
			return bad()
		}
		s := b.str(ce.Args[0])
		if s == nil {
			return cnd{}, false
		}
		return cnd{to: t, key: strings.ToLower(m), val: *s}, true
	case "Eq":
		k, ok := b.cnd(recv)
		if !ok {
			return cnd{}, false
		}
		if k.op != "" || k.key != "value" || len(ce.Args) != 1 {
			return bad()
		}
		s := b.str(ce.Args[0])
		if s == nil {
			return cnd{}, false
		}
		k.key, k.val = "value_eq", *s
		return k, true
	case "Some":
		k, ok := b.cnd(recv)
		if !ok {
			return cnd{}, false
		}
		if k.op != "" || len(ce.Args) != 0 {
			c.fail(x, "", "Some applies to a read of a target, not to a joined condition")
			return cnd{}, false
		}
		k.some = true
		return k, true
	case "And", "Or":
		k, ok := b.cnd(recv)
		if !ok {
			return cnd{}, false
		}
		ks := []cnd{k}
		for _, a := range ce.Args {
			k, ok := b.cnd(a)
			if !ok {
				return cnd{}, false
			}
			ks = append(ks, k)
		}
		return joinCnd(strings.ToLower(m), ks...), true
	case "Not":
		k, ok := b.cnd(recv)
		if !ok || len(ce.Args) != 0 {
			return bad()
		}
		return cnd{op: "not", of: []cnd{k}}, true
	}
	return bad()
}

// str is x as a string literal; nil after reporting it.
func (b *chainB) str(x ast.Expr) *string {
	if lit, ok := irLiteral(ast.Unparen(x)); ok {
		var s string
		if json.Unmarshal(lit, &s) == nil {
			return &s
		}
	}
	b.c.fail(x, "write the text as a literal: \"open\"", "a command's text is a string literal")
	return nil
}

func (b *chainB) strings(xs []ast.Expr) ([]string, bool) {
	var out []string
	for _, x := range xs {
		s := b.str(x)
		if s == nil {
			return nil, false
		}
		out = append(out, *s)
	}
	return out, true
}

// attrName reports whether a command may change the attribute name: not
// an event handler's, nor srcdoc.
func (b *chainB) attrName(x ast.Expr, name string) bool {
	if name == "" || strings.ContainsAny(name, " \t\n\f\r\"'>/=\x00") {
		b.c.fail(x, "", "%q isn't an attribute's name", name)
		return false
	}
	if l := strings.ToLower(name); strings.HasPrefix(l, "on") || l == "srcdoc" {
		b.c.fail(x, "bind the event with an on… attribute of the element", "commands don't set event handler attributes or srcdoc")
		return false
	}
	return true
}

// showOpts are Show's, Hide's and Toggle's options: ui.Display(v),
// ui.Transition(during, from, to), ui.Time(d).
func (b *chainB) showOpts(xs []ast.Expr) ([]any, bool) {
	var out []any
	for _, x := range xs {
		name, args, ok := uiCall(x)
		switch {
		case ok && name == "Display" && len(args) == 1:
			s := b.str(args[0])
			if s == nil {
				return nil, false
			}
			out = append(out, "display", *s)
		case ok && name == "Transition" && len(args) == 3:
			tr, ok := b.strings(args)
			if !ok {
				return nil, false
			}
			out = append(out, "transition", tr)
		case ok && name == "Time" && len(args) == 1:
			ms, ok := b.duration(args[0])
			if !ok {
				return nil, false
			}
			out = append(out, "time", ms)
		default:
			b.c.fail(x, "", "Show, Hide and Toggle take ui.Display, ui.Transition and ui.Time")
			return nil, false
		}
	}
	return out, true
}

// duration is x, a constant time.Duration (300 * time.Millisecond), in
// milliseconds.
func (b *chainB) duration(x ast.Expr) (int64, bool) {
	ns, ok := durationNS(x)
	if !ok {
		b.c.fail(x, "write a constant duration: 300 * time.Millisecond, time.Second", "a duration is a constant")
		return 0, false
	}
	return ns / 1e6, true
}

var timeUnits = map[string]int64{"Nanosecond": 1, "Microsecond": 1e3, "Millisecond": 1e6, "Second": 1e9, "Minute": 60e9, "Hour": 3600e9}

func durationNS(x ast.Expr) (int64, bool) {
	switch x := ast.Unparen(x).(type) {
	case *ast.BasicLit:
		if x.Kind != token.INT {
			return 0, false
		}
		n, err := strconv.ParseInt(strings.ReplaceAll(x.Value, "_", ""), 0, 64)
		return n, err == nil
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok && id.Name == "time" {
			n, ok := timeUnits[x.Sel.Name]
			return n, ok
		}
	case *ast.BinaryExpr:
		l, ok1 := durationNS(x.X)
		r, ok2 := durationNS(x.Y)
		if !ok1 || !ok2 {
			return 0, false
		}
		switch x.Op {
		case token.MUL:
			return l * r, true
		case token.ADD:
			return l + r, true
		case token.SUB:
			return l - r, true
		}
	}
	return 0, false
}

// snake is a Go command name as its op's: AddClass → add_class.
func snake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if 'A' <= r && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// finish is the chain's ops, each push with its hooks.
func finish(steps []jsStep) []hostir.Op {
	out := make([]hostir.Op, 0, len(steps))
	for _, s := range steps {
		if s.push == nil {
			out = append(out, s.op)
			continue
		}
		p := s.push
		kv := []any{"event", p.event}
		if len(p.args) > 0 {
			kv = append(kv, "args", p.args)
		}
		for _, h := range []string{"before", "on_ok", "on_error", "after"} {
			if hs, ok := p.hooks[h]; ok {
				kv = append(kv, h, finish(hs))
			}
		}
		if p.timeout > 0 {
			kv = append(kv, "timeout", p.timeout)
		}
		if p.keep {
			kv = append(kv, "keep", true)
		}
		out = append(out, hostir.NewOp("push", kv...))
	}
	return out
}

// refUse is a chain's ui.Ref naming a ref, checked against the template's
// ref attributes once it is written.
type refUse struct {
	name string
	off  int
}

// checkRefs reports each ui.Ref naming a ref no element of the template
// has (E0376).
func (w *irWriter) checkRefs() {
	var names []string
	for n := range w.refs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, u := range w.refUses {
		if w.refs[u.name] {
			continue
		}
		e := w.errs.add("E0376", w.f.at(u.off), "ui.Ref(%q) can't be compiled for a host build: no element of the template has ref=%q", u.name, u.name)
		if s := closestName(u.name, names); s != "" {
			e.Suggest = s
		} else {
			e.Help = "mark the element: <ul ref=\"" + u.name + "\">…</ul>"
		}
	}
}

func (w *irWriter) signalNames() []string {
	out := make([]string, 0, len(w.signals))
	for n := range w.signals {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// readsSignal reports whether x reads a signal of the page: a name, or a
// path's first segment, that is one and no loop binds.
func (w *irWriter) readsSignal(x ast.Expr) bool {
	if len(w.signals) == 0 {
		return false
	}
	found := false
	is := func(id *ast.Ident) bool { return w.signals[id.Name] && !slices.Contains(w.loops, id.Name) }
	ast.Inspect(x, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			ast.Inspect(n.X, func(m ast.Node) bool {
				if id, ok := m.(*ast.Ident); ok && is(id) {
					found = true
				}
				return !found
			})
			return false
		case *ast.Ident:
			found = found || is(n)
		}
		return !found
	})
	return found
}

// bindExpr is x, an expression reading signals, as a binding's: the
// operations the browser evaluates, its other reads state paths or
// literals. E0318 for what the browser can't run.
func (w *irWriter) bindExpr(s span, x ast.Expr) (hostir.Expr, bool) {
	at := func(n ast.Node) int { return s.start + int(n.Pos()) - 1 }
	var walk func(x ast.Expr) (hostir.Expr, bool)
	walk = func(x ast.Expr) (hostir.Expr, bool) {
		x = ast.Unparen(x)
		if lit, ok := irLiteral(x); ok {
			return hostir.Expr{Lit: lit}, true
		}
		switch y := x.(type) {
		case *ast.UnaryExpr:
			op := map[token.Token]string{token.NOT: "!", token.SUB: "neg"}[y.Op]
			if op == "" {
				break
			}
			a, ok := walk(y.X)
			return hostir.Expr{Op: op, Args: []hostir.Expr{a}}, ok
		case *ast.BinaryExpr:
			op := y.Op.String()
			if n, ok := hostir.ExprOps[op]; !ok || n != 2 {
				break
			}
			l, ok := walk(y.X)
			if !ok {
				return hostir.Expr{}, false
			}
			r, ok := walk(y.Y)
			return hostir.Expr{Op: op, Args: []hostir.Expr{l, r}}, ok
		case *ast.CallExpr:
			if id, ok := y.Fun.(*ast.Ident); ok && id.Name == "len" && len(y.Args) == 1 {
				a, ok := walk(y.Args[0])
				return hostir.Expr{Op: "len", Args: []hostir.Expr{a}}, ok
			}
		}
		p, why := irPath(x)
		if why != "" {
			e := w.unfit(at(x), "E0318", "{%s} can't be compiled for a host build: an expression reading a signal runs in the browser, which takes state paths, literals, !, -, &&, ||, comparisons, +, - and len, and this is %s", w.text(span{at(x), s.start + int(x.End()) - 1}), why)
			e.Help = "compute the value in the host and keep it in the state, or read the signal as it is"
			return hostir.Expr{}, false
		}
		if w.signals[p[0]] && !slices.Contains(w.loops, p[0]) {
			return hostir.Expr{Sig: p}, true
		}
		if !w.read(at(x), p, "") {
			return hostir.Expr{}, false
		}
		return hostir.Expr{P: p}, true
	}
	return walk(x)
}

// signalRead reports a signal read where the server renders: E0377.
func (w *irWriter) signalRead(off int, name, where, help string) {
	e := w.errs.add("E0377", w.f.at(off), "%s is a signal, which the browser keeps: %s can't read it, as the server renders it and the host never sees a signal", name, where)
	if help == "" {
		help = "read the signal in text, {" + name + "}, or in an attribute, hidden={!" + name + "}; keep what the server needs in a plain field"
	}
	e.Help = help
}

// serverPath reports whether p, read where the server renders (where),
// reads no signal: E0377 when it does.
func (w *irWriter) serverPath(off int, p hostir.Path, where string) bool {
	if !w.signals[p[0]] || slices.Contains(w.loops, p[0]) {
		return true
	}
	help := ""
	switch where {
	case "a class":
		help = "toggle the class in the browser with a chain, onClick={ui.JS.ToggleClass(ui.Ref(\"panel\"), \"open\")}, or bind another attribute: hidden={!" + p[0] + "}"
	case "an if's condition":
		help = "show or hide the markup with an attribute reading the signal: <div hidden={!" + p[0] + "}>…</div>"
	}
	w.signalRead(off, p[0], where, help)
	return false
}

// signalAttr writes an attribute of text with holes, title="Hi {name}",
// reading a signal, as a binding concatenating its parts; false when it
// reads none.
func (w *irWriter) signalAttr(b *irBuilder, name string, a *jsxAttr) bool {
	reads := false
	exprs := make([]ast.Expr, len(a.parts))
	for i, pt := range a.parts {
		if pt.expr.end == 0 {
			continue
		}
		x, err := parser.ParseExpr(w.text(pt.expr))
		if err != nil {
			return false
		}
		exprs[i] = x
		reads = reads || w.readsSignal(x)
	}
	if !reads {
		return false
	}
	var x hostir.Expr // "" + …: text, whatever the parts are
	for i, pt := range a.parts {
		var part hostir.Expr
		if pt.expr.end == 0 {
			if pt.text == "" {
				continue
			}
			part = hostir.Expr{Lit: jsonOf(pt.text)}
		} else {
			var ok bool
			if part, ok = w.bindExpr(pt.expr, exprs[i]); !ok {
				return true
			}
		}
		switch {
		case x.Op == "" && x.Lit == nil && part.Lit != nil:
			x = part // a text literal starts it
		case x.Op == "" && x.Lit == nil:
			x = hostir.Expr{Op: "+", Args: []hostir.Expr{{Lit: json.RawMessage(`""`)}, part}}
		default:
			x = hostir.Expr{Op: "+", Args: []hostir.Expr{x, part}}
		}
	}
	b.dyn(&hostir.BindAttr{Name: name, X: x})
	return true
}

func isComposite(x ast.Expr) bool {
	_, ok := ast.Unparen(x).(*ast.CompositeLit)
	return ok
}
