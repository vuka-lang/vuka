package vuka

import (
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vuka-lang/ui/v2/live/host"
)

// The instance a call ran on is kept for the next call of its page, as a
// full vuka page's struct is: the engine holds the page's state as JSON
// between calls, and a bridge that built the struct from it every time (and
// read it all back) paid for the state's size in each event. A call that
// finds its page's instance takes it, the engine telling it the state is the
// one the last call returned (host.Revision), and answers with what changed
// (the fields whose fingerprint moved), where a miss reads the state sent.
//
// An instance idle for a while is dropped (KeepInstances): a page nobody
// is clicking holds the engine's state alone, which the engine shares among
// pages that have the same; the page's next event reads it again. Whatever
// ends a call but well (an error, a refused submit) drops the instance too,
// since the handler may have changed it half way.

// revSeq numbers the states hosts return: no two calls of the process
// share one, so a state passed on to another page (a broadcast's result)
// is never taken for the one an instance was left in.
var revSeq atomic.Uint64

// defaultKeep is how long an idle instance is kept.
const defaultKeep = 30 * time.Second

type cachedInst struct {
	session string
	s       *pageSchema
	pv      reflect.Value // *T
	fp      []uint64      // each state field's fingerprint after the call, by position in s.fields
	rev     uint64
	at      time.Time

	// kept for the page's next call to reuse, as the call's recordings and result
	cs  callState
	res host.StateResult
}

type instCache struct {
	idle time.Duration
	mu   sync.Mutex
	m    map[string]*cachedInst
	t    *time.Timer
	done bool
}

func newInstCache(idle time.Duration) *instCache {
	if idle <= 0 {
		return nil
	}
	return &instCache{idle: idle, m: map[string]*cachedInst{}}
}

// take removes and returns the session's instance when it is the schema's
// and the state it was left in is rev (any, for rev 0).
func (c *instCache) take(session string, s *pageSchema, rev uint64) *cachedInst {
	if c == nil || session == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.m[session]
	if e == nil || e.s != s || rev != 0 && e.rev != rev {
		return nil
	}
	delete(c.m, session)
	return e
}

// put keeps e for the session's next call.
func (c *instCache) put(e *cachedInst) {
	if c == nil || e.session == "" {
		return
	}
	e.at = time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return
	}
	c.m[e.session] = e
	if c.t == nil {
		c.t = time.AfterFunc(c.idle, c.sweep)
	}
}

func (c *instCache) drop(session string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.m, session)
	c.mu.Unlock()
}

// sweep drops the instances idle for longer than the cache keeps them, and
// comes again while there are any.
func (c *instCache) sweep() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, e := range c.m {
		if now.Sub(e.at) >= c.idle {
			delete(c.m, k)
		}
	}
	c.t = nil
	if len(c.m) > 0 && !c.done {
		c.t = time.AfterFunc(c.idle, c.sweep)
	}
}

func (c *instCache) close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.done = true
	if c.t != nil {
		c.t.Stop()
		c.t = nil
	}
	clear(c.m)
}

// size is the instances kept.
func (c *instCache) size() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}
