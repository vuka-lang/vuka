package resources

import (
	"embed"
	"io/fs"
)

//go:embed all:pages
var pagesFiles embed.FS

// Pages is the vuka markup tree embedded in the binary: Config.Pages.
var Pages, _ = fs.Sub(pagesFiles, "pages")
