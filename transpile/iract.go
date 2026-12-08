package transpile

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"slices"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Actions in a host build (docs/design/host-engine.md, "Actions"): a
// component prop that takes what an event does, as full vuka's ui.Action
// and ui.JSChain. A tag sets it with an event, a chain of browser commands
// or signal statements, under the prop's name or an on… attribute named
// like it; the component forwards it with onClick={OnClick}.
//
//	<Chip label="Manage" onClick={manage = !manage}/>      OnClick vuka.Action
//	<DeleteModal func={Delete(p.ID)}/>                      Func vuka.Action

// actionSet is the action props of a build's components: by component
// name, each prop by its lower-cased name.
type actionSet map[string]map[string]string

// hostActions are the action props the components declare.
func hostActions(components []HostTemplate) actionSet {
	var out actionSet
	for _, c := range components {
		for _, p := range c.Params {
			if p.Type != "action" && p.Type != "any" {
				continue
			}
			if out == nil {
				out = actionSet{}
			}
			name := HostComponentName(c.Name)
			if out[name] == nil {
				out[name] = map[string]string{}
			}
			key := strings.ToLower(p.Name)
			if p.Type == "any" {
				key = "?" + key // an any prop takes an event only when the tag gives one
			}
			out[name][key] = p.Name
		}
	}
	return out
}

// actionOf is the action prop of the component the tag names that the
// attribute name sets, in any case.
func (w *irWriter) actionOf(tag, attr string, a *jsxAttr) (string, bool) {
	if len(w.actions) == 0 {
		return "", false
	}
	name := tag
	if !strings.Contains(name, ".") {
		name = w.pkg + "." + name
	}
	if field, ok := w.actions[name][strings.ToLower(attr)]; ok {
		return field, true
	}
	if field, ok := w.actions[name]["?"+strings.ToLower(attr)]; ok && w.eventLike(a) {
		return field, true
	}
	return "", false
}

// eventLike reports whether a's value is an event, not a value: statements,
// a chain of browser commands (ui.JS…), or a name that is no state field of
// the page, which an any prop takes as full vuka's takes a handler.
func (w *irWriter) eventLike(a *jsxAttr) bool {
	if a.kind != 'e' {
		return false
	}
	if a.stmts {
		return true
	}
	x, err := parser.ParseExpr(w.text(a.expr))
	if err != nil {
		return false
	}
	x = ast.Unparen(x)
	switch x := x.(type) {
	case *ast.CallExpr:
		if id, ident := x.Fun.(*ast.Ident); ident {
			return !w.methods[id.Name] && !isLen(x) && !isRouteCall(x)
		}
		return isUI(x, "JS") || w.isJSChainCall(x)
	case *ast.SelectorExpr:
		return isUI(x, "JS")
	case *ast.Ident:
		return w.hctx != nil && w.hctx.state != nil && !w.hctx.state[x.Name] && !slices.Contains(w.loops, x.Name) && w.ownAnyOrAction(x.Name) == nil
	}
	return false
}

func (w *irWriter) ownAnyOrAction(name string) hostir.Path {
	if p, ok := w.typed[name]; ok && (p.Type == "any" || p.Type == "action") {
		return hostir.Path{name}
	}
	return nil
}

// isJSChainCall reports whether c is a call chain rooted at ui.JS.
func (w *irWriter) isJSChainCall(c *ast.CallExpr) bool {
	var root ast.Expr = c
	for {
		switch n := root.(type) {
		case *ast.CallExpr:
			root = n.Fun
		case *ast.SelectorExpr:
			if isUI(n, "JS") {
				return true
			}
			root = n.X
		default:
			return false
		}
	}
}

// ownAction is the action prop of the component being compiled that name
// names.
func (w *irWriter) ownAction(name string) (hostir.Path, bool) {
	if p, ok := w.typed[name]; ok && p.Type == "action" {
		return hostir.Path{name}, true
	}
	return nil, false
}

// takeAction writes a's value as the argument of the action prop it names:
// the event, written as it is on an element, which the component forwards;
// or, for the name of one of the caller's own action props, that action.
// It reports whether a was an action's.
func (w *irWriter) takeAction(c *irCall, a *jsxAttr) bool {
	if a.pass {
		return false
	}
	field, ok := w.actionOf(c.tag, a.name, a)
	if !ok {
		return false
	}
	if c.attrs[field] != nil {
		w.errs.add("E0366", w.f.at(a.off), "<%s> takes %s twice", c.tag, field)
		return true
	}
	if a.kind != 'e' {
		w.unsupported(a.off, "an action prop without an event, "+a.name+",", "give it what it does: "+a.name+"={Save()} or "+a.name+"={open = !open}")
		return true
	}
	c.attrs[field] = a
	if !a.stmts {
		if x, err := parser.ParseExpr(w.text(a.expr)); err == nil {
			if id, ok := ast.Unparen(x).(*ast.Ident); ok {
				if _, own := w.ownAction(id.Name); own {
					if op, good := w.exprOperand(a.expr, "an action"); good {
						c.node.Args[field] = op
					}
					return true
				}
			}
		}
	}
	b := &irBuilder{}
	ev := *a
	ev.name = "onClick"
	w.event(b, &ev, "onclick", false)
	t := b.tree()
	c.node.Args[field] = hostir.Expression(hostir.Expr{Slot: &hostir.SlotArg{Tree: t, Act: true}})
	c.slotSet[field] = true
	return true
}

// htmlExpr reports whether x is markup the template trusts, which a prop of
// markup may take: a string literal, a state field read whole, a
// concatenation of those, or a call of one of the template's own methods
// that returns vuka.HTML. The engine checks the fields' kinds again.
func (w *irWriter) htmlExpr(x hostir.Expr) bool {
	switch {
	case x.Call != nil:
		return x.Call.Self && x.Call.On == "" && len(x.Call.Then) == 0 && w != nil && w.htmlMethods[x.Call.Name]
	case x.Op == "+" && len(x.Args) > 0:
		for _, a := range x.Args {
			if !w.htmlExpr(a) {
				return false
			}
		}
		return true
	case x.Op != "" || x.Slot != nil || x.Link != nil || x.Sig != nil:
		return false
	case x.P != nil:
		return len(x.P) == 1
	}
	var s string
	return json.Unmarshal(x.Lit, &s) == nil
}

func nameList(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
