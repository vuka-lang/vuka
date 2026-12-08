package transpile

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"html"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// <ui.ModalOf> in a host build (docs/ui/components.md "Modal"): a dialog
// driven by one browser state, shown while it holds a value, whose content
// and footer name the value by let:
//
//	<ui.ModalOf for={sync} let={t} title={ui.Text("Sync")}>
//	  <p>Sync {t.Name} now?</p>
//	  <slot:footer let={t}><button onClick={RunSync(t.ID)}>Sync now</button></slot:footer>
//	</ui.ModalOf>
//
// It is written as ui's ModalOf renders it: a teleport around a root shown
// while the state isn't nil, with a fade, a backdrop and a dialog holding
// the header and a lazy region, rendered again each time it shows. The
// region's content is rendered by the server for the value the state holds:
// let binds it with a sigval read of the state's replica, which the browser's
// write reaches before the region is asked for (a write rides the request).

func init() { onElement(modalOfHook) }

func modalOfHook(w *irWriter, b *irBuilder, el *jsxElem) bool {
	if el.tag != "ui.ModalOf" || el.comp == nil || w.declared[el.tag] {
		return false
	}
	w.modalOf(b, el)
	return true
}

// synth is text written into the source after the file's own: the
// expressions the expansion compiles with the same code a written one is,
// at offsets the writer can read.
func (w *irWriter) synth(text string) (span, ast.Expr, bool) {
	w.f.src = append(w.f.src, '\n')
	start := len(w.f.src)
	w.f.src = append(w.f.src, text...)
	x, err := parser.ParseExpr(text)
	if err != nil {
		return span{}, nil, false
	}
	return span{start, len(w.f.src)}, x, true
}

func (w *irWriter) modalOf(b *irBuilder, el *jsxElem) {
	if w.layout {
		w.unsupported(el.start, "a <ui.ModalOf> in a layout", "a layout is stateless: put the modal in the page")
		return
	}
	allowed := []string{"for", "let", "title", "icon", "subtitle", "closed", "onClose", "size", "class", "id"}
	if !w.only(el, allowed...) {
		return
	}
	forA := attrNamed(el, "for")
	if forA == nil || forA.kind != 'e' {
		w.errs.add("E0106", w.f.at(el.start), "<ui.ModalOf> needs its for").Help = "the browser state the modal follows: <ui.ModalOf for={sync} let={t}>"
		return
	}
	state := strings.TrimSpace(w.text(forA.expr))
	if !w.signals[state] {
		w.errs.add("E0106", w.f.at(forA.off), "<ui.ModalOf for={%s}>: %s is no browser state of the page (a vuka.State[*T] field)", state, state)
		return
	}
	str := func(name string) (string, bool, bool) {
		a := attrNamed(el, name)
		if a == nil {
			return "", false, true
		}
		if a.kind == 's' {
			return a.val, true, true
		}
		w.errs.add("E0106", w.f.at(a.off), "%s is written as text: %s=\"…\"", name, name)
		return "", false, false
	}
	subtitle, _, ok1 := str("subtitle")
	size, _, ok2 := str("size")
	class, _, ok3 := str("class")
	id, hasID, ok4 := str("id")
	if !(ok1 && ok2 && ok3 && ok4) {
		return
	}
	closed := false
	if a := attrNamed(el, "closed"); a != nil {
		if a.kind != 'b' {
			w.errs.add("E0106", w.f.at(a.off), "<ui.ModalOf closed> is a flag: write it bare")
			return
		}
		closed = true
	}
	var titleW, iconW func(*irBuilder)
	if a := attrNamed(el, "title"); a != nil {
		var ok bool
		if titleW, ok = w.modalText(a); !ok {
			return
		}
	}
	if a := attrNamed(el, "icon"); a != nil {
		var ok bool
		if iconW, ok = w.modalIcon(a); !ok {
			return
		}
	}
	letName := w.modalLet(el, attrNamed(el, "let"))
	var onClose string
	if a := attrNamed(el, "onClose"); a != nil {
		if a.kind != 'e' {
			w.errs.add("E0106", w.f.at(a.off), "<ui.ModalOf onClose> takes an event: onClose={Close}")
			return
		}
		onClose = strings.TrimSpace(w.text(a.expr))
	}
	var body []jsxNode
	var footer *jsxElem
	for _, k := range el.kids {
		if s, ok := k.(*jsxElem); ok && s.isSlot() {
			if s.tag == "slot:children" && body == nil {
				// the tag's own content, which its let wrapped
				body = s.kids
				if len(s.lets) > 0 {
					letName = s.lets[0].name
				}
				continue
			}
			var set *func(*irBuilder)
			switch s.tag {
			case "slot:title":
				set = &titleW
			case "slot:icon":
				set = &iconW
			case "slot:footer":
				if footer == nil {
					footer = s
					continue
				}
			}
			if set == nil || *set != nil {
				w.errs.add("E0106", w.f.at(s.start), "%s", unknownSlot(el.tag, strings.TrimPrefix(s.tag, "slot:"), []string{"footer", "title", "icon"}))
				return
			}
			kids := s.kids
			*set = func(b *irBuilder) { w.nodes(b, trimBody(kids), false) }
			continue
		}
		body = append(body, k)
	}

	idx := fmt.Sprintf("__mid%d", el.start)
	sel := `"#" + ` + idx
	if hasID {
		idx = strconv.Quote(id)
		sel = strconv.Quote("#" + id)
	}
	if !hasID {
		// one id for the whole modal, bound where the tag is
		b.dyn(&hostir.Let{Name: idx, X: hostir.Operation("autoid", hostir.Expr{Lit: hostir.Literal(fmt.Sprintf("modalof@%d", el.start)).Lit})})
		w.loops = append(w.loops, idx)
		w.bindType(idx, nil)
		w.lets++
	}
	expr := func(text string) (hostir.Expr, bool) {
		sp, x, ok := w.synth(text)
		if !ok {
			w.errs.add("E0318", w.f.at(el.start), "<ui.ModalOf> can't be written for a host build: %s", text)
			return hostir.Expr{}, false
		}
		return w.irExpr(sp, x, "a modal's id")
	}
	closeTail := `.Debounce(150 * time.Millisecond).Reload(` + sel + `)`
	if onClose != "" {
		closeTail = `.Debounce(150 * time.Millisecond).Push(` + onClose + `)`
	}
	closeText := `.Set(` + state + `, nil).PopFocus()` + closeTail
	chain := func(prefix, on, text string) *hostir.JS {
		sp, x, ok := w.synth("ui.JS" + prefix + text)
		if !ok {
			return nil
		}
		a := &jsxAttr{name: "onClick", kind: 'e', expr: sp, off: forA.off}
		return w.jsChain(a, on, x)
	}
	layer, ok := expr(`__suffix(` + idx + `, "layer")`)
	if !ok {
		return
	}
	dialogID, ok := expr(idx)
	if !ok {
		return
	}
	open := hostir.Operation("!=", hostir.Expr{Sig: hostir.Path{state}}, hostir.Expr{Lit: json.RawMessage("null")})
	fade, ok := w.modalFade()
	if !ok {
		return
	}
	classes := "vk-modal"
	switch size {
	case "sm", "lg", "xl":
		classes += " vk-modal--" + size
	}
	if class != "" {
		classes += " " + class
	}

	attr := func(n hostir.Expr) { b.dyn(&hostir.ExprValue{X: n, Esc: hostir.Attr}) }
	b.static(`<vk-teleport id="`)
	attr(layer)
	b.static(`" data-vk-teleport="body" style="display: contents;"><div class="vk-modal-root"`)
	b.dyn(&hostir.Show{X: open})
	b.static(` data-vk-transition="` + html.EscapeString(fade) + `"><div class="vk-modal-backdrop"`)
	if !closed {
		js := chain("", "click", closeText)
		if js == nil {
			return
		}
		b.dyn(js)
	}
	b.static(`></div><div id="`)
	attr(dialogID)
	b.static(`" class="` + html.EscapeString(classes) + `" role="dialog" aria-modal="true"`)
	hasTitle, hasIcon := titleW != nil, iconW != nil
	if hasTitle {
		labelled, ok := expr(`__suffix(` + idx + `, "title")`)
		if !ok {
			return
		}
		b.static(` aria-labelledby="`)
		attr(labelled)
		b.static(`"`)
	}
	b.static(` tabindex="-1"`)
	if !closed {
		js := chain(`.Key("Escape")`, "keydown", closeText)
		if js == nil {
			return
		}
		b.dyn(js)
	}
	b.static(`>`)
	if hasIcon || hasTitle || subtitle != "" || !closed {
		b.static(`<div class="vk-modal__header">`)
		if hasIcon {
			b.static(`<span class="vk-modal__icon">`)
			iconW(b)
			b.static(`</span>`)
		}
		if hasTitle || subtitle != "" {
			b.static(`<div class="vk-modal__heading">`)
			if hasTitle {
				titleID, ok := expr(`__suffix(` + idx + `, "title")`)
				if !ok {
					return
				}
				b.static(`<h2 class="vk-modal__title" id="`)
				attr(titleID)
				b.static(`">`)
				titleW(b)
				b.static(`</h2>`)
			}
			if subtitle != "" {
				b.static(`<p class="vk-modal__subtitle">` + html.EscapeString(subtitle) + `</p>`)
			}
			b.static(`</div>`)
		}
		if !closed {
			b.static(`<button type="button" class="vk-modal__close" aria-label="Close"`)
			js := chain("", "click", closeText)
			if js == nil {
				return
			}
			b.dyn(js)
			b.static(`>`)
			b.dyn(&hostir.Icon{Name: "x"})
			b.static(`</button>`)
		}
		b.static(`</div>`)
	}

	lazy := &hostir.Lazy{When: open, Each: true, Bare: true}
	initJS := chain("", "vkinit", `.PushFocus().Focus(ui.Closest("[role=dialog]")).FocusFirst(ui.Closest("vk-lazy"))`)
	if initJS == nil {
		return
	}
	ib := &irBuilder{}
	ib.dyn(initJS)
	it := ib.tree()
	lazy.Init = &it

	w.arms++
	w.guard++
	defer func() { w.arms--; w.guard-- }()
	tb := &irBuilder{}
	n0 := len(w.loops)
	if !w.modalContent(tb, state, letName, `<div class="vk-modal__body">`, body, `</div>`) {
		return
	}
	if footer != nil && hasContent(footer.kids) {
		name := w.modalLet(footer, attrNamed(footer, "let"))
		if !w.modalContent(tb, state, name, `<div class="vk-modal__footer">`, footer.kids, `</div>`) {
			return
		}
	}
	w.loops = w.loops[:n0]
	lazy.Tree = tb.tree()
	b.dyn(lazy)
	b.static(`</div></div></vk-teleport>`)
}

// modalContent writes a modal's body or footer: the value the state holds
// named, in an element holding the content.
func (w *irWriter) modalContent(b *irBuilder, state, name, open string, kids []jsxNode, close string) bool {
	if name != "" {
		b.dyn(&hostir.Let{Name: name, X: hostir.Expr{SigVal: hostir.Path{state}}})
		w.loops = append(w.loops, name)
		w.bindType(name, nil)
		w.lets++
		defer func() { w.lets-- }()
	}
	b.static(open)
	n := len(*w.errs)
	w.nodes(b, trimBody(kids), false)
	b.static(close)
	return len(*w.errs) == n
}

// modalLet is the name a let attribute gives the modal's value: "" for none.
func (w *irWriter) modalLet(el *jsxElem, a *jsxAttr) string {
	if len(el.lets) > 0 {
		return el.lets[0].name
	}
	if a == nil {
		return ""
	}
	text := strings.Trim(strings.TrimSpace(w.text(a.expr)), "{}")
	name, _, _ := strings.Cut(text, ",")
	return strings.TrimSpace(name)
}

// modalText is a modal's title as a function writing it: text, ui.Text("…")
// or ui.Text(an expression) as a hole.
func (w *irWriter) modalText(a *jsxAttr) (func(*irBuilder), bool) {
	if a.kind == 's' {
		s := html.EscapeString(a.val)
		return func(b *irBuilder) { b.static(s) }, true
	}
	if a.kind == 'e' {
		text := w.text(a.expr)
		if x, err := parser.ParseExpr(text); err == nil {
			if name, args, ok := uiCall(x); ok && name == "Text" && len(args) == 1 {
				if lit, ok := irLiteral(ast.Unparen(args[0])); ok {
					var s string
					if json.Unmarshal(lit, &s) == nil {
						s = html.EscapeString(s)
						return func(b *irBuilder) { b.static(s) }, true
					}
				}
				arg := text[args[0].Pos()-1 : args[0].End()-1]
				sp, _, ok := w.synth(arg)
				if !ok {
					return nil, false
				}
				op, ok := w.exprOperand(sp, "a modal's title")
				if !ok {
					return nil, false
				}
				return func(b *irBuilder) {
					if op.P != nil {
						b.dyn(&hostir.Value{P: op.P, Esc: hostir.Text})
					} else {
						b.dyn(&hostir.ExprValue{X: op.AsExpr(), Esc: hostir.Text})
					}
				}, true
			}
		}
	}
	w.unsupported(a.off, "a title that isn't text, "+a.name+",", `write it as text, title="Sync", title={ui.Text("Sync")} or title={ui.Text(Name)}, or as markup: <slot:title>…</slot:title>`)
	return nil, false
}

// modalIcon is a modal's icon as a function writing it: ui.Icon("name").
func (w *irWriter) modalIcon(a *jsxAttr) (func(*irBuilder), bool) {
	if a.kind == 'e' {
		if x, err := parser.ParseExpr(w.text(a.expr)); err == nil {
			if name, args, ok := uiCall(x); ok && name == "Icon" && (len(args) == 1 || len(args) == 2) {
				var strs []string
				for _, arg := range args {
					lit, ok := irLiteral(ast.Unparen(arg))
					var s string
					if !ok || json.Unmarshal(lit, &s) != nil {
						strs = nil
						break
					}
					strs = append(strs, s)
				}
				if len(strs) == len(args) {
					n := &hostir.Icon{Name: strs[0]}
					if len(strs) == 2 {
						n.Class = strs[1]
					}
					return func(b *irBuilder) { b.dyn(n) }, true
				}
			}
		}
	}
	w.unsupported(a.off, "an icon that isn't ui.Icon(\"name\"), "+a.name+",", `write icon={ui.Icon("plus")} with the icon's name as text, or the icon as markup: <slot:icon>…</slot:icon>`)
	return nil, false
}

// modalFade is the transition the modal fades with.
func (w *irWriter) modalFade() (string, bool) {
	x, err := parser.ParseExpr("150 * time.Millisecond")
	if err != nil {
		return "", false
	}
	t, ok := showTransition("Fade", []ast.Expr{x})
	if !ok {
		return "", false
	}
	j, _ := json.Marshal(t)
	return string(j), true
}
