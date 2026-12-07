package embedimports

import (
	"regexp"
	"slices"
	"sort"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// Collector gathers the packages the scripts of an app's templates import:
// what the registry covers.
type Collector struct {
	byPath map[string]*Import
}

// Add reads the template at path, its text src: the imports of its script,
// and the members of each package its markup names.
func (c *Collector) Add(path string, src []byte) {
	hs := transpile.ParseHostScript(path, src, "")
	if hs == nil || len(hs.Errors) > 0 {
		return
	}
	if c.byPath == nil {
		c.byPath = map[string]*Import{}
	}
	markup := string(src[hs.Close:])
	for _, im := range hs.Imports {
		e := c.byPath[im.Path]
		if e == nil {
			e = &Import{Path: im.Path, UsedOnly: true}
			c.byPath[im.Path] = e
		}
		e.UsedOnly = e.UsedOnly && im.UsedOnly
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(im.Name) + `\.([A-Za-z_][A-Za-z0-9_]*)`)
		for _, m := range re.FindAllStringSubmatch(markup, -1) {
			if !slices.Contains(e.Used, m[1]) {
				e.Used = append(e.Used, m[1])
			}
		}
	}
}

// Imports are the collected packages by import path, the names each uses
// sorted.
func (c *Collector) Imports() []Import {
	var out []Import
	for _, im := range c.byPath {
		sort.Strings(im.Used)
		out = append(out, *im)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
