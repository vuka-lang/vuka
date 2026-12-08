package embedimports

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"sort"
	"strings"
)

// PageType names the struct a page's markup reads: its fields and methods
// are what a bare name in an expression means.
type PageType struct {
	PkgPath string
	Name    string
}

// Loop is a for k, v := range x of the markup around an expression: the
// names it binds ("" or "_" for one it doesn't) and the expression it
// ranges over, as text.
type Loop struct {
	Key, Value string
	Range      string
}

// Diag is an error in an expression: its place in the expression's text,
// the code and the message.
type Diag struct {
	Off, Len int
	Code     string
	Msg      string
}

// Error codes of the checks.
const (
	CodeType = "E0398" // a Go type error in a call of an imported package
	CodeData = "E0399" // an argument or result that isn't data
)

// Analysis is an expression checked: the tree, what the type checker found
// of it, and its errors.
type Analysis struct {
	Text  string
	Expr  ast.Expr // nil when the text doesn't parse as Go
	Info  *types.Info
	Fset  *token.FileSet
	Diags []Diag
	Set   *Set

	// Methods are the page's computed methods markup calls by bare name.
	Methods map[string]bool
	loops   map[string]bool

	base int // the offset of Text in the synthetic file
}

// Off is the offset in the expression's text of a node's position.
func (a *Analysis) Off(p token.Pos) int { return a.Fset.Position(p).Offset - a.base }

// Pos is the position in the synthetic file of an offset in the text.
func (a *Analysis) Pos(off int) token.Pos {
	return a.Fset.File(a.Expr.Pos()).Pos(a.base + off)
}

// Analyze checks the Go expression text as markup holds it: the page's
// members by bare names, the loops' variables, and the packages imports
// names (name → import path), loaded in set. Names none of those bind (the
// engine's template variables: ctx, request) are left unchecked.
//
// The expression is checked as Go: written into a function of a synthetic
// package that imports the packages, declares the page's members and the
// loops as locals, so a type error is the compiler's own.
func Analyze(set *Set, text string, imports map[string]string, page *PageType, loops []Loop) *Analysis {
	return analyze(set, text, imports, page, loops, false)
}

func analyze(set *Set, text string, imports map[string]string, page *PageType, loops []Loop, pair bool) *Analysis {
	a := &Analysis{Set: set, Text: text, Fset: token.NewFileSet()}
	var src strings.Builder
	src.WriteString("package page\n\nimport (\n")
	names := make([]string, 0, len(imports))
	for n := range imports {
		names = append(names, n)
	}
	sort.Strings(names)
	used := map[string]string{}
	for _, n := range names {
		if p := set.Pkgs[imports[n]]; p != nil {
			fmt.Fprintf(&src, "\t%s %q\n", n, imports[n])
			used[n] = imports[n]
		}
	}
	var members []string
	a.loops = map[string]bool{}
	for _, l := range loops {
		a.loops[l.Key], a.loops[l.Value] = true, true
	}
	if page != nil {
		if p := set.Pkgs[page.PkgPath]; p != nil {
			fmt.Fprintf(&src, "\t__page %q\n", page.PkgPath)
			members, a.Methods = pageMembers(p.Types, page.Name)
		}
	}
	src.WriteString(")\n\n")
	for n := range used {
		fmt.Fprintf(&src, "var _ = %s.__nothing\n", n)
	}
	src.WriteString("func _(")
	if len(members) > 0 {
		fmt.Fprintf(&src, "__p *__page.%s", page.Name)
	}
	src.WriteString(") {\n")
	for _, m := range members {
		fmt.Fprintf(&src, "\t%s := __p.%s\n\t_ = %s\n", m, m, m)
	}
	closing := ""
	for _, l := range loops {
		k, v := loopName(l.Key), loopName(l.Value)
		fmt.Fprintf(&src, "\tfor %s, %s := range %s {\n\t_, _ = %s, %s\n", k, v, l.Range, k, v)
		closing += "\t}\n"
	}
	if pair {
		src.WriteString("\t_, _ = ")
	} else {
		src.WriteString("\t_ = ")
	}
	prefix := src.Len()
	src.WriteString(text)
	src.WriteString("\n" + closing + "}\n")
	text0 := src.String()
	a.base = prefix
	f, _ := parser.ParseFile(a.Fset, "page.go", text0, parser.SkipObjectResolution)
	if f == nil {
		return a
	}
	a.Info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	end := prefix + len(text)
	var errs []types.Error
	conf := types.Config{
		Importer: setImporter{set},
		Error: func(err error) {
			if te, ok := err.(types.Error); ok {
				errs = append(errs, te)
			}
		},
	}
	conf.Check("page", a.Fset, []*ast.File{f}, a.Info)
	if !pair {
		for _, te := range errs {
			if off := a.Fset.Position(te.Pos).Offset; off >= prefix-4 && off <= end && strings.Contains(te.Msg, "assignment mismatch") && strings.Contains(te.Msg, "returns 2 values") {
				return analyze(set, text, imports, page, loops, true)
			}
		}
	}
	a.Expr = rootExpr(f, a.Fset.File(f.Pos()).Pos(prefix))
	for _, te := range errs {
		off := a.Fset.Position(te.Pos).Offset
		if off < prefix || off > end || strings.Contains(te.Msg, "__nothing") {
			continue
		}
		if strings.HasPrefix(te.Msg, "undefined: ") && isFreeName(a, strings.Split(strings.TrimPrefix(te.Msg, "undefined: "), ".")[0], imports, members, loops) {
			continue
		}
		n := 1
		if x := nodeAt(f, te.Pos); x != nil {
			n = int(x.End() - x.Pos())
		}
		a.Diags = append(a.Diags, Diag{Off: off - prefix, Len: n, Code: CodeType, Msg: cleanMsg(te.Msg)})
	}
	if len(a.Diags) == 0 && a.Expr != nil {
		a.dataChecks()
	}
	sort.SliceStable(a.Diags, func(i, j int) bool { return a.Diags[i].Off < a.Diags[j].Off })
	return a
}

func loopName(n string) string {
	if n == "" {
		return "_"
	}
	return n
}

// isFreeName reports whether name is one markup reads from the engine, not
// from the page: no import, member or loop variable holds it.
func isFreeName(a *Analysis, name string, imports map[string]string, members []string, loops []Loop) bool {
	if _, ok := imports[name]; ok {
		return false
	}
	for _, m := range members {
		if m == name {
			return false
		}
	}
	for _, l := range loops {
		if l.Key == name || l.Value == name {
			return false
		}
	}
	return true
}

// rootExpr is the right-hand side of the assignment at pos.
func rootExpr(f *ast.File, pos token.Pos) ast.Expr {
	var out ast.Expr
	ast.Inspect(f, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok && len(as.Rhs) == 1 && as.Rhs[0].Pos() == pos {
			out = as.Rhs[0]
		}
		return out == nil
	})
	return out
}

func nodeAt(f *ast.File, pos token.Pos) ast.Node {
	var out ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if n != nil && n.Pos() == pos && (out == nil || n.End() < out.End()) {
			out = n
		}
		return true
	})
	return out
}

func cleanMsg(m string) string { return strings.TrimPrefix(m, "invalid operation: ") }

// setImporter imports the packages of a Set.
type setImporter struct{ set *Set }

func (i setImporter) Import(path string) (*types.Package, error) {
	if p := i.set.Pkgs[path]; p != nil {
		return p.Types, nil
	}
	return nil, fmt.Errorf("package %s isn't loaded", path)
}

// pageMembers are the names markup reads of the struct name of pkg: its
// exported fields, promoted ones included, and its exported methods.
func pageMembers(pkg *types.Package, name string) ([]string, map[string]bool) {
	obj := pkg.Scope().Lookup(name)
	if obj == nil {
		return nil, nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		if ast.IsExported(n) && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	ptr := types.NewPointer(obj.Type())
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
			if f.Embedded() {
				fields(f.Type(), depth+1)
			}
			if sel, _, _ := types.LookupFieldOrMethod(ptr, true, pkg, f.Name()); sel != nil {
				add(f.Name())
			}
		}
	}
	fields(obj.Type(), 0)
	ms := types.NewMethodSet(ptr)
	methods := map[string]bool{}
	for i := 0; i < ms.Len(); i++ {
		add(ms.At(i).Obj().Name())
		if m := ms.At(i).Obj().Name(); ast.IsExported(m) {
			methods[m] = true
		}
	}
	sort.Strings(out)
	return out, methods
}
