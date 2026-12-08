package transpile

import (
	"go/ast"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A component that declares its own Fallthrough field takes everything its
// tag passes on, as one that declares Attrs does, and writes it where it
// likes, as full vuka's does with the methods of ui.Fallthrough:
//
//	<div {Fallthrough.Attrs()...} class={Fallthrough.Merge("card ", Tone)}>
//	<input {Fallthrough.All()...} disabled={Fallthrough.Or("disabled", Busy)}>
//
// Class, Merge, Has and Or are the operations ftclass, ftmerge, fthas and
// ftor over the param.

var fallMethods = map[string]string{"Class": "ftclass", "Merge": "ftmerge", "Has": "fthas", "Or": "ftor"}

// fallCall is the operation of c when it calls a method of the component's
// Fallthrough field, "" for another call.
func (w *irWriter) fallCall(c *ast.CallExpr) string {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || !w.comp {
		return ""
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Name != "Fallthrough" {
		return ""
	}
	if name, ok := w.attrsParam(); !ok || name != "Fallthrough" {
		return ""
	}
	return fallMethods[sel.Sel.Name]
}

func (w *irWriter) fallOperation(base span, c *ast.CallExpr, op, where string) (hostir.Expr, bool) {
	args := []hostir.Expr{{P: hostir.Path{"Fallthrough"}}}
	if !w.read(base.start+int(c.Pos())-1, hostir.Path{"Fallthrough"}, "") {
		return hostir.Expr{}, false
	}
	for _, a := range c.Args {
		x, ok := w.irExpr(base, a, where)
		if !ok {
			return hostir.Expr{}, false
		}
		args = append(args, x)
	}
	return hostir.Operation(op, args...), true
}
