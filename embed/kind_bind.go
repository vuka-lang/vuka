package vuka

import (
	"fmt"
	"reflect"
	"time"
)

// kindBind is a field the markup's bind:value inputs write.
var kindBind = registerKind(&kindSpec{
	name:    "bind",
	state:   true,
	preset:  true,
	request: true,
	match:   func(f reflect.StructField, _ *depSet) bool { return isMarker(f.Type, "Bind[") },
	val:     func(fv reflect.Value) reflect.Value { return fv.Field(0) },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		fi.wire = wireOf(f.Type.Field(0).Type)
		if d := f.Tag.Get("debounce"); d != "" {
			dd, err := time.ParseDuration(d)
			if err != nil {
				return fmt.Errorf("debounce %q isn't a duration", d)
			}
			fi.debounce = dd
		}
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		bind := map[string]any{}
		if fi.debounce > 0 {
			bind["debounce"] = fi.debounce.Milliseconds()
		}
		return map[string]any{"kind": fi.wire, "bind": bind}
	},
})
