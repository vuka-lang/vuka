package hostir

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Expressions (docs/design/host-engine.md, "Expressions and attributes"):
// what a hole, a condition, an attribute's value or an event's argument may
// compute from the state, which the engine evaluates where it renders. The
// form is the one signal bindings take (Bind, BindAttr), so one expression
// reads the same wherever it stands.

// Expr is an expression: a literal ({"lit": …}), a state path ({"p":
// […]}), a signal's read ({"sig": […]}, its first segment the signal, the
// rest a path in its value), or an operation ({"op": …, "args": […]}) of
// the runtime's: "!", "neg", "&&", "||", "==", "!=", "<", "<=", ">", ">=",
// "+", "-", "len". The server evaluates one with no signal read.
type Expr struct {
	Lit  json.RawMessage
	P    Path
	Sig  Path
	Op   string
	Args []Expr
}

// ExprOps are the operations an Expr may hold, by their operand count.
var ExprOps = map[string]int{"!": 1, "neg": 1, "len": 1, "&&": 2, "||": 2, "==": 2, "!=": 2, "<": 2, "<=": 2, ">": 2, ">=": 2, "+": 2, "-": 2}

func (x Expr) MarshalJSON() ([]byte, error) {
	switch {
	case x.Op != "":
		args := x.Args
		if args == nil {
			args = []Expr{}
		}
		return encode(struct {
			Op   string `json:"op"`
			Args []Expr `json:"args"`
		}{x.Op, args})
	case x.Sig != nil:
		return encode(struct {
			Sig Path `json:"sig"`
		}{x.Sig})
	case x.P != nil:
		return encode(struct {
			P Path `json:"p"`
		}{x.P})
	}
	lit := x.Lit
	if lit == nil {
		lit = json.RawMessage("null")
	}
	return encode(struct {
		Lit json.RawMessage `json:"lit"`
	}{lit})
}

func (x *Expr) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*x = Expr{}
	switch {
	case raw["op"] != nil:
		if err := json.Unmarshal(raw["op"], &x.Op); err != nil {
			return err
		}
		n, ok := ExprOps[x.Op]
		if !ok {
			return fmt.Errorf("hostir: an expression's op is one of the runtime's, not %q", x.Op)
		}
		if err := json.Unmarshal(raw["args"], &x.Args); err != nil {
			return err
		}
		if len(x.Args) != n {
			return fmt.Errorf("hostir: %s takes %d operands, not %d", x.Op, n, len(x.Args))
		}
		return nil
	case raw["sig"] != nil:
		return json.Unmarshal(raw["sig"], &x.Sig)
	case raw["p"] != nil:
		return json.Unmarshal(raw["p"], &x.P)
	case raw["lit"] != nil:
		var o Operand
		if err := o.UnmarshalJSON(b); err != nil {
			return err
		}
		x.Lit = o.Lit
		return nil
	}
	return fmt.Errorf("hostir: an expression is {\"lit\"}, {\"p\"}, {\"sig\"} or {\"op\", \"args\"}, not %s", b)
}

// Op is the operation x applies to args, an Expr.
func Op(op string, args ...Expr) Expr { return Expr{Op: op, Args: args} }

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
