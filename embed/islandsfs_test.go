package embed

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// Board places one island.
type Board struct {
	Page
	Count int
}

var boardFS = fstest.MapFS{
	"board.vuka.html": {Data: []byte(`<main>
  <Counter count={Count} label="Clicks" client:load />
</main>`)},
}

// islandSources writes the island component sources the compiler checks
// placements against (embed.IslandSources).
func islandSources(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	js := `export function mount(el, props) { return { update() {}, unmount() {} }; }
`
	if err := os.WriteFile(filepath.Join(dir, "Counter.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const counterChunk = "counter.1a2b3c4d.js"

// builtIslandsFS is an islands build as vuka islands lays it out —
// manifest.json, the chunk under i/ — as an fs.FS, the shape a go:embed
// of the build output hands over.
func builtIslandsFS() fstest.MapFS {
	return fstest.MapFS{
		"manifest.json": {Data: []byte(`{"islands":{"Counter":{"name":"Counter","module":"` + counterChunk + `","framework":"vanilla"}}}`)},
		"i/" + counterChunk: {Data: []byte(`export function mount(el, props) {
	el.textContent = props.label + ": " + props.count;
	return { update() {}, unmount() {} };
}
`)},
	}
}

var loaderTagRe = regexp.MustCompile(`<script src="(/_vuka/c/loader\.js\?v=[^"]+)" defer></script>`)

// An embedded islands build serves exactly as a directory's: the page
// links the loader, the loader names the chunk, and the chunk comes back
// immutable — all from the fs.FS, no islands directory on disk.
func TestIslandsFSServes(t *testing.T) {
	// a Dev app earlier in the binary marks the process a development one
	// (hostengine.Attach sets VUKA_DEV); this app is the production path
	t.Setenv("VUKA_DEV", "")
	t.Setenv("VUKA_ENV", "")
	app, err := New(Pages(boardFS), IslandsFS(builtIslandsFS()), IslandSources(islandSources(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	mux := http.NewServeMux()
	mux.Handle("/board", app.Page(&Board{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar} // the visitor cookie: a response minting it is no-store
	get := func(path string) (int, http.Header, string) {
		res, err := client.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res.StatusCode, res.Header, string(b)
	}
	code, _, page := get("/board")
	if code != 200 || !strings.Contains(page, `data-vk-island="Counter"`) {
		t.Fatalf("GET /board: %d\n%s", code, page)
	}
	m := loaderTagRe.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no loader tag:\n%s", page)
	}
	code, _, loader := get(m[1])
	if code != 200 || !strings.Contains(loader, "/_vuka/i/"+counterChunk) {
		t.Fatalf("the loader: %d %.400s", code, loader)
	}
	code, hdr, chunk := get("/_vuka/i/" + counterChunk)
	if code != 200 || !strings.Contains(chunk, "props.label") {
		t.Fatalf("the chunk: %d\n%s", code, chunk)
	}
	if !strings.Contains(hdr.Get("Cache-Control"), "immutable") {
		t.Errorf("the chunk isn't immutable: %v", hdr)
	}
	if code, _, _ := get("/_vuka/i/nope.js"); code != 404 {
		t.Errorf("a chunk not built: %d", code)
	}
}

// IslandsFS without the build's manifest.json names the problem at the
// app's build.
func TestIslandsFSWithoutManifest(t *testing.T) {
	app, err := New(Pages(boardFS), IslandsFS(fstest.MapFS{"i/x.js": {Data: []byte("x")}}), IslandSources(islandSources(t)))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Board{})
	err = app.Ready(context.Background())
	if err == nil || !strings.Contains(err.Error(), "manifest.json") {
		t.Fatalf("Ready: %v", err)
	}
}

// Islands and IslandsFS together is a wiring error.
func TestIslandsAndIslandsFSConflict(t *testing.T) {
	_, err := New(Pages(boardFS), Islands("islands"), IslandsFS(builtIslandsFS()), IslandSources(islandSources(t)))
	if err == nil || !strings.Contains(err.Error(), "pass one") {
		t.Fatalf("New: %v", err)
	}
}

// Under Dev an embedded islands FS is immutable, so the app says once
// that islands don't live-reload; pages still serve (and hot-swap).
func TestIslandsFSDevWarns(t *testing.T) {
	var buf bytes.Buffer
	app, err := New(Pages(boardFS), IslandsFS(builtIslandsFS()), IslandSources(islandSources(t)), Dev(), Log(log.New(&buf, "", 0)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&Board{})
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "islands don't live-reload") {
		t.Fatalf("no immutable-FS note:\n%s", buf.String())
	}
}

// Dir beside Pages: the directory serves while it exists (Dev watches
// it), and the FS serves where no tree is on disk — one wiring for
// development and the production embed.
func TestPagesPrefersDiskFallsBackToFS(t *testing.T) {
	embedded := fstest.MapFS{
		"counter.vuka.html": {Data: []byte(`<main><p class="count embedded">{Count}</p><button onClick={Add(1)}>add</button></main>`)},
	}
	serve := func(t *testing.T, dir string, opts ...Option) string {
		t.Helper()
		app, err := New(append([]Option{Dir(dir), Pages(embedded), Provide(&CounterStore{})}, opts...)...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { app.Close(context.Background()) })
		mux := http.NewServeMux()
		mux.Handle("/counter", app.Page(&Counter{}))
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		res, err := http.Get(srv.URL + "/counter")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("GET /counter: %d\n%s", res.StatusCode, b)
		}
		return string(b)
	}

	t.Run("disk wins when it exists", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "counter.vuka.html"),
			[]byte(`<main><p class="count disk">{Count}</p><button onClick={Add(1)}>add</button></main>`), 0o644); err != nil {
			t.Fatal(err)
		}
		if page := serve(t, dir, Dev()); !strings.Contains(page, "disk") || strings.Contains(page, "embedded") {
			t.Fatalf("the disk tree doesn't serve:\n%s", page)
		}
	})
	t.Run("the FS serves when the directory is missing", func(t *testing.T) {
		var buf bytes.Buffer
		dir := filepath.Join(t.TempDir(), "not-checked-out")
		if page := serve(t, dir, Dev(), Log(log.New(&buf, "", 0))); !strings.Contains(page, "embedded") {
			t.Fatalf("the embedded FS doesn't serve:\n%s", page)
		}
		if !strings.Contains(buf.String(), "markup reloads are off") {
			t.Fatalf("no fallback note:\n%s", buf.String())
		}
	})
	t.Run("without Dev the same rule holds", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "not-checked-out")
		if page := serve(t, dir); !strings.Contains(page, "embedded") {
			t.Fatalf("the embedded FS doesn't serve:\n%s", page)
		}
	})
}

// Dev with Dir alone (no Pages fallback) keeps its old contract: a
// missing directory is the build's error.
func TestDirAloneStillRequiresTheDirectory(t *testing.T) {
	app, err := New(Dir(filepath.Join(t.TempDir(), "nope")), Provide(&CounterStore{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Ready(context.Background()); err == nil {
		t.Fatal("Ready: no error for a missing pages directory")
	}
}
