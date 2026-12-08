package vuka

import "reflect"

// HTML is markup the page trusts, as full vuka's ui.RawHTML: a field of
// this type is written as is by innerHTML={field}, where any other string
// is escaped. Never put what a visitor typed in one.
//
//	Body vuka.HTML   // <div innerHTML={Body}/>
type HTML string

var htmlType = reflect.TypeFor[HTML]()

// kindHTML is a page's or a live component's markup field: plain state
// the manifest declares of kind "html". A stateless component's prop of
// this type reads as an escaped string: a template component can't know
// whether its caller trusts the value, so innerHTML={Prop} there is refused.
var kindHTML = registerKind(&kindSpec{
	name:    "html",
	state:   true,
	preset:  true,
	request: true,
	match:   func(f reflect.StructField, _ *depSet) bool { return f.Type == htmlType },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		fi.wire = "html"
		fi.paramType = "string"
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		d := map[string]any{"kind": "html"}
		if s.embedded {
			d["prop"] = true
		}
		return d
	},
})
