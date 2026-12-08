package transpile

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A loop over a whole number, as Go ranges over an integer (for range 4,
// for i := range n, for range len(xs)): a for node with a count in place of
// the list. A path is left to the loop over a list, which the engine counts
// when the path holds a number and the loop names no item.

// countLoop writes the loop a range over an expression that is no path as a
// count: false when the range is over a path, which loop writes.
func (w *irWriter) countLoop(b *irBuilder, n *jsxBlock, rs *ast.RangeStmt, key *ast.Ident, bare bool) bool {
	head := n.heads[0]
	if p, why := irPath(rs.X); why == "" {
		return !bare && w.pathCount(b, n, rs, key, p)
	}
	if !bare && (key == nil || rs.Tok != token.DEFINE) {
		return false
	}
	x, ok := w.irExpr(head, rs.X, "a loop's count")
	if !ok {
		return true
	}
	w.countNode(b, n, key, exprOperand(x))
	return true
}

// pathCount writes for i := range path, with only the index named, as a
// loop over a count when the path's type is known to be a list or a whole
// number: i is then the number the loop counts, which key={i} keys by, as a
// Go shape does. false for a path of unknown type or another kind, which
// loop writes as a loop over the path.
func (w *irWriter) pathCount(b *irBuilder, n *jsxBlock, rs *ast.RangeStmt, key *ast.Ident, p hostir.Path) bool {
	if key == nil || key.Name == "_" || rs.Tok != token.DEFINE || rs.Value != nil {
		return false
	}
	t := w.pathType(p)
	if !t.checked() {
		return false
	}
	var count hostir.Operand
	switch {
	case t.Kind == TypeList:
		count = hostir.Expression(hostir.Operation("len", hostir.Expr{P: p}))
	case t.Kind == TypeBasic && (strings.HasPrefix(t.Name, "int") || strings.HasPrefix(t.Name, "uint")):
		count = hostir.Operand{P: p}
	default:
		return false
	}
	head := n.heads[0]
	if !w.serverPath(head.start, p, "a loop") || !w.read(head.start, p, "") {
		return true
	}
	w.countNode(b, n, key, count)
	return true
}

// countNode writes the loop over count, its index named by key (nil or _:
// none).
func (w *irWriter) countNode(b *irBuilder, n *jsxBlock, key *ast.Ident, count hostir.Operand) {
	head := n.heads[0]
	as := "_"
	if key != nil && key.Name != "_" {
		as = key.Name
		if !w.bindable(head.start, as) {
			return
		}
	}
	node := &hostir.For{Count: &count, As: as, At: w.locate(head.start)}
	w.loops = append(w.loops, as)
	w.loopSrc = append(w.loopSrc, HostLoop{Value: as})
	w.bindType(as, HostTypeInt)
	w.guard++
	defer func() {
		w.loops, w.guard, w.loopSrc = w.loops[:len(w.loops)-1], w.guard-1, w.loopSrc[:len(w.loopSrc)-1]
	}()
	w.lastKey = nil
	if k := w.itemKey(n.bodies[0], as); k != nil && as != "_" {
		node.Key = k
	}
	keyAttr := w.lastKey
	body := &irBuilder{}
	w.nodes(body, n.bodies[0], false)
	node.Tree = body.tree()
	if p, ok := w.keyAt[keyAttr]; ok && keyAttr != nil && node.Key != nil && p.b == body {
		node.KeyAt = []int{p.i, p.off}
	}
	b.dyn(node)
}
