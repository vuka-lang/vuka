package transpile

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"slices"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/tsprops"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host build's islands: the browser components of its islands
// directory, which the vuka command bundles as it does a Go app's
// (vuka islands), each named by its file's name without the extension
// (islands/Counter.ts is Counter, islands/charts/Sales.vue is Sales). A
// tag naming one places it, as a tag of an imported component places an
// island in a Go page:
//
//	<Counter count={count} label="Clicks" onPick={Pick} client:load once>…</Counter>
//	<ui.Island>
//	  <ui.Template fallback><p>Loading…</p></ui.Template>
//	  <Chart points={sales} client:visible />
//	</ui.Island>
//
// It compiles to an island node: the island's name, its strategy, its
// props (each a state path the engine reads at render, or a literal), its
// function props (each an event of the live component rendering it), and
// the trees of its fallback and its content. The props are checked
// against the ones the component declares, read from its own types as a
// Go page's imported component's are: an unknown prop is E0389, as is a
// literal of the wrong type; a tag naming no island, a strategy that
// isn't one, or a wrapper holding something else is E0388.
//
// An undotted tag naming an island is the island, before any template
// component of the name; a layout places none (it is stateless).

// HostIsland is an island of a host build: its name, the file messages
// name it by, and what its component declares of its props; Comp nil
// when they couldn't be read, its props then unchecked.
type HostIsland struct {
	Name string
	File string
	Comp *tsprops.Component
}

// EmitHostIslands compiles a host build as EmitHost does, its pages and
// components placing the islands given: those of the build's islands
// directory. nil is a build without one.
func EmitHostIslands(pages, components []HostTemplate, islands []HostIsland) (*HostBuild, error) {
	return emitHost(pages, components, nil, nil, newIslandSet(islands))
}

// EmitHostContextIslands is EmitHostIslands with the template variables
// ctx gives, as EmitHostContext reads them: a build reading variables and
// placing islands. A nil ctx reads none, nil islands place none.
func EmitHostContextIslands(pages, components []HostTemplate, ctx *HostContext, islands []HostIsland) (*HostBuild, error) {
	hc, err := newHostContext(ctx)
	if err != nil {
		return nil, err
	}
	return emitHost(pages, components, ctx, hc, newIslandSet(islands))
}

// EmitHostLayouts is EmitHostContextIslands with the build's layouts
// (layouts/app.vuka.html, named as the tree's files): each compiled with
// the components the pages see, by HostBuild.Layouts. A layout's tag
// without a package, <Icon/>, names a component of components/ as <components.Icon/>
// does; a layout is stateless, so it places no island.
func EmitHostLayouts(pages, layouts, components []HostTemplate, ctx *HostContext, islands []HostIsland) (*HostBuild, error) {
	hc, err := newHostContext(ctx)
	if err != nil {
		return nil, err
	}
	return emitHostLayouts(pages, layouts, components, ctx, hc, newIslandSet(islands))
}

// newIslandSet is the islands a build's tags may place, by name; nil for
// a build without an islands directory.
func newIslandSet(islands []HostIsland) *islandSet {
	set := &islandSet{byName: map[string]*HostIsland{}}
	for i := range islands {
		set.byName[islands[i].Name] = &islands[i]
		set.names = append(set.names, islands[i].Name)
	}
	sort.Strings(set.names)
	if islands == nil {
		return nil
	}
	return set
}

// islandSet is the islands a build's tags may place.
type islandSet struct {
	byName map[string]*HostIsland
	names  []string
}

// islandTag writes a component tag that is an island's — a placement, a
// <ui.Island> wrapper around one, or a <ui.Template> outside one — and
// reports whether it was.
func (w *irWriter) islandTag(b *irBuilder, el *jsxElem) bool {
	dotted := strings.Contains(el.tag, ".")
	if w.layout && (dotted && (lastName(el.tag) == "Island" || lastName(el.tag) == "Template") || !dotted && islandAttrs(el)) {
		w.unsupported(el.start, "an island in a layout, <"+el.tag+">,", "a host layout is stateless in template IR v0: place the island in the page")
		return true
	}
	switch {
	case dotted && lastName(el.tag) == "Island":
		w.islandWrapper(b, el)
		return true
	case dotted && lastName(el.tag) == "Template":
		w.errs.add("E0388", w.f.at(el.start), "<%s> outside an <ui.Island>: a template labels an island's fallback inside its wrapper", el.tag).
			Help = "<ui.Island><ui.Template fallback>…</ui.Template><Chart client:load/></ui.Island>"
		return true
	case dotted:
		return false
	}
	if w.isl != nil {
		if is := w.isl.byName[el.tag]; is != nil {
			w.placeIsland(b, el, is, nil)
			return true
		}
	}
	if !islandAttrs(el) {
		return false
	}
	w.unknownIsland(el)
	return true
}

// islandAttrs reports whether a tag carries what only an island's does: a
// client:* strategy or once.
func islandAttrs(el *jsxElem) bool {
	for _, a := range el.attrs {
		if !a.pass && (strings.HasPrefix(a.name, "client:") || a.name == "once") {
			return true
		}
	}
	return false
}

// unknownIsland reports a tag placing an island the build doesn't have.
func (w *irWriter) unknownIsland(el *jsxElem) {
	e := w.errs.add("E0388", w.f.at(el.start), "<%s> names no island of the host build", el.tag)
	e.Len = len(el.tag) + 1
	switch {
	case w.isl == nil:
		e.Help = "an island is a component file of the build's islands directory: islands/" + el.tag + ".ts is <" + el.tag + " client:load/>"
	case closestName(el.tag, w.isl.names) != "":
		e.Suggest = closestName(el.tag, w.isl.names)
	case len(w.isl.names) == 0:
		e.Help = "the islands directory has no component: islands/" + el.tag + ".ts is <" + el.tag + " client:load/>"
	default:
		names := w.isl.names
		if len(names) > 8 {
			names = append(slices.Clone(names[:8]), "…")
		}
		e.Help = "its islands are " + strings.Join(names, ", ")
	}
}

// islandWrapper writes a <ui.Island>: <ui.Template fallback> tags, the
// island's fallback, around the one island tag it places.
func (w *irWriter) islandWrapper(b *irBuilder, el *jsxElem) {
	bad := func(off int, format string, args ...any) {
		w.errs.add("E0388", w.f.at(off), format, args...).
			Help = "<" + el.tag + "><ui.Template fallback>…</ui.Template><Chart client:load/></" + el.tag + ">"
	}
	if w.isl == nil {
		w.errs.add("E0388", w.f.at(el.start), "<%s> places an island, and the host build has no islands directory", el.tag).
			Help = "an island is a component file of the build's islands directory: islands/Chart.ts is <Chart client:load/>"
		return
	}
	for _, a := range el.attrs {
		bad(a.off, "<%s> takes no attributes: its island's tag does", el.tag)
		return
	}
	var fallback []jsxNode
	var body *jsxElem
	for _, k := range el.kids {
		switch k := k.(type) {
		case *jsxText:
			if strings.TrimSpace(k.val) == "" {
				continue
			}
			bad(k.start, "<%s> holds text: it holds <ui.Template fallback> and one island's tag", el.tag)
			return
		case *jsxElem:
			if k.comp != nil && strings.Contains(k.tag, ".") && lastName(k.tag) == "Template" {
				if !w.fallbackTemplate(k) {
					return
				}
				fallback = append(fallback, k.kids...)
				continue
			}
			if body != nil {
				bad(k.start, "<%s> holds a second tag, <%s>: it holds one island's", el.tag, k.tag)
				return
			}
			body = k
		default:
			bad(el.start, "<%s> holds a value: it holds <ui.Template fallback> and one island's tag", el.tag)
			return
		}
	}
	if body == nil {
		bad(el.start, "<%s> places no island", el.tag)
		return
	}
	var is *HostIsland
	if w.isl != nil && body.comp != nil && !strings.Contains(body.tag, ".") {
		is = w.isl.byName[body.tag]
	}
	if is == nil {
		w.unknownIsland(body)
		return
	}
	w.placeIsland(b, body, is, fallback)
}

// fallbackTemplate checks a wrapper's <ui.Template>: it labels the
// fallback, with the bare attribute fallback.
func (w *irWriter) fallbackTemplate(el *jsxElem) bool {
	ok := false
	for _, a := range el.attrs {
		if a.name == "fallback" && a.kind == 'b' && !a.pass {
			ok = true
			continue
		}
		w.errs.add("E0388", w.f.at(a.off), "<%s %s>: an island's template is its fallback, <%s fallback>", el.tag, w.writtenName(a), el.tag).
			Help = "what shows until the island mounts goes in <" + el.tag + " fallback>; its own content between its tag's"
		return false
	}
	if !ok {
		w.errs.add("E0388", w.f.at(el.start), "<%s> labels nothing: an island's template is its fallback, <%s fallback>", el.tag, el.tag)
	}
	return ok
}

// placeIsland writes an island's tag: its strategy, props, function props
// and content, checked against what its component declares.
func (w *irWriter) placeIsland(b *irBuilder, el *jsxElem, is *HostIsland, fallback []jsxNode) {
	if el.tagEnd != el.start+1+len(el.tag) {
		w.unsupported(el.start, "type arguments on an island's tag, <"+string(w.f.src[el.start+1:el.tagEnd])+">,", "an island's props are JSON values: drop the type arguments")
		return
	}
	n := &hostir.Island{Name: is.Name, Props: map[string]hostir.Operand{}}
	ok := true
	seen := map[string]bool{}
	for _, a := range el.attrs {
		if w.keys[a] {
			continue
		}
		if !w.islandAttr(el, is, n, a, seen) {
			ok = false
		}
	}
	if n.Client == "" {
		n.Client = "visible"
	}
	if hasContent(el.kids) {
		cb := &irBuilder{}
		w.guard++
		w.nodes(cb, el.kids, false)
		w.guard--
		t := cb.tree()
		n.Children = &t
	}
	if len(fallback) > 0 && hasContent(fallback) {
		fb := &irBuilder{}
		w.guard++
		w.nodes(fb, fallback, false)
		w.guard--
		t := fb.tree()
		n.Fallback = &t
	}
	if ok {
		b.dyn(n)
	}
}

// islandAttr writes one attribute of an island's tag into n.
func (w *irWriter) islandAttr(el *jsxElem, is *HostIsland, n *hostir.Island, a *jsxAttr, seen map[string]bool) bool {
	tag := el.tag
	switch {
	case a.pass || a.omit || a.emods != nil || a.model || a.ref || a.of || a.idStr || a.scope != nil || a.classList || a.kind == 'r':
		w.unsupported(a.off, "the attribute "+w.writtenName(a)+" on an island's tag", "pass a prop by its name: points={sales}")
		return false
	case strings.HasPrefix(a.name, "client:"):
		return w.islandStrategy(tag, n, a)
	case strings.HasPrefix(a.name, "server:"):
		w.unsupported(a.off, "server rendering of an island, "+a.name+",", "the island mounts in the browser over its fallback: <ui.Island><ui.Template fallback>…</ui.Template>…</ui.Island>")
		return false
	case a.name == "once":
		if a.kind != 'b' {
			w.errs.add("E0389", w.f.at(a.off), "once on <%s> is bare: the island keeps its first props", tag).Help = "<" + tag + " once/>"
			return false
		}
		n.Once = true
		return true
	case a.name == "key":
		w.unsupported(a.off, "a key outside a loop's item", "key goes on the tag a for's body renders for each item: for _, it := range items { <"+tag+" key={it.id}/> }")
		return false
	case a.name == "children":
		w.errs.add("E0389", w.f.at(a.off), "children={…} on <%s>: an island's content goes between its tags", tag).
			Help = "<" + tag + ">…</" + tag + ">"
		return false
	case strings.Contains(a.name, ":"):
		w.unsupported(a.off, "the attribute "+a.name+" on an island's tag", "pass a prop by its name: points={sales}")
		return false
	}
	if seen[a.name] {
		w.errs.add("E0389", w.f.at(a.off), "<%s> takes %s twice", tag, a.name)
		return false
	}
	seen[a.name] = true
	prop := is.prop(a.name)
	if is.Comp != nil && prop == nil {
		w.unknownProp(tag, is, a)
		return false
	}
	if isEvent(a.name) && isIslandEmit(a.name) && (prop == nil || prop.Event || prop.Type != nil && prop.Type.Kind == tsprops.Func) {
		return w.islandEvent(tag, n, a)
	}
	if prop != nil && (prop.Event || prop.Type != nil && prop.Type.Kind == tsprops.Func) {
		w.errs.add("E0389", w.f.at(a.off), "%s on <%s> is a function prop: it takes an event of the page, which a call of it in the browser sends", a.name, tag).
			Help = a.name + "={Save}"
		return false
	}
	var op hostir.Operand
	switch a.kind {
	case 'b':
		op = hostir.Literal(true)
	case 's':
		op = hostir.Literal(a.val)
	case 'e':
		var ok bool
		if x, err := parser.ParseExpr(w.text(a.expr)); err == nil && w.readsSignal(x) {
			// a signal is shared with the island, an expression of signals read by it
			var bx hostir.Expr
			if bx, ok = w.bindExpr(a.expr, x); !ok {
				return false
			}
			op = hostir.Operand{X: &bx}
		} else if op, ok = w.operand(a.expr, "an island's prop"); !ok {
			return false
		}
	default:
		w.unfit(a.off, "E0318", "%s on <%s> can't be compiled for a host build: an island's prop is a state path or a literal, not text with holes", a.name, tag).
			Help = "keep the text in the state and pass its path: " + a.name + "={label}"
		return false
	}
	if prop != nil && op.P == nil && op.X == nil {
		if why := litFitsTS(op.Lit, prop.Type); why != "" {
			w.errs.add("E0389", w.f.at(a.off), "%s on <%s> is %s, and %s's %s is %s", a.name, tag, why, is.Name, a.name, prop.Type.String()).
				Help = "pass a value of its type, or one from the state: " + a.name + "={" + a.name + "}"
			return false
		}
	}
	n.Props[a.name] = op
	return true
}

// islandStrategy reads a client:* directive: the island's strategy, and
// the visible strategy's root margin or the media strategy's query.
func (w *irWriter) islandStrategy(tag string, n *hostir.Island, a *jsxAttr) bool {
	s := strings.TrimPrefix(a.name, "client:")
	if !slices.Contains(hostir.Strategies, s) {
		e := w.errs.add("E0388", w.f.at(a.off), "%s on <%s> isn't a strategy: an island hydrates on client:load, client:idle, client:visible, client:media or client:only", a.name, tag)
		if c := closestName(s, hostir.Strategies); c != "" {
			e.Suggest = "client:" + c
		}
		return false
	}
	if n.Client != "" {
		w.errs.add("E0388", w.f.at(a.off), "<%s> has a second strategy, %s: it hydrates on one", tag, a.name)
		return false
	}
	n.Client = s
	arg, has := "", a.kind != 'b'
	switch a.kind {
	case 's':
		arg = a.val
	case 'e':
		x, err := parser.ParseExpr(w.text(a.expr))
		lit, isLit := irLiteral(x)
		var v any
		if err == nil && isLit {
			json.Unmarshal(lit, &v)
		}
		str, isStr := v.(string)
		if !isStr {
			example := `={"200px"}`
			if s == "media" {
				example = `={"(max-width: 600px)"}`
			}
			w.errs.add("E0388", w.f.at(a.off), "%s on <%s> takes a string literal: the engine renders it as written", a.name, tag).
				Help = a.name + example
			return false
		}
		arg = str
	}
	switch {
	case s == "media" && (!has || arg == ""):
		w.errs.add("E0388", w.f.at(a.off), "client:media on <%s> takes its query", tag).Help = `client:media={"(max-width: 600px)"}`
		return false
	case has && s != "media" && s != "visible":
		w.errs.add("E0388", w.f.at(a.off), "%s on <%s> takes no value: only client:visible (a root margin) and client:media (a query) do", a.name, tag).
			Help = a.name
		return false
	}
	n.Arg = arg
	return true
}

// islandEvent reads a function prop's attribute: the event a call of the
// function in the browser sends, by its bare name.
func (w *irWriter) islandEvent(tag string, n *hostir.Island, a *jsxAttr) bool {
	bad := func() bool {
		w.errs.add("E0389", w.f.at(a.off), "%s on <%s> is a function prop: it names the event a call of it sends, which gets the call's first argument", a.name, tag).
			Help = a.name + "={Save}"
		return false
	}
	if a.kind != 'e' || a.stmts {
		return bad()
	}
	x, err := parser.ParseExpr(w.text(a.expr))
	id, ok := ast.Unparen(x).(*ast.Ident)
	if err != nil || !ok || id.Name == "nil" || id.Name == "true" || id.Name == "false" {
		return bad()
	}
	if n.Events == nil {
		n.Events = map[string]string{}
	}
	n.Events[a.name] = id.Name
	return true
}

// unknownProp reports a prop the island's component doesn't declare.
func (w *irWriter) unknownProp(tag string, is *HostIsland, a *jsxAttr) {
	var names []string
	for _, p := range is.Comp.Props {
		names = append(names, p.Name)
	}
	e := w.errs.add("E0389", w.f.at(a.off), "<%s> has no prop %s: %s declares it nowhere", tag, a.name, is.File)
	switch s := closestName(a.name, names); {
	case s != "":
		e.Suggest = s
	case len(names) == 0:
		e.Help = is.Name + " declares no props"
	default:
		e.Help = is.Name + "'s props are " + strings.Join(names, ", ")
	}
}

// prop is the island's prop name; nil when it declares none of the name,
// or its props weren't read.
func (is *HostIsland) prop(name string) *tsprops.Prop {
	if is.Comp == nil {
		return nil
	}
	for _, p := range is.Comp.Props {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// litFitsTS is why a literal can't be a value of the TypeScript type t; ""
// when it can, or when t is one the compiler can't judge.
func litFitsTS(lit json.RawMessage, t *tsprops.Type) string {
	if t == nil {
		return ""
	}
	var v any
	json.Unmarshal(lit, &v)
	if v == nil {
		return ""
	}
	what := "a number"
	switch v.(type) {
	case string:
		what = "a string"
	case bool:
		what = "a bool"
	}
	if fitsTS(v, t) {
		return ""
	}
	if s, ok := v.(string); ok {
		what = "the string " + jsonString(s)
	}
	return what
}

func fitsTS(v any, t *tsprops.Type) bool {
	switch t.Kind {
	case tsprops.String:
		_, ok := v.(string)
		return ok
	case tsprops.Number:
		_, ok := v.(float64)
		return ok
	case tsprops.Boolean:
		_, ok := v.(bool)
		return ok
	case tsprops.StrLit:
		s, ok := v.(string)
		return ok && s == t.Lit
	case tsprops.BoolLit:
		b, ok := v.(bool)
		return ok && (b && t.Lit == "true" || !b && t.Lit == "false")
	case tsprops.NumLit:
		f, ok := v.(float64)
		if !ok {
			return false
		}
		var want float64
		return json.Unmarshal([]byte(t.Lit), &want) == nil && want == f
	case tsprops.Union:
		for _, u := range t.Union {
			if fitsTS(v, u) {
				return true
			}
		}
		return false
	case tsprops.Null, tsprops.Undefined, tsprops.Array, tsprops.Object, tsprops.Record, tsprops.Func, tsprops.Node, tsprops.Date, tsprops.Tuple:
		return false
	}
	return true // any, unknown, a name not resolved
}
