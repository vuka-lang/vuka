package vuka

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"

	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// signalState is what a call records of browser state: the values the
// request carried, and what the instance's State fields held when the call
// began, to find what the call wrote.
type signalState struct {
	sigIn     map[string]any
	sigPV     reflect.Value
	sigBefore map[string]any
}

// signals are the schema's State fields.
func (s *pageSchema) signals() []*fieldInfo {
	return s.fieldsOf(func(k *kindSpec) bool { return k == kindState.spec() })
}

// signalNames are the names of the schema's signals: its States and
// Deriveds.
func signalNames(s *pageSchema) []string {
	var out []string
	for _, fi := range s.fields {
		if fi.isSignal() {
			out = append(out, fi.name)
		}
	}
	return out
}

// startSignals gives the instance pv its States' values for this call: the
// request's when the browser or the host wrote one, else the initial
// value, and records them to find what the call writes.
func (cc *callState) startSignals(s *pageSchema, pv reflect.Value) error {
	sigs := s.signals()
	if len(sigs) == 0 {
		return nil
	}
	cc.sigPV = pv
	cc.sigBefore = make(map[string]any, len(sigs))
	for _, fi := range sigs {
		v, ok := cc.sigIn[fi.name]
		if !ok {
			v = s.initialOf(fi)
		}
		fv := settable(pv.Elem().FieldByIndex(fi.idx))
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, fv.Addr().Interface()); err != nil {
			return fmt.Errorf("%s.%s: the value %s isn't a %s: %w", s.name, fi.name, b, fv.Type().Field(0).Type, err)
		}
		cc.sigBefore[fi.name] = jsonValue(v)
	}
	return nil
}

// writtenSignals are the States a call changed, by name, as the result
// carries them.
func (cc *callState) writtenSignals(s *pageSchema) map[string]any {
	if !cc.sigPV.IsValid() {
		return nil
	}
	var out map[string]any
	for _, fi := range s.signals() {
		now := jsonValue(settable(cc.sigPV.Elem().FieldByIndex(fi.idx)).Field(0).Interface())
		if reflect.DeepEqual(now, cc.sigBefore[fi.name]) {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		out[fi.name] = now
	}
	return out
}

func init() {
	onStateResult(func(_ context.Context, _ *bridge, s *pageSchema, cc *callState, res *host.StateResult) error {
		res.Signals = cc.writtenSignals(s)
		return nil
	})
	onMountResult(func(_ context.Context, _ *bridge, s *pageSchema, cc *callState, res *host.MountResult) error {
		res.Signals = cc.writtenSignals(s)
		return nil
	})
}

// checkSignals checks what a struct's browser state declares against its
// methods and compiles each Derived's expression: a notify names a method
// that takes the state's value, a Derived reads the struct's signals.
func checkSignals(s *pageSchema) error {
	names := signalNames(s)
	for _, fi := range s.fields {
		if !fi.isSignal() {
			continue
		}
		at := fmt.Sprintf("embed: %s.%s", s.name, fi.name)
		sig := fi.sig
		if fi.kind == kindDerived {
			from, err := transpile.HostSignalExpr(sig.src, slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == fi.name }))
			if err != nil {
				return fmt.Errorf("%s: from:%q: %w", at, sig.src, err)
			}
			sig.from = from
			continue
		}
		if sig.notify == "" {
			continue
		}
		mi, ok := s.events[sig.notify]
		if !ok {
			return fmt.Errorf("%s: notify:%q is no method of %s%s: it is a method taking the state's value, func (p *%s) %s(v %s)", at, sig.notify, s.typeName, didYouMean(sig.notify, eventNames(s)), s.typeName, sig.notify, s.typ.FieldByIndex(fi.idx).Type.Field(0).Type)
		}
		want := s.typ.FieldByIndex(fi.idx).Type.Field(0).Type
		if len(mi.args) != 1 || mi.args[0] != want || mi.msg || mi.form {
			return fmt.Errorf("%s: notify:%q takes the state's value, a %s, after its context and dependencies: func (p *%s) %s(v %s)", at, sig.notify, want, s.typeName, sig.notify, want)
		}
	}
	return nil
}

// checkKeptKeys refuses a localStorage key two fields keep: each key names
// one field.
func checkKeptKeys(schemas []*pageSchema) error {
	seen := map[string]string{}
	var all []string
	for _, s := range schemas {
		for _, fi := range s.fields {
			if fi.kind != kindState || fi.sig.keep == "" {
				continue
			}
			who := s.name + "." + fi.name
			if other, dup := seen[fi.sig.keep]; dup && other != who {
				all = append(all, fi.sig.keep)
				return fmt.Errorf("embed: keep:%q names %s and %s: each key names one field", fi.sig.keep, other, who)
			}
			seen[fi.sig.keep] = who
		}
	}
	sort.Strings(all)
	return nil
}
