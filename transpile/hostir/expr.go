package hostir

import (
	"bytes"
	"encoding/json"
)

// Expressions (docs/design/host-engine.md, "Expressions and attributes"):
// what a hole, a condition, an attribute's value or an event's argument may
// compute from the state, which the engine evaluates where it renders. The
// form is the one signal bindings take (Bind, BindAttr), so one expression
// reads the same wherever it stands.

// Expr, ExprOps and their JSON are js.go's: the expression signal
// bindings take, which these nodes compute with too.

// Operation is the operation op applied to args, an Expr.
func Operation(op string, args ...Expr) Expr { return Expr{Op: op, Args: args} }

// Expression is the operand that is x, an operation: a value-or-literal
// computed where it renders ({"op": …, "args": […]}).
func Expression(x Expr) Operand { return Operand{X: &x} }

// AsExpr is o as an Expr: its path, its literal or its operation.
func (o Operand) AsExpr() Expr {
	switch {
	case o.X != nil:
		return *o.X
	case o.P != nil:
		return Expr{P: o.P}
	}
	return Expr{Lit: o.Lit}
}

// HTML is the escaping of a value written as markup, unescaped: innerHTML
// of a state field the manifest declares of kind "html", the host's mark
// of markup it trusts.
const HTML = "html"

// ExprValue is an expression's value where it stands, escaped as a Value's
// is: between tags (Text) or in an attribute's value (Attr).
//
//	{"t": "expr", "x": {"op": "+", "args": [{"p": ["n"]}, {"lit": 1}]}, "esc": "text"}
type ExprValue struct {
	X   Expr   `json:"x"`
	Esc string `json:"esc"`
}

// Attribute is an attribute whose value X decides whether it is written, between
// a start tag's attributes, as a Go component writes an attribute set to a
// value: null leaves it out, true writes the name alone and false leaves it
// out, a string or number is its value (a URL attribute's sanitized). With
// Omit (written name?={v}) it is also left out when X is zero: "" or 0.
//
//	{"t": "attr", "name": "disabled", "x": {"p": ["busy"]}}
type Attribute struct {
	Name string `json:"name"`
	X    Expr   `json:"x"`
	Omit bool   `json:"omit,omitempty"`
}

// Style is an element's style attribute with CSS properties set by
// style:prop={v}, between a start tag's attributes: the declarations of
// Style (its value; null without one) with each of Props set over them, as
// a Go component's ui.CSSVars writes them — sorted by property, each
// value checked as a style value.
//
//	{"t": "style", "style": {"lit": "color: red"}, "props": [{"name": "--w", "x": {"p": ["w"]}}]}
type Style struct {
	Style *Expr       `json:"style"`
	Props []StyleProp `json:"props"`
}

// StyleProp is a style:prop={v}: the property and its value.
type StyleProp struct {
	Name string `json:"name"`
	X    Expr   `json:"x"`
}

func (*ExprValue) irNode() {}
func (*Attribute) irNode() {}
func (*Style) irNode()     {}

type (
	exprValue ExprValue
	attrN     Attribute
	styleN    Style
)

func (n *ExprValue) MarshalJSON() ([]byte, error) { return marshalTagged("expr", (*exprValue)(n)) }
func (n *Attribute) MarshalJSON() ([]byte, error) { return marshalTagged("attr", (*attrN)(n)) }
func (n *Style) MarshalJSON() ([]byte, error) {
	c := *n
	if c.Props == nil {
		c.Props = []StyleProp{}
	}
	return marshalTagged("style", (*styleN)(&c))
}

// decodeExprNode decodes the nodes of expressions and attributes by their
// "t"; false for another type.
func decodeExprNode(t string, b json.RawMessage) (Node, bool, error) {
	var n Node
	var into any
	switch t {
	case "expr":
		x := &ExprValue{}
		n, into = x, (*exprValue)(x)
	case "attr":
		x := &Attribute{}
		n, into = x, (*attrN)(x)
	case "style":
		x := &Style{}
		n, into = x, (*styleN)(x)
	default:
		return nil, false, nil
	}
	if err := json.Unmarshal(b, into); err != nil {
		return nil, true, err
	}
	return n, true, nil
}

// marshalOperandX is an operand holding an operation or a condition: the
// operation's JSON, or its path's or literal's, with "if" when If is set.
func marshalOperandX(o Operand) ([]byte, error) {
	b, err := encode(o.AsExpr())
	if err != nil || o.If == nil {
		return b, err
	}
	c, err := encode(o.If)
	if err != nil {
		return nil, err
	}
	return append(append(append(bytes.TrimSuffix(b, []byte("}")), `,"if":`...), c...), '}'), nil
}

// unmarshalOperandX reads an operand holding an operation, or a condition
// ("if"); false for a plain path or literal.
func (o *Operand) unmarshalOperandX(raw map[string]json.RawMessage, b []byte) (bool, error) {
	_, op := raw["op"]
	if _, link := raw["url"]; link {
		op = true
	}
	if _, call := raw["call"]; call {
		op = true
	}
	if _, slot := raw["slot"]; slot {
		op = true
	}
	if _, sig := raw["sig"]; sig {
		op = true // a signal handed on to a component or an island
	}
	if _, slot := raw["slot"]; slot {
		op = true
	}
	cond, hasIf := raw["if"]
	if !op && !hasIf {
		return false, nil
	}
	if op {
		var x Expr
		if err := x.UnmarshalJSON(b); err != nil {
			return true, err
		}
		*o = Operand{X: &x}
	} else {
		rest := map[string]json.RawMessage{}
		for k, v := range raw {
			if k != "if" {
				rest[k] = v
			}
		}
		rb, err := json.Marshal(rest)
		if err != nil {
			return true, err
		}
		var plain Operand
		if err := plain.UnmarshalJSON(rb); err != nil {
			return true, err
		}
		*o = plain
	}
	if hasIf {
		o.If = &Expr{}
		if err := o.If.UnmarshalJSON(cond); err != nil {
			return true, err
		}
	}
	return true, nil
}
