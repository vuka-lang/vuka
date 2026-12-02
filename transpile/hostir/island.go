package hostir

import (
	"encoding/json"
	"fmt"
)

// Island places an island: a browser component of the host build's
// islands directory (islands/Counter.ts is Counter), which the browser
// runtime mounts where the engine renders its host element, as it mounts
// a Go page's.
//
//	{"t": "island", "name": "Counter", "client": "load", "props": {"count": {"p": ["count"]}},
//	 "events": {"onBook": "Book"}, "once": false, "fallback": <tree-or-null>, "children": <tree-or-null>}
//
// Client is its hydration strategy: load, idle, visible, media or only;
// Arg the visible strategy's root margin or the media strategy's query,
// "" without one. Props are its props by name, each a path the engine
// reads at render or a literal; Events its function props by name, each
// an event of the live component rendering it, which a call of the
// function in the browser sends with the call's first argument. Once
// keeps the first render's props: without it, a re-render whose props
// changed updates the mounted component, never remounting it. Fallback
// shows until the component mounts, and Children is the component's own
// content, its slot; both are trees in the scope of the markup placing
// it, nil (null) without one.
type Island struct {
	Name     string             `json:"name"`
	Client   string             `json:"client"`
	Arg      string             `json:"arg,omitempty"`
	Props    map[string]Operand `json:"props"`
	Events   map[string]string  `json:"events,omitempty"`
	Once     bool               `json:"once,omitempty"`
	Fallback *Tree              `json:"fallback"`
	Children *Tree              `json:"children"`
}

// Strategies are an island's hydration strategies.
var Strategies = []string{"load", "idle", "visible", "media", "only"}

func (*Island) irNode() {}

type island Island

func (n *Island) MarshalJSON() ([]byte, error) {
	if n.Props == nil {
		c := *n
		c.Props = map[string]Operand{}
		return marshalTagged("island", (*island)(&c))
	}
	return marshalTagged("island", (*island)(n))
}

func decodeIsland(b json.RawMessage) (Node, error) {
	x := &Island{}
	if err := json.Unmarshal(b, (*island)(x)); err != nil {
		return nil, err
	}
	if x.Name == "" || x.Client == "" {
		return nil, fmt.Errorf("hostir: an island names its component and its strategy")
	}
	if x.Props == nil {
		x.Props = map[string]Operand{}
	}
	return x, nil
}
