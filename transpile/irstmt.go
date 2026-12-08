package transpile

import (
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"slices"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Template statements of a host build (docs/ui/templates.md, "Go Statements
// in Markup"): x := expr and x = expr bind a name, and a switch picks one
// body. A binding is a let node, visible to the rest of its block as a
// loop's item is; a switch is an if chain, its tag compared with each case
// value by ==. A binding's value is computed where the statement stands, not
// where it is first read.

// stmtBlock writes a template statement: a binding, an assignment to one, or
// an increment of one.
func (w *irWriter) stmtBlock(b *irBuilder, n *jsxBlock) {
	head := n.heads[0]
	text := w.text(head)
	if w.markupFuncLet(b, head, text) {
		return
	}
	const prefix = "package p\nfunc _() {\n"
	file, err := parser.ParseFile(token.NewFileSet(), "", prefix+text+"\n}\n", 0)
	var st ast.Stmt
	if err == nil {
		if body := file.Decls[0].(*ast.FuncDecl).Body.List; len(body) == 1 {
			st = body[0]
		}
	}
	bad := func(what string) {
		w.unsupported(head.start, "a template statement, "+strings.TrimSpace(text)+",", what)
	}
	span := func(x ast.Expr) span {
		return span{head.start + int(x.Pos()) - len(prefix) - 1, head.start + int(x.End()) - len(prefix) - 1}
	}
	var name *ast.Ident
	var rhs ast.Expr
	var op token.Token
	define := false
	switch s := st.(type) {
	case *ast.AssignStmt:
		if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			bad("bind one name at a time: x := expr")
			return
		}
		name, _ = s.Lhs[0].(*ast.Ident)
		rhs, op, define = s.Rhs[0], s.Tok, s.Tok == token.DEFINE
	case *ast.IncDecStmt:
		name, _ = s.X.(*ast.Ident)
		op = token.INC
		if s.Tok == token.DEC {
			op = token.DEC
		}
	}
	if name == nil || name.Name == "_" {
		bad("compute the value in the host and read it from the state, or bind a name: x := expr")
		return
	}
	if _, fn := rhs.(*ast.FuncLit); fn {
		bad("a markup func is written in a file's own Go, which a host build doesn't run")
		return
	}
	if !define && !slices.Contains(w.loops, name.Name) {
		bad(name.Name + " is no name bound by a statement or a loop: a host build's markup writes none of the state")
		return
	}
	var x hostir.Expr
	if rhs != nil {
		o, ok := w.exprOperand(span(rhs), "a statement")
		if !ok {
			return
		}
		x = o.AsExpr()
	}
	if define {
		w.guardName(head.start, name.Name)
	}
	if op != token.DEFINE && op != token.ASSIGN {
		one := hostir.Expr{Lit: hostir.Literal(1).Lit}
		if rhs == nil {
			x = one
		}
		bin := map[token.Token]string{token.ADD_ASSIGN: "+", token.SUB_ASSIGN: "-", token.MUL_ASSIGN: "*", token.QUO_ASSIGN: "/", token.REM_ASSIGN: "%", token.INC: "+", token.DEC: "-"}[op]
		if bin == "" {
			bad("assign with =, or update with += -= *= /= %= ++ --")
			return
		}
		x = hostir.Operation(bin, hostir.Expr{P: hostir.Path{name.Name}}, x)
	}
	b.dyn(&hostir.Let{Name: name.Name, X: x, Set: !define})
	if define {
		var t *HostType
		if rhs != nil {
			t = w.exprType(rhs)
		}
		w.loops = append(w.loops, name.Name)
		w.bindType(name.Name, t)
		w.lets++
	}
}

// guardName refuses a name a statement may not take.
func (w *irWriter) guardName(off int, name string) {
	if name == hostir.CtxName {
		w.ctxDeclared(off, "a statement binding ctx")
	}
	if w.comp && name == "children" {
		w.errs.add("E0367", w.f.at(off), "a statement binding children: in a component's template, children is its content").
			Help = "name it otherwise"
	}
}

// stmtArm is one case of a switch or a match: the values it compares the
// tag with (or the conditions, with no tag), its guard, and its body.
type stmtArm struct {
	vals  []span
	wild  bool // case _: of a match
	deflt bool // default:
	guard span // start < 0: none
	body  []jsxNode
}

// switchBlock writes a switch as the if chain it means.
func (w *irWriter) switchBlock(b *irBuilder, n *jsxBlock) {
	head := n.heads[0]
	text := w.text(head)
	tag := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "switch")), "{"))
	var tagSpan *span
	if tag != "" {
		at := head.start + len("switch") + strings.Index(text[len("switch"):], tag)
		tagSpan = &span{at, at + len(tag)}
		if _, err := parser.ParseExpr(tag); err != nil {
			w.unsupported(head.start, "a switch with an init statement, "+strings.TrimSpace(text)+",", "switch on one value: switch kind {")
			return
		}
	}
	var arms []stmtArm
	for i, h := range n.heads[1:] {
		ht := w.text(h)
		a := stmtArm{guard: span{-1, -1}, body: n.cases[i]}
		if strings.HasPrefix(ht, "default") {
			a.deflt = true
		} else {
			vals, ok := w.splitList(strings.TrimSuffix(strings.TrimPrefix(ht, "case"), ":"), h.start+len("case"))
			if !ok {
				return
			}
			a.vals = vals
		}
		arms = append(arms, a)
	}
	w.lowerArms(b, tagSpan, arms)
}

// matchBlock writes a match whose patterns are literals, or _, as the if
// chain it means; a pattern taking a Result apart needs the types a host
// build lacks.
func (w *irWriter) matchBlock(b *irBuilder, n *jsxBlock) {
	m := n.m
	var arms []stmtArm
	for i, c := range m.cases {
		a := stmtArm{guard: c.guard, body: n.cases[i], deflt: c.pats == nil}
		for _, p := range c.pats {
			t := strings.TrimSpace(w.text(p))
			x, err := parser.ParseExpr(t)
			switch {
			case t == "_":
				a.wild = true
			case err == nil && isLitExpr(x):
				a.vals = append(a.vals, p)
			default:
				w.unsupported(p.start, "the pattern "+t+" of a match, which takes a Result or an enum apart,", "match literals, or write an if chain: if kind == \"a\" { … } else { … }")
				return
			}
		}
		arms = append(arms, a)
	}
	w.lowerArms(b, &m.subj, arms)
}

func isLitExpr(x ast.Expr) bool {
	_, ok := irLiteral(ast.Unparen(x))
	return ok
}

// lowerArms writes the arms as an if chain: each arm's condition is its tag
// compared with a value, or the value itself when there is no tag, and its
// guard; the first to hold renders, then the default, then nothing.
func (w *irWriter) lowerArms(b *irBuilder, tag *span, arms []stmtArm) {
	w.inCond++
	defer func() { w.inCond-- }()
	expr := func(s span, what string) (hostir.Expr, bool) {
		x, err := parser.ParseExpr(w.text(s))
		if err != nil {
			w.unfit(s.start, "E0318", "%s can't be compiled for a host build: %s is state paths and literals combined by %s", strings.TrimSpace(w.text(s)), what, exprSet)
			return hostir.Expr{}, false
		}
		w.checkImports(s, x)
		return w.irExpr(s, x, what)
	}
	var tagX *hostir.Expr
	if tag != nil {
		e, ok := expr(*tag, "a switch's tag")
		if !ok {
			return
		}
		tagX = &e
	}
	w.arms++
	w.guard++
	defer func() { w.arms--; w.guard-- }()
	type built struct {
		cond *hostir.Expr
		body hostir.Tree
	}
	var chain []built
	var def *hostir.Tree
	for _, a := range arms {
		var cond *hostir.Expr
		for _, v := range a.vals {
			c, ok := expr(v, "a case")
			if !ok {
				return
			}
			if tagX != nil {
				c = hostir.Operation("==", *tagX, c)
			}
			cond = orExpr(cond, c)
		}
		if a.guard.start >= 0 {
			g, ok := expr(a.guard, "a case's guard")
			if !ok {
				return
			}
			switch {
			case cond != nil:
				c := hostir.Operation("&&", *cond, g)
				cond = &c
			case a.wild:
				cond = &g
			}
		}
		body := &irBuilder{}
		w.nodes(body, a.body, false)
		switch {
		case a.deflt || a.wild && cond == nil:
			t := body.tree()
			def = &t
			if a.wild {
				arms = nil // what follows a catch-all is never reached
			}
		default:
			chain = append(chain, built{cond, body.tree()})
		}
		if arms == nil {
			break
		}
	}
	rest := def
	for i := len(chain) - 1; i >= 0; i-- {
		node := &hostir.If{C: hostir.Cond{X: chain[i].cond}, Then: chain[i].body, Else: rest}
		rest = &hostir.Tree{S: []string{"", ""}, D: []hostir.Node{node}}
	}
	if rest != nil {
		if len(rest.D) == 1 && len(chain) > 0 {
			b.dyn(rest.D[0])
		} else {
			b.dyn(&hostir.If{C: hostir.Cond{Op: "eq", L: &hostir.Operand{Lit: hostir.Literal(true).Lit}, R: &hostir.Operand{Lit: hostir.Literal(true).Lit}}, Then: *rest})
		}
	}
}

func orExpr(a *hostir.Expr, b hostir.Expr) *hostir.Expr {
	if a == nil {
		return &b
	}
	or := hostir.Operation("||", *a, b)
	return &or
}

// splitList splits the comma-separated expressions of text, which starts at
// off, at its top-level commas.
func (w *irWriter) splitList(text string, off int) ([]span, bool) {
	var s scanner.Scanner
	fset := token.NewFileSet()
	f := fset.AddFile("", fset.Base(), len(text))
	var scanErr bool
	s.Init(f, []byte(text), func(token.Position, string) { scanErr = true }, 0)
	var out []span
	depth, from := 0, 0
	for {
		pos, tok, _ := s.Scan()
		at := f.Offset(pos)
		switch tok {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACK, token.RBRACE:
			depth--
		case token.COMMA:
			if depth == 0 {
				out = append(out, span{off + from, off + at})
				from = at + 1
			}
		case token.EOF:
			if strings.TrimSpace(text[from:]) != "" {
				out = append(out, span{off + from, off + len(text)})
			}
			return out, !scanErr && len(out) > 0
		}
	}
}
