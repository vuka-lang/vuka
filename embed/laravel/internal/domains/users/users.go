// Package users is a domain: its pages' markup, its routes and its vuka
// tree registered in one place.
package users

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
	vuka.Component
	Names []string
}

// Edit is routed by its file: pages/[id]/edit.vuka.html.
type Edit struct {
	vuka.Component
	ID vuka.URL[int]
}

func (p *Index) Mount() error {
	p.Names = []string{"ada"}
	return nil
}

// Module registers the domain on an app that installed vuka.
type Module[U any] struct{ Vuka *vukalaravel.Package[U] }

func (m Module[U]) Register(r *laravel.Registrar) error {
	if err := m.Vuka.Tree("users", Pages, vuka.TreePrefix("/users")); err != nil {
		return err
	}
	r.Web(func(route *routing.Router, _ *config.Config) {
		if _, err := m.Vuka.Routes(route).Folder("users", &Index{}, &Edit{}); err != nil {
			panic(err)
		}
	})
	return nil
}
