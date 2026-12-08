package transpile

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"html"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
)

// JSX is an expression in a function body: `<div className="card">{u.Name}</div>`.
// It is read here, from the source bytes (its text isn't Go tokens), and lowered
// to the file's JSX target (target.go): each piece an HTML call (jsxtmpl.go),
// components their own functions once their types are known.
//
//	<div id={u.ID}>{u.Name}</div>   →   ui.HTML(`<div id={u.ID}>{u.Name}</div>`, u.ID, u.Name)

// jsxStarts reports whether an operand may start after a token of kind prev,
// so that a `<` there opens JSX rather than comparing.
func jsxStarts(prev token.Token) bool {
	switch prev {
	case token.RETURN, token.ASSIGN, token.DEFINE, token.LPAREN, token.COMMA, token.LBRACE,
		token.COLON, token.LBRACK, token.SEMICOLON, token.ARROW:
		return true
	}
	return false
}

// jsxTagAt reports whether the `<` at off is followed by a tag name or `>`.
func jsxTagAt(src []byte, off int) bool {
	return off+1 < len(src) && (isLetter(src[off+1]) || src[off+1] == '>')
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

func isNameByte(c byte) bool {
	return isLetter(c) || '0' <= c && c <= '9' || c == '_' || c == '-' || c == ':' || c == '.'
}

func isIdentByte(c byte) bool { return isLetter(c) || '0' <= c && c <= '9' || c == '_' }

// jsxTree is a JSX expression not inside another one's markup; JSX inside one of
// its Go expressions is a tree of its own.
type jsxTree struct {
	start, end int
	declOff    int  // the top-level declaration it is in
	returned   bool // it is a return's value
	root       *jsxElem
	comps      []*jsxComp
	events     []*jsxEvent
	fallbacks  []*jsxElem  // a component's own <slot:x>fallback</slot:x>
	done       bool        // its edits are in fixed
	fn         bool        // a markup func literal's body, from after its parameters (its result, when typed) to its }
	typed      bool        // that literal writes its result type
	lit        int         // where that literal's func is
	goErr      *jsxError   // a Go statement in that body, reported once its prop is known to take markup (markupfn.go)
	client     *clientComp // the @ui.Client component it is the markup of (client.go)
}

// jsxEvent is an on… attribute with an expression on an element, whose type is
// checked once known.
type jsxEvent struct {
	attr    *jsxAttr
	tag     string
	checked bool
}

type jsxNode interface{}

type jsxElem struct {
	start, end int // from < to just after the last >
	tag        string
	tagEnd     int
	frag       bool
	attrs      []*jsxAttr
	kids       []jsxNode
	comp       *jsxComp     // for a component's tag
	asset      bool         // <script lang="ts"> or <style scoped>: the component's, bundled, not markup
	lets       []letVar     // a slot's let={t, i}: the parameters its content takes
	fallback   bool         // a <slot:x> in the component's own markup: the slot, or its content when unfilled
	slotField  string       // a fallback's field, once found
	parts      []*partUse   // the deferred methods its part waits for (parts.go)
	partFB     *deferMethod // a <ui.Fallback for={M}>: the method it stands in for
	formFor    bool         // a <form for={Form}>: the target's FormElement component (forms.go)
	legendOf   *jsxAttr     // an empty <legend/> in a <fieldset for>: the fieldset's for (forms.go)
	contentLet *jsxAttr     // a component tag's let={t}: its content is <slot:children let={t}> (letContent)
	letOf      string       // that <slot:children>: the tag it is the content of
}

// letVar is a name a slot's let declares.
type letVar struct {
	name string
	at   span
}

// isSlot reports whether an element is a slot a component tag's caller fills.
func (el *jsxElem) isSlot() bool {
	return !el.fallback && strings.HasPrefix(el.tag, "slot:")
}

// isAsset reports whether an element is a component's script or scoped
// stylesheet: <script lang="ts">, <style scoped>.
func (el *jsxElem) isAsset() bool {
	for _, a := range el.attrs {
		if el.tag == "script" && a.name == "lang" && a.kind == 's' && a.val == "ts" || el.tag == "style" && a.name == "scoped" {
			return true
		}
	}
	return false
}

func (el *jsxElem) open() string { return "<" + el.tag + ">" }

type jsxAttr struct {
	name      string
	off       int
	kind      byte   // 's' a string, 'e' an expression, 'b' bare (true)
	val       string // the decoded string
	quote     span   // a quoted value as written, its quotes included
	expr      span
	event     bool       // an element's event handler: onClick={…}
	unfit     bool       // a component's attribute whose read of states was reported (bindArg)
	bind      *stateBind // an expression reading states, lowered (state.go)
	stmts     bool       // an event's statements, not an expression: onClick={open = !open; Save()}
	write     *stateBind // those statements as a chain of commands, lowered (writes.go)
	push      *stateBind // an event's call of a method of the markup's receiver, as a push (eventcalls.go)
	fireWait  bool       // an event of a client component's markup, waiting for its frames to be bound (clienteffects.go)
	emods     *eventMods // an event's or bind:value's modifiers: onInput.debounce.300ms (modifiers.go)
	parts     []attrPart // kind 'p': a template's text with holes, href="/o/{o.ID}"
	model     bool       // model={Form.Email} on a field (forms.go), its modifiers in mods
	mods      string
	idStr     bool     // for={Form.Email} on a component's string field: the control's id
	ref       bool     // a field reference, lowered to ui.For or ui.ModelID: for={Form.Email}
	scope     *jsxAttr // the <fieldset for={…}> a field reference is relative to: model={Street} (forms.go)
	of        bool     // form={Form} on a control outside its form: the form's element id
	some      string   // a T given to an Option[T] prop: the vuka import's name, to wrap it in Some (wrapSome)
	mfn       bool     // a component's attribute set to a markup func literal (markupfn.go)
	omit      bool     // written name?={v}: left out when v is zero (omitzero.go)
	pass      bool     // written attr:name: the attribute name, whatever the name means to the compiler (omitzero.go)
	classList bool     // a class hole listing values, class={a, "b"}: merged (MergeClasses)
	viaPath   string   // a host form field written relative to its <fieldset for>: the path in full (irform.go)
}

// attrPart is a piece of an attribute's text: text, or a hole's expression.
type attrPart struct {
	text string
	expr span
}

type jsxText struct {
	start int
	val   string
}

// jsxHole is a {expr} child.
type jsxHole struct {
	expr  span
	json  bool       // {json(x)} in a template's inline script: x as JSON
	bind  *stateBind // an expression reading states, lowered (state.go)
	inner *innerUse  // an element's innerHTML={…}, its one child (innerhtml.go)
}

// jsxBlock is a {for …}, {if …} or {match …} child. For and if keep their
// headers (`for … {`, `else if c {`) in place; a match is lowered by match.go.
type jsxBlock struct {
	heads  []span
	bodies [][]jsxNode
	m      *matchStmt
	cases  [][]jsxNode
	sw     bool // a template's switch: heads are the switch's and its cases', rbrace its }
	rbrace int
	stmt   bool // a template's statement: heads[0]
}

type jsxError struct {
	off  int
	msg  string
	code diag.Code // E0101 when empty
	err  *Error    // the whole error, help and all, when it has more than a message
}

type jsxParser struct {
	f         *fileState
	src       []byte
	errs      *ErrorList
	trees     []*jsxTree
	matches   []*matchStmt
	cur       *jsxTree
	goToks    [][]tok    // each Go expression's tokens, its JSX read as one
	inComp    int        // how many component tags the parser is inside
	scopes    []*jsxAttr // the for={…} of each <fieldset for> the parser is inside (forms.go)
	attrBrace bool       // reading an attribute's {…}
	goFunc    string     // in a component's attribute whose func literal is Go by its prop's type: why (markupfn.go)
	unlowered bool       // reading markup before its directives are lowered: a vuka: attribute is an attribute (directives.go)
	comments  bool       // a <!-- comment --> between tags is nothing: a host build's markup (ir.go)
}

func (p *jsxParser) fail(off int, format string, args ...any) {
	panic(jsxError{off: off, msg: fmt.Sprintf(format, args...)})
}

// failCode is fail with a code of its own.
func (p *jsxParser) failCode(code diag.Code, off int, format string, args ...any) {
	panic(jsxError{off: off, msg: fmt.Sprintf(format, args...), code: code})
}

// parseJSX reads the JSX expression at off and every one nested in it, and
// returns where it ends and the tokens of the Go expressions it holds. A
// malformed one is reported and nothing is kept.
func (f *fileState) parseJSX(off int, errs *ErrorList) (end int, goToks [][]tok, ok bool) {
	p := &jsxParser{f: f, src: f.src, errs: errs}
	defer func() {
		if r := recover(); r != nil {
			je, isJSX := r.(jsxError)
			if !isJSX {
				panic(r)
			}
			code := je.code
			if code == "" {
				code = "E0101"
			}
			if e := errs.add(code, f.at(je.off), "%s", je.msg); e != nil && je.err != nil {
				e.Help, e.Suggest, e.Len = je.err.Help, je.err.Suggest, je.err.Len
			}
			end, goToks, ok = 0, nil, false
		}
	}()
	end = p.tree(off)
	for _, m := range p.matches {
		m.n = len(f.matches) + 1
		f.matches = append(f.matches, m)
	}
	for _, t := range p.trees {
		if f.scope != "" {
			markScope([]jsxNode{t.root}, f.scope)
		}
		f.jsx = append(f.jsx, t)
		if len(t.comps) == 0 && len(t.fallbacks) == 0 && !t.mayBind() && !t.hasBlocks() && !t.callsEvent(f.src) {
			f.fixed = append(f.fixed, f.jsxEdits(t, true)...)
			t.done = true
		}
	}
	return end, p.goToks, true
}

// returned reports whether the JSX at off is a return's value.
func returned(src []byte, off int) bool {
	s := bytes.TrimRight(src[:off], " \t\r\n")
	return bytes.HasSuffix(s, []byte("return")) && (len(s) == 6 || !isIdentByte(s[len(s)-7]))
}

func (p *jsxParser) tree(off int) int {
	t := &jsxTree{start: off, declOff: p.f.declOff, returned: returned(p.src, off)}
	outer := p.cur
	p.cur = t
	t.root = p.element(off)
	t.end = t.root.end
	p.cur = outer
	p.trees = append(p.trees, t)
	return t.end
}

func (p *jsxParser) at(i int) byte {
	if i < len(p.src) {
		return p.src[i]
	}
	return 0
}

func (p *jsxParser) space(i int) int {
	for i < len(p.src) && strings.IndexByte(" \t\r\n", p.src[i]) >= 0 {
		i++
	}
	return i
}

func (p *jsxParser) name(i int) (string, int) {
	j := i
	for j < len(p.src) && isNameByte(p.src[j]) {
		j++
	}
	return string(p.src[i:j]), j
}

// isComponent reports whether a tag names a Go function or type: Card,
// pkg.Name, or a lowercase name no HTML, SVG or custom element has (navLink).
func isComponent(tag string) bool {
	return tag != "" && !IsElement(tag)
}

// isEvent reports whether an attribute is an event handler: onclick, onClick.
func isEvent(name string) bool {
	return len(name) > 2 && name[:2] == "on" && isLetter(name[2])
}

func (p *jsxParser) element(off int) *jsxElem {
	el := &jsxElem{start: off}
	i := off + 1
	if p.at(i) == '>' {
		el.frag = true
		el.kids, i = p.children(i+1, el, 0, false)
		if !strings.HasPrefix(string(p.src[i:min(i+3, len(p.src))]), "</>") {
			p.fail(i, "expected </> to close the fragment")
		}
		el.end = i + 3
		return el
	}
	el.tag, i = p.name(i)
	if c := el.tag[len(el.tag)-1]; c == '.' || c == '-' || c == ':' {
		p.fail(off+1, "bad tag name %s", el.tag)
	}
	comp := isComponent(el.tag)
	if comp && p.at(i) == '[' { // type arguments: <List[User] …>
		for d := 0; i == el.start+1+len(el.tag) || d > 0; i++ {
			switch p.at(i) {
			case 0:
				p.fail(off, "unclosed [ in <%s>", el.tag)
			case '[':
				d++
			case ']':
				d--
			}
		}
	}
	el.tagEnd = i
	if comp {
		el.comp = &jsxComp{el: el, target: p.f.target}
		p.cur.comps = append(p.cur.comps, el.comp)
	}
	for {
		i = p.space(i)
		switch c := p.at(i); {
		case c == 0:
			p.fail(off, "unclosed <%s>", el.tag)
		case c == '/' && p.at(i+1) == '>':
			el.end = i + 2
			if el.contentLet != nil {
				p.fail(el.contentLet.off, "let names the values <%s>'s content takes, and <%s/> has none: give it content, or drop the let", el.tag, el.tag)
			}
			p.checkStyle(el)
			if !p.formTag(el) && !comp {
				p.innerHTML(el)
			}
			p.legend(el)
			return el
		case c == '>' && (p.f.html != nil && (el.tag == "script" || el.tag == "style") || el.isAsset()):
			p.innerHTML(el)
			el.asset = el.isAsset()
			end := strings.Index(string(p.src[i+1:]), "</"+el.tag)
			if end < 0 {
				p.fail(off, "unclosed <%s>", el.tag)
			}
			if end > 0 {
				el.kids = p.inlineScript(el, i+1, i+1+end)
			}
			i += 1 + end
			k := p.space(i + 2 + len(el.tag))
			if p.at(k) != '>' {
				p.fail(i, "expected </%s>", el.tag)
			}
			el.end = k + 1
			return el
		case c == '>':
			p.checkStyle(el)
			if p.formTag(el) {
				comp = true
			}
			if comp {
				p.inComp++
			}
			scoped := p.fieldsetScope(el)
			el.kids, i = p.children(i+1, el, 0, false)
			if scoped {
				p.scopes = p.scopes[:len(p.scopes)-1]
			}
			if !comp {
				p.innerHTML(el)
			}
			p.legend(el)
			if comp {
				p.inComp--
			}
			p.letContent(el, i)
			j := p.space(i + 2)
			name, k := p.name(j)
			if comp && p.at(k) == '[' { // </List[Task]> closes <List[Task]> as </List> does
				for d := 0; k == j+len(name) || d > 0; k++ {
					switch p.at(k) {
					case 0:
						p.fail(i, "unclosed [ in </%s>", name)
					case '[':
						d++
					case ']':
						d--
					}
				}
			}
			k = p.space(k)
			if name != el.tag || p.at(k) != '>' {
				found := "</" + name + ">"
				if p.at(k) != '>' {
					found = string(p.src[i:k])
				}
				p.fail(i, "expected </%s> to close <%s> at line %d, found %s", el.tag, el.tag, p.f.at(off).Line, found)
			}
			el.end = k + 1
			return el
		case c == '{' && !comp:
			a := &jsxAttr{off: i, name: "", kind: 'r'}
			var ok bool
			a.expr, i, ok = p.expr(i)
			text := string(p.src[a.expr.start:a.expr.end])
			if !ok || !strings.HasSuffix(text, "...") {
				p.fail(a.off, "a hole where an attribute goes is an attribute set: <%s {attrs...}>", el.tag)
			}
			a.expr.end -= 3
			el.attrs = append(el.attrs, a)
		case isLetter(c) || c == '_':
			a := &jsxAttr{off: i}
			a.name, i = p.name(i)
			a.pass = strings.HasPrefix(a.name, passPrefix)
			if base, mods, ok := strings.Cut(a.name, "."); ok && !a.pass && (isEvent(base) || comp && base == "on" || base == "bind:value") {
				a.emods = p.eventMods(a, base, mods)
				a.name = base
			}
			i = p.space(i)
			if p.at(i) == '?' && p.at(i+1) == '=' {
				a.omit = true
				i++
			}
			p.checkPass(el, a)
			if eq := p.at(i) == '='; eq || a.name == "class:" && (p.at(i) == '"' || p.at(i) == '\'') {
				if eq {
					i = p.space(i + 1)
				}
				switch q := p.at(i); q {
				case '"', '\'':
					end := strings.IndexByte(string(p.src[i+1:]), q)
					if end < 0 {
						p.fail(i, "unterminated attribute value")
					}
					a.kind, a.val = 's', html.UnescapeString(string(p.src[i+1:i+1+end]))
					a.quote = span{i, i + end + 2}
					if p.f.html != nil {
						a.parts = p.attrParts(i+1, i+1+end)
						if len(a.parts) == 1 && a.parts[0].expr.end == 0 {
							a.val, a.parts = a.parts[0].text, nil
						} else if len(a.parts) > 0 {
							if comp {
								p.fail(a.off, "<%s>'s %s takes a value: %s={…}", el.tag, a.name, a.name)
							}
							a.kind = 'p'
						}
					}
					i += end + 2
				case '{':
					var ok bool
					a.kind = 'e'
					goFunc := ""
					if comp && p.f.html != nil && !isEvent(a.name) && a.name != "on" {
						if goFunc = p.goFuncProp(el.tag, a.name, i); goFunc == "" {
							if sp, end, ok := p.attrMarkupFunc(i); ok {
								a.expr, i, a.mfn = sp, end, true
								break
							}
						}
					}
					outerGo, outerAttr := p.goFunc, p.attrBrace
					p.goFunc, p.attrBrace = goFunc, true
					a.expr, i, ok = p.expr(i)
					p.goFunc, p.attrBrace = outerGo, outerAttr
					if !ok {
						p.fail(a.off, "attribute %s has an empty expression", a.name)
					}
				default:
					p.fail(i, "attribute %s needs a value: %s=\"…\" or %s={…}", a.name, a.name, a.name)
				}
			} else {
				a.kind = 'b'
			}
			switch {
			case a.name == "bind:value" && a.kind != 'e':
				p.fail(a.off, "bind:value takes a field of the page: <input bind:value={p.Q}/>")
			case a.name == "bind:value" && !strings.Contains(string(p.src[a.expr.start:a.expr.end]), ".") && (p.f.html == nil || p.f.html.recv == ""):
				p.fail(a.off, "bind:value takes a field of the page, through its receiver: bind:value={p.%s}", strings.TrimSpace(string(p.src[a.expr.start:a.expr.end])))
			case strings.HasPrefix(a.name, "style:") && (comp || a.kind == 'b' || len(a.name) == len("style:")):
				p.fail(a.off, "%s sets a CSS property of an element: style:--accent={c}", a.name)
			case (a.name == "class" || a.name == "className" || a.name == "class:") && a.kind == 'e':
				a.classList = topCommas(p.src, a.expr)
			}
			if !a.pass && !p.unlowered && strings.HasPrefix(a.name, directivePrefix) {
				p.directive(el, a)
			}
			p.checkOmit(el, a, comp)
			if a.pass {
				el.attrs = append(el.attrs, a)
				continue
			}
			p.formAttr(el, a, comp)
			if a.name == "let" && strings.HasPrefix(el.tag, "slot:") {
				el.lets = p.lets(a)
				continue
			}
			if a.name == "let" && comp {
				el.contentLet = a
				continue
			}
			if a.kind == 'e' && (isEvent(a.name) || comp) && isStmts(p.src[a.expr.start:a.expr.end]) {
				if !p.f.target.has("VukaState") || !comp && !p.f.target.has("On") {
					p.fail(a.off, "%s={…} holds statements: an on… attribute writes states with them (open = !open) when the markup's target has states", a.name)
				}
				a.stmts = true
			}
			if a.kind == 'e' && !comp && isEvent(a.name) && p.f.target.has("On") {
				a.event = true
				p.cur.events = append(p.cur.events, &jsxEvent{attr: a, tag: el.tag})
			}
			el.attrs = append(el.attrs, a)
		default:
			p.fail(i, "unexpected %q in <%s>", c, el.tag)
		}
	}
}

// letContent makes the content of a component tag with a let — <List
// let={t}>…</List> — the default slot's: <slot:children let={t}>…</>, its
// other <slot:x>s staying the tag's. end is where the tag's closing tag
// starts.
func (p *jsxParser) letContent(el *jsxElem, end int) {
	a := el.contentLet
	if a == nil {
		return
	}
	var content, rest []jsxNode
	for _, k := range el.kids {
		if sl, ok := k.(*jsxElem); ok && sl.isSlot() {
			if sl.tag == "slot:children" {
				p.fail(a.off, "<%s>'s content is in <slot:children>: put the let there, or drop the <slot:children>", el.tag)
			}
			rest = append(rest, k)
			continue
		}
		content = append(content, k)
	}
	if !hasContent(content) {
		p.fail(a.off, "let names the values <%s>'s content takes, and it has none outside its slots: give it content, or put the let on the <slot:x> it is for", el.tag)
	}
	slot := &jsxElem{start: a.off, end: end, tag: "slot:children", tagEnd: a.off, lets: p.lets(a), kids: content, letOf: el.tag}
	el.kids = append([]jsxNode{slot}, rest...)
}

// lets reads a slot's let={t} or let={t, i}: the names its content gives
// the values the component passes.
func (p *jsxParser) lets(a *jsxAttr) []letVar {
	const want = "let names the values the slot's content takes: let={t}, or let={t, i}"
	if a.kind != 'e' {
		p.fail(a.off, "%s", want)
	}
	var out []letVar
	at := a.expr.start
	for _, part := range strings.Split(string(p.src[a.expr.start:a.expr.end]), ",") {
		lead := len(part) - len(strings.TrimLeft(part, " \t\r\n"))
		name := strings.TrimSpace(part)
		if !token.IsIdentifier(name) {
			p.fail(a.off, "%s", want)
		}
		out = append(out, letVar{name, span{at + lead, at + lead + len(name)}})
		at += len(part) + 1
	}
	return out
}

// checkStyle refuses style:prop beside a style attribute built of holes.
func (p *jsxParser) checkStyle(el *jsxElem) {
	if style, props := el.styleAttrs(); len(props) > 0 && style != nil && style.kind == 'p' {
		p.fail(style.off, "a style with holes beside %s: write the whole style as one value, style={…}, or each property as style:prop={…}", props[0].name)
	}
	p.checkClass(el)
}

// checkClass refuses the additive class forms — class:"extra classes" and a
// bare class:name — on an element with no class of its own to add to.
func (p *jsxParser) checkClass(el *jsxElem) {
	if el.comp != nil {
		return
	}
	hasClass := false
	for _, a := range el.attrs {
		if !a.pass && (a.name == "class" || a.name == "className") {
			hasClass = true
		}
	}
	if hasClass {
		return
	}
	for _, a := range el.attrs {
		switch {
		case a.pass || !strings.HasPrefix(a.name, "class:"):
		case a.name == "class:" && a.kind != 'b':
			p.fail(a.off, `%s on <%s> adds classes to the element's class — it has none; write them there: class="…"`, a.name, el.tag)
		case a.name != "class:" && a.kind == 'b':
			p.fail(a.off, `%s on <%s> adds a class to the element's class — it has none; write it there: class=%q`, a.name, el.tag, strings.TrimPrefix(a.name, "class:"))
		}
	}
}

// styleAttrs are an element's style attribute and its style:prop ones.
func (el *jsxElem) styleAttrs() (style *jsxAttr, props []*jsxAttr) {
	for _, a := range el.attrs {
		switch {
		case a.name == "style":
			style = a
		case strings.HasPrefix(a.name, "style:"):
			props = append(props, a)
		}
	}
	return style, props
}

// children reads children up to what ends them: a closing tag for an element
// (el), a } for the body of the block opened at open (el nil), or the next case
// in a match.
func (p *jsxParser) children(i int, el *jsxElem, open int, inMatch bool) ([]jsxNode, int) {
	var kids []jsxNode
	for {
		c := p.at(i)
		switch {
		case c == 0:
			if el != nil {
				p.fail(el.start, "unclosed %s", el.open())
			}
			p.fail(open, "unclosed block")
		case c == '<' && p.at(i+1) == '/':
			if el == nil {
				p.fail(i, "unexpected closing tag in a block; close the block's } first")
			}
			return kids, i
		case c == '<' && p.comments && strings.HasPrefix(string(p.src[i:min(i+4, len(p.src))]), "<!--"):
			end := strings.Index(string(p.src[i+4:]), "-->")
			if end < 0 {
				p.fail(i, "unclosed <!-- comment: end it with -->")
			}
			i += 4 + end + 3
		case c == '<':
			if !jsxTagAt(p.src, i) {
				p.fail(i, "expected a tag name after <")
			}
			n := p.element(i)
			if strings.HasPrefix(n.tag, "slot:") && (el == nil || el.comp == nil && !el.isSlot()) {
				if p.inComp > 0 || p.f.html == nil || p.f.html.recv == "" {
					p.fail(i, "<%s> is a component's slot: write it directly inside the component's tag", n.tag)
				}
				if len(n.lets) > 0 {
					p.fail(i, "<%s> is the component's own slot, its content the fallback: let goes on a slot a caller fills", n.tag)
				}
				for _, k := range n.kids {
					if in, ok := k.(*jsxElem); ok && strings.HasPrefix(in.tag, "slot:") {
						p.fail(in.start, "<%s> is a component's slot: write it directly inside the component's tag", in.tag)
					}
				}
				n.fallback = true
				p.cur.fallbacks = append(p.cur.fallbacks, n)
			}
			kids = append(kids, n)
			i = n.end
		case c == '{' && p.f.html != nil && p.at(i+1) == '{':
			kids = append(kids, &jsxText{start: i, val: "{"})
			i += 2
		case p.f.html != nil && p.lineStmt(i):
			n, end := p.nested(i)
			kids = append(kids, n)
			i = end
		case c == '{':
			var n jsxNode
			n, i = p.hole(i)
			if n != nil {
				kids = append(kids, n)
			}
		case c == '}' && el != nil && p.f.html != nil:
			kids = append(kids, &jsxText{start: i, val: "}"})
			i++
		case c == '}':
			if el == nil {
				return trimBody(kids), i
			}
			p.fail(el.start, "unclosed %s: found } at line %d (write {\"}\"} for the text)", el.open(), p.f.at(i).Line)
		case inMatch && p.caseAt(i):
			return trimBody(kids), i
		case el == nil && p.nestedAt(p.space(i)):
			j := p.space(i)
			if v := jsxTextValue(string(p.src[i:j])); v != "" {
				kids = append(kids, &jsxText{start: i, val: v})
			}
			var n jsxNode
			n, i = p.nested(j)
			kids = append(kids, n)
		default:
			j := i
			for j < len(p.src) && strings.IndexByte("<{}", p.src[j]) < 0 && !(inMatch && j > i && p.caseAt(j)) && !(p.f.html != nil && j > i && p.lineStmt(j)) {
				j++
			}
			if v := jsxTextValue(string(p.src[i:j])); v != "" {
				kids = append(kids, &jsxText{start: i, val: v})
			}
			i = j
		}
	}
}

// nestedAt reports whether a block's body holds a nested block at i, written
// without braces: if or for and a space or (, or match and an expression.
func (p *jsxParser) nestedAt(i int) bool {
	if i > 0 && isIdentByte(p.src[i-1]) {
		return false
	}
	for _, kw := range []string{"if", "for"} {
		if strings.HasPrefix(string(p.src[i:min(i+len(kw), len(p.src))]), kw) {
			c := p.at(i + len(kw))
			return c == ' ' || c == '\t' || c == '('
		}
	}
	if !strings.HasPrefix(string(p.src[i:min(i+5, len(p.src))]), "match") || isIdentByte(p.at(i+5)) {
		return false
	}
	g := newGoScan(p.src, i+5)
	return exprStart(g.significant().tok)
}

// nested reads the brace-less block at i in a block's body, as if it were
// in braces: {if …} as `if …`.
func (p *jsxParser) nested(i int) (jsxNode, int) {
	g := newGoScan(p.src, i)
	t := g.significant()
	if t.tok == token.SWITCH {
		return p.switchBlock(g, t)
	}
	if p.f.html != nil && t.tok != token.IF && t.tok != token.FOR {
		return p.stmt(g, t)
	}
	if t.tok == token.IDENT {
		return p.matchBlock(g, t, g.significant(), i, true)
	}
	return p.block(g, t, i, true)
}

func exprStart(t token.Token) bool {
	switch t {
	case token.IDENT, token.INT, token.FLOAT, token.IMAG, token.CHAR, token.STRING,
		token.LPAREN, token.MUL, token.AND, token.NOT, token.SUB, token.ADD, token.XOR, token.FUNC, token.LBRACK:
		return true
	}
	return false
}

// trimBody drops the whitespace a block's body starts and ends with on the
// lines of its braces: {for … { <li/> }} adds one child.
func trimBody(kids []jsxNode) []jsxNode {
	if len(kids) > 0 {
		if t, ok := kids[0].(*jsxText); ok {
			if t.val = strings.TrimLeft(t.val, " "); t.val == "" {
				kids = kids[1:]
			}
		}
	}
	if len(kids) > 0 {
		if t, ok := kids[len(kids)-1].(*jsxText); ok {
			if t.val = strings.TrimRight(t.val, " "); t.val == "" {
				kids = kids[:len(kids)-1]
			}
		}
	}
	return kids
}

// caseAt reports whether a match body's next case starts at i.
func (p *jsxParser) caseAt(i int) bool {
	if i > 0 && isIdentByte(p.src[i-1]) {
		return false
	}
	rest := p.src[i:]
	for _, kw := range []string{"case", "default"} {
		if strings.HasPrefix(string(rest[:min(len(rest), len(kw))]), kw) && !isIdentByte(p.at(i+len(kw))) {
			return kw == "case" || p.at(p.space(i+len(kw))) == ':'
		}
	}
	return false
}

// goScan scans Go tokens from an offset of src.
type goScan struct {
	src  []byte
	base int
	s    scanner.Scanner
	f    *token.File
}

func newGoScan(src []byte, off int) *goScan {
	g := &goScan{src: src}
	g.reset(off)
	return g
}

func (g *goScan) reset(off int) {
	g.base = off
	g.f = token.NewFileSet().AddFile("", -1, len(g.src)-off)
	g.s.Init(g.f, g.src[off:], func(token.Position, string) {}, scanner.ScanComments)
}

// resume scans on from off, just after an operand (JSX), where a newline ends
// a statement as it would after the ) the scanner is shown in its place.
func (g *goScan) resume(off int) {
	buf := append([]byte{')'}, g.src[off:]...)
	g.base = off - 1
	g.f = token.NewFileSet().AddFile("", -1, len(buf))
	g.s.Init(g.f, buf, func(token.Position, string) {}, scanner.ScanComments)
	g.s.Scan()
}

func (g *goScan) next() tok {
	pos, t, lit := g.s.Scan()
	return tok{g.base + g.f.Offset(pos), t, lit}
}

// significant is the next token that isn't a comment or an inserted semicolon.
func (g *goScan) significant() tok {
	for {
		t := g.next()
		if !trivia(t) {
			return t
		}
	}
}

// goUntil reads Go tokens from g, after first, until stop matches one at depth
// zero, and returns the first and last tokens before it and the stopping one.
// JSX in operand position is read as a tree of its own. The tokens read are
// kept for the scan for ? and match.
func (p *jsxParser) goUntil(g *goScan, first tok, prev token.Token, open int, stop func(tok) bool) (start, last, at tok) {
	start.off = -1
	d := 0
	var toks []tok
	for t := first; ; t = g.next() {
		switch {
		case t.tok == token.EOF:
			p.fail(open, "unclosed {")
		case t.tok == token.COMMENT:
			continue
		case trivia(t):
			toks = append(toks, t)
			continue
		case d == 0 && stop(t):
			p.goToks = append(p.goToks, toks)
			return start, last, t
		case isOpen(t.tok):
			d++
		case isClose(t.tok):
			if d == 0 {
				p.strayClose(t, toks, open)
			}
			d--
		case t.tok == token.LSS && jsxStarts(prev) && jsxTagAt(p.src, t.off):
			if prev == token.LBRACE && p.f.html != nil && opensFuncBody(toks) {
				p.misplacedMarkupFunc(t.off)
			}
			end := p.tree(t.off)
			t = tok{t.off, token.IDENT, string(p.src[t.off:end])}
			g.resume(end)
		}
		toks = append(toks, t)
		if start.off < 0 {
			start = t
		}
		last, prev = t, t.tok
	}
}

// expr reads the Go expression in the braces at i. It returns its span, where
// the braces end, and whether there is an expression (not just a comment).
func (p *jsxParser) expr(i int) (span, int, bool) {
	g := newGoScan(p.src, i+1)
	start, last, rb := p.goUntil(g, g.next(), token.LBRACE, i, func(t tok) bool { return t.tok == token.RBRACE })
	if start.off < 0 {
		return span{}, rb.off + 1, false
	}
	if start.tok == token.FUNC {
		p.funcLitParses(start.off, last.end(), p.goToks[len(p.goToks)-1])
	}
	return span{start.off, last.end()}, rb.off + 1, true
}

// topCommas reports whether the expression at sp lists values — holds a
// comma at its top level, outside brackets, strings and comments — as
// class={design.TextareaClass, "resize-none"} does.
func topCommas(src []byte, sp span) bool {
	var sc scanner.Scanner
	text := []byte(string(src[sp.start:sp.end]))
	fset := token.NewFileSet()
	sc.Init(fset.AddFile("", fset.Base(), len(text)), text, nil, 0)
	depth := 0
	for {
		_, t, _ := sc.Scan()
		switch t {
		case token.EOF:
			return false
		case token.LPAREN, token.LBRACK, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACK, token.RBRACE:
			depth--
		case token.COMMA:
			if depth == 0 {
				return true
			}
		}
	}
}

// strayClose fails at t, a ) or ] closing nothing the expression in the {
// at open opened: Go's error at the token, not an unclosed { at the start.
func (p *jsxParser) strayClose(t tok, toks []tok, open int) {
	var sig []tok
	for _, x := range toks {
		if !trivia(x) {
			sig = append(sig, x)
		}
	}
	where := "the { at line " + strconv.Itoa(p.f.at(open).Line) + " closes with }"
	if p.attrBrace {
		where = "the attribute closes with }"
	}
	if len(sig) > 0 && sig[0].tok == token.FUNC && sig[len(sig)-1].tok == token.RBRACE {
		p.failCode("E0003", t.off, "unexpected %s after the func literal; %s", t.tok, where)
	}
	p.failCode("E0003", t.off, "unexpected %s: nothing it closes is open; %s", t.tok, where)
}

// funcLitParses fails, at Go's error, when the func literal src[start:end]
// read from toks doesn't parse for a bracket closing nothing in its body:
// return nil ) closes the body's { early, so the literal ends there. The
// language's own syntax in it — ?, match, markup — is never that error.
func (p *jsxParser) funcLitParses(start, end int, toks []tok) {
	text := []byte(string(p.src[start:end]))
	for _, t := range toks {
		if t.off < start || t.off >= end {
			continue
		}
		switch {
		case t.tok == token.ILLEGAL && t.lit == "?":
			text[t.off-start] = ' '
		case t.tok == token.IDENT && (t.lit == "match" || strings.HasPrefix(t.lit, "<")):
			return // the language's, not Go's: the compiler reads it
		}
	}
	_, err := parser.ParseExpr(string(text))
	var list scanner.ErrorList
	if !errors.As(err, &list) || len(list) == 0 {
		return
	}
	e := list[0]
	off := 0
	for line := 1; line < e.Pos.Line && off < len(text); off++ {
		if text[off] == '\n' {
			line++
		}
	}
	off += e.Pos.Column - 1
	if off < 0 || off >= len(text) || text[off] != ')' && text[off] != ']' {
		return
	}
	p.failCode("E0003", start+off, "unexpected %c in the func literal's body: it closes nothing there, so the body ends early", text[off])
}

// hole reads a {…} child: an expression, a comment, or a block.
func (p *jsxParser) hole(i int) (jsxNode, int) {
	g := newGoScan(p.src, i+1)
	t := g.significant()
	switch {
	case t.tok == token.FOR || t.tok == token.IF:
		return p.block(g, t, i, false)
	case t.tok == token.IDENT && t.lit == "match":
		save := g.s
		if n := g.significant(); exprStart(n.tok) {
			return p.matchBlock(g, t, n, i, false)
		}
		g.s = save
	}
	sp, end, ok := p.expr(i)
	if !ok {
		return nil, end
	}
	return &jsxHole{expr: sp}, end
}

// header reads a for or if header starting at head to its body's {, returning
// the offset just after the {. A { that leaves the header unparsable opens a
// composite literal (range []string{"a"} {), so it is skipped like Go would.
func (p *jsxParser) header(g *goScan, kw token.Token, head, open int, bare bool) int {
	_, _, lb := p.goUntil(g, g.next(), kw, open, braceAt)
	p.bodyOpens(lb, head, bare)
	first := lb.off
	for lb.tok == token.LBRACE && !headerParses(p.src[head:lb.off]) {
		for depth := 1; depth > 0; {
			switch t := g.next(); t.tok {
			case token.LBRACE:
				depth++
			case token.RBRACE:
				depth--
			case token.EOF:
				return first + 1
			}
		}
		_, _, lb = p.goUntil(g, g.next(), kw, open, braceAt)
		p.bodyOpens(lb, head, bare)
	}
	if lb.tok != token.LBRACE {
		return first + 1
	}
	return lb.off + 1
}

func braceAt(t tok) bool { return t.tok == token.LBRACE || t.tok == token.RBRACE }

// bodyOpens fails unless a header, from the keyword at head, stopped at its
// body's {.
func (p *jsxParser) bodyOpens(stop tok, head int, bare bool) {
	if stop.tok == token.LBRACE {
		return
	}
	kw, _ := p.name(head)
	if bare {
		p.fail(head, "%s in a block's body starts a nested block, and needs a { after its header (write {\"%s\"} for the text)", kw, kw)
	}
	p.fail(head, "expected { after the %s header", kw)
}

func headerParses(h []byte) bool {
	text := strings.TrimPrefix(strings.TrimSpace(string(h)), "else")
	_, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() {\n"+text+" {}\n}\n", 0)
	return err == nil
}

// block reads a for or if block from its keyword; bare, written without the
// braces around it, it ends with its last body.
func (p *jsxParser) block(g *goScan, kw tok, open int, bare bool) (jsxNode, int) {
	b := &jsxBlock{}
	head, prev := kw.off, kw.tok
	for {
		var h int
		if prev == token.ELSE {
			h = g.significant().off + 1
		} else {
			h = p.header(g, prev, head, open, bare)
		}
		b.heads = append(b.heads, span{head, h})
		kids, rb := p.children(h, nil, open, false)
		b.bodies = append(b.bodies, kids)
		g.reset(rb + 1)
		next := g.significant()
		if kw.tok == token.IF && next.tok == token.ELSE {
			head, prev = next.off, token.ELSE
			save := g.s
			switch after := g.significant(); after.tok {
			case token.IF:
				prev = token.IF
			case token.LBRACE:
				g.s = save
			default:
				p.fail(after.off, "expected if or { after else")
			}
			continue
		}
		if bare {
			return b, rb + 1
		}
		if next.tok != token.RBRACE {
			p.fail(next.off, "expected } to close the block opened at line %d", p.f.at(open).Line)
		}
		return b, next.off + 1
	}
}

// matchBlock reads {match subject { case P: children … }}. The match is lowered
// like any other; its case bodies are children.
func (p *jsxParser) matchBlock(g *goScan, kw, first tok, open int, bare bool) (jsxNode, int) {
	subj, last, lb := p.goUntil(g, first, kw.tok, open, braceAt)
	p.bodyOpens(lb, kw.off, bare)
	m := &matchStmt{start: kw.off, subj: span{subj.off, last.end()}, lbrace: lb.off}
	b := &jsxBlock{m: m}
	i := lb.off + 1
	for {
		g.reset(i)
		t := g.significant()
		switch t.tok {
		case token.RBRACE:
			if len(m.cases) == 0 {
				p.fail(kw.off, "a match needs at least one case")
			}
			m.rbrace = t.off
			if bare {
				p.matches = append(p.matches, m)
				return b, t.off + 1
			}
			g.reset(t.off + 1)
			if end := g.significant(); end.tok != token.RBRACE {
				p.fail(end.off, "expected } to close the block opened at line %d", p.f.at(open).Line)
			} else {
				p.matches = append(p.matches, m)
				return b, end.off + 1
			}
		case token.CASE, token.DEFAULT:
			mc := p.caseHeader(g, t)
			m.cases = append(m.cases, mc)
			kids, end := p.children(mc.colon+1, nil, open, true)
			b.cases = append(b.cases, kids)
			i = end
		default:
			p.fail(t.off, "expected case or default in match")
		}
	}
}

// caseHeader reads `case P, Q if guard:` like matchAt does from tokens.
func (p *jsxParser) caseHeader(g *goScan, kw tok) *matchCase {
	mc := &matchCase{start: kw.off, guard: span{-1, -1}}
	d, patStart := 0, -1
	wantPat, wantGuard := kw.tok == token.CASE, false
	var prev tok
	for {
		h := g.next()
		switch {
		case h.tok == token.EOF:
			p.fail(kw.off, "unterminated case in match")
		case trivia(h):
			continue
		}
		if wantPat {
			patStart, wantPat = h.off, false
		}
		if wantGuard {
			mc.guard.start, wantGuard = h.off, false
		}
		switch {
		case isOpen(h.tok):
			d++
		case isClose(h.tok):
			d--
		case d == 0 && h.tok == token.COMMA && mc.guard.start < 0:
			mc.pats = append(mc.pats, span{patStart, prev.end()})
			wantPat = true
		case d == 0 && h.tok == token.IF && mc.guard.start < 0:
			if patStart >= 0 {
				mc.pats = append(mc.pats, span{patStart, prev.end()})
				patStart = -1
			}
			wantGuard = true
		case d == 0 && h.tok == token.COLON:
			if mc.guard.start >= 0 {
				mc.guard.end = prev.end()
			} else if patStart >= 0 {
				mc.pats = append(mc.pats, span{patStart, prev.end()})
			}
			mc.colon = h.off
			if kw.tok == token.CASE && len(mc.pats) == 0 {
				p.fail(kw.off, "a case needs a pattern; use case _: for anything")
			}
			return mc
		}
		prev = h
	}
}

// jsxTextValue applies React's whitespace rules to text between tags: lines are
// trimmed where they meet a line break, blank lines dropped, the rest joined
// with one space; then HTML entities are decoded.
func jsxTextValue(raw string) string {
	lines := strings.Split(raw, "\n")
	last := 0
	for i, l := range lines {
		if strings.Trim(l, " \t\r") != "" {
			last = i
		}
	}
	var b strings.Builder
	for i, l := range lines {
		l = strings.ReplaceAll(l, "\t", " ")
		if i > 0 {
			l = strings.TrimLeft(l, " \r")
		}
		if i < len(lines)-1 {
			l = strings.TrimRight(l, " \r")
		}
		if l == "" {
			continue
		}
		if i != last {
			l += " "
		}
		b.WriteString(l)
	}
	return html.UnescapeString(b.String())
}

// jsxPiece is a piece of a tree's lowering: generated text, or a span of the
// source left as it is.
type jsxPiece struct {
	text string
	keep span
	copy bool // keep is copied out of the source's order
	drop bool // keep is left out, with what rewrites it
}

type jsxWriter struct {
	streaming bool   // the block being written is a stream container's loop (streams.go)
	container bool   // the element being written is a stream's container (streams.go)
	inLoop    bool   // writing a loop's body
	q         string // the target's qualifier
	f         *fileState
	t         *jsxTree
	final     bool     // the tree's last lowering: its names are for good
	out       *stream  // where pieces are written
	sink      *stream  // the statements before the tree's expression
	inBlock   bool     // writing a block's body
	ran       []string // the template's statements written so far
	names     map[string]bool
	sel       *jsxAttr       // the model of the <select> whose options are being written
	inCtx     int            // writing children in ui.Ctx: a hole reading ctx is read there, not captured
	guards    int            // the blocks guarded so far (guards.go)
	cap       *clientCap     // the client frame's arm the next piece is (clientframe.go)
	mount     string         // the variable a client component's mount is, written after its frames
	inSlot    int            // the slot of the ClientIn the hole being written is, +1 (clientin.go)
	inLabels  map[string]int // each ClientIn hole's label: its slot
}

func (w *jsxWriter) gen(s string) { w.out.p = append(w.out.p, jsxPiece{text: s, keep: span{-1, -1}}) }
func (w *jsxWriter) keep(s span)  { w.out.p = append(w.out.p, jsxPiece{keep: s}) }

// copy writes a span of the source, mapped to it, where the spans kept
// around it are later in the source.
func (w *jsxWriter) copy(s span) { w.out.p = append(w.out.p, jsxPiece{keep: s, copy: true}) }

// jsxEdits lowers a tree, as it stands, to edits: its expression in its
// place, the statements building its blocks before the return whose value
// it is, or with it in a function literal called in its place.
func (f *fileState) jsxEdits(t *jsxTree, final bool) edits {
	w := &jsxWriter{q: f.target.q, f: f, t: t, final: final, out: &stream{}, sink: &stream{}, inBlock: t.fn, inLoop: t.fn}
	if c := t.client; c != nil && c.ready && !c.failed {
		c.beginWrite()
		c.scopeVar = ""
		if len(c.inFrame) > 0 {
			c.scopeVar = w.varName("vkScope")
			gen := f.genQual(stateGenPath(f.target.pkg))
			w.stmts(func() { w.gen(c.scopeVar + " := " + gen + "ClientScope()\n") })
		}
		w.cap = &clientCap{root: true}
	}
	w.piece([]jsxNode{t.root})
	if c := t.client; w.mount != "" {
		w.stmts(func() { w.gen(w.mount + " := " + c.mount(f.genQual(stateGenPath(f.target.pkg))) + "\n") })
	}
	expr, stmts := w.out.p, w.sink.p
	if t.fn {
		head := " " + w.q + "Node {\n"
		if t.typed {
			head = "{\n"
		}
		lit := []jsxPiece{{text: head, keep: span{-1, -1}}}
		lit = append(lit, stmts...)
		lit = append(lit, jsxPiece{text: "return ", keep: span{-1, -1}})
		lit = append(lit, expr...)
		expr, stmts = append(lit, jsxPiece{text: "\n}", keep: span{-1, -1}}), nil
	}
	ret := -1
	if len(stmts) > 0 && t.returned {
		ret = returnAt(f.src, t.start)
	}
	if len(stmts) > 0 && ret < 0 {
		lit := []jsxPiece{{text: "func() " + w.q + "Node {\n", keep: span{-1, -1}}}
		lit = append(lit, stmts...)
		lit = append(lit, jsxPiece{text: "return ", keep: span{-1, -1}})
		lit = append(lit, expr...)
		expr = append(lit, jsxPiece{text: "\n}()", keep: span{-1, -1}})
		stmts = nil
	}
	out := f.pieceEdits(t, t.start, t.end, expr)
	for i, p := range stmts {
		e := edit{start: ret, end: ret, text: p.text, prio: i, own: t}
		if p.keep.start >= 0 {
			e.text, e.src, e.copy, e.drop = string(f.src[p.keep.start:p.keep.end]), p.keep.start+1, true, p.drop
		}
		out = append(out, e)
	}
	return out
}

// pieceEdits is ps in place of src[start:end]: edits of the gaps between
// the spans kept in the source's order, the others copied or dropped.
func (f *fileState) pieceEdits(t *jsxTree, start, end int, ps []jsxPiece) edits {
	var out edits
	var buf strings.Builder
	cur := start
	flush := func(to int) {
		text := buf.String()
		if to > cur || text != "" {
			out = append(out, edit{start: cur, end: to, text: text, own: t})
		}
		buf.Reset()
	}
	for _, p := range ps {
		if p.keep.start < 0 {
			buf.WriteString(p.text)
			continue
		}
		if p.copy || p.keep.start < cur {
			if buf.Len() > 0 {
				out = append(out, edit{start: cur, end: cur, text: buf.String(), own: t})
				buf.Reset()
			}
			e := edit{start: cur, end: cur, text: string(f.src[p.keep.start:p.keep.end]), src: p.keep.start + 1, copy: true, own: t, drop: p.drop}
			out = append(out, e)
			continue
		}
		flush(p.keep.start)
		cur = p.keep.end
	}
	flush(end)
	return out
}

// returnAt is the offset of the return keyword before off, or -1.
func returnAt(src []byte, off int) int {
	i := off
	for i > 0 && strings.IndexByte(" \t\r\n", src[i-1]) >= 0 {
		i--
	}
	if i >= 6 && string(src[i-6:i]) == "return" && (i == 6 || !isIdentByte(src[i-7])) {
		return i - 6
	}
	return -1
}

// rawString is s as a raw string literal.
func rawString(s string) string { return "`" + s + "`" }

// attrValue writes an expression attribute's value: an event's handler as
// it is (a template's on… hole takes a func or commands), a read of states
// lowered.
func (w *jsxWriter) attrValue(a *jsxAttr) {
	if a.some != "" {
		some := a.some
		a.some = ""
		w.gen(some + ".Some(")
		w.attrValue(a)
		w.gen(")")
		a.some = some
		return
	}
	if a.emods != nil && a.kind == 'e' && (isEvent(a.name) || a.name == "on") {
		w.modded(a, func() { w.attrValueOf(a) })
		return
	}
	w.attrValueOf(a)
}

func (w *jsxWriter) attrValueOf(a *jsxAttr) {
	switch a.kind {
	case 's':
		w.gen(strconv.Quote(a.val))
	case 'b':
		w.gen("true")
	default:
		if a.classList {
			// class={a, "b"}: the values of a class list, merged
			w.gen(w.q + "MergeClasses(")
			w.keep(a.expr)
			w.gen(")")
			return
		}
		if a.bind != nil {
			w.bind(a.bind)
			return
		}
		if a.write != nil {
			w.bind(a.write)
			return
		}
		if a.push != nil {
			w.bind(a.push)
			return
		}
		if a.stmts {
			// Until its types are known: the statements as a handler.
			w.gen("func() { ")
			w.keep(a.expr)
			w.gen(" }")
			return
		}
		if a.idStr && w.f.eng.formField(w.f, a) {
			w.modelCall("For", "", a)
			w.gen(".ID()")
			return
		}
		if a.ref && !a.of && (w.addressable(a) || a.name == "model" || a.scope != nil) { // a component's model is always a reference: its field is a ui.FieldRef
			w.modelCall("For", "", a)
			return
		}
		if call, ok := w.handlerCall(a); ok {
			// onClick={p.Cancel(ctx, o.ID)}: the call is the handler, and the
			// ctx it names is the event's.
			params := ""
			if mentionsCtx(call) {
				params = "ctx context.Context"
			}
			if w.f.eng.info.Types[call].IsVoid() {
				w.gen("func(" + params + ") { ")
			} else {
				w.gen("func(" + params + ") error { return ")
			}
			w.keep(a.expr)
			w.gen(" }")
			return
		}
		w.keep(a.expr)
	}
}

// handlerCall is an event's expression when it is a call the handler runs:
// one with no result or only an error.
func (w *jsxWriter) handlerCall(a *jsxAttr) (*ast.CallExpr, bool) {
	e := w.f.eng
	if !a.event || e.info == nil {
		return nil, false
	}
	x, ok := ast.Unparen(e.attrExpr(w.f, a)).(*ast.CallExpr)
	return x, ok && isHandlerCall(e.info.Types[x])
}

// isHandlerCall reports whether a call's result makes it an event's
// handler rather than the value of one: no result, or only an error.
func isHandlerCall(tv types.TypeAndValue) bool {
	return tv.IsVoid() || tv.Type != nil && types.Identical(tv.Type, errorType)
}

// mentionsCtx reports whether x names ctx: an event's handler call that
// does takes the event's context.
func mentionsCtx(x ast.Expr) bool {
	found := false
	ast.Inspect(x, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "ctx" {
			found = true
		}
		return !found
	})
	return found
}

// lineStmt reports whether a template's Go statement starts at i: the first
// thing on its line, an if, for or switch, or an assignment.
func (p *jsxParser) lineStmt(i int) bool {
	j := i
	for j > 0 && (p.src[j-1] == ' ' || p.src[j-1] == '\t') {
		j--
	}
	if j > 0 && p.src[j-1] != '\n' || i < len(p.src) && (p.src[i] == ' ' || p.src[i] == '\t' || p.src[i] == '\n') {
		return false
	}
	for _, kw := range []string{"if", "for", "switch"} {
		if strings.HasPrefix(string(p.src[i:min(i+len(kw), len(p.src))]), kw) {
			c := p.at(i + len(kw))
			return c == ' ' || c == '\t' || c == '(' || c == '{' && kw == "switch"
		}
	}
	if !isLetter(p.at(i)) && p.at(i) != '_' {
		return false
	}
	if p.funcVar(i) {
		return true
	}
	g := newGoScan(p.src, i)
	for {
		switch t := g.next(); t.tok {
		case token.IDENT, token.PERIOD, token.COMMA:
		case token.DEFINE, token.ASSIGN, token.ADD_ASSIGN, token.SUB_ASSIGN, token.MUL_ASSIGN, token.QUO_ASSIGN:
			return true
		case token.INC, token.DEC:
			return true
		default:
			return false
		}
	}
}

// stmt reads a template's simple statement, up to its line's end.
func (p *jsxParser) stmt(g *goScan, first tok) (jsxNode, int) {
	if end, ok := p.markupFuncStmt(first); ok {
		return &jsxBlock{stmt: true, heads: []span{{first.off, end}}}, end
	}
	depth, end := 0, first.end()
	for t := g.next(); ; t = g.next() {
		switch {
		case t.tok == token.EOF:
			return &jsxBlock{stmt: true, heads: []span{{first.off, end}}}, end
		case isOpen(t.tok):
			depth++
		case isClose(t.tok):
			if depth == 0 {
				return &jsxBlock{stmt: true, heads: []span{{first.off, end}}}, end
			}
			depth--
		case t.tok == token.SEMICOLON && depth == 0:
			return &jsxBlock{stmt: true, heads: []span{{first.off, end}}}, end
		}
		if !trivia(t) {
			end = t.end()
		}
	}
}

// switchBlock reads a template's switch: its cases' bodies are markup.
func (p *jsxParser) switchBlock(g *goScan, kw tok) (jsxNode, int) {
	h := p.header(g, token.SWITCH, kw.off, kw.off, true)
	b := &jsxBlock{sw: true, heads: []span{{kw.off, h}}}
	i := h
	for {
		g.reset(i)
		t := g.significant()
		switch t.tok {
		case token.RBRACE:
			b.rbrace = t.off
			return b, t.off + 1
		case token.CASE, token.DEFAULT:
			depth := 0
			for c := g.next(); ; c = g.next() {
				if c.tok == token.EOF {
					p.fail(t.off, "unterminated case")
				}
				if isOpen(c.tok) {
					depth++
				} else if isClose(c.tok) {
					depth--
				} else if c.tok == token.COLON && depth == 0 {
					b.heads = append(b.heads, span{t.off, c.end()})
					kids, end := p.children(c.end(), nil, kw.off, true)
					b.cases = append(b.cases, kids)
					i = end
					break
				}
			}
		default:
			p.fail(t.off, "expected case or default in switch")
		}
	}
}

// attrParts splits a template's attribute text at its holes; {{ is a brace.
func (p *jsxParser) attrParts(start, end int) []attrPart {
	var out []attrPart
	var b strings.Builder
	for i := start; i < end; {
		switch {
		case p.src[i] == '{' && i+1 < end && p.src[i+1] == '{':
			b.WriteByte('{')
			i += 2
		case p.src[i] == '{':
			if b.Len() > 0 {
				out = append(out, attrPart{text: html.UnescapeString(b.String())})
				b.Reset()
			}
			sp, j, ok := p.expr(i)
			if !ok {
				p.fail(i, "an empty hole")
			}
			out = append(out, attrPart{expr: sp})
			i = j
		default:
			b.WriteByte(p.src[i])
			i++
		}
	}
	if b.Len() > 0 || len(out) == 0 {
		out = append(out, attrPart{text: html.UnescapeString(b.String())})
	}
	return out
}

// callsEvent reports whether an event attribute of the tree is a call: the
// handler when it has no result, which only types tell.
func (t *jsxTree) callsEvent(src []byte) bool {
	for _, ev := range t.events {
		if x, err := parser.ParseExpr(string(src[ev.attr.expr.start:ev.attr.expr.end])); err == nil {
			if _, ok := ast.Unparen(x).(*ast.CallExpr); ok {
				return true
			}
		}
	}
	return false
}

// inlineScript is a template's script or style content: text, but for the
// {json(x)} holes of a <script is:inline>.
func (p *jsxParser) inlineScript(el *jsxElem, start, end int) []jsxNode {
	inline := false
	for _, a := range el.attrs {
		inline = inline || a.name == "is:inline"
	}
	var out []jsxNode
	i := start
	for inline {
		k := strings.Index(string(p.src[i:end]), "{json(")
		if k < 0 {
			break
		}
		k += i
		sp, j, ok := p.expr(k)
		if !ok || j > end || sp.end-sp.start < len("json()") || p.src[sp.end-1] != ')' {
			p.fail(k, "{json(…)} isn't closed")
		}
		if k > i {
			out = append(out, &jsxText{start: i, val: string(p.src[i:k])})
		}
		out = append(out, &jsxHole{expr: span{sp.start + len("json("), sp.end - 1}, json: true})
		i = j
	}
	if i < end {
		out = append(out, &jsxText{start: i, val: string(p.src[i:end])})
	}
	return out
}

// jsxInVuka lets a .vuka file hold JSX: only the compiler's own tests of
// the lowering a .vuka.html file's markup compiles through set it.
var jsxInVuka bool

// markupOutsideTemplate reports JSX at off that a person wrote outside a
// .vuka.html file's markup: in a .vuka file, or in a template file's Go
// header (E0151). Markup is written in .vuka.html files only; the JSX the
// compiler makes of their markup is what it lowers.
func (f *fileState) markupOutsideTemplate(off int, errs *ErrorList) {
	if f.jsxReported || jsxInVuka && f.html == nil {
		return
	}
	switch {
	case f.html == nil:
		errs.add("E0151", f.at(off), "markup in a .vuka file: a .vuka file is logic, and markup is written in .vuka.html files").
			help("move the markup into a .vuka.html file: the struct it renders above, the markup below; logic stays in .vuka and .go files")
	case f.html.shape != nil && f.html.toSrc(off) < f.html.markup:
		errs.add("E0151", f.at(off), "markup in a .vuka.html file's Go header: the header is Go, and the file's markup starts at its first line starting with <").
			help("write the markup below the Go header, as the struct's markup, or in its own .vuka.html file used as a tag")
	default:
		return
	}
	f.jsxReported = true
}

// directive refuses a vuka: attribute the template's lowering left in
// place (directives.go): vuka:if on markup with no block to lower to, or
// one the namespace doesn't hold.
func (p *jsxParser) directive(el *jsxElem, a *jsxAttr) {
	e := unknownDirective(a, attrText(a, string(p.src)))
	if a.name == directivePrefix+"if" {
		e = directiveError(token.Position{}, len(a.name), "vuka:if conditions an element of a template's markup, and <%s> has no block to lower to here", el.tag).
			help("write the block: if ok { <%s>…</%s> }", el.tag, el.tag)
	}
	panic(jsxError{off: a.off, msg: e.Msg, code: e.Code, err: e})
}
