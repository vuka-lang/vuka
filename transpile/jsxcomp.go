package transpile

import (
	"bytes"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
)

const templPath = "github.com/a-h/templ"

// jsxComp is a component tag, <UserCard user={u} admin />: a call of the Go
// function it names, decided once that function's type is known. Until then
// the tag lowers to a placeholder that type-checks its expressions in place.
type jsxComp struct {
	el         *jsxElem
	target     *jsxTarget
	resolved   bool
	dead       bool
	fail       string
	props      string     // the props struct literal's type; "" when attributes are parameters
	propsTyp   types.Type // the props struct's, until written
	args       []*compArg // in the call's order
	try        bool       // the function returns (Node, error)
	withKids   bool       // children go through the target's WithChildren
	ctx        types.Type // the context.Context a function component takes first: the call is in the target's Ctx
	ctxText    string     // its type's text
	ctxWrap    bool       // the call is in ui.Ctx: its expressions read the context it renders in
	ctxWrapTyp string     // context.Context's text, for it
	kidsCtx    bool       // its children read ctx: they are in ui.Ctx, reading the context it renders them in
	inOrder    bool       // its expressions are in the call's order
	closure    []*compArg // when bound out of order: the arguments taken by a function literal, in source order
	closureTyp []string
	stateful   bool          // a struct whose pointer is the target's Stateful: ui.Component(site, key, &T{…})
	structComp bool          // a struct with a Render() Node method: T{…}.Render()
	nodeComp   bool          // a struct component that is a Node, with its markup its View: T{…}
	rest       []jsxNode     // the children but the slots, when there are slots
	pre        []jsxNode     // and the children's statements, run before the slots read them
	ptrRender  bool          // whose Render takes a pointer: (&T{…}).Render()
	key        *compArg      // its key attribute
	urlKey     *compArg      // a stateful component's urlKey attribute: ui.URLKey(urlKey, …)
	targText   string        // inferred type arguments for a generic stateful literal, e.g. "[int]"; "" otherwise
	missing    []string      // the parameters no attribute sets, but those a Node fills
	unfilled   []string      // the fields tagged vuka:"required" nothing sets
	elem       bool          // a repeated slot's element: its struct's fields bound like a tag's
	methods    []*methodProp // a stateful tag's func props set to method values
	lazy       *jsxAttr      // a lazy attribute no field takes: the children go in a ui.Lazy shown by show (lazyattr.go)
	lazyShow   *compArg      // the show attribute it follows
	lazyLoad   *jsxElem      // a <slot:loading> no field takes: the ui.Lazy's Loading

	failCode diag.Code // the code of the error binding its attributes failed with, when not E0106
	asChild  bool      // the tag is asChild: ui.AsChild(…) around it (aschild.go)

	clientSlot int      // a nested client component's (client.go): its props' slot of the outer's program, +1; -1 none, 0 not yet seen
	clientIn   []string // inside a frame of the outer: the Go of the keys of the rows around it, outermost first (non-nil)

	// Defaults (defaults.go).
	autoID      bool     // a ui.AutoID prop is its ui.NewAutoID(ctx): the call is in ui.Ctx
	badDefaults []string // the defaults of another package's props that can't be (E0136)

	// UI islands (Phase 1): a <ui.Island> wrapper lowered to ui.Mount.
	island                        bool      // this comp is a <ui.Island> wrapper
	consumed                      bool      // a tag a <ui.Island> absorbs (its <ui.Template>s and body): not resolved or emitted on its own
	bodyTag                       span      // the island body component's type-name span (kept in the direct form)
	islandStrat                   string    // the strategy constructor: Load/Idle/Visible/Media/ClientOnly/SSR; "" = none
	strat                         *jsxAttr  // the client:*/server:defer attribute, for its value
	islandArgTyp                  []string  // closure-mode param type text, one per args entry
	slotKids                      []jsxNode // the body's children → ui.Slot (when any)
	fallbackKids                  []jsxNode // the <ui.Template fallback>'s children → ui.Fallback (when present)
	hasSlot                       bool
	hasFallback                   bool
	islandEmits                   []islandEmit // on<Emit> handler attributes → ui.Emit(name, handler)
	islandFuncs                   []islandProp // function props → ui.Callback(prop, fn)
	islandStates                  []islandProp // state props → ui.StateProp(prop, state)
	islandOnce                    bool         // once → ui.Once()
	islandFuncTyp, islandStateTyp []string     // their closure-mode parameter types
}

// islandEmit is one on<Emit> binding on an island body tag: the emit name
// (the attribute name minus the leading "on", first letter lower-cased) and the
// handler expression attribute, emitted verbatim as ui.Emit's handler arg.
type islandEmit struct {
	name string
	attr *jsxAttr
}

// nestStep is an embedded struct field a promoted field is reached through.
type nestStep struct {
	name string
	typ  types.Type // the embedded field's type, a pointer's element
	ptr  bool
	text string
}

// compArg is one argument of a component call.
type compArg struct {
	key   string    // "Field: " for a props struct
	attr  *jsxAttr  // the value of an attribute
	kids  bool      // the children, as a Fragment
	nodes []jsxNode // a slot's children
	at    int       // a slot's offset
	zero  bool      // the parameter is left out
	text  string    // its zero value
	name  string    // the function literal's parameter, in the closure form
	typ   types.Type
	nest  []nestStep // the embedded fields a promoted props field is in
	wrap  string     // a function the value is passed through: an island's ui.Ptr[T]
	conv  string     // a conversion of the value: an island's number prop takes any Go number

	slot     bool             // filled by a <slot:x>
	fn       *types.Signature // a scoped slot's: its content is the function's body
	lets     []letVar         // the names the function's parameters take
	params   []string         // the function's parameter types, written
	elems    []*slotElem      // a repeated slot's elements, in order
	sliceTyp string           // their slice's type, written
	nodeText bool             // a quoted attribute setting a Node: ui.Text("…")

	dflt  bool         // the prop's default, text: the tag leaves it out (defaults.go)
	def   *propDefault // and that default
	orDef *propDefault // name?={v}: the default v stands aside for when zero
	or    string       // and the call taking v and it: "cmp.Or[T]"

	fall       bool       // the props' Fallthrough: ui.Fallthrough{extra…} (forward.go)
	bindVal    bool       // a bind:value passed on to the forward element: its ui.BindValue
	asChild    bool       // the tag's asChild child, in nodes: ui.AsChildAttr(child) (aschild.go)
	templAttrs bool       // the props' Attributes: ui.TemplAttrs(ctx, its value, extra…)
	uiAttrs    bool       // the props' Attrs ([]ui.Attr): its value with extra appended
	extra      []*compArg // the tag's attributes that aren't fields, for TemplAttrs or Attrs
}

// slotElem is one element of a repeated slot: a struct literal of the
// fields its attributes, slots and content set.
type slotElem struct {
	el       *jsxElem
	args     []*compArg
	unfilled []string
}

// tagName writes a component tag's name: kept (copied, when it is
// written out of the source's order), or, for a <form for>, the target's
// FormElement in the tag's place, so that it resolves as <ui.FormElement>.
func (w *jsxWriter) tagName(el *jsxElem, tag span, copied bool) {
	switch {
	case el.formFor:
		w.keep(span{tag.start, tag.start})
		w.gen(w.q + "FormElement")
		w.keep(span{tag.end, tag.end})
	case copied:
		w.copy(tag)
	default:
		w.keep(tag)
	}
}

func (w *jsxWriter) comp(c *jsxComp) {
	if c.island {
		w.island(c)
		return
	}
	el, q := c.el, w.q
	tag := span{el.start + 1, el.tagEnd}
	if !c.resolved {
		w.gen(q + "Fragment(" + q + "Child(")
		w.tagName(el, tag, false)
		w.gen("), ")
		for _, a := range el.attrs {
			if a.kind == 'e' {
				w.gen(q + "Child(")
				if a.stmts {
					w.attrValue(a)
				} else {
					w.keep(a.expr)
				}
				w.gen("), ")
			}
		}
		switch {
		case hasLets(el.kids):
			w.looseKids(el.kids)
		case len(el.kids) > 0:
			w.piece(el.kids)
		}
		w.gen(")")
		return
	}
	for _, n := range c.pre {
		w.block(n.(*jsxBlock))
	}
	switch {
	case c.clientSlot > 0 && c.clientIn != nil:
		scope := "nil"
		if cc := w.t.client; cc != nil && cc.scopeVar != "" {
			scope = cc.scopeVar
		}
		q := w.f.genQual(stateGenPath(w.f.target.pkg))
		w.gen(q + "ClientIn(" + scope + ", " + strconv.Itoa(c.clientSlot-1) + ", ")
		w.inSlot = c.clientSlot
		at := len(w.out.p)
		defer func() {
			if cc := w.t.client; cc != nil {
				text, ok := w.labelText(w.out.p[at:])
				cc.proto(w, c.clientSlot-1, text, ok)
			}
			for _, k := range c.clientIn {
				w.gen(", " + k)
			}
			w.gen(")")
		}()
	case c.clientSlot > 0:
		w.gen(w.f.genQual(stateGenPath(w.f.target.pkg)) + "ClientChild(" + strconv.Itoa(c.clientSlot-1) + ", ")
		defer w.gen(")")
	}
	var value func(a *compArg, named bool)
	value = func(a *compArg, named bool) {
		if named && a.or != "" {
			// name?={v} on a prop with a default: cmp.Or[T](v, default)
			or := a.or
			a.or = ""
			w.gen(or + "(")
			value(a, named)
			w.gen(", " + a.orDef.text + ")")
			a.or = or
			return
		}
		switch {
		case a.templAttrs:
			w.gen(q + "TemplAttrs(ctx, ")
			switch {
			case named && a.name != "":
				w.gen(a.name)
			case a.attr != nil:
				w.attrValue(a.attr)
			default:
				w.gen("nil")
			}
			for _, x := range a.extra {
				w.gen(", " + q + "Attr{Name: " + strconv.Quote(passName(x.attr)) + ", Value: ")
				w.omitWrap(x.attr, func() { value(x, false) })
				w.gen("}")
			}
			w.gen(")")
		case a.fall:
			w.gen(q + "Fallthrough{")
			for _, x := range a.extra {
				if x.asChild {
					w.gen(q + "AsChildAttr(")
					w.piece(x.nodes)
					w.gen("), ")
					continue
				}
				w.gen(q + "Attr{Name: " + strconv.Quote(passName(x.attr)) + ", Value: ")
				if x.bindVal {
					w.bindValue(x.attr)
				} else {
					w.omitWrap(x.attr, func() { value(x, false) })
				}
				w.gen("}, ")
			}
			w.gen("}")
		case a.uiAttrs:
			if named && a.name != "" || a.attr != nil {
				w.gen("append(")
				if named && a.name != "" {
					w.gen(a.name)
				} else {
					w.attrValue(a.attr)
				}
				w.gen(", ")
			} else {
				w.gen("[]" + q + "Attr{")
			}
			for _, x := range a.extra {
				w.gen(q + "Attr{Name: " + strconv.Quote(passName(x.attr)) + ", Value: ")
				w.omitWrap(x.attr, func() { value(x, false) })
				w.gen("}, ")
			}
			if named && a.name != "" || a.attr != nil {
				w.gen(")")
			} else {
				w.gen("}")
			}
		case named && a.name != "":
			w.gen(a.name)
		case a.nodeText:
			w.gen(q + "Text(" + strconv.Quote(a.attr.val) + ")")
		case a.attr != nil:
			w.attrValue(a.attr)
		case a.fn != nil:
			w.slotFunc(a.lets, a.params, func() {
				if hasContent(a.nodes) {
					w.piece(a.nodes)
				} else {
					w.gen("nil")
				}
			})
		case a.elems != nil:
			w.gen(a.sliceTyp + "{")
			for _, el := range a.elems {
				w.gen("{")
				w.fieldArgs(el.args, value)
				w.gen("}, ")
			}
			w.gen("}")
		case a.kids:
			if c.kidsCtx {
				w.gen(q + "Ctx(func(ctx " + c.ctxWrapTyp + ") " + q + "Node { return ")
				w.inCtx++
				defer func() { w.inCtx-- }()
			}
			if c.lazy != nil {
				w.lazyOpen(c)
			}
			if c.rest != nil {
				w.piece(c.rest)
			} else {
				w.piece(el.kids)
			}
			if c.lazy != nil {
				w.gen("})")
			}
			if c.kidsCtx {
				w.gen(" })")
			}
		case a.nodes != nil:
			w.piece(a.nodes)
		default:
			w.gen(a.text)
		}
	}
	var kidsArg *compArg
	if c.withKids {
		kidsArg = &compArg{kids: true}
		if c.closure != nil {
			kidsArg = c.closure[len(c.closure)-1]
		}
	}
	if c.ctxWrap {
		w.gen(q + "Ctx(func(ctx " + c.ctxWrapTyp + ") " + q + "Node { return ")
	}
	if c.closure != nil {
		var params []string
		for i, a := range c.closure {
			params = append(params, a.name+" "+c.closureTyp[i])
		}
		res := q + "Node"
		if c.stateful && c.key == nil && c.urlKey == nil {
			res = "any"
		}
		w.gen("func(" + strings.Join(params, ", ") + ") " + res + " { return ")
	}
	if c.ctx != nil {
		w.gen(q + "Ctx(func(ctx " + c.ctxText + ") " + q + "Node { return ")
	}
	if c.withKids {
		w.gen(q + "WithChildren(")
	}
	if c.try {
		w.gen(q + "Try(")
	}
	if c.asChild {
		w.gen(q + "AsChild(")
	}
	if c.stateful {
		if c.urlKey != nil {
			w.gen(q + "URLKey(")
			value(c.urlKey, true)
			w.gen(", ")
		}
		if c.key != nil {
			w.gen(q + "Key(")
			value(c.key, true)
			w.gen(", ")
		}
		if len(c.methods) > 0 {
			w.gen(q + "MethodProps(")
		}
		w.gen("&")
		if c.key != nil {
			w.tagName(el, tag, true) // ui.Key(key, &T{…}) writes the key before the tag
		} else {
			w.tagName(el, tag, false)
		}
		w.gen(c.targText) // "" normally; "[int]" for an inferred generic stateful literal
		w.gen("{")
	} else if c.structComp {
		switch {
		case c.nodeComp && c.ptrRender:
			w.gen("&")
		case c.ptrRender:
			w.gen("(&")
		}
		w.tagName(el, tag, false)
		w.gen(c.targText + "{")
	} else {
		w.tagName(el, tag, false)
		w.gen("(")
		if c.ctx != nil {
			w.gen("ctx, ")
		}
		if c.props != "" {
			w.gen(c.props + "{")
		}
	}
	w.fieldArgs(c.args, value)
	if c.stateful {
		w.gen("}")
		w.methodProps(c)
	}
	if c.stateful && c.key != nil {
		w.gen(")")
	}
	switch {
	case c.stateful && c.urlKey != nil:
		w.gen(")")
	case c.stateful:
	case c.nodeComp:
		w.gen("}")
	case c.structComp && c.ptrRender:
		w.gen("}).Render()")
	case c.structComp:
		w.gen("}.Render()")
	case c.props != "":
		w.gen("})")
	default:
		w.gen(")")
	}
	if c.asChild {
		w.gen(")")
	}
	if c.try {
		w.gen(")")
	}
	if c.withKids {
		w.gen(", ")
		value(kidsArg, true)
		w.gen(")")
	}
	if c.ctx != nil {
		w.gen(" })")
	}
	if c.closure != nil {
		w.gen(" }(")
		for _, a := range c.closure {
			value(a, false)
			w.gen(", ")
		}
		w.gen(")")
	}
	if c.ctxWrap {
		w.gen(" })")
	}
}

// fieldArgs writes a call's arguments, or a struct literal's fields: those
// of an embedded struct inside its own literal.
func (w *jsxWriter) fieldArgs(args []*compArg, value func(*compArg, bool)) {
	var open []nestStep
	closeTo := func(k int) {
		for ; len(open) > k; open = open[:len(open)-1] {
			w.gen("}, ")
		}
	}
	for _, a := range args {
		k := 0
		for k < len(open) && k < len(a.nest) && open[k].name == a.nest[k].name {
			k++
		}
		closeTo(k)
		for _, st := range a.nest[k:] {
			w.gen(st.name + ": ")
			if st.ptr {
				w.gen("&")
			}
			w.gen(st.text + "{")
			open = append(open, st)
		}
		w.gen(a.key)
		value(a, true)
		w.gen(", ")
	}
	closeTo(0)
}

// lowerJSX resolves the components whose functions' types are known; a tree
// whose components are all resolved takes its final edits.
func (e *engine) lowerJSX(f *fileState) {
	if f.html != nil && f.qualified {
		// The markup's calls are decided on its names qualified first
		// (implicit.go, unwrap.go, bindings.go).
		return
	}
	for _, t := range f.jsx {
		if t.done {
			continue
		}
		all := true
		for _, c := range t.comps {
			if !c.resolved && !c.dead {
				e.resolveComp(f, c)
			}
			all = all && c.resolved
		}
		if all {
			e.lowerEventCalls(f, t)
		}
		if all && e.bindTree(f, t) && e.bindComps(f, t) && !pendingWrites(f, t) && e.checkFallbacks(f, t) {
			e.checkModels(f, t)
			e.checkWidgets(f, t)
			e.boundFields(f, t)
			for _, c := range t.comps {
				e.findMethodProps(f, c)
			}
			f.fixed = append(f.fixed, f.jsxEdits(t, true)...)
			t.done = true
			e.progress = true
		}
	}
}

// bindComps binds the tree's components' attributes reading states — their
// names' types known only once the markup's bare names are qualified. It
// reports false while one is unknown.
func (e *engine) bindComps(f *fileState, t *jsxTree) bool {
	ok := true
	for _, c := range t.comps {
		if c.dead || !c.target.has("VukaState") {
			continue
		}
		eachArg(c.args, func(a *compArg) {
			if !(e.wrapSome(f, a) && e.bindArg(f, c, a)) && (e.progress || e.pendingLowering(f)) {
				ok = false
			}
		})
	}
	return ok
}

// nodeType is the target's Node.
func (e *engine) nodeType(t *jsxTarget) types.Type {
	if obj, ok := e.targetObj(t, "Node").(*types.TypeName); ok {
		return obj.Type()
	}
	return nil
}

// resolveComp decides the call a component tag makes:
//
//	<UserCard user={u} admin>hi</UserCard>   →   UserCard(u, true, userCardText.Render())
//	<ui.Button variant={v} />                →   ui.Button(ui.ButtonProps{Variant: v, })
//
// Attributes bind to parameters by name (or, for a function taking one props
// struct, to its fields); missing ones get zero values, children go to a
// children parameter, else — for a component that may read them from its
// context — through the target's WithChildren.
// A generic function's type arguments are inferred as a call's are; an
// overloaded function's overload is the one its attributes fit best.
// compExpr is a component tag's expression in this round's syntax tree: the
// Ident, selector or index placeholder lowerJSX left where the tag name was.
func (e *engine) compExpr(f *fileState, c *jsxComp) ast.Expr {
	el := c.el
	at, end := f.cur.fromOrig(el.start+1), f.cur.fromOrigEnd(el.tagEnd)
	var expr ast.Expr
	ast.Inspect(f.ast, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && el.formFor && expr == nil && f.off(sel.Pos()) == at && sel.Sel.Name == "FormElement" {
			expr = sel // a <form for>'s: written in the tag's place (comp)
		}
		if x, ok := n.(ast.Expr); ok && expr == nil && f.off(x.Pos()) == at && f.off(x.End()) == end {
			switch x.(type) {
			case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
				expr = x
			}
		}
		return expr == nil
	})
	return expr
}

func (e *engine) resolveComp(f *fileState, c *jsxComp) {
	if c.consumed { // a <ui.Island> absorbed this tag; the wrapper emits it
		c.resolved = true
		return
	}
	if c.el.isSuspense(f) || c.el.isAwait(f) { // a boundary (suspense.go), a deferred group's section (await.go)
		c.resolved = true
		return
	}
	if c.el.isFallbackFor(f) && attrNamed(c.el, "for") != nil && f.html != nil {
		// A part's fallback (parts.go), once the parts are decided: one
		// standing for no deferred method is reported there.
		if f.partsDone {
			c.consumed, c.resolved, c.dead = true, true, true
		}
		return
	}
	el := c.el
	expr := e.compExpr(f, c)
	if expr == nil {
		c.fail = "internal: placeholder not found"
		return
	}
	fail := func(code diag.Code, off int, format string, args ...any) {
		c.dead = true
		e.errs.add(code, f.at(off), format, args...)
	}
	// UI islands: a <ui.Island> wrapper, and a <ui.Template> outside one.
	switch e.targetFunc(c.target, e.info.Uses[compIdent(expr)]) {
	case "Island":
		e.resolveIsland(f, c, fail)
		return
	case "Template":
		fail("E0306", el.start, "<%s> is only valid directly inside <ui.Island>", el.tag)
		return
	}
	node := e.nodeType(c.target)
	if node == nil {
		c.fail = "the runtime has no Node"
		return
	}
	if id, ok := expr.(*ast.Ident); ok && e.unknownTag(f, c, id) {
		return
	}
	var attrs []*jsxAttr
	for _, a := range el.attrs {
		if a.name != "key" {
			attrs = append(attrs, a)
		}
	}
	if set, id := e.target(expr); set != nil {
		e.resolveOverload(f, c, set, id, attrs, node, fail)
		return
	}
	obj := e.info.Uses[compIdent(expr)]
	if tn, ok := obj.(*types.TypeName); ok && e.isIslandType(tn) {
		if e.bindIsland(f, c, el, fail) {
			e.finishIsland(f, c)
		}
		return
	}
	if tn, ok := obj.(*types.TypeName); ok {
		e.resolveStateful(f, c, expr, tn, attrs, node, fail)
		return
	}
	var sig *types.Signature
	if tv, ok := e.info.Types[expr]; ok && !isInvalid(tv.Type) {
		if sig, ok = tv.Type.Underlying().(*types.Signature); !ok {
			fail("E0106", el.start, "<%s> isn't a component: a component is a function returning %sNode", el.tag, c.target.q)
			return
		}
	}
	if fn, ok := obj.(*types.Func); ok && fn.Signature().TypeParams().Len() > 0 && (sig == nil || sig.TypeParams().Len() > 0) {
		var ie *inferErr
		if sig, ie = e.instantiate(f, c, expr, fn.Signature(), attrs, node); ie != nil {
			e.reportInfer(f, c, ie)
			return
		}
		if sig == nil {
			c.fail = "an attribute's type is unknown"
			return
		}
	}
	if sig == nil {
		c.fail = "its type is unknown"
		return
	}
	if off, msg := e.bindComp(c, sig, attrs, node, e.templChildren(obj)); msg != "" {
		fail(c.code("E0106"), off, "%s", msg)
		return
	}
	if fn, ok := obj.(*types.Func); ok && fn.Signature().TypeParams().Len() > 0 {
		if targs := e.writtenTargs(expr); targs != nil {
			trial := &jsxComp{el: el, target: c.target}
			if _, msg := e.bindComp(trial, fn.Signature(), attrs, node, e.templChildren(obj)); msg == "" {
				if ie := e.explicitErr(f, el, fn.Signature().TypeParams(), targs, trial.args, c.args); ie != nil {
					e.reportInfer(f, c, ie)
					return
				}
			}
		}
	}
	if len(c.missing) > 0 {
		what := "attribute"
		if len(c.missing) > 1 {
			what += "s"
		}
		var set []string
		for _, m := range c.missing {
			set = append(set, m+"={…}")
		}
		c.dead = true
		e.errs.add("E0144", f.at(el.start), "<%s> is missing the %s %s", el.tag, what, strings.Join(c.missing, ", ")).
			help("set every parameter but ctx, children and slots: <%s %s>", el.tag, strings.Join(set, " "))
		return
	}
	e.finishComp(f, c)
}

// unknownTag reports, as an error, a lowercase tag naming nothing: neither an
// element nor a template or function of the package.
func (e *engine) unknownTag(f *fileState, c *jsxComp, id *ast.Ident) bool {
	if id.Name == "" || id.Name[0] < 'a' || id.Name[0] > 'z' || e.pkg == nil || e.info.Uses[id] != nil || e.pkg.Scope().Lookup(id.Name) != nil {
		return false
	}
	var names []string
	for _, n := range e.pkg.Scope().Names() {
		if _, fn := e.pkg.Scope().Lookup(n).(*types.Func); fn {
			names = append(names, n)
		}
	}
	for n := range htmlElements {
		names = append(names, n)
	}
	sort.Strings(names)
	c.dead = true
	err := e.errs.add("E0143", f.at(c.el.start+1), "unknown element or template <%s>", id.Name)
	err.Len = len(id.Name)
	if s := closestName(id.Name, names); s != "" {
		err.suggest("<" + s + ">")
	} else {
		err.help("a lowercase tag is an HTML element, or a template or function of the package")
	}
	return true
}

// isIndex reports whether a tag writes type arguments: <List[T]>.
func isIndex(x ast.Expr) bool {
	switch x.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		return true
	}
	return false
}

// writtenTargs are the type arguments a tag writes, nil for none or while
// one's type is unknown.
func (e *engine) writtenTargs(x ast.Expr) []types.Type {
	var idx []ast.Expr
	switch x := x.(type) {
	case *ast.IndexExpr:
		idx = []ast.Expr{x.Index}
	case *ast.IndexListExpr:
		idx = x.Indices
	}
	var out []types.Type
	for _, i := range idx {
		tv, ok := e.info.Types[i]
		if !ok || !tv.IsType() || isInvalid(tv.Type) {
			return nil
		}
		out = append(out, tv.Type)
	}
	return out
}

// compIdent is the name a component's tag ends in: Card in <theme.Card> and <Card[T]>.
func compIdent(x ast.Expr) *ast.Ident {
	switch x := x.(type) {
	case *ast.Ident:
		return x
	case *ast.SelectorExpr:
		return x.Sel
	case *ast.IndexExpr:
		return compIdent(x.X)
	case *ast.IndexListExpr:
		return compIdent(x.X)
	}
	return nil
}

// templChildren reports whether a component may read its children from templ's
// context: a function declared in a .templ file, one of another package (a
// templ library, perhaps), or a function value. A function of this package's
// .vuka and .go files never does.
func (e *engine) templChildren(obj types.Object) bool {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Pkg() != e.pkg {
		return true
	}
	file := e.fileOf(fn.Pos())
	return file != nil && strings.HasSuffix(file.name, "_templ.go")
}

// bindComp binds a component's attributes and children to the parameters (or
// props fields) of sig, or says why they don't fit and where.
func (e *engine) bindComp(c *jsxComp, sig *types.Signature, attrs []*jsxAttr, node types.Type, templKids bool) (int, string) {
	el := c.el
	var res types.Type
	switch r := sig.Results(); {
	case r.Len() == 1:
		res = r.At(0).Type()
	case r.Len() == 2 && types.Identical(r.At(1).Type(), errorType):
		res, c.try = r.At(0).Type(), true
	default:
		return el.start, "<" + el.tag + "> must return " + c.target.q + "Node, or one and an error"
	}
	if !types.AssignableTo(res, node) {
		msg := "<" + el.tag + "> returns " + e.display(res) + ", which isn't " + c.target.q + "Node"
		if iface, ok := node.Underlying().(*types.Interface); ok {
			if m, wrong := types.MissingMethod(res, iface, true); m != nil && !wrong {
				msg += " (missing method " + m.Name() + ")"
			} else if m != nil {
				msg += " (wrong type for method " + m.Name() + ")"
			}
		}
		return el.start, msg
	}
	c.args, c.rest, c.pre, c.ctx = nil, nil, nil, nil // a round that left the tag unresolved may have bound them
	if p := sig.Params(); p.Len() > 0 && isContext(p.At(0).Type()) && c.target.has("Ctx") {
		rest := make([]*types.Var, p.Len()-1)
		for i := range rest {
			rest[i] = p.At(i + 1)
		}
		c.ctx = p.At(0).Type()
		sig = types.NewSignatureType(nil, nil, nil, types.NewTuple(rest...), sig.Results(), sig.Variadic())
	}
	hasKids := hasContent(el.kids)
	noKids := func(add string) string {
		switch {
		case !types.Identical(res, node) || !c.target.has("WithChildren"):
			return "<" + el.tag + "> takes no children"
		case templKids:
			c.withKids = true
			return ""
		}
		return "<" + el.tag + "> takes no children: add a " + add
	}

	params := sig.Params()
	if st, typ := propsStruct(sig, attrs); st != nil {
		c.propsTyp, c.inOrder = typ, true
		kids, off, msg := e.bindFields(c, st, attrs, node, false)
		if msg != "" {
			return off, msg
		}
		if hasKids && !kids {
			if msg := noKids("Children " + c.target.q + "Node field to " + e.display(typ)); msg != "" {
				return el.start, msg
			}
		}
		if sig.Variadic() && len(c.args) == 0 {
			c.propsTyp = nil
		}
		return 0, ""
	}

	var names []string
	for i := 0; i < params.Len(); i++ {
		names = append(names, params.At(i).Name())
	}
	args := make([]*compArg, params.Len())
	for _, a := range attrs {
		i := bindName(names, a.name)
		if i < 0 {
			return a.off, unknownAttr(el.tag, a.name, "parameters", names)
		}
		if args[i] != nil {
			return a.off, "<" + el.tag + "> sets " + names[i] + " twice"
		}
		args[i] = &compArg{attr: a}
	}
	slotAt := map[*compArg]int{}
	blank := false // a <slot:x> of white space alone: unfilled
	rest := el.kids[:0:0]
	var typs []types.Type
	for i := 0; i < params.Len(); i++ {
		typs = append(typs, params.At(i).Type())
	}
	for _, k := range el.kids {
		sl, ok := k.(*jsxElem)
		if !ok || !sl.isSlot() {
			rest = append(rest, k)
			continue
		}
		name := strings.TrimPrefix(sl.tag, "slot:")
		i, kind := e.slotFor(names, typs, name, node)
		var prev *compArg
		switch {
		case kind == 0:
			return sl.start, e.noSlot(c, el.tag, name, names, typs, i, node, "parameter")
		case args[i] != nil && kind == slotMany && args[i].elems != nil:
			prev = args[i]
		case args[i] != nil:
			return sl.start, "<" + el.tag + "> sets " + names[i] + " twice"
		}
		a, off, msg := e.slotArg(c, sl, typs[i], kind, prev, node)
		if msg != "" {
			return off, msg
		}
		if a == nil {
			blank = true
			continue
		}
		if prev == nil {
			args[i] = a
			slotAt[a] = sl.start
		}
	}
	if len(slotAt) > 0 || blank {
		c.rest, c.pre = splitStmts(rest)
		hasKids = hasContent(c.rest)
	}
	if hasKids {
		i := bindName(names, "children")
		switch {
		case i >= 0 && args[i] == nil && types.AssignableTo(node, params.At(i).Type()):
			args[i] = &compArg{kids: true}
		default:
			if msg := noKids("children " + c.target.q + "Node parameter"); msg != "" {
				return el.start, msg
			}
		}
	}
	c.missing = nil
	for i, a := range args {
		if a == nil && !(sig.Variadic() && i == len(args)-1) && !types.AssignableTo(node, params.At(i).Type()) {
			c.missing = append(c.missing, names[i])
		}
	}
	last := -1
	c.inOrder = true
	for i, a := range args {
		switch {
		case a == nil && sig.Variadic() && i == len(args)-1:
			continue
		case a == nil:
			a = &compArg{zero: true}
		case a.kids:
			c.inOrder = c.inOrder && last < el.end
			last = el.end
		case a.slot:
			c.inOrder = c.inOrder && last < slotAt[a]
			last = slotAt[a]
		case a.attr.kind == 'e':
			c.inOrder = c.inOrder && last < a.attr.expr.start
			last = a.attr.expr.start
		}
		a.typ = params.At(i).Type()
		if sig.Variadic() && i == len(args)-1 {
			a.typ = a.typ.(*types.Slice).Elem()
		}
		c.args = append(c.args, a)
	}
	return 0, ""
}

// finishComp writes what a bound component's call needs: its props type, its
// zero values, and the closure that keeps its expressions in source order.
func (e *engine) finishComp(f *fileState, c *jsxComp) {
	if at, fields := unfilled(c); len(fields) > 0 {
		c.dead = true
		what := "the required field " + fields[0]
		if len(fields) > 1 {
			what = "the required fields " + strings.Join(fields, ", ")
		}
		e.errs.add("E0158", f.at(at.start), "<%s> leaves out %s", at.tag, what).help("%s", fillHelp(fields[0]))
		return
	}
	if len(c.badDefaults) > 0 {
		c.dead = true
		for _, p := range c.badDefaults {
			e.errs.add("E0136", f.at(c.el.start), "<%s>'s prop %s", c.el.tag, p).
				help("the default is declared on the props' field, in %s", e.display(c.propsTyp))
		}
		return
	}
	if !c.target.has("OmitZero") {
		for _, a := range c.args {
			for _, x := range a.extra {
				if x.attr.omit {
					c.dead = true
					e.errs.add("E0135", f.at(x.attr.off), "<%s %s?={…}> needs %sOmitZero: update %s", c.el.tag, x.attr.name, c.target.q, c.target.path)
					return
				}
			}
		}
	}
	eachArg(c.args, func(a *compArg) {
		if a.dflt {
			e.qualifyDefault(f, a.def)
			a.text = a.def.text
		}
		e.qualifyDefault(f, a.orDef)
		if a.orDef != nil {
			a.or = f.importName("cmp") + ".Or[" + e.typeTextAuto(f, a.typ) + "]"
		}
	})
	eachArg(c.args, func(a *compArg) { e.wrapSome(f, a) })
	eachArg(c.args, func(a *compArg) { e.checkEnumLit(f, c, a) })
	if c.target.has("VukaState") {
		eachArg(c.args, func(a *compArg) { e.bindArg(f, c, a) })
	}
	eachArg(c.args, func(a *compArg) {
		if a.fn != nil {
			a.params = a.params[:0]
			for i := 0; i < a.fn.Params().Len(); i++ {
				a.params = append(a.params, e.typeTextAuto(f, a.fn.Params().At(i).Type()))
			}
		}
		if a.elems != nil {
			a.sliceTyp = e.typeTextAuto(f, a.typ)
			for _, el := range a.elems {
				el.args = groupArgs(el.args, 0)
				for _, b := range el.args {
					for i := range b.nest {
						b.nest[i].text = e.typeTextAuto(f, b.nest[i].typ)
					}
				}
			}
		}
	})
	if c.propsTyp != nil && !c.stateful && !c.structComp {
		c.props = e.typeTextAuto(f, c.propsTyp)
	}
	if c.propsTyp != nil {
		c.args = groupArgs(c.args, 0)
		last := -1
		in := func(a *compArg) {
			switch {
			case a == nil:
			case a.kids:
				c.inOrder = c.inOrder && last < c.el.end
				last = c.el.end
			case a.attr != nil && a.attr.kind == 'e':
				c.inOrder = c.inOrder && last < a.attr.expr.start
				last = a.attr.expr.start
			}
		}
		c.inOrder = true
		in(c.urlKey)
		in(c.key)
		for _, a := range c.args {
			in(a)
			for i := range a.nest {
				a.nest[i].text = e.typeTextAuto(f, a.nest[i].typ)
			}
		}
	}
	for _, a := range c.args {
		if a.zero {
			z, msg := e.zero(f, a.typ)
			if msg != "" {
				z = "*new(" + e.typeTextAuto(f, a.typ) + ")"
			}
			a.text = z
		}
	}
	if c.ctx != nil {
		c.ctxText = e.typeTextAuto(f, c.ctx)
	}
	if !c.ctxWrap && !c.stateful && !c.structComp && e.readsRenderCtx(f, c) {
		c.ctxWrap = true
	}
	if c.autoID {
		c.ctxWrap = true // ui.NewAutoID(ctx): the context the tag renders in
	}
	if c.withKids || c.propsTyp != nil {
		kids := c.el.kids
		if c.rest != nil {
			kids = c.rest
		}
		c.kidsCtx = !c.stateful && e.kidsReadCtx(f, kids)
	}
	if c.ctxWrap || c.kidsCtx {
		if t := ctxParamType(c.target); t != nil {
			c.ctxWrapTyp = e.typeTextAuto(f, t)
		} else {
			c.ctxWrap, c.kidsCtx = false, false
		}
	}
	if !c.inOrder || c.ctx != nil {
		e.closeOver(f, c)
	}
	c.resolved = true
	e.progress = true
}

// ctxParamType is context.Context, as the target's Ctx takes it.
func ctxParamType(t *jsxTarget) types.Type {
	if t == nil || t.pkg == nil {
		return nil
	}
	fn, _ := t.pkg.Scope().Lookup("Ctx").(*types.Func)
	if fn == nil || fn.Signature().Params().Len() != 1 {
		return nil
	}
	build, _ := fn.Signature().Params().At(0).Type().Underlying().(*types.Signature)
	if build == nil || build.Params().Len() != 1 || !isContext(build.Params().At(0).Type()) {
		return nil
	}
	return build.Params().At(0).Type()
}

// readsRenderCtx reports whether a tag's attribute expressions read the
// render's ctx: inside another component's children that is the context
// the tag renders in there (a templ component's, holding what it put in
// it), once the call is in ui.Ctx.
func (e *engine) readsRenderCtx(f *fileState, c *jsxComp) bool {
	if f.html == nil || f.html.ownCtx {
		return false
	}
	for _, a := range c.el.attrs {
		if a.kind == 'e' && !a.stmts && e.readsCtx(e.attrExpr(f, a)) {
			return true
		}
	}
	return false
}

// kidsReadCtx reports whether a component's children, but the component
// tags among them, read the render's ctx: in ui.Ctx they read the context
// the component renders its children in.
func (e *engine) kidsReadCtx(f *fileState, kids []jsxNode) bool {
	if f.html == nil || f.html.ownCtx {
		return false
	}
	for _, n := range kids {
		switch n := n.(type) {
		case *jsxElem:
			if n.comp != nil {
				continue
			}
			for _, a := range n.attrs {
				switch {
				case a.kind == 'e' && !a.stmts && e.readsCtx(e.exprAt(f, a.expr)):
					return true
				case a.kind == 'p':
					for _, pt := range a.parts {
						if pt.expr.end > 0 && e.readsCtx(e.exprAt(f, pt.expr)) {
							return true
						}
					}
				}
			}
			if e.kidsReadCtx(f, n.kids) {
				return true
			}
		case *jsxHole:
			if e.readsCtx(e.exprAt(f, n.expr)) {
				return true
			}
		case *jsxBlock:
			for _, b := range append(n.bodies, n.cases...) {
				if e.kidsReadCtx(f, b) {
					return true
				}
			}
		}
	}
	return false
}

// readsCtx reports whether x reads a context.Context named ctx declared
// outside it.
func (e *engine) readsCtx(x ast.Expr) bool {
	if x == nil {
		return false
	}
	reads := false
	ast.Inspect(x, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "ctx" {
			if v, ok := e.info.Uses[id].(*types.Var); ok && isContext(v.Type()) && (v.Pos() < x.Pos() || v.Pos() >= x.End()) {
				reads = true
			}
		}
		return !reads
	})
	return reads
}

// attrExpr is an attribute's expression in this round's syntax tree.
func (e *engine) attrExpr(f *fileState, a *jsxAttr) ast.Expr {
	at, end := f.cur.fromOrig(a.expr.start), f.cur.fromOrigEnd(a.expr.end)
	var expr, around ast.Expr
	ast.Inspect(f.ast, func(n ast.Node) bool {
		x, ok := n.(ast.Expr)
		switch {
		case !ok || expr != nil:
		case f.off(x.Pos()) == at && f.off(x.End()) == end:
			expr = x
		case f.off(x.Pos()) <= at && f.off(x.End()) >= end && f.off(x.End()) > at:
			around = x // the value coerced (coerce.go): its wrapping, innermost last
		}
		return expr == nil && (n == nil || f.off(n.Pos()) <= at)
	})
	if expr == nil && around != nil && f.unwrapped[a.expr] {
		return around
	}
	return expr
}

// resolveOverload chooses the overload of a component whose parameters fit
// its attributes best, scored as a call's arguments are.
func (e *engine) resolveOverload(f *fileState, c *jsxComp, set *overloadSet, id *ast.Ident, attrs []*jsxAttr, node types.Type, fail func(diag.Code, int, string, ...any)) {
	best := -1
	var winners []*overload
	var bound []*jsxComp
	for _, o := range set.list {
		if o.sig == nil {
			continue
		}
		b := &jsxComp{el: c.el, target: c.target}
		if _, msg := e.bindComp(b, o.sig, attrs, node, false); msg != "" {
			continue
		}
		score, ok, known := e.compScore(f, b, node)
		switch {
		case !known:
			c.fail = "an attribute's type is unknown"
			return
		case !ok:
		case best < 0 || score < best:
			best, winners, bound = score, []*overload{o}, []*jsxComp{b}
		case score == best:
			winners, bound = append(winners, o), append(bound, b)
		}
	}
	switch len(winners) {
	case 0:
		fail("E0106", c.el.start, "no overload of %s takes these attributes%s", set.display(), e.candidates(set.list))
		return
	case 1:
	default:
		fail("E0121", c.el.start, "<%s> is ambiguous: its attributes fit%s", c.el.tag, e.candidates(winners))
		return
	}
	*c = *bound[0]
	off := f.orig(id.Pos())
	f.add(off, off+len(id.Name), winners[0].mangled)
	f.done[off] = true
	e.finishComp(f, c)
}

// compScore scores a component's binding as pick scores a call's arguments.
// It reports whether every attribute fits, and whether their types are known.
func (e *engine) compScore(f *fileState, c *jsxComp, node types.Type) (score int, ok, known bool) {
	for _, a := range c.args {
		var x arg
		switch {
		case a.kids:
			x = arg{t: node}
		case a.attr == nil:
			continue
		case a.attr.kind == 's':
			x = arg{types.Typ[types.UntypedString], constant.MakeString(a.attr.val)}
		case a.attr.kind == 'b':
			x = arg{types.Typ[types.UntypedBool], constant.MakeBool(true)}
		default:
			ex := e.attrExpr(f, a.attr)
			tv, found := e.info.Types[ex]
			if ex == nil || !found || isInvalid(tv.Type) {
				return 0, false, false
			}
			x = arg{tv.Type, tv.Value}
			if lit, ok := ast.Unparen(ex).(*ast.BasicLit); ok {
				x.t = untypedLit[lit.Kind] // its default type when it went into the placeholder
			}
		}
		s, fits := argScore(x, a.typ)
		if !fits {
			return 0, false, true
		}
		score += s
	}
	return score, true, true
}

var untypedLit = map[token.Token]types.Type{
	token.INT: types.Typ[types.UntypedInt], token.FLOAT: types.Typ[types.UntypedFloat],
	token.IMAG: types.Typ[types.UntypedComplex], token.CHAR: types.Typ[types.UntypedRune],
	token.STRING: types.Typ[types.UntypedString],
}

// closeOver binds a component's expressions out of order by passing them, in
// source order, to a function literal that makes the call, so each stays in
// place: func(__a1 bool, __a2 User) ui.Node { return Card(__a2, __a1) }(x, u).
func (e *engine) closeOver(f *fileState, c *jsxComp) {
	type item struct {
		a   *compArg
		off int
		typ string
	}
	var items []item
	if k := c.urlKey; k != nil && k.attr.kind == 'e' {
		items = append(items, item{k, k.attr.expr.start, e.typeTextAuto(f, k.typ)})
	}
	if k := c.key; k != nil && k.attr.kind == 'e' {
		items = append(items, item{k, k.attr.expr.start, e.typeTextAuto(f, k.typ)})
	}
	for _, a := range c.args {
		switch {
		case a.kids:
			items = append(items, item{a, c.el.end, c.target.q + "Node"})
		case a.attr != nil && a.attr.kind == 'e':
			items = append(items, item{a, a.attr.expr.start, e.typeTextAuto(f, a.typ)})
		case a.nodes != nil && a.fn == nil && c.ctx != nil:
			items = append(items, item{a, a.at, c.target.q + "Node"})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].off < items[j].off })
	for i, it := range items {
		it.a.name = "__a" + itoa(i+1)
		c.closure = append(c.closure, it.a)
		c.closureTyp = append(c.closureTyp, it.typ)
	}
}

// propsStruct is the struct a component takes as its only parameter, or as a
// variadic of one struct type (templUI's func Button(props ...ButtonProps)).
// An attribute naming the parameter itself (<Row user={u}/> for func
// Row(user User)) passes the struct whole instead, unless a field has that name.
func propsStruct(sig *types.Signature, attrs []*jsxAttr) (*types.Struct, types.Type) {
	if sig.Params().Len() != 1 || sig.Params().At(0).Name() == "children" {
		return nil, nil
	}
	param := sig.Params().At(0)
	t := param.Type()
	if sig.Variadic() {
		t = t.(*types.Slice).Elem()
	}
	st, _ := t.Underlying().(*types.Struct)
	if st == nil {
		return nil, nil
	}
	if !sig.Variadic() {
		var fields []string
		for i := 0; i < st.NumFields(); i++ {
			fields = append(fields, st.Field(i).Name())
		}
		for _, a := range attrs {
			if bindName([]string{param.Name()}, a.name) >= 0 && bindName(fields, a.name) < 0 {
				return nil, nil
			}
		}
	}
	return st, t
}

// bindName finds an attribute's parameter or field: the same name, or one
// differing only in its first letter's case (user ↔ User).
func bindName(names []string, attr string) int {
	for i, n := range names {
		if n == attr {
			return i
		}
	}
	for i, n := range names {
		if n != "" && n != "_" && strings.EqualFold(n[:1], attr[:1]) && n[1:] == attr[1:] {
			return i
		}
	}
	// An initialism's field: id is ID, uid UID, ownerId OwnerID — when only
	// one name is spelt so in any case.
	found := -1
	for i, n := range names {
		if n != "" && n != "_" && strings.EqualFold(n, attr) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

func unknownAttr(tag, attr, what string, names []string) string {
	var known []string
	for _, n := range names {
		if n != "" && n != "_" {
			known = append(known, n)
		}
	}
	if s := closestName(attr, known); s != "" {
		return "<" + tag + "> has no attribute " + attr + "; did you mean " + s + "?"
	}
	if len(known) == 0 {
		return "<" + tag + "> takes no attributes"
	}
	return "<" + tag + "> has no attribute " + attr + "; its " + what + " are " + strings.Join(known, ", ")
}

// closestName is the name nearest to s by edit distance, if any is near.
func closestName(s string, names []string) string {
	best, bestD := "", 3
	for _, n := range names {
		if d := editDistance(strings.ToLower(s), strings.ToLower(n)); d < bestD && d < len(n) {
			best, bestD = n, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// typeTextAuto writes t for f, importing under a name of its own any package f
// doesn't import.
func (e *engine) typeTextAuto(f *fileState, t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string {
		missing := ""
		q := e.qualifier(f, &missing)(p)
		if missing != "" {
			return f.autoImport(p)
		}
		return q
	})
}

// importAs imports path into f as name, once.
func (f *fileState) importAs(path, name string) string {
	if f.autoImports == nil {
		f.autoImports = map[string]string{}
	}
	if _, ok := f.autoImports[path]; !ok {
		f.autoImports[path] = name
		f.insert(f.pkgEnd, autoImport(name, path), 0)
	}
	return name
}

func autoImport(name, path string) string { return "; import " + name + " " + strconv.Quote(path) }

// dropUnusedImports blanks out, in src, each import f's generated Go adds
// that nothing in it names: lowering may name a package and then write
// nothing calling it. Spaces keep every offset, so the source map holds.
func (f *fileState) dropUnusedImports(src []byte) []byte {
	if len(f.autoImports) == 0 {
		return src
	}
	file, err := parser.ParseFile(token.NewFileSet(), "", src, parser.SkipObjectResolution)
	if err != nil {
		return src
	}
	used := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	for path, name := range f.autoImports {
		if used[name] || name == "_" || name == "." {
			continue
		}
		text := []byte(autoImport(name, path))
		if i := bytes.Index(src, text); i >= 0 {
			src = slices.Clone(src)
			copy(src[i:], bytes.Repeat([]byte(" "), len(text)))
		}
	}
	return src
}

// splitStmts is a tag's children but its slots without its statements, and
// those statements: a slot is written before the children, so their
// statements run before both.
func splitStmts(rest []jsxNode) (kids, stmts []jsxNode) {
	kids = rest[:0:0]
	for _, n := range rest {
		if b, ok := n.(*jsxBlock); ok && b.stmt {
			stmts = append(stmts, n)
			continue
		}
		kids = append(kids, n)
	}
	return kids, stmts
}

// wrapSome marks a prop's attribute for Some when the prop is a
// vuka.Option[T] and the attribute is a plain T: desc={name} for a
// Desc Option[string]. An attribute that is already an Option, or whose type
// isn't known yet, is left as it is, and reported false to be tried again.
func (e *engine) wrapSome(f *fileState, a *compArg) bool {
	at := a.attr
	if at == nil || at.some != "" || at.stmts || at.event {
		return true
	}
	inner := optionValue(a.typ)
	if inner == nil {
		return true
	}
	var typ types.Type
	switch at.kind {
	case 's':
		typ = types.Typ[types.UntypedString]
	case 'e':
		x := e.attrExpr(f, at)
		if x == nil {
			return true
		}
		typ = e.info.TypeOf(x)
		if typ == nil || isInvalid(typ) {
			return !e.unknownTypes(x) // false: bound again once its names have types
		}
	}
	if typ == nil || types.AssignableTo(typ, a.typ) || !types.AssignableTo(typ, inner) {
		return true
	}
	if b, ok := typ.(*types.Basic); ok && b.Kind() == types.UntypedNil {
		return true
	}
	at.some = f.importAs(RuntimePath, "vuka")
	return true
}
