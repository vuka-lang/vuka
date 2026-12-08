package vuka

import "reflect"

// kindPlain is a string, number, bool, slice, map or struct: host state,
// a page's own and a component's prop.
var kindPlain = registerKind(&kindSpec{
	name:    "plain",
	state:   true,
	preset:  true,
	request: true,
	build: func(fi *fieldInfo, f reflect.StructField) error {
		fi.wire = wireOf(f.Type)
		fi.paramType = paramType(f.Type)
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		d := map[string]any{"kind": fi.wire}
		if s.embedded {
			d["prop"] = true
			if fi.typ == autoIDType {
				d["autoid"] = true
			}
		}
		return d
	},
})

// kindPageEmbed and kindSkip mark fields no state is kept for: the
// embedded Component, and one left out.
var (
	kindPageEmbed = registerKind(&kindSpec{name: "component"})
	kindSkip      = registerKind(&kindSpec{name: "skip"})
)
