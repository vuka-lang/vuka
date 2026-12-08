package hostir

import (
	"fmt"
	"reflect"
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

func init() {
	RegisterDeps(&Value{}, func(n Node) DepSet {
		if p := n.(*Value).P; len(p) > 0 {
			return DepSet{Fields: []string{p[0]}}
		}
		return DepSet{Opaque: true}
	})
	// Not yet analysed: rendered every time, as before.
	for _, n := range []Node{
		&Cat{}, &If{}, &For{}, &Send{}, &Submit{}, &Slot{}, &Upload{}, &Stream{}, &Rows{},
		&Call{}, &Children{}, &CSlot{}, &Act{}, &Await{}, &BindValue{}, &Island{}, &ExprValue{}, &Attribute{},
		&Style{}, &JS{}, &Bind{}, &BindAttr{}, &Kit{}, &FwdEl{}, &Spread{},
	} {
		RegisterDeps(n, opaque)
	}
}
