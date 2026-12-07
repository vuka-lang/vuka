package transpile

import (
	"fmt"
	"github.com/vuka-lang/vuka/v2/diag"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"strconv"
	"strings"
)

// A Go host's template (the embed package) may call any Go package from its
// markup: its first element is a <script lang="go"> holding imports and
// nothing else,
//
//	<script lang="go">
//	import (
//		"strings"
//		wf "app/workflow"
//	)
//	</script>
//	<h1>{strings.ToUpper(Title)}</h1>
//
// and a call of an imported package's function, a constant or a variable, or
// a method or field of what a call returns, compiles to a call expression of
// the IR (hostir.FuncCall) the host runs where the template renders. The
// page's Go stays in the struct beside the host app's Go: the script has no
// package clause and declares nothing.

// HostImport is an import of a host template's script: the name its markup
// uses for the package, and the package's import path.
type HostImport struct {
	Name  string
	Path  string
	Alias string // the name as written; "" for the package's own
	// UsedOnly is set by a //vuka:used comment on the spec: the registry
	// holds only the members the markup uses, for a package too big to
	// register whole.
	UsedOnly bool
	Pos      token.Position
	Off, End int // the spec's bytes in the file
}

// HostScript is a host template's <script lang="go">.
type HostScript struct {
	Open, Close  int // the script's tags, from the start tag's < to past the end tag's >
	BodyStart    int // the Go's first byte
	BodyEnd      int // and past its last
	Imports      []HostImport
	ImportsStart int // the first import declaration's start, -1 without one
	ImportsEnd   int // past the last's end
	Errors       ErrorList
}

// ImportsOnlyScript reports whether src's first element is a
// <script lang="go"> with no package clause whose Go is imports, and
// comments, alone: a host template's imports. A script that isn't parsed
// yet (a file being typed) counts when its first token is import, or it is
// empty.
func ImportsOnlyScript(src []byte) bool {
	sb, ok, _ := scriptBlock(src)
	if !ok {
		return false
	}
	body := src[sb.OpenEnd:sb.Close]
	tok := firstGoToken(body)
	if tok != token.IMPORT && tok != token.EOF {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+string(body), parser.ImportsOnly|parser.ParseComments)
	if err != nil && f == nil {
		return true
	}
	if f != nil {
		if rest := parseRest(body); rest {
			return false
		}
	}
	return true
}

// parseRest reports whether body, an import-first script, declares more than
// imports.
func parseRest(body []byte) bool {
	f, _ := parser.ParseFile(token.NewFileSet(), "", "package p\n"+string(body), parser.SkipObjectResolution)
	if f == nil {
		return false
	}
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); !ok || g.Tok != token.IMPORT {
			return true
		}
	}
	return false
}

// firstGoToken is the first token of body that is no comment.
func firstGoToken(body []byte) token.Token {
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile("", -1, len(body)), body, func(token.Position, string) {}, 0)
	for {
		_, tok, _ := s.Scan()
		if tok == token.SEMICOLON {
			continue
		}
		return tok
	}
}

// ParseHostScript reads the first <script lang="go"> of the host template
// name, src, as a host template's: nil when it has none. Its errors are
// what a host template's script may not be: one with a package clause
// (E0395) or a declaration (E0396), or a dot or blank import (E0397).
// goHome says where the page's own Go is, "`Counter` in handlers/pages",
// for the messages that send the Go there; "" when unknown.
func ParseHostScript(name string, src []byte, goHome string) *HostScript {
	sb, ok, err := scriptBlock(src)
	if err != nil {
		err.Pos.Filename = name
		return &HostScript{Errors: ErrorList{err}, ImportsStart: -1}
	}
	if !ok {
		return nil
	}
	hs := &HostScript{Open: sb.Open, Close: sb.CloseEnd, BodyStart: sb.OpenEnd, BodyEnd: sb.Close, ImportsStart: -1}
	fail := func(off, n int, code, msg, help string) *Error {
		e := posError(src, off, n, diag.Code(code), msg, help)
		e.Pos.Filename = name
		hs.Errors = append(hs.Errors, e)
		return e
	}
	body := src[sb.OpenEnd:sb.Close]
	home := goHome
	if home == "" {
		home = "its struct, in the host app's Go"
	}
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile("", -1, len(body)), body, func(token.Position, string) {}, 0)
	for {
		pos, tok, _ := s.Scan()
		if tok == token.SEMICOLON {
			continue
		}
		if tok == token.PACKAGE {
			off := fset.Position(pos).Offset
			_, _, id := s.Scan()
			line := "package"
			if id != "" {
				line += " " + id
			}
			fail(sb.OpenEnd+off, len(line), "E0395", fmt.Sprintf("embed markup has no package: remove `%s`; this page's Go is %s", line, home),
				"a page's script holds imports alone: import \"strings\"")
			return hs
		}
		break
	}
	prefix := "package p\n"
	f, perr := parser.ParseFile(token.NewFileSet(), "", prefix+string(body), parser.ParseComments|parser.SkipObjectResolution)
	if f == nil {
		if el, ok := perr.(scanner.ErrorList); ok && len(el) > 0 {
			fail(sb.OpenEnd+max(el[0].Pos.Offset-len(prefix), 0), 1, "E0396", "the script's Go doesn't parse: "+el[0].Msg, "a page's script holds imports alone")
		}
		return hs
	}
	if el, ok := perr.(scanner.ErrorList); ok && len(el) > 0 {
		fail(sb.OpenEnd+max(el[0].Pos.Offset-len(prefix), 0), 1, "E0396", "the script's Go doesn't parse: "+el[0].Msg, "a page's script holds imports alone")
		return hs
	}
	off := func(p token.Pos) int { return sb.OpenEnd + int(p) - 1 - len(prefix) }
	seen := map[string]bool{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			what := "func " + d.Name.Name
			if d.Recv != nil {
				what = "func (" + recvText(d.Recv.List[0].Type) + ") " + d.Name.Name
			}
			fail(off(d.Pos()), int(d.Name.End()-d.Pos()), "E0396", fmt.Sprintf("embed pages keep their Go in the struct: move `%s` to %s", what, home),
				"the script holds imports alone")
		case *ast.GenDecl:
			if d.Tok != token.IMPORT {
				for _, sp := range d.Specs {
					switch sp := sp.(type) {
					case *ast.TypeSpec:
						fail(off(sp.Pos()), int(sp.End()-sp.Pos()), "E0396", fmt.Sprintf("embed pages keep their Go in the struct: move `type %s` to %s", sp.Name.Name, home), "the script holds imports alone")
					case *ast.ValueSpec:
						for _, n := range sp.Names {
							fail(off(n.Pos()), len(n.Name), "E0396", fmt.Sprintf("embed pages keep their Go in the struct: move `%s %s` to %s", d.Tok, n.Name, home), "the script holds imports alone")
						}
					}
				}
				continue
			}
			if hs.ImportsStart < 0 {
				hs.ImportsStart = off(d.Pos())
			}
			hs.ImportsEnd = off(d.End())
			for _, sp := range d.Specs {
				is := sp.(*ast.ImportSpec)
				path, _ := strconv.Unquote(is.Path.Value)
				imp := HostImport{Path: path, Off: off(is.Pos()), End: off(is.End())}
				imp.Pos = posError(src, imp.Off, 0, "", "", "").Pos
				imp.Pos.Filename = name
				if is.Name != nil {
					imp.Alias = is.Name.Name
				}
				for _, cg := range []*ast.CommentGroup{is.Doc, is.Comment} {
					if cg == nil {
						continue
					}
					for _, c := range cg.List {
						if strings.Contains(c.Text, "vuka:used") {
							imp.UsedOnly = true
						}
					}
				}
				switch imp.Alias {
				case ".":
					fail(imp.Off, imp.End-imp.Off, "E0397", fmt.Sprintf("a dot import of %q is refused in embed markup", path),
						"a dot import puts a package's names beside the page's fields, so {Name} could mean either: use the package's name, strings.ToUpper")
					continue
				case "_":
					fail(imp.Off, imp.End-imp.Off, "E0397", fmt.Sprintf("a blank import of %q is refused in embed markup", path),
						"a blank import runs a package for its init, which markup can't reach: import it in the host app's Go")
					continue
				}
				imp.Name = imp.Alias
				if imp.Name == "" {
					imp.Name = ImportName(path)
				}
				if seen[imp.Name] {
					fail(imp.Off, imp.End-imp.Off, "E0398", fmt.Sprintf("%s is imported twice", imp.Name), "give one of the imports an alias: wf \"app/workflow\"")
					continue
				}
				seen[imp.Name] = true
				hs.Imports = append(hs.Imports, imp)
			}
		}
	}
	return hs
}

// BlankHostScript is src with its host script, the first element, written
// as spaces, its lines kept: the markup alone, at the positions of the
// file.
func BlankHostScript(src []byte, hs *HostScript) []byte {
	out := []byte(string(src))
	blankBytes(out, hs.Open, hs.Close)
	return out
}

func recvText(x ast.Expr) string {
	switch x := x.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return "*" + recvText(x.X)
	}
	return "T"
}

// HostChecker type-checks the expressions of a host template that call the
// packages its script imports (toolchain/embedimports): Go's own checks of
// each call's arguments and result, and that they are data.
type HostChecker interface {
	// CheckImports reports the imports no package answers to, by import
	// path.
	CheckImports(imports map[string]string) map[string]string
	CheckExpr(c HostCheck) []HostDiag
}

// HostCheck is an expression to check: Text, the Go of a hole, a condition
// or an attribute's value, in the template Template, seeing the packages
// Imports names (name → import path) and the loops around it.
type HostCheck struct {
	Template string
	Text     string
	Imports  map[string]string
	Loops    []HostLoop
}

// HostLoop is a for _, Value := range Range around an expression, Range a
// state path.
type HostLoop struct{ Key, Value, Range string }

// HostDiag is a checker's error: where it is in the expression's text, its
// code and its message.
type HostDiag struct {
	Off, Len int
	Code     string
	Msg      string
}

// checkImports has the template's checker check x, the expression at s,
// when it calls an imported package.
func (w *irWriter) checkImports(s span, x ast.Expr) {
	if w.checker == nil || !w.importRoot(x) {
		return
	}
	text := w.text(s)
	for _, d := range w.checker.CheckExpr(HostCheck{Template: w.f.name, Text: text, Imports: w.imports, Loops: append([]HostLoop(nil), w.loopSrc...)}) {
		e := w.unfit(s.start+d.Off, diag.Code(d.Code), "%s", d.Msg)
		e.Len = d.Len
	}
}
