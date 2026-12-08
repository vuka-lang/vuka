package hostir

import (
	"encoding/json"
	"fmt"
)

// The ui kit on host pages: a <ui.Button …> tag compiles to a Kit node,
// which the engine renders with the kit's own Go component.
//
//	{"t":"kit", "component":"ui.Button", "props":{"variant":{"lit":"primary"}, "on":{"event":"save"}}, "children":<tree-or-null>}
//
// The props a component takes are the kit's schema (KitSchema), which the
// ui module generates from the kit's Go types and the vuka CLI links.

// Kit is a kit component where it renders: its props by name, the
// attributes it forwards (a component with a Fallthrough), and the content
// between its tags, a tree in the caller's scope.
type Kit struct {
	Component string              `json:"component"`
	Props     map[string]KitValue `json:"props"`
	Attrs     []KitAttr           `json:"attrs,omitempty"`
	Children  *Tree               `json:"children,omitempty"`
}

// KitValue is a prop's value, one of: a value-or-literal (Op); an event of
// the page's (Event, with the Args a call binds), which the component
// calls; markup (Tree, Let naming the value a func slot passes it); a
// repeated slot's elements (Items); a built-in icon, a node prop's
// ui.Icon(name, class) (Icon, IconClass).
type KitValue struct {
	Op              *Operand
	Event           string
	Args            []Operand
	Tree            *Tree
	Let             string
	Items           []KitItem
	Ops             []Op // a chain prop: the command list
	Icon, IconClass string
}

// KitItem is a repeated slot's element (<slot:column>): its props, and its
// content, which fills the element's content prop.
type KitItem struct {
	Props map[string]KitValue `json:"props,omitempty"`
	Tree  *Tree               `json:"tree,omitempty"`
	Let   string              `json:"let,omitempty"`
}

// KitAttr is an attribute a component forwards to its root.
type KitAttr struct {
	Name  string  `json:"name"`
	Value Operand `json:"value"`
}

func (*Kit) irNode() {}

type kitNode Kit

func (n *Kit) MarshalJSON() ([]byte, error) {
	if n.Props == nil {
		c := *n
		c.Props = map[string]KitValue{}
		return marshalTagged("kit", (*kitNode)(&c))
	}
	return marshalTagged("kit", (*kitNode)(n))
}

func (v KitValue) MarshalJSON() ([]byte, error) {
	switch {
	case v.Op != nil:
		return encode(*v.Op)
	case v.Icon != "":
		return encode(struct {
			Icon  string `json:"icon"`
			Class string `json:"class,omitempty"`
		}{v.Icon, v.IconClass})
	case v.Event != "":
		return encode(struct {
			Event string    `json:"event"`
			Args  []Operand `json:"args,omitempty"`
		}{v.Event, v.Args})
	case v.Ops != nil:
		return encode(struct {
			Ops []Op `json:"ops"`
		}{v.Ops})
	case v.Tree != nil:
		return encode(struct {
			Tree *Tree  `json:"tree"`
			Let  string `json:"let,omitempty"`
		}{v.Tree, v.Let})
	}
	items := v.Items
	if items == nil {
		items = []KitItem{}
	}
	return encode(struct {
		Items []KitItem `json:"items"`
	}{items})
}

func (v *KitValue) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	switch {
	case m["p"] != nil || m["lit"] != nil:
		var o Operand
		if err := json.Unmarshal(b, &o); err != nil {
			return err
		}
		*v = KitValue{Op: &o}
	case m["icon"] != nil:
		var x struct {
			Icon  string `json:"icon"`
			Class string `json:"class"`
		}
		if err := json.Unmarshal(b, &x); err != nil {
			return err
		}
		*v = KitValue{Icon: x.Icon, IconClass: x.Class}
	case m["event"] != nil:
		var x struct {
			Event string    `json:"event"`
			Args  []Operand `json:"args"`
		}
		if err := json.Unmarshal(b, &x); err != nil {
			return err
		}
		*v = KitValue{Event: x.Event, Args: x.Args}
	case m["ops"] != nil:
		var x struct {
			Ops []Op `json:"ops"`
		}
		if err := json.Unmarshal(b, &x); err != nil {
			return err
		}
		*v = KitValue{Ops: x.Ops}
	case m["tree"] != nil:
		var x struct {
			Tree *Tree  `json:"tree"`
			Let  string `json:"let"`
		}
		if err := json.Unmarshal(b, &x); err != nil {
			return err
		}
		*v = KitValue{Tree: x.Tree, Let: x.Let}
	case m["items"] != nil:
		var x struct {
			Items []KitItem `json:"items"`
		}
		if err := json.Unmarshal(b, &x); err != nil {
			return err
		}
		*v = KitValue{Items: x.Items}
	default:
		return fmt.Errorf("hostir: a kit prop's value is {\"p\"}, {\"lit\"}, {\"event\"}, {\"tree\"} or {\"items\"}")
	}
	return nil
}

func decodeKit(b json.RawMessage) (Node, error) {
	x := &Kit{}
	if err := json.Unmarshal(b, (*kitNode)(x)); err != nil {
		return nil, err
	}
	if x.Component == "" {
		return nil, fmt.Errorf("hostir: a kit node names its component")
	}
	if x.Props == nil {
		x.Props = map[string]KitValue{}
	}
	return x, nil
}

// KitSchema is the ui kit's schema, as the ui module generates it
// (live/host/kitschema.json): the components a host page renders, each
// prop with its kind.
type KitSchema struct {
	V          int             `json:"v"`
	Components []*KitComponent `json:"components"`
	// Unavailable are the kit's components a host page can't render, by
	// tag, with why.
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

// KitComponent is a kit component: its tag's name (ui.Button), whether it
// takes content between its tags, whether it forwards attributes it has
// no prop for, and its props.
type KitComponent struct {
	Name        string     `json:"name"`
	Children    bool       `json:"children"`
	Fallthrough bool       `json:"fallthrough,omitempty"`
	Props       []*KitProp `json:"props"`
}

// A prop's kind: how a tag sets it.
const (
	KitString = "string" // a string
	KitBool   = "bool"
	KitInt    = "int"
	KitFloat  = "float"
	KitEnum   = "enum"  // a string, one of Values: the Go type's constants
	KitNode   = "node"  // text, or markup by a <slot:name>
	KitEvent  = "event" // an event of the page's
	KitChain  = "chain" // a ui.JS chain, as its command list
	KitSlot   = "slot"  // markup by a <slot:name let={x}>, given a value
	KitSlots  = "slots" // a repeated slot: one <slot:Slot> per element
	KitAny    = "any"   // any JSON value
	KitList   = "list"  // a JSON list
	KitObject = "object"
	KitGo     = "go" // a Go value (a func, a Go struct): not on a host page
)

// KitProp is a prop: the attribute naming it, the Go field it sets, and
// its kind. An enum's Values are its constants' values, Consts their
// names; a repeated slot's Slot is its tag's name (<slot:column> for
// Columns), Props its element's props and Content the one its content
// fills.
type KitProp struct {
	Name     string     `json:"name"`
	Field    string     `json:"field"`
	Kind     string     `json:"kind"`
	Type     string     `json:"type,omitempty"`
	Values   []string   `json:"values,omitempty"`
	Consts   []string   `json:"consts,omitempty"`
	Required bool       `json:"required,omitempty"`
	Slot     string     `json:"slot,omitempty"`
	Content  string     `json:"content,omitempty"`
	Props    []*KitProp `json:"props,omitempty"`
}

// DecodeKitSchema reads a kit schema.
func DecodeKitSchema(b []byte) (*KitSchema, error) {
	var s KitSchema
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("hostir: the kit schema: %w", err)
	}
	if s.V != 1 {
		return nil, fmt.Errorf("hostir: the kit schema is version %d; this compiler reads version 1", s.V)
	}
	return &s, nil
}

// Component is the kit component named name; nil when there is none.
func (s *KitSchema) Component(name string) *KitComponent {
	if s == nil {
		return nil
	}
	for _, c := range s.Components {
		if c.Name == name {
			return c
		}
	}
	return nil
}
