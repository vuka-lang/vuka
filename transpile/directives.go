package transpile

import (
	"cmp"
	"fmt"
	"go/token"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// Directives (docs/rfc/directives.md). A vuka: attribute is a lowering of
// one element, done to the template's text before anything reads its
// markup, or it is refused. vuka:if is the one there is:
//
//	<li vuka:if={admin}>…</li>   →   if admin { <li>…</li> }
//
// The attribute is blanked, the block written around the element — its
// condition moved, not copied, so a position in it is the attribute's — and
// every stage after sees the block a person could have written: the
// generated Go is the same bytes (directives_test.go holds the pair).

const directivePrefix = "vuka:"

// directivePlan is what lowering a template's directives does to its text.
type directivePlan struct {
	blanks []span
	ins    []insertion
	stmt   bool // the markup's first line now starts with a statement
	uses   []Directive
}

// Directive is a directive of a template's markup, and the block it
// lowers to (vuka explain shows them).
type Directive struct {
	Off, End int    // the element written with it, in the file as written
	Block    string // the block, the element's lines as they are written
}

// TemplateDirectives are the directives of the template file name's
// markup, each with the block it lowers to; none for markup that doesn't
// compile. others are its package's other files.
func TemplateDirectives(name string, src []byte, others []File) []Directive {
	_, h, _, err := htmlParts(name, HeaderView(src), others, "ui.", false, nil, false)
	if err != nil || h == nil {
		return nil
	}
	return h.directives
}

// apply is markup, at src offset base and blanked, with the plan's
// insertions: the text it lowered to.
func (plan directivePlan) apply(markup []byte, base int) []byte {
	if len(plan.ins) == 0 {
		return markup
	}
	ins := slices.Clone(plan.ins)
	slices.SortStableFunc(ins, func(a, b insertion) int { return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.rank, b.rank)) })
	var b []byte
	last := 0
	for _, in := range ins {
		b = append(append(b, markup[last:in.at-base]...), in.text...)
		last = in.at - base
	}
	return append(b, markup[last:]...)
}

// planDirectives lowers the vuka:if attributes of markup, which starts at
// src offset base, and refuses every other use of the vuka: namespace
// (E0730). Markup that doesn't parse is left as written: the compile
// reports it.
func planDirectives(markup string, base int, pos func(int) token.Position) (directivePlan, *Error) {
	var plan directivePlan
	if !strings.Contains(markup, directivePrefix) {
		return plan, nil
	}
	trees, ok := parseForward(markup)
	if !ok {
		return plan, nil
	}
	at := func(off int) int { return base + off - 2 }
	parsed := "<>" + markup // what parseForward read
	var err *Error
	var walk func(ns []jsxNode, child bool)
	walk = func(ns []jsxNode, child bool) {
		for _, n := range ns {
			if err != nil {
				return
			}
			switch n := n.(type) {
			case *jsxElem:
				if a, e := directiveOf(n, parsed); e != nil {
					e.Pos = pos(at(e.Pos.Offset))
					err = e
					return
				} else if a != nil {
					if !child {
						err = directiveError(pos(at(a.off)), len(a.name), "vuka:if conditions an element among a template's children, and this <%s> is a Go expression's value", n.tag).
							help("condition it in Go — if ok { return <%s>…</%s> } — or move the element into the markup", n.tag, n.tag)
						return
					}
					if e := plan.lower(n, a, markup, at); e != nil {
						e.Pos = pos(at(e.Pos.Offset))
						err = e
						return
					}
				}
				walk(n.kids, true)
			case *jsxBlock:
				for _, b := range n.bodies {
					walk(b, true)
				}
				for _, b := range n.cases {
					walk(b, true)
				}
			}
		}
	}
	root := trees[len(trees)-1].root
	walk(root.kids, true)
	for _, t := range trees[:len(trees)-1] {
		walk([]jsxNode{t.root}, false)
	}
	if err != nil {
		return directivePlan{}, err
	}
	first := strings.TrimLeft(markup, " \t\r\n")
	for _, in := range plan.ins {
		if in.rank > 0 && in.from == 0 && in.at == base+len(markup)-len(first) && strings.HasPrefix(in.text, "if ") {
			plan.stmt = true
		}
	}
	return plan, nil
}

// lower writes the block vuka:if a lowers el to: bare, if el is alone on
// its lines — if c { <el/> } — else in braces, {if c { <el/> }}, a hole
// that may stand anywhere among children.
func (plan *directivePlan) lower(el *jsxElem, a *jsxAttr, markup string, at func(int) int) *Error {
	lead := strings.LastIndexByte(markup[:el.start-2], '\n') + 1
	rest := markup[el.end-2:]
	line := rest
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		line = rest[:nl]
	}
	bare := strings.TrimSpace(markup[lead:el.start-2]) == "" && strings.TrimSpace(line) == ""
	// Bare, an else on the lines after would join the block; in braces,
	// the element is among text, and else is a word of it.
	next := strings.TrimLeft(rest, " \t\r\n")
	if bare && strings.HasPrefix(next, "else") && (len(next) == 4 || !isIdentByte(next[4])) {
		e := directiveError(token.Position{Offset: el.end}, 0, "vuka:if takes no else: an else after <%s> would pair two elements, and nothing about either says so", el.tag)
		return e.help("chains are blocks: if ok { <%s>…</%s> } else { … }", el.tag, el.tag)
	}
	open, close := "if ", " }"
	if !bare {
		open, close = "{if ", " }}"
	}
	start, end := at(el.start), at(el.end)
	// The attribute goes, the space before it with it: the tag is as the
	// block's would be.
	from := a.off
	for from > el.tagEnd && (markup[from-3] == ' ' || markup[from-3] == '\t' || markup[from-3] == '\n' || markup[from-3] == '\r') {
		from--
	}
	attrEnd := a.expr.end + strings.IndexByte(markup[a.expr.end-2:], '}') + 1
	plan.blanks = append(plan.blanks, span{at(from), at(attrEnd)})
	cond := markup[a.expr.start-2 : a.expr.end-2]
	plan.uses = append(plan.uses, Directive{Off: start, End: end,
		Block: open + cond + " { " + markup[el.start-2:from-2] + markup[attrEnd-2:el.end-2] + close})
	plan.ins = append(plan.ins,
		insertion{at: start, text: open, rank: 1},
		insertion{at: start, text: cond, from: at(a.expr.start), rank: 1},
		insertion{at: start, text: " { ", rank: 1},
		insertion{at: end, text: close, rank: -1})
	return nil
}

// directiveOf is el's vuka:if, or the error of a use of the vuka: namespace
// on it the rule refuses; its Pos.Offset is an offset of src, the parsed
// text.
func directiveOf(el *jsxElem, src string) (*jsxAttr, *Error) {
	var cond, loop *jsxAttr
	for _, a := range el.attrs {
		if a.pass || !strings.HasPrefix(a.name, directivePrefix) {
			continue
		}
		name := a.name[len(directivePrefix):]
		switch {
		case name == "if" && cond != nil:
			e := directiveError(token.Position{Offset: a.off}, len(a.name), "vuka:if is written twice on <%s>: an element takes one condition", el.tag)
			return nil, e.help("join them: vuka:if={%s && %s}", attrText(cond, src), attrText(a, src))
		case name == "if":
			cond = a
		case name == "for" || name == "each":
			loop = a
		default:
			return nil, unknownDirective(a, attrText(a, src))
		}
	}
	switch {
	case cond == nil && loop == nil:
		return nil, nil
	case cond != nil && loop != nil:
		e := directiveError(token.Position{Offset: cond.off}, len(cond.name), "vuka:if and %s on one <%s>: which runs first is invisible in attributes, and both readings are reasonable", loop.name, el.tag)
		return nil, e.help("write the nesting as blocks: for _, x := range xs { if ok(x) { <%s key={x.ID}>…</%s> } } keeps some items; if ok { for _, x := range xs { <%s key={x.ID}>…</%s> } } guards the whole loop", el.tag, el.tag, el.tag, el.tag)
	case loop != nil:
		return nil, unknownDirective(loop, attrText(loop, src))
	}
	switch {
	case strings.HasPrefix(el.tag, "slot:"):
		e := directiveError(token.Position{Offset: cond.off}, len(cond.name), "vuka:if on <%s>: a slot is structure of its component, not content it shows", el.tag)
		return nil, e.help("condition what the slot holds: <%s>if ok { … }</%s>", el.tag, el.tag)
	case el.isAsset() || el.tag == "script" || el.tag == "style":
		e := directiveError(token.Position{Offset: cond.off}, len(cond.name), "vuka:if on <%s>: a template's script and stylesheet are its component's, not content it shows", el.tag)
		return nil, e.help("condition the markup that needs them")
	case cond.kind != 'e':
		val := ""
		if cond.kind == 's' || cond.kind == 'p' {
			val = cond.val
		}
		msg := "vuka:if needs a condition: a Go expression in braces"
		if cond.kind != 'b' {
			msg = "vuka:if=" + src[cond.quote.start:cond.quote.end] + " is a string, and a condition is a Go expression in braces"
		}
		e := directiveError(token.Position{Offset: cond.off}, len(cond.name), "%s", msg)
		if val = strings.TrimSpace(val); val == "" {
			val = "ok"
		}
		return nil, e.help("write vuka:if={%s}", val)
	}
	return cond, nil
}

// attrText is an expression attribute's Go in the parsed text src, or …
// for another value.
func attrText(a *jsxAttr, src string) string {
	if a.kind != 'e' {
		return "…"
	}
	return strings.TrimSpace(src[a.expr.start:a.expr.end])
}

// refusedDirectives are the directives docs/rfc/directives.md §5 refuses,
// each with the spelling the language has for what it would do.
var refusedDirectives = map[string]string{
	"else":    "chains are blocks: if ok { … } else { … } is one unit, and an else on a sibling element would pair two elements nothing checks",
	"else-if": "chains are blocks: if a { … } else if b { … } is one unit, and an else on a sibling element would pair two elements nothing checks",
	"for":     "loops are blocks, their key where the machinery reads it: for _, x := range xs { <li key={x.ID}>…</li> }",
	"show":    "toggle display from an event with ui.JS.Show, or render conditionally with vuka:if",
	"text":    "write the value as a hole: <p>{expr}</p>",
	"class":   "switch classes with class={ui.Class{\"on\": ok}}",
	"init":    "a component's first values are its struct's: set them where it is built",
}

// unknownDirective refuses a vuka: attribute the rule doesn't admit,
// naming the spelling that does the job; val is the Go it holds, or ….
func unknownDirective(a *jsxAttr, val string) *Error {
	name := a.name[len(directivePrefix):]
	e := directiveError(token.Position{Offset: a.off}, len(a.name), "%s is not a directive: vuka:if is the one there is (docs/rfc/directives.md)", a.name)
	switch {
	case name == "elseif":
		name = "else-if"
	case name == "each" || name == "repeat":
		name = "for"
	case name == "hide":
		name = "show"
	case name == "bind":
		name = "model"
	}
	if name == "model" {
		return e.help("bind a field of the page with bind:value={p.%s}", strings.TrimPrefix(val, "p."))
	}
	if help, ok := refusedDirectives[name]; ok {
		return e.help("%s", help)
	}
	if ev := strings.TrimLeft(strings.TrimPrefix(name, "on"), ":-"); isEventName(ev) {
		handler := "on" + string(unicode.ToUpper(rune(ev[0]))) + ev[1:]
		return e.help("an event is its attribute, holding typed Go already: %s={%s} (issue #580 scopes its braces to the event)", handler, val)
	}
	names := append([]string{"if", "model"}, slices.Sorted(maps.Keys(refusedDirectives))...)
	switch near := closestName(name, names); near {
	case "":
	case "if":
		return e.suggest("vuka:if")
	case "model":
		return e.help("if you meant vuka:model, it is refused as well: bind a field of the page with bind:value={p.Field}")
	default:
		return e.help("if you meant vuka:%s, it is refused as well: %s", near, refusedDirectives[near])
	}
	return e.help("the namespace is closed: each directive it refuses names its spelling in docs/rfc/directives.md §5")
}

// isEventName reports whether name is a DOM event's: click, input, submit.
func isEventName(name string) bool {
	switch strings.ToLower(name) {
	case "click", "dblclick", "input", "change", "submit", "keydown", "keyup", "keypress", "focus", "blur",
		"mousedown", "mouseup", "mouseover", "mouseout", "mouseenter", "mouseleave", "scroll", "load", "toggle":
		return true
	}
	return false
}

func directiveError(pos token.Position, n int, format string, args ...any) *Error {
	return &Error{Code: "E0730", Pos: pos, Len: n, Msg: fmt.Sprintf(format, args...)}
}
