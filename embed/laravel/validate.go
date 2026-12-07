package vukalaravel

import (
	"context"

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

// Invalid is the framework's validation errors as embed.Invalid; nil for
// none. A message of no field is the form's own ("").
func Invalid(errs validation.Errors) error {
	out := embed.Invalid{}
	for field, msgs := range errs.All() {
		out[field] = append(out[field], msgs...)
	}
	if !out.Any() {
		return nil
	}
	return out
}
