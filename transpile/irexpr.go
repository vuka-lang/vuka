package transpile

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Expressions and attributes in a host build (docs/design/host-engine.md,
// "Expressions and attributes"). A hole, an if's condition, an attribute's
// value and an event's argument may compute from the state: paths and
// literals combined by the IR's operations, which the engine evaluates where
// it renders — !, unary -, &&, ||, ==, !=, <, <=, >, >=, +, - and len(…), the
// form signal bindings take. Another operator is E0384; a call of anything
// but len is code of the host's, E0318 as before.
//
// An attribute set to a value, name={v}, is an attribute node: the engine
// writes it as a Go component writes the same value — null and false leave
// it out, true writes the name alone — and name?={v} leaves it out when v is
// zero too. class:name={on} toggles are a class list (a Cat with Classes),
// style:prop={v} a style node, and innerHTML={field} a value written as
// markup, only from a state field the manifest declares of kind "html"
// (E0385 for anything else).

// exprOps are the Go operators an expression of the IR may hold, by the
// IR's name for them.
var (
	exprBinary = map[token.Token]string{
		token.LAND: "&&", token.LOR: "||",
		token.EQL: "==", token.NEQ: "!=", token.LSS: "<", token.LEQ: "<=", token.GTR: ">", token.GEQ: ">=",
		token.ADD: "+", token.SUB: "-", token.MUL: "*", token.QUO: "/", token.REM: "%",
	}
	exprUnary = map[token.Token]string{token.NOT: "!", token.SUB: "neg"}
)

// exprSet is the operations an expression may use, as a message lists them.
const exprSet = "!, unary -, &&, ||, ==, !=, <, <=, >, >=, +, -, *, /, %, a[i], literals of lists, maps and structs, and len(…)"

// exprOperand is the expression at s as a path, a literal or an operation of
// them, its paths read; or reports why it can't be one.
func (w *irWriter) exprOperand(s span, where string) (hostir.Operand, bool) {
	text := w.text(s)
	x, err := parser.ParseExpr(text)
	if err != nil {
		w.unfit(s.start, "E0318", "{%s} can't be compiled for a host build: %s is a state path (user.name), a literal, or an operation of them", strings.TrimSpace(text), where)
		return hostir.Operand{}, false
	}
	if !w.isOperation(x) {
		return w.operand(s, where)
	}
	w.checkImports(s, x)
	e, ok := w.irExpr(s, x, where)
	if !ok {
		return hostir.Operand{}, false
	}
	if e.Op == "" && e.P == nil && e.Sig == nil && e.Call == nil && e.Link == nil {
		return hostir.Operand{Lit: e.Lit}, true
	}
	return hostir.Expression(e), true
}

// isOperation reports whether x is an operation an expression of the IR
// may be (whether or not of its operators), or len(…): not a path or a
// literal.
func (w *irWriter) isOperation(x ast.Expr) bool {
	if w.importRoot(x) {
		return true
	}
	switch x := ast.Unparen(x).(type) {
	case *ast.BinaryExpr, *ast.IndexExpr, *ast.CompositeLit:
		return true
	case *ast.SelectorExpr:
		return indexRooted(x)
	case *ast.UnaryExpr:
		_, lit := irLiteral(x)
		return !lit
	case *ast.CallExpr:
		return isLen(x) || isPseudoCall(x) || isRouteCall(x) || isCtxCan(x) || isHasCall(x) || w.callsUnimported(x) || w.suffixCall(x) != nil || w.fallCall(x) != ""
	}
	return false
}

// isRouteCall reports whether c is route(…) or routePath(…): a link to a
// route by name.
func isRouteCall(c *ast.CallExpr) bool {
	id, ok := c.Fun.(*ast.Ident)
	return ok && (id.Name == "route" || id.Name == "routePath")
}

// isCtxCan reports whether c calls ctx.can: the ctx built-in's perm test
// (hostir.CtxName), which compiles to the operation "can".
func isCtxCan(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "can" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == hostir.CtxName
}

// bareCan gives err, an expression the host build can't compile, the hint
// of the ctx built-in when x, parsed from src, calls a bare can: a perm is
// tested with ctx.can("perm").
func (w *irWriter) bareCan(err *Error, x ast.Expr, src string) {
	c, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok {
		return
	}
	id, ok := c.Fun.(*ast.Ident)
	if !ok || id.Name != hostir.CanOp || slices.Contains(w.loops, id.Name) || int(c.End())-1 > len(src) {
		return
	}
	err.Help = "a perm is tested with the engine's built-in ctx, the signed-in visitor, read with no processor"
	err.Suggest = hostir.CtxName + "." + src[c.Pos()-1:c.End()-1]
}

func isLen(c *ast.CallExpr) bool {
	id, ok := c.Fun.(*ast.Ident)
	return ok && id.Name == "len"
}

// irExpr is x, written at base, as an expression of the IR, its paths read;
// false after reporting what in it isn't.
func (w *irWriter) irExpr(base span, x ast.Expr, where string) (hostir.Expr, bool) {
	x = ast.Unparen(x)
	at := base.start + int(x.Pos()) - 1
	whole := "{" + strings.TrimSpace(w.text(base)) + "}"
	if where == "a condition" {
		whole = "if " + strings.TrimSpace(w.text(base))
	}
	if lit, ok := irLiteral(x); ok {
		return hostir.Expr{Lit: lit}, true
	}
	if w.importRoot(x) {
		if c, ok, handled := w.irImportCall(base, x, whole, where); handled {
			return c, ok
		}
	}
	switch e := x.(type) {
	case *ast.IndexExpr:
		return w.irIndex(base, e.X, e.Index, where)
	case *ast.SelectorExpr:
		if indexRooted(e) {
			name, ok := w.typeMember(base.start+int(e.Sel.Pos())-1, e.X, e.Sel.Name)
			if !ok {
				return hostir.Expr{}, false
			}
			return w.irIndex(base, e.X, &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(name)}, where)
		}
	case *ast.CompositeLit:
		return w.irComposite(base, e, "", where)
	case *ast.BinaryExpr:
		op, ok := exprBinary[e.Op]
		if !ok {
			w.notOperator(at, whole, e.Op.String())
			return hostir.Expr{}, false
		}
		l, ok := w.irExpr(base, e.X, where)
		if !ok {
			return hostir.Expr{}, false
		}
		r, ok := w.irExpr(base, e.Y, where)
		if !ok {
			return hostir.Expr{}, false
		}
		return hostir.Operation(op, l, r), true
	case *ast.UnaryExpr:
		if lit, ok := ast.Unparen(e.X).(*ast.CompositeLit); ok && e.Op == token.AND {
			return w.irComposite(base, lit, "", where) // a pointer is its value in JSON
		}
		op, ok := exprUnary[e.Op]
		if !ok {
			w.notOperator(at, whole, "unary "+e.Op.String())
			return hostir.Expr{}, false
		}
		a, ok := w.irExpr(base, e.X, where)
		if !ok {
			return hostir.Expr{}, false
		}
		return hostir.Operation(op, a), true
	case *ast.CallExpr:
		if isPseudoCall(e) {
			return w.irPseudo(base, e, whole, where)
		}
		if id := w.suffixCall(e); id != nil && len(e.Args) == 1 && !e.Ellipsis.IsValid() {
			part, ok := w.irExpr(base, e.Args[0], where)
			if !ok {
				return hostir.Expr{}, false
			}
			if !w.read(at, hostir.Path{id.Name}, "") {
				return hostir.Expr{}, false
			}
			return hostir.Operation("suffix", hostir.Expr{P: hostir.Path{id.Name}}, part), true
		}
		if isLen(e) && len(e.Args) == 1 && !e.Ellipsis.IsValid() {
			a, ok := w.irExpr(base, e.Args[0], where)
			if !ok {
				return hostir.Expr{}, false
			}
			return hostir.Operation("len", a), true
		}
		if isRouteCall(e) {
			return w.irLink(base, e, whole, where)
		}
		if isHasCall(e) {
			return w.hasOperation(base, e, whole)
		}
		if m := w.fallCall(e); m != "" {
			return w.fallOperation(base, e, m, where)
		}
		if isCtxCan(e) && !slices.Contains(w.loops, hostir.CtxName) {
			if len(e.Args) < 1 || len(e.Args) > 2 || e.Ellipsis.IsValid() {
				w.unfit(at, "E0318", "%s can't be compiled for a host build: ctx.can takes one perm, ctx.can(\"orders.read\"), or an ability and a record, ctx.can(\"update\", order)", whole).
					Help = "test one perm per call: ctx.can(\"a\") && ctx.can(\"b\")"
				return hostir.Expr{}, false
			}
			args := make([]hostir.Expr, len(e.Args))
			for i, arg := range e.Args {
				a, ok := w.irExpr(base, arg, where)
				if !ok {
					return hostir.Expr{}, false
				}
				args[i] = a
			}
			return hostir.Operation(hostir.CanOp, args...), true
		}
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				if path := w.unimported(id); path != "" {
					w.unfit(at, "E0400", "%s calls %s, and %s isn't imported: add `import %q` to the page's <script lang=\"go\">", whole, w.exprText(base, e.Fun), id.Name, path).
						Help = "a page's script holds imports alone, and its markup calls any package it imports"
					return hostir.Expr{}, false
				}
			}
		}
		fn := w.exprText(base, e.Fun)
		err := w.unfit(at, "E0318", "%s can't be compiled for a host build: %s calls %s, code of the host's; an expression of the IR is state paths and literals combined by %s", whole, where, fn, exprSet)
		err.Help = "compute the value in the host and keep it in the state: the template reads it by its path"
		if isLen(e) {
			err.Help = "len takes one value: len(items)"
		} else {
			w.bareCan(err, e, w.text(base))
		}
		return hostir.Expr{}, false
	}
	p, why := irPath(x)
	if why != "" {
		e := w.unfit(at, "E0318", "%s can't be compiled for a host build: %s is state paths and literals combined by %s, and %s is %s", whole, where, exprSet, w.exprText(base, x), why)
		e.Help = "compute the value in the host and keep it in the state: the template reads it by its path"
		return hostir.Expr{}, false
	}
	if !w.read(at, p, "") {
		return hostir.Expr{}, false
	}
	return hostir.Expr{P: p}, true
}

// notOperator reports an operator outside the IR's expressions: E0384.
func (w *irWriter) notOperator(at int, whole, op string) {
	e := w.unfit(at, "E0384", "%s can't be compiled for a host build: %s is no operation of a host template's expressions, which are %s", whole, op, exprSet)
	e.Help = "compute the value in the host and keep it in the state: the template reads it by its path"
}

// exprCond is an if's condition that is an operation: its expression, or
// false after reporting it.
func (w *irWriter) exprCond(s span, x ast.Expr) (hostir.Cond, bool) {
	w.checkImports(s, x)
	e, ok := w.irExpr(s, x, "a condition")
	if !ok {
		return hostir.Cond{}, false
	}
	return hostir.Cond{X: &e}, true
}

// holeExpr writes a hole's value that is an operation: an expression node,
// escaped as text.
func (w *irWriter) holeExpr(b *irBuilder, op hostir.Operand) {
	b.dyn(&hostir.ExprValue{X: *op.X, Esc: hostir.Text})
}

// attrExpr writes name={v}: an attribute node for a path or an operation,
// written by the engine as a Go component writes the value; a literal as
// the static it is. ?= leaves the attribute out when v is zero.
func (w *irWriter) attrExpr(b *irBuilder, a *jsxAttr, name string) {
	op, ok := w.exprOperand(a.expr, "an attribute")
	if !ok {
		return
	}
	if op.P != nil || op.X != nil {
		omit := a.omit || len(op.P) == 1 && w.isAutoID(op.P[0]) || op.X != nil && op.X.Op == "suffix"
		b.dyn(&hostir.Attribute{Name: name, X: op.AsExpr(), Omit: omit})
		return
	}
	var v any
	json.Unmarshal(op.Lit, &v)
	switch v := v.(type) {
	case nil:
	case bool:
		if v {
			b.static(" " + name)
		}
	case string:
		if v != "" || !a.omit {
			b.static(" " + name + `="` + html.EscapeString(v) + `"`)
		}
	default:
		if string(op.Lit) != "0" || !a.omit {
			b.static(" " + name + `="` + string(op.Lit) + `"`)
		}
	}
}

// styleAttr writes an element's style attribute with its style:prop={v}
// ones, where the style attribute stands (the first of them without one):
// a style node.
func (w *irWriter) styleAttr(b *irBuilder, el *jsxElem) {
	style, props := el.styleAttrs()
	n := &hostir.Style{}
	if style != nil {
		switch style.kind {
		case 's':
			n.Style = &hostir.Expr{Lit: hostir.Literal(style.val).Lit}
		case 'e':
			op, ok := w.exprOperand(style.expr, "a style")
			if !ok {
				return
			}
			x := op.AsExpr()
			n.Style = &x
		default:
			w.unsupported(style.off, "a style beside style:prop attributes, written "+map[byte]string{'b': "bare", 'p': "with holes"}[style.kind]+",", `write the style as a string or one value: style="color: red" style:--w={w}`)
			return
		}
	}
	for _, a := range props {
		prop := hostir.StyleProp{Name: strings.TrimPrefix(a.name, "style:")}
		switch a.kind {
		case 's':
			prop.X = hostir.Expr{Lit: hostir.Literal(a.val).Lit}
		case 'e':
			op, ok := w.exprOperand(a.expr, "a CSS property's value")
			if !ok {
				return
			}
			prop.X = op.AsExpr()
		default:
			w.unsupported(a.off, "a CSS property attribute with holes in its value, "+a.name+",", "give the property one value: "+a.name+"={v}")
			return
		}
		n.Props = append(n.Props, prop)
	}
	b.dyn(n)
}

// styleAt reports whether el has style:prop attributes, and whether a is
// where their style attribute is written.
func styleAt(el *jsxElem, a *jsxAttr) (has, here bool) {
	style, props := el.styleAttrs()
	if len(props) == 0 {
		return false, false
	}
	return true, a == style || style == nil && a == props[0]
}

// innerHTML writes innerHTML={field}: the value of a state field the
// manifest declares of kind "html", written as markup. Anything else is
// E0385: an expression, a loop's item, a component's param, a layout's read.
func (w *irWriter) innerHTML(b *irBuilder, n *jsxHole) {
	text := strings.TrimSpace(w.text(n.expr))
	fail := func(why, help string) {
		e := w.errs.add("E0385", w.f.at(n.expr.start), "<%s innerHTML={%s}> can't be compiled for a host build: %s", n.inner.tag, text, why)
		e.Help = help
	}
	switch {
	case w.comp:
		if x, err := parser.ParseExpr(text); err == nil {
			if p, why := irPath(ast.Unparen(x)); why == "" {
				if d, ok := w.typed[p[0]]; ok && len(p) == 1 && d.Type == "html" && !slices.Contains(w.loops, p[0]) {
					if w.read(n.expr.start, p, "") {
						b.dyn(&hostir.Value{P: p, Esc: hostir.HTML, At: w.locate(n.expr.start)})
					}
					return
				}
				w.read(n.expr.start, p, "")
			}
		}
		fail("markup is written as is only from a state field of kind html, or a component's prop of that kind", "declare the prop a vuka.HTML on the component's struct and read it whole: <div innerHTML={Body}/>")
		return
	case w.layout:
		fail("a layout reads the page's fields by name, and markup is written as is only in the page whose field it is", "write <div innerHTML={body}/> in the page")
		return
	}
	x, err := parser.ParseExpr(text)
	var p hostir.Path
	why := "no state path"
	if err == nil {
		p, why = irPath(ast.Unparen(x))
		if _, lit := irLiteral(ast.Unparen(x)); lit {
			why = "a literal"
		}
	}
	switch {
	case why != "":
		fail("markup is written as is only from a state field of kind html, and this is "+why, "keep the markup in a field the host marks as markup (Python: body: vuka.Html) and read it: innerHTML={body}")
	case slices.Contains(w.loops, p[0]):
		fail("a loop's item carries no kind, and markup is written as is only from a state field of kind html", "keep the markup in a field of the page's state, of kind html")
	case len(p) > 1:
		fail("markup is written as is only from a state field of kind html, and "+text+" is a member of "+p[0], "keep the markup in a field of the page's state, of kind html: innerHTML={body}")
	default:
		b.dyn(&hostir.Value{P: p, Esc: hostir.HTML, At: w.locate(n.expr.start)})
	}
}

// classToggle is a class:name toggle: always on (On nil), or on when On
// is.
type classToggle struct {
	name string
	on   *hostir.Expr
	sig  bool // on reads signals: the browser follows it
}

// classList writes a class attribute with toggles as Go's class merge with
// class:name toggles writes it: the words of base, each toggle setting its
// word on or off in written order, the words on sorted, each once.
func (w *irWriter) classList(b *irBuilder, off int, base []hostir.Operand, toggles []classToggle) {
	dynamic := false
	for _, p := range base {
		if !isLitOperand(p) {
			dynamic = true
		}
	}
	for _, t := range toggles {
		dynamic = dynamic || t.on != nil
	}
	if !dynamic {
		on := map[string]bool{}
		var text strings.Builder
		for _, p := range base {
			text.WriteString(litString(p.Lit))
		}
		for _, f := range strings.Fields(text.String()) {
			on[f] = true
		}
		for _, t := range toggles {
			on[t.name] = true
		}
		names := make([]string, 0, len(on))
		for n := range on {
			names = append(names, n)
		}
		sort.Strings(names)
		b.static(` class="` + html.EscapeString(strings.Join(names, " ")) + `"`)
		return
	}
	parts := slices.Clone(base)
	on := map[string]hostir.Expr{}
	for _, t := range toggles {
		if t.sig {
			on[t.name] = *t.on
			continue
		}
		parts = append(parts, hostir.Literal(" "))
		if t.on == nil {
			parts = append(parts, hostir.Literal(t.name))
			continue
		}
		part := hostir.Literal(t.name)
		part.If = t.on
		parts = append(parts, part)
	}
	if len(on) > 0 {
		// an element whose classes are all toggles has no parts: an empty
		// list, never null, which the engine refuses as missing
		b.dyn(&hostir.BindClass{Parts: append([]hostir.Operand{}, joinLits(parts)...), On: on})
		return
	}
	b.static(` class="`)
	b.dyn(&hostir.Cat{Parts: joinLits(parts), Classes: true, At: w.locate(off)})
	b.static(`"`)
}

// isLitOperand reports whether o is a literal, with no condition.
func isLitOperand(o hostir.Operand) bool { return o.P == nil && o.X == nil && o.If == nil }

// classToggle is a's class:name toggle: bare, always on; with a value, on
// when it is.
func (w *irWriter) classToggle(a *jsxAttr) (classToggle, bool) {
	t := classToggle{name: strings.TrimPrefix(a.name, "class:")}
	switch a.kind {
	case 'b':
		return t, true
	case 'e':
		if x, err := parser.ParseExpr(w.text(a.expr)); err == nil && w.readsSignal(x) {
			bx, ok := w.bindExpr(a.expr, x)
			if !ok {
				return t, false
			}
			t.on, t.sig = &bx, true
			return t, true
		}
		op, ok := w.exprOperand(a.expr, "a class toggle")
		if !ok {
			return t, false
		}
		x := op.AsExpr()
		t.on = &x
		return t, true
	}
	w.unsupported(a.off, "a class toggle with a quoted value, "+a.name+",", "toggle the class by a value: "+a.name+"={on}")
	return t, false
}

// styleGroup writes a, when it is the style attribute or a style:prop of an
// element with style:prop attributes: the group's style node where it is
// written, nothing for the others. false for another attribute.
func (w *irWriter) styleGroup(b *irBuilder, el *jsxElem, a *jsxAttr) bool {
	if a.pass || a.name != "style" && !strings.HasPrefix(a.name, "style:") {
		return false
	}
	has, here := styleAt(el, a)
	if !has {
		return false
	}
	if here {
		w.styleAttr(b, el)
	}
	return true
}

// irLink is route("name", args…, query{…}) or routePath(…) as the IR's
// link (docs/design/host-engine.md, "Named routes"): the name a string
// literal, each argument and query value an expression of the IR, the
// query's keys string literals. The engine checks the name, the number
// of path parameters and the query's keys against the manifest's routes
// when the app starts, as a Go build checks them when it transpiles.
func (w *irWriter) irLink(base span, c *ast.CallExpr, whole, where string) (hostir.Expr, bool) {
	fn := c.Fun.(*ast.Ident).Name
	fail := func(n ast.Node, why, help string) (hostir.Expr, bool) {
		e := w.unfit(base.start+int(n.Pos())-1, "E0318", "%s can't be compiled for a host build: %s", whole, why)
		e.Help = help
		return hostir.Expr{}, false
	}
	if len(c.Args) == 0 || c.Ellipsis.IsValid() {
		return fail(c, fn+" takes the route's name, then its path parameters and an optional query{…}", `link by name: route("orders.order", order.id, query{"tab": tab})`)
	}
	name, ok := c.Args[0].(*ast.BasicLit)
	if !ok || name.Kind != token.STRING {
		return fail(c.Args[0], fn+"'s first argument is the route's name, a string literal, which the engine checks when the app starts", `name the route in the markup: route("orders.order", id)`)
	}
	l := &hostir.Link{Path: fn == "routePath"}
	l.Name, _ = strconv.Unquote(name.Value)
	args := c.Args[1:]
	if n := len(args); n > 0 {
		if q, ok := args[n-1].(*ast.CompositeLit); ok {
			if id, ok := q.Type.(*ast.Ident); ok && id.Name == "query" {
				args = args[:n-1]
				l.Query = map[string]hostir.Expr{}
				for _, el := range q.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					var key *ast.BasicLit
					if ok {
						key, ok = kv.Key.(*ast.BasicLit)
					}
					if !ok || key.Kind != token.STRING {
						return fail(el, "a query{…} is keys, string literals, and their values: query{\"page\": 2}", "write each query parameter as \"key\": value")
					}
					k, _ := strconv.Unquote(key.Value)
					x, ok := w.irExpr(base, kv.Value, where)
					if !ok {
						return hostir.Expr{}, false
					}
					l.Query[k] = x
				}
			}
		}
	}
	for _, a := range args {
		if q, ok := a.(*ast.CompositeLit); ok {
			return fail(q, "a query{…} is a link's last argument", `route("orders", query{"page": 2})`)
		}
		x, ok := w.irExpr(base, a, where)
		if !ok {
			return hostir.Expr{}, false
		}
		l.Args = append(l.Args, x)
	}
	return hostir.Expr{Link: l}, true
}

// indexRooted reports whether x is a member path whose root is an index or
// a composite literal: items[0].name.
func indexRooted(x ast.Expr) bool {
	for {
		switch e := ast.Unparen(x).(type) {
		case *ast.SelectorExpr:
			x = e.X
		case *ast.IndexExpr, *ast.CompositeLit:
			return true
		default:
			return false
		}
	}
}

// irIndex is x[i] as the IR's index operation, a member read as the key.
func (w *irWriter) irIndex(base span, x, i ast.Expr, where string) (hostir.Expr, bool) {
	a, ok := w.irExpr(base, x, where)
	if !ok {
		return hostir.Expr{}, false
	}
	if lit, isLit := i.(*ast.BasicLit); isLit && lit.Pos() == token.NoPos {
		s, _ := strconv.Unquote(lit.Value)
		return hostir.Operation("index", a, hostir.Expr{Lit: hostir.Literal(s).Lit}), true
	}
	k, ok := w.irExpr(base, i, where)
	if !ok {
		return hostir.Expr{}, false
	}
	return hostir.Operation("index", a, k), true
}

// compositeKind is what a composite literal of type t builds: "list", "map"
// or "struct"; "" for a type of no JSON shape.
func compositeKind(t ast.Expr) string {
	switch t := t.(type) {
	case *ast.ArrayType:
		return "list"
	case *ast.MapType:
		return "map"
	case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
		return "struct"
	case *ast.ParenExpr:
		return compositeKind(t.X)
	}
	return ""
}

// elemType is the type of the elements of a list or map type t, nil for
// another.
func elemType(t ast.Expr) ast.Expr {
	switch t := t.(type) {
	case *ast.ArrayType:
		return t.Elt
	case *ast.MapType:
		return t.Value
	}
	return nil
}

// irComposite is a composite literal as a JSON value: a slice or array a
// list, a map or a struct an object (a struct's keys its field names as
// written). A literal of constants is a literal of the IR, any other a list
// or an object operation. kind is the shape an element literal without a
// type takes from its parent's.
func (w *irWriter) irComposite(base span, c *ast.CompositeLit, kind, where string) (hostir.Expr, bool) {
	at := base.start + int(c.Pos()) - 1
	whole := "{" + strings.TrimSpace(w.text(base)) + "}"
	typ := c.Type
	if typ != nil {
		kind = compositeKind(typ)
	}
	fail := func(why string) (hostir.Expr, bool) {
		w.unfit(at, "E0318", "%s can't be compiled for a host build: %s", whole, why).
			Help = "a literal of a list, a map with string keys or a struct with named fields; compute anything else in the host"
		return hostir.Expr{}, false
	}
	if kind == "" {
		return fail("a composite literal of a type with no JSON shape")
	}
	var inner ast.Expr
	if typ != nil {
		inner = elemType(typ)
	}
	innerKind := ""
	if inner != nil {
		innerKind = compositeKind(inner)
	}
	var args []hostir.Expr
	value := func(v ast.Expr) bool {
		var e hostir.Expr
		var ok bool
		if lit, isComp := ast.Unparen(v).(*ast.CompositeLit); isComp {
			e, ok = w.irComposite(base, lit, innerKind, where)
		} else {
			e, ok = w.irExpr(base, v, where)
		}
		args = append(args, e)
		return ok
	}
	isObject := kind != "list"
	for _, el := range c.Elts {
		kv, keyed := el.(*ast.KeyValueExpr)
		switch {
		case !isObject && keyed:
			return fail("a list literal with keys")
		case isObject && !keyed:
			return fail("a " + kind + " literal's elements are key: value pairs")
		case !isObject:
			if !value(el) {
				return hostir.Expr{}, false
			}
			continue
		}
		var key string
		switch k := kv.Key.(type) {
		case *ast.BasicLit:
			if kind != "map" || k.Kind != token.STRING {
				return fail("a map's keys are string literals")
			}
			key, _ = strconv.Unquote(k.Value)
		case *ast.Ident:
			if kind != "struct" {
				return fail("a map's keys are string literals")
			}
			key = k.Name
		default:
			return fail("a " + kind + " literal's keys are " + map[string]string{"map": "string literals", "struct": "field names"}[kind])
		}
		args = append(args, hostir.Expr{Lit: hostir.Literal(key).Lit})
		if !value(kv.Value) {
			return hostir.Expr{}, false
		}
	}
	op := "list"
	if isObject {
		op = "object"
	}
	for _, a := range args {
		if a.Op != "" || a.P != nil || a.Sig != nil || a.Call != nil || a.Link != nil {
			return hostir.Operation(op, args...), true
		}
	}
	var b strings.Builder
	open, closer := byte('['), byte(']')
	if isObject {
		open, closer = '{', '}'
	}
	b.WriteByte(open)
	for i, a := range args {
		if i > 0 {
			sep := byte(',')
			if isObject && i%2 == 1 {
				sep = ':'
			}
			b.WriteByte(sep)
		}
		b.Write(a.Lit)
	}
	b.WriteByte(closer)
	return hostir.Expr{Lit: json.RawMessage(b.String())}, true
}
