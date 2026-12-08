package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/toolchain/tsprops"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// A host project's islands (docs/design/host-engine.md, "Islands"): the
// component files of its islands directory, each an island named by its
// file's name without the extension — islands/Counter.ts is Counter —
// built as vuka build and vuka run build a Go app's (compileAssets: the
// in-process esbuild for .ts/.js and .tsx/.jsx, Node or the project's
// Vite for .vue and .svelte), into a directory laid out as a Go app's
// built islands are: manifest.json, and the chunks under i/. The engine
// serves that directory as a Go app's (the manifest's "islands"), and
// vuka ir -islands checks the tags placing them.

// hostIslandsDir is the islands directory vuka islands and vuka ir read
// when none is named.
const hostIslandsDir = "islands"

// hostIslandsOut is where vuka islands writes, under the current
// directory, when -o names nowhere else.
const hostIslandsOut = ".vuka/islands"

// islandsCmd builds a host project's islands.
func islandsCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("islands", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "", "the `dir` to write the built islands to (default "+hostIslandsOut+")")
	dev := fs.Bool("dev", false, "a development build, as vuka run's: unminified, with source maps")
	watch := fs.Bool("watch", false, "a development build, kept built as the islands and what they import change, until stdin closes or interrupted")
	frontend := fs.String("frontend", "", "the `dir` framework islands' packages (node_modules) and Vite config are in (default: the current directory)")
	var templates []string
	fs.Func("templates", "the `dir` of the host's templates, whose components' <script lang=\"ts\"> are built too (repeatable)", func(v string) error {
		templates = append(templates, v)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return errors.New("usage: vuka islands [-o dir] [-dev | -watch] [-frontend dir] [-templates dir]... [islands-dir]")
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	src := filepath.Join(root, hostIslandsDir)
	if fs.NArg() == 1 {
		src = abs(root, fs.Arg(0))
	}
	dst := filepath.Join(root, filepath.FromSlash(hostIslandsOut))
	if *out != "" {
		dst = abs(root, *out)
	}
	front := ""
	if *frontend != "" {
		front = abs(root, *frontend)
	}
	for i, t := range templates {
		templates[i] = abs(root, t)
	}
	pa, err := hostIslandAssets(root, src, front, templates)
	if err != nil {
		return err
	}
	if *watch {
		return watchHostIslands(root, src, front, templates, dst, pa, stderr)
	}
	summary, err := buildHostIslands(pa, dst, *dev, stderr)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(summary, "", "  ")
	_, err = fmt.Fprintf(stdout, "%s\n", b)
	return err
}

// hostIslands reads a host project's islands directory, dir: each
// component file an island, its props read from its own types (Comp nil
// when they can't be). Two files of one name are E0381. A missing
// directory has no islands.
func hostIslands(root, dir string) ([]transpile.HostIsland, []string, error) {
	var out []transpile.HostIsland
	var files []string
	var errs transpile.ErrorList
	by := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !hostIslandFile(name) {
			return nil
		}
		island := strings.TrimSuffix(name, filepath.Ext(name))
		label := relSlash(root, p)
		if prev, ok := by[island]; ok {
			e := &transpile.Error{Code: "E0381", Pos: token.Position{Filename: label, Line: 1, Column: 1},
				Msg: fmt.Sprintf("%s is island %s, which %s is too: an island is named by its file", label, island, prev)}
			e.Help = "rename one of the files"
			errs = append(errs, e)
			return nil
		}
		by[island] = label
		is := transpile.HostIsland{Name: island, File: label}
		srcb, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if c, err := tsprops.Read(filepath.ToSlash(p), srcb, func(q string) ([]byte, error) { return os.ReadFile(filepath.FromSlash(q)) }); err == nil {
			is.Comp = c
		}
		out = append(out, is)
		files = append(files, p)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(errs) > 0 {
		return nil, nil, errs
	}
	return out, files, nil
}

// hostIslandFile reports whether a file of the islands directory is an
// island: a component file, not a type declaration or a test.
func hostIslandFile(name string) bool {
	if strings.HasSuffix(name, ".d.ts") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") || strings.HasPrefix(name, "_") {
		return false
	}
	return slices.Contains(islandExts, strings.ToLower(filepath.Ext(name)))
}

func relSlash(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(p)
}

// hostIslandAssets is the islands of the directory dir, as compileAssets
// builds them: each imported (its props its component's own).
func hostIslandAssets(root, dir, frontend string, templates []string) (*pageAssets, error) {
	islands, files, err := hostIslands(root, dir)
	if err != nil {
		return nil, err
	}
	pa := &pageAssets{root: root, global: &assetComp{}, frontendRoot: frontend}
	for i, is := range islands {
		ic := &islandComp{
			name:      is.Name,
			src:       files[i],
			rel:       is.File,
			label:     is.File + ":1",
			framework: islandFramework(files[i]),
			imported:  true,
		}
		if is.Comp != nil {
			for _, p := range is.Comp.Props {
				ic.props = append(ic.props, islandProp{name: p.Name, ts: p.Type.String(), optional: p.Optional})
			}
		}
		pa.islands = append(pa.islands, ic)
	}
	if pa.comps, err = hostTemplateScripts(root, templates); err != nil {
		return nil, err
	}
	return pa, nil
}

// hostTemplateScripts are the browser scripts of the host templates under
// dirs: each component whose template has a <script lang="ts"> is one,
// found by its scope (transpile.HostScopeID), as a Go component's is.
func hostTemplateScripts(root string, dirs []string) ([]*assetComp, error) {
	var out []*assetComp
	by := map[string]string{}
	var errs transpile.ErrorList
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".vuka.html") {
				return nil
			}
			rel, _ := filepath.Rel(dir, p)
			rel = filepath.ToSlash(rel)
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sc := transpile.ExtractBrowserScript(rel, b)
			if sc == nil {
				return nil
			}
			label := relSlash(root, p)
			if prev, ok := by[sc.Scope]; ok {
				e := &transpile.Error{Code: "E0369", Pos: token.Position{Filename: label, Line: sc.Line, Column: 1},
					Msg: fmt.Sprintf("%s declares component %s, which %s declares too: a component's name is its directory's and its file's", label, sc.Scope, prev)}
				e.Help = "rename one of the files, or move it to a directory of another name"
				errs = append(errs, e)
				return nil
			}
			by[sc.Scope] = label
			out = append(out, &assetComp{
				dir: filepath.Dir(p), importPath: filepath.Base(filepath.Dir(rel)), name: transpile.ShapeTypeName(rel), id: sc.Scope,
				scripts: []assetSrc{{inline: sc.Src, label: label, line: sc.Line - 1, dir: filepath.Dir(p)}},
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

// hostIslandsSummary is what vuka islands prints: where it wrote, and each
// island — its chunk, its adapter's, its framework, its file and props.
type hostIslandsSummary struct {
	Dir      string             `json:"dir"`
	Manifest string             `json:"manifest"`
	Islands  []hostIslandOutput `json:"islands"`
}

type hostIslandOutput struct {
	Name      string           `json:"name"`
	File      string           `json:"file"`
	Framework string           `json:"framework"`
	Module    string           `json:"module"`
	Adapter   string           `json:"adapter,omitempty"`
	Props     []hostIslandProp `json:"props"`
}

type hostIslandProp struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Optional bool   `json:"optional,omitempty"`
}

// buildHostIslands builds pa's islands into dst: the chunks under i/
// (with their brotli and gzip encodings outside development) and
// manifest.json, the last written, chunks no longer built removed.
func buildHostIslands(pa *pageAssets, dst string, dev bool, warn io.Writer) (*hostIslandsSummary, error) {
	out, err := compileAssets(pa, dev, warn)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dst, "i"), 0o755); err != nil {
		return nil, err
	}
	gitignoreVuka(pa.root, dst)
	keep := map[string]bool{}
	for _, ib := range out.islands {
		keep[ib.name] = true
		f := filepath.Join(dst, "i", ib.name)
		if err := writeIfChanged(f, ib.js); err != nil {
			return nil, err
		}
		if dev {
			continue
		}
		names, err := writeEncoded(f, ib.js)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			keep[n] = true
		}
	}
	entries, _ := load.ReadDir(filepath.Join(dst, "i"))
	for _, e := range entries {
		if !keep[e.Name()] {
			os.Remove(filepath.Join(dst, "i", e.Name()))
		}
	}
	if err := os.MkdirAll(filepath.Join(dst, "c"), 0o755); err != nil {
		return nil, err
	}
	kept := map[string]bool{}
	for _, b := range out.bundles {
		kept[b.name] = true
		if err := writeIfChanged(filepath.Join(dst, "c", b.name), b.js); err != nil {
			return nil, err
		}
	}
	scripts, _ := load.ReadDir(filepath.Join(dst, "c"))
	for _, e := range scripts {
		if !kept[e.Name()] {
			os.Remove(filepath.Join(dst, "c", e.Name()))
		}
	}
	manifest := out.manifest
	if len(pa.islands) == 0 && len(pa.comps) == 0 {
		manifest = []byte("{}")
	}
	if err := writeIfChanged(filepath.Join(dst, assetsManifest), manifest); err != nil {
		return nil, err
	}
	return hostSummary(pa, dst, manifest), nil
}

// hostSummary is the summary of pa's islands built into dst, whose
// manifest is mf.
func hostSummary(pa *pageAssets, dst string, mf []byte) *hostIslandsSummary {
	var m manifestFile
	json.Unmarshal(mf, &m)
	s := &hostIslandsSummary{Dir: dst, Manifest: filepath.Join(dst, assetsManifest), Islands: []hostIslandOutput{}}
	for _, ic := range pa.islands {
		o := hostIslandOutput{Name: ic.name, File: ic.rel, Framework: ic.framework, Props: []hostIslandProp{}}
		if mi := m.Islands[ic.name]; mi != nil {
			o.Module, o.Adapter = "i/"+mi.Module, ""
			if mi.Adapter != "" {
				o.Adapter = "i/" + mi.Adapter
			}
		}
		for _, p := range ic.props {
			o.Props = append(o.Props, hostIslandProp{Name: p.name, Type: p.ts, Optional: p.optional})
		}
		s.Islands = append(s.Islands, o)
	}
	sort.Slice(s.Islands, func(i, j int) bool { return s.Islands[i].Name < s.Islands[j].Name })
	return s
}

// gitignoreVuka git-ignores .vuka when dst is in it, as vuka css does.
func gitignoreVuka(root, dst string) {
	if r, err := filepath.Rel(filepath.Join(root, ".vuka"), dst); err == nil && filepath.IsLocal(r) {
		writeIfChanged(filepath.Join(root, ".vuka", ".gitignore"), []byte("*\n"))
	}
}

// watchHostIslands keeps the islands of dir built into dst, as vuka run
// keeps a Go app's (devAssets: a change to an island or a file its build
// read builds again, a failure kept in state.json beside the manifest,
// which the engine's development pages show), an island added or removed
// found again, until stdin closes or a signal comes.
func watchHostIslands(root, dir, frontend string, templates []string, dst string, pa *pageAssets, stderr io.Writer) error {
	gitignoreVuka(root, dst)
	d := newDevAssetsAt(root, dst, stderr)
	defer d.close()
	d.set(pa)
	key := hostIslandsKey(pa)
	done := make(chan struct{}, 1)
	go func() { io.Copy(io.Discard, os.Stdin); done <- struct{}{} }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	for {
		select {
		case <-done:
			return nil
		case <-sig:
			return nil
		case <-time.After(250 * time.Millisecond):
		}
		next, err := hostIslandAssets(root, dir, frontend, templates)
		if err != nil {
			continue // the next look says it again, once the files are fixed
		}
		if k := hostIslandsKey(next); k != key {
			key = k
			d.set(next)
		}
	}
}

// hostIslandsKey is what identifies a set of islands: their names and
// files.
func hostIslandsKey(pa *pageAssets) string {
	var b strings.Builder
	for _, ic := range pa.islands {
		b.WriteString(ic.name + "\x00" + ic.src + "\x00")
	}
	for _, c := range pa.comps {
		for _, sc := range c.scripts {
			b.WriteString(c.id + "\x00" + sc.inline + "\x00")
		}
	}
	return b.String()
}

// irIslands are the islands vuka ir's tags may place: those of dir, else
// of the islands directory nearest the file; nil (a build without
// islands) when there is none.
func irIslands(dir, file string) ([]transpile.HostIsland, error) {
	if dir == "" {
		start := "."
		if file != "" {
			start = filepath.Dir(file)
		}
		dir = findIslands(start)
		if dir == "" {
			return nil, nil
		}
	}
	root, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("-islands %s: not a directory", dir)
	}
	islands, _, err := hostIslands(root, abs(root, dir))
	if islands == nil && err == nil {
		islands = []transpile.HostIsland{}
	}
	return islands, err
}

// findIslands is the islands directory nearest dir: one in dir or a
// directory above it; "" when there is none.
func findIslands(dir string) string {
	for d := dir; ; d = filepath.Join(d, "..") {
		c := filepath.Join(d, hostIslandsDir)
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
		a, err := filepath.Abs(d)
		if err != nil || filepath.Dir(a) == a {
			return ""
		}
	}
}
