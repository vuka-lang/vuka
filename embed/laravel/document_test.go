package vukalaravel

import (
	"context"
	"html/template"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
)

// Docs is a page that sets its metadata with a Head method and counts.
type Docs struct {
	vuka.Component
	N int
}

func (d *Docs) Head() head.Head { return head.Head{Title: "Docs", Description: "The docs"} }

func (d *Docs) Add(ctx context.Context) error { d.N++; return nil }

// Legacy is Docs for a route given to Page.
type Legacy struct {
	vuka.Component
	N int
}

func (d *Legacy) Head() head.Head { return head.Head{Title: "Docs", Description: "The docs"} }

// Greet reads the signed-in user in its markup.
type Greet struct{ vuka.Component }

// Big is long enough for the engine to compress its reply.
type Big struct{ vuka.Component }

// Plain sets nothing: its title is the app's name.
type Plain struct{ vuka.Component }

var docFS = fstest.MapFS{
	"docs.vuka.html":   {Data: []byte(`<main><p class="n">{N}</p><button onClick={Add()}>+</button></main>`)},
	"legacy.vuka.html": {Data: []byte(`<main><p class="n">{N}</p></main>`)},
	"greet.vuka.html": {Data: []byte(`<main>
  if ctx.user {
    <p class="who">hello {ctx.user.name}</p>
  }
</main>`)},
	"plain.vuka.html": {Data: []byte(`<main><p>plain</p></main>`)},
	"big.vuka.html":   {Data: []byte(`<main><p class="big">` + strings.Repeat("a long page ", 400) + `</p></main>`)},
}

var rootViews = fstest.MapFS{
	"app.html": {Data: []byte(`<!DOCTYPE html><html><head><meta charset="utf-8">{{.Head}}<meta name="csrf-token" content="{{csrfToken}}"></head><body class="shell">{{.Body}}</body></html>`)},
}

// documentApp is an app whose routes give the pages to Handler (/docs,
// /plain, and /missing, which the engine doesn't know) and to Page
// (/legacy); the pages are served by the package built from cfg.
func documentApp(t *testing.T, cfg Config[TUser], views fs.FS) *laraveltest.Client {
	t.Helper()
	if cfg.Pages == nil {
		cfg.Pages = docFS
	}
	pkg := New[TUser](cfg)
	t.Cleanup(func() { pkg.Close(t.Context()) })
	return laraveltest.New(t, laravel.Options{
		Views:    views,
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.Get("/docs", pkg.Handler(&Docs{}, vuka.Route("/docs")))
			route.Get("/greet", pkg.Handler(&Greet{}, vuka.Route("/greet")))
			route.Get("/big", pkg.Handler(&Big{}, vuka.Route("/big")))
			route.Get("/plain", pkg.Handler(&Plain{}, vuka.Route("/plain")))
			route.Get("/missing", pkg.Handler(&Plain{}, vuka.Route("/elsewhere")))
			route.Handle("GET /legacy", pkg.Page(&Legacy{}, vuka.Route("/legacy")))
		}},
	}, laraveltest.Env(map[string]string{"APP_NAME": "Acme"}))
}

// A page renders in the app's root view: the app's head, with the title
// the page set run through the title template, the page's markup and its
// runtime's script in the body, and the CSRF token of the visitor's session.
func TestHandlerRendersInTheRootView(t *testing.T) {
	client := documentApp(t, Config[TUser]{}, rootViews)
	res := client.Get("/docs").AssertOK().
		AssertTitle("Docs · Acme").
		AssertMeta("description", "The docs").
		AssertSee(`<body class="shell"><div id="vuka-page"><main`).
		AssertSee(`<p class="n">0</p>`).
		AssertSee(`<script src="/_vuka/live.js`).
		AssertSee(`data-vk-token="`).
		AssertDontSee(`<title>Acme</title>`)
	token := res.Body
	if strings.Contains(token, `name="csrf-token" content=""`) || !strings.Contains(token, `name="csrf-token" content="`) {
		t.Fatalf("no CSRF token in the head: %s", token)
	}
	res.AssertHeader("Content-Security-Policy", "frame-ancestors 'none'")
}

// A browser asks for gzip or brotli: the engine's reply is parsed, so it must
// not be compressed, or the page reaches the browser as bytes.
func TestHandlerRendersForABrowserThatAcceptsCompression(t *testing.T) {
	client := documentApp(t, Config[TUser]{}, rootViews)
	client.WithHeader("Accept-Encoding", "gzip, br").Get("/big").AssertOK().
		AssertSee(`<body class="shell"><div id="vuka-page"><main`).
		AssertSee(`<p class="big">a long page `)
}

// The page sees the signed-in user the framework's guard found, as it does
// behind Page.
func TestHandlerPageSeesTheUser(t *testing.T) {
	map_ := func(u *TUser) Identity { return Identity{ID: "7", Name: u.Name} }
	client := documentApp(t, Config[TUser]{Map: map_}, rootViews)
	client.Get("/greet").AssertOK().AssertDontSee(`class="who"`)
	client.ActingAs(&TUser{ID: 7, Name: "ada"}).Get("/greet").AssertOK().AssertSee(`<p class="who">hello ada</p>`)
}

// A page that sets no title is titled with the app's name.
func TestPageWithoutATitleIsTitledWithTheAppName(t *testing.T) {
	documentApp(t, Config[TUser]{}, rootViews).Get("/plain").AssertOK().AssertTitle("Acme")
}

// Config.RootView renders the pages given to Page the same way, with the
// view the config names.
func TestPageRendersInTheConfiguredRootView(t *testing.T) {
	views := fstest.MapFS{"shell.html": {Data: []byte(`<html><head>{{.Head}}</head><body><nav>top</nav>{{.Body}}</body></html>`)}}
	client := documentApp(t, Config[TUser]{RootView: "shell"}, views)
	client.Get("/legacy").AssertOK().
		AssertTitle("Docs · Acme").
		AssertSee(`<nav>top</nav><div id="vuka-page"><main`).
		AssertDontSee(`<script src="/_vuka/live.js`) // nothing live on it: a document
}

// Without RootView, Page serves the engine's own document, as before.
func TestPageWithoutARootViewServesTheEngineDocument(t *testing.T) {
	client := documentApp(t, Config[TUser]{}, rootViews)
	client.Get("/legacy").AssertOK().AssertSee(`<title>Acme</title>`).AssertDontSee(`csrf-token`)
}

// An Inertia visit to a page of an app with no Presenter loads the page in
// full: a location, never HTML the client can't read.
func TestInertiaVisitWithoutAPresenterLoadsInFull(t *testing.T) {
	client := documentApp(t, Config[TUser]{}, rootViews).WithHeader("X-Inertia", "true")
	client.Get("/docs").AssertConflict().AssertHeaderPresent("X-Inertia-Location")
}

// What the runtime asks for itself, and what isn't a page (the engine's
// own 404), is the engine's reply.
func TestEngineRepliesPassThrough(t *testing.T) {
	client := documentApp(t, Config[TUser]{}, rootViews)
	client.Get("/missing").AssertNotFound()
	client.WithHeader("Purpose", "prefetch").Get("/docs").AssertOK().AssertSee(`<title>Acme</title>`).AssertDontSee(`csrf-token`)
}

func TestParseDocument(t *testing.T) {
	raw := `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Orders &amp; more</title><link rel="stylesheet" href="/_vuka/app.css"></head><body><main data-vk-id="c1"><p>hi</p></main><script src="/_vuka/live.js?v=abc" data-vk-token="t&#43;1" data-vk-build-id="b" data-vk-dev defer></script></body></html>`
	d, ok := parseDocument([]byte(raw), "app")
	if !ok {
		t.Fatal("not a document")
	}
	if d.Title != "Orders & more" {
		t.Errorf("title %q", d.Title)
	}
	if d.Head != `<link rel="stylesheet" href="/_vuka/app.css">` {
		t.Errorf("head %q", d.Head)
	}
	if d.Body != template.HTML(`<main data-vk-id="c1"><p>hi</p></main>`) {
		t.Errorf("body %q", d.Body)
	}
	if d.Runtime.Src != "/_vuka/live.js?v=abc" || d.Runtime.Token() != "t+1" || d.Runtime.Attrs["data-vk-build-id"] != "b" {
		t.Errorf("runtime %+v", d.Runtime)
	}
	if _, set := d.Runtime.Attrs["data-vk-dev"]; !set {
		t.Errorf("runtime %+v lost data-vk-dev", d.Runtime)
	}
	if d, _ := parseDocument([]byte(strings.Replace(raw, "Orders &amp; more", "app", 1)), "app"); d.Title != "" {
		t.Errorf("the app's name is no page title: %q", d.Title)
	}
	if _, ok := parseDocument([]byte(`{"error":"x"}`), "app"); ok {
		t.Error("JSON is no document")
	}
}

// A vuka layout wraps the page inside the root view: the root view holds
// what every page of the app shares, the layout what the vuka pages do.
func TestVukaLayoutRendersInsideTheRootView(t *testing.T) {
	pages := fstest.MapFS{"layouts/app.vuka.html": {Data: []byte(`<div class="chrome">{children}</div>`)}}
	for name, f := range docFS {
		pages[name] = f
	}
	client := documentApp(t, Config[TUser]{Pages: pages}, rootViews)
	client.Get("/docs").AssertOK().AssertSee(`<body class="shell"><div id="vuka-page"><div data-vk-id="c1" class="chrome"><main`)
}

// The page is wrapped in an element of its own, and its runtime is told to
// keep to it and to title the document in the app's format, so the root
// view's chrome around {{.Body}} survives the page's links.
func TestPageIsWrappedInItsOwnElement(t *testing.T) {
	client := documentApp(t, Config[TUser]{}, rootViews)
	client.Get("/docs").AssertOK().
		AssertSee(`</div><script src="/_vuka/live.js`).
		AssertSee(`data-vk-in="vuka-page"`).
		AssertSee(`data-vk-title="%s · Acme"`).
		AssertSee(`data-vk-app="Acme"`)
}
