package transpile

import (
	"go/ast"
	"slices"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Calls of the packages a host template's script imports (hostimports.go):
// pkg.Func(args), a constant or a variable pkg.Name, and the methods and
// fields of what they return, pkg.New(x).Format("TZS"), compile to a call
// expression (hostir.FuncCall) named by the package's import path and the
// member.

// importName is the import name x's chain starts with, "" when it starts
// with none: an identifier the script imports and no loop around the
// expression binds.
func (w *irWriter) importName(id *ast.Ident) string {
	if w.imports == nil || slices.Contains(w.loops, id.Name) {
		return ""
	}
	if _, ok := w.imports[id.Name]; ok {
		w.used[id.Name] = true
		return id.Name
	}
	return ""
}

// importRoot reports whether x holds a reference to an imported package.
func (w *irWriter) importRoot(x ast.Expr) bool {
	if w.imports == nil {
		return false
	}
	found := false
	ast.Inspect(x, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && w.importName(id) != "" {
				found = true
			}
		}
		return !found
	})
	return found
}

// peelImport splits x, a chain over an imported package's member, into the
// member's call and the steps over its result; false when x's chain doesn't
// start with an import.
func (w *irWriter) peelImport(x ast.Expr) (name string, args []ast.Expr, steps []importStep, ok bool) {
	switch e := ast.Unparen(x).(type) {
	case *ast.CallExpr:
		sel, isSel := ast.Unparen(e.Fun).(*ast.SelectorExpr)
		if !isSel {
			return
		}
		if id, isID := sel.X.(*ast.Ident); isID {
			if n := w.importName(id); n != "" {
				return w.imports[n] + "." + sel.Sel.Name, e.Args, nil, true
			}
		}
		name, args, steps, ok = w.peelImport(sel.X)
		if ok {
			steps = append(steps, importStep{name: sel.Sel.Name, args: e.Args, call: e})
		}
	case *ast.SelectorExpr:
		if id, isID := e.X.(*ast.Ident); isID {
			if n := w.importName(id); n != "" {
				return w.imports[n] + "." + e.Sel.Name, nil, nil, true
			}
			return
		}
		name, args, steps, ok = w.peelImport(e.X)
		if ok {
			steps = append(steps, importStep{name: e.Sel.Name, field: true})
		}
	}
	return
}

type importStep struct {
	name  string
	field bool
	args  []ast.Expr
	call  *ast.CallExpr
}

// irImportCall is x, when it starts with an imported package, as a call
// expression; handled is false when it doesn't.
func (w *irWriter) irImportCall(base span, x ast.Expr, whole, where string) (e hostir.Expr, ok, handled bool) {
	name, args, steps, handled := w.peelImport(x)
	if !handled {
		return hostir.Expr{}, false, false
	}
	at := base.start + int(x.Pos()) - 1
	if c, isCall := ast.Unparen(x).(*ast.CallExpr); isCall && c.Ellipsis.IsValid() {
		w.unfit(at, "E0318", "%s can't be compiled for a host build: a call of %s spreads its arguments (…)", whole, name)
		return hostir.Expr{}, false, true
	}
	list := func(xs []ast.Expr) ([]hostir.Expr, bool) {
		var out []hostir.Expr
		for _, a := range xs {
			v, ok := w.irExpr(base, a, where)
			if !ok {
				return nil, false
			}
			out = append(out, v)
		}
		return out, true
	}
	call := &hostir.FuncCall{Name: name}
	var ok2 bool
	if call.Args, ok2 = list(args); !ok2 {
		return hostir.Expr{}, false, true
	}
	for _, s := range steps {
		if s.call != nil && s.call.Ellipsis.IsValid() {
			w.unfit(at, "E0318", "%s can't be compiled for a host build: a call of %s spreads its arguments (…)", whole, s.name)
			return hostir.Expr{}, false, true
		}
		st := hostir.FuncStep{Name: s.name, Field: s.field}
		if st.Args, ok2 = list(s.args); !ok2 {
			return hostir.Expr{}, false, true
		}
		call.Then = append(call.Then, st)
	}
	return hostir.Expr{Call: call}, true, true
}

// unimported is the import path of the standard library package id names
// when the template calls it without importing it; "" when id names none,
// or several: a state field or a loop's item is read by its path.
func (w *irWriter) unimported(id *ast.Ident) string {
	if !w.goHost || slices.Contains(w.loops, id.Name) || w.imports[id.Name] != "" {
		return ""
	}
	if paths := stdPackages()[id.Name]; len(paths) == 1 {
		return paths[0]
	}
	return ""
}

// callsUnimported reports whether c is a call pkg.Name(…) of a standard
// library package the template doesn't import.
func (w *irWriter) callsUnimported(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && w.unimported(id) != ""
}
