package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// What an embed app's Go says beside its markup, found by the same
// generator that writes the imports registry (vuka generate imports):
//
//   - a struct embedding vuka.Component in the directory of the markup it
//     is named for is that markup's struct: components/page-header.go's
//     PageHeader for components/page-header.vuka.html, edit.go's Edit (or
//     IDEdit) for [id]/edit.vuka.html. A bracket folder's Go is built where
//     the go command sees it, param_id, as full vuka's route folders'.
//   - //vuka:layout app admin above a page struct is the layouts of its
//     page.
//   - the keys of the app's share function (inertia.Middleware's Share, or
//     Config.Shared) type ctx.shared.
//
// Each found package gets vuka_pages_gen.go registering what was found
// there, init-time, with the embed package; the package that declares the
// app links the others with blank imports and carries the shared keys.

// pagesGenName is the generated file of a package holding found structs.
const pagesGenName = "vuka_pages_gen.go"

// foundReg is one registration: a struct paired with markup, or a struct's
// layouts.
type foundReg struct {
	kind  string // "page", "component" or "layouts"
	root  string // the markup tree, slash-separated from the module root
	file  string // the markup in the tree, without .vuka.html
	typ   string
	at    string // file:line of a layouts directive
	names []string
}

// foundPkg is the registrations of one Go package.
type foundPkg struct {
	dir, name string
	regs      []foundReg
}

// foundPlan is what the module's Go and markup say.
type foundPlan struct {
	root, modPath string
	pkgs          []*foundPkg
	appDir        string
	appPkg        string
	pages         []markupFile // the page files of the trees (vuka generate routes)
	types         []*embedType // the module's page structs
	shared        *embedimports.Shape
	hasShared     bool
	errs          []string
}

func (p *foundPlan) empty() bool { return len(p.pkgs) == 0 && !p.hasShared }

// planFound reads the embed app at root; nil when it isn't one.
func planFound(root string) (*foundPlan, error) {
	if !load.UsesEmbed(root) {
		return nil, nil
	}
	_, modPath, err := load.ModuleRoot(root)
	if err != nil {
		return nil, err
	}
	plan := &foundPlan{root: root, modPath: modPath}
	m := embedModuleOf(root)
	m.mu.Lock()
	types := append([]*embedType(nil), m.types...)
	var roots []string
	for _, d := range m.named {
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, filepath.FromSlash(d))
		}
		roots = append(roots, filepath.Clean(d))
	}
	for _, t := range m.trees {
		roots = append(roots, filepath.Clean(t.dir))
	}
	var files []string
	pkgOf := map[string]string{}
	for p, f := range m.files {
		files = append(files, p)
		pkgOf[f.dir] = f.pkg
	}
	m.mu.Unlock()
	sort.Strings(files)
	byDir := map[string]*foundPkg{}
	reg := func(dir string, r foundReg) {
		pk := byDir[dir]
		if pk == nil {
			pk = &foundPkg{dir: dir, name: pkgOf[dir]}
			byDir[dir] = pk
			plan.pkgs = append(plan.pkgs, pk)
		}
		pk.regs = append(pk.regs, r)
	}
	plan.types = types
	plan.pairMarkup(types, roots, reg)
	plan.directives(types, files, reg)
	sort.Slice(plan.pkgs, func(i, j int) bool { return plan.pkgs[i].dir < plan.pkgs[j].dir })
	for _, pk := range plan.pkgs {
		sort.SliceStable(pk.regs, func(i, j int) bool {
			a, b := pk.regs[i], pk.regs[j]
			if a.kind != b.kind {
				return a.kind < b.kind
			}
			return a.root+a.file+a.typ < b.root+b.file+b.typ
		})
	}
	if dir, pkg, err := findEmbedApp(root); err == nil {
		plan.appDir, plan.appPkg = dir, pkg
		plan.shared, plan.hasShared = shareShape(root, modPath, files)
	}
	return plan, nil
}

func (p *foundPlan) errorf(pos token.Position, format string, args ...any) {
	where := relSlash(p.root, pos.Filename)
	if pos.Line > 0 {
		where += ":" + strconv.Itoa(pos.Line)
	}
	p.errs = append(p.errs, where+": "+fmt.Sprintf(format, args...))
}

// markupFile is a template of a pages tree.
type markupFile struct {
	root, rel string // the tree's directory; the path in it without .vuka.html
	path      string
	comp      bool
	layout    bool
}

func (p *foundPlan) pairMarkup(types []*embedType, roots []string, reg func(dir string, r foundReg)) {
	sort.Slice(roots, func(i, j int) bool {
		if len(roots[i]) != len(roots[j]) {
			return len(roots[i]) > len(roots[j])
		}
		return roots[i] < roots[j]
	})
	var files []markupFile
	seen := map[string]bool{}
	for _, r := range roots {
		if seen[r] || !dirExists(r) {
			continue
		}
		seen[r] = true
		_ = filepath.WalkDir(r, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if path != r && (strings.HasPrefix(name, ".") || name == "node_modules" || seen[path]) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".vuka.html") {
				return nil
			}
			rel, _ := filepath.Rel(r, path)
			rel = strings.TrimSuffix(filepath.ToSlash(rel), ".vuka.html")
			switch transpile.HostTreeRoleOf(rel + ".vuka.html") {
			case transpile.HostTreeComponent:
				files = append(files, markupFile{root: r, rel: rel, path: path, comp: true})
			case transpile.HostTreeLayout:
				files = append(files, markupFile{root: r, rel: rel, path: path, layout: true})
			case transpile.HostTreePage:
				files = append(files, markupFile{root: r, rel: rel, path: path})
				p.pages = append(p.pages, markupFile{root: r, rel: rel, path: path})
			}
			return nil
		})
	}
	typesIn := map[string][]*embedType{}
	for _, t := range types {
		typesIn[filepath.Clean(t.dir)] = append(typesIn[filepath.Clean(t.dir)], t)
	}
	besideDirs := map[string]bool{}
	paired := map[*embedType]bool{}
	for _, f := range files {
		dir := filepath.Dir(f.path)
		besideDirs[dir] = true
		keys := map[string]bool{transpile.HostPageKey(filepath.Base(f.rel)): true}
		if f.layout {
			// layouts/shell: Shell; a folder's _layout: Layout, or the folder's
			// words and Layout (AdminLayout for (admin)/_layout)
			delete(keys, transpile.HostPageKey("_layout"))
			if transpile.IsFolderLayout(f.rel + ".vuka.html") {
				words := strings.NewReplacer("(", "", ")", "", "[", "", "]", "").Replace(strings.TrimSuffix(strings.TrimSuffix(f.rel, "_layout"), "/"))
				keys[transpile.HostPageKey("layout")] = true
				keys[transpile.HostPageKey(words+"layout")] = true
			}
		} else if !f.comp {
			own, _ := filepath.Rel(dir, strings.TrimSuffix(f.path, ".vuka.html"))
			for _, rel := range []string{f.rel, filepath.ToSlash(own)} {
				keys[transpile.HostPageKey(rel)] = true
				if s := transpile.HostPageShortKey(rel); s != "" {
					keys[s] = true
				}
			}
		}
		var hit []*embedType
		for _, t := range typesIn[dir] {
			if keys[transpile.HostPageKey(t.name)] {
				hit = append(hit, t)
			}
		}
		switch len(hit) {
		case 0:
			p.notStruct(dir, f, keys)
		case 1:
			t := hit[0]
			paired[t] = true
			kind, file := "page", f.rel
			switch {
			case f.comp:
				kind = "component"
			case f.layout:
				kind = "layout"
			}
			reg(dir, foundReg{kind: kind, root: relSlash(p.root, f.root), file: file, typ: t.name})
		default:
			var names []string
			for _, t := range hit {
				names = append(names, t.name+" ("+relSlash(p.root, t.file)+":"+strconv.Itoa(t.pos.Line)+")")
			}
			p.errorf(token.Position{Filename: f.path, Line: 1}, "two structs pair with %s: %s; rename one", filepath.Base(f.path), strings.Join(names, " and "))
		}
	}
	var dirs []string
	for d := range besideDirs {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		for _, t := range typesIn[d] {
			if paired[t] || t.pin != "" {
				continue
			}
			p.errorf(t.pos, "%s embeds vuka.Component beside markup, and its name pairs with none of the markup files its folder (or the one below it) holds: rename it for its file, or move it", t.name)
		}
	}
}

// notStruct reports, for markup no Component struct pairs with, a struct
// of its name beside it that doesn't embed vuka.Component.
func (p *foundPlan) notStruct(dir string, f markupFile, keys map[string]bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || strings.HasSuffix(n, "_gen.go") {
			continue
		}
		fset := token.NewFileSet()
		file, _ := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.SkipObjectResolution)
		if file == nil {
			continue
		}
		for _, d := range file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, s := range gd.Specs {
				ts := s.(*ast.TypeSpec)
				if _, ok := ts.Type.(*ast.StructType); ok && keys[transpile.HostPageKey(ts.Name.Name)] {
					p.errorf(fset.Position(ts.Name.Pos()), "%s is beside %s and named for it, but doesn't embed vuka.Component: embed it to make it the %s's struct", ts.Name.Name, filepath.Base(f.path), map[bool]string{true: "component", false: "page"}[f.comp])
				}
			}
		}
	}
}

// directives reads //vuka: lines above struct types.
func (p *foundPlan) directives(types []*embedType, files []string, reg func(dir string, r foundReg)) {
	isPage := map[string]bool{}
	for _, t := range types {
		isPage[filepath.Clean(t.file)+"\x00"+t.name] = true
	}
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(src, []byte("//vuka:")) {
			continue
		}
		fset := token.NewFileSet()
		file, _ := parser.ParseFile(fset, path, src, parser.ParseComments|parser.SkipObjectResolution)
		if file == nil {
			continue
		}
		for _, d := range file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, s := range gd.Specs {
				ts := s.(*ast.TypeSpec)
				doc := ts.Doc
				if doc == nil && len(gd.Specs) == 1 {
					doc = gd.Doc
				}
				if doc == nil {
					continue
				}
				var layouts []string
				var at token.Position
				for _, c := range doc.List {
					rest, ok := strings.CutPrefix(c.Text, "//vuka:")
					if !ok {
						continue
					}
					pos := fset.Position(c.Pos())
					verb, args, _ := strings.Cut(rest, " ")
					switch verb {
					case "layout":
						names := strings.Fields(args)
						if len(names) == 0 {
							p.errorf(pos, "//vuka:layout names no layout: //vuka:layout admin")
							continue
						}
						if at.Line == 0 {
							at = pos
						}
						layouts = append(layouts, names...)
					default:
						e := fmt.Sprintf("//vuka:%s isn't a directive (the directives: layout)", verb)
						if near := nearestName(verb, []string{"layout"}); near != "" {
							e = fmt.Sprintf("//vuka:%s isn't a directive: did you mean //vuka:%s?", verb, near)
						}
						p.errorf(pos, "%s", e)
					}
				}
				if len(layouts) == 0 {
					continue
				}
				if !isPage[filepath.Clean(path)+"\x00"+ts.Name.Name] {
					p.errorf(at, "//vuka:layout is above %s, which doesn't embed vuka.Component: a layout names a page's struct", ts.Name.Name)
					continue
				}
				reg(filepath.Dir(path), foundReg{kind: "layouts", typ: ts.Name.Name, at: relSlash(p.root, path) + ":" + strconv.Itoa(at.Line), names: layouts})
			}
		}
	}
}

func nearestName(got string, names []string) string {
	best, score := "", 3
	for _, n := range names {
		if d := editDist(strings.ToLower(got), n); d < score {
			best, score = n, d
		}
	}
	return best
}

func editDist(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			c := 1
			if a[i-1] == b[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	return prev[len(b)]
}

// importPathOf is the import path of the package in dir.
func (p *foundPlan) importPathOf(dir string) string {
	rel, err := filepath.Rel(p.root, dir)
	if err != nil || rel == "." {
		return p.modPath
	}
	return p.modPath + "/" + load.GoRel(filepath.ToSlash(rel))
}

// files are the generated files: one per package with registrations, the
// app's also carrying the shared keys and the others' blank imports.
func (p *foundPlan) files() (map[string][]byte, error) {
	if len(p.errs) > 0 {
		return nil, errors.New(strings.Join(p.errs, "\n"))
	}
	out := map[string][]byte{}
	if p.empty() {
		return out, nil
	}
	if p.appDir == "" {
		return nil, errors.New("structs were found beside markup, but no Go package of the module calls New of the embed package or embed/laravel: the registrations link from the package that declares the app")
	}
	var imports []string
	byDir := map[string]*foundPkg{}
	for _, pk := range p.pkgs {
		byDir[pk.dir] = pk
		if filepath.Clean(pk.dir) == filepath.Clean(p.appDir) {
			continue
		}
		if pk.name == "main" {
			return nil, fmt.Errorf("%s: structs found in package main, which the app can't import", relSlash(p.root, pk.dir))
		}
		imports = append(imports, p.importPathOf(pk.dir))
	}
	sort.Strings(imports)
	if byDir[p.appDir] == nil {
		byDir[p.appDir] = &foundPkg{dir: p.appDir, name: p.appPkg}
	}
	for dir, pk := range byDir {
		isApp := filepath.Clean(dir) == filepath.Clean(p.appDir)
		src, err := pk.source(p, isApp, imports)
		if err != nil {
			return nil, err
		}
		if src != nil {
			out[filepath.Join(load.GoDir(p.root, dir), pagesGenName)] = src
		}
	}
	return out, nil
}

func (pk *foundPkg) source(p *foundPlan, isApp bool, imports []string) ([]byte, error) {
	var body bytes.Buffer
	for _, r := range pk.regs {
		switch r.kind {
		case "page":
			fmt.Fprintf(&body, "\tvukaembed.RegisterPage(%q, %q, &%s{})\n", r.root, r.file, r.typ)
		case "component":
			fmt.Fprintf(&body, "\tvukaembed.RegisterComponent(%q, %q, &%s{})\n", r.root, r.file, r.typ)
		case "layout":
			fmt.Fprintf(&body, "\tvukaembed.RegisterLayoutStruct(%q, %q, &%s{})\n", r.root, r.file, r.typ)
		case "layouts":
			names := make([]string, len(r.names))
			for i, n := range r.names {
				names[i] = strconv.Quote(n)
			}
			fmt.Fprintf(&body, "\tvukaembed.RegisterLayouts(&%s{}, %q, %s)\n", r.typ, r.at, strings.Join(names, ", "))
		}
	}
	var blank bytes.Buffer
	if isApp {
		for _, im := range imports {
			fmt.Fprintf(&blank, "\t_ %q\n", im)
		}
		if p.hasShared {
			body.WriteString(p.sharedSource())
		}
	}
	if body.Len() == 0 && blank.Len() == 0 {
		return nil, nil
	}
	var out bytes.Buffer
	out.WriteString("// Code generated by vuka generate imports. DO NOT EDIT.\n\npackage " + pk.name + "\n\n")
	out.WriteString("import (\n\tvukaembed \"" + embedimports.EmbedImport + "\"\n" + blank.String() + ")\n\n")
	out.WriteString("func init() {\n" + body.String() + "}\n")
	src, err := format.Source(out.Bytes())
	if err != nil {
		return nil, fmt.Errorf("the registrations don't format: %v\n%s", err, out.String())
	}
	return src, nil
}

func (p *foundPlan) sharedSource() string {
	var b strings.Builder
	if p.shared.Members != nil {
		b.WriteString("\tvukaembed.RegisterShared(map[string][]string{\n")
		keys := make([]string, 0, len(p.shared.Members))
		for k := range p.shared.Members {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			names := make([]string, len(p.shared.Members[k]))
			for i, n := range p.shared.Members[k] {
				names[i] = strconv.Quote(n)
			}
			fmt.Fprintf(&b, "\t\t%q: {%s},\n", k, strings.Join(names, ", "))
		}
		b.WriteString("\t})\n")
	} else {
		fmt.Fprintf(&b, "\tvukaembed.RegisterSharedNote(%q)\n", p.shared.Why)
	}
	return b.String()
}

// foundOverlay adds the found registrations to the build's overlay, and
// an empty file over a stale one on disk.
func foundOverlay(root, tmp, overlay string, gens []load.Generated) (string, []load.Generated, error) {
	plan, err := planFound(root)
	if err != nil || plan == nil {
		return overlay, gens, nil
	}
	files, err := plan.files()
	if err != nil {
		return overlay, gens, err
	}
	var add []load.Generated
	for target, src := range files {
		add = append(add, load.Generated{Target: target, Src: src})
	}
	for _, target := range stalePagesGen(root, files) {
		add = append(add, load.Generated{Target: target, Src: staleStub(target)})
	}
	if len(add) == 0 {
		return overlay, gens, nil
	}
	sort.Slice(add, func(i, j int) bool { return add[i].Target < add[j].Target })
	if overlay, err = addToOverlay(overlay, tmp, add); err != nil {
		return overlay, gens, err
	}
	return overlay, append(gens, add...), nil
}

// staleStub is a generated file with nothing to register: its package
// clause alone.
func staleStub(target string) []byte {
	name := "main"
	if f, _ := parser.ParseFile(token.NewFileSet(), target, nil, parser.PackageClauseOnly); f != nil {
		name = f.Name.Name
	}
	return []byte("// Code generated by vuka generate imports. DO NOT EDIT.\n\npackage " + name + "\n")
}

// stalePagesGen are the generated files on disk the plan no longer writes.
func stalePagesGen(root string, want map[string][]byte) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			n := d.Name()
			if p != root && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "vendor" || fileExists(filepath.Join(p, "go.mod"))) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == pagesGenName {
			if _, ok := want[p]; !ok {
				out = append(out, p)
			}
		}
		return nil
	})
	return out
}

// shareShape finds the app's share function, in the module's Go files, and
// reads what it returns; false when the app has none.
func shareShape(root, modPath string, files []string) (*embedimports.Shape, bool) {
	p := &foundPlan{root: root, modPath: modPath}
	type ref struct {
		target embedimports.ShareTarget
		prio   int
		bad    string
	}
	var refs []ref
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(src, []byte("Share")) {
			continue
		}
		fset := token.NewFileSet()
		file, _ := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if file == nil {
			continue
		}
		imported := map[string]string{}
		for _, im := range file.Imports {
			ip, _ := strconv.Unquote(im.Path.Value)
			name := pathBase(ip)
			if im.Name != nil {
				name = im.Name.Name
			}
			imported[name] = ip
			if im.Name == nil && ip == embedImport {
				imported["vuka"] = ip // the package's name, beside its path's last element
			}
			if im.Name == nil && ip == embedLaravelImport {
				imported["vukalaravel"] = ip
			}
		}
		pkgPath := p.importPathOf(filepath.Dir(path))
		var resolve func(e ast.Expr) (embedimports.ShareTarget, string)
		resolve = func(e ast.Expr) (embedimports.ShareTarget, string) {
			switch x := ast.Unparen(e).(type) {
			case *ast.Ident:
				return embedimports.ShareTarget{Pkg: pkgPath, Name: x.Name}, ""
			case *ast.SelectorExpr:
				if q, ok := x.X.(*ast.Ident); ok && imported[q.Name] != "" {
					return embedimports.ShareTarget{Pkg: imported[q.Name], Name: x.Sel.Name}, ""
				}
			case *ast.FuncLit:
				return embedimports.ShareTarget{Pkg: pkgPath, File: path, Off: fset.Position(x.Pos()).Offset}, ""
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && len(x.Args) == 1 && (sel.Sel.Name == "InertiaShared" || sel.Sel.Name == "Shared") {
					return resolve(x.Args[0])
				}
			}
			return embedimports.ShareTarget{}, relSlash(p.root, path) + ":" + strconv.Itoa(fset.Position(e.Pos()).Line) + ": the share function isn't a named function or a function literal"
		}
		sel := func(e ast.Expr, pkg string) (string, bool) {
			switch x := e.(type) {
			case *ast.IndexExpr:
				e = x.X
			case *ast.IndexListExpr:
				e = x.X
			}
			s, ok := e.(*ast.SelectorExpr)
			if !ok {
				return "", false
			}
			q, ok := s.X.(*ast.Ident)
			if !ok || imported[q.Name] != pkg {
				return "", false
			}
			return s.Sel.Name, true
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				var key string
				prio := 0
				if name, ok := sel(n.Type, "go.laravel.com/inertia"); ok && name == "Middleware" {
					key, prio = "Share", 1
				} else if name, ok := sel(n.Type, embedLaravelImport); ok && name == "Config" {
					key = "Shared"
				}
				if key == "" {
					return true
				}
				for _, el := range n.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						if id, ok := kv.Key.(*ast.Ident); ok && id.Name == key {
							t, bad := resolve(kv.Value)
							refs = append(refs, ref{t, prio, bad})
						}
					}
				}
			case *ast.CallExpr:
				if name, ok := sel(n.Fun, embedImport); ok && name == "Shared" && len(n.Args) >= 1 {
					t, bad := resolve(n.Args[0])
					refs = append(refs, ref{t, 0, bad})
				}
			}
			return true
		})
	}
	if len(refs) == 0 {
		return nil, false
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].prio < refs[j].prio })
	r := refs[0]
	if r.bad != "" {
		return &embedimports.Shape{Why: r.bad}, true
	}
	set, err := embedimports.Load(p.root, r.target.Pkg)
	if err != nil {
		return &embedimports.Shape{Why: "the share function's package doesn't load: " + err.Error()}, true
	}
	return embedimports.AnalyzeShare(set, r.target), true
}

func pathBase(p string) string {
	b := p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		b = p[i+1:]
	}
	if versionSuffix.MatchString(b) && strings.Contains(p, "/") {
		return pathBase(p[:strings.LastIndex(p, "/")])
	}
	return b
}
