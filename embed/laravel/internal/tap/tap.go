// Package tap copies what a response writer is sent, for a test that has to
// read a stream the framework's in-process client holds until it ends.
package tap

import (
	"net/http"
	"sync"
	"testing"
)

// Header names the tap a request asks for.
const Header = "Vuka-Tap"

var taps sync.Map // key → *Tap

// Tap is a stream's bytes as they are written.
type Tap struct {
	mu   sync.Mutex
	buf  []byte
	more chan struct{}
}

// New opens a tap and the key a request names it by.
func New(key string) *Tap {
	t := &Tap{more: make(chan struct{}, 1)}
	taps.Store(key, t)
	return t
}

// Close forgets the tap.
func Close(key string) { taps.Delete(key) }

// Take returns what was written since the last Take, waiting until there is
// something or done is closed.
func (t *Tap) Take(done <-chan struct{}) []byte {
	for {
		t.mu.Lock()
		if len(t.buf) > 0 {
			b := t.buf
			t.buf = nil
			t.mu.Unlock()
			return b
		}
		t.mu.Unlock()
		select {
		case <-t.more:
		case <-done:
			return nil
		}
	}
}

func (t *Tap) write(p []byte) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	t.mu.Unlock()
	select {
	case t.more <- struct{}{}:
	default:
	}
}

// Wrap is w, or in a test binary, when the request names an open tap, w
// with every write copied to it.
func Wrap(w http.ResponseWriter, r *http.Request) http.ResponseWriter {
	if !testing.Testing() {
		return w
	}
	key := r.Header.Get(Header)
	if key == "" {
		return w
	}
	t, ok := taps.Load(key)
	if !ok {
		return w
	}
	return &tee{ResponseWriter: w, tap: t.(*Tap)}
}

type tee struct {
	http.ResponseWriter
	tap *Tap
}

func (t *tee) Write(p []byte) (int, error) {
	n, err := t.ResponseWriter.Write(p)
	t.tap.write(p[:n])
	return n, err
}

func (t *tee) Flush() {
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (t *tee) Unwrap() http.ResponseWriter { return t.ResponseWriter }
