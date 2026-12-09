package vuka

import (
	"context"
	"fmt"
	"html"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vuka-lang/web/v2/engine"
)

// App serves the registered pages. Its handlers build the engine lazily:
// on the first request one serves, or on Ready.
type App struct {
	cfg config

	mu         sync.Mutex
	decls      []*decl
	built      atomic.Pointer[build]
	closed     bool
	islandsDir string // IslandsFS unpacked, once per App

	devWatch sync.Once
	appFile  string                 // the Go file that declares the app (devnotice.go)
	notice   atomic.Pointer[notice] // the rebuild notice of Dev
}

// decl is one app.Page registration.
type decl struct {
	proto any
	d     pageDecl
	typ   reflect.Type
}

// build is one engine generation: swapped whole on a Dev reload.
type build struct {
	e        *engine.Engine
	handler  http.Handler
	schemas  map[reflect.Type]*pageSchema
	err      error           // the build failed: Dev serves the diagnostic
	broken   map[string]bool // Dev: routes of the pages a failed reload named
	manifest []byte
	br       *bridge
	reports  []PageReport
	shared   map[reflect.Type]string // the shared components' names, by type (shared.go)
}

// New collects the app's options. The engine builds on the first request
// (or Ready), so every Page registration is in by then.
func New(opts ...Option) (*App, error) {
	a := &App{}
	a.declaredAt()
	for _, o := range opts {
		if err := o(&a.cfg); err != nil {
			return nil, err
		}
	}
	if a.cfg.pages == nil && a.cfg.pagesDir == "" && len(a.cfg.trees) == 0 {
		return nil, fmt.Errorf("embed: no pages: pass vuka.Pages (an fs.FS), vuka.Dir (a directory) or vuka.Tree")
	}
	if a.cfg.islands != "" && a.cfg.islandsFS != nil {
		return nil, fmt.Errorf("embed: both Islands and IslandsFS: pass one")
	}
	for _, p := range a.cfg.components {
		if t := reflect.TypeOf(p); t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct && embedsShared(t.Elem()) {
			sharedApps.add(t.Elem(), a) // Broadcast reaches it before its first build
		}
	}
	return a, nil
}

// Page registers a live page and hands back the handler to mount on the
// program's router. proto is a pointer to the page's struct; its non-zero
// fields are the route's presets (every mount starts from them). Options
// declare the route's parameters (Route), pin the markup (File) and name
// guards and layouts.
//
// The handler serves the page's route as the engine routes it, so the
// pattern it is mounted on should match Route (the default:
// "/"+the type's name, lowercased). Register every page before the first
// request; the engine builds once.
func (a *App) Page(proto any, opts ...PageOption) http.Handler {
	var d pageDecl
	for _, o := range opts {
		o(&d)
	}
	t := reflect.TypeOf(proto)
	a.mu.Lock()
	a.decls = append(a.decls, &decl{proto: proto, d: d, typ: t})
	a.mu.Unlock()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := a.ready(r.Context())
		if err != nil {
			a.serveBuildError(w, err)
			return
		}
		if b.err != nil && (b.broken == nil || b.broken[pathOnly(r)]) {
			a.serveBuildError(w, b.err)
			return
		}
		w, r = a.withNotice(w, r)
		b.handler.ServeHTTP(w, a.withIdentity(r))
	})
}

// Render serves page inside an ordinary handler, with the given struct's
// values as the mount's starting state — Inertia's render-with-props. The
// page must also be registered with app.Page (anywhere; the handler need
// not be mounted) or Render registers it with its defaults on first use.
func (a *App) Render(w http.ResponseWriter, r *http.Request, page any) error {
	t := reflect.TypeOf(page)
	a.mu.Lock()
	known := false
	for _, d := range a.decls {
		if d.typ == t {
			known = true
			break
		}
	}
	if !known && a.built.Load() == nil {
		a.decls = append(a.decls, &decl{proto: page, d: pageDecl{}, typ: t})
	}
	a.mu.Unlock()
	b, err := a.ready(r.Context())
	if err != nil {
		a.serveBuildError(w, err)
		return err
	}
	s, ok := b.schemas[t]
	if !ok {
		err := fmt.Errorf("embed: Render(%T): the page isn't registered (app.Page it before the first request)", page)
		a.serveBuildError(w, err)
		return err
	}
	pv := reflect.ValueOf(page)
	r2 := r.Clone(context.WithValue(r.Context(), renderCtxKey, &renderPreset{component: s.name, value: pv}))
	r2.URL.Path = fillRoute(s, pv)
	r2.RequestURI = r2.URL.RequestURI() // consistent with the rewritten path (mount-prefix resolution)
	w, r2 = a.withNotice(w, r2)
	b.handler.ServeHTTP(w, a.identityInto(r2, r))
	return nil
}

// Runtime is the engine's own surface — the live socket, the runtime's
// scripts, uploads, the kit's CSS — all under /_vuka/. Mount it once, at
// the prefix the pages share:
//
//	mux.Handle("/_vuka/", app.Runtime())
func (a *App) Runtime() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := pathOnly(r)
		if p != "/_vuka" && !strings.HasPrefix(p, "/_vuka/") {
			http.NotFound(w, r)
			return
		}
		if a.cfg.dev && strings.HasSuffix(p, "/dev-status") {
			a.devStatus(w)
			return
		}
		b, err := a.ready(r.Context())
		if err != nil {
			a.serveBuildError(w, err)
			return
		}
		b.handler.ServeHTTP(w, a.withIdentity(r))
	})
}

// Ready builds the engine now, surfacing compile and wiring errors where
// a program can fail fast (its boot), instead of on the first request.
func (a *App) Ready(ctx context.Context) error {
	_, err := a.ready(ctx)
	return err
}

// Publish broadcasts data on a topic: pages subscribed to it get their
// Info call.
func (a *App) Publish(ctx context.Context, topic string, data any) error {
	b, err := a.ready(ctx)
	if err != nil {
		return err
	}
	return b.e.Publish(ctx, topic, data)
}

// Close stops the engine gracefully: open live pages close and unmount.
func (a *App) Close(ctx context.Context) error {
	a.mu.Lock()
	a.closed = true
	b := a.built.Load()
	a.mu.Unlock()
	sharedApps.drop(a)
	if b == nil || b.e == nil {
		return nil
	}
	return b.e.Close(ctx)
}

// ready is the current build, made on first need.
func (a *App) ready(ctx context.Context) (*build, error) {
	if b := a.built.Load(); b != nil {
		return b, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if b := a.built.Load(); b != nil {
		return b, nil
	}
	if a.closed {
		return nil, fmt.Errorf("embed: the app is closed")
	}
	b, err := a.buildLocked(context.WithoutCancel(ctx))
	if err != nil {
		if !a.cfg.dev {
			return nil, err
		}
		b = &build{err: err, handler: http.NotFoundHandler(), schemas: map[reflect.Type]*pageSchema{}}
	}
	a.built.Store(b)
	if a.cfg.dev && (a.cfg.pagesDir != "" || a.hasTreeDir()) {
		a.devWatch.Do(func() {
			if len(a.watched()) > 0 {
				go a.watchPages()
				return
			}
			a.logf("embed: Dev: the pages directories aren't there — serving the embedded FS; markup reloads are off")
		})
	}
	return b, nil
}

// buildLocked compiles the pages and starts an engine over them.
func (a *App) buildLocked(ctx context.Context) (*build, error) {
	deps, err := newDepSet(a.cfg.provides)
	if err != nil {
		return nil, err
	}
	t, err := readTree(a.pagesFS(), "")
	if err != nil {
		return nil, err
	}
	var trees []*tree
	for _, tc := range a.cfg.trees {
		dt, err := readTree(tc.source(), tc.name)
		if err != nil {
			return nil, fmt.Errorf("embed: tree %s: %w", tc.name, err)
		}
		dt.cfg = tc
		trees = append(trees, dt)
	}
	br := &bridge{app: a, stateless: map[string]*pageSchema{}, schemas: map[string]*pageSchema{}, aliases: map[string]*pageSchema{}, deps: deps, guards: map[string]*guardFn{}, users: map[string]*User{}}
	keep := a.cfg.keep
	if keep == 0 {
		keep = defaultKeep
	}
	br.cache = newInstCache(keep)
	for name, fn := range a.cfg.guards {
		g, err := guardOf(fn, deps)
		if err != nil {
			return nil, fmt.Errorf("%w (guard %q)", err, name)
		}
		br.guards[name] = g
	}
	byType := map[reflect.Type]*pageSchema{}
	var schemas []*pageSchema
	var declOf []*decl
	for _, d := range a.decls {
		if _, ok := byType[d.typ]; ok {
			continue // one schema per type; the first Page's options win
		}
		s, err := schemaOf(d.proto, deps)
		if err != nil {
			return nil, err
		}
		byType[d.typ] = s
		schemas = append(schemas, s)
		declOf = append(declOf, d)
	}
	qualifyNames(schemas)
	routeNames := map[string]*pageSchema{}
	bare := map[string]int{}
	for _, s := range schemas {
		bare[s.typeName]++
	}
	for i, s := range schemas {
		d := declOf[i]
		if bare[s.typeName] == 1 {
			br.aliases[s.typeName] = s
		}
		pt, err := pageTree(t, trees, s, d.d.tree)
		if err != nil {
			return nil, err
		}
		s.tree = pt
		pageTree := t
		if pt != nil {
			pageTree = pt
		}
		if d.d.file != "" {
			s.file = pageTree.pinned(d.d.file)
			if _, ok := pageTree.src[s.file]; !ok {
				return nil, fmt.Errorf("embed: %s: no %s in %s", s.name, s.file, pageTree.describe())
			}
		} else if f, err := foundPageFile(s.typ, pageTree); err != nil {
			return nil, err
		} else if f != "" {
			s.file = f + ext
		} else {
			p, err := pageTree.fileFor(s.typeName)
			if err != nil {
				return nil, err
			}
			s.file = p + ext
		}
		s.route = d.d.route
		s.assertDoc, s.forceLive = d.d.notLive, d.d.forceLive
		s.routeName = d.d.routeName
		if s.routeName == "" && d.d.nameFn != nil {
			s.routeName = d.d.nameFn()
		}
		var tcfg *treeCfg
		if pt != nil {
			tcfg = pt.cfg
			s.guards = append(slices.Clone(tcfg.guards), d.d.guards...)
		} else {
			s.guards = d.d.guards
		}
		if pt == nil {
			if fg := a.cfg.folderGuardsOf(strings.TrimSuffix(s.file, ext)); len(fg) > 0 {
				s.guards = append(fg, s.guards...)
			}
		}
		if s.route == "" {
			s.route = tcfg.routeOf(defaultRoute(s.typeName))
		}
		for _, g := range s.guards {
			if _, ok := br.guards[g]; !ok {
				return nil, fmt.Errorf("embed: %s names guard %q, which no vuka.GuardFunc declares", s.name, g)
			}
		}
		if fl, ok := foundLayoutsOf(s.typ); ok && !d.d.hasLayouts {
			if err := checkLayoutNames(s, fl, pt, t); err != nil {
				return nil, err
			}
			s.layouts = layoutsOf(pt, t, fl.names)
		} else if d.d.hasLayouts {
			s.layouts = layoutsOf(pt, t, d.d.layouts)
		} else if fl := folderLayouts(pageTree, strings.TrimSuffix(s.file, ext)); len(fl) > 0 {
			s.layouts = layoutsOf(pt, t, fl)
		} else {
			s.layouts = defaultLayouts(pt, t)
		}
		if _, ok := br.schemas[s.name]; ok {
			return nil, fmt.Errorf("embed: two pages named %s", s.name)
		}
		if a.cfg.resolve == nil {
			// without a resolver, every injected type must be provided:
			// say so at the build, not on the first call
			for _, fi := range s.fields {
				if fi.kind == kindDep && !deps.has(fi.depType) {
					return nil, fmt.Errorf("embed: %s.%s needs a %s, and nothing provides it: vuka.Provide it (or install a framework adapter's vuka.Resolve)", s.name, fi.name, fi.depType)
				}
			}
			loaders := maps.Clone(s.events)
			for _, g := range s.groups {
				loaders[g.loader.name] = g.loader
			}
			for name, mi := range loaders {
				for _, dt := range mi.deps {
					if !deps.has(dt) {
						return nil, fmt.Errorf("embed: %s.%s needs a %s, and nothing provides it: vuka.Provide it (or install a framework adapter's vuka.Resolve)", s.name, name, dt)
					}
				}
			}
		}
		br.schemas[s.name] = s
	}
	for _, s := range schemas {
		if s.routeName == "" {
			continue
		}
		if prev := routeNames[s.routeName]; prev != nil {
			return nil, fmt.Errorf("embed: the routes of %s (%s) and %s (%s) are both named %q: name one of them (.Name(…) or vuka.RouteName)", prev.name, prev.route, s.name, s.route, s.routeName)
		}
		routeNames[s.routeName] = s
	}
	comps, err := a.componentSchemas(deps, t, trees, schemas)
	if err != nil {
		return nil, err
	}
	if v := a.cfg.formValidator; v != nil {
		for _, s := range schemas {
			markValidated(s, v)
		}
		for _, c := range comps {
			markValidated(c.pageSchema, v)
		}
	}
	lcomps, err := a.layoutSchemas(deps, t)
	if err != nil {
		return nil, err
	}
	comps = append(comps, lcomps...)
	for _, dt := range trees {
		dl, err := a.layoutSchemas(deps, dt)
		if err != nil {
			return nil, err
		}
		comps = append(comps, dl...)
	}
	for _, c := range comps {
		if !c.live {
			br.stateless[c.component] = c.pageSchema
			continue
		}
		if _, ok := br.schemas[c.name]; ok {
			return nil, fmt.Errorf("embed: two components named %s", c.name)
		}
		if a.cfg.resolve == nil {
			for _, fi := range c.fields {
				if fi.kind == kindDep && !deps.has(fi.depType) {
					return nil, fmt.Errorf("embed: %s.%s needs a %s, and nothing provides it: vuka.Provide it (or install a framework adapter's vuka.Resolve)", c.name, fi.name, fi.depType)
				}
			}
		}
		br.schemas[c.name] = c.pageSchema
	}
	if len(schemas) == 0 {
		return nil, fmt.Errorf("embed: no pages registered: app.Page each page before the first request")
	}
	islands, err := a.islandList()
	if err != nil {
		return nil, err
	}
	islandsDir, err := a.islandsDirLocked()
	if err != nil {
		return nil, err
	}
	mb, err := buildManifest(&a.cfg, t, trees, schemas, comps, islands, islandsDir)
	if err != nil {
		return nil, err
	}
	a.syncRegistry(append([]*tree{t}, trees...), mb)
	e, err := engine.New(ctx, engine.Config{
		Manifest:        mb,
		Host:            br,
		Caps:            []string{"layouts", "errors", "flash", "push", "session", "streams", "resubscribe", "form_errors", "forms", "kit", "signals", "uploads", "shared"},
		Dev:             a.cfg.dev,
		SecureCookie:    a.cfg.secure,
		Store:           a.cfg.store,
		DB:              a.cfg.db,
		DBDialect:       a.cfg.dbDialect,
		Sessions:        sessionsOf(a.cfg.sessions),
		HTTPEvents:      a.cfg.httpEvents,
		HibernateAfter:  a.cfg.hibernate,
		Relay:           a.cfg.relay,
		Log:             a.cfg.log,
		ShutdownTimeout: a.cfg.shutdown,
	})
	if err != nil {
		return nil, err
	}
	br.engine = e
	shared := map[reflect.Type]string{}
	for _, c := range comps {
		if c.shared {
			shared[c.typ] = c.name
			sharedApps.add(c.typ, a)
		}
	}
	return &build{e: e, handler: e.Handler(), schemas: byType, manifest: mb, br: br, shared: shared}, nil
}

// sessionsOf is s as the engine's interface; a nil stays nil. The sign-in
// is the one Identity read off the request.
func sessionsOf(s Sessions) engine.Sessions {
	if s == nil {
		return nil
	}
	return engineSessions{s}
}

type engineSessions struct{ Sessions }

func (engineSessions) User(ctx context.Context) *engine.SessionUser {
	u, _ := ctx.Value(userCtxKey).(*User)
	if u == nil {
		return nil
	}
	return &engine.SessionUser{ID: u.ID, Perms: u.Perms, Record: userRecord(u)}
}

// CloseSession closes the live pages of the framework's session id (a
// Sessions' ID): after its sign-out, so no stale tab keeps running. It
// returns how many closed; they load again, and the framework answers.
func (a *App) CloseSession(id string) int {
	b := a.built.Load()
	if b == nil || b.e == nil || id == "" {
		return 0
	}
	return b.e.CloseSession(id)
}

// CloseUsers closes the live pages whose visitor match selects, with the
// context of the page's join: ones signed in as a user whose other
// sessions the framework ended, say.
func (a *App) CloseUsers(match func(ctx context.Context, u *User) bool) int {
	b := a.built.Load()
	if b == nil || b.e == nil {
		return 0
	}
	return b.e.CloseLive(func(ctx context.Context) bool {
		u, _ := ctx.Value(userCtxKey).(*User)
		return u != nil && match(ctx, u)
	})
}

// withIdentity plants the request's signed-in user for the bridge.
func (a *App) withIdentity(r *http.Request) *http.Request {
	if a.cfg.identity == nil {
		return r
	}
	u := a.cfg.identity(r)
	return r.WithContext(context.WithValue(r.Context(), userCtxKey, u))
}

// identityInto plants the ORIGINAL request's user on a rewritten clone.
func (a *App) identityInto(clone, orig *http.Request) *http.Request {
	if a.cfg.identity == nil {
		return clone
	}
	u := a.cfg.identity(orig)
	return clone.WithContext(context.WithValue(clone.Context(), userCtxKey, u))
}

// fillRoute is the page's route path with its URL fields' values in the
// parameters' places.
func fillRoute(s *pageSchema, pv reflect.Value) string {
	route := s.route
	if !strings.Contains(route, "{") {
		return route
	}
	vals := map[string]string{}
	for _, fi := range s.fields {
		if fi.kind == kindURL {
			vals[fi.url] = fmt.Sprint(fieldValue(pv.Elem().FieldByIndex(fi.idx), fi))
		}
	}
	parts := strings.Split(route, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			name := strings.TrimSuffix(strings.TrimPrefix(p, "{"), "}")
			name = strings.TrimSuffix(name, "...")
			if v, ok := vals[name]; ok {
				parts[i] = v
			}
		}
	}
	return strings.Join(parts, "/")
}

func pathOnly(r *http.Request) string {
	return r.URL.Path
}

// logf writes to the configured log, or stderr.
func (a *App) logf(format string, args ...any) {
	if a.cfg.log != nil {
		a.cfg.log.Printf(format, args...)
		return
	}
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

// serveBuildError renders a failed build: the compiler's file:line
// E-codes in development, a plain 500 otherwise.
func (a *App) serveBuildError(w http.ResponseWriter, err error) {
	if !a.cfg.dev {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	fmt.Fprintf(w, "<!doctype html><title>vuka: the pages don't compile</title><body style=\"font: 14px/1.5 ui-monospace, monospace; padding: 2rem; background: #1c1c1e; color: #eee\"><h1 style=\"font-size: 1.1rem; color: #ff6b6b\">the pages don't compile</h1><pre style=\"white-space: pre-wrap\">%s</pre></body>", html.EscapeString(err.Error()))
}
