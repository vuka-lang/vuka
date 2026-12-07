// Package employers is a second domain, with an Index of its own.
package employers

import (
	goembed "embed"

	vukalaravel "github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

//go:embed all:pages
var Pages goembed.FS

type Index struct {
	embed.Page
	Names []string
}

func (p *Index) Mount() error {
	p.Names = []string{"acme"}
	return nil
}

// Module registers the domain on an app that installed vuka.
type Module[U any] struct{ Vuka *vukalaravel.Package[U] }

func (m Module[U]) Register(r *laravel.Registrar) error {
	if err := m.Vuka.Tree("employers", Pages, embed.TreePrefix("/employers")); err != nil {
		return err
	}
	r.Web(func(route *routing.Router, _ *config.Config) {
		route.Handle("GET /employers", m.Vuka.Page(&Index{}))
	})
	return nil
}
