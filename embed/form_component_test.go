package vuka

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/coder/websocket"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type NoteForm struct {
	Title string `validate:"required,max=10"`
}

// Memo is a live component with a form of its own: an unexported field.
type Memo struct {
	Component
	Label string
	note  Form[NoteForm]
	saved string
}

func (m *Memo) Keep(ctx context.Context, f NoteForm) error {
	m.saved = f.Title
	return nil
}

type MemoHome struct{ Component }

var memoFS = fstest.MapFS{
	"memohome.vuka.html":        {Data: []byte(`<main><components.Memo label="m"/></main>`)},
	"components/memo.vuka.html": {Data: []byte(`<section><p class="saved">saved:{saved}</p><ui.Form for={note} onSubmit={Keep}/></section>`)},
}

func TestFormInALiveComponent(t *testing.T) {
	app, err := New(Pages(memoFS), Components(&Memo{}), Dev())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/", app.Page(&MemoHome{}, Route("/")))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c, _ := newJarClient()
	page := get(t, c, srv.URL+"/")
	if !strings.Contains(page, `name="Title"`) || !strings.Contains(page, `class="vk-form"`) {
		t.Fatalf("the component's form isn't rendered:\n%s", page)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, page), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	var joined strings.Builder
	b0, _ := json.Marshal(read(t, ctx, ws))
	joined.Write(b0)
	m := regexp.MustCompile(`data-vk-on-submit=\\"([^\\]+)\\"`).FindStringSubmatch(joined.String())
	if m == nil {
		t.Fatalf("no submit handler: %s", joined.String())
	}
	submit := func(ref int, title string) string {
		send(t, ctx, ws, map[string]any{"type": "event", "ref": ref, "event": "submit", "target": m[1], "form": map[string][]string{"Title": {title}}})
		var out strings.Builder
		for i := 0; i < 6 && !strings.Contains(out.String(), fmt.Sprintf(`"ref":%d`, ref)); i++ {
			b, _ := json.Marshal(read(t, ctx, ws))
			out.Write(b)
		}
		return out.String()
	}
	if got := submit(2, "a title that is too long"); !strings.Contains(got, "Title must be 10 characters or less") {
		t.Fatalf("a failing submit of a component's form: %s", got)
	}
	if got := submit(3, "Hello"); !strings.Contains(got, `"Hello"`) {
		t.Fatalf("a passing submit of a component's form: %s", got)
	}
}

func newJarClient() (*http.Client, error) {
	jar, err := cookiejar.New(nil)
	return &http.Client{Jar: jar}, err
}
