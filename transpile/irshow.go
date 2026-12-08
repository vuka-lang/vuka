package transpile

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host build's showing, lazily rendered and forgotten content
// (docs/design/host-engine.md): the show= and transition= attributes,
// <ui.Show>, <ui.Lazy>, <ui.Teleport>, <ui.Temporary> and <ui.ShowOnce>,
// each lowered to the markup and nodes the engine renders as the Go
// components do.
//
//	<ul show={open} transition={ui.Fade(150 * time.Millisecond)}>…</ul>
//	<ui.Show when={open}>…</ui.Show>
//	<ui.Lazy when={open} seen><slot:loading>…</slot:loading>…</ui.Lazy>
//	<ui.Temporary of={Rows}>…</ui.Temporary>
//	<ui.Teleport to="body">…</ui.Teleport>
//	<ui.ShowOnce id="token" key={token}>…</ui.ShowOnce>

func init() {
	onAttr(showAttrHook)
	onElement(showElementHook)
}

// showAttrHook writes show= and transition= on an element.
func showAttrHook(w *irWriter, b *irBuilder, el *jsxElem, a *jsxAttr) bool {
	if a.pass || el.comp != nil || a.name != "show" && a.name != "transition" {
		return false
	}
	switch a.name {
	case "show":
		x, ok := w.showWhen(a, "<"+el.tag+" show>")
		if ok {
			b.dyn(&hostir.Show{X: x})
		}
	default:
		if attrNamed(el, "show") == nil {
			e := w.errs.add("E0180", w.f.at(a.off), "<%s>'s transition animates its show, and it has none", el.tag)
			e.Help = "show it while a signal holds: <" + el.tag + " show={open} transition={…}>"
			return true
		}
		if j, ok := w.transitionOf(a); ok {
			b.static(` data-vk-transition="` + html.EscapeString(j) + `"`)
		}
	}
	return true
}

// showWhen is a show's or a lazy's condition as an expression: reading
// signals it is a binding's, else the server's.
func (w *irWriter) showWhen(a *jsxAttr, what string) (hostir.Expr, bool) {
	switch a.kind {
	case 'b':
		return hostir.Expr{Lit: json.RawMessage("true")}, true
	case 'e':
		x, err := parser.ParseExpr(w.text(a.expr))
		if err != nil {
			w.unfit(a.expr.start, "E0318", "%s={%s} can't be compiled for a host build: it takes a bool, or an expression of signals and the state", a.name, strings.TrimSpace(w.text(a.expr)))
			return hostir.Expr{}, false
		}
		if w.readsSignal(x) {
			return w.bindExpr(a.expr, x)
		}
		op, ok := w.exprOperand(a.expr, what)
		if !ok {
			return hostir.Expr{}, false
		}
		return op.AsExpr(), true
	}
	w.errs.add("E0180", w.f.at(a.off), "%s takes a bool or an expression of states: %s={open}", what, a.name).
		Help = ""
	return hostir.Expr{}, false
}

// showElementHook writes the kit's showing components.
func showElementHook(w *irWriter, b *irBuilder, el *jsxElem) bool {
	if el.comp == nil || w.declared[el.tag] {
		return false
	}
	switch el.tag {
	case "ui.Show":
		w.showTag(b, el)
	case "ui.Lazy":
		w.lazyTag(b, el)
	case "ui.Temporary":
		w.temporaryTag(b, el)
	case "ui.Teleport":
		w.teleportTag(b, el)
	case "ui.ShowOnce":
		w.showOnceTag(b, el)
	default:
		return false
	}
	return true
}

// only reports each attribute of el the component doesn't take.
func (w *irWriter) only(el *jsxElem, names ...string) bool {
	ok := true
	for _, a := range el.attrs {
		if !slices.Contains(names, a.name) {
			e := w.errs.add("E0106", w.f.at(a.off), "<%s> has no attribute %s", el.tag, a.name)
			if s := closestName(a.name, names); s != "" {
				e.Suggest = s
			}
			e.Help = "it takes " + strings.Join(names, ", ")
			ok = false
		}
	}
	return ok
}

func (w *irWriter) showTag(b *irBuilder, el *jsxElem) {
	if !w.only(el, "when") {
		return
	}
	a := attrNamed(el, "when")
	if a == nil {
		w.errs.add("E0106", w.f.at(el.start), "<ui.Show> needs its when").Help = "<ui.Show when={open}>…</ui.Show>"
		return
	}
	x, ok := w.showWhen(a, "<ui.Show when>")
	if !ok {
		return
	}
	b.static("<vk-show")
	b.dyn(&hostir.Show{X: x, As: hostir.ShowEl})
	b.static(">")
	w.nodes(b, el.kids, false)
	b.static("</vk-show>")
}

func (w *irWriter) lazyTag(b *irBuilder, el *jsxElem) {
	if w.layout {
		w.unsupported(el.start, "a <ui.Lazy> in a layout", "a layout is stateless: put the region in the page")
		return
	}
	if !w.only(el, "when", "each", "seen", "bare") {
		return
	}
	n := &hostir.Lazy{}
	ok := true
	if a := attrNamed(el, "when"); a != nil {
		n.When, ok = w.showWhen(a, "<ui.Lazy when>")
	} else {
		w.errs.add("E0106", w.f.at(el.start), "<ui.Lazy> needs its when").Help = "<ui.Lazy when={open}>…</ui.Lazy>"
		ok = false
	}
	for name, dst := range map[string]*bool{"each": &n.Each, "seen": &n.Seen, "bare": &n.Bare} {
		if a := attrNamed(el, name); a != nil {
			if a.kind != 'b' {
				w.errs.add("E0106", w.f.at(a.off), "<ui.Lazy %s> is a flag: write it bare", name)
				ok = false
			}
			*dst = true
		}
	}
	var body []jsxNode
	var loading *jsxElem
	for _, k := range el.kids {
		s, isEl := k.(*jsxElem)
		if !isEl || !s.isSlot() {
			body = append(body, k)
			continue
		}
		if name := strings.TrimPrefix(s.tag, "slot:"); name != "loading" || loading != nil {
			w.errs.add("E0106", w.f.at(s.start), "%s", unknownSlot(el.tag, name, []string{"loading"}))
			ok = false
			continue
		}
		loading = s
	}
	if !ok {
		return
	}
	w.arms++
	w.guard++
	defer func() { w.arms--; w.guard-- }()
	tb := &irBuilder{}
	w.nodes(tb, trimBody(body), false)
	n.Tree = tb.tree()
	if loading != nil && hasContent(loading.kids) {
		lb := &irBuilder{}
		w.nodes(lb, loading.kids, false)
		t := lb.tree()
		n.Loading = &t
	}
	b.dyn(n)
}

func (w *irWriter) temporaryTag(b *irBuilder, el *jsxElem) {
	if !w.only(el, "of") {
		return
	}
	a := attrNamed(el, "of")
	if a == nil || a.kind != 'e' {
		w.errs.add("E0106", w.f.at(el.start), "<ui.Temporary> needs its of").Help = "<ui.Temporary of={Rows}>…</ui.Temporary>: the value whose change sends the content again"
		return
	}
	of, ok := w.exprOperand(a.expr, "<ui.Temporary of>")
	if !ok {
		return
	}
	w.arms++
	w.guard++
	defer func() { w.arms--; w.guard-- }()
	tb := &irBuilder{}
	w.nodes(tb, trimBody(el.kids), false)
	b.dyn(&hostir.Temporary{Of: of, Tree: tb.tree()})
}

func (w *irWriter) teleportTag(b *irBuilder, el *jsxElem) {
	if !w.only(el, "to", "id") {
		return
	}
	to := "body"
	if a := attrNamed(el, "to"); a != nil {
		s, ok := w.stringAttr(a)
		if !ok {
			return
		}
		if to = s; to == "" {
			to = "body"
		}
	}
	if to != "body" && (len(to) < 2 || to[0] != '#' || strings.ContainsAny(to, " \t\n\"'")) {
		a := attrNamed(el, "to")
		w.errs.add("E0106", w.f.at(a.off), "<ui.Teleport to=%q>: body or #id", to)
		return
	}
	b.static("<vk-teleport")
	if a := attrNamed(el, "id"); a != nil {
		s, ok := w.stringAttr(a)
		if !ok {
			return
		}
		b.static(` id="` + html.EscapeString(s) + `"`)
	}
	b.static(` data-vk-teleport="` + html.EscapeString(to) + `" style="display: contents">`)
	w.nodes(b, el.kids, false)
	b.static("</vk-teleport>")
}

func (w *irWriter) showOnceTag(b *irBuilder, el *jsxElem) {
	if !w.only(el, "id", "key", "class") {
		return
	}
	ida := attrNamed(el, "id")
	if ida == nil {
		w.errs.add("E0106", w.f.at(el.start), "<ui.ShowOnce> needs an id").Help = `<ui.ShowOnce id="token" key={token}>…</ui.ShowOnce>`
		return
	}
	id, ok := w.stringAttr(ida)
	if !ok {
		return
	}
	b.static(`<div id="vk-once-` + html.EscapeString(id) + `" data-vk-once="`)
	var key hostir.Operand
	hasKey := false
	if a := attrNamed(el, "key"); a != nil && a.kind == 'e' {
		var ok bool
		if key, ok = w.exprOperand(a.expr, "<ui.ShowOnce key>"); !ok {
			return
		}
		hasKey = true
		switch {
		case key.P != nil:
			b.dyn(&hostir.Value{P: key.P, Esc: hostir.Attr, At: w.locate(a.off)})
		case key.X != nil:
			b.dyn(&hostir.ExprValue{X: *key.X, Esc: hostir.Attr})
		default:
			var s string
			json.Unmarshal(key.Lit, &s)
			b.static(html.EscapeString(s))
		}
	}
	b.static(`"`)
	if a := attrNamed(el, "class"); a != nil {
		s, ok := w.stringAttr(a)
		if !ok {
			return
		}
		b.static(` class="` + html.EscapeString(s) + `"`)
	}
	b.static(">")
	if hasKey {
		w.arms++
		w.guard++
		cb := &irBuilder{}
		w.nodes(cb, el.kids, false)
		w.arms--
		w.guard--
		cond := hostir.Cond{P: key.P}
		if key.P == nil {
			x := key.AsExpr()
			cond = hostir.Cond{X: &x}
		}
		b.dyn(&hostir.If{C: cond, Then: cb.tree()})
	}
	b.static("</div>")
}

// stringAttr is a component's attribute written as a string.
func (w *irWriter) stringAttr(a *jsxAttr) (string, bool) {
	if a.kind == 's' {
		return a.val, true
	}
	w.errs.add("E0106", w.f.at(a.off), "%s is written as text: %s=\"…\"", a.name, a.name)
	return "", false
}

// transitionOf is a transition attribute's expression as the JSON the
// browser reads: ui.Fade(d), ui.Scale(d), ui.Slide(ui.Top, d) or
// ui.Animate(d, ui.Enter(…), ui.Leave(…)) with constant durations.
func (w *irWriter) transitionOf(a *jsxAttr) (string, bool) {
	fail := func(format string, args ...any) (string, bool) {
		e := w.errs.add("E0180", w.f.at(a.off), format, args...)
		e.Help = "write ui.Fade(150 * time.Millisecond), ui.Scale, ui.Slide(ui.Top, d) or ui.Animate(d, ui.Enter(during, from, to), ui.Leave(…)) with constant durations"
		return "", false
	}
	if a.kind != 'e' {
		return fail("transition takes a ui.ShowTransition: transition={ui.Fade(150 * time.Millisecond)}")
	}
	x, err := parser.ParseExpr(w.text(a.expr))
	if err != nil {
		return fail("transition={%s} doesn't parse", strings.TrimSpace(w.text(a.expr)))
	}
	name, args, ok := uiCall(x)
	if !ok {
		return fail("transition={%s} can't be compiled for a host build: it is a call of ui.Fade, ui.Scale, ui.Slide or ui.Animate", strings.TrimSpace(w.text(a.expr)))
	}
	t, ok := showTransition(name, args)
	if !ok {
		return fail("transition={%s} can't be compiled for a host build: a transition's durations are constants (150 * time.Millisecond) and its classes strings", strings.TrimSpace(w.text(a.expr)))
	}
	j, _ := json.Marshal(t)
	return string(j), true
}

type transitionPhase struct {
	Classes *[3]string            `json:"c,omitempty"`
	Styles  *[3]map[string]string `json:"s,omitempty"`
}

type transition struct {
	MS    int64           `json:"ms"`
	Enter transitionPhase `json:"enter"`
	Leave transitionPhase `json:"leave"`
}

// showTransition is ui.Fade, Scale, Slide or Animate with its arguments,
// as ui's ShowTransition marshals.
func showTransition(name string, args []ast.Expr) (transition, bool) {
	styled := func(d time.Duration, out map[string]string) transition {
		during := map[string]string{"transition-property": "opacity, transform", "transition-duration": itoaMS(d), "transition-timing-function": "ease"}
		in := map[string]string{}
		for k := range out {
			in[k] = map[string]string{"opacity": "1", "transform": "none"}[k]
		}
		return transition{MS: d.Milliseconds(),
			Enter: transitionPhase{Styles: &[3]map[string]string{during, out, in}},
			Leave: transitionPhase{Styles: &[3]map[string]string{during, in, out}}}
	}
	switch name {
	case "Fade", "Scale":
		if len(args) != 1 {
			return transition{}, false
		}
		d, ok := constDuration(args[0])
		if !ok {
			return transition{}, false
		}
		out := map[string]string{"opacity": "0"}
		if name == "Scale" {
			out["transform"] = "scale(0.95)"
		}
		return styled(d, out), true
	case "Slide":
		if len(args) != 2 {
			return transition{}, false
		}
		d, ok := constDuration(args[1])
		if !ok {
			return transition{}, false
		}
		side := "top"
		if s, ok := ast.Unparen(args[0]).(*ast.SelectorExpr); ok {
			side = strings.ToLower(s.Sel.Name)
		}
		off := map[string]string{"top": "translateY(-0.5rem)", "bottom": "translateY(0.5rem)", "left": "translateX(-0.5rem)", "right": "translateX(0.5rem)"}[side]
		if off == "" {
			off = "translateY(-0.5rem)"
		}
		return styled(d, map[string]string{"opacity": "0", "transform": off}), true
	case "Animate":
		if len(args) < 1 {
			return transition{}, false
		}
		d, ok := constDuration(args[0])
		if !ok {
			return transition{}, false
		}
		t := transition{MS: d.Milliseconds()}
		for _, p := range args[1:] {
			pn, pargs, ok := uiCall(p)
			if !ok || pn != "Enter" && pn != "Leave" || len(pargs) != 3 {
				return transition{}, false
			}
			var c [3]string
			for i, s := range pargs {
				lit, ok := ast.Unparen(s).(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return transition{}, false
				}
				v := constant.StringVal(constant.MakeFromLiteral(lit.Value, token.STRING, 0))
				c[i] = v
			}
			if pn == "Enter" {
				t.Enter.Classes = &c
			} else {
				t.Leave.Classes = &c
			}
		}
		return t, true
	}
	return transition{}, false
}

func itoaMS(d time.Duration) string {
	b, _ := json.Marshal(d.Milliseconds())
	return string(b) + "ms"
}

// constDuration is a duration written as a constant: 150 * time.Millisecond,
// time.Second, 2 * time.Second.
func constDuration(x ast.Expr) (time.Duration, bool) {
	n, ok := durationNS(x)
	return time.Duration(n), ok
}

// HostSignalExpr compiles the expression of a derived signal, written as
// markup writes one, the signals by their names: its operations are the
// ones the browser runs (!, -, &&, ||, comparisons, +, -, * and len), and
// it reads signals and literals alone. It returns the expression as the
// manifest's "from".
func HostSignalExpr(src string, signals []string) (json.RawMessage, error) {
	names := setOf(strings.Join(signals, " "))
	x, err := parser.ParseExpr(src)
	if err != nil {
		return nil, fmt.Errorf("%q doesn't parse: an expression of signals, count * price", src)
	}
	var walk func(x ast.Expr) (hostir.Expr, error)
	walk = func(x ast.Expr) (hostir.Expr, error) {
		x = ast.Unparen(x)
		if lit, ok := irLiteral(x); ok {
			return hostir.Expr{Lit: lit}, nil
		}
		switch y := x.(type) {
		case *ast.UnaryExpr:
			if op := map[token.Token]string{token.NOT: "!", token.SUB: "neg"}[y.Op]; op != "" {
				a, err := walk(y.X)
				return hostir.Expr{Op: op, Args: []hostir.Expr{a}}, err
			}
		case *ast.BinaryExpr:
			if n, ok := hostir.ExprOps[y.Op.String()]; ok && n == 2 && y.Op.String() != hostir.CanOp {
				l, err := walk(y.X)
				if err != nil {
					return hostir.Expr{}, err
				}
				r, err := walk(y.Y)
				return hostir.Expr{Op: y.Op.String(), Args: []hostir.Expr{l, r}}, err
			}
		case *ast.CallExpr:
			if id, ok := y.Fun.(*ast.Ident); ok && id.Name == "len" && len(y.Args) == 1 {
				a, err := walk(y.Args[0])
				return hostir.Expr{Op: "len", Args: []hostir.Expr{a}}, err
			}
		}
		p, why := irPath(x)
		if why != "" || !names[p[0]] {
			read := sigExprText(src, x)
			if why == "" {
				if s := closestName(p[0], signals); s != "" {
					return hostir.Expr{}, fmt.Errorf("%s isn't a signal of the struct; did you mean %s?", read, s)
				}
				return hostir.Expr{}, fmt.Errorf("%s isn't a signal of the struct: a derived signal reads signals and literals", read)
			}
			return hostir.Expr{}, fmt.Errorf("%s: the browser runs !, -, &&, ||, comparisons, +, -, * and len over signals and literals", read)
		}
		return hostir.Expr{Sig: p}, nil
	}
	e, err := walk(x)
	if err != nil {
		return nil, err
	}
	return e.MarshalJSON()
}

// sigExprText is x as written in src.
func sigExprText(src string, x ast.Expr) string {
	return strings.TrimSpace(src[int(x.Pos())-1 : int(x.End())-1])
}
