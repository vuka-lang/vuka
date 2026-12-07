// Package vukainertia makes a vuka page an Inertia page: set as the
// presenter of the vuka package, it answers a visit to a vuka page, from an
// Inertia link or router.visit, with a page object of the component that
// ships with vuka:install (resources/js/pages/Vuka.vue). The component
// puts the page's markup in the document and starts vuka's live runtime on
// it, so moving between Inertia and vuka pages never reloads the document,
// and Inertia's history, scroll, progress bar and head keep working.
//
//	vukalaravel.New(vukalaravel.Config[models.User]{
//		Presenter: vukainertia.Presenter{},
//	})
//
// Apps without Inertia don't import this package and link none of it.
package vukainertia

import (
	"cmp"

	"github.com/vuka-lang/vuka/embed/laravel/v2"
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// Presenter renders vuka pages as Inertia pages: the visit gets a page
// object, a full load gets Inertia's root view, with Inertia's shared
// props, version and head either way.
type Presenter struct {
	// Component is the Inertia component that shows a vuka page; "Vuka"
	// (resources/js/pages/Vuka.vue) when unset.
	Component string
}

// Present implements vukalaravel.Presenter.
func (p Presenter) Present(r *web.Request, d vukalaravel.Document) (*web.Response, error) {
	return inertia.Render(cmp.Or(p.Component, "Vuka"), Props(d)), nil
}

// Props are the props of the component that shows the page: its markup, the
// page's name, the live runtime's script (the join token apart from it) and
// the head tags the page's layouts add. The head metadata the page sets is
// Inertia's own head prop.
func Props(d vukalaravel.Document) inertia.Props {
	return inertia.Props{
		"html":    string(d.Body),
		"page":    d.Page,
		"token":   d.Runtime.Token(),
		"runtime": runtimeProp(d.Runtime),
		"assets":  string(d.Head),
	}
}

func runtimeProp(r vukalaravel.Runtime) map[string]any {
	attrs := map[string]string{}
	for k, v := range r.Attrs {
		if k != "data-vk-token" {
			attrs[k] = v
		}
	}
	return map[string]any{"src": r.Src, "attrs": attrs}
}
