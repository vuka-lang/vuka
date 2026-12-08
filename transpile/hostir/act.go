package hostir

// Act forwards the action a component's prop P holds to the element whose
// start tag it stands in, as the attribute of the DOM event On
// (docs/design/host-engine.md, "Actions"):
//
//	{"t": "act", "p": ["OnClick"], "on": "click"}
//
// The action is what the caller wrote on the component's tag: a slot
// argument with Act set, holding one Send or JS binding in the caller's
// scope. A prop the caller left out writes nothing.
type Act struct {
	P  Path   `json:"p"`
	On string `json:"on"`
}

func (*Act) irNode() {}

type act Act

func (n *Act) MarshalJSON() ([]byte, error) { return marshalTagged("act", (*act)(n)) }
