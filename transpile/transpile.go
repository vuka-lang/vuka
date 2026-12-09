// Package transpile turns Vuka source into Go.
//
// Vuka is Go plus a small set of constructs. Each one is found at token level and
// lowered to plain Go; everything else passes through untouched, to be parsed and
// type-checked by the installed Go toolchain's own go/parser and go/types. So a
// new Go release's syntax works in Vuka without a Vuka release.
package transpile

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"strings"
)

// RuntimePath is the import path of the package holding Result and Option.
const RuntimePath = "github.com/vuka-lang/vuka/v2"

// RuntimeVersion is the runtime version the code Vuka generates needs.
const RuntimeVersion = "v2.0.0"

// File is one source file of a package: a .vuka file to transpile, or a .go file
// in the same package.
type File struct {
	Name string // base name: "shapes.vuka", "util.go"
	Src  []byte
}

// IsVuka reports whether f is Vuka source.
func (f File) IsVuka() bool { return strings.HasSuffix(f.Name, ".vuka") || f.IsTemplate() }

// Options configure Package.
type Options struct {
	// IncompleteCalls preserves calls missing arguments for editor recovery.
	// Run without it first to obtain the normal missing-argument diagnostics.
	IncompleteCalls bool

	// Importer resolves imports when a package has to be type-checked
	// (overloads, ?, match, Result and Option). Nil uses go/importer's source
	// importer.
	Importer types.Importer
	// Path maps a file name to the path written into //line directives and
	// errors. Nil uses the name.
	Path func(name string) string
	// Bare emits no header and no line directives, and keeps the source's
	// lines and layout, so a .vuka file without Vuka constructs comes out
	// byte-identical. Otherwise the Go is gofmt'd and readable, with line
	// directives where its lines stop following the source.
	Bare bool
	// Dir is the package's directory, where vuka.File literals are looked up.
	// Empty skips the check that they exist.
	Dir string
	// ModuleRoot is the main module directory for @/ island imports.
	ModuleRoot string
	// ImportPath is the package's import path, for vuka.Decl and vuka.File.
	// Empty uses the package name.
	ImportPath string
	// Templ finds a .templ file (an absolute path) of another package of the
	// module, for a vuka.File naming one in a subdirectory. Nil makes such a
	// File an error.
	Templ func(path string) (TemplFile, error)
	// TemplRegistry is the package that records the components of a .templ
	// file a vuka.File names: the generated code calls its
	// Register(key string, components ...Component), Component being
	// struct{Name string; Func any; Params []string}. Empty embeds .templ
	// files as plain files. The vuka command's templ plugin sets
	// github.com/vuka-lang/ui/v2/templx.
	TemplRegistry string
	// Scopes names the package's scoped declarations: a type, whose
	// methods' JSX is its markup, or a function, each with its scope id.
	// Every element their JSX writes (not a component's tag, whose own
	// markup is its own) carries data-vk-s="<id>", a static attribute of the
	// markup, for stylesheets scoped to it. The vuka command fills it from
	// web.Style and the like.
	Scopes map[string]string
	// Contexts are the context processors of each package main the
	// package is linked into (web.ContextProcessors): a bare name naming
	// nothing else that is one of their variables reads it,
	// web.Var[T](ctx, "name"). Empty for a package no main of its module
	// imports, a library's.
	Contexts []Context
	// NoImplicitCtx turns the render's implicit ctx off: a call in markup
	// one context.Context short is E0162, as any other short call, and
	// authority is written in the source. vuka.toml's [compile] table sets
	// it for a module (implicit_ctx = false).
	NoImplicitCtx bool
	// AssumeClient names a .vuka.html file of the package compiled as if
	// its struct had @ui.Client, for vuka explain client: its errors are
	// everything the client tier refuses in it.
	AssumeClient string
	// WrapErrors makes vet warn on a bare ? on a call into another
	// package, asking for context: ?("…"). vuka.toml's [vet] table sets it
	// for a module (wrap_errors = true).
	WrapErrors bool
}

// TemplFile is a .templ file of another package: its import path and the Go
// templ generates for it.
type TemplFile struct {
	ImportPath string
	Go         []byte
}

// Output is the Go generated for one .vuka file.
type Output struct {
	Name   string // the .vuka file
	GoName string // the generated file, GoName(Name)
	Src    []byte
	// Map relates Src to the source: every character when bare, each node's
	// first token otherwise.
	Map *SourceMap
	// Body is where the source's own lines end in bare Src. Before it, line n
	// of Src is line n of the .vuka file; after it comes code Vuka adds:
	// attribute checks, statics, wrappers. 0 when not bare.
	Body int
	// Files are the vuka.File literals in the source.
	Files []FileRef
	// Names are the package's overloads, each Go name (areaCircle) and the
	// name the source writes (area); nil when it has none.
	Names map[string]string
	// Declares reports that the file registers declarations at init: a
	// declarer (func(*vuka.Decl)) or a composed decorator (which may hold
	// declarers) on a function, or a type decorator (func(*vuka.Type)) or a
	// composed decorator on a type. Call decorators and typed attributes
	// alone don't count. Build tools link such packages into main.
	Declares bool
	// Vars are the context processors' variables the file reads by name;
	// Available every one it may read.
	Vars, Available []VarRead
	// Warnings are what vuka vet reports about the file (W codes).
	Warnings ErrorList
	// Hints are what the editor suggests, never an error or a warning: a
	// component that qualifies for @ui.Client (H0372), with the fix.
	Hints ErrorList
	// Unwrapped are the calls in its markup returning (T, error), each
	// its T there.
	Unwrapped []Unwrap
	// Implicit are the calls in its markup given the render's ctx.
	Implicit []ImplicitCtx
	// Lets are the names its scoped slots' let declares, typed.
	Lets []SlotLet
	// VariantMethods are its methods on value-enum variants, each lowered
	// to a function the enum's one method of the name calls.
	VariantMethods []VariantMethod
	// Matches are its match statements.
	Matches []Match
	// GraphQLArgs are the non-null arguments of the GraphQL operations
	// and field methods it declares: parameters of a value type.
	GraphQLArgs []GraphQLArg
}

// GraphQLArg is a GraphQL argument a parameter of a value type makes
// non-null (Int!): what earlier releases made nullable.
type GraphQLArg struct {
	Pos   token.Position // the parameter
	Field string         // its operation or field method: Pets, User.Orders
	Param string
	Type  string // its Go type, as the file writes it
}

// FileRef is a vuka.File literal: where it is in the .vuka source (quotes
// included), the file it names, and for a .templ file its components.
type FileRef struct {
	Off, End   int
	Path       string // absolute when the package has a directory
	Components []TemplComponent
}

// TemplComponent is a component of a .templ file and its parameters' names.
type TemplComponent struct {
	Name   string
	Params []string
}

// Result is a transpiled package.
type Result struct {
	Files []Output
	Attrs []Attr // every attribute, in file order
	// Calls is the package's CallsGoName: a typed adapter for each
	// signature its call decorators wrap (vuka.RegisterAdapter), which
	// vuka.Wrap uses in place of reflection; nil when none.
	Calls []byte
}

// CallsGoName is the file holding a package's call adapters (Result.Calls).
const CallsGoName = "vuka_calls_gen.go"

// GoName is the name of the Go file generated for a .vuka file, or for a
// .vuka.html file: x_html.go. A name the go command wouldn't compile is
// renamed: a folder route's parameter, [id].vuka.html or [path...].vuka,
// is param_id_html.go or param_path_vuka.go (Go file names have no
// brackets), and _layout.vuka.html, which go would ignore, is
// private_layout_html.go.
func GoName(name string) string {
	if base, ok := strings.CutSuffix(name, ".vuka.html"); ok {
		return goBase(base) + "_html.go"
	}
	base := strings.TrimSuffix(name, ".vuka")
	if strings.HasSuffix(base, "_test") {
		return goBase(strings.TrimSuffix(base, "_test")) + "_vuka_test.go"
	}
	return goBase(base) + "_vuka.go"
}

// goBase is a source's base name as a Go file's: see GoName.
func goBase(base string) string {
	if inner, ok := strings.CutPrefix(base, "["); ok {
		inner, _ = strings.CutSuffix(inner, "]")
		inner, _ = strings.CutSuffix(inner, "...")
		return "param_" + inner
	}
	if strings.HasPrefix(base, "_") {
		return "private" + base
	}
	return base
}

type fileState struct {
	name, path string
	src        []byte
	vuka       bool
	html       *htmlFile        // a .vuka.html file's
	mfns       map[int]*jsxTree // a host template's markup func literals, by where their func is (irmfunc.go)
	lines      lineIndex

	attrs       []*Attr
	unimported  map[string]*unimported // E0215, by the package name
	bundles     []*bundleDecl
	tries       []*try
	touched     []span // this round: the statements a ? rewrote, in src offsets
	seq         int    // orders the text lowerings insert at one offset
	mainDone    bool   // its main runs through main_ (a ? in main)
	tryWarns    ErrorList
	tryVetDone  bool
	matches     []*matchStmt
	jsx         []*jsxTree
	jsxReported bool                  // E0151 is reported: markup outside a .vuka.html file's markup
	streams     map[string]*streamUse // the stream containers its markup lowered, by field (streams.go)

	fixed    edits          // decided rewrites, in src offsets
	cur      edits          // this round's: fixed plus placeholders
	body     int            // length of text before the trailer
	trailer  string         // generated after the source: typed attribute checks, decorator wrappers
	tsegs    []segment      // where each piece of the trailer comes from
	deco     genWriter      // the decorator wrappers
	syncGen  genWriter      // the synced-state registration (syncstate.go)
	decoBase int            // where they start in the trailer
	decos    []any          // *funcDeco and *typeDeco, in source order
	regs     []registration // this render's registry decorators' calls (decorate.go)
	text     []byte

	ast          *ast.File
	tf           *token.File
	parents      map[ast.Node]ast.Node
	trackedTypes bool            // its shape struct's tracked fields are Assigns (tracked.go)
	tracked      map[string]bool // those fields
	writeDone    map[int]bool    // the state writes lowered or refused, by offset (writes.go)
	readsVars    bool            // the file names a context processor's variable (contextvars.go)
	mayRoute     bool            // it may call route or routePath (routes.go)
	readsDirect  bool            // and may read one's value directly: auth.Can (contextvet.go)
	varReads     []VarRead       // the reads lowered

	done          map[int]bool  // src offsets of identifiers already rewritten or reported
	attached      map[int]bool  // the Load and Save calls of a form type given ui.Attach, by offset (forms.go)
	partsDone     bool          // its parts are decided (parts.go)
	unwrapped     map[span]bool // the markup's calls unwrapped or reported, by src span (unwrap.go)
	unwraps       []Unwrap      // the calls unwrapped
	matchInfos    []Match       // the match statements lowered
	ctxDone       map[span]bool // the markup's calls given ctx or left as they are (implicit.go)
	implicit      []ImplicitCtx // the calls given ctx
	bindDone      map[int]bool  // the markup's statements checked, by offset (bindings.go)
	lazies        []int         // the names bound lazily, by offset
	qualified     bool          // this round qualified bare names of its markup (resolveBare)
	susBindings   map[int]*jsxElem
	partStmts     map[int]bool // statements binding a deferred method inside a <ui.Suspense>, by offset (parts.go)
	susWarnings   ErrorList
	susGroups     map[*jsxElem][]string // a live component's boundaries: the groups each waits for (suspenselive.go)
	ambigWarns    ErrorList             // markup calls both fits compile for (W0108, implicit.go)
	attrWarns     ErrorList             // on… handlers in a templ.Attributes nothing binds (W0112, jsxlive.go)
	pushWarns     ErrorList             // pushes losing their writes, reads that write (W0113, W0114, push.go)
	hiddenWarns   ErrorList             // model on an <input type="hidden"> (W0115, forms.go)
	derivedWarns  ErrorList             // ui.Derived deprecates with one state (W0117, derived.go)
	singleWarns   ErrorList             // ui's single field attributes, the tags' earlier spelling (W0314, fieldsingle.go)
	liveKeyWarns  ErrorList             // Key naming a field the URL sets (W0315, livekey.go)
	derivedWarned bool
	hiddenSeen    map[int]bool // the offsets hiddenWarns holds, so a second parse adds none
	susChecked    bool         // its <ui.Suspense>s are checked (suspense.go)
	awaitDone     bool         // its <ui.Await>s are checked (await.go)
	rt            string       // the name the runtime is imported as; "" until needed
	target        *jsxTarget   // what its JSX lowers to; nil until its first JSX
	scope         string       // the scope id of the declaration being scanned (Options.Scopes)
	declOff       int          // the top-level declaration being scanned: where it starts
	eng           *engine
	pkgEnd        int // offset just after the package clause's name
	dotImps       bool

	decorated map[int]string // declaration offset → the decorated function's name
	wrapped   bool           // an around decorator's wrap of a body changed this round
	files     []*fileLit     // embedded vuka.File literals, by offset

	bare           bool
	keepGuards     bool // an unlowered match keeps its guards in place (Uses: not type-checked)
	statics        []*staticDecl
	staticFuncs    []*staticFunc
	static         genWriter // the statics' declarations
	staticErrs     []*Error
	autoImports    map[string]string // packages the generated Go imports that the source doesn't, by path: their names
	enums          []*enumDecl
	variantMethods []VariantMethod     // its methods on value-enum variants (enummethods.go)
	enumGen        genWriter           // the enums' generated methods
	liveLits       []*liveLit          // its ui.Live{…} literals (livekey.go)
	liveKeyGen     genWriter           // and the BroadcastKey methods they declare
	islandGen      genWriter           // imported islands' props types
	fieldGen       genWriter           // the field attributes' registrations
	graphqlGen     genWriter           // the package's GraphQL registrations (graphql.go)
	optionsGen     genWriter           // the methods its Push and Options steps name, registered (push.go)
	loaderGen      genWriter           // its @graphql.Loader types (graphqlloader.go)
	renamed        map[int]string      // functions Go names otherwise, by their names' src offsets: a loader's
	fieldsOn       bool                // field attributes are registered: from the first round on
	scannedImports map[string]string   // import path → name, for the enums' methods
	spellings      []spelling          // rewritten expressions, for messages
	stateDone      map[int]bool        // src offsets of state reads and writes lowered or checked (state.go)
	exprIdx        map[[2]int]ast.Expr // this round's expressions by their spans (exprAt)
	exprIdxOf      *ast.File           // the syntax tree exprIdx indexes
	froms          *[]*fromAttr        // its @ui.From attributes, once found (derived.go)
	deriveOrder    map[string][]*fromAttr
	underivedDone  bool
	showsChecked   bool // its show={…} and transition={…} are checked (showattr.go)
	innerChecked   bool // its innerHTML={…} are checked (innerhtml.go)

	client        *clientComp // its struct's @ui.Client lowering (client.go)
	clientChecked bool
	hintDone      bool      // whether its markup qualifies for @ui.Client is decided (clienthint.go)
	hints         ErrorList // and the hint saying so
	omitChecked   bool      // its name?={…} are checked (omitzero.go)
}

// spell records that gen, as messages quote it, is src at src offset off.
func (f *fileState) spell(gen, src string, off int) {
	f.spellings = append(f.spellings, spelling{gen: gen, src: src, line: f.at(off).Line})
}

// at is the position of a src offset.
func (f *fileState) at(off int) token.Position {
	if f.html != nil {
		return f.html.lines.pos(f.path, f.html.toSrc(off)) // the template file's own
	}
	return f.lines.pos(f.path, off)
}

// pos is the position, in the file as written, of an offset in this round's text.
func (f *fileState) pos(off int) token.Position {
	if off >= f.body {
		rel := off - f.body
		for _, s := range f.tsegs {
			if rel >= s.gen && rel < s.gen+s.genLen {
				if s.copy {
					return f.at(s.src + rel - s.gen)
				}
				return f.at(s.src)
			}
		}
	}
	return f.at(f.cur.toOrig(min(off, f.body)))
}

func (f *fileState) off(p token.Pos) int { return f.tf.Offset(p) }

// orig is the src offset of a position in this round's AST. A position in the
// trailer maps through the piece it is in.
func (f *fileState) orig(p token.Pos) int {
	off := f.off(p)
	if off >= f.body {
		rel := off - f.body
		for _, s := range f.tsegs {
			if rel >= s.gen && rel < s.gen+s.genLen {
				if s.copy {
					return s.src + rel - s.gen
				}
				return s.src
			}
		}
	}
	return f.cur.toOrig(off)
}

// lowerable reports whether the node at p is source Vuka lowers: the body,
// or a static's initializer, copied into the trailer.
func (f *fileState) lowerable(p token.Pos) bool {
	if f.off(p) < f.body {
		return true
	}
	o := f.orig(p)
	return f.inStaticInit(o, o) || f.inFieldAttr(o, o)
}

// bodyEdits are the rewrites applied in place: all but those inside statics'
// initializers, which renderStatics applies.
func (f *fileState) bodyEdits() edits {
	if len(f.statics) == 0 && !f.fieldsOn {
		return f.fixed
	}
	var out edits
	for _, e := range f.fixed {
		if !f.inStaticInit(e.start, e.end) && !f.inFieldAttr(e.start, e.end) {
			out = append(out, e)
		}
	}
	return out
}

func (f *fileState) nodePos(p token.Pos) token.Position { return f.pos(f.off(p)) }

func (f *fileState) nodeText(n ast.Node) string {
	return string(f.text[f.off(n.Pos()):f.off(n.End())])
}

func (f *fileState) add(start, end int, text string) {
	if strings.Contains(text, "\x01") {
		f.fixed = append(f.fixed, markedEdit(start, end, text))
		return
	}
	f.fixed = append(f.fixed, edit{start: start, end: end, text: text})
}

func (f *fileState) insert(off int, text string, prio int) {
	f.fixed = append(f.fixed, edit{start: off, end: off, text: text, prio: prio})
}

// attrEdits turns every attribute into comments in place.
func (f *fileState) attrEdits() {
	for _, a := range f.attrs {
		f.fixed = append(f.fixed, edit{start: a.start, end: a.end, text: a.replacement(f.src)})
	}
}

// makeTrailer writes what follows the source: a check that makes Go type-check
// each typed attribute, then the decorator wrappers.
func (f *fileState) makeTrailer(bare bool) {
	var w genWriter
	for _, a := range f.attrs {
		if a.kind != attrTyped && a.kind != attrParam {
			continue
		}
		if w.len() == 0 && len(f.src) > 0 && f.src[len(f.src)-1] != '\n' {
			w.gen("\n", a.start)
		}
		prefix, expr := a.check(f.src)
		w.gen("\n"+prefix, a.start)
		if !bare {
			p := a.Pos
			p.Column++
			w.gen(lineDirective(p), a.start)
		}
		f.copySrc(&w, expr, a.nameStart)
		if a.called {
			w.gen("()", a.end)
		}
		w.gen("\n", a.end)
	}
	f.renderStatics()
	if (f.deco.len() > 0 || f.static.len() > 0 || f.enumGen.len() > 0 || f.liveKeyGen.len() > 0 || f.islandGen.len() > 0 || f.graphqlGen.len() > 0 || f.loaderGen.len() > 0 || f.optionsGen.len() > 0 || f.fieldsOn || f.syncNeeded()) && w.len() == 0 && len(f.src) > 0 && f.src[len(f.src)-1] != '\n' {
		w.gen("\n", len(f.src))
	}
	w.append(&f.enumGen)
	w.append(&f.liveKeyGen)
	w.append(&f.islandGen)
	w.append(&f.static)
	w.append(&f.loaderGen)
	f.renderFieldAttrs()
	w.append(&f.fieldGen)
	f.syncGen = genWriter{}
	f.renderSyncFields(&f.syncGen)
	w.append(&f.syncGen)
	w.append(&f.graphqlGen)
	w.append(&f.optionsGen)
	f.decoBase = w.len()
	w.append(&f.deco)
	f.trailer, f.tsegs = w.String(), w.segs
}

// build produces this round's text: the decided rewrites, plus a placeholder for
// every construct not lowered yet that still lets the package type-check.
func (f *fileState) build() {
	if len(f.statics) > 0 || f.fieldsOn || f.syncNeeded() {
		f.makeTrailer(f.bare)
	}
	cur := append(edits(nil), f.bodyEdits()...)
	for _, t := range f.tries {
		if !t.done {
			cur = append(cur, edit{start: t.off, end: t.end()})
		}
	}
	for _, m := range f.matches {
		if m.done {
			continue
		}
		v := "__m" + itoa(m.n)
		cur = append(cur,
			edit{start: m.start, end: m.subj.start, text: "if " + v + " := "},
			edit{start: m.subj.end, end: m.lbrace + 1, text: "; false { _ = " + v + ";"})
		for _, c := range m.cases {
			if f.keepGuards && c.guard.start >= 0 {
				cur = append(cur,
					edit{start: c.start, end: c.guard.start, text: "} else if false && ("},
					edit{start: c.guard.end, end: c.colon + 1, text: ") {"})
				continue
			}
			cur = append(cur, edit{start: c.start, end: c.colon + 1, text: "} else if false {"})
		}
	}
	for _, t := range f.jsx {
		if !t.done {
			cur = append(cur, f.jsxEdits(t, false)...)
		}
	}
	if c := f.client; c != nil && c.ready && !c.failed && c.written != c.tplKey() {
		f.makeTrailer(f.bare) // the frames' templates and the mount's values the write captured
	}
	f.cur = cur.nest(f.src).sorted()
	body := f.cur.apply(f.src, nil)
	f.body = len(body)
	f.text = append(body, f.trailer...)
}

func (f *fileState) parse(fset *token.FileSet, errs *ErrorList) bool {
	file, err := parser.ParseFile(fset, f.path, f.text, parser.ParseComments)
	if err != nil {
		f.syntaxErrors(err, errs)
		return false
	}
	f.ast, f.tf = file, fset.File(file.Pos())
	f.parents = map[ast.Node]ast.Node{}
	var stack []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if len(stack) > 0 {
			f.parents[n] = stack[len(stack)-1]
		}
		stack = append(stack, n)
		return true
	})
	return true
}

// attach finds the declaration each attribute annotates.
func (f *fileState) attach() {
	for _, a := range f.attrs {
		if a.Field {
			f.attachField(a)
			continue
		}
		if a.Param {
			f.attachParam(a)
			continue
		}
		off := f.cur.fromOrig(a.declOff)
		for _, d := range f.ast.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if f.off(d.Type.Func) == off {
					a.decl, a.Decl = d, declKey(d)
					a.regs = nil
					if d.Type.TypeParams == nil && (d.Recv == nil || !genericRecv(d)) {
						r := regDecl{off: f.orig(d.Name.Pos()), name: d.Name.Name}
						r.name = srcIdent(f.src, r.off)
						if n, ok := f.renamed[r.off]; ok {
							r.name = n
						}
						if d.Recv != nil && len(d.Recv.List) > 0 {
							t := d.Recv.List[0].Type
							r.recv, r.recvBase = string(f.src[f.orig(t.Pos()):f.orig(t.End())]), recvBase(d)
						}
						a.regs = []regDecl{r}
					}
				}
			case *ast.GenDecl:
				if f.off(d.TokPos) == off {
					a.decl, a.Decl = d, genName(d)
					a.regs = nil
					if d.Tok == token.TYPE {
						for _, s := range d.Specs {
							if ts := s.(*ast.TypeSpec); ts.TypeParams == nil && !ts.Assign.IsValid() && ts.Name.Name != "_" {
								a.regs = append(a.regs, regDecl{off: f.orig(ts.Name.Pos()), name: ts.Name.Name, typ: true})
							}
						}
					}
				}
			}
		}
	}
}

// attachParam finds the function and parameter a precedes.
func (f *fileState) attachParam(a *Attr) {
	off := f.cur.fromOrig(a.paramOff)
	for _, d := range f.ast.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || f.off(fd.Type.Params.Opening) > off || f.off(fd.Type.Params.Closing) < off {
			continue
		}
		i := 0
		for _, field := range fd.Type.Params.List {
			if len(field.Names) == 0 {
				if f.off(field.Type.Pos()) == off {
					a.decl, a.Decl, a.ParamIndex, a.declOff = fd, declKey(fd), i, f.orig(fd.Type.Func)
				}
				i++
			}
			for _, n := range field.Names {
				if f.off(n.Pos()) == off {
					a.decl, a.Decl, a.ParamIndex, a.declOff = fd, declKey(fd), i, f.orig(fd.Type.Func)
				}
				i++
			}
		}
	}
}

func genName(d *ast.GenDecl) string {
	if len(d.Specs) == 0 {
		return ""
	}
	switch s := d.Specs[0].(type) {
	case *ast.TypeSpec:
		return s.Name.Name
	case *ast.ValueSpec:
		return s.Names[0].Name
	}
	return ""
}

func (f *fileState) emit(bare bool, extra string, extraSegs []segment) ([]byte, *SourceMap, int) {
	all := f.bodyEdits().nest(f.src).sorted()
	var after func(int) string
	if !bare {
		after = func(off int) string { return lineDirective(f.at(off)) }
	}
	var b bytes.Buffer
	m := &SourceMap{}
	if !bare {
		fmt.Fprintf(&b, "// Code generated by vuka from %s. DO NOT EDIT.\n\n//line %s:1:1\n", filepath.Base(f.name), f.path)
		m.add(0, []segment{{genLen: b.Len()}})
	}
	body, segs := all.applyMap(f.src, after)
	m.add(b.Len(), segs)
	b.Write(body)
	bodyEnd := b.Len()
	m.add(b.Len(), f.tsegs)
	b.WriteString(f.trailer)
	m.add(b.Len(), extraSegs)
	b.WriteString(extra)
	m.spellings = f.spellings
	return b.Bytes(), m, bodyEnd
}

// Package transpiles one package: its .vuka files, plus any .go files that share
// the package (read for type information, never rewritten).
func Package(files []File, opts Options) (*Result, error) {
	var h *compileHints
	for {
		res, again, err := compile(files, opts, h)
		if again == nil {
			return res, err
		}
		h = again
	}
}

// compileHints is what one compile learnt from the types for the next to
// read its files with.
type compileHints struct {
	ctx     map[string]bool   // template files whose markup gets the render's ctx (implicit.go)
	goFuncs map[string]string // func literals set on a component's prop of a func type not returning Node, by position: Go, not markup — the prop's type (markupfn.go)
}

// compile is Package, read with what earlier compiles learnt; again is
// what this one learnt, when it compiled nothing.
func compile(files []File, opts Options, h *compileHints) (*Result, *compileHints, error) {
	var errs ErrorList
	if h == nil {
		h = &compileHints{}
	}
	e := &engine{forceCtx: maps.Clone(h.ctx), goFuncs: maps.Clone(h.goFuncs), imp: opts.Importer, errs: &errs, bare: opts.Bare, incompleteCalls: opts.IncompleteCalls, dir: opts.Dir, moduleRoot: opts.ModuleRoot, importPath: opts.ImportPath, templ: opts.Templ, templRegistry: opts.TemplRegistry, scopes: opts.Scopes, noImplicit: opts.NoImplicitCtx, wrapErrors: opts.WrapErrors, assumeClient: opts.AssumeClient}
	if e.imp == nil {
		e.impFset = token.NewFileSet()
		e.imp = importer.ForCompiler(e.impFset, "source", nil)
	}
	e.loadContexts(opts.Contexts)
	files = e.headerViews(files, opts.Path, len(files))
	e.srcs = files
	e.detectSelfTarget(files)
	e.declaredIslands = declaredIslands(files)
	for _, file := range files {
		if e.brokenScripts[file.Name] {
			continue // reported: read any further, its other errors are that one's
		}
		f := &fileState{name: file.Name, path: file.Name, src: file.Src, vuka: file.IsVuka(),
			lines: newLineIndex(file.Src), done: map[int]bool{}, bare: opts.Bare, eng: e}
		if opts.Path != nil {
			f.path = opts.Path(file.Name)
		}
		if file.IsTemplate() && !e.template(f, files) {
			continue
		}
		f.readsVars = f.vuka && e.ctx.mayRead(f.src)
		f.mayRoute = f.vuka && mayRoute(f.src)
		f.readsDirect = f.vuka && e.ctx != nil && mayReadDirect(f.src)
		if f.vuka {
			f.scan(&errs)
			f.scanLiveLits(&errs)
			e.islandImports(f, &errs)
			e.islandPages(f, files)
			f.attrEdits()
			f.makeTrailer(opts.Bare)
			e.vuka = append(e.vuka, f)
		}
		e.files = append(e.files, f)
	}
	if err := errs.err(); err != nil {
		return nil, nil, err
	}
	if len(e.vuka) == 0 {
		return &Result{}, nil, nil
	}
	e.run()
	if e.recompile {
		return nil, &compileHints{ctx: e.forceCtx, goFuncs: e.goFuncs}, nil
	}
	e.foldKnockOns()
	if err := errs.err(); err != nil {
		return nil, nil, err
	}
	e.writePlainEmbeds()
	if !e.parseAll(false) {
		return nil, nil, errs.err()
	}
	for _, f := range e.vuka {
		f.attach()
	}

	warns := e.warns
	res := &Result{}
	var names map[string]string
	for _, s := range e.sets {
		for _, o := range s.list {
			if names == nil {
				names = map[string]string{}
			}
			names[o.mangled] = s.name
		}
	}
	for _, f := range e.vuka {
		extra, segs := f.exports(opts.Bare, &errs)
		src, m, body := f.emit(opts.Bare, extra, segs)
		src = f.dropUnusedImports(src)
		res.Files = append(res.Files, Output{Implicit: f.implicitOf(), Name: f.name, GoName: GoName(f.name), Src: src, Map: m, Body: body, Files: e.fileRefs(f), Names: names, Declares: f.declares() || e.embedsDeclaring(f) || f.islandGen.len() > 0 || f.graphqlGen.len() > 0, Vars: f.readsOf(), Available: e.available(), Warnings: warns[f], Hints: f.hints, Unwrapped: f.unwrapsOf(), Lets: f.letsOf(), VariantMethods: f.variantMethodsOf(), Matches: f.matchesOf(), GraphQLArgs: e.gqlArgs[f]})
		for _, a := range f.attrs {
			res.Attrs = append(res.Attrs, *a)
		}
		if !opts.IncompleteCalls {
			if off, msg, bad := unparsed(src, m); bad {
				d := errs.add("E0001", f.at(off), "vuka produced Go that doesn't parse here: %s", msg)
				d.help("this is a bug in vuka: please report it with this file at https://github.com/vuka-lang/vuka/issues")
			}
		}
	}
	if err := errs.err(); err != nil {
		return nil, nil, err
	}
	defer func() {
		for i, f := range e.vuka {
			if f.html != nil && i < len(res.Files) {
				f.html.remap(res.Files[i].Map)
			}
		}
	}()
	if !opts.Bare {
		srcs, maps := make([][]byte, len(res.Files)), make([]*SourceMap, len(res.Files))
		for i, o := range res.Files {
			srcs[i], maps[i] = o.Src, o.Map
		}
		srcs, maps = e.tidy(srcs, maps)
		for i := range res.Files {
			res.Files[i].Src, res.Files[i].Map, res.Files[i].Body = srcs[i], maps[i], 0
		}
	}
	res.Calls = e.callAdapters(res.Files, files)
	return res, nil, nil
}

// Syntax reports the errors in one .vuka file that need nothing but the file
// and, for JSX, the packages it imports: Vuka's syntax, and Go's in what the
// file becomes, with no package to type-check. They are the errors Package
// reports for the file when it reports any of its syntax. opts are as for
// Package; only Importer (for JSX's target), Path, Bare and Scopes matter.
// A template file needs others, the package's other files: its package
// clause, imports and the type of its main template come from them.
func Syntax(file File, opts Options, others ...File) ErrorList {
	var errs ErrorList
	e := &engine{imp: opts.Importer, errs: &errs, bare: opts.Bare, dir: opts.Dir, moduleRoot: opts.ModuleRoot, importPath: opts.ImportPath, scopes: opts.Scopes}
	if e.imp == nil {
		e.imp = importer.ForCompiler(token.NewFileSet(), "source", nil)
	}
	all := e.headerViews(append([]File{file}, others...), opts.Path, 1)
	if len(errs) > 0 {
		return errs
	}
	file, e.srcs = all[0], all
	f := &fileState{name: file.Name, path: file.Name, src: file.Src, vuka: true,
		lines: newLineIndex(file.Src), done: map[int]bool{}, bare: opts.Bare, eng: e}
	if opts.Path != nil {
		f.path = opts.Path(file.Name)
	}
	e.detectSelfTarget(all)
	if file.IsTemplate() && !e.template(f, all) {
		return errs
	}
	f.scan(&errs)
	f.scanLiveLits(&errs)
	if len(errs) == 0 {
		f.attrEdits()
		f.makeTrailer(opts.Bare)
		f.build()
		f.parse(token.NewFileSet(), &errs)
	}
	_ = errs.err() // sorts
	return errs
}

// headerViews are files with each template file read as the header form
// reads it (HeaderView); a template file's script form broken is an error
// of e when it is one of the first n files.
func (e *engine) headerViews(files []File, path func(string) string, n int) []File {
	out := files
	for i, file := range files {
		if !file.IsTemplate() {
			continue
		}
		src, script, err := headerView(file.Src)
		if err != nil {
			if i < n {
				err.Pos.Filename = file.Name
				if path != nil {
					err.Pos.Filename = path(file.Name)
				}
				*e.errs = append(*e.errs, err)
				if e.brokenScripts == nil {
					e.brokenScripts = map[string]bool{}
				}
				e.brokenScripts[file.Name] = true
			}
			continue
		}
		if !script {
			continue
		}
		if len(out) > 0 && &out[0] == &files[0] {
			out = append([]File(nil), files...)
		}
		out[i].Src = src
	}
	return out
}
