package transpile

import (
	"go/parser"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// An upload field's control in a host template (docs/design/host-engine.md,
// "Uploads"): <input type="file" upload={avatar}> names the component's
// state field of kind upload, and the engine renders the control a Go
// form's ui.File field renders — the file input the browser runtime sends a
// chosen file from, with its progress bar — where the element stands. The
// field's accept list and sizes are the host's declaration of it, not the
// markup's; class (static) adds classes to the control's box.

// uploadAttr is an input's upload attribute; nil without one.
func (w *irWriter) uploadAttr(el *jsxElem) *jsxAttr {
	for _, a := range el.attrs {
		if a.name == "upload" && !a.pass {
			return a
		}
	}
	return nil
}

// upload writes an <input upload={field}> as an Upload node, or reports
// what keeps it from being one.
func (w *irWriter) upload(b *irBuilder, el *jsxElem) {
	at := w.uploadAttr(el)
	switch {
	case w.layout:
		w.unsupported(at.off, "an upload control in a layout,", "a host layout is stateless: put the file input in the page")
		return
	case w.comp:
		w.unsupported(at.off, "an upload control in a component's template,", "put the file input in the page: an upload field is the page's state")
		return
	case len(w.loops) > w.lets:
		w.unsupported(at.off, "an upload control inside a for,", "a field's control renders once: put it outside the loop")
		return
	case at.kind != 'e':
		w.unsupported(at.off, "upload without a field, "+w.writtenName(at)+",", "name the upload field: <input type=\"file\" upload={avatar}>")
		return
	}
	var class string
	typed := false
	for _, a := range el.attrs {
		switch {
		case a == at:
		case a.name == "type" && a.kind == 's' && strings.EqualFold(a.val, "file"):
			typed = true
		case (a.name == "class" || a.name == "className") && a.kind == 's':
			class = strings.TrimSpace(class + " " + a.val)
		default:
			w.unsupported(a.off, "the attribute "+w.writtenName(a)+" on an upload control", `the engine renders the control: give it type="file", upload={field} and a static class, and style it by its box (.vk-file)`)
			return
		}
	}
	if !typed {
		w.unsupported(el.start, "an upload control without type=\"file\"", `write <input type="file" upload={avatar}>`)
		return
	}
	text := strings.TrimSpace(w.text(at.expr))
	x, err := parser.ParseExpr(text)
	op, why := hostir.Operand{}, "no field"
	if err == nil {
		op, why = irOperand(x)
	}
	if why != "" || op.P == nil || len(op.P) != 1 {
		w.unfit(at.expr.start, "E0318", "upload={%s} can't be compiled for a host build: it names an upload field of the component's state, upload={avatar}", text)
		return
	}
	if !w.read(at.expr.start, op.P, "") {
		return
	}
	b.dyn(&hostir.Upload{Field: op.P[0], Class: class})
}
