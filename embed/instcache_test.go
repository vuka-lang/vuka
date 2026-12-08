package vuka

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vuka-lang/ui/v2/live/host"
)

type CacheProbe struct {
	Component
	Title int
	Rows  []ParityCell
	Fail  bool
}

func (c *CacheProbe) Mount(ctx context.Context) error {
	c.Rows = make([]ParityCell, 50)
	return nil
}

func (c *CacheProbe) Retitle(ctx context.Context) error { c.Title++; return nil }

func (c *CacheProbe) Bump(ctx context.Context, i int) error { c.Rows[i].V++; return nil }

func (c *CacheProbe) Boom(ctx context.Context) error {
	c.Title = 99
	return errors.New("boom")
}

func cacheBridge(t *testing.T, opts ...Option) *bridge {
	t.Helper()
	src := `<div><h1>{Title}</h1>
for _, r := range Rows {
<p>{r.V}</p>
}
<button onClick={Retitle()}>t</button><button onClick={Boom()}>b</button></div>`
	app, err := New(append([]Option{Pages(fstest.MapFS{"cacheprobe.vuka.html": {Data: []byte(src)}})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&CacheProbe{}, Route("/p"))
	b, err := app.ready(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return b.br
}

func TestInstanceCacheDelta(t *testing.T) {
	br := cacheBridge(t)
	ctx := context.Background()
	m, err := br.Mount(ctx, host.MountRequest{Component: "embed.CacheProbe", Session: "s1"})
	if err != nil || m.Rev == 0 || !m.Owned || m.Kept == nil {
		t.Fatalf("mount keeps the instance it made: %+v %v", m, err)
	}
	// the first call finds it: only what changed comes back
	first, err := br.Event(ctx, host.EventRequest{Component: "embed.CacheProbe", Session: "s1", State: m.State, Event: "Retitle", Revision: host.Revision{Rev: m.Rev, Kept: m.Kept}})
	if err != nil || first.Rev == 0 || len(first.Changed) != 1 {
		t.Fatalf("first: %+v %v", first, err)
	}
	m.State, m.Rev, m.Kept = map[string]any{"Title": float64(1), "Rows": m.State["Rows"], "Fail": false}, first.Rev, first.Kept
	// the revision it gave: only what changed comes back
	r, err := br.Event(ctx, host.EventRequest{Component: "embed.CacheProbe", Session: "s1", State: m.State, Event: "Retitle", Revision: host.Revision{Rev: m.Rev, Kept: m.Kept}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Changed) != 1 || r.Changed[0] != "Title" || len(r.State) != 1 || r.State["Title"] != float64(2) || r.Rev <= m.Rev {
		t.Fatalf("delta: %+v", r)
	}
	// a handler changing a list's element: that field comes back
	r2, err := br.Event(ctx, host.EventRequest{Component: "embed.CacheProbe", Session: "s1", State: nil, Event: "Bump", Args: []any{float64(3)}, Revision: host.Revision{Rev: r.Rev, Kept: r.Kept}})
	if err != nil || len(r2.Changed) != 1 || r2.Changed[0] != "Rows" {
		t.Fatalf("bump: %+v %v", r2, err)
	}
	// a revision it didn't give: the state sent is read, and all of it returns
	st := map[string]any{"Title": float64(7), "Rows": []any{}, "Fail": false}
	r3, err := br.Event(ctx, host.EventRequest{Component: "embed.CacheProbe", Session: "s1", State: st, Event: "Retitle", Revision: host.Revision{Rev: 12345, Kept: r2.Kept}})
	if err != nil || r3.Changed != nil || r3.State["Title"] != float64(8) {
		t.Fatalf("miss: %+v %v", r3, err)
	}
	// the engine wrote a field since: the host reads that one again
	st = map[string]any{"Title": float64(40), "Rows": []any{}, "Fail": false}
	r4, err := br.Event(ctx, host.EventRequest{Component: "embed.CacheProbe", Session: "s1", State: st, Event: "Retitle", Revision: host.Revision{Rev: r3.Rev, Kept: r3.Kept, Wrote: []string{"Title"}}})
	if err != nil || len(r4.Changed) != 1 || r4.State["Title"] != float64(41) {
		t.Fatalf("wrote: %+v %v", r4, err)
	}
}

// A call that fails leaves no instance for the engine to send back: the next
// call reads the engine's state, where Title is still 0.
func TestInstanceCacheDroppedByAnError(t *testing.T) {
	br := cacheBridge(t)
	ctx := context.Background()
	m, _ := br.Mount(ctx, host.MountRequest{Component: "embed.CacheProbe", Session: "s2"})
	res, err := br.Event(ctx, host.EventRequest{Component: "embed.CacheProbe", Session: "s2", State: m.State, Event: "Boom", Revision: host.Revision{Rev: m.Rev, Kept: m.Kept}})
	if err == nil || res.Kept != nil {
		t.Fatal("a failed call keeps an instance")
	}
	// even sent back, the half-changed instance is in use by no one but is not trusted:
	// the engine drops it (h.kept = nil), so the request carries none
	r, err := br.Event(ctx, host.EventRequest{Component: "embed.CacheProbe", Session: "s2", State: m.State, Event: "Retitle", Revision: host.Revision{Rev: m.Rev}})
	if err != nil || r.State["Title"] != float64(1) {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestInstanceCacheIdle(t *testing.T) {
	br := cacheBridge(t, KeepInstances(30*time.Millisecond))
	m, _ := br.Mount(context.Background(), host.MountRequest{Component: "embed.CacheProbe", Session: "s3"})
	if m.Kept == nil {
		t.Fatal("not kept")
	}
	time.Sleep(60 * time.Millisecond)
	r, err := br.Event(context.Background(), host.EventRequest{Component: "embed.CacheProbe", Session: "s3", State: m.State, Event: "Retitle", Revision: host.Revision{Rev: m.Rev, Kept: m.Kept}})
	if err != nil || r.Changed != nil {
		t.Fatalf("an idle instance is used: %+v %v", r, err)
	}
}
