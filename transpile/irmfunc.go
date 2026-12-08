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
