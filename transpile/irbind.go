package transpile

import (
	"go/ast"
	"go/parser"
	"slices"
	"strings"
	"unicode"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Element reads and bound fields in a host build (vuka-lang/vuka#639).
//
// An event's argument this.value, this.checked or this.<attr> (camelCase,
// this.dataId for data-id) is an element read, made in the browser when
// the event fires: {"el": "value"}, {"el": "checked"}, {"el": {"attr":
// "data-id"}}. A read anywhere else, or a read of something else, is
// E0386.
//
// bind:value={q} on an input, a select or a textarea is a bindvalue node:
// the engine renders the field's value and a binding setting the field to
// what is typed, after the field's debounce (the manifest's {"bind":
// {"debounce": ms}}) or the attribute's pace (bind:value.debounce.500ms,
// bind:value.throttle.1s). The field is a state field named bare; anything
// else — a member path, a loop's item, a layout's or a template
// component's bind:value, another element — is E0387.

// elRead is x as an element read when it reads this: ok false when x
// doesn't start with this, and r nil after an E0386 when it does but
// isn't a read the IR has.
func (w *irWriter) elRead(base span, x ast.Expr) (r *hostir.ElRead, ok bool) {
	x = ast.Unparen(x)
	if !readsThis(x) {
		return nil, false
	}
	off := base.start + int(x.Pos()) - 1
	sel, isSel := x.(*ast.SelectorExpr)
	var id *ast.Ident
	if isSel {
		id, _ = ast.Unparen(sel.X).(*ast.Ident)
	}
	if id == nil || id.Name != "this" {
		e := w.errs.add("E0386", w.f.at(off), "%s can't be compiled for a host build: an event's argument reads the element as this.value, this.checked or this.<attr>, and nothing more", w.exprText(base, x))
		e.Help = "read the element itself, onInput={Search(this.value)}, and work on the value in the handler"
		return nil, true
	}
	switch name := sel.Sel.Name; name {
	case "value":
		return hostir.ReadValue, true
	case "checked":
		return hostir.ReadChecked, true
	default:
		return hostir.ReadAttr(attrOfRead(name)), true
	}
}

// readsThis reports whether x is this, or a member of it at any depth.
func readsThis(x ast.Expr) bool {
	for {
		switch e := ast.Unparen(x).(type) {
		case *ast.Ident:
			return e.Name == "this"
		case *ast.SelectorExpr:
			x = e.X
		default:
			return false
		}
	}
}

// attrOfRead is the attribute this.<name> reads: a camelCase name dashed,
// dataId as data-id.
func attrOfRead(name string) string {
	var b strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('-')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// misplacedRead reports a read of the element where no event's argument
// is: E0386.
func (w *irWriter) misplacedRead(off int, text string) {
	e := w.errs.add("E0386", w.f.at(off), "{%s} can't be compiled for a host build: a read of the element is made when an event fires, so it is an event call's argument and nothing else", text)
	e.Help = "pass it to the event, onChange={Choose(this.value)}, and keep what the handler makes of it in the state"
}

// bindTags are the elements bind:value goes on.
var bindTags = []string{"input", "select", "textarea"}

// bindValue writes bind:value={field}: the bindvalue node.
func (w *irWriter) bindValue(b *irBuilder, el *jsxElem, a *jsxAttr) {
	fail := func(off int, help, format string, args ...any) {
		w.errs.add("E0387", w.f.at(off), format, args...).Help = help
	}
	text := strings.TrimSpace(w.text(a.expr))
	switch {
	case w.layout:
		fail(a.off, "bind the field in the page the layout wraps", "bind:value={%s} can't be compiled for a host build: a layout is stateless, so it has no field to bind", text)
		return
	case w.comp:
		fail(a.off, "bind the field in the page, and pass its value to the component", "bind:value={%s} can't be compiled for a host build: a template component has params, not fields, so it has nothing to bind", text)
		return
	case !slices.Contains(bindTags, el.tag):
		fail(a.off, "put bind:value on an <input>, a <select> or a <textarea>", "bind:value can't be compiled for a host build on a <%s>: it binds an input's, a select's or a textarea's value", el.tag)
		return
	}
	for _, o := range el.attrs {
		switch {
		case o == a:
		case !o.pass && o.name == "value":
			fail(o.off, "drop value: bind:value renders the field's value", "<%s> has both value and bind:value: the bound field is the element's value", el.tag)
			return
		case !o.pass && isEvent(o.name) && strings.EqualFold(o.name, "onInput"):
			fail(o.off, "drop onInput and react to the field in the component's change hook, or bind no field and send the event: onInput={Search(this.value)}", "<%s> has both onInput and bind:value: bind:value takes the element's input event", el.tag)
			return
		}
	}
	x, err := parser.ParseExpr(text)
	id, isID := ast.Unparen(x).(*ast.Ident)
	if err != nil || !isID || id.Name == "this" || id.Name == "_" {
		fail(a.expr.start, "name the field bare: bind:value={q}", "bind:value={%s} can't be compiled for a host build: it binds a field of the page's state, by its name", text)
		return
	}
	if slices.Contains(w.loops, id.Name) {
		fail(a.expr.start, "bind a field of the page's state; a list's items change through events: onInput={Rename(it.id, this.value)}", "bind:value={%s} can't be compiled for a host build: %s is a loop's item, not a field of the page's state", text, id.Name)
		return
	}
	n := &hostir.BindValue{Field: id.Name}
	if m := a.emods; m != nil && m.pace != "" {
		n.Pace = &hostir.Pace{Kind: m.pace, Ms: m.dur.Milliseconds()}
	}
	b.dyn(n)
}
