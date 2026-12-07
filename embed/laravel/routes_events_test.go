package vukalaravel

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

type Tap struct {
	vuka.Component
	N int
}

func (p *Tap) Hit(ctx context.Context) error { p.N++; return nil }

var tapFS = fstest.MapFS{
	"tap.vuka.html": {Data: []byte(`<main><p class="n">{N}</p><button class="hit" onClick={Hit()}>hit</button></main>`)},
}

// htmlPresenter answers a page with its markup and runtime, as an
// app's own protocol would.
type htmlPresenter struct{}

func (htmlPresenter) Present(r *web.Request, d Document) (*web.Response, error) {
	return &web.Response{
		Status: http.StatusOK,
		Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
		Body:   []byte("<html><body>" + string(d.Body) + string(d.Runtime.Tag()) + "</body></html>"),
	}, nil
}

// A page routed with Routes.Get takes its events as POSTs on its own path,
// so the route's middleware, not the runtime's own route, sees every one.
func TestRoutesGetPageTakesEventsThroughItsMiddleware(t *testing.T) {
	for name, presenter := range map[string]Presenter{"root view": nil, "presenter": htmlPresenter{}} {
		t.Run(name, func(t *testing.T) {
			pkg := New[TUser](Config[TUser]{Pages: tapFS, Presenter: presenter})
			counted := &hits{}
			app, err := laravel.New(laravel.Options{
				Env: config.NewEnv(map[string]string{
					"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
					"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync",
					"MAIL_MAILER": "log", "BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory",
					"WORKFLOW_STORE": "memory", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
				}),
				Packages: []laravel.Package{pkg},
				Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
					pkg.Routes(route).Get("/tap", &Tap{}).Name("tap").Middleware(counted)
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				pkg.Close(context.Background())
				app.Close()
			})
			srv := httptest.NewServer(app)
			t.Cleanup(srv.Close)
			jar, _ := cookiejar.New(nil)
			client := &http.Client{Jar: jar}
			res, err := client.Get(srv.URL + "/tap")
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			page := string(b)
			if res.StatusCode != 200 || !strings.Contains(page, "hit") {
				t.Fatalf("GET /tap: %d\n%s", res.StatusCode, page)
			}
			token, csrf := tokenOf(t, page), csrfOf(t, page)
			target := attrOf(t, page, `class="hit"`, "data-vk-on-click")

			s := openEvents(t, client, srv.URL, token)
			post(t, client, srv.URL+"/_vuka/live?c="+s.id, csrf, "", map[string]any{"type": "join", "ref": 1, "v": 1})
			s.next(t)
			before := counted.n.Load()
			ev := map[string]any{"type": "event", "ref": 2, "target": target, "event": "click"}
			if st := post(t, client, srv.URL+"/tap", csrf, s.id, ev); st != 204 {
				t.Fatalf("the event: %d", st)
			}
			if counted.n.Load() != before+1 {
				t.Fatalf("the route's middleware didn't see the event: %d hits", counted.n.Load())
			}
			if got := s.next(t); !strings.Contains(got, "1") {
				t.Fatalf("the event's patch: %s", got)
			}
		})
	}
}
