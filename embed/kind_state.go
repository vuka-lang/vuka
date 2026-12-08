package vuka

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// sigInfo is what a browser-state field declares beyond its type: the
// tags of State and Derived.
type sigInfo struct {
	keep     string
	shared   bool
	page     bool
	notify   string
	debounce time.Duration
	throttle time.Duration
	src      string          // a Derived's `from`
	from     json.RawMessage // compiled with the build's signals
}

// kindState is vuka.State[T], browser state as in full vuka's ui.State: a
// signal the browser holds and writes with no round trip. It is no part of
// the state the host holds between calls: its value rides each call in
// the request's signals once written, and a method's write comes back in
// the result's.
var kindState = registerKind(&kindSpec{
	name:   "state",
	preset: true,
	match:  func(f reflect.StructField, _ *depSet) bool { return isMarker(f.Type, "State[") },
	val:    func(fv reflect.Value) reflect.Value { return fv.Field(0) },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		if err := jsonable(f.Type.Field(0).Type, map[reflect.Type]bool{}); err != nil {
			return fmt.Errorf("%w: browser state is JSON", err)
		}
		fi.wire = wireOf(f.Type.Field(0).Type)
		sig := &sigInfo{keep: f.Tag.Get("keep")}
		fi.sig = sig
		if d := f.Tag.Get("default"); d != "" {
			var v any
			if err := json.Unmarshal([]byte(d), &v); err != nil {
				return fmt.Errorf("default %q isn't JSON", d)
			}
			fi.initial = v
		}
		if v := f.Tag.Get("shared"); v != "" && v != "false" {
			sig.shared = true
		}
		switch sc := f.Tag.Get("scope"); sc {
		case "":
		case "page":
			sig.page = true
		default:
			return fmt.Errorf("scope:%q is `page` or none", sc)
		}
		if f.Tag.Get("keep") != "" && strings.ContainsAny(sig.keep, "\x00") {
			return fmt.Errorf("keep:%q isn't a key", sig.keep)
		}
		sig.notify = f.Tag.Get("notify")
		for _, t := range []struct {
			tag string
			dst *time.Duration
		}{{"debounce", &sig.debounce}, {"throttle", &sig.throttle}} {
			if v := f.Tag.Get(t.tag); v != "" {
				d, err := time.ParseDuration(v)
				if err != nil || d <= 0 {
					return fmt.Errorf("%s:%q isn't a duration", t.tag, v)
				}
				*t.dst = d
			}
		}
		switch {
		case (sig.debounce > 0 || sig.throttle > 0) && sig.notify == "":
			return fmt.Errorf("debounce and throttle pace a notify: notify:\"OnTab\"")
		case sig.debounce > 0 && sig.throttle > 0:
			return fmt.Errorf("debounce:%q and throttle:%q: one of them", f.Tag.Get("debounce"), f.Tag.Get("throttle"))
		case sig.page && (sig.notify != ""):
			return fmt.Errorf("a page-scoped state is the browser's alone: it calls no method")
		}
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		sig := fi.sig
		d := map[string]any{"kind": "signal", "initial": s.initialOf(fi)}
		if s.embedded && fi.exported(s) {
			d["prop"] = true // the parent's state, when its tag passes one
		}
		if sig.page {
			d["scope"] = "page"
		} else {
			d["sync"] = true
		}
		if sig.keep != "" {
			d["keep"] = sig.keep
		}
		if sig.shared {
			d["shared"] = true
		}
		if sig.notify != "" {
			n := map[string]any{"event": sig.notify}
			if sig.debounce > 0 {
				n["debounce"] = sig.debounce.Milliseconds()
			}
			if sig.throttle > 0 {
				n["throttle"] = sig.throttle.Milliseconds()
			}
			d["notify"] = n
		}
		return d
	},
})

// kindDerived is vuka.Derived[T]: a signal the browser computes from the
// struct's other signals, never written.
var kindDerived = registerKind(&kindSpec{
	name:  "derived",
	match: func(f reflect.StructField, _ *depSet) bool { return isMarker(f.Type, "Derived[") },
	val:   func(fv reflect.Value) reflect.Value { return fv.Field(0) },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		src := f.Tag.Get("from")
		if src == "" {
			return fmt.Errorf("a Derived names its expression: `from:\"Count * Price\"`")
		}
		fi.wire = wireOf(f.Type.Field(0).Type)
		fi.sig = &sigInfo{src: src}
		for _, t := range []string{"default", "keep", "shared", "scope", "notify", "debounce", "throttle"} {
			if f.Tag.Get(t) != "" {
				return fmt.Errorf("a Derived is computed by the browser: it takes no %s", t)
			}
		}
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		return map[string]any{"kind": "signal", "from": fi.sig.from}
	},
})

// isSignal reports whether a field is browser state: a State or a Derived.
func (fi *fieldInfo) isSignal() bool { return fi.kind == kindState || fi.kind == kindDerived }

// isStateType reports whether t is a State or a Derived.
func isStateType(t reflect.Type) bool { return isMarker(t, "State[") || isMarker(t, "Derived[") }

// initialOf is the value a State starts with: the registered struct's when
// set, else its default tag's, else the type's zero.
func (s *pageSchema) initialOf(fi *fieldInfo) any {
	if v, ok := s.preset[fi.name]; ok {
		return v
	}
	if fi.initial != nil {
		return fi.initial
	}
	return jsonValue(reflect.Zero(s.typ.FieldByIndex(fi.idx).Type.Field(0).Type).Interface())
}

// exported reports whether the field is an exported field of s's struct:
// on a component, a state prop.
func (fi *fieldInfo) exported(s *pageSchema) bool { return s.typ.FieldByIndex(fi.idx).IsExported() }
