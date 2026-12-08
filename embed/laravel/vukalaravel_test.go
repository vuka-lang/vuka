package vukalaravel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// The host app's pieces: a user type, an in-memory user provider, and a
// services struct — what any app on the framework already has.

type TUser struct {
	ID       int
	Name     string
	Email    string
	Password string
	Remember string
}

type memUsers struct{ byID map[string]*TUser }

func (m memUsers) Find(ctx context.Context, id string) (*TUser, error) { return m.byID[id], nil }
func (m memUsers) FindForLogin(ctx context.Context, login string) (*TUser, error) {
	for _, u := range m.byID {
		if u.Email == login {
			return u, nil
		}
	}
	return nil, nil
}
func (m memUsers) UpdatePassword(ctx context.Context, u *TUser, hash string) error {
	u.Password = hash
	return nil
}
func (m memUsers) UpdateRememberToken(ctx context.Context, u *TUser, token string) error {
	u.Remember = token
	return nil
}

type OrderStore struct{ Items map[int]string }

type Svc struct{ Store *OrderStore }

// Board is a live page of the app: Store is injected from the app's
// services (no vuka.Provide anywhere), and Probe — a live event — reads
// the framework's context the normal way.
type Board struct {
	vuka.Component
	Who   string
	Item  string
	Store *OrderStore
}

func (b *Board) Mount(ctx context.Context) error {
	b.Item = b.Store.Items[1]
	return nil
}

// Probe runs over the live socket. Both the typed service lookup and the
// authenticated user must work exactly as in an ordinary handler.
func (b *Board) Probe(ctx context.Context) error {
	svc := laravel.ServicesOf[*Svc](ctx)
	b.Item = "live:" + svc.Store.Items[2]
	if u := auth.User[TUser](ctx); u != nil {
		b.Who = "live:" + u.Name
	}
	return nil
}

var boardFS = fstest.MapFS{
	"board.vuka.html": {Data: []byte(
		`<main><p class="item">{Item}</p><p class="who">{Who}</p><button class="probe" onClick={Probe()}>go</button></main>`,
	)},
	"settings.vuka.html": {Data: []byte(`<main><form class="plain" method="post" action="/save-profile"><input type="hidden" name="_token" value={csrfToken}/><input name="name"/><textarea name="note"></textarea><button>save</button></form><form class="search" method="get" action="/board"><input name="q"/></form></main>`)},
	"profile.vuka.html": {Data: []byte(`<main>
  <p class="shared">{ctx.shared.name}</p>
  for _, o := range Orders {
    <p class="order">{o.ID}
    if ctx.can("update", o) {
      <a class="edit">edit {o.ID}</a>
    }
    </p>
  }
  if ctx.can("posts.create") {
    <p class="can">can create</p>
  }
  for _, m := range messages {
    <p class="msg">{m.level}:{m.text}</p>
  }
  <p class="saved">{Saved}</p>
  <button class="fill" onClick={Fill()}>fill</button>
  <form class="save" onSubmit={Save()}><input name="name"/><textarea name="note"></textarea><button>save</button></form>
  <button class="del" onClick={Delete()}>delete</button>
</main>`)},
}

// hits counts the requests the page route's own middleware saw.
type hits struct{ n atomic.Int32 }

func (h *hits) Handle(r *web.Request, next web.Next) *web.Response {
	h.n.Add(1)
	return next(r)
}

func newApp(t *testing.T, mods ...func(*Config[TUser])) (*laravel.App, *Package[TUser]) {
	app, pkg, _ := newCountedApp(t, mods...)
	return app, pkg
}

func newCountedApp(t *testing.T, mods ...func(*Config[TUser])) (*laravel.App, *Package[TUser], *hits) {
	t.Helper()
	users := memUsers{byID: map[string]*TUser{"7": {ID: 7, Name: "ada", Email: "ada@example.test"}, "8": {ID: 8, Name: "grace", Email: "grace@example.test"}}}
	cfg := Config[TUser]{
		Pages:    boardFS,
		Services: ServicesOf[*Svc](),
		Map: func(u *TUser) Identity {
			return Identity{ID: strconv.Itoa(u.ID), Name: u.Name, Perms: []string{"board.*"}}
		},
	}
	cfg.Shared = func(r *web.Request) (map[string]any, error) {
		return map[string]any{"name": "Portal of " + r.User[TUser]().Name}, nil
	}
	cfg.SharedFields = []string{"name"}
	cfg.Policies = map[string]Policy[TUser]{"update": PolicyFor(updateOrder)}
	cfg.Abilities = map[string]func(context.Context, *TUser) error{
		"posts.create": func(ctx context.Context, u *TUser) error { return nil },
		"posts.delete": func(ctx context.Context, u *TUser) error { return errNoDelete },
	}
	for _, m := range mods {
		m(&cfg)
	}
	pkg := New[TUser](cfg)
	counted := &hits{}
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":              "testing",
			"APP_KEY":              crypt.GenerateKey(crypt.AES256CBC),
			"APP_DEBUG":            "true",
			"SESSION_DRIVER":       "memory",
			"CACHE_STORE":          "memory",
			"QUEUE_CONNECTION":     "sync",
			"MAIL_MAILER":          "log",
			"BROADCAST_CONNECTION": "discard",
			"FEATURE_STORE":        "memory",
			"WORKFLOW_STORE":       "memory",
			"BCRYPT_ROUNDS":        "4",
			"OTEL_SDK_DISABLED":    "true",
		}),
		Users: []laravel.UserProvider{laravel.Users[TUser](users)},
		Services: laravel.BuildServices(func(env *config.Env, app *laravel.App) Svc {
			return Svc{Store: &OrderStore{Items: map[int]string{1: "a desk lamp", 2: "a keyboard"}}}
		}),
		Packages:   []laravel.Package{pkg},
		Middleware: func(m *laravel.Middleware, _ *config.Config) { m.Proxies = []string{"*"} },
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			route.Handle("GET /rendered", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				pkg.Render(w, r, &Board{})
			}))
			route.Middleware(counted).Handle("/board", pkg.Page(&Board{}, vuka.Route("/board")))
			route.Handle("/profile", pkg.Page(&Profile{}, vuka.Route("/profile")))
			route.Handle("/settings", pkg.Page(&Settings{}, vuka.Route("/settings")))
			route.Handle("/contact", pkg.Page(&Contact{}, vuka.Route("/contact")))
			route.Get("/flash", func(r *web.Request) *web.Response {
				r.Session().Flash("status", "welcome back")
				return web.Redirect("/profile")
			})
			route.Post("/logout", func(r *web.Request) *web.Response {
				if err := auth.Logout(r); err != nil {
					return web.Fail(err)
				}
				return web.Redirect("/board")
			})
			route.Post("/save-profile", func(r *web.Request) *web.Response {
				if _, err := r.Validate[ProfileForm](); err != nil {
					return web.Fail(err)
				}
				return web.Redirect("/profile")
			})
			route.Post("/save-settings", func(r *web.Request) *web.Response {
				if _, err := r.Validate[ProfileForm](); err != nil {
					return web.Fail(err)
				}
				return web.Redirect("/settings")
			})
			route.Get("/login-as-grace", func(r *web.Request) *web.Response {
				u, _ := users.Find(r.Context(), "8")
				if err := auth.Login(r, u, false); err != nil {
					return web.Fail(err)
				}
				return web.Redirect("/board")
			})
			route.Get("/login-as", func(r *web.Request) *web.Response {
				u, _ := users.Find(r.Context(), "7")
				if err := auth.Login(r, u, false); err != nil {
					return web.Fail(err)
				}
				return web.Redirect("/board")
			})
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pkg.Close(context.Background())
		app.Close()
	})
	return app, pkg, counted
}

// A ctx-based framework call works inside a live EVENT: the services
// lookup resolves and the authenticated user is there, over a socket
// opened after the page's HTTP render.
func TestFrameworkContextInLiveEvent(t *testing.T) {
	app, _ := newApp(t, func(c *Config[TUser]) { c.SocketEvents = true })
	srv := httptest.NewServer(app)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// sign in through the app's own session auth, then load the page; the
	// engine's identity sync signs its own session in on the first render
	if _, err := client.Get(srv.URL + "/login-as"); err != nil {
		t.Fatal(err)
	}
	res, err := client.Get(srv.URL + "/board")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(page), "a desk lamp") {
		t.Fatalf("GET /board: %d\n%s", res.StatusCode, page)
	}
	token := tokenOf(t, string(page))
	target := attrOf(t, string(page), `class="probe"`, "data-vk-on-click")

	// the live socket: its upgrade request carries the app's cookies, so
	// its events' context carries the app's auth and services
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	u := strings.Replace(srv.URL, "http://", "ws://", 1) + "/_vuka/live?t=" + token
	hdr := http.Header{}
	for _, c := range jar.Cookies(mustURL(t, srv.URL)) {
		hdr.Add("Cookie", c.Name+"="+c.Value)
	}
	ws, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["error"] != nil {
		t.Fatalf("join: %v", m)
	}
	send(t, ctx, ws, map[string]any{"type": "event", "ref": 2, "target": target, "event": "click"})
	sawItem, sawWho := false, false
	for i := 0; i < 8 && !(sawItem && sawWho); i++ {
		b, _ := json.Marshal(read(t, ctx, ws))
		s := string(b)
		sawItem = sawItem || strings.Contains(s, "live:a keyboard")
		sawWho = sawWho || strings.Contains(s, "live:ada")
	}
	if !sawItem {
		t.Error("ServicesOf didn't resolve inside the live event")
	}
	if !sawWho {
		t.Error("auth.User didn't see the signed-in user inside the live event")
	}

	// and again after a reconnection: the fresh socket's upgrade carries
	// the same cookies, so the fresh session's events see the same context
	ws.CloseNow()
	ws2, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer ws2.CloseNow()
	send(t, ctx, ws2, map[string]any{"type": "join", "ref": 3, "v": 2})
	if m := read(t, ctx, ws2); m["error"] != nil {
		t.Fatalf("rejoin: %v", m)
	}
	send(t, ctx, ws2, map[string]any{"type": "event", "ref": 4, "target": target, "event": "click"})
	sawItem, sawWho = false, false
	for i := 0; i < 8 && !(sawItem && sawWho); i++ {
		b, _ := json.Marshal(read(t, ctx, ws2))
		s := string(b)
		sawItem = sawItem || strings.Contains(s, "live:a keyboard")
		sawWho = sawWho || strings.Contains(s, "live:ada")
	}
	if !sawItem || !sawWho {
		t.Errorf("after reconnection: services=%v user=%v", sawItem, sawWho)
	}
}

// --- small helpers ------------------------------------------------------

func tokenOf(t *testing.T, page string) string {
	t.Helper()
	i := strings.Index(page, `data-vk-token="`)
	if i < 0 {
		t.Fatalf("no live token in the page:\n%s", page)
	}
	rest := page[i+len(`data-vk-token="`):]
	return rest[:strings.Index(rest, `"`)]
}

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

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// An Inertia visit to a vuka page leaves client-side routing: 409 and the
// absolute URL to load as a full page, through Page and through Render.
func TestInertiaVisitGetsLocation(t *testing.T) {
	app, _ := newApp(t)
	for _, path := range []string{"/board?tab=2", "/rendered"} {
		req := httptest.NewRequest("GET", "http://example.test"+path, nil)
		req.Header.Set("X-Inertia", "true")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("%s: status %d, want 409", path, rec.Code)
		}
		if got, want := rec.Header().Get("X-Inertia-Location"), "http://example.test"+path; got != want {
			t.Errorf("%s: X-Inertia-Location %q, want %q", path, got, want)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("%s: a body came with the 409: %s", path, rec.Body)
		}
	}

	req := httptest.NewRequest("GET", "http://example.test/board", nil)
	req.Header.Set("X-Inertia", "true")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Inertia-Location"); got != "https://example.test/board" {
		t.Errorf("behind a TLS proxy: %q", got)
	}
}

func TestPlainVisitRendersPages(t *testing.T) {
	app, _ := newApp(t)
	for _, path := range []string{"/board", "/rendered"} {
		for _, inertia := range []string{"", "false"} {
			req := httptest.NewRequest("GET", path, nil)
			if inertia != "" {
				req.Header.Set("X-Inertia", inertia)
			}
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "a desk lamp") {
				t.Errorf("%s (X-Inertia %q): %d\n%s", path, inertia, rec.Code, rec.Body)
			}
			if rec.Header().Get("X-Inertia-Location") != "" {
				t.Errorf("%s: a plain visit got a location", path)
			}
		}
	}
}
