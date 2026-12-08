package vuka

import (
	"fmt"
	"reflect"
)

// kindState is vuka.State[T], browser state as in full vuka's ui.State.
// It is refused until the browser-state workstream lands, so no release
// carries the name with another meaning.
var kindState = registerKind(&kindSpec{
	name:  "state",
	match: func(f reflect.StructField, _ *depSet) bool { return isMarker(f.Type, "State[") },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		return fmt.Errorf("vuka.State is browser state, which this build doesn't have yet; a live component's own state is an unexported field (count int)")
	},
})
