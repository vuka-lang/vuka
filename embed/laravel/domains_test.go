package vukalaravel_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	vukalaravel "github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/laravel/v2/internal/domains/employers"
	"github.com/vuka-lang/vuka/embed/laravel/v2/internal/domains/users"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
)

type DUser struct{ ID int }

// Domain packages are laravel.Packages: each registers its page tree and
// its routes, and two domains' Index pages live side by side.
func TestDomainPackages(t *testing.T) {
	vuka := vukalaravel.New[DUser](vukalaravel.Config[DUser]{Pages: fstest.MapFS{}})
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
			"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync", "MAIL_MAILER": "log",
			"BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory",
			"BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
		}),
		Packages: []laravel.Package{vuka, users.Module[DUser]{Vuka: vuka}, employers.Module[DUser]{Vuka: vuka}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		vuka.Close(context.Background())
		app.Close()
	})
	if err := vuka.Ready(context.Background()); err != nil {
		t.Fatalf("compile: %v", err)
	}
	var uris []string
	for _, r := range app.Routes() {
		uris = append(uris, r.URI)
	}
	for _, want := range []string{"/users", "/users/{id}/edit", "/employers"} {
		if !slices.Contains(uris, want) {
			t.Errorf("route:list lacks %s: %v", want, uris)
		}
	}
	srv := httptest.NewServer(app)
	defer srv.Close()
	for path, want := range map[string][]string{
		"/users":        {`class="users"`, `class="user"`, "ada"},
		"/employers":    {`class="employers"`, `class="employer"`, "acme"},
		"/users/7/edit": {`class="user-edit"`, "editing"},
	} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d\n%s", path, res.StatusCode, b)
		}
		for _, w := range want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s lacks %q:\n%s", path, w, b)
			}
		}
	}
}
