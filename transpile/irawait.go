package transpile

import (
	"go/ast"
	"go/parser"
	"slices"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host page's deferred groups in its markup (vuka-lang/web#185): the
// host declares the groups — fields of its state loaded after the first
// render — and the markup shows them as a Go live page does, with
// <ui.Await key="orders"> and <ui.Suspense>, both compiling to the await
// node:
//
//	<ui.Await key="orders">
//	  <slot:pending><p>Loading…</p></slot:pending>
//	  <slot:error let={err}><p role="alert">{err}</p></slot:error>
//	  for _, o := range orders { <li key={o.id}>{o.number}</li> }
//	</ui.Await>
//
// is {"t":"await", "groups":["orders"], "fallback":…, "error":…, "let":"err",
// "then":…}. A <ui.Suspense for={tiles, tabs}> names deferred fields
// ("fields"); without for the engine waits for the deferred fields its body
// reads. Their wait, delay and minShow — duration strings, as a Go live
// boundary's — are milliseconds in the node. Inside the error slot the let
// name reads the error's message: {err}, or {err.Error()} as in Go. Which
// groups and fields exist is the host's: the engine checks them against the
// manifest, and an SDK against its page's declarations.

// hostBoundary is "Await" or "Suspense" for a <ui.Await> or <ui.Suspense>
// tag, else "".
func (el *jsxElem) hostBoundary() string {
	if el.comp == nil {
		return ""
	}
	switch el.tag {
	case "ui.Await":
		return "Await"
	case "ui.Suspense":
		return "Suspense"
	case "ui.Part":
		return "Part"
	}
	return ""
}

// await writes a <ui.Await> or <ui.Suspense>: an await node. A <ui.Part
// method="Stats" as="stats"> is a part node: the host's method, its value
// bound to the name in the body, the slots pending and error as an Await's.
func (w *irWriter) await(b *irBuilder, el *jsxElem, kind string) {
	if kind == "Part" {
		w.part(b, el)
		return
	}
	switch {
	case kind == "Await" && (w.layout || w.comp):
		what := "a layout"
		if w.comp {
			what = "a component's template"
		}
		w.errs.add("E0370", w.f.at(el.start), "<%s> shows a deferred group of a live page, and %s has none", el.tag, what).
			help("show the group in the page that defers it")
		return
	case kind == "Suspense" && (w.layout || w.comp):
		what := "a layout"
		if w.comp {
			what = "a component's template"
		}
		w.unsupported(el.start, "a <"+el.tag+"> in "+what, "a host page's boundary waits for its deferred groups: put it in the page")
		return
	}
	n := &hostir.Await{}
	ok := w.awaitAttrs(el, kind, n)
	pendingName := "pending"
	if kind == "Suspense" {
		pendingName = "fallback"
	}
	var pending, failed *jsxElem
	var body []jsxNode
	seen := map[string]bool{}
	for _, k := range el.kids {
		s, isEl := k.(*jsxElem)
		if !isEl || !s.isSlot() {
			body = append(body, k)
			continue
		}
		name := strings.TrimPrefix(s.tag, "slot:")
		code := "E0370"
		if kind == "Suspense" {
			code = "E0351"
		}
		switch {
		case name != pendingName && name != "error":
			w.errs.add("E0106", w.f.at(s.start), "%s", unknownSlot(el.tag, name, []string{pendingName, "error"}))
			ok = false
		case seen[name]:
			w.errs.add(diag.Code(code), w.f.at(s.start), "<%s> has a second <%s>", el.tag, s.tag).help("keep one")
			ok = false
		case name == pendingName && len(s.lets) > 0:
			w.errs.add(diag.Code(code), w.f.at(s.lets[0].at.start), "<%s> takes no values: let goes on <slot:error>, which takes the error", s.tag).help("drop the let")
			ok = false
		case name == "error" && len(s.lets) > 1:
			w.errs.add(diag.Code(code), w.f.at(s.lets[1].at.start), "<slot:error> passes one value, the error: let={%s}", s.lets[0].name).help("name only the error")
			ok = false
		case name == pendingName:
			pending = s
		default:
			failed = s
		}
		seen[name] = true
	}
	if !ok {
		return
	}
	w.arms++
	w.guard++
	defer func() { w.arms--; w.guard-- }()
	then := &irBuilder{}
	w.nodes(then, trimBody(body), false)
	n.Then = then.tree()
	if pending != nil && hasContent(pending.kids) {
		pb := &irBuilder{}
		w.nodes(pb, pending.kids, false)
		t := pb.tree()
		n.Fallback = &t
	}
	if failed != nil {
		if len(failed.lets) == 1 {
			n.Let = failed.lets[0].name
			if !w.bindable(failed.lets[0].at.start, n.Let) {
				return
			}
			w.loops = append(w.loops, n.Let)
			w.bindType(n.Let, nil)
			w.errLets = append(w.errLets, n.Let)
		}
		eb := &irBuilder{}
		w.nodes(eb, failed.kids, false)
		if n.Let != "" {
			w.loops, w.errLets = w.loops[:len(w.loops)-1], w.errLets[:len(w.errLets)-1]
		}
		t := eb.tree()
		n.Error = &t
	}
	b.dyn(n)
}

// awaitAttrs reads an await's attributes into n: an Await's key (its
// group) or a boundary's for (its fields), and the timings; false after
// reporting one it can't take.
func (w *irWriter) awaitAttrs(el *jsxElem, kind string, n *hostir.Await) bool {
	ok := true
	var key *jsxAttr
	for _, a := range el.attrs {
		name := htmlName(a.name)
		switch {
		case slices.Contains(suspenseTimings, name):
			d, valid := timingOf(el, name)
			if !valid {
				w.errs.add("E0364", w.f.at(a.off), "<%s %s> takes a duration written as a string, such as %s=\"200ms\"", el.tag, name, name).
					help("a Go duration that is not negative: \"150ms\", \"1s\"; \"0s\" turns a delay off")
				ok = false
				continue
			}
			ms := d.Milliseconds()
			switch name {
			case "wait":
				n.Wait = &ms
			case "delay":
				n.Delay = &ms
			default:
				n.MinShow = &ms
			}
		case kind == "Await" && name == "key":
			key = a
		case kind == "Suspense" && name == "for" && a.kind == 'e':
			fields, good := w.boundaryFields(el, a)
			n.Fields, ok = fields, ok && good
		case kind == "Await":
			w.errs.add("E0370", w.f.at(a.off), "<%s> takes only key, the group it shows, and the timings wait, delay and minShow: its <slot:pending> and <slot:error> are what shows meanwhile", el.tag).
				help("drop %s", a.name)
			ok = false
		default:
			w.errs.add("E0351", w.f.at(a.off), "<%s> takes only for={fields} and the timings wait, delay and minShow: its <slot:fallback> and <slot:error> are its fallbacks", el.tag).
				help("drop %s", a.name)
			ok = false
		}
	}
	if kind != "Await" {
		return ok
	}
	switch {
	case key == nil:
		w.errs.add("E0370", w.f.at(el.start), "<%s> needs a key: the deferred group it shows", el.tag).
			help(`write <%s key="group">, a group the page's host defers`, el.tag)
		return false
	case key.kind != 's':
		w.errs.add("E0370", w.f.at(key.off), "<%s>'s key is the group's name, written as a string", el.tag).help(`write key="orders"`)
		return false
	case !isIdentName(key.val):
		w.errs.add("E0370", w.f.at(key.off), "<%s key=%q>: a group is a name", el.tag, key.val).help(`write the group's name: key="orders"`)
		return false
	}
	n.Groups = []string{key.val}
	return ok
}

// boundaryFields are the names a <ui.Suspense for={a, b}> lists: deferred
// fields of the page, each a bare name.
func (w *irWriter) boundaryFields(el *jsxElem, a *jsxAttr) ([]string, bool) {
	text := w.text(a.expr)
	var out []string
	for _, raw := range strings.Split(text, ",") {
		name := strings.TrimSpace(raw)
		if !isIdentName(name) {
			w.errs.add("E0351", w.f.at(a.expr.start), "<%s for={%s}>: %q is not a field's name: a host page's boundary names the deferred fields it waits for", el.tag, text, name).
				help("list the fields by name: for={orders, total}")
			return nil, false
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, true
}

// letErrorCall is the path a hole reads when it is err.Error() in an error
// slot naming the error err: the error's message, [err], as {err} reads it.
func (w *irWriter) letErrorCall(s span) (hostir.Path, bool) {
	if len(w.errLets) == 0 {
		return nil, false
	}
	x, err := parser.ParseExpr(w.text(s))
	if err != nil {
		return nil, false
	}
	call, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return nil, false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Error" {
		return nil, false
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok || id.Name != w.errLets[len(w.errLets)-1] {
		return nil, false
	}
	return hostir.Path{id.Name}, true
}

func isIdentName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if !(r == '_' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || i > 0 && '0' <= r && r <= '9') {
			return false
		}
	}
	return true
}

// part writes a <ui.Part method="Stats" as="stats">: a part node.
func (w *irWriter) part(b *irBuilder, el *jsxElem) {
	if w.layout || w.comp {
		what := "a layout"
		if w.comp {
			what = "a component's template"
		}
		w.errs.add("E0370", w.f.at(el.start), "<ui.Part> is the page's, and %s is not a page", what).help("put the part in the page that holds the method")
		return
	}
	n := &hostir.Part{}
	ok := true
	attr := func(a *jsxAttr, what string) (string, bool) {
		if a.kind != 's' || !isIdentName(a.val) {
			w.errs.add("E0370", w.f.at(a.off), "<ui.Part %s> is a name, written as a string", what).help(`write %s="Stats"`, what)
			return "", false
		}
		return a.val, true
	}
	var method, as *jsxAttr
	for _, a := range el.attrs {
		switch htmlName(a.name) {
		case "method":
			method = a
		case "as":
			as = a
		default:
			w.errs.add("E0370", w.f.at(a.off), "<ui.Part> takes only method, the host's method it runs, and as, the name its body reads the value by").help("drop %s", a.name)
			ok = false
		}
	}
	if method == nil || as == nil {
		w.errs.add("E0370", w.f.at(el.start), "<ui.Part> needs method and as").help(`write <ui.Part method="Stats" as="stats">`)
		return
	}
	var good bool
	if n.Method, good = attr(method, "method"); !good {
		ok = false
	}
	if n.As, good = attr(as, "as"); !good {
		ok = false
	}
	var pending, failed *jsxElem
	var body []jsxNode
	for _, k := range el.kids {
		s, isEl := k.(*jsxElem)
		if !isEl || !s.isSlot() {
			body = append(body, k)
			continue
		}
		switch strings.TrimPrefix(s.tag, "slot:") {
		case "pending":
			pending = s
		case "error":
			failed = s
		default:
			w.errs.add("E0106", w.f.at(s.start), "%s", unknownSlot(el.tag, strings.TrimPrefix(s.tag, "slot:"), []string{"pending", "error"}))
			ok = false
		}
	}
	if !ok {
		return
	}
	if !w.methods[n.Method] {
		names := make([]string, 0, len(w.methods))
		for m := range w.methods {
			names = append(names, m)
		}
		slices.Sort(names)
		e := w.errs.add("E0370", w.f.at(method.off), "<ui.Part method=%q>: the page has no method of that name that returns a value", n.Method)
		if near := closestName(n.Method, names); near != "" {
			e.Suggest = near
		} else {
			e.Help = "a part is a method that returns (value, error): func (p *Page) Stats(ctx context.Context) (Stats, error)"
		}
		return
	}
	if !w.bindable(as.off, n.As) {
		return
	}
	w.arms++
	w.guard++
	defer func() { w.arms--; w.guard-- }()
	w.loops = append(w.loops, n.As)
	then := &irBuilder{}
	w.nodes(then, trimBody(body), false)
	w.loops = w.loops[:len(w.loops)-1]
	n.Then = then.tree()
	if pending != nil && hasContent(pending.kids) {
		pb := &irBuilder{}
		w.nodes(pb, pending.kids, false)
		t := pb.tree()
		n.Fallback = &t
	}
	if failed != nil && hasContent(failed.kids) {
		eb := &irBuilder{}
		w.nodes(eb, failed.kids, false)
		t := eb.tree()
		n.Error = &t
	}
	b.dyn(n)
}
