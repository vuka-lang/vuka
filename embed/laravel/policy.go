package vukalaravel

import (
	"context"
	"encoding/json"
	"fmt"

	"go.laravel.com/auth"
)

// Policy builds the framework's ability for the record a template holds,
// as its JSON: what Config.Policies maps an ability's name to.
type Policy[U any] func(ctx context.Context, record any) (auth.Ability[U], error)

// PolicyFor is a Policy over the model R: the record is decoded into an R
// (by its JSON names, as the page's state holds it) and fn gives the
// ability for it, as the app's policies are written:
//
//	Policies: map[string]vukalaravel.Policy[models.User]{
//		"update": vukalaravel.PolicyFor(policies.UpdateOrder),
//	}
//
// with func UpdateOrder(o *models.Order) auth.Ability[models.User].
func PolicyFor[U, R any](fn func(*R) auth.Ability[U]) Policy[U] {
	return func(_ context.Context, record any) (auth.Ability[U], error) {
		b, err := json.Marshal(record)
		if err != nil {
			return nil, err
		}
		var r R
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("vukalaravel: the record doesn't decode into %T: %w", r, err)
		}
		return fn(&r), nil
	}
}
