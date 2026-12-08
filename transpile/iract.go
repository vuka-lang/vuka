package transpile

import (
	"go/ast"
	"go/parser"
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
			if p.Type != "action" {
				continue
			}
			if out == nil {
				out = actionSet{}
			}
			name := HostComponentName(c.Name)
			if out[name] == nil {
				out[name] = map[string]string{}
			}
			out[name][strings.ToLower(p.Name)] = p.Name
		}
	}
	return out
}

// actionOf is the action prop of the component the tag names that the
// attribute name sets, in any case.
func (w *irWriter) actionOf(tag, attr string) (string, bool) {
	if len(w.actions) == 0 {
		return "", false
	}
	name := tag
	if !strings.Contains(name, ".") {
		name = w.pkg + "." + name
	}
	field, ok := w.actions[name][strings.ToLower(attr)]
	return field, ok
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
	field, ok := w.actionOf(c.tag, a.name)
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
