package hostir

import "encoding/json"

// Let binds a name where it stands, as a Go statement in markup does:
// x := expr (Set false) binds a new x for the rest of the enclosing tree,
// x = expr (Set true) changes the x already bound, whichever tree binds it.
// Paths starting with Name read it, as a loop's item. It renders nothing.
//
//	{"t": "let", "name": "n", "x": {"op": "len", "args": [{"p": ["orders"]}]}}
type Let struct {
	Name string `json:"name"`
	X    Expr   `json:"x"`
	Set  bool   `json:"set,omitempty"`
}

func (*Let) irNode() {}

type letN Let

func (n *Let) MarshalJSON() ([]byte, error) { return marshalTagged("let", (*letN)(n)) }

func decodeLet(b json.RawMessage) (Node, error) {
	x := &Let{}
	if err := json.Unmarshal(b, (*letN)(x)); err != nil {
		return nil, err
	}
	return x, nil
}

func init() {
	RegisterDeps(&Let{}, opaque)
}
