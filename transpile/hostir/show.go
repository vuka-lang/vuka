package hostir

import "encoding/json"

// The forms of a Show (Show.As): the show= attribute's, and <ui.Show>'s.
const (
	ShowAttr = "attr"
	ShowEl   = "el"
)

// Showing, lazily rendering and forgetting (docs/design/host-engine.md,
// "Showing, laziness and forgetting").

// Show is the visibility of an element, between its start tag's
// attributes: the show= attribute (As "attr", the default) or <ui.Show>'s
// <vk-show> (As "el"). The browser shows the element while X holds, and
// follows the signals X reads; an X reading none is the server's, rendered
// hidden or not with no binding.
//
//	{"t": "show", "x": {"op": "!", "args": [{"sig": ["open"]}]}}
type Show struct {
	X  Expr   `json:"x"`
	As string `json:"as,omitempty"`
}

// Temporary is content the browser keeps and the server forgets
// (ui.Temporary): its tree is rendered and sent whole when Of is another
// value than at the last send, which the engine compares by content, and
// left as the browser has it otherwise.
//
//	{"t": "temporary", "of": {"p": ["rows"]}, "tree": {…}}
type Temporary struct {
	Of   Operand `json:"of"`
	Tree Tree    `json:"tree"`
}

// Lazy is a region rendered once the browser first shows it (ui.Lazy): the
// engine renders the empty region, busy, with Loading (the default
// placeholder when nil) in it, and the content when the browser asks. It
// shows while When holds. Each renders the content again each time the
// region shows, Seen waits for it to be near the viewport, Bare leaves
// showing and hiding to an element around it.
//
//	{"t": "lazy", "when": {"sig": ["open"]}, "tree": {…}, "loading": null}
type Lazy struct {
	When    Expr  `json:"when"`
	Tree    Tree  `json:"tree"`
	Loading *Tree `json:"loading"`
	Each    bool  `json:"each,omitempty"`
	Seen    bool  `json:"seen,omitempty"`
	Bare    bool  `json:"bare,omitempty"`
	// Init is attributes the region's element carries besides its own,
	// written last in its start tag: a tree of one binding.
	Init *Tree `json:"init,omitempty"`
}

// BindClass is an element's class attribute with class:name toggles
// reading signals, between its start tag's attributes: Parts is the class
// list as a Cat's (its toggles of the server's holding a condition), and On
// each name the browser toggles by an expression of signals. The engine
// writes the classes that hold at render and the binding the browser
// follows, which leaves the element's other classes be.
//
//	{"t": "bclass", "parts": [{"lit": "tab"}], "on": {"selected": {"op": "==", "args": […]}}}
type BindClass struct {
	Parts []Operand       `json:"parts"`
	On    map[string]Expr `json:"on"`
}

func (*BindClass) irNode() {}

type bindClassN BindClass

func (n *BindClass) MarshalJSON() ([]byte, error) { return marshalTagged("bclass", (*bindClassN)(n)) }

func (*Show) irNode()      {}
func (*Temporary) irNode() {}
func (*Lazy) irNode()      {}

type (
	showN      Show
	temporaryN Temporary
	lazyN      Lazy
)

func (n *Show) MarshalJSON() ([]byte, error) { return marshalTagged("show", (*showN)(n)) }
func (n *Temporary) MarshalJSON() ([]byte, error) {
	return marshalTagged("temporary", (*temporaryN)(n))
}
func (n *Lazy) MarshalJSON() ([]byte, error) { return marshalTagged("lazy", (*lazyN)(n)) }

// decodeShowNode decodes the nodes of this file by their "t"; false for
// another type.
func decodeShowNode(t string, b json.RawMessage) (Node, bool, error) {
	var n Node
	var into any
	switch t {
	case "show":
		x := &Show{}
		n, into = x, (*showN)(x)
	case "temporary":
		x := &Temporary{}
		n, into = x, (*temporaryN)(x)
	case "lazy":
		x := &Lazy{}
		n, into = x, (*lazyN)(x)
	case "bclass":
		x := &BindClass{}
		n, into = x, (*bindClassN)(x)
	case "scope":
		x := &Scope{}
		n, into = x, (*scopeN)(x)
	default:
		return nil, false, nil
	}
	if err := json.Unmarshal(b, into); err != nil {
		return nil, true, err
	}
	return n, true, nil
}

func init() {
	for _, n := range []Node{&Show{}, &Temporary{}, &Lazy{}, &BindClass{}, &Scope{}} {
		RegisterDeps(n, opaque)
	}
}
