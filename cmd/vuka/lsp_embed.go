package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host app using vuka through the embed package keeps its pages' markup
// in a tree of its own (vuka.Dir, or a framework adapter's default, such
// as resources/pages): .vuka.html files of markup alone, whose structs
// (embedding vuka.Component) are ordinary Go in another package, paired by the
// engine at run time by the type's name (transpile.HostPageKey) or
// vuka.File. No Vuka package holds them (load.Discover skips the tree),
// so the editor pairs them itself: it scans the module's Go for the page
// structs, compiles a page's markup against its struct's state as the
// engine does, and answers completion, hover and definition from the
// struct's fields and methods.
//
// A domain package may hold a tree of its own: the directory its Go
// registers with Tree (the embedded FS it passes) or vuka.TreeDir. Its
// pages pair with that package's structs, [id]/edit.vuka.html with Edit or
// IDEdit, and its components resolve in the tree first, then in the root
// tree. A //go:embed alone makes no tree: the FS passed as Pages (the
// resources/pages that vuka:install embeds) is the root tree.

const (
	embedImport        = "github.com/vuka-lang/vuka/embed/v2"
	embedLaravelImport = "github.com/vuka-lang/vuka/embed/laravel/v2"
	embedScanTTL       = time.Second
)

// embedPage is a template of a host app's pages tree.
type embedPage struct {
	mod  *embedModule
	root string   // the pages tree
	rel  string   // the template's slash-separated path in it
	own  string   // a domain tree's package directory ("" for the root tree)
	base []string // a domain tree's fallback: the root trees its components and layouts resolve in next
	role transpile.HostTreeRole
	typ  *embedType // a page's struct; nil when none pairs
}

// embedType is a struct of the module's Go embedding vuka.Component.
type embedType struct {
	name    string
	file    string // the Go file declaring it
	dir     string // its package's directory
	pos     token.Position
	fields  []embedField
	methods []embedMethod
	pin     string // vuka.File's path for it, "" when none
}

type embedField struct {
	name, typ, doc string
	pos            token.Position
	state          bool   // read in markup: plain, URL, Bind or Stream, or a component's own; not a dependency
	marker         string // the embed marker the type is: URL, State, Derived, Bind or Stream
	signal         bool   // browser state: a State or a Derived, read in markup, never the host's
	private        bool   // unexported: a live component's own state (or its service); a page's own Go, never read in markup
	ptype          string // the type a component's prop is declared as (transpile.HostParam)
	dep            bool   // injected, never state
}

type embedMethod struct {
	name, sig, doc string
	pos            token.Position
	computed       bool // returns a value (or a value and an error): markup calls it
}

// computedResults reports whether a method's results make it computed: one
// that isn't an error, or a value and an error.
func computedResults(r *ast.FieldList) bool {
	if r == nil {
		return false
	}
	var types []ast.Expr
	for _, f := range r.List {
		for range max(len(f.Names), 1) {
			types = append(types, f.Type)
		}
	}
	isErr := func(e ast.Expr) bool { id, ok := e.(*ast.Ident); return ok && id.Name == "error" }
	switch len(types) {
	case 1:
		return !isErr(types[0])
	case 2:
		return isErr(types[1])
	}
	return false
}

// computed are the names of the struct's computed methods, sorted.
func (t *embedType) computed() []string {
	var out []string
	for _, m := range t.methods {
		if m.computed {
			out = append(out, m.name)
		}
	}
	sort.Strings(out)
	return out
}

// lifecycle methods are a page's calls, never events.
var embedLifecycle = map[string]bool{"Mount": true, "Update": true, "Info": true, "OnChange": true, "Unmount": true}

// embedModule is what a module's Go says of its embed pages, scanned
// incrementally: each Go file parsed again only when it changed.
type embedModule struct {
	root    string
	mu      sync.Mutex
	at      time.Time // the last scan
	uses    bool      // go.mod requires the embed package
	laravel bool      // and the framework package
	files   map[string]*embedFile
	types   []*embedType
	dirs    []string // the pages trees its Go names (vuka.Dir, Config.Dir), and the defaults
	named   []string // those its Go names alone, and resources/pages for an app using the framework package
	trees   []embedTree
	islands []string            // vuka.IslandSources directories
	ctxVars []hostir.ContextVar // vuka.Shared and vuka.Context, and the adapter Config's Shared

	embedDecls map[string]*embedDeclInfo // the embed package's, once (embedDecl)
}

type embedFile struct {
	mod     time.Time
	size    int64
	dir     string
	types   []*embedType
	methods map[string][]embedMethod // by receiver type
	ifaces  map[string]bool          // the package's interface types with methods
	pins    map[string]string        // type name → vuka.File's path
	dirs    []string
	trees   []embedTree
	islands []string
	ctxVars []hostir.ContextVar

	pkg      string              // the package clause
	vars     map[string][]string // package-level variables → the directories their go:embed names
	subs     map[string]string   // variables set by fs.Sub → the directory
	treeRefs []embedRef          // the FS arguments of Tree calls
	rootRefs []embedRef          // the FS passed as Pages
}

// embedRef names a package-level variable a call passes as an FS: one of
// the calling file's package (pkgs empty), or of a package it imports
// under one of pkgs.
type embedRef struct {
	dir  string
	pkgs []string
	name string
}

// embedVar is a package-level variable holding a tree's FS: the
// directories it embeds, in the package declaring it.
type embedVar struct {
	dir, pkg string
	dirs     []string
}

// embedTree is a domain's page tree: the directory its package embeds
// (//go:embed all:pages) or names (vuka.TreeDir), and the package's.
type embedTree struct{ dir, owner string }

var embedModules sync.Map // module root → *embedModule

func init() { load.EmbedTree = dirInEmbedTree }

// dirInEmbedTree reports whether dir is in a pages tree of the embed app at
// root.
func dirInEmbedTree(root, dir string) bool {
	m := embedModuleOf(root)
	m.mu.Lock()
	defer m.mu.Unlock()
	in := func(tree string) bool {
		rel, err := filepath.Rel(tree, dir)
		return err == nil && !strings.HasPrefix(rel, "..")
	}
	for _, d := range m.named {
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, filepath.FromSlash(d))
		}
		if in(d) {
			return true
		}
	}
	for _, t := range m.trees {
		if in(t.dir) {
			return true
		}
	}
	return false
}

// embedModuleOf is the scan of the module at root, brought up to date.
func embedModuleOf(root string) *embedModule {
	v, _ := embedModules.LoadOrStore(root, &embedModule{root: root, files: map[string]*embedFile{}})
	m := v.(*embedModule)
	m.mu.Lock()
	defer m.mu.Unlock()
	if time.Since(m.at) >= embedScanTTL {
		m.scan()
	}
	return m
}

// forgetEmbedScans makes the next asks rescan: a Go file was saved.
func forgetEmbedScans() {
	embedModules.Range(func(_, v any) bool {
		m := v.(*embedModule)
		m.mu.Lock()
		m.at = time.Time{}
		m.mu.Unlock()
		return true
	})
}

// scan walks the module's Go, parsing the files that changed. m.mu is held.
func (m *embedModule) scan() {
	m.at = time.Now()
	gomod, err := os.ReadFile(filepath.Join(m.root, "go.mod"))
	m.uses = err == nil && bytes.Contains(gomod, []byte("github.com/vuka-lang/vuka/embed/"))
	m.laravel = err == nil && bytes.Contains(gomod, []byte(embedLaravelImport))
	if !m.uses {
		m.files, m.types = map[string]*embedFile{}, nil
		return
	}
	seen := map[string]bool{}
	changed := false
	_ = filepath.WalkDir(m.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != m.root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "node_modules" || name == "testdata" || name == "vendor" || fileExists(filepath.Join(p, "go.mod"))) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		seen[p] = true
		if f := m.files[p]; f != nil && f.mod.Equal(info.ModTime()) && f.size == info.Size() {
			return nil
		}
		changed = true
		m.files[p] = parseEmbedFile(p, info)
		return nil
	})
	for p := range m.files {
		if !seen[p] {
			delete(m.files, p)
			changed = true
		}
	}
	if changed || m.dirs == nil {
		m.assemble()
	}
}

// assemble joins the files' findings: methods and interfaces are the
// package's, pins and trees the module's.
func (m *embedModule) assemble() {
	methods := map[string][]embedMethod{} // dir + "\x00" + type
	ifaces := map[string]bool{}
	pins := map[string]string{}
	trees := map[embedTree]bool{}
	dirs := map[string]bool{"pages": true, "resources/pages": true}
	named := map[string]bool{}
	isl := map[string]bool{}
	cvars := map[string]hostir.ContextVar{}
	paths := make([]string, 0, len(m.files))
	for p := range m.files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	vars := map[string][]embedVar{}
	for _, p := range paths {
		f := m.files[p]
		for n, ds := range f.vars {
			vars[n] = append(vars[n], embedVar{f.dir, f.pkg, ds})
		}
		for n, d := range f.subs {
			vars[n] = append(vars[n], embedVar{f.dir, f.pkg, []string{d}})
		}
	}
	resolve := func(r embedRef) []embedVar {
		var out []embedVar
		for _, v := range vars[r.name] {
			if len(r.pkgs) == 0 && v.dir == r.dir || len(r.pkgs) > 0 && slices.Contains(r.pkgs, v.pkg) {
				out = append(out, v)
			}
		}
		return out
	}
	for _, p := range paths {
		f := m.files[p]
		for _, r := range f.treeRefs {
			for _, v := range resolve(r) {
				for _, d := range v.dirs {
					trees[embedTree{dir: d, owner: v.dir}] = true
				}
			}
		}
		for _, r := range f.rootRefs {
			for _, v := range resolve(r) {
				for _, d := range v.dirs {
					dirs[filepath.ToSlash(d)] = true
					named[filepath.ToSlash(d)] = true
				}
			}
		}
		for recv, ms := range f.methods {
			methods[f.dir+"\x00"+recv] = append(methods[f.dir+"\x00"+recv], ms...)
		}
		for n := range f.ifaces {
			ifaces[f.dir+"\x00"+n] = true
		}
		for t, file := range f.pins {
			pins[t] = file
		}
		for _, d := range f.dirs {
			dirs[filepath.ToSlash(filepath.Clean(d))] = true
			named[filepath.ToSlash(filepath.Clean(d))] = true
		}
		for _, d := range f.islands {
			isl[d] = true
		}
		for _, v := range f.ctxVars {
			cvars[v.Name] = v
		}
		for _, tr := range f.trees {
			trees[tr] = true
		}
	}
	m.types = nil
	for _, p := range paths {
		f := m.files[p]
		for _, parsed := range f.types {
			// a copy: what a scan hands out is never written again
			t := *parsed
			t.fields = append([]embedField(nil), parsed.fields...)
			t.methods = methods[t.dir+"\x00"+t.name]
			t.pin = pins[t.name]
			for i := range t.fields {
				fd := &t.fields[i]
				if fd.state && fd.marker == "" && ifaces[t.dir+"\x00"+fd.typ] {
					fd.state, fd.dep = false, true // a named interface: a dependency
				}
			}
			m.types = append(m.types, &t)
		}
	}
	if m.laravel {
		named["resources/pages"] = true
	}
	m.dirs = m.dirs[:0]
	for d := range dirs {
		m.dirs = append(m.dirs, d)
	}
	sort.Strings(m.dirs)
	m.named = m.named[:0]
	for d := range named {
		m.named = append(m.named, d)
	}
	sort.Strings(m.named)
	m.trees = m.trees[:0]
	for tr := range trees {
		m.trees = append(m.trees, tr)
	}
	sort.Slice(m.trees, func(i, j int) bool { return m.trees[i].dir < m.trees[j].dir })
	m.ctxVars = m.ctxVars[:0]
	for _, v := range cvars {
		m.ctxVars = append(m.ctxVars, v)
	}
	sort.Slice(m.ctxVars, func(i, j int) bool { return m.ctxVars[i].Name < m.ctxVars[j].Name })
	m.islands = m.islands[:0]
	for d := range isl {
		m.islands = append(m.islands, d)
	}
	sort.Strings(m.islands)
}

// parseEmbedFile reads a Go file for its page structs, methods,
// interfaces, vuka.File pins and the pages trees it names.
// embedDefaultName is the name a file with an unaliased import of the embed
// package spells it by: embed, the name the package had, when the file uses
// that and imports no other package under it; else vuka.
func embedDefaultName(file *ast.File) string {
	old := false
	for _, im := range file.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == "embed" && im.Name == nil {
			return "vuka" // the standard library's embed holds the name
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if se, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := se.X.(*ast.Ident); ok && x.Name == "embed" {
				old = true
			}
		}
		return !old
	})
	if old {
		return "embed"
	}
	return "vuka"
}

func parseEmbedFile(path string, info fs.FileInfo) *embedFile {
	f := &embedFile{mod: info.ModTime(), size: info.Size(), dir: filepath.Dir(path),
		methods: map[string][]embedMethod{}, ifaces: map[string]bool{}, pins: map[string]string{},
		vars: map[string][]string{}, subs: map[string]string{}}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if file == nil {
		return f
	}
	_ = err // a file mid-edit still gives what parsed
	f.pkg = file.Name.Name
	var embedName, laravelName string
	embedIn := false
	imported := map[string]string{} // the name a file spells an import by → its package's
	for _, im := range file.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		name := ""
		if im.Name != nil {
			name = im.Name.Name
		}
		base := pathpkg.Base(p)
		if versionSuffix.MatchString(base) {
			base = pathpkg.Base(pathpkg.Dir(p))
		}
		imported[or(name, base)] = base
		switch p {
		case embedImport:
			embedName, embedIn = name, true
		case embedLaravelImport:
			laravelName = or(name, "vukalaravel")
		}
	}
	if embedIn && embedName == "" {
		embedName = embedDefaultName(file)
	}
	if embedName == "" && laravelName == "" {
		// methods and interfaces still count for a page declared in a
		// sibling file
		embedName = "\x00"
	}
	isSel := func(e ast.Expr, pkg, name string) bool {
		s, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		x, ok := s.X.(*ast.Ident)
		return ok && x.Name == pkg && (name == "" || s.Sel.Name == name)
	}
	strs := func(es []ast.Expr) []string {
		var out []string
		for _, e := range es {
			if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
				if s, err := strconv.Unquote(b.Value); err == nil {
					out = append(out, s)
				}
			}
		}
		return out
	}
	str := func(e ast.Expr) (string, bool) {
		if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
			s, err := strconv.Unquote(b.Value)
			return s, err == nil
		}
		return "", false
	}
	ref := func(e ast.Expr) (embedRef, bool) {
		switch x := e.(type) {
		case *ast.Ident:
			return embedRef{dir: f.dir, name: x.Name}, true
		case *ast.SelectorExpr:
			if q, ok := x.X.(*ast.Ident); ok {
				return embedRef{dir: f.dir, pkgs: []string{q.Name, imported[q.Name]}, name: x.Sel.Name}, true
			}
		}
		return embedRef{}, false
	}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil || len(d.Recv.List) == 0 || !d.Name.IsExported() {
				continue
			}
			recv := typeNameOf(d.Recv.List[0].Type)
			sig := *d
			sig.Body, sig.Doc = nil, nil
			var b bytes.Buffer
			_ = printer.Fprint(&b, fset, &sig)
			f.methods[recv] = append(f.methods[recv], embedMethod{name: d.Name.Name, sig: b.String(), doc: d.Doc.Text(), pos: fset.Position(d.Name.Pos()), computed: computedResults(d.Type.Results)})
		case *ast.GenDecl:
			if d.Tok == token.VAR {
				for _, s := range d.Specs {
					vs := s.(*ast.ValueSpec)
					name := vs.Names[0].Name
					for _, cg := range []*ast.CommentGroup{d.Doc, vs.Doc} {
						if cg == nil {
							continue
						}
						for _, c := range cg.List {
							rest, ok := strings.CutPrefix(c.Text, "//go:embed ")
							if !ok {
								continue
							}
							for _, pat := range goEmbedPaths(rest) {
								if !strings.ContainsAny(pat, "*?[") {
									f.vars[name] = append(f.vars[name], filepath.Join(f.dir, filepath.FromSlash(pat)))
								}
							}
						}
					}
					if len(vs.Values) == 1 {
						if c, ok := vs.Values[0].(*ast.CallExpr); ok && isSel(c.Fun, "fs", "Sub") && len(c.Args) == 2 {
							if sub, ok := str(c.Args[1]); ok {
								f.subs[name] = filepath.Join(f.dir, filepath.FromSlash(sub))
							}
						}
					}
				}
				continue
			}
			if d.Tok != token.TYPE {
				continue
			}
			for _, s := range d.Specs {
				ts := s.(*ast.TypeSpec)
				switch t := ts.Type.(type) {
				case *ast.InterfaceType:
					if t.Methods != nil && len(t.Methods.List) > 0 {
						f.ifaces[ts.Name.Name] = true
					}
				case *ast.StructType:
					if et := embedStruct(fset, ts, t, embedName, isSel); et != nil {
						et.file, et.dir = path, f.dir
						if et.pos.Line == 0 {
							et.pos = fset.Position(ts.Name.Pos())
						}
						f.types = append(f.types, et)
					}
				}
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			switch {
			case isSel(n.Fun, embedName, "TreeDir") && len(n.Args) == 1:
				if s, ok := str(n.Args[0]); ok {
					f.trees = append(f.trees, embedTree{dir: filepath.Join(f.dir, filepath.FromSlash(s)), owner: f.dir})
				}
			case isSel(n.Fun, embedName, "Pages") && len(n.Args) == 1:
				if r, ok := ref(n.Args[0]); ok {
					f.rootRefs = append(f.rootRefs, r)
				}
			case isTreeCall(n) && len(n.Args) >= 2:
				if r, ok := ref(n.Args[1]); ok {
					f.treeRefs = append(f.treeRefs, r)
				}
			case isSel(n.Fun, embedName, "Dir") && len(n.Args) == 1:
				if s, ok := str(n.Args[0]); ok {
					f.dirs = append(f.dirs, s)
				}
			case isSel(n.Fun, embedName, "Shared") && len(n.Args) >= 1:
				f.ctxVars = append(f.ctxVars, hostir.ContextVar{Name: "shared", Fields: strs(n.Args[1:])})
			case isSel(n.Fun, embedName, "Context") && len(n.Args) >= 2:
				if s, ok := str(n.Args[0]); ok {
					f.ctxVars = append(f.ctxVars, hostir.ContextVar{Name: s, Fields: strs(n.Args[2:])})
				}
			case isSel(n.Fun, embedName, "IslandSources") && len(n.Args) == 1:
				if s, ok := str(n.Args[0]); ok {
					f.islands = append(f.islands, s)
				}
			case len(n.Args) >= 2:
				// app.Page(&T{…}, …, vuka.File("rooms/view"))
				u, ok := n.Args[0].(*ast.UnaryExpr)
				if !ok || u.Op != token.AND {
					break
				}
				cl, ok := u.X.(*ast.CompositeLit)
				if !ok {
					break
				}
				tn := typeNameOf(cl.Type)
				for _, a := range n.Args[1:] {
					if c, ok := a.(*ast.CallExpr); ok && isSel(c.Fun, embedName, "File") && len(c.Args) == 1 {
						if s, ok := str(c.Args[0]); ok && tn != "" {
							f.pins[tn] = s
						}
					}
				}
			}
		case *ast.CompositeLit:
			// a framework adapter's Config{Dir: "…"}
			t := n.Type
			switch x := t.(type) {
			case *ast.IndexExpr:
				t = x.X
			case *ast.IndexListExpr:
				t = x.X
			}
			if laravelName == "" || !isSel(t, laravelName, "Config") {
				break
			}
			shared := hostir.ContextVar{}
			for _, e := range n.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				switch k, _ := kv.Key.(*ast.Ident); {
				case k == nil:
				case k.Name == "Shared":
					shared.Name = "shared"
				case k.Name == "SharedFields":
					if cl, ok := kv.Value.(*ast.CompositeLit); ok {
						shared.Fields = strs(cl.Elts)
					}
				case k.Name == "IslandSources":
					if s, ok := str(kv.Value); ok {
						f.islands = append(f.islands, s)
					}
				case k.Name == "Dir":
					if s, ok := str(kv.Value); ok {
						f.dirs = append(f.dirs, s)
					}
				case k.Name == "Pages":
					if r, ok := ref(kv.Value); ok {
						f.rootRefs = append(f.rootRefs, r)
					}
				}
			}
			if shared.Name != "" {
				f.ctxVars = append(f.ctxVars, shared)
			}
		}
		return true
	})
	return f
}

// isTreeCall reports a call of a function or method named Tree.
func isTreeCall(c *ast.CallExpr) bool {
	switch x := c.Fun.(type) {
	case *ast.SelectorExpr:
		return x.Sel.Name == "Tree"
	case *ast.Ident:
		return x.Name == "Tree"
	}
	return false
}

var versionSuffix = regexp.MustCompile(`^v[0-9]+$`)

// goEmbedPaths are the paths of a //go:embed line, without a leading
// all: and their quotes.
func goEmbedPaths(line string) []string {
	var out []string
	for _, f := range strings.Fields(line) {
		f = strings.TrimPrefix(f, "all:")
		if u, err := strconv.Unquote(f); err == nil {
			f = strings.TrimPrefix(u, "all:")
		}
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// typeNameOf is the type name a receiver or composite literal's type spells:
// T, *T, T[X], pkg.T.
func typeNameOf(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.SelectorExpr:
			return x.Sel.Name
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}

// paramTypeOf is the type a component's prop of Go type e is declared as.
func paramTypeOf(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.ArrayType:
		return "list"
	case *ast.MapType, *ast.StructType:
		return "object"
	case *ast.Ident:
		switch x.Name {
		case "string":
			return "string"
		case "bool":
			return "bool"
		case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
			return "int"
		case "float32", "float64":
			return "float"
		}
	}
	return "any"
}

// embedStruct is the struct ts when it embeds vuka.Component (by value), its
// fields classified as the engine's schema classifies them (embed's
// fieldOf): a pointer or a non-empty interface is a dependency, the
// markers URL, Bind and Stream are state; State and Derived are browser
// state, read in markup and never the host's, exported or not. An
// unexported field is a live component's own state (a pointer or
// interface: an injected service).
func embedStruct(fset *token.FileSet, ts *ast.TypeSpec, st *ast.StructType, embedName string, isSel func(ast.Expr, string, string) bool) *embedType {
	t := &embedType{name: ts.Name.Name, pos: fset.Position(ts.Name.Pos())}
	page := false
	for _, fl := range st.Fields.List {
		if len(fl.Names) == 0 && (isSel(fl.Type, embedName, "Page") || isSel(fl.Type, embedName, "Component")) {
			page = true
			continue
		}
		if fl.Tag != nil {
			if tag, err := strconv.Unquote(fl.Tag.Value); err == nil && reflect.StructTag(tag).Get("vuka") == "-" {
				continue
			}
		}
		var b bytes.Buffer
		_ = printer.Fprint(&b, fset, fl.Type)
		fd := embedField{typ: b.String(), doc: or(fl.Doc.Text(), fl.Comment.Text()), state: true, ptype: paramTypeOf(fl.Type)}
		switch x := fl.Type.(type) {
		case *ast.StarExpr:
			fd.state, fd.dep = false, true
		case *ast.InterfaceType:
			if x.Methods != nil && len(x.Methods.List) > 0 {
				fd.state, fd.dep = false, true
			}
		case *ast.IndexExpr:
			for _, m := range []string{"URL", "State", "Derived", "Bind", "Stream"} {
				if isSel(x.X, embedName, m) || m == "URL" && isSel(x.X, embedName, "Url") {
					fd.marker = m
				}
			}
			if fd.marker == "State" || fd.marker == "Derived" {
				fd.state, fd.signal = false, true
			}
		}
		names := fl.Names
		if len(names) == 0 {
			names = []*ast.Ident{{Name: typeNameOf(fl.Type), NamePos: fl.Type.Pos()}}
		}
		for _, n := range names {
			if n.Name == "" || n.Name == "_" {
				continue
			}
			fd := fd
			fd.name, fd.pos = n.Name, fset.Position(n.Pos())
			fd.private = !ast.IsExported(n.Name)
			t.fields = append(t.fields, fd)
		}
	}
	if !page {
		return nil
	}
	return t
}

// embedCandidate is the module root of the template at path, its text
// src, when it may be a pages tree's: runtime markup, in a module; ""
// otherwise.
func embedCandidate(path string, src []byte) string {
	if !runtimeMarkup(path, src) {
		return ""
	}
	return moduleRootOf(filepath.Dir(path))
}

// runtimeMarkup reports whether the template at path, its text src, is
// runtime markup, as load.Discover's rule (#725) has it: markup alone, in a
// directory with no .go, .vuka or .templ file whose every template is
// markup alone. No Vuka package holds it (the embed package's engine
// compiles it at run time), so it never gets a package clause, imports or
// a script.
func runtimeMarkup(path string, src []byte) bool {
	if !strings.HasSuffix(path, ".vuka.html") || !markupOrImports(path, src) {
		return false
	}
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(n, ".go") && load.InEmbedTree(moduleRootOf(dir), dir) {
			continue // an embed app's struct beside its markup
		}
		if strings.HasSuffix(n, ".go") || strings.HasSuffix(n, ".vuka") || strings.HasSuffix(n, ".templ") {
			return false // a package of its own
		}
		if strings.HasSuffix(n, ".vuka.html") && !sameFile(filepath.Join(dir, n), path) {
			if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil && !markupOrImports(filepath.Join(dir, n), b) {
				return false // a template declaring Go makes it a package (load.Discover)
			}
		}
	}
	return true
}

// markupOrImports reports whether the template at path, its text src, is
// markup alone, or, in an embed app, markup with a script of imports alone:
// what the embed package compiles at run time.
func markupOrImports(path string, src []byte) bool {
	if transpile.MarkupAlone(src) {
		return true
	}
	return transpile.ImportsOnlyScript(src) && load.UsesEmbed(moduleRootOf(filepath.Dir(path)))
}

// embedPageOf is the template at path, its text src, as a page tree's of a
// host app using the embed package; nil when it is none: a template
// declaring Go, one beside Go, or one outside every pages tree the
// module's Go names (and the defaults, resources/pages and pages).
func embedPageOf(path string, src []byte) *embedPage {
	root := embedCandidate(path, src)
	if root == "" {
		return nil
	}
	return embedPageAt(root, path)
}

// embedPageAt is the template at path as a page tree's of the host app at
// the module root, whatever its text.
func embedPageAt(root, path string) *embedPage {
	m := embedModuleOf(root)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.uses {
		return nil
	}
	var tree, owner string
	for _, d := range m.dirs {
		t := d
		if !filepath.IsAbs(t) {
			t = filepath.Join(root, filepath.FromSlash(d))
		}
		if rel, err := filepath.Rel(t, path); err == nil && !strings.HasPrefix(rel, "..") && len(t) > len(tree) {
			tree, owner = t, ""
		}
	}
	for _, tr := range m.trees {
		if rel, err := filepath.Rel(tr.dir, path); err == nil && !strings.HasPrefix(rel, "..") && len(tr.dir) >= len(tree) {
			tree, owner = tr.dir, tr.owner
		}
	}
	if tree == "" {
		return nil
	}
	rel, _ := filepath.Rel(tree, path)
	pg := &embedPage{mod: m, root: tree, own: owner, rel: filepath.ToSlash(rel), role: transpile.HostTreeRoleOf(filepath.ToSlash(rel))}
	if owner != "" {
		for _, d := range m.dirs {
			if !filepath.IsAbs(d) {
				d = filepath.Join(root, filepath.FromSlash(d))
			}
			if dirExists(d) && !sameFile(d, tree) && !slices.ContainsFunc(pg.base, func(b string) bool { return sameFile(b, d) }) {
				pg.base = append(pg.base, d)
			}
		}
	}
	switch pg.role {
	case transpile.HostTreePage:
		pg.typ = m.pageType(strings.TrimSuffix(pg.rel, ".vuka.html"), owner)
	case transpile.HostTreeComponent:
		pg.typ = m.componentTypeLocked(pg.rel)
	}
	return pg
}

// pageType is the struct the engine pairs with the page at name (its
// path without .vuka.html): the one vuka.File pins to it, else the one
// whose name has its key — the path's, else the path's without its
// [params]. A domain tree's page (owner, its package's directory) pairs
// with the package's structs first. m.mu is held.
func (m *embedModule) pageType(name, owner string) *embedType {
	for _, t := range m.pairable(owner) {
		if t.pin == name {
			return t
		}
	}
	for _, key := range []string{transpile.HostPageKey(name), transpile.HostPageShortKey(name)} {
		if key == "" {
			continue
		}
		for _, t := range m.pairable(owner) {
			if t.pin == "" && transpile.HostPageKey(t.name) == key {
				return t
			}
		}
	}
	return nil
}

// componentType is the struct of the component whose file is at path: the
// one whose name has the file's, as vuka.Components pairs them. A struct
// that also pairs with a page isn't a component's.
func (m *embedModule) componentType(path string) *embedType {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.componentTypeLocked(path)
}

func (m *embedModule) componentTypeLocked(path string) *embedType {
	key := transpile.HostPageKey(strings.TrimSuffix(filepath.Base(path), ".vuka.html"))
	for _, t := range m.types {
		if transpile.HostPageKey(t.name) == key {
			return t
		}
	}
	return nil
}

// pairable is the structs a page of a tree may pair with: the module's,
// or, for a domain's tree, its package's.
func (m *embedModule) pairable(owner string) []*embedType {
	if owner == "" {
		return m.types
	}
	var own []*embedType
	for _, t := range m.types {
		if sameFile(t.dir, owner) {
			own = append(own, t)
		}
	}
	return own
}

// moduleRootOf is the directory of the go.mod at or above dir.
func moduleRootOf(dir string) string {
	d, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		if fileExists(filepath.Join(d, "go.mod")) {
			return d
		}
		up := filepath.Dir(d)
		if up == d {
			return ""
		}
		d = up
	}
}

// components are the components a template of the tree places: the
// tree's own, over the root tree's for a domain's.
func (pg *embedPage) components() []transpile.HostTemplate {
	own, _ := readTemplates(findComponentsIn(pg.root))
	if len(pg.base) == 0 {
		return own
	}
	shadowed := map[string]bool{}
	for _, c := range own {
		shadowed[transpile.HostComponentName(c.Name)] = true
	}
	var out []transpile.HostTemplate
	for _, d := range pg.base {
		root, _ := readTemplates(findComponentsIn(d))
		for _, c := range root {
			if !shadowed[transpile.HostComponentName(c.Name)] {
				out = append(out, c)
			}
		}
	}
	return append(out, own...)
}

// state is the names the markup of a page's file reads: its state fields,
// the exported ones.
func (t *embedType) state() []string {
	var fields []string
	for _, f := range t.fields {
		if f.state && !f.private || f.signal {
			fields = append(fields, f.name)
		}
	}
	return fields
}

// signals are the names of the browser state the markup of a page or a
// component reads and writes: its States and Deriveds.
func (t *embedType) signals() []string {
	var fields []string
	for _, f := range t.fields {
		if f.signal {
			fields = append(fields, f.name)
		}
	}
	return fields
}

// liveState is the names a live component's markup reads: its props and
// its own state.
func (t *embedType) liveState() []string {
	var fields []string
	for _, f := range t.fields {
		if f.state || f.signal {
			fields = append(fields, f.name)
		}
	}
	return fields
}

// isProp reports whether the field is a component's prop: an exported
// plain field.
func (f *embedField) isProp() bool { return f.state && f.marker == "" && !f.private }

// params are the props of a component struct: its exported plain fields,
// typed.
func (t *embedType) params() []transpile.HostParam {
	ps := []transpile.HostParam{}
	for _, f := range t.fields {
		switch {
		case f.isProp():
			ps = append(ps, transpile.HostParam{Name: f.name, Type: f.ptype})
		case f.marker == "State" && !f.private:
			ps = append(ps, transpile.HostParam{Name: f.name, Type: "signal"}) // the parent's state
		}
	}
	return ps
}

// live reports whether a component of this struct is live — it keeps
// unexported state, an event method, Mount or an injected
// dependency — and why.
func (t *embedType) live() (bool, string) {
	for _, f := range t.fields {
		switch {
		case f.private && (f.state || f.signal):
			return true, "its own state " + f.name
		case f.dep:
			return true, "the injected " + f.name
		}
	}
	for _, m := range t.methods {
		switch {
		case m.name == "Mount", m.name == "Update", m.name == "Info", m.name == "OnChange", m.name == "Unmount":
			return true, m.name
		case m.name != "Head" && !m.computed:
			return true, "the event " + m.name
		}
	}
	return false, ""
}

// check is what the engine's compile reports of the template, its text
// src, at path: a page compiled against its struct's state, placing the
// tree's components (and the islands vuka.IslandSources names); a
// layout, the head, an error page or a component as the engine compiles
// them.
func (pg *embedPage) check(path string, src []byte) transpile.ErrorList {
	hctx := &transpile.HostContext{State: map[string][]string{}}
	if pg.mod != nil {
		pg.mod.mu.Lock()
		hctx.Vars = append(hctx.Vars, pg.mod.ctxVars...)
		pg.mod.mu.Unlock()
		hctx.Vars = pg.mod.withSharedShape(hctx.Vars)
	}
	var errs error
	switch pg.role {
	case transpile.HostTreeHead:
		_, errs = transpile.EmitHeadIR(path, src)
	case transpile.HostTreeLayout:
		_, errs = transpile.EmitHostLayouts(nil, []transpile.HostTemplate{{Name: path, Src: src}}, pg.components(), hctx, nil)
	default:
		comps := pg.components()
		var pages []transpile.HostTemplate
		inComps := false
		for i, c := range comps {
			if sameFile(c.Name, path) {
				comps[i].Src, inComps = src, true
			}
		}
		page := transpile.HostTemplate{Name: path, Src: src, GoHost: true, GoHome: pg.goHome(), Checker: pg.checker()}
		if pg.typ != nil && pg.role == transpile.HostTreePage {
			page.Methods = pg.typ.computed()
			page.Type = pg.mod.hostType(pg.typ)

			page.Signals = pg.typ.signals()
			page.Type = pg.mod.hostType(pg.typ)
		}
		for i := range comps {
			comps[i].Checker = &embedimports.Checker{Root: pg.mod.root}
			if t := pg.mod.componentType(comps[i].Name); t != nil {
				comps[i].Params = t.params()
				comps[i].Methods = t.computed()
				comps[i].Type = pg.mod.hostType(t)

				comps[i].Signals = t.signals()
				comps[i].Type = pg.mod.hostType(t)
				if live, _ := t.live(); live {
					comps[i].Live = true
					hctx.State[comps[i].Name] = t.liveState()
				}
			}
		}
		switch {
		case pg.role == transpile.HostTreeError:
			hctx = nil
		case pg.typ != nil && pg.role == transpile.HostTreePage:
			hctx.State[path] = pg.typ.state()
		}
		if !inComps {
			pages = append(pages, page)
		}
		var islands []transpile.HostIsland
		pg.mod.mu.Lock()
		srcs := append([]string(nil), pg.mod.islands...)
		pg.mod.mu.Unlock()
		for _, d := range srcs {
			if !filepath.IsAbs(d) {
				d = filepath.Join(pg.mod.root, d)
			}
			if dirExists(d) {
				if is, _, err := hostIslands(pg.mod.root, d); err == nil {
					islands = append(islands, is...)
				}
			}
		}
		_, errs = transpile.EmitHostContextIslands(pages, comps, hctx, islands)
	}
	if errs == nil {
		return nil
	}
	var list transpile.ErrorList
	var e *transpile.Error
	switch {
	case errors.As(errs, &list):
	case errors.As(errs, &e):
		list = transpile.ErrorList{e}
	default:
		return transpile.ErrorList{{Msg: errs.Error()}}
	}
	var out transpile.ErrorList
	for _, e := range list {
		if e.Pos.Filename == "" || sameFile(e.Pos.Filename, path) {
			out = append(out, e)
		}
	}
	return out
}

// diagnostics are the check's errors at the text src, and for a page no
// struct pairs with, a hint saying how one does.
func (pg *embedPage) diagnostics(path string, src []byte) *diagSet {
	d := &diagSet{text: src}
	for _, e := range pg.check(path, src) {
		off := e.Pos.Offset
		if off == 0 && e.Pos.Line > 1 {
			off = offsetAt(src, e.Pos.Line, e.Pos.Column)
		}
		end := off + e.Len
		if e.Len == 0 {
			for end < len(src) && isIdentByte(src[end]) {
				end++ // the name it is about
			}
		}
		d.list = append(d.list, diagnosticFix(lspFromError(lspRange{d.at(off), d.at(end)}, e), e, src, func(o int) int { return o }))
	}
	if pg.role == transpile.HostTreePage && pg.typ == nil {
		name := strings.TrimSuffix(pg.rel, ".vuka.html")
		d.list = append(d.list, map[string]any{
			"range":    lspRange{d.at(0), d.at(0)},
			"severity": 3,
			"source":   "vuka",
			"message": "no page struct pairs with " + pg.rel + " in this module's Go: a struct embedding vuka.Component named " +
				embedTypeName(name) + " does (or vuka.File(" + strconv.Quote(name) + ") on its app.Page); until one does, its names are unchecked",
		})
	}
	return d
}

// embedTypeName is a type name pairing with the page at name.
func embedTypeName(name string) string {
	if short := strings.Join(slices.DeleteFunc(strings.Split(name, "/"), func(seg string) bool {
		return strings.HasPrefix(seg, "[") && strings.HasSuffix(seg, "]")
	}), "/"); short != "" {
		name = short
	}
	var b strings.Builder
	up := true
	for _, r := range name {
		switch {
		case r == '/' || r == '-' || r == '_' || r == '.':
			up = true
		case up:
			b.WriteString(strings.ToUpper(string(r)))
			up = false
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// embedRequest answers a request on an embed page: completion of its
// struct's fields and events and ctx's members besides the markup's,
// hover and definition of them. False leaves the request to the rest.
func (p *proxy) embedRequest(m *rpcMsg, path string) bool {
	switch m.Method {
	case "textDocument/completion", "textDocument/hover", "textDocument/definition", "textDocument/declaration", "textDocument/signatureHelp":
	default:
		return false
	}
	src := p.sourceText(path)
	if !strings.HasSuffix(path, ".vuka.html") || !markupOrImports(path, src) {
		return false
	}
	var params struct {
		Position lspPosition `json:"position"`
	}
	if json.Unmarshal(m.Params, &params) != nil {
		return false
	}
	if embedCandidate(path, src) == "" {
		return false
	}
	// No Vuka package holds the file, so nothing else answers it: the
	// module's scan runs off the loop.
	go func() {
		var result any
		if pg := embedPageOf(path, src); pg != nil {
			off := offsetOf(src, params.Position)
			result = p.embedAnswer(pg, m.Method, path, src, off)
		}
		_ = p.editor.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
	}()
	return true
}

// embedPath is the dotted name ending at the word around off: its parts,
// and where the word is.
func embedPath(src []byte, off int) (parts []string, start, end int) {
	off = min(off, len(src))
	start, end = off, off
	for start > 0 && isIdentByte(src[start-1]) {
		start--
	}
	for end < len(src) && isIdentByte(src[end]) {
		end++
	}
	parts = []string{string(src[start:end])}
	for i := start; i > 1 && src[i-1] == '.'; {
		j := i - 1
		for j > 0 && isIdentByte(src[j-1]) {
			j--
		}
		if j == i-1 {
			break
		}
		parts = append([]string{string(src[j : i-1])}, parts...)
		i = j
	}
	return parts, start, end
}

// inCode reports whether off is in the markup's code: a hole, a
// statement, an attribute's {…} — not its text or a tag's name or
// attribute.
func inCode(src []byte, off int) bool {
	if off > 0 && markupText(src)(off-1) {
		return false
	}
	if _, _, ok := htmlAttrAt(src, off); ok {
		return false
	}
	if _, ok := htmlTagAt(src, off); ok {
		return false
	}
	return true
}

func (p *proxy) embedComplete(pg *embedPage, path string, src []byte, off int) any {
	empty := map[string]any{"isIncomplete": false, "items": []any{}}
	vf := &vfile{source: path, from: src}
	if spot, ok := completionSpot(src, off); ok {
		switch {
		case spot.kind == "tag":
			return embedTagItems(pg, src, spot, off)
		case spot.kind == "attr" && pg.componentNamed(spot.tag.name) != nil:
			return pg.propItems(src, spot, off)
		case isComponentTag(spot.tag.name) && (spot.kind == "attr" || spot.kind == "value"):
			return empty
		}
		return p.completeJSX(vf, "", spot, off)
	}
	if !inCode(src, off) {
		return empty
	}
	parts, start, _ := embedPath(src, off)
	parts[len(parts)-1] = string(src[start:off])
	typed := lspRange{positionOf(src, start), positionOf(src, off)}
	var items []any
	item := func(label string, kind int, detail, doc, text string, snippet bool) {
		it := map[string]any{"label": label, "kind": kind, "detail": detail, "filterText": label,
			"textEdit": map[string]any{"range": typed, "newText": text}}
		if snippet {
			it["insertTextFormat"] = 2
		}
		if doc != "" {
			it["documentation"] = map[string]any{"kind": "markdown", "value": doc}
		}
		items = append(items, it)
	}
	switch {
	case len(parts) == 2 && parts[0] == "ctx":
		item("user", 5, "the signed-in visitor, null when anonymous", embedCtxUserDoc, "user", false)
		item("shared", 5, "the app's shared page data", embedCtxSharedDoc, "shared", false)
		item("can", 2, "ctx.can(perm) bool", "Whether the signed-in visitor has the perm; ctx.can(ability, record) asks the app's policy for the record.", `can("${1:perm}")`, true)
	case len(parts) == 3 && parts[0] == "ctx" && parts[1] == "user":
		item("id", 5, "the user's id", "", "id", false)
		item("name", 5, "the user's name", "", "name", false)
	case len(parts) == 1:
		if pg.typ != nil {
			event := false
			if t, ok := tagAround(src, off); ok {
				for _, a := range t.attrs {
					if a.expr && off > a.valStart && off < a.valEnd && isEventAttr(a.name) {
						event = true
					}
				}
			}
			for _, f := range pg.typ.fields {
				if (f.state || f.signal) && !event && (!f.private || f.signal || pg.role == transpile.HostTreeComponent) {
					item(f.name, 5, f.typ, f.doc, f.name, false)
				}
			}
			for _, mt := range pg.typ.methods {
				switch {
				case embedLifecycle[mt.name]:
				default:
					item(mt.name, 2, mt.sig, mt.doc, mt.name, false)
				}
			}
		}
		item("ctx", 6, "the signed-in visitor: ctx.user, ctx.can(perm), ctx.shared", embedCtxDoc, "ctx", false)
	default:
		return empty
	}
	return map[string]any{"isIncomplete": false, "items": items}
}

const (
	embedCtxDoc       = "The engine's template built-in: the signed-in visitor. `ctx.user` is the user (null when no one is signed in), `ctx.can(\"perm\")` tests a perm, and `ctx.shared.name` reads the app's shared data."
	embedCtxSharedDoc = "The app's shared page data (vuka.Shared): `ctx.shared.appName`; every page reads it, and it is read only as `ctx.shared`."
	embedCtxUserDoc   = "The signed-in user, as the host app's identity gives it: `ctx.user.name`, `ctx.user.id`; null when no one is signed in."
)

// embedTagItems are the elements a tag may name, and the pages tree's
// components.
func embedTagItems(pg *embedPage, src []byte, spot jsxSpot, off int) any {
	typed := lspRange{positionOf(src, spot.from), positionOf(src, off)}
	var items []any
	if spot.qual == "" {
		for i, t := range htmlElemNames {
			items = append(items, map[string]any{"label": t, "kind": 14, "detail": "HTML element", "sortText": "1" + strconv.Itoa(1000+i),
				"textEdit": map[string]any{"range": typed, "newText": t}})
		}
	}
	comps := pg.components()
	for _, c := range comps {
		name := transpile.HostComponentName(c.Name)
		if spot.qual != "" && !strings.HasPrefix(name, spot.qual) {
			continue
		}
		label := strings.TrimPrefix(name, spot.qual)
		items = append(items, map[string]any{"label": label, "kind": 7, "detail": "component", "sortText": "0" + label,
			"textEdit": map[string]any{"range": typed, "newText": label}})
	}
	return map[string]any{"isIncomplete": false, "items": items}
}

// componentNamed is the component a tag names, as the engine resolves it:
// package-qualified, or by its name alone in a layout or a component,
// whose package is components.
func (pg *embedPage) componentNamed(tag string) *transpile.HostComponentInfo {
	if !strings.Contains(tag, ".") {
		if pg.role == transpile.HostTreePage {
			return nil
		}
		tag = "components." + tag
	}
	for _, c := range transpile.HostComponents(pg.components()) {
		if c.Name == tag {
			return &c
		}
	}
	return nil
}

// embedComponentUse is a component tag's name, or one of its props, at
// the cursor.
type embedComponentUse struct {
	comp       *transpile.HostComponentInfo
	typ        *embedType // the struct paired with the component; nil when none
	prop       string     // the prop's name; "" for the tag's name
	start, end int
}

// componentUse is the component tag, or the prop of one, whose name
// holds off.
func (pg *embedPage) componentUse(src []byte, off int) (embedComponentUse, bool) {
	if t, ok := componentTagAt(src, off); ok {
		if c := pg.componentNamed(t.name); c != nil {
			return embedComponentUse{comp: c, typ: pg.mod.componentType(c.File), start: t.nameStart, end: t.nameEnd}, true
		}
		return embedComponentUse{}, false
	}
	t, ok := tagAround(src, off)
	if !ok || t.close || !isComponentTag(t.name) {
		return embedComponentUse{}, false
	}
	c := pg.componentNamed(t.name)
	if c == nil {
		return embedComponentUse{}, false
	}
	for _, a := range t.attrs {
		if off >= a.start && off <= a.end {
			return embedComponentUse{comp: c, typ: pg.mod.componentType(c.File), prop: a.name, start: a.start, end: a.end}, true
		}
	}
	return embedComponentUse{}, false
}

// componentTagAt is the tag, opening or closing, whose name holds off
// when it names a component.
func componentTagAt(src []byte, off int) (jsxTag, bool) {
	s := min(off, len(src))
	for s > 0 && isNameByte(src[s-1]) {
		s--
	}
	lt := s - 1
	if lt > 0 && src[lt] == '/' {
		lt--
	}
	if lt < 0 || src[lt] != '<' {
		return jsxTag{}, false
	}
	t, ok := readTag(src, lt)
	return t, ok && t.name != "" && isComponentTag(t.name) && off <= t.nameEnd
}

var embedKindText = map[string]string{"any": "a value", "object": "an object (its members are read)", "list": "a list (ranged over)"}

// prop is the struct's prop named like name in any case, as a tag names one.
func (t *embedType) prop(name string) *embedField {
	for i := range t.fields {
		if f := &t.fields[i]; f.isProp() && strings.EqualFold(f.name, name) {
			return f
		}
	}
	return nil
}

// typedHover is the hover of a component paired with a Go struct: its props
// by their Go types.
func (r embedComponentUse) typedHover() string {
	c, t := r.comp, r.typ
	live, why := t.live()
	kind := "A component"
	if live {
		kind = "A live component (" + why + ")"
	}
	where := "`" + t.name + "` (" + filepath.Base(t.file) + ")"
	if r.prop != "" {
		if f := t.prop(r.prop); f != nil {
			doc := "```go\n" + f.name + " " + f.typ + "\n```\n\nA prop of `" + c.Name + "`, set by the tag: " + where + "."
			if f.doc != "" {
				doc += "\n\n" + strings.TrimSpace(f.doc)
			}
			return doc
		}
		if r.prop == "key" && live {
			return "```go\nkey string | int\n```\n\nTells the instances of `" + c.Name + "` apart: a literal or a state path; without it an instance is identified by its place."
		}
		return "```go\n" + r.prop + "\n```\n\n`" + c.Name + "` has no prop " + r.prop + "."
	}
	var b strings.Builder
	b.WriteString("```html\n<" + c.Name)
	for _, f := range t.fields {
		if f.isProp() {
			b.WriteString(" " + f.name + "={…}")
		}
	}
	b.WriteString(" />\n```\n\n" + kind + ": " + where + ".")
	var props []string
	for _, f := range t.fields {
		if f.isProp() {
			props = append(props, "\n- `"+f.name+" "+f.typ+"`")
		}
	}
	if len(props) > 0 {
		b.WriteString("\n\nProps:\n" + strings.Join(props, ""))
	}
	if live {
		b.WriteString("\n\nEach tag is an instance with its own state: give it a `key` to tell instances apart.")
	}
	return b.String()
}

func (r embedComponentUse) hover() string {
	if r.typ != nil {
		return r.typedHover()
	}
	c := r.comp
	file := filepath.ToSlash(c.File)
	if i := strings.LastIndex(file, "/components/"); i >= 0 {
		file = file[i+1:]
	}
	if r.prop != "" {
		for _, p := range c.Params {
			if p.Name == r.prop {
				return "```go\n" + r.prop + " " + p.Kind + "\n```\n\nA prop of `" + c.Name + "`: " + embedKindText[p.Kind] + ", read in its markup (" + file + ")."
			}
		}
		return "```go\n" + r.prop + "\n```\n\n`" + c.Name + "` has no prop " + r.prop + "."
	}
	var b strings.Builder
	b.WriteString("```html\n<" + c.Name)
	for _, p := range c.Params {
		b.WriteString(" " + p.Name + "={…}")
	}
	b.WriteString(" />\n```\n\nA component (" + file + ").")
	if len(c.Params) > 0 {
		b.WriteString("\n\nProps:\n")
		for _, p := range c.Params {
			b.WriteString("\n- `" + p.Name + "` — " + embedKindText[p.Kind])
		}
	}
	if c.Children {
		b.WriteString("\n\nRenders the content between its tags.")
	}
	return b.String()
}

// propItems are the props of the component a tag names that the tag
// doesn't give yet.
func (pg *embedPage) propItems(src []byte, spot jsxSpot, off int) any {
	c := pg.componentNamed(spot.tag.name)
	typed := lspRange{positionOf(src, spot.from), positionOf(src, off)}
	given := map[string]bool{}
	for _, a := range spot.tag.attrs {
		if off < a.start || off > a.end {
			given[a.name] = true
			given[strings.ToLower(a.name)] = true
		}
	}
	var items []any
	if t := pg.mod.componentType(c.File); t != nil {
		i := 0
		for _, f := range t.fields {
			if !f.isProp() || given[strings.ToLower(f.name)] {
				continue
			}
			doc := ""
			if f.doc != "" {
				doc = strings.TrimSpace(f.doc)
			}
			it := map[string]any{"label": f.name, "kind": 5, "detail": f.typ + " prop of " + c.Name, "sortText": "0" + strconv.Itoa(1000+i),
				"filterText": f.name, "insertTextFormat": 2,
				"textEdit": map[string]any{"range": typed, "newText": f.name + "={$1}"}}
			if doc != "" {
				it["documentation"] = map[string]any{"kind": "markdown", "value": doc}
			}
			items = append(items, it)
			i++
		}
		if live, _ := t.live(); live && !given["key"] {
			items = append(items, map[string]any{"label": "key", "kind": 5, "detail": "string | int, tells this component's instances apart", "sortText": "1000",
				"filterText": "key", "insertTextFormat": 2, "textEdit": map[string]any{"range": typed, "newText": "key=\"$1\""}})
		}
		return map[string]any{"isIncomplete": false, "items": items}
	}
	for i, p := range c.Params {
		if given[p.Name] {
			continue
		}
		items = append(items, map[string]any{"label": p.Name, "kind": 5, "detail": p.Kind + " prop of " + c.Name, "sortText": "0" + strconv.Itoa(1000+i),
			"filterText": p.Name, "insertTextFormat": 2,
			"textEdit": map[string]any{"range": typed, "newText": p.Name + "={$1}"}})
	}
	return map[string]any{"isIncomplete": false, "items": items}
}

// member is the page struct's field or method name.
func (t *embedType) member(name string) (*embedField, *embedMethod) {
	for i := range t.fields {
		if t.fields[i].name == name {
			return &t.fields[i], nil
		}
	}
	for i := range t.methods {
		if t.methods[i].name == name {
			return nil, &t.methods[i]
		}
	}
	return nil, nil
}

func (pg *embedPage) hover(path string, src []byte, off int) any {
	if r, ok := pg.componentUse(src, off); ok {
		return markdownHover(r.hover(), src, r.start, r.end)
	}
	if h := markupRequest("textDocument/hover", &vfile{source: path, from: src}, off); h != nil {
		return h()
	}
	if !inCode(src, off) {
		return nil
	}
	parts, start, end := embedPath(src, off)
	if parts[len(parts)-1] == "" {
		return nil
	}
	switch {
	case parts[0] == "ctx" && len(parts) == 1:
		return markdownHover(embedCtxDoc, src, start, end)
	case parts[0] == "ctx" && len(parts) == 2 && parts[1] == "user":
		doc := "```go\nctx.user *vuka.User\n```\n\n" + embedCtxUserDoc
		if d := pg.mod.embedDecl("Page.User"); d != nil && d.doc != "" {
			doc += "\n\n" + strings.TrimSpace(d.doc)
		}
		return markdownHover(doc, src, start, end)
	case parts[0] == "ctx" && len(parts) >= 2 && parts[1] == "shared":
		return markdownHover("```go\nctx.shared\n```\n\n"+embedCtxSharedDoc, src, start, end)
	case parts[0] == "ctx" && len(parts) == 2 && parts[1] == "can":
		return markdownHover("```go\nctx.can(perm string) bool\nctx.can(ability string, record any) bool\n```\n\nWhether the signed-in visitor has the perm (vuka.User.Perms; wildcards as the engine matches them), or may do the ability to the record (vuka.Can).", src, start, end)
	case parts[0] == "ctx" && len(parts) == 3 && parts[1] == "user":
		return markdownHover(pg.mod.userMemberDoc(parts[2]), src, start, end)
	case len(parts) == 1 && pg.typ != nil:
		f, mt := pg.typ.member(parts[0])
		where := "`" + pg.typ.name + "` (" + filepath.Base(pg.typ.file) + ")"
		switch {
		case f != nil:
			doc := "```go\n" + f.name + " " + f.typ + "\n```\n\n" + pg.fieldRole(f) + " " + where
			if f.doc != "" {
				doc += "\n\n" + strings.TrimSpace(f.doc)
			}
			return markdownHover(doc, src, start, end)
		case mt != nil:
			doc := "```go\n" + mt.sig + "\n```\n\n" + pg.methodRole(mt) + " " + where
			if mt.doc != "" {
				doc += "\n\n" + strings.TrimSpace(mt.doc)
			}
			return markdownHover(doc, src, start, end)
		}
	}
	return nil
}

// thing is what the struct paired with the file is: the page, the
// component, the live component.
func (pg *embedPage) thing() string {
	if pg.role != transpile.HostTreeComponent {
		return "page"
	}
	if live, _ := pg.typ.live(); live {
		return "live component"
	}
	return "component"
}

// fieldRole says what a field of the paired struct is to the markup.
func (pg *embedPage) fieldRole(f *embedField) string {
	thing := pg.thing()
	switch {
	case f.dep && f.private && pg.role != transpile.HostTreeComponent:
		return "an unexported field: a page's own Go, never injected"
	case f.dep:
		return "a dependency of the " + thing + ", injected, never state"
	case f.marker == "URL":
		return "bound from the URL, the path parameter of its name else the query's, for the " + thing
	case f.marker == "State" && f.private || f.marker == "State" && pg.role != transpile.HostTreeComponent:
		return "browser state of the " + thing + ": written in the browser with no round trip, read by its methods with Get"
	case f.marker == "State":
		return "browser state the parent passes: the component's field is the parent's state, not a copy"
	case f.marker == "Derived":
		return "a value the browser computes from the " + thing + "'s states (its from tag), never written"
	case f.private && f.state && pg.role == transpile.HostTreeComponent:
		return "the instance's own state, kept on the server per placement of the " + thing
	case f.private:
		return "an unexported field: a page's own Go, never state"
	case f.marker == "Bind":
		return "written by the bind:value inputs of the " + thing
	case f.marker == "Stream":
		return "an append-only stream of rows of the " + thing
	case pg.role == transpile.HostTreeComponent:
		return "a prop, set by the tag that places the " + thing
	}
	return "state of the " + thing
}

// methodRole says what a method of the paired struct is to the markup.
func (pg *embedPage) methodRole(m *embedMethod) string {
	thing := pg.thing()
	switch {
	case embedLifecycle[m.name]:
		return "of the " + thing
	}
	return "an event of the " + thing
}

func (pg *embedPage) definition(src []byte, off int) any {
	if r, ok := pg.componentUse(src, off); ok {
		if r.typ != nil && r.prop != "" {
			if f := r.typ.prop(r.prop); f != nil {
				return []any{embedLocation(f.pos, len(f.name))}
			}
		}
		return []any{map[string]any{"uri": pathToURI(r.comp.File), "range": lspRange{}}}
	}
	if !inCode(src, off) {
		return nil
	}
	parts, _, _ := embedPath(src, off)
	if parts[0] == "ctx" && len(parts) >= 2 && parts[1] == "user" {
		// ctx.user is the embedded Page's User; its members vuka.User's
		key := "Page.User"
		if len(parts) == 3 {
			key = "User." + embedUserFields[parts[2]]
		}
		if d := pg.mod.embedDecl(key); d != nil && len(parts) <= 3 {
			return []any{embedLocation(d.pos, len(d.name))}
		}
		return nil
	}
	if pg.typ == nil || len(parts) != 1 || parts[0] == "" {
		return nil
	}
	var pos token.Position
	switch f, mt := pg.typ.member(parts[0]); {
	case f != nil:
		pos = f.pos
	case mt != nil:
		pos = mt.pos
	default:
		return nil
	}
	return []any{embedLocation(pos, len(parts[0]))}
}

// embedLocation is the location of a name n bytes long at pos, in its Go
// file as on disk.
func embedLocation(pos token.Position, n int) map[string]any {
	text, _ := os.ReadFile(pos.Filename)
	off := offsetAt(text, pos.Line, pos.Column)
	return map[string]any{"uri": pathToURI(pos.Filename), "range": lspRange{positionOf(text, off), positionOf(text, off+n)}}
}

// republishEmbed publishes the open embed pages again: a saved Go file
// may have changed the structs they read.
func (p *proxy) republishEmbed() {
	forgetEmbedScans()
	p.mu.Lock()
	var open []string
	for path, buf := range p.bufs {
		if strings.HasSuffix(path, ".vuka.html") && markupOrImports(path, buf) {
			open = append(open, path)
		}
	}
	p.mu.Unlock()
	for _, path := range open {
		if embedPageOf(path, p.sourceText(path)) != nil {
			p.publish(path)
		}
	}
}

// embedUserFields are ctx.user's members vuka.User gives by name (the
// record's others come from its Data, the host app's).
var embedUserFields = map[string]string{"id": "ID", "name": "Name"}

// userMemberDoc is the hover of ctx.user's member name.
func (m *embedModule) userMemberDoc(name string) string {
	f, ok := embedUserFields[name]
	if !ok {
		return "```go\nctx.user." + name + "\n```\n\nA member of the signed-in user's record: vuka.User's Data, as the host app's identity fills it (its JSON keys)."
	}
	doc := "```go\nctx.user." + name + " string\n```\n\nThe signed-in user's " + strings.ToLower(f) + ": vuka.User." + f + ", unless the user's Data has its own `" + name + "`."
	if d := m.embedDecl("User." + f); d != nil && d.doc != "" {
		doc += "\n\n" + strings.TrimSpace(d.doc)
	}
	return doc
}

// embedDeclInfo is a declaration of the embed package's source.
type embedDeclInfo struct {
	name, doc string
	pos       token.Position
}

// embedDecl is the embed package's declaration key ("Page.User": a method,
// "User.Name": a field) in the source the module builds with, found by
// go list; nil when it isn't on disk.
func (m *embedModule) embedDecl(key string) *embedDeclInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.embedDecls == nil {
		m.embedDecls = map[string]*embedDeclInfo{}
		// the module's own view first; a workspace not holding it, off
		for _, env := range [][]string{nil, {"GOWORK=off"}} {
			cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", embedImport)
			cmd.Dir = m.root
			if env != nil {
				cmd.Env = append(os.Environ(), env...)
			}
			if out, err := cmd.Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
				readEmbedDecls(strings.TrimSpace(string(out)), m.embedDecls)
				break
			}
		}
	}
	return m.embedDecls[key]
}

// readEmbedDecls reads the methods of Page and the fields of User from
// the embed package's source in dir.
func readEmbedDecls(dir string, into map[string]*embedDeclInfo) {
	if dir == "" {
		return
	}
	fset := token.NewFileSet()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil && len(d.Recv.List) == 1 && (typeNameOf(d.Recv.List[0].Type) == "Page" || typeNameOf(d.Recv.List[0].Type) == "Component") {
					into["Page."+d.Name.Name] = &embedDeclInfo{d.Name.Name, d.Doc.Text(), fset.Position(d.Name.Pos())}
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					ts, ok := sp.(*ast.TypeSpec)
					if !ok || ts.Name.Name != "User" {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					for _, fl := range st.Fields.List {
						for _, fn := range fl.Names {
							into["User."+fn.Name] = &embedDeclInfo{fn.Name, or(fl.Doc.Text(), fl.Comment.Text()), fset.Position(fn.Pos())}
						}
					}
				}
			}
		}
	}
}

// embedAnswer is the answer to a request at off on the embed page pg: what
// an imported package's names are first (imports.go), then the page's own.
func (p *proxy) embedAnswer(pg *embedPage, method, path string, src []byte, off int) any {
	ic := pg.importsOf(path, src)
	if ic == nil && pg.typ != nil {
		ic = pg.noScript(path, src) // the struct types the markup's paths
	}
	if ic != nil && ic.inScript(off) {
		if method == "textDocument/completion" {
			if items, ok := ic.importPathItems(off); ok {
				return items
			}
		}
		return nil // the script's Go is imports: no page member there
	}
	switch method {
	case "textDocument/completion":
		if ic != nil {
			if items, ok := ic.memberItems(src, off); ok {
				return items
			}
		}
		return p.embedComplete(pg, path, src, off)
	case "textDocument/signatureHelp":
		if ic != nil {
			return ic.signatureHelp(off)
		}
		return nil
	case "textDocument/hover":
		if ic != nil {
			if h := ic.hover(off); h != nil {
				return h
			}
		}
		return pg.hover(path, src, off)
	}
	if ic != nil {
		if d := ic.definition(off); d != nil {
			return d
		}
	}
	return pg.definition(src, off)
}
