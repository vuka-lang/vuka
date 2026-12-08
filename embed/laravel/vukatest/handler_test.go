package vukatest_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/laravel/v2/vukatest"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/routing"
)

// Open drives the app's page over a real server and its WebSocket: the
// *laravel.App is the handler, so its router and middleware are the ones
// under test, and a click is a live event.
func TestOpenDrivesTheAppOverTheWire(t *testing.T) {
	pkg := vukalaravel.New[User](vukalaravel.Config[User]{
		Pages: pagesFS,
		Map:   func(u *User) vukalaravel.Identity { return vukalaravel.Identity{ID: strconv.Itoa(u.ID)} },
	})
	t.Cleanup(func() { pkg.Close(context.Background()) })
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "false",
			"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync",
			"BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory", "OTEL_SDK_DISABLED": "true",
		}),
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			route.Handle("/locked", pkg.Page(&Locked{}, vuka.Route("/locked")))
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := vukatest.Open(t, app, "/locked")
	p.Expect("p").Text("count 0")
	p.Click("+1").Click("+1")
	p.Expect("p").Text("count 2")
}
