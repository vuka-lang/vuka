package stateui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
	"strings"
)

// Server marks a server function (@ui.Server): the compiler reads it.
type Server struct{}

var servers = map[string][]string{}

// RegisterServer records a server function and its inputs' names.
func RegisterServer(fn any, names ...string) {
	servers[runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name()] = names
}

// ServerAction is a form's action posting to a server function.
func ServerAction(fn any) Node { return Child("") }

// Target is the element a command acts on.
type Target string

// This is the element the event is on.
const This Target = ""

// Ref is the element with ref name.
func Ref(name string) Target { return Target("ref:" + name) }

// ValueCondition is an element's value, read when the event fires.
type ValueCondition struct{}

// Condition is an element's read, made when the event fires.
type Condition struct{ What string }

func (ValueCondition) MarshalJSON() ([]byte, error) { return []byte(`{"$read":"value"}`), nil }
func (r Condition) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"$read": r.What})
}

func (Target) Value() ValueCondition      { return ValueCondition{} }
func (Target) Checked() Condition         { return Condition{"checked"} }
func (Target) Attr(name string) Condition { return Condition{"attr " + name} }
func (c Commands) On(t Target) CommandsOn { return CommandsOn{c} }

// CommandsOn is a chain of commands on a target.
type CommandsOn struct{ c Commands }

func (o CommandsOn) Optimistic(fx ...Effect) CommandsOn { return CommandsOn{o.c.Optimistic(fx...)} }

// Effect is an optimistic change of a client component's props.
type Effect struct {
	op   string
	path []any
	val  any
	has  bool
}

// PropPath is a path into a client component's props.
type PropPath struct{ steps []any }

// ItemStep names a list's item by its key.
type ItemStep struct {
	path []string
	val  any
}

func Prop(name string, steps ...any) PropPath { return PropPath{append([]any{name}, steps...)} }
func Item(field string, v any) ItemStep       { return ItemStep{[]string{field}, v} }
func ItemAt(path []string, v any) ItemStep    { return ItemStep{path, v} }
func Drop[T any](T)                           {}

func (s ItemStep) MarshalJSON() ([]byte, error) {
	var k any = s.path
	if len(s.path) == 1 {
		k = s.path[0]
	}
	return json.Marshal(map[string]any{"k": k, "v": s.val})
}

func (p PropPath) Set(v any) Effect     { return Effect{"set", p.steps, v, true} }
func (p PropPath) Add(n float64) Effect { return Effect{"add", p.steps, n, true} }
func (p PropPath) AddOf(n any) Effect   { return Effect{"add", p.steps, n, true} }
func (p PropPath) Toggle() Effect       { return Effect{op: "toggle", path: p.steps} }
func (p PropPath) Append(v any) Effect  { return Effect{"append", p.steps, v, true} }
func (p PropPath) Prepend(v any) Effect { return Effect{"prepend", p.steps, v, true} }
func (p PropPath) Remove() Effect       { return Effect{op: "remove", path: p.steps} }
func (e Effect) MarshalJSON() ([]byte, error) {
	out := []any{e.op, e.path}
	if e.has {
		out = append(out, e.val)
	}
	return json.Marshal(out)
}

// Optimistic makes the chain's writes predictions, and declares effects.
func (c Commands) Optimistic(fx ...Effect) Commands {
	if len(fx) == 0 {
		return c.add("optimistic")
	}
	return c.add("optimistic " + effectsJSON(fx))
}

// GenEffects is the effects-only step uigen.Effects writes.
func (c Commands) GenEffects(src string, fx []Effect) Commands {
	return c.add(fmt.Sprintf("effects %s %s", src, effectsJSON(fx)))
}

func effectsJSON(fx []Effect) string {
	b, err := json.Marshal(fx)
	if err != nil {
		return "!" + err.Error()
	}
	return strings.ReplaceAll(string(b), `"`, "'")
}
