package vukalaravel

import (
	"context"
	"reflect"

	"github.com/vuka-lang/vuka/embed/v2"
	"go.laravel.com/validation"
)

// Validate runs the framework's validation over target — its rules, from
// the Rules method or fields — and returns what failed as the form's
// errors: the same field-to-messages map an Inertia page gets, shown where
// the markup reads them. Return it from an event; the submit is refused and
// the form keeps what the visitor typed (the old input).
//
//	func (p *Edit) Save(ctx context.Context, f forms.User) error {
//		return vukalaravel.Validate(ctx, &f)
//	}
//
// A failure of the validation itself (a rule that couldn't run) is returned
// as it is.
func Validate[S any](ctx context.Context, target *S, fields ...validation.FieldRules) error {
	errs, err := validation.Validate(ctx, target, fields...)
	if err != nil {
		return err
	}
	return Invalid(errs)
}

// Invalid is the framework's validation errors as vuka.Invalid; nil for
// none. A message of no field is the form's own ("").
func Invalid(errs validation.Errors) error {
	out := vuka.Invalid{}
	for field, msgs := range errs.All() {
		out[field] = append(out[field], msgs...)
	}
	if !out.Any() {
		return nil
	}
	return out
}

// formValidator checks a vuka.Form[F] whose struct has a Rules method with
// the framework's validation: the form's own Clean, run once its tags'
// rules and Clean methods passed, over the values the visitor typed. The
// errors come back under the json tags the rules name, which are the
// form's field names.
type formValidator struct{}

type ruled interface{ Rules() validation.Rules }

var ruledType = reflect.TypeFor[ruled]()

func (formValidator) Handles(t reflect.Type) bool { return reflect.PointerTo(t).Implements(ruledType) }

func (formValidator) Validate(ctx context.Context, form any) (vuka.Invalid, error) {
	errs, err := validation.Validator{}.Validate(ctx, validation.Input{Target: form})
	if err != nil {
		return nil, err
	}
	inv := vuka.Invalid{}
	for field, msgs := range errs.All() {
		inv[field] = append(inv[field], msgs...)
	}
	return inv, nil
}
