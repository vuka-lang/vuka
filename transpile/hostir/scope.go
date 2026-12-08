package hostir

// Scope is a component's mark on its root element, between the start
// tag's attributes: the name its browser script is found by
// (data-vk-s) and the signals of the component the script reaches by
// name, ctx.state(name) (data-vk-st).
//
//	{"t": "scope", "name": "ui.Dialog", "states": ["Show"]}
type Scope struct {
	Name   string   `json:"name"`
	States []string `json:"states,omitempty"`
}

func (*Scope) irNode() {}

type scopeN Scope

func (n *Scope) MarshalJSON() ([]byte, error) { return marshalTagged("scope", (*scopeN)(n)) }
