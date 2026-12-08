// Package hostir is the template IR a host build compiles a .vuka.html
// template to (docs/design/host-engine.md, "Template IR v0"): a tree of
// statics interleaved with dynamics, which an engine renders against state a
// host — a program in another language — returns. The types are the schema:
// their JSON encoding is the IR document.
//
//	{"s": ["<p>", "</p>"], "d": [{"t": "v", "p": ["user", "name"], "esc": "text"}]}
//
// transpile.EmitIR compiles a template to a Tree.
package hostir

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Version is the IR's version, the manifest's "v".
const Version = 0

// Tree is markup: len(S) == len(D)+1, statics before, between and after the
// dynamics. A static is HTML as the browser receives it.
type Tree struct {
	S []string `json:"s"`
	D []Node   `json:"d"`
}

// Node is a dynamic: *Value, *Cat, *If, *For, *Send, *Submit, *JS,
// *Bind, *BindAttr, *Call, *Children, *Upload, *Stream, *Rows, *Island,
// *Kit, *ExprValue, *Attribute, *Style, *Let, *Await or, in a layout's tree,
// *Slot.
type Node interface{ irNode() }

// Path is a state path: its first segment a field of the component's state,
// or, inside a For, the item its As names.
type Path []string

// Escaping is how a Value's text is escaped: Text between tags, Attr in an
// attribute's value.
const (
	Text = "text"
	Attr = "attr"
)

// Value is a state value by its path, escaped for its place. At is the
// template position the compiler read it from ("file:line", optional):
// the engine names it when rendering the value fails.
type Value struct {
	P   Path   `json:"p"`
	Esc string `json:"esc"`
	At  string `json:"at,omitempty"`
}

// Cat is string concatenation, in an attribute's value: a class merge, or a
// value with text and holes (href="/o/{o.id}"). With Classes it is a class
// list as a Go component writes one with class:name toggles: each run of
// parts without a condition adds its words, each part with one (If) sets its
// words on or off by it, in order, and the words on are written once each,
// sorted. With Merge "tailwind" it is a class list as a Go component
// writes class={a, "b"}: each part one value of the list (null and false
// add nothing), merged as ui.MergeClasses merges them, a later utility
// winning over an earlier one it conflicts with.
type Cat struct {
	Parts   []Operand `json:"parts"`
	Classes bool      `json:"classes,omitempty"`
	Merge   string    `json:"merge,omitempty"`
	At      string    `json:"at,omitempty"` // "file:line", as a Value's
}

// MergeTailwind is a Cat's Merge for a class list: ui.MergeClasses.
const MergeTailwind = "tailwind"

// If is a branch, each arm a tree; Else is nil (null) without one.
type If struct {
	C    Cond  `json:"c"`
	Then Tree  `json:"then"`
	Else *Tree `json:"else"`
}

// For is a list: Tree rendered for each item of Over, which paths starting
// with As read, and, when Index names one, paths starting with it read the
// item's position (for i, it := range). Key is the path, relative to the item, its key is; empty
// but present ([]), the item itself (key={it}, a list of scalars); nil
// (null) pairs items by position. At is the loop's template position
// ("file:line", optional), as a Value's.
//
// With Count, the loop is over a whole number, as Go's range over an
// integer: Tree is rendered for 0 up to Count (a path, a literal or an
// expression), As, when named, the number; Over is empty. A loop with no item
// (As "_") over a path that holds a number counts too, where the compiler
// can't tell an integer from a list.
type For struct {
	Over  Path     `json:"over,omitempty"`
	Count *Operand `json:"count,omitempty"`
	As    string   `json:"as"`
	// Index names the item's position, 0 for the first: "" for none.
	Index string `json:"index,omitempty"`
	// KeyAt is where the item's key attribute stands among its root
	// element's attributes, as a Go page writes data-vk-key where the key
	// attribute is written: [i, off], the key goes at byte off of the
	// item tree's i-th static. Without it the key follows the root tag's
	// name.
	KeyAt []int  `json:"keyat,omitempty"`
	Key   Path   `json:"key"`
	Tree  Tree   `json:"tree"`
	At    string `json:"at,omitempty"`
}

// Send is an event binding: the engine renders its whole call attribute
// where it stands, between a start tag's attributes, listening to the DOM
// event On (the template's onInput is "input"); the args are resolved at
// render time.
type Send struct {
	Event string    `json:"event"`
	On    string    `json:"on"`
	Args  []Operand `json:"args"`
}

// Submit is a form-submit binding, rendered as a Send is: the engine
// collects the form's fields and delivers them as the event's one object
// argument. On is "submit".
type Submit struct {
	Event string `json:"event"`
	On    string `json:"on"`
}

// Slot is where a layout renders what it wraps: the page, or the next
// layout of the route's chain ({"t": "slot"}). It is a layout's alone, once
// in its tree, between tags and outside any if or for.
type Slot struct{}

// Upload is an upload field's control, between tags: the engine renders
// the file input the browser runtime sends a chosen file from, as a Go
// form's ui.File field renders it (<input type="file" upload={avatar}>).
// Field is the component's state field of kind upload; Class, the classes
// its box adds ("" for none).
type Upload struct {
	Field string `json:"field"`
	Class string `json:"class,omitempty"`
}

func (*Upload) irNode() {}

// Stream is a stream's container attributes, between its start tag's
// attributes, last: the batch of operations the host queued on the stream
// P names, which the engine renders as data-vk-stream and its kin. A
// template's loop over a stream's Rows() compiles to it and a Rows, the
// container's only content.
type Stream struct {
	P Path `json:"p"`
}

// Rows is a stream's rows: Tree rendered for each row the stream's batch
// inserts, which paths starting with As read. Key is the path, relative to
// the row, of its key, which the row's one element renders in
// data-vk-row.
type Rows struct {
	Over Path   `json:"over"`
	As   string `json:"as"`
	Key  Path   `json:"key"`
	Tree Tree   `json:"tree"`
}

func (*Value) irNode()  {}
func (*Stream) irNode() {}
func (*Rows) irNode()   {}
func (*Cat) irNode()    {}
func (*If) irNode()     {}
func (*For) irNode()    {}
func (*Send) irNode()   {}
func (*Submit) irNode() {}
func (*Slot) irNode()   {}

// Operand is a value-or-literal: a path ({"p": […]}), or a literal
// ({"lit": <json>}) when P is nil, its JSON compact in Lit; or, with X, an
// expression's operation ({"op": …, "args": […]}, expr.go). In a Cat, If
// is a part's condition ({"lit": "on", "if": <expr>}). An event's argument
// may instead be an element read ({"el": …}, El; bind.go).
type Operand struct {
	P   Path
	Lit json.RawMessage
	X   *Expr
	If  *Expr
	El  *ElRead
}

// PathOf is the operand reading path p.
func PathOf(p ...string) Operand { return Operand{P: Path(p)} }

// Literal is the operand that is v, as JSON.
func Literal(v any) Operand {
	b, err := encode(v)
	if err != nil {
		panic(err)
	}
	return Operand{Lit: b}
}

func (o Operand) MarshalJSON() ([]byte, error) {
	if o.X != nil || o.If != nil {
		return marshalOperandX(o)
	}
	if o.El != nil {
		return encode(struct {
			El *ElRead `json:"el"`
		}{o.El})
	}
	if o.P != nil {
		return encode(struct {
			P Path `json:"p"`
		}{o.P})
	}
	lit := o.Lit
	if lit == nil {
		lit = json.RawMessage("null")
	}
	return encode(struct {
		Lit json.RawMessage `json:"lit"`
	}{lit})
}

func (o *Operand) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if ok, err := o.unmarshalOperandX(raw, b); ok {
		return err
	}
	if p, ok := raw["p"]; ok {
		*o = Operand{}
		return json.Unmarshal(p, &o.P)
	}
	if el, ok := raw["el"]; ok {
		*o = Operand{El: &ElRead{}}
		return json.Unmarshal(el, o.El)
	}
	lit, ok := raw["lit"]
	if !ok {
		return fmt.Errorf("hostir: an operand is {\"p\": …}, {\"lit\": …} or {\"el\": …}, not %s", b)
	}
	// the literal in the form the compiler writes: compact, markup as is
	d := json.NewDecoder(bytes.NewReader(lit))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return err
	}
	c, err := encode(v)
	if err != nil {
		return err
	}
	*o = Operand{Lit: c}
	return nil
}

// Cond is an If's condition: a path, written as a bare array, true unless its value is false,
// null, 0, "", [] or {}; with Op "eq" or "ne", a comparison of L and R; or,
// with X, an expression's operation ({"op": …, "args": […]}, expr.go), true
// as a path is.
type Cond struct {
	P    Path
	Op   string
	L, R *Operand
	X    *Expr
}

func (c Cond) MarshalJSON() ([]byte, error) {
	if c.X != nil {
		return encode(c.X)
	}
	if c.Op == "" {
		return encode(c.P)
	}
	return encode(struct {
		Op string   `json:"op"`
		L  *Operand `json:"l"`
		R  *Operand `json:"r"`
	}{c.Op, c.L, c.R})
}

func (c *Cond) UnmarshalJSON(b []byte) error {
	if b = bytes.TrimSpace(b); len(b) > 0 && b[0] == '[' {
		*c = Cond{}
		return json.Unmarshal(b, &c.P)
	}
	if bytes.Contains(b, []byte(`"args"`)) {
		var x Expr
		if err := x.UnmarshalJSON(b); err == nil && x.Op != "" {
			*c = Cond{X: &x}
			return nil
		}
	}
	var x struct {
		Op string   `json:"op"`
		L  *Operand `json:"l"`
		R  *Operand `json:"r"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	if x.Op != "eq" && x.Op != "ne" {
		return fmt.Errorf("hostir: a condition's op is eq or ne, not %q", x.Op)
	}
	*c = Cond{Op: x.Op, L: x.L, R: x.R}
	return nil
}

// Marshal is t's JSON, indented by indent ("" for compact), with markup's
// < > & left as they are: what a person reads, and the same document as
// encoding/json's.
func Marshal(t *Tree, indent string) ([]byte, error) { return marshalIndent(t, indent) }

func marshalIndent(v any, indent string) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if indent != "" {
		e.SetIndent("", indent)
	}
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// encode is v's JSON, markup's < > & as they are: an encoder escaping them
// escapes them in what it is given.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// marshalTagged is v's JSON with "t": t first.
func marshalTagged(t string, v any) ([]byte, error) {
	b, err := encode(v)
	if err != nil {
		return nil, err
	}
	head := `{"t":` + fmt.Sprintf("%q", t)
	if len(b) > 2 {
		head += ","
	}
	return append([]byte(head), b[1:]...), nil
}

type (
	value  Value
	cat    Cat
	ifNode If
	forN   For
	send   Send
	submit Submit
	slot   Slot
	upload Upload
	stream Stream
	rows   Rows
)

func (n *Value) MarshalJSON() ([]byte, error)  { return marshalTagged("v", (*value)(n)) }
func (n *Cat) MarshalJSON() ([]byte, error)    { return marshalTagged("cat", (*cat)(n)) }
func (n *If) MarshalJSON() ([]byte, error)     { return marshalTagged("if", (*ifNode)(n)) }
func (n *For) MarshalJSON() ([]byte, error)    { return marshalTagged("for", (*forN)(n)) }
func (n *Send) MarshalJSON() ([]byte, error)   { return marshalTagged("send", (*send)(n)) }
func (n *Submit) MarshalJSON() ([]byte, error) { return marshalTagged("submit", (*submit)(n)) }
func (n *Slot) MarshalJSON() ([]byte, error)   { return marshalTagged("slot", (*slot)(n)) }
func (n *Upload) MarshalJSON() ([]byte, error) { return marshalTagged("upload", (*upload)(n)) }
func (n *Stream) MarshalJSON() ([]byte, error) { return marshalTagged("stream", (*stream)(n)) }
func (n *Rows) MarshalJSON() ([]byte, error)   { return marshalTagged("rows", (*rows)(n)) }

// UnmarshalJSON reads a tree, each dynamic by its "t".
func (t *Tree) UnmarshalJSON(b []byte) error {
	var raw struct {
		S []string          `json:"s"`
		D []json.RawMessage `json:"d"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if len(raw.S) != len(raw.D)+1 {
		return fmt.Errorf("hostir: a tree has one static more than dynamics: %d statics, %d dynamics", len(raw.S), len(raw.D))
	}
	out := Tree{S: raw.S, D: make([]Node, 0, len(raw.D))}
	for _, d := range raw.D {
		n, err := decodeNode(d)
		if err != nil {
			return err
		}
		out.D = append(out.D, n)
	}
	*t = out
	return nil
}

func decodeNode(b json.RawMessage) (Node, error) {
	var tag struct {
		T string `json:"t"`
	}
	if err := json.Unmarshal(b, &tag); err != nil {
		return nil, err
	}
	if n, ok, err := decodeBindNode(tag.T, b); ok {
		return n, err
	}
	if n, ok, err := decodeFwdNode(tag.T, b); ok {
		return n, err
	}
	var n Node
	var into any
	switch tag.T {
	case "v":
		x := &Value{}
		n, into = x, (*value)(x)
	case "cat":
		x := &Cat{}
		n, into = x, (*cat)(x)
	case "if":
		x := &If{}
		n, into = x, (*ifNode)(x)
	case "for":
		x := &For{}
		n, into = x, (*forN)(x)
	case "send":
		x := &Send{}
		n, into = x, (*send)(x)
	case "submit":
		x := &Submit{}
		n, into = x, (*submit)(x)
	case "call":
		return decodeCall(b)
	case "island":
		return decodeIsland(b)
	case "let":
		return decodeLet(b)
	case "children":
		return &Children{}, nil
	case "icon":
		return decodeIcon(b)
	case "act":
		x := &Act{}
		if err := json.Unmarshal(b, (*act)(x)); err != nil {
			return nil, err
		}
		return x, nil
	case "cslot":
		x := &CSlot{}
		if err := json.Unmarshal(b, (*cslot)(x)); err != nil {
			return nil, err
		}
		return x, nil
	case "kit":
		return decodeKit(b)
	case "await":
		return decodeAwait(b)
	case "part":
		return decodePart(b)
	case "slot":
		x := &Slot{}
		n, into = x, (*slot)(x)
	case "upload":
		x := &Upload{}
		n, into = x, (*upload)(x)
	case "stream":
		x := &Stream{}
		n, into = x, (*stream)(x)
	case "rows":
		x := &Rows{}
		n, into = x, (*rows)(x)
	case "js":
		x := &JS{}
		n, into = x, (*jsN)(x)
	case "bind":
		x := &Bind{}
		n, into = x, (*bindN)(x)
	case "battr":
		x := &BindAttr{}
		n, into = x, (*battr)(x)
	default:
		if n, ok, err := decodeExprNode(tag.T, b); ok {
			return n, err
		}
		if n, ok, err := decodeShowNode(tag.T, b); ok {
			return n, err
		}
		return nil, fmt.Errorf("hostir: unknown dynamic %q", tag.T)
	}
	if err := json.Unmarshal(b, into); err != nil {
		return nil, err
	}
	return n, nil
}
