package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	templparser "github.com/a-h/templ/parser/v2"
	"golang.org/x/mod/modfile"

	"github.com/vuka-lang/vuka/v2/diag"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// How the language server keeps the generated Go current:
//
//   - On every change to a .vuka buffer, the file alone is checked for
//     syntax errors (transpile.Syntax), which are shown at once.
//   - After a short quiet period a build transpiles the module through a
//     load.Session, which transpiles again only what changed. A build first
//     transpiles the packages of the buffers edited since the last one (and
//     what they import, mostly reused), syncs gopls and the diagnostics with
//     them, and only then the rest of the module: packages importing them,
//     whose Go may follow a changed API. A newer edit, or a request on a file
//     edited since, stops that second stage between two packages; the next
//     build does it.
//   - A request on a .vuka file waits for the first stage of the build of
//     the text it asks about, never for the rest of the module, and waits
//     off the main loop, which goes on with the editor's other messages
//     (vukaRequest). A request on a file not edited since its last build is
//     answered at once, and so is one that reads the code at a place the
//     edits since haven't touched (untouchedMethods): from the last
//     generation, mapped onto the text.

// buildDelay is the quiet period after an edit before a build starts.
const buildDelay = 50 * time.Millisecond

// awaitLimit bounds how long a request waits for its file's build; past it,
// the request is answered from the last generation, and so are the requests
// after it on the same text: a build that slow would keep each of them
// waiting its own awaitLimit.
var awaitLimit = 3 * time.Second

// schedule builds after a short quiet period.
func (p *proxy) schedule() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || !p.started {
		return
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(buildDelay, p.kick)
}

// kick starts a build now, or, while one runs, asks it to finish its first
// stage and leave the rest to another build right after it.
func (p *proxy) kick() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.kickLocked()
}

func (p *proxy) kickLocked() {
	if p.stopped || !p.started {
		return
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	if p.building {
		p.again = true
		p.preempt.Store(true)
		return
	}
	p.building = true
	go p.builds()
}

// builds runs builds until none is wanted.
func (p *proxy) builds() {
	for {
		p.build()
		p.mu.Lock()
		if p.again && !p.stopped {
			p.again = false
			p.mu.Unlock()
			continue
		}
		p.building = false
		p.built.Broadcast()
		p.mu.Unlock()
		return
	}
}

// unbuilt reports whether the .vuka buffer at path, as of the edits count
// edit, is still to be transpiled: its build hasn't run, and no request has
// stopped waiting for it (await). p.mu is held.
func (p *proxy) unbuilt(path string, edit int) bool {
	return p.started && edit <= p.changed[path] && edit > p.done[path] && edit > p.gaveUp[path]
}

// await waits until a build has transpiled the .vuka buffer at path as of
// the edits count edit, starting that build now when it waits for the quiet
// period. It waits at most awaitLimit, once per text: not at all when a
// request waited that long for the same one.
func (p *proxy) await(path string, edit int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.unbuilt(path, edit) {
		return
	}
	p.kickLocked()
	expired := false
	t := time.AfterFunc(awaitLimit, func() {
		p.mu.Lock()
		expired = true
		p.built.Broadcast()
		p.mu.Unlock()
	})
	defer t.Stop()
	for p.unbuilt(path, edit) && !p.stopped && !expired {
		p.built.Wait()
	}
	if expired && p.unbuilt(path, edit) {
		if p.gaveUp == nil {
			p.gaveUp = map[string]int{}
		}
		p.gaveUp[path] = edit
	}
}

// document tracks the editor's .vuka buffers.
func (p *proxy) document(method string, params json.RawMessage, path string) {
	switch method {
	case "textDocument/didOpen":
		var dp struct {
			TextDocument struct {
				Text string `json:"text"`
			} `json:"textDocument"`
		}
		_ = json.Unmarshal(params, &dp)
		p.mu.Lock()
		p.bufs[path] = []byte(dp.TextDocument.Text)
		delete(p.cursors, path)
		p.edits++
		p.changed[path] = p.edits
		if gen := p.bySource[path]; gen != "" {
			p.prioritize(gen) // what the editor shows goes to gopls first
		}
		p.mu.Unlock()
		p.forgetSent(path)
		if isVuka(path) {
			go p.checkSyntax(path)
		}
		if strings.HasSuffix(path, ".vuka.html") && strings.Contains(dp.TextDocument.Text, "<script") {
			go func() {
				if ts := p.typescript(); ts != nil {
					ts.syncLatest(path)
				}
			}()
		}
	case "textDocument/didChange":
		var dp struct {
			ContentChanges []struct {
				Range *lspRange `json:"range"`
				Text  string    `json:"text"`
			} `json:"contentChanges"`
		}
		_ = json.Unmarshal(params, &dp)
		p.mu.Lock()
		buf := p.bufs[path]
		cursor := -1
		for _, c := range dp.ContentChanges {
			if c.Range == nil {
				cursor = changeEnd(buf, []byte(c.Text))
				buf = []byte(c.Text)
				continue
			}
			start, end := offsetOf(buf, c.Range.Start), offsetOf(buf, c.Range.End)
			if end < start {
				end = start
			}
			next := make([]byte, 0, len(buf)-(end-start)+len(c.Text))
			buf = append(append(append(next, buf[:start]...), c.Text...), buf[end:]...)
			cursor = start + len(c.Text)
		}
		p.bufs[path] = buf
		p.cursors[path] = cursor
		p.edits++
		p.changed[path] = p.edits
		p.mu.Unlock()
		if isVuka(path) {
			go p.checkSyntax(path)
		}
		if ts := p.ts.Load(); ts != nil && strings.HasSuffix(path, ".vuka.html") {
			ts.syncLatest(path)
		}
	case "textDocument/didClose":
		p.mu.Lock()
		delete(p.bufs, path)
		delete(p.cursors, path)
		delete(p.changed, path)
		delete(p.done, path)
		delete(p.gaveUp, path)
		delete(p.syntaxDiags, path)
		p.mu.Unlock()
		p.forgetSent(path)
	}
	p.schedule()
}

// build transpiles the module's Vuka packages, with the editor's unsaved
// buffers, and syncs gopls and the diagnostics with the result, in two
// stages: the packages of the buffers edited since the last build, then the
// whole module. A package that fails keeps its previous generated files, so
// the rest keeps type-checking.
func (p *proxy) build() {
	p.buildMu.Lock()
	defer p.buildMu.Unlock()
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	root, seq, since := p.root, p.edits, p.snapped
	p.snapped = seq
	bufs := make(map[string][]byte, len(p.bufs))
	cursors := make(map[string]int, len(p.cursors))
	edited := map[string]bool{}
	for k, v := range p.bufs {
		bufs[k] = v
		cursors[k] = -1
		if c, ok := p.cursors[k]; ok {
			cursors[k] = c
		}
		if p.changed[k] > since {
			edited[k] = true
		}
	}
	p.preempt.Store(false)
	p.mu.Unlock()
	// Whatever happens, the buffers taken are done with: a request on them
	// waits no longer.
	defer p.finished(bufs, seq)

	modRoot, modPath, err := load.ModuleRoot(root)
	if err != nil {
		p.logf("%v", err)
		return
	}
	if r, err := filepath.EvalSymlinks(modRoot); err == nil {
		modRoot = r // the paths the editor's buffers are kept by
	}
	hunks := map[string][]hunk{}
	read := buildReader(bufs, cursors, hunks)
	t0 := time.Now()
	pkgs, err := load.Discover(modRoot, modPath, modRoot, true, read)
	if err != nil {
		p.logf("discover: %v", err)
		return
	}
	routes := scanRoutes(modRoot, modPath, read)
	if pkgs, err = routes.stub(pkgs); err != nil {
		p.logf("folder routes: %v", err)
	}
	// The context processors each package reads, as the whole module has
	// them: main reaches a folder page's package through pages/route.go,
	// which only the module's packages link in, so the first stage alone
	// would find none for it.
	contexts := load.Contexts(modRoot, modPath, pkgs, read)
	decos := findDecorators(modRoot, modPath, read)
	p.mu.Lock()
	p.decos = decos
	p.modRoot, p.modPath = modRoot, modPath
	p.mu.Unlock()
	if p.sess == nil || p.sess.Root() != modRoot {
		if p.sess, err = load.NewSession(modRoot); err != nil {
			p.logf("session: %v", err)
			p.sess = nil
		}
	}
	transpileAll := load.Transpile
	if p.sess != nil {
		transpileAll = p.sess.Transpile
	}
	// run transpiles pkgs; for the module, transpiled is then handed what
	// the requests on the edited buffers read, before the steps reading the
	// whole module add the rest of the build's Go.
	run := func(pkgs []*load.Package, opts load.Options, module bool, transpiled func([]load.Generated, transpile.ErrorList)) (gens []load.Generated, list transpile.ErrorList, err error) {
		// A compiler panic is a diagnostic on the package's first file.
		defer func() {
			if r := recover(); r != nil {
				p.logf("panic building: %v\n%s", r, debug.Stack())
				path := ""
				if len(pkgs) > 0 && len(pkgs[0].Files) > 0 {
					path = filepath.Join(pkgs[0].Dir, pkgs[0].Files[0].Name)
				}
				gens, list, err = nil, transpile.ErrorList{compilerPanic(path, r)}, nil
			}
		}()
		gens, overlay, err := transpileAll(pkgs, p.tmp, routes.options(opts))
		var goVersion *load.GoVersionError
		if errors.As(err, &goVersion) {
			p.logf("transpile: %v", err)
			return nil, goVersionDiagnostics(pkgs, bufs, goVersion), nil
		}
		if err != nil && !errors.As(err, &list) {
			if !errors.Is(err, load.ErrStopped) {
				p.logf("transpile: %v", err)
			}
			return gens, nil, err
		}
		if !module {
			// gopls keeps the route files of the last build of the module.
			return withoutStubs(gens), list, nil
		}
		if g, ov, res, err := routes.finish(gens, overlay, p.tmp); err != nil {
			p.logf("folder routes: %v", err)
		} else {
			gens, overlay = g, ov
			p.setRoutes(modRoot, res, g)
			if err := res.err(); err != nil {
				p.logf("folder routes: %v", err)
			}
		}
		if transpiled != nil {
			transpiled(gens, list)
		}
		// The rest of the build's Go, from the build's own code (the
		// editor shows test files: the models of tests get typed fields).
		if _, g, _, err := moduleOverlay(nil, modRoot, modPath, p.tmp, overlay, pkgs, gens, true, logWriter{p}); err != nil {
			p.logf("module overlay: %v", err)
		} else {
			g = withoutGoSources(g)
			p.wide = slices.Clone(g[len(gens):])
			gens = g
		}
		return gens, list, nil
	}

	// First the packages of the edited buffers.
	var roots []*load.Package
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			if edited[filepath.Join(pkg.Dir, f.Name)] {
				roots = append(roots, pkg)
				break
			}
		}
	}
	first := load.Closure(pkgs, roots)
	if len(first) > 0 && len(first) < len(pkgs) {
		gens, list, err := run(first, load.Options{Bare: true, Tolerant: true, Contexts: contexts}, false, nil)
		if err != nil {
			return
		}
		p.apply(first, gens, list, bufs, hunks, edited, seq, false)
		p.logf("built %d of %d packages%s in %v", len(first), len(pkgs), p.transpiled(), time.Since(t0).Round(time.Millisecond))
	} else {
		first = nil
	}

	// Then the module. Once the edited packages are done, it gives way to
	// newer edits.
	opts := load.Options{Bare: true, Tolerant: true, Contexts: contexts}
	var transpiled func([]load.Generated, transpile.ErrorList)
	var early []load.Generated // what transpiled gave gopls
	if first != nil || len(edited) == 0 {
		opts.Stop = p.preempt.Load
	} else {
		// The edited packages are the module: its transpiled Go is their
		// first stage, and the requests on them wait for no more, while
		// gopls keeps the last build's module-wide Go (link files, the
		// orm's typed fields, call adapters) until the steps reading the
		// whole module have run — each can run a tool, seconds on a busy
		// machine.
		transpiled = func(gens []load.Generated, list transpile.ErrorList) {
			early = withWide(gens, p.wide)
			p.apply(pkgs, slices.Clone(early), list, bufs, hunks, edited, seq, false)
		}
	}
	gens, list, err := run(pkgs, opts, true, transpiled)
	if err != nil {
		if errors.Is(err, load.ErrStopped) {
			p.logf("stopped for a newer edit")
		}
		return
	}
	all := map[string]bool{}
	for path := range bufs {
		all[path] = true
	}
	// Applied again only when the module-wide steps changed the Go: an
	// apply takes the generated Go from the requests probing it, and those
	// on the edited buffers are answered by now.
	if early == nil || !sameGens(early, gens) {
		p.apply(pkgs, gens, list, bufs, hunks, all, seq, true)
	}
	p.logf("built the module (%d packages%s) in %v", len(pkgs), p.transpiled(), time.Since(t0).Round(time.Millisecond))
}

// withWide is gens, a module's transpiled Go, with wide, the Go the last
// build's module-wide steps added, for the files gens doesn't generate.
func withWide(gens, wide []load.Generated) []load.Generated {
	out := slices.Clone(gens)
	for _, w := range wide {
		if !slices.ContainsFunc(gens, func(g load.Generated) bool { return g.Target == w.Target }) {
			out = append(out, w)
		}
	}
	return out
}

// sameGens reports whether a and b generate the same files from the same
// sources, in any order.
func sameGens(a, b []load.Generated) bool {
	if len(a) != len(b) {
		return false
	}
	byTarget := make(map[string]load.Generated, len(a))
	for _, g := range a {
		byTarget[g.Target] = g
	}
	for _, g := range b {
		o, ok := byTarget[g.Target]
		if !ok || o.Source != g.Source || !bytes.Equal(o.Src, g.Src) {
			return false
		}
	}
	return true
}

// withoutGoSources is gens with the call adapters the build generates for
// packages written in Go named by no source: the editor's requests on the
// .go file they name are gopls's, never redirected to them.
func withoutGoSources(gens []load.Generated) []load.Generated {
	for i, g := range gens {
		if strings.HasSuffix(g.Source, ".go") && filepath.Base(g.Target) == transpile.CallsGoName {
			gens[i].Source = ""
		}
	}
	return gens
}

// logWriter is the proxy's log as a writer, for what a build step says.
type logWriter struct{ p *proxy }

func (w logWriter) Write(b []byte) (int, error) {
	w.p.logf("%s", strings.TrimRight(string(b), "\n"))
	return len(b), nil
}

// buildReader is how a build reads the module's files: the editor's
// buffers, each made completable once (discovery, folder routes and the
// decorators all read it), with the hunks between the two put in hunks;
// other files from disk, through load.ReadSource.
func buildReader(bufs map[string][]byte, cursors map[string]int, hunks map[string][]hunk) load.ReadFunc {
	var mu sync.Mutex
	made := map[string][]byte{}
	return func(path string) ([]byte, error) {
		b, ok := bufs[path]
		if !ok {
			return load.ReadSource(path)
		}
		mu.Lock()
		defer mu.Unlock()
		src, ok := made[path]
		if !ok {
			src, hunks[path] = completableAt(path, b, cursors[path])
			made[path] = src
		}
		return slices.Clone(src), nil
	}
}

// transpiled says, for the log, how many packages the session's last run
// transpiled.
func (p *proxy) transpiled() string {
	if p.sess == nil {
		return ""
	}
	if n := p.sess.Transpiled(); n >= 0 {
		return fmt.Sprintf(", %d transpiled", n)
	}
	return ", all transpiled"
}

// changeEnd is where the editor's text was changed from old to cur, in cur:
// the end of what differs, for a change that sends the whole text.
func changeEnd(old, cur []byte) int {
	pre := 0
	for pre < len(old) && pre < len(cur) && old[pre] == cur[pre] {
		pre++
	}
	suf := 0
	for suf < len(old)-pre && suf < len(cur)-pre && old[len(old)-1-suf] == cur[len(cur)-1-suf] {
		suf++
	}
	return len(cur) - suf
}

// finished records that a build took the buffers bufs, as of the edits count
// seq, and wakes the requests waiting for them.
func (p *proxy) finished(bufs map[string][]byte, seq int) {
	p.mu.Lock()
	for path := range bufs {
		p.done[path] = max(p.done[path], seq)
	}
	p.built.Broadcast()
	p.mu.Unlock()
}

// apply syncs gopls and the diagnostics with what a build generated for
// pkgs (the whole module when all is set, which also closes generated files
// whose source is gone), and records that the buffers at paths are built as
// of the edits count seq.
func (p *proxy) apply(pkgs []*load.Package, gens []load.Generated, list transpile.ErrorList, bufs map[string][]byte, hunks map[string][]hunk,
	paths map[string]bool, seq int, all bool) {
	p.genMu.Lock()
	defer p.genMu.Unlock()
	sources := map[string][]byte{}
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			if f.IsVuka() {
				sources[filepath.Join(pkg.Dir, f.Name)] = f.Src
			}
		}
		for _, t := range pkg.Templ {
			sources[filepath.Join(pkg.Dir, t.Name)] = t.Src
		}
	}
	// The errors, in the text the editor has (the transpiled text has
	// placeholders where the editor's is mid-edit).
	diags := map[string]*diagSet{}
	for _, e := range list {
		src, ok := sources[e.Pos.Filename]
		if !ok {
			continue
		}
		text, off := src, e.Pos.Offset
		curOff := func(o int) int { return o }
		if b, ok := bufs[e.Pos.Filename]; ok && !strings.HasSuffix(e.Pos.Filename, ".templ") {
			m := vfile{from: src, cur: b, hunks: hunks[e.Pos.Filename]}
			text, off, curOff = b, m.curOff(off), m.curOff
		}
		d := diags[e.Pos.Filename]
		if d == nil {
			d = &diagSet{text: text}
			diags[e.Pos.Filename] = d
		}
		r := lspRange{d.at(off), d.at(off + e.Len)}
		if e.Code == "E0005" {
			// The error at an import names the package's error at its source.
			dg := e.Diagnostic("")
			dg.Message, dg.Related = mapGoPositions(dg.Message, gens, p.modRoot)
			d.list = append(d.list, lspFrom(r, dg))
			continue
		}
		d.list = append(d.list, diagnosticFix(lspFromError(r, e), e, text, curOff))
	}
	// The warnings the editor shows (shownInEditor), in the text it has.
	warns := map[string]*diagSet{}
	for _, g := range gens {
		src, ok := sources[g.Source]
		if !ok {
			continue
		}
		for _, w := range g.Warnings {
			if !shownInEditor(w.Code) {
				continue
			}
			text, off := src, w.Pos.Offset
			curOff := func(o int) int { return o }
			if b, ok := bufs[g.Source]; ok {
				m := vfile{from: src, cur: b, hunks: hunks[g.Source]}
				text, off, curOff = b, m.curOff(off), m.curOff
			}
			d := warns[g.Source]
			if d == nil {
				d = &diagSet{text: text}
				warns[g.Source] = d
			}
			dg := w.Diagnostic("")
			dg.Severity = diag.Warning
			d.list = append(d.list, diagnosticFix(lspFrom(lspRange{d.at(off), d.at(off + w.Len)}, dg), w, text, curOff))
		}
		// the hints: a component that qualifies for @ui.Client
		for _, h := range g.Hints {
			text, off := src, h.Pos.Offset
			curOff := func(o int) int { return o }
			if b, ok := bufs[g.Source]; ok {
				m := vfile{from: src, cur: b, hunks: hunks[g.Source]}
				text, off, curOff = b, m.curOff(off), m.curOff
			}
			d := warns[g.Source]
			if d == nil {
				d = &diagSet{text: text}
				warns[g.Source] = d
			}
			ld := diagnosticFix(lspFrom(lspRange{d.at(off), d.at(off + h.Len)}, h.Diagnostic("")), h, text, curOff)
			ld.Severity, ld.CodeDescription = 4, nil
			d.list = append(d.list, ld)
		}
	}
	// Which of them are syntax errors, that the editor's next change may
	// have mended: the file's own syntax check says so.
	for path, d := range diags {
		if _, open := bufs[path]; !open || !isVuka(path) {
			continue
		}
		syn := p.syntaxOf(path, d.text)
		for i, x := range d.list {
			for _, s := range syn.list {
				if equalDiag(x, s) {
					d.syntax = append(d.syntax, i)
					break
				}
			}
		}
	}

	want := map[string]*vfile{}
	for _, g := range gens {
		tm, _ := g.TemplMap.(*templparser.SourceMap)
		vf := &vfile{source: g.Source, from: g.From, gen: g.Src, m: g.Map, templ: tm, files: g.Files, names: g.Names, vars: g.Vars, avail: g.Available, unwraps: g.Unwrapped, matches: g.Matches, implicit: g.Implicit, lets: g.Lets, variants: g.VariantMethods, fixes: ctxVarFixes(g.Warnings), ambig: ambigFixes(g.Warnings)}
		vf.index()
		if b, ok := bufs[g.Source]; ok && !vf.isTempl() {
			vf.withText(b, hunks[g.Source])
		}
		want[g.Target] = vf
	}
	failing := map[string]bool{} // directories of packages with errors
	for path := range diags {
		failing[filepath.Dir(path)] = true
	}

	type op struct {
		method string
		params any
	}
	var ops []op
	p.view.Lock()
	p.mu.Lock()
	for path, old := range p.virtual {
		if _, ok := want[path]; !ok && sources[old.source] != nil && failing[filepath.Dir(old.source)] {
			// Keep the last good version while the package has errors, mapped
			// onto the text as it is now.
			kept := *old
			now := bufs[old.source]
			if now == nil {
				now = sources[old.source]
			}
			if !kept.isTempl() {
				kept.withText(now, nil)
			}
			want[path] = &kept
		}
	}
	var opens []string
	for path, vf := range want {
		old := p.virtual[path]
		uri := pathToURI(path)
		switch {
		case p.owned[path]:
			if old != nil {
				vf.version = old.version
			}
		case old == nil || old.pending:
			// Sent with its latest Go, a package at a time (lsp_open.go).
			vf.version, vf.pending = 1, true
			opens = append(opens, path)
		case !bytes.Equal(old.gen, vf.gen):
			vf.version = old.version + 1
			ops = append(ops, op{"textDocument/didChange", map[string]any{
				"textDocument":   map[string]any{"uri": uri, "version": vf.version},
				"contentChanges": []any{map[string]any{"text": string(vf.gen)}}}})
		default:
			vf.version = old.version
		}
	}
	virtual := make(map[string]*vfile, len(p.virtual))
	for path, vf := range p.virtual {
		if _, ok := want[path]; ok {
			continue
		}
		if all || sources[vf.source] != nil {
			// Gone: its source is, or no longer generates it.
			switch {
			case vf.pending:
				p.dropOpen(path)
			case !p.owned[path]:
				ops = append(ops, op{"textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": pathToURI(path)}}})
			}
			continue
		}
		virtual[path] = vf
	}
	for path, vf := range want {
		virtual[path] = vf
	}
	p.virtual, p.virtualURIs = virtual, nil
	// New files in dependency order: the order the packages were
	// transpiled in.
	place := map[string]int{}
	for i, g := range gens {
		if _, ok := place[g.Target]; !ok {
			place[g.Target] = i
		}
	}
	slices.SortFunc(opens, func(a, b string) int { return place[a] - place[b] })
	p.recordDeps(pkgs)
	for _, path := range opens {
		p.queueOpen(path)
	}
	p.bySource = map[string]string{}
	for path, vf := range virtual {
		if vf.source != "" {
			p.bySource[vf.source] = path
		}
	}
	// The files whose diagnostics the build changed are published again;
	// those it left as they were aren't.
	touched := map[string]bool{}
	update := func(held, now map[string]*diagSet) {
		had := map[string]bool{}
		for path, old := range held {
			if all || sources[path] != nil {
				had[path] = true
				if !sameDiags(old, now[path]) {
					touched[path] = true
				}
				delete(held, path)
			}
		}
		for path, d := range now {
			if !had[path] {
				touched[path] = true
			}
			held[path] = d
		}
	}
	update(p.vukaDiags, diags)
	update(p.vukaWarns, warns)
	for path := range paths {
		if p.done[path] < seq {
			p.done[path] = seq
			touched[path] = true
		}
	}
	// gopls's diagnostics held back while a buffer was newer than its
	// build stand once a build of it left the file's Go as it was: gopls
	// sends nothing more for the same Go.
	for path, h := range p.goHeld {
		vf := p.virtual[path]
		if vf == nil || h.version != 0 && h.version != vf.version {
			delete(p.goHeld, path) // gopls has a new version to diagnose
			continue
		}
		if _, open := p.bufs[vf.source]; open && p.changed[vf.source] > p.done[vf.source] {
			continue
		}
		delete(p.goHeld, path)
		p.takeGoDiags(vf, h.list)
		touched[vf.source] = true
		p.logf("%s: gopls's diagnostics of it, held while the editor's text was newer, stand: the build left its Go as it was", vf.source)
	}
	p.built.Broadcast()
	for _, o := range ops {
		_ = p.gopls.send(map[string]any{"jsonrpc": "2.0", "method": o.method, "params": o.params})
	}
	p.sendOpens()
	p.mu.Unlock()
	p.view.Unlock()
	for path := range touched {
		p.publish(path)
	}
}

// diagSet is diagnostics of a file and the text of the file they are of.
type diagSet struct {
	text   []byte
	list   []any // lspDiagnostic or gopls's map
	syntax []int // the transpiler's: those that are syntax errors

	lines *lineIndex // text's, made on first use
}

// textLines is the line index of d.text.
func (d *diagSet) textLines() *lineIndex {
	if d.lines == nil || !sameBytes(d.lines.buf, d.text) {
		d.lines = newLineIndex(d.text)
	}
	return d.lines
}

// at is the LSP position of the offset off in d.text.
func (d *diagSet) at(off int) lspPosition { return d.textLines().position(off) }

// in is the diagnostics moved onto the text cur, with or without the
// syntax errors.
func (d *diagSet) in(cur []byte, syntax bool) []any {
	if d == nil {
		return nil
	}
	skip := map[int]bool{}
	if !syntax {
		for _, i := range d.syntax {
			skip[i] = true
		}
	}
	same := cur == nil || bytes.Equal(cur, d.text)
	var m vfile
	var from, to *lineIndex
	if !same {
		m = vfile{from: d.text}
		m.withText(cur, nil)
		from, to = d.textLines(), newLineIndex(cur)
	}
	out := []any{}
	for i, x := range d.list {
		if skip[i] {
			continue
		}
		if same {
			out = append(out, x)
			continue
		}
		move := func(r lspRange) lspRange {
			s, e := m.curOff(from.offset(r.Start)), m.curOff(from.offset(r.End))
			return lspRange{to.position(s), to.position(max(s, e))}
		}
		switch x := x.(type) {
		case lspDiagnostic:
			x.Range = move(x.Range)
			out = append(out, x)
		case map[string]any:
			if r, ok := toRange(x["range"]); ok {
				c := make(map[string]any, len(x))
				for k, v := range x {
					c[k] = v
				}
				c["range"] = move(r)
				out = append(out, c)
			}
		}
	}
	return out
}

// sameDiags reports whether a and b are the same diagnostics of the same
// text.
func sameDiags(a, b *diagSet) bool {
	if a == nil || b == nil {
		return a == b
	}
	if !bytes.Equal(a.text, b.text) || !slices.Equal(a.syntax, b.syntax) || len(a.list) != len(b.list) {
		return false
	}
	x, err1 := json.Marshal(a.list)
	y, err2 := json.Marshal(b.list)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

func equalDiag(a, b any) bool {
	x, ok1 := a.(lspDiagnostic)
	y, ok2 := b.(lspDiagnostic)
	return ok1 && ok2 && x.Range == y.Range && x.Severity == y.Severity && x.Code == y.Code && x.Message == y.Message
}

// publish sends a .vuka file's diagnostics. While the editor's text is newer than the last build's, its own
// syntax errors stand for the transpiler's; without any, the build's other
// errors stay (moved along with the edits) until the next build; without
// those, gopls's on the generated Go.
func (p *proxy) publish(path string) {
	if p.dropIn && strings.HasSuffix(path, ".templ") {
		return // templ's language server reports on its files
	}
	p.pubMu.Lock()
	defer p.pubMu.Unlock()
	p.mu.Lock()
	islandText, opened := p.bufs[path]
	root := p.modRoot
	p.mu.Unlock()
	if p.dropIn && isVuka(path) && !opened {
		// Serving as gopls, beside the editor's own vuka server, which
		// reports on the file from its buffer: this one would from disk,
		// a second set, stale until a save.
		return
	}
	if !opened {
		islandText, _ = os.ReadFile(path)
	}
	island := islandDiags(root, path, islandText)
	static := staticEditorDiags(root, path, islandText)
	var embedDiags *diagSet
	if pg := embedPageOf(path, islandText); pg != nil {
		embedDiags = pg.diagnostics(path, islandText) // no build covers its tree (lsp_embed.go)
	} else if strings.HasSuffix(path, ".vuka.html") {
		embedDiags = packageClauseDiags(path, islandText) // a script with a package clause in an embed tree
	}
	p.mu.Lock()
	cur, open := p.bufs[path]
	fresh := !open || p.changed[path] <= p.done[path]
	var ds []any
	if embedDiags != nil {
		ds = embedDiags.in(cur, true)
		island, static = nil, nil
	} else if syn := p.syntaxDiags[path]; !fresh && syn != nil && bytes.Equal(syn.text, cur) && len(syn.list) > 0 {
		ds = syn.in(cur, true)
	} else {
		ds = p.vukaDiags[path].in(cur, fresh)
	}
	if len(ds) == 0 {
		ds = p.goDiags[path].in(cur, true)
	}
	ds = append(ds, p.vukaWarns[path].in(cur, true)...)
	if open && !bytes.Equal(cur, islandText) {
		island = nil
	}
	ds = append(ds, island...)
	if !open || bytes.Equal(cur, islandText) {
		ds = append(ds, static...)
	}
	ds = append(ds, p.ts.Load().diagsFor(path)...)
	if open {
		ds = append(ds, p.routeLinkDiags(path, cur)...)
	} else {
		ds = append(ds, p.routeLinkDiags(path, islandText)...)
	}
	if ds == nil {
		ds = []any{}
	}
	b, _ := json.Marshal(ds)
	edit := p.changed[path]
	p.mu.Unlock()
	uri := pathToURI(p.display(path))
	if last, ok := p.sent[uri]; ok && last.diags == string(b) && last.edit == edit {
		return // the editor shows these already, of the text it has
	}
	if p.sent == nil {
		p.sent = map[string]sentDiags{}
	}
	p.sent[uri] = sentDiags{string(b), edit}
	_ = p.editor.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics",
		"params": map[string]any{"uri": uri, "diagnostics": json.RawMessage(b)}})
}

// sentDiags is what publish last sent for a file: the diagnostics, and the
// editor's last change to the file then. Each change of the editor's is
// answered with the file's diagnostics, the same or not; a build that
// leaves a file as it was sends nothing.
type sentDiags struct {
	diags string
	edit  int
}

// forgetSent drops what was last published for the file at path: the
// editor opening or closing it is told its diagnostics again.
func (p *proxy) forgetSent(path string) {
	uri := pathToURI(p.display(path))
	p.pubMu.Lock()
	delete(p.sent, uri)
	p.pubMu.Unlock()
}

// goplsDiagnostics routes gopls's diagnostics: a generated file's onto its
// .vuka file, any other file's straight to the editor.
func (p *proxy) goplsDiagnostics(params json.RawMessage) {
	var dp struct {
		URI         string `json:"uri"`
		Version     int    `json:"version"`
		Diagnostics []any  `json:"diagnostics"`
	}
	if err := json.Unmarshal(params, &dp); err != nil {
		return
	}
	p.mu.Lock()
	vf := p.vfileOf(uriToPath(dp.URI))
	if vf == nil {
		staging := p.stagingDir
		p.mu.Unlock()
		if staging != "" && strings.HasPrefix(uriToPath(dp.URI), staging+string(filepath.Separator)) {
			return // the staging folder's, never the editor's (lsp_staging.go)
		}
		if kept, ok := withoutRouteFolderPaths(uriToPath(dp.URI), dp.Diagnostics); ok {
			// go.mod's: gopls's tidy check reads route folders' names
			// ((group), [id]) as import paths; vuka maps those packages.
			_ = p.editor.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics",
				"params": map[string]any{"uri": dp.URI, "version": dp.Version, "diagnostics": kept}})
			return
		}
		_ = p.editor.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": params})
		return
	}
	if vf.isTempl() || dp.Version != 0 && dp.Version == vf.probed {
		// templ's own language server reports on .templ files; a probe's
		// diagnostics are of code that was never there.
		p.mu.Unlock()
		return
	}
	// Drop a diagnostic storm gopls raises on a generated file that no longer
	// matches what we pushed, or that was built from a buffer the editor has
	// since moved past: the Go it checked still holds mid-edit placeholders, so
	// one edit scatters errors across the file that clear a moment later. Keep
	// the last good diagnostics until a build of the current buffer settles.
	path := uriToPath(dp.URI)
	delete(p.goHeld, path) // gopls's latest supersedes them
	if dp.Version != 0 && dp.Version != vf.version {
		p.mu.Unlock()
		return
	}
	if _, open := p.bufs[vf.source]; open && p.changed[vf.source] > p.done[vf.source] {
		// gopls publishes a file's diagnostics again only when they
		// change: if the build of the newer buffer leaves this Go as it
		// is, these are the diagnostics of what it builds (apply).
		if p.goHeld == nil {
			p.goHeld = map[string]heldDiags{}
		}
		p.goHeld[path] = heldDiags{version: dp.Version, list: dp.Diagnostics}
		p.mu.Unlock()
		return
	}
	p.takeGoDiags(vf, dp.Diagnostics)
	p.mu.Unlock()
	p.publish(vf.source)
}

// heldDiags is what gopls published for a generated file, of its version,
// while the editor's buffer of the file's source was newer than the build.
type heldDiags struct {
	version int
	list    []any
}

// takeGoDiags maps gopls's diagnostics of the generated file vf onto its
// source, as the diagnostics to show there. p.mu is held.
func (p *proxy) takeGoDiags(vf *vfile, diagnostics []any) {
	lines := uint32(bytes.Count(vf.gen, []byte("\n")))
	var mapped []any
	for _, d := range diagnostics {
		obj, ok := d.(map[string]any)
		if !ok || outsideFolders(obj) {
			continue
		}
		r, ok := toRange(obj["range"])
		if !ok || r.Start.Line > lines {
			continue
		}
		if r, ok = vf.toSource(r, false); !ok {
			continue
		}
		obj["range"] = r
		if msg, ok := obj["message"].(string); ok {
			if strings.Contains(msg, placeholder) {
				continue
			}
			obj["message"], r = p.goplsHint(vf, r, msg)
			obj["range"] = r
		}
		delete(obj, "relatedInformation")
		delete(obj, "data")
		mapped = append(mapped, obj)
	}
	p.goDiags[vf.source] = &diagSet{text: vf.text(), list: mapped}
}

// goplsHint is gopls's message msg of the error at r in vf's source as vuka
// reports it (goHints), and the range it is about.
func (p *proxy) goplsHint(vf *vfile, r lspRange, msg string) (string, lspRange) {
	text := vf.text()
	from, to := offsetOf(text, r.Start), offsetOf(text, r.End)
	h := goHints(hintInput{msg: msg, file: vf.source, src: text, from: from, to: to, markup: inMarkup(vf.source, text, from),
		names: vf.names, respell: func(m string) string { return vf.m.Message(int(r.Start.Line)+1, m) }, modRoot: p.modRoot, modPath: p.modPath})
	if h.span[1] > h.span[0] {
		r = lspRange{positionOf(text, h.span[0]), positionOf(text, h.span[1])}
	}
	d := diag.Diagnostic{Message: h.msg, Help: h.help, Span: diag.Span{Label: h.label}}
	if h.note != "" {
		d.Message += "\nnote: " + h.note
	}
	return importHint(lspMessage(d), p.modRoot, p.modPath), r
}

// checkSyntax checks the .vuka buffer at path for syntax errors and shows
// them, unless the buffer changes again first.
func (p *proxy) checkSyntax(path string) {
	p.synMu.Lock() // one check at a time, of the text as it is then
	defer p.synMu.Unlock()
	p.mu.Lock()
	buf, ok := p.bufs[path]
	seq := p.changed[path]
	if old := p.syntaxDiags[path]; !ok || old != nil && bytes.Equal(old.text, buf) {
		p.mu.Unlock()
		return // checked already
	}
	p.mu.Unlock()
	d := p.syntaxOf(path, buf)
	p.mu.Lock()
	if p.changed[path] != seq {
		p.mu.Unlock()
		return // a newer change has its own check
	}
	old := p.syntaxDiags[path]
	p.syntaxDiags[path] = d
	p.mu.Unlock()
	if old == nil || len(old.list) > 0 || len(d.list) > 0 {
		p.publish(path) // no news when the text had and has none
	}
}

// syntaxOf is the syntax errors of the editor's text buf of the .vuka file
// at path, as a build would report them for it.
func (p *proxy) syntaxOf(path string, buf []byte) (d *diagSet) {
	// A compiler panic is the file's diagnostic, never the server's end.
	defer func() {
		if r := recover(); r != nil {
			p.logf("panic checking %s: %v\n%s", path, r, debug.Stack())
			d = &diagSet{text: buf, list: []any{lspFromError(lspRange{}, compilerPanic(path, r))}}
		}
	}()
	d = &diagSet{text: buf}
	if pg := embedPageOf(path, buf); pg != nil {
		return pg.diagnostics(path, buf)
	}
	if ds := packageClauseDiags(path, buf); ds != nil {
		return ds // a script with a package clause in an embed tree (lsp_embedimports.go)
	}
	if strings.HasSuffix(path, ".vuka.html") {
		if root, ok := hostTemplateRoot(path, buf); ok {
			for _, e := range hostCheck(root, path, buf) {
				off := e.Pos.Offset
				if off == 0 && e.Pos.Line > 1 {
					off = offsetAt(buf, e.Pos.Line, e.Pos.Column)
				}
				d.list = append(d.list, lspFromError(lspRange{d.at(off), d.at(off + e.Len)}, e))
			}
			return d
		}
	}
	src, hs := completableAt(path, buf, -1)
	m := vfile{from: src, cur: buf, hunks: hs}
	var others []transpile.File
	if strings.HasSuffix(path, ".vuka.html") {
		others = p.packageSources(path)
	}
	for _, e := range syntaxCheck(&p.syntax, path, src, others) {
		r := lspRange{d.at(m.curOff(e.Pos.Offset)), d.at(m.curOff(e.Pos.Offset + e.Len))}
		d.list = append(d.list, lspFromError(r, e))
	}
	return d
}

// syntaxChecker checks one file at a time for syntax errors, importing a
// JSX target from its export data. The module's own packages aren't loaded
// (the go command would have to build them): when one is a file's JSX
// target, only the build finds it.
type syntaxChecker struct {
	mu            sync.Mutex
	root, modPath string
	gomod         []byte
	imp           *load.Importer
}

// packageSources are the Go and .vuka files of the package of the template
// at path, as the editor has them: what its syntax check reads its package
// clause, imports and component type from.
func (p *proxy) packageSources(path string) []transpile.File {
	dir := filepath.Dir(path)
	entries, _ := os.ReadDir(dir)
	generated := map[string]bool{}
	for _, e := range entries {
		if isVuka(e.Name()) {
			generated[transpile.GoName(e.Name())] = true
		}
	}
	var out []transpile.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || generated[name] || strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, "_test.vuka") ||
			!strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, ".vuka") {
			continue
		}
		full := filepath.Join(dir, name)
		p.mu.Lock()
		src, ok := p.bufs[full]
		p.mu.Unlock()
		if !ok {
			var err error
			if src, err = os.ReadFile(full); err != nil {
				continue
			}
		}
		out = append(out, transpile.File{Name: name, Src: src})
	}
	return out
}

func (c *syntaxChecker) check(path string, src []byte, others []transpile.File) transpile.ErrorList {
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := filepath.Dir(path)
	root, modPath, err := load.ModuleRoot(dir)
	if err != nil {
		root, modPath = dir, ""
	}
	gomod, _ := os.ReadFile(filepath.Join(root, "go.mod"))
	if c.imp == nil || c.root != root || !bytes.Equal(gomod, c.gomod) {
		c.imp, c.root, c.modPath, c.gomod = load.NewModuleImporter(root), root, modPath, gomod
	}
	moduleRoot := ""
	if modPath != "" {
		moduleRoot = root
	}
	errs := transpile.Syntax(transpile.File{Name: filepath.Base(path), Src: src}, transpile.Options{
		Importer:   outside{c.imp, modPath},
		Path:       func(name string) string { return filepath.Join(dir, name) },
		Bare:       true,
		Dir:        dir,
		ModuleRoot: moduleRoot,
	}, others...)
	kept := errs[:0]
	for _, e := range errs {
		if !strings.HasPrefix(e.Msg, "JSX needs a target") {
			kept = append(kept, e)
		}
	}
	return kept
}

// outside imports packages outside the module only.
type outside struct {
	imp     types.Importer
	modPath string
}

func (o outside) Import(path string) (*types.Package, error) {
	if o.modPath != "" && (path == o.modPath || strings.HasPrefix(path, o.modPath+"/")) {
		return nil, errors.New(path + " is a package of this module")
	}
	return o.imp.Import(path)
}

// syntaxCheck is the syntax check syntaxOf runs; a test makes it panic.
var syntaxCheck = (*syntaxChecker).check

// compilerPanic is a panic of the compiler while it read the file at path,
// as the file's diagnostic: E0001, the internal compiler error.
func compilerPanic(path string, r any) *transpile.Error {
	return &transpile.Error{Code: "E0001", Pos: token.Position{Filename: path, Line: 1, Column: 1},
		Msg:  fmt.Sprintf("internal error: the compiler failed reading this file (%v)", r),
		Help: "please report it at https://github.com/vuka-lang/vuka/issues, with the file"}
}

// goVersionDiagnostics puts e, a module built by a newer Go than vuka's,
// on each of pkgs' files the editor has open, or on the first file when
// it has none open.
func goVersionDiagnostics(pkgs []*load.Package, bufs map[string][]byte, e *load.GoVersionError) transpile.ErrorList {
	var list transpile.ErrorList
	add := func(path string) {
		list = append(list, &transpile.Error{Pos: token.Position{Filename: path, Line: 1, Column: 1}, Msg: e.Error()})
	}
	first := ""
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			path := filepath.Join(pkg.Dir, f.Name)
			if !f.IsVuka() {
				continue
			}
			if first == "" {
				first = path
			}
			if _, open := bufs[path]; open {
				add(path)
			}
		}
	}
	if len(list) == 0 && first != "" {
		add(first)
	}
	return list
}

// routeFolderPath is go's complaint about a package in a route folder:
// pages/(admin) or pages/[id] is no import path, and vuka type-checks it
// through the package it maps it to (load.RouteMapped).
var routeFolderPath = regexp.MustCompile(`malformed import path "([^"]*/[(\[][^"/]*[)\]](?:/[^"]*)?)"`)

// withoutRouteFolders drops, from go's output in text, the complaints about
// route folders of the module modPath (any module when modPath is ""), each
// an unindented line with its indented continuation lines. ok is false when
// there are none to drop; kept is "" when nothing else is left.
func withoutRouteFolders(text, modPath string) (kept string, ok bool) {
	lines := strings.SplitAfter(text, "\n")
	var b strings.Builder
	for i := 0; i < len(lines); {
		j := i + 1
		for j < len(lines) && strings.HasPrefix(lines[j], "\t") {
			j++
		}
		entry := strings.Join(lines[i:j], "")
		if ownRouteFolder(entry, modPath) {
			ok = true
		} else {
			b.WriteString(entry)
		}
		i = j
	}
	if !ok {
		return text, false
	}
	return b.String(), true
}

func ownRouteFolder(entry, modPath string) bool {
	m := routeFolderPath.FindStringSubmatch(entry)
	return m != nil && (modPath == "" || strings.HasPrefix(m[1], modPath+"/"))
}

// modulePathOf is the module path the go.mod at path declares, "" when it
// can't be read.
func modulePathOf(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return modfile.ModulePath(data)
}

// withoutRouteFolderPaths drops gopls's diagnostics on the go.mod at path
// about its module's route folders, keeping the rest of a message that
// reports something else too; ok is false when there are none to drop.
func withoutRouteFolderPaths(path string, ds []any) ([]any, bool) {
	if filepath.Base(path) != "go.mod" {
		return ds, false
	}
	modPath := modulePathOf(path)
	kept := []any{}
	dropped := false
	for _, d := range ds {
		if m, _ := d.(map[string]any); m != nil {
			msg, _ := m["message"].(string)
			if rest, ok := withoutRouteFolders(msg, modPath); ok {
				dropped = true
				if strings.TrimSpace(rest) == "" {
					continue
				}
				c := maps.Clone(m)
				c["message"] = strings.TrimRight(rest, "\n")
				d = c
			}
		}
		kept = append(kept, d)
	}
	return kept, dropped
}

// tidyFailure is how gopls logs a go mod tidy that failed: the go.mod's URI
// and go's stderr.
var tidyFailure = regexp.MustCompile(`(?s)^(.*?tidy: diagnosing (\S+/go\.mod): err: [^\n]*?stderr: )(.*)$`)

// withoutRouteTidy rewrites gopls's window/logMessage or showMessage params
// reporting a failed tidy run: the stderr's complaints about the module's
// route folders are dropped, and drop is true when nothing else is left.
func withoutRouteTidy(params json.RawMessage) (out json.RawMessage, drop bool) {
	var mp map[string]any
	if json.Unmarshal(params, &mp) != nil {
		return params, false
	}
	msg, _ := mp["message"].(string)
	g := tidyFailure.FindStringSubmatch(msg)
	if g == nil {
		return params, false
	}
	rest, ok := withoutRouteFolders(g[3], modulePathOf(uriToPath(g[2])))
	if !ok {
		return params, false
	}
	if strings.TrimSpace(rest) == "" {
		return nil, true
	}
	mp["message"] = g[1] + rest
	b, err := json.Marshal(mp)
	if err != nil {
		return params, false
	}
	return b, false
}
