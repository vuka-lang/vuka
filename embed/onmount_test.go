package embed

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

type headed struct {
	Page
	N int
}

type headedHead struct{ Title string }

func (h *headed) Head() headedHead { return headedHead{Title: "Headed"} }

func (h *headed) Add(ctx context.Context) error { h.N++; return nil }

type titleKey struct{}

// OnMount sees each mounted page on the request's own context, and a
// Head method is read by it, never taken for an event.
func TestOnMountReadsTheMountedPage(t *testing.T) {
	var (
		mu     sync.Mutex
		titles []string
	)
	fsys := fstest.MapFS{"headed.vuka.html": {Data: []byte(`<main><p>{N}</p><button onClick={Add()}>add</button></main>`)}}
	app, err := New(Pages(fsys), OnMount(func(ctx context.Context, page any) {
		h, ok := page.(interface{ Head() headedHead })
		if !ok {
			t.Errorf("OnMount got %T", page)
			return
		}
		mu.Lock()
		titles = append(titles, h.Head().Title+"@"+ctx.Value(titleKey{}).(string))
		mu.Unlock()
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	page := app.Page(&headed{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), titleKey{}, "request")))
	}))
	t.Cleanup(srv.Close)
	res, err := http.Get(srv.URL + "/headed")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "<p>0</p>") {
		t.Fatalf("%d: %s", res.StatusCode, body)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(titles) != 1 || titles[0] != "Headed@request" {
		t.Fatalf("OnMount calls: %q", titles)
	}
}
