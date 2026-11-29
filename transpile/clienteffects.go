package transpile

import (
	"encoding/json"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Effects are assignments (client-components.md §4.2). In a client
// component's on… statements a write of a prop, or of a field of a keyed
// for frame's value over one, is the next push's optimistic effect: the
// compiler derives its path — props and fields by their JSON names, an
// item by its key as the program's lk names it — and the browser reads
// what the handler reads of the row when the event fires (uigen.Fire):
//
//	for _, l := range Lines { <li key={l.ID}>
//	  <button onClick={l.Done = true; Complete(ctx, l.ID)}>
//	→ uigen.Effects(ui.JS, "orders.vuka.html:31",
//	      ui.Prop("Lines", ui.Item("id", uigen.Fire(`[".",["l","l#1"],"id",0]`)), "done").Set(true)).
//	      Push(Complete, uigen.Fire(`[".",["l","l#1"],"id",0]`))
//
// x = v is set, x = !x toggle, x++, x--, x += n, x -= n add,
// L = append(L, v) append, L = append([]T{v}, L...) prepend, ui.Drop(r)
// and delete(M, k) remove. What can't be one soundly is E0392.

// clientCx is the client component an on… attribute's statements or call
// are in, and the frames around it (nil outside any).
type clientCx struct {
	c   *clientComp
	env *clientEnv
	a   *jsxAttr
}

// clientEvent is the client component a's event is an attribute of, once
// its markup is bound, and the frames around it.
func (e *engine) clientEvent(f *fileState, a *jsxAttr) *clientCx {
	c := f.client
	if c == nil || !c.ready || c.failed || c.events == nil {
		return nil
	}
	env, ok := c.events[a]
	if !ok {
		return nil
	}
	return &clientCx{c: c, env: env, a: a}
}

// clientWaits reports whether t is a client component's markup not bound
// yet: its events wait for the frames around them.
func (e *engine) clientWaits(f *fileState, t *jsxTree) bool {
	c := e.clientOf(f, t)
	return c != nil && !c.failed && !c.ready
}

// src is the attribute's place, as an effect names it in development.
func (cx *clientCx) src(f *fileState) string {
	p := f.at(cx.a.off)
	return filepath.Base(p.Filename) + ":" + strconv.Itoa(p.Line)
}

// fireArg is x, an argument a push sends, read when the event fires when
// it reads the program's inputs or the frames' locals: uigen.Fire of its
// expression. ok is false for an argument the server renders as it is; err
// when it reads a local the browser can't compute.
func (e *engine) fireArg(f *fileState, cx *clientCx, x ast.Expr) (string, bool, *bindError) {
	if cx == nil {
		return "", false, nil
	}
	local := e.readsLocal(x, cx.env)
	if !local && (e.clientInputName(f, cx.c, x) == "" || e.readsState(x)) {
		return "", false, nil
	}
	if tv := e.info.Types[x]; tv.Value != nil {
		return "", false, nil
	}
	nprops, nstates := len(cx.c.props), len(cx.c.states)
	ce := &clientExpr{e: e, f: f, c: cx.c, env: cx.env}
	j := ce.expr(x)
	if ce.err == nil {
		if why := ce.data(ce.vt(x)); why != "" {
			ce.fail(x, "%s is %s, which the browser can't read: %s", ce.text(x), e.display(ce.vt(x)), why)
		}
	}
	if ce.err != nil {
		cx.c.props, cx.c.states = cx.c.props[:nprops], cx.c.states[:nstates]
		if local {
			return "", false, &bindError{ce.err.off, ce.err.msg, "E0373"}
		}
		return "", false, nil
	}
	if len(cx.c.props) != nprops || len(cx.c.states) != nstates {
		f.makeTrailer(e.bare) // the program reads more inputs
	}
	return f.genQual(stateGenPath(f.target.pkg)) + "Fire(" + strconv.Quote(j) + ")", true, nil
}

// pushPieces is a push of call in a client component's statements: a
// server function's or an action prop's, its arguments element reads,
// fire-time operands or values as written; nil for another call.
func (e *engine) pushPieces(f *fileState, cx *clientCx, call *ast.CallExpr) ([]jsxPiece, *bindError) {
	gen := func(s string) jsxPiece { return jsxPiece{text: s, keep: span{-1, -1}} }
	keep := func(x ast.Node) jsxPiece { return jsxPiece{keep: span{f.orig(x.Pos()), f.orig(x.End())}} }
	var args []ast.Expr
	if _, fn := e.serverFunc(call.Fun); fn != nil {
		args = e.pushedArgs(fn.Type().(*types.Signature), call)
	} else if v, t := e.actionField(f, call); v != nil {
		if k, _ := actionType(f, t); k != "ActionOf" || len(call.Args) != 1 {
			return nil, nil
		}
		args = call.Args
	} else {
		return nil, nil
	}
	ps := []jsxPiece{gen(".Push("), keep(call.Fun)}
	for _, x := range args {
		ps = append(ps, gen(", "))
		if read, attr, ok := elementRead(e, x); ok {
			ps = append(ps, gen(f.target.q+"This."+readCall(read, attr)))
			continue
		}
		j, ok, err := e.fireArg(f, cx, x)
		if err != nil {
			return nil, err
		}
		if ok {
			ps = append(ps, gen(j))
			continue
		}
		ps = append(ps, keep(x))
	}
	return append(ps, gen(")")), nil
}

func readCall(read, attr string) string {
	if attr != "" {
		return read + "(" + strconv.Quote(attr) + ")"
	}
	return read + "()"
}

// effPath is a place in a client component's props an effect writes: the
// arguments of its ui.Prop, the keyed frame whose item it is in (item),
// and the fields after that item's step (rel).
type effPath struct {
	args []string
	item *clientFrame
	key  []string // the item's key path
	rel  []string
	list string // the program's expression of the place, when it is a list
}

// effectRoot reports whether x, a write's left side, is rooted at a prop
// or a frame's local: an effect, not a state's or the server's.
func (e *engine) effectRoot(f *fileState, cx *clientCx, x ast.Expr) bool {
	for {
		switch y := ast.Unparen(x).(type) {
		case *ast.SelectorExpr:
			if e.receiverField(f, y) != nil {
				return true
			}
			x = y.X
		case *ast.IndexExpr:
			x = y.X
		case *ast.Ident:
			return cx.env.local(e.info.Uses[y]) != ""
		default:
			return false
		}
	}
}

// effectPath is x's place in the props.
func (e *engine) effectPath(f *fileState, cx *clientCx, x ast.Expr) (*effPath, *bindError) {
	ce := &clientExpr{e: e, f: f, c: cx.c, env: cx.env}
	fail := func(n ast.Node, format string, args ...any) (*effPath, *bindError) {
		return nil, &bindError{f.orig(n.Pos()), sprintf(format, args...), "E0392"}
	}
	switch y := ast.Unparen(x).(type) {
	case *ast.Ident:
		name := cx.env.local(e.info.Uses[y])
		fr := cx.c.frameOf(name)
		if fr == nil {
			return fail(y, "%s is the loop's index: a client component's effect reaches a list's item by its key, not its place", y.Name)
		}
		return e.itemPath(f, cx, fr, y)
	case *ast.SelectorExpr:
		if v := e.receiverField(f, y); v != nil {
			s := e.info.Selections[y]
			st, _ := deref(s.Recv()).Underlying().(*types.Struct)
			_, tag := structField(st, v.Name())
			key, why := jsonKey(v, tag)
			if why != "" || len(s.Index()) > 1 {
				if why == "" {
					why = "is promoted from an embedded field"
				}
				return fail(y, "%s %s: the browser has no such prop to change", y.Sel.Name, why)
			}
			p := &effPath{args: []string{strconv.Quote(key)}}
			p.list = `["p",` + jsonString(key) + `]`
			return p, nil
		}
		p, err := e.effectPath(f, cx, y.X)
		if err != nil {
			return nil, err
		}
		v, tag := ce.field(y)
		if v == nil {
			return fail(y, "%s isn't a field the browser has", ce.text(y))
		}
		key, why := jsonKey(v, tag)
		if why != "" {
			return fail(y, "%s %s: the browser has no such field to change", ce.text(y), why)
		}
		p.args = append(p.args, strconv.Quote(key))
		if p.item != nil {
			p.rel = append(p.rel, key)
		}
		p.list = `[".",` + p.list + `,` + jsonString(key) + `,` + zeroJSON(v.Type()) + `]`
		return p, nil
	case *ast.IndexExpr:
		p, err := e.effectPath(f, cx, y.X)
		if err != nil {
			return nil, err
		}
		tv := e.info.Types[y.Index]
		if _, isMap := deref(ce.vt(y.X)).Underlying().(*types.Map); isMap {
			if tv.Value == nil || tv.Value.Kind() != constant.String {
				return fail(y.Index, "%s is computed: a client component's effect names a map's key as a constant", ce.text(y.Index))
			}
			p.args = append(p.args, strconv.Quote(constant.StringVal(tv.Value)))
			p.list = `["idx",` + p.list + `,` + constJSON(tv.Value) + `,null]`
			return p, nil
		}
		if fr := cx.c.rangedBy(p.list); fr != nil || tv.Value == nil {
			list := strings.TrimPrefix(ce.text(y.X), cx.c.recvPrefix(f))
			return fail(y, "%s reaches an item of %s by its index: a client component's effect reaches a list's item by its key, as indexes shift under pending appends and the server's own", ce.text(y), list)
		}
		i, _ := constant.Int64Val(tv.Value)
		p.args = append(p.args, strconv.FormatInt(i, 10))
		if p.item != nil {
			p.rel = append(p.rel, strconv.FormatInt(i, 10))
		}
		p.list = `["idx",` + p.list + `,` + constJSON(tv.Value) + `,null]`
		return p, nil
	}
	return fail(x, "%s isn't a prop or a field of one", ce.text(x))
}

// itemPath is the path of the item fr's value local (id) is: the path of
// the list it ranges over, then the item by its key.
func (e *engine) itemPath(f *fileState, cx *clientCx, fr *clientFrame, at ast.Node) (*effPath, *bindError) {
	fail := func(format string, args ...any) (*effPath, *bindError) {
		return nil, &bindError{f.orig(at.Pos()), sprintf(format, args...), "E0392"}
	}
	var list any
	json.Unmarshal([]byte(fr.list), &list)
	p, err := e.listPath(f, cx, list, at)
	if err != nil {
		return nil, err
	}
	key := keyFieldPath(fr.kj, fr.val)
	if key == nil {
		return fail("%s's key is computed: a client component's effect reaches an item by its key, one of its fields (key={%s.ID})", strings.TrimSuffix(fr.val, "#"+strconv.Itoa(fr.slot)), strings.TrimSuffix(fr.val, "#"+strconv.Itoa(fr.slot)))
	}
	gq := f.genQual(stateGenPath(f.target.pkg))
	fire := gq + "Fire(" + strconv.Quote(fr.kj) + ")"
	if len(key) == 1 {
		p.args = append(p.args, f.target.q+"Item("+strconv.Quote(key[0])+", "+fire+")")
	} else {
		qs := make([]string, len(key))
		for i, k := range key {
			qs[i] = strconv.Quote(k)
		}
		p.args = append(p.args, f.target.q+"ItemAt([]string{"+strings.Join(qs, ", ")+"}, "+fire+")")
	}
	p.item, p.key, p.rel = fr, key, nil
	p.list = `["l",` + jsonString(fr.val) + `]`
	return p, nil
}

// listPath is the path of a frame's list, its program expression x.
func (e *engine) listPath(f *fileState, cx *clientCx, x any, at ast.Node) (*effPath, *bindError) {
	fail := func(format string, args ...any) (*effPath, *bindError) {
		return nil, &bindError{f.orig(at.Pos()), sprintf(format, args...), "E0392"}
	}
	a, _ := x.([]any)
	switch {
	case len(a) == 2 && a[0] == "p":
		k, _ := a[1].(string)
		return &effPath{args: []string{strconv.Quote(k)}}, nil
	case len(a) == 4 && a[0] == ".":
		p, err := e.listPath(f, cx, a[1], at)
		if err != nil {
			return nil, err
		}
		k, _ := a[2].(string)
		p.args = append(p.args, strconv.Quote(k))
		return p, nil
	case len(a) == 2 && a[0] == "l":
		n, _ := a[1].(string)
		if fr := cx.c.frameOf(n); fr != nil {
			return e.itemPath(f, cx, fr, at)
		}
	case len(a) > 0 && a[0] == "st":
		return nil, &bindError{f.orig(at.Pos()), "a write through a for over a state: the list is the browser's, neither a state's write nor a prop's effect; range over the prop, or write the state", "E0150"}
	}
	return fail("the list this item is of is computed: a client component's effect reaches an item of a prop's list, or of a field of one, by its key")
}

// frameOf is the for frame whose value local is named n.
func (c *clientComp) frameOf(n string) *clientFrame {
	if n == "" {
		return nil
	}
	for _, fr := range c.frames {
		if fr.loop && fr.val == n {
			return fr
		}
	}
	return nil
}

// rangedBy is the keyed for frame ranging over the list whose program
// expression is list, or nil.
func (c *clientComp) rangedBy(list string) *clientFrame {
	for _, fr := range c.frames {
		if fr.loop && fr.list == list {
			return fr
		}
	}
	return nil
}

func (c *clientComp) recvPrefix(f *fileState) string { return f.html.recv + "." }

// keyFieldPath is the field path of value local val that key expression
// kj reads, or nil when it reads anything else.
func keyFieldPath(kj, val string) []string {
	var x any
	if json.Unmarshal([]byte(kj), &x) != nil {
		return nil
	}
	var path []string
	for {
		a, ok := x.([]any)
		if !ok {
			return nil
		}
		if len(a) == 2 && a[0] == "l" && a[1] == val {
			break
		}
		k, ok := "", false
		if len(a) == 4 && a[0] == "." {
			k, ok = a[2].(string)
		}
		if !ok {
			return nil
		}
		path, x = append([]string{k}, path...), a[1]
	}
	if len(path) == 0 {
		return nil
	}
	return path
}

// effect is an effect step's Go, a ui.Effect, and what the next push must
// send (an appended item's key), "" for nothing.
type effect struct {
	src   string
	needs string
	at    ast.Node
}

// effectStep is st, a statement of a client component's on… attribute, as
// an effect when it writes a prop: handled false when it writes something
// else.
func (e *engine) effectStep(f *fileState, cx *clientCx, st ast.Stmt) (writeStep, bool, *bindError) {
	q, gq := f.target.q, f.genQual(stateGenPath(f.target.pkg))
	ce := &clientExpr{e: e, f: f, c: cx.c, env: cx.env}
	text := func(n ast.Node) string { return strings.TrimPrefix(ce.text(n), "") }
	fail := func(n ast.Node, format string, args ...any) (writeStep, bool, *bindError) {
		return writeStep{}, true, &bindError{f.orig(n.Pos()), sprintf(format, args...), "E0392"}
	}
	step := func(lhs ast.Expr, p *effPath, call string, needs string) (writeStep, bool, *bindError) {
		return writeStep{op: "Effect", lhs: lhs, fx: &effect{src: q + "Prop(" + strings.Join(p.args, ", ") + ")" + call, needs: needs, at: lhs}}, true, nil
	}
	path := func(lhs ast.Expr) (*effPath, *bindError) {
		p, err := e.effectPath(f, cx, lhs)
		if err != nil {
			return nil, err
		}
		if p.item != nil && prefixOf(p.rel, p.key) {
			what := "the item whole"
			if len(p.rel) > 0 {
				what = "its key"
			}
			return nil, &bindError{f.orig(lhs.Pos()), sprintf("%s writes %s: the item would lose the key the pending layer and the server know it by; write its other fields one by one", text(lhs), what), "E0392"}
		}
		return p, nil
	}
	switch st := st.(type) {
	case *ast.IncDecStmt:
		if !e.effectRoot(f, cx, st.X) {
			return writeStep{}, false, nil
		}
		if !isNumeric(ce.vt(st.X)) {
			return fail(st, "%s%s needs a number; %s is %s", text(st.X), st.Tok, text(st.X), e.display(ce.vt(st.X)))
		}
		p, err := path(st.X)
		if err != nil {
			return writeStep{}, true, err
		}
		n := "1"
		if st.Tok == token.DEC {
			n = "-1"
		}
		return step(st.X, p, ".Add("+n+")", "")
	case *ast.ExprStmt:
		call, _ := st.X.(*ast.CallExpr)
		if call == nil || len(call.Args) == 0 {
			return writeStep{}, false, nil
		}
		if fn := calledFunc(e.info, call); fn != nil && fn.Name() == "Drop" && fn.Pkg() == f.target.pkg {
			if !e.effectRoot(f, cx, call.Args[0]) {
				return fail(call, "%s drops what isn't a prop or an item of one: ui.Drop takes a keyed range's value over a prop, ui.Drop(r)", text(call))
			}
			p, err := e.effectPath(f, cx, call.Args[0])
			if err != nil {
				return writeStep{}, true, err
			}
			return step(call.Args[0], p, ".Remove()", "")
		}
		if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && id.Name == "delete" && len(call.Args) == 2 {
			if _, b := e.info.Uses[id].(*types.Builtin); b && e.effectRoot(f, cx, call.Args[0]) {
				p, err := e.effectPath(f, cx, &ast.IndexExpr{X: call.Args[0], Lbrack: call.Args[0].End(), Index: call.Args[1], Rbrack: call.Args[1].End()})
				if err != nil {
					return writeStep{}, true, err
				}
				return step(call.Args[0], p, ".Remove()", "")
			}
		}
		return writeStep{}, false, nil
	case *ast.AssignStmt:
		if len(st.Lhs) != 1 || len(st.Rhs) != 1 || !e.effectRoot(f, cx, st.Lhs[0]) {
			return writeStep{}, false, nil
		}
		lhs, rhs := st.Lhs[0], ast.Unparen(st.Rhs[0])
		lt := ce.vt(lhs)
		switch st.Tok {
		case token.ADD_ASSIGN, token.SUB_ASSIGN:
			if !isNumeric(lt) {
				return fail(st, "%s %s …: an effect's += and -= add to a number; %s is %s", text(lhs), st.Tok, text(lhs), e.display(lt))
			}
			p, err := path(lhs)
			if err != nil {
				return writeStep{}, true, err
			}
			if tv := e.info.Types[rhs]; tv.Value != nil {
				v := tv.Value
				if st.Tok == token.SUB_ASSIGN {
					v = constant.UnaryOp(token.SUB, v, 0)
				}
				return step(lhs, p, ".Add("+constJSON(v)+")", "")
			}
			j := ce.expr(rhs)
			if ce.err != nil {
				return writeStep{}, true, &bindError{ce.err.off, ce.err.msg + ": an effect's value is a constant, an element read or what the program computes", "E0372"}
			}
			if st.Tok == token.SUB_ASSIGN {
				j = `["neg",` + j + `]`
			}
			return writeStep{op: "Effect", lhs: lhs, fx: &effect{src: gq + "Add(" + q + "Prop(" + strings.Join(p.args, ", ") + "), " + gq + "Fire(" + strconv.Quote(j) + "))", at: lhs}}, true, nil
		case token.ASSIGN:
		default:
			return fail(st, "%s %s …: an effect is =, ++, --, += or -=, which the browser replays over the server's newer props; compute it on the server", text(lhs), st.Tok)
		}
		if u, ok := rhs.(*ast.UnaryExpr); ok && u.Op == token.NOT && types.ExprString(ast.Unparen(u.X)) == types.ExprString(lhs) {
			if !isBool(lt) {
				return fail(st, "%s = !%s needs a bool; %s is %s", text(lhs), text(lhs), text(lhs), e.display(lt))
			}
			p, err := path(lhs)
			if err != nil {
				return writeStep{}, true, err
			}
			return step(lhs, p, ".Toggle()", "")
		}
		if call, ok := rhs.(*ast.CallExpr); ok {
			if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && id.Name == "append" {
				if _, b := e.info.Uses[id].(*types.Builtin); b {
					return e.appendStep(f, cx, st, lhs, call)
				}
			}
			if fn := calledFunc(e.info, call); fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "slices" && fn.Name() == "DeleteFunc" {
				return fail(call, "%s: an effect removes an item by its key with ui.Drop, ui.Drop(r) for r the range's value; slices.DeleteFunc runs on the server", text(call))
			}
		}
		p, err := path(lhs)
		if err != nil {
			return writeStep{}, true, err
		}
		if reads := types.ExprString(lhs); exprMentions(rhs, reads) {
			return fail(rhs, "%s reads %s, the place it writes: the pending layer replays an effect over the server's newer props, where a value computed from the old one is stale; write %s += … or %s = !%s, or compute it on the server", text(rhs), text(lhs), text(lhs), text(lhs), text(lhs))
		}
		v, err := e.effectValue(f, cx, rhs)
		if err != nil {
			return writeStep{}, true, err
		}
		return step(lhs, p, ".Set("+v+")", "")
	}
	return writeStep{}, false, nil
}

// appendStep is L = append(L, v) or L = append([]T{v}, L...): an append
// or a prepend. An item into a list a keyed range ranges over sets its key
// and the push after it sends that key: the row the browser shows keeps
// the identity the server will give it.
func (e *engine) appendStep(f *fileState, cx *clientCx, st *ast.AssignStmt, lhs ast.Expr, call *ast.CallExpr) (writeStep, bool, *bindError) {
	q := f.target.q
	ce := &clientExpr{e: e, f: f, c: cx.c, env: cx.env}
	lt := types.ExprString(lhs)
	fail := func(n ast.Node, format string, args ...any) (writeStep, bool, *bindError) {
		return writeStep{}, true, &bindError{f.orig(n.Pos()), sprintf(format, args...), "E0392"}
	}
	var item ast.Expr
	op := ".Append("
	switch {
	case !call.Ellipsis.IsValid() && len(call.Args) == 2 && types.ExprString(call.Args[0]) == lt:
		item = call.Args[1]
	case call.Ellipsis.IsValid() && len(call.Args) == 2 && types.ExprString(call.Args[1]) == lt:
		if cl, ok := ast.Unparen(call.Args[0]).(*ast.CompositeLit); ok && len(cl.Elts) == 1 {
			item, op = cl.Elts[0], ".Prepend("
		}
	}
	if item == nil {
		return fail(call, "%s: an effect appends one item to the list it writes, %s = append(%s, v), or prepends one, %s = append([]T{v}, %s...)", ce.text(call), ce.text(lhs), ce.text(lhs), ce.text(lhs), ce.text(lhs))
	}
	p, err := e.effectPath(f, cx, lhs)
	if err != nil {
		return writeStep{}, true, err
	}
	needs := ""
	if fr := cx.c.rangedBy(p.list); fr != nil {
		key := keyFieldPath(fr.kj, fr.val)
		kx := fieldIn(e, item, key)
		if kx == nil {
			return fail(item, "%s goes into %s, which a keyed range shows: the new item needs its key now, before the server gives one, or two pending items collide and a click on one sends no id; set %s from what the event knows (this.value, a prop) and pass it to the call, or leave the item to the server's answer", ce.text(item), ce.text(lhs), strings.Join(key, "."))
		}
		needs = types.ExprString(kx)
	}
	v, err := e.effectValue(f, cx, item)
	if err != nil {
		return writeStep{}, true, err
	}
	_ = q
	return writeStep{op: "Effect", lhs: lhs, fx: &effect{src: f.target.q + "Prop(" + strings.Join(p.args, ", ") + ")" + op + v + ")", needs: needs, at: item}}, true, nil
}

// fieldIn is the value composite literal x gives the field at path (JSON
// names), or nil when it gives none.
func fieldIn(e *engine, x ast.Expr, path []string) ast.Expr {
	for _, k := range path {
		cl, ok := ast.Unparen(x).(*ast.CompositeLit)
		if !ok {
			return nil
		}
		st, _ := deref(e.info.TypeOf(cl)).Underlying().(*types.Struct)
		var next ast.Expr
		for _, el := range cl.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			id, _ := kv.Key.(*ast.Ident)
			if !ok || id == nil {
				continue
			}
			fl, tag := structField(st, id.Name)
			if fl == nil {
				continue
			}
			if j, why := jsonKey(fl, tag); why == "" && j == k {
				next = kv.Value
			}
		}
		if next == nil {
			return nil
		}
		x = next
	}
	return x
}

// effectValue is the Go of a value an effect carries: a constant as
// written, an element read, a struct literal as the object its JSON is,
// or what the program computes, read when the event fires.
func (e *engine) effectValue(f *fileState, cx *clientCx, x ast.Expr) (string, *bindError) {
	x = ast.Unparen(x)
	if tv := e.info.Types[x]; tv.Value != nil {
		return types.ExprString(x), nil
	}
	if read, attr, ok := elementRead(e, x); ok {
		return f.target.q + "This." + readCall(read, attr), nil
	}
	if cl, ok := x.(*ast.CompositeLit); ok {
		if st, ok := deref(e.info.TypeOf(cl)).Underlying().(*types.Struct); ok {
			given := map[string]ast.Expr{}
			for _, el := range cl.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				id, _ := kv.Key.(*ast.Ident)
				if !ok || id == nil {
					return "", &bindError{f.orig(el.Pos()), "an effect's struct names its fields: Tag{Name: this.value}", "E0392"}
				}
				given[id.Name] = kv.Value
			}
			var keys []string
			vals := map[string]string{}
			for i := range st.NumFields() {
				fl := st.Field(i)
				k, why := jsonKey(fl, st.Tag(i))
				if why != "" {
					continue
				}
				gx, ok := given[fl.Name()]
				if !ok {
					if strings.Contains(reflectTag(st.Tag(i)).get("json"), "omitempty") {
						continue
					}
					vals[k] = goZero(fl.Type())
				} else {
					v, err := e.effectValue(f, cx, gx)
					if err != nil {
						return "", err
					}
					vals[k] = v
				}
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, len(keys))
			for i, k := range keys {
				parts[i] = strconv.Quote(k) + ": " + vals[k]
			}
			return "map[string]any{" + strings.Join(parts, ", ") + "}", nil
		}
	}
	ce := &clientExpr{e: e, f: f, c: cx.c, env: cx.env}
	nprops, nstates := len(cx.c.props), len(cx.c.states)
	j := ce.expr(x)
	if ce.err == nil {
		if why := ce.data(ce.vt(x)); why != "" {
			ce.fail(x, "%s is %s, which the browser can't read: %s", ce.text(x), e.display(ce.vt(x)), why)
		}
	}
	if ce.err != nil {
		cx.c.props, cx.c.states = cx.c.props[:nprops], cx.c.states[:nstates]
		return "", &bindError{ce.err.off, ce.err.msg + ": an effect's value is a constant, an element read or what the program computes, read when the event fires", "E0372"}
	}
	if len(cx.c.props) != nprops || len(cx.c.states) != nstates {
		f.makeTrailer(e.bare)
	}
	return f.genQual(stateGenPath(f.target.pkg)) + "Fire(" + strconv.Quote(j) + ")", nil
}

// goZero is the Go of the value t's JSON is when Go writes its zero.
func goZero(t types.Type) string {
	if b, ok := t.Underlying().(*types.Basic); ok {
		switch {
		case b.Info()&types.IsBoolean != 0:
			return "false"
		case b.Info()&types.IsNumeric != 0:
			return "0"
		case b.Info()&types.IsString != 0:
			return `""`
		}
	}
	if st, ok := t.Underlying().(*types.Struct); ok {
		var parts []string
		for i := range st.NumFields() {
			k, why := jsonKey(st.Field(i), st.Tag(i))
			if why != "" || strings.Contains(reflectTag(st.Tag(i)).get("json"), "omitempty") {
				continue
			}
			parts = append(parts, strconv.Quote(k)+": "+goZero(st.Field(i).Type()))
		}
		sort.Strings(parts)
		return "map[string]any{" + strings.Join(parts, ", ") + "}"
	}
	return "nil"
}

// exprMentions reports whether x holds an expression written as s.
func exprMentions(x ast.Node, s string) bool {
	found := false
	ast.Inspect(x, func(n ast.Node) bool {
		if y, ok := n.(ast.Expr); ok && types.ExprString(y) == s {
			found = true
		}
		return !found
	})
	return found
}

// prefixOf reports whether a is a prefix of b.
func prefixOf(a, b []string) bool {
	if len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// checkEffects checks a client component's statements' effects: each is
// followed by a push, and an appended item's key is what that push sends.
func (e *engine) checkEffects(f *fileState, steps []writeStep) *bindError {
	for i, s := range steps {
		if s.op != "Effect" {
			continue
		}
		var push *writeStep
		for j := i + 1; j < len(steps); j++ {
			if steps[j].op == "Push" {
				push = &steps[j]
				break
			}
		}
		lhs := srcText(f, s.lhs)
		if cut, ok := strings.CutPrefix(lhs, f.html.recv+"."); ok {
			lhs = cut
		}
		if push == nil {
			return &bindError{f.orig(s.lhs.Pos()), sprintf("%s is a prop, the server's: a write of it predicts a push, and none follows", lhs), "E0392"}
		}
		if s.fx.needs != "" && !callSends(push.call, s.fx.needs) {
			return &bindError{f.orig(s.fx.at.Pos()), sprintf("the item appended to %s takes its key from %s, and %s doesn't send it: the server would give the row another key than the one the browser shows it by", lhs, s.fx.needs, srcText(f, push.call)), "E0392"}
		}
	}
	return nil
}

// callSends reports whether call passes an argument written as s.
func callSends(call *ast.CallExpr, s string) bool {
	if call == nil {
		return false
	}
	for _, a := range call.Args {
		if types.ExprString(a) == s {
			return true
		}
	}
	return false
}

// fireRest lowers what is left of a's event inside a client component's
// frame once its calls are lowered: a hand-written chain reading the
// loop's values reads them when the event fires where it passes one as an
// argument of type any — Push's arguments, ui.Item's value, an effect's
// Set — and is refused (E0373) where it reads one otherwise: the handler
// is rendered once, into the mount.
func (e *engine) fireRest(f *fileState, a *jsxAttr) {
	a.fireWait = false
	cx := e.clientEvent(f, a)
	if cx == nil || cx.env == nil || a.push != nil || a.bind != nil || a.write != nil {
		return
	}
	x := e.exprAt(f, a.expr)
	if x == nil || !e.readsLocal(x, cx.env) {
		return
	}
	refuse := func(off int, format string, args ...any) {
		if !cx.c.reported[off] {
			cx.c.reported[off] = true
			e.errs.add("E0373", f.at(off), format, args...).help("pass it to a server function's call, Rename(ctx, r.ID), or to ui.JS…Push(fn, r.ID) and ui.Item, which read it when the event fires")
		}
	}
	type swap struct {
		x    ast.Expr
		text string
	}
	var swaps []swap
	var bad ast.Node
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		if bad != nil || n == nil {
			return
		}
		if call, ok := n.(*ast.CallExpr); ok {
			sig, _ := e.info.TypeOf(call.Fun).(*types.Signature)
			walk(call.Fun)
			for i, arg := range call.Args {
				if !e.readsLocal(arg, cx.env) {
					continue
				}
				if sig != nil && anyParam(sig, i) {
					j, ok, err := e.fireArg(f, cx, arg)
					if err == nil && ok {
						swaps = append(swaps, swap{arg, j})
						continue
					}
				}
				walk(arg)
			}
			return
		}
		if id, ok := n.(*ast.Ident); ok && cx.env.local(e.info.Uses[id]) != "" {
			bad = id
			return
		}
		ast.Inspect(n, func(m ast.Node) bool {
			if m == n || m == nil {
				return m == n
			}
			walk(m)
			return false
		})
	}
	walk(x)
	if bad != nil {
		refuse(f.orig(bad.Pos()), "%s reads the loop's values: a handler inside a client component's for is rendered once, into the mount", a.name)
		return
	}
	gen := func(s string) jsxPiece { return jsxPiece{text: s, keep: span{-1, -1}} }
	at := f.orig(x.Pos())
	var ps []jsxPiece
	for _, s := range swaps {
		ps = append(ps, jsxPiece{keep: span{at, f.orig(s.x.Pos())}}, gen(s.text))
		at = f.orig(s.x.End())
	}
	ps = append(ps, jsxPiece{keep: span{at, f.orig(x.End())}})
	a.bind = &stateBind{start: a.expr.start, end: a.expr.end, pieces: ps}
	f.dropEdits(a.expr, ps)
	e.progress = true
}

// anyParam reports whether sig's i-th parameter is an interface: an
// argument a value read when the event fires can stand for.
func anyParam(sig *types.Signature, i int) bool {
	ps := sig.Params()
	var t types.Type
	switch {
	case sig.Variadic() && i >= ps.Len()-1:
		t = ps.At(ps.Len() - 1).Type().(*types.Slice).Elem()
	case i < ps.Len():
		t = ps.At(i).Type()
	default:
		return false
	}
	return types.IsInterface(t)
}

// checkPropPaths checks each ui.Prop path an event's chain writes against
// the props of the client component it changes (E0392): the one around
// the element, or the client component tag ui.JS.On(ui.Ref(…)) names. Its
// steps are JSON names, so a Go name where the JSON's differs (ID for
// json:"id") would reach nothing and change nothing, silently.
func (e *engine) checkPropPaths() {
	for _, f := range e.vuka {
		if f.html == nil || f.target == nil || f.target.pkg == nil || f.ast == nil {
			continue
		}
		prop, _ := f.target.pkg.Scope().Lookup("Prop").(*types.Func)
		if prop == nil {
			continue
		}
		var events []span
		refs := map[string]*jsxElem{}
		for _, t := range f.jsx {
			walkNodes([]jsxNode{t.root}, func(n jsxNode) {
				el, ok := n.(*jsxElem)
				if !ok {
					return
				}
				for _, a := range el.attrs {
					if a.kind == 'e' && (a.event || isEvent(a.name)) {
						events = append(events, a.expr)
					}
					if a.name == "ref" && a.kind == 's' && el.comp != nil {
						refs[a.val] = el
					}
				}
			})
		}
		in := func(off int) bool {
			for _, s := range events {
				if off >= s.start && off < s.end {
					return true
				}
			}
			return false
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || calledFunc(e.info, call) != prop || !in(f.orig(call.Pos())) {
				return true
			}
			if t := e.propTarget(f, call, refs); t != nil {
				e.checkPropPath(f, call, t)
			}
			return true
		})
	}
}

// propTarget is the client component a ui.Prop's effect changes: the tag
// a ui.JS.On(ui.Ref(name)) chain names, else the markup's own; nil when
// the compiler can't see which.
func (e *engine) propTarget(f *fileState, call *ast.CallExpr, refs map[string]*jsxElem) types.Type {
	var x ast.Node = call
	for p := f.parents[x]; p != nil; x, p = p, f.parents[p] {
		outer, ok := p.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, ok := ast.Unparen(outer.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Optimistic" {
			continue
		}
		if !isTargetNamed(f, e.info.TypeOf(sel.X), "CommandsOn") {
			break
		}
		for y := ast.Expr(sel.X); y != nil; {
			c, ok := ast.Unparen(y).(*ast.CallExpr)
			if !ok {
				return nil
			}
			s, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
			if !ok {
				return nil
			}
			if s.Sel.Name == "On" && len(c.Args) == 1 {
				ref, ok := ast.Unparen(c.Args[0]).(*ast.CallExpr)
				if !ok || len(ref.Args) != 1 {
					return nil
				}
				if fn := calledFunc(e.info, ref); fn == nil || fn.Name() != "Ref" {
					return nil
				}
				tv := e.info.Types[ref.Args[0]]
				if tv.Value == nil || tv.Value.Kind() != constant.String {
					return nil
				}
				el := refs[constant.StringVal(tv.Value)]
				if el == nil {
					return nil
				}
				if n := e.clientCompType(f, el.comp); n != nil {
					return n
				}
				return nil
			}
			y = s.X
		}
		return nil
	}
	if f.client == nil || f.client.failed || f.client.root == nil {
		return nil
	}
	off := f.orig(call.Pos())
	if off < f.client.root.start || off >= f.client.root.end {
		return nil
	}
	if o, ok := e.pkg.Scope().Lookup(f.html.recvType).(*types.TypeName); ok {
		return o.Type()
	}
	return nil
}

// checkPropPath checks call, a ui.Prop, against t's props.
func (e *engine) checkPropPath(f *fileState, call *ast.CallExpr, t types.Type) {
	report := func(n ast.Node, format string, args ...any) {
		e.errs.add("E0392", f.at(f.orig(n.Pos())), format, args...).
			help("a path's steps are JSON names, as encoding/json writes the props: a prop's, then its fields'")
	}
	field := func(at ast.Node, cur types.Type, name, what string) types.Type {
		st, ok := deref(cur).Underlying().(*types.Struct)
		if !ok {
			if m, ok := deref(cur).Underlying().(*types.Map); ok {
				return m.Elem()
			}
			report(at, "ui.Prop's %q steps into %s, %s, which has no fields", name, what, e.display(cur))
			return nil
		}
		var names []string
		for i := range st.NumFields() {
			fl := st.Field(i)
			if isFallthrough(fl.Type()) {
				continue
			}
			k, why := jsonKey(fl, st.Tag(i))
			if why != "" {
				continue
			}
			if k == name {
				return fl.Type()
			}
			names = append(names, k)
		}
		msg := sprintf("ui.Prop's %q: %s has no %s of that JSON name, so the effect would change nothing", name, e.display(cur), what)
		if s := closestName(name, names); s != "" {
			msg += sprintf("; did you mean %q?", s)
		} else if len(names) > 0 {
			msg += "; its " + what + "s are " + strings.Join(quoteAll(names), ", ")
		}
		e.errs.add("E0392", f.at(f.orig(at.Pos())), "%s", msg).
			help("a path's steps are JSON names, as encoding/json writes the props: a prop's, then its fields'")
		return nil
	}
	elem := func(at ast.Node, cur types.Type, step string) types.Type {
		switch u := deref(cur).Underlying().(type) {
		case *types.Slice:
			return u.Elem()
		case *types.Array:
			return u.Elem()
		}
		report(at, "ui.Prop's %s steps into a list's item, and %s is %s", step, "the path there", e.display(cur))
		return nil
	}
	if len(call.Args) == 0 {
		return
	}
	str := func(x ast.Expr) (string, bool) {
		tv := e.info.Types[x]
		if tv.Value == nil || tv.Value.Kind() != constant.String {
			return "", false
		}
		return constant.StringVal(tv.Value), true
	}
	name, ok := str(call.Args[0])
	if !ok {
		return
	}
	cur := field(call.Args[0], t, name, "prop")
	for _, a := range call.Args[1:] {
		if cur == nil {
			return
		}
		if s, ok := str(a); ok {
			cur = field(a, cur, s, "field")
			continue
		}
		if tv := e.info.Types[a]; tv.Value != nil && tv.Value.Kind() == constant.Int {
			cur = elem(a, cur, "index")
			continue
		}
		ic, ok := ast.Unparen(a).(*ast.CallExpr)
		fn := (*types.Func)(nil)
		if ok {
			fn = calledFunc(e.info, ic)
		}
		if fn == nil || fn.Pkg() != f.target.pkg || len(ic.Args) != 2 || fn.Name() != "Item" && fn.Name() != "ItemAt" {
			return
		}
		it := elem(a, cur, fn.Name())
		if it == nil {
			return
		}
		var path []ast.Expr
		if fn.Name() == "Item" {
			path = []ast.Expr{ic.Args[0]}
		} else if cl, ok := ast.Unparen(ic.Args[0]).(*ast.CompositeLit); ok {
			path = cl.Elts
		}
		k := it
		for _, p := range path {
			s, ok := str(p)
			if !ok || k == nil {
				break
			}
			k = field(p, k, s, "field")
		}
		cur = it
	}
	if cur == nil {
		return
	}
	if sel, ok := f.parents[call].(*ast.SelectorExpr); ok {
		switch op := sel.Sel.Name; {
		case op == "Toggle" && !isBool(cur), op == "Add" && !isNumeric(cur):
			report(sel.Sel, "ui.Prop(…).%s on %s: the effect would change nothing", op, e.display(cur))
		case op == "Append" || op == "Prepend":
			elem(sel.Sel, cur, op)
		}
	}
}

// effectHelp is E0392's help for a write an effect can't be.
const effectHelp = "an effect is a prop's write before the push it predicts — x = v, x = !x, x++, x += n, L = append(L, v), ui.Drop(r) — reaching a list's item by its key; make it a ui.State to change it in the browser alone, or change it in a server function (onClick={func() { … }} is server code, which changes the server's copy)"
