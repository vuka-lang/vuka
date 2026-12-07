// Package users is a domain whose markup sits beside its Go.
package users

import (
	goembed "embed"

	"github.com/vuka-lang/vuka/embed/v2"
)

//go:embed all:pages
var Pages goembed.FS

type Index struct {
	vuka.Component
	Names []string
}

func (p *Index) Mount() error {
	p.Names = []string{"ada", "grace"}
	return nil
}

type Edit struct {
	vuka.Component
	ID vuka.URL[int]
}
