// Package vukainertia is the Inertia presenter that vuka pages used before
// embed/laravel detected Inertia on its own.
//
// Deprecated: a request that went through inertia.Middleware gets vuka
// pages as Inertia pages, and its Share function feeds ctx.shared, with no
// Config.Presenter, Config.Shared or import of this package. Presenter and
// Shared stay as they were, for an app that still names them; to tune the
// presenter, set vukalaravel.InertiaPresenter as Config.Presenter.
package vukainertia

import (
	"github.com/vuka-lang/vuka/embed/laravel/v2"
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// Presenter renders vuka pages as Inertia pages.
//
// Deprecated: use vukalaravel.InertiaPresenter, or set nothing.
type Presenter = vukalaravel.InertiaPresenter

// Props are the props of the component that shows the page.
//
// Deprecated: use vukalaravel.InertiaProps.
func Props(d vukalaravel.Document) inertia.Props { return vukalaravel.InertiaProps(d) }

// Shared makes the Share function an app gives inertia.Middleware the
// source of its vuka pages' shared data.
//
// Deprecated: Config.Shared is read from inertia.Middleware when unset;
// use vukalaravel.InertiaShared to set it by hand.
func Shared(share func(r *web.Request) (inertia.Props, error)) func(r *web.Request) (map[string]any, error) {
	return vukalaravel.InertiaShared(share)
}
