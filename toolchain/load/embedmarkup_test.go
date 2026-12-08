package load

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestDiscoverEmbedMarkup: an app using vuka through the embed package
// keeps its pages' markup in a directory of its own, markup alone, and the
// structs in ordinary Go elsewhere; the engine compiles the markup at run
// time. That directory is no Vuka package. One with Go of its own, or a
// template declaring Go, still is — a markup file there without its struct
// is still E0152's.
func TestDiscoverEmbedMarkup(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"go.mod":  "module example.com/app\n\ngo 1.25\n\nrequire github.com/vuka-lang/vuka/embed/v2 v2.28.2\n",
		"main.go": "package main\n\nimport _ \"example.com/app/pages\"\n\nfunc main() {}\n",
		"pages/counter.go": "package pages\n\nimport (\n\t\"context\"\n\n\tembed \"github.com/vuka-lang/vuka/embed/v2\"\n)\n\n" +
			"type Counter struct {\n\tembed.Page\n\tCount int\n}\n\nfunc (c *Counter) Add(ctx context.Context, n int) error {\n\tc.Count += n\n\treturn nil\n}\n",
		"resources/pages/counter.vuka.html":     "<main>\n  <p>{Count}</p>\n  <button onClick={Add(1)}>+1</button>\n</main>\n",
		"resources/pages/orders/view.vuka.html": "<!-- an order -->\n<section>{ID}</section>\n",
		"script/badge.vuka.html":                "<script lang=\"go\">\npackage script\n</script>\n\n<b>badge</b>\n",
		"header/card.vuka.html":                 "package header\n\ntype Card struct{ Title string }\n\n<div>{Title}</div>\n",
		"sibling/counter.go":                    "package sibling\n\ntype Counter struct{ N int }\n",
		"sibling/counter.vuka.html":             "<p>{N}</p>\n",
		"orphan/other.go":                       "package orphan\n",
		"orphan/nostruct.vuka.html":             "<p>no struct</p>\n",
	}
	for rel, src := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, discover := range []struct {
		name string
		run  func() ([]*Package, error)
	}{
		{"Discover", func() ([]*Package, error) { return Discover(root, "example.com/app", root, true, nil) }},
		{"Snapshot", func() ([]*Package, error) { return NewSnapshot().Discover(root, "example.com/app", root, true) }},
	} {
		pkgs, err := discover.run()
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range pkgs {
			rel, _ := filepath.Rel(realPath(root), p.Dir)
			got = append(got, filepath.ToSlash(rel))
		}
		slices.Sort(got)
		if want := []string{"header", "orphan", "script", "sibling"}; !slices.Equal(got, want) {
			t.Errorf("%s: packages %v, want %v", discover.name, got, want)
		}
	}
}

// TestDiscoverEmbedMarkupImports: in an embed app a template whose script
// is imports alone is runtime markup too, the imports its markup's calls
// use; with a package clause, or in a module that doesn't use the embed
// package, the same file is a Vuka package.
func TestDiscoverEmbedMarkupImports(t *testing.T) {
	page := "<script lang=\"go\">\nimport (\n\t\"strings\"\n)\n</script>\n<h1>{strings.ToUpper(Title)}</h1>\n"
	for _, c := range []struct {
		name, require string
		want          []string
	}{
		{"embed", "require github.com/vuka-lang/vuka/embed/v2 v2.28.2\n", nil},
		{"laravel", "require github.com/vuka-lang/vuka/embed/laravel/v2 v2.28.2\n", nil},
		{"plain", "", []string{"resources/pages"}},
	} {
		root := t.TempDir()
		files := map[string]string{
			"go.mod":                            "module example.com/app\n\ngo 1.25\n\n" + c.require,
			"resources/pages/counter.vuka.html": page,
			"resources/pages/other.vuka.html":   "<p>{Count}</p>\n",
		}
		for rel, src := range files {
			p := filepath.Join(root, rel)
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		pkgs, err := Discover(root, "example.com/app", root, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range pkgs {
			rel, _ := filepath.Rel(realPath(root), p.Dir)
			got = append(got, filepath.ToSlash(rel))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: packages %v, want %v", c.name, got, c.want)
		}
	}
}
