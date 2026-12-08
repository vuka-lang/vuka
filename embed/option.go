package vuka

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
)

// Option configures New.
type Option func(*config) error

type config struct {
	keep          time.Duration // how long an idle page's instance is kept (KeepInstances); 0: the default
	pages         fs.FS
	pagesDir      string // Dir: the real path, watched under Dev
	trees         []*treeCfg
	dev           bool
	checkImports  bool // type-check the calls markup makes of imported packages (Dev, Check)
	provides      []any
	components    []any
	layoutStructs []any
	resolve       func(ctx context.Context, t reflect.Type) (any, bool)
	identity      func(*http.Request) *User
	users         func(ctx context.Context, id string) (*User, error)
	guards        map[string]any
	folderGuards  []folderGuard
	islands       string
	islandsFS     fs.FS
	islandSrc     string
	store         string
	db            *sql.DB
	sessions      Sessions
	httpEvents    bool
	subscriber    Subscriber
	vars          []ctxVar
	can           func(ctx context.Context, ability string, record any) (bool, error)
	flash         *flashStore
	feedback      func(ctx context.Context) (map[string][]string, map[string]any)
	dbDialect     string
	relay         string
	secure        bool
	log           *log.Logger
	name          string
	shutdown      time.Duration
	onMount       func(ctx context.Context, page any)
	external      func() []ExternalRoute
	forms         *FormsConfig
	formValidator FormValidator

	hibernate time.Duration // HibernateAfter
}

// Pages is the markup tree: pages at its root (orders.vuka.html,
// rooms/view.vuka.html), components/, layouts/ (layouts/head.vuka.html
// for every page's <head>), errors/. Any fs.FS serves — an embed.FS of
// the program's binary, or os.DirFS; Dir is os.DirFS plus live reloads
// under Dev.
//
// With BOTH Pages and Dir, the directory serves when it exists and the
// FS is the fallback — one wiring for development (the checked-out tree,
// hot-swapped under Dev) and production (the go:embed copy, where no
// tree is checked out).
func Pages(fsys fs.FS) Option {
	return func(c *config) error {
		c.pages = fsys
		return nil
	}
}

// Dir is Pages(os.DirFS(path)) that Dev can watch: a .vuka.html save
// recompiles in process. Alone, the directory must exist; beside Pages
// it is preferred while it does (see Pages).
func Dir(path string) Option {
	return func(c *config) error {
		c.pagesDir = path
		return nil
	}
}

// KeepInstances sets how long the instance a page's last call ran on is
// kept for its next: events of a page being used find it as it was left,
// and read none of the page's state again. A page idle for longer is
// dropped, and holds the engine's copy of its state alone, which pages with
// the same state share; its next event reads it again. The default is 30
// seconds; a negative duration keeps none.
func KeepInstances(d time.Duration) Option {
	return func(c *config) error {
		c.keep = d
		return nil
	}
}

// Resolve installs a per-call dependency resolver: for every injected
// page field and method parameter (a non-marker pointer or interface
// type) that Provide didn't register, fn is asked for the value, with the
// call's context — a page request's, or the one a live page's socket
// captured at its upgrade. A framework adapter backs fn with the host
// app's own service container, so pages need no Provide at all; fn
// returning false fails the call with the type and the fix named.
func Resolve(fn func(ctx context.Context, t reflect.Type) (any, bool)) Option {
	return func(c *config) error {
		c.resolve = fn
		return nil
	}
}

// Provide puts a dependency into the pages' graph: a value, injected
// into any page field or method parameter of its type, or a constructor
// func([deps…]) (T[, error]) run once at the app's build. It is the
// plain-net/http way (and the fallback for types outside a Resolve
// adapter's container).
func Provide(v any) Option {
	return func(c *config) error {
		if v == nil {
			return fmt.Errorf("vuka.Provide(nil)")
		}
		c.provides = append(c.provides, v)
		return nil
	}
}

// Dev is development: markup edits reload in process, a broken save
// keeps the last good build serving and renders the compile error on the
// broken page's routes, errors carry their detail.
func Dev() Option {
	return func(c *config) error {
		c.dev = true
		c.checkImports = true
		return nil
	}
}

// Identity bridges the embedding program's own authentication: fn reads
// the signed-in user off a request (however the program's middleware
// left it) and pages see it as ctx.user, gates and guards match its
// Perms. nil is an anonymous visitor.
func Identity(fn func(*http.Request) *User) Option {
	return func(c *config) error {
		c.identity = fn
		return nil
	}
}

// Users loads a user by id, for the engine's own asks (a live page
// rechecking its visitor). Without it, users seen by Identity are kept
// and answered from memory.
func Users(fn func(ctx context.Context, id string) (*User, error)) Option {
	return func(c *config) error {
		c.users = fn
		return nil
	}
}

// FolderGuards names the guards that run before every page of the folder
// of the pages tree (a path as the tree writes it, "(admin)/users"), outer
// folders' first, then the page's own: a folder's pages share what it
// declares, as full vuka's per-folder guards. A domain tree takes its own
// with TreeGuards.
func FolderGuards(folder string, names ...string) Option {
	return func(c *config) error {
		folder = strings.Trim(folder, "/")
		if folder == "" {
			return fmt.Errorf("embed: FolderGuards names a folder of the tree: the whole tree's guards are the pages' own, or TreeGuards")
		}
		c.folderGuards = append(c.folderGuards, folderGuard{folder, names})
		return nil
	}
}

type folderGuard struct {
	folder string
	names  []string
}

// folderGuardsOf are the guards of the folders above file, outermost first.
func (c *config) folderGuardsOf(file string) []string {
	var out []string
	for _, f := range slices.SortedFunc(slices.Values(c.folderGuards), func(a, b folderGuard) int { return len(a.folder) - len(b.folder) }) {
		if strings.HasPrefix(file, f.folder+"/") {
			out = append(out, f.names...)
		}
	}
	return out
}

// GuardFunc declares a guard pages name (app.Page's Guards): fn is
// func(ctx context.Context, [deps…,] u *User) error — nil lets the page
// mount, vuka.Redirect sends the visitor elsewhere, any other error
// refuses the page.
func GuardFunc(name string, fn any) Option {
	return func(c *config) error {
		if c.guards == nil {
			c.guards = map[string]any{}
		}
		if _, ok := c.guards[name]; ok {
			return fmt.Errorf("embed: guard %q declared twice", name)
		}
		c.guards[name] = fn
		return nil
	}
}

// Islands is a directory of built islands — its manifest.json and chunks
// under i/, the layout vuka islands builds (or the program's own bundler
// emits) — whose components the markup places with <island:Name …/>.
// Under Dev the directory is followed: a rebuilt island mounts again on
// open pages.
func Islands(dir string) Option {
	return func(c *config) error {
		c.islands = dir
		return nil
	}
}

// IslandsFS is Islands over an fs.FS: the same built layout
// (manifest.json, chunks under i/) read from the FS — a go:embed of the
// islands build output ships them in the program's binary. The engine
// serves them exactly as Islands' directory. An FS is immutable, so
// under Dev islands don't live-reload (Dev says so once; pages still
// hot-swap) — point Islands at the build directory for island reloads.
// Pass one of Islands and IslandsFS, not both.
func IslandsFS(fsys fs.FS) Option {
	return func(c *config) error {
		if fsys == nil {
			return fmt.Errorf("vuka.IslandsFS(nil)")
		}
		c.islandsFS = fsys
		return nil
	}
}

// ExternalRoute is a named route the program's router answers, outside
// the engine: Path is its pattern with {name} parameters.
type ExternalRoute struct {
	Name string
	Path string
}

// ExternalRoutes names the routes the program answers itself, so markup
// links to them as it links to a page's: route("login"). fn runs once, when
// the engine builds. A name or a path a page's route has is left out, and
// the engine serves nothing at an external path.
func ExternalRoutes(fn func() []ExternalRoute) Option {
	return func(c *config) error {
		c.external = fn
		return nil
	}
}

// Store is where the engine keeps sessions and sign-ins: "" or "memory"
// (the default), "redis" (set Relay), or "db".
func Store(store string) Option {
	return func(c *config) error {
		c.store = store
		return nil
	}
}

// Sessions is a framework's own session, standing in for the engine's
// visitor cookie (SessionStore). The ctx of every method carries the
// request the framework's middleware ran on.
//
//   - ID is the session's id on that request, "" for none. The engine hashes
//     it before a page or the markup ever sees it.
//   - Token is the session's CSRF token: the runtime sends it with every
//     POST, for the framework's own check.
//   - Values, Put: what the engine keeps for a visitor (a host's session
//     values) lives in the framework's session. Put may refuse where the
//     session can no longer be written.
type Sessions interface {
	ID(ctx context.Context) string
	Token(ctx context.Context) string
	Values(ctx context.Context) map[string]any
	Put(ctx context.Context, set map[string]any, del []string) error
}

// SessionStore makes the framework's session the engine's: no vk_visitor
// cookie, one CSRF token (the framework's), one lifetime. The engine
// reads who a request is from Identity on every request, so a page's
// SignIn and SignOut are refused (sign in through the framework), and a
// sign-out on the framework's side reaches pages at once when it calls
// App.CloseSession. Without it the engine keeps its own cookie.
func SessionStore(s Sessions) Option {
	return func(c *config) error {
		if s == nil {
			return fmt.Errorf("vuka.SessionStore(nil)")
		}
		c.sessions = s
		return nil
	}
}

// Context declares a template variable of the app: every template reads
// {name.field} with no declaration, and fn computes its value — an object —
// when a render reads it, with the context of the request the render is
// for. The value is the visitor's own (a page reading it never shares a
// broadcast render), so fn may read the request's session and sign-in.
// Names are letters, digits and _, none one of the engine's (request,
// csrfToken, messages, page, ctx), the app's shared data's (shared: see
// Shared) nor a page's field.
func Context(name string, fn func(ctx context.Context) (map[string]any, error)) Option {
	return func(c *config) error {
		if name == sharedName {
			return fmt.Errorf("vuka.Context(%q): the app's shared data is vuka.Shared, read as ctx.shared", name)
		}
		return c.addVar(name, fn, nil)
	}
}

// sharedName is the template variable ctx.shared reads.
const sharedName = "shared"

// Shared declares the app's shared page data — what an Inertia app shares
// with every page — for ctx.shared: a template reads {ctx.shared.appName},
// and fn computes the object when a render reads it, with the context of
// the request the render is for (its session, its sign-in). Listing the
// fields types the reads: a member no field names is a compile error, and
// without any every member reads.
func Shared(fn func(ctx context.Context) (map[string]any, error), fields ...string) Option {
	return func(c *config) error {
		return c.addVar(sharedName, fn, fields)
	}
}

func (c *config) addVar(name string, fn func(ctx context.Context) (map[string]any, error), fields []string) error {
	if fn == nil {
		return fmt.Errorf("vuka.Context(%q): no function", name)
	}
	for _, v := range c.vars {
		if v.name == name {
			return fmt.Errorf("vuka.Context(%q) twice", name)
		}
	}
	c.vars = append(c.vars, ctxVar{name, fn, slices.Clone(fields)})
	return nil
}

type ctxVar struct {
	name   string
	fn     func(ctx context.Context) (map[string]any, error)
	fields []string
}

// Can answers a template's ctx.can("update", order): whether the visitor
// may do the ability to the record, as the template holds it — the JSON
// of the value it reads: an object's map, a number, a string. fn runs with
// the context of the request the render is for, so the program's own
// policies (its framework's gates) decide. A refusal is false; an error
// fails the render. A perm alone, ctx.can("orders.read"), is matched
// against the user's Perms and asks no one.
func Can(fn func(ctx context.Context, ability string, record any) (bool, error)) Option {
	return func(c *config) error {
		if fn == nil {
			return fmt.Errorf("vuka.Can(nil)")
		}
		c.can = fn
		return nil
	}
}

// FlashMessage is one message of {messages}: its level (the app's own word:
// "info", "success", "warning", "error") and text.
type FlashMessage struct{ Level, Text string }

type flashStore struct {
	read  func(ctx context.Context) []FlashMessage
	write func(ctx context.Context, level, text string)
}

// FlashStore keeps a framework's flash messages and the page's one set: a
// page's first render shows what read returns, and a message an event leaves
// (Page.Flash) before it navigates the visitor to another page goes through
// write, so the page it lands on shows it — through the framework's flash,
// which every page reads — instead of being lost with this one.
func FlashStore(read func(ctx context.Context) []FlashMessage, write func(ctx context.Context, level, text string)) Option {
	return func(c *config) error {
		c.flash = &flashStore{read, write}
		return nil
	}
}

// Feedback gives a page's first render what a form's handler left for it
// before redirecting back: the field errors (by control name, "" for the
// form's own) and the input the visitor sent. read runs with the context
// of the request the render is for, where the framework's session has
// them; the page shows the errors beside its form's controls and in its
// summary, as after a failed submit, and fills the controls that carry no
// value of their own. The next submit replaces them.
func Feedback(read func(ctx context.Context) (errors map[string][]string, old map[string]any)) Option {
	return func(c *config) error {
		if read == nil {
			return fmt.Errorf("vuka.Feedback(nil)")
		}
		c.feedback = read
		return nil
	}
}

// Subscriber is told which topics live pages subscribe to, so a source of
// broadcasts behind the program (a channel of its framework) can authorise
// a page's subscription and listen only while some page needs it.
type Subscriber interface {
	// Subscribe authorises the page's subscription to topic and starts
	// listening for it. ctx is the call's: the request's when the call
	// rides one. An error refuses the subscription and fails the call
	// that asked for it.
	Subscribe(ctx context.Context, session, topic string) error
	// Unsubscribe ends the page's subscription: its Subscribe changed
	// topics, or the page is gone.
	Unsubscribe(session, topic string)
}

// Subscriptions installs the program's Subscriber. Broadcasts reach the
// pages through App.Publish; wrap data in Event to name the event a
// broadcast carries.
func Subscriptions(s Subscriber) Option {
	return func(c *config) error {
		c.subscriber = s
		return nil
	}
}

// HTTPEvents has the live pages' events go as POSTs on the page's own URL,
// through the program's router and its middleware, instead of over the live
// socket. Mount the page's handler where POSTs reach it (a pattern with no
// method does; one that names GET only sends the events to Runtime's own
// route, which skips the page route's middleware). The event runs with the
// request's context — its session, scope and sign-in — and its reply and
// every push still come down the page's event stream. Errors the program's
// middleware answers (401, 403, 419, 429) show in the page as errors.
func HTTPEvents() Option {
	return func(c *config) error {
		c.httpEvents = true
		return nil
	}
}

// HibernateAfter puts a live page that sends and receives nothing for d to
// sleep: its components' state, which is JSON, is kept, the session's
// instances, handlers and render trees are let go, and the host's components
// are asked nothing (no mount, no event) until the page's next event,
// broadcast or navigation wakes it. A page asleep holds a few hundred bytes
// of session where an awake one holds tens of kilobytes; see Running at Scale
// in the docs. A component whose state the engine holds a part of (stream
// rows, presence, uploads, form fields) keeps its page awake. 0, the
// default, keeps every page awake.
func HibernateAfter(d time.Duration) Option {
	return func(c *config) error {
		c.hibernate = d
		return nil
	}
}

// StoreDB keeps the engine's sessions and sign-ins in the program's own
// database: the table vuka_store is made in db, over the program's own
// driver, so the engine opens no connection and links no SQLite (or other)
// driver of its own. dialect is db's: sqlite, postgres (pgsql) or mysql
// (mariadb). The engine never closes db.
func StoreDB(db *sql.DB, dialect string) Option {
	return func(c *config) error {
		if db == nil {
			return fmt.Errorf("vuka.StoreDB(nil)")
		}
		c.store, c.db, c.dbDialect = "db", db, dialect
		return nil
	}
}

// Relay is the Redis URL that fans broadcasts across replicas.
func Relay(url string) Option {
	return func(c *config) error {
		c.relay = url
		return nil
	}
}

// SecureCookie marks the visitor's cookie Secure, for TLS ending at a
// proxy that doesn't say so.
func SecureCookie() Option {
	return func(c *config) error {
		c.secure = true
		return nil
	}
}

// Log is where the engine writes; nil (the default) is stderr.
func Log(l *log.Logger) Option {
	return func(c *config) error {
		c.log = l
		return nil
	}
}

// OnMount runs fn after each page's Mount, on the mount's own context,
// with the mounted page (a pointer to its struct): a framework adapter
// reads what a page declares beyond events, such as a Head method. A page
// method named Head is never an event.
func OnMount(fn func(ctx context.Context, page any)) Option {
	return func(c *config) error {
		c.onMount = fn
		return nil
	}
}

// Name names the app (the manifest's).
func Name(s string) Option {
	return func(c *config) error {
		c.name = s
		return nil
	}
}

// ShutdownTimeout bounds Close's graceful drain; 10s when unset.
func ShutdownTimeout(d time.Duration) Option {
	return func(c *config) error {
		c.shutdown = d
		return nil
	}
}

// PageOption configures one app.Page.
type PageOption func(*pageDecl)

type pageDecl struct {
	route      string
	routeName  string
	nameFn     func() string
	file       string
	guards     []string
	layouts    []string
	hasLayouts bool
	tree       string
	notLive    bool
	forceLive  bool
}

// NotLive asserts the page is a document: one with nothing live on it is sent
// as plain HTML, with no socket, as a full vuka page with no ui.Live is, and
// the build refuses a page marked NotLive that needs a connection — saying
// what does. It changes nothing a page without it does.
func NotLive() PageOption { return func(d *pageDecl) { d.notLive = true } }

// Live keeps the page live whatever is on it: the runtime joins it. For a page
// whose script or islands count on the runtime being there.
func Live() PageOption { return func(d *pageDecl) { d.forceLive = true } }

// Route declares the page's path, with its parameters: what the
// program's router mounts the handler on ("/orders/{id}"). Without it
// the page serves at "/" + its type's name, lowercased (Counter →
// /counter; Index → /).
func Route(path string) PageOption { return func(d *pageDecl) { d.route = path } }

// RouteName names the page's route, the name route("name") links by in
// markup. Without one the engine names it by its path (/orders/{order}/edit
// is orders.edit).
func RouteName(name string) PageOption { return func(d *pageDecl) { d.routeName = name } }

// RouteNameFunc names the route lazily: fn runs once, when the engine
// builds, for a router that names a route after registering it.
func RouteNameFunc(fn func() string) PageOption { return func(d *pageDecl) { d.nameFn = fn } }

// File pins the page's markup ("rooms/view" names rooms/view.vuka.html)
// when the type's name doesn't find it.
func File(path string) PageOption { return func(d *pageDecl) { d.file = path } }

// Guards names the guards that run before the page mounts, in order.
func Guards(names ...string) PageOption { return func(d *pageDecl) { d.guards = names } }

// Layouts names the layouts that wrap the page, outermost first. The
// default is ["app"] when layouts/app.vuka.html exists, none otherwise.
func Layouts(names ...string) PageOption {
	return func(d *pageDecl) { d.layouts, d.hasLayouts = names, true }
}

// InTree names the page tree the page's markup is in. Without it a page
// is in the tree named after its Go package, else in the root tree
// (Pages, Dir).
func InTree(name string) PageOption { return func(d *pageDecl) { d.tree = name } }

// depSet is the provided dependencies, resolved once at build.
type depSet struct {
	types map[reflect.Type]reflect.Value
	ctors []any
}

func newDepSet(provides []any) (*depSet, error) {
	d := &depSet{types: map[reflect.Type]reflect.Value{}}
	var ctors []any
	for _, p := range provides {
		v := reflect.ValueOf(p)
		if v.Kind() == reflect.Func {
			ctors = append(ctors, p)
			continue
		}
		if err := d.add(v); err != nil {
			return nil, err
		}
	}
	// constructors, each run once; a constructor's parameters come from
	// what is already there, in rounds, so order doesn't matter
	for pass := 0; len(ctors) > 0; pass++ {
		var next []any
		progressed := false
		for _, c := range ctors {
			v, ok, err := d.call(c)
			if err != nil {
				return nil, err
			}
			if !ok {
				next = append(next, c)
				continue
			}
			if err := d.add(v); err != nil {
				return nil, err
			}
			progressed = true
		}
		if !progressed {
			return nil, fmt.Errorf("embed: a Provide constructor's parameters aren't provided: %T", next[0])
		}
		ctors = next
	}
	return d, nil
}

func (d *depSet) add(v reflect.Value) error {
	t := v.Type()
	if _, ok := d.types[t]; ok {
		return fmt.Errorf("embed: %s provided twice", t)
	}
	d.types[t] = v
	return nil
}

// call runs a constructor when its parameters are all provided.
func (d *depSet) call(c any) (reflect.Value, bool, error) {
	t := reflect.TypeOf(c)
	if t.NumOut() == 0 || t.NumOut() > 2 || (t.NumOut() == 2 && !t.Out(1).Implements(errType)) {
		return reflect.Value{}, false, fmt.Errorf("embed: a Provide constructor returns (T) or (T, error), not %s", t)
	}
	args := make([]reflect.Value, t.NumIn())
	for i := range args {
		v, ok := d.types[t.In(i)]
		if !ok {
			return reflect.Value{}, false, nil
		}
		args[i] = v
	}
	out := reflect.ValueOf(c).Call(args)
	if len(out) == 2 && !out[1].IsNil() {
		return reflect.Value{}, false, fmt.Errorf("embed: Provide %s: %w", t, out[1].Interface().(error))
	}
	return out[0], true, nil
}

func (d *depSet) has(t reflect.Type) bool {
	if d == nil {
		return false
	}
	_, ok := d.types[t]
	return ok
}

func (d *depSet) get(t reflect.Type) (reflect.Value, error) {
	v, ok := d.types[t]
	if !ok {
		return reflect.Value{}, fmt.Errorf("embed: %s isn't provided", t)
	}
	return v, nil
}

// LayoutStructs registers the structs behind layouts: a struct embedding
// Component pairs with the layout of its name (Admin ↔ layouts/admin.vuka.html),
// and is the layout's own, live state: its unexported fields, its Mount,
// events and injected services run on one instance the engine places around
// the page, kept while the pages of a navigation share it. The layout's markup
// writes {children} where the page goes. A layout with no struct is the
// stateless layout it was. A layout takes no props.
func LayoutStructs(protos ...any) Option {
	return func(c *config) error {
		for _, p := range protos {
			if p == nil {
				return fmt.Errorf("vuka.LayoutStructs(nil)")
			}
		}
		c.layoutStructs = append(c.layoutStructs, protos...)
		return nil
	}
}
