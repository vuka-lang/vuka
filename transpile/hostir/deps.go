package hostir

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"sync"
)

// DepSet is what a node reads of its component's state and params, for
// the engine to skip it while none of them changed. Fields are the top
// segments of the state paths the node reads, the node's children
// included, minus the names a For inside it binds. Opaque is a read no
// field names: a context variable, a method's result, a signal, a
// component call's own state. An opaque node is always rendered.
type DepSet struct {
	Fields []string
	Opaque bool
}

// DepsFunc computes a node type's DepSet.
type DepsFunc func(Node) DepSet

var (
	depsMu    sync.RWMutex
	depsFuncs = map[reflect.Type]DepsFunc{}
)

// RegisterDeps declares how the nodes of proto's type read the state.
// Every node type declares it: a node added without one fails
// TestEveryNodeDeclaresDeps, and Deps panics on it.
func RegisterDeps(proto Node, fn DepsFunc) {
	depsMu.Lock()
	defer depsMu.Unlock()
	depsFuncs[reflect.TypeOf(proto)] = fn
}

// Deps is what n reads of its component.
func Deps(n Node) DepSet {
	depsMu.RLock()
	fn, ok := depsFuncs[reflect.TypeOf(n)]
	depsMu.RUnlock()
	if !ok {
		panic(fmt.Sprintf("hostir: no RegisterDeps for %T", n))
	}
	return fn(n)
}

func opaque(Node) DepSet { return DepSet{Opaque: true} }

// reads collects what a node reads, by the top segment of each path: a name a
// loop inside the node binds is the loop's, not a field.
type reads struct {
	fields map[string]bool
	bound  []string
	opaque bool
}

func (r *reads) set() DepSet {
	if r.opaque {
		return DepSet{Opaque: true}
	}
	out := make([]string, 0, len(r.fields))
	for f := range r.fields {
		out = append(out, f)
	}
	sort.Strings(out)
	return DepSet{Fields: out}
}

func (r *reads) path(p Path) {
	if len(p) == 0 {
		return
	}
	if slices.Contains(r.bound, p[0]) {
		return
	}
	if p[0] == PageRoot {
		r.opaque = true // the page's title and crumbs are the engine's, named by no field
		return
	}
	if r.fields == nil {
		r.fields = map[string]bool{}
	}
	r.fields[p[0]] = true
}

func (r *reads) expr(e Expr) {
	switch {
	case e.Sig != nil, e.SigVal != nil, e.Call != nil, e.Op == CanOp:
		r.opaque = true // a signal is the browser's (its server replica too), an ability the visitor's, and a function of the host's code may read what it likes
	case e.Op == "autoid":
		r.opaque = true // an id the render counts out by its place: a kept node would leave the next one's count behind
	case e.Link != nil:
		for _, a := range e.Link.Args {
			r.expr(a)
		}
		for _, q := range e.Link.Query {
			r.expr(q)
		}
	case e.Slot != nil:
		// markup handed to a component as a value: it reads what its tree
		// reads, besides the names its content is given and the ones bound
		b := &reads{bound: append(slices.Clone(r.bound), e.Slot.Let...)}
		b.tree(&e.Slot.Tree)
		if b.opaque {
			r.opaque = true
		}
		for f := range b.fields {
			r.path(Path{f})
		}
	case e.P != nil:
		r.path(e.P)
	}
	for _, a := range e.Args {
		r.expr(a)
	}
}

func (r *reads) operand(o Operand) {
	switch {
	case o.X != nil:
		r.expr(*o.X)
	case o.P != nil:
		r.path(o.P)
	}
	if o.If != nil {
		r.expr(*o.If)
	}
}

// fwd reads a passed-on attribute: its value, its text's holes or its tree.
func (r *reads) fwd(a FwdAttr) {
	if a.X != nil {
		r.operand(*a.X)
	}
	for _, o := range a.Parts {
		r.operand(o)
	}
	r.tree(a.Tree)
}

func (r *reads) cond(c Cond) {
	switch {
	case c.X != nil:
		r.expr(*c.X)
	case c.Op == "":
		r.path(c.P)
	default:
		if c.L != nil {
			r.operand(*c.L)
		}
		if c.R != nil {
			r.operand(*c.R)
		}
	}
}

func (r *reads) tree(t *Tree) {
	if t == nil {
		return
	}
	base := len(r.bound)
	defer func() { r.bound = r.bound[:base] }() // a name a let binds ends with its tree
	for _, n := range t.D {
		if l, ok := n.(*Let); ok {
			if l.Set {
				r.opaque = true // it changes a name an outer tree binds
				continue
			}
			r.expr(l.X)
			r.bound = append(r.bound, l.Name)
			continue
		}
		d := Deps(n)
		if d.Opaque {
			r.opaque = true
			continue
		}
		for _, f := range d.Fields {
			r.path(Path{f})
		}
	}
}

// loopReads is a loop's reads: its list's, and its body's with the item's name
// bound; body alone for the body's.
func loopReads(n *For) (all, body DepSet) {
	b := &reads{bound: []string{n.As}}
	if n.Index != "" {
		b.bound = append(b.bound, n.Index)
	}
	b.tree(&n.Tree)
	body = b.set()
	a := &reads{}
	a.path(n.Over)
	if n.Count != nil {
		a.operand(*n.Count) // a loop over a whole number reads its count as one over a list reads the list
	}
	if body.Opaque {
		a.opaque = true
	}
	for _, f := range body.Fields {
		a.path(Path{f})
	}
	return a.set(), body
}

// BodyDeps are the fields a loop's body reads besides the item, which the
// engine's frame for an item depends on: opaque when the body reads more
// than state.
func BodyDeps(n *For) DepSet {
	_, body := loopReads(n)
	return body
}

func init() {
	RegisterDeps(&Value{}, func(n Node) DepSet {
		r := &reads{}
		r.path(n.(*Value).P)
		return r.set()
	})
	RegisterDeps(&Cat{}, func(n Node) DepSet {
		r := &reads{}
		for _, o := range n.(*Cat).Parts {
			r.operand(o)
		}
		return r.set()
	})
	RegisterDeps(&If{}, func(n Node) DepSet {
		x := n.(*If)
		r := &reads{}
		r.cond(x.C)
		r.tree(&x.Then)
		r.tree(x.Else)
		return r.set()
	})
	RegisterDeps(&For{}, func(n Node) DepSet {
		all, _ := loopReads(n.(*For))
		return all
	})
	RegisterDeps(&Send{}, func(n Node) DepSet {
		r := &reads{}
		for _, o := range n.(*Send).Args {
			r.operand(o)
		}
		return r.set()
	})
	RegisterDeps(&Submit{}, func(Node) DepSet { return DepSet{Fields: []string{}} })
	RegisterDeps(&ExprValue{}, func(n Node) DepSet {
		r := &reads{}
		r.expr(n.(*ExprValue).X)
		return r.set()
	})
	RegisterDeps(&Attribute{}, func(n Node) DepSet {
		r := &reads{}
		r.expr(n.(*Attribute).X)
		return r.set()
	})
	RegisterDeps(&Style{}, func(n Node) DepSet {
		x := n.(*Style)
		r := &reads{}
		if x.Style != nil {
			r.expr(*x.Style)
		}
		for _, p := range x.Props {
			r.expr(p.X)
		}
		return r.set()
	})
	RegisterDeps(&Call{}, func(n Node) DepSet {
		x := n.(*Call)
		if x.Key != nil {
			return DepSet{Opaque: true} // a live component's call: its own state
		}
		r := &reads{}
		for _, o := range x.Args {
			r.operand(o)
		}
		r.tree(x.Children)
		for _, a := range x.Fwd {
			r.fwd(a)
		}
		if x.AsChild != nil {
			for _, a := range x.AsChild.Attrs {
				r.fwd(a)
			}
			r.tree(x.AsChild.Kids)
		}
		return r.set()
	})
	// An action prop forwarded to an element, a slot rendered and a spread
	// of passed-on attributes read the param that holds them; what the
	// caller wrote in them is the caller's, read by its call. A slot's
	// arguments and fallback are the component's own.
	RegisterDeps(&Act{}, func(n Node) DepSet {
		r := &reads{}
		r.path(n.(*Act).P)
		return r.set()
	})
	RegisterDeps(&CSlot{}, func(n Node) DepSet {
		x := n.(*CSlot)
		r := &reads{}
		r.path(x.P)
		for _, o := range x.Args {
			r.operand(o)
		}
		r.tree(x.Fallback)
		return r.set()
	})
	RegisterDeps(&Spread{}, func(n Node) DepSet {
		r := &reads{}
		r.path(n.(*Spread).P)
		return r.set()
	})
	RegisterDeps(&Icon{}, func(Node) DepSet { return DepSet{Fields: []string{}} })
	RegisterDeps(&Let{}, func(n Node) DepSet {
		x := n.(*Let)
		if x.Set {
			return DepSet{Opaque: true}
		}
		r := &reads{}
		r.expr(x.X)
		return r.set()
	})
	// Not yet analysed, or reading what no path names (the caller's content,
	// the attributes its tag passed on): rendered every time.
	for _, n := range []Node{
		&Slot{}, &Upload{}, &Stream{}, &Rows{}, &Children{}, &Await{}, &Part{}, &BindValue{}, &Island{},
		&JS{}, &Bind{}, &BindAttr{}, &Kit{}, &FwdEl{},
	} {
		RegisterDeps(n, opaque)
	}
}

// markDeps is a node's JSON with the fields it reads, for the engine to keep
// the node while they are unchanged: the nodes the engine guards (a branch, a
// loop, a call) carry them, and a loop its body's.
func markDeps(n Node, b []byte) []byte {
	var tail []byte
	switch x := n.(type) {
	case *If, *Call:
	case *For:
		if bd := BodyDeps(x); !bd.Opaque {
			j, _ := encode(bd.Fields)
			tail = append(tail, `,"bdeps":`...)
			tail = append(tail, j...)
		}
	default:
		return b
	}
	d := Deps(n)
	if d.Opaque || len(b) < 2 || b[len(b)-1] != '}' {
		return b
	}
	j, _ := encode(d.Fields)
	out := append(append([]byte{}, b[:len(b)-1]...), `,"deps":`...)
	out = append(out, j...)
	out = append(out, tail...)
	return append(out, '}')
}

// MarshalJSON is the tree's JSON: its statics, and its dynamics, the nodes
// the engine guards with the fields they read.
func (t Tree) MarshalJSON() ([]byte, error) {
	ds := make([]json.RawMessage, len(t.D))
	for i, n := range t.D {
		b, err := encode(n)
		if err != nil {
			return nil, err
		}
		ds[i] = markDeps(n, b)
	}
	s := t.S
	if s == nil {
		s = []string{}
	}
	return encode(struct {
		S []string          `json:"s"`
		D []json.RawMessage `json:"d"`
	}{s, ds})
}
