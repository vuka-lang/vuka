package vuka

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

type devPage struct {
	Component
	Title string
}

func (p *devPage) Mount(ctx context.Context) error { p.Title = "paid"; return nil }

const devMarkup = "<script lang=\"go\">\nimport (\n\t\"strings\"\n\n\t\"github.com/vuka-lang/vuka/embed/v2/internal/importstest/money\"\n)\n</script>\n<p>{strings.ToUpper(Title)} {money.New(500).Format(\"TZS\")}</p>"

// emptyRegistry runs fn with nothing registered, then puts back what was.
func emptyRegistry(t *testing.T) {
	imports.Lock()
	saved := imports.m
	imports.m = map[string]any{}
	imports.Unlock()
	t.Cleanup(func() {
		imports.Lock()
		imports.m = saved
		imports.Unlock()
	})
}

func devApp(t *testing.T, markup string) (*App, string) {
	t.Helper()
	dir, err := os.MkdirTemp("testdata", "devapp")
	if err != nil {
		t.Skip("no testdata to write into")
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	file := filepath.Join(dir, "app.go")
	if err := os.WriteFile(file, []byte("package devapp\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app, err := New(Dev(), Pages(fstest.MapFS{"devpage.vuka.html": {Data: []byte(markup)}}))
	if err != nil {
		t.Fatal(err)
	}
	app.appFile, _ = filepath.Abs(file)
	app.Page(&devPage{}, Route("/dev"))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	return app, filepath.Dir(file)
}

// A new import in a script makes Dev write the registry and say so; the
// pages open in the browser poll the notice.
func TestDevNewImportRewritesTheRegistryAndSaysSo(t *testing.T) {
	emptyRegistry(t)
	app, dir := devApp(t, devMarkup)
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	gen, err := os.ReadFile(filepath.Join(dir, "vuka_imports_gen.go"))
	if err != nil {
		t.Fatalf("the registry wasn't written: %v", err)
	}
	for _, want := range []string{"package devapp", "importstest/money.New", `"strings.ToUpper"`} {
		if !strings.Contains(string(gen), want) {
			t.Errorf("registry lacks %s", want)
		}
	}
	n := app.notice.Load()
	if n == nil || n.Text != "rebuilding: github.com/vuka-lang/vuka/embed/v2/internal/importstest/money, strings imported" {
		t.Fatalf("%+v", n)
	}
	rec := httptest.NewRecorder()
	app.Runtime().ServeHTTP(rec, httptest.NewRequest("GET", "/_vuka/dev-status", nil))
	if !strings.Contains(rec.Body.String(), `"notice":"rebuilding: `) {
		t.Fatalf("%s", rec.Body)
	}
}

// The notice script is in the page's HTML under Dev, and only there.
func TestDevPagesCarryTheNoticeScript(t *testing.T) {
	emptyRegistry(t)
	app, _ := devApp(t, "<p>{Title}</p>")
	srv := httptest.NewServer(app.Page(&devPage{}, Route("/dev")))
	defer srv.Close()
	res, err := http.Get(srv.URL + "/dev")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "data-vk-dev-notice") || !strings.Contains(string(b), "</script></body>") {
		t.Fatalf("%s", b)
	}
	if app.notice.Load() != nil {
		t.Fatal("a notice with nothing to rebuild")
	}
}

// Markup that calls only what is registered needs no rebuild: no file
// written, no notice.
func TestDevRegisteredCallsStayInstant(t *testing.T) {
	emptyRegistry(t)
	RegisterImports(map[string]any{"strings.ToUpper": strings.ToUpper})
	app, dir := devApp(t, "<script lang=\"go\">\nimport \"strings\"\n</script>\n<p>{strings.ToUpper(Title)}</p>")
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vuka_imports_gen.go")); err == nil {
		t.Fatal("the registry was rewritten for a registered call")
	}
	if app.notice.Load() != nil {
		t.Fatal("a notice for a registered call")
	}
}

// A fragment of markup passing through (an element a host's document
// holds) carries no script: only a whole document does.
func TestDevNoticeSkipsFragments(t *testing.T) {
	rec := httptest.NewRecorder()
	app := &App{}
	app.cfg.dev = true
	w, _ := app.withNotice(rec, httptest.NewRequest("GET", "/x", nil))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(200)
	w.Write([]byte("<main>hi</main></body>"))
	if strings.Contains(rec.Body.String(), "<script") {
		t.Fatal(rec.Body.String())
	}
}
