//go:build unix

package vukalaravel

import (
	"context"
	"net"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"
	"time"
)

// The signals the framework's serve command stops on close the engine, so
// the server's Shutdown drains instead of stalling on the live streams until
// its timeout — the process exit stays bounded, and a dev loop's restart
// (interrupt, rebuild, bind) gets the port back at once.
func TestStopSignalEndsLiveStreams(t *testing.T) {
	app, _ := newApp(t)
	srv := httptest.NewServer(app)
	defer srv.Close()

	stream := openStream(t, srv)
	done := ended(stream)

	// what a dev loop's restart sends; the package's watcher consumes it
	// (signal.Notify is active, so the test binary doesn't die)
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-time.After(closeGrace + 3*time.Second):
		t.Fatal("the live stream was still in flight after SIGTERM: the host's graceful shutdown would stall for its whole timeout")
	}
}

// The framework's own serve command, with a joined page open over HTTP
// events (its event stream held, an event already answered), exits at the
// stop signal within about a second, not after its whole shutdown timeout.
func TestServeStopsWithAPageOpen(t *testing.T) {
	app, _, _ := newCountedApp(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	served := make(chan error, 1)
	go func() { served <- app.Serve(context.Background(), addr) }()
	base := "http://" + addr
	for i := 0; ; i++ {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			c.Close()
			break
		}
		if i > 100 {
			t.Fatal("the server never listened")
		}
		time.Sleep(20 * time.Millisecond)
	}

	client, _, page := signedIn(t, &httptest.Server{URL: base})
	token, csrf := tokenOf(t, page), csrfOf(t, page)
	target := attrOf(t, page, `class="probe"`, "data-vk-on-click")
	s := openEvents(t, client, base, token)
	if st := post(t, client, base+"/_vuka/live?c="+s.id, csrf, "", map[string]any{"type": "join", "ref": 1, "v": 1}); st != 204 {
		t.Fatalf("join: %d", st)
	}
	s.next(t)
	if st := post(t, client, base+"/board", csrf, s.id, map[string]any{"type": "event", "ref": 2, "target": target, "event": "click"}); st != 204 {
		t.Fatalf("the event: %d", st)
	}

	start := time.Now()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve was still running 10s after SIGTERM with a page open")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Serve took %s to stop with a page open", d)
	}
}
