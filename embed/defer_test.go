package embed

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
)

// Dash defers its totals: the page paints at once, and LoadStats fills
// them in when it finishes.
type Dash struct {
	Page
	Clicks int
	Total  int       `defer:"stats"`
	Names  []string  `defer:"stats"`
	Gate   *DashGate `vuka:"-"`
}

type DashGate struct {
	release chan struct{}
	err     error
}

func (b *Dash) LoadStats(ctx context.Context, gate *DashGate) error {
	select {
	case <-gate.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	if gate.err != nil {
		return gate.err
	}
	b.Total, b.Names = 42, []string{"ada", "grace"}
	return nil
}

func (b *Dash) Bump(ctx context.Context) error { b.Clicks++; return nil }

var dashFS = fstest.MapFS{
	"dash.vuka.html": {Data: []byte(`<main>
  <ui.Await key="stats">
    <slot:pending><p class="wait">Loading stats</p></slot:pending>
    <slot:error let={err}><p class="failed">{err}</p></slot:error>
    <p class="total">{Total}</p>
    for _, n := range Names { <li class="name">{n}</li> }
  </ui.Await>
  <button class="bump" onClick={Bump()}>bump</button>
  <p class="clicks">{Clicks}</p>
</main>`)},
}

func dashServer(t *testing.T, gate *DashGate, opts ...Option) *httptest.Server {
	t.Helper()
	app, err := New(append([]Option{Pages(dashFS), Provide(gate)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	mux := http.NewServeMux()
	mux.Handle("/dash", app.Page(&Dash{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func getPage(t *testing.T, url string) string {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("GET %s: %d\n%s", url, res.StatusCode, b)
	}
	return string(b)
}

func joinLive(t *testing.T, ctx context.Context, srv *httptest.Server, page string) *websocket.Conn {
	t.Helper()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, page), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	return ws
}

// readUntil reads frames until one contains want, returning it.
func readUntil(t *testing.T, ctx context.Context, ws *websocket.Conn, want string) string {
	t.Helper()
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for %q: %v", want, err)
		}
		if s := html.UnescapeString(string(b)); strings.Contains(s, want) {
			return s
		}
	}
}

func TestDeferredGroupPaintsFallbackThenFillsIn(t *testing.T) {
	gate := &DashGate{release: make(chan struct{})}
	srv := dashServer(t, gate)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	page := getPage(t, srv.URL+"/dash")
	if !strings.Contains(page, `class="wait"`) || strings.Contains(page, "42") || strings.Contains(page, `class="total"`) {
		t.Fatalf("the first paint shows the fallback, not the load:\n%s", page)
	}
	ws := joinLive(t, ctx, srv, page)
	close(gate.release)
	filled := readUntil(t, ctx, ws, "ada")
	if !strings.Contains(filled, "42") || !strings.Contains(filled, "grace") {
		t.Fatalf("the part's content never arrived: %s", filled)
	}

	// the loaded part is the page's state: an event keeps it
	target := attrOf(t, page, `class="bump"`, "data-vk-on-click")
	send(t, ctx, ws, map[string]any{"type": "event", "ref": 2, "target": target, "event": "click"})
	got := readUntil(t, ctx, ws, "1")
	if strings.Contains(got, "Loading stats") || strings.Contains(got, "stats are down") {
		t.Fatalf("the event dropped the loaded part: %s", got)
	}
}

func TestDeferredGroupErrorShowsInThePart(t *testing.T) {
	gate := &DashGate{release: make(chan struct{}), err: errors.New("stats are down")}
	srv := dashServer(t, gate)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	page := getPage(t, srv.URL+"/dash")
	ws := joinLive(t, ctx, srv, page)
	close(gate.release)
	got := readUntil(t, ctx, ws, "stats are down")
	if strings.Contains(got, "42") {
		t.Fatalf("a failed load shows no data: %s", got)
	}
}

func TestDeferredGroupLoaderIsNoEvent(t *testing.T) {
	app, err := New(Pages(dashFS), Provide(&DashGate{}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Dash{})
	s, err := schemaOf(&Dash{}, &depSet{types: map[reflect.Type]reflect.Value{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.events["LoadStats"]; ok || s.groups["stats"] == nil || s.groups["stats"].loader == nil {
		t.Fatalf("LoadStats is the group's loader, never an event: events %v groups %v", eventNames(s), s.groups)
	}
	if !strings.Contains(strings.Join(eventNames(s), ","), "Bump") {
		t.Fatalf("Bump stays an event: %v", eventNames(s))
	}
}

type NoLoader struct {
	Page
	Total int `defer:"stats"`
}

type BadWhen struct {
	Page
	Total int `defer:"stats,later"`
}

type ArgLoader struct {
	Page
	Total int `defer:"stats"`
}

func (a *ArgLoader) LoadStats(ctx context.Context, n int) error { return nil }

type MixedWhen struct {
	Page
	A int `defer:"stats"`
	B int `defer:"stats,visible"`
}

func (m *MixedWhen) LoadStats(ctx context.Context) error { return nil }

type SignalDefer struct {
	Page
	N Url[int] `defer:"stats"`
}

func TestDeferredGroupDeclarationErrors(t *testing.T) {
	for _, c := range []struct {
		page any
		want string
	}{
		{&NoLoader{}, "no LoadStats"},
		{&BadWhen{}, "`visible`"},
		{&ArgLoader{}, "no arguments"},
		{&MixedWhen{}, "join for one field"},
		{&SignalDefer{}, "only a plain state field"},
	} {
		_, err := schemaOf(c.page, &depSet{types: map[reflect.Type]reflect.Value{}})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%T: want an error naming %q, got %v", c.page, c.want, err)
		}
	}
}

func TestDeferredGroupManifest(t *testing.T) {
	app, err := New(Pages(dashFS), Provide(&DashGate{}))
	if err != nil {
		t.Fatal(err)
	}
	app.Page(&Dash{})
	mb, err := app.Manifest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mb), `"deferred":{"stats":{"fields":["Total","Names"]}}`) {
		t.Fatalf("the manifest declares the group:\n%s", mb)
	}
}

type SeenDash struct {
	Page
	Total int `defer:"stats,visible"`
}

func (s *SeenDash) LoadStats(ctx context.Context) error { s.Total = 1; return nil }

func TestDeferredGroupWhenSeen(t *testing.T) {
	s, err := schemaOf(&SeenDash{}, &depSet{types: map[reflect.Type]reflect.Value{}})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(deferredOf(s)); string(got) != `{"stats":{"fields":["Total"],"when":"visible"}}` {
		t.Fatalf("a visible group loads once its fallback is seen: %s", got)
	}
}

// In a browser the fallback paints while the load runs, and the part fills
// in through the live runtime once it finishes.
func TestDeferredGroupInABrowser(t *testing.T) {
	gate := &DashGate{release: make(chan struct{})}
	srv := dashServer(t, gate)
	tb := launchChrome(t).open(t)
	tb.goTo(srv.URL + "/dash")
	tb.wait(`document.querySelector(".wait") && !document.querySelector(".total")`)
	tb.wait(`window.__sockets.length > 0 || document.readyState == "complete"`)
	if got := tb.str(`document.querySelector(".wait").textContent`); got != "Loading stats" {
		t.Fatalf("the fallback: %q", got)
	}
	close(gate.release)
	tb.wait(`document.querySelector(".total") && document.querySelector(".total").textContent == "42"`)
	tb.wait(`!document.querySelector(".wait") && document.querySelectorAll(".name").length == 2`)
	tb.eval(`document.querySelector(".bump").click()`)
	tb.wait(`document.querySelector(".clicks").textContent == "1" && document.querySelector(".total").textContent == "42"`)
}
