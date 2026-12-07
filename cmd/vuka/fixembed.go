package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const embedImportPath = "github.com/vuka-lang/vuka/embed/v2"

// fixEmbedPackage writes the embedding package under the name its package
// clause now has: embed.Page is vuka.Component, embed.Url vuka.URL, and
// the import loses the alias that only repeated the old name. A file that
// can't take the name vuka (it declares one, or imports another) keeps an
// alias, and an embedded embed.Page whose field the package reaches by name
// stays vuka.Page, the alias that keeps the field's name.
func fixEmbedPackage(m *fixModule) ([]fixChange, error) {
	byDir := map[string][]string{}
	err := walkModule(m.root, func(path string) error {
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_gen.go") {
			byDir[filepath.Dir(path)] = append(byDir[filepath.Dir(path)], path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, len(byDir))
	for d := range byDir {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	var changes []fixChange
	for _, dir := range dirs {
		files := byDir[dir]
		sort.Strings(files)
		srcs := map[string][]byte{}
		var users []string
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			srcs[f] = b
			if strings.Contains(string(b), embedImportPath) {
				users = append(users, f)
			}
		}
		if len(users) == 0 {
			continue
		}
		byName := pageFieldNamed(files, srcs)
		for _, f := range users {
			out, n, notes := rewriteEmbedImport(f, srcs[f], byName)
			for _, note := range notes {
				m.notes = append(m.notes, relPath(m.root, f)+": "+note)
			}
			if n == 0 {
				continue
			}
			path := f
			changes = append(changes, fixChange{
				what:  fmt.Sprintf("%s: the embedding package is vuka (%d %s)", filepath.ToSlash(relPath(m.root, f)), n, countWord(n, "edit", "edits")),
				apply: func() error { return os.WriteFile(path, out, 0o644) },
			})
		}
	}
	return changes, nil
}

// pageFieldNamed reports whether a package reaches an embedded Page field
// by its name: x.Page.Flash(…), or Page: in a literal of a type that embeds
// it — which an embedded vuka.Component (a field named Component) would break.
func pageFieldNamed(files []string, srcs map[string][]byte) bool {
	fset := token.NewFileSet()
	var parsed []*ast.File
	embedders := map[string]bool{}
	for _, f := range files {
		if !strings.Contains(string(srcs[f]), "Page") {
			continue
		}
		af, err := parser.ParseFile(fset, f, srcs[f], parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		parsed = append(parsed, af)
		local, _ := embedImportName(af)
		ast.Inspect(af, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			if st, ok := ts.Type.(*ast.StructType); ok {
				for _, fl := range st.Fields.List {
					if se, ok := fl.Type.(*ast.SelectorExpr); ok && len(fl.Names) == 0 && se.Sel.Name == "Page" {
						if x, ok := se.X.(*ast.Ident); ok && local != "" && x.Name == local {
							embedders[ts.Name.Name] = true
						}
					}
				}
			}
			return true
		})
	}
	found := false
	for _, af := range parsed {
		ast.Inspect(af, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if in, ok := n.X.(*ast.SelectorExpr); ok && in.Sel.Name == "Page" {
					found = true
				}
			case *ast.CompositeLit:
				if t, ok := n.Type.(*ast.Ident); ok && embedders[t.Name] {
					for _, e := range n.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Page" {
								found = true
							}
						}
					}
				}
			}
			return !found
		})
	}
	return found
}

// isEmbedName reports whether name is how af imports the embedding package.
func isEmbedName(af *ast.File, name string) bool {
	n, _ := embedImportName(af)
	return n != "" && n == name
}

// embedImportName is the local name af gives the embedding package, "" when
// it doesn't import it; explicit says it wrote the name.
func embedImportName(af *ast.File) (name string, spec *ast.ImportSpec) {
	for _, is := range af.Imports {
		if p, _ := strconv.Unquote(is.Path.Value); p != embedImportPath {
			continue
		}
		if is.Name != nil {
			return is.Name.Name, is
		}
		return "embed", is
	}
	return "", nil
}

// shadowsVuka reports whether a name vuka declared in af (or its package)
// is in scope where af uses the embedding package under local.
func shadowsVuka(fset *token.FileSet, af *ast.File, local string) bool {
	info := &types.Info{}
	conf := types.Config{Importer: stubImporter{}, Error: func(error) {}}
	pkg, _ := conf.Check(af.Name.Name, fset, []*ast.File{af}, info)
	if pkg == nil {
		return true
	}
	taken := false
	ast.Inspect(af, func(n ast.Node) bool {
		if se, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := se.X.(*ast.Ident); ok && x.Name == local && x.Obj == nil {
				_, obj := pkg.Scope().Innermost(x.Pos()).LookupParent("vuka", x.Pos())
				if _, isPkg := obj.(*types.PkgName); obj != nil && !isPkg {
					taken = true
				}
			}
		}
		return !taken
	})
	return taken
}

// stubImporter gives every import an empty package: the check only needs
// scopes.
type stubImporter struct{}

func (stubImporter) Import(path string) (*types.Package, error) {
	name := path[strings.LastIndex(path, "/")+1:]
	pkg := types.NewPackage(path, name)
	pkg.MarkComplete()
	return pkg, nil
}

type embedEdit struct {
	from, to int
	text     string
}

// rewriteEmbedImport rewrites one file; pageByName is whether the file's
// package names an embedded Page field.
func rewriteEmbedImport(path string, src []byte, pageByName bool) ([]byte, int, []string) {
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return src, 0, []string{"not rewritten: " + err.Error()}
	}
	local, spec := embedImportName(af)
	if spec == nil || local == "_" || local == "." {
		return src, 0, nil
	}
	off := func(p token.Pos) int { return fset.Position(p).Offset }

	// the name the file refers to the package by afterwards
	target, stdlib, taken := local, false, false
	for _, is := range af.Imports {
		p, _ := strconv.Unquote(is.Path.Value)
		switch {
		case p == "embed" && is.Name == nil:
			stdlib = true
		case is == spec:
		case is.Name != nil && is.Name.Name == "vuka", is.Name == nil && (p == "github.com/vuka-lang/vuka/v2" || strings.HasSuffix(p, "/vuka")):
			taken = true
		}
	}
	used := false
	ast.Inspect(af, func(nd ast.Node) bool {
		if se, ok := nd.(*ast.SelectorExpr); ok {
			if x, ok := se.X.(*ast.Ident); ok && x.Name == local && x.Obj == nil {
				used = true
			}
		}
		return !used
	})
	if !used {
		return src, 0, nil
	}
	taken = taken || shadowsVuka(fset, af, local)
	var notes []string
	switch {
	case local != "embed":
		// the file chose its own name: keep it
	case taken:
		target = "embed"
		if stdlib {
			target = "vukaembed"
		}
		notes = append(notes, "the name vuka is taken here; the package stays imported as "+target)
	default:
		target = "vuka"
	}

	var edits []embedEdit
	n := 0
	// embedded fields: the type of a field without a name
	embeddedPage := map[*ast.SelectorExpr]bool{}
	ast.Inspect(af, func(nd ast.Node) bool {
		if st, ok := nd.(*ast.StructType); ok {
			for _, f := range st.Fields.List {
				if len(f.Names) == 0 {
					if se, ok := f.Type.(*ast.SelectorExpr); ok {
						embeddedPage[se] = true
					}
				}
			}
		}
		return true
	})
	ast.Inspect(af, func(nd ast.Node) bool {
		se, ok := nd.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := se.X.(*ast.Ident)
		if !ok || x.Name != local || x.Obj != nil {
			return true
		}
		sel := se.Sel.Name
		switch {
		case sel == "Url":
			sel = "URL"
		case sel == "Page" && (!embeddedPage[se] || !pageByName):
			sel = "Component"
		case sel == "Page" && embeddedPage[se]:
			notes = append(notes, fmt.Sprintf("%d: the embedded Page stays vuka.Page: its field is reached by the name Page", fset.Position(se.Pos()).Line))
		}
		if target != local {
			edits = append(edits, embedEdit{off(x.Pos()), off(x.End()), target})
			n++
		}
		if sel != se.Sel.Name {
			edits = append(edits, embedEdit{off(se.Sel.Pos()), off(se.Sel.End()), sel})
			n++
		}
		return true
	})
	// the import: drop the alias that repeats the old name, or add one
	switch {
	case spec.Name != nil && spec.Name.Name == "embed" && target == "vuka":
		edits = append(edits, embedEdit{off(spec.Name.Pos()), off(spec.Path.Pos()), ""})
		n++
	case spec.Name == nil && target != "vuka":
		edits = append(edits, embedEdit{off(spec.Path.Pos()), off(spec.Path.Pos()), target + " "})
		n++
	case spec.Name != nil && spec.Name.Name == "embed" && target == "vukaembed":
		edits = append(edits, embedEdit{off(spec.Name.Pos()), off(spec.Name.End()), target})
		n++
	}
	if n == 0 {
		return src, 0, notes
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].from > edits[j].from })
	out := append([]byte(nil), src...)
	for _, e := range edits {
		out = append(out[:e.from:e.from], append([]byte(e.text), out[e.to:]...)...)
	}
	return out, n, notes
}
