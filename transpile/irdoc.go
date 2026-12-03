package transpile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host build's page titles, breadcrumbs and document (docs/design/
// host-engine.md, "Titles and the document head"). A Go page's Title() and
// Crumbs() are Go; a host page spells them as text templates, "Room
// {room}", which EmitTextIR compiles to the manifest's text. A layout reads
// them as a Go layout does, ui.PageTitle(ctx) and ui.PageCrumbs(ctx), which
// compile to the paths ["$page","title"] and ["$page","crumbs"]. The
// document a Go app's root layout writes — <html lang>, its <head> — is the
// manifest's lang and head: EmitHeadIR compiles layouts/head.vuka.html, or
// a root layout's <head>, and EmitLayoutIR compiles a root layout's <body>
// as the layout, the engine writing the document around it.

// pageCall is the path a call reading the page's title or crumbs compiles
// to, ui.PageTitle(ctx) and ui.PageCrumbs(ctx); false for any other call.
func pageCall(c *ast.CallExpr) (hostir.Path, bool) {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || len(c.Args) != 1 {
		return nil, false
	}
	if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "ui" {
		return nil, false
	}
	if arg, ok := c.Args[0].(*ast.Ident); !ok || arg.Name != "ctx" {
		return nil, false
	}
	switch sel.Sel.Name {
	case "PageTitle":
		return hostir.Path{hostir.PageRoot, "title"}, true
	case "PageCrumbs":
		return hostir.Path{hostir.PageRoot, "crumbs"}, true
	}
	return nil, false
}

// EmitTextIR compiles a title's or a breadcrumb's text template — text with
// holes, "Room {room}", each hole a state path; {{ and }} are a brace — to
// the manifest's text: a literal, a path, or their concatenation. A hole
// that is no path is E0318; a brace left open or closed alone, E0101.
func EmitTextIR(tmpl string) (hostir.PageText, error) {
	var t hostir.PageText
	var errs ErrorList
	pos := func(off int) token.Position { return token.Position{Filename: "text", Line: 1, Column: off + 1} }
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			t.Parts = append(t.Parts, hostir.Literal(lit.String()))
			lit.Reset()
		}
	}
	for i := 0; i < len(tmpl); i++ {
		c := tmpl[i]
		switch {
		case c == '{' && strings.HasPrefix(tmpl[i:], "{{"), c == '}' && strings.HasPrefix(tmpl[i:], "}}"):
			lit.WriteByte(c)
			i++
		case c == '}':
			errs.add("E0101", pos(i), "%q: a } closing no hole; write }} for a brace", tmpl)
			return t, errs
		case c == '{':
			end := strings.IndexByte(tmpl[i:], '}')
			if end < 0 {
				errs.add("E0101", pos(i), "%q: a { with no }; write {{ for a brace", tmpl)
				return t, errs
			}
			src := strings.TrimSpace(tmpl[i+1 : i+end])
			x, err := parser.ParseExpr(src)
			var p hostir.Path
			why := "no expression"
			if err == nil {
				p, why = irPath(x)
			}
			if why != "" || len(p) == 0 || p[0] == hostir.PageRoot {
				if why == "" {
					why = "the page's own title"
				}
				e := errs.add("E0318", pos(i), "{%s} in %q can't be compiled for a host build: a hole of a title is a state path (room, user.name), and this is %s", src, tmpl, why)
				e.Help = "keep the value in a URL field and read it by its path: \"Room {room}\""
				return t, errs
			}
			flush()
			t.Parts = append(t.Parts, hostir.Operand{P: p})
			i += end
		default:
			lit.WriteByte(c)
		}
	}
	flush()
	if len(t.Parts) == 0 {
		t.Parts = []hostir.Operand{hostir.Literal("")}
	}
	return t, nil
}

// EmitHeadIR compiles a host build's document head, the file name, src:
// layouts/head.vuka.html, whose markup is what every page's <head> holds;
// or a root layout, <html lang="…"><head>…</head><body>…</body></html>,
// whose <head>'s content it is and whose <html>'s lang is the document's.
// The head is markup alone — no values, events or components (E0317) —
// and holds no <title>: the engine writes the page's.
func EmitHeadIR(name string, src []byte) (*hostir.Document, error) {
	var errs ErrorList
	src, bad := hostScript(name, src)
	if bad != nil {
		return nil, ErrorList{bad}
	}
	if bad := hostHeader(name, src); bad != nil {
		return nil, ErrorList{bad}
	}
	f, start, ok := hostMarkup(name, src, &errs)
	if !ok {
		return nil, errs
	}
	root := f.parseHost(start, &errs)
	if root == nil {
		return nil, errs
	}
	w := &irWriter{f: f, errs: &errs, keys: map[*jsxAttr]bool{}, irCalls: irCalls{pkg: hostPackage(name), params: map[string]string{}}}
	doc := &hostir.Document{}
	kids := root.kids
	if h := topElem(root.kids, "html"); h != nil {
		doc.Lang = w.docAttrs(h, "lang")
		head := topElem(h.kids, "head")
		if head == nil {
			errs.add("E0317", f.at(h.start), "this root layout's <html> has no <head> for a host build to compile").
				Help = "write the head's markup inside <head>…</head>"
			return nil, errs
		}
		w.docAttrs(head)
		kids = head.kids
	}
	b := &irBuilder{}
	n0 := len(errs)
	w.headNodes(kids)
	w.nodes(b, kids, false)
	t := b.tree()
	if len(t.D) > 0 && len(errs) == n0 {
		errs.add("E0317", f.at(root.start), "a value in the document's head can't be compiled for a host build: the head is markup alone, the same for every page").
			Help = "keep the head's markup literal; the page's title is its component's title"
	}
	if len(errs) > 0 {
		sortErrors(errs)
		return nil, errs
	}
	if len(t.S) > 1 || strings.TrimSpace(t.S[0]) != "" {
		doc.Head = &t
	}
	return doc, nil
}

// headNodes reports what a head may not hold: a <title>, the page's, and
// the document's own elements.
func (w *irWriter) headNodes(ns []jsxNode) {
	for _, n := range ns {
		el, ok := n.(*jsxElem)
		if !ok {
			continue
		}
		switch el.tag {
		case "title":
			w.errs.add("E0317", w.f.at(el.start), "a <title> in the document's head can't be compiled for a host build: the engine writes the page's title").
				Help = "title the page by its component: @vuka.live(title=\"Room {room}\")"
		case "html", "head", "body":
			w.unsupported(el.start, "a <"+el.tag+"> inside the document's head", "the head is what goes inside <head>…</head>")
		default:
			w.headNodes(el.kids)
		}
	}
}

// docAttrs is the value of the literal attribute keep of a document's
// element (<html>, <head>, <body>), "" without it; any other attribute,
// or one with a value that isn't literal, is reported: the engine writes
// these elements.
func (w *irWriter) docAttrs(el *jsxElem, keep ...string) string {
	val := ""
	for _, a := range el.attrs {
		if len(keep) > 0 && a.name == keep[0] && a.kind == 's' {
			val = strings.TrimSpace(a.val)
			continue
		}
		w.unsupported(a.off, "the attribute "+a.name+" of a root layout's <"+el.tag+">", "the engine writes the document's <html>, <head> and <body>: <html> takes a literal lang")
	}
	return val
}

// topElem is the element of tag among ns, text between them aside; nil
// when there is none.
func topElem(ns []jsxNode, tag string) *jsxElem {
	for _, n := range ns {
		if el, ok := n.(*jsxElem); ok && el.tag == tag {
			return el
		}
	}
	return nil
}

// documentBody is the content of a root layout's <body>, which a host
// build compiles as the layout — the engine writes the document around
// it, its head from EmitHeadIR — reporting the <body>'s attributes; ns as
// they are for a layout that isn't a document.
func (w *irWriter) documentBody(ns []jsxNode) []jsxNode {
	h := topElem(ns, "html")
	if h == nil {
		return ns
	}
	body := topElem(h.kids, "body")
	if body == nil {
		w.errs.add("E0317", w.f.at(h.start), "this root layout's <html> has no <body> for a host build to compile").
			Help = "write the layout's markup inside <body>…</body>, {children} where the page goes"
		return nil
	}
	w.docAttrs(body)
	for _, n := range h.kids {
		if t, ok := n.(*jsxText); ok && strings.TrimSpace(html.UnescapeString(t.val)) != "" {
			w.unsupported(t.start, "text outside a root layout's <head> and <body>", "")
		}
	}
	return body.kids
}
