package vukalaravel

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/routing"
)

type Tiles struct {
	vuka.Component
	Taps  int
	Total int `defer:"stats"`
}

var tilesRelease = make(chan struct{})

func (p *Tiles) LoadStats(ctx context.Context) error {
	select {
	case <-tilesRelease:
	case <-ctx.Done():
		return ctx.Err()
	}
	p.Total = 42
	return nil
}

func (p *Tiles) Tap(ctx context.Context) error { p.Taps++; return nil }

var tilesFS = fstest.MapFS{
	"tiles.vuka.html": {Data: []byte(`<main>
  <ui.Await key="stats">
    <slot:pending><p class="wait">Loading stats</p></slot:pending>
    <p class="total">{Total}</p>
  </ui.Await>
  <button class="tap" onClick={Tap()}>tap</button>
  <p class="taps">{Taps}</p>
</main>`)},
}

// A deferred group's fallback is in the first paint, the root view's and a
// presenter's alike; the part fills in over the event stream once the page
// joins, and an HTTP event after it keeps what loaded.
func TestDeferredGroupWithHTTPEvents(t *testing.T) {
	for name, presenter := range map[string]Presenter{"root view": nil, "presenter": htmlPresenter{}} {
		t.Run(name, func(t *testing.T) {
			tilesRelease = make(chan struct{})
			pkg := New[TUser](Config[TUser]{Pages: tilesFS, Presenter: presenter})
			app, err := laravel.New(laravel.Options{
				Env: config.NewEnv(map[string]string{
					"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
					"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync",
					"MAIL_MAILER": "log", "BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory",
					"WORKFLOW_STORE": "memory", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
				}),
				Packages: []laravel.Package{pkg},
				Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
					pkg.Routes(route).Get("/tiles", &Tiles{})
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
			res, err := client.Get(srv.URL + "/tiles")
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			page := string(b)
			if !strings.Contains(page, `class="wait"`) || strings.Contains(page, `class="total"`) {
				t.Fatalf("the first paint holds the fallback, not the load (%d):\n%s", res.StatusCode, page)
			}

			s := openEvents(t, client, srv.URL, tokenOf(t, page))
			csrf := csrfOf(t, page)
			post(t, client, srv.URL+"/_vuka/live?c="+s.id, csrf, "", map[string]any{"type": "join", "ref": 1, "v": 1})
			s.next(t)
			close(tilesRelease)
			deadline := time.After(5 * time.Second)
			for {
				got := make(chan string, 1)
				go func() { got <- html.UnescapeString(s.next(t)) }()
				select {
				case g := <-got:
					if strings.Contains(g, "42") {
						goto filled
					}
				case <-deadline:
					t.Fatal("the part never filled in")
				}
			}
		filled:
			ev := map[string]any{"type": "event", "ref": 2, "target": attrOf(t, page, `class="tap"`, "data-vk-on-click"), "event": "click"}
			if st := post(t, client, srv.URL+"/tiles", csrf, s.id, ev); st != 204 {
				t.Fatalf("the event: %d", st)
			}
			if got := s.next(t); strings.Contains(got, "Loading stats") || !strings.Contains(got, "1") {
				t.Fatalf("the event's patch keeps the loaded part: %s", got)
			}
		})
	}
}
