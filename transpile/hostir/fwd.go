package hostir

import (
	"encoding/json"
	"fmt"
)

// Fallthrough and asChild (docs/design/host-engine.md, "Fallthrough and
// asChild"): what a component's tag passes on to the component's forward
// element, and the element a tag's asChild gives it.

// FwdAttr is one attribute, or one passed-on attribute of a tag: its name
// as HTML writes it, and either X, a value the engine writes as a Go
// component writes an attribute set to it (null leaves it out, true
// writes the name alone), Parts, the text of a value with holes, or Tree, the attribute text the markup writes
// (an event, a binding, a ref, a value with holes).
//
// On a tag Omit is name?={v}: the attribute is left out when X is zero.
// On an element, Or marks an attribute written as text or bare, which a
// caller setting the same one replaces, and Class the element's class
// attribute, which the caller's classes merge into.
type FwdAttr struct {
	Name  string    `json:"name"`
	X     *Operand  `json:"x,omitempty"`
	Parts []Operand `json:"parts,omitempty"`
	Tree  *Tree     `json:"tree,omitempty"`
	Omit  bool      `json:"omit,omitempty"`
	Or    bool      `json:"or,omitempty"`
	Class bool      `json:"class,omitempty"`
}

// FwdEl is a component's forward element: where its tag's passed-on
// attributes land, and what an asChild child takes the place of. The
// engine writes its start tag as Go's renderer does, the caller's
// attributes first, then the element's own (Attrs), its content Kids. All
// says the element writes no class of its own: the caller's class is
// written with its attributes.
//
//	{"t": "fwdel", "tag": "div", "attrs": [{"name": "class", "class": true, "tree": <tree>}], "all": false, "kids": <tree>}
type FwdEl struct {
	Tag   string    `json:"tag"`
	Void  bool      `json:"void,omitempty"`
	All   bool      `json:"all,omitempty"`
	Attrs []FwdAttr `json:"attrs"`
	Kids  *Tree     `json:"kids"`
}

// FwdChild is the element a tag's asChild makes the component's forward
// element: its tag, attributes and content, written in the caller's scope.
type FwdChild struct {
	Tag   string    `json:"tag"`
	Void  bool      `json:"void,omitempty"`
	Attrs []FwdAttr `json:"attrs"`
	Kids  *Tree     `json:"kids"`
}

// Spread is {Attrs...} on an element: the attributes a tag passed on to a
// component that declares Attrs, written after the element's tag name Tag,
// in the order the tag wrote them.
//
//	{"t": "spread", "p": ["Attrs"], "tag": "input"}
type Spread struct {
	P   Path   `json:"p"`
	Tag string `json:"tag"`
	// Mode is "attrs" or "all" for a spread written Fallthrough.Attrs()
	// or Fallthrough.All(); else the attributes as they were passed.
	Mode string `json:"mode,omitempty"`
}

func (*FwdEl) irNode()  {}
func (*Spread) irNode() {}

type spread Spread

func (n *Spread) MarshalJSON() ([]byte, error) { return marshalTagged("spread", (*spread)(n)) }

type fwdEl FwdEl

func (n *FwdEl) MarshalJSON() ([]byte, error) {
	c := *n
	if c.Attrs == nil {
		c.Attrs = []FwdAttr{}
	}
	return marshalTagged("fwdel", (*fwdEl)(&c))
}

// decodeFwdNode decodes the nodes of this file; ok false for another type.
func decodeFwdNode(t string, b json.RawMessage) (Node, bool, error) {
	if t == "spread" {
		x := &Spread{}
		if err := json.Unmarshal(b, (*spread)(x)); err != nil {
			return nil, true, err
		}
		if len(x.P) == 0 || x.Tag == "" {
			return nil, true, fmt.Errorf("hostir: a spread names its path and its element")
		}
		return x, true, nil
	}
	if t != "fwdel" {
		return nil, false, nil
	}
	x := &FwdEl{}
	if err := json.Unmarshal(b, (*fwdEl)(x)); err != nil {
		return nil, true, err
	}
	if x.Tag == "" {
		return nil, true, fmt.Errorf("hostir: a fwdel names its tag")
	}
	return x, true, nil
}
