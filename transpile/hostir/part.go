package hostir

import "encoding/json"

// Part is a slow piece of a document, what <ui.Part method="Stats" as="stats">
// compiles to: the host's Method, called as a computed method is, its value
// bound to As in Then; Fallback shows until it returns and Error when it
// fails. A document sends it streamed into the first response; a live page
// runs the method as it renders.
type Part struct {
	Method   string `json:"method"`
	As       string `json:"as"`
	Then     Tree   `json:"then"`
	Fallback *Tree  `json:"fallback"`
	Error    *Tree  `json:"error"`
}

func (*Part) irNode() {}

type part Part

func (n *Part) MarshalJSON() ([]byte, error) { return marshalTagged("part", (*part)(n)) }

func decodePart(b json.RawMessage) (Node, error) {
	x := &Part{}
	if err := json.Unmarshal(b, (*part)(x)); err != nil {
		return nil, err
	}
	return x, nil
}
