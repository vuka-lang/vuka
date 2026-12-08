package vuka

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"unsafe"
)

// kindSpec is one kind of field a page or component struct holds: how a
// field's type is recognised, what the manifest declares for it, and how
// its value crosses the bridge. Each kind lives in its own kind_<name>.go
// file and joins the registry from an init with registerKind, so a new
// kind touches no shared switch.
//
// A kind that keeps the defaults is plain JSON state: the field's value
// (val) is decoded from the state the engine sent and encoded after the
// call.
type kindSpec struct {
	name string
	// match reports whether the field is of this kind. Kinds are asked in
	// registration order; the first to match owns the field. A field no
	// kind matches is plain state.
	match func(f reflect.StructField, deps *depSet) bool
	// build reads the field's tags into fi, or refuses the field.
	build func(fi *fieldInfo, f reflect.StructField) error
	// manifest is the field's declaration in the manifest's state map;
	// nil leaves the field out of it and out of the template's names.
	manifest func(s *pageSchema, fi *fieldInfo) map[string]any
	// val is the reflect.Value the field's JSON shape lives in (the
	// marker's inner value, an unexported field made settable); nil is
	// the field itself.
	val func(fv reflect.Value) reflect.Value
	// hydrate replaces the JSON decode of the state the engine sent.
	hydrate func(fv reflect.Value, fi *fieldInfo, raw any) error
	// emit replaces the JSON encode of the field after a call.
	emit func(fv reflect.Value, fi *fieldInfo) any
	// drain takes the stream operations a call recorded on the field.
	drain func(fv reflect.Value) []streamOp
	// state: the engine holds the field's value between calls, so it is
	// sent to every call and read back from its result.
	state bool
	// preset: the registered prototype's non-zero value (or the default
	// tag's) is the field's value on a fresh instance.
	preset bool
	// request: a URL bind or a Render's props may set the field.
	request bool
	// inject: the field is a dependency, set on every instance.
	inject bool
}

// kindTable is the registry, indexed by fieldKind.
var kindTable []*kindSpec

// matchOrder is the kinds in the order their matches are tried.
var matchOrder []fieldKind

// registerKind adds a kind and returns its id. Other files register their
// kinds from an init, after the built-ins.
func registerKind(spec *kindSpec) fieldKind {
	k := fieldKind(len(kindTable))
	kindTable = append(kindTable, spec)
	if spec.match != nil {
		matchOrder = append(matchOrder, k)
	}
	return k
}

func (k fieldKind) spec() *kindSpec { return kindTable[k] }

// classify finds the kind of a field and builds its fieldInfo.
func classify(f reflect.StructField, deps *depSet) (*fieldInfo, error) {
	if f.Tag.Get("vuka") == "-" {
		return nil, nil
	}
	fi := &fieldInfo{name: f.Name, idx: f.Index, kind: kindPlain}
	for _, o := range strings.Split(f.Tag.Get("vuka"), ",") {
		fi.class = fi.class || strings.TrimSpace(o) == "class"
	}
	fi.required = requiredTag(f)
	fi.typ, fi.field = f.Type, f
	for _, k := range matchOrder {
		if kindTable[k].match(f, deps) {
			fi.kind = k
			break
		}
	}
	if b := fi.kind.spec().build; b != nil {
		if err := b(fi, f); err != nil {
			return nil, err
		}
	}
	return fi, nil
}

// requiredTag reports whether a field is tagged vuka:"required".
func requiredTag(f reflect.StructField) bool {
	for _, o := range strings.Split(f.Tag.Get("vuka"), ",") {
		if strings.TrimSpace(o) == "required" {
			return true
		}
	}
	return false
}

// settable makes an unexported field writable, as full vuka's generated
// code writes a component's own fields.
func settable(fv reflect.Value) reflect.Value {
	if fv.CanSet() || !fv.CanAddr() {
		return fv
	}
	return reflect.NewAt(fv.Type(), unsafe.Pointer(fv.UnsafeAddr())).Elem()
}

// valueOf is the value of a field that holds its JSON shape.
func (fi *fieldInfo) valueOf(fv reflect.Value) reflect.Value {
	fv = settable(fv)
	if v := fi.kind.spec().val; v != nil {
		return v(fv)
	}
	return fv
}

// set writes the state the engine sent into the field.
func (fi *fieldInfo) set(fv reflect.Value, raw any) error {
	if h := fi.kind.spec().hydrate; h != nil {
		return h(settable(fv), fi, raw)
	}
	if fi.codec != nil && fi.codec.dec != nil {
		if p := fi.fastPtr(fv); p != nil && fi.codec.dec(p, raw) == nil {
			return nil
		}
		fi.valueOf(fv).SetZero() // a part written before it failed is no part of the JSON path's
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, fi.valueOf(fv).Addr().Interface())
}

// get is the field's value as the state the engine holds.
func (fi *fieldInfo) get(fv reflect.Value) any {
	if e := fi.kind.spec().emit; e != nil {
		return e(settable(fv), fi)
	}
	if fi.codec != nil {
		if p := fi.fastPtr(fv); p != nil {
			return fi.codec.enc(p)
		}
	}
	return jsonValue(fi.valueOf(fv).Interface())
}

// fieldValue is the field's Go value on the wire: markers unwrap to their
// inner value.
func fieldValue(v reflect.Value, fi *fieldInfo) any {
	return fi.valueOf(v).Interface()
}

func (fi *fieldInfo) is(f func(*kindSpec) bool) bool { return f(fi.kind.spec()) }

// fieldsOf are the fields whose kind passes f.
func (s *pageSchema) fieldsOf(f func(*kindSpec) bool) []*fieldInfo {
	var out []*fieldInfo
	for _, fi := range s.fields {
		if f(fi.kind.spec()) {
			out = append(out, fi)
		}
	}
	return out
}

func isState(k *kindSpec) bool    { return k.state }
func isManifest(k *kindSpec) bool { return k.manifest != nil }
func isRequest(k *kindSpec) bool  { return k.request }

// jsonable reports why a value of t can't be held between events: the
// engine keeps a component's own state as JSON.
func jsonable(t reflect.Type, seen map[reflect.Type]bool) error {
	if seen[t] {
		return nil
	}
	seen[t] = true
	if t.Implements(jsonMarshaler) || reflect.PointerTo(t).Implements(jsonMarshaler) {
		return nil
	}
	switch t.Kind() {
	case reflect.Func, reflect.Chan, reflect.Complex64, reflect.Complex128, reflect.UnsafePointer:
		return fmt.Errorf("a %s has no JSON form", t.Kind())
	case reflect.Ptr, reflect.Slice, reflect.Array:
		return jsonable(t.Elem(), seen)
	case reflect.Map:
		return jsonable(t.Elem(), seen)
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if f := t.Field(i); f.IsExported() && f.Tag.Get("json") != "-" {
				if err := jsonable(f.Type, seen); err != nil {
					return fmt.Errorf("%s.%s: %w", t, f.Name, err)
				}
			}
		}
	}
	return nil
}

var jsonMarshaler = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
