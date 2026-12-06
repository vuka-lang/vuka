package vukalaravel

import (
	"bufio"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// openStream loads the live page and opens its event-stream fallback
// transport (livesse) — the long-lived GET an ordinary proxy-shy runtime
// holds — returning the response once its ready event arrived, so the
// connection is admitted and pinned.
func openStream(t *testing.T, srv *httptest.Server) *http.Response {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res, err := client.Get(srv.URL + "/board")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /board: %d\n%s", res.StatusCode, page)
	}
	token := tokenOf(t, string(page))

	req, _ := http.NewRequest("GET", srv.URL+"/_vuka/live?transport=sse&t="+token, nil)
	req.Header.Set("Accept", "text/event-stream")
	stream, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if stream.StatusCode != 200 {
		b, _ := io.ReadAll(stream.Body)
		stream.Body.Close()
		t.Fatalf("the stream: %d\n%s", stream.StatusCode, b)
	}
	ready := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(stream.Body)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "event: ready") {
				ready <- nil
				return
			}
		}
		ready <- io.EOF
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("the stream ended before ready: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no ready event on the stream")
	}
	return stream
}

// ended reports when reading the stream to its end finished — how long the
// request stayed in flight, which is what a host server's graceful
// Shutdown waits for.
func ended(stream *http.Response) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		io.Copy(io.Discard, stream.Body)
		stream.Body.Close()
		close(done)
	}()
	return done
}

// A live page on the event-stream fallback holds an HTTP request in flight
// for as long as it lives. The host framework's graceful shutdown waits for
// every request in flight, so closing the package must end the stream —
// otherwise the host's shutdown stalls for its whole timeout, and a dev
// loop restarting the binary races the old process for the port.
func TestCloseEndsLiveStream(t *testing.T) {
	app, pkg := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()

	stream := openStream(t, srv)
	done := ended(stream)

	closed := make(chan error, 1)
	go func() { closed <- pkg.Close(t.Context()) }()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the live stream was still in flight 3s after Close: a host server's graceful shutdown would stall on it")
	}
	select {
	case err := <-closed:
		if err != nil {
			t.Errorf("Close: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close didn't return")
	}
}
