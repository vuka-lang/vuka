package transpile

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
)

// Derived twins (client-components.md §3). A helper registered without a
// twin, ui.RegisterHelper(F), has its twin derived from F's Go body when
// the body keeps to the client grammar: its parameters, literals and
// constants, the operators, len, string concatenation, number formatting,
// runes, if/else and returns, locals assigned once, and calls of other
// helpers. The twin is data, [params, body], the body one expression of
// the program's — an if a ["?", cond, then, else] over the statements
// after it, a local the expression it was given — so it keeps Go's
// numbers as the spots' expressions do. It travels in the programs
// calling it (their "hd"). A body that doesn't fit is E0375 at the
// construct, naming it; a twin by hand is the fix, and always wins.
//
//	func Plural(n int, word string) string {
//		if n == 1 {
//			return "1 " + word
//		}
//		return strconv.Itoa(n) + " " + word + "s"
//	}
//
//	[["0","1"],["?",["==",["l","0"],1],["+","1 ",["l","1"]],["+",["+",["+",["itoa",["l","0"]]," "],["l","1"]],"s"]]]

// derivedTwin is a helper's twin derived from its body, or why it can't be.
type derivedTwin struct {
	json     string            // [params, body]
	hand     []string          // the hand-twin helpers it calls
	derived  map[string]string // the derived ones, with theirs, by name
	err      *Error
	reported bool
	busy     bool // being derived: a call of it is recursion
}

// derive adds fn's derived twin, and those of the helpers it calls, to the
// program; false, failing the spot, when fn's body doesn't derive one.
func (ce *clientExpr) derive(call *ast.CallExpr, fn *types.Func, name string) bool {
	e := ce.e
	d := e.deriveTwin(fn, name)
	switch {
	case d.busy:
		ce.failCode("E0375", call, "%s calls itself: a derived twin has no recursion", fn.Name())
		return false
	case d.err != nil:
		if !d.reported {
			d.reported = true
			*e.errs = append(*e.errs, d.err)
		}
		ce.failCode("E0375", call, "%s has no twin by hand and its body doesn't derive one (%s:%d)", fn.Name(), filepath.Base(d.err.Pos.Filename), d.err.Pos.Line)
		return false
	}
	c := ce.c
	if c.derived == nil {
		c.derived = map[string]string{}
	}
	c.derived[name] = d.json
	for n, j := range d.derived {
		c.derived[n] = j
	}
	for _, h := range d.hand {
		if !slicesContains(c.helpers, h) {
			c.helpers = append(c.helpers, h)
		}
	}
	return true
}

func (ce *clientExpr) failCode(code string, n ast.Node, format string, args ...any) {
	if ce.err == nil {
		ce.fail(n, format, args...)
		ce.err.code = diag.Code(code)
	}
}

// deriveTwin is fn's twin, derived from its body once.
func (e *engine) deriveTwin(fn *types.Func, name string) *derivedTwin {
	if e.twins == nil {
		e.twins = map[string]*derivedTwin{}
	}
	if d := e.twins[name]; d != nil {
		return d
	}
	d := &derivedTwin{busy: true}
	e.twins[name] = d
	defer func() { d.busy = false }()
	he, f, fd := e.helperDecl(fn)
	if fd == nil || fd.Body == nil {
		d.err = &Error{Code: "E0375", Pos: e.fnPosition(fn), Msg: fmt.Sprintf("%s is registered without a twin, and its body isn't where the compiler can read it", fn.Name())}
		d.err.help("give it a twin by hand: ui.RegisterHelper(%s, `(…) => …`)", fn.Name())
		return d
	}
	tw := &twinBody{he: he, f: f, fd: fd, c: &clientComp{typ: fn.Name(), reported: map[int]bool{}}}
	d.json = tw.compile()
	if tw.why != "" || tw.ce.err != nil {
		at, why := tw.at, tw.why
		if why == "" {
			at, why = tw.ce.err.off, strings.TrimPrefix(tw.ce.err.msg, "a client component reads only its props, states and helpers; ")
		}
		d.err = &Error{Code: "E0375", Pos: f.at(at), Msg: fmt.Sprintf("%s's body doesn't derive a JavaScript twin: %s", fn.Name(), why)}
		d.err.help("give it a twin by hand: ui.RegisterHelper(%s, `(%s) => …`)", fn.Name(), strings.Join(paramNames(fd), ", "))
		d.json = ""
		return d
	}
	for _, h := range tw.c.helpers {
		if _, ok := tw.c.derived[h]; !ok {
			d.hand = append(d.hand, h)
		}
	}
	d.derived = tw.c.derived
	return d
}

func paramNames(fd *ast.FuncDecl) []string {
	var out []string
	for _, p := range fd.Type.Params.List {
		for _, n := range p.Names {
			out = append(out, n.Name)
		}
		if len(p.Names) == 0 {
			out = append(out, "_")
		}
	}
	return out
}

// fnPosition is where fn is declared, as well as it is known.
func (e *engine) fnPosition(fn *types.Func) token.Position {
	if fn.Pkg() == e.pkg {
		if f := e.fileOf(fn.Pos()); f != nil {
			return f.at(f.orig(fn.Pos()))
		}
		return e.fset.Position(fn.Pos())
	}
	if e.impFset != nil {
		return e.impFset.Position(fn.Pos())
	}
	return token.Position{}
}

// helperDecl is fn's declaration and the engine whose types read it: this
// package's own, or one over fn's package's Go files.
func (e *engine) helperDecl(fn *types.Func) (*engine, *fileState, *ast.FuncDecl) {
	if fn.Pkg() == e.pkg {
		for _, f := range e.files {
			for _, d := range f.ast.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && e.info.Defs[fd.Name] == fn {
					return e, f, fd
				}
			}
		}
		return e, nil, nil
	}
	he := e.helperEngine(fn)
	if he == nil {
		return e, nil, nil
	}
	own, _ := he.pkg.Scope().Lookup(fn.Name()).(*types.Func)
	for _, f := range he.files {
		for _, d := range f.ast.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && own != nil && he.info.Defs[fd.Name] == own {
				return he, f, fd
			}
		}
	}
	return he, nil, nil
}

// helperEngine type-checks fn's package from its Go files, for the bodies
// of its helpers: nil when they can't be read.
func (e *engine) helperEngine(fn *types.Func) *engine {
	path := fn.Pkg().Path()
	if e.helperPkgs == nil {
		e.helperPkgs = map[string]*engine{}
	}
	if he, ok := e.helperPkgs[path]; ok {
		return he
	}
	e.helperPkgs[path] = nil
	dir := e.packageDir(fn)
	ents, err := os.ReadDir(dir)
	if dir == "" || err != nil {
		return nil
	}
	if e.helpers == nil {
		e.helpers = map[string]map[string]bool{}
	}
	he := &engine{imp: e.imp, impFset: e.impFset, errs: e.errs, helpers: e.helpers, twins: e.twins, helperPkgs: e.helperPkgs, fset: token.NewFileSet()}
	var asts []*ast.File
	for _, d := range ents {
		n := d.Name()
		if d.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if ok, err := build.Default.MatchFile(dir, n); err != nil || !ok {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		p := filepath.Join(dir, n)
		f := &fileState{name: n, path: p, src: src, text: src, body: len(src), lines: newLineIndex(src), done: map[int]bool{}, eng: he}
		var errs ErrorList
		if !f.parse(he.fset, &errs) {
			continue
		}
		he.files = append(he.files, f)
		he.srcs = append(he.srcs, File{Name: n, Src: src})
		asts = append(asts, f.ast)
	}
	if len(asts) == 0 {
		return nil
	}
	he.info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Scopes: map[ast.Node]*types.Scope{}}
	conf := types.Config{Importer: e.imp, FakeImportC: true, Error: func(error) {}}
	he.pkg, _ = conf.Check(path, he.fset, asts, he.info)
	if he.pkg == nil {
		return nil
	}
	e.helperPkgs[path] = he
	return he
}

// twinBody compiles a helper's body to its twin.
type twinBody struct {
	he  *engine
	f   *fileState
	fd  *ast.FuncDecl
	c   *clientComp
	ce  *clientExpr
	why string // the construct that doesn't fit
	at  int
}

func (t *twinBody) refuse(at token.Pos, format string, args ...any) string {
	if t.why == "" && t.ce.err == nil {
		t.why, t.at = fmt.Sprintf(format, args...), t.f.orig(at)
	}
	return "null"
}

func (t *twinBody) compile() string {
	e := t.he
	t.ce = &clientExpr{e: e, f: t.f, c: t.c, env: &clientEnv{locals: map[types.Object]string{}}, defs: map[types.Object]string{}}
	fn, _ := e.info.Defs[t.fd.Name].(*types.Func)
	if fn == nil {
		return t.refuse(t.fd.Name.Pos(), "its types aren't known")
	}
	sig := fn.Type().(*types.Signature)
	switch {
	case sig.TypeParams().Len() > 0:
		return t.refuse(t.fd.Name.Pos(), "it is generic")
	case sig.Variadic():
		return t.refuse(t.fd.Name.Pos(), "it is variadic")
	case sig.Results().Len() != 1:
		return t.refuse(t.fd.Name.Pos(), "a helper returns one value")
	}
	var ps []string
	for i := range sig.Params().Len() {
		v := sig.Params().At(i)
		if why := t.ce.data(v.Type()); why != "" {
			return t.refuse(t.fd.Type.Params.Pos(), "%s takes %s, which the browser can't pass: %s", t.fd.Name.Name, e.display(v.Type()), why)
		}
		n := strconv.Itoa(i)
		t.ce.env.locals[v] = n
		ps = append(ps, jsonString(n))
	}
	if why := t.ce.data(sig.Results().At(0).Type()); why != "" {
		return t.refuse(t.fd.Type.Results.Pos(), "it returns %s, which the browser can't read: %s", e.display(sig.Results().At(0).Type()), why)
	}
	body := t.stmts(t.fd.Body.List)
	if t.why != "" || t.ce.err != nil {
		return "null"
	}
	if len(body) > 1<<16 {
		return t.refuse(t.fd.Name.Pos(), "its twin would be too large: each if copies what follows it")
	}
	return "[[" + strings.Join(ps, ",") + "]," + body + "]"
}

// stmts is the value list returns, as one expression: an if is a branch
// of the statements after it, a local the value it is given.
func (t *twinBody) stmts(list []ast.Stmt) string {
	if t.why != "" || t.ce.err != nil {
		return "null"
	}
	if len(list) == 0 {
		return t.refuse(t.fd.Body.Rbrace, "a path through it ends without a return")
	}
	ce, info := t.ce, t.he.info
	rest := list[1:]
	switch s := list[0].(type) {
	case *ast.ReturnStmt:
		if len(s.Results) != 1 {
			return t.refuse(s.Pos(), "a bare return")
		}
		return ce.expr(s.Results[0])
	case *ast.IfStmt:
		if s.Init != nil {
			return t.refuse(s.Init.Pos(), "an if's init statement: give the value a name before the if")
		}
		cond := ce.expr(s.Cond)
		then := t.stmts(slices.Concat(s.Body.List, rest))
		var els string
		switch el := s.Else.(type) {
		case nil:
			els = t.stmts(rest)
		case *ast.BlockStmt:
			els = t.stmts(slices.Concat(el.List, rest))
		default:
			els = t.stmts(slices.Concat([]ast.Stmt{el}, rest))
		}
		return `["?",` + cond + "," + then + "," + els + "]"
	case *ast.BlockStmt:
		return t.stmts(slices.Concat(s.List, rest))
	case *ast.EmptyStmt:
		return t.stmts(rest)
	case *ast.AssignStmt:
		if s.Tok != token.DEFINE || len(s.Lhs) != len(s.Rhs) {
			return t.refuse(s.Pos(), "%s is assigned again: a derived twin's parameters and locals keep the value they're given", t.ce.text(s.Lhs[0]))
		}
		for i, l := range s.Lhs {
			id, _ := l.(*ast.Ident)
			if id == nil || id.Name == "_" {
				continue
			}
			o := info.Defs[id]
			if o == nil {
				return t.refuse(id.Pos(), "%s is assigned again: a derived twin's parameters and locals keep the value they're given", id.Name)
			}
			ce.defs[o] = ce.expr(s.Rhs[i])
		}
		return t.stmts(rest)
	case *ast.DeclStmt:
		g, _ := s.Decl.(*ast.GenDecl)
		if g == nil || g.Tok == token.TYPE || g.Tok == token.IMPORT {
			return t.refuse(s.Pos(), "a type declared in it")
		}
		if g.Tok == token.VAR {
			for _, sp := range g.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, id := range vs.Names {
					o := info.Defs[id]
					if o == nil || id.Name == "_" {
						continue
					}
					switch {
					case len(vs.Values) == len(vs.Names):
						ce.defs[o] = ce.expr(vs.Values[i])
					case len(vs.Values) == 0:
						ce.defs[o] = zeroJSON(o.Type())
					default:
						return t.refuse(sp.Pos(), "a call returning several values")
					}
				}
			}
		}
		return t.stmts(rest)
	case *ast.ForStmt, *ast.RangeStmt:
		return t.refuse(s.Pos(), "a for loop: a derived twin has no loops")
	case *ast.SwitchStmt:
		return t.refuse(s.Pos(), "a switch: write it as if and else")
	case *ast.TypeSwitchStmt:
		return t.refuse(s.Pos(), "a type switch")
	case *ast.IncDecStmt:
		return t.refuse(s.Pos(), "%s is assigned again: a derived twin's parameters and locals keep the value they're given", t.ce.text(s.X))
	case *ast.ExprStmt:
		return t.refuse(s.Pos(), "a statement run for its effect: a helper is pure")
	case *ast.DeferStmt:
		return t.refuse(s.Pos(), "a defer")
	case *ast.GoStmt:
		return t.refuse(s.Pos(), "a go statement")
	case *ast.LabeledStmt:
		return t.refuse(s.Pos(), "a label")
	}
	return t.refuse(list[0].Pos(), "this statement doesn't run in the browser")
}

// checkDerivedHelpers derives the twin of each helper the package
// registers without one, so a body that doesn't fit is reported where it
// is, called or not.
func (e *engine) checkDerivedHelpers() {
	for _, f := range e.files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			reg := calledFunc(e.info, call)
			if reg == nil || reg.Name() != "RegisterHelper" || !declaresState(reg.Pkg()) {
				return true
			}
			var id *ast.Ident
			switch a := ast.Unparen(call.Args[0]).(type) {
			case *ast.Ident:
				id = a
			case *ast.SelectorExpr:
				id = a.Sel
			}
			if id == nil {
				return true
			}
			fn, _ := e.info.Uses[id].(*types.Func)
			if fn == nil || fn.Pkg() != e.pkg {
				return true
			}
			if d := e.deriveTwin(fn, e.helperName(fn)); d.err != nil && !d.reported {
				d.reported = true
				*e.errs = append(*e.errs, d.err)
			}
			return true
		})
	}
}

// slice is a list's slice, s[lo:hi]; a string's is refused: Go slices its
// UTF-8 bytes, which a browser's string doesn't hold.
func (ce *clientExpr) slice(x *ast.SliceExpr) string {
	t := ce.vt(x.X)
	switch u := deref(t).Underlying().(type) {
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			return ce.fail(x, "%s slices a string's UTF-8 bytes, which the browser's strings don't hold: slice []rune(s) and write string(…) of it", ce.text(x))
		}
	case *types.Slice, *types.Array:
		if x.Slice3 {
			return ce.fail(x, "%s: a slice with a capacity can't run in the browser", ce.text(x))
		}
		lo, hi := "0", "null"
		if x.Low != nil {
			lo = ce.expr(x.Low)
		}
		if x.High != nil {
			hi = ce.expr(x.High)
		}
		return `["slice",` + ce.expr(x.X) + `,` + lo + `,` + hi + `]`
	}
	return ce.fail(x, "%s can't run in the browser: a client component slices slices and arrays", ce.text(x))
}

// isRunes reports whether t is a []rune.
func isRunes(t types.Type) bool {
	if t == nil {
		return false
	}
	s, ok := t.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	b, ok := s.Elem().Underlying().(*types.Basic)
	return ok && b.Kind() == types.Int32
}

// ladder is what a refused spot's help suggests: a helper's twin by hand
// when the helper's body is what failed.
func (b *bindError) ladder() string {
	if b.code == "E0375" {
		return "give the helper its twin by hand, ui.RegisterHelper(F, `(…) => …`), or move the value behind a prop"
	}
	return clientLadder
}
