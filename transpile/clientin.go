package transpile

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"regexp"
	"strconv"
	"strings"
)

// Client components inside frames (client-components.md §11, step 6). A
// client component's tag in an arm or a keyed row of another's frame is
// one the browser makes itself when the row or the arm is new: its props
// reading the outer's inputs or the loop's locals are the slot's
// expressions, ["comp", {key: expression…}, [rowKey…]], the keys of the
// rows around it naming its place; the tag renders in ClientIn, which
// names its states by that place. The props the browser doesn't compute
// are the server's, the same for every row: the outer's mount carries a
// prototype of the tag with them alone (ClientProto), from which the
// browser makes an instance with the inner's own markup — its program's
// root template ("r"), written for every client component the browser
// can make.
//
//	for _, r := range Rows { <li key={r.ID}><Tag name={r.Name} tone="t"/></li> }
//	→ ["comp", {"name": [".", ["l","r#0"], "name", ""]}, [[".", ["l","r#0"], "id", 0]]]
//	  ClientIn(vkScope, 1, &Tag{Name: r.Name, Tone: "t"}, r.ID)
//	  ClientMount(…, ClientProto(1, &Tag{Tone: "t"}))

// clientFrameComp lowers client component tag el inside a frame of c, in
// env.
func (e *engine) clientFrameComp(f *fileState, c *clientComp, el *jsxElem, env *clientEnv) {
	if el.comp.clientSlot != 0 {
		return
	}
	t := e.clientCompType(f, el.comp)
	inner, _ := t.Underlying().(*types.Struct)
	var names []string
	for i := range inner.NumFields() {
		names = append(names, inner.Field(i).Name())
	}
	fail := func(at int, help, format string, args ...any) {
		if !c.reported[at] {
			c.reported[at] = true
			e.errs.add("E0373", f.at(at), format, args...).help("%s", help)
		}
	}
	fed := map[string]bool{}
	var props []string
	for _, a := range el.attrs {
		if a.kind != 'e' || a.name == "key" || c.reported[a.expr.start] {
			continue
		}
		x := e.exprAt(f, a.expr)
		if x == nil {
			continue
		}
		local := e.readsLocal(x, env)
		if a.event || a.stmts {
			if local {
				fail(a.expr.start, "pass the row's values as props the handler's component reads", "<%s %s={…}> reads the loop's values: inside a client component's for, the browser makes the tag, and a handler is the server's", el.tag, a.name)
			}
			continue
		}
		if !local && e.clientInputName(f, c, x) == "" && !e.readsState(x) {
			continue // the server's: the prototype's
		}
		i := bindName(names, a.name)
		if i < 0 {
			if local || e.clientInputName(f, c, x) != "" {
				fail(a.expr.start, "make it a prop of "+t.Obj().Name(), "<%s %s={…}> inside a client component's if or for isn't a prop: the browser makes the tag, and passes it props alone", el.tag, a.name)
			}
			continue
		}
		fv, tag := inner.Field(i), inner.Tag(i)
		ce := &clientExpr{e: e, f: f, c: c, env: env}
		if _, ok := stateOf(fv.Type()); ok {
			ce.expr(x) // the outer's state: its mount names it before the rows
			if ce.err != nil {
				e.clientRefused(f, c, ce.err)
			}
			continue
		}
		key, why := jsonKey(fv, tag)
		if why != "" {
			fail(a.expr.start, clientLadder, "<%s %s={…}>: %s.%s %s", el.tag, a.name, t.Obj().Name(), fv.Name(), why)
			continue
		}
		j := ce.expr(x)
		if why := ce.data(ce.vt(x)); why != "" && ce.err == nil {
			ce.fail(x, "%s is %s, which the browser can't pass as a prop: %s", ce.text(x), e.display(ce.vt(x)), why)
		}
		if ce.err != nil {
			e.clientRefused(f, c, ce.err)
			continue
		}
		props = append(props, jsonString(key)+":"+j)
		fed[fv.Name()] = true
		if a.bind == nil && e.readsState(x) {
			a.bind = &stateBind{start: f.orig(x.Pos()), end: f.orig(x.End()), pieces: e.gotPieces(f, x)}
		}
	}
	slot := len(c.slots)
	keys, gos := env.keys()
	c.slots = append(c.slots, `["comp",{`+strings.Join(props, ",")+`},[`+strings.Join(keys, ",")+`]]`)
	el.comp.clientSlot, el.comp.clientIn = slot+1, append([]string{}, gos...)
	if c.fed == nil {
		c.fed, c.inFrame, c.locals = map[int]map[string]bool{}, map[int]*jsxElem{}, map[string]bool{}
	}
	c.fed[slot], c.inFrame[slot] = fed, el
	c.noRootBind = "its frames hold client components of their own"
	for en := env; en != nil; en = en.parent {
		for o := range en.locals {
			c.locals[o.Name()] = true
		}
	}
}

// proto writes the prototype slot's tag gives the mount, text its Go: the
// tag with the fields the browser computes left out.
func (c *clientComp) proto(w *jsxWriter, slot int, text string, ok bool) {
	p, why := "", "its tag is too long to copy: give the values it reads names before the markup"
	if ok {
		p, why = c.protoOf(slot, text)
	}
	if why != "" {
		if w.final {
			at := 0
			if el := c.inFrame[slot]; el != nil {
				at = el.start
			}
			w.f.eng.errs.add("E0373", w.f.at(at), "a client component inside %s's if or for: the browser makes it from a prototype, and %s", c.typ, why).
				help("keep it outside the if or for, or render it from a component without @ui.Client")
		}
		return
	}
	c.protos = append(c.protos, w.f.genQual(stateGenPath(w.f.target.pkg))+"ClientProto("+strconv.Itoa(slot)+", "+p+")")
}

// protoOf is n, the Go of a tag, with the fields the browser computes left
// out; or why it can't be.
func (c *clientComp) protoOf(slot int, text string) (string, string) {
	n, err := parser.ParseExpr(text)
	if err != nil {
		return "", "its tag isn't one the browser can make"
	}
	lit, _ := n.(*ast.CompositeLit)
	if u, ok := n.(*ast.UnaryExpr); ok && u.Op == token.AND {
		lit, _ = u.X.(*ast.CompositeLit)
	}
	if lit == nil {
		return "", "its tag isn't a struct literal the browser can make (it reads ctx, or takes children it can't)"
	}
	var keep []ast.Expr
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && c.fed[slot][id.Name] {
				continue
			}
		}
		keep = append(keep, el)
	}
	lit.Elts = keep
	reads := ""
	for _, el := range keep {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			el = kv.Value
		}
		ast.Inspect(el, func(y ast.Node) bool {
			if id, ok := y.(*ast.Ident); ok && c.locals[id.Name] && reads == "" {
				reads = id.Name
			}
			return reads == ""
		})
	}
	if reads != "" {
		return "", "it reads " + reads + ", the loop's, in what the browser doesn't compute: pass it as a prop"
	}
	var b bytes.Buffer
	printer.Fprint(&b, token.NewFileSet(), n)
	return b.String(), ""
}

var (
	clientSpotLabel  = regexp.MustCompile(`^(?:\w+\.)?ClientSpot\((\d+), `)
	clientMountLabel = regexp.MustCompile(`^(?:\w+\.)?ClientMount\(`)
	clientNestLabel  = regexp.MustCompile(`\bClient(?:Child|In)\(`)
)

// rootVal is what a value of c's own markup, its Go text, is to the
// browser making an instance; "" with c.noRoot set when it can't be.
func (c *clientComp) rootVal(text, mount string, ok bool, k *int) string {
	switch {
	case !ok:
		c.noRoot = "a value of its markup is too long for the browser to take from the server: give it a name before the markup"
	case text == mount || clientMountLabel.MatchString(text):
		return `["m"]`
	case clientSpotLabel.MatchString(text):
		return `["x",` + clientSpotLabel.FindStringSubmatch(text)[1] + `]`
	case clientFrameLabel.MatchString(text):
		return `["f",` + clientFrameLabel.FindStringSubmatch(text)[1] + `]`
	case clientNestLabel.MatchString(text):
		c.noRoot = "its markup holds a client component of its own"
	case strings.Contains(text, "ClientSpot("):
		c.noRoot = "its root switches class names or merges a caller's attributes by its inputs"
	default:
		*k++
		return `["k",` + strconv.Itoa(*k-1) + `]`
	}
	return ""
}
