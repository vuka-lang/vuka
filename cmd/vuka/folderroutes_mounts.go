package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// Mounted page roots (docs/rfc/module-ui.md §3): a pages/ directory of any
// package of the module holding a _mount.vuka is a page root, its folders
// routed as if they sat in the tree's pages/ where the marker says:
//
//	//vuka:mount /admin/orders area=admin
//	package orders
//
// The root's folders join the tree's under their place there (rel), so
// every check and generated file sees them as it would those folders; only
// their packages' directories and import paths are their own. area= names
// the top folder of pages/ (admin, or the route group (admin)) whose
// layouts and guards wrap the root: its chain and pages/'s above it, never
// the folders the path passes on the way. Without it the root mounts at the
// root chain.

const (
	mountFileName  = "_mount.vuka"
	mountDirective = "//vuka:mount"
)

// pageMount is a marked page root.
type pageMount struct {
	dir, file  string // the marked pages/ directory and its _mount.vuka
	line       int    // the directive's line
	path, area string // /admin/orders, admin; "" for no area=
	rel        string // its place in the tree: admin/orders, (admin)/orders
	parent     string // the rel of the folder whose chain wraps it: the area's, "" for pages/
	importPath string
}

// span is where the marker says where the root mounts.
func (m *pageMount) span() diag.Span { return diag.Span{File: m.file, Line: m.line} }

// mount reads the marked roots dirs into the trees: the one beside the
// package main the root is below, else the module's, else the first; a
// module with no pages/ directory gets the module's, written by vuka.
func (ts routeTrees) mount(snap *load.Snapshot, root, modPath string, dirs []string, read load.ReadFunc) routeTrees {
	for _, dir := range dirs {
		t := ts.mountTree(dir)
		if t == nil {
			t = newRouteTree(snap, root, modPath, "")
			ts = append(routeTrees{t}, ts...)
		}
		m, bad := readMount(snap, t, dir, read)
		if bad != nil {
			t.clashes = append(t.clashes, *bad)
			continue
		}
		t.mounts = append(t.mounts, m)
		t.walkPages(snap, dir, m, read)
	}
	for _, t := range ts {
		if len(t.mounts) > 0 {
			// The order the walk of one pages/ directory gives: parents first,
			// siblings by name.
			slices.SortStableFunc(t.dirs, func(a, b *routeDir) int {
				return slices.Compare(strings.Split(a.rel, "/"), strings.Split(b.rel, "/"))
			})
		}
	}
	return ts
}

// mountTree is the tree a root at dir mounts into.
func (ts routeTrees) mountTree(dir string) *routeTree {
	var best *routeTree
	for _, t := range ts {
		if t.main != "" && within(dir, t.main) && (best == nil || len(t.main) > len(best.main)) {
			best = t
		}
	}
	if best != nil {
		return best
	}
	if i := slices.IndexFunc(ts, func(t *routeTree) bool { return t.main == "" }); i >= 0 {
		return ts[i]
	}
	if len(ts) > 0 {
		return ts[0]
	}
	return nil
}

// readMount is the root marked at dir, placed in t, or what is wrong with
// its marker (E0729).
func readMount(snap *load.Snapshot, t *routeTree, dir string, read load.ReadFunc) (*pageMount, *diag.Diagnostic) {
	m := &pageMount{dir: dir, file: filepath.Join(dir, mountFileName), line: 1}
	rel, _ := filepath.Rel(t.root, dir)
	m.importPath = t.modPath + "/" + load.GoRel(filepath.ToSlash(rel))
	name := filepath.ToSlash(relPath(t.root, m.file))
	src, err := read(m.file)
	if err != nil {
		return nil, diag.New("E0729", "%s: %v", name, err).At(m.span())
	}
	bad := func(help, format string, args ...any) (*pageMount, *diag.Diagnostic) {
		return nil, diag.New("E0729", "%s: "+format, append([]any{name}, args...)...).At(m.span()).WithHelp("%s", help)
	}
	var fields []string
	found := false
	for i, line := range bytes.Split(src, []byte("\n")) {
		l := strings.TrimSpace(string(line))
		if strings.HasPrefix(l, "package ") || l == "package" {
			break
		}
		rest, ok := strings.CutPrefix(l, mountDirective)
		if !ok || rest != "" && rest[0] != ' ' && rest[0] != '\t' {
			continue
		}
		if found {
			m.line = i + 1
			return bad("keep one //vuka:mount line: a page root mounts at one path", "a second //vuka:mount line")
		}
		found, m.line, fields = true, i+1, strings.Fields(rest)
	}
	if !found {
		return bad("write where it mounts above the package clause: //vuka:mount /orders", "a page root's marker says where it mounts, and this one has no //vuka:mount line")
	}
	if len(fields) == 0 {
		return bad("give the path its pages serve under: //vuka:mount /orders", "//vuka:mount names no path")
	}
	m.path = fields[0]
	for _, f := range fields[1:] {
		k, v, ok := strings.Cut(f, "=")
		if !ok || k != "area" || v == "" || m.area != "" {
			return bad("a mount takes a path and, optionally, area=<the folder of pages/ whose layouts and guards wrap it>", "//vuka:mount: %s is no option of a mount", f)
		}
		m.area = v
	}
	if !strings.HasPrefix(m.path, "/") || m.path == "/" || strings.HasSuffix(m.path, "/") {
		return bad("mount it below the root, at an absolute path: /orders, /admin/orders", "//vuka:mount %s: a page root mounts at a path below /", m.path)
	}
	segs := strings.Split(m.path[1:], "/")
	for _, s := range segs {
		if s == "" || s == "." || s == ".." || strings.HasPrefix(s, "_") || strings.HasPrefix(s, ".") || strings.ContainsAny(s, "() \t") ||
			strings.ContainsAny(s, "[]") && !validBracket(s) {
			return bad("name each segment as a folder of pages/ would: users, [id]", "//vuka:mount %s: %q can't be a segment of the path", m.path, s)
		}
	}
	m.rel = strings.Join(segs, "/")
	if m.area == "" {
		return m, nil
	}
	switch {
	case strings.ContainsAny(m.area, "/()[]") || strings.HasPrefix(m.area, "_") || strings.HasPrefix(m.area, "."):
		return bad("name a folder at the top of pages/ by its name: area=admin, or area=console for the route group (console)", "area=%s names no folder", m.area)
	case snap.IsDir(filepath.Join(t.pages, m.area)):
		if len(segs) < 2 || segs[0] != m.area {
			return bad(fmt.Sprintf("mount it below the area's path, /%s/…, or drop area=", m.area), "//vuka:mount %s: the path isn't below /%s, the path of the area %s", m.path, m.area, m.area)
		}
		m.parent = m.area
	case snap.IsDir(filepath.Join(t.pages, "("+m.area+")")):
		m.parent = "(" + m.area + ")"
		m.rel = joinRel(m.parent, m.rel)
	default:
		var areas []string
		entries, _ := snap.ReadDir(t.pages)
		for _, e := range entries {
			if n := e.Name(); e.IsDir() && !strings.HasPrefix(n, "_") && !strings.HasPrefix(n, ".") && !load.Bracketed(n) && n != urlsDirName && !load.IsGoName(filepath.Join(t.pages, n)) {
				areas = append(areas, strings.Trim(n, "()"))
			}
		}
		help := "pages/ has no folders to name"
		if len(areas) > 0 {
			help = "name a folder at the top of pages/: " + strings.Join(areas, ", ")
		}
		return bad(help, "area=%s: pages/ has no folder %s or (%s)", m.area, m.area, m.area)
	}
	return m, nil
}

// nestedMount is E0729 for a _mount.vuka at path inside pages/ or inside the
// root m.
func nestedMount(t *routeTree, m *pageMount, path string) *diag.Diagnostic {
	name := filepath.ToSlash(relPath(t.root, path))
	if m == nil {
		return diag.New("E0729", "%s: a folder of %s/ is placed by its position, and no marker moves it", name, filepath.ToSlash(relPath(t.root, t.pages))).
			At(diag.Span{File: path, Line: 1}).WithHelp("delete %s, or move the folder into the package it belongs to, as its pages/", mountFileName)
	}
	return diag.New("E0729", "%s is inside the page root %s marks already", name, filepath.ToSlash(relPath(t.root, m.file))).
		At(diag.Span{File: path, Line: 1}).WithRelated(m.span()).WithHelp("delete it: a folder in a page root is placed by its position there")
}

// mountDirs are the directories of t's mounted roots.
func (t *routeTree) mountDirs() []string {
	var out []string
	for _, m := range t.mounts {
		out = append(out, m.dir)
	}
	return out
}

// diskDir is the directory of the folder at rel in d's tree: below d's
// mounted root when rel is in it, its marker when rel is above it.
func (t *routeTree) diskDir(d *routeDir, rel string) string {
	if m := d.mount; m != nil {
		if rel == m.rel || strings.HasPrefix(rel, m.rel+"/") {
			return filepath.Join(m.dir, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(rel, m.rel), "/")))
		}
		return m.file
	}
	return filepath.Join(t.pages, filepath.FromSlash(rel))
}

// source names where a route of d comes from, for E0728: its mounted root's
// marker, or the tree's pages/ directory.
func (t *routeTree) source(d *routeDir, file string, line int) string {
	if m := d.mount; m != nil {
		return fmt.Sprintf("%s/ (mounted by %s:%d)", filepath.ToSlash(relPath(t.root, m.dir)), filepath.ToSlash(relPath(t.root, m.file)), m.line)
	}
	return fmt.Sprintf("%s/ (%s:%d)", filepath.ToSlash(relPath(t.root, t.pages)), filepath.ToSlash(relPath(t.root, file)), line)
}
