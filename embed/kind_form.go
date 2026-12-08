package vuka

import (
	"context"
	"fmt"
	"reflect"
	"sync"

	"github.com/vuka-lang/ui/v2/live/host"
)

// kindForm is a vuka.Form[F]: a form the engine keeps. The field's value
// in the state is {"values": {…}} plus the engine's read-only members
// (dirty, errors, …), and the handler's changes go back the same way:
// values, and "op": "load" or "reset".
var kindForm = registerKind(&kindSpec{
	name:  "form",
	state: true,
	match: func(f reflect.StructField, _ *depSet) bool { return isMarker(f.Type, "Form[") },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		spec, err := buildFormSpec(f.Type.Field(0).Type)
		if err != nil {
			return fmt.Errorf("vuka.Form: %w", err)
		}
		fi.form = spec
		fi.wire = "any"
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		return map[string]any{"kind": "form", "form": fi.form.declaration()}
	},
	hydrate: func(fv reflect.Value, fi *fieldInfo, raw any) error {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil
		}
		ff := fv.Addr().Interface().(formField)
		if vals, ok := m["values"].(map[string]any); ok {
			if err := fi.form.set(ff.formValue(), vals); err != nil {
				return err
			}
		}
		ff.formStatus(m)
		return nil
	},
	emit: func(fv reflect.Value, fi *fieldInfo) any {
		ff := fv.Addr().Interface().(formField)
		op, reset := ff.formOp()
		ff.formDone()
		out := map[string]any{}
		if !reset {
			out["values"] = fi.form.values(ff.formValue())
		}
		if op != "" {
			out["op"] = op
		}
		return out
	},
})

var formIndex sync.Map // *pageSchema → map[string]*fieldInfo, the form fields by name

// formField is the form field of the page's schema that is named name.
func (s *pageSchema) formField(name string) *fieldInfo {
	if m, ok := formIndex.Load(s); ok {
		return m.(map[string]*fieldInfo)[name]
	}
	m := map[string]*fieldInfo{}
	for _, fi := range s.fields {
		if fi.kind == kindForm {
			m[fi.name] = fi
		}
	}
	formIndex.Store(s, m)
	return m[name]
}

// formFields are the form fields of a page's schema.
func (s *pageSchema) formFields() []*fieldInfo {
	return s.fieldsOf(func(k *kindSpec) bool { return k.name == "form" })
}

func init() {
	onMountInit(func(ctx context.Context, b *bridge, s *pageSchema, pv reflect.Value) error {
		for _, fi := range s.formFields() {
			if fi.form.init == nil {
				continue
			}
			ff := settable(pv.Elem().FieldByIndex(fi.idx)).Addr().Interface().(formField)
			out, err := b.callFormMethod(ctx, *fi.form.init, ff.formValue().Addr())
			if err != nil {
				return err
			}
			if e := out[0]; !e.IsNil() {
				return hostError(e.Interface().(error))
			}
		}
		return nil
	})
}

// Choices answers the engine's choices call: the field's <Field>Choices
// method, on a form holding the values the engine sent.
func (b *bridge) Choices(ctx context.Context, req host.ChoicesRequest) (host.ChoicesResult, error) {
	s, err := b.schema(req.Component)
	if err != nil {
		return host.ChoicesResult{}, err
	}
	fi := s.formField(req.Form)
	if fi == nil {
		return host.ChoicesResult{}, &host.Error{Code: "unknown_form", Message: s.name + " has no form " + req.Form}
	}
	m, ok := fi.form.choices[req.Field]
	if !ok {
		return host.ChoicesResult{}, &host.Error{Code: "unknown_field", Message: "form " + req.Form + " has no choices for " + req.Field}
	}
	recv := reflect.New(fi.form.typ)
	if err := fi.form.set(recv.Elem(), req.Values); err != nil {
		return host.ChoicesResult{}, &host.Error{Code: "bad_params", Message: err.Error()}
	}
	out, err := b.callFormMethod(ctx, m, recv)
	if err != nil {
		return host.ChoicesResult{}, err
	}
	if e := out[1]; !e.IsNil() {
		return host.ChoicesResult{}, hostError(e.Interface().(error))
	}
	var res host.ChoicesResult
	for _, c := range out[0].Interface().([]Choice) {
		res.Choices = append(res.Choices, host.FormChoice{Value: c.Value, Label: c.Label, Group: c.Group})
	}
	return res, nil
}
