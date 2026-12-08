package transpile

import (
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A form's own markup in a host template (docs/design/host-engine.md,
// "Forms"): <form for={signup}> is the form's element, and inside a form
// (it or a <ui.Form>), <label for={signup.email}/> and <input
// model={signup.email}/>, <textarea model> and <select model> are a field's
// label and control, each compiled to the kit component that writes what a
// Go form's tags write. They are kit nodes (ui.FormElement, ui.FormLabel,
// ui.FormControl), so a build without the kit refuses them as it refuses
// any <ui.…> tag; a form field is named by its path in the state, the form
// and its field, for={signup.email}.

// irForms is what the writer knows of the forms it is inside.
type irForms struct {
	formDepth int        // the <form for> and <ui.Form> elements being written
	groups    []*jsxAttr // the for of the <fieldset for> elements being written
}

func init() { onElement(formTags) }

// The attributes a form's tags keep for themselves, beyond the global
// ones a kit component forwards: a <form for> element's, and a control's.
var (
	formAttrs    = map[string]bool{"autocomplete": true, "enctype": true, "target": true, "name": true, "accept-charset": true, "novalidate": true}
	controlAttrs = map[string]bool{"placeholder": true, "name": true, "autocomplete": true, "disabled": true, "readonly": true, "required": true, "min": true, "max": true,
		"step": true, "minlength": true, "maxlength": true, "pattern": true, "rows": true, "cols": true, "inputmode": true, "multiple": true, "size": true,
		"accept": true, "list": true, "wrap": true, "form": true}
)

// formForwards reports whether the form tag comp forwards the attribute name.
func formForwards(comp, name string) bool {
	switch comp {
	case "ui.FormElement":
		return formAttrs[name]
	case "ui.FormControl", "ui.FormBound":
		return controlAttrs[name] || comp == "ui.FormBound" && name == "type"
	}
	return false
}

// formTags takes the form element and, inside one, the label and the
// controls of its fields.
func formTags(w *irWriter, b *irBuilder, el *jsxElem) bool {
	if HostKit == nil || el.comp != nil && el.tag != "form" && !strings.HasPrefix(el.tag, "ui.") {
		return false
	}
	switch {
	case el.tag == "ui.Form" && w.kitTag(el):
		w.inForm(func() { w.kit(b, el) })
		return true
	case w.formDepth > 0 && strings.HasPrefix(el.tag, "ui.") && w.kitTag(el) && w.scopedFor(el) != nil:
		kel := *el
		kel.attrs = nil
		for _, a := range el.attrs {
			if a == w.scopedFor(el) {
				na := *a
				na.viaPath = w.f.chainText(&na)
				na.ref, na.scope = false, nil
				kel.attrs = append(kel.attrs, &na)
				continue
			}
			kel.attrs = append(kel.attrs, a)
		}
		w.kit(b, &kel)
		return true
	case el.tag == "form" && w.exprAttr(el, "for") != nil:
		w.formElement(b, el)
		return true
	case w.formDepth > 0 && el.tag == "label" && w.refAttr(el) != nil:
		w.kitAs(b, el, "ui.FormLabel", nil)
		return true
	case w.formDepth > 0 && (el.tag == "input" || el.tag == "textarea" || el.tag == "select") && w.modelAttr(el) != nil:
		w.formControl(b, el)
		return true
	case w.formDepth > 0 && el.tag == "fieldset" && w.refAttr(el) != nil:
		at := w.refAttr(el)
		w.groups = append(w.groups, at)
		w.kitAs(b, el, "ui.FormFieldGroup", nil)
		w.groups = w.groups[:len(w.groups)-1]
		return true
	case w.formDepth > 0 && len(w.groups) > 0 && el.tag == "legend" && !hasContent(el.kids):
		kel := *el
		kel.tag, kel.kids, kel.attrs = "ui.FormLegend", nil, nil
		for _, a := range el.attrs {
			if a.name == "class" || a.name == "className" {
				kel.attrs = append(kel.attrs, a)
			}
		}
		na := *w.groups[len(w.groups)-1]
		na.name, na.ref, na.scope, na.model = "for", false, nil, false
		kel.attrs = append(kel.attrs, &na)
		w.kit(b, &kel)
		return true
	case el.tag != "form" && el.tag != "label" && formBoundTags[el.tag] && w.exprAttr(el, "form") != nil:
		w.formBound(b, el)
		return true
	}
	return false
}

// formBoundTags are the elements a form={…} attribute associates with a form
// outside them.
var formBoundTags = map[string]bool{"button": true, "input": true, "select": true, "textarea": true, "fieldset": true, "output": true}

// formBound writes <button form={signup}>: a control outside its form that
// belongs to it.
func (w *irWriter) formBound(b *irBuilder, el *jsxElem) {
	kel := *el
	kel.tag = "ui.FormBound"
	kel.attrs = nil
	for _, a := range el.attrs {
		switch {
		case a.name == "form" && a.kind == 'e':
			na := *a
			na.name, na.ref, na.of, na.scope, na.model = "for", false, false, nil, false
			kel.attrs = append(kel.attrs, &na)
		default:
			kel.attrs = append(kel.attrs, a)
		}
	}
	if el.tag != "button" {
		kel.attrs = append(kel.attrs, &jsxAttr{name: "tag", off: el.start, kind: 's', val: el.tag})
	}
	w.kit(b, &kel)
}

func (w *irWriter) inForm(f func()) {
	w.formDepth++
	defer func() { w.formDepth-- }()
	f()
}

// exprAttr is the element's attribute name written with an expression.
func (w *irWriter) exprAttr(el *jsxElem, name string) *jsxAttr {
	for _, a := range el.attrs {
		if a.name == name && a.kind == 'e' && !a.pass {
			return a
		}
	}
	return nil
}

// scopedFor is a kit tag's for attribute written relative to the <fieldset
// for> around it: <ui.Field for={City}/>.
func (w *irWriter) scopedFor(el *jsxElem) *jsxAttr {
	for _, a := range el.attrs {
		if a.name == "for" && a.kind == 'e' && a.scope != nil {
			return a
		}
	}
	return nil
}

// refAttr is the element's for attribute when it names a field, as the
// parser marks it.
func (w *irWriter) refAttr(el *jsxElem) *jsxAttr {
	for _, a := range el.attrs {
		if a.name == "for" && a.ref && a.kind == 'e' && !a.pass {
			return a
		}
	}
	return nil
}

// modelAttr is the element's model attribute, with or without modifiers
// (model.lazy).
func (w *irWriter) modelAttr(el *jsxElem) *jsxAttr {
	for _, a := range el.attrs {
		if a.model && a.kind == 'e' && !a.pass {
			return a
		}
	}
	return nil
}

// formElement writes <form for={signup}>: the form's own element, with the
// attributes the tag gives it.
func (w *irWriter) formElement(b *irBuilder, el *jsxElem) {
	w.inForm(func() { w.kitAs(b, el, "ui.FormElement", nil) })
}

// formControl writes <input|textarea|select model={signup.email}>.
func (w *irWriter) formControl(b *irBuilder, el *jsxElem) {
	if el.tag == "select" && hasContent(el.kids) {
		w.unsupported(el.start, "a <select model={…}> with options of its own in a host form,", "the options are the field's choices: a <Field>Choices method, or choices in its declaration")
		return
	}
	if el.tag == "textarea" && hasContent(el.kids) {
		w.unsupported(el.start, "a <textarea model={…}> with content in a host form,", "its content is the field's value")
		return
	}
	var extra []*jsxAttr
	for _, m := range strings.Split(w.modelAttr(el).mods, ",") {
		if m != "" {
			extra = append(extra, &jsxAttr{name: m, off: w.modelAttr(el).off, kind: 'b'})
		}
	}
	if el.tag != "input" {
		extra = append(extra, &jsxAttr{name: "tag", off: el.start, kind: 's', val: el.tag})
	}
	w.kitAs(b, el, "ui.FormControl", extra)
}

// kitAs writes el as the kit component comp: its model or for attribute
// the field, the others its props, or forwarded as the component's own
// attributes. extra are props the tag implies.
func (w *irWriter) kitAs(b *irBuilder, el *jsxElem, comp string, extra []*jsxAttr) {
	kel := *el
	kel.tag = comp
	kel.attrs = nil
	for _, a := range el.attrs {
		switch {
		case a.model || a.name == "for" && a.kind == 'e':
			na := *a
			if a.scope != nil {
				na.viaPath = w.f.chainText(&na)
			}
			na.name, na.model, na.mods, na.ref, na.scope = "for", false, "", false, nil
			kel.attrs = append(kel.attrs, &na)
		default:
			kel.attrs = append(kel.attrs, a)
		}
	}
	kel.attrs = append(kel.attrs, extra...)
	w.kit(b, &kel)
}

// joinFormPath is a form path as the host form names it: a field of a group
// is one name, its path's segments joined, signup.Address.Street being
// signup.Address_Street.
func joinFormPath(op hostir.Operand, p *hostir.KitProp) hostir.Operand {
	if p != nil && p.Kind == "form" && len(op.P) > 2 {
		op.P = hostir.Path{op.P[0], strings.Join(op.P[1:], "_")}
	}
	return op
}
