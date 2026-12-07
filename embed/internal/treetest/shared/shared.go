// Package shared holds a page of the root tree.
package shared

import (
	goembed "embed"
	"io/fs"

	"github.com/vuka-lang/vuka/embed/v2"
)

//go:embed all:root
var rootFS goembed.FS

// Root is the shared markup tree.
func Root() fs.FS {
	sub, _ := fs.Sub(rootFS, "root")
	return sub
}

type Home struct{ vuka.Component }

// Index shares its name with the domains' pages.
type Index struct{ vuka.Component }
