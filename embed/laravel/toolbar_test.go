package vukalaravel

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"regexp"
	"strconv"
	"testing/fstest"

	"context"
	"github.com/vuka-lang/vuka/embed/v2"
	vukaweb "github.com/vuka-lang/web/v2"
	"go.laravel.com/crypt"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"log/slog"
	"strings"
	"testing"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
)

func TestObserveKeepsTheAppsOwnHooks(t *testing.T) {
	var queries, logs int
	o := Observe(laravel.Options{QueryListener: func(context.Context, db.ExecutedQuery) { queries++ }, LogHandler: func(next slog.Handler, _ *config.Env) (slog.Handler, error) { logs++; return next, nil }})
	o.QueryListener(context.Background(), db.ExecutedQuery{SQL: " select 1 "})
	h, err := o.LogHandler(slog.NewTextHandler(&strings.Builder{}, nil), nil)
	if err != nil || h == nil || queries != 1 || logs != 1 {
		t.Fatalf("queries %d logs %d err %v", queries, logs, err)
	}
}

type Memo struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type Memos struct {
	vuka.Page
	Count int
}

func (m *Memos) Mount(ctx context.Context) error {
	if _, err := db.Exec(ctx, "create table if not exists memos (id integer primary key, title text)"); err != nil {
		return err
	}
	rows, err := model.Query[Memo]().WhereEq("title", "lamp").Get(ctx)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "memos loaded", "count", len(rows))
	m.Count = len(rows)
	return nil
}

// A page handler's model query is a row of the toolbar's SQL panel with its
// statement, and what it logs is a row of the Logs panel.
func TestObserveFeedsTheToolbarsSQLAndLogsPanels(t *testing.T) {
	vukaweb.ToolbarInTests(true)
	t.Cleanup(func() { vukaweb.ToolbarInTests(false) })
	pkg := New[TUser](Config[TUser]{
		Pages: fstest.MapFS{"memos.vuka.html": {Data: []byte(`<main><p>{Count}</p></main>`)}},
		Map:   func(u *TUser) Identity { return Identity{ID: strconv.Itoa(u.ID)} },
	})
	app, err := laravel.New(Observe(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
			"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync", "MAIL_MAILER": "log",
			"BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory",
			"OTEL_SDK_DISABLED": "true", "DATABASE_URL": "sqlite::memory:",
		}),
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			route.Handle("/memos", pkg.Page(&Memos{}, vuka.Route("/memos")))
		}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()
	get := func(path string) string {
		res, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	page := get("/memos")
	m := regexp.MustCompile(`data-vk-toolbar="([^"]+)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no toolbar on the page:\n%s", page)
	}
	var out struct{ HTML string }
	if err := json.Unmarshal([]byte(get("/_vuka/toolbar/r/"+m[1]+"?panels")), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"memos", "memos loaded"} {
		if !strings.Contains(out.HTML, want) {
			t.Fatalf("the panels lack %q:\n%.4000s", want, out.HTML)
		}
	}
	if !strings.Contains(out.HTML, "where") && !strings.Contains(out.HTML, "WHERE") {
		t.Fatalf("the SQL panel lacks the model's statement:\n%.4000s", out.HTML)
	}
}
