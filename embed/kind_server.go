package vuka

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// kindServer is a live component's own state: an unexported field, kept
// per instance on the server between its events, as in full vuka. The
// engine holds the value as JSON between calls, so the bridge reads and
// writes the unexported field through reflect. An unexported pointer or
// interface is an injected dependency instead.
//
// The field's type must have a JSON form. The tag `default:"3"` (a JSON
// value) is what a new instance starts with, else the zero value or the
// registered struct's; `vuka:"-"` keeps a field out of the state, back to
// its zero value on every call.
var kindServer = registerKind(&kindSpec{
	name:   "server",
	state:  true,
	preset: true,
	build: func(fi *fieldInfo, f reflect.StructField) error {
		if err := jsonable(f.Type, map[reflect.Type]bool{}); err != nil {
			return fmt.Errorf("%w: its own state travels as JSON; tag it `vuka:\"-\"` to start every call from its zero value", err)
		}
		fi.wire = wireOf(f.Type)
		if d := f.Tag.Get("default"); d != "" {
			var v any
			if err := json.Unmarshal([]byte(d), &v); err != nil {
				return fmt.Errorf("default %q isn't JSON", d)
			}
			fi.initial = v
		}
		if f.Tag.Get("defer") != "" {
			return fmt.Errorf("defer: only a page's plain exported field loads after the first paint")
		}
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		return map[string]any{"kind": fi.wire}
	},
})

// privateOf classifies an unexported field of a live component.
func privateOf(f reflect.StructField, deps *depSet) (*fieldInfo, error) {
	if f.Tag.Get("vuka") == "-" {
		return nil, nil
	}
	fi := &fieldInfo{name: f.Name, idx: f.Index}
	if f.Type == reflect.TypeFor[Upload]() {
		fi.kind = kindUpload
		return fi, kindUpload.spec().build(fi, f)
	}
	if isMarker(f.Type, "Form[") {
		fi.kind = kindForm
		return fi, kindForm.spec().build(fi, f)
	}
	if (deps != nil && deps.has(f.Type)) || injectable(f.Type) {
		fi.kind = kindDep
		return fi, kindDep.spec().build(fi, f)
	}
	fi.kind = kindServer
	return fi, kindServer.spec().build(fi, f)
}
