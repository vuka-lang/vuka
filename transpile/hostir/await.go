package hostir

import "encoding/json"

// Await is a section of a live page showing deferred groups — what
// <ui.Await key="orders"> and <ui.Suspense> compile to: Fallback while any
// of the groups loads, Error once a loader failed (Let names the error's
// message inside it), Then once they all have loaded. Groups names the
// groups (an Await's key); Fields names deferred fields (a boundary's
// for={…}), which wait for their groups; with neither the engine waits for
// the groups of the deferred fields Then reads. Wait, Delay and MinShow are
// a boundary's timings in milliseconds; nil leaves the engine's default,
// and a Delay of 0 shows the fallback at once.
type Await struct {
	Groups   []string `json:"groups,omitempty"`
	Fields   []string `json:"fields,omitempty"`
	Then     Tree     `json:"then"`
	Fallback *Tree    `json:"fallback"`
	Error    *Tree    `json:"error"`
	Let      string   `json:"let,omitempty"`
	Wait     *int64   `json:"wait,omitempty"`
	Delay    *int64   `json:"delay,omitempty"`
	MinShow  *int64   `json:"minShow,omitempty"`
}

func (*Await) irNode() {}

type await Await

func (n *Await) MarshalJSON() ([]byte, error) { return marshalTagged("await", (*await)(n)) }

func decodeAwait(b json.RawMessage) (Node, error) {
	x := &Await{}
	if err := json.Unmarshal(b, (*await)(x)); err != nil {
		return nil, err
	}
	return x, nil
}
