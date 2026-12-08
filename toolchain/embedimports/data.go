package embedimports

import (
	"fmt"
	"go/ast"
	"go/types"
)

// dataChecks reports the arguments and the result of the expression's calls
// of imported packages that aren't data: what crosses between the markup
// and the host is JSON.
func (a *Analysis) dataChecks() {
	var calls []*ast.CallExpr
	ast.Inspect(a.Expr, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && a.importRooted(c.Fun) {
			calls = append(calls, c)
		}
		return true
	})
	for _, c := range calls {
		ftv, ok := a.Info.Types[c.Fun]
		if !ok || ftv.IsBuiltin() {
			continue
		}
		name := exprName(c.Fun)
		for _, arg := range c.Args {
			tv, ok := a.Info.Types[arg]
			if !ok || tv.Type == nil {
				continue
			}
			if why := notData(tv.Type); why != "" {
				a.Diags = append(a.Diags, Diag{Off: a.Off(arg.Pos()), Len: int(arg.End() - arg.Pos()), Code: CodeData,
					Msg: fmt.Sprintf("the argument of %s is %s: %s; markup passes data: strings, numbers, bools, times, lists, maps and structs of them", name, tv.Type, why)})
			}
		}
	}
	root := a.Expr
	if !a.importRooted(root) {
		return
	}
	tv, ok := a.Info.Types[root]
	if !ok || tv.Type == nil || tv.IsType() {
		return
	}
	t := tv.Type
	if tup, ok := t.(*types.Tuple); ok {
		if tup.Len() != 2 || !isError(tup.At(1).Type()) {
			a.Diags = append(a.Diags, Diag{Off: a.Off(root.Pos()), Len: int(root.End() - root.Pos()), Code: CodeData,
				Msg: fmt.Sprintf("%s returns %d values: a call in markup returns one, or one and an error", exprName(callee(root)), tup.Len())})
			return
		}
		t = tup.At(0).Type()
	}
	if why := notData(t); why != "" {
		a.Diags = append(a.Diags, Diag{Off: a.Off(root.Pos()), Len: int(root.End() - root.Pos()), Code: CodeData,
			Msg: fmt.Sprintf("%s is %s: %s; markup shows data: strings, numbers, bools, times, lists, maps and structs of them", exprName(callee(root)), t, why)})
	}
}

func callee(x ast.Expr) ast.Expr {
	if c, ok := x.(*ast.CallExpr); ok {
		return c.Fun
	}
	return x
}

// importRooted reports whether x is a chain of calls, fields and methods
// starting at an imported package's member.
func (a *Analysis) importRooted(x ast.Expr) bool {
	for {
		switch e := ast.Unparen(x).(type) {
		case *ast.CallExpr:
			if id, ok := ast.Unparen(e.Fun).(*ast.Ident); ok && a.Methods[id.Name] && !a.loops[id.Name] {
				return true
			}
			x = e.Fun
		case *ast.SelectorExpr:
			if id, ok := e.X.(*ast.Ident); ok {
				if _, isPkg := a.Info.Uses[id].(*types.PkgName); isPkg {
					return true
				}
			}
			x = e.X
		default:
			return false
		}
	}
}

func exprName(x ast.Expr) string {
	switch e := x.(type) {
	case *ast.SelectorExpr:
		return exprName(e.X) + "." + e.Sel.Name
	case *ast.Ident:
		return e.Name
	case *ast.CallExpr:
		return exprName(e.Fun) + "(…)"
	}
	return "the expression"
}

func isError(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() == nil && n.Obj().Name() == "error"
}

// notData is why t can't cross between markup and the host, "" when it
// can.
func notData(t types.Type) string { return notDataIn(t, map[types.Type]bool{}) }

func notDataIn(t types.Type, seen map[types.Type]bool) string {
	if seen[t] {
		return ""
	}
	seen[t] = true
	if n, ok := t.(*types.Named); ok {
		if o := n.Obj(); o.Pkg() != nil && o.Pkg().Path() == "time" && (o.Name() == "Time" || o.Name() == "Duration") {
			return ""
		}
		if isError(t) {
			return "an error isn't data"
		}
		if marshals(n) {
			return ""
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.UnsafePointer:
			return "an unsafe pointer isn't data"
		case types.Complex64, types.Complex128, types.UntypedComplex:
			return "a complex number isn't data"
		}
		return ""
	case *types.Pointer:
		return notDataIn(u.Elem(), seen)
	case *types.Slice:
		return notDataIn(u.Elem(), seen)
	case *types.Array:
		return notDataIn(u.Elem(), seen)
	case *types.Map:
		if why := notDataIn(u.Key(), seen); why != "" {
			return why
		}
		return notDataIn(u.Elem(), seen)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if f := u.Field(i); f.Exported() {
				if why := notDataIn(f.Type(), seen); why != "" {
					return "its field " + f.Name() + " is " + f.Type().String() + ", and " + why
				}
			}
		}
		return ""
	case *types.Interface:
		if u.NumMethods() == 0 {
			return ""
		}
		return "an interface with methods can't be built from data"
	case *types.Chan:
		return "a channel isn't data"
	case *types.Signature:
		return "a func isn't data"
	case *types.Tuple:
		return "several values aren't data"
	}
	return "it isn't data"
}

// marshals reports whether *n or n has MarshalJSON or MarshalText: it
// writes itself as data.
func marshals(n *types.Named) bool {
	ms := types.NewMethodSet(types.NewPointer(n))
	for i := 0; i < ms.Len(); i++ {
		if m := ms.At(i).Obj().Name(); m == "MarshalJSON" || m == "MarshalText" {
			return true
		}
	}
	return false
}
