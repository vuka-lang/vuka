package transpile

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// The ui kit in a host build: a <ui.Button …> tag compiles to a kit node,
// which the engine renders with the kit's own Go component. The kit's
// schema (HostKit) says what each component takes, so a tag is checked
// here as a Go page's is against the kit's structs: a tag naming no kit
// component, or a prop or slot its component doesn't have, is E0393 (with
// the nearest name); a value its prop's kind doesn't take — a string for a
// bool, a variant that is no constant of its type — or a required prop
// left out is E0382; a prop a host page can't set so — a Go value, an
// event prop given no event, a slot's prop written as an attribute,
// content for a component that takes none — is E0383.
//
// A build's own template component of the same name wins: a host project
// that vendors its own <ui.Button> (components/ui/button.vuka.html) calls
// that, as a Go project's own ui package is the one its import names.

// HostKit is the ui kit's schema a host build compiles <ui.…> tags
// against: the vuka command sets it from the ui module it links
// (hostir.DecodeKitSchema of its kitschema.json). Nil: no kit, and a
// <ui.…> tag names a template component as any other tag does.
var HostKit *hostir.KitSchema

// kitTag reports whether a component tag names the kit: a ui.X the build
// declares no template component of, with a kit to compile it against.
func (w *irWriter) kitTag(el *jsxElem) bool {
	return HostKit != nil && strings.HasPrefix(el.tag, "ui.") && !w.declared[el.tag]
}

// kit writes a kit component's tag: a kit node, checked against the
// component's props.
func (w *irWriter) kit(b *irBuilder, el *jsxElem) {
	c := HostKit.Component(el.tag)
	if c == nil {
		w.unknownKit(el)
		return
	}
	node := &hostir.Kit{Component: c.Name, Props: map[string]hostir.KitValue{}}
	ok := w.kitAttrs(el, c.Name, c.Props, c.Fallthrough, node.Props, &node.Attrs)
	var content []jsxNode
	slots := map[string][]*jsxElem{}
	var order []string
	for _, k := range el.kids {
		if sl, isSlot := k.(*jsxElem); isSlot && sl.isSlot() {
			name := strings.TrimPrefix(sl.tag, "slot:")
			if slots[name] == nil {
				order = append(order, name)
			}
			slots[name] = append(slots[name], sl)
			continue
		}
		content = append(content, k)
	}
	w.guard++
	defer func() { w.guard-- }()
	for _, name := range order {
		if !w.kitSlot(c.Name, c.Props, name, slots[name], node.Props) {
			ok = false
		}
	}
	if hasContent(content) {
		if !c.Children {
			w.errs.add("E0383", w.f.at(el.start), "<%s> has content, and %s takes none", el.tag, c.Name).
				Help = "close the tag: <" + el.tag + "/>"
			ok = false
		} else {
			cb := &irBuilder{}
			w.nodes(cb, content, false)
			t := cb.tree()
			node.Children = &t
		}
	}
	if !w.kitRequired(el.start, el.tag, c.Props, node.Props) {
		ok = false
	}
	if ok {
		b.dyn(node)
	}
}

// unknownKit reports a <ui.X> naming no kit component: E0393, with the
// nearest one, or why one of the kit's doesn't render on a host page.
func (w *irWriter) unknownKit(el *jsxElem) {
	if why, ok := HostKit.Unavailable[el.tag]; ok {
		e := w.errs.add("E0393", w.f.at(el.start), "<%s> doesn't render on a host page: %s", el.tag, why)
		e.Len = len(el.tag) + 1
		return
	}
	names := make([]string, 0, len(HostKit.Components))
	for _, c := range HostKit.Components {
		names = append(names, c.Name)
	}
	sort.Strings(names)
	e := w.errs.add("E0393", w.f.at(el.start), "<%s> is no component of the ui kit", el.tag)
	e.Len = len(el.tag) + 1
	if s := closestName(el.tag, names); s != "" {
		e.Suggest = s
	} else {
		e.Help = "the kit's components are " + strings.Join(names, ", ")
	}
}

// kitProp is the prop of props an attribute or slot named name sets: its
// name, or its field's (Variant, ID) by the rule a Go tag's attributes
// follow (bindName).
func kitProp(props []*hostir.KitProp, name string) *hostir.KitProp {
	for _, p := range props {
		if p.Name == name {
			return p
		}
	}
	fields := make([]string, len(props))
	for i, p := range props {
		fields[i] = p.Field
	}
	if i := bindName(fields, name); i >= 0 {
		return props[i]
	}
	return nil
}

func propNames(props []*hostir.KitProp, keep func(*hostir.KitProp) bool) []string {
	var out []string
	for _, p := range props {
		if keep == nil || keep(p) {
			out = append(out, p.Name)
		}
	}
	return out
}

// kitAttrs writes a kit tag's (or a repeated slot's element's) attributes
// as props into vals; the attributes a component forwards into attrs.
func (w *irWriter) kitAttrs(el *jsxElem, comp string, props []*hostir.KitProp, forwardsAttrs bool, vals map[string]hostir.KitValue, attrs *[]hostir.KitAttr) bool {
	ok := true
	for _, a := range el.attrs {
		if w.keys[a] {
			continue
		}
		switch {
		case a.name == "key" && kitProp(props, "key") == nil:
			w.unsupported(a.off, "a key outside a loop's item", "key goes on the tag a for's body renders for each item: for _, it := range items { <"+el.tag+" key={it.id}/> }")
			ok = false
			continue
		case a.name == "let":
			continue // a slot's, read by the parser
		case a.kind == 'r':
			w.unsupported(a.off, "an attribute set, {…...}, on a kit component's tag", "set each prop by its name")
			ok = false
			continue
		case a.pass || a.omit || a.emods != nil || a.model || a.ref || a.of || a.idStr || a.scope != nil || a.classList:
			w.unsupported(a.off, "the attribute "+w.writtenName(a)+" on a kit component's tag", "set a prop by its bare name: variant=\"primary\"")
			ok = false
			continue
		}
		p := kitProp(props, a.name)
		if p == nil {
			if forwardsAttrs && (forwards(a.name) || formForwards(comp, a.name)) {
				op, good := w.kitOperand(a, nil)
				if !good {
					ok = false
					continue
				}
				if attrs != nil {
					*attrs = append(*attrs, hostir.KitAttr{Name: a.name, Value: op})
				}
				continue
			}
			e := w.errs.add("E0393", w.f.at(a.off), "<%s> has no prop %s", el.tag, a.name)
			e.Len = len(a.name)
			names := propNames(props, func(p *hostir.KitProp) bool { return p.Kind != hostir.KitGo })
			if s := closestName(a.name, names); s != "" {
				e.Suggest = s
			} else {
				e.Help = comp + "'s props are " + strings.Join(names, ", ")
				if forwardsAttrs {
					e.Help += "; it forwards data-*, aria-* and the global HTML attributes (id, title, style, role, …)"
				}
			}
			ok = false
			continue
		}
		if _, dup := vals[p.Name]; dup {
			w.errs.add("E0382", w.f.at(a.off), "<%s> sets %s twice", el.tag, p.Name)
			ok = false
			continue
		}
		v, good := w.kitAttr(el, comp, p, a)
		if !good {
			ok = false
			continue
		}
		vals[p.Name] = v
	}
	return ok
}

// forwards reports whether a component forwarding attributes takes the
// attribute name: data-*, aria-*, or a global HTML attribute.
func forwards(name string) bool {
	if strings.HasPrefix(name, "data-") || strings.HasPrefix(name, "aria-") {
		return true
	}
	switch name {
	case "id", "title", "style", "role", "tabindex", "hidden", "lang", "dir", "translate", "draggable", "inert", "popover", "slot", "accesskey", "autofocus", "contenteditable", "spellcheck":
		return true
	}
	return false
}

// kitAttr is an attribute's value as its prop p takes it.
func (w *irWriter) kitAttr(el *jsxElem, comp string, p *hostir.KitProp, a *jsxAttr) (hostir.KitValue, bool) {
	switch p.Kind {
	case hostir.KitGo:
		w.errs.add("E0383", w.f.at(a.off), "%s on <%s> takes a Go value (%s), which a host page has none of", a.name, el.tag, p.Type).
			Help = "a host page sets a prop from its state or a literal; set this one in a Go page"
		return hostir.KitValue{}, false
	case hostir.KitSlot, hostir.KitSlots:
		if p.Kind == hostir.KitSlots && p.Content == "" {
			break
		}
		slot := p.Name
		if p.Kind == hostir.KitSlots {
			slot = p.Slot
		}
		w.errs.add("E0383", w.f.at(a.off), "%s on <%s> is markup, filled by <slot:%s>…</slot:%s> inside the tag", a.name, el.tag, slot, slot).
			Help = "<" + el.tag + "><slot:" + slot + " let={row}>…</slot:" + slot + "></" + el.tag + ">"
		return hostir.KitValue{}, false
	case hostir.KitEvent:
		return w.kitEvent(el, a)
	case hostir.KitChain:
		return w.kitChain(el, a)
	case hostir.KitNode:
		if v, ok, handled := w.kitIcon(el, a); handled {
			return v, ok
		}
	}
	op, ok := w.kitOperand(a, p)
	if !ok {
		return hostir.KitValue{}, false
	}
	if op.P == nil {
		if why := kitLitFits(p, op.Lit); why != "" {
			e := w.errs.add("E0382", w.f.at(a.off), "%s on <%s> is %s", a.name, el.tag, why)
			var s string
			if p.Kind == hostir.KitEnum && json.Unmarshal(op.Lit, &s) == nil {
				if near := enumNear(p, s); near != "" {
					e.Suggest = strconv.Quote(near)
				}
				e.Help = p.Type + " takes one of its constants' values: " + quoteList(p.Values)
			}
			return hostir.KitValue{}, false
		}
	}
	return hostir.KitValue{Op: &op}, true
}

// kitIcon is a node prop set to ui.Icon("name") or ui.Icon("name",
// "class"), the built-in icon: an icon value the engine renders with
// ui.Icon. handled is false for any other value.
func (w *irWriter) kitIcon(el *jsxElem, a *jsxAttr) (v hostir.KitValue, ok, handled bool) {
	if a.kind != 'e' {
		return v, false, false
	}
	x, err := parser.ParseExpr(w.text(a.expr))
	if err != nil {
		return v, false, false
	}
	c, isCall := ast.Unparen(x).(*ast.CallExpr)
	if !isCall || c.Ellipsis.IsValid() {
		return v, false, false
	}
	sel, isSel := c.Fun.(*ast.SelectorExpr)
	if !isSel || sel.Sel.Name != "Icon" {
		return v, false, false
	}
	if pkg, isID := sel.X.(*ast.Ident); !isID || pkg.Name != "ui" {
		return v, false, false
	}
	var lits []string
	for _, arg := range c.Args {
		l, isLit := arg.(*ast.BasicLit)
		if !isLit || l.Kind != token.STRING {
			break
		}
		s, _ := strconv.Unquote(l.Value)
		lits = append(lits, s)
	}
	if len(lits) != len(c.Args) || len(lits) == 0 || len(lits) > 2 || lits[0] == "" {
		w.errs.add("E0383", w.f.at(a.off), "%s on <%s> is a ui.Icon a host page can't render: it names a built-in icon by string literals, ui.Icon(\"plus\") or ui.Icon(\"plus\", \"size-4\")", a.name, el.tag).
			Help = "name the icon in the markup: " + a.name + "={ui.Icon(\"plus\")}"
		return v, false, true
	}
	v = hostir.KitValue{Icon: lits[0]}
	if len(lits) == 2 {
		v.IconClass = lits[1]
	}
	return v, true, true
}

// kitOperand is an attribute's value as a value-or-literal: a quoted
// string, a bare attribute's true, or {path} or {literal}; for an enum, a
// {ui.Primary} the constant's value.
func (w *irWriter) kitOperand(a *jsxAttr, p *hostir.KitProp) (hostir.Operand, bool) {
	switch a.kind {
	case 'b':
		return hostir.Literal(true), true
	case 's':
		return hostir.Literal(a.val), true
	case 'e':
		if a.viaPath != "" {
			if x, err := parser.ParseExpr(a.viaPath); err == nil {
				if op, why := irOperand(x); why == "" {
					return joinFormPath(op, p), true
				}
			}
		}
		if p != nil && p.Kind == hostir.KitEnum {
			if x, err := parser.ParseExpr(w.text(a.expr)); err == nil {
				if sel, ok := ast.Unparen(x).(*ast.SelectorExpr); ok {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "ui" {
						for i, c := range p.Consts {
							if c == sel.Sel.Name {
								return hostir.Literal(p.Values[i]), true
							}
						}
						w.errs.add("E0382", w.f.at(a.expr.start), "{%s} on %s is no constant of %s", w.text(a.expr), a.name, p.Type).
							Help = p.Type + "'s constants are ui." + strings.Join(p.Consts, ", ui.")
						return hostir.Operand{}, false
					}
				}
			}
		}
		op, ok := w.operand(a.expr, "a kit component's prop")
		return joinFormPath(op, p), ok
	}
	w.unfit(a.off, "E0318", "%s can't be compiled for a host build: a kit component's prop is a state path or a literal, not text with holes", a.name).
		Help = "keep the text in the state and pass its path: " + a.name + "={label}"
	return hostir.Operand{}, false
}

// kitEvent is an event prop's value: an event of the page's, Close or
// Remove(row.id) — the arguments bound, as a Go page's on={Remove(o.ID)}.
func (w *irWriter) kitEvent(el *jsxElem, a *jsxAttr) (hostir.KitValue, bool) {
	bad := func(what string) (hostir.KitValue, bool) {
		e := w.errs.add("E0383", w.f.at(a.off), "%s on <%s> is an event of the page's, and this is %s", a.name, el.tag, what)
		e.Help = a.name + "={close}, or with arguments " + a.name + "={remove(row.id)}"
		return hostir.KitValue{}, false
	}
	switch {
	case a.kind != 'e':
		return bad("no event")
	case a.stmts:
		return bad("statements")
	}
	if w.layout {
		w.unsupported(a.off, "an event in a layout, "+a.name+"={…},", "a host layout is stateless in template IR v0: set the event in the page")
		return hostir.KitValue{}, false
	}
	x, err := parser.ParseExpr(w.text(a.expr))
	if err != nil {
		return bad("no expression")
	}
	switch x := ast.Unparen(x).(type) {
	case *ast.Ident:
		return hostir.KitValue{Event: x.Name}, true
	case *ast.CallExpr:
		fn, ok := x.Fun.(*ast.Ident)
		if !ok || x.Ellipsis.IsValid() {
			return bad("a call of " + w.exprText(a.expr, x.Fun))
		}
		args := []hostir.Operand{}
		for i, arg := range x.Args {
			if id, ok := arg.(*ast.Ident); ok && i == 0 && id.Name == "ctx" {
				continue
			}
			sp := span{a.expr.start + int(arg.Pos()) - 1, a.expr.start + int(arg.End()) - 1}
			op, ok := w.operand(sp, "an event's argument")
			if !ok {
				return hostir.KitValue{}, false
			}
			args = append(args, op)
		}
		return hostir.KitValue{Event: fn.Name, Args: args}, true
	}
	return bad("no event call")
}

// kitChain is a chain prop's value: a ui.JS chain, compiled as an on…
// attribute's is, to its command list.
func (w *irWriter) kitChain(el *jsxElem, a *jsxAttr) (hostir.KitValue, bool) {
	bad := func(what string) (hostir.KitValue, bool) {
		e := w.errs.add("E0383", w.f.at(a.off), "%s on <%s> is a chain of ui.JS commands, and this is %s", a.name, el.tag, what)
		e.Help = a.name + "={ui.JS.Hide(ui.Sel(\"#dialog\"))}"
		return hostir.KitValue{}, false
	}
	if a.kind != 'e' || a.stmts {
		return bad("no chain")
	}
	if w.layout {
		w.unsupported(a.off, "a chain in a layout, "+a.name+"={…},", "a host layout is stateless in template IR v0: set the chain in the page")
		return hostir.KitValue{}, false
	}
	x, err := parser.ParseExpr(w.text(a.expr))
	if err != nil {
		return bad("no expression")
	}
	x = ast.Unparen(x)
	if c, ok := x.(*ast.CallExpr); !ok {
		if !isUI(x, "JS") {
			return bad("no ui.JS chain")
		}
	} else if _, ident := c.Fun.(*ast.Ident); ident {
		return bad("a call of " + w.exprText(a.expr, c.Fun))
	}
	js := w.jsChain(a, "", x)
	if js == nil {
		return hostir.KitValue{}, false
	}
	return hostir.KitValue{Ops: js.Ops}, true
}

// kitSlot writes the <slot:name> elements a kit tag holds into vals: a
// Node's content, a func slot's content and let, or a repeated slot's
// elements.
func (w *irWriter) kitSlot(comp string, props []*hostir.KitProp, name string, els []*jsxElem, vals map[string]hostir.KitValue) bool {
	sl := els[0]
	p := kitProp(props, name)
	if p != nil && p.Kind != hostir.KitNode && p.Kind != hostir.KitSlot {
		p = nil
	}
	if p == nil {
		for _, q := range props {
			if q.Kind == hostir.KitSlots && q.Slot == name {
				p = q
			}
		}
	}
	if p == nil {
		var slots []string
		for _, q := range props {
			switch q.Kind {
			case hostir.KitNode, hostir.KitSlot:
				slots = append(slots, q.Name)
			case hostir.KitSlots:
				slots = append(slots, q.Slot)
			}
		}
		e := w.errs.add("E0393", w.f.at(sl.start), "%s has no slot %s", comp, name)
		if s := closestName(name, slots); s != "" {
			e.Suggest = "<slot:" + s + ">"
		} else if len(slots) == 0 {
			e.Help = comp + " has no slots"
		} else {
			e.Help = comp + "'s slots are " + strings.Join(slots, ", ")
		}
		return false
	}
	if _, dup := vals[p.Name]; dup {
		w.errs.add("E0382", w.f.at(sl.start), "%s's %s is set twice: by an attribute and by <slot:%s>", comp, p.Name, name)
		return false
	}
	if p.Kind != hostir.KitSlots && len(els) > 1 {
		w.errs.add("E0382", w.f.at(els[1].start), "a second <slot:%s>: %s's %s takes one", name, comp, p.Name)
		return false
	}
	switch p.Kind {
	case hostir.KitNode:
		if len(sl.lets) > 0 {
			w.errs.add("E0383", w.f.at(sl.lets[0].at.start), "<slot:%s> takes no let: %s's %s is markup given no value", name, comp, p.Name)
			return false
		}
		if !w.slotNoAttrs(sl) {
			return false
		}
		t := w.kitTree(sl.kids, "")
		vals[p.Name] = hostir.KitValue{Tree: &t}
		return true
	case hostir.KitSlot:
		let, ok := w.slotLet(sl, comp, p.Name)
		if !ok || !w.slotNoAttrs(sl) {
			return false
		}
		t := w.kitTree(sl.kids, let)
		vals[p.Name] = hostir.KitValue{Tree: &t, Let: let}
		return true
	}
	items := make([]hostir.KitItem, 0, len(els))
	ok := true
	for _, el := range els {
		it := hostir.KitItem{Props: map[string]hostir.KitValue{}}
		if !w.kitAttrs(el, comp+"'s "+name, p.Props, false, it.Props, nil) {
			ok = false
			continue
		}
		var content []jsxNode
		for _, k := range el.kids {
			if in, isSlot := k.(*jsxElem); isSlot && in.isSlot() {
				if !w.kitSlot(comp+"'s "+name, p.Props, strings.TrimPrefix(in.tag, "slot:"), []*jsxElem{in}, it.Props) {
					ok = false
				}
				continue
			}
			content = append(content, k)
		}
		let, good := "", true
		if hasContent(content) {
			if p.Content == "" {
				w.errs.add("E0383", w.f.at(el.start), "<slot:%s> has content, and a %s takes none: set its props as attributes", name, name)
				ok = false
				continue
			}
			cp := kitProp(p.Props, p.Content)
			if cp != nil && cp.Kind == hostir.KitSlot {
				let, good = w.slotLet(el, comp, name)
			} else if len(el.lets) > 0 {
				w.errs.add("E0383", w.f.at(el.lets[0].at.start), "<slot:%s> takes no let: its content is markup given no value", name)
				good = false
			}
			if !good {
				ok = false
				continue
			}
			if _, dup := it.Props[p.Content]; dup {
				w.errs.add("E0382", w.f.at(el.start), "<slot:%s> sets %s twice: by an attribute or slot and by its content", name, p.Content)
				ok = false
				continue
			}
			t := w.kitTree(content, let)
			it.Tree, it.Let = &t, let
		}
		if !w.kitRequired(el.start, "slot:"+name, p.Props, it.Props) {
			ok = false
			continue
		}
		if len(it.Props) == 0 {
			it.Props = nil
		}
		items = append(items, it)
	}
	if ok {
		vals[p.Name] = hostir.KitValue{Items: items}
	}
	return ok
}

// slotLet is the one name a func slot's let gives its value; "" without
// a let.
func (w *irWriter) slotLet(sl *jsxElem, comp, prop string) (string, bool) {
	switch len(sl.lets) {
	case 0:
		return "", true
	case 1:
		if !w.bindable(sl.lets[0].at.start, sl.lets[0].name) {
			return "", false
		}
		return sl.lets[0].name, true
	}
	w.errs.add("E0383", w.f.at(sl.lets[1].at.start), "<%s> names %d values, and %s's %s gives one", sl.tag, len(sl.lets), comp, prop).
		Help = "let={" + sl.lets[0].name + "}"
	return "", false
}

// slotNoAttrs reports a slot's attributes, which a Node's or a func's slot
// takes none of.
func (w *irWriter) slotNoAttrs(sl *jsxElem) bool {
	for _, a := range sl.attrs {
		if a.name == "let" {
			continue
		}
		w.errs.add("E0383", w.f.at(a.off), "<%s> takes no attributes; let={…} names the value a slot's content is given", sl.tag)
		return false
	}
	return true
}

// kitTree is markup inside a kit tag as a tree, let (when set) naming the
// value it is given as a loop names its item.
func (w *irWriter) kitTree(kids []jsxNode, let string) hostir.Tree {
	if let != "" {
		w.loops = append(w.loops, let)
		defer func() { w.loops = w.loops[:len(w.loops)-1] }()
	}
	cb := &irBuilder{}
	w.nodes(cb, kids, false)
	return cb.tree()
}

// kitRequired reports the required props a tag leaves out: E0382.
func (w *irWriter) kitRequired(off int, tag string, props []*hostir.KitProp, vals map[string]hostir.KitValue) bool {
	var missing []string
	for _, p := range props {
		if _, ok := vals[p.Name]; p.Required && !ok {
			missing = append(missing, p.Name)
		}
	}
	if len(missing) == 0 {
		return true
	}
	w.errs.add("E0382", w.f.at(off), "<%s> leaves out %s, which it requires", tag, strings.Join(missing, ", "))
	return false
}

// kitLitFits is why a literal isn't a value of p's kind ("a string, and
// iconOnly is a bool"); "" when it is.
func kitLitFits(p *hostir.KitProp, lit json.RawMessage) string {
	var v any
	if json.Unmarshal(lit, &v) != nil || v == nil {
		return ""
	}
	have := "a number"
	switch v.(type) {
	case string:
		have = "a string"
	case bool:
		have = "a bool"
	case []any:
		have = "a list"
	case map[string]any:
		have = "an object"
	}
	want := ""
	switch p.Kind {
	case hostir.KitString:
		if have != "a string" {
			want = "a string"
		}
	case hostir.KitEnum:
		s, ok := v.(string)
		switch {
		case !ok:
			want = "a " + p.Type + ", one of " + quoteList(p.Values)
		case !contains(p.Values, s):
			return strconv.Quote(s) + ", and " + p.Name + " is a " + p.Type + ", which has no constant of that value"
		}
	case hostir.KitBool:
		if have != "a bool" {
			want = "a bool: write it bare, " + p.Name + ", or " + p.Name + "={false}"
		}
	case hostir.KitInt:
		f, ok := v.(float64)
		if !ok || f != float64(int64(f)) {
			want = "a whole number: " + p.Name + "={3}"
		}
	case hostir.KitFloat:
		if have != "a number" {
			want = "a number"
		}
	case hostir.KitNode:
		if have == "a bool" || have == "a list" || have == "an object" {
			want = "text or markup"
		}
	case hostir.KitList, hostir.KitSlots:
		if have != "a list" {
			want = "a list"
		}
	case hostir.KitObject:
		if have != "an object" {
			want = "an object"
		}
	}
	if want == "" {
		return ""
	}
	return have + ", and " + p.Name + " is " + want
}

// enumNear is the value of p's constants a literal s may have meant: the
// value of the constant s names ("Primary" → "primary"), or the nearest
// value.
func enumNear(p *hostir.KitProp, s string) string {
	for i, c := range p.Consts {
		if strings.EqualFold(c, s) {
			return p.Values[i]
		}
	}
	var vals []string
	for _, v := range p.Values {
		if v != "" {
			vals = append(vals, v)
		}
	}
	return closestName(s, vals)
}

func quoteList(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = strconv.Quote(s)
	}
	if len(q) > 8 {
		q = append(q[:8:8], "…")
	}
	return strings.Join(q, ", ")
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
