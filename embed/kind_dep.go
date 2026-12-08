package vuka

import "reflect"

// kindDep is an injected type: a pointer or an interface, set from the
// Provide registry or the Resolve adapter on every instance, never state.
var kindDep = registerKind(&kindSpec{
	name:   "dep",
	inject: true,
	match: func(f reflect.StructField, deps *depSet) bool {
		return deps != nil && deps.has(f.Type) || injectable(f.Type)
	},
	build: func(fi *fieldInfo, f reflect.StructField) error {
		fi.depType = f.Type
		return nil
	},
})
