package vukalaravel

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// stream is a page's event stream, read by hand.
type evStream struct {
	id     string
	events chan string
}

func openEvents(t *testing.T, client *http.Client, base, token string) *evStream {
	t.Helper()
	res, err := client.Get(base + "/_vuka/live?transport=sse&t=" + token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	s := &evStream{events: make(chan string, 32)}
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(nil, 4<<20)
		first := true
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := strings.TrimPrefix(line, "data: ")
			if first {
				first = false
				var m struct{ ID string }
				json.Unmarshal([]byte(data), &m)
				ready <- m.ID
				continue
			}
			s.events <- data
		}
	}()
	select {
	case s.id = <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream sent no ready")
	}
	return s
}

func (s *evStream) next(t *testing.T) string {
	t.Helper()
	select {
	case e := <-s.events:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event on the stream")
	}
	return ""
}

func post(t *testing.T, client *http.Client, url, token, eventFor string, body any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(b))
	if token != "" {
		req.Header.Set("X-CSRF-TOKEN", token)
	}
	if eventFor != "" {
		req.Header.Set("Vk-Event", eventFor)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res.StatusCode
}

// An event is a request on the page's own route: its middleware runs on every
// one, the framework's CSRF check guards it, the handler sees the request's
// context, and the patch comes down the event stream.
func TestEventsAreRequestsThroughTheFrameworksRouter(t *testing.T) {
	app, _, counted := newCountedApp(t)
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	client, _, page := signedIn(t, srv)
	token, csrf := tokenOf(t, page), csrfOf(t, page)
	target := attrOf(t, page, `class="probe"`, "data-vk-on-click")
	if !strings.Contains(page, `data-vk-events="http"`) {
		t.Fatalf("the page doesn't say its events go over HTTP:\n%s", page)
	}

	s := openEvents(t, client, srv.URL, token)
	if st := post(t, client, srv.URL+"/_vuka/live?c="+s.id, csrf, "", map[string]any{"type": "join", "ref": 1, "v": 1}); st != 204 {
		t.Fatalf("join: %d", st)
	}
	if e := s.next(t); !strings.Contains(e, `"render"`) {
		t.Fatalf("join reply: %s", e)
	}
	ev := map[string]any{"type": "event", "ref": 2, "target": target, "event": "click"}
	before := counted.n.Load() // the page's GET
	if st := post(t, client, srv.URL+"/board", "", s.id, ev); st != 419 {
		t.Fatalf("an event without the framework's token: %d, want 419", st)
	}
	if counted.n.Load() != before {
		t.Fatalf("the route's middleware ran on an event the CSRF check refused")
	}
	if st := post(t, client, srv.URL+"/board", csrf, s.id, ev); st != 204 {
		t.Fatalf("the event: %d", st)
	}
	if counted.n.Load() != before+1 {
		t.Fatalf("the route's middleware didn't see the event: %d hits", counted.n.Load())
	}
	got := s.next(t)
	if !strings.Contains(got, "live:a keyboard") || !strings.Contains(got, "live:ada") {
		t.Fatalf("the event's patch: %s", got)
	}
}

// A page signed out since its join refuses the event at the framework's
// middleware (the visitor changed), where the socket's would run as the
// user it joined as.
func TestEventAfterSignOutIsRefused(t *testing.T) {
	app, _, _ := newCountedApp(t)
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	client, _, page := signedIn(t, srv)
	token, csrf := tokenOf(t, page), csrfOf(t, page)
	target := attrOf(t, page, `class="probe"`, "data-vk-on-click")
	s := openEvents(t, client, srv.URL, token)
	post(t, client, srv.URL+"/_vuka/live?c="+s.id, csrf, "", map[string]any{"type": "join", "ref": 1, "v": 1})
	s.next(t)

	// another tab signs out: the session id changes under this page
	other := &http.Client{Jar: client.Jar}
	if st := post(t, other, srv.URL+"/logout", csrf, "", nil); st != 200 && st != 302 {
		t.Fatalf("logout: %d", st)
	}
	st := post(t, client, srv.URL+"/board", csrf, s.id, map[string]any{"type": "event", "ref": 2, "target": target, "event": "click"})
	if st == 204 {
		t.Fatalf("an event from a signed-out session ran")
	}
}
