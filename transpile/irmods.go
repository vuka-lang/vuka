package transpile

import (
	"slices"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// An event attribute's modifiers in a host build (docs/ui/events.md
// "Modifiers"): .prevent .stop .once .optimistic .debounce .throttle and
// the key filters, steps of the browser's chain before the handler, in the
// order the Go backend writes them whatever order they are written in: the
// key filter, prevent, stop, once, optimistic, then the pace.
//
//	<input onInput.debounce.300ms={Search(this.value)}/>
//
// is the js node [["debounce",{"ms":300}],["push",{"event":"Search","args":[{"$read":…}]}]].

func init() { onAttr(eventModsHook) }

// modSteps are the modifiers as a chain's first ops.
func modSteps(m *eventMods) []hostir.Op {
	var ops []hostir.Op
	if len(m.keys) > 0 {
		ops = append(ops, hostir.NewOp("key", "keys", m.keys))
	}
	for _, s := range []struct {
		on   bool
		name string
	}{{m.prevent, "prevent"}, {m.stop, "stop"}, {m.once, "once"}, {m.optimistic, "optimistic"}} {
		if s.on {
			ops = append(ops, hostir.NewOp(s.name))
		}
	}
	if m.pace != "" {
		ops = append(ops, hostir.NewOp(m.pace, "ms", m.dur.Milliseconds()))
	}
	return ops
}

func eventModsHook(w *irWriter, b *irBuilder, el *jsxElem, a *jsxAttr) bool {
	if a.pass || a.emods == nil || el.comp != nil || !isEvent(a.name) {
		return false
	}
	plain := *a
	plain.emods = nil
	name := htmlName(a.name)
	sb := &irBuilder{}
	n0 := len(*w.errs)
	w.event(sb, &plain, name, el.tag == "form")
	if len(*w.errs) > n0 {
		return true
	}
	if len(sb.d) != 1 || sb.cur.Len() > 0 || len(sb.s) != 1 || sb.s[0] != "" {
		w.unsupported(a.off, "an event modifier on "+w.writtenName(a), "")
		return true
	}
	on := strings.ToLower(a.name[2:])
	var ops []hostir.Op
	switch n := sb.d[0].(type) {
	case *hostir.JS:
		ops = n.Ops
	case *hostir.Send:
		args := make([]any, len(n.Args))
		for i, o := range n.Args {
			args[i] = modPushArg(o)
		}
		kv := []any{"event", n.Event}
		if len(args) > 0 {
			kv = append(kv, "args", args)
		}
		ops = []hostir.Op{hostir.NewOp("push", kv...)}
	default:
		w.unsupported(a.off, "an event modifier on a form's bare submit, "+w.writtenName(a)+",", "call the event: "+a.name+"={Save()}")
		return true
	}
	if a.emods.optimistic && !slices.ContainsFunc(ops, func(o hostir.Op) bool { return strings.HasPrefix(o.Name, "state_") }) {
		e := w.errs.add("E0173", w.f.at(a.off), "%s.optimistic predicts the signals the chain writes before a push, and %s writes none", a.name, a.name)
		e.Help = "write the signal first, then call the event: " + a.name + ".optimistic={liked = !liked; Like(id)}"
		return true
	}
	b.dyn(&hostir.JS{On: on, Ops: append(modSteps(a.emods), ops...)})
	return true
}

// modPushArg is an operand as a push's argument: an element read as the
// runtime's {"$read": …}, else the operand.
func modPushArg(o hostir.Operand) any {
	if o.El != nil {
		switch {
		case o.El.Value:
			return map[string]any{"$read": map[string]any{"value": true}}
		case o.El.Checked:
			return map[string]any{"$read": map[string]any{"checked": true}}
		}
		return map[string]any{"$read": map[string]any{"attr": o.El.Attr}}
	}
	return o
}
