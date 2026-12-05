package transpile

import "github.com/vuka-lang/vuka/v2/transpile/hostir"

// classMerge writes an element's class that is a class list, class={a,
// "b"}, as a Go component writes it: ui.MergeClasses of the list's values,
// a later Tailwind utility winning over an earlier one it conflicts with.
// It compiles to a cat with "merge":"tailwind", a part per value; the
// engine runs the merge the Go backend runs, so the two write the same
// classes. A value that is null or false adds nothing, so a value may be
// chosen by a condition: class={base, variant == "outline" && "border"}.
//
// A class list beside another class attribute or a class:name toggle is
// E0317: Go merges the list alone and joins the rest to it, which one list
// holding every value says plainly. false when the element's class isn't a
// class list.
func (w *irWriter) classMerge(b *irBuilder, el *jsxElem) bool {
	var list *jsxAttr
	n := 0
	for _, a := range el.attrs {
		if a.pass || !isClassAttr(a) {
			continue
		}
		n++
		if a.classList && list == nil {
			list = a
		}
	}
	if list == nil {
		return false
	}
	if n > 1 {
		w.unsupported(list.off, "a class list beside another class attribute or a class:name toggle", `put every class in the one list: class={"w-12", base, on && "active"}`)
		return true
	}
	var parts []hostir.Operand
	for _, it := range w.listItems(list.expr) {
		op, ok := w.exprOperand(it, "a class")
		if !ok {
			return true
		}
		parts = append(parts, op)
	}
	b.static(` class="`)
	b.dyn(&hostir.Cat{Parts: parts, Merge: hostir.MergeTailwind, At: w.locate(list.off)})
	b.static(`"`)
	return true
}
