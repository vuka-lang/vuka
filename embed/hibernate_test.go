package vuka

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A page put to sleep keeps its state: the count the events before the sleep
// made is there for the events after it, with the host's component never
// mounted a second time.
func TestHibernatedPageKeepsItsState(t *testing.T) {
	app := newCounterApp(t, HibernateAfter(30*time.Millisecond))
	mux := http.NewServeMux()
	mux.Handle("/counter", app.Page(&Counter{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/counter?step=2")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, page), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["type"] == "error" {
		t.Fatalf("join refused: %v", m)
	}
	// the add button's event: a push chain in one markup, a compact handler
	// id (c1:Add:2) in the other
	target, args := addButton(t, page)
	for i, want := range []string{"2", "4", "6"} {
		time.Sleep(200 * time.Millisecond) // long enough to sleep, however slow the machine
		send(t, ctx, ws, map[string]any{"type": "event", "ref": 2 + i, "target": target, "event": "click", "args": args})
		saw := false
		for j := 0; j < 6 && !saw; j++ {
			b, _ := json.Marshal(read(t, ctx, ws))
			saw = strings.Contains(string(b), `"`+want+`"`)
		}
		if !saw {
			t.Fatalf("event %d after a sleep: the count %s never arrived", i, want)
		}
	}
}

func readAll(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String()
		}
	}
}

// addButton is the handler the add button's markup names, and its arguments.
func addButton(t *testing.T, page string) (string, []json.RawMessage) {
	t.Helper()
	i := strings.Index(page, `class="add"`)
	if i < 0 {
		t.Fatalf("no add button in the page:\n%s", page)
	}
	tag := page[strings.LastIndex(page[:i], "<"):]
	tag = tag[:strings.Index(tag, ">")]
	if strings.Contains(tag, `data-vk-js-click="`) {
		ops := attrOf(t, page, `class="add"`, "data-vk-js-click")
		var chain []json.RawMessage
		if err := json.Unmarshal([]byte(html.UnescapeString(ops)), &chain); err != nil {
			t.Fatal(err)
		}
		var push struct {
			H    string            `json:"h"`
			Args []json.RawMessage `json:"args"`
		}
		var op [2]json.RawMessage
		json.Unmarshal(chain[0], &op)
		json.Unmarshal(op[1], &push)
		return push.H, push.Args
	}
	return attrOf(t, page, `class="add"`, "data-vk-on-click"), nil
}
