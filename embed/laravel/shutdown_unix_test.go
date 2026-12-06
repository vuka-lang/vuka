//go:build unix

package vukalaravel

import (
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
