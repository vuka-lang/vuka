package vukatest_test

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/laravel/v2"
	vukainertia "github.com/vuka-lang/vuka/embed/laravel/v2/inertia"
	"github.com/vuka-lang/vuka/embed/laravel/v2/vukatest"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type User struct {
	ID       int
	Name     string
	Email    string
	Password string
	Remember string
}

type users struct{ byID map[string]*User }

func (m users) Find(ctx context.Context, id string) (*User, error) { return m.byID[id], nil }
func (m users) FindForLogin(ctx context.Context, login string) (*User, error) {
	return nil, nil
}
func (m users) UpdatePassword(ctx context.Context, u *User, hash string) error { return nil }
func (m users) UpdateRememberToken(ctx context.Context, u *User, t string) error {
	return nil
}

type Counter struct {
	embed.Page
	Count int
	Who   string
}

func (c *Counter) Mount(ctx context.Context) error {
	if u := auth.User[User](ctx); u != nil {
		c.Who = u.Name
	}
	return nil
}

func (c *Counter) Add(ctx context.Context, n int) error {
	c.Count += n
	return nil
}

var errForbidden = errors.New("may not reset")

func (c *Counter) Reset(ctx context.Context) error {
	return auth.Authorize(ctx, func(ctx context.Context, u *User) error { return errForbidden })
}

type Locked struct {
	embed.Page
	Count int
}

func (l *Locked) Add(ctx context.Context, n int) error {
	l.Count += n
	return nil
}

type TitleForm struct {
	Title string `json:"title"`
}

func (f *TitleForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Title, rule.Required))
}

type Post struct {
	embed.Page
	Saved string
}

func (p *Post) Save(ctx context.Context, f TitleForm) error {
	if err := vukalaravel.Validate(ctx, &f); err != nil {
		return err
	}
	p.Saved = f.Title
	return nil
}

var pagesFS = fstest.MapFS{
	"locked.vuka.html": {Data: []byte(`<main><p>count {Count}</p><button onClick={Add(1)}>+1</button></main>`)},
	"counter.vuka.html": {Data: []byte(`<main>
  <p class="count">count {Count}</p>
  <p class="who">for {Who}</p>
  if ctx.user {
    <p class="ctxuser">ctx user {ctx.user.name}</p>
  }
  <button onClick={Add(1)}>+1</button>
  <button onClick={Reset()}>reset</button>
</main>`)},
	"post.vuka.html": {Data: []byte(`<main>
  <form class="new" onSubmit={Save()}>
    <input name="title" value="" />
    <button type="submit">save</button>
  </form>
  <p class="saved">saved {Saved}</p>
</main>`)},
}

// count is a route middleware counting the POSTs that reach it.
type count struct{ n *atomic.Int32 }

func (c count) Handle(r *web.Request, next web.Next) *web.Response {
	if r.Method == "POST" {
		c.n.Add(1)
	}
	return next(r)
}

// lock refuses every POST: a throttle or a policy middleware, say.
type lock struct{}

func (lock) Handle(r *web.Request, next web.Next) *web.Response {
	if r.Method == "POST" && r.URL.Path != "/_vuka/live" {
		return web.Abort(403)
	}
	return next(r)
}

func newApp(t *testing.T) (*laraveltest.Client, *atomic.Int32) {
	t.Helper()
	pkg := vukalaravel.New[User](vukalaravel.Config[User]{
		Pages: pagesFS,
		Map:   func(u *User) vukalaravel.Identity { return vukalaravel.Identity{ID: strconv.Itoa(u.ID), Name: u.Name} },
	})
	t.Cleanup(func() { pkg.Close(context.Background()) })
	var hits atomic.Int32
	counted := count{&hits}
	app := laraveltest.New(t, laravel.Options{
		Users:    []laravel.UserProvider{laravel.Users[User](users{byID: map[string]*User{"7": {ID: 7, Name: "ada"}}})},
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			g := route.Middleware(counted)
			g.Handle("/counter", pkg.Page(&Counter{}, embed.Route("/counter")))
			route.Middleware(lock{}).Handle("/locked", pkg.Page(&Locked{}, embed.Route("/locked")))
			g.Handle("/post", pkg.Page(&Post{}, embed.Route("/post")))
		}},
	}, laraveltest.Env(map[string]string{
		"APP_ENV": "testing", "APP_DEBUG": "false", "SESSION_DRIVER": "memory", "CACHE_STORE": "memory",
		"QUEUE_CONNECTION": "sync", "BROADCAST_CONNECTION": "discard", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
	}))
	app.Command("vuka:check").AssertSuccessful()
	return app, &hits
}

func TestClickRunsTheEventThroughTheRouter(t *testing.T) {
	app, hits := newApp(t)
	user := &User{ID: 7, Name: "ada"}
	p := vukatest.Visit(t, app, "/counter", vukatest.As(user))
	p.AssertSee("count 0").AssertSee("for ada")
	p.Click("+1").Click("+1")
	p.AssertSee("count 2")
	if hits.Load() < 2 {
		t.Fatalf("the route's middleware saw %d events, want 2: events must go through the router", hits.Load())
	}
}

func TestPoliciesRunOnEvents(t *testing.T) {
	app, _ := newApp(t)
	p := vukatest.Visit(t, app, "/counter", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.Click("reset")
	p.AssertFailed("may not reset")
}

func TestSubmitShowsValidationErrors(t *testing.T) {
	app, _ := newApp(t)
	p := vukatest.Visit(t, app, "/post", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.Submit("form", vukatest.Fields{"title": ""}).AssertError("title", "required")
	p.Submit("form.new", vukatest.Fields{"title": "hello"}).AssertSee("saved hello")
	p.AssertDontSee("required")
}

// The framework's middleware answers an event as it answers any request.
func TestMiddlewareRefusalsReachTheTest(t *testing.T) {
	app, _ := newApp(t)
	p := vukatest.Visit(t, app, "/locked", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.Click("+1").AssertStatus(403).AssertDontSee("count 1")
	if p.Failure() == "" {
		t.Fatal("a refused event reports no failure")
	}
}

// A page given through the Inertia presenter is visited as a browser shows
// it: its markup and runtime come out of the page object.
func TestPageThroughTheInertiaPresenter(t *testing.T) {
	pkg := vukalaravel.New[User](vukalaravel.Config[User]{
		Pages:     pagesFS,
		Presenter: vukainertia.Presenter{},
		Map:       func(u *User) vukalaravel.Identity { return vukalaravel.Identity{ID: strconv.Itoa(u.ID), Name: u.Name} },
	})
	t.Cleanup(func() { pkg.Close(context.Background()) })
	app := laraveltest.New(t, laravel.Options{
		Views:      fstest.MapFS{"app.html": {Data: []byte(`<!DOCTYPE html><html><head>{{.Head}}</head><body>{{.Body}}</body></html>`)}},
		Users:      []laravel.UserProvider{laravel.Users[User](users{byID: map[string]*User{"7": {ID: 7, Name: "ada"}}})},
		Packages:   []laravel.Package{pkg},
		Middleware: func(m *laravel.Middleware, _ *config.Config) { m.Web.Append(inertia.Middleware{}) },
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			pkg.Routes(route).Get("/counter", &Counter{})
		}},
	}, laraveltest.Env(map[string]string{
		"APP_ENV": "testing", "APP_DEBUG": "false", "SESSION_DRIVER": "memory", "CACHE_STORE": "memory",
		"QUEUE_CONNECTION": "sync", "BROADCAST_CONNECTION": "discard", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
	}))
	p := vukatest.Visit(t, app, "/counter", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.AssertSee("count 0").AssertSee("for ada")
	p.Click("+1")
	p.AssertSee("count 1")
}

// The page's live render, which the join brings, is the signed-in user's too.
func TestCtxUserShowsAfterTheJoin(t *testing.T) {
	app, _ := newApp(t)
	p := vukatest.Visit(t, app, "/counter", vukatest.As(&User{ID: 7, Name: "ada"}))
	p.AssertSee("ctx user ada")
	p.Click("+1")
	p.AssertSee("count 1").AssertSee("ctx user ada")
}
