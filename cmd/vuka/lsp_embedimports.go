package main

import (
	"go/ast"
	"go/build"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
	"golang.org/x/mod/modfile"
)

// An embed page's markup may call the packages its script imports: the
// editor knows them as a Go file does. Inside the script it completes import
// paths and organizes imports; in the markup it completes the members of a
// package (and of what a call returns), hovers, jumps into the package's
// source and helps with a call's arguments; and the engine's compile, with
// the type checker, reports what the Go compiler would (transpile
// HostChecker, toolchain/embedimports).

// importCtx is an embed page's markup and what its script imports.
type importCtx struct {
	pg      *embedPage
	path    string
	src     []byte
	hs      *transpile.HostScript
	imports map[string]string
}

// importsOf is the page's script as the editor reads it; nil without a
// script of imports.
func (pg *embedPage) importsOf(path string, src []byte) *importCtx {
	hs := transpile.ParseHostScript(path, src, "")
	if hs == nil {
		return nil
	}
	ic := &importCtx{pg: pg, path: path, src: src, hs: hs, imports: map[string]string{}}
	for _, im := range hs.Imports {
		ic.imports[im.Name] = im.Path
	}
	return ic
}

// rootModulePath is the module path of the module at root.
func rootModulePath(root string) string {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	return modfile.ModulePath(b)
}

// pagePackage is the import path of the package of the page's struct.
func (pg *embedPage) pagePackage() string {
	if pg.typ == nil {
		return ""
	}
	return pg.mod.typePackage(pg.typ)
}

// hostType is t's Go type as the compiler types its markup, from the
// source: nil when its package doesn't load.
func (m *embedModule) hostType(t *embedType) *transpile.HostType {
	pkg := m.typePackage(t)
	if pkg == "" {
		return nil
	}
	set, err := embedimports.Load(m.root, pkg)
	if err != nil {
		return nil
	}
	return embedimports.HostType(set, &embedimports.PageType{PkgPath: pkg, Name: t.name}, t.computed())
}

// typePackage is the import path of the package of t.
func (m *embedModule) typePackage(t *embedType) string {
	if t == nil || t.dir == "" {
		return ""
	}
	pg := &embedPage{mod: m}
	rel, err := filepath.Rel(pg.mod.root, t.dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	mod := rootModulePath(pg.mod.root)
	if rel == "." {
		return mod
	}
	return mod + "/" + filepath.ToSlash(rel)
}

// checker is the type checker of the page's markup calls.
func (pg *embedPage) checker() *embedimports.Checker {
	ck := &embedimports.Checker{Root: pg.mod.root}
	if pkg := pg.pagePackage(); pkg != "" && pg.typ != nil {
		ck.Page = &embedimports.PageType{PkgPath: pkg, Name: pg.typ.name}
	}
	return ck
}

// goHome says where the page's Go is, for the errors that send a script's
// Go there.
func (pg *embedPage) goHome() string {
	if pg.typ == nil {
		return ""
	}
	dir := pg.typ.dir
	if rel, err := filepath.Rel(pg.mod.root, dir); err == nil && !strings.HasPrefix(rel, "..") {
		dir = filepath.ToSlash(rel)
	}
	return "`" + pg.typ.name + "` in " + dir
}

// set loads the packages the script imports and the page's own.
func (ic *importCtx) set() (*embedimports.Set, error) {
	seen := map[string]bool{}
	var paths []string
	for _, p := range ic.imports {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	if p := ic.pg.pagePackage(); p != "" && !seen[p] {
		paths = append(paths, p)
	}
	return embedimports.Load(ic.pg.mod.root, paths...)
}

func (ic *importCtx) pageType() *embedimports.PageType {
	if p := ic.pg.pagePackage(); p != "" && ic.pg.typ != nil {
		return &embedimports.PageType{PkgPath: p, Name: ic.pg.typ.name}
	}
	return nil
}

// inScript reports whether off is in the script's Go.
func (ic *importCtx) inScript(off int) bool {
	return off >= ic.hs.BodyStart && off <= ic.hs.BodyEnd
}

var embedIfHead = regexp.MustCompile(`^(\s*(?:\}\s*else\s+)?if\s+)(.*?)(\s*\{\s*)$`)

// exprRegion is the Go expression the markup holds around off: a hole's or
// an attribute's {…}, or an if's condition. ok is false outside code.
func exprRegion(src []byte, from, off int) (start, end int, ok bool) {
	ls := off
	for ls > from && src[ls-1] != '\n' {
		ls--
	}
	le := off
	for le < len(src) && src[le] != '\n' {
		le++
	}
	if m := embedIfHead.FindSubmatchIndex(src[ls:le]); m != nil {
		s, e := ls+m[4], ls+m[5]
		if off >= s && off <= e {
			return s, e, true
		}
	}
	var stack []int
	bestS, bestE := -1, -1
	for i := from; i < len(src); i++ {
		switch c := src[i]; c {
		case '{':
			stack = append(stack, i)
		case '}':
			if len(stack) == 0 {
				continue
			}
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if bestS < 0 && open < off && off <= i {
				bestS, bestE = open+1, i
			}
		case '"', '`', '\'':
			if len(stack) == 0 {
				continue
			}
			for j := i + 1; j < len(src) && src[j] != '\n'; j++ {
				if src[j] == '\\' && c != '`' {
					j++
					continue
				}
				if src[j] == c {
					i = j
					break
				}
			}
		}
	}
	if bestS < 0 {
		// an unclosed hole while typing: up to the line's end
		if len(stack) > 0 && stack[len(stack)-1] < off {
			s := stack[len(stack)-1] + 1
			e := le
			if s <= off && off <= e {
				return s, e, true
			}
		}
		return 0, 0, false
	}
	text := src[bestS:bestE]
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '<' && (text[i+1] == '/' || text[i+1] >= 'A' && text[i+1] <= 'Z' || text[i+1] >= 'a' && text[i+1] <= 'z') {
			return 0, 0, false // a block of markup, not an expression
		}
	}
	return bestS, bestE, true
}

var forHead = regexp.MustCompile(`^for\s+(\w+)\s*,\s*(\w+)\s*:=\s*range\s+([\w.]+)\s*\{$`)

// loopsAround are the loops of the markup in src, from from, that enclose
// the line holding off.
func loopsAround(src []byte, from, off int) []embedimports.Loop {
	ls := off
	for ls > from && src[ls-1] != '\n' {
		ls--
	}
	type frame struct{ loop *embedimports.Loop }
	var stack []frame
	for _, line := range strings.Split(string(src[from:ls]), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "}") {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			t = strings.TrimSpace(strings.TrimPrefix(t, "}"))
			if t == "" {
				continue
			}
		}
		if m := forHead.FindStringSubmatch(t); m != nil {
			l := embedimports.Loop{Key: m[1], Value: m[2], Range: m[3]}
			if l.Key == "_" {
				l.Key = ""
			}
			stack = append(stack, frame{&l})
			continue
		}
		if strings.HasSuffix(t, "{") && !strings.Contains(t, "<") && (strings.HasPrefix(t, "if ") || strings.HasPrefix(t, "else") || strings.HasPrefix(t, "switch") || strings.HasPrefix(t, "for") || strings.HasPrefix(t, "case")) {
			stack = append(stack, frame{})
		}
	}
	var out []embedimports.Loop
	for _, f := range stack {
		if f.loop != nil {
			out = append(out, *f.loop)
		}
	}
	return out
}

// exprAt is the expression around off analyzed: its place in the file, and
// the analysis.
type exprAt struct {
	start, end int
	a          *embedimports.Analysis
	set        *embedimports.Set
}

// analyzeAt analyzes the expression around off whole.
func (ic *importCtx) analyzeAt(off int) *exprAt {
	s, e, ok := exprRegion(ic.src, ic.hs.Close, off)
	if !ok {
		return nil
	}
	return ic.analyzeText(s, e, string(ic.src[s:e]))
}

func (ic *importCtx) analyzeText(s, e int, text string) *exprAt {
	set, err := ic.set()
	if err != nil {
		return nil
	}
	a := embedimports.Analyze(set, text, ic.imports, ic.pageType(), loopsAround(ic.src, ic.hs.Close, s))
	if a.Expr == nil {
		return nil
	}
	return &exprAt{s, e, a, set}
}

// node is the innermost selector or identifier of the analysis whose name
// covers off (a file offset).
func (x *exprAt) node(off int) (sel *ast.SelectorExpr, id *ast.Ident) {
	rel := off - x.start
	var bestLen = 1 << 30
	ast.Inspect(x.a.Expr, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			s, e := x.a.Off(n.Sel.Pos()), x.a.Off(n.Sel.End())
			if rel >= s && rel <= e && e-s < bestLen {
				sel, id, bestLen = n, nil, e-s
			}
		case *ast.Ident:
			s, e := x.a.Off(n.Pos()), x.a.Off(n.End())
			if rel >= s && rel <= e && e-s < bestLen {
				if _, isPkg := x.a.Info.Uses[n].(*types.PkgName); isPkg {
					sel, id, bestLen = nil, n, e-s
				}
			}
		}
		return true
	})
	return
}

// object is what the name at off means, with its file range; nil for a page
// member or anything the engine owns.
func (x *exprAt) object(off int) (types.Object, int, int) {
	sel, id := x.node(off)
	var obj types.Object
	var name *ast.Ident
	switch {
	case sel != nil:
		name = sel.Sel
		if s := x.a.Info.Selections[sel]; s != nil {
			obj = s.Obj()
		} else {
			obj = x.a.Info.Uses[sel.Sel]
		}
	case id != nil:
		name = id
		obj = x.a.Info.Uses[id]
	}
	if obj == nil || !isPkgName(obj) && (obj.Pkg() == nil || obj.Pkg().Path() == "page") {
		return nil, 0, 0
	}
	return obj, x.start + x.a.Off(name.Pos()), x.start + x.a.Off(name.End())
}

func isPkgName(o types.Object) bool { _, ok := o.(*types.PkgName); return ok }

func qualifier(p *types.Package) string { return p.Name() }

// objectLabel is the Go declaration of obj as hover shows it.
func objectLabel(obj types.Object) string {
	if pn, ok := obj.(*types.PkgName); ok {
		return "package " + pn.Imported().Name() + " (" + strconv.Quote(pn.Imported().Path()) + ")"
	}
	return types.ObjectString(obj, qualifier)
}

// importHover is the hover of a name from an imported package.
func (ic *importCtx) hover(off int) any {
	x := ic.analyzeAt(off)
	if x == nil {
		return nil
	}
	obj, s, e := x.object(off)
	if obj == nil {
		return nil
	}
	doc := "```go\n" + objectLabel(obj) + "\n```"
	if d := ic.docOf(x.set, obj); d != "" {
		doc += "\n\n" + d
	}
	return markdownHover(doc, ic.src, s, e)
}

// definition is the location of a name from an imported package.
func (ic *importCtx) definition(off int) any {
	x := ic.analyzeAt(off)
	if x == nil {
		return nil
	}
	obj, _, _ := x.object(off)
	if obj == nil {
		return nil
	}
	if pn, ok := obj.(*types.PkgName); ok {
		if p := x.set.Pkgs[pn.Imported().Path()]; p != nil && len(p.Files) > 0 {
			return []any{map[string]any{"uri": pathToURI(p.Files[0]), "range": lspRange{}}}
		}
		return nil
	}
	file, line, col, ok := declPos(x.set, obj)
	if !ok {
		return nil
	}
	text, _ := os.ReadFile(file)
	o := offsetAt(text, line, col)
	return []any{map[string]any{"uri": pathToURI(file), "range": lspRange{positionOf(text, o), positionOf(text, o+len(obj.Name()))}}}
}

// declPos is where obj is declared, in a file as it is on disk.
func declPos(set *embedimports.Set, obj types.Object) (file string, line, col int, ok bool) {
	pos := set.Fset.Position(obj.Pos())
	if !pos.IsValid() {
		return "", 0, 0, false
	}
	file = pos.Filename
	if rest, cut := strings.CutPrefix(file, "$GOROOT"); cut {
		file = filepath.Join(build.Default.GOROOT, rest)
	}
	if _, err := os.Stat(file); err != nil && obj.Pkg() != nil {
		if p := set.Pkgs[obj.Pkg().Path()]; p != nil {
			for _, f := range p.Files {
				if filepath.Base(f) == filepath.Base(file) {
					file = f
				}
			}
		}
	}
	d := parsedDecl(file)
	if d == nil {
		return "", 0, 0, false
	}
	// the export data keeps a declaration's line, and its column only
	// sometimes: the name is found on the line
	line, col = pos.Line, 0
	ast.Inspect(d.f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && col == 0 && id.Name == obj.Name() {
			if p := d.fset.Position(id.Pos()); p.Line == line {
				col = p.Column
			}
		}
		return col == 0
	})
	if col == 0 {
		return "", 0, 0, false
	}
	return file, line, col, true
}

var declCache sync.Map // file → *declFile

type declFile struct {
	mod  int64
	size int64
	fset *token.FileSet
	f    *ast.File
}

func parsedDecl(file string) *declFile {
	fi, err := os.Stat(file)
	if err != nil {
		return nil
	}
	if v, ok := declCache.Load(file); ok {
		if d := v.(*declFile); d.mod == fi.ModTime().UnixNano() && d.size == fi.Size() {
			return d
		}
	}
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, file, nil, parser.ParseComments|parser.SkipObjectResolution)
	if f == nil {
		return nil
	}
	d := &declFile{fi.ModTime().UnixNano(), fi.Size(), fset, f}
	declCache.Store(file, d)
	return d
}

// docOf is the doc comment of the declaration of obj.
func (ic *importCtx) docOf(set *embedimports.Set, obj types.Object) string {
	if pn, ok := obj.(*types.PkgName); ok {
		if p := set.Pkgs[pn.Imported().Path()]; p != nil {
			for _, f := range p.Files {
				if d := parsedDecl(f); d != nil && d.f.Doc != nil {
					return strings.TrimSpace(d.f.Doc.Text())
				}
			}
		}
		return ""
	}
	file, line, col, ok := declPos(set, obj)
	if !ok {
		return ""
	}
	d := parsedDecl(file)
	if d == nil {
		return ""
	}
	var doc *ast.CommentGroup
	ast.Inspect(d.f, func(n ast.Node) bool {
		if doc != nil || n == nil {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncDecl:
			if p := d.fset.Position(n.Name.Pos()); p.Line == line && p.Column == col {
				doc = n.Doc
			}
		case *ast.GenDecl:
			for _, sp := range n.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					if p := d.fset.Position(sp.Name.Pos()); p.Line == line && p.Column == col {
						doc = sp.Doc
						if doc == nil && len(n.Specs) == 1 {
							doc = n.Doc
						}
					}
				case *ast.ValueSpec:
					for _, nm := range sp.Names {
						if p := d.fset.Position(nm.Pos()); p.Line == line && p.Column == col {
							doc = sp.Doc
							if doc == nil {
								doc = n.Doc
							}
						}
					}
				}
			}
		case *ast.Field:
			for _, nm := range n.Names {
				if p := d.fset.Position(nm.Pos()); p.Line == line && p.Column == col {
					doc = n.Doc
				}
			}
		}
		return doc == nil
	})
	if doc == nil {
		return ""
	}
	return strings.TrimSpace(doc.Text())
}

// memberItems completes after a dot at off: the members of a package, or of
// the value the text before the dot is. ok is false when the dot isn't one
// of an import's.
func (ic *importCtx) memberItems(src []byte, off int) (any, bool) {
	_, start, _ := embedPath(src, off)
	if start == 0 || src[start-1] != '.' {
		return nil, false
	}
	rs, _, ok := exprRegion(src, ic.hs.Close, off)
	if !ok || start-1 <= rs {
		return nil, false
	}
	recv := string(src[rs : start-1])
	set, err := ic.set()
	if err != nil {
		return nil, false
	}
	typed := lspRange{positionOf(src, start), positionOf(src, off)}
	var items []any
	add := func(obj types.Object, kind int) {
		if !ast.IsExported(obj.Name()) {
			return
		}
		it := map[string]any{"label": obj.Name(), "kind": kind, "detail": objectDetail(obj), "filterText": obj.Name(),
			"textEdit": map[string]any{"range": typed, "newText": obj.Name()}}
		if d := ic.docOf(set, obj); d != "" {
			it["documentation"] = map[string]any{"kind": "markdown", "value": d}
		}
		items = append(items, it)
	}
	if id := strings.TrimSpace(recv); ic.imports[id] != "" {
		p := set.Pkgs[ic.imports[id]]
		if p == nil {
			return nil, false
		}
		for _, n := range p.Types.Scope().Names() {
			obj := p.Types.Scope().Lookup(n)
			switch obj.(type) {
			case *types.Func:
				add(obj, 3)
			case *types.Const:
				add(obj, 21)
			case *types.Var:
				add(obj, 6)
			case *types.TypeName:
				add(obj, 22)
			}
		}
		return map[string]any{"isIncomplete": false, "items": items}, true
	}
	if !ic.importRooted(recv) && !ic.typedRoot(recv, rs) {
		return nil, false
	}
	x := ic.analyzeText(rs, start-1, recv)
	if x == nil {
		return nil, false
	}
	tv, ok := x.a.Info.Types[x.a.Expr]
	if id, isID := ast.Unparen(x.a.Expr).(*ast.Ident); !ok && isID {
		if v, isVar := x.a.Info.Uses[id].(*types.Var); isVar {
			tv, ok = types.TypeAndValue{Type: v.Type()}, true
		}
	}
	if !ok || tv.Type == nil || tv.IsType() {
		return nil, false
	}
	t := tv.Type
	if tup, ok := t.(*types.Tuple); ok && tup.Len() > 0 {
		t = tup.At(0).Type()
	}
	seen := map[string]bool{}
	for _, o := range typeMembers(t) {
		if seen[o.Name()] {
			continue
		}
		seen[o.Name()] = true
		if _, isFn := o.(*types.Func); isFn {
			add(o, 2)
		} else {
			add(o, 5)
		}
	}
	return map[string]any{"isIncomplete": false, "items": items}, true
}

// importRooted reports whether text is a chain starting at an import's name.
func (ic *importCtx) importRooted(text string) bool {
	name := text
	for i := 0; i < len(name); i++ {
		if !isIdentByte(name[i]) {
			name = name[:i]
			break
		}
	}
	return ic.imports[name] != ""
}

// typedRoot reports whether text, an expression at rs, is a chain starting
// at a name the page's struct types: its member, or a loop's variable.
func (ic *importCtx) typedRoot(text string, rs int) bool {
	name := text
	for i := 0; i < len(name); i++ {
		if !isIdentByte(name[i]) {
			name = name[:i]
			break
		}
	}
	if name == "" || ic.pageType() == nil {
		return false
	}
	if f, m := ic.pg.typ.member(name); f != nil || m != nil {
		return true
	}
	for _, l := range loopsAround(ic.src, ic.hs.Close, rs) {
		if l.Key == name || l.Value == name {
			return true
		}
	}
	return false
}

func objectDetail(obj types.Object) string {
	return strings.TrimPrefix(types.ObjectString(obj, qualifier), "func ")
}

// typeMembers are the fields and methods of t, promoted ones included.
func typeMembers(t types.Type) []types.Object {
	var out []types.Object
	ptr := t
	if _, isPtr := t.(*types.Pointer); !isPtr {
		ptr = types.NewPointer(t)
	}
	ms := types.NewMethodSet(ptr)
	for i := 0; i < ms.Len(); i++ {
		out = append(out, ms.At(i).Obj())
	}
	var fields func(t types.Type, depth int)
	fields = func(t types.Type, depth int) {
		if depth > 4 {
			return
		}
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return
		}
		for i := 0; i < st.NumFields(); i++ {
			f := st.Field(i)
			out = append(out, f)
			if f.Embedded() {
				fields(f.Type(), depth+1)
			}
		}
	}
	fields(t, 0)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// signatureHelp helps with the arguments of the call open at off.
func (ic *importCtx) signatureHelp(off int) any {
	rs, _, ok := exprRegion(ic.src, ic.hs.Close, off)
	if !ok {
		return nil
	}
	open, active := -1, 0
	type frame struct{ at, commas int }
	var stack []frame
	text := ic.src[rs:off]
	for i := 0; i < len(text); i++ {
		switch c := text[i]; c {
		case '(', '[', '{':
			stack = append(stack, frame{at: i})
		case ')', ']', '}':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case ',':
			if len(stack) > 0 {
				stack[len(stack)-1].commas++
			}
		case '"', '`':
			for j := i + 1; j < len(text); j++ {
				if text[j] == '\\' && c == '"' {
					j++
					continue
				}
				if text[j] == c {
					i = j
					break
				}
			}
		}
	}
	for i := len(stack) - 1; i >= 0; i-- {
		if text[stack[i].at] == '(' {
			open, active = stack[i].at, stack[i].commas
			break
		}
	}
	if open <= 0 {
		return nil
	}
	callee := strings.TrimSpace(string(text[:open]))
	if !ic.importRooted(callee) {
		return nil
	}
	x := ic.analyzeText(rs, rs+open, callee)
	if x == nil {
		return nil
	}
	tv, ok := x.a.Info.Types[x.a.Expr]
	if !ok || tv.Type == nil {
		return nil
	}
	sig, ok := tv.Type.Underlying().(*types.Signature)
	if !ok {
		return nil
	}
	name := callee
	var params []any
	var parts []string
	for i := 0; i < sig.Params().Len(); i++ {
		v := sig.Params().At(i)
		t := types.TypeString(v.Type(), qualifier)
		if sig.Variadic() && i == sig.Params().Len()-1 {
			t = "..." + types.TypeString(v.Type().(*types.Slice).Elem(), qualifier)
		}
		label := strings.TrimSpace(v.Name() + " " + t)
		parts = append(parts, label)
		params = append(params, map[string]any{"label": label})
	}
	label := name + "(" + strings.Join(parts, ", ") + ")"
	switch r := sig.Results(); r.Len() {
	case 0:
	case 1:
		label += " " + types.TypeString(r.At(0).Type(), qualifier)
	default:
		var rs []string
		for i := 0; i < r.Len(); i++ {
			rs = append(rs, types.TypeString(r.At(i).Type(), qualifier))
		}
		label += " (" + strings.Join(rs, ", ") + ")"
	}
	info := map[string]any{"label": label, "parameters": params}
	if obj, _, _ := x.object(rs + len(callee) - 1); obj != nil {
		if d := ic.docOf(x.set, obj); d != "" {
			info["documentation"] = map[string]any{"kind": "markdown", "value": d}
		}
	}
	if sig.Variadic() && active >= len(params) {
		active = len(params) - 1
	}
	return map[string]any{"signatures": []any{info}, "activeSignature": 0, "activeParameter": active}
}

// ---- the script: import paths ----

var (
	stdOnce  sync.Once
	stdPaths []string
)

// stdImportPaths are the standard library's importable package paths.
func stdImportPaths() []string {
	stdOnce.Do(func() {
		root := filepath.Join(build.Default.GOROOT, "src")
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if rel == "." {
				return nil
			}
			n := d.Name()
			if n == "testdata" || n == "internal" || n == "vendor" || n == "cmd" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
				return filepath.SkipDir
			}
			if entries, _ := os.ReadDir(p); slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
				return strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go")
			}) {
				stdPaths = append(stdPaths, rel)
			}
			return nil
		})
		sort.Strings(stdPaths)
	})
	return stdPaths
}

// modulePackages are the import paths of the module's own packages with Go
// files, by package directory.
func modulePackages(root string) []string {
	mod := rootModulePath(root)
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		n := d.Name()
		if p != root && (strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") || n == "node_modules" || n == "testdata" || n == "vendor" || fileExists(filepath.Join(p, "go.mod"))) {
			return filepath.SkipDir
		}
		if entries, _ := os.ReadDir(p); slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
			return strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go")
		}) {
			rel, _ := filepath.Rel(root, p)
			if rel == "." {
				out = append(out, mod)
			} else {
				out = append(out, mod+"/"+filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// importPathItems completes the import path being typed at off in the
// script: the standard library's packages and the module's own.
func (ic *importCtx) importPathItems(off int) (any, bool) {
	if !ic.inScript(off) {
		return nil, false
	}
	ls := off
	for ls > ic.hs.BodyStart && ic.src[ls-1] != '\n' {
		ls--
	}
	line := string(ic.src[ls:off])
	q := strings.LastIndexByte(line, '"')
	if q < 0 || strings.Count(line[:q+1], `"`)%2 == 0 {
		return nil, false
	}
	start := ls + q + 1
	typed := lspRange{positionOf(ic.src, start), positionOf(ic.src, off)}
	have := map[string]bool{}
	for _, im := range ic.hs.Imports {
		have[im.Path] = true
	}
	var items []any
	add := func(p, detail string, sortPrefix string) {
		if have[p] {
			return
		}
		items = append(items, map[string]any{"label": p, "kind": 9, "detail": detail, "sortText": sortPrefix + p, "filterText": p,
			"textEdit": map[string]any{"range": typed, "newText": p}})
	}
	for _, p := range modulePackages(ic.pg.mod.root) {
		add(p, "package of this module", "0")
	}
	for _, p := range stdImportPaths() {
		add(p, "standard library", "1")
	}
	return map[string]any{"isIncomplete": false, "items": items}, true
}

// ---- organize imports ----

var memberUse = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\.([A-Za-z_][A-Za-z0-9_]*)`)

// engineNames are what markup reads that no import or field supplies.
var engineNames = map[string]bool{"ctx": true, "request": true, "page": true, "messages": true, "csrfToken": true, "this": true}

// usedPackages are the names a page's markup qualifies a member with: its
// code's pkg.Member, leaving out the page's fields, the loops' items, the
// engine's variables and what the markup's text says.
func (ic *importCtx) usedPackages() map[string]bool {
	markup := ic.src[ic.hs.Close:]
	used := map[string]bool{}
	skip := map[string]bool{}
	if ic.pg.typ != nil {
		for _, f := range ic.pg.typ.fields {
			skip[f.name] = true
		}
		for _, m := range ic.pg.typ.methods {
			skip[m.name] = true
		}
	}
	for _, m := range regexp.MustCompile(`for\s+\w+\s*,\s*(\w+)\s*:=\s*range`).FindAllSubmatch(markup, -1) {
		skip[string(m[1])] = true
	}
	// the code: each {…} hole and each if's condition
	var spans [][2]int
	depth, from := 0, -1
	for i := 0; i < len(markup); i++ {
		switch markup[i] {
		case '{':
			if depth == 0 {
				from = i + 1
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 {
					spans = append(spans, [2]int{from, i})
				}
			}
		}
	}
	for _, line := range strings.Split(string(markup), "\n") {
		if m := embedIfHead.FindStringSubmatch(line); m != nil {
			spans = append(spans, [2]int{-1, -1})
			for _, mm := range memberUse.FindAllStringSubmatch(m[2], -1) {
				if !skip[mm[1]] && !engineNames[mm[1]] {
					used[mm[1]] = true
				}
			}
		}
	}
	for _, sp := range spans {
		if sp[0] < 0 {
			continue
		}
		for _, mm := range memberUse.FindAllStringSubmatch(string(markup[sp[0]:sp[1]]), -1) {
			if !skip[mm[1]] && !engineNames[mm[1]] {
				used[mm[1]] = true
			}
		}
	}
	return used
}

// importIndex maps a package name to the import paths that give it: the
// standard library's, the module's own.
func importIndex(root string) map[string][]string {
	idx := map[string][]string{}
	for _, p := range modulePackages(root) {
		idx[transpile.ImportName(p)] = append(idx[transpile.ImportName(p)], p)
	}
	std := map[string][]string{}
	for _, p := range stdImportPaths() {
		std[transpile.ImportName(p)] = append(std[transpile.ImportName(p)], p)
	}
	for n, ps := range std {
		if len(ps) == 1 {
			idx[n] = append(idx[n], ps...)
		} else if i := slices.IndexFunc(ps, func(p string) bool { return !strings.Contains(p, "/") }); i >= 0 {
			idx[n] = append(idx[n], ps[i])
		}
	}
	return idx
}

// organized is the page's text with its imports organized: those the markup
// doesn't use gone, those it uses and the script doesn't import added,
// sorted and grouped as goimports does. The same text when nothing changes.
func (ic *importCtx) organized() (string, bool) {
	used := ic.usedPackages()
	type spec struct{ name, path, text string }
	var keep []spec
	have := map[string]bool{}
	for _, im := range ic.hs.Imports {
		have[im.Name] = true
		if !used[im.Name] {
			continue
		}
		text := string(ic.src[im.Off:im.End])
		if im.UsedOnly {
			text += " //vuka:used"
		}
		keep = append(keep, spec{im.Name, im.Path, text})
	}
	idx := importIndex(ic.pg.mod.root)
	for n := range used {
		if have[n] {
			continue
		}
		if ps := idx[n]; len(ps) == 1 {
			keep = append(keep, spec{n, ps[0], strconv.Quote(ps[0])})
		}
	}
	return ic.rewriteImports(toEmbSpecs(keep))
}

type embImportSpec struct{ name, path, text string }

func toEmbSpecs[T ~struct{ name, path, text string }](in []T) []embImportSpec {
	out := make([]embImportSpec, len(in))
	for i, s := range in {
		out[i] = embImportSpec(s)
	}
	return out
}

// rewriteImports is the page's text with the script's imports replaced by
// specs.
func (ic *importCtx) rewriteImports(specs []embImportSpec) (string, bool) {
	src := string(ic.src)
	var block string
	if len(specs) > 0 {
		var std, other []string
		sort.Slice(specs, func(i, j int) bool { return specs[i].path < specs[j].path })
		for _, s := range specs {
			if !strings.Contains(strings.SplitN(s.path, "/", 2)[0], ".") && !strings.Contains(s.path, "/") || isStdPath(s.path) {
				std = append(std, s.text)
			} else {
				other = append(other, s.text)
			}
		}
		var b strings.Builder
		if len(specs) == 1 {
			b.WriteString("import " + specs[0].text + "\n")
		} else {
			b.WriteString("import (\n")
			for _, g := range [][]string{std, other} {
				if len(g) == 0 {
					continue
				}
				if b.Len() > len("import (\n") {
					b.WriteString("\n")
				}
				for _, t := range g {
					b.WriteString("\t" + t + "\n")
				}
			}
			b.WriteString(")\n")
		}
		block = b.String()
		if out, err := format.Source([]byte("package p\n\n" + block)); err == nil {
			block = strings.TrimPrefix(string(out), "package p\n\n")
		}
	}
	var out string
	switch {
	case ic.hs.ImportsStart >= 0:
		end := ic.hs.ImportsEnd
		if len(specs) == 0 {
			// no imports left: the script goes
			s, e := ic.hs.Open, ic.hs.Close
			for e < len(src) && (src[e] == '\n' || src[e] == '\r') {
				e++
			}
			if strings.TrimSpace(src[ic.hs.BodyStart:ic.hs.ImportsStart])+strings.TrimSpace(src[ic.hs.ImportsEnd:ic.hs.BodyEnd]) == "" {
				out = src[:s] + src[e:]
				break
			}
			out = src[:ic.hs.ImportsStart] + src[ic.hs.ImportsEnd:]
			break
		}
		out = src[:ic.hs.ImportsStart] + strings.TrimSuffix(block, "\n") + src[end:]
	case len(specs) == 0:
		return src, false
	default:
		script := "<script lang=\"go\">\n" + block + "</script>\n"
		if ic.hs.Open >= 0 && ic.hs.Close > ic.hs.Open {
			out = src[:ic.hs.BodyStart] + "\n" + block + src[ic.hs.BodyStart:]
		} else {
			out = script + "\n" + src
		}
	}
	return out, out != src
}

func isStdPath(p string) bool {
	first := strings.SplitN(p, "/", 2)[0]
	return !strings.Contains(first, ".") && stdSet()[p]
}

var (
	stdSetOnce sync.Once
	stdSetMap  map[string]bool
)

func stdSet() map[string]bool {
	stdSetOnce.Do(func() {
		stdSetMap = map[string]bool{}
		for _, p := range stdImportPaths() {
			stdSetMap[p] = true
		}
	})
	return stdSetMap
}

// noScript is an embed page's imports when it has no script yet: what organize
// adds one to.
func (pg *embedPage) noScript(path string, src []byte) *importCtx {
	return &importCtx{pg: pg, path: path, src: src, hs: &transpile.HostScript{Open: -1, Close: 0, ImportsStart: -1}, imports: map[string]string{}}
}

// replaceEdit is the one edit turning old into now.
func replaceEdit(old []byte, now string) edit {
	start := 0
	for start < len(old) && start < len(now) && old[start] == now[start] {
		start++
	}
	oe, ne := len(old), len(now)
	for oe > start && ne > start && old[oe-1] == now[ne-1] {
		oe--
		ne--
	}
	return edit{start, oe, now[start:ne]}
}

// embedOrganizeActions is the organize imports action of an embed page; ok
// is false for any other file.
func embedOrganizeActions(r actionRequest) ([]any, bool) {
	if !strings.HasSuffix(r.path, ".vuka.html") {
		return nil, false
	}
	pg := embedPageOf(r.path, r.src)
	if pg == nil {
		return nil, false
	}
	ic := pg.importsOf(r.path, r.src)
	if ic == nil {
		ic = pg.noScript(r.path, r.src)
	}
	if len(ic.hs.Errors) > 0 {
		return nil, true
	}
	out, changed := ic.organized()
	if !changed {
		return nil, true
	}
	c := change{{path: r.path, old: r.src, edits: []edit{replaceEdit(r.src, out)}}}
	return []any{codeAction{Title: "Organize imports", Kind: kindOrganize, Edit: c.workspaceEdit(r.uri)}}, true
}

var importInMessage = regexp.MustCompile("add `import (\"[^\"]+\")`")

// embedImportFixes are the quick fixes of an embed page's script and calls.
func embedImportFixes(r actionRequest) []any {
	pg := embedPageOf(r.path, r.src)
	if pg == nil {
		return nil
	}
	ic := pg.importsOf(r.path, r.src)
	var out []any
	for _, d := range r.diags {
		code, _ := d["code"].(string)
		msg, _ := d["message"].(string)
		switch {
		case code == "E0400":
			m := importInMessage.FindStringSubmatch(msg)
			if m == nil {
				continue
			}
			p, _ := strconv.Unquote(m[1])
			if ic == nil {
				ic = pg.noScript(r.path, r.src)
			}
			var specs []embImportSpec
			for _, im := range ic.hs.Imports {
				specs = append(specs, embImportSpec{im.Name, im.Path, string(r.src[im.Off:im.End])})
			}
			specs = append(specs, embImportSpec{transpile.ImportName(p), p, strconv.Quote(p)})
			if now, ok := ic.rewriteImports(specs); ok {
				c := change{{path: r.path, old: r.src, edits: []edit{replaceEdit(r.src, now)}}}
				out = append(out, codeAction{Title: "Import " + strconv.Quote(p), Kind: "quickfix", IsPreferred: true,
					Diagnostics: []map[string]any{d}, Edit: c.workspaceEdit(r.uri)})
			}
		case code == "E0398" && strings.Contains(msg, "imported and not used") && ic != nil:
			if now, ok := ic.organized(); ok {
				c := change{{path: r.path, old: r.src, edits: []edit{replaceEdit(r.src, now)}}}
				out = append(out, codeAction{Title: "Remove unused imports", Kind: "quickfix", IsPreferred: true,
					Diagnostics: []map[string]any{d}, Edit: c.workspaceEdit(r.uri)})
			}
		}
	}
	return out
}

// packageClauseFix removes the package clause of an embed page's script
// (E0395): in a file that isn't runtime markup by load's rule, so no page
// of the editor's.
func packageClauseFix(r actionRequest) []any {
	d := r.diag("E0395")
	if d == nil || !inEmbedTree(r.path) {
		return nil
	}
	hs := transpile.ParseHostScript(r.path, r.src, "")
	if hs == nil {
		return nil
	}
	m := regexp.MustCompile(`(?m)^[ \t]*package[ \t]+\w+[ \t]*\r?\n?`).FindIndex(r.src[hs.BodyStart:hs.BodyEnd])
	if m == nil {
		return nil
	}
	s, e := hs.BodyStart+m[0], hs.BodyStart+m[1]
	c := change{{path: r.path, old: r.src, edits: []edit{{s, e, ""}}}}
	return []any{codeAction{Title: "Remove the package clause", Kind: "quickfix", IsPreferred: true,
		Diagnostics: []map[string]any{d}, Edit: c.workspaceEdit(r.uri)}}
}

// ---- classification: a script with a package clause in an embed tree ----

// inEmbedTree reports whether the template at path is in a pages tree of an
// embed app.
func inEmbedTree(path string) bool {
	root := moduleRootOf(filepath.Dir(path))
	if root == "" || !strings.HasSuffix(path, ".vuka.html") || !load.UsesEmbed(root) {
		return false
	}
	m := embedModuleOf(root)
	m.mu.Lock()
	defer m.mu.Unlock()
	in := func(dir string) bool {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, filepath.FromSlash(dir))
		}
		rel, err := filepath.Rel(dir, path)
		return err == nil && !strings.HasPrefix(rel, "..")
	}
	for _, d := range m.dirs {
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

// packageClauseDiags are the diagnostics of a template in an embed tree
// whose script holds more than imports, a package clause or a declaration:
// no runtime markup by load's rule, so no page, but the engine refuses it
// all the same (E0395, E0396).
func packageClauseDiags(path string, src []byte) *diagSet {
	if !inEmbedTree(path) {
		return nil
	}
	home := ""
	if pg := embedPageAt(moduleRootOf(filepath.Dir(path)), path); pg != nil {
		home = pg.goHome()
	}
	hs := transpile.ParseHostScript(path, src, home)
	if hs == nil {
		return nil
	}
	list := hs.Errors // E0395 and E0396: Go the engine refuses in a script
	if len(list) == 0 {
		return nil
	}
	d := &diagSet{text: src}
	for _, e := range list {
		off := e.Pos.Offset
		d.list = append(d.list, lspFromError(lspRange{d.at(off), d.at(off + max(e.Len, 1))}, e))
	}
	return d
}
