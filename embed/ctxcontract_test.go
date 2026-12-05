package embed

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
)

// The ctx contract: whatever the embedding app's middleware put on the
// request context reaches a page's Mount over HTTP unchanged, and reaches
// its EVENTS over the live socket too — the engine derives a live
// session's context from the socket-upgrade request's values, with the
// socket's own lifetime.

type tenantKey struct{}

type Tenant struct {
	Page
	AtMount string
	AtEvent string
}

func (p *Tenant) Mount(ctx context.Context) error {
	p.AtMount, _ = ctx.Value(tenantKey{}).(string)
	return nil
}

func (p *Tenant) Probe(ctx context.Context) error {
	p.AtEvent, _ = ctx.Value(tenantKey{}).(string)
	return nil
}

func TestCtxValuesReachMountAndLiveEvents(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"tenant.vuka.html": {Data: []byte(
		`<main><p class="m">{AtMount}</p><p class="e">{AtEvent}</p><button class="probe" onClick={Probe()}>go</button></main>`,
	)}}))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/tenant", app.Page(&Tenant{}))
	mux.Handle("/_vuka/", app.Runtime())
	// the app's own middleware enriches the request context, as a host
	// framework's chain does
	withTenant := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tenantKey{}, "acme")))
	})
	srv := httptest.NewServer(withTenant)
	defer srv.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res, err := client.Get(srv.URL + "/tenant")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(page), `>acme<`) {
		t.Fatalf("Mount doesn't see the middleware's value:\n%s", page)
	}
	// the live phase: the socket upgrade goes through the same middleware;
	// its context's values carry to every event
	token := joinInfo(t, string(page))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+token, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["error"] != nil {
		t.Fatalf("join: %v", m)
	}
	target := attrOf(t, string(page), `class="probe"`, "data-vk-on-click")
	send(t, ctx, ws, map[string]any{"type": "event", "ref": 2, "target": target, "event": "click"})
	saw := false
	for i := 0; i < 6 && !saw; i++ {
		b, _ := json.Marshal(read(t, ctx, ws))
		saw = strings.Contains(string(b), "acme")
	}
	if !saw {
		t.Fatal("the event's context doesn't carry the upgrade request's values")
	}
}
