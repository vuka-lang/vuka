package transpile

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
)

// runtimeNames are the names Vuka code uses unqualified for the runtime package.
var runtimeNames = map[string]bool{"Result": true, "Option": true, "Ok": true, "Err": true, "Some": true, "None": true}

// completionPlaceholder is the member the language server writes after a
// selector's dot while it is being typed. Code naming it is mid-edit:
// nothing is reported about it, and the selector is left as written.
const completionPlaceholder = "__vuka_complete"

// engine lowers a package in rounds. Each round rebuilds every file's text from
// the source, the rewrites decided so far, and placeholders for the rest; parses
// and type-checks it; and decides whatever has become decidable. A construct is
// decidable once the types it depends on are known: in `x := f()?; match x {…}`
// the match waits for the round in which x has a type.
type engine struct {
	files, vuka     []*fileState
	imp             types.Importer
	impFset         *token.FileSet // the default importer's, where its objects are declared
	openEnums       map[*types.TypeName]bool
	serverFns       map[string]*serverFn // the package's @ui.Server functions, by name (server.go)
	defaultsChecked bool                 // the package's props' defaults are checked (defaults.go)
	defaultErrs     map[token.Pos]bool   // the fields whose defaults are reported
	errs            *ErrorList
	bare            bool
	incompleteCalls bool
	moduleRoot      string
	dir             string
	importPath      string
	templ           func(string) (TemplFile, error)
	templRegistry   string
	scopes          map[string]string         // Options.Scopes
	tplImports      map[string]string         // packages of .templ files in subdirectories → their names in generated code
	nfiles          int                       // embedded files so far, naming their variables
	targets         map[string]*types.Package // import paths → the JSX target there, or nil
	islands         map[string]*islandImport  // imported island components, by name
	declaredIslands map[string]bool           // the package's @ui.Island types
	targetErrs      map[string]error          // imports that didn't load, looking for one
	selfJSX         bool                      // this package declares VukaJSX: its JSX lowers to itself
	selfNames       map[string]bool           // its package-level names, for a self-target before type-checking
	ctx             *ctxVars                  // the context processors' variables (Options.Contexts)
	warns           map[*fileState]ErrorList  // and the warnings about them (contextvet.go)
	srcs            []File                    // the package's files, as read
	importPaths     map[string]string         // pathFor's answers, by file and name

	declared      map[string]bool               // package-level names
	errFuncs      map[string]bool               // per function: whether ? names its error err
	typeNames     map[string]bool               // package-level type names
	registries    map[*types.Package]*types.Var // each package's registry, nil for none (decorate.go)
	schemas       map[string]*schemaInfo        // struct types declaring a schema method, by name (schema.go)
	genericEmbeds map[string]bool               // types embedding a generic or another package's type
	plainEmbeds   []plainEmbed                  // embedded types plain Go writes as others
	members       map[string]bool               // Type.field and Type.method names
	methodNames   map[string]bool               // Type.method names
	typed         bool                          // the package is type-checked every round
	sets          map[string]*overloadSet
	funcs         map[string]*overloadSet
	methods       map[string]*overloadSet
	mnames        map[string]bool
	pending       map[*fileState]map[int]string // runtime calls whose type can't be inferred yet
	refErrs       map[*fileState]*refErrs       // field references naming no field, so far

	fset       *token.FileSet
	pkg        *types.Package
	info       *types.Info
	typeErrs   []types.Error
	keptKeys   map[string]string          // @ui.Keep keys → the field kept under each (derived.go)
	helpers    map[string]map[string]bool // each package's ui.RegisterHelper functions, by name: whether a twin is given by hand (client.go)
	twins      map[string]*derivedTwin    // the helpers' twins derived from their bodies, by name (clienthelper.go)
	helperPkgs map[string]*engine         // other packages' Go, type-checked for their helpers' bodies
	progress   bool

	graphqlDone bool         // the GraphQL registrations are written (graphql.go)
	optionsDone bool         // the methods Push and Options steps name are registered (push.go)
	straysDone  bool         // timing attributes off a page's or component's methods are reported (parts.go)
	loaders     []*gqlLoader // the package's @graphql.Loader functions (graphqlloader.go)
	gqlWarns    map[*fileState]ErrorList
	gqlArgs     map[*fileState][]GraphQLArg // the non-null arguments, by the file declaring their function (graphql.go)

	syncRecs    map[string]map[string]string // one state: shape type → synced State fields → why (syncstate.go)
	syncProps   map[string]map[string]string // shape type → Go-touched exported State props → why
	syncEdges   map[string]syncEdge          // states handed to State-typed props, deduped
	goStateInfo *types.Info                  // the round whose .go files' state uses are classified

	brokenScripts map[string]bool   // template files whose script form is reported broken
	forceCtx      map[string]bool   // template files whose markup gets the render's ctx (implicit.go)
	noImplicit    bool              // markup gets no implicit ctx (Options.NoImplicitCtx)
	goFuncs       map[string]string // component props' func literals that are Go, by position (markupfn.go)
	recompile     bool              // one more does: the package compiles again
	fallTargets   map[string]bool   // whether each JSX target declares Fallthrough (forward.go)
	wrapErrors    bool              // vet a bare ? on a call into another package (Options.WrapErrors)
	assumeClient  string            // the file compiled as if it had @ui.Client (Options.AssumeClient)
}

func (e *engine) run() {
	e.pending = map[*fileState]map[int]string{}
	e.refErrs = map[*fileState]*refErrs{}
	for round := 0; round < 100; round++ {
		e.progress = false
		if !e.parseAll(round == 0) {
			return
		}
		if round == 0 {
			e.prepare()
			if len(*e.errs) > 0 {
				return
			}
		}
		e.qualify()
		if e.progress {
			continue
		}
		if !e.needsTypes() {
			return
		}
		e.check()
		if e.oldRuntime() {
			return
		}
		if e.unusedRuntime() {
			e.progress = true
			continue
		}
		e.resolveSelfTargets()
		nkeys := len(*e.errs)
		keyed := e.lowerLiveKeys()
		if len(*e.errs) > nkeys {
			break
		}
		if keyed {
			// The methods type-check, and BroadcastKey is the type's, before
			// anything is decided from its method set.
			e.progress = true
			continue
		}
		routed := false
		for _, f := range e.vuka {
			routed = e.lowerRoutes(f) || routed
		}
		if routed {
			continue
		}
		for _, f := range e.vuka {
			f.touched = nil
			for _, t := range f.tries {
				t.fresh = false
			}
		}
		if e.inferStatics() {
			// Uses of those statics type-check against their real types first.
			e.progress = true
			continue
		}
		nerrs := len(*e.errs)
		if !e.straysDone {
			e.straysDone = true
			e.strayTimings()
		}
		parted := false
		for _, f := range e.vuka {
			parted = e.findParts(f) || parted
		}
		if len(*e.errs) > nerrs {
			break
		}
		if parted {
			// The markup's deferred calls are their parts' parameters
			// before anything is decided from the markup's types.
			continue
		}
		implicit := false
		for _, f := range e.vuka {
			implicit = e.implicitCtx(f) || implicit
		}
		if e.recompile {
			return
		}
		if len(*e.errs) > nerrs {
			break
		}
		if implicit {
			// The calls given ctx type-check with it before they unwrap.
			continue
		}
		unwrapped := false
		for _, f := range e.vuka {
			unwrapped = e.unwrapCalls(f) || unwrapped
		}
		if len(*e.errs) > nerrs {
			break
		}
		if unwrapped {
			// The markup's calls type-check unwrapped before anything is
			// decided from them.
			continue
		}
		bound := false
		for _, f := range e.vuka {
			bound = e.bindings(f) || bound
		}
		if len(*e.errs) > nerrs {
			break
		}
		if bound {
			continue
		}
		e.checkDefaults()
		for _, f := range e.vuka {
			embedded := e.embedFiles(f)
			e.classify(f)
			e.resolveBundles(f)
			if embedded {
				e.render(f)
				e.progress = true
			}
			f.qualified = false
			e.resolveBare(f)
			e.lowerDerived(f)
			e.lowerContextVars(f)
			e.resolveStatics(f)
			e.resolveFieldRefs(f)
			e.resolveFormFields(f)
			e.attachForms(f)
			e.selfCalls(f)
			e.resolveCalls(f)
			e.infer(f)
			e.lowerStates(f)
			e.lowerTracked(f, e.lowerWrites(f))
			e.lowerJSX(f)
			e.checkShows(f)
			e.checkInnerHTML(f)
			e.checkOmitZero(f)
			e.checkEvents(f)
			if !f.wrapped {
				e.vetTries(f)
			}
			for _, t := range f.tries {
				// A body an around decorator wrapped this round is type-checked
				// again first: its returns are the function literal's.
				if !t.done && !t.dead && !f.wrapped {
					e.lowerTry(f, t)
				}
			}
			if f.wrapped {
				f.wrapped, e.progress = false, true
			}
			for _, m := range f.matches {
				if !m.done && !m.dead {
					e.lowerMatch(f, m)
				}
			}
		}
		if e.recompile {
			return
		}
		if len(*e.errs) == 0 && !e.progress && !e.optionsDone {
			// Everything is lowered: the methods the markup's Push and Options
			// steps name, registered and type-checked in one more round.
			e.optionsDone = true
			e.progress = e.registerPushes()
			if e.registerServers() {
				e.progress = true
			}
		}
		if len(*e.errs) == 0 && !e.progress && !e.graphqlDone {
			// Everything else is lowered: the GraphQL registrations, type-checked
			// in one more round.
			e.graphqlDone = true
			e.progress = e.graphql()
		}
		if len(*e.errs) > 0 || !e.progress {
			break
		}
	}
	if len(*e.errs) == 0 && e.info != nil {
		e.staticCycles()
	}
	if len(*e.errs) == 0 && e.info != nil {
		e.checkDerivedHelpers()
	}
	if len(*e.errs) == 0 && e.info != nil {
		e.checkEventCalls()
		e.checkServerCalls()
		e.checkPropPaths()
		e.checkMarkupFuncs()
	}
	if len(*e.errs) == 0 && e.info != nil {
		e.checkActions()
	}
	if len(*e.errs) == 0 && e.info != nil {
		e.checkTargets()
		e.checkRefs()
		e.checkGoTracked()
		e.checkFormOf()
		e.checkFormSaves()
		e.checkFormTypes()
		e.checkTagAttrs()
		e.checkFieldSpecs()
		e.checkStreams()
		e.warnSingleAttrs()
	}
	if len(*e.errs) == 0 && e.info != nil {
		e.undefinedVars()
		e.warns = e.ctxWarnings()
		e.loadsWrites()
		for _, f := range e.vuka {
			e.droppedHandlers(f)
			e.implicitLive(f)
			if len(f.susWarnings) == 0 && len(f.ambigWarns) == 0 && len(f.tryWarns) == 0 && len(f.attrWarns) == 0 && len(f.pushWarns) == 0 && len(f.hiddenWarns) == 0 && len(f.derivedWarns) == 0 && len(f.singleWarns) == 0 && len(f.liveKeyWarns) == 0 {
				continue
			}
			if e.warns == nil {
				e.warns = map[*fileState]ErrorList{}
			}
			e.warns[f] = append(e.warns[f], f.susWarnings...)
			e.warns[f] = append(e.warns[f], f.ambigWarns...)
			e.warns[f] = append(e.warns[f], f.tryWarns...)
			e.warns[f] = append(e.warns[f], f.attrWarns...)
			e.warns[f] = append(e.warns[f], f.pushWarns...)
			e.warns[f] = append(e.warns[f], f.hiddenWarns...)
			e.warns[f] = append(e.warns[f], f.derivedWarns...)
			e.warns[f] = append(e.warns[f], f.singleWarns...)
			e.warns[f] = append(e.warns[f], f.liveKeyWarns...)
		}
		for f, ws := range e.gqlWarns {
			if e.warns == nil {
				e.warns = map[*fileState]ErrorList{}
			}
			e.warns[f] = append(e.warns[f], ws...)
		}
	}
	if len(*e.errs) == 0 && e.info != nil {
		e.report()
	}
}

func (e *engine) parseAll(first bool) bool {
	e.fset = token.NewFileSet()
	for _, f := range e.files {
		if f.vuka {
			f.build()
		} else {
			f.cur, f.text, f.body = nil, f.src, len(f.src)
		}
		if !f.parse(e.fset, e.errs) {
			if !first && f.vuka {
				e.errs.add("E0001", f.at(0), "vuka produced Go that doesn't parse; please report this")
			}
			return false
		}
		if first && f.vuka {
			f.attach()
			f.pkgEnd = f.orig(f.ast.Name.End())
			for _, imp := range f.ast.Imports {
				if imp.Name != nil && imp.Name.Name == "." {
					f.dotImps = true
				}
			}
		}
	}
	return true
}

// prepare collects the package-level names and the overloaded functions.
func (e *engine) prepare() {
	e.declared, e.typeNames = map[string]bool{}, map[string]bool{}
	for _, f := range e.files {
		for _, d := range f.ast.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					e.declared[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						e.declared[s.Name.Name] = true
						e.typeNames[s.Name.Name] = true
					case *ast.ValueSpec:
						for _, n := range s.Names {
							e.declared[n.Name] = true
						}
					}
				}
			}
		}
	}
	nerrs := len(*e.errs)
	if e.lowerVariantMethods() {
		e.progress = true
	}
	if e.lowerEnumCauses() {
		e.progress = true
	}
	if len(*e.errs) > nerrs {
		return
	}
	e.sets = findOverloads(e.vuka, e.files, e.errs)
	e.funcs, e.methods, e.mnames = map[string]*overloadSet{}, map[string]*overloadSet{}, map[string]bool{}
	for key, s := range e.sets {
		if s.recv == "" {
			e.funcs[s.name] = s
		} else {
			e.methods[key] = s
			e.mnames[s.name] = true
		}
	}
	for _, f := range e.files {
		if f.vuka {
			continue
		}
		for _, d := range f.ast.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				if s := e.sets[declKey(fd)]; s != nil {
					e.errs.add("E0120", e.fset.Position(fd.Name.Pos()), "%s is overloaded in Vuka source; a .go file can't declare it too", s.display())
				}
			}
		}
	}
	for _, f := range e.vuka {
		*e.errs = append(*e.errs, f.staticErrs...)
	}
	e.fixStaticFuncs()
	e.declareStates()
	e.inferSelf()
	e.findSchemas()
	if e.gqlLoaders() {
		// Before the decorators: their registry names the loader's function
		// by its name in Go.
		e.progress = true
	}
	if e.decorate() || len(e.sets) > 0 {
		e.progress = true
	}
	e.checkSchemas()
	for _, f := range e.vuka {
		if len(f.statics) > 0 || len(f.staticFuncs) > 0 {
			e.progress = true
		}
	}
}

// qualify points Result, Option, Ok, Err, Some and None at the runtime package
// wherever the package doesn't declare its own.
func (e *engine) qualify() {
	for _, f := range e.vuka {
		if f.dotImps {
			continue
		}
		for _, id := range f.ast.Unresolved {
			if !runtimeNames[id.Name] || e.declared[id.Name] || !f.lowerable(id.Pos()) {
				continue
			}
			off := f.orig(id.Pos())
			if f.done[off] || f.shapeName(off, id.Name) {
				continue
			}
			f.done[off] = true
			f.insert(off, f.runtime()+".", 1)
			e.progress = true
		}
	}
}

// shapeName reports whether name, bare at off in a template file's markup,
// is its shape's field: a field Result is the shape's, not the runtime's.
func (f *fileState) shapeName(off int, name string) bool {
	h := f.html
	if h == nil || h.shape == nil || h.toSrc(off) < h.markup {
		return false
	}
	for _, fl := range h.shape.Fields {
		if fl.Name == name {
			return true
		}
	}
	return false
}

const runtimeImport = `; import vuka "` + RuntimePath + `"`

// runtime is the name the runtime package goes by in f, importing it on first use.
func (f *fileState) runtime() string {
	if f.rt != "" {
		return f.rt
	}
	for _, imp := range f.ast.Imports {
		if path, _ := strconv.Unquote(imp.Path.Value); path == RuntimePath {
			f.rt = "vuka"
			if imp.Name != nil {
				f.rt = imp.Name.Name
			}
			return f.rt
		}
	}
	f.rt = "vuka"
	f.insert(f.pkgEnd, runtimeImport, 0)
	return f.rt
}

func (e *engine) needsTypes() bool {
	if e.typed || len(e.sets) > 0 {
		return true
	}
	e.typed = e.needsTypesNow()
	return e.typed
}

// needsTypesNow is whether anything in the package, as it is this round, needs
// type information. Once it has, the package stays type-checked: a rewrite can
// remove the construct that needed it while what follows still needs types.
func (e *engine) needsTypesNow() bool {
	for _, f := range e.vuka {
		if f.rt != "" || len(f.attrs) > 0 || len(f.liveLits) > 0 || f.mayEmbed() || len(f.tries) > 0 || len(f.matches) > 0 || len(f.jsx) > 0 || len(f.statics) > 0 || len(f.staticFuncs) > 0 || len(e.genericEmbeds) > 0 || f.readsVars || f.readsDirect || f.mayRoute || e.mayUseStatics(f) || e.mayUseFieldRefs(f) {
			return true
		}
	}
	return false
}

func (e *engine) check() {
	e.typeErrs = nil
	conf := types.Config{
		Importer:    e.imp,
		FakeImportC: true,
		Error:       func(err error) { e.typeErrs = append(e.typeErrs, err.(types.Error)) },
	}
	e.info = &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Scopes:     map[ast.Node]*types.Scope{},
	}
	var files []*ast.File
	for _, f := range e.files {
		files = append(files, f.ast)
	}
	e.pkg, _ = conf.Check(files[0].Name.Name, e.fset, files, e.info)
	for _, s := range e.sets {
		for _, o := range s.list {
			o.sig = nil
			for _, f := range e.vuka {
				if f != o.file {
					continue
				}
				for _, d := range f.ast.Decls {
					if fd, ok := d.(*ast.FuncDecl); ok && f.orig(fd.Name.Pos()) == o.nameOff {
						if fn, ok := e.info.Defs[fd.Name].(*types.Func); ok {
							o.sig = fn.Type().(*types.Signature)
						}
					}
				}
			}
		}
	}
}

func (e *engine) fileOf(p token.Pos) *fileState {
	tf := e.fset.File(p)
	for _, f := range e.files {
		if f.tf == tf {
			return f
		}
	}
	return nil
}

func (e *engine) typeErrPos(err types.Error) token.Position {
	if f := e.fileOf(err.Pos); f != nil && f.vuka {
		return f.pos(f.off(err.Pos))
	}
	return err.Fset.Position(err.Pos)
}

// report explains every construct no round could lower.
func (e *engine) report() {
	stuck, before := false, len(*e.errs)
	for _, f := range e.vuka {
		for _, t := range f.tries {
			if !t.done && !t.dead {
				stuck = true
				e.errs.add("E0110", f.at(t.off), "can't lower ?: %s", or(t.fail, "the operand's type is unknown"))
			}
		}
		for _, m := range f.matches {
			if !m.done && !m.dead {
				stuck = true
				e.errs.add("E0112", f.at(m.start), "can't lower match: %s", or(m.fail, "the subject's type is unknown"))
			}
		}
		for _, t := range f.jsx {
			for _, c := range t.comps {
				if !t.done && !c.resolved && !c.dead {
					stuck = true
					e.errs.add("E0105", f.at(c.el.start), "can't lower <%s>: %s", c.el.tag, or(c.fail, "its type is unknown"))
				}
			}
		}
		for _, s := range f.statics {
			if s.infer {
				stuck = true
				e.errs.add("E0117", f.at(s.nameOff), "can't infer the type of static %s.%s; write it: static %s T = …", s.typeName, s.name, s.name)
			}
		}
		if re := e.refErrs[f]; re != nil {
			stuck = true
			*e.errs = append(*e.errs, re.errs...)
		}
		for off, name := range e.pending[f] {
			stuck = true
			e.errs.add("E0122", f.at(off), "can't infer the type of %s here; write %s[T]%s", name, name, map[bool]string{true: "()", false: "(…)"}[name == "None"])
		}
	}
	if e.unresolvedOverloads() {
		stuck = true
	}
	if !stuck {
		return
	}
	if e.brokenImport() {
		// What a failed import leaves untyped is explained by the import's error.
		kept := (*e.errs)[:before]
		for _, err := range (*e.errs)[before:] {
			if !strings.Contains(err.Msg, "type is unknown") && !strings.Contains(err.Msg, "can't infer the type of") {
				kept = append(kept, err)
			}
		}
		*e.errs = kept
	}
	reported := map[token.Position]bool{}
	for _, err := range *e.errs {
		reported[err.Pos] = true
	}
	for _, re := range e.refErrs {
		maps.Copy(reported, re.hide)
	}
	shown := 0
	brokenPaths := e.brokenPaths()
	for _, te := range e.typeErrs {
		broken := strings.HasPrefix(te.Msg, "could not import ")
		if shown >= 5 && !broken || reported[e.typeErrPos(te)] || e.mentionsOverload(te.Msg) || strings.Contains(te.Msg, "declared and not used") || e.knockOnErr(te, brokenPaths) ||
			strings.Contains(te.Msg, "cannot infer T") || strings.Contains(te.Msg, completionPlaceholder) || e.typedFieldsMissing(te.Msg) {
			continue
		}
		pos, msg := e.typeErrPos(te), importFailure(te.Msg)
		if f := e.fileOf(te.Pos); f != nil && f.vuka {
			m := SourceMap{spellings: f.spellings}
			msg = m.Message(pos.Line, msg)
		}
		code := diag.Code("E0002")
		if broken || strings.Contains(msg, "doesn't compile") {
			code = "E0005"
		}
		e.errs.add(code, pos, "%s", msg)
		shown++
	}
}

// typedFieldsMissing reports whether msg is about a model's typed fields
// (undefined: PostFields), which orm generate writes after Vuka.
func (e *engine) typedFieldsMissing(msg string) bool {
	name, ok := strings.CutPrefix(msg, "undefined: ")
	if !ok {
		return false
	}
	model, ok := strings.CutSuffix(name, "Fields")
	if !ok {
		model, ok = strings.CutSuffix(name, "Columns")
	}
	if !ok || e.pkg == nil {
		return false
	}
	tn, ok := e.pkg.Scope().Lookup(model).(*types.TypeName)
	return ok && hasMarker(tn.Type(), "vukaFields")
}

// brokenImport reports whether an import of the package failed.
func (e *engine) brokenImport() bool {
	for _, te := range e.typeErrs {
		if strings.HasPrefix(te.Msg, "could not import ") {
			return true
		}
	}
	return false
}

// ImportFailure is importFailure, for the vuka command's reports.
func ImportFailure(msg string) string { return importFailure(msg) }

// importFailure unwraps go/types' "could not import P (why)" when why
// already names P, as the load importer's explanations do.
func importFailure(msg string) string {
	rest, ok := strings.CutPrefix(msg, "could not import ")
	if !ok {
		return msg
	}
	path, why, ok := strings.Cut(rest, " (")
	if !ok || !strings.HasPrefix(why, path+" ") || !strings.HasSuffix(why, ")") {
		return msg
	}
	return strings.TrimSuffix(why, ")")
}

// unusedRuntime drops the runtime's import from the files Vuka added it to
// when nothing there uses it any more (a decorator found to be a registry's
// call needs none), reporting whether it dropped one.
func (e *engine) unusedRuntime() bool {
	dropped := false
	for _, te := range e.typeErrs {
		f := e.fileOf(te.Pos)
		if f == nil || !f.vuka || !unusedImport(te.Msg, RuntimePath) {
			continue
		}
		for i, ed := range f.fixed {
			if ed.start == f.pkgEnd && ed.text == runtimeImport {
				f.fixed = append(f.fixed[:i], f.fixed[i+1:]...)
				f.rt, dropped = "", true
				break
			}
		}
	}
	return dropped
}

// oldRuntime reports, as one clear error, generated code using runtime names
// the module's required runtime version lacks.
func (e *engine) oldRuntime() bool {
	for _, te := range e.typeErrs {
		f := e.fileOf(te.Pos)
		if f == nil || !f.vuka || f.rt == "" {
			continue
		}
		name, ok := strings.CutPrefix(te.Msg, "undefined: "+f.rt+".")
		if !ok {
			continue
		}
		e.errs.add("E0004", e.typeErrPos(te), "this module requires a Vuka runtime without %s.%s; update it: go get %s@%s",
			f.rt, name, RuntimePath, RuntimeVersion)
		return true
	}
	return false
}

// display writes t the way Vuka source spells it, for messages.
func (e *engine) display(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string {
		if p == e.pkg || e.pkg != nil && p.Path() == e.pkg.Path() || p.Path() == RuntimePath {
			return ""
		}
		return p.Name()
	})
}

func or(s, def string) string {
	if s != "" {
		return s
	}
	return def
}

// enclosingFunc is the signature and AST of the function n is in.
func (e *engine) enclosingFunc(f *fileState, n ast.Node) (*types.Signature, *ast.FuncType) {
	for p := f.parents[n]; p != nil; p = f.parents[p] {
		switch p := p.(type) {
		case *ast.FuncLit:
			if sig, ok := e.info.Types[p].Type.(*types.Signature); ok {
				return sig, p.Type
			}
			return nil, nil
		case *ast.FuncDecl:
			if fn, ok := e.info.Defs[p.Name].(*types.Func); ok {
				return fn.Type().(*types.Signature), p.Type
			}
			return nil, nil
		}
	}
	return nil, nil
}

// qualifier names packages the way f imports them. A package f doesn't import is
// recorded in missing.
func (e *engine) qualifier(f *fileState, missing *string) types.Qualifier {
	return func(p *types.Package) string {
		if p == e.pkg {
			return ""
		}
		if p.Path() == RuntimePath {
			return f.runtime()
		}
		for _, imp := range f.ast.Imports {
			if path, _ := strconv.Unquote(imp.Path.Value); path == p.Path() {
				if imp.Name == nil {
					return p.Name()
				}
				if imp.Name.Name == "." {
					return ""
				}
				return imp.Name.Name
			}
		}
		*missing = p.Path()
		return p.Name()
	}
}

// typeText writes t as f can spell it.
func (e *engine) typeText(f *fileState, t types.Type) (string, string) {
	missing := ""
	s := types.TypeString(t, e.qualifier(f, &missing))
	if missing != "" {
		return "", "the type " + s + " needs an import of " + strconv.Quote(missing)
	}
	return s, ""
}

// runtimeType reports whether t is the runtime's Result or Option, and its
// type argument.
func runtimeType(t types.Type) (string, types.Type) {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path() != RuntimePath || n.TypeArgs().Len() != 1 {
		return "", nil
	}
	switch name := n.Obj().Name(); name {
	case "Result", "Option":
		return name, n.TypeArgs().At(0)
	}
	return "", nil
}

func isInvalid(t types.Type) bool {
	if t == nil {
		return true
	}
	b, ok := t.(*types.Basic)
	return ok && b.Kind() == types.Invalid
}

var errorType = types.Universe.Lookup("error").Type()

// zero is the zero value of t, written for f.
func (e *engine) zero(f *fileState, t types.Type) (string, string) {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return "false", ""
		case u.Info()&types.IsString != 0:
			return `""`, ""
		case u.Info()&types.IsNumeric != 0:
			return "0", ""
		case u.Kind() == types.UnsafePointer:
			return "nil", ""
		}
	case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature, *types.Interface:
		if _, ok := t.(*types.TypeParam); !ok {
			return "nil", ""
		}
	}
	s, problem := e.typeText(f, t)
	if problem != "" {
		return "", problem
	}
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array:
		if _, ok := t.(*types.TypeParam); !ok {
			return s + "{}", ""
		}
	}
	return "*new(" + s + ")", ""
}

// unusedImport reports whether msg is go/types' error for an unused import
// of path: "imported and not used", or "imported as x and not used" when
// path's last element isn't the package's name (a /vN path).
func unusedImport(msg, path string) bool {
	return strings.Contains(msg, strconv.Quote(path)+" imported ") && strings.HasSuffix(msg, " not used")
}
