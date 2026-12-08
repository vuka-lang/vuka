package hostir

import (
	"encoding/json"
	"fmt"
)

// Component is a stateless template component of a host build: a template
// under the build's components directory, compiled to a tree whose paths
// read its params, and which renders the content its caller passes where
// its markup holds {children}.
//
//	{"name": "components.Card", "params": [{"name": "title", "kind": "any"}], "children": true, "ir": <tree>}
//
// Name is its package and its type name, as a tag names it from another
// package: components/order-row.vuka.html is components.OrderRow.
type Component struct {
	Name     string  `json:"name"`
	Params   []Param `json:"params"`
	Children bool    `json:"children"`
	// HTMLMethods are the component's own methods whose result is markup
	// it trusts, which a prop of markup may be given.
	HTMLMethods []string `json:"html_methods,omitempty"`
	IR          Tree     `json:"ir"`
}

// Param is a component's param: a name its template reads that no loop
// around the read binds, and its kind, from how the template reads it.
type Param struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// A param's kind: List when the template ranges over it, Object when it
// reads a member of it (card.title), Any otherwise.
const (
	KindAny = "any"
	// KindSignal is a signal of the caller's, handed on: the call's argument is
	// {"sig": […]} (ircall.go).
	KindSignal = "signal"
	KindObject = "object"
	KindList   = "list"
	// KindAttrs is a component's Attrs: the attributes its tag passes on,
	// which its markup spreads on an element ({Attrs...}).
	KindAttrs = "attrs"
	// KindSlot is a slot a caller fills (slot.go): a value of markup, or
	// null when the caller left it out.
	KindSlot = "slot"
	// KindHTML is markup its callers trust (a vuka.HTML prop): a call's
	// argument is a state field of kind html, read whole.
	KindHTML = "html"
)

// Call renders a component where it stands: its tree, executed against
// Args, each param's value read in the caller's scope; Children, the
// caller's content between the tags, rendered in the caller's scope where
// the component's tree holds a Children; nil (null) without content.
type Call struct {
	Component string             `json:"component"`
	Args      map[string]Operand `json:"args"`
	Children  *Tree              `json:"children"`
	// Key tells the instances of a live component's calls apart: a path
	// or a literal. Only a call of a live component has one.
	Key *Operand `json:"key,omitempty"`
	// Fwd are the attributes the tag passes on to the component's
	// forward element, in the order written; AsChild is the element the
	// tag gives it (fwd.go).
	Fwd     []FwdAttr `json:"fwd,omitempty"`
	FwdTag  string    `json:"fwdtag,omitempty"`
	AsChild *FwdChild `json:"aschild,omitempty"`
}

// Children is the place a component's tree renders its caller's content:
// {children} in its template.
type Children struct{}

func (*Call) irNode()     {}
func (*Children) irNode() {}

type call Call

func (n *Call) MarshalJSON() ([]byte, error) {
	if n.Args == nil {
		c := *n
		c.Args = map[string]Operand{}
		return marshalTagged("call", (*call)(&c))
	}
	return marshalTagged("call", (*call)(n))
}

func (n *Children) MarshalJSON() ([]byte, error) { return []byte(`{"t":"children"}`), nil }

// MarshalComponents is the components' JSON, indented by indent as
// Marshal's.
func MarshalComponents(cs []*Component, indent string) ([]byte, error) {
	if cs == nil {
		cs = []*Component{}
	}
	return marshalIndent(cs, indent)
}

// MarshalComponent is c's JSON, indented by indent as Marshal's.
func MarshalComponent(c *Component, indent string) ([]byte, error) {
	return marshalIndent(c, indent)
}

func decodeCall(b json.RawMessage) (Node, error) {
	x := &Call{}
	if err := json.Unmarshal(b, (*call)(x)); err != nil {
		return nil, err
	}
	if x.Component == "" {
		return nil, fmt.Errorf("hostir: a call names its component")
	}
	if x.Args == nil {
		x.Args = map[string]Operand{}
	}
	return x, nil
}
