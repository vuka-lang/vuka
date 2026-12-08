package hostir

// Slots (docs/design/host-engine.md, "Slots"): markup a caller writes
// inside a component's tag, handed to the component as a value. A call's
// argument that is a slot is the expression
//
//	{"slot": {"tree": <tree>, "let": ["t", "i"]}}
//
// the markup, which keeps the scope it is written in, and the names its
// content gives the values the component passes. A repeated slot is a list
// of objects (the operations list and object) holding an element's props
// and slots. The component's markup renders a slot with a CSlot.
type SlotArg struct {
	Tree Tree     `json:"tree"`
	Let  []string `json:"let,omitempty"`
	// Act: the tree is one event binding (a Send or a JS) a component's
	// act node forwards to an element, as the attribute of the DOM event
	// it names.
	Act bool `json:"act,omitempty"`
}

// CSlot renders the slot the path P reads, with Args the values its let
// names take, or Fallback (null for none) when the caller left it out:
//
//	{"t": "cslot", "p": ["Row"], "args": [{"p": ["r"]}], "fallback": null}
//
// The operation "has" over a path tells whether it was filled.
type CSlot struct {
	P        Path      `json:"p"`
	Args     []Operand `json:"args,omitempty"`
	Fallback *Tree     `json:"fallback"`
}

func (*CSlot) irNode() {}

type cslot CSlot

func (n *CSlot) MarshalJSON() ([]byte, error) { return marshalTagged("cslot", (*cslot)(n)) }
