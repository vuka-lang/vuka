// Package employers is a second domain with an Index of its own.
package employers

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
	p.Names = []string{"acme"}
	return nil
}
