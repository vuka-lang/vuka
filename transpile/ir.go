package transpile

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/vuka-lang/vuka/v2/diag"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// A host build (docs/design/host-engine.md) compiles a template to the
// template IR instead of Go: an engine renders it against state a host in
// another language returns. The markup is read by the parser the Go backend
// reads it with, vuka:if lowered the same way first; this is a second
// lowering of what it reads. A construct the IR has no node for is an error
// naming it (E0317), as is an expression that is no state path or literal
// (E0318) — never a silent miscompilation.
//
// A host template is markup alone: its state is declared in the host's
// language, so the markup reads it by bare paths, {user.name}.

// EmitIR compiles the template file name, src, to the template IR of a host
// build. Its errors are an ErrorList, positioned in the file as written. A
// component tag in it names a component of no build: EmitHost compiles a
// page with its build's components.
func EmitIR(name string, src []byte) (*hostir.Tree, error) {
	b, err := EmitHost([]HostTemplate{{Name: name, Src: src}}, nil)
	if err != nil {
		return nil, err
	}
	return b.Pages[name], nil
}

// EmitLayoutIR compiles the template file name, src, to the template IR of
// a host build's layout: markup around the page, or the next layout of a
// route's chain, which renders where the layout writes {children} — a
// slot node ({"t":"slot"}), once, between tags and outside any if or for
// (E0319). A layout is stateless in template IR v0: it reads the state of
// the page it wraps by bare paths, as the page does, and binds no events
// (E0317). A component tag in it names a component of no build; a layout
// that places components compiles with EmitHostLayouts.
func EmitLayoutIR(name string, src []byte) (*hostir.Tree, error) {
	return emitLayout(name, src, nil)
}

// emitLayout is EmitLayoutIR, its reads of template variables hc's.
func emitLayout(name string, src []byte, hc *hostContext) (*hostir.Tree, error) {
	var errs ErrorList
	w, t := emitTemplate(name, src, HostTemplate{Name: name}, nil, false, true, &errs, hc, nil)
	if w != nil {
		for _, c := range w.calls {
			w.resolve(c, nil, nil, nil)
		}
	}
	if len(errs) > 0 {
		sortErrors(errs)
		return nil, errs
	}
	return t, nil
}

// emitTemplate lowers one template: a page's, a layout's, or with comp a
// component's, whose free reads are its params. Its errors go to errs; nil
// when its markup didn't parse.
func emitTemplate(name string, src []byte, ht HostTemplate, signals []string, comp, layout bool, errs *ErrorList, hc *hostContext, isl *islandSet, ex ...tplExtra) (*irWriter, *hostir.Tree) {
	n0 := len(*errs)
	src, bad := hostScript(name, src)
	if bad != nil {
		*errs = append(*errs, bad)
		return nil, nil
	}
	var imports map[string]string
	var unused []HostImport
	goHost := ht.GoHost || ht.GoHome != "" || ht.Checker != nil
	if hs := ParseHostScript(name, src, ht.GoHome); hs != nil && (goHost || ImportsOnlyScript(src)) {
		if len(hs.Errors) > 0 {
			*errs = append(*errs, hs.Errors...)
			return nil, nil
		}
		src = BlankHostScript(src, hs)
		if ht.Checker != nil {
			all := map[string]string{}
			for _, im := range hs.Imports {
				all[im.Path] = im.Path
			}
			bad := ht.Checker.CheckImports(all)
			for _, im := range hs.Imports {
				if why := bad[im.Path]; why != "" {
					e := errs.add("E0398", im.Pos, "can't load %q: %s", im.Path, why)
					e.Len = im.End - im.Off
					e.Help = "import a package of the standard library, of this module or of one it requires"
				}
			}
		}
		imports = map[string]string{}
		for _, im := range hs.Imports {
			imports[im.Name] = im.Path
			unused = append(unused, im)
		}
	}
	if len(ht.Imports) > 0 {
		if imports == nil {
			imports = map[string]string{}
		}
		for n, path := range ht.Imports {
			imports[n] = path
		}
	}
	if bad := hostHeader(name, src); bad != nil {
		*errs = append(*errs, bad)
		return nil, nil
	}
	f, start, ok := hostMarkup(name, src, errs)
	if !ok {
		return nil, nil
	}
	root := f.parseHost(start, errs)
	if root == nil {
		return nil, nil
	}
	pkg := hostPackage(name)
	if layout {
		pkg = "components"
	}
	w := &irWriter{f: f, errs: errs, keys: map[*jsxAttr]bool{}, layout: layout, isl: isl, irCalls: irCalls{comp: comp, liveTpl: ht.Live, pkg: pkg, params: map[string]string{}},
		signals: setOf(strings.Join(signals, " ")), refs: map[string]bool{}, hctx: hc, imports: imports, checker: ht.Checker, used: map[string]bool{}, goHost: goHost || imports != nil, methods: methodSet(ht.Methods), selfOn: selfOf(ht, comp), root: ht.Type}
	w.htmlMethods = methodSet(ht.HTMLMethods)
	if len(ex) > 0 {
		w.declared = ex[0].declared
		w.actions = ex[0].actions
		w.insts = ex[0].insts
		w.genPathType = ht.PathType
		w.setTyped(ex[0].params)
	}
	w.need, w.fwds = map[string]bool{}, map[string]*fwdInfo{}
	if comp {
		w.fwd = w.forwardAnalysis(root)
		w.fwdMode = ht.fwdMode && w.fwd != nil && w.fwd.el != nil
	}
	b := &irBuilder{}
	kids := root.kids
	if layout {
		kids = w.documentBody(kids) // a root layout's <body> (irdoc.go)
	}
	w.nodes(b, kids, false)
	if w.script && len(*errs) == n0 && !b.scopeRoot(&hostir.Scope{Name: HostScopeID(name), States: signals}) {
		errs.add("E0317", token.Position{Filename: name, Line: 1, Column: 1}, "%s has a <script lang=\"ts\"> and its markup doesn't start with an element: the script is found by its root", name).
			Help = "wrap the markup in one element the script's el is"
	}
	w.checkRefs()
	if comp && w.classTag() && !w.classUsed && len(*errs) == n0 {
		e := errs.add("E0123", token.Position{Filename: name, Line: 1, Column: 1}, "%s's Class is tagged vuka:\"class\" and no class attribute uses it: a caller's class={…} would be lost", ShapeTypeName(name))
		e.Help = "merge it into the class of the element it styles: class={\"base \" + Class}; or drop the tag, and the caller's class falls through to the forward element"
	}
	if len(*errs) == n0 {
		tags := map[string]bool{}
		walkJSX(root, func(el *jsxElem) {
			if pkg, _, ok := strings.Cut(el.tag, "."); ok {
				tags[pkg] = true
			}
		})
		for _, im := range unused {
			if !w.used[im.Name] {
				e := errs.add("E0398", im.Pos, "%q imported and not used", im.Path)
				e.Len = im.End - im.Off
				e.Help = "remove the import, or call the package from the markup"
				if tags[im.Name] {
					e.Msg = fmt.Sprintf("%q is imported for its components, and components are placed as tags, no import needed", im.Path)
					e.Help = "remove the import: <" + im.Name + ".…> names the component by its directory"
				}
			}
		}
	}
	if layout && w.slots == 0 && len(*errs) == n0 {
		e := errs.add("E0319", token.Position{Filename: name, Line: 1, Column: 1}, "a host layout renders the page it wraps where it writes {children}, and this one has none")
		e.Help = "write {children} where the page goes: <main>{children}</main>"
	}
	t := b.tree()
	return w, &t
}

// hostLangs are the languages a host's code is written in: a template's
// first element, <script lang="python">, holds the host's code, and the
// markup follows it, as a Go build's <script lang="go"> does.
var hostLangs = setOf("python php")

// browserLangs are the lang values of a script the browser runs; a script
// without one is the browser's too.
var browserLangs = setOf("js javascript ts typescript")

var scriptLangAttr = regexp.MustCompile(`(?i)(?:^|\s)lang\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)

// hostScript is src with its host-language script, the file's first element,
// written as spaces, its lines kept, so the markup after it is the template
// and every position is the file's own; src as it is without one. A leading
// script in a language that is neither a host's nor the browser's (go is
// hostHeader's) is reported.
func hostScript(name string, src []byte) ([]byte, *Error) {
	start := leadingTrivia(src)
	m := scriptOpen.FindSubmatchIndex(src[start:])
	if m == nil {
		return src, nil
	}
	lang := scriptLangOf(string(src[start+m[2] : start+m[3]]))
	if lang == "" || lang == "go" || browserLangs[lang] {
		return src, nil
	}
	at := func(off, n int) *Error {
		e := posError(src, off, n, "E0317", "", "")
		e.Pos.Filename = name
		return e
	}
	openEnd := start + m[1]
	if !hostLangs[lang] {
		e := at(start, m[1])
		e.Msg = fmt.Sprintf("a <script lang=%q> can't be compiled for a host build: a template's first script holds the host's code, in %s, or is one the browser runs, in js or ts", lang, hostLangList())
		return nil, e.help("name the host's language, <script lang=\"python\">, or drop the lang of a script the browser runs")
	}
	end := scriptEnd(src, openEnd)
	if end < 0 {
		e := at(start, m[1])
		e.Msg = fmt.Sprintf("this <script lang=%q> has no </script>: the host's code runs to the file's end", lang)
		return nil, e.help("end the host's code with </script>, the markup below it")
	}
	out := []byte(string(src))
	blankBytes(out, start, end)
	return out, nil
}

// scriptLangOf is the lang attribute of a script's start tag, attrs its
// attributes, lower-cased; "" without one.
func scriptLangOf(attrs string) string {
	m := scriptLangAttr.FindStringSubmatch(attrs)
	if m == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(m[1] + m[2] + m[3]))
}

// scriptEnd is the offset past the </script> ending the raw text from the
// offset from, as HTML ends it: the first one; -1 when none does.
func scriptEnd(src []byte, from int) int {
	lower := strings.ToLower(string(src[from:]))
	for i := 0; ; {
		j := strings.Index(lower[i:], "</script")
		if j < 0 {
			return -1
		}
		k := i + j + len("</script")
		for k < len(lower) && isSpaceByte(lower[k]) {
			k++
		}
		if k < len(lower) && lower[k] == '>' {
			return from + k + 1
		}
		i = k
	}
}

func hostLangList() string {
	langs := make([]string, 0, len(hostLangs))
	for l := range hostLangs {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	return strings.Join(langs, " or ")
}

// hostHeader reports a template with a Go header: a host template's state
// is the host's.
func hostHeader(name string, src []byte) *Error {
	head := ParseTemplateHead(src)
	lines := strings.SplitAfter(string(src), "\n")
	if head.Package == "" && !isShape(lines, head.Top) {
		return nil
	}
	line := max(head.Line+1, 1)
	if head.Package == "" {
		line = head.Top + 1
	}
	return (&Error{Code: "E0317", Pos: token.Position{Filename: name, Line: line, Column: 1},
		Msg: "a Go header (a package clause, a struct) can't be compiled for a host build: a host template is markup alone, its state declared in the host's language (template IR v0)"}).
		help("delete the header and read the state by bare paths: {count}, {user.name}")
}

// hostMarkup is the template as the text the parser reads: its vuka:if
// lowered, in a fragment, mapped back to the file as written; and where the
// fragment starts.
func hostMarkup(name string, src []byte, errs *ErrorList) (*fileState, int, bool) {
	lines := strings.SplitAfter(string(src), "\n")
	off := make([]int, len(lines)+1)
	for i, l := range lines {
		off[i+1] = off[i] + len(l)
	}
	pos := func(o int) token.Position {
		i := sort.Search(len(off), func(i int) bool { return off[i] > o }) - 1
		return token.Position{Filename: name, Line: i + 1, Column: o - off[max(i, 0)] + 1}
	}
	dirs, err := planDirectives(string(src), 0, pos)
	if err != nil {
		err.Pos.Filename = name
		*errs = append(*errs, err)
		return nil, 0, false
	}
	for _, b := range dirs.blanks {
		blankSpan(lines, off, b.start, b.end)
	}
	const open = "package vukahost; func View() any { return <>\n"
	ins := append([]insertion{{at: 0, text: open, rank: -2}}, dirs.ins...)
	ins = append(ins, insertion{at: len(src), text: "\n</> }\n", rank: 2})
	sort.SliceStable(ins, func(i, j int) bool {
		return ins[i].at < ins[j].at || ins[i].at == ins[j].at && ins[i].rank < ins[j].rank
	})
	var b strings.Builder
	blanked := strings.Join(lines, "")
	last := 0
	for _, in := range ins {
		b.WriteString(blanked[last:in.at])
		b.WriteString(in.text)
		last = in.at
	}
	b.WriteString(blanked[last:])
	synth := []byte(b.String())
	h := &htmlFile{recv: "vukaHost", src: src, ins: ins, lines: newLineIndex(src), directives: dirs.uses}
	f := &fileState{name: name, path: name, src: synth, html: h, lines: newLineIndex(synth),
		target: &jsxTarget{q: "ui.", self: true, names: hostTargetNames}}
	return f, len(open) - len("<>\n"), true
}

// hostTargetNames are what the parser asks the target for, answered as the
// default target does: it classifies the markup as the Go backend would,
// and what it finds outside the IR is reported as such.
var hostTargetNames = setOf("On VukaState FormElement FieldsetAttrs Model ModelID ModelLabel OmitZero")

// parseHost reads the fragment at off as parseJSX does, without lowering it.
func (f *fileState) parseHost(off int, errs *ErrorList) (root *jsxElem) {
	p := &jsxParser{f: f, src: f.src, errs: errs, comments: true}
	defer func() {
		if r := recover(); r != nil {
			je, isJSX := r.(jsxError)
			if !isJSX {
				panic(r)
			}
			code := je.code
			if code == "" {
				code = "E0101"
			}
			if e := errs.add(code, f.at(je.off), "%s", je.msg); e != nil && je.err != nil {
				e.Help, e.Suggest, e.Len = je.err.Help, je.err.Suggest, je.err.Len
			}
			root = nil
		}
	}()
	p.tree(off)
	for _, t := range p.trees {
		if t.fn {
			if f.mfns == nil {
				f.mfns = map[int]*jsxTree{}
			}
			f.mfns[t.lit] = t
		}
	}
	return p.trees[len(p.trees)-1].root
}

// irBuilder builds a tree: statics written as they come, a dynamic closing
// the static before it.
// keyPos is where a loop item's key attribute is written: in the builder
// b, after i dynamics and off bytes of the static there.
type keyPos struct {
	b      *irBuilder
	i, off int
}

type irBuilder struct {
	s   []string
	cur strings.Builder
	d   []hostir.Node
}

// scopeRoot writes n between the root element's tag name and its
// attributes; false when the markup doesn't start with an element.
func (b *irBuilder) scopeRoot(n hostir.Node) bool {
	first := b.cur.String()
	if len(b.s) > 0 {
		first = b.s[0]
	}
	i := strings.IndexFunc(first, func(r rune) bool { return !unicode.IsSpace(r) })
	if i < 0 || first[i] != '<' || i+1 >= len(first) || !(first[i+1] >= 'a' && first[i+1] <= 'z' || first[i+1] >= 'A' && first[i+1] <= 'Z') {
		return false
	}
	j := i + 1
	for j < len(first) && (first[j] == '-' || first[j] == ':' || first[j] == '.' || first[j] >= '0' && first[j] <= '9' || first[j] >= 'a' && first[j] <= 'z' || first[j] >= 'A' && first[j] <= 'Z') {
		j++
	}
	if len(b.s) == 0 {
		b.s = []string{first[:j]}
		b.cur.Reset()
		b.cur.WriteString(first[j:])
		b.d = []hostir.Node{n}
		return true
	}
	b.s = append([]string{first[:j], first[j:]}, b.s[1:]...)
	b.d = append([]hostir.Node{n}, b.d...)
	return true
}

func (b *irBuilder) static(s string) { b.cur.WriteString(s) }

func (b *irBuilder) dyn(n hostir.Node) {
	b.s = append(b.s, b.cur.String())
	b.cur.Reset()
	b.d = append(b.d, n)
}

func (b *irBuilder) tree() hostir.Tree {
	d := b.d
	if d == nil {
		d = []hostir.Node{}
	}
	return hostir.Tree{S: append(b.s, b.cur.String()), D: d}
}

type irWriter struct {
	script  bool // the template has a <script lang="ts">, the component's browser script
	f       *fileState
	errs    *ErrorList
	loops   []string            // the as names of the loops being written, innermost last, and the names statements bound (lets)
	lets    int                 // how many of loops are statements' names (irstmt.go)
	keys    map[*jsxAttr]bool   // the key attributes loops took
	keyAt   map[*jsxAttr]keyPos // where each stood among its element's attributes
	lastKey *jsxAttr            // the key attribute the last itemKey took

	irCalls // the component tags it wrote, and a component's params (ircall.go)
	irForms // the forms it is inside (irform.go)

	isl  *islandSet   // the islands its tags may place (irisland.go); nil: none
	hctx *hostContext // the template variables it may read (irctx.go); nil: none

	layout bool // a layout's template (EmitLayoutIR): {children} is its slot
	slots  int  // the slots written
	arms   int  // the if arms being written

	streams map[string]bool          // the streams whose containers are written (irstream.go)
	rowKeys map[*jsxAttr]hostir.Path // a stream row's key attribute: its data-vk-row's path
	signals map[string]bool          // the page's signals, by name (irjs.go)
	refs    map[string]bool          // the ref attributes its elements have
	refUses []refUse                 // the refs its chains name
	imports map[string]string        // the names the template's script imports, by import path (hostimports.go)
	loopSrc []HostLoop               // the loops being written, for the checker of the calls (hostimports.go)
	checker HostChecker              // type-checks the calls of imported packages; nil: unchecked
	methods map[string]bool          // the computed methods of the template's struct (irimports.go)
	selfOn  string                   // the component they belong to; "" for the page
	goHost  bool                     // a Go host's template: E0400 for an unimported package
	used    map[string]bool          // the imports the markup names
	errLets []string                 // the error names of the await error slots being written (irawait.go)
	root    *HostType                // the template's struct's type; nil: untyped (hosttypes.go)
	ltypes  map[int]localType        // the types of loops' and statements' names, by their index in loops
	typedAt map[*string]bool         // the paths whose members are the state's names already
}

// slotName is what a layout's markup writes where the page it wraps
// renders, {children}: Go layouts' Children field, read by a bare path as
// a host template reads its state.
const slotName = "children"

// unsupported reports a construct outside the IR: E0317.
func (w *irWriter) unsupported(off int, what, help string) {
	e := w.errs.add("E0317", w.f.at(off), "%s can't be compiled for a host build: it is outside template IR v0", what)
	e.Help = help
}

// unfit reports an expression outside the IR: E0318.
func (w *irWriter) unfit(off int, code diag.Code, format string, args ...any) *Error {
	return w.errs.add(code, w.f.at(off), format, args...)
}

func (w *irWriter) text(s span) string { return string(w.f.src[s.start:s.end]) }

// locate is the template position at off as a node's "at" member,
// "file:line": what the engine names when rendering the node fails.
func (w *irWriter) locate(off int) string {
	p := w.f.at(off)
	return fmt.Sprintf("%s:%d", p.Filename, p.Line)
}

// nodes writes children; raw is inside script or style.
func (w *irWriter) nodes(b *irBuilder, ns []jsxNode, raw bool) {
	// the names its statements bind end with it
	bound := len(w.loops)
	defer func() { w.lets -= len(w.loops) - bound; w.loops = w.loops[:bound] }()
	for _, n := range ns {
		switch n := n.(type) {
		case *jsxText:
			if raw {
				b.static(n.val)
			} else {
				b.static(html.EscapeString(n.val))
			}
		case *jsxHole:
			w.hole(b, n)
		case *jsxElem:
			w.element(b, n)
		case *jsxBlock:
			w.block(b, n)
		}
	}
}

// hole writes a {…} between tags: its value as text, a literal folded into
// the static.
func (w *irWriter) hole(b *irBuilder, n *jsxHole) {
	switch {
	case n.inner != nil:
		w.innerHTML(b, n)
		return
	case n.json:
		w.unsupported(n.expr.start, "a {json(…)} in a script", "")
		return
	case w.slotHole(b, n):
		return
	case w.slot(n.expr):
		b.dyn(&hostir.Children{})
		return
	case w.mfuncHole(b, n):
		return
	}
	if p, ok := w.letErrorCall(n.expr); ok {
		b.dyn(&hostir.Value{P: p, Esc: hostir.Text, At: w.locate(n.expr.start)})
		return
	}
	if w.layout && strings.TrimSpace(w.text(n.expr)) == slotName {
		w.layoutSlot(b, n.expr.start)
		return
	}
	if x, err := parser.ParseExpr(w.text(n.expr)); err == nil && w.readsSignal(x) {
		if bx, ok := w.bindExpr(n.expr, x); ok {
			b.dyn(&hostir.Bind{X: bx})
		}
		return
	}
	op, ok := w.exprOperand(n.expr, "a hole")
	if !ok {
		return
	}
	if op.X != nil {
		w.holeExpr(b, op)
		return
	}
	if op.P != nil {
		b.dyn(&hostir.Value{P: op.P, Esc: hostir.Text, At: w.locate(n.expr.start)})
		return
	}
	s, ok := w.litText(n.expr, op, "text")
	if ok {
		b.static(html.EscapeString(s))
	}
}

// layoutSlot writes a layout's {children}: once, outside any if or for, so the
// page it wraps renders exactly once whatever the state.
func (w *irWriter) layoutSlot(b *irBuilder, at int) {
	switch {
	case len(w.loops) > w.lets || w.arms > 0:
		w.errs.add("E0319", w.f.at(at), "{children} inside an if or a for can't be compiled for a host build: a host layout renders the page it wraps once, whatever the state").
			Help = "move {children} out of the if or for, branching around it: if wide { <aside>…</aside> } <main>{children}</main>"
	case w.slots > 0:
		w.errs.add("E0319", w.f.at(at), "a second {children} can't be compiled for a host build: a host layout renders the page it wraps once").
			Help = "keep one {children}"
	default:
		b.dyn(&hostir.Slot{})
	}
	w.slots++
}

// litText is a literal as the text it renders: a string or a number; null
// is nothing.
func (w *irWriter) litText(at span, op hostir.Operand, where string) (string, bool) {
	var v any
	json.Unmarshal(op.Lit, &v)
	switch v := v.(type) {
	case nil:
		return "", true
	case string:
		return v, true
	case bool:
		w.unfit(at.start, "E0318", "{%s} can't be compiled for a host build: a bool where %s goes; template IR v0 writes a string or a number there", w.text(at), where)
		return "", false
	}
	return string(op.Lit), true
}

// element writes an element, its attributes and its children.
func (w *irWriter) element(b *irBuilder, el *jsxElem) {
	if w.hookedElement(b, el) {
		return
	}
	switch {
	case el.frag:
		w.nodes(b, el.kids, false)
		return
	case el.fallback || strings.HasPrefix(el.tag, "slot:"):
		w.unsupported(el.start, "a slot, <"+el.tag+">,", "a host template is one component's markup: write the content in place")
		return
	case el.formFor:
		w.unsupported(el.start, "a form bound to a form type, <form for={…}>,", "name the fields and take them with onSubmit={Save} on the <form>")
		return
	case el.hostBoundary() != "":
		w.await(b, el, el.hostBoundary())
		return
	case el.comp != nil && w.islandTag(b, el):
		return
	case el.comp != nil && w.kitTag(el):
		w.kit(b, el)
		return
	case el.comp != nil:
		w.call(b, el)
		return
	case el.asset && el.tag == "script":
		if w.script {
			w.errs.add("E0317", w.f.at(el.start), "a template has one <script lang=\"ts\">: the browser script of its component")
		}
		w.script = true
		return
	case el.asset:
		w.unsupported(el.start, "a component's <"+el.tag+"> asset", "")
		return
	case el.tag == "script":
		if lang := w.scriptLang(el); lang != "" && !browserLangs[lang] {
			if hostLangs[lang] || lang == "go" {
				w.unsupported(el.start, "a <script lang=\""+lang+"\"> below markup", "the host's code is the file's first element: only blank lines and <!-- comments --> come before it, the markup below it")
			} else {
				w.unsupported(el.start, "a <script lang=\""+lang+"\">", "a script the browser runs is js or ts: drop its lang")
			}
			return
		}
	}
	if el.tag == "input" && w.uploadAttr(el) != nil {
		w.upload(b, el)
		return
	}
	if loop, name := w.streamContainer(el); loop != nil && !isVoid(el.tag) {
		w.streamElement(b, el, loop, name)
		return
	}
	if el.tag == "html" {
		b.static("<!DOCTYPE html>")
	}
	b.static("<" + el.tag)
	w.attrs(b, el)
	if isVoid(el.tag) {
		b.static(">")
		return
	}
	b.static(">")
	switch el.tag {
	case "script", "style":
		for _, k := range el.kids {
			if _, ok := k.(*jsxText); !ok {
				w.unsupported(el.start, "a value in a <"+el.tag+">", "")
				return
			}
		}
		w.nodes(b, el.kids, true)
	case "pre", "textarea":
		w.nodes(b, w.asWritten(el.kids), false)
	default:
		w.nodes(b, el.kids, false)
	}
	b.static("</" + el.tag + ">")
}

// scriptLang is a script's lang attribute, lower-cased; "" without one.
func (w *irWriter) scriptLang(el *jsxElem) string {
	for _, a := range el.attrs {
		if a.name == "lang" && a.kind == 's' {
			return strings.ToLower(strings.TrimSpace(a.val))
		}
	}
	return ""
}

// asWritten is the children of an element whose text keeps its spaces, pre
// and textarea, their text as written.
func (w *irWriter) asWritten(kids []jsxNode) []jsxNode {
	out := make([]jsxNode, len(kids))
	for i, k := range kids {
		t, ok := k.(*jsxText)
		if !ok || strings.HasPrefix(string(w.f.src[t.start:]), "{{") || strings.HasPrefix(string(w.f.src[t.start:]), "}") {
			out[i] = k
			continue
		}
		j := t.start
		for j < len(w.f.src) && strings.IndexByte("<{}", w.f.src[j]) < 0 {
			j++
		}
		out[i] = &jsxText{start: t.start, val: html.UnescapeString(string(w.f.src[t.start:j]))}
	}
	return out
}

// attrs writes an element's attributes: each with a hole one dynamic, its
// class attributes merged into one.
func (w *irWriter) attrs(b *irBuilder, el *jsxElem) {
	classDone := false
	isForm := el.tag == "form"
	for _, a := range el.attrs {
		w.attr(b, el, a, &classDone, isForm)
	}
}

// attr writes one attribute of el: its class attributes together, at the
// first of them.
func (w *irWriter) attr(b *irBuilder, el *jsxElem, a *jsxAttr, classDone *bool, isForm bool) {
	name := htmlName(a.name)
	if w.hookedAttr(b, el, a) {
		return
	}
	if a.name == "forward" && !a.pass && w.fwd != nil && w.fwd.el == el {
		return
	}
	switch {
	case a.name == "is:inline":
		return
	case w.rowKeys[a] != nil:
		// a stream row's key: what the browser matches the row by
		b.static(` data-vk-row="`)
		b.dyn(&hostir.Value{P: w.rowKeys[a], Esc: hostir.Attr, At: w.locate(a.off)})
		b.static(`"`)
		return
	case w.keys[a]:
		if w.keyAt == nil {
			w.keyAt = map[*jsxAttr]keyPos{}
		}
		w.keyAt[a] = keyPos{b, len(b.d), b.cur.Len()}
		return
	case a.kind == 'r':
		if !w.spreadAttrs(b, el, a) {
			w.unsupported(a.off, "an attribute set, {…...},", "")
		}
		return
	case a.name == "bind:value":
		w.bindValue(b, el, a) // irbind.go
		return
	case a.model || a.ref || a.of || a.idStr || a.scope != nil:
		w.unsupported(a.off, "a form binding, "+a.name+",", "name the fields and take them with onSubmit={Save} on the <form>")
		return
	case w.styleGroup(b, el, a):
		return
	case !a.pass && a.name == "ref" && a.kind == 's' && a.val != "":
		w.refs[a.val] = true
		b.static(` data-vk-ref="` + html.EscapeString(a.val) + `"`)
		return
	case !a.pass && (a.name == "ref" || a.name == "show" || a.name == "transition"):
		w.unsupported(a.off, "the "+a.name+" attribute", "")
		return
	case !a.pass && a.name == "key":
		w.unsupported(a.off, "a key outside a loop's item", "key goes on the element a for's body renders for each item: for _, it := range items { <li key={it.id}>…</li> }")
		return
	case !a.pass && isClassAttr(a):
		if !*classDone {
			*classDone = true
			w.class(b, el)
		}
		return
	case !a.pass && isEvent(a.name):
		w.event(b, a, name, isForm)
		return
	}
	switch a.kind {
	case 'b':
		b.static(" " + name)
	case 's':
		b.static(" " + name + `="` + html.EscapeString(a.val) + `"`)
	case 'e':
		if x, err := parser.ParseExpr(w.text(a.expr)); err == nil && w.readsSignal(x) {
			if bx, ok := w.bindExpr(a.expr, x); ok {
				b.dyn(&hostir.BindAttr{Name: name, X: bx})
			}
			return
		}
		w.attrExpr(b, a, name)
	case 'p':
		if w.signalAttr(b, name, a) {
			return
		}
		var parts []hostir.Operand
		for _, pt := range a.parts {
			if pt.expr.end == 0 {
				parts = append(parts, hostir.Literal(pt.text))
				continue
			}
			op, ok := w.exprOperand(pt.expr, "an attribute")
			if !ok {
				return
			}
			parts = append(parts, op)
		}
		w.attrValue(b, name, a.off, parts)
	}
}

func isClassAttr(a *jsxAttr) bool {
	return a.name == "class" || a.name == "className" || strings.HasPrefix(a.name, "class:")
}

// attrValue writes an attribute whose value is parts: a static when they
// are all literals, a Value when one path alone, else a Cat.
func (w *irWriter) attrValue(b *irBuilder, name string, off int, parts []hostir.Operand) {
	parts = joinLits(parts)
	switch {
	case len(parts) == 0:
		b.static(" " + name + `=""`)
	case len(parts) == 1 && isLitOperand(parts[0]):
		var s string
		json.Unmarshal(parts[0].Lit, &s)
		b.static(" " + name + `="` + html.EscapeString(s) + `"`)
	case len(parts) == 1 && parts[0].X != nil:
		b.static(" " + name + `="`)
		b.dyn(&hostir.ExprValue{X: *parts[0].X, Esc: hostir.Attr})
		b.static(`"`)
	case len(parts) == 1 && parts[0].P != nil:
		b.static(" " + name + `="`)
		b.dyn(&hostir.Value{P: parts[0].P, Esc: hostir.Attr, At: w.locate(off)})
		b.static(`"`)
	default:
		b.static(" " + name + `="`)
		b.dyn(&hostir.Cat{Parts: parts, At: w.locate(off)})
		b.static(`"`)
	}
}

// joinLits joins adjacent literals, every one a string, and drops empty
// ones.
func joinLits(parts []hostir.Operand) []hostir.Operand {
	var out []hostir.Operand
	for _, p := range parts {
		if !isLitOperand(p) {
			out = append(out, p)
			continue
		}
		s := litString(p.Lit)
		if s == "" {
			continue
		}
		if n := len(out); n > 0 && isLitOperand(out[n-1]) {
			out[n-1] = hostir.Literal(litString(out[n-1].Lit) + s)
			continue
		}
		out = append(out, hostir.Literal(s))
	}
	return out
}

// litString is a literal as the text it is in a string: null is "".
func litString(lit json.RawMessage) string {
	var v any
	json.Unmarshal(lit, &v)
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	}
	return string(lit)
}

// class writes an element's class attributes as the one the Go backend's
// target merges them into, in written order and space-separated: class,
// className, class:"more", class={a, "b"}, then each bare class:name.
func (w *irWriter) class(b *irBuilder, el *jsxElem) {
	if w.classMerge(b, el) || w.classProp(b, el) {
		return
	}
	var groups [][]hostir.Operand
	var toggles []classToggle
	for _, a := range el.attrs {
		if a.pass || !isClassAttr(a) {
			continue
		}
		if a.name != "class" && a.name != "className" && a.name != "class:" {
			t, ok := w.classToggle(a)
			if !ok {
				return
			}
			toggles = append(toggles, t)
			continue
		}
		var g []hostir.Operand
		switch a.kind {
		case 's':
			g = append(g, hostir.Literal(a.val))
		case 'p':
			for _, pt := range a.parts {
				if pt.expr.end == 0 {
					g = append(g, hostir.Literal(pt.text))
					continue
				}
				op, ok := w.exprOperand(pt.expr, "a class")
				if !ok {
					return
				}
				g = append(g, op)
			}
		case 'e':
			items := []span{a.expr}
			if a.classList {
				items = w.listItems(a.expr)
			}
			for i, it := range items {
				op, ok := w.exprOperand(it, "a class")
				if !ok {
					return
				}
				if i > 0 {
					g = append(g, hostir.Literal(" "))
				}
				g = append(g, op)
			}
		}
		if len(joinLits(g)) > 0 {
			groups = append(groups, g)
		}
	}
	var parts []hostir.Operand
	for i, g := range groups {
		if i > 0 {
			parts = append(parts, hostir.Literal(" "))
		}
		parts = append(parts, g...)
	}
	if len(toggles) > 0 {
		w.classList(b, el.start, parts, toggles)
		return
	}
	w.attrValue(b, "class", el.start, parts)
}

// listItems are the top-level comma-separated expressions of a class list,
// class={a, "b"}.
func (w *irWriter) listItems(s span) []span {
	const pre = "[]any{"
	x, err := parser.ParseExpr(pre + w.text(s) + "}")
	cl, ok := x.(*ast.CompositeLit)
	if err != nil || !ok {
		return []span{s}
	}
	var out []span
	for _, e := range cl.Elts {
		out = append(out, span{s.start + int(e.Pos()) - 1 - len(pre), s.start + int(e.End()) - 1 - len(pre)})
	}
	return out
}

// event writes an on… attribute: a call of an event, a send; a bare event
// name on a form's onSubmit, a submit; a chain of JS commands, or
// statements writing signals and calling events, a js node (irjs.go).
func (w *irWriter) event(b *irBuilder, a *jsxAttr, name string, isForm bool) {
	switch {
	case a.kind == 's':
		b.static(" " + name + `="` + html.EscapeString(a.val) + `"`)
		return
	case a.kind != 'e':
		w.unsupported(a.off, "an event attribute without a handler, "+a.name+",", "")
		return
	case a.emods != nil:
		w.unsupported(a.off, "an event modifier, "+w.writtenName(a)+",", "drop the modifier: "+a.name+"={…}")
		return
	}
	// the binding is the whole attribute, the engine's own, which names
	// the DOM event: onClick listens to click
	on := strings.ToLower(a.name[2:])
	if !isDOMEventName(on) {
		w.unsupported(a.off, "an event attribute naming no DOM event the engine binds, "+a.name+",", "")
		return
	}
	if a.stmts {
		if js := w.jsWrites(a, on); js != nil {
			b.dyn(js)
		}
		return
	}
	text := w.text(a.expr)
	x, err := parser.ParseExpr(text)
	if err != nil {
		w.unfit(a.expr.start, "E0318", "%s={%s} can't be compiled for a host build: it takes an event, Save or Add(…)", a.name, text)
		return
	}
	x = ast.Unparen(x)
	if name, args, ok := uiCall(x); ok && name == "On" && len(args) == 1 {
		// ui.On(Prop): the action an any prop holds, written to an element
		if id, ok := ast.Unparen(args[0]).(*ast.Ident); ok {
			if p := w.ownAnyOrAction(id.Name); p != nil {
				if w.read(a.expr.start, p, "") {
					b.dyn(&hostir.Act{P: p, On: on})
				}
				return
			}
		}
		w.unsupported(a.off, "ui.On of something that isn't one of the component's own handler props,", "name a prop of the component that takes a handler: onClick={ui.On(OnClick)}")
		return
	}
	if c, ok := x.(*ast.CallExpr); ok {
		if _, ident := c.Fun.(*ast.Ident); !ident {
			if js := w.jsChain(a, on, x); js != nil {
				b.dyn(js)
			}
			return
		}
	}
	if isUI(x, "JS") {
		if js := w.jsChain(a, on, x); js != nil {
			b.dyn(js)
		}
		return
	}
	if w.layout {
		w.unsupported(a.off, "an event binding in a layout, "+a.name+"={…},", "a host layout is stateless in template IR v0: bind the event in the page")
		return
	}
	switch x := x.(type) {
	case *ast.Ident:
		if p, ok := w.ownAction(x.Name); ok {
			if w.readSlot(a.expr.start, p) {
				b.dyn(&hostir.Act{P: p, On: on})
			}
			return
		}
		if w.signals[x.Name] {
			w.signalRead(a.expr.start, x.Name, a.name+"={…}", "write the signal in the attribute's statements: "+a.name+"={"+x.Name+" = !"+x.Name+"}")
			return
		}
		if isForm && on == "submit" {
			b.dyn(&hostir.Submit{Event: x.Name, On: on})
		} else {
			b.dyn(&hostir.Send{Event: x.Name, On: on, Args: []hostir.Operand{}})
		}
		return
	case *ast.CallExpr:
		fn := x.Fun.(*ast.Ident)
		args := []hostir.Operand{}
		for i, arg := range x.Args {
			if id, ok := arg.(*ast.Ident); ok && i == 0 && id.Name == "ctx" {
				continue // the event's context: the host's
			}
			if r, ok := w.elRead(a.expr, arg); ok { // this.value, this.checked, this.dataId (irbind.go)
				if r == nil {
					return
				}
				args = append(args, hostir.ElOf(r))
				continue
			}
			sp := span{a.expr.start + int(arg.Pos()) - 1, a.expr.start + int(arg.End()) - 1}
			op, ok := w.exprOperand(sp, "an event's argument")
			if !ok {
				return
			}
			args = append(args, op)
		}
		if x.Ellipsis.IsValid() {
			w.unfit(a.expr.start, "E0318", "%s={%s} can't be compiled for a host build: an event's arguments are state paths and literals", a.name, text)
			return
		}
		b.dyn(&hostir.Send{Event: fn.Name, On: on, Args: args})
		return
	}
	w.unsupported(a.expr.start, "a handler that is no event call, "+a.name+"={"+text+"},", "send an event by its name: "+a.name+"={Save()}")
}

// isDOMEventName reports whether s may name the DOM event of an engine's
// event binding: lower-case letters, digits, - and _, from a letter.
func isDOMEventName(s string) bool {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !('a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// writtenName is an attribute's name as written, its modifiers included.
func (w *irWriter) writtenName(a *jsxAttr) string {
	j := a.off
	for j < len(w.f.src) && isNameByte(w.f.src[j]) {
		j++
	}
	return string(w.f.src[a.off:j])
}

func (w *irWriter) exprText(base span, x ast.Expr) string {
	return string(w.f.src[base.start+int(x.Pos())-1 : base.start+int(x.End())-1])
}

// operand is the expression at s as a path or a literal, or reports it.
func (w *irWriter) operand(s span, where string) (hostir.Operand, bool) {
	text := w.text(s)
	if m := streamRead.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		w.errs.add("E0354", w.f.at(s.start), "%s.Rows() is read outside its container's loop: it is what is queued, not what the browser shows", m[1]).
			Help = "keep counts in fields beside the stream, changed where the records change; Rows() is only a container's loop"
		return hostir.Operand{}, false
	}
	x, err := parser.ParseExpr(text)
	if err != nil {
		w.unfit(s.start, "E0318", "{%s} can't be compiled for a host build: %s is a state path (user.name) or a literal in template IR v0", strings.TrimSpace(text), where)
		return hostir.Operand{}, false
	}
	op, why := irOperand(x)
	if strings.HasPrefix(why, "a read of the element") {
		w.misplacedRead(s.start, strings.TrimSpace(text)) // irbind.go
		return hostir.Operand{}, false
	}
	if why != "" {
		e := w.unfit(s.start, "E0318", "{%s} can't be compiled for a host build: %s is a state path (user.name) or a literal in template IR v0, and this is %s", strings.TrimSpace(text), where, why)
		e.Help = "compute the value in the host and keep it in the state: the template reads it by its path"
		w.bareCan(e, x, text)
		return hostir.Operand{}, false
	}
	if op.P != nil && !w.serverPath(s.start, op.P, where) {
		return hostir.Operand{}, false
	}
	if op.P != nil && !w.read(s.start, op.P, "") {
		return hostir.Operand{}, false
	}
	return op, true
}

// irOperand is x as a path or a literal, or what it is instead.
func irOperand(x ast.Expr) (hostir.Operand, string) {
	x = ast.Unparen(x)
	if lit, ok := irLiteral(x); ok {
		return hostir.Operand{Lit: lit}, ""
	}
	if p, why := irPath(x); why == "" {
		return hostir.Operand{P: p}, ""
	} else {
		return hostir.Operand{}, why
	}
}

// irLiteral is x's JSON when it is a literal: a string, a number, true,
// false or nil.
func irLiteral(x ast.Expr) (json.RawMessage, bool) {
	neg := ""
	if u, ok := x.(*ast.UnaryExpr); ok && u.Op == token.SUB {
		if l, ok := ast.Unparen(u.X).(*ast.BasicLit); ok && (l.Kind == token.INT || l.Kind == token.FLOAT) {
			neg, x = "-", l
		}
	}
	switch x := x.(type) {
	case *ast.Ident:
		switch x.Name {
		case "true", "false":
			return json.RawMessage(x.Name), true
		case "nil":
			return json.RawMessage("null"), true
		}
	case *ast.BasicLit:
		switch x.Kind {
		case token.STRING:
			s, err := strconv.Unquote(x.Value)
			if err != nil {
				return nil, false
			}
			return hostir.Literal(s).Lit, true
		case token.INT:
			n, err := strconv.ParseInt(strings.ReplaceAll(x.Value, "_", ""), 0, 64)
			if err != nil {
				return nil, false
			}
			return json.RawMessage(neg + strconv.FormatInt(n, 10)), true
		case token.FLOAT:
			n, err := strconv.ParseFloat(strings.ReplaceAll(x.Value, "_", ""), 64)
			if err != nil {
				return nil, false
			}
			b, _ := json.Marshal(n)
			return json.RawMessage(neg + string(b)), true
		}
	}
	return nil, false
}

// irPath is x as a state path, a.b.c, or what x is instead.
func irPath(x ast.Expr) (hostir.Path, string) {
	var segs []string
	for {
		switch e := ast.Unparen(x).(type) {
		case *ast.Ident:
			if e.Name == "this" {
				return nil, "a read of the element (this…), made in the browser"
			}
			if e.Name == "_" {
				return nil, "the blank identifier"
			}
			segs = append(segs, e.Name)
			for i, j := 0, len(segs)-1; i < j; i, j = i+1, j-1 {
				segs[i], segs[j] = segs[j], segs[i]
			}
			return segs, ""
		case *ast.SelectorExpr:
			segs = append(segs, e.Sel.Name)
			x = e.X
		case *ast.CallExpr:
			if p, ok := pageCall(e); ok && len(segs) == 0 {
				return p, "" // ui.PageTitle(ctx), ui.PageCrumbs(ctx) (irdoc.go)
			}
			return nil, "a call"
		case *ast.IndexExpr, *ast.IndexListExpr, *ast.SliceExpr:
			return nil, "an index"
		case *ast.BinaryExpr, *ast.UnaryExpr:
			return nil, "an operation (" + exprOp(e) + ")"
		case *ast.BasicLit:
			return nil, "a " + strings.ToLower(e.Kind.String()) + " literal of no JSON kind"
		case *ast.CompositeLit:
			return nil, "a composite literal"
		case *ast.FuncLit:
			return nil, "a func literal"
		default:
			return nil, "an expression of another kind"
		}
	}
}

func exprOp(x ast.Expr) string {
	switch x := x.(type) {
	case *ast.BinaryExpr:
		return x.Op.String()
	case *ast.UnaryExpr:
		return x.Op.String()
	}
	return ""
}

// block writes a {for} or {if}; any other block is reported.
func (w *irWriter) block(b *irBuilder, n *jsxBlock) {
	switch {
	case n.stmt:
		w.stmtBlock(b, n)
		return
	case n.m != nil:
		w.matchBlock(b, n)
		return
	case n.sw:
		w.switchBlock(b, n)
		return
	}
	head := strings.TrimSpace(w.text(n.heads[0]))
	if strings.HasPrefix(head, "for") {
		w.loop(b, n)
		return
	}
	w.branch(b, n, 0)
}

// branch writes an if chain from its arm i: an if, its else the rest.
func (w *irWriter) branch(b *irBuilder, n *jsxBlock, i int) {
	head := n.heads[i]
	text := strings.TrimSpace(w.text(head))
	text = strings.TrimSpace(strings.TrimPrefix(text, "else"))
	cond := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(text, "if"), "{"))
	at := head.start + strings.Index(w.text(head), cond)
	c, ok := w.cond(span{at, at + len(cond)})
	if !ok {
		return
	}
	w.arms++
	defer func() { w.arms-- }()
	then := &irBuilder{}
	w.guard++
	defer func() { w.guard-- }()
	w.nodes(then, n.bodies[i], false)
	node := &hostir.If{C: c, Then: then.tree()}
	if i+1 < len(n.heads) {
		els := &irBuilder{}
		next := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(w.text(n.heads[i+1])), "else"))
		if strings.HasPrefix(next, "if") {
			w.branch(els, n, i+1)
		} else {
			w.nodes(els, n.bodies[i+1], false)
		}
		t := els.tree()
		node.Else = &t
	}
	b.dyn(node)
}

// cond is an if's condition: a path, or a path or literal compared with ==
// or != to another.
func (w *irWriter) cond(s span) (hostir.Cond, bool) {
	w.inCond++
	defer func() { w.inCond-- }()
	text := w.text(s)
	x, err := parser.ParseExpr(text)
	if err != nil {
		w.unfit(s.start, "E0318", "if %s can't be compiled for a host build: a condition is a state path, or state paths and literals combined by %s", text, exprSet)
		return hostir.Cond{}, false
	}
	x = ast.Unparen(x)
	if be, ok := x.(*ast.BinaryExpr); ok && (be.Op == token.EQL || be.Op == token.NEQ) && !w.importRoot(x) {
		l, why := irOperand(be.X)
		if why == "" {
			var r hostir.Operand
			if r, why = irOperand(be.Y); why == "" {
				op := "eq"
				if be.Op == token.NEQ {
					op = "ne"
				}
				for _, o := range []hostir.Operand{l, r} {
					if o.P != nil && (!w.serverPath(s.start, o.P, "an if's condition") || !w.read(s.start, o.P, "")) {
						return hostir.Cond{}, false
					}
				}
				return hostir.Cond{Op: op, L: &l, R: &r}, true
			}
		}
	}
	if w.isOperation(x) {
		return w.exprCond(s, x)
	}
	p, why := irPath(x)
	if strings.HasPrefix(why, "a read of the element") {
		w.misplacedRead(s.start, strings.TrimSpace(text)) // irbind.go
		return hostir.Cond{}, false
	}
	if why != "" {
		if _, lit := irLiteral(x); lit {
			why = "a literal"
		}
		e := w.unfit(s.start, "E0318", "if %s can't be compiled for a host build: a condition is a state path, or state paths and literals combined by %s, and this is %s", text, exprSet, why)
		e.Help = "compute the condition in the host and keep it in the state: if ready { … }"
		w.bareCan(e, x, text)
		return hostir.Cond{}, false
	}
	if !w.serverPath(s.start, p, "an if's condition") || !w.read(s.start, p, "") {
		return hostir.Cond{}, false
	}
	return hostir.Cond{P: p}, true
}

// loop writes a for _, it := range items: its body once per item, keyed by
// the key of the element it renders for each.
func (w *irWriter) loop(b *irBuilder, n *jsxBlock) {
	head := n.heads[0]
	if name, ok := w.streamHead(n); ok {
		w.errs.add("E0353", w.f.at(head.start), "the loop over %s.Rows() isn't the only content of an element", name).
			Help = "the browser owns a stream's container's children: make the loop all its element holds, <ul>for _, m := range " + name + ".Rows() { … }</ul>"
		return
	}
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(w.text(head)), "{"))
	bad := func(why string) {
		w.unfit(head.start, "E0318", "%s can't be compiled for a host build: a loop is for _, it := range items, %s", text, why).
			Help = "range over a state path with the item named: for _, it := range items { … }"
	}
	file, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() {\n"+text+" {}\n}\n", 0)
	if err != nil {
		bad("over a state path")
		return
	}
	body := file.Decls[0].(*ast.FuncDecl).Body.List
	rs, ok := body[0].(*ast.RangeStmt)
	if !ok || len(body) != 1 {
		bad("and this is a loop of another kind")
		return
	}
	key, _ := rs.Key.(*ast.Ident)
	val, _ := rs.Value.(*ast.Ident)
	if rs.Value == nil && key != nil && key.Name != "_" {
		val = &ast.Ident{Name: "_"}
	}
	bare := rs.Key == nil && rs.Value == nil && rs.Tok == token.ILLEGAL // for range n
	if bare {
		key, val = &ast.Ident{Name: "_"}, &ast.Ident{Name: "_"}
	}
	if rs.Value == nil && w.countLoop(b, n, rs, key, bare) {
		return
	}
	switch {
	case bare:
	case key == nil || val == nil || rs.Tok != token.DEFINE:
		bad("its index named or blank and its item named")
		return
	case val.Name == "_" && key.Name == "_":
		bad("its item or its index named")
		return
	}
	index := ""
	if key.Name != "_" {
		index = key.Name
		if !w.bindable(head.start, index) {
			return
		}
	}
	over, why := irPath(rs.X)
	if why != "" {
		bad("over a state path, and this ranges over " + why)
		return
	}
	if !w.serverPath(head.start, over, "a loop") || !w.read(head.start, over, hostir.KindList) || (val.Name != "_" && !w.bindable(head.start, val.Name)) {
		return
	}
	node := &hostir.For{Over: over, As: val.Name, Index: index, At: w.locate(head.start)}
	names := []string{val.Name}
	if index != "" {
		names = append(names, index)
	}
	w.loops = append(w.loops, names...)
	if ot := w.pathType(over); ot.checked() && (ot.Kind == TypeList || ot.Kind == TypeMap) {
		w.bindType(val.Name, ot.Elem)
		if index != "" {
			it := HostTypeInt
			if ot.Kind == TypeMap {
				it = &HostType{Name: "string", Kind: TypeBasic}
			}
			w.bindType(index, it)
		}
	} else {
		w.bindType(val.Name, nil)
		w.bindType(index, nil)
	}
	w.loopSrc = append(w.loopSrc, HostLoop{Key: index, Value: val.Name, Range: strings.Join(over, ".")})
	w.guard++
	defer func() {
		w.loops, w.guard, w.loopSrc = w.loops[:len(w.loops)-len(names)], w.guard-1, w.loopSrc[:len(w.loopSrc)-1]
	}()
	w.lastKey = nil
	if k := w.itemKey(n.bodies[0], val.Name); k != nil && val.Name != "_" {
		node.Key = k
	}
	keyAttr := w.lastKey
	body2 := &irBuilder{}
	w.nodes(body2, n.bodies[0], false)
	node.Tree = body2.tree()
	if p, ok := w.keyAt[keyAttr]; ok && keyAttr != nil && node.Key != nil && p.b == body2 {
		node.KeyAt = []int{p.i, p.off}
	}
	b.dyn(node)
}

// itemKey is the key path, into the item, of the key attribute on the
// element a loop's body renders for each item, which it takes; nil without
// one.
func (w *irWriter) itemKey(body []jsxNode, as string) hostir.Path {
	var found *jsxAttr
	for _, k := range flatten(body) {
		el, ok := k.(*jsxElem)
		if !ok {
			continue
		}
		for _, a := range el.attrs {
			if a.name == "key" && !a.pass && found == nil {
				found = a
			}
		}
	}
	if found == nil {
		return nil
	}
	w.keys[found] = true
	w.lastKey = found
	if found.kind != 'e' {
		w.unfit(found.off, "E0318", "key on a loop's item can't be compiled for a host build: it is the item or a path in it, key={%s} or key={%s.id}", as, as)
		return nil
	}
	x, err := parser.ParseExpr(w.text(found.expr))
	var p hostir.Path
	why := "no path"
	if err == nil {
		p, why = irPath(x)
	}
	if why == "" && p[0] != as {
		why = "a path outside the item, " + strings.Join(p, ".")
	}
	if why != "" {
		w.unfit(found.expr.start, "E0318", "key={%s} can't be compiled for a host build: a loop item's key is the item %s or a path in it, and this is %s", w.text(found.expr), as, why).
			Help = "key={" + as + ".id} — or key={" + as + "} when the items are strings or numbers"
		return nil
	}
	if !w.typeRead(found.expr.start, p) {
		return nil
	}
	// key={it} is the empty path: the item itself keys it (a list of
	// scalars; an object item keys by its whole value).
	return append(hostir.Path{}, p[1:]...)
}

// streamRead is a read of a stream's Rows(), outside its container's loop.
var streamRead = regexp.MustCompile(`\b([A-Za-z_]\w*)\.Rows\(\)`)

// sortErrors orders errors by their file and their place in it.
func sortErrors(l ErrorList) {
	sort.SliceStable(l, func(i, j int) bool {
		a, b := l[i].Pos, l[j].Pos
		return a.Filename < b.Filename || a.Filename == b.Filename && (a.Line < b.Line || a.Line == b.Line && a.Column < b.Column)
	})
}
