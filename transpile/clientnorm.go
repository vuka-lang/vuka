package transpile

import "strings"

// The normalization check of a client component (client-components.md
// §5): the program finds its frames and spots in the markup the browser
// parsed, so the markup must be what the HTML parser keeps as written. A
// parser rewrites a tree it dislikes — puts a <tbody> around a table's
// rows, moves what a table can't hold out of it, closes a <p> before a
// block, an <li> before another — and the browser's DOM then differs from
// the Go render's. The compiler reads the markup as the parser would and
// refuses each place it would rewrite (E0374).

var (
	// the elements a <p> is closed before
	closesP = set("address", "article", "aside", "blockquote", "details", "dialog", "div", "dl", "fieldset", "figcaption", "figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hgroup", "hr", "main", "menu", "nav", "ol", "p", "pre", "search", "section", "table", "ul")
	// where the parser stops looking for an open <p> or <button>
	buttonScope = set("applet", "caption", "html", "table", "td", "th", "marquee", "object", "template", "button", "foreignobject", "desc", "title")
	// what a table's parts hold, by part
	tableKids = map[string]map[string]bool{
		"table": set("caption", "colgroup", "thead", "tbody", "tfoot", "script", "template", "style"),
		"thead": set("tr", "script", "template"),
		"tbody": set("tr", "script", "template"),
		"tfoot": set("tr", "script", "template"),
		"tr":    set("td", "th", "script", "template"),
	}
	headings = set("h1", "h2", "h3", "h4", "h5", "h6")
	// the HTML elements that end an <svg> or <math> they appear in
	breakout = set("b", "big", "blockquote", "body", "br", "center", "code", "dd", "div", "dl", "dt", "em", "embed", "h1", "h2", "h3", "h4", "h5", "h6", "head", "hr", "i", "img", "li", "listing", "menu", "meta", "nobr", "ol", "p", "pre", "ruby", "s", "small", "span", "strong", "strike", "sub", "sup", "table", "tt", "u", "ul", "var")
)

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// checkNormalized refuses each element of c's markup under root the HTML
// parser would move, wrap or close early.
func (e *engine) checkNormalized(f *fileState, c *clientComp, root *jsxElem) {
	if root == nil {
		return
	}
	refuse := func(off int, format string, args ...any) {
		if !c.reported[off] {
			c.reported[off] = true
			e.errs.add("E0374", f.at(off), format, args...).
				help("write the markup as the parser keeps it: the client program finds its spots and frames in the browser's DOM")
		}
	}
	var walk func(ns []jsxNode, stack []string)
	walk = func(ns []jsxNode, stack []string) {
		parent := ""
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		for _, n := range ns {
			switch n := n.(type) {
			case *jsxText:
				if tableKids[parent] != nil && strings.TrimSpace(n.val) != "" {
					refuse(n.start, "text directly in <%s>: the parser moves it out of the table, before it", parent)
				}
			case *jsxHole:
				if tableKids[parent] != nil {
					refuse(n.expr.start, "{%s} directly in <%s>: the parser moves text out of the table; put it in a cell", f.src[n.expr.start:n.expr.end], parent)
				}
			case *jsxBlock:
				for _, b := range n.bodies {
					walk(b, stack)
				}
				for _, b := range n.cases {
					walk(b, stack)
				}
			case *jsxElem:
				if n.asset {
					continue
				}
				if n.comp != nil || n.isSlot() || n.fallback {
					// a component's markup is its own; its children land
					// where it puts them
					walk(n.kids, nil)
					continue
				}
				if n.frag {
					walk(n.kids, stack)
					continue
				}
				tag := strings.ToLower(n.tag)
				if len(stack) > 0 {
					e.normalElem(f, n, tag, stack, refuse)
				}
				if isVoid(tag) && len(trimBody(n.kids)) > 0 {
					refuse(n.start, "<%s> has children: it is a void element, which the parser closes at once", tag)
				}
				walk(n.kids, append(stack[:len(stack):len(stack)], tag))
			}
		}
	}
	walk([]jsxNode{root}, nil)
}

// normalElem refuses element el, of tag, inside the open elements stack,
// where the parser would rewrite it.
func (e *engine) normalElem(f *fileState, el *jsxElem, tag string, stack []string, refuse func(int, string, ...any)) {
	parent := stack[len(stack)-1]
	foreign := ""
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] == "foreignobject" {
			break
		}
		if stack[i] == "svg" || stack[i] == "math" {
			foreign = stack[i]
			break
		}
	}
	if foreign != "" {
		if breakout[tag] {
			refuse(el.start, "<%s> inside <%s>: the parser ends the <%s> before an HTML element", tag, foreign, foreign)
		}
		return
	}
	switch tag {
	case "tr":
		switch parent {
		case "thead", "tbody", "tfoot":
		case "table":
			refuse(el.start, "<tr> directly in <table>: the parser puts a <tbody> around it; write the <tbody>")
			return
		default:
			refuse(el.start, "<tr> in <%s>: the parser drops a row outside a table's <thead>, <tbody> or <tfoot>", parent)
			return
		}
	case "td", "th":
		if parent != "tr" {
			refuse(el.start, "<%s> in <%s>: the parser keeps a cell only in a <tr>", tag, parent)
			return
		}
	case "thead", "tbody", "tfoot", "caption", "colgroup":
		if parent != "table" {
			refuse(el.start, "<%s> in <%s>: the parser keeps it only in a <table>", tag, parent)
			return
		}
	case "col":
		if parent == "table" {
			refuse(el.start, "<col> directly in <table>: the parser puts a <colgroup> around it; write the <colgroup>")
			return
		}
		if parent != "colgroup" {
			refuse(el.start, "<col> in <%s>: the parser keeps it only in a <colgroup>", parent)
			return
		}
	}
	if kids := tableKids[parent]; kids != nil && !kids[tag] {
		refuse(el.start, "<%s> in <%s>: the parser moves what a table can't hold out of it, before the table", tag, parent)
		return
	}
	if headings[tag] && headings[parent] {
		refuse(el.start, "<%s> in <%s>: the parser closes a heading before another", tag, parent)
		return
	}
	inScope := func(want string, stop map[string]bool) bool {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i] == want {
				return true
			}
			if stop[stack[i]] {
				return false
			}
		}
		return false
	}
	switch {
	case closesP[tag] && inScope("p", buttonScope):
		refuse(el.start, "<%s> inside <p>: the parser closes the <p> before it; make the <p> a <div>, or the <%s> a <span>", tag, tag)
	case tag == "li" && inScope("li", set("ul", "ol", "menu")):
		refuse(el.start, "<li> inside <li>: the parser closes the first before the second; put a <ul> between them")
	case (tag == "dt" || tag == "dd") && (inScope("dt", set("dl")) || inScope("dd", set("dl"))):
		refuse(el.start, "<%s> inside a <dt> or <dd>: the parser closes it before the next; put a <dl> between them", tag)
	case tag == "option" && parent == "option", tag == "optgroup" && inScope("optgroup", set("select")):
		refuse(el.start, "<%s> inside <%s>: the parser closes the first before the second", tag, parent)
	case tag == "a" && inScope("a", nil):
		refuse(el.start, "<a> inside <a>: the parser closes the outer link before the inner one")
	case tag == "form" && inScope("form", nil):
		refuse(el.start, "<form> inside <form>: the parser drops the inner form")
	case tag == "button" && inScope("button", buttonScope) && parent != "template":
		refuse(el.start, "<button> inside <button>: the parser closes the outer button before the inner one")
	}
}
