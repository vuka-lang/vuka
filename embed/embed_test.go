package vuka

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	_ "github.com/glebarez/go-sqlite"
)

// Counter is the canonical page: state, a URL field, events.
type Counter struct {
	Page
	Count int
	Step  Url[int]
	Store *CounterStore `vuka:"-"`
}

type CounterStore struct{ Saved int }

func (c *Counter) Mount(ctx context.Context) error {
	if c.Step.Get() == 0 {
		c.Step.V = 1
	}
	return nil
}

func (c *Counter) Add(ctx context.Context, n int) error {
	c.Count += n
	return nil
}

func (c *Counter) Save(ctx context.Context, store *CounterStore) error {
	store.Saved = c.Count
	c.Flash("success", "saved")
	return nil
}

var counterFS = fstest.MapFS{
	"counter.vuka.html": {Data: []byte(`<main>
  <p class="count">{Count}</p>
  <button class="add" onClick={Add(Step)}>add</button>
  <button class="save" onClick={Save()}>save</button>
</main>`)},
}

func newCounterApp(t *testing.T, opts ...Option) *App {
	t.Helper()
	store := &CounterStore{}
	app, err := New(append([]Option{Pages(counterFS), Provide(store)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	return app
}

// The page serves over plain HTTP on whatever pattern the program's
// router mounts, and its live socket joins through Runtime.
func TestPageServesAndSocketJoins(t *testing.T) {
	app := newCounterApp(t)
	mux := http.NewServeMux()
	mux.Handle("/counter", app.Page(&Counter{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/counter?step=2")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /counter: %d\n%s", res.StatusCode, body)
	}
	page := string(body)
	if !strings.Contains(page, `class="count"`) || !strings.Contains(page, ">0<") {
		t.Fatalf("the page doesn't render the count:\n%s", page)
	}
	// the live socket: join with the page's token, send an event, see the
	// count move
	token := joinInfo(t, page)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+token, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	m := read(t, ctx, ws)
	if m["type"] == "error" || m["error"] != nil {
		t.Fatalf("join refused: %v", m)
	}
	// an event over the socket: the add button's push handler runs and
	// the reply's render moves the count (step=2, so it shows 2)
	ops := attrOf(t, page, `class="add"`, "data-vk-js-click")
	var chain []json.RawMessage
	if err := json.Unmarshal([]byte(html.UnescapeString(ops)), &chain); err != nil {
		t.Fatalf("the add button's chain: %v\n%s", err, ops)
	}
	var push struct {
		H    string            `json:"h"`
		Args []json.RawMessage `json:"args"`
	}
	var op [2]json.RawMessage
	json.Unmarshal(chain[0], &op)
	json.Unmarshal(op[1], &push)
	send(t, ctx, ws, map[string]any{"type": "event", "ref": 2, "target": push.H, "event": "click", "args": push.Args})
	saw := false
	for i := 0; i < 6 && !saw; i++ {
		b, _ := json.Marshal(read(t, ctx, ws))
		saw = strings.Contains(string(b), "2")
	}
	if !saw {
		t.Fatal("the event's render never arrived")
	}
}

// attrOf digs an attribute off the element whose tag holds marker.
func attrOf(t *testing.T, page, marker, attr string) string {
	t.Helper()
	i := strings.Index(page, marker)
	if i < 0 {
		t.Fatalf("no %s in the page:\n%s", marker, page)
	}
	tag := page[strings.LastIndex(page[:i], "<"):]
	tag = tag[:strings.Index(tag, ">")]
	j := strings.Index(tag, attr+`="`)
	if j < 0 {
		t.Fatalf("no %s on the element:\n%s", attr, tag)
	}
	rest := tag[j+len(attr)+2:]
	return rest[:strings.Index(rest, `"`)]
}

// joinInfo digs the page's live-join token out of its HTML.
func joinInfo(t *testing.T, page string) string {
	t.Helper()
	for _, attr := range []string{`data-vk-join="`, `data-vk-token="`} {
		if i := strings.Index(page, attr); i >= 0 {
			rest := page[i+len(attr):]
			return rest[:strings.Index(rest, `"`)]
		}
	}
	t.Fatalf("no join token in the page:\n%s", page)
	return ""
}

func send(t *testing.T, ctx context.Context, ws *websocket.Conn, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, ctx context.Context, ws *websocket.Conn) map[string]any {
	t.Helper()
	_, b, err := ws.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

// Reflection: the schema's fields, kinds, URL names and events.
func TestSchema(t *testing.T) {
	deps, err := newDepSet([]any{&CounterStore{}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := schemaOf(&Counter{Count: 7}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if s.name != "embed.Counter" || s.typeName != "Counter" {
		t.Fatalf("name %q", s.name)
	}
	byName := map[string]*fieldInfo{}
	for _, f := range s.fields {
		byName[f.name] = f
	}
	if f := byName["Count"]; f == nil || f.kind != kindPlain || f.wire != "int" {
		t.Fatalf("Count: %+v", f)
	}
	if f := byName["Step"]; f == nil || f.kind != kindURL || f.url != "step" {
		t.Fatalf("Step: %+v", f)
	}
	if f := byName["Store"]; f != nil {
		t.Fatalf(`a vuka:"-" field is skipped, got %+v`, f)
	}
	if _, ok := s.events["Add"]; !ok {
		t.Fatalf("events: %v", eventNames(s))
	}
	if s.mount == nil || !s.mount.ctx {
		t.Fatal("Mount not seen")
	}
	if got := s.preset["Count"]; got != float64(7) {
		t.Fatalf("preset Count = %v", s.preset)
	}
	if len(s.events["Save"].deps) != 1 {
		t.Fatalf("Save's store dep not seen: %+v", s.events["Save"])
	}
}

// A page struct that doesn't match its markup fails the build with the
// compiler's located error.
type Broken struct {
	Page
	Count int
}

func TestCompileErrorNamesTheFileAndLine(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"broken.vuka.html": {Data: []byte("<main>\n  <p>{Missing}</p>\n</main>")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Broken{}, File("broken"))
	err = app.Ready(context.Background())
	if err == nil {
		t.Fatal("a read of a field the struct doesn't have compiled")
	}
	for _, want := range []string{"broken.vuka.html", "Missing"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error doesn't say %q:\n%v", want, err)
		}
	}
}

// Markup sending an event the struct doesn't have fails the build with a
// did-you-mean.
func TestUnknownEventInMarkup(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"counter.vuka.html": {Data: []byte(`<main><button onClick={Addd(1)}>x</button></main>`)},
	}), Provide(&CounterStore{}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Counter{})
	err = app.Ready(context.Background())
	if err == nil {
		t.Fatal("markup sending an unknown event compiled")
	}
	if !strings.Contains(err.Error(), "Addd") {
		t.Fatalf("the error doesn't name the event:\n%v", err)
	}
}

// Sub-path mounting: the whole app under /admin via StripPrefix; the
// page's links and socket URLs follow the prefix.
func TestSubPathMount(t *testing.T) {
	app := newCounterApp(t)
	mux := http.NewServeMux()
	mux.Handle("/counter", app.Page(&Counter{}))
	mux.Handle("/_vuka/", app.Runtime())
	root := http.NewServeMux()
	root.Handle("/admin/", http.StripPrefix("/admin", mux))
	srv := httptest.NewServer(root)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/admin/counter")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /admin/counter: %d\n%s", res.StatusCode, body)
	}
	if !strings.Contains(string(body), "/admin/_vuka/") {
		t.Fatalf("the page's asset URLs don't carry the /admin prefix:\n%s", body)
	}
}

// Render-with-props: an ordinary handler renders the page with pre-set
// state.
func TestRenderWithProps(t *testing.T) {
	app := newCounterApp(t)
	mux := http.NewServeMux()
	mux.Handle("/counter", app.Page(&Counter{}))
	mux.Handle("/_vuka/", app.Runtime())
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) {
		app.Render(w, r, &Counter{Count: 41})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/show")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /show: %d\n%s", res.StatusCode, body)
	}
	if !strings.Contains(string(body), ">41<") {
		t.Fatalf("the pre-set count doesn't render:\n%s", body)
	}
}

// The Identity bridge: the program's middleware authenticates; ctx.user
// renders it.
type Profile struct {
	Page
}

func TestIdentityBridge(t *testing.T) {
	app, err := New(
		Pages(fstest.MapFS{
			"profile.vuka.html": {Data: []byte(`<main><p class="who">{ctx.user.name}</p></main>`)},
		}),
		Identity(func(r *http.Request) *User {
			if r.Header.Get("X-Test-User") == "" {
				return nil
			}
			return &User{ID: "7", Name: r.Header.Get("X-Test-User"), Perms: []string{"orders.*"}}
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/profile", app.Page(&Profile{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/profile", nil)
	req.Header.Set("X-Test-User", "ada")
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /profile: %d\n%s", res.StatusCode, body)
	}
	// the first response signs the engine session in (a cookie lands);
	// the next render shows the user
	req2, _ := http.NewRequest("GET", srv.URL+"/profile", nil)
	req2.Header.Set("X-Test-User", "ada")
	res2, err := client.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(res2.Body)
	res2.Body.Close()
	if !strings.Contains(string(body2), "ada") {
		t.Fatalf("ctx.user.name doesn't render the identity:\n%s", body2)
	}
}

// Dev reload: a markup save recompiles in process; a broken save keeps
// the last good build and renders the diagnostic.
func TestDevReload(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "counter.vuka.html"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`<main><p class="count">{Count}</p><button onClick={Add(1)}>add</button></main>`)
	app, err := New(Dir(dir), Provide(&CounterStore{}), Dev())
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/counter", app.Page(&Counter{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	get := func() (int, string) {
		res, err := http.Get(srv.URL + "/counter")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res.StatusCode, string(b)
	}
	if code, body := get(); code != 200 || !strings.Contains(body, `class="count"`) {
		t.Fatalf("first build: %d\n%s", code, body)
	}
	// an edit lands without a restart
	write(`<main><p class="count edited">{Count}</p><button onClick={Add(1)}>add</button></main>`)
	if !eventually(func() bool { _, b := get(); return strings.Contains(b, "edited") }) {
		t.Fatal("the edit never landed")
	}
	// a broken save keeps serving, with the diagnostic on the page
	write(`<main><p>{Nope}</p></main>`)
	if !eventually(func() bool { code, b := get(); return code == 500 && strings.Contains(b, "Nope") }) {
		_, b := get()
		t.Fatalf("the broken save doesn't render its diagnostic:\n%s", b)
	}
	// and a fix recovers
	write(`<main><p class="count fixed">{Count}</p><button onClick={Add(1)}>add</button></main>`)
	if !eventually(func() bool { code, b := get(); return code == 200 && strings.Contains(b, "fixed") }) {
		t.Fatal("the fix never landed")
	}
}

func eventually(ok func() bool) bool {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

var _ = fmt.Sprintf

type Home struct{ Page }

type OrderShow struct {
	Page
	Order Url[int]
}

var linkFS = fstest.MapFS{
	"home.vuka.html":      {Data: []byte(`<main><a class="go" href={route("orders.show", 7)}>order</a></main>`)},
	"ordershow.vuka.html": {Data: []byte(`<main><p>order {Order}</p></main>`)},
}

func TestRouteNameLinks(t *testing.T) {
	name := ""
	app, err := New(Pages(linkFS))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&Home{}, Route("/")))
	mux.Handle("/orders/{order}", app.Page(&OrderShow{}, Route("/orders/{order}"), RouteNameFunc(func() string { return name })))
	name = "orders.show"
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), `href="/orders/7"`) {
		t.Fatalf("GET /: %d\n%s", res.StatusCode, body)
	}
}

func TestRouteNameUnknownFailsReady(t *testing.T) {
	app, err := New(Pages(linkFS))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&Home{}, Route("/"))
	app.Page(&OrderShow{}, Route("/orders/{order}"), RouteName("orders.view"))
	err = app.Ready(context.Background())
	if err == nil || !strings.Contains(err.Error(), "orders.show") {
		t.Fatalf("Ready = %v, want a link to an unknown route named", err)
	}
}

// StoreDB keeps the engine's table in the program's own handle, which the
// engine neither opens nor closes.
func TestStoreDBUsesTheProgramsHandle(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	app := newCounterApp(t, StoreDB(db, "sqlite"))
	mux := http.NewServeMux()
	mux.Handle("/counter", app.Page(&Counter{}))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/counter")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /counter: %d", res.StatusCode)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM vuka_store`).Scan(&n); err != nil {
		t.Fatalf("the store's table isn't in the program's database: %v", err)
	}
	if _, err := New(Pages(counterFS), StoreDB(nil, "sqlite")); err == nil {
		t.Fatal("StoreDB(nil) is accepted")
	}
}

// fwSession is a framework's session: an id off a request header.
type fwSession struct{}

type fwKey struct{}

func (fwSession) ID(ctx context.Context) string { s, _ := ctx.Value(fwKey{}).(string); return s }
func (f fwSession) Token(ctx context.Context) string {
	if f.ID(ctx) == "" {
		return ""
	}
	return "csrf-" + f.ID(ctx)
}
func (fwSession) Values(ctx context.Context) map[string]any                   { return nil }
func (fwSession) Put(ctx context.Context, _ map[string]any, _ []string) error { return nil }

// SessionStore: the engine sets no cookie, the page carries the framework's
// CSRF token, identity is read per request with nothing mirrored into an
// engine session, and CloseSession ends a session's live pages.
func TestSessionStoreIsTheFrameworksSession(t *testing.T) {
	app := newCounterApp(t, SessionStore(fwSession{}), Identity(func(r *http.Request) *User {
		if r.Header.Get("X-User") == "" {
			return nil
		}
		return &User{ID: r.Header.Get("X-User"), Name: "ada"}
	}))
	mux := http.NewServeMux()
	mux.Handle("/counter", app.Page(&Counter{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s := r.Header.Get("X-Session"); s != "" {
			r = r.WithContext(context.WithValue(r.Context(), fwKey{}, s))
		}
		mux.ServeHTTP(w, r)
	}))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/counter", nil)
	req.Header.Set("X-Session", "sess-1-aaaaaaaaaaaa")
	req.Header.Set("X-User", "7")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || len(res.Cookies()) != 0 {
		t.Fatalf("GET: %d, cookies %v\n%s", res.StatusCode, res.Cookies(), body)
	}
	if !strings.Contains(string(body), `data-vk-csrf="csrf-sess-1-aaaaaaaaaaaa"`) {
		t.Fatalf("the page doesn't carry the framework's token:\n%s", body)
	}
	if n := app.CloseSession("sess-1-aaaaaaaaaaaa"); n != 0 {
		t.Fatalf("CloseSession closed %d pages with none joined", n)
	}
	if n := app.CloseUsers(func(context.Context, *User) bool { return true }); n != 0 {
		t.Fatalf("CloseUsers closed %d pages with none joined", n)
	}
}

type Ctxpage struct{ Page }

var ctxFS = fstest.MapFS{"ctxpage.vuka.html": {Data: []byte(`<main>
  <p class="app">{ctx.shared.name}</p>
  for _, m := range messages {
    <p class="msg">{m.level}:{m.text}</p>
  }
</main>`)}}

// Shared declares the app's shared data, read as ctx.shared, computed per
// render with the request's context, and FlashStore puts the framework's
// flash in {messages}.
func TestContextVariableAndFlashStore(t *testing.T) {
	type key struct{}
	app, err := New(Pages(ctxFS),
		Shared(func(ctx context.Context) (map[string]any, error) {
			return map[string]any{"name": "app of " + fmt.Sprint(ctx.Value(key{}))}, nil
		}, "name"),
		FlashStore(func(ctx context.Context) []FlashMessage {
			return []FlashMessage{{"success", "saved"}}
		}, nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&Ctxpage{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), key{}, "ada")))
	}))
	defer srv.Close()
	res, err := http.Get(srv.URL + "/ctxpage")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "app of ada") || !strings.Contains(string(body), "success:saved") {
		t.Fatalf("GET: %d\n%s", res.StatusCode, body)
	}
}

var externalFS = fstest.MapFS{
	"home.vuka.html": {Data: []byte(`<main><a class="in" href={route("login")}>in</a><a class="u" href={route("users.show", 7)}>u</a></main>`)},
}

func TestExternalRoutesLink(t *testing.T) {
	app, err := New(Pages(externalFS), ExternalRoutes(func() []ExternalRoute {
		return []ExternalRoute{{"login", "/login"}, {"users.show", "/users/{user}"}, {"home", "/"}, {"", "/x"}}
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&Home{}, Route("/"), RouteName("home")))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	for _, want := range []string{`href="/login"`, `href="/users/7"`} {
		if res.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Fatalf("GET /: %d, no %s\n%s", res.StatusCode, want, body)
		}
	}
}

func TestExternalRouteUnknownFailsReady(t *testing.T) {
	app, err := New(Pages(externalFS), ExternalRoutes(func() []ExternalRoute {
		return []ExternalRoute{{"login", "/login"}}
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&Home{}, Route("/"))
	err = app.Ready(context.Background())
	if err == nil || !strings.Contains(err.Error(), "users.show") {
		t.Fatalf("Ready = %v, want the unknown users.show named", err)
	}
}

type formerPage struct {
	Page
	Room Url[string]
}

type namedPage struct {
	Component
	Room URL[string] `url:"r"`
}

// The names a page had stay: Page and Url are Component and URL.
func TestFormerNamesAreAliases(t *testing.T) {
	for _, proto := range []any{&formerPage{}, &namedPage{}} {
		s, err := schemaOf(proto, &depSet{types: map[reflect.Type]reflect.Value{}})
		if err != nil {
			t.Fatalf("%T: %v", proto, err)
		}
		var url *fieldInfo
		for _, f := range s.fields {
			if f.name == "Room" {
				url = f
			}
		}
		if url == nil || url.kind != kindURL || url.wire != "string" {
			t.Fatalf("%T: Room is %+v", proto, url)
		}
	}
	var _ Page = Component{}
	var _ Url[int] = URL[int]{}
}
