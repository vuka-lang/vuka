package vuka

import (
	"fmt"
	"reflect"
)

// kindStream is an append-only collection the engine sends once and
// forgets: only its recorded operations cross the bridge.
var kindStream = registerKind(&kindSpec{
	name:  "stream",
	match: func(f reflect.StructField, _ *depSet) bool { return isMarker(f.Type, "Stream[") },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		fi.key = f.Tag.Get("key")
		if fi.key == "" {
			fi.key = "id"
		}
		if l := f.Tag.Get("limit"); l != "" {
			if _, err := fmt.Sscanf(l, "%d", &fi.limit); err != nil {
				return fmt.Errorf("limit %q isn't a number", l)
			}
		}
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		d := map[string]any{"kind": "stream", "key": []string{fi.key}}
		if fi.limit > 0 {
			d["limit"] = fi.limit
		}
		return d
	},
	drain: func(fv reflect.Value) []streamOp { return fv.Addr().Interface().(streamField).takeOps() },
})
