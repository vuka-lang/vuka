package vukalaravel

import (
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/routing"
)

type IDEdit struct{ vuka.Component }

func TestKebab(t *testing.T) {
	for in, want := range map[string]string{
		"Counter": "counter", "IDEdit": "id-edit", "UserProfile": "user-profile",
		"HTMLPage": "html-page", "Page2Edit": "page2-edit", "A": "a",
	} {
		if got := kebab(in); got != want {
			t.Errorf("kebab(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGetNamesRouteAfterItsStruct(t *testing.T) {
	app, _ := routesApp(t, func(v *Routes[TUser], route *routing.Router) {
		v.Get("/", &RHome{})
		v.Prefix("/admin").Name("admin.").Group(func(g *Routes[TUser]) {
			g.Get("/orders/{order}", &RShow{})
			g.Get("/named", &IDEdit{}).Name("edit")
		})
	})
	got := map[string]string{}
	for _, r := range app.Routes() {
		got[r.URI] = r.Name
	}
	for uri, want := range map[string]string{"/": "r-home", "/admin/orders/{order}": "admin.r-show", "/admin/named": "admin.edit"} {
		if got[uri] != want {
			t.Errorf("%s is named %q, want %q (%v)", uri, got[uri], want, got)
		}
	}
	if code, body := get(t, app, "/"); code != 200 || !strings.Contains(body, `href="/admin/orders/7"`) && !strings.Contains(body, "home") {
		t.Logf("%d %s", code, body)
	}
}

func TestDefaultNameClashIsAnError(t *testing.T) {
	pkg := New[TUser](Config[TUser]{Pages: routesFS})
	_, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "SESSION_DRIVER": "memory",
			"CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync", "MAIL_MAILER": "log", "BROADCAST_CONNECTION": "discard",
			"FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
		}),
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			v := pkg.Routes(route)
			v.Get("/", &RHome{})
			v.Get("/again", &RHome{})
		}},
	})
	if err == nil || !strings.Contains(err.Error(), `"r-home" already belongs to`) || !strings.Contains(err.Error(), "/again") {
		t.Fatalf("two routes with one default name: %v", err)
	}
}
