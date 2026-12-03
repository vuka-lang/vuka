package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// vuka add island in a host project (a Python app): the island is a file
// of islands/ beside pages/, named by its file — islands/Chart.ts is
// <Chart/> in a page's markup — built by vuka islands when the app starts.
// A Go app's islands are its island frontend's (addIsland).

// hostProjectRoot is the host project dir is in: the nearest folder up from
// dir with pages/ beside app.py, pyproject.toml or vuka.toml, none of them
// inside a Go module.
func hostProjectRoot(dir string) (string, bool) {
	d, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	for {
		if fileExists(filepath.Join(d, "go.mod")) {
			return "", false
		}
		if fi, err := os.Stat(filepath.Join(d, "pages")); err == nil && fi.IsDir() {
			for _, marker := range []string{"app.py", "pyproject.toml", load.ConfigFile} {
				if fileExists(filepath.Join(d, marker)) {
					if load.HostProject(filepath.Join(d, load.ConfigFile)) {
						return d, true
					}
					return "", false
				}
			}
		}
		up := filepath.Dir(d)
		if up == d {
			return "", false
		}
		d = up
	}
}

// hostAdd is vuka add in a host project: an island, the one kind that is
// a file of its own there.
func hostAdd(root, kind string, args []string, w io.Writer) error {
	if kind != "island" {
		return fmt.Errorf("vuka add %s is for Go apps; a Python app grows by files: a page is pages/<path>.vuka.html, a component components/<name>.vuka.html (vuka add island <Name> writes an island)", kind)
	}
	f, err := parseAddFlags(kind, args)
	if err != nil {
		return err
	}
	return addHostIsland(root, f, w)
}

// hostIslandFrameworks are a host island's frameworks beside a script
// island (.ts): the npm packages each builds with from the app's
// node_modules.
var hostIslandFrameworks = map[string][]string{
	"vue":    {"vue"},
	"react":  {"react", "react-dom"},
	"svelte": {"svelte"},
}

func addHostIsland(root string, f *addFlags, w io.Writer) error {
	if len(f.pos) != 1 {
		return errors.New("usage: vuka add island <Name> [--vue|--react|--svelte] [--force] [--dry-run]")
	}
	for _, v := range []string{"module", "dir"} {
		if f.values[v] != "" {
			return fmt.Errorf("vuka add island: --%s is for Go apps: a Python app's islands are the files of %s/, each named by its file", v, hostIslandsDir)
		}
	}
	name := f.pos[0]
	if err := checkTypeName("island", name, "island"); err != nil {
		return err
	}
	var picked []string
	for fw := range hostIslandFrameworks {
		if f.bools[fw] {
			picked = append(picked, fw)
		}
	}
	sort.Strings(picked)
	if len(picked) > 1 {
		return fmt.Errorf("vuka add: one framework: --%s", strings.Join(picked, " or --"))
	}
	ext, tmpl := ".ts", "island.ts"
	if len(picked) == 1 {
		ext = frameworks[picked[0]].ext
		tmpl = "island" + ext
	}
	file := hostIslandsDir + "/" + name + ext
	for _, other := range islandExts {
		if o := hostIslandsDir + "/" + name + other; other != ext && exists(root, filepath.FromSlash(o)) && !f.bools["force"] {
			return fmt.Errorf("vuka add island: %s exists already: an island %s (--force writes %s beside it)", o, name, file)
		}
	}
	src, err := render(tmpl, islandSpec{Name: name})
	if err != nil {
		return err
	}
	a := newAdder("island", root, "", f)
	if err := a.create(file, src); err != nil {
		return err
	}
	if !exists(root, "tsconfig.json") {
		if err := a.create("tsconfig.json", liveTSConfig()); err != nil {
			return err
		}
	}
	if err := a.commit(w); err != nil {
		return err
	}
	fmt.Fprintf(w, "\nPlace it in a page's markup (pages/*.vuka.html) as\n\n\t<%s title=\"Hello\" count={3} client:load />\n\n", name)
	fmt.Fprintf(w, "Its props are the attributes: a page's field (count={count}) or a literal.\nThe app builds %s/ when it starts (python app.py --dev rebuilds it on\nsave), and writes vuka-island.d.ts beside app.py: the types of vuka:island,\nwhich tsconfig.json maps.\n", hostIslandsDir)
	if len(picked) == 1 {
		fmt.Fprintf(w, "\nA %s island builds with %s from the app's node_modules (Node.js 20+):\n\n\tnpm install %s\n", ext, strings.Join(hostIslandFrameworks[picked[0]], " and "), strings.Join(hostIslandFrameworks[picked[0]], " "))
	}
	return nil
}
