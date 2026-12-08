package vukainertia_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
)

// autoApp is an app that names no presenter and no shared function: the
// page is routed by Handler (/counter) and by Routes (/routed), with
// inertia.Middleware in its web group when withInertia is set.
func autoApp(t *testing.T, withInertia bool, tune func(*vukalaravel.Config[User])) *laraveltest.Client {
	t.Helper()
	cfg := vukalaravel.Config[User]{Pages: pagesFS}
	if tune != nil {
		tune(&cfg)
	}
	pkg := vukalaravel.New[User](cfg)
	t.Cleanup(func() { pkg.Close(t.Context()) })
	return laraveltest.New(t, laravel.Options{
		Views:    views,
		Packages: []laravel.Package{pkg},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			if withInertia {
				m.Web.Append(inertia.Middleware{
					Version: func(*web.Request) string { return "v1" },
					Share:   share,
				})
			}
		},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.Get("/counter", pkg.Handler(&Counter{}, vuka.Route("/counter")))
			pkg.Routes(route).Get("/routed", &Routed{}, vuka.Live())
		}},
	}, laraveltest.Env(map[string]string{"APP_NAME": "Acme"}))
}

func visit(c *laraveltest.Client) *laraveltest.Client {
	return c.WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", "v1")
}

// An app with inertia.Middleware and no presenter: an Inertia visit gets
// the page object, a full load the root view with the page painted, and
// ctx.shared is what the middleware's Share function gives.
func TestAutoDetectsInertia(t *testing.T) {
	app := autoApp(t, true, nil)
	for _, path := range []string{"/counter", "/routed"} {
		t.Run("visit "+path, func(t *testing.T) {
			res := visit(app).Get(path).AssertOK().AssertHeader("X-Inertia", "true").AssertInertia("Vuka").AssertProp("name", "Acme")
			res.AssertInertiaMatches(func(props *webtest.JSON) {
				props.Where("html", func(h string) bool { return strings.Contains(h, "<main") }).Where("token", func(s string) bool { return s != "" }).Etc()
			})
		})
		t.Run("full load "+path, func(t *testing.T) {
			res := app.Get(path).AssertOK().AssertInertia("Vuka").AssertInertiaMatches(func(props *webtest.JSON) { props.Missing("html").Etc() })
			body := res.Body
			if !strings.Contains(body, `<div data-server-rendered="true" id="app"><div data-vuka-page=`) || !strings.Contains(body, `<link rel="preload" as="script" href="/_vuka/live.js`) {
				t.Fatalf("the page isn't painted:\n%s", body)
			}
		})
	}
	if body := app.Get("/routed").Body; !strings.Contains(body, `hello Acme`) {
		t.Fatalf("ctx.shared isn't the Share function's:\n%s", body)
	}
}

// An app without Inertia renders as it did.
func TestWithoutInertiaRendersPlainly(t *testing.T) {
	app := autoApp(t, false, nil)
	body := app.Get("/counter").AssertOK().Body
	if strings.Contains(body, "data-page") || !strings.Contains(body, `<div id="vuka-page"><main`) {
		t.Fatalf("a full load:\n%s", body)
	}
	visit(app).Get("/counter").AssertConflict().AssertHeaderPresent("X-Inertia-Location")
	visit(app).Get("/routed").AssertConflict().AssertHeaderPresent("X-Inertia-Location")
}

// NoInertia answers an Inertia request as a plain one, and ctx.shared isn't
// the middleware's.
func TestNoInertiaTurnsDetectionOff(t *testing.T) {
	app := autoApp(t, true, func(c *vukalaravel.Config[User]) {
		c.NoInertia = true
		c.Pages = fstest.MapFS{ // ctx.shared would not compile: nothing gives it
			"counter.vuka.html": pagesFS["counter.vuka.html"],
			"routed.vuka.html":  {Data: []byte(`<main><p class="who">hello</p></main>`)},
		}
	})
	if body := app.Get("/counter").AssertOK().Body; strings.Contains(body, "data-page") || !strings.Contains(body, `<div id="vuka-page"><main`) {
		t.Fatalf("a full load:\n%s", body)
	}
	visit(app).Get("/counter").AssertConflict().AssertHeaderPresent("X-Inertia-Location")
	visit(app).Get("/routed").AssertConflict()
}

type markPresenter struct{}

func (markPresenter) Present(r *web.Request, d vukalaravel.Document) (*web.Response, error) {
	return web.HTML("marked " + d.Page), nil
}

// A presenter in the config wins over detection, and applies without
// inertia.Middleware too.
func TestExplicitPresenterWins(t *testing.T) {
	for _, withInertia := range []bool{true, false} {
		app := autoApp(t, withInertia, func(c *vukalaravel.Config[User]) {
			c.Presenter = markPresenter{}
			c.Shared = func(*web.Request) (map[string]any, error) { return map[string]any{"name": "Own"}, nil }
		})
		for _, path := range []string{"/counter", "/routed"} {
			if body := app.Get(path).AssertOK().Body; !strings.HasPrefix(body, "marked ") {
				t.Fatalf("%s with inertia %v:\n%s", path, withInertia, body)
			}
		}
	}

	// the presenter's own settings still apply: a layout keeps the markup in the page object
	app := autoApp(t, true, func(c *vukalaravel.Config[User]) { c.Presenter = vukalaravel.InertiaPresenter{Layout: true} })
	app.Get("/counter").AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
		props.Where("html", func(h string) bool { return strings.Contains(h, "<main") }).Etc()
	})
}

// Config.Shared wins over the middleware's Share function.
func TestExplicitSharedWins(t *testing.T) {
	app := autoApp(t, true, func(c *vukalaravel.Config[User]) {
		c.Shared = func(*web.Request) (map[string]any, error) { return map[string]any{"name": "Own"}, nil }
	})
	if body := app.Get("/routed").AssertOK().Body; !strings.Contains(body, "hello Own") {
		t.Fatalf("shared:\n%s", body)
	}
}
