package vukalaravel

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func signedIn(t *testing.T, srv *httptest.Server) (*http.Client, *cookiejar.Jar, string) {
	t.Helper()
	return signedInAs(t, srv, "/login-as")
}

func signedInAs(t *testing.T, srv *httptest.Server, login string) (*http.Client, *cookiejar.Jar, string) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	if _, err := client.Get(srv.URL + login); err != nil {
		t.Fatal(err)
	}
	res, err := client.Get(srv.URL + "/board")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /board: %d\n%s", res.StatusCode, page)
	}
	return client, jar, string(page)
}

func csrfOf(t *testing.T, page string) string {
	t.Helper()
	i := strings.Index(page, `data-vk-csrf="`)
	if i < 0 {
		t.Fatalf("the page carries no CSRF token:\n%s", page)
	}
	rest := page[i+len(`data-vk-csrf="`):]
	return rest[:strings.Index(rest, `"`)]
}

// There is one session and one token: the engine sets no cookie of its
// own, and the page carries the framework's token.
func TestTheFrameworksSessionIsTheEngines(t *testing.T) {
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()
	_, jar, page := signedIn(t, srv)
	for _, c := range jar.Cookies(mustURL(t, srv.URL)) {
		if c.Name == "vk_visitor" || c.Name == "vk_csrf" {
			t.Errorf("the engine set its own cookie %s", c.Name)
		}
	}
	if csrfOf(t, page) == "" {
		t.Fatal("empty token")
	}
}

// The runtime's POSTs pass the framework's ValidateCSRFToken with the
// framework's token and are refused without it (419), where before the
// engine's own token never matched.
func TestRuntimePostsCarryTheFrameworksToken(t *testing.T) {
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()
	client, _, page := signedIn(t, srv)
	token := tokenOf(t, page)

	res, err := client.Get(srv.URL + "/_vuka/live?transport=sse&t=" + token)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var id string
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "data: {") && strings.Contains(sc.Text(), `"id"`) {
			var m struct{ ID string }
			json.Unmarshal([]byte(strings.TrimPrefix(sc.Text(), "data: ")), &m)
			id = m.ID
			break
		}
	}
	if id == "" {
		t.Fatal("the stream sent no ready")
	}
	post := func(token string) int {
		req, _ := http.NewRequest("POST", srv.URL+"/_vuka/live?c="+id, strings.NewReader(`{"type":"join","ref":1,"v":2}`))
		if token != "" {
			req.Header.Set("X-CSRF-TOKEN", token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if got := post(""); got != 419 {
		t.Fatalf("a POST without the token: %d, want 419", got)
	}
	if got := post(csrfOf(t, page)); got != http.StatusNoContent {
		t.Fatalf("a POST with the framework's token: %d, want 204", got)
	}
}

// auth.Logout destroys the session; the live pages it held close at once.
func TestLogoutClosesTheLivePage(t *testing.T) {
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()
	client, jar, page := signedIn(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	hdr := http.Header{}
	for _, c := range jar.Cookies(mustURL(t, srv.URL)) {
		hdr.Add("Cookie", c.Name+"="+c.Value)
	}
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+tokenOf(t, page), &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["error"] != nil {
		t.Fatalf("join: %v", m)
	}

	req, _ := http.NewRequest("POST", srv.URL+"/logout", nil)
	req.Header.Set("X-CSRF-TOKEN", csrfOf(t, page))
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if _, _, err := ws.Read(ctx); websocket.CloseStatus(err) != 4001 {
		t.Fatalf("the page stayed live after the sign-out: %v", err)
	}
}

func readAll(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
