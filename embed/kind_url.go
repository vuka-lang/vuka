package vuka

import (
	"reflect"
	"strings"
)

// kindURL is a field bound from the page's URL.
var kindURL = registerKind(&kindSpec{
	name:    "url",
	state:   true,
	preset:  true,
	request: true,
	match:   func(f reflect.StructField, _ *depSet) bool { return isMarker(f.Type, "URL[") },
	val:     func(fv reflect.Value) reflect.Value { return fv.Field(0) },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		fi.wire = wireOf(f.Type.Field(0).Type)
		fi.url = f.Tag.Get("url")
		if fi.url == "" {
			fi.url = lowerFirst(f.Name)
		}
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		return map[string]any{"kind": fi.wire, "url": fi.url}
	},
})

// isMarker reports whether t is one of this package's generic markers,
// by the prefix of its name (URL[, Bind[, Stream[…).
func isMarker(t reflect.Type, prefix string) bool {
	return strings.HasPrefix(t.Name(), prefix) && t.PkgPath() == pkgPath
}
