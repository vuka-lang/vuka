package vuka

import (
	"reflect"
	"sync/atomic"
	"time"
	"unsafe"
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
	s   *pageSchema
	p   unsafe.Pointer // the *T
	fp0 *uint64        // the first of each state field's fingerprints after the call, by position in s.fields (len(s.fields) of them; a slice header would be 16 bytes more per page)
	rev uint64
	at  uint32 // when it was left, in milliseconds of the clock (nowMs; compared modulo 2^32)

	flags atomic.Uint32 // flagBusy, flagReuse
}

const (
	flagBusy  = 1 // a call has it: another takes none (the engine serialises a page's calls; this is for the one that doesn't)
	flagReuse = 2 // the call under way returns its map to the pool
)

func (e *cachedInst) reuse() bool { return e.flags.Load()&flagReuse != 0 }
func (e *cachedInst) setReuse(on bool) {
	if on {
		e.flags.Or(flagReuse)
	} else {
		e.flags.And(^uint32(flagReuse))
	}
}

// fp is each state field's fingerprint after the call.
func (e *cachedInst) fp() []uint64 {
	if e.fp0 == nil {
		return nil
	}
	return unsafe.Slice(e.fp0, len(e.s.fields))
}

// setFP keeps fp, which has one fingerprint per field of the schema.
func (e *cachedInst) setFP(fp []uint64) {
	if len(fp) == 0 {
		e.fp0 = nil
		return
	}
	e.fp0 = &fp[0]
}

// pv is the instance, a *T.
func (e *cachedInst) pv() reflect.Value { return reflect.NewAt(e.s.typ, e.p) }

// instCache is the policy for the instances kept: the engine holds each on its
// page's own record (host.Revision.Kept), so there is no table, and an
// instance idle for longer than idle is not taken (the engine lets go of it
// when its session trims or sleeps).
type instCache struct {
	idle uint32 // milliseconds
}

func newInstCache(idle time.Duration) *instCache {
	if idle <= 0 {
		return nil
	}
	return &instCache{idle: uint32(max(idle.Milliseconds(), 1))}
}

// take returns the instance the engine sent back when it is the schema's,
// the state it was left in is rev (any, for rev 0), it is not idle for too
// long and no other call has it. keep gives it back.
func (c *instCache) take(kept any, s *pageSchema, rev uint64) *cachedInst {
	if c == nil {
		return nil
	}
	e, _ := kept.(*cachedInst)
	if e == nil || e.s != s || rev != 0 && e.rev != rev || nowMs()-e.at >= c.idle {
		return nil
	}
	for {
		f := e.flags.Load()
		if f&flagBusy != 0 {
			return nil
		}
		if e.flags.CompareAndSwap(f, f|flagBusy) {
			return e
		}
	}
}

var epoch = time.Now()

// nowMs is a monotonic clock in milliseconds, modulo 2^32.
func nowMs() uint32 { return uint32(time.Since(epoch) / time.Millisecond) }
