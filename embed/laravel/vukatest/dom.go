package vukatest

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func parse(src string) *html.Node {
	doc, _ := html.Parse(strings.NewReader(src))
	return doc
}

func walk(n *html.Node, f func(*html.Node) bool) bool {
	if n == nil {
		return false
	}
	if n.Type == html.ElementNode && f(n) {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if walk(c, f) {
			return true
		}
	}
	return false
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *html.Node, name string) bool {
	for _, a := range n.Attr {
		if a.Key == name {
			return true
		}
	}
	return false
}

// attrOf is the first value of an attribute anywhere in the document.
func attrOf(doc *html.Node, name string) string {
	var v string
	walk(doc, func(n *html.Node) bool {
		if v = attr(n, name); v != "" {
			return true
		}
		return false
	})
	return v
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// text is what a node shows: its text, not its scripts and styles.
func text(n *html.Node) string {
	var sb strings.Builder
	var rec func(*html.Node)
	rec = func(n *html.Node) {
		if n == nil {
			return
		}
		switch {
		case n.Type == html.TextNode:
			sb.WriteString(n.Data)
			sb.WriteByte(' ')
		case n.Type == html.ElementNode && (n.DataAtom == atom.Script || n.DataAtom == atom.Style || n.DataAtom == atom.Head):
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return squash(sb.String())
}

// find is the first element a selector names: a tag, #id and .class in one
// compound (form, #profile, form.edit).
func find(doc *html.Node, selector string) *html.Node {
	tag, id, classes := compound(selector)
	var found *html.Node
	walk(doc, func(n *html.Node) bool {
		if tag != "" && n.Data != tag || id != "" && attr(n, "id") != id {
			return false
		}
		have := strings.Fields(attr(n, "class"))
		for _, c := range classes {
			if !contains(have, c) {
				return false
			}
		}
		found = n
		return true
	})
	return found
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func compound(sel string) (tag, id string, classes []string) {
	sel = strings.TrimSpace(sel)
	i := strings.IndexAny(sel, "#.")
	if i < 0 {
		return sel, "", nil
	}
	tag, rest := sel[:i], sel[i:]
	for rest != "" {
		kind := rest[0]
		rest = rest[1:]
		j := strings.IndexAny(rest, "#.")
		if j < 0 {
			j = len(rest)
		}
		if kind == '#' {
			id = rest[:j]
		} else {
			classes = append(classes, rest[:j])
		}
		rest = rest[j:]
	}
	return tag, id, classes
}

// findClickable is the button, link or button-like element named by its
// text, its aria-label or its value: an exact name first, else one that
// contains it.
func findClickable(doc *html.Node, label string) *html.Node {
	want := squash(label)
	var exact, partial *html.Node
	walk(doc, func(n *html.Node) bool {
		button := n.DataAtom == atom.Button || n.DataAtom == atom.A && hasAttr(n, "href") || attr(n, "role") == "button" ||
			n.DataAtom == atom.Input && (attr(n, "type") == "submit" || attr(n, "type") == "button")
		if !button && !hasAttr(n, "data-vk-on-click") && !hasAttr(n, "data-vk-js-click") {
			return false
		}
		for _, name := range []string{text(n), squash(attr(n, "aria-label")), squash(attr(n, "value"))} {
			switch {
			case name == want:
				if exact == nil {
					exact = n
				}
			case name != "" && strings.Contains(name, want):
				if partial == nil {
					partial = n
				}
			}
		}
		return false
	})
	if exact != nil {
		return exact
	}
	return partial
}

// formValues are a form's controls as a browser would send them.
func formValues(form *html.Node) map[string][]string {
	out := map[string][]string{}
	walk(form, func(n *html.Node) bool {
		name := attr(n, "name")
		if name == "" || hasAttr(n, "disabled") {
			return false
		}
		switch n.DataAtom {
		case atom.Input:
			switch strings.ToLower(attr(n, "type")) {
			case "submit", "button", "image", "reset", "file":
			case "checkbox", "radio":
				if hasAttr(n, "checked") {
					v := "on"
					if hasAttr(n, "value") {
						v = attr(n, "value")
					}
					out[name] = append(out[name], v)
				}
			default:
				out[name] = append(out[name], attr(n, "value"))
			}
		case atom.Textarea:
			out[name] = append(out[name], text0(n))
		case atom.Select:
			var chosen, first []string
			walk(n, func(o *html.Node) bool {
				if o.DataAtom != atom.Option {
					return false
				}
				v := attr(o, "value")
				if !hasAttr(o, "value") {
					v = text0(o)
				}
				if first == nil {
					first = []string{v}
				}
				if hasAttr(o, "selected") {
					chosen = append(chosen, v)
				}
				return false
			})
			if chosen == nil {
				chosen = first
			}
			out[name] = append(out[name], chosen...)
		}
		return false
	})
	return out
}

// text0 is a node's text exactly as written.
func text0(n *html.Node) string {
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			sb.WriteString(c.Data)
		}
	}
	return sb.String()
}

// replaceBody is the page after a render: its body's content is the render's
// markup, or the whole document when the render is one.
func replaceBody(doc *html.Node, src string) *html.Node {
	if t := strings.ToLower(strings.TrimSpace(src)); strings.HasPrefix(t, "<!doctype") || strings.HasPrefix(t, "<html") {
		return parse(src)
	}
	body := find(doc, "body")
	if body == nil {
		return parse(src)
	}
	for body.FirstChild != nil {
		body.RemoveChild(body.FirstChild)
	}
	nodes, _ := html.ParseFragment(strings.NewReader(src), body)
	for _, c := range nodes {
		body.AppendChild(c)
	}
	return doc
}

// replaceInstance puts src in place of the component with that id.
func replaceInstance(doc *html.Node, id, src string) {
	var target *html.Node
	walk(doc, func(n *html.Node) bool {
		if attr(n, "data-vk-id") == id {
			target = n
			return true
		}
		return false
	})
	if target == nil || target.Parent == nil {
		return
	}
	nodes, _ := html.ParseFragment(strings.NewReader(src), target.Parent)
	for _, c := range nodes {
		target.Parent.InsertBefore(c, target)
	}
	target.Parent.RemoveChild(target)
}

// hasError reports whether the page shows a field's error with the message:
// an element a form marks as an error (data-vk-error) whose id or key names
// the field.
func hasError(doc *html.Node, field, message string) bool {
	want := squash(message)
	return walk(doc, func(n *html.Node) bool {
		if !hasAttr(n, "data-vk-error") || !strings.Contains(text(n), want) {
			return false
		}
		if field == "" {
			return true
		}
		for _, v := range []string{attr(n, "data-vk-error"), attr(n, "id"), attr(n, "data-vk-field")} {
			if strings.Contains(strings.ToLower(v), strings.ToLower(field)) {
				return true
			}
		}
		return false
	})
}
