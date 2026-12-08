package transpile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Markup funcs in a host build (docs/ui/templates.md, "Markup Funcs"): a
// func literal whose body is markup, bound by a statement or set on a
// component's prop, is a slot value: its body, with the names its
// parameters take.
//
//	card := func(p Person) { <b>{p.Name}</b> }      a let of a slot expression
//	{card(person)}                                   a cslot of the name
//	<List row={card}/>  <List row={func(p Person) { <i>{p.Email}</i> }}/>

// mfuncParams are the parameter names of the func literal whose header is
// the source text header (everything before its body's brace).
func mfuncParams(header string) ([]string, bool) {
	x, err := parser.ParseExpr(header + " {}")
	if err != nil {
		return nil, false
	}
	fl, ok := x.(*ast.FuncLit)
	if !ok {
		return nil, false
	}
	var names []string
	for _, f := range fl.Type.Params.List {
		if len(f.Names) == 0 {
			names = append(names, "_")
		}
		for _, n := range f.Names {
			names = append(names, n.Name)
		}
	}
	return names, true
}

// mfuncSlot is the slot expression of the markup func literal at off.
func (w *irWriter) mfuncSlot(off int) (*hostir.SlotArg, bool) {
	t := w.f.mfns[off]
	if t == nil {
		return nil, false
	}
	params, ok := mfuncParams(string(w.f.src[off:t.root.start]))
	if !ok {
		return nil, false
	}
	bound := len(w.loops)
	w.loops = append(w.loops, params...)
	cb := &irBuilder{}
	w.guard++
	w.nodes(cb, t.root.kids, false)
	w.guard--
	w.loops = w.loops[:bound]
	return &hostir.SlotArg{Tree: cb.tree(), Let: params}, true
}

// markupFuncLet writes the statement text when it binds a markup func
// literal: a let of its slot. false for another statement.
func (w *irWriter) markupFuncLet(b *irBuilder, head span, text string) bool {
	if w.markupFuncVar(b, head, text) {
		return true
	}
	i := strings.Index(text, "func")
	if i < 0 {
		return false
	}
	lhs := strings.TrimSpace(text[:i])
	define := strings.HasSuffix(lhs, ":=")
	if !define && !strings.HasSuffix(lhs, "=") {
		return false
	}
	name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(lhs, ":="), "="))
	if !token.IsIdentifier(name) || name == "_" {
		return false
	}
	slot, ok := w.mfuncSlot(head.start + i)
	if !ok {
		return false
	}
	if define {
		w.guardName(head.start, name)
	}
	b.dyn(&hostir.Let{Name: name, X: hostir.Expr{Slot: slot}, Set: !define})
	if define {
		w.loops = append(w.loops, name)
		w.lets++
		if w.mfuncs == nil {
			w.mfuncs = map[string]int{}
		}
		w.mfuncs[name] = len(slot.Let)
	}
	return true
}

// mfuncHole writes the hole {name(args)} that calls a markup func bound
// in the template: a cslot of the name. false for another hole.
func (w *irWriter) mfuncHole(b *irBuilder, n *jsxHole) bool {
	if len(w.mfuncs) == 0 {
		return false
	}
	x, err := parser.ParseExpr(w.text(n.expr))
	if err != nil {
		return false
	}
	call, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || !containsName(w.loops, id.Name) {
		return false
	}
	if _, isFn := w.mfuncs[id.Name]; !isFn {
		return false
	}
	node := &hostir.CSlot{P: hostir.Path{id.Name}}
	for _, a := range call.Args {
		e, good := w.irExpr(n.expr, a, "a markup func's value")
		if !good {
			return true
		}
		node.Args = append(node.Args, exprOperand(e))
	}
	b.dyn(node)
	return true
}

func containsName(names []string, n string) bool {
	for _, x := range names {
		if x == n {
			return true
		}
	}
	return false
}

// markupFuncVar writes var name func(params) ui.Node: the declaration of a
// markup func assigned later, which lets its body (or another func's) call
// it by name, as a recursive func does. The name is bound to nothing until
// the assignment.
func (w *irWriter) markupFuncVar(b *irBuilder, head span, text string) bool {
	if !strings.HasPrefix(strings.TrimSpace(text), "var ") {
		return false
	}
	file, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() {\n"+text+"\n}\n", 0)
	if err != nil {
		return false
	}
	body := file.Decls[0].(*ast.FuncDecl).Body.List
	if len(body) != 1 {
		return false
	}
	ds, ok := body[0].(*ast.DeclStmt)
	if !ok {
		return false
	}
	gd, ok := ds.Decl.(*ast.GenDecl)
	if !ok || gd.Tok != token.VAR || len(gd.Specs) != 1 {
		return false
	}
	vs := gd.Specs[0].(*ast.ValueSpec)
	ft, ok := vs.Type.(*ast.FuncType)
	if !ok || len(vs.Names) != 1 || len(vs.Values) > 0 || ft.Results == nil || len(ft.Results.List) != 1 {
		return false
	}
	name := vs.Names[0].Name
	if name == "_" {
		return false
	}
	arity := 0
	for _, f := range ft.Params.List {
		arity += max(len(f.Names), 1)
	}
	w.guardName(head.start, name)
	b.dyn(&hostir.Let{Name: name, X: hostir.Expr{Lit: hostir.Literal(nil).Lit}})
	w.loops = append(w.loops, name)
	w.lets++
	if w.mfuncs == nil {
		w.mfuncs = map[string]int{}
	}
	w.mfuncs[name] = arity
	return true
}
