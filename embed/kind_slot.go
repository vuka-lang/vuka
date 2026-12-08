package vuka

import (
	"reflect"
	"slices"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// Node is markup a caller writes inside a component's tag, as full vuka's
// ui.Node. A component field of this type is a slot, filled by a
// <slot:name> in the tag (Children, by the tag's own content); a func
// returning a Node is a scoped slot, whose parameters the caller names with
// let; a slice of structs holding slots is a repeated slot, one
// <slot:column> per element:
//
//	type Panel struct {
//		vuka.Component
//		Title   string
//		Actions vuka.Node                    // <slot:actions>…</slot:actions>, {Actions}
//		Row     func(Task, int) vuka.Node    // <slot:row let={t, i}>…</slot:row>, {Row(t, i)}
//		Columns []Column                     // <slot:column header="Name" let={r}>…</slot:column>
//		Footer  vuka.Node `vuka:"required"`   // every tag fills it (E0158)
//	}
//
// A slot is no state: it is the markup the tag gave, in the scope it was
// written in.
type Node struct{}

var nodeType = reflect.TypeFor[Node]()

// slotOf is how a field of type t takes a slot, nil when it takes none.
func slotOf(t reflect.Type) *transpile.HostSlot { return slotIn(t, nil) }

// slotIn is slotOf with the element types being read: a struct holding a
// slice of itself (a tree) is no repeated slot.
func slotIn(t reflect.Type, open []reflect.Type) *transpile.HostSlot {
	switch t.Kind() {
	case reflect.Struct:
		if t == nodeType {
			return &transpile.HostSlot{Kind: 'n'}
		}
	case reflect.Func:
		if !t.IsVariadic() && t.NumOut() == 1 && t.Out(0) == nodeType {
			return &transpile.HostSlot{Kind: 'f', Args: t.NumIn()}
		}
	case reflect.Slice:
		if e := t.Elem(); e.Kind() == reflect.Struct && e != nodeType {
			if slices.Contains(open, e) {
				return nil
			}
			return repeatedIn(e, append(open, e))
		}
	}
	return nil
}

// repeatedOf is a slice's element as a repeated slot's: its fields, and the
// one its content fills (a func returning a Node, else Children, else its
// one Node), nil for a struct that holds no slot.
func repeatedOf(e reflect.Type) *transpile.HostSlot { return repeatedIn(e, []reflect.Type{e}) }

func repeatedIn(e reflect.Type, open []reflect.Type) *transpile.HostSlot {
	sl := &transpile.HostSlot{Kind: 'r', Args: -1}
	var fns, nodes []string
	holds := false
	for i := 0; i < e.NumField(); i++ {
		f := e.Field(i)
		if !f.IsExported() {
			continue
		}
		p := transpile.HostParam{Name: f.Name, Type: paramType(f.Type), Required: requiredTag(f)}
		if s := slotIn(f.Type, open); s != nil && s.Kind != 'r' {
			p.Slot, p.Type, holds = s, "slot", true
			if s.Kind == 'f' {
				fns = append(fns, f.Name)
			} else {
				nodes = append(nodes, f.Name)
			}
		}
		sl.Elem = append(sl.Elem, p)
	}
	if !holds {
		return nil
	}
	switch {
	case len(fns) == 1:
		sl.Content = fns[0]
	case contains(nodes, "Children"):
		sl.Content = "Children"
	case len(nodes) == 1 && len(fns) == 0:
		sl.Content = nodes[0]
	}
	return sl
}

// kindSlot is a component's slot field: no state and no JSON, the markup
// the tag gave.
var kindSlot = registerKind(&kindSpec{
	name:  "slot",
	match: func(f reflect.StructField, _ *depSet) bool { return slotOf(f.Type) != nil },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		fi.slot = slotOf(f.Type)
		fi.paramType = "slot"
		if fi.slot.Kind == 'r' {
			fi.paramType = "list"
		}
		return nil
	},
})
