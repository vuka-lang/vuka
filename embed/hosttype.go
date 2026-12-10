package vuka

import (
	"encoding"
	"reflect"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// hostType is the Go type of the struct s, as its markup reads it: the
// compiler checks each member a path names and writes it as the state
// holds it, by its JSON name.
func (s *pageSchema) hostType() *transpile.HostType {
	b := &typeBuilder{seen: map[reflect.Type]*transpile.HostType{}}
	root := &transpile.HostType{Name: s.typ.String(), Kind: transpile.TypeStruct}
	v := reflect.New(s.typ).Elem()
	for _, fi := range s.fieldsOf(isManifest) {
		ft := &transpile.HostType{Name: fi.kind.spec().name, Kind: transpile.TypeAny}
		switch fv := fi.valueOf(v.FieldByIndex(fi.idx)); {
		case valueKinds[fi.kind.spec().name]:
			ft = b.of(fv.Type())
		case fi.kind == kindPresence:
			ft = b.of(fv.Interface().(presenceList).listType())
		}
		root.Fields = append(root.Fields, transpile.HostField{Name: fi.name, Wire: fi.name, Type: ft})
	}
	for _, n := range s.computedNames() {
		root.Methods = append(root.Methods, transpile.HostMethod{Name: n, Result: b.of(s.computed[n].Type.Out(0))})
	}
	return root
}

// valueKinds are the kinds whose state is their value's JSON, read by
// paths into it; another kind's members are the engine's (a form's dirty).
var valueKinds = map[string]bool{"plain": true, "server": true, "url": true, "bind": true, "html": true, "state": true}

type typeBuilder struct {
	seen map[reflect.Type]*transpile.HostType
}

var (
	jsonMarshalerType = reflect.TypeFor[interface{ MarshalJSON() ([]byte, error) }]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

// of is t as markup reads it: a pointer as what it points to, a type with
// its own JSON form unchecked.
func (b *typeBuilder) of(t reflect.Type) *transpile.HostType {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if h, ok := b.seen[t]; ok {
		return h
	}
	h := &transpile.HostType{Name: t.String()}
	if t.Name() == "" && t.Kind() == reflect.Struct {
		h.Name = "struct{…}"
	}
	b.seen[t] = h
	if t.Implements(jsonMarshalerType) || reflect.PointerTo(t).Implements(jsonMarshalerType) ||
		t.Kind() == reflect.Struct && (t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)) {
		h.Kind = transpile.TypeAny
		return h
	}
	switch t.Kind() {
	case reflect.Struct:
		h.Kind = transpile.TypeStruct
		b.fields(h, t)
		h.Methods = b.methods(t)
	case reflect.Slice, reflect.Array:
		h.Kind, h.Elem = transpile.TypeList, b.of(t.Elem())
	case reflect.Map:
		h.Kind, h.Elem = transpile.TypeMap, b.of(t.Elem())
	case reflect.Interface:
		h.Kind = transpile.TypeAny
	default:
		h.Kind = transpile.TypeBasic
	}
	return h
}

// fields adds t's fields to h, an embedded struct's promoted as
// encoding/json promotes them.
func (b *typeBuilder) fields(h *transpile.HostType, t reflect.Type) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			et := f.Type
			for et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct {
				b.fields(h, et)
				continue
			}
		}
		wire := f.Name
		switch {
		case !f.IsExported() || tag == "-":
			wire = ""
		case name != "":
			wire = name
		}
		if h.Fields != nil && slicesHasField(h.Fields, f.Name) {
			continue // a shallower field of the name wins
		}
		h.Fields = append(h.Fields, transpile.HostField{Name: f.Name, Wire: wire, Type: b.of(f.Type)})
	}
}

func slicesHasField(fs []transpile.HostField, name string) bool {
	for _, f := range fs {
		if f.Name == name {
			return true
		}
	}
	return false
}

// methods are t's exported methods returning one value, or a value and an
// error: what a step over a computed method's result calls.
func (b *typeBuilder) methods(t reflect.Type) []transpile.HostMethod {
	var out []transpile.HostMethod
	pt := reflect.PointerTo(t)
	for i := 0; i < pt.NumMethod(); i++ {
		m := pt.Method(i)
		n := m.Type.NumOut()
		if n == 0 || n > 2 || n == 2 && !m.Type.Out(1).Implements(errType) {
			continue
		}
		out = append(out, transpile.HostMethod{Name: m.Name, Result: b.of(m.Type.Out(0))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
