package embedimports

import (
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// Checker is the transpile.HostChecker of one page: it checks the
// expressions of its markup against the packages its script imports and the
// struct its fields come from, as the module at Root sees them.
type Checker struct {
	Root string
	Page *PageType // nil when the page's struct isn't known
}

func (c *Checker) paths(imports map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range imports {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if c.Page != nil && !seen[c.Page.PkgPath] {
		out = append(out, c.Page.PkgPath)
	}
	sort.Strings(out)
	return out
}

// CheckImports reports why an import can't be loaded.
func (c *Checker) CheckImports(imports map[string]string) map[string]string {
	set, err := Load(c.Root, c.paths(imports)...)
	if err != nil {
		bad := map[string]string{}
		for p := range imports {
			bad[p] = err.Error()
		}
		return bad
	}
	var bad map[string]string
	for p := range imports {
		if why := set.Errors[p]; why != "" {
			if bad == nil {
				bad = map[string]string{}
			}
			bad[p] = firstLine(why)
		}
	}
	return bad
}

// CheckExpr type-checks one expression.
func (c *Checker) CheckExpr(h transpile.HostCheck) []transpile.HostDiag {
	set, err := Load(c.Root, c.paths(h.Imports)...)
	if err != nil {
		return []transpile.HostDiag{{Len: len(h.Text), Code: CodeType, Msg: "can't load the packages the page imports: " + firstLine(err.Error())}}
	}
	page := c.Page
	if page != nil && set.Pkgs[page.PkgPath] == nil {
		why := set.Errors[page.PkgPath]
		if why == "" {
			why = "not loaded"
		}
		return []transpile.HostDiag{{Len: len(h.Text), Code: CodeType, Msg: page.PkgPath + ": can't type-check, so the page's fields and methods aren't known: " + firstLine(why)}}
	}
	loops := make([]Loop, len(h.Loops))
	for i, l := range h.Loops {
		loops[i] = Loop{Key: l.Key, Value: l.Value, Range: l.Range}
	}
	var out []transpile.HostDiag
	for _, d := range Analyze(set, h.Text, h.Imports, page, loops).Diags {
		out = append(out, transpile.HostDiag{Off: d.Off, Len: d.Len, Code: d.Code, Msg: d.Msg})
	}
	return out
}

func firstLine(s string) string {
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "# ") {
			return l
		}
	}
	return strings.TrimSpace(s)
}

var _ transpile.HostChecker = (*Checker)(nil)
