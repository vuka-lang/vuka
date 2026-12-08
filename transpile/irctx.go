package transpile

import (
	"fmt"
	"go/token"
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
	for i, v := range c.Vars {
		if v.Name == hostir.CtxName {
			var errs ErrorList
			e := errs.add("E0394", token.Position{Filename: fmt.Sprintf("context[%d]", i)}, "a template variable named ctx: ctx is the engine's template built-in, the signed-in visitor (ctx.user, ctx.can(\"perm\")), so no processor takes its name")
			e.Help = "name the processor otherwise; templates read the signed-in user as ctx.user with no processor"
			return nil, errs
		}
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
	if p[0] == hostir.CtxName && !slices.Contains(w.loops, p[0]) {
		if hc == nil {
			hc = ctxOnly
		}
		if hc.state[p[0]] {
			return true, false // the page's field, E0394 (emitHost)
		}
		return true, w.ctxMember(off, p)
	}
	if hc == nil || slices.Contains(w.loops, p[0]) || hc.state[p[0]] {
		return false, true
	}
	v, isVar := hc.vars[p[0]]
	if isVar && v.Name == hostir.SharedName {
		e := w.errs.add("E0379", w.f.at(off), "%s: the app's shared data is read as ctx.shared, not by its own name", strings.Join(p, "."))
		e.Suggest = hostir.CtxName + "." + strings.Join(p, ".")
		return true, false
	}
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

// ctxOnly is the variables of a build told none: ctx alone, the name
// every host build reserves (hostir.CtxName).
var ctxOnly = func() *hostContext {
	v, _ := hostir.Builtin(hostir.CtxName)
	return &hostContext{vars: map[string]hostir.ContextVar{hostir.CtxName: v}}
}()

// ctxMember checks a read of the ctx built-in: ctx.user and its members,
// never ctx whole (its perms are the engine's) nor ctx.can without its
// call; another member is E0379, with the nearest.
func (w *irWriter) ctxMember(off int, p hostir.Path) bool {
	switch {
	case len(p) == 1:
		w.errs.add("E0379", w.f.at(off), "ctx: the template built-in ctx is read by its members, not whole").
			Help = "read the signed-in user, {ctx.user.name}, test a sign-in, if ctx.user { … }, or a perm, if ctx.can(\"orders.read\") { … }"
		return false
	case p[1] == "can":
		w.errs.add("E0379", w.f.at(off), "%s: ctx.can is a call, of one perm", strings.Join(p, ".")).
			Help = `test a perm: if ctx.can("orders.read") { … }`
		return false
	case p[1] == hostir.SharedName:
		return w.sharedRead(off, p)
	case p[1] != "user":
		e := w.errs.add("E0379", w.f.at(off), "%s: the template built-in ctx has no member %s (its members: user, shared, can(…))", strings.Join(p, "."), p[1])
		if w.isVariable(p[1]) {
			e.Help = p[1] + " is a template variable, read by its own name: ctx is the signed-in visitor alone"
			e.Suggest = strings.Join(p[1:], ".")
		} else if near := closestName(p[1], []string{"user", "shared", "can"}); near != "" {
			e.Suggest = "ctx." + near
		} else {
			e.Help = "read the signed-in user's record, ctx.user." + p[1] + ", or test a perm, ctx.can(\"…\")"
		}
		return false
	}
	return true
}

// sharedRead checks a read of ctx.shared: the host declared the shared
// data, and a member the read names is one of its fields, when it lists
// them.
func (w *irWriter) sharedRead(off int, p hostir.Path) bool {
	var v hostir.ContextVar
	declared := false
	if w.hctx != nil {
		v, declared = w.hctx.vars[hostir.SharedName]
	}
	if !declared {
		w.errs.add("E0379", w.f.at(off), "%s: the host declares no shared data", strings.Join(p, ".")).
			Help = "a host giving ctx.shared declares the template variable " + hostir.SharedName + " in its context"
		return false
	}
	if len(p) > 2 && v.Fields != nil && !slices.Contains(v.Fields, p[2]) {
		e := w.errs.add("E0379", w.f.at(off), "%s: the shared data has no field %s (its fields: %s)", strings.Join(p, "."), p[2], varFieldList(v.Fields))
		if near := closestName(p[2], v.Fields); near != "" {
			e.Suggest = "ctx.shared." + near
		}
		return false
	}
	for i := 3; i < len(p) && v.Members != nil; i++ {
		at := strings.Join(p[2:i], ".")
		names, typed := v.Members[at]
		if !typed || slices.Contains(names, p[i]) {
			continue
		}
		e := w.errs.add("E0379", w.f.at(off), "%s: ctx.shared.%s has no member %s (its members: %s)", strings.Join(p, "."), at, p[i], varFieldList(names))
		if near := closestName(p[i], names); near != "" {
			e.Suggest = "ctx.shared." + at + "." + near
		}
		return false
	}
	return true
}

// isVariable reports whether name is a template variable of the build
// other than ctx: one of the app's (as told) or a built-in.
func (w *irWriter) isVariable(name string) bool {
	if name == hostir.CtxName {
		return false
	}
	if w.hctx != nil {
		if _, ok := w.hctx.vars[name]; ok {
			return true
		}
	}
	_, ok := hostir.Builtin(name)
	return ok
}

// ctxMemberRead is how markup reads the ctx built-in's member name, a bare
// read of which is no name of the page's: the path p as a read under ctx
// (ctx.user.name), or the call ctx.can("…"); "" for a name that is no
// member of ctx.
func ctxMemberRead(p hostir.Path) string {
	switch p[0] {
	case "user":
		return hostir.CtxName + "." + strings.Join(p, ".")
	case hostir.SharedName:
		return hostir.CtxName + "." + strings.Join(p, ".")
	case hostir.CanOp:
		return hostir.CtxName + `.can("…")`
	}
	return ""
}

// ctxDeclared reports a declaration of the name ctx in a host build:
// E0394, the name being the engine's built-in.
func (w *irWriter) ctxDeclared(off int, what string) {
	e := w.errs.add("E0394", w.f.at(off), "%s: ctx is the engine's template built-in, the signed-in visitor (ctx.user, ctx.can(\"perm\")), so no state field, loop's item or template variable takes its name", what)
	e.Help = "name it otherwise; the signed-in user is ctx.user, its record's members ctx.user.name"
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
	near := closestName(p[0], names)
	if read := ctxMemberRead(p); read != "" {
		e.Help = "the signed-in visitor is the engine's built-in ctx, read with no processor: ctx.user, null when no one is signed in"
		if p[0] == hostir.CanOp {
			e.Help = "a perm is tested with the engine's built-in ctx, the signed-in visitor, read with no processor"
		}
		if near != "" {
			e.Help += "; or, for a name of the app's, " + near
		}
		e.Suggest = read
		return
	}
	if near != "" {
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
