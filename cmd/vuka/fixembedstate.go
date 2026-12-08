package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// fixEmbedState rewrites the live components of the first embed release,
// whose own state was `Count vuka.State[int]`, to full vuka's rule: the
// component's own state is an unexported field (count int), and
// vuka.State is browser state. Reads and writes in the package follow
// (c.Count.Get() → c.count, c.Count.Set(x) → c.count = x), and so does
// the component's markup ({Count} → {count}).
func fixEmbedState(m *fixModule) ([]fixChange, error) {
	byDir := map[string][]string{}
	var htmls []string
	err := walkModule(m.root, func(p string) error {
		switch {
		case strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_gen.go"):
			byDir[filepath.Dir(p)] = append(byDir[filepath.Dir(p)], p)
		case strings.HasSuffix(p, ".vuka.html"):
			htmls = append(htmls, p)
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
	renamed := map[string]map[string]string{} // type name → old field → new
	declDir := map[string]string{}
	for _, dir := range dirs {
		files := byDir[dir]
		sort.Strings(files)
		srcs := map[string][]byte{}
		uses := false
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			srcs[f] = b
			uses = uses || bytes.Contains(b, []byte("State[")) && bytes.Contains(b, []byte(embedImportPath))
		}
		if !uses {
			continue
		}
		outs, fields, notes := rewriteEmbedState(files, srcs)
		for _, n := range notes {
			m.notes = append(m.notes, relPath(m.root, n.file)+n.text)
		}
		for typ, fs := range fields {
			renamed[typ] = fs
			declDir[typ] = dir
		}
		for _, f := range files {
			if bytes.Equal(outs[f], srcs[f]) {
				continue
			}
			f, b := f, outs[f]
			changes = append(changes, fixChange{
				what:  fmt.Sprintf("%s: a component's own state is unexported fields, vuka.State is browser state", filepath.ToSlash(relPath(m.root, f))),
				apply: func() error { return os.WriteFile(f, b, 0o644) },
			})
		}
	}
	for _, h := range htmls {
		stem := strings.TrimSuffix(path.Base(filepath.ToSlash(h)), ".vuka.html")
		for typ, fs := range renamed {
			if transpile.HostPageKey(stem) != transpile.HostPageKey(typ) || !strings.Contains(filepath.ToSlash(h), "/components/") {
				continue
			}
			src, err := os.ReadFile(h)
			if err != nil {
				return nil, err
			}
			out := renameMarkupReads(src, fs)
			if bytes.Equal(out, src) {
				continue
			}
			h := h
			changes = append(changes, fixChange{
				what:  fmt.Sprintf("%s: the markup reads the component's state by its new names", filepath.ToSlash(relPath(m.root, h))),
				apply: func() error { return os.WriteFile(h, out, 0o644) },
			})
		}
	}
	// uses from other packages can't follow: the fields are unexported now
	if len(renamed) > 0 {
		err := walkModule(m.root, func(p string) error {
			if !strings.HasSuffix(p, ".go") {
				return nil
			}
			for typ, fs := range renamed {
				if filepath.Dir(p) == declDir[typ] {
					continue
				}
				src, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				for old := range fs {
					if re := regexp.MustCompile(`\.` + old + `\.(Get|Set|V)\b`); re.Match(src) {
						m.notes = append(m.notes, relPath(m.root, p)+": reads "+typ+"."+old+", which is "+fs[old]+" now and unexported: another package can't reach it; give "+typ+" a method")
						break
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return changes, nil
}

type stateNote struct{ file, text string }

// rewriteEmbedState rewrites one package's files; it returns the new sources
// by file, the renamed fields by struct, and what it left.
func rewriteEmbedState(files []string, srcs map[string][]byte) (map[string][]byte, map[string]map[string]string, []stateNote) {
	out := map[string][]byte{}
	for f, b := range srcs {
		out[f] = b
	}
	var notes []stateNote
	renamed := map[string]map[string]string{} // struct → old → new
	names := map[string]string{}              // old → new, over the package
	fset := token.NewFileSet()
	parse := func() map[string]*ast.File {
		fs := map[string]*ast.File{}
		for _, f := range files {
			af, err := parser.ParseFile(fset, f, out[f], parser.ParseComments)
			if err != nil {
				notes = append(notes, stateNote{f, ": not rewritten: " + err.Error()})
				continue
			}
			fs[f] = af
		}
		return fs
	}
	parsed := parse()
	local := map[string]map[string]bool{} // file → the names it calls the embedding package by
	for f, af := range parsed {
		local[f] = map[string]bool{}
		for _, is := range af.Imports {
			if p := strings.Trim(is.Path.Value, `"`); p == embedImportPath {
				n := "vuka"
				if is.Name != nil {
					n = is.Name.Name
				}
				local[f][n], local[f]["embed"] = true, true
			}
		}
	}
	isState := func(f string, x ast.Expr) (ast.Expr, bool) {
		ix, ok := x.(*ast.IndexExpr)
		if !ok {
			return nil, false
		}
		se, ok := ix.X.(*ast.SelectorExpr)
		if !ok || se.Sel.Name != "State" {
			return nil, false
		}
		id, ok := se.X.(*ast.Ident)
		if !ok || !local[f][id.Name] {
			return nil, false
		}
		return ix.Index, true
	}
	// pass 0: the struct fields
	var edits []stateEdit
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	for f, af := range parsed {
		ast.Inspect(af, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			taken := map[string]bool{}
			for _, fl := range st.Fields.List {
				for _, nm := range fl.Names {
					taken[nm.Name] = true
				}
			}
			for _, fl := range st.Fields.List {
				inner, ok := isState(f, fl.Type)
				if !ok {
					continue
				}
				ok = true
				for _, nm := range fl.Names {
					nn := ownName(nm.Name)
					if nn == "" || taken[nn] {
						notes = append(notes, stateNote{f, fmt.Sprintf(":%d: %s.%s stays vuka.State: %q is taken or isn't a field name; rename it by hand", fset.Position(nm.Pos()).Line, ts.Name.Name, nm.Name, ownName(nm.Name))})
						ok = false
					}
				}
				if !ok {
					continue
				}
				for _, nm := range fl.Names {
					nn := ownName(nm.Name)
					edits = append(edits, stateEdit{f, off(nm.Pos()), off(nm.End()), nn})
					if renamed[ts.Name.Name] == nil {
						renamed[ts.Name.Name] = map[string]string{}
					}
					renamed[ts.Name.Name][nm.Name] = nn
					names[nm.Name] = nn
				}
				edits = append(edits, stateEdit{f, off(fl.Type.Pos()), off(fl.Type.End()), string(out[f][off(inner.Pos()):off(inner.End())])})
			}
			return true
		})
	}
	apply := func(es []stateEdit) {
		byFile := map[string][]stateEdit{}
		for _, e := range es {
			byFile[e.file] = append(byFile[e.file], e)
		}
		for f, fe := range byFile {
			sort.Slice(fe, func(i, j int) bool { return fe[i].from > fe[j].from })
			b := append([]byte(nil), out[f]...)
			for _, e := range fe {
				b = append(b[:e.from:e.from], append([]byte(e.text), b[e.to:]...)...)
			}
			out[f] = b
		}
	}
	apply(edits)
	if len(names) == 0 {
		return out, nil, notes
	}
	// the uses, innermost first, until none is left
	for pass := 0; pass < 20; pass++ {
		fset = token.NewFileSet()
		parsed = parse()
		var es []stateEdit
		for f, af := range parsed {
			if strings.HasSuffix(af.Name.Name, "_test") {
				continue
			}
			es = append(es, stateUses(fset, af, f, out[f], names, local[f], &notes)...)
		}
		es = innermost(es)
		if len(es) == 0 {
			break
		}
		apply(es)
	}
	for f, af := range parsed {
		if strings.HasSuffix(af.Name.Name, "_test") {
			for _, l := range stateRefs(fset, af, names) {
				notes = append(notes, stateNote{f, fmt.Sprintf(":%d: an external test package can't reach the unexported state; test through the component's events", l)})
			}
		}
	}
	for f, b := range out {
		if !bytes.Equal(b, srcs[f]) {
			if fb, err := format.Source(b); err == nil {
				out[f] = fb
			}
		}
	}
	return out, renamed, notes
}

// ownName is a field's unexported name: its leading initialism lowered
// whole (ID → id, URLPath → urlPath), "" for a name no field can take.
func ownName(s string) string {
	rs := []rune(s)
	n := 0
	for n < len(rs) && unicode.IsUpper(rs[n]) {
		n++
	}
	if n == 0 {
		return ""
	}
	if n < len(rs) && n > 1 && unicode.IsLower(rs[n]) {
		n--
	}
	for i := 0; i < n; i++ {
		rs[i] = unicode.ToLower(rs[i])
	}
	out := string(rs)
	if token.IsKeyword(out) {
		return ""
	}
	return out
}

type stateEdit struct {
	file     string
	from, to int
	text     string
}

// innermost keeps the edits that contain no other: what an outer edit
// reads is rewritten first, and the next pass reaches it.
func innermost(es []stateEdit) []stateEdit {
	var out []stateEdit
	for i, a := range es {
		inner := true
		for j, b := range es {
			if i != j && a.file == b.file && a.from <= b.from && b.to <= a.to && (a.from != b.from || a.to != b.to) {
				inner = false
				break
			}
		}
		if inner {
			out = append(out, a)
		}
	}
	return out
}

// stateRefs are the lines of af that name a renamed field in a selector.
func stateRefs(fset *token.FileSet, af *ast.File, names map[string]string) []int {
	var lines []int
	ast.Inspect(af, func(n ast.Node) bool {
		if se, ok := n.(*ast.SelectorExpr); ok {
			if _, ok := names[se.Sel.Name]; ok {
				lines = append(lines, fset.Position(se.Pos()).Line)
			}
		}
		return true
	})
	return lines
}

// stateUses are the edits that rewrite af's reads and writes of the
// renamed fields: x.F.Get() → x.f, x.F.Set(v) → x.f = v, x.F.V → x.f, a
// literal's F: vuka.State[T]{V: v} → f: v.
func stateUses(fset *token.FileSet, af *ast.File, file string, src []byte, names map[string]string, local map[string]bool, notes *[]stateNote) []stateEdit {
	var es []stateEdit
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	text := func(n ast.Node) string { return string(src[off(n.Pos()):off(n.End())]) }
	field := func(x ast.Expr) (*ast.SelectorExpr, bool) {
		se, ok := x.(*ast.SelectorExpr)
		if !ok {
			return nil, false
		}
		_, ok = names[se.Sel.Name]
		return se, ok
	}
	handled := map[ast.Node]bool{}
	ast.Inspect(af, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ExprStmt:
			// x.F.Set(v) as a statement
			if c, ok := n.X.(*ast.CallExpr); ok && len(c.Args) == 1 {
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Set" {
					if f, ok := field(sel.X); ok {
						es = append(es, stateEdit{file, off(n.Pos()), off(n.End()), text(f.X) + "." + names[f.Sel.Name] + " = " + text(c.Args[0])})
						handled[c] = true
					}
				}
			}
		case *ast.CallExpr:
			if handled[n] || len(n.Args) != 0 {
				return true
			}
			// x.F.Get()
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Get" {
				if f, ok := field(sel.X); ok {
					es = append(es, stateEdit{file, off(n.Pos()), off(n.End()), text(f.X) + "." + names[f.Sel.Name]})
				}
			}
		case *ast.SelectorExpr:
			// x.F.V
			if n.Sel.Name == "V" {
				if f, ok := field(n.X); ok {
					es = append(es, stateEdit{file, off(n.Pos()), off(n.End()), text(f.X) + "." + names[f.Sel.Name]})
				}
			}
		case *ast.KeyValueExpr:
			if k, ok := n.Key.(*ast.Ident); ok {
				if nn, ok := names[k.Name]; ok {
					if lit, ok := n.Value.(*ast.CompositeLit); ok {
						if ix, ok := lit.Type.(*ast.IndexExpr); ok {
							if se, ok := ix.X.(*ast.SelectorExpr); ok && se.Sel.Name == "State" {
								v := ""
								for _, e := range lit.Elts {
									if kv, ok := e.(*ast.KeyValueExpr); ok {
										if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "V" {
											v = text(kv.Value)
										}
									}
								}
								if v == "" {
									v = "*new(" + text(ix.Index) + ")"
									if lit.Elts == nil {
										es = append(es, stateEdit{file, off(n.Pos()), off(n.End()), ""})
										*notes = append(*notes, stateNote{file, fmt.Sprintf(":%d: the empty literal of %s is removed: the zero value", fset.Position(n.Pos()).Line, k.Name)})
										return true
									}
								}
								es = append(es, stateEdit{file, off(n.Pos()), off(n.End()), nn + ": " + v})
							}
						}
					}
				}
			}
		}
		return true
	})
	return es
}

var (
	markupTail   = regexp.MustCompile(`(?is)<(script|style)\b.*?</(script|style)>`)
	blockHeading = regexp.MustCompile(`(?m)^(\s*(?:\}\s*else\s+)?(?:if|for|switch)\b)([^{}\n]*)\{`)
)

// renameMarkupReads writes the renamed state fields in a template's {…}
// expressions and block headings by their new names, leaving scripts,
// styles, text and members (x.Count) alone.
func renameMarkupReads(src []byte, names map[string]string) []byte {
	var out bytes.Buffer
	last := 0
	for _, s := range markupTail.FindAllIndex(src, -1) {
		out.Write(renameMarkupSegment(src[last:s[0]], names))
		out.Write(src[s[0]:s[1]])
		last = s[1]
	}
	out.Write(renameMarkupSegment(src[last:], names))
	return out.Bytes()
}

func renameMarkupSegment(src []byte, names map[string]string) []byte {
	// a block's opening brace is no hole: mask it while the holes are read
	src = blockHeading.ReplaceAllFunc(src, func(m []byte) []byte {
		g := blockHeading.FindSubmatch(m)
		return append(append(append([]byte(nil), g[1]...), renameStateIdents(g[2], names)...), 0x01)
	})
	var out bytes.Buffer
	for i := 0; i < len(src); {
		if src[i] != '{' {
			out.WriteByte(src[i])
			i++
			continue
		}
		j, depth := i+1, 1
		for j < len(src) && depth > 0 {
			switch src[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
			j++
		}
		if depth != 0 {
			out.Write(src[i:])
			break
		}
		out.WriteByte('{')
		out.Write(renameStateIdents(src[i+1:j-1], names))
		out.WriteByte('}')
		i = j
	}
	return bytes.ReplaceAll(out.Bytes(), []byte{0x01}, []byte{'{'})
}

// renameStateIdents renames identifiers of a Go expression that no selector
// qualifies.
func renameStateIdents(expr []byte, names map[string]string) []byte {
	var s scanner.Scanner
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(expr))
	s.Init(file, expr, nil, scanner.ScanComments)
	type rep struct {
		from, to int
		text     string
	}
	var reps []rep
	prev := token.ILLEGAL
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.IDENT && prev != token.PERIOD {
			if nn, ok := names[lit]; ok {
				o := file.Offset(pos)
				reps = append(reps, rep{o, o + len(lit), nn})
			}
		}
		prev = tok
	}
	out := append([]byte(nil), expr...)
	for k := len(reps) - 1; k >= 0; k-- {
		r := reps[k]
		out = append(out[:r.from:r.from], append([]byte(r.text), out[r.to:]...)...)
	}
	return out
}
