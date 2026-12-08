package hostir

import "encoding/json"

// Icon is a built-in icon, between tags, rendered by ui.Icon(Name, Class):
// the kit's markup, whatever it comes to be.
//
//	{"t": "icon", "name": "x"}
type Icon struct {
	Name  string `json:"name"`
	Class string `json:"class,omitempty"`
}

func (*Icon) irNode() {}

type iconN Icon

func (n *Icon) MarshalJSON() ([]byte, error) { return marshalTagged("icon", (*iconN)(n)) }

func decodeIcon(b json.RawMessage) (Node, error) {
	x := &Icon{}
	if err := json.Unmarshal(b, (*iconN)(x)); err != nil {
		return nil, err
	}
	return x, nil
}
