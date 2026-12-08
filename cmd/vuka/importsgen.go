package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// An embed app's markup may call the packages its pages' scripts import
// (transpile.ParseHostScript). The engine runs those calls in the app's
// process, through the registry the app holds of the packages' exported
// functions, constants and variables: vuka_imports_gen.go, in the Go
// package that declares the app (the one calling New of the embed package or
// embed/laravel). vuka generate imports writes it; vuka's go commands put it
// in the build's overlay, so a plain checkout needs none until it is
// committed for a go build without the shim.

const importsGenUsage = `usage: vuka generate imports [-check] [dir]

Writes vuka_imports_gen.go, in the Go package of the embed app that calls
New of the embed package or embed/laravel: the registry of every exported
function, constant, variable and basic named type of the packages its pages'
<script lang="go"> import, which the engine runs when markup calls them. An
import written with a //vuka:used comment registers only the names the
markup uses, for a package too big to register whole.

vuka's go build, test, vet and run put the file in the build's overlay, so
nothing lands in the source tree; commit it, with this command, for a go
build without the shim. With -check, nothing is written and the status is 1
when the file on disk is missing or stale.
`

var errImportsStale = errors.New("vuka_imports_gen.go is stale")

func generateCmd(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Fprint(stdout, importsGenUsage)
		if len(args) == 0 {
			return exitStatus(2)
		}
		return nil
	}
	if args[0] == "routes" {
		return generateRoutes(args[1:], stdout, stderr)
	}
	if args[0] != "imports" {
		fmt.Fprintf(stderr, "vuka generate: unknown generator %q\n\n%s", args[0], importsGenUsage)
		return exitStatus(2)
	}
	fs := flag.NewFlagSet("vuka generate imports", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "report a missing or stale vuka_imports_gen.go, write nothing")
	if err := fs.Parse(args[1:]); err != nil {
		return exitStatus(2)
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	root, _, err := load.ModuleRoot(dir)
	if err != nil {
		return err
	}
	plan, err := planImports(nil, root)
	if err != nil {
		return err
	}
	if plan == nil {
		return errors.New("vuka generate imports: " + root + " isn't an embed app: its go.mod requires neither the embed package nor embed/laravel")
	}
	if err := generateFound(root, *check, stdout); err != nil {
		return err
	}
	src, err := plan.source()
	if err != nil {
		return err
	}
	target := filepath.Join(plan.Dir, embedimports.FileName)
	have, _ := os.ReadFile(target)
	if *check {
		if !bytes.Equal(have, src) {
			return fmt.Errorf("%w: run vuka generate imports", errImportsStale)
		}
		fmt.Fprintln(stdout, "vuka_imports_gen.go is current")
		return nil
	}
	if src == nil {
		if have != nil {
			if err := os.Remove(target); err != nil {
				return err
			}
			fmt.Fprintln(stdout, "removed", relSlash(root, target), ": no page imports a package")
		} else {
			fmt.Fprintln(stdout, "no page imports a package: nothing to register")
		}
		return nil
	}
	if bytes.Equal(have, src) {
		fmt.Fprintln(stdout, relSlash(root, target), "is current")
		return nil
	}
	if err := os.WriteFile(target, src, 0o644); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "wrote", relSlash(root, target))
	return nil
}

// generateFound writes (or, with check, compares) the found registrations,
// vuka_pages_gen.go of each package holding structs beside markup, and
// removes the ones nothing needs.
func generateFound(root string, check bool, stdout io.Writer) error {
	plan, err := planFound(root)
	if err != nil || plan == nil {
		return err
	}
	files, err := plan.files()
	if err != nil {
		return err
	}
	if plan.hasShared && plan.shared.Why != "" {
		fmt.Fprintln(stdout, "note: ctx.shared stays untyped:", plan.shared.Why)
	}
	var targets []string
	for t := range files {
		targets = append(targets, t)
	}
	sort.Strings(targets)
	for _, t := range targets {
		have, _ := os.ReadFile(t)
		switch {
		case bytes.Equal(have, files[t]):
		case check:
			return fmt.Errorf("%w: %s: run vuka generate imports", errImportsStale, relSlash(root, t))
		default:
			if err := os.MkdirAll(filepath.Dir(t), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(t, files[t], 0o644); err != nil {
				return err
			}
			fmt.Fprintln(stdout, "wrote", relSlash(root, t))
		}
	}
	for _, t := range stalePagesGen(root, files) {
		if check {
			return fmt.Errorf("%w: %s: nothing registers there now", errImportsStale, relSlash(root, t))
		}
		if err := os.Remove(t); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "removed", relSlash(root, t))
	}
	return nil
}

// importsPlan is what the registry holds: where it goes and the packages it
// covers.
type importsPlan struct {
	Root    string
	Dir     string // the app's package directory
	Pkg     string // its name
	Imports []embedimports.Import
}

// source is the registry's Go, nil when no page imports a package.
func (p *importsPlan) source() ([]byte, error) {
	if len(p.Imports) == 0 {
		return nil, nil
	}
	paths := make([]string, len(p.Imports))
	for i, im := range p.Imports {
		paths[i] = im.Path
	}
	set, err := embedimports.Load(p.Root, paths...)
	if err != nil {
		return nil, err
	}
	for _, im := range p.Imports {
		if why := set.Errors[im.Path]; why != "" {
			return nil, fmt.Errorf("package %s: %s", im.Path, why)
		}
	}
	return embedimports.Generate(set, p.Pkg, p.Imports)
}

// planImports reads the markup of the embed app at root for what its
// scripts import; nil when it isn't an embed app. snap, when set, reads the
// module through the editor's buffers.
func planImports(snap *load.Snapshot, root string) (*importsPlan, error) {
	if !load.UsesEmbed(root) {
		return nil, nil
	}
	m := embedModuleOf(root)
	m.mu.Lock()
	dirs := slices.Clone(m.dirs)
	for _, t := range m.trees {
		dirs = append(dirs, t.dir)
	}
	m.mu.Unlock()
	var col embedimports.Collector
	seenDir := map[string]bool{}
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, filepath.FromSlash(d))
		}
		d = filepath.Clean(d)
		if seenDir[d] || !dirExists(d) {
			continue
		}
		seenDir[d] = true
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(p, ".vuka.html") {
				return nil
			}
			var src []byte
			if snap != nil {
				src, err = snap.ReadFile(p)
			} else {
				src, err = os.ReadFile(p)
			}
			if err != nil {
				return nil
			}
			col.Add(p, src)
			return nil
		})
	}
	plan := &importsPlan{Root: root, Imports: col.Imports()}
	if len(plan.Imports) == 0 {
		dir, pkg, _ := findEmbedApp(root)
		plan.Dir, plan.Pkg = dir, pkg
		return plan, nil
	}
	dir, pkg, err := findEmbedApp(root)
	if err != nil {
		return nil, err
	}
	plan.Dir, plan.Pkg = dir, pkg
	return plan, nil
}

// findEmbedApp is the directory and package name of the Go package that
// declares the app: the one calling New of the embed package or
// embed/laravel, as the editor finds the app's Config.
func findEmbedApp(root string) (dir, pkg string, err error) {
	type hit struct{ dir, pkg string }
	var hits []hit
	_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := e.Name()
		if e.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "node_modules" || name == "testdata" || name == "vendor" || fileExists(filepath.Join(p, "go.mod"))) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, "_gen.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil || f == nil {
			return nil
		}
		pkgs := map[string]bool{}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			if path != embedImport && path != embedLaravelImport {
				continue
			}
			if im.Name != nil {
				pkgs[im.Name.Name] = true
			} else if path == embedImport {
				pkgs["embed"], pkgs["vuka"] = true, true // the package's name, before and after its rename
			} else {
				pkgs["vukalaravel"] = true
			}
		}
		if len(pkgs) == 0 {
			return nil
		}
		calls := false
		ast.Inspect(f, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "New" {
					if id, ok := sel.X.(*ast.Ident); ok && pkgs[id.Name] {
						calls = true
					}
				}
			}
			return !calls
		})
		if calls {
			hits = append(hits, hit{filepath.Dir(p), f.Name.Name})
		}
		return nil
	})
	if len(hits) == 0 {
		return "", "", errors.New("no Go package of the module calls New of the embed package or embed/laravel: the registry goes beside the call that declares the app")
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].dir < hits[j].dir })
	first := hits[0]
	for _, h := range hits[1:] {
		if h.dir != first.dir {
			return "", "", fmt.Errorf("two Go packages declare an app (%s and %s): the registry goes in one of them", relSlash(root, first.dir), relSlash(root, h.dir))
		}
	}
	return first.dir, first.pkg, nil
}

// importsRegistry adds the embed app's registry to the build's overlay,
// fresh from the markup, in place of a stale file on disk: nothing lands in
// the source tree.
func importsRegistry(snap *load.Snapshot, root, tmp, overlay string, gens []load.Generated) (string, []load.Generated, error) {
	plan, err := planImports(snap, root)
	if err != nil || plan == nil || len(plan.Imports) == 0 {
		return overlay, gens, nil // a page's error is the build's to report
	}
	src, err := plan.source()
	if err != nil {
		return overlay, gens, nil
	}
	g := load.Generated{Target: filepath.Join(plan.Dir, embedimports.FileName), Src: src}
	if overlay, err = addToOverlay(overlay, tmp, []load.Generated{g}); err != nil {
		return overlay, gens, err
	}
	return overlay, append(gens, g), nil
}

// vetEmbedPages compiles the pages of an embed app as its engine does, with
// the calls their markup makes of imported packages type-checked, and
// reports what doesn't: the errors Ready and vuka:check report, for vuka vet.
func vetEmbedPages(root string) []diag.Diagnostic {
	if !load.UsesEmbed(root) {
		return nil
	}
	m := embedModuleOf(root)
	m.mu.Lock()
	dirs := slices.Clone(m.dirs)
	for _, t := range m.trees {
		dirs = append(dirs, t.dir)
	}
	m.mu.Unlock()
	var out []diag.Diagnostic
	seen := map[string]bool{}
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, filepath.FromSlash(d))
		}
		d = filepath.Clean(d)
		if seen[d] || !dirExists(d) {
			continue
		}
		seen[d] = true
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(p, ".vuka.html") {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			pg := embedPageOf(p, src)
			if pg == nil {
				return nil
			}
			for _, e := range pg.check(p, src) {
				d := diag.New(diag.Code(e.Code), "%s", e.Msg).At(diag.Span{File: relSlash(root, p), Line: e.Pos.Line, Col: e.Pos.Column, EndCol: e.Pos.Column + max(e.Len, 1)})
				if e.Help != "" {
					d.WithHelp("%s", e.Help)
				}
				out = append(out, *d)
			}
			return nil
		})
	}
	return out
}
