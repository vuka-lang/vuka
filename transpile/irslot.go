package transpile

import (
	"go/ast"
	"go/parser"
	"html"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Slots in a host build (docs/design/host-engine.md, "Slots"): markup a
// caller writes inside a component's tag, which the component renders where
// its markup holds the slot.
//
//	Actions vuka.Node             {Actions}, <slot:actions>fallback</slot:actions>, ui.Has(Actions)
//	Row func(T, int) vuka.Node    {Row(item, i)}; the caller names the values: <slot:row let={t, i}>
//	Columns []Column              one <slot:column header="Name" let={r}> per element
//
// A caller's <slot:x> compiles to a slot expression, the argument of the
// field it fills; the component's own reads of it are cslot nodes.

// HostSlot is how a component's field takes a slot: its kind, as full
// vuka's slot kinds.
type HostSlot struct {
	Kind byte // slotNode, slotFunc or slotMany
	// Args is the number of values a func slot passes; -1 when unknown.
	Args int
	// Elem is a repeated slot's element: its fields, and Content, the
	// field the tag's content fills.
	Elem    []HostParam
	Content string
}

func init() { onElement(slotElementHook) }

// slotUse is a <slot:x> a call's tag holds, compiled where it is written.
type slotUse struct {
	el     *jsxElem
	name   string
	lets   []string
	tree   hostir.Tree
	filled bool
	attrs  map[string]hostir.Operand
	attrEl map[string]*jsxAttr
	subs   []*slotUse
}

func slotElementHook(w *irWriter, b *irBuilder, el *jsxElem) bool {
	if !el.fallback {
		return false
	}
	w.slotFallback(b, el)
	return true
}

// slotParam is the slot field of the component being compiled that name
// names, as a tag writes it.
func (w *irWriter) slotParam(name string) (HostParam, bool) {
	var names []string
	for n, p := range w.typed {
		if p.Slot != nil && p.Slot.Kind != slotMany {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if i := bindName(names, name); i >= 0 {
		return w.typed[names[i]], true
	}
	return HostParam{}, false
}

// slotFallback writes the component's own <slot:x>fallback</slot:x>: the
// slot, or its content when the caller left it out.
func (w *irWriter) slotFallback(b *irBuilder, el *jsxElem) {
	name := strings.TrimPrefix(el.tag, "slot:")
	if !w.comp && !w.liveTpl {
		e := w.errs.add("E0106", w.f.at(el.start), "<%s> marks where %s goes, and a page declares no slots: move the slot directly inside the component tag it fills", el.tag, name)
		e.Len = len(el.tag) + 1
		return
	}
	var fb *hostir.Tree
	if hasContent(el.kids) {
		cb := &irBuilder{}
		w.guard++
		w.nodes(cb, el.kids, false)
		w.guard--
		t := cb.tree()
		fb = &t
	}
	if strings.EqualFold(name, "children") && (w.comp || w.liveTpl) {
		w.children = true
		kids := &irBuilder{}
		kids.dyn(&hostir.Children{})
		if fb == nil {
			b.dyn(&hostir.Children{})
			return
		}
		w.params[hostir.ChildrenParam] = hostir.KindAny
		b.dyn(&hostir.If{C: hostir.Cond{P: hostir.Path{hostir.ChildrenParam}}, Then: kids.tree(), Else: fb})
		return
	}
	field := name
	switch {
	case w.typed != nil:
		p, ok := w.slotParam(name)
		if !ok {
			e := w.errs.add("E0106", w.f.at(el.start), "%s", w.noSlotMsg(name))
			e.Len = len(el.tag) + 1
			return
		}
		field = p.Name
	case w.comp:
		w.params[field] = hostir.KindSlot
	}
	if !w.readSlot(el.start, hostir.Path{field}) {
		return
	}
	b.dyn(&hostir.CSlot{P: hostir.Path{field}, Fallback: fb})
}

func (w *irWriter) noSlotMsg(name string) string {
	var slots []string
	for n, p := range w.typed {
		switch {
		case p.Slot == nil, strings.EqualFold(n, "children"):
		case p.Slot.Kind == slotMany:
			slots = append(slots, lowerFirst(strings.TrimSuffix(n, "s")))
		default:
			slots = append(slots, lowerFirst(n))
		}
	}
	sort.Strings(slots)
	if len(slots) == 0 {
		return "the component has no slot " + name + ": it has no slots; a slot is a vuka.Node field, or a func returning one"
	}
	return unknownSlot("the component", name, slots)
}

// slotHole writes a hole that is a slot's value: {Actions}, {Row(item, i)},
// {c.Header}, {c.Cell(r, i)}, or {Children}. false for another hole.
func (w *irWriter) slotHole(b *irBuilder, n *jsxHole) bool {
	if len(w.typed) == 0 {
		return false
	}
	x, err := parser.ParseExpr(w.text(n.expr))
	if err != nil {
		return false
	}
	x = ast.Unparen(x)
	call, _ := x.(*ast.CallExpr)
	target := x
	if call != nil {
		target = ast.Unparen(call.Fun)
	}
	p, sl := w.slotRef(target)
	if sl == nil {
		return false
	}
	if p[0] == "Children" && len(p) == 1 && call == nil && (w.comp || w.liveTpl) {
		w.children = true
		b.dyn(&hostir.Children{})
		return true
	}
	if !w.readSlot(n.expr.start, p) {
		return true
	}
	node := &hostir.CSlot{P: p}
	if call != nil {
		if call.Ellipsis.IsValid() || sl.Kind == slotNode || sl.Args >= 0 && len(call.Args) != sl.Args {
			e := w.errs.add("E0318", w.f.at(n.expr.start), "{%s} can't be compiled: %s passes %d values", strings.TrimSpace(w.text(n.expr)), strings.Join(p, "."), max(sl.Args, 0))
			e.Help = "call a scoped slot with the values it takes: {Row(item, i)}"
			return true
		}
		for _, a := range call.Args {
			e, ok := w.irExpr(n.expr, a, "a slot's value")
			if !ok {
				return true
			}
			node.Args = append(node.Args, exprOperand(e))
		}
	} else if sl.Kind == slotFunc && sl.Args != 0 {
		w.errs.add("E0318", w.f.at(n.expr.start), "{%s} is a func: call it with the values it takes, {%s(…)}", strings.TrimSpace(w.text(n.expr)), strings.TrimSpace(w.text(n.expr)))
		return true
	}
	b.dyn(node)
	return true
}

// exprOperand is e as an operand.
func exprOperand(e hostir.Expr) hostir.Operand {
	switch {
	case e.Op == "" && e.Call == nil && e.Link == nil && e.Slot == nil && e.Sig == nil && e.SigVal == nil && e.P == nil:
		return hostir.Operand{Lit: e.Lit}
	case e.Op == "" && e.Call == nil && e.Link == nil && e.Slot == nil && e.Sig == nil && e.SigVal == nil:
		return hostir.Operand{P: e.P}
	}
	return hostir.Expression(e)
}

// slotRef is the slot a name or a selector reads: a slot field of the
// component, or a slot field of the element a loop ranges a repeated slot
// with.
func (w *irWriter) slotRef(x ast.Expr) (hostir.Path, *HostSlot) {
	switch e := x.(type) {
	case *ast.Ident:
		if slices.Contains(w.loops, e.Name) {
			return nil, nil
		}
		if p, ok := w.typed[e.Name]; ok && p.Slot != nil && p.Slot.Kind != slotMany {
			return hostir.Path{e.Name}, p.Slot
		}
	case *ast.SelectorExpr:
		id, ok := e.X.(*ast.Ident)
		if !ok {
			return nil, nil
		}
		for i := len(w.loopSrc) - 1; i >= 0; i-- {
			src := w.loopSrc[i]
			if src.Value != id.Name {
				continue
			}
			if p, ok := w.typed[src.Range]; ok && p.Slot != nil && p.Slot.Kind == slotMany {
				for _, f := range p.Slot.Elem {
					if f.Name == e.Sel.Name && f.Slot != nil && f.Slot.Kind != slotMany {
						return hostir.Path{id.Name, f.Name}, f.Slot
					}
				}
			}
			return nil, nil
		}
	}
	return nil, nil
}

// isHasCall reports whether c is ui.Has(x): whether a slot was filled.
func isHasCall(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Has" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "ui"
}

// hasOperation writes ui.Has(Actions) as the operation has over the slot.
func (w *irWriter) hasOperation(base span, c *ast.CallExpr, whole string) (hostir.Expr, bool) {
	at := base.start + int(c.Pos()) - 1
	if len(c.Args) != 1 || c.Ellipsis.IsValid() {
		w.unfit(at, "E0318", "%s can't be compiled for a host build: ui.Has takes one slot, ui.Has(Actions)", whole)
		return hostir.Expr{}, false
	}
	p, sl := w.slotRef(ast.Unparen(c.Args[0]))
	if sl == nil {
		if q, why := irPath(ast.Unparen(c.Args[0])); why == "" && w.typed == nil && w.comp {
			p = q // a slot a template with no struct infers
		} else {
			w.unfit(at, "E0318", "%s can't be compiled for a host build: ui.Has takes a slot of the component, ui.Has(Actions)", whole)
			return hostir.Expr{}, false
		}
	}
	if !w.readSlot(at, p) {
		return hostir.Expr{}, false
	}
	return hostir.Operation("has", hostir.Expr{P: p}), true
}

// callSlots takes the <slot:x> out of a call's content, compiled where
// they are written.
func (w *irWriter) callSlots(c *irCall, kids []jsxNode) (content []jsxNode, ok bool) {
	ok = true
	for _, k := range kids {
		sl, isSlot := k.(*jsxElem)
		if !isSlot || !sl.isSlot() {
			content = append(content, k)
			continue
		}
		u := w.slotUse(sl)
		if u == nil {
			ok = false
			continue
		}
		c.slots = append(c.slots, u)
	}
	return content, ok
}

func (w *irWriter) slotUse(sl *jsxElem) *slotUse {
	u := &slotUse{el: sl, name: strings.TrimPrefix(sl.tag, "slot:"), attrs: map[string]hostir.Operand{}, attrEl: map[string]*jsxAttr{}}
	ok := true
	for _, a := range sl.attrs {
		if a.name == "let" {
			continue
		}
		var op hostir.Operand
		switch a.kind {
		case 'b':
			op = hostir.Literal(true)
		case 's':
			op = hostir.Literal(a.val)
		case 'e':
			var good bool
			if op, good = w.exprOperand(a.expr, "a slot's attribute"); !good {
				ok = false
				continue
			}
		default:
			w.unfit(a.off, "E0318", "%s on <%s> can't be compiled for a host build: a slot's attribute is a path or a literal", a.name, sl.tag)
			ok = false
			continue
		}
		u.attrs[a.name] = op
		u.attrEl[a.name] = a
	}
	for _, l := range sl.lets {
		if !w.bindable(l.at.start, l.name) {
			ok = false
		}
		u.lets = append(u.lets, l.name)
	}
	var content []jsxNode
	for _, k := range sl.kids {
		if in, isSlot := k.(*jsxElem); isSlot && in.isSlot() {
			if s := w.slotUse(in); s != nil {
				u.subs = append(u.subs, s)
			} else {
				ok = false
			}
			continue
		}
		content = append(content, k)
	}
	bound := len(w.loops)
	w.loops = append(w.loops, u.lets...)
	cb := &irBuilder{}
	w.guard++
	w.nodes(cb, content, false)
	w.guard--
	w.loops = w.loops[:bound]
	u.tree = cb.tree()
	u.filled = hasContent(content)
	if !ok {
		return nil
	}
	return u
}

// slotFields are the slot fields of a component's params, by name.
func slotFields(ps map[string]HostParam) []string {
	var out []string
	for n, p := range ps {
		if p.Slot != nil && (!strings.EqualFold(n, "children") || p.Slot.Kind == slotFunc) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// fillSlots turns the <slot:x> a call holds into the arguments of the
// fields they fill, and checks the required ones.
func (w *irWriter) fillSlots(c *irCall, typed map[string]HostParam, inferred []string) {
	fields := slotFields(typed)
	if typed == nil {
		fields = inferred
	}
	used := map[string]bool{}
	by := map[string][]*slotUse{}
	for _, u := range c.slots {
		field, p, ok := matchSlot(fields, typed, u.name)
		if !ok {
			var names []string
			for _, f := range fields {
				if p := typed[f]; p.Slot != nil && p.Slot.Kind == slotMany {
					names = append(names, lowerFirst(strings.TrimSuffix(f, "s")))
				} else {
					names = append(names, lowerFirst(f))
				}
			}
			e := w.errs.add("E0106", w.f.at(u.el.start), "%s", unknownSlotOf(c.tag, u.name, names))
			e.Len = len(u.el.tag) + 1
			continue
		}
		_ = p
		by[field] = append(by[field], u)
	}
	for _, f := range fields {
		us := by[f]
		if len(us) == 0 {
			continue
		}
		used[f] = true
		if c.attrs[f] != nil {
			w.errs.add("E0366", w.f.at(us[0].el.start), "%s's %s is set twice: by an attribute and by <%s>", c.tag, f, us[0].el.tag)
			continue
		}
		p := typed[f]
		sl := p.Slot
		if sl == nil {
			sl = &HostSlot{Kind: slotFunc, Args: -1}
		}
		if sl.Kind != slotMany && len(us) > 1 {
			w.errs.add("E0106", w.f.at(us[1].el.start), "<%s> sets %s twice", c.tag, f)
			continue
		}
		if x, ok := w.slotArgOf(c.tag, f, sl, us); ok {
			if x != nil {
				c.node.Args[f] = hostir.Expression(*x)
				c.slotSet[f] = true
			}
		}
	}
	for _, n := range sortedNames(typed) {
		p := typed[n]
		if !p.Required || used[n] || c.attrs[n] != nil {
			continue
		}
		if strings.EqualFold(n, "children") && c.content {
			continue
		}
		c.missing = append(c.missing, n)
	}
}

// matchSlot is the field of fields a <slot:name> fills: its name, or a
// repeated slot's plural.
func matchSlot(fields []string, typed map[string]HostParam, name string) (string, HostParam, bool) {
	if i := bindName(fields, name); i >= 0 {
		return fields[i], typed[fields[i]], true
	}
	for _, plural := range []string{name + "s", name + "es"} {
		if j := bindName(fields, plural); j >= 0 && typed[fields[j]].Slot != nil && typed[fields[j]].Slot.Kind == slotMany {
			return fields[j], typed[fields[j]], true
		}
	}
	return "", HostParam{}, false
}

func unknownSlotOf(tag, name string, slots []string) string {
	if len(slots) == 0 {
		return "<" + tag + "> has no slot " + name + ": it has no slots; a slot is a vuka.Node field, or a func returning one"
	}
	return unknownSlot(tag, name, slots)
}

func sortedNames(m map[string]HostParam) []string {
	out := make([]string, 0, len(m))
	for n := range m {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// slotArgOf is the argument the uses us fill a field of kind sl with;
// nil when the field stays unfilled (white space alone).
func (w *irWriter) slotArgOf(tag, field string, sl *HostSlot, us []*slotUse) (*hostir.Expr, bool) {
	switch sl.Kind {
	case slotMany:
		var elems []hostir.Expr
		ok := true
		for _, u := range us {
			e, good := w.slotElem(tag, field, sl, u)
			if !good {
				ok = false
				continue
			}
			elems = append(elems, e)
		}
		if !ok {
			return nil, false
		}
		x := hostir.Operation("list", elems...)
		return &x, true
	}
	u := us[0]
	if len(u.attrs) > 0 {
		for _, n := range sortedKeys(u.attrs) {
			w.errs.add("E0106", w.f.at(u.attrEl[n].off), "<%s> takes no attributes; let={…} names the values a scoped slot's content takes", u.el.tag)
			break
		}
		return nil, false
	}
	if len(u.subs) > 0 {
		w.errs.add("E0106", w.f.at(u.subs[0].el.start), "<%s> is a component's slot: write it directly inside the component's tag", u.subs[0].el.tag)
		return nil, false
	}
	switch {
	case sl.Kind == slotNode && len(u.lets) > 0:
		w.errs.add("E0106", w.f.at(u.el.lets[0].at.start), "%s fills vuka.Node, which takes no values: let goes on a slot of a func type, such as Row func(T) vuka.Node", u.el.slotLabel())
		return nil, false
	case sl.Kind == slotFunc && sl.Args >= 0 && len(u.lets) > sl.Args:
		w.errs.add("E0106", w.f.at(u.el.lets[0].at.start), "%s", letsMsg(u, sl.Args))
		return nil, false
	}
	if !u.filled {
		return nil, true
	}
	x := hostir.Expr{Slot: &hostir.SlotArg{Tree: u.tree, Let: u.lets}}
	return &x, true
}

func letsMsg(u *slotUse, n int) string {
	switch n {
	case 0:
		return u.el.slotLabel() + "'s function takes no values: drop the let"
	case 1:
		return u.el.slotLabel() + " passes one value: let={" + u.lets[0] + "}"
	}
	return u.el.slotLabel() + " passes " + strconv.Itoa(n) + " values; let names " + strconv.Itoa(len(u.lets))
}

func sortedKeys(m map[string]hostir.Operand) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// slotElem is one element of a repeated slot: an object of its attributes,
// its slots and its content.
func (w *irWriter) slotElem(tag, field string, sl *HostSlot, u *slotUse) (hostir.Expr, bool) {
	names := make([]string, len(sl.Elem))
	byName := map[string]HostParam{}
	for i, f := range sl.Elem {
		names[i], byName[f.Name] = f.Name, f
	}
	var pairs []hostir.Expr
	set := map[string]bool{}
	add := func(name string, v hostir.Expr) {
		set[name] = true
		pairs = append(pairs, hostir.Expr{Lit: hostir.Literal(name).Lit}, v)
	}
	ok := true
	for _, n := range sortedKeys(u.attrs) {
		a := u.attrEl[n]
		i := bindName(names, n)
		if i < 0 {
			w.errs.add("E0106", w.f.at(a.off), "%s", unknownAttr(u.el.tag, n, "fields", names))
			ok = false
			continue
		}
		if s := sl.Elem[i].Slot; s != nil {
			if s.Kind != slotNode || a.kind != 's' {
				w.errs.add("E0106", w.f.at(a.off), "<%s>'s %s is a slot: fill it with <slot:%s>, or set a Node to text", u.el.tag, names[i], lowerFirst(names[i]))
				ok = false
				continue
			}
			add(names[i], hostir.Expr{Slot: &hostir.SlotArg{Tree: textTree(a.val)}})
			continue
		}
		add(names[i], u.attrs[n].AsExpr())
	}
	for _, s := range u.subs {
		i := bindName(names, s.name)
		if i < 0 || sl.Elem[i].Slot == nil {
			var slots []string
			for _, f := range sl.Elem {
				if f.Slot != nil && f.Name != sl.Content {
					slots = append(slots, lowerFirst(f.Name))
				}
			}
			w.errs.add("E0106", w.f.at(s.el.start), "%s", unknownSlotOf(u.el.tag, s.name, slots))
			ok = false
			continue
		}
		x, good := w.slotArgOf(tag, names[i], sl.Elem[i].Slot, []*slotUse{s})
		if !good {
			ok = false
		} else if x != nil {
			add(names[i], *x)
		}
	}
	if u.filled && sl.Content != "" {
		cf := byName[sl.Content]
		if len(u.lets) > 0 && cf.Slot != nil && cf.Slot.Kind == slotFunc && cf.Slot.Args >= 0 && len(u.lets) > cf.Slot.Args {
			w.errs.add("E0106", w.f.at(u.el.lets[0].at.start), "%s", letsMsg(u, cf.Slot.Args))
			ok = false
		} else if len(u.lets) > 0 && cf.Slot != nil && cf.Slot.Kind == slotNode {
			w.errs.add("E0106", w.f.at(u.el.lets[0].at.start), "%s fills %s, which takes no values: let goes on a slot of a func type", u.el.slotLabel(), sl.Content)
			ok = false
		}
		add(sl.Content, hostir.Expr{Slot: &hostir.SlotArg{Tree: u.tree, Let: u.lets}})
	} else if u.filled {
		w.errs.add("E0106", w.f.at(u.el.start), "<%s> has content, and %s's element has no field for it", u.el.tag, field)
		ok = false
	}
	return hostir.Operation("object", pairs...), ok
}

// inferredSlots are the slot params of a component with no struct: the
// slots its markup writes.
func inferredSlots(d *hostir.Component) []string {
	var out []string
	for _, p := range d.Params {
		if p.Kind == hostir.KindSlot {
			out = append(out, p.Name)
		}
	}
	return out
}

// slotText makes a quoted attribute that sets a slot field the text it is:
// a Node field takes a string as its content.
func (w *irWriter) slotText(c *irCall, typed map[string]HostParam) {
	for n, a := range c.attrs {
		if p, ok := typed[n]; !ok || p.Slot == nil || a.kind != 's' {
			continue
		}
		c.node.Args[n] = hostir.Expression(hostir.Expr{Slot: &hostir.SlotArg{Tree: textTree(a.val)}})
	}
}

// requiredFields reports the required fields a tag leaves out: E0158.
func (w *irWriter) requiredFields(c *irCall) {
	if len(c.missing) == 0 {
		return
	}
	what := "the required field " + c.missing[0]
	if len(c.missing) > 1 {
		what = "the required fields " + strings.Join(c.missing, ", ")
	}
	w.errs.add("E0158", w.f.at(c.off), "<%s> leaves out %s", c.tag, what).
		Help = "set it on the tag: <" + c.tag + " " + lowerFirst(c.missing[0]) + "=…>, or fill it with <slot:" + lowerFirst(c.missing[0]) + ">"
}

// textTree is a slot's content that is the text it is.
func textTree(s string) hostir.Tree {
	return hostir.Tree{S: []string{html.EscapeString(s)}, D: []hostir.Node{}}
}

// readSlot notes a read of a slot: a stateless component's reads its
// params, a live component's slots are no state its context names.
func (w *irWriter) readSlot(off int, p hostir.Path) bool {
	if w.liveTpl {
		return true
	}
	return w.read(off, p, "")
}
