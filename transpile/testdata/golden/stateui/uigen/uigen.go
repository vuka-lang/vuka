// Package uigen is the golden cases' stand-in for github.com/vuka-lang/ui/v2/uigen:
// what the compiler's client state and tracked server state lower to, over
// stateui's states.
package uigen

import (
	"encoding/json"
	"reflect"
	"unsafe"

	"vukatest.local/stateui"
)

// Assign is tracked server state: Get, Set, Update; Writes counts the
// changes, as the real one marks itself changed.
type Assign[T any] struct {
	v T
	n int
}

func (a *Assign[T]) Get() T             { return a.v }
func (a *Assign[T]) Set(v T)            { a.v, a.n = v, a.n+1 }
func (a *Assign[T]) Update(f func(T) T) { a.v, a.n = f(a.v), a.n+1 }
func (a *Assign[T]) Writes() int        { return a.n }
func (a *Assign[T]) Version() uint64    { return uint64(a.n) }

func UseState[T any](initial T) stateui.State[T] { return stateui.GenState("", false, initial) }
func UsePageState[T any](initial T) stateui.State[T] {
	return stateui.GenState("", true, initial)
}
func State[T any](site string, initial T) stateui.State[T] {
	return stateui.GenState(site, false, initial)
}
func PageState[T any](site string, initial T) stateui.State[T] {
	return stateui.GenState(site, true, initial)
}

// States gives the zero stateui.State fields of the struct p points to a
// state each, named after the field.
func States(p any) {
	v := reflect.ValueOf(p).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		if s, ok := f.Interface().(interface{ Zero() bool }); ok && s.Zero() {
			f.Set(reflect.ValueOf(f.Interface().(interface{ Named(string) any }).Named(v.Type().Field(i).Name)))
		}
	}
	if fn := derivers[v.Type()]; fn != nil {
		fn(p)
	}
}

func Derived[T any](v T) stateui.State[T] { return stateui.GenDerived(v) }
func At[T, S any](s stateui.State[S], path string) stateui.State[T] {
	return stateui.GenAt[T](s, path)
}

func Not[T any](s stateui.State[T]) stateui.State[bool]        { return s.GenNot() }
func And[T any](s stateui.State[T], o any) stateui.State[bool] { return s.GenAnd(o) }
func Or[T any](s stateui.State[T], o any) stateui.State[bool]  { return s.GenOr(o) }
func Eq[T any](s stateui.State[T], o any) stateui.State[bool]  { return s.GenEq(o) }
func Ne[T any](s stateui.State[T], o any) stateui.State[bool]  { return s.GenNe(o) }
func Lt[T any](s stateui.State[T], o any) stateui.State[bool]  { return s.GenLt(o) }
func Le[T any](s stateui.State[T], o any) stateui.State[bool]  { return s.GenLe(o) }
func Gt[T any](s stateui.State[T], o any) stateui.State[bool]  { return s.GenGt(o) }
func Ge[T any](s stateui.State[T], o any) stateui.State[bool]  { return s.GenGe(o) }
func Plus[T any](s stateui.State[T], o any) stateui.State[T]   { return s.GenPlus(o) }
func Minus[T any](s stateui.State[T], o any) stateui.State[T]  { return s.GenMinus(o) }
func Mul[T any](s stateui.State[T], o any) stateui.State[T]    { return s.GenMul(o) }
func From[T any](x stateui.State[T]) stateui.Derived[T]        { return stateui.GenFrom(x) }
func Read[T any](d stateui.Derived[T]) stateui.State[T]        { return stateui.GenRead(d) }

// SyncedOf records each type's synced State fields, as SyncFields saw them.
var SyncedOf = map[string][]string{}

// SyncFields records that T's named State fields are synced (one state).
func SyncFields[T any](names ...string) {
	SyncedOf[reflect.TypeFor[T]().Name()] = names
}

// Synced marks a declared state synced and returns it.
func Synced[T any](s stateui.State[T]) stateui.State[T] { return s }

// SrvSet is a server write of a synced state: the replica takes v.
func SrvSet[T any](s stateui.State[T], v T) { s.GenSrvSet(v) }

// Ver is the state's write version, a guard dep.
func Ver[T any](s stateui.State[T]) uint64 { return s.GenVer() }

// Notified are the states whose writes notify a handler, by site.
var Notified = map[string]bool{}

func With[T any](s stateui.State[T], o any) { Notified[s.String()] = true }

var derivers = map[reflect.Type]func(any){}

// Derive registers fn, which sets the Derived fields of a *T: States runs
// it.
func Derive[T any](fn func(p *T)) { derivers[reflect.TypeFor[T]()] = func(p any) { fn(p.(*T)) } }

func Neg[T any](s stateui.State[T]) stateui.State[T]                    { return s.GenNeg() }
func Len[T any](s stateui.State[T]) stateui.State[int]                  { return s.GenLen() }
func Toggle(c stateui.Commands, s stateui.State[bool]) stateui.Commands { return s.GenToggle(c) }

type number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~float32 | ~float64
}

func Inc[T number](c stateui.Commands, s stateui.State[T]) stateui.Commands { return s.GenInc(c) }
func Dec[T number](c stateui.Commands, s stateui.State[T]) stateui.Commands { return s.GenDec(c) }

// Programs are the client programs registered, as the compiler wrote them.
var Programs []string

type Program struct{ src string }

func ClientProgram(src string, tmpls ...string) Program {
	Programs = append(Programs, src)
	return Program{src}
}

type ClientInputs struct{}

func (p Program) View(fn func(*ClientInputs) stateui.Node) Program { return p }

func ClientProps(in *ClientInputs, dst any) {}

func ClientSetState[T any](in *ClientInputs, name string, s *stateui.State[T]) {}

func ClientFrame[N any](slot int, n N) stateui.Node { return stateui.Child("") }

func ClientHole[T any](id int, v T) T { return v }

func ClientMount(p Program, vals ...any) stateui.Node { return stateui.Child("") }

func ClientChild(slot int, n stateui.Node) stateui.Node { return n }

type Scope struct{}

func ClientScope() Scope { return Scope{} }

func ClientIn(s Scope, slot int, n stateui.Node, keys ...any) stateui.Node { return n }

func ClientProto(slot int, n stateui.Node) any { return n }

func ClientSpot[T any](slot int, v T) stateui.State[T] { return stateui.GenDerived(v) }

// Fire is a program's expression read when the event fires.
func Fire(x string) Operand { return Operand{json.RawMessage(x)} }

// Operand is a value read when the event fires.
type Operand struct{ x json.RawMessage }

func (o Operand) MarshalJSON() ([]byte, error) {
	return append(append([]byte(`{"$x":`), o.x...), '}'), nil
}

// Effects declares effects for the chain's next push.
func Effects(c stateui.Commands, src string, fx ...stateui.Effect) stateui.Commands {
	return c.GenEffects(src, fx)
}

// Add is p's add of a fire-time value.
func Add(p stateui.PropPath, n any) stateui.Effect { return p.AddOf(n) }
