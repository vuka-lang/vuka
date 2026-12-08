package hostir

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// JS is a chain of JS commands bound to the DOM event On: the engine
// renders the browser runtime's own chain attribute where it stands,
// between a start tag's attributes, so the commands run in the browser with
// no round trip.
//
//	{"t": "js", "on": "click", "ops": [["toggle_class", {"to": {"ref": "menu"}, "names": ["open"]}]]}
//
// Each op is the command as the browser runtime takes it, [name, {args}],
// exactly as the Go backend encodes it, but for what only a render knows,
// which the engine resolves:
//
//	["push", {"event": "Save", "args": [<arg>…], …hooks}]   the event pushed to the host: the engine names its handler
//	["state_set", {"sig": ["open"], "v": <operand>}]       a signal's write: the engine gives its key and initial value
//	["state_toggle", {"sig": ["open"]}]
//	["state_inc", {"sig": ["n"], "by": 1}]
//
// set_value's value, set_text's text and call's args are operands too,
// and a push's or a call's arg may be an element read, {"$read": <cond>},
// which the browser makes when the event fires.
type JS struct {
	On  string `json:"on"`
	Ops []Op   `json:"ops"`
}

// Op is one command: its name and its arguments, in order.
type Op struct {
	Name string
	Args []Arg
}

// Arg is a command's argument: its key and its JSON value.
type Arg struct {
	K string
	V json.RawMessage
}

// NewOp is the command name with args, key and value pairs, each value
// encoded as JSON (a json.RawMessage as it is).
func NewOp(name string, kv ...any) Op {
	o := Op{Name: name, Args: []Arg{}}
	for i := 0; i+1 < len(kv); i += 2 {
		v, err := encode(kv[i+1])
		if err != nil {
			panic(err)
		}
		o.Args = append(o.Args, Arg{K: kv[i].(string), V: v})
	}
	return o
}

// Get is the value of the argument k; nil without one.
func (o Op) Get(k string) json.RawMessage {
	for _, a := range o.Args {
		if a.K == k {
			return a.V
		}
	}
	return nil
}

func (o Op) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	name, err := encode(o.Name)
	if err != nil {
		return nil, err
	}
	b.WriteByte('[')
	b.Write(name)
	b.WriteString(",{")
	for i, a := range o.Args {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := encode(a.K)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		v := a.V
		if v == nil {
			v = json.RawMessage("null")
		}
		var c bytes.Buffer
		if err := json.Compact(&c, v); err != nil {
			return nil, fmt.Errorf("hostir: op %s's %s: %v", o.Name, a.K, err)
		}
		b.Write(c.Bytes())
	}
	b.WriteString("}]")
	return b.Bytes(), nil
}

func (o *Op) UnmarshalJSON(b []byte) error {
	var pair []json.RawMessage
	if err := json.Unmarshal(b, &pair); err != nil || len(pair) != 2 {
		return fmt.Errorf("hostir: an op is [name, {args}], not %s", b)
	}
	var name string
	if err := json.Unmarshal(pair[0], &name); err != nil || name == "" {
		return fmt.Errorf("hostir: an op's name is a string, not %s", pair[0])
	}
	args, err := orderedObject(pair[1])
	if err != nil {
		return fmt.Errorf("hostir: op %s: %v", name, err)
	}
	*o = Op{Name: name, Args: args}
	return nil
}

// orderedObject is a JSON object's members in their order, each value
// compact.
func orderedObject(b []byte) ([]Arg, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("its args are an object, not %s", b)
	}
	out := []Arg{}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil, err
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return nil, err
		}
		var c bytes.Buffer
		if err := json.Compact(&c, v); err != nil {
			return nil, err
		}
		out = append(out, Arg{K: k.(string), V: c.Bytes()})
	}
	return out, nil
}

// Bind is a value read from the page's signals, between tags: the engine
// renders it as the runtime's bound text, which the browser keeps up to
// date as the signals change, its initial text X's value at render.
//
//	{"t": "bind", "x": {"sig": ["count"]}}
type Bind struct {
	X Expr `json:"x"`
}

// BindAttr is an attribute whose value reads the page's signals: the
// engine renders the attribute, and the runtime's binding keeping it up to
// date, where it stands between a start tag's attributes. A bool value is
// the attribute's presence (an aria-* attribute's "true" or "false").
//
//	{"t": "battr", "name": "hidden", "x": {"op": "!", "args": [{"sig": ["open"]}]}}
type BindAttr struct {
	Name string `json:"name"`
	X    Expr   `json:"x"`
}

func (*JS) irNode()       {}
func (*Bind) irNode()     {}
func (*BindAttr) irNode() {}

type (
	jsN   JS
	bindN Bind
	battr BindAttr
)

func (n *JS) MarshalJSON() ([]byte, error) {
	c := *n
	if c.Ops == nil {
		c.Ops = []Op{}
	}
	return marshalTagged("js", (*jsN)(&c))
}
func (n *Bind) MarshalJSON() ([]byte, error)     { return marshalTagged("bind", (*bindN)(n)) }
func (n *BindAttr) MarshalJSON() ([]byte, error) { return marshalTagged("battr", (*battr)(n)) }

// Expr is a binding's expression, which the browser evaluates again when a
// signal it reads changes: a literal ({"lit": …}), a state path ({"p":
// […]}, its value at render), a signal's read ({"sig": […]}, its first
// segment the signal, the rest a path in its value), or an operation
// ({"op": …, "args": […]}) of the runtime's: "!", "neg", "&&", "||", "==",
// "!=", "<", "<=", ">", ">=", "+", "-", "len"; or a link to a route by
// name ({"url": …}), which the server writes.
type Expr struct {
	Lit json.RawMessage
	P   Path
	Sig Path
	// SigVal is a server read of a synced signal ({"sigval": […]}): its
	// replica's value at render, as the host would be given it.
	SigVal Path
	Op     string
	Args   []Expr
	// Link is a url expression: route("name", args…, query{…}) in markup.
	Link *Link
	// Call is a call expression: a function of the host's code, run where
	// the template renders (imports in a Go host's markup).
	Call *FuncCall
	// Slot is markup a caller writes inside a component's tag, handed to
	// it as a value (slot.go).
	Slot *SlotArg
}

// FuncCall is a function of the host's code applied to Args, and Then, the
// steps over its result: a method called or a field read on it. The name
// is the host's (a Go host's is an import path and the member's name,
// "app/money.Format"); a value (a constant, a variable) is a call of no
// args.
//
//	{"call": "app/money.New", "args": [{"p": ["fee"]}], "then": [{"method": "Format", "args": [{"lit": "TZS"}]}]}
type FuncCall struct {
	// Self is a method of the template's own component (a computed
	// method), On the component declaring it: "" for the page whose
	// template it is, else a stateless component's name.
	Self bool
	On   string
	Name string
	Args []Expr
	Then []FuncStep
}

// FuncStep is a method called (Field false) or a field read (Field true)
// on the value before it.
type FuncStep struct {
	Name  string
	Field bool
	Args  []Expr
}

func (c FuncCall) MarshalJSON() ([]byte, error) {
	type step struct {
		Method string `json:"method,omitempty"`
		Field  string `json:"field,omitempty"`
		Args   []Expr `json:"args,omitempty"`
	}
	v := struct {
		Call string `json:"call"`
		Self bool   `json:"self,omitempty"`
		On   string `json:"on,omitempty"`
		Args []Expr `json:"args"`
		Then []step `json:"then,omitempty"`
	}{Call: c.Name, Self: c.Self, On: c.On, Args: c.Args}
	if v.Args == nil {
		v.Args = []Expr{}
	}
	for _, s := range c.Then {
		st := step{Args: s.Args}
		if s.Field {
			st.Field = s.Name
		} else {
			st.Method = s.Name
		}
		v.Then = append(v.Then, st)
	}
	return encode(v)
}

func (c *FuncCall) UnmarshalJSON(b []byte) error {
	var v struct {
		Call string `json:"call"`
		Self bool   `json:"self"`
		On   string `json:"on"`
		Args []Expr `json:"args"`
		Then []struct {
			Method string `json:"method"`
			Field  string `json:"field"`
			Args   []Expr `json:"args"`
		} `json:"then"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*c = FuncCall{Name: v.Call, Self: v.Self, On: v.On, Args: v.Args}
	for _, s := range v.Then {
		if (s.Method == "") == (s.Field == "") {
			return fmt.Errorf("hostir: a call's step has a method or a field")
		}
		c.Then = append(c.Then, FuncStep{Name: s.Method + s.Field, Field: s.Field != "", Args: s.Args})
	}
	return nil
}

// Link is a link to a route by name, Go's route("orders.order", id,
// query{"tab": t}) — routePath when Path is set, the mount prefix left
// out. Args are the path's parameters in its order, Query the page's URL
// parameters; the engine checks both against the manifest's routes.
//
//	{"url": "orders.order", "args": [{"p": ["id"]}], "query": {"tab": {"lit": "x"}}, "path": true}
type Link struct {
	Name  string          `json:"url"`
	Args  []Expr          `json:"args,omitempty"`
	Query map[string]Expr `json:"query,omitempty"`
	Path  bool            `json:"path,omitempty"`
}

// ExprOps are the operations an Expr may hold, by their operand count;
// "can" (CanOp) the server's alone, and takes a second operand: the record
// an ability is asked of.
var ExprOps = map[string]int{CanOp: 1, "!": 1, "neg": 1, "len": 1, "&&": 2, "||": 2, "==": 2, "!=": 2, "<": 2, "<=": 2, ">": 2, ">=": 2, "+": 2, "-": 2, "*": 2}

// ServerExprOps are the operations only the server evaluates, where it
// renders: arithmetic, an index, and a list or an object built from its
// operands. A signal's expression, which the browser evaluates, holds none.
// A count of -1 is any number of operands; an object's are its keys, string
// literals, each followed by its value.
var ServerExprOps = map[string]int{"*": 2, "/": 2, "%": 2, "index": 2, "list": -1, "object": -1, "has": 1, "autoid": 1, "suffix": 2, "ftclass": 1, "ftmerge": -1, "fthas": 2, "ftor": 3}

func (x Expr) MarshalJSON() ([]byte, error) {
	switch {
	case x.Slot != nil:
		return encode(struct {
			Slot *SlotArg `json:"slot"`
		}{x.Slot})
	case x.Call != nil:
		return encode(x.Call)
	case x.Link != nil:
		return encode(x.Link)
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
	case x.SigVal != nil:
		return encode(struct {
			SigVal Path `json:"sigval"`
		}{x.SigVal})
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
	case raw["sigval"] != nil:
		return json.Unmarshal(raw["sigval"], &x.SigVal)
	case raw["slot"] != nil:
		x.Slot = &SlotArg{}
		return json.Unmarshal(raw["slot"], x.Slot)
	case raw["call"] != nil:
		x.Call = &FuncCall{}
		return json.Unmarshal(b, x.Call)
	case raw["url"] != nil:
		x.Link = &Link{}
		return json.Unmarshal(b, x.Link)
	case raw["op"] != nil:
		if err := json.Unmarshal(raw["op"], &x.Op); err != nil {
			return err
		}
		n, ok := ExprOps[x.Op]
		if !ok {
			if n, ok = ServerExprOps[x.Op]; !ok {
				return fmt.Errorf("hostir: an expression's op is one of the runtime's, not %q", x.Op)
			}
		}
		if err := json.Unmarshal(raw["args"], &x.Args); err != nil {
			return err
		}
		if n < 0 {
			if x.Op == "object" && len(x.Args)%2 != 0 {
				return fmt.Errorf("hostir: object takes keys and values in pairs, not %d operands", len(x.Args))
			}
			return nil
		}
		if len(x.Args) != n && !(x.Op == CanOp && len(x.Args) == 2) {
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
	return fmt.Errorf("hostir: an expression is {\"lit\"}, {\"p\"}, {\"sig\"}, {\"op\", \"args\"} or {\"url\"}, not %s", b)
}
