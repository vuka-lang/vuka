// Package vukalaravel installs vuka's embedded live pages as a package of
// a Laravel-style Go framework (go.laravel.com): added once in
// Options.Packages, it boots the embedded engine with the app's
// configuration, registers the /_vuka runtime routes itself, compiles
// resources/pages, bridges the framework's authentication into the pages'
// ctx.user, and answers the pages' injected fields and parameters from
// the framework's own services — no vuka.Provide anywhere:
//
//	laravel.Run(laravel.Options{
//		Routes: laravel.Routes{Web: routes.Web},
//		Packages: []laravel.Package{
//			vukalaravel.New[models.User](vukalaravel.Config[models.User]{
//				Services: vukalaravel.ServicesOf[services.App](),
//				Map: func(u *models.User) vukalaravel.Identity {
//					return vukalaravel.Identity{ID: strconv.Itoa(u.ID), Name: u.Name}
//				},
//			}),
//		},
//	})
//
// The context is the contract: a page's Mount runs on the request's own
// context, enriched by the framework's middleware chain, and live events
// run on a context carrying the socket-upgrade request's values — so
// laravel.ServicesOf, auth.User and the framework's other ctx-based calls
// work inside page handlers the normal way. Anything genuinely bound to
// one HTTP exchange (a per-request transaction, a response-writing
// helper) ends with the upgrade request and can't be used from a live
// event.
package vukalaravel

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/vuka-lang/vuka/embed/laravel/v2/internal/tap"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Identity is what Map derives from the app's user record: the id and
// permissions vuka's gates and guards match, and the name ctx.user.name
// renders. The whole record rides along as ctx.user's fields, so a Map
// names only what can't be guessed.
type Identity struct {
	ID    string
	Name  string
	Perms []string
}

// Config configures the package for the app's user type U.
type Config[U any] struct {
	// Map derives the vuka identity from a signed-in user. Required when
	// the app signs users in; without it visitors are anonymous.
	Map func(u *U) Identity

	// Services answers the pages' injected fields and parameters from the
	// framework's service container: ServicesOf[services.App]() for an
	// app whose services live in one struct. A field like `Store
	// *OrderStore` resolves from it per call, with the call's context.
	Services func(ctx context.Context) any

	// Users loads a user by id for the engine's own asks (a live page
	// rechecking its visitor). Without it, users seen on requests are
	// kept and answered from memory.
	Users func(ctx context.Context, id string) (*U, error)

	// Pages is the markup tree, embedded in the binary: the
	// resources.Pages that `vuka:install` writes. Unset, the package
	// serves resources/pages, else pages, from disk (reloaded live in
	// debug); outside debug, a missing directory fails Register.
	Pages fs.FS
	// Dir overrides the directory searched when Pages is unset.
	Dir string

	// Islands names a directory of built islands (vuka's manifest.json +
	// chunks layout, which the app's own bundler emits — see the
	// package's vite plugin) and IslandsFS the same layout embedded in
	// the binary (the plugin writes it to <build outDir>/vuka: pass
	// fs.Sub of the embedded build); IslandSources the component
	// sources, for compile-time placement and prop checks.
	Islands       string
	IslandsFS     fs.FS
	IslandSources string
	// IslandsHot is the directory a running Vite dev server writes its
	// islands' manifest to (the plugin's `hot`, default
	// storage/vuka-islands). In debug, an app whose dev server is up
	// when it starts follows that manifest — islands served with hot
	// reload — instead of Islands or IslandsFS.
	IslandsHot string

	// Shared computes the app's shared page data — what an Inertia app's
	// Share function returns — for ctx.shared: a page reads
	// {ctx.shared.name}, {ctx.shared.status}. fn runs per render, with the
	// framework's request (its session, its sign-in), and its map is the
	// value. An Inertia package that already has a Share function plugs it
	// in here, so one function feeds both kinds of page; see InertiaShared.
	// Unset, a request that went through inertia.Middleware reads the Share
	// function of the middleware in the app's Global, Web or API stack
	// (not one added to a route group). SharedFields lists the keys it
	// gives, which types the reads: a page naming another is a compile
	// error. Without it every key reads.
	Shared       func(r *web.Request) (map[string]any, error)
	SharedFields []string

	// Abilities names the framework's authorization abilities pages test
	// with {ctx.can("posts.create")}: each is evaluated for the signed-in
	// user per request with auth.Can, and the ones that pass are added to
	// the user's perms. Per-object checks stay in Go: an event calls
	// auth.Authorize(ctx, ability) itself, and its refusal is the event's
	// error.
	Abilities map[string]func(ctx context.Context, user *U) error

	// Policies names the framework's policies pages test on a record with
	// {ctx.can("update", order)}: the policy of the ability builds the
	// auth.Ability for the record the template holds (its JSON), and
	// auth.Can decides it for the signed-in user, so a policy reads the
	// same in markup, in a handler and in a gate. PolicyFor decodes the
	// record into the model a policy takes.
	Policies map[string]Policy[U]

	// SocketEvents has a live page's events go over its socket, as they
	// did before. By default each event, form submit or upload is an HTTP
	// request: a POST on the page's own route, which the framework's router
	// and middleware (session, CSRF, auth, tenancy, throttling, tracing,
	// transactions) run like any other. The socket skips all of them: its
	// events run on the context of the socket's upgrade request, once.
	SocketEvents bool

	// EngineSession keeps the engine's own visitor cookie (vk_visitor) and
	// session instead of the framework's. By default the engine has no
	// session of its own: the visitor is the framework's session, the CSRF
	// token its token, and a sign-out, a sign-in or a password change ends
	// the pages of the sessions it destroyed.
	EngineSession bool

	// RootView names the view the pages given to Page render in, the one
	// the app's other pages use: its {{.Head}} gets the head tags and its
	// {{.Body}} the page (see Root). Handler always uses a root view, "app"
	// when this is unset. A page sets its title and metadata with a
	// Head() head.Head method, or head.Merge in Mount.
	RootView string

	// Presenter answers the pages given to Handler, and the ones Routes
	// routes, in the app's own protocol. A request that went through
	// inertia.Middleware gets vuka pages as Inertia pages without one, so
	// Inertia's links reach them without a reload (see InertiaPresenter);
	// set Presenter for another protocol, or to tune the Inertia one
	// (Layout, NoServerRender), and it wins.
	Presenter Presenter

	// NoInertia turns that detection off: a request that went through
	// inertia.Middleware is answered as one that didn't, unless Presenter
	// is set.
	NoInertia bool

	// Components are the structs behind the pages tree's components (see
	// vuka.Components): props with Go types, and live components.
	Components []any
	// LayoutStructs are the structs behind layouts: live state, Mount and events
	// on one instance wrapped around the page (see vuka.LayoutStructs).
	LayoutStructs []any

	// Options are extra embed options applied after the package's own.
	Options []vuka.Option
}

// ServicesOf adapts the framework's typed service lookup for Config.
// Services: S is the app's services type, the one its routes read with
// laravel.ServicesOf[S](ctx).
func ServicesOf[S any]() func(ctx context.Context) any {
	return func(ctx context.Context) any { return laravel.ServicesOf[S](ctx) }
}

// Package is the installed package. Create it with New and list it in
// Options.Packages; its handlers and helpers hang off the same value.
type Package[U any] struct {
	cfg Config[U]

	once    sync.Once
	app     *vuka.App
	err     error
	appName string // the framework's app name: the title a page has none of
	base    string // the framework's base path, which the package's relative directories are in

	// pages are the Page calls, replayed by check on an engine of its own
	mu     sync.Mutex
	pages  []pageCall
	routes []pageRoute
	root   *routing.Router
	trees  []treeCall
	note   string            // why ctx.shared stays untyped, as the last check found
	report []vuka.PageReport // the pages, live or documents, as the last check found

	// broadcasts is the pages' subscriptions to the app's channels, set
	// as the package registers
	broadcasts *broadcasts

	// middleware is the app's final middleware, whose stacks hold
	// inertia.Middleware when the app has it
	middleware atomic.Pointer[laravel.Middleware]
}

type treeCall struct {
	name string
	fsys fs.FS
	opts []vuka.TreeOption
}

type pageCall struct {
	proto any
	opts  []vuka.PageOption
}

// New builds the package for the app's user type U.
func New[U any](cfg Config[U]) *Package[U] {
	return &Package[U]{cfg: cfg}
}

// App is the embedded vuka app, for anything the sugar doesn't cover.
// Valid once Register has run (laravel.New builds packages first).
func (p *Package[U]) App() *vuka.App {
	p.build(false)
	return p.app
}

// Register implements laravel.Package: it builds the embedded engine from
// the app's configuration, registers the /_vuka runtime routes and adds
// the vuka:check, vuka:islands, vuka:routes, vuka:build and vuka:install
// commands. The
// pages themselves are routed by the app (Page, Render), so the router
// stays the app's.
func (p *Package[U]) Register(r *laravel.Registrar) error {
	dev := false
	if c := r.Config(); c != nil {
		dev = c.App.Debug
		p.appName = c.App.Name
		p.base = c.App.BasePath
	}
	if err := p.checkPages(dev); err != nil {
		return err
	}
	p.broadcasts = p.newBroadcasts(r.Config())
	p.build(dev)
	if p.err != nil {
		return p.err
	}
	r.Channels(func(channels *routing.Channels) { p.broadcasts.capture(channels) })
	r.Web(func(route *routing.Router, _ *config.Config) {
		runtime := p.app.Runtime()
		route.Handle("/_vuka/{path...}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			runtime.ServeHTTP(tap.Wrap(w, r), r)
		}))
		p.mu.Lock()
		p.root = route
		p.mu.Unlock()
	})
	r.Commands(p.commands()...)
	if !p.cfg.EngineSession {
		r.Middleware(func(m *laravel.Middleware) {
			m.Web.Append(plant[U]{p})
		})
	}
	if !p.cfg.NoInertia {
		// the app's own Middleware option runs after packages: what its
		// stacks hold is read once a request comes
		r.Middleware(func(m *laravel.Middleware) { p.middleware.Store(m) })
	}
	if p.cfg.Map != nil {
		// pages and the live socket read the signed-in user off the
		// context, so the web stack authenticates U on every route —
		// appended here so the app doesn't have to (its own Middleware
		// option runs after packages and may still replace it)
		r.Middleware(func(m *laravel.Middleware) {
			m.Web.Append(auth.Session[U]{})
		})
	}
	if p.cfg.RootView != "" && p.cfg.EngineSession {
		r.Middleware(func(m *laravel.Middleware) {
			m.Web.Append(capture{})
		})
	}
	return nil
}

// newBroadcasts is the pages' link to the app's broadcasting, for the
// connection the app's configuration names.
func (p *Package[U]) newBroadcasts(c *config.Config) *broadcasts {
	b := &broadcasts{
		publish: func(ctx context.Context, topic string, data any) error { return p.app.Publish(ctx, topic, data) },
		logf:    func(format string, args ...any) { slog.Warn(fmt.Sprintf(format, args...)) },
	}
	if c != nil {
		b.connection = c.Broadcasting.Connection
		b.settings = c.Broadcasting.Connections[b.connection]
		b.appURL = c.App.URL
	}
	return b
}

// appRoutes are the app's routes, the framework's and the pages', once its
// routes file has run.
func (p *Package[U]) appRoutes() []web.Route {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.root == nil {
		return nil
	}
	return p.root.Routes()
}

// build makes the embedded app once.
func (p *Package[U]) build(dev bool) {
	p.once.Do(func() {
		p.app, p.err = vuka.New(p.options(dev)...)
		if p.err == nil {
			go p.closeOnStop()
		}
	})
}

// options are the embed options the package's configuration makes.
func (p *Package[U]) options(dev bool) []vuka.Option {
	opts := []vuka.Option{vuka.OnMount(onMount), vuka.FormValidation(formValidator{})}
	if p.appName != "" {
		opts = append(opts, vuka.Name(p.appName))
	}
	if p.cfg.Pages != nil {
		opts = append(opts, vuka.Pages(p.cfg.Pages))
		if dev {
			// the checked-out tree serves while it exists and reloads on
			// a save: the embedded copy is the build's, never the edit's
			opts = append(opts, vuka.Dir(p.abs(p.dir())))
		}
	} else {
		opts = append(opts, vuka.Dir(p.abs(p.dir())))
	}
	if dev {
		opts = append(opts, vuka.Dev())
	}
	if p.broadcasts != nil {
		opts = append(opts, vuka.Subscriptions(p.broadcasts))
	}
	if p.cfg.Map != nil {
		opts = append(opts, vuka.Identity(func(r *http.Request) *vuka.User {
			return p.user(r.Context())
		}))
	}
	if p.cfg.Users != nil {
		opts = append(opts, vuka.Users(func(ctx context.Context, id string) (*vuka.User, error) {
			u, err := p.cfg.Users(ctx, id)
			if err != nil || u == nil {
				return nil, err
			}
			return p.identity(u), nil
		}))
	}
	if p.cfg.Services != nil {
		opts = append(opts, vuka.Resolve(p.resolve))
	}
	if !p.cfg.EngineSession {
		opts = append(opts, vuka.SessionStore(frameworkSession{}))
	}
	if !p.cfg.SocketEvents {
		opts = append(opts, vuka.HTTPEvents())
	}
	if !p.cfg.EngineSession {
		opts = append(opts, vuka.FlashStore(flashRead, flashWrite), vuka.Feedback(feedbackRead))
	}
	if shared := p.shared(); shared != nil {
		opts = append(opts, vuka.Shared(func(ctx context.Context) (map[string]any, error) {
			r := requestOf(ctx)
			if r == nil {
				return map[string]any{}, nil
			}
			return shared(r.WithContext(ctx)) // the render's context: the guard auth.Session added after the request was planted
		}, p.cfg.SharedFields...))
	}
	if len(p.cfg.Policies) > 0 {
		opts = append(opts, vuka.Can(p.can))
	}
	if dir, fsys := p.islandSource(dev); dir != "" {
		opts = append(opts, vuka.Islands(p.abs(dir)))
	} else if fsys != nil {
		opts = append(opts, vuka.IslandsFS(fsys))
	}
	if p.cfg.IslandSources != "" {
		opts = append(opts, vuka.IslandSources(p.abs(p.cfg.IslandSources)))
	}
	opts = append(opts, vuka.ExternalRoutes(p.external))
	if len(p.cfg.LayoutStructs) > 0 {
		opts = append(opts, vuka.LayoutStructs(p.cfg.LayoutStructs...))
	}
	if len(p.cfg.Components) > 0 {
		opts = append(opts, vuka.Components(p.cfg.Components...))
	}
	opts = append(opts, p.cfg.Options...)
	return opts
}

// dir is the pages directory read from disk when Pages is unset.
func (p *Package[U]) dir() string {
	if p.cfg.Dir != "" {
		return p.cfg.Dir
	}
	if _, err := os.Stat(p.abs("resources/pages")); err != nil {
		return "pages"
	}
	return "resources/pages"
}

// abs is a relative directory of the configuration in the framework's base
// path, the directory of go.mod while developing, whichever directory the
// app or its tests run from.
func (p *Package[U]) abs(dir string) string {
	if dir == "" || p.base == "" || filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(p.base, dir)
}

// checkPages fails the boot of a production app whose pages aren't
// embedded and aren't on disk either, instead of every page's first
// request. `vuka:install` is the one command that runs before the tree
// exists, so it is let through.
func (p *Package[U]) checkPages(dev bool) error {
	if dev || p.cfg.Pages != nil || len(os.Args) > 1 && os.Args[1] == "vuka:install" {
		return nil
	}
	dir := p.dir()
	if st, err := os.Stat(p.abs(dir)); err == nil && st.IsDir() {
		return nil
	}
	return fmt.Errorf("vukalaravel: the pages directory %q doesn't exist and Config.Pages is unset: "+
		"run `laravel vuka:install` and set Config.Pages to resources.Pages, which embeds the tree in the binary", dir)
}

// islandSource is where the app's built islands are: a directory, or the
// embedded build. In debug it is the Vite dev server's manifest while the
// server is alive; else Islands, else IslandsFS.
func (p *Package[U]) islandSource(dev bool) (dir string, fsys fs.FS) {
	hot := cmp.Or(p.cfg.IslandsHot, filepath.Join("storage", "vuka-islands"))
	switch {
	case dev && devServing(p.abs(hot)):
		return hot, nil
	case p.cfg.Islands != "":
		return p.cfg.Islands, nil
	}
	return "", p.cfg.IslandsFS
}

func fileExists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

// check compiles every page the app's routes registered on an engine of
// its own, outside debug mode: the app's engine, in debug mode, keeps a
// compile error for the broken page's requests instead of failing.
func (p *Package[U]) check(ctx context.Context) error {
	p.build(false)
	if p.err != nil {
		return p.err
	}
	app, err := vuka.New(p.options(false)...)
	if err != nil {
		return err
	}
	defer app.Close(context.WithoutCancel(ctx))
	p.mu.Lock()
	pages := slices.Clone(p.pages)
	trees := slices.Clone(p.trees)
	p.mu.Unlock()
	for _, tr := range trees {
		if err := app.Tree(tr.name, tr.fsys, tr.opts...); err != nil {
			return err
		}
	}
	for _, pg := range pages {
		app.Page(pg.proto, pg.opts...)
	}
	if err := app.Check(ctx); err != nil {
		return err
	}
	rep, _ := app.Report(ctx)
	p.mu.Lock()
	p.note = app.SharedNote()
	p.report = rep
	p.mu.Unlock()
	return nil
}

// sharedNote is why ctx.shared stays untyped, after a check.
func (p *Package[U]) sharedNote() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.note
}

// pageReport is which pages are live and which documents, after a check.
func (p *Package[U]) pageReport() []vuka.PageReport {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.report)
}

// closeGrace bounds the engine's graceful close when the process is told to
// stop: well inside the framework's own shutdown timeout, so the server's
// drain isn't what runs out.
const closeGrace = 5 * time.Second

// closeOnStop closes the engine when the process gets the signals the
// framework's serve command stops on (SIGINT, SIGTERM). The framework's
// graceful shutdown waits for every request in flight, and a live page on
// the event-stream fallback transport is one that never returns on its own —
// left open, it holds the whole shutdown until the server's timeout cuts it
// off, and a dev loop restarting the binary then races the old process for
// the port. A Package has no shutdown hook to ride, so the package watches
// the signals itself and closes the engine: live pages close and unmount,
// their streams and sockets end, and the server's shutdown drains at once.
//
// The watch stops at the first signal, so a second signal gets the process's
// default handling back (in a laravel.Run process the framework already ends
// the process on the second signal). A process that runs the application
// through App.Call installs no signal handlers of its own; with this package
// installed, its first SIGINT or SIGTERM closes the engine instead of ending
// the process — such a program handles its own signals, as App.Call's
// documentation has it stop by canceling ctx.
func (p *Package[U]) closeOnStop() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
	signal.Stop(ch)
	ctx, cancel := context.WithTimeout(context.Background(), closeGrace)
	defer cancel()
	p.app.Close(ctx)
}

// user is the request's (or a live call's) signed-in identity, read from
// the context the framework's middleware enriched.
func (p *Package[U]) user(ctx context.Context) (eu *vuka.User) {
	// a route outside the web stack has no guard for U: its visitor is
	// anonymous, not a panic
	defer func() { recover() }()
	u := auth.User[U](ctx)
	if u == nil {
		return nil
	}
	eu = p.identity(u)
	if len(p.cfg.Abilities) > 0 {
		eu.Perms = append(slices.Clone(eu.Perms), p.abilities(ctx)...)
	}
	return eu
}

func (p *Package[U]) identity(u *U) *vuka.User {
	id := p.cfg.Map(u)
	return &vuka.User{ID: id.ID, Name: id.Name, Perms: id.Perms, Data: u}
}

// abilities are the configured abilities the user of ctx holds.
func (p *Package[U]) abilities(ctx context.Context) []string {
	var out []string
	for name, a := range p.cfg.Abilities {
		if ok, err := auth.Can[U](ctx, a); err == nil && ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// can is a template's ctx.can(ability, record): the ability's policy
// builds the framework's ability for the record, and auth.Can decides it
// for the request's user.
func (p *Package[U]) can(ctx context.Context, ability string, record any) (ok bool, err error) {
	pol := p.cfg.Policies[ability]
	if pol == nil {
		return false, fmt.Errorf("vukalaravel: ctx.can(%q, record): no policy of that name in Config.Policies", ability)
	}
	defer func() {
		if r := recover(); r != nil { // a route outside the web stack has no guard for U: its visitor is a guest
			ok, err = false, nil
		}
	}()
	a, err := pol(ctx, record)
	if err != nil {
		return false, err
	}
	return auth.Can[U](ctx, a)
}

// resolve answers an injected field or parameter from the app's services:
// the services value itself when it is one, else its first field (walking
// embedded structs) assignable to the wanted type.
func (p *Package[U]) resolve(ctx context.Context, t reflect.Type) (any, bool) {
	defer func() { recover() }() // ServicesOf outside an app context panics; a miss is a miss
	s := p.cfg.Services(ctx)
	if s == nil {
		return nil, false
	}
	sv := reflect.ValueOf(s)
	if sv.Type().AssignableTo(t) {
		return s, true
	}
	if v, ok := fieldOf(sv, t); ok {
		return v, true
	}
	return nil, false
}

func fieldOf(sv reflect.Value, t reflect.Type) (any, bool) {
	for sv.Kind() == reflect.Ptr {
		if sv.IsNil() {
			return nil, false
		}
		sv = sv.Elem()
	}
	if sv.Kind() != reflect.Struct {
		return nil, false
	}
	st := sv.Type()
	for i := 0; i < st.NumField(); i++ {
		f := st.Field(i)
		if !f.IsExported() {
			continue
		}
		fv := sv.Field(i)
		if f.Type.AssignableTo(t) {
			return fv.Interface(), true
		}
		if f.Anonymous {
			if v, ok := fieldOf(fv, t); ok {
				return v, true
			}
		}
	}
	return nil, false
}

// Page is the live page's handler for the app's router — the registration
// and the handler in one, as vuka.App.Page:
//
//	route.Handle("GET /orders/{id}", pkg.Page(&pages.Orders{}, vuka.Route("/orders/{id}")))
//
// With Config.RootView the page renders in that view. An Inertia visit to
// it loads the page in full; Handler with a Presenter answers it as an
// Inertia page.
func (p *Package[U]) Page(proto any, opts ...vuka.PageOption) http.Handler {
	return p.wrap(p.page(proto, opts...), reflect.TypeOf(proto).Elem().Name())
}

// wrap is the engine's handler for a page as Page serves it: in the root
// view when there is one, and an Inertia visit left to a full load.
func (p *Package[U]) wrap(h http.Handler, name string) http.Handler {
	if p.cfg.RootView != "" {
		h = p.inRootView(h, name)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !leaveInertia(w, r) {
			h.ServeHTTP(w, r)
		}
	})
}

// page registers the page and is the engine's own handler for it.
func (p *Package[U]) page(proto any, opts ...vuka.PageOption) http.Handler {
	p.build(false)
	p.mu.Lock()
	p.pages = append(p.pages, pageCall{proto: proto, opts: opts})
	p.mu.Unlock()
	return p.app.Page(proto, opts...)
}

// leaveInertia answers an Inertia visit to a vuka page the way the
// protocol has an app leave its client-side routing: 409 with
// X-Inertia-Location, which makes the client load the URL as a full page.
// It reports whether it answered.
func leaveInertia(w http.ResponseWriter, r *http.Request) bool {
	if !slices.Contains(w.Header().Values("Vary"), "X-Inertia") {
		w.Header().Add("Vary", "X-Inertia")
	}
	if !strings.EqualFold(r.Header.Get("X-Inertia"), "true") {
		return false
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]), "https") {
		scheme = "https"
	}
	w.Header().Set("X-Inertia-Location", scheme+"://"+r.Host+r.URL.RequestURI())
	w.WriteHeader(http.StatusConflict)
	return true
}

// Tree adds a domain's page tree: its markup beside its Go (a go:embed of
// its pages directory), its pages named by their package, its components
// and layouts resolved in the tree first and then in the app's own. A
// domain's package registers its tree from its own Register, so the
// domain owns its routes, policies and markup in one place. Add trees
// before the first request.
func (p *Package[U]) Tree(name string, fsys fs.FS, opts ...vuka.TreeOption) error {
	p.build(false)
	if p.err != nil {
		return p.err
	}
	if err := p.app.Tree(name, fsys, opts...); err != nil {
		return err
	}
	p.mu.Lock()
	p.trees = append(p.trees, treeCall{name: name, fsys: fsys, opts: opts})
	p.mu.Unlock()
	return nil
}

// Render renders a page with pre-set props inside an ordinary handler.
func (p *Package[U]) Render(w http.ResponseWriter, r *http.Request, page any) error {
	p.build(false)
	if leaveInertia(w, r) {
		return nil
	}
	return p.app.Render(w, r, page)
}

// Ready builds the engine now — compile errors at boot instead of the
// first request. laravel's New calls Register, which registers routes; an
// app that wants the compile at boot calls Ready from main after New.
func (p *Package[U]) Ready(ctx context.Context) error {
	p.build(false)
	if p.err != nil {
		return p.err
	}
	return p.app.Ready(ctx)
}

// Close stops the engine gracefully: open live pages close and unmount.
func (p *Package[U]) Close(ctx context.Context) error {
	if p.broadcasts != nil {
		p.broadcasts.stop()
	}
	if p.app == nil {
		return nil
	}
	return p.app.Close(ctx)
}

var _ laravel.Package = (*Package[struct{}])(nil)
