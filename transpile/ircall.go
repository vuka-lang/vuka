package transpile

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host build's stateless template components: the templates under its
// components directory, each compiled to a tree whose free reads — paths
// no loop around them binds — are its params, and which renders its
// caller's content where it holds {children}. A component tag compiles to
// a call: the component, each param's value read in the caller's scope,
// and the content between the tags, a tree in the caller's scope too. The
// engine renders the component's tree as a tree of its own, so its statics
// are one fingerprint however many times it renders.
//
// A call is checked against the component it names once every template is
// compiled: an unknown component is E0365, an argument the component has
// no param for, or a literal of the wrong kind E0366 (a param left out is
// passed null, as a Go component's field left out is its zero value),
// content for a component without {children} — or children used as a
// value — E0367, and components rendering each other without end E0368.

// HostTemplate is a template of a host build: its file name, as errors
// name it, and its source; a page's Signals are its fields the host
// declared browser-owned (irjs.go), which its markup reads in bindings and
// writes in on… attributes.
type HostTemplate struct {
	Name string
	// Inst names the instantiation of a generic component this template is
	// one of ("Task", "Task,Order": its type arguments as a tag writes them,
	// without package qualifiers), when an app registers several of one
	// generic: the same file compiles once per instantiation, each a
	// component of its own, components.Grid_Task, which a tag picks by the
	// type arguments it writes.
	Inst    string
	Src     []byte
	Signals []string
	// GoHome says where the page's Go is ("`Counter` in handlers/pages"),
	// for the errors that send a script's Go there.
	GoHome string
	// Checker type-checks the calls its markup makes of the packages its
	// script imports; nil leaves them unchecked.
	Checker HostChecker
	// GoHost says the template is a Go host's (the embed package's): a call
	// of a standard library package it doesn't import is E0400, which tells
	// it to import the package, where another host's is E0318.
	GoHost bool
	// Imports are the packages a non-Go host's markup may call, by the name
	// the markup uses for each: a host whose code isn't Go declares them
	// here, where a Go host's template declares them in its script. A call
	// compiles to a call expression named by the import path and the member.
	Imports map[string]string
	// Methods are the computed methods of the template's own struct (a page's
	// or a component's): exported methods that return a value. Its markup
	// calls them as it calls a function, {Crumbs()}, and the host runs them
	// on the struct its state makes.
	Methods []string
	// HTMLMethods are the computed methods whose result is markup the
	// struct trusts (vuka.HTML): a tag may give one to a prop of markup.
	HTMLMethods []string
	// Type is the Go type of the template's struct, which types its reads
	// (hosttypes.go); nil: untyped, the state's names as written.
	Type *HostType
	// Params are a component's declared props, the exported fields of the
	// struct paired with its file: the template reads them by those names
	// and a tag's attributes name them in any case. nil: the params are
	// the names the template reads (inferred).
	Params []HostParam
	// Live marks a live component: the engine keeps an instance of it per
	// placement, with the state its markup reads (the build's context
	// names it) and the events it sends. Params are its props; its tags
	// pass props by name, leave the others unset, and take a key.
	Live bool
	// PathType is the Go type of a path into the template's state (a page's
	// or component's fields, by their names), as its type's text, "" when
	// it has none: a tag of a generic registered for several
	// instantiations infers which from its attributes' types (irgeneric.go).
	PathType func(path []string) string
	// fwdMode writes the template's forward element for a tag to pass
	// attributes on to (irfwd.go).
	fwdMode bool
}

// HostParam is a declared prop: its name, and its type as the host's
// language has it: "string", "int", "float", "bool", "list" (a slice),
// "object" (a struct or a map) or "any".
type HostParam struct {
	Name string
	Type string
	// GoType is the prop's Go type as text, and GoKind its kind ("int64",
	// "string", "slice"…): what a tag of a generic component registered for
	// several instantiations matches its attributes' types with.
	GoType, GoKind string
	// Class marks the prop tagged vuka:"class": the caller's class, which
	// the component merges into the class attribute that uses it.
	Class bool
	// Slot is set for a field a caller fills with markup (irslot.go), its
	// Type "slot", or "list" for a repeated one.
	Slot *HostSlot
	// Required: every tag sets it (vuka:"required", E0158).
	Required bool
	// Optional: an Option[T] prop, whose Type is T's: a plain T given
	// wraps, and a tag leaving it out passes none (null).
	Optional bool
	// Default is the value a tag that leaves the prop out gives it
	// (vuka:"default=…"), read as the prop's type, when HasDefault.
	Default    any
	HasDefault bool
	// AutoID: an id a tag that leaves it out gets, named by its place.
	AutoID bool
	// Enum is the constants a defined type of the prop declares (irprops.go).
	Enum *HostEnum
}

// tplExtra is what a template is compiled with beyond its source: the
// components the build declares, and a component's declared params.
type tplExtra struct {
	declared map[string]bool
	params   []HostParam
	actions  actionSet
	insts    *instSet
}

// HostBuild is a host build's template IR: each page's tree by its file
// name, and its components by name.
type HostBuild struct {
	Pages      map[string]*hostir.Tree
	Layouts    map[string]*hostir.Tree
	Components []*hostir.Component
	// LiveChildren lists the live components, by file name, whose markup
	// renders their tag's content ({children}).
	LiveChildren map[string]bool
	// LiveSlots are the slot fields, by file name, of the live components
	// whose tags fill slots (irslot.go).
	LiveSlots map[string][]string
}

// HostComponentName is the name of the component the template file name
// declares: its directory's name, the component's package, and the type
// name the file's name gives (components/order-row.vuka.html is
// components.OrderRow).
func HostComponentName(name string) string {
	return hostPackage(name) + "." + ShapeTypeName(name)
}

// ComponentName is the component the template declares: HostComponentName
// of its file, and the instantiation's name when it is one of several.
func (c HostTemplate) ComponentName() string {
	n := HostComponentName(c.Name)
	if c.Inst != "" {
		n += "_" + InstIdent(c.Inst)
	}
	return n
}

// Key identifies the template among those of one file: the file's name,
// with its instantiation's.
func (c HostTemplate) Key() string {
	if c.Inst == "" {
		return c.Name
	}
	return c.Name + "#" + c.Inst
}

// InstIdent is an instantiation's text as a name's part: Task,Order is
// Task_Order.
func InstIdent(inst string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, inst)
}

// InstText is the type arguments a tag or a registration writes, [pkg.A,
// B], as the text instantiations are named by: the packages left off.
func InstText(args string) string {
	args = strings.TrimSpace(args)
	args = strings.TrimSuffix(strings.TrimPrefix(args, "["), "]")
	var out []string
	depth, start := 0, 0
	add := func(end int) {
		a := strings.TrimSpace(args[start:end])
		if i := strings.LastIndexAny(a, "./"); i >= 0 && !strings.Contains(a[:i], "[") {
			a = a[i+1:]
		}
		out = append(out, a)
	}
	for i, r := range args {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		case ',':
			if depth == 0 {
				add(i)
				start = i + 1
			}
		}
	}
	add(len(args))
	return strings.Join(out, ",")
}

// hostPackage is a template's package: its directory's name.
func hostPackage(name string) string {
	return filepath.Base(filepath.Dir(filepath.FromSlash(name)))
}

// EmitHost compiles a host build: pages, and components, the templates
// under its components directory, each named by HostComponentName. Its
// errors are an ErrorList, positioned in the files as written.
func EmitHost(pages, components []HostTemplate) (*HostBuild, error) {
	return emitHost(pages, components, nil, nil, nil)
}

// emitHost is EmitHost, its templates' reads of template variables hc's
// (ctx, which gives the pages' fields), its tags placing the islands isl
// (irisland.go): nil for a build without an islands directory.
func emitHost(pages, components []HostTemplate, ctx *HostContext, hc *hostContext, isl *islandSet) (*HostBuild, error) {
	return emitHostLayouts(pages, nil, components, ctx, hc, isl)
}

// emitHostLayouts is emitHost with the build's layouts too: each compiled
// against the same components as the pages, its tags resolved in the
// components package.
func emitHostLayouts(pages, layouts, components []HostTemplate, ctx *HostContext, hc *hostContext, isl *islandSet) (*HostBuild, error) {
	var errs ErrorList
	out := &HostBuild{Pages: map[string]*hostir.Tree{}, Layouts: map[string]*hostir.Tree{}}
	decls := map[string]*hostir.Component{}
	types := map[string]map[string]HostParam{}
	declared := map[string]bool{}
	for _, c := range components {
		declared[c.ComponentName()] = true
	}
	actions := hostActions(components)
	insts := hostInsts(components)
	var units []*irWriter
	live := map[string]bool{}
	for _, c := range components {
		name := c.ComponentName()
		if c.Live {
			w, t := emitTemplate(c.Name, c.Src, c, append(c.Signals, signalParams(c.Params)...), false, false, &errs, hc.forPage(ctx, c.Name), isl, tplExtra{declared: declared, params: c.Params, actions: actions, insts: insts})
			if w == nil {
				continue
			}
			if prev, ok := decls[name]; ok {
				errs.add("E0369", w.f.at(0), "%s declares component %s, which %s declares too: a component's name is its directory's and its file's", c.Name, name, w.prevFile(prev, units)).
					Help = "rename one of the files, or move it to a directory of another name"
				continue
			}
			d := &hostir.Component{Name: name}
			for _, p := range c.Params {
				d.Params = append(d.Params, hostir.Param{Name: p.Name, Kind: typeKind(p.Type)})
			}
			sort.Slice(d.Params, func(i, j int) bool { return d.Params[i].Name < d.Params[j].Name })
			d.Children = w.children
			for _, p := range c.Params {
				if (p.Slot != nil || p.Type == "action") && !strings.EqualFold(p.Name, "children") {
					if out.LiveSlots == nil {
						out.LiveSlots = map[string][]string{}
					}
					out.LiveSlots[c.Key()] = append(out.LiveSlots[c.Key()], p.Name)
				}
			}
			if w.children {
				if out.LiveChildren == nil {
					out.LiveChildren = map[string]bool{}
				}
				out.LiveChildren[c.Key()] = true
			}
			decls[name], live[name] = d, true
			types[name] = map[string]HostParam{}
			for _, p := range c.Params {
				types[name][p.Name] = p
			}
			out.Pages[c.Key()] = t
			w.decl = d
			units = append(units, w)
			continue
		}
		w, t := emitTemplate(c.Name, c.Src, c, signalParams(c.Params), true, false, &errs, hc, isl, tplExtra{declared, c.Params, actions, insts})
		if w == nil {
			continue
		}
		if prev, ok := decls[name]; ok {
			errs.add("E0369", w.f.at(0), "%s declares component %s, which %s declares too: a component's name is its directory's and its file's", c.Name, name, w.prevFile(prev, units)).
				Help = "rename one of the files, or move it to a directory of another name"
			continue
		}
		d := &hostir.Component{Name: name, Params: w.paramList(), Children: w.children, HTMLMethods: nameList(w.htmlMethods), IR: *t}
		decls[name] = d
		if w.typed != nil {
			types[name] = w.typed
		}
		out.Components = append(out.Components, d)
		w.decl = d
		units = append(units, w)
	}
	for _, p := range pages {
		w, t := emitTemplate(p.Name, p.Src, p, p.Signals, false, false, &errs, hc.forPage(ctx, p.Name), isl, tplExtra{declared: declared, actions: actions, insts: insts})
		if w == nil {
			continue
		}
		if ctx != nil && slices.Contains(ctx.State[p.Name], hostir.CtxName) {
			w.ctxDeclared(0, "the page's state declares a field ctx")
		}
		out.Pages[p.Name] = t
		units = append(units, w)
	}
	for _, l := range layouts {
		w, t := emitTemplate(l.Name, l.Src, l, nil, false, true, &errs, hc, isl, tplExtra{declared: declared, actions: actions, insts: insts})
		if w == nil {
			continue
		}
		out.Layouts[l.Name] = t
		units = append(units, w)
	}
	need, fwds := map[string]bool{}, map[string]*fwdInfo{}
	byName := map[string]HostTemplate{}
	for _, c := range components {
		if !c.Live {
			byName[c.ComponentName()] = c
		}
	}
	for _, w := range units {
		if w.decl != nil && w.fwd != nil {
			fwds[w.decl.Name] = w.fwd
		}
	}
	for _, w := range units {
		w.need, w.fwds = need, fwds
	}
	for _, w := range units {
		for _, c := range w.calls {
			w.resolve(c, decls, types, live)
		}
	}
	recursion(units, &errs)
	if len(errs) == 0 {
		w2s := map[string]bool{}
		for again := true; again && len(errs) == 0; {
			again = false
			for name := range need {
				ht, ok := byName[name]
				if !ok || w2s[name] || decls[name] == nil {
					continue
				}
				w2s[name] = true
				again = true
				ht.fwdMode = true
				w, t := emitTemplate(ht.Name, ht.Src, ht, nil, true, false, &errs, hc, isl, tplExtra{declared, ht.Params, actions, insts})
				if w == nil {
					continue
				}
				decls[name].IR = *t
				w.decl, w.need, w.fwds = decls[name], need, fwds
				units = append(units, w)
				for _, c := range w.calls {
					w.resolve(c, decls, types, live)
				}
			}
		}
	}
	if len(errs) > 0 {
		sortErrors(errs)
		return nil, errs
	}
	sort.Slice(out.Components, func(i, j int) bool { return out.Components[i].Name < out.Components[j].Name })
	return out, nil
}

// irCalls is what an irWriter keeps of a template's components: the calls
// it writes, and, for a component's own template, its params.
type irCalls struct {
	comp        bool                 // a component's template
	liveTpl     bool                 // a live component's template: its {children} is its tag's content
	pkg         string               // its package: its directory's name
	params      map[string]string    // a component's params, by name: their kinds
	typed       map[string]HostParam // a component's declared params, by name; nil: inferred
	children    bool                 // a component's {children} is in its markup
	calls       []*irCall
	inCond      int                   // inside an if's condition
	guard       int                   // the ifs, loops and call contents around what is written
	decl        *hostir.Component     // the component, once compiled
	mfuncs      map[string]int        // the markup funcs the template binds, by name: their parameters (irmfunc.go)
	htmlMethods map[string]bool       // the template's methods returning markup it trusts
	actions     actionSet             // the components' action props (iract.go)
	genPathType func([]string) string // the Go type of a path into the template's state (HostTemplate.PathType)
	insts       *instSet              // the generic components registered for several instantiations (irgeneric.go)
	declared    map[string]bool       // the build's components, by name: a <ui.X> of them is no kit tag (irkit.go)
	fwd         *fwdInfo              // a stateless component's forward element (irfwd.go)
	classUsed   bool                  // a class attribute merges the Class prop tagged vuka:"class"
	fwdMode     bool                  // its forward element is written as a fwdel node
	fwds        map[string]*fwdInfo
	need        map[string]bool // the components a call passes attributes on to, or gives a child
}

// irCall is a component tag written as a call.
type irCall struct {
	node     *hostir.Call
	tag      string
	off      int
	attrs    map[string]*jsxAttr // the arguments' attributes
	content  bool
	key      *jsxAttr // its key attribute
	keyTaken bool     // a loop took it as its item's key
	guarded  bool     // inside an if, a loop or another call's content: it may not render
	resolved *hostir.Component
	el       *jsxElem
	cands    []*fwdCand // the attributes that are params, or are passed on, in written order
	asChild  *jsxAttr   // its bare asChild
	slots    []*slotUse // the <slot:x> its tag holds
	slotSet  map[string]bool
	missing  []string // the required fields it leaves out
}

func (w *irWriter) prevFile(d *hostir.Component, units []*irWriter) string {
	for _, u := range units {
		if u.decl == d {
			return u.f.name
		}
	}
	return "another file"
}

// setTyped makes the component's params the declared ones.
func (w *irWriter) setTyped(ps []HostParam) {
	if ps == nil {
		return
	}
	w.typed = make(map[string]HostParam, len(ps))
	for _, p := range ps {
		w.typed[p.Name] = p
	}
}

// typeKind is the kind of param a declared type is.
func typeKind(t string) string {
	switch t {
	case "list":
		return hostir.KindList
	case "object":
		return hostir.KindObject
	case "attrs":
		return hostir.KindAttrs
	case "slot", "action":
		return hostir.KindSlot
	case "html":
		return hostir.KindHTML
	case "signal":
		return hostir.KindSignal
	}
	return hostir.KindAny
}

// paramList is a component's params, by name.
func (w *irWriter) paramList() []hostir.Param {
	out := make([]hostir.Param, 0, len(w.params)+len(w.typed))
	for n, k := range w.params {
		if _, declared := w.typed[n]; !declared {
			out = append(out, hostir.Param{Name: n, Kind: k})
		}
	}
	for n, p := range w.typed {
		if p.Slot != nil && strings.EqualFold(n, "children") && p.Slot.Kind != slotFunc {
			continue // the content between the tags: a children node
		}
		out = append(out, hostir.Param{Name: n, Kind: typeKind(p.Type)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// kindRank orders kinds by how much a read says: a list is ranged over, an
// object has a member read.
var kindRank = map[string]int{hostir.KindAny: 0, hostir.KindObject: 1, hostir.KindList: 2}

// read notes a read of p at off, kind KindList when it is ranged over: in
// a component's template, a path no loop binds reads a param. children is
// the slot, no value: false after reporting it.
func (w *irWriter) read(off int, p hostir.Path, kind string) bool {
	if p[0] == hostir.PageRoot {
		if w.comp {
			w.errs.add("E0318", w.f.at(off), "the page's title and crumbs, ui.PageTitle(ctx) and ui.PageCrumbs(ctx), can't be read in a host build's component: a component reads its params").
				Help = "pass them from the page or layout: <Header title={ui.PageTitle(ctx)} />"
			return false
		}
		return true
	}
	if done, ok := w.contextRead(off, p); done {
		return ok
	}
	if !w.typeRead(off, p) {
		return false
	}
	if !w.comp || slices.Contains(w.loops, p[0]) {
		return true
	}
	if p[0] == slotName && len(p) == 1 && w.inCond > 0 {
		p[0] = hostir.ChildrenParam
		kind = hostir.KindAny
	} else if p[0] == slotName {
		w.errs.add("E0367", w.f.at(off), "children is the component's content, which renders where {children} stands between tags; it is no value to read, only a condition, if children { … }").
			Help = "write {children} where the content goes; a value the caller passes is a param of another name"
		return false
	}
	if w.typed != nil {
		return w.readTyped(off, p, kind)
	}
	switch {
	case len(p) > 1:
		kind = hostir.KindObject
	case kind == "":
		kind = hostir.KindAny
	}
	if prev, ok := w.params[p[0]]; !ok || kindRank[kind] > kindRank[prev] {
		w.params[p[0]] = kind
	}
	return true
}

// readTyped notes a read of p in a component whose params are declared:
// it must read a declared param, as its type allows.
func (w *irWriter) readTyped(off int, p hostir.Path, kind string) bool {
	d, ok := w.typed[p[0]]
	if !ok {
		// a lower-case read names the field of that name in any case, as a
		// tag's attribute does: variant is Variant, type_ is Type, id is ID
		if f := w.fieldOfRead(p[0]); f != "" {
			p[0] = f
			d, ok = w.typed[f]
		}
	}
	if !ok {
		e := w.errs.add("E0380", w.f.at(off), "%s: %s is no field of the component's struct", strings.Join(p, "."), p[0])
		names := make([]string, 0, len(w.typed))
		for n := range w.typed {
			names = append(names, n)
		}
		sort.Strings(names)
		if s := foldedName(p[0], names); s != "" {
			e.Suggest = s
		} else if s := closestName(p[0], names); s != "" {
			e.Suggest = s
		} else {
			e.Help = "declare the field on the struct paired with this file, or read one of its fields: " + strings.Join(names, ", ")
		}
		return false
	}
	switch {
	case kind == hostir.KindList && d.Type != "list" && d.Type != "any":
		w.errs.add("E0380", w.f.at(off), "%s is ranged over, and the struct's %s is %s", p[0], d.Name, typeText(d.Type))
		return false
	case len(p) > 1 && d.Type != "object" && d.Type != "any":
		w.errs.add("E0380", w.f.at(off), "%s reads a member of %s, which the struct declares %s", strings.Join(p, "."), d.Name, typeText(d.Type))
		return false
	}
	return true
}

// fieldOfRead is the declared param a lower-case read of name means: the
// one whose name is name's in any case, without the underscore a Go
// keyword's carries; "" when name isn't lower-case or means none, or two.
func (w *irWriter) fieldOfRead(name string) string {
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return ""
	}
	want := strings.ToLower(strings.TrimSuffix(name, "_"))
	found := ""
	for n := range w.typed {
		if strings.ToLower(n) == want {
			if found != "" {
				return ""
			}
			found = n
		}
	}
	return found
}

// typeText is a declared type as a message says it.
func typeText(t string) string {
	switch t {
	case "list":
		return "a list"
	case "object":
		return "an object"
	case "int", "float":
		return "a number (" + t + ")"
	case "html":
		return "markup (vuka.HTML)"
	}
	return "a " + t
}

// foldedName is the name of names that p matches ignoring case, "" for none
// or several.
func foldedName(p string, names []string) string {
	found := ""
	for _, n := range names {
		if strings.EqualFold(n, p) {
			if found != "" {
				return ""
			}
			found = n
		}
	}
	return found
}

// bindable reports whether a loop may name its item name: in a component's
// template, not children, its slot.
func (w *irWriter) bindable(off int, name string) bool {
	if name == hostir.CtxName {
		w.ctxDeclared(off, "a loop's item named ctx")
		return false
	}
	if w.comp && name == "children" {
		w.errs.add("E0367", w.f.at(off), "a loop's item named children: in a component's template, children is its content").
			Help = "name the item otherwise: for _, child := range items { … }"
		return false
	}
	return true
}

// slot reports whether a hole is a component's {children}, and notes it.
func (w *irWriter) slot(s span) bool {
	if !w.comp && !w.liveTpl || strings.TrimSpace(w.text(s)) != "children" || slices.Contains(w.loops, "children") {
		return false
	}
	w.children = true
	return true
}

// call writes a component tag: a call of the component it names, which
// resolve checks once every template is compiled.
func (w *irWriter) call(b *irBuilder, el *jsxElem) {
	tag, found := w.pickInst(el)
	if !found {
		return
	}
	c := &irCall{el: el, node: &hostir.Call{Args: map[string]hostir.Operand{}}, tag: tag, off: el.start, attrs: map[string]*jsxAttr{}, guarded: w.guard > 0, slotSet: map[string]bool{}}
	ok := true
	lazy, kids := w.lazyContent(el)
	for _, a := range el.attrs {
		if a == lazy.attr {
			continue // the content's, below
		}
		if a.name == "key" {
			// a loop's item key, and the key of a live component's instance
			c.key, c.keyTaken = a, w.keys[a]
			n := len(*w.errs)
			if !w.keyOperand(c) && !c.keyTaken {
				ok = false
			}
			if c.keyTaken {
				*w.errs = (*w.errs)[:n] // the loop reported what its key lacks
			}
			continue
		}
		if w.keys[a] {
			continue
		}
		n := len(*w.errs)
		if w.takeAction(c, a) {
			if len(*w.errs) > n {
				ok = false
			}
			continue
		}
		if w.passOn(c, el, a) {
			if len(*w.errs) > n {
				ok = false
			}
			continue
		}
		if !w.arg(c, a) {
			ok = false
			continue
		}
		c.cands = append(c.cands, &fwdCand{a: a, plain: true})
	}
	if c.asChild != nil {
		if !w.fwdChild(c, el) {
			ok = false
		}
	} else if content, good := w.callSlots(c, kids); !good {
		ok = false
	} else if hasContent(content) {
		cb := &irBuilder{}
		w.guard++
		w.nodes(cb, content, false)
		w.guard--
		t := cb.tree()
		if lazy.attr != nil {
			t = w.lazyChildren(el, lazy, t)
		}
		c.node.Children = &t
		c.content = true
	}
	if !ok {
		return
	}
	b.dyn(c.node)
	w.calls = append(w.calls, c)
}

// keyOperand reads the key attribute of a call: a string literal or a state
// path, the live component's instance key.
func (w *irWriter) keyOperand(c *irCall) bool {
	a := c.key
	var op hostir.Operand
	switch a.kind {
	case 's':
		op = hostir.Literal(a.val)
	case 'e':
		var ok bool
		if op, ok = w.operand(a.expr, "a component's key"); !ok {
			return false
		}
		if op.X != nil || op.If != nil || op.El != nil {
			w.errs.add("E0366", w.f.at(a.off), "key on <%s> is a state path or a literal, not an expression", c.tag).
				Help = "name the instance by a field: key={item.id}"
			return false
		}
	default:
		w.errs.add("E0366", w.f.at(a.off), "key on <%s> needs a value: key=\"a\" or key={item.id}", c.tag)
		return false
	}
	c.node.Key = &op
	return true
}

// arg writes an attribute of a component tag as an argument: a literal, or
// a path read in the caller's scope.
func (w *irWriter) arg(c *irCall, a *jsxAttr) bool {
	name := a.name
	if a.mfn {
		s, ok := w.mfuncSlot(a.expr.start)
		if !ok {
			w.unsupported(a.off, "a func literal on "+name+" that isn't a markup func", "a prop of a func type takes markup: "+name+"={func(p Person) { <i>{p.Name}</i> }}")
			return false
		}
		c.attrs[name] = a
		c.node.Args[name] = hostir.Expression(hostir.Expr{Slot: s})
		c.slotSet[name] = true
		return true
	}
	switch {
	case a.name == "children":
		w.errs.add("E0367", w.f.at(a.off), "children={…} on <%s>: a component's content goes between its tags", c.tag).
			Help = "<" + c.tag + ">…</" + c.tag + ">"
		return false
	case a.name == "key":
		w.unsupported(a.off, "a key outside a loop's item", "key goes on the element or component tag a for's body renders for each item: for _, it := range items { <"+c.tag+" key={it.id}/> }")
		return false
	case a.kind == 'r':
		w.unsupported(a.off, "an attribute set, {…...}, on a component tag", "pass each param by its name")
		return false
	case isEvent(a.name) && !a.pass:
		w.unsupported(a.off, "an event passed to a component, "+a.name+",", "bind the event in the component's markup: its sends reach the page rendering it")
		return false
	case a.pass || a.emods != nil || a.model || a.ref || a.of || a.idStr || a.scope != nil || a.classList ||
		strings.Contains(a.name, ":") || a.name == "ref":
		w.unsupported(a.off, "the attribute "+w.writtenName(a)+" on a component tag", "pass a param by its bare name: title={post.title}")
		return false
	case c.attrs[name] != nil:
		w.errs.add("E0366", w.f.at(a.off), "<%s> takes %s twice", c.tag, name)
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
		if p, handed := w.signalArg(a.expr); handed {
			op = hostir.Operand{X: &hostir.Expr{Sig: p}}
		} else if x, isExpr := w.signalExprArg(a.expr); isExpr {
			if x == nil {
				return false
			}
			op = hostir.Operand{X: x}
		} else if op, ok = w.exprOperand(a.expr, "a component's argument"); !ok {
			return false
		}
	default:
		w.unfit(a.off, "E0318", "%s on <%s> can't be compiled for a host build: a component's argument is a state path or a literal, not text with holes", name, c.tag).
			Help = "keep the text in the state and pass its path: " + name + "={label}"
		return false
	}
	c.attrs[name] = a
	c.node.Args[name] = op
	return true
}

// resolve checks a call against the component it names: E0365 when there
// is none, E0366 for its arguments, E0367 for content it can't take.
func (w *irWriter) resolve(c *irCall, decls map[string]*hostir.Component, types map[string]map[string]HostParam, live map[string]bool) {
	name := c.tag
	if !strings.Contains(name, ".") {
		name = w.pkg + "." + name
	}
	d, ok := decls[name]
	if !ok {
		w.unknownComponent(c, decls)
		return
	}
	c.resolved = d
	c.node.Component = d.Name
	if isLive := live[d.Name]; c.key != nil && !isLive {
		c.node.Key = nil
		if !c.keyTaken {
			w.unsupported(c.key.off, "a key outside a loop's item", "key goes on the element or component tag a for's body renders for each item: for _, it := range items { <"+c.tag+" key={it.id}/> }")
		}
	}
	if live[d.Name] {
		w.resolveLive(c, d, types[d.Name])
		return
	}
	params := map[string]string{}
	var names []string
	for _, p := range d.Params {
		params[p.Name] = p.Kind
		if p.Name != hostir.ChildrenParam {
			names = append(names, p.Name)
		}
	}
	if _, ok := params[hostir.ChildrenParam]; ok {
		c.node.Args[hostir.ChildrenParam] = hostir.Literal(c.content)
	}
	typed := types[d.Name]
	if typed != nil {
		// a declared param is named in any case: noBack is NoBack
		for n, a := range c.attrs {
			if _, ok := typed[n]; ok {
				continue
			}
			if s := foldedName(n, names); s != "" && c.attrs[s] == nil {
				delete(c.attrs, n)
				c.attrs[s] = a
				c.node.Args[s] = c.node.Args[n]
				delete(c.node.Args, n)
			}
		}
	}
	for n, a := range c.attrs {
		// a param named after a Go keyword is read as name_ (type_, for_):
		// the tag names it as written, type="submit"
		if _, ok := params[n]; !ok && token.IsKeyword(n) {
			if _, ok := params[n+"_"]; ok && c.attrs[n+"_"] == nil {
				delete(c.attrs, n)
				c.attrs[n+"_"] = a
				c.node.Args[n+"_"] = c.node.Args[n]
				delete(c.node.Args, n)
			}
		}
	}
	w.takeFwd(c, d, params, names)
	w.fillSlots(c, typed, inferredSlots(d))
	w.slotText(c, typed)
	argNames := make([]string, 0, len(c.attrs))
	for n := range c.attrs {
		argNames = append(argNames, n)
	}
	sort.Strings(argNames)
	for _, n := range argNames {
		a := c.attrs[n]
		kind, ok := params[n]
		if !ok {
			e := w.errs.add("E0366", w.f.at(a.off), "<%s> has no param %s", c.tag, n)
			if s := closestName(n, names); s != "" {
				e.Suggest = s
			} else if len(names) == 0 {
				e.Help = d.Name + " takes no params: its template reads nothing a loop doesn't bind"
			} else {
				e.Help = d.Name + "'s params are " + strings.Join(names, ", ")
			}
			continue
		}
		if !w.signalMatch(c, a, n, kind) {
			continue
		}
		if kind == hostir.KindSignal {
			continue
		}
		if p, ok := typed[n]; ok {
			if why := w.argFits(c.node.Args[n], p.Type); why != "" {
				w.errs.add("E0366", w.f.at(a.off), "%s on <%s> is %s, and %s's %s is %s", a.name, c.tag, why, d.Name, n, typeText(p.Type)).
					Help = "pass " + typeHelp(p.Type, n)
				continue
			}
			w.checkEnum(c, a, p, c.node.Args[n])
		}
		if why := litFits(c.node.Args[n], kind); why != "" {
			w.errs.add("E0366", w.f.at(a.off), "%s on <%s> is %s, and %s's %s is %s: it takes a state path or nil there", n, c.tag, why, d.Name, n, kindText(kind)).
				Help = "pass the " + kind + " from the state: " + n + "={" + n + "}"
		}
	}
	for _, n := range names {
		// a param left out is null, as a Go component's field left out
		// is its zero value
		if c.attrs[n] == nil && !c.slotSet[n] {
			if params[n] == hostir.KindSignal {
				w.errs.add("E0366", w.f.at(c.off), "<%s> needs its %s: a signal of this component's, passed on: %s={open}", c.tag, n, n)
				continue
			}
			c.node.Args[n] = w.omittedArg(c, typed[n], false)
		}
	}
	w.requiredFields(c)
	if c.content && !d.Children {
		w.errs.add("E0367", w.f.at(c.off), "<%s> has content, and %s has no {children} to render it", c.tag, d.Name).
			Help = "write {children} in " + d.Name + "'s template where the content goes, or close the tag: <" + c.tag + "/>"
	}
}

// resolveLive checks a call of a live component: its arguments are props, the
// ones it leaves out stay unset, and it takes no content.
func (w *irWriter) resolveLive(c *irCall, d *hostir.Component, typed map[string]HostParam) {
	w.fillSlots(c, typed, nil)
	defer w.requiredFields(c)
	names := make([]string, 0, len(typed))
	for n := range typed {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, cd := range c.cands {
		if !cd.plain {
			w.errs.add("E0138", w.f.at(cd.a.off), "<%s %s> passes %s on, and %s is a live component, whose markup renders in its own instance: it takes the props it declares", c.tag, passName(cd.a), passName(cd.a), c.tag)
		}
	}
	if c.asChild != nil {
		w.errs.add("E0138", w.f.at(c.asChild.off), "<%s asChild> gives %s's forward element to the child, and %s is a live component, whose markup renders in its own instance: asChild takes a component that isn't", c.tag, c.tag, c.tag)
	}
	for n, a := range c.attrs {
		if _, ok := typed[n]; ok {
			continue
		}
		if s := foldedName(n, names); s != "" && c.attrs[s] == nil {
			delete(c.attrs, n)
			c.attrs[s] = a
			c.node.Args[s] = c.node.Args[n]
			delete(c.node.Args, n)
		}
	}
	// a quoted attribute setting a slot is its text, once named as declared (actions= for Actions)
	w.slotText(c, typed)
	argNames := make([]string, 0, len(c.attrs))
	for n := range c.attrs {
		argNames = append(argNames, n)
	}
	sort.Strings(argNames)
	for _, n := range argNames {
		a := c.attrs[n]
		p, ok := typed[n]
		if !ok {
			e := w.errs.add("E0366", w.f.at(a.off), "<%s> has no prop %s", c.tag, n)
			if s := closestName(n, names); s != "" {
				e.Suggest = s
			} else if len(names) == 0 {
				e.Help = d.Name + " takes no props: its struct has no exported plain field"
			} else {
				e.Help = d.Name + "'s props are " + strings.Join(names, ", ")
			}
			continue
		}
		if !w.signalMatch(c, a, n, typeKind(p.Type)) {
			continue
		}
		if typeKind(p.Type) == hostir.KindSignal {
			continue
		}
		if why := w.argFits(c.node.Args[n], p.Type); why != "" {
			w.errs.add("E0366", w.f.at(a.off), "%s on <%s> is %s, and %s's %s is %s", a.name, c.tag, why, d.Name, n, typeText(p.Type)).
				Help = "pass " + typeHelp(p.Type, n)
			continue
		}
		if why := litFits(c.node.Args[n], typeKind(p.Type)); why != "" {
			w.errs.add("E0366", w.f.at(a.off), "%s on <%s> is %s, and %s's %s is %s", a.name, c.tag, why, d.Name, n, kindText(typeKind(p.Type)))
		}
		w.checkEnum(c, a, p, c.node.Args[n])
	}
	for _, n := range names {
		if p := typed[n]; c.attrs[n] == nil && !c.slotSet[n] && p.HasDefault {
			c.node.Args[n] = w.omittedArg(c, p, true)
		}
	}
	if c.content && !d.Children {
		w.errs.add("E0367", w.f.at(c.off), "<%s> has content, and %s has no {children} to render it", c.tag, d.Name).
			Help = "write {children} in " + d.Name + "'s markup where the content goes, or close the tag: <" + c.tag + "/>"
	}
}

func (w *irWriter) unknownComponent(c *irCall, decls map[string]*hostir.Component) {
	var names []string
	near := map[string]string{} // what a tag may have meant: the name to write
	for n := range decls {
		names = append(names, n)
		near[n] = n
		pkg, short, _ := strings.Cut(n, ".")
		if _, taken := near[short]; !taken || pkg == w.pkg {
			near[short] = n
			if pkg == w.pkg {
				near[short] = short
			}
		}
	}
	sort.Strings(names)
	e := w.errs.add("E0365", w.f.at(c.off), "<%s> names no component of the host build", c.tag)
	e.Len = len(c.tag) + 1
	keys := make([]string, 0, len(near))
	for k := range near {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	switch s := closestName(c.tag, keys); {
	case s != "":
		e.Suggest = near[s]
	case len(names) == 0:
		e.Help = "a component is a template under the build's components directory: components/card.vuka.html is <components.Card/>"
	default:
		if len(names) > 8 {
			names = append(names[:8], "…")
		}
		e.Help = "its components are " + strings.Join(names, ", ")
	}
}

// litFits is why a literal argument can't be a param of kind's value; ""
// when it can (a path is the caller's to fit).
func litFits(o hostir.Operand, kind string) string {
	if o.P != nil || kind == hostir.KindAny || kind == hostir.KindSlot || kind == hostir.KindHTML {
		return ""
	}
	var v any
	json.Unmarshal(o.Lit, &v)
	switch v.(type) {
	case nil:
		return ""
	case string:
		return "a string"
	case bool:
		return "a bool"
	case []any:
		if kind == hostir.KindList || kind == hostir.KindSlot {
			return ""
		}
		return "a list"
	case map[string]any:
		if kind == hostir.KindObject || kind == hostir.KindSlot {
			return ""
		}
		return "an object"
	}
	return "a number"
}

// litTypeFits is why a literal argument can't be a param of the declared
// type; "" when it can (a path is the caller's to fit).
func litTypeFits(o hostir.Operand, typ string) string {
	return (*irWriter)(nil).argFits(o, typ)
}

// argFits is litTypeFits in the scope of the template making the call: an
// expression of markup it trusts fits a prop of markup.
func (w *irWriter) argFits(o hostir.Operand, typ string) string {
	if typ == "html" {
		switch {
		case o.X != nil && o.If == nil && o.El == nil && w.htmlExpr(*o.X):
			return ""
		case o.X != nil || o.If != nil || o.El != nil:
			return "an expression of something that isn't markup it trusts: markup is trusted from a vuka.HTML field, a string literal, a concatenation of those, or a method of the component that returns vuka.HTML"
		case o.P == nil && !strings.HasPrefix(string(o.Lit), `"`) && string(o.Lit) != "null" && string(o.Lit) != "":
			return "a literal that is no string"
		}
		return ""
	}
	if o.P != nil || typ == "any" || typ == "" {
		return ""
	}
	var v any
	json.Unmarshal(o.Lit, &v)
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		if typ == "string" {
			return ""
		}
		return "a string"
	case bool:
		if typ == "bool" {
			return ""
		}
		return "a bool"
	case float64:
		switch {
		case typ == "float", typ == "int" && v == float64(int64(v)):
			return ""
		case typ == "int":
			return "a fractional number"
		}
		return "a number"
	}
	return ""
}

func typeHelp(typ, name string) string {
	switch typ {
	case "bool":
		return "a bool: " + name + " (true), " + name + "={flag}, or leave it out for false"
	case "int", "float":
		return "a number: " + name + "={3}, or a state path"
	case "string":
		return `a string: ` + name + `="text", or a state path`
	}
	return "a state path: " + name + "={items}"
}

// zeroArg is what a param a tag leaves out is passed: its type's zero value.
func zeroArg(typ string) hostir.Operand {
	switch typ {
	case "bool":
		return hostir.Literal(false)
	case "string":
		return hostir.Literal("")
	case "int", "float":
		return hostir.Literal(0)
	}
	return hostir.Literal(nil)
}

func kindText(kind string) string {
	switch kind {
	case hostir.KindList:
		return "a list (ranged over)"
	case hostir.KindObject:
		return "an object (a member read)"
	}
	return kind
}

// recursion reports components rendering each other without end: a cycle
// of calls none of which is inside an if, a loop or another call's
// content (E0368), once per cycle, at its call in the cycle's first
// component.
func recursion(units []*irWriter, errs *ErrorList) {
	by := map[*hostir.Component]*irWriter{}
	for _, w := range units {
		if w.decl != nil {
			by[w.decl] = w
		}
	}
	seen := map[string]bool{}
	for _, w := range units {
		if w.decl == nil {
			continue
		}
		var walk func(at *hostir.Component, path []*hostir.Component, first *irCall) bool
		walk = func(at *hostir.Component, path []*hostir.Component, first *irCall) bool {
			for _, c := range by[at].calls {
				if c.guarded || c.resolved == nil {
					continue
				}
				f := first
				if f == nil {
					f = c
				}
				if c.resolved == w.decl {
					cycle := append(slices.Clone(path), w.decl)
					names := make([]string, len(cycle))
					for i, d := range cycle {
						names[i] = d.Name
					}
					key := canonCycle(names[:len(names)-1])
					if !seen[key] && minName(names) == w.decl.Name {
						seen[key] = true
						errs.add("E0368", w.f.at(f.off), "%s renders itself without end: %s, each call rendered whatever the values", w.decl.Name, strings.Join(names, " → ")).
							Help = "put the call that recurses inside an if or a for, so it stops: if node.replies { … }"
					}
					return true
				}
				if slices.Contains(path, c.resolved) {
					continue
				}
				if walk(c.resolved, append(path, c.resolved), f) {
					return true
				}
			}
			return false
		}
		walk(w.decl, []*hostir.Component{w.decl}, nil)
	}
}

func minName(names []string) string {
	m := names[0]
	for _, n := range names {
		m = min(m, n)
	}
	return m
}

// canonCycle is a cycle's names from its least, as one string.
func canonCycle(names []string) string {
	i := slices.Index(names, minName(names))
	return fmt.Sprint(append(slices.Clone(names[i:]), names[:i]...))
}

// HostComponentInfo is what a tag of a host build's component takes: the
// component's name, the file declaring it, its params as its tags write
// them, and whether it renders content between its tags.
type HostComponentInfo struct {
	Name     string
	File     string
	Params   []hostir.Param
	Typed    []HostParam // the declared params, in the struct's order; nil: inferred
	Children bool
}

// HostComponents are the components of the templates given, as far as
// each reads on its own: a component whose markup has an error of its
// own, or calls one the build lacks, still gives its params, so an editor
// can offer them. Sorted by name.
func HostComponents(components []HostTemplate) []HostComponentInfo {
	declared := map[string]bool{}
	for _, c := range components {
		declared[c.ComponentName()] = true
	}
	actions := hostActions(components)
	insts := hostInsts(components)
	var out []HostComponentInfo
	for _, c := range components {
		var errs ErrorList
		w, _ := emitTemplate(c.Name, c.Src, c, nil, true, false, &errs, nil, nil, tplExtra{declared, c.Params, actions, insts})
		if w == nil {
			continue
		}
		info := HostComponentInfo{Name: c.ComponentName(), File: c.Name, Children: w.children, Typed: c.Params}
		for _, p := range w.paramList() {
			if p.Name == hostir.ChildrenParam {
				info.Children = true
				continue
			}
			if stem := strings.TrimSuffix(p.Name, "_"); stem != p.Name && token.IsKeyword(stem) {
				p.Name = stem
			}
			info.Params = append(info.Params, p)
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// signalParams are the names of the declared params that are signals.
func signalParams(ps []HostParam) []string {
	var out []string
	for _, p := range ps {
		if p.Type == "signal" {
			out = append(out, p.Name)
		}
	}
	return out
}

// signalArg reports whether the argument at s is a signal of the template
// handed on whole (open, or open.panel), and its path.
func (w *irWriter) signalArg(s span) (hostir.Path, bool) {
	if len(w.signals) == 0 {
		return nil, false
	}
	x, err := parser.ParseExpr(w.text(s))
	if err != nil {
		return nil, false
	}
	p, why := irPath(ast.Unparen(x))
	if why != "" || !w.signals[p[0]] || slices.Contains(w.loops, p[0]) {
		return nil, false
	}
	return p, true
}

// signalExprArg is the argument at s when it is an expression reading
// signals, compiled as a binding's: the child reads it and never writes
// it. isExpr false for an argument that reads none; x nil after reporting.
func (w *irWriter) signalExprArg(s span) (x *hostir.Expr, isExpr bool) {
	if len(w.signals) == 0 {
		return nil, false
	}
	e, err := parser.ParseExpr(w.text(s))
	if err != nil || !w.readsSignal(e) {
		return nil, false
	}
	bx, ok := w.bindExpr(s, e)
	if !ok {
		return nil, true
	}
	return &bx, true
}

// exprSignals reports whether x reads a signal.
func exprSignals(x *hostir.Expr) bool {
	if x == nil {
		return false
	}
	if x.Sig != nil {
		return true
	}
	for i := range x.Args {
		if exprSignals(&x.Args[i]) {
			return true
		}
	}
	return false
}

// signalMatch checks an argument against the kind of the param it is for:
// a signal param takes a signal handed on, and any other param takes none
// (the server renders its argument and never sees a signal). It reports
// whether the argument is fine for the other checks.
func (w *irWriter) signalMatch(c *irCall, a *jsxAttr, name, kind string) bool {
	arg := c.node.Args[name]
	handed := exprSignals(arg.X)
	switch {
	case kind == hostir.KindSignal && !handed:
		e := w.errs.add("E0366", w.f.at(a.off), "%s on <%s> is a signal param: it takes a signal of this template handed on, or an expression of them, not a value", a.name, c.tag)
		e.Help = a.name + "={open}"
		return false
	case kind != hostir.KindSignal && handed:
		w.signalRead(a.off, firstSignal(arg.X), "a component's argument", "pass its value from the server's state, or give the component a signal param: a State field of its struct")
		return false
	}
	return true
}

// lazyUse is a component tag's lazy attribute (state.md "Rendering When
// First Shown"): the component's content renders the first time its show
// holds.
type lazyUse struct {
	attr    *jsxAttr
	each    bool
	loading *jsxElem
	bad     bool
}

// lazyContent finds a component tag's lazy attribute and its
// <slot:loading>, and the content without it.
func (w *irWriter) lazyContent(el *jsxElem) (lazyUse, []jsxNode) {
	var u lazyUse
	for _, a := range el.attrs {
		if !a.pass && a.name == "lazy" {
			u.attr = a
		}
	}
	if u.attr == nil {
		return u, el.kids
	}
	switch {
	case u.attr.kind == 'b':
	case u.attr.kind == 's' && u.attr.val == "each":
		u.each = true
	default:
		w.errs.add("E0106", w.f.at(u.attr.off), "lazy on <%s> takes no value, or \"each\" (lazy=\"each\": the children render again each time it shows)", el.tag)
		u.bad = true
	}
	var kids []jsxNode
	for _, k := range el.kids {
		if s, ok := k.(*jsxElem); ok && s.isSlot() && strings.TrimPrefix(s.tag, "slot:") == "loading" && u.loading == nil {
			u.loading = s
			continue
		}
		kids = append(kids, k)
	}
	return u, kids
}

// lazyChildren is a component's content t held back by its lazy attribute:
// a lazy region of the show it passes, leaving showing to the component.
func (w *irWriter) lazyChildren(el *jsxElem, u lazyUse, t hostir.Tree) hostir.Tree {
	show := attrNamed(el, "show")
	if show == nil {
		w.errs.add("E0106", w.f.at(u.attr.off), "<%s lazy> renders its children the first time its show holds, and it takes no show={…}: lazy goes on a component taking show, or wrap the children in <ui.Lazy when={…}>", el.tag)
		return t
	}
	when, ok := w.showWhen(show, "<"+el.tag+" show>")
	if !ok || u.bad {
		return t
	}
	n := &hostir.Lazy{When: when, Tree: t, Each: u.each, Bare: true}
	if u.loading != nil && hasContent(u.loading.kids) {
		lb := &irBuilder{}
		w.nodes(lb, u.loading.kids, false)
		lt := lb.tree()
		n.Loading = &lt
	}
	var b irBuilder
	b.dyn(n)
	return b.tree()
}

// firstSignal is the name of the first signal x reads.
func firstSignal(x *hostir.Expr) string {
	if x.Sig != nil {
		return x.Sig[0]
	}
	for i := range x.Args {
		if n := firstSignal(&x.Args[i]); n != "" {
			return n
		}
	}
	return ""
}
