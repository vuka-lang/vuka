package transpile

import (
	"slices"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Template variables of a host build (docs/design/host-engine.md, "Context
// processors"): names every template reads with no declaration, whose
// values a host's context processors compute — {site.title} — and the
// engine's built-ins, {request.path}. The compiler is told them
// (HostContext): a read whose root no loop around it binds and no field of
// the page's state names is a read of one. It compiles to the path it is,
// as the engine resolves a path's root the same way, innermost first; what
// the compiler adds is the checking. A member the variable doesn't give is
// E0379, a name that is no field and no variable E0380 (when the page's
// fields are known), each with the nearest name. In a component's template
// a variable is never a param: a caller doesn't pass it.

// HostContext is what a host build's templates may read beyond their own
// state: the app's template variables, as the manifest's "context" lists
// them, and the built-ins (hostir.Builtins). State gives a page's fields
// by its file name, when known: a page's field named like a variable wins
// the read, and a name that is neither is E0380. A page State doesn't
// name reads its other names as fields, unchecked.
type HostContext struct {
	Vars  []hostir.ContextVar
	State map[string][]string
}

// hostContext is a HostContext as one template reads it.
type hostContext struct {
	vars  map[string]hostir.ContextVar
	state map[string]bool // the page's fields; nil: not known
}

func newHostContext(c *HostContext) (*hostContext, error) {
	if c == nil {
		return nil, nil
	}
	if err := hostir.CheckContext(c.Vars); err != nil {
		return nil, err
	}
	hc := &hostContext{vars: map[string]hostir.ContextVar{}}
	for _, v := range hostir.Builtins {
		hc.vars[v.Name] = v
	}
	for _, v := range c.Vars {
		hc.vars[v.Name] = v
	}
	return hc, nil
}

// forPage is hc as the page name reads it: with its state, when c gives it.
func (hc *hostContext) forPage(c *HostContext, name string) *hostContext {
	if hc == nil {
		return nil
	}
	fields, ok := c.State[name]
	if !ok {
		return hc
	}
	out := &hostContext{vars: hc.vars, state: map[string]bool{}}
	for _, f := range fields {
		out.state[f] = true
	}
	return out
}

// EmitHostContext is EmitHost with the template variables ctx gives the
// build's templates: their reads checked, and none of them a component's
// param. A nil ctx is EmitHost: no variables. An invalid ctx (a variable
// named twice, or like a built-in) is an error of its own.
func EmitHostContext(pages, components []HostTemplate, ctx *HostContext) (*HostBuild, error) {
	hc, err := newHostContext(ctx)
	if err != nil {
		return nil, err
	}
	return emitHost(pages, components, ctx, hc, nil)
}

// EmitLayoutIRContext is EmitLayoutIR with the template variables ctx
// gives: a layout's read of one is checked, and its other reads are the
// wrapped page's state.
func EmitLayoutIRContext(name string, src []byte, ctx *HostContext) (*hostir.Tree, error) {
	hc, err := newHostContext(ctx)
	if err != nil {
		return nil, err
	}
	return emitLayout(name, src, hc)
}

// contextRead checks a read of p at off as a read of a template variable:
// done when its root names one, or, in a page whose fields are known, when
// it names nothing (E0380); ok when it reads what is there.
func (w *irWriter) contextRead(off int, p hostir.Path) (done, ok bool) {
	hc := w.hctx
	if hc == nil || slices.Contains(w.loops, p[0]) || hc.state[p[0]] {
		return false, true
	}
	v, isVar := hc.vars[p[0]]
	if !isVar {
		if hc.state == nil || w.comp || w.layout {
			return false, true
		}
		w.unknownName(off, p)
		return true, false
	}
	if len(p) == 1 {
		return true, true
	}
	switch {
	case v.Scalar:
		w.errs.add("E0379", w.f.at(off), "%s: the template variable %s is a value with no members", strings.Join(p, "."), v.Name).
			Help = "read the variable itself: {" + v.Name + "}"
		return true, false
	case v.Fields != nil && !slices.Contains(v.Fields, p[1]):
		e := w.errs.add("E0379", w.f.at(off), "%s: the template variable %s has no field %s (its fields: %s)", strings.Join(p, "."), v.Name, p[1], varFieldList(v.Fields))
		if near := closestName(p[1], v.Fields); near != "" {
			e.Suggest = v.Name + "." + near
		} else {
			e.Help = "read one of its fields, or have the processor giving " + v.Name + " return the field " + p[1]
		}
		return true, false
	}
	return true, true
}

// unknownName reports a page's read of a name that is no field of its
// state and no template variable: E0380, with the nearest of either.
func (w *irWriter) unknownName(off int, p hostir.Path) {
	hc := w.hctx
	var names []string
	for n := range hc.state {
		names = append(names, n)
	}
	for n := range hc.vars {
		names = append(names, n)
	}
	sort.Strings(names)
	e := w.errs.add("E0380", w.f.at(off), "%s: %s is no field of the page's state and no template variable", strings.Join(p, "."), p[0])
	if near := closestName(p[0], names); near != "" {
		e.Suggest = near
		return
	}
	e.Help = "declare the field on the page, or a context processor giving " + p[0]
}

func varFieldList(fs []string) string {
	if len(fs) == 0 {
		return "none"
	}
	s := slices.Clone(fs)
	sort.Strings(s)
	return strings.Join(s, ", ")
}
