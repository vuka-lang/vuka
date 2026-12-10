package vuka

import (
	"encoding/json"
	"fmt"
	"strings"
)

// URL is a field bound from the page's URL: the path parameter of its
// lowercased name when the route has one, else the query parameter. The
// tag `url:"name"` renames it.
//
//	Room vuka.URL[string]   // /rooms/{room} binds it, or ?room=
type URL[T any] struct{ V T }

// Url is URL, under the name it had.
type Url[T any] = URL[T]

// Get is the bound value.
func (u URL[T]) Get() T { return u.V }

func (u URL[T]) MarshalJSON() ([]byte, error)  { return json.Marshal(u.V) }
func (u *URL[T]) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &u.V) }

// State is browser state, as full vuka's ui.State: a value the browser
// holds and writes with no round trip. The markup reads it as a plain
// variable and writes it by assignment in an on… attribute
// (onClick={open = !open}); the server renders its initial value, and the
// browser follows it from there.
//
//	Open vuka.State[bool]                        // starts false
//	Tab  vuka.State[string] `default:"\"all\""`   // starts "all"
//
// A method reads the value the browser holds with Get, as of the event
// that called it, and writes one with Set, which the browser takes with
// the reply. The tags:
//
//	default:"…"    the initial value, JSON
//	keep:"key"     keeps it in the browser's localStorage under the key
//	shared:"true"  sends its writes to the page's other tabs
//	scope:"page"   one value every component of the page shares by name,
//	               browser-only: a method can't read it
//	notify:"OnTab" calls the method with each value the browser writes,
//	               paced by debounce:"300ms" or throttle:"1s"
//
// State is the browser's: never trust a value of it for authorization.
// A live component's own state, kept on the server per instance, is an
// unexported field of another type:
//
//	count int `default:"3"`   // {count} in markup
type State[T any] struct{ V T }

// Get is the current value.
func (s State[T]) Get() T { return s.V }

// Set changes the value the browser shows once the reply is applied.
func (s *State[T]) Set(v T) { s.V = v }

func (s State[T]) MarshalJSON() ([]byte, error)  { return json.Marshal(s.V) }
func (s *State[T]) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &s.V) }

// Derived is a value the browser computes from states and keeps, as full
// vuka's ui.Derived: a cart's total from its count and price. The tag
// `from` is the expression, written as markup writes one with the struct's
// states by their names; the browser runs !, -, &&, ||, comparisons, +, -,
// * and len. It is read in markup as a state is and never written.
//
//	Count vuka.State[int]
//	Price vuka.State[int]
//	Total vuka.Derived[int]  `from:"Count * Price"`
//	Over  vuka.Derived[bool] `from:"Total > 100"`
type Derived[T any] struct{ V T }

// Get is the value as the server renders it.
func (d Derived[T]) Get() T { return d.V }

func (d Derived[T]) MarshalJSON() ([]byte, error)  { return json.Marshal(d.V) }
func (d *Derived[T]) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &d.V) }

// Bind is a field written by the markup's bind:value inputs: the browser
// writes it as the visitor types, the server sees the written value in
// every call. The tag `debounce:"300ms"` paces the writes; a page with
// an OnChange method is told each write.
type Bind[T any] struct{ V T }

// Get is the current value.
func (b Bind[T]) Get() T { return b.V }

// Set changes the value the next render shows.
func (b *Bind[T]) Set(v T) { b.V = v }

func (b Bind[T]) MarshalJSON() ([]byte, error)   { return json.Marshal(b.V) }
func (b *Bind[T]) UnmarshalJSON(b2 []byte) error { return json.Unmarshal(b2, &b.V) }

// Stream is an append-only collection the engine sends once and forgets:
// rows go to the browser as operations, never back to the server. The
// tag `key:"id"` names the row field that keys it (default "id"),
// `limit:"200"` caps the rows the browser keeps.
//
// Operations recorded during a call ride its result.
type Stream[T any] struct {
	ops []streamOp
}

type streamOp struct {
	Op   string
	Rows []any
	Keys []any
	At   int
}

// Insert appends rows.
func (s *Stream[T]) Insert(rows ...T) { s.op("insert", rows, nil, 0) }

// Prepend puts rows first.
func (s *Stream[T]) Prepend(rows ...T) { s.op("prepend", rows, nil, 0) }

// InsertAt inserts rows at index at.
func (s *Stream[T]) InsertAt(at int, rows ...T) { s.op("insert_at", rows, nil, at) }

// Delete removes the rows with the given keys.
func (s *Stream[T]) Delete(keys ...any) { s.op("delete", nil, keys, 0) }

// Reset replaces the stream with rows.
func (s *Stream[T]) Reset(rows ...T) { s.op("reset", rows, nil, 0) }

func (s *Stream[T]) op(op string, rows []T, keys []any, at int) {
	var anyRows []any
	for _, r := range rows {
		anyRows = append(anyRows, r)
	}
	s.ops = append(s.ops, streamOp{Op: op, Rows: anyRows, Keys: keys, At: at})
}

// take drains the recorded operations.
func (s *Stream[T]) take() []streamOp {
	ops := s.ops
	s.ops = nil
	return ops
}

// streamField is how the host bridge drains a stream without its type
// parameter.
type streamField interface{ takeOps() []streamOp }

func (s *Stream[T]) takeOps() []streamOp { return s.take() }

// Invalid is an event's field errors: by the submitted field's name, ""
// for the form's own. Returned from an event (or wrapped), the submit is
// refused, the state keeps what was sent, and the errors render where
// the markup shows them.
type Invalid map[string][]string

// Field adds an error to a field and returns v, for chaining.
func (v Invalid) Field(name, msg string) Invalid {
	v[name] = append(v[name], msg)
	return v
}

// Any reports whether v holds any error.
func (v Invalid) Any() bool { return len(v) > 0 }

func (v Invalid) Error() string {
	var names []string
	for k := range v {
		names = append(names, k)
	}
	return "invalid: " + strings.Join(names, ", ")
}

// Redirect is an error a guard (or Mount) returns to send the visitor
// elsewhere instead of the page.
func Redirect(url string) error { return &redirectErr{url} }

type redirectErr struct{ url string }

func (r *redirectErr) Error() string { return "redirect to " + r.url }

// Message is a broadcast delivered to a page's Info: the topic it rode
// and its data as JSON. A change of who is on a topic the page subscribes
// to is one too: Presence set, Data empty.
type Message struct {
	Topic string
	// Event names what happened, when the publisher said (see Event).
	Event string
	Data  json.RawMessage
	// Presence is who joined and left the topic, for a presence change.
	Presence *PresenceDiff
}

// Event is data for App.Publish that names the event it carries: the
// page's Info gets Message.Event with the data. It is plain JSON on the
// wire, so it crosses a relay.
func Event(name string, data any) any {
	return map[string]any{eventKey: name, "data": data}
}

const eventKey = "$event"

// Decode reads the message's data into v.
func (m Message) Decode(v any) error {
	if len(m.Data) == 0 {
		return fmt.Errorf("embed: the message carries no data")
	}
	return json.Unmarshal(m.Data, v)
}

// User is a signed-in identity as pages and guards see it (ctx.user in
// markup): the id, the permissions gates match (wildcards: "orders.*"),
// and Data, the embedding program's own user record, which templates
// read fields of (ctx.user.name renders Data's "name").
type User struct {
	ID    string
	Name  string
	Perms []string
	Data  any
}

// Attr is one attribute a component's tag passed on: its name, and its
// value as a Go component's attribute takes one.
type Attr struct {
	Name  string
	Value any
}

// Attrs is a component's field that takes every attribute its tag passes
// on, where a template component otherwise passes them to its forward
// element; its markup spreads them on an element, {Attrs...}.
type Attrs []Attr

// Fallthrough is a component's field that takes what its tag passes on, as
// full vuka's ui.Fallthrough: a component that declares it writes the
// attributes itself, where its markup puts them, instead of the forward
// element taking them:
//
//	<div {Fallthrough.Attrs()...} class={Fallthrough.Merge("card ", Tone)}>
//
// Attrs() are the caller's attributes but its class, All() with it,
// Class() its classes, Merge(own…) the element's own class merged with
// them, Has(name) whether the caller sets an attribute and Or(name, v) v
// unless it does. The engine fills the field from the tag: no Go code
// builds a component to render, so none sets it (see the guide).
type Fallthrough []Attr
