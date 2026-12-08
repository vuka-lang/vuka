package transpile

import (
	"go/ast"
	"go/token"
	"strconv"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Pseudo calls are what the compiler writes into the markup it expands a
// component from (irmodalof.go); a template written by hand can't use them
// to any end, they begin with two underscores:
//
//	__sigval(open)          a synced signal's replica, read by the server
//	__autoid("place")       the id of the tag at that place
//	__suffix(id, "title")   the id's part, as ID.Suffix("title")

func isPseudoCall(c *ast.CallExpr) bool {
	id, ok := c.Fun.(*ast.Ident)
	return ok && (id.Name == "__sigval" || id.Name == "__autoid" || id.Name == "__suffix")
}

func (w *irWriter) irPseudo(base span, c *ast.CallExpr, whole, where string) (hostir.Expr, bool) {
	name := c.Fun.(*ast.Ident).Name
	at := base.start + int(c.Pos()) - 1
	fail := func(msg string) (hostir.Expr, bool) {
		w.errs.add("E0318", w.f.at(at), "%s can't be compiled for a host build: %s", whole, msg)
		return hostir.Expr{}, false
	}
	str := func(i int) (string, bool) {
		if i >= len(c.Args) {
			return "", false
		}
		l, ok := c.Args[i].(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(l.Value)
		return s, err == nil
	}
	switch name {
	case "__sigval":
		if len(c.Args) != 1 {
			return fail("__sigval reads a signal of the page")
		}
		id, ok := c.Args[0].(*ast.Ident)
		if !ok || !w.signals[id.Name] {
			return fail("__sigval reads a signal of the page")
		}
		return hostir.Expr{SigVal: hostir.Path{id.Name}}, true
	case "__autoid":
		place, ok := str(0)
		if len(c.Args) != 1 || !ok {
			return fail("__autoid takes a place")
		}
		return hostir.Operation("autoid", hostir.Expr{Lit: hostir.Literal(place).Lit}), true
	}
	part, ok := str(1)
	if len(c.Args) != 2 || !ok {
		return fail("__suffix takes an id and a part")
	}
	id, ok := w.irExpr(base, c.Args[0], where)
	if !ok {
		return hostir.Expr{}, false
	}
	return hostir.Operation("suffix", id, hostir.Expr{Lit: hostir.Literal(part).Lit}), true
}

// hasPseudo reports whether x calls a pseudo function.
func hasPseudo(x ast.Expr) bool {
	found := false
	ast.Inspect(x, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && isPseudoCall(c) {
			found = true
		}
		return !found
	})
	return found
}
