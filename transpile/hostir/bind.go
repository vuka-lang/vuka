package hostir

import (
	"encoding/json"
	"fmt"
)

// ElRead is an element read: an event argument the browser reads off the
// element the event is on when it fires, as the template's this.value,
// this.checked and this.dataId are. One of Value, Checked or Attr is set.
//
//	{"el": "value"}  {"el": "checked"}  {"el": {"attr": "data-id"}}
type ElRead struct {
	Value   bool
	Checked bool
	Attr    string
}

// Element reads, by what they read.
var (
	ReadValue   = &ElRead{Value: true}
	ReadChecked = &ElRead{Checked: true}
)

// ReadAttr is the read of the element's attribute name.
func ReadAttr(name string) *ElRead { return &ElRead{Attr: name} }

// ElOf is the operand that is the element read r.
func ElOf(r *ElRead) Operand { return Operand{El: r} }

func (r *ElRead) MarshalJSON() ([]byte, error) {
	switch {
	case r.Value:
		return []byte(`"value"`), nil
	case r.Checked:
		return []byte(`"checked"`), nil
	case r.Attr != "":
		return encode(struct {
			Attr string `json:"attr"`
		}{r.Attr})
	}
	return nil, fmt.Errorf("hostir: an element read reads value, checked or an attribute")
}

func (r *ElRead) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		switch s {
		case "value":
			*r = ElRead{Value: true}
			return nil
		case "checked":
			*r = ElRead{Checked: true}
			return nil
		}
		return fmt.Errorf("hostir: an element read is \"value\", \"checked\" or {\"attr\": name}, not %q", s)
	}
	var a struct {
		Attr string `json:"attr"`
	}
	if err := json.Unmarshal(b, &a); err != nil || a.Attr == "" {
		return fmt.Errorf("hostir: an element read is \"value\", \"checked\" or {\"attr\": name}, not %s", b)
	}
	*r = ElRead{Attr: a.Attr}
	return nil
}

// BindValue is bind:value on an input, a select or a textarea: the engine
// renders, where it stands between the start tag's attributes, the
// field's value as the element's value and the binding that sets the
// field to what is typed. Field is a state field the manifest declares
// bound ({"bind": {"debounce": ms}}); Pace, when set, times the writes in
// place of the field's debounce (bind:value.throttle.1s).
//
//	{"t": "bindvalue", "field": "q", "pace": null}
type BindValue struct {
	Field string `json:"field"`
	Pace  *Pace  `json:"pace"`
}

// Pace times a binding's writes: Kind "debounce" or "throttle", every Ms
// milliseconds.
type Pace struct {
	Kind string `json:"kind"`
	Ms   int64  `json:"ms"`
}

func (*BindValue) irNode() {}

type bindValue BindValue

func (n *BindValue) MarshalJSON() ([]byte, error) { return marshalTagged("bindvalue", (*bindValue)(n)) }

// decodeBindNode decodes the nodes of this file; ok false for another type.
func decodeBindNode(t string, b json.RawMessage) (Node, bool, error) {
	if t != "bindvalue" {
		return nil, false, nil
	}
	x := &BindValue{}
	if err := json.Unmarshal(b, (*bindValue)(x)); err != nil {
		return nil, true, err
	}
	if x.Field == "" {
		return nil, true, fmt.Errorf("hostir: a bindvalue names its field")
	}
	if x.Pace != nil && x.Pace.Kind != "debounce" && x.Pace.Kind != "throttle" {
		return nil, true, fmt.Errorf("hostir: a bindvalue's pace is debounce or throttle, not %q", x.Pace.Kind)
	}
	return x, true, nil
}
