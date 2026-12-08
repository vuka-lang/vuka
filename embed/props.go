package vuka

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// Optional is a prop that may be absent, as full vuka's Option[T] (named Optional here: vuka.Option is the app's option type): a tag that
// sets it with a plain T gives Some, and one that leaves it out gives None.
// On the wire it is the T or null; in markup None is T's zero value, text
// shows nothing and a condition is false.
//
//	type Note struct {
//		vuka.Component
//		Text vuka.Optional[string]
//	}
//
//	<components.Note text="plain"/>      Some("plain")
//	<components.Note/>                   None
type Optional[T any] struct {
	v  T
	ok bool
}

// Some is an Optional holding v.
func Some[T any](v T) Optional[T] { return Optional[T]{v, true} }

// None is an Optional holding nothing.
func None[T any]() Optional[T] { return Optional[T]{} }

func (o Optional[T]) IsSome() bool { return o.ok }
func (o Optional[T]) IsNone() bool { return !o.ok }

// Value is the T, its zero value for None.
func (o Optional[T]) Value() T { return o.v }

// UnwrapOr is the T, or def for None.
func (o Optional[T]) UnwrapOr(def T) T {
	if o.ok {
		return o.v
	}
	return def
}

func (o Optional[T]) MarshalJSON() ([]byte, error) {
	if !o.ok {
		return []byte("null"), nil
	}
	return json.Marshal(o.v)
}

func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*o = Optional[T]{}
		return nil
	}
	if err := json.Unmarshal(b, &o.v); err != nil {
		return err
	}
	o.ok = true
	return nil
}

func (Optional[T]) optionalElem() reflect.Type { return reflect.TypeFor[T]() }

type optionalOf interface{ optionalElem() reflect.Type }

// optionalElemOf is T of an Optional[T] type, nil for another type.
func optionalElemOf(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Struct && t.Implements(reflect.TypeFor[optionalOf]()) {
		return reflect.Zero(t).Interface().(optionalOf).optionalElem()
	}
	return nil
}

// AutoID is a component's id prop, as full vuka's ui.AutoID: a tag that
// leaves it out gets an id named by its place, unique on the page and the
// same in every render, so two dialogs never share one and a patch never
// renames it. A tag that sets it, id="confirm", sets the id.
//
//	type Dialog struct {
//		vuka.Component
//		ID vuka.AutoID
//	}
//
//	<dialog id={ID} aria-labelledby={ID.Suffix("title")}>
//
// An empty id writes no attribute, and has no parts. A stateless component
// takes an AutoID; a live one does not yet.
type AutoID string

// Suffix is the id of a part: the id, a dash and part.
func (id AutoID) Suffix(part string) AutoID {
	if id == "" {
		return ""
	}
	return id + "-" + AutoID(part)
}

func (id AutoID) String() string { return string(id) }

var autoIDType = reflect.TypeFor[AutoID]()

// defaultOf is the tag's default= value.
func defaultOf(f reflect.StructField) (string, bool) {
	for _, o := range strings.Split(f.Tag.Get("vuka"), ",") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(o), "default="); ok {
			return v, true
		}
	}
	return "", false
}

// propsOf are a component's props with what its tags are checked against:
// defaults, the constants of a defined type, Option and AutoID. The
// constants are read from the module's source where the app checks its
// markup (Dev, Check); without it a prop of such a type takes any value.
func (a *App) propsOf(s *pageSchema, live bool) ([]transpile.HostParam, error) {
	ps := paramsOf(s)
	var set *embedimports.Set
	loaded := false
	for i := range ps {
		f := s.fieldNamed(ps[i].Name)
		if f == nil || f.typ == nil {
			continue
		}
		t := f.typ
		if el := optionalElemOf(t); el != nil {
			ps[i].Optional, t = true, el
		}
		if t == autoIDType {
			ps[i].AutoID = true
			if live {
				return nil, fmt.Errorf("embed: component %s.%s is a vuka.AutoID, and %s is live: a live component takes no AutoID yet; use a stateless component", s.name, f.name, s.name)
			}
		}
		var en *transpile.HostEnum
		if t.Name() != "" && t.PkgPath() != "" && (t.Kind() == reflect.String || t.Kind() >= reflect.Int && t.Kind() <= reflect.Uint64 && t.Kind() != reflect.Uintptr) {
			if !loaded {
				loaded = true
				if root := moduleRoot(&a.cfg); root != "" && a.cfg.checkImports {
					set, _ = embedimports.Load(root, importPathsOfProps(s)...)
				}
			}
			if set != nil {
				if e := embedimports.EnumOf(set, t.PkgPath(), t.Name()); e != nil {
					en = &transpile.HostEnum{Type: e.Type, Open: e.Open}
					for _, v := range e.Values {
						en.Values = append(en.Values, transpile.HostEnumValue{Name: v.Name, Value: v.Value})
					}
					ps[i].Enum = en
				}
			}
		}
		if val, ok := defaultOf(f.field); ok {
			v, err := parseDefault(s.name, f, t, val, en)
			if err != nil {
				return nil, err
			}
			ps[i].Default, ps[i].HasDefault = v, true
		}
	}
	return ps, nil
}

// importPathsOfProps are the packages the component's props' types are
// declared in.
func importPathsOfProps(s *pageSchema) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range s.fields {
		if f.typ == nil {
			continue
		}
		t := f.typ
		if el := optionalElemOf(t); el != nil {
			t = el
		}
		if p := t.PkgPath(); p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// parseDefault reads a default as the type t of the prop f: a string's
// text, a number, true or false, or one of the type's constants by name
// (known where the module's source is read).
func parseDefault(comp string, f *fieldInfo, t reflect.Type, val string, en *transpile.HostEnum) (any, error) {
	bad := func(msg string) (any, error) {
		return nil, fmt.Errorf("embed: component %s.%s: %s", comp, f.name, msg)
	}
	tname := t.String()
	switch {
	case f.required:
		return bad("default=" + val + " beside required: a tag that leaves the prop out gets its default, so it is never missing; drop one")
	case val == "":
		return bad("default= takes a value: default=button")
	}
	if en != nil {
		for _, v := range en.Values {
			if v.Name == val {
				return v.Value, nil
			}
		}
	}
	var v any
	switch k := t.Kind(); {
	case k == reflect.String:
		v = val
	case k == reflect.Bool:
		b, err := strconv.ParseBool(val)
		if err != nil {
			return bad("default=" + val + " isn't a bool: true or false, as " + tname + " takes")
		}
		v = b
	case k >= reflect.Int && k <= reflect.Int64 || k >= reflect.Uint && k <= reflect.Uint64:
		n, err := strconv.ParseInt(val, 0, 64)
		if err != nil {
			return bad("default=" + val + " isn't an integer, as " + tname + " takes")
		}
		v = float64(n)
	case k == reflect.Float32 || k == reflect.Float64:
		n, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return bad("default=" + val + " isn't a number, as " + tname + " takes")
		}
		v = n
	default:
		return bad("default=" + val + ": " + tname + " takes no default; a default is a string, a number, a bool, or a constant of the field's package")
	}
	if en != nil && !en.Open {
		found := false
		var vals []string
		for _, e := range en.Values {
			found = found || fmt.Sprint(e.Value) == fmt.Sprint(v)
			vals = append(vals, fmt.Sprintf("%v", e.Value))
		}
		if !found {
			return bad("default=" + val + " is none of " + en.Type + "'s constants: " + strings.Join(vals, ", "))
		}
	}
	return v, nil
}

// fieldNamed is the schema's field of that name, nil for none.
func (s *pageSchema) fieldNamed(name string) *fieldInfo {
	for _, f := range s.fields {
		if f.name == name {
			return f
		}
	}
	return nil
}
