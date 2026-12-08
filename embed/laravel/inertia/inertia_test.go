package vukainertia_test

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/laravel/v2/inertia"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
)

type User struct{ ID int }

// Counter is a vuka page with a Head method and one event.
type Counter struct {
	vuka.Component
	N int
}

func (c *Counter) Head() head.Head { return head.Head{Title: "Counter"} }

func (c *Counter) Add(ctx context.Context) error { c.N++; return nil }

// Routed reads the app's shared data, and is routed by Routes.
type Routed struct{ vuka.Component }

func (r *Routed) Head() head.Head { return head.Head{Title: "Routed"} }

var pagesFS = fstest.MapFS{
	"counter.vuka.html": {Data: []byte(`<main><p class="n">{N}</p><button onClick={Add()}>+</button></main>`)},
	"routed.vuka.html":  {Data: []byte(`<main><p class="who">hello {ctx.shared.name}</p></main>`)},
}

func share(*web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name": "Acme",
		"lazy": inertia.Func(func(context.Context) (any, error) { return "later", nil }),
		"slow": inertia.Defer(func(context.Context) (string, error) { return "x", nil }),
	}, nil
}

// Inertia's root view, as the apps have it: the page's head, and the page
// object in the body.
var views = fstest.MapFS{
	"app.html": {Data: []byte(`<!DOCTYPE html><html><head>{{.Head}}</head><body>{{.Body}}</body></html>`)},
}

func newApp(t *testing.T) *laraveltest.Client {
	t.Helper()
	return newAppWith(t, vukainertia.Presenter{})
}

func newAppWith(t *testing.T, presenter vukainertia.Presenter) *laraveltest.Client {
	t.Helper()
	pkg := vukalaravel.New[User](vukalaravel.Config[User]{
		Pages:        pagesFS,
		Presenter:    presenter,
		Shared:       vukainertia.Shared(share),
		SharedFields: []string{"name", "lazy"},
	})
	t.Cleanup(func() { pkg.Close(t.Context()) })
	return laraveltest.New(t, laravel.Options{
		Views:    views,
		Packages: []laravel.Package{pkg},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(inertia.Middleware{
				Version: func(*web.Request) string { return "v1" },
				Share:   share,
			})
		},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.Get("/counter", pkg.Handler(&Counter{}, vuka.Route("/counter")))
			pkg.Routes(route).Get("/routed", &Routed{}, vuka.Live())
		}},
	}, laraveltest.Env(map[string]string{"APP_NAME": "Acme"}))
}

// A full load of a vuka page is Inertia's own root view with the page
// object of the component that shows it: the join token and the runtime,
// the shared props and the head Inertia adds to any page. The markup is in
// the app element, not in the page object a second time.
func TestFullLoadIsAnInertiaPage(t *testing.T) {
	res := newApp(t).Get("/counter").AssertOK().
		AssertInertia("Vuka").
		AssertTitle("Counter · Acme").
		AssertProp("page", "Counter").
		AssertProp("name", "Acme").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Missing("html").
				Where("token", func(token string) bool { return token != "" }).
				Where("runtime.src", func(src string) bool { return strings.HasPrefix(src, "/_vuka/live.js") }).
				Missing("runtime.attrs.data-vk-token").
				Etc()
		})
	res.AssertHeader("Content-Security-Policy", "frame-ancestors 'none'")
}

// The page's markup is in a full load once: in the app element, and not as
// escaped JSON in the page object. An Inertia visit paints nothing, so it
// carries the markup, as does a full load whose markup Vue mounts fresh
// (a layout) or that isn't painted.
func TestMarkupIsSentOnce(t *testing.T) {
	const markup = `<p class="n">0</p>`
	const escaped = `\u003cp class=\"n\"\u003e0\u003c/p\u003e`
	body := newApp(t).Get("/counter").AssertOK().Body
	if strings.Count(body, markup) != 1 || strings.Contains(body, escaped) {
		t.Fatalf("the markup is in the full load %d times, and in the page object %v", strings.Count(body, markup), strings.Contains(body, escaped))
	}
	visit := newApp(t).WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", "v1")
	visit.Get("/counter").AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
		props.Where("html", func(h string) bool { return strings.Contains(h, markup) }).Etc()
	})
	for name, presenter := range map[string]vukainertia.Presenter{"layout": {Layout: true}, "no server render": {NoServerRender: true}} {
		t.Run(name, func(t *testing.T) {
			newAppWith(t, presenter).Get("/counter").AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
				props.Where("html", func(h string) bool { return strings.Contains(h, markup) }).Etc()
			})
		})
	}
}

// An Inertia visit gets the page object as JSON, its version checked as for
// any Inertia page: a visit that knows another version loads in full.
func TestVisitIsAnInertiaPageObject(t *testing.T) {
	client := newApp(t).WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", "v1")
	client.Get("/counter").AssertOK().
		AssertHeader("X-Inertia", "true").
		AssertInertia("Vuka").
		AssertProp("page", "Counter").
		AssertProp("name", "Acme")

	stale := newApp(t).WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", "v0")
	stale.Get("/counter").AssertConflict().AssertHeaderPresent("X-Inertia-Location")
}

// A partial reload keeps to the props it names.
func TestPartialReload(t *testing.T) {
	client := newApp(t)
	client.Get("/counter").AssertInertia("Vuka").
		ReloadOnly("name").
		AssertProp("name", "Acme").
		AssertPropMissing("html").
		AssertPropMissing("token")
}

// Inertia's prefetch of a vuka page is a visit like any other.
func TestPrefetchIsAnInertiaPageObject(t *testing.T) {
	client := newApp(t).WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", "v1").WithHeader("Purpose", "prefetch")
	client.Get("/counter").AssertOK().AssertInertia("Vuka").AssertProp("page", "Counter")
}

// The Share function of the app's Inertia middleware is the page's
// ctx.shared: a plain prop reads as it is, a lazy function by its value,
// and one wrapped by Inertia for its client is left out.
func TestSharedFeedsTheVukaPages(t *testing.T) {
	res := newApp(t).WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", "v1").Get("/routed").AssertOK()
	res.AssertInertia("Vuka").AssertProp("html", `<main data-vk-id="c1"><p class="who">hello Acme</p></main>`)
}

// A page routed with Routes answers an Inertia visit as an Inertia page,
// with the head it sets, as a page given to Handler does.
func TestRoutedPageIsAnInertiaPage(t *testing.T) {
	client := newApp(t).WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", "v1")
	client.Get("/routed").AssertOK().AssertHeader("X-Inertia", "true").AssertInertia("Vuka").AssertProp("page", "Routed").AssertTitle("Routed · Acme")
}

func TestSharedPropsOfTheSharedFunction(t *testing.T) {
	got, err := vukainertia.Shared(share)(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got["name"] != "Acme" || got["lazy"] != "later" {
		t.Fatalf("shared: %v", got)
	}
	if _, ok := got["slow"]; ok {
		t.Fatalf("a deferred prop is for Inertia's client: %v", got)
	}
}

// A full load paints the page: its markup is in the app element, in the
// container the component renders, which Inertia's client hydrates; the
// runtime is preloaded and its script left to the component.
func TestFullLoadHoldsThePage(t *testing.T) {
	res := newApp(t).Get("/counter").AssertOK()
	body := res.Body
	app := `<div data-server-rendered="true" id="app"><div data-vuka-page="Counter"><main data-vk-id="c1"><p class="n">0</p>`
	if !strings.Contains(body, app) {
		t.Fatalf("the app element:\n%s", body)
	}
	if strings.Contains(body, `<div id="app"></div>`) {
		t.Fatalf("an empty app element is left:\n%s", body)
	}
	if !strings.Contains(body, `<link rel="preload" as="script" href="/_vuka/live.js`) {
		t.Fatalf("the runtime isn't preloaded:\n%s", body)
	}
	if strings.Contains(body, `<script src="/_vuka/live.js`) {
		t.Fatalf("the runtime starts itself:\n%s", body)
	}
	if i, j := strings.Index(body, `data-page="app"`), strings.Index(body, "data-vuka-page"); i < 0 || j < i {
		t.Fatalf("the page object comes before the app element:\n%s", body)
	}
}

// An Inertia visit and a partial reload answer the props alone.
func TestVisitHoldsNoMarkup(t *testing.T) {
	client := newApp(t).WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", "v1")
	res := client.Get("/counter").AssertOK().AssertHeader("X-Inertia", "true")
	if body := res.Body; strings.Contains(body, "data-server-rendered") || strings.Contains(body, "preload") || strings.Contains(body, "<html") {
		t.Fatalf("a visit's body:\n%s", body)
	}
	if body := client.WithHeader("X-Inertia-Partial-Component", "Vuka").WithHeader("X-Inertia-Partial-Data", "name").Get("/counter").Body; strings.Contains(body, "data-server-rendered") {
		t.Fatalf("a partial reload's body:\n%s", body)
	}
}

// With a Vue layout around the page the client mounts the markup fresh: it
// isn't marked as server rendered, so Inertia doesn't hydrate it.
func TestLayoutLeavesTheMarkupToVue(t *testing.T) {
	body := newAppWith(t, vukainertia.Presenter{Layout: true}).Get("/counter").AssertOK().Body
	if strings.Contains(body, "data-server-rendered") || !strings.Contains(body, `<div id="app"><div data-vuka-page="Counter"><main`) {
		t.Fatalf("the app element:\n%s", body)
	}
}

// NoServerRender leaves the app element empty for the component.
func TestNoServerRender(t *testing.T) {
	body := newAppWith(t, vukainertia.Presenter{NoServerRender: true}).Get("/counter").AssertOK().Body
	if !strings.Contains(body, `<div id="app"></div>`) || strings.Contains(body, "data-vuka-page") {
		t.Fatalf("the app element:\n%s", body)
	}
}
