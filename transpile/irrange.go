package transpile

import (
	"go/ast"
	"go/token"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A loop over a whole number, as Go ranges over an integer (for range 4,
// for i := range n, for range len(xs)): a for node with a count in place of
// the list. A path is left to the loop over a list, which the engine counts
// when the path holds a number and the loop names no item.

// countLoop writes the loop a range over an expression that is no path as a
// count: false when the range is over a path, which loop writes.
func (w *irWriter) countLoop(b *irBuilder, n *jsxBlock, rs *ast.RangeStmt, key *ast.Ident, bare bool) bool {
	if _, why := irPath(rs.X); why == "" {
		return false
	}
	head := n.heads[0]
	if !bare && (key == nil || rs.Tok != token.DEFINE) {
		return false
	}
	x, ok := w.irExpr(head, rs.X, "a loop's count")
	if !ok {
		return true
	}
	as := "_"
	if key != nil && key.Name != "_" {
		as = key.Name
		if !w.bindable(head.start, as) {
			return true
		}
	}
	node := &hostir.For{Count: &hostir.Operand{}, As: as, At: w.locate(head.start)}
	*node.Count = exprOperand(x)
	w.loops = append(w.loops, as)
	w.loopSrc = append(w.loopSrc, HostLoop{Value: as})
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
	return true
}
