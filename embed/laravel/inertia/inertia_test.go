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
	embed.Page
	N int
}

func (c *Counter) Head() head.Head { return head.Head{Title: "Counter"} }

func (c *Counter) Add(ctx context.Context) error { c.N++; return nil }

// Routed reads the app's shared data, and is routed by Routes.
type Routed struct{ embed.Page }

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
	pkg := vukalaravel.New[User](vukalaravel.Config[User]{
		Pages:        pagesFS,
		Presenter:    vukainertia.Presenter{},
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
			route.Get("/counter", pkg.Handler(&Counter{}, embed.Route("/counter")))
			pkg.Routes(route).Get("/routed", &Routed{})
		}},
	}, laraveltest.Env(map[string]string{"APP_NAME": "Acme"}))
}

// A full load of a vuka page is Inertia's own root view with the page
// object of the component that shows it: the markup, the join token and
// the runtime, the shared props and the head Inertia adds to any page.
func TestFullLoadIsAnInertiaPage(t *testing.T) {
	res := newApp(t).Get("/counter").AssertOK().
		AssertInertia("Vuka").
		AssertTitle("Counter · Acme").
		AssertProp("page", "Counter").
		AssertProp("name", "Acme").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Where("html", func(html string) bool {
				return strings.Contains(html, `<p class="n">0</p>`) && !strings.Contains(html, "<script")
			}).
				Where("token", func(token string) bool { return token != "" }).
				Where("runtime.src", func(src string) bool { return strings.HasPrefix(src, "/_vuka/live.js") }).
				Missing("runtime.attrs.data-vk-token").
				Etc()
		})
	res.AssertHeader("Content-Security-Policy", "frame-ancestors 'none'")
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
	res := newApp(t).Get("/routed").AssertOK()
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
