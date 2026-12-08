package vuka

import "reflect"

// Action is what an event does, as full vuka's ui.Action: a prop of this
// type takes, from a tag, a server event, a chain of browser commands or
// signal statements, under its own name or an on… attribute named like it,
// and the component forwards it to an element with onClick={OnClick}:
//
//	type Chip struct {
//		vuka.Component
//		Label   string
//		OnClick vuka.Action
//	}
//
//	<button class="chip" onClick={OnClick}>{Label}</button>
//	<Chip label="Manage" onClick={Select(id)}/>
//
// An action is no state: it is the binding the tag gave, in the scope it
// was written in. A tag that leaves it out forwards nothing.
type Action struct{}

// JSChain is an Action, as full vuka's ui.JSChain is a prop of browser
// commands: a host component takes them through the same prop.
type JSChain = Action

var actionType = reflect.TypeFor[Action]()

var kindAction = registerKind(&kindSpec{
	name:  "action",
	match: func(f reflect.StructField, _ *depSet) bool { return f.Type == actionType },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		fi.paramType = "action"
		return nil
	},
})
