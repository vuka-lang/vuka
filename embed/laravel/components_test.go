package vukalaravel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/routing"
)

type Shelf struct{ vuka.Component }

type Badge struct {
	vuka.Component
	Label string
	Count int
}

func bootComponents(t *testing.T, pages fstest.MapFS, components ...any) *laravel.App {
	t.Helper()
	pkg := New[TUser](Config[TUser]{Pages: pages, Components: components})
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
			"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync",
			"MAIL_MAILER": "log", "BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory",
			"WORKFLOW_STORE": "memory", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
		}),
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			pkg.Routes(route).Get("/shelf", &Shelf{})
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	return app
}

// Config.Components registers the structs behind components/: their props
// are typed, and the compiler checks the tags against them.
func TestConfigComponentsTypeTheProps(t *testing.T) {
	pages := fstest.MapFS{
		"shelf.vuka.html":            {Data: []byte(`<main><components.Badge label="new" count={2}/></main>`)},
		"components/badge.vuka.html": {Data: []byte(`<b>{Label}:{Count}</b>`)},
	}
	app := bootComponents(t, pages, &Badge{})
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/shelf", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<b>new:2</b>") {
		t.Fatalf("GET /shelf: %d\n%s", rec.Code, rec.Body)
	}

	pages["shelf.vuka.html"] = &fstest.MapFile{Data: []byte(`<main><components.Badge label="new" count="two"/></main>`)}
	bad := bootComponents(t, pages, &Badge{})
	rec = httptest.NewRecorder()
	bad.ServeHTTP(rec, httptest.NewRequest("GET", "/shelf", nil))
	body, _ := io.ReadAll(rec.Body)
	if rec.Code == http.StatusOK || !strings.Contains(string(body), "Count is a number") {
		t.Fatalf("a string for an int: %d\n%s", rec.Code, body)
	}
}
