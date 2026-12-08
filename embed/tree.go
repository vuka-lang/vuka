package vuka

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// treeCfg is one domain's page tree: its markup beside its Go.
type treeCfg struct {
	name   string
	fsys   fs.FS
	dir    string // TreeDir: the real path, preferred while it exists and watched under Dev
	prefix string
	guards []string
}

// TreeOption configures a Tree.
type TreeOption func(*treeCfg)

// TreeDir is the tree's checked-out directory: it serves while it
// exists (watched under Dev) and the FS is the fallback where no tree is
// on disk, as Dir beside Pages.
func TreeDir(path string) TreeOption { return func(t *treeCfg) { t.dir = path } }

// TreePrefix is the path the tree's pages serve under by default: a
// page's default route (the type's name, Index the root) is relative to
// it. A page's Route is the pattern its router mounts it on, so it is
// whole as declared.
func TreePrefix(prefix string) TreeOption {
	return func(t *treeCfg) { t.prefix = "/" + strings.Trim(prefix, "/") }
}

// TreeGuards names the guards that run before every page of the tree,
// ahead of the page's own.
func TreeGuards(names ...string) TreeOption { return func(t *treeCfg) { t.guards = names } }

// Tree adds a domain's page tree: the markup its package holds (a
// go:embed of its pages directory) — pages at its root, components/ and
// layouts/ beside them — named so its pages never meet another domain's.
// A page whose Go package has the tree's name, or that names it with
// InTree, finds its markup there; its components and layouts resolve in
// the tree first, then in the root tree (Pages, Dir). layouts/head and
// errors/ belong to the root tree.
func Tree(name string, fsys fs.FS, opts ...TreeOption) Option {
	return func(c *config) error { return c.addTree(name, fsys, opts) }
}

func (c *config) addTree(name string, fsys fs.FS, opts []TreeOption) error {
	if !isTreeName(name) {
		return fmt.Errorf("embed: a tree's name is an identifier: letters, digits and _, from a letter or _ (%q)", name)
	}
	if fsys == nil {
		return fmt.Errorf("embed: tree %s has no FS", name)
	}
	for _, t := range c.trees {
		if t.name == name {
			return fmt.Errorf("embed: tree %s added twice", name)
		}
	}
	t := &treeCfg{name: name, fsys: fsys}
	for _, o := range opts {
		o(t)
	}
	c.trees = append(c.trees, t)
	return nil
}

// Tree adds a page tree to an App not yet serving (see the Tree option).
func (a *App) Tree(name string, fsys fs.FS, opts ...TreeOption) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.built.Load() != nil {
		return fmt.Errorf("embed: tree %s added after the app started (add trees before the first request)", name)
	}
	return a.cfg.addTree(name, fsys, opts)
}

// treeDisk is the tree's directory when it serves.
func (t *treeCfg) disk() string {
	if t.dir == "" {
		return ""
	}
	if fi, err := os.Stat(t.dir); err != nil || !fi.IsDir() {
		return ""
	}
	return t.dir
}

// source is the FS the tree reads: the directory on disk, else its FS.
// A tree handed a go:embed of "pages" (its files under pages/) reads
// that directory.
func (t *treeCfg) source() fs.FS {
	fsys := t.fsys
	if d := t.disk(); d != "" {
		fsys = os.DirFS(d)
	}
	return unwrapPages(fsys)
}

// unwrapPages is the pages directory of a go:embed of it, else the FS.
func unwrapPages(fsys fs.FS) fs.FS {
	if !pagesBelow(fsys) {
		return fsys
	}
	sub, err := fs.Sub(fsys, "pages")
	if err != nil {
		return fsys
	}
	return sub
}

// pagesBelow reports whether the tree's markup is in a pages directory
// below the FS's root: one there, and no template or tree directory at
// the root.
func pagesBelow(fsys fs.FS) bool {
	if fi, err := fs.Stat(fsys, "pages"); err != nil || !fi.IsDir() {
		return false
	}
	es, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return false
	}
	for _, e := range es {
		switch n := e.Name(); {
		case !e.IsDir() && strings.HasSuffix(n, ext):
			return false
		case e.IsDir() && (n == "components" || n == "layouts" || n == "errors"):
			return false
		}
	}
	return true
}

// routeOf is route under the tree's prefix.
func (t *treeCfg) routeOf(route string) string {
	if t == nil || t.prefix == "" || t.prefix == "/" {
		return route
	}
	if route == "/" {
		return t.prefix
	}
	return t.prefix + route
}

func isTreeName(s string) bool {
	for i, r := range s {
		switch {
		case r == '_' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z':
		case i > 0 && '0' <= r && r <= '9':
		default:
			return false
		}
	}
	return s != ""
}

// treeSep joins a domain tree's name to its layout's, so the manifest
// holds both the domain's and the root's of one name; a component's
// name takes the tree's as a package (users.components.Row).
const treeSep = "/"

// treeFile is the template name a domain tree's file has in diagnostics
// and the manifest's compile: the tree's name before its path.
func treeFile(tree, rel string) string { return tree + "/" + rel }

// layoutsOf is the manifest names of the layouts a page in tree t is
// wrapped in: its tree's layout of the name first, then the root's.
func layoutsOf(t, root *tree, names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = n
		if t != nil {
			if _, ok := t.layouts[n]; ok {
				out[i] = t.name + treeSep + n
			}
		}
	}
	return out
}

// folderLayouts is the chain of the _layout.vuka.html files of the folders
// above page file in tree t, outermost first: what wraps the page unless a
// route or a directive names its layouts.
func folderLayouts(t *tree, file string) []string {
	if t == nil {
		return nil
	}
	file = strings.TrimPrefix(file, t.name+treeSep)
	var out []string
	dir := ""
	segs := strings.Split(file, "/")
	for i := -1; i < len(segs)-1; i++ {
		if i >= 0 {
			dir += segs[i] + "/"
		}
		if _, ok := t.layouts[transpile.FolderLayoutName(dir+"_layout")]; ok {
			out = append(out, transpile.FolderLayoutName(dir+"_layout"))
		}
	}
	return out
}

// defaultLayouts is a page's layouts when it names none: app, from its
// tree or the root's.
func defaultLayouts(t, root *tree) []string {
	if t != nil {
		if _, ok := t.layouts["app"]; ok {
			return []string{t.name + treeSep + "app"}
		}
	}
	if _, ok := root.layouts["app"]; ok {
		return []string{"app"}
	}
	return nil
}

// overlay is the root's components with the tree's over them by name.
func overlay(root, t *tree) []transpile.HostTemplate {
	own := map[string]bool{}
	for _, c := range t.components {
		own[transpile.HostComponentName(c.Name)] = true
	}
	var out []transpile.HostTemplate
	for _, c := range root.components {
		if !own[transpile.HostComponentName(c.Name)] {
			out = append(out, c)
		}
	}
	return append(out, t.components...)
}

// renameCalls rewrites the components the IR's calls name, for the
// domain components the manifest holds under another name.
func renameCalls(raw json.RawMessage, rename map[string]string) (json.RawMessage, error) {
	if len(rename) == 0 || raw == nil {
		return raw, nil
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if x["t"] == "call" {
				if c, ok := x["component"].(string); ok && rename[c] != "" {
					x["component"] = rename[c]
				}
			}
			if x["self"] == true {
				if c, ok := x["on"].(string); ok && rename[c] != "" {
					x["on"] = rename[c]
				}
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return json.Marshal(v)
}

// treeNamed is a tree of the app by name.
func treeNamed(trees []*tree, name string) *tree {
	for _, t := range trees {
		if t.name == name {
			return t
		}
	}
	return nil
}

func treeNames(trees []*tree) string {
	var n []string
	for _, t := range trees {
		n = append(n, t.name)
	}
	if len(n) == 0 {
		return "none"
	}
	return strings.Join(n, ", ")
}

// pageTree is the tree page s's markup is in: the one it names, else the
// one named for its package, else the root (nil).
func pageTree(root *tree, trees []*tree, s *pageSchema, named string) (*tree, error) {
	if named != "" {
		if t := treeNamed(trees, named); t != nil {
			return t, nil
		}
		return nil, fmt.Errorf("embed: %s is InTree(%q), and no vuka.Tree has that name (trees: %s)", s.name, named, treeNames(trees))
	}
	if t := treeNamed(trees, pkgName(s.typ)); t != nil {
		return t, nil
	}
	return nil, nil
}

// pinned is the file vuka.File names, in the tree.
func (t *tree) pinned(file string) string {
	if t.name == "" {
		return file + ext
	}
	return treeFile(t.name, file+ext)
}

func (a *App) hasTreeDir() bool {
	for _, t := range a.cfg.trees {
		if t.dir != "" {
			return true
		}
	}
	return false
}

// FolderPage is one page file of a tree, routed by its path.
type FolderPage struct {
	Route string // the path under the tree's prefix: [id]/edit.vuka.html is /{id}/edit
	File  string // the file's path without .vuka.html, for File
	Name  string // the route's default name, full vuka's: users.id.edit for users/[id]/edit
	Proto any    // the page struct paired with it
}

// Under is the page's route under prefix: the tree's own, "/users" for
// index.vuka.html and "/users/{id}/edit" for [id]/edit.vuka.html.
func (p FolderPage) Under(prefix string) string {
	prefix = strings.TrimRight(prefix, "/")
	if p.Route == "/" {
		if prefix == "" {
			return "/"
		}
		return prefix
	}
	return prefix + p.Route
}

// Folder routes a tree's page files by their paths: index.vuka.html is the
// tree's root, orders/index.vuka.html is /orders, [id]/edit.vuka.html is
// /{id}/edit and [...rest].vuka.html is /{rest...}. Each file pairs with the
// struct declared beside it, which vuka generate finds (vuka_pages_gen.go);
// the structs among protos pair by their names (or File's pin of it) and win
// over a found one for the same file. A file no struct pairs with is no route
// (a page routed by hand, or a partial); a listed struct with no file is an
// error.
func Folder(fsys fs.FS, protos ...any) ([]FolderPage, error) {
	t, err := readTree(unwrapPages(fsys), "")
	if err != nil {
		return nil, err
	}
	var out []FolderPage
	seen := map[string]string{}
	for _, p := range protos {
		s, err := schemaOf(p, &depSet{types: map[reflect.Type]reflect.Value{}})
		if err != nil {
			return nil, err
		}
		file, err := t.fileFor(s.typeName)
		if err != nil {
			return nil, err
		}
		if isPrivate(file) {
			return nil, fmt.Errorf("embed: %s pairs with %s%s, a private file (a folder or file named _…): a partial is no route", s.name, file, ext)
		}
		if prev, dup := seen[file]; dup {
			return nil, fmt.Errorf("embed: %s and %s both pair with %s%s", prev, s.name, file, ext)
		}
		seen[file] = s.name
		out = append(out, FolderPage{Route: fileRoute(file), File: file, Name: fileRouteName(file), Proto: p})
	}
	fs, _, err := foundIn(t.stems())
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		if f.comp {
			continue
		}
		if _, taken := seen[f.file]; taken || isPrivate(f.file) {
			continue
		}
		seen[f.file] = reflect.TypeOf(f.proto).Elem().Name()
		out = append(out, FolderPage{Route: fileRoute(f.file), File: f.file, Name: fileRouteName(f.file), Proto: f.proto})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Route < out[j].Route })
	return out, nil
}

// fileRouteName is the name a page file's route has with none declared, as
// full vuka names folder routes: the segments joined with dots, an index
// the folder's own, a [param] its name; the tree's own index is "index".
func fileRouteName(file string) string {
	var segs []string
	parts := strings.Split(file, "/")
	for i, seg := range parts {
		switch {
		case isGroup(seg):
			continue
		case seg == "index" && i == len(parts)-1 && len(parts) > 1:
			continue
		case strings.HasPrefix(seg, "[...") && strings.HasSuffix(seg, "]"):
			seg = seg[4 : len(seg)-1]
		case strings.HasPrefix(seg, "[") && strings.HasSuffix(seg, "]"):
			seg = seg[1 : len(seg)-1]
		}
		segs = append(segs, seg)
	}
	return strings.Join(segs, ".")
}

// isGroup reports a route group's folder, (admin): it holds pages that share
// what the folder declares, and adds nothing to their URLs or names.
func isGroup(seg string) bool {
	return len(seg) > 2 && seg[0] == '(' && seg[len(seg)-1] == ')'
}

// isPrivate reports a path with a private folder or file, _parts: a partial
// of its neighbours, no route.
func isPrivate(file string) bool {
	for _, seg := range strings.Split(file, "/") {
		if strings.HasPrefix(seg, "_") {
			return true
		}
	}
	return false
}

// fileRoute is the path a page file at file (no extension) serves.
func fileRoute(file string) string {
	var segs []string
	for i, seg := range strings.Split(file, "/") {
		switch {
		case isGroup(seg):
			continue
		case seg == "index" && i == strings.Count(file, "/"):
			continue
		case strings.HasPrefix(seg, "[...") && strings.HasSuffix(seg, "]"):
			seg = "{" + seg[4:len(seg)-1] + "...}"
		case strings.HasPrefix(seg, "[") && strings.HasSuffix(seg, "]"):
			seg = "{" + seg[1:len(seg)-1] + "}"
		}
		segs = append(segs, seg)
	}
	return "/" + strings.Join(segs, "/")
}

// TreeInfo is a tree as added: its name, its FS and its prefix.
type TreeInfo struct {
	Name   string
	FS     fs.FS
	Prefix string
}

// TreeInfo is the tree added under name.
func (a *App) TreeInfo(name string) (TreeInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.cfg.trees {
		if t.name == name {
			return TreeInfo{Name: name, FS: t.fsys, Prefix: t.prefix}, true
		}
	}
	return TreeInfo{}, false
}
