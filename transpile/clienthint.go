package transpile

import (
	"go/ast"
	"go/types"
	"regexp"
	"strconv"
)

// The client tier's discovery (client-components.md §3). A .vuka.html
// component without @ui.Client whose markup the client lowering would
// take as it is gets a hint (Output.Hints) with the fix adding the
// attribute: the markup reads a state in a spot and a prop or a helper in
// another — what @ui.Client makes the browser follow — and every spot
// compiles to the program. It is decided once, where the client lowering
// would bind the spots, by the same checks, writing nothing; a frame (an
// if or a for reading the inputs) or a component given them keeps it
// silent, as does anything the check can't settle. Options.AssumeClient
// is the other way in: that file is compiled as if it had @ui.Client, so
// `vuka explain client` lists every refusal at once.

// clientHint decides f's hint, once its spots' types are known.
func (e *engine) clientHint(f *fileState, t *jsxTree) {
	if f.hintDone || f.html == nil || f.html.recvType == "" || f.html.shape == nil || f.html.shape.Live || t.root == nil || !f.inMarkupOff(t.root.start, t.root.end) {
		return
	}
	root := clientRoot(t.root.kids)
	if root == nil {
		f.hintDone = true
		return
	}
	old := e.errs
	var scratch ErrorList
	e.errs = &scratch
	defer func() { e.errs = old }()
	c := &clientComp{typ: f.html.recvType, reported: map[int]bool{}, byBlock: map[*jsxBlock]*clientFrame{}, itemKeys: map[*jsxAttr]bool{}}
	ok, unknown, states, others := true, false, false, false
	spot := func(sp span) {
		x := e.exprAt(f, sp)
		if x == nil || !ok {
			return
		}
		if e.clientUnknown(x) {
			unknown = true
			return
		}
		if !e.dryClientSpot(f, c, x) {
			ok = false
		}
		if e.readsState(x) {
			states = true
		}
		if e.readsPropOrHelper(f, x) {
			others = true
		}
	}
	var walk func(ns []jsxNode, text bool)
	walk = func(ns []jsxNode, text bool) {
		for _, n := range ns {
			switch n := n.(type) {
			case *jsxHole:
				if n.inner != nil || n.json {
					continue
				}
				if text {
					if x := e.exprAt(f, n.expr); x != nil && e.clientReads(f, c, x) {
						ok = false
					}
					continue
				}
				spot(n.expr)
			case *jsxBlock:
				if !n.stmt && e.clientHeadReads(f, c, n, nil) {
					ok = false
					continue
				}
				for _, b := range n.bodies {
					walk(b, text)
				}
				for _, cs := range n.cases {
					walk(cs, text)
				}
			case *jsxElem:
				if n.comp != nil {
					for _, a := range n.attrs {
						if a.kind == 'e' && !a.event && !a.stmts {
							if x := e.exprAt(f, a.expr); x != nil && e.clientReads(f, c, x) {
								ok = false
							}
						}
					}
				} else if !n.frag {
					for _, a := range n.attrs {
						e.clientElemAttr(f, c, a, func() { spot(a.expr) })
					}
				}
				walk(n.kids, text || n.tag == "title" || n.tag == "textarea")
			}
		}
	}
	walk([]jsxNode{t.root}, false)
	if unknown {
		return // the next round's types settle it
	}
	f.hintDone = true
	if ok && len(scratch) == 0 {
		e.checkNormalized(f, c, root)
	}
	if !ok || len(scratch) > 0 || !states || !others {
		return
	}
	q := e.stateImport(f)
	if q == "" {
		return
	}
	attr := "@" + q + ".Client"
	m := regexp.MustCompile(`(?m)^type[ \t]+` + regexp.QuoteMeta(f.html.recvType) + `\b`).FindIndex(f.src)
	if m == nil {
		return
	}
	off := f.html.toSrc(m[0])
	h := &Error{Code: "H0372", Pos: f.at(m[0]), Len: m[1] - m[0],
		Msg:      f.html.recvType + " qualifies for " + attr + ": its markup reads only its props, states and helpers, so the browser can render it again when they change",
		FixTitle: "Add " + attr, Edits: []Edit{{Off: off, End: off, Text: attr + "\n"}}}
	f.hints = append(f.hints, h)
}

// readsPropOrHelper reports whether x reads a prop (an exported field
// that isn't a state) or calls a helper.
func (e *engine) readsPropOrHelper(f *fileState, x ast.Node) bool {
	found := false
	ast.Inspect(x, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if v := e.receiverField(f, n); v != nil && v.Exported() {
				if _, st := stateOf(v.Type()); !st {
					found = true
				}
			}
		case *ast.CallExpr:
			if fn := calledFunc(e.info, n); fn != nil && e.isHelper(fn) {
				found = true
			}
		}
		return !found
	})
	return found
}

// dryClientSpot reports whether spot x compiles to the program, as
// clientSpot would lower it, writing nothing.
func (e *engine) dryClientSpot(f *fileState, c *clientComp, x ast.Expr) bool {
	t, node := e.info.TypeOf(x), e.nodeType(f.target)
	if t != nil && !isInvalid(t) && node != nil {
		if types.AssignableTo(t, node) || types.Identical(t, node) {
			return true
		}
		if s, ok := t.Underlying().(*types.Slice); ok && types.AssignableTo(s.Elem(), node) {
			return true
		}
	}
	if !e.clientReads(f, c, x) {
		return e.info.Types[x].Value != nil || e.clientServerRead(f, c, x) == ""
	}
	if call, ok := ast.Unparen(x).(*ast.CallExpr); ok {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && isFallthrough(e.info.TypeOf(sel.X)) {
			for _, a := range call.Args {
				if !e.clientReads(f, c, a) {
					continue
				}
				if _, lit := ast.Unparen(a).(*ast.CompositeLit); !lit || !isClass(e.info.TypeOf(a)) || !e.dryClientSpot(f, c, a) {
					return false
				}
			}
			return true
		}
	}
	ce := &clientExpr{e: e, f: f, c: c}
	if ce.vt(x) == nil {
		return false
	}
	ce.spot(x)
	return ce.err == nil
}

// stateImport is the name f imports the state package (ui) under, "" for
// none.
func (e *engine) stateImport(f *fileState) string {
	for _, imp := range f.ast.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		pkg, err := e.imp.Import(path)
		if err != nil || !declaresState(pkg) {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name == "_" || imp.Name.Name == "." {
				return ""
			}
			return imp.Name.Name
		}
		return pkg.Name()
	}
	return ""
}

// assumedClient is the @ui.Client Options.AssumeClient gives f's struct,
// nil when it names another file.
func (e *engine) assumedClient(f *fileState) *Attr {
	if e.assumeClient == "" || f.name != e.assumeClient || f.html == nil || f.html.recvType == "" {
		return nil
	}
	q := e.stateImport(f)
	if q == "" {
		q = "ui"
	}
	return &Attr{Name: q + ".Client", Decl: f.html.recvType, Pos: f.at(f.html.markup)}
}

// IsClientRefusal reports whether code is one the client tier refuses a
// component's markup or a helper with.
func IsClientRefusal(code string) bool {
	switch code {
	case "E0372", "E0373", "E0374", "E0375":
		return true
	}
	return false
}
