package transpile

import (
	"go/ast"
	"go/types"
	"sort"
	"strconv"
	"strings"
)

// Server functions (docs/rfc/client-components.md §4.1). @ui.Server on a
// package-level function keeps its body on the server and makes it a
// typed stub the markup calls from an event: the call is written as the
// function's own, type-checked by Go, and lowered to a push sent when the
// event fires; a form's action naming it posts to it before any script
// runs:
//
//	@ui.Server
//	func Rename(ctx context.Context, id int, name string, s *Store) error
//
//	onChange={Rename(ctx, o.ID, this.value)}  →  onChange={ui.JS.Push(Rename, o.ID, ui.This.Value())}
//	<form method="post" action={Rename}>       →  action={ui.ServerAction(Rename)}
//
//	func init() { ui.RegisterServer(Rename, "id", "name") }
//
// Its inputs travel as form data, by their parameters' names, so a server
// function's shape is checked here (E0390): parameters named, a context
// first if any, inputs a form carries — numbers, strings, bools, time.Time,
// what UnmarshalText reads, one struct — and a push handler's results. A
// call of one while the markup renders is E0391, as is a form posting to
// one without method="post".

// serverFn is a server function of the package: its name, its inputs'
// names, and the qualifier of the ui package its @ui.Server names.
type serverFn struct {
	name  string
	names []string
	q     string
	attr  *Attr
	f     *fileState
}

// serverAttrPkg is the ui package a's @….Server names, or nil when a is
// no @ui.Server.
func (e *engine) serverAttrPkg(f *fileState, a *Attr) *types.Package {
	q, name, ok := strings.Cut(a.Name, ".")
	if !ok || name != "Server" || a.Field || a.Param || f.ast == nil {
		return nil
	}
	pkg := e.importedAs(f, q)
	if pkg == nil || pkg.Scope().Lookup("RegisterServer") == nil {
		return nil
	}
	return pkg
}

// servers are the package's server functions by name, found once its
// files' attributes are read; their shapes are checked by serverRegs.
func (e *engine) servers() map[string]*serverFn {
	if e.serverFns != nil {
		return e.serverFns
	}
	out := map[string]*serverFn{}
	for _, f := range e.vuka {
		for _, a := range f.attrs {
			if e.serverAttrPkg(f, a) == nil {
				continue
			}
			q, _, _ := strings.Cut(a.Name, ".")
			out[a.Decl] = &serverFn{name: a.Decl, q: q + ".", attr: a, f: f}
		}
	}
	e.serverFns = out
	return out
}

// serverOf is the server function fn is, or nil.
func (e *engine) serverOf(fn *types.Func) *serverFn {
	if fn == nil || e.pkg == nil || fn.Pkg() != e.pkg || fn.Type().(*types.Signature).Recv() != nil || fn.Parent() != e.pkg.Scope() {
		return nil
	}
	return e.servers()[fn.Name()]
}

// serverFunc is the server function x names (an identifier), or nil.
func (e *engine) serverFunc(x ast.Expr) (*serverFn, *types.Func) {
	id, ok := ast.Unparen(x).(*ast.Ident)
	if !ok || e.info == nil {
		return nil, nil
	}
	fn, _ := e.info.Uses[id].(*types.Func)
	if s := e.serverOf(fn); s != nil {
		return s, fn
	}
	return nil, nil
}

// serverRegs checks f's server functions and is the registrations of the
// good ones, with the offset of the first.
func (e *engine) serverRegs(f *fileState) ([]string, int) {
	var regs []string
	first := -1
	for _, s := range e.servers() {
		if s.f != f {
			continue
		}
		if !e.checkServer(s) {
			continue
		}
		var b strings.Builder
		b.WriteString(s.q + "RegisterServer(" + s.name)
		for _, n := range s.names {
			b.WriteString(", " + strconv.Quote(n))
		}
		b.WriteString(")")
		regs = append(regs, b.String())
		if first < 0 || s.attr.start < first {
			first = s.attr.start
		}
	}
	sort.Strings(regs)
	return regs, first
}

// checkServer reports whether s has a server function's shape, reporting
// E0390 when it hasn't, and reads its inputs' names.
func (e *engine) checkServer(s *serverFn) bool {
	f, a := s.f, s.attr
	var fd *ast.FuncDecl
	for _, d := range f.ast.Decls {
		if d, ok := d.(*ast.FuncDecl); ok && d.Recv == nil && d.Name.Name == s.name {
			fd = d
		}
	}
	fail := func(format string, args ...any) bool {
		e.errs.add("E0390", a.Pos, format, args...).
			help("a server function is func %s(ctx context.Context, inputs…, deps…) (result, error): inputs are numbers, strings, bools, time.Time or one struct, deps pointers or interfaces", s.name)
		return false
	}
	if fd == nil {
		return fail("@%s is a package-level function's: %s isn't one", a.Name, a.Decl)
	}
	fn, _ := e.info.Defs[fd.Name].(*types.Func)
	if fn == nil {
		return false
	}
	sig := fn.Type().(*types.Signature)
	if sig.TypeParams().Len() > 0 {
		return fail("%s is generic: a server function is called with the inputs a form carries, which name no type", s.name)
	}
	if sig.Variadic() {
		return fail("%s is variadic: a server function takes its inputs one by one, each a form field", s.name)
	}
	errType := types.Universe.Lookup("error").Type()
	res := sig.Results()
	switch {
	case res.Len() == 0:
	case res.Len() == 1 && types.Identical(res.At(0).Type(), errType):
	case res.Len() <= 2 && (res.Len() == 1 || types.Identical(res.At(1).Type(), errType)):
		t := res.At(0).Type()
		old := f.target
		if pkg := e.importedAs(f, strings.TrimSuffix(s.q, ".")); pkg != nil && (f.target == nil || f.target.pkg != pkg) {
			f.target = &jsxTarget{path: pkg.Path(), pkg: pkg, q: s.q}
		}
		kind := e.resultKind(f, t)
		f.target = old
		if kind == "" {
			return fail("%s returns %s, which the reply can't carry: a server function returns nothing, an error, or a result — a ui.Node, a string, number, bool or time.Time, a struct, []ui.Option, ui.Commands — and maybe an error", s.name, e.display(t))
		}
	default:
		return fail("%s returns %s: a server function returns nothing, an error, or one result and maybe an error", s.name, e.display(res))
	}
	ps := sig.Params()
	form := false
	s.names = nil
	for i := 0; i < ps.Len(); i++ {
		p := ps.At(i)
		t := p.Type()
		switch {
		case isContext(t) && i == 0:
		case isContext(t):
			return fail("%s takes a context.Context after other parameters: put it first", s.name)
		case isPointerOrInterface(t):
		default:
			pname := strings.TrimSpace(p.Name() + " " + e.display(t))
			switch {
			case p.Name() == "" || p.Name() == "_":
				return fail("%s's %s parameter, %s, has no name: a server function's inputs travel as form fields named for their parameters", s.name, ordinalWord(i+1), e.display(t))
			case formStruct(t):
				if form {
					return fail("%s takes two structs: a server function takes one at most, its form", s.name)
				}
				form = true
			case scalarParam(t) || isNamed(t, "time", "Time"):
			default:
				return fail("%s's %s parameter, %s, can't come from a form: a server function's inputs are numbers, strings, bools, time.Time and one struct — put a list or a map in the struct", s.name, ordinalWord(i+1), pname)
			}
			s.names = append(s.names, p.Name())
		}
	}
	return true
}

// lowerServerAttr lowers a's call of a server function in an event, or a
// form's action naming one, reporting whether it did.
func (e *engine) lowerServerAttr(f *fileState, el *jsxElem, a *jsxAttr) bool {
	if a.kind != 'e' || a.stmts || e.info == nil {
		return false
	}
	gen := func(s string) jsxPiece { return jsxPiece{text: s, keep: span{-1, -1}} }
	keep := func(x ast.Node) jsxPiece { return jsxPiece{keep: span{f.orig(x.Pos()), f.orig(x.End())}} }
	if el.comp == nil && el.tag == "form" && a.name == "action" {
		x := e.attrExpr(f, a)
		s, _ := e.serverFunc(x)
		if s == nil {
			return false
		}
		post := false
		for _, m := range el.attrs {
			if m.name == "method" {
				post = m.kind == 's' && strings.EqualFold(m.val, "post")
			}
		}
		if !post {
			e.errs.add("E0391", f.at(a.off), "this form posts to %s, a server function, and says no method=\"post\": it would send its fields as a GET", s.name).
				help(`write <form method="post" action={%s}>`, s.name)
		}
		a.push = &stateBind{start: a.expr.start, end: a.expr.end, pieces: []jsxPiece{gen(s.q + "ServerAction("), keep(x), gen(")")}}
		f.dropEdits(a.expr, a.push.pieces)
		return true
	}
	if !e.eventCallAttr(f, el, a) {
		return false
	}
	x := e.attrExpr(f, a)
	call, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() {
		return false
	}
	_, fn := e.serverFunc(call.Fun)
	if fn == nil {
		return false
	}
	sig := fn.Type().(*types.Signature)
	q := f.target.q
	pieces := []jsxPiece{gen(q + "JS.Push("), keep(call.Fun)}
	cx := e.clientEvent(f, a)
	for _, arg := range e.pushedArgs(sig, call) {
		pieces = append(pieces, gen(", "))
		if read, attr, ok := elementRead(e, arg); ok {
			if attr != "" {
				read += "(" + strconv.Quote(attr) + ")"
			} else {
				read += "()"
			}
			pieces = append(pieces, gen(q+"This."+read))
			continue
		}
		j, ok, err := e.fireArg(f, cx, arg)
		if err != nil {
			a.fireWait = false
			e.errs.add(err.codeOr("E0373"), f.at(err.off), "%s", err.msg).help("%s", clientLadder)
			return true
		}
		if ok {
			pieces = append(pieces, gen(j))
			continue
		}
		pieces = append(pieces, keep(arg))
	}
	pieces = append(pieces, gen(")"))
	a.push = &stateBind{start: a.expr.start, end: a.expr.end, pieces: pieces}
	f.dropEdits(a.expr, pieces)
	return true
}

// checkServerCalls reports a call of a server function the markup makes
// while it renders (E0391): one in a hole or an attribute that isn't an
// event's.
func (e *engine) checkServerCalls() {
	if len(e.servers()) == 0 {
		return
	}
	for _, f := range e.vuka {
		if f.ast == nil || len(f.jsx) == 0 {
			continue
		}
		var trees, events [][2]int
		for _, t := range f.jsx {
			trees = append(trees, [2]int{t.start, t.end})
			walkNodes([]jsxNode{t.root}, func(n jsxNode) {
				if el, ok := n.(*jsxElem); ok {
					for _, a := range el.attrs {
						if a.kind == 'e' && (isEvent(a.name) || e.eventCallAttr(f, el, a)) {
							events = append(events, [2]int{a.expr.start, a.expr.end})
						}
					}
				}
			})
		}
		in := func(spans [][2]int, off int) bool {
			for _, s := range spans {
				if s[0] <= off && off < s[1] {
					return true
				}
			}
			return false
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || f.off(call.Pos()) >= f.body {
				return true
			}
			s, _ := e.serverFunc(call.Fun)
			if s == nil {
				return true
			}
			off := f.orig(call.Pos())
			if in(trees, off) && !in(events, off) {
				e.errs.add("E0391", f.at(off), "%s is a server function, called here while the markup renders: a server function runs when an event fires", s.name).
					help("call it from an event, onClick={%s(…)}, or a form's action={%s}; for a value the page shows, read it in Go and pass it in", s.name, s.name)
			}
			return true
		})
	}
}

// registerServers registers the package's server functions, each in the
// file declaring it, reporting whether it wrote any.
func (e *engine) registerServers() bool {
	wrote := false
	for _, f := range e.vuka {
		if f.ast == nil {
			continue
		}
		regs, first := e.serverRegs(f)
		if len(regs) == 0 {
			continue
		}
		f.optionsGen.gen("\nfunc init() {\n\t"+strings.Join(regs, "\n\t")+"\n}\n", first)
		f.makeTrailer(e.bare)
		wrote = true
	}
	return wrote
}
