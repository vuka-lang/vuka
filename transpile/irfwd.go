package transpile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
	"github.com/vuka-lang/vuka/v2/toolchain/htmldata"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Fallthrough in a host build (docs/ui/components.md, "Fallthrough"): what
// a tag writes that no param takes goes on to the component's forward
// element, its markup's one top-level element or the one marked with a
// bare forward, as a Go build passes it (forward.go). The component's
// template is compiled as it is until a tag passes something on or gives
// the element to a child (asChild): then the forward element is a fwdel
// node, which the engine writes with the caller's attributes, and the
// component is compiled again so.

func init() { onElement(forwardElementHook) }

// fwdInfo is a component's forward element: the element, and what the
// forward plan of a Go build says of it.
type fwdInfo struct {
	el    *jsxElem
	attrs bool   // the component declares Attrs or Fallthrough: it takes everything its tag passes on
	name  string // that param's name
	fallInfo
}

// forwardElementHook writes the forward element of a component compiled
// for fallthrough.
func forwardElementHook(w *irWriter, b *irBuilder, el *jsxElem) bool {
	if !w.fwdMode || w.fwd == nil || w.fwd.el != el {
		return false
	}
	w.fwdElement(b, el)
	return true
}

// fwdCand is an attribute of a component tag that is a param, or is passed
// on: a plain one is an argument until the component says it isn't one; the
// others (attr:name, events, bind:value, ref, a value with holes) are
// passed on and never params.
type fwdCand struct {
	a     *jsxAttr
	entry *hostir.FwdAttr
	plain bool
}

// forwardAnalysis finds a stateless component's forward element, reporting
// what a Go build does of how it is marked (E0137).
func (w *irWriter) forwardAnalysis(root *jsxElem) *fwdInfo {
	typ := ShapeTypeName(w.f.name)
	fail := func(off int, msg, help string) {
		w.errs.add("E0137", w.f.at(off), "%s", msg).Help = help
	}
	if name, ok := w.attrsParam(); ok {
		var marked *jsxElem
		walkJSX(root, func(el *jsxElem) {
			if marked == nil && forwardAttr(el) != nil {
				marked = el
			}
		})
		if marked != nil {
			fail(marked.start, "forward marks <"+marked.tag+">, and "+typ+" declares "+name+", which takes the attributes its tag passes on, wherever its markup spreads them ({"+name+"...})", "drop forward")
		}
		return &fwdInfo{attrs: true, name: name, fallInfo: fallInfo{typ: typ, forward: "div"}}
	}
	var markers []*jsxElem
	var loopMarker *jsxElem
	var walk func(ns []jsxNode, loop bool)
	walk = func(ns []jsxNode, loop bool) {
		for _, n := range ns {
			switch n := n.(type) {
			case *jsxElem:
				if forwardAttr(n) != nil {
					markers = append(markers, n)
					if loop && loopMarker == nil {
						loopMarker = n
					}
				}
				walk(n.kids, loop)
			case *jsxBlock:
				inLoop := loop
				if len(n.heads) > 0 {
					head := strings.TrimSpace(w.text(n.heads[0]))
					inLoop = loop || strings.HasPrefix(head, "for ") || head == "for"
				}
				for _, b := range n.bodies {
					walk(b, inLoop)
				}
				for _, b := range n.cases {
					walk(b, loop)
				}
			}
		}
	}
	walk(root.kids, false)
	for _, el := range markers {
		if a := forwardAttr(el); a.kind != 'b' {
			fail(a.off, "forward takes no value: it marks the element "+typ+"'s tag passes its attributes on to", "write it bare: <"+el.tag+" forward>")
			return nil
		}
	}
	switch {
	case len(markers) > 1:
		var names []string
		for _, el := range markers {
			names = append(names, "<"+el.tag+"> (line "+strconv.Itoa(w.f.at(el.start).Line)+")")
		}
		fail(markers[1].start, typ+" marks two forward elements, "+strings.Join(names, " and ")+": what its tag passes on goes to one", "keep forward on the element a caller's class and attributes belong on")
		return nil
	case loopMarker != nil:
		fail(loopMarker.start, "forward marks <"+loopMarker.tag+"> inside a for loop: it renders once per item, and what "+typ+"'s tag passes on goes to one element", "mark an element outside the loop")
		return nil
	}
	fi := &fwdInfo{fallInfo: fallInfo{typ: typ}}
	var fwd *jsxElem
	var roots []string
	if len(markers) == 1 {
		fwd = markers[0]
	} else {
		var elems []*jsxElem
		var top func(ns []jsxNode) []jsxNode
		top = func(ns []jsxNode) []jsxNode {
			var out []jsxNode
			for _, n := range ns {
				if el, ok := n.(*jsxElem); ok && el.frag {
					out = append(out, top(el.kids)...)
				} else {
					out = append(out, n)
				}
			}
			return out
		}
		for _, n := range top(root.kids) {
			switch n := n.(type) {
			case *jsxText:
				if strings.TrimSpace(n.val) != "" {
					roots = append(roots, "text")
				}
			case *jsxHole:
				roots = append(roots, holeName(w.text(n.expr)))
			case *jsxBlock:
				if !n.stmt {
					roots = append(roots, "an if")
				}
			case *jsxElem:
				switch {
				case n.isAsset():
				case strings.HasPrefix(n.tag, "slot:"):
					roots = append(roots, "<"+n.tag+">")
				default:
					elems = append(elems, n)
					roots = append(roots, "<"+n.tag+">")
				}
			}
		}
		if len(elems) == 1 && len(roots) == 1 {
			fwd = elems[0]
		}
	}
	switch {
	case fwd != nil && isComponent(fwd.tag):
		fi.forward = "<" + fwd.tag + ">"
	case fwd != nil:
		fi.el = fwd
		fi.forward = fwd.tag
		fi.own = fwdOwn(fwd)
	case len(roots) == 0:
		fi.forward = "-"
	case len(roots) == 1:
		fi.forward = "-" + roots[0]
	default:
		fi.forward = "?" + strings.Join(roots, "|")
	}
	return fi
}

// fwdOwn are the attributes the forward element sets in a way a caller's
// can't replace, lower-cased: its events, its style, its bindings, a value
// it computes.
func fwdOwn(el *jsxElem) []string {
	var own []string
	for _, a := range el.attrs {
		name := strings.ToLower(a.name)
		switch {
		case a.name == "forward", a.kind == 'r':
		case a.name == "class" || a.name == "className", strings.HasPrefix(a.name, "class:"):
		case strings.HasPrefix(a.name, "style:"):
			own = appendOnce(own, "style")
		case a.event || isEvent(a.name) || strings.HasPrefix(a.name, "bind:") || a.pass || a.omit || a.mfn || forwardKeeps[name] || strings.Contains(a.name, ":"):
			own = appendOnce(own, strings.TrimPrefix(name, passPrefix))
		case a.kind == 's' || a.kind == 'b':
		default:
			own = appendOnce(own, name)
		}
	}
	return own
}

// replaceable reports whether the forward element's attribute a is one a
// caller's of that name replaces: written as text or bare.
func replaceable(a *jsxAttr) bool {
	name := strings.ToLower(a.name)
	switch {
	case a.name == "forward", a.kind == 'r', isClassAttr(a), strings.HasPrefix(a.name, "style:"):
		return false
	case a.event || isEvent(a.name) || strings.HasPrefix(a.name, "bind:") || a.pass || a.omit || a.mfn || forwardKeeps[name] || strings.Contains(a.name, ":"):
		return false
	}
	return a.kind == 's' || a.kind == 'b'
}

// attrEntries are el's attributes as the engine writes them: each one a
// tree of its attribute text, the class attributes one, in written order.
func (w *irWriter) attrEntries(el *jsxElem, own bool) []hostir.FwdAttr {
	var out []hostir.FwdAttr
	classDone := false
	for _, a := range el.attrs {
		if a.name == "forward" && !a.pass {
			continue
		}
		b := &irBuilder{}
		w.attr(b, el, a, &classDone, el.tag == "form")
		t := b.tree()
		if len(t.D) == 0 && t.S[0] == "" {
			continue
		}
		e := hostir.FwdAttr{Name: strings.ToLower(htmlName(a.name)), Tree: &t}
		switch {
		case !a.pass && isClassAttr(a):
			e.Name, e.Class = "class", true
		case own && replaceable(a):
			e.Or = true
		}
		out = append(out, e)
	}
	return out
}

// elemContent is the tree of an element's content.
func (w *irWriter) elemContent(el *jsxElem) (*hostir.Tree, bool) {
	if isVoid(el.tag) {
		return nil, true
	}
	b := &irBuilder{}
	switch el.tag {
	case "script", "style":
		for _, k := range el.kids {
			if _, ok := k.(*jsxText); !ok {
				w.unsupported(el.start, "a value in a <"+el.tag+">", "")
				return nil, false
			}
		}
		w.nodes(b, el.kids, true)
	case "pre", "textarea":
		w.nodes(b, w.asWritten(el.kids), false)
	default:
		w.nodes(b, el.kids, false)
	}
	t := b.tree()
	return &t, true
}

// fwdElement writes the forward element as a fwdel node.
func (w *irWriter) fwdElement(b *irBuilder, el *jsxElem) {
	n := &hostir.FwdEl{Tag: el.tag, Void: isVoid(el.tag)}
	n.Attrs = w.attrEntries(el, true)
	n.All = !slices.ContainsFunc(el.attrs, isClassAttr)
	kids, ok := w.elemContent(el)
	if !ok {
		return
	}
	n.Kids = kids
	b.dyn(n)
}

// passOn takes the attributes of a component tag that are never params:
// asChild, attr:name, events, bind:value, ref and a value with holes. It
// reports whether it took a.
func (w *irWriter) passOn(c *irCall, el *jsxElem, a *jsxAttr) bool {
	n0 := len(*w.errs)
	entry := &hostir.FwdAttr{Name: strings.ToLower(htmlName(a.name))}
	b := &irBuilder{}
	switch {
	case a.name == "asChild" && !a.pass:
		if a.kind != 'b' {
			w.errs.add("E0106", w.f.at(a.off), "<%s asChild> takes asChild bare: <%s asChild>, the child its element", el.tag, el.tag)
			return true
		}
		c.asChild = a
		return true
	case a.pass:
		switch a.kind {
		case 'b':
			x := hostir.Literal(true)
			entry.X = &x
		case 's':
			x := hostir.Literal(a.val)
			entry.X = &x
		case 'e':
			op, ok := w.exprOperand(a.expr, "an attribute")
			if !ok {
				return true
			}
			entry.X = &op
		case 'p':
			entry.Parts = w.passParts(a)
		}
		entry.Omit = a.omit
	case a.name == "bind:value":
		fe := *el
		fe.tag = "input"
		w.bindValue(b, &fe, a)
		t := b.tree()
		entry.Name, entry.Tree = "value", &t
	case a.name == "ref":
		if a.kind != 's' || a.val == "" {
			w.unsupported(a.off, "the ref attribute", "")
			return true
		}
		w.refs[a.val] = true
		b.static(` data-vk-ref="` + html.EscapeString(a.val) + `"`)
		t := b.tree()
		entry.Tree = &t
	case isEvent(a.name):
		w.event(b, a, htmlName(a.name), false)
		t := b.tree()
		entry.Tree = &t
	case a.kind == 'p':
		entry.Parts = w.passParts(a)
	default:
		return false
	}
	if len(*w.errs) == n0 {
		c.cands = append(c.cands, &fwdCand{a: a, entry: entry})
	}
	return true
}

// passParts is an attribute's text with holes as the parts of its value.
func (w *irWriter) passParts(a *jsxAttr) []hostir.Operand {
	var parts []hostir.Operand
	for _, pt := range a.parts {
		if pt.expr.end == 0 {
			parts = append(parts, hostir.Literal(pt.text))
			continue
		}
		op, ok := w.exprOperand(pt.expr, "an attribute")
		if !ok {
			return nil
		}
		parts = append(parts, op)
	}
	return joinLits(parts)
}

// fwdChild reads the one element child of a tag that is asChild and
// writes it; false after reporting why it can't be (E0171).
func (w *irWriter) fwdChild(c *irCall, el *jsxElem) bool {
	tag := "<" + el.tag + " asChild>"
	var elems []*jsxElem
	text := false
	others := 0
	for _, k := range el.kids {
		switch k := k.(type) {
		case *jsxText:
			if strings.TrimSpace(k.val) != "" {
				text = true
			}
		case *jsxElem:
			if k.isSlot() {
				continue
			}
			elems = append(elems, k)
		default:
			others++
		}
	}
	n := len(elems) + others
	fail := func(off int, msg string) bool {
		w.errs.add("E0171", w.f.at(off), "%s", msg)
		return false
	}
	switch {
	case n == 0 && text:
		return fail(el.start, tag+" has text and no element: asChild makes its one element child "+el.tag+"'s forward element; wrap the text in the element it is: <a href=…>text</a>")
	case n == 0:
		return fail(el.start, tag+" has no children: asChild makes its one element child "+el.tag+"'s forward element; write it inside: "+tag+"<a href=…>…</a></"+el.tag+">")
	case n > 1 || text:
		what := strconv.Itoa(n) + " children"
		if text {
			what += " and text"
		}
		return fail(el.start, tag+" has "+what+": asChild makes its one element child "+el.tag+"'s forward element; keep one, its content inside it")
	case others > 0:
		return fail(el.start, tag+"'s child is a hole or a block, not an element: asChild makes its one element child "+el.tag+"'s forward element")
	case elems[0].comp != nil:
		return fail(elems[0].start, tag+"'s child is the component <"+elems[0].tag+">, and asChild takes an element: write the element it renders, or set the attributes on <"+elems[0].tag+">")
	}
	child := elems[0]
	n0 := len(*w.errs)
	ch := &hostir.FwdChild{Tag: child.tag, Void: isVoid(child.tag), Attrs: w.attrEntries(child, false)}
	kids, ok := w.elemContent(child)
	if !ok || len(*w.errs) > n0 {
		return false
	}
	ch.Kids = kids
	c.node.AsChild = ch
	return true
}

// unknownPassed reports why an attribute a tag passes on is no attribute:
// E0106 for one near a param's name or no HTML attribute, "" when it is
// one.
func nearOrNot(el *jsxElem, a *jsxAttr, names []string, typ string) (string, string) {
	if a.pass || a.name == "bind:value" || a.name == "class" || a.name == "className" || a.name == "ref" {
		return "", ""
	}
	if near := nearMiss(a.name, names); near != "" {
		return "E0106", unknownAttr(el.tag, a.name, "fields", names)
	}
	if !isEvent(a.name) && !htmldata.IsAttr(a.name) {
		return "E0106", unknownAttr(el.tag, a.name, "fields", names) + "; an HTML attribute of " + typ + "'s element is passed on to it by its tag, and " + a.name + " is none: attr:" + a.name + "={…} passes it on as written"
	}
	return "", ""
}

// shortName is a component's type name: the part of its name after the
// package's.
func shortName(name string) string {
	_, short, _ := strings.Cut(name, ".")
	return short
}

// passOne decides one attribute a tag passes on to the component d: the
// entry the engine writes, or false after reporting why it can't be.
func (w *irWriter) passOne(c *irCall, d *hostir.Component, a *jsxAttr, entry hostir.FwdAttr, names []string) (hostir.FwdAttr, bool) {
	fi := w.fwds[d.Name]
	typ := shortName(d.Name)
	if fi == nil {
		fi = &fwdInfo{fallInfo: fallInfo{typ: typ, forward: "-"}}
	}
	el := c.el
	name := passName(a)
	fail := func(code, msg string) (hostir.FwdAttr, bool) {
		w.errs.add(diag.Code(code), w.f.at(a.off), "%s", msg)
		return entry, false
	}
	if code, msg := nearOrNot(el, a, names, typ); code != "" {
		return fail(code, msg)
	}
	if why, help := fi.nowhere(); why != "" {
		e := w.errs.add("E0138", w.f.at(a.off), "<%s %s> passes %s on, and %s", el.tag, name, name, why)
		e.Help = help
		return entry, false
	}
	if a.name == "bind:value" && !formControl(fi.forward) {
		return fail("E0139", "<"+el.tag+" bind:value> binds the forward element, and "+typ+"'s is "+fi.element()+", not an input, select or textarea; mark the control with forward, or declare a prop for the value")
	}
	if own := strings.ToLower(name); slices.Contains(fi.own, own) || a.name == "bind:value" && (slices.Contains(fi.own, "bind:value") || slices.Contains(fi.own, "value")) {
		what := name
		if a.name == "bind:value" {
			what = "its value"
		}
		return fail("E0139", "<"+el.tag+" "+name+"> passes "+name+" on to "+typ+"'s "+fi.element()+", which sets "+what+" itself; declare a prop for it in "+typ+", or drop it here")
	}
	return entry, true
}

// takeFwd moves a call's attributes that name no param of the component d
// to the attributes it passes on, in written order, checking each as a Go
// build does.
func (w *irWriter) takeFwd(c *irCall, d *hostir.Component, params map[string]string, names []string) {
	var fwd []hostir.FwdAttr
	fi := w.fwds[d.Name]
	for _, cd := range c.cands {
		var entry hostir.FwdAttr
		if cd.entry != nil {
			entry = *cd.entry
		}
		a := cd.a
		if cd.plain {
			key := ""
			for k, v := range c.attrs {
				if v == a {
					key = k
				}
			}
			if key == "" {
				continue
			}
			if _, ok := params[key]; ok {
				continue
			}
			op := c.node.Args[key]
			delete(c.attrs, key)
			delete(c.node.Args, key)
			entry = hostir.FwdAttr{Name: htmlName(a.name), X: &op, Omit: a.omit}
		} else if _, ok := params[a.name]; ok && a.kind == 'p' {
			w.unfit(a.off, "E0318", "%s on <%s> can't be compiled for a host build: a component's argument is a state path or a literal, not text with holes", a.name, c.tag).
				Help = "keep the text in the state and pass its path: " + a.name + "={label}"
			continue
		}
		if fi != nil && fi.attrs {
			fwd = append(fwd, entry)
			continue
		}
		if e, ok := w.passOne(c, d, a, entry, names); ok {
			fwd = append(fwd, e)
		}
	}
	if fi != nil && fi.attrs {
		c.node.Fwd = fwd
		c.node.Args[fi.name] = hostir.Literal(nil)
		return
	}
	if len(fwd) > 0 {
		c.node.Fwd = fwd
		if fi := w.fwds[d.Name]; fi != nil && fi.el != nil {
			c.node.FwdTag = fi.el.tag
		}
		w.need[d.Name] = true
	}
	if c.asChild != nil {
		w.checkAsChild(c, d)
	}
}

// checkAsChild checks the tag's asChild against the component: it needs a
// forward element to give.
func (w *irWriter) checkAsChild(c *irCall, d *hostir.Component) {
	fi := w.fwds[d.Name]
	tag := "<" + c.tag + " asChild>"
	if fi == nil {
		w.errs.add("E0138", w.f.at(c.asChild.off), "%s gives %s's forward element to the child, and %s takes no Fallthrough: it declares Attrs, or its struct isn't declared in its template", tag, c.tag, c.tag)
		return
	}
	if why, help := fi.nowhere(); why != "" {
		w.errs.add("E0138", w.f.at(c.asChild.off), "%s gives the forward element to the child, and %s; %s", tag, why, help)
		return
	}
	if c.node.AsChild != nil {
		w.need[d.Name] = true
	}
}

// classTag reports whether the component declares a Class prop tagged
// vuka:"class".
func (w *irWriter) classTag() bool {
	p, ok := w.typed["Class"]
	return ok && p.Class
}

// classProp writes a class attribute that uses the Class prop tagged
// vuka:"class", class={"inline-flex " + Class}, as ui.MergeClasses of the
// rest and Class: the caller's utilities replace the component's of the
// same group.
func (w *irWriter) classProp(b *irBuilder, el *jsxElem) bool {
	if !w.comp || !w.classTag() {
		return false
	}
	var a *jsxAttr
	for _, x := range el.attrs {
		if !x.pass && isClassAttr(x) {
			if a != nil {
				return false
			}
			a = x
		}
	}
	if a == nil || a.kind != 'e' || a.classList {
		return false
	}
	text := w.text(a.expr)
	x, err := parser.ParseExpr(text)
	if err != nil {
		return false
	}
	var terms []ast.Expr
	var flat func(n ast.Expr)
	flat = func(n ast.Expr) {
		if be, ok := ast.Unparen(n).(*ast.BinaryExpr); ok && be.Op == token.ADD {
			flat(be.X)
			flat(be.Y)
			return
		}
		terms = append(terms, n)
	}
	flat(x)
	isClass := func(n ast.Expr) bool {
		id, ok := ast.Unparen(n).(*ast.Ident)
		return ok && id.Name == "Class"
	}
	if !slices.ContainsFunc(terms, isClass) {
		return false
	}
	w.classUsed = true
	var parts []hostir.Operand
	last := terms[len(terms)-1]
	if len(terms) > 1 && isClass(last) {
		rest := span{a.expr.start, a.expr.start + int(last.Pos()) - 1}
		rest.end = a.expr.start + strings.LastIndex(text[:int(last.Pos())-1], "+")
		op, ok := w.exprOperand(rest, "a class")
		if !ok {
			return true
		}
		parts = append(parts, op, hostir.PathOf("Class"))
	} else {
		for _, t := range terms {
			op, ok := w.exprOperand(span{a.expr.start + int(t.Pos()) - 1, a.expr.start + int(t.End()) - 1}, "a class")
			if !ok {
				return true
			}
			parts = append(parts, op)
		}
	}
	b.static(` class="`)
	b.dyn(&hostir.Cat{Parts: parts, Merge: hostir.MergeTailwind, At: w.locate(a.off)})
	b.static(`"`)
	return true
}

// attrsParam is the name of the component's param that takes the attributes
// its tag passes on: Attrs, declared of that type.
func (w *irWriter) attrsParam() (string, bool) {
	for _, name := range []string{"Attrs", "Fallthrough"} {
		if p, ok := w.typed[name]; ok && p.Type == "attrs" {
			return name, true
		}
	}
	return "", false
}

// spreadAttrs writes {Attrs...} on an element of a component that declares
// Attrs.
func (w *irWriter) spreadAttrs(b *irBuilder, el *jsxElem, a *jsxAttr) bool {
	name, ok := w.attrsParam()
	if !w.comp || !ok {
		return false
	}
	mode := ""
	switch strings.TrimSpace(w.text(a.expr)) {
	case name:
	case name + ".Attrs()":
		mode = "attrs"
	case name + ".All()":
		mode = "all"
	default:
		return false
	}
	b.dyn(&hostir.Spread{P: hostir.Path{name}, Tag: el.tag, Mode: mode})
	return true
}
