package vuka

import (
	"context"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2/live/host"
)

type Cart struct {
	Item    string // a prop
	Total   int    `json:"total"`
	count   int    `default:"3"`
	label   string
	lines   []string
	seen    map[string]int
	at      struct{ X, Y int }
	scratch func() `vuka:"-"`
	note    string `vuka:"-"`
	mu      sync.Mutex
	Component
	svc *CartSvc
}

type CartSvc struct{ Bonus int }

func (c *Cart) Mount(ctx context.Context) error {
	c.label = "mounted:" + c.Item
	return nil
}

func (c *Cart) Add(ctx context.Context, n int) error {
	c.count += n + c.svc.Bonus
	c.lines = append(c.lines, c.Item)
	if c.seen == nil {
		c.seen = map[string]int{}
	}
	c.seen[c.Item]++
	c.at.X++
	c.note = "lost"
	return nil
}

func (c *Cart) Peek(ctx context.Context) error {
	c.label = c.note + "|" + c.label
	return nil
}

func cartApp(t *testing.T, fsys fstest.MapFS, protos ...any) (*App, error) {
	t.Helper()
	app, err := New(Pages(fsys), Components(&Cart{}), Provide(&CartSvc{Bonus: 1}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&CompHome{}, Route("/"))
	return app, nil
}

func cartBridge(t *testing.T) *bridge {
	t.Helper()
	fsys := fstest.MapFS{
		"comphome.vuka.html":        {Data: []byte(`<components.Cart item="a"/>`)},
		"components/cart.vuka.html": {Data: []byte("<p>{Item}:{count}:{label}:{len(lines)}</p><button onClick={Add(1)}>add</button>")},
	}
	app, err := cartApp(t, fsys)
	if err != nil {
		t.Fatal(err)
	}
	b, err := app.ready(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return b.br
}

// An unexported field is a live component's own state: the engine holds it
// as JSON between calls, the bridge writes it back into the instance and
// reads it out after, and an injected service is set whatever its name.
func TestUnexportedStateCrossesTheBridge(t *testing.T) {
	br := cartBridge(t)
	ctx := context.Background()
	m, err := br.Mount(ctx, host.MountRequest{Component: "components.Cart", Session: "s1", State: map[string]any{"Item": "a"}})
	if err != nil {
		t.Fatal(err)
	}
	if m.State["count"] != float64(3) || m.State["label"] != "mounted:a" {
		t.Fatalf("mount state: %v", m.State)
	}
	if _, ok := m.State["scratch"]; ok {
		t.Fatalf("a vuka:\"-\" field is no state: %v", m.State)
	}
	state := m.State
	for i := 0; i < 2; i++ {
		r, err := br.Event(ctx, host.EventRequest{Component: "components.Cart", Session: "s1", State: state, Event: "Add", Args: []any{float64(1)}})
		if err != nil {
			t.Fatal(err)
		}
		state = r.State
	}
	if state["count"] != float64(7) {
		t.Fatalf("count after two adds of 1+bonus 1 from 3: %v", state["count"])
	}
	if got := state["lines"]; len(got.([]any)) != 2 {
		t.Fatalf("lines: %v", got)
	}
	if seen := state["seen"].(map[string]any); seen["a"] != float64(2) {
		t.Fatalf("seen: %v", seen)
	}
	if at := state["at"].(map[string]any); at["X"] != float64(2) {
		t.Fatalf("at: %v", at)
	}
	r, err := br.Event(ctx, host.EventRequest{Component: "components.Cart", Session: "s1", State: state, Event: "Peek"})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.State["label"]; got != "|mounted:a" {
		t.Fatalf("a vuka:\"-\" field starts every call from zero: %v", got)
	}
}

func TestUnexportedStateInTheManifest(t *testing.T) {
	fsys := fstest.MapFS{
		"comphome.vuka.html":        {Data: []byte(`<components.Cart item="a"/>`)},
		"components/cart.vuka.html": {Data: []byte("<p>{Item}:{count}</p>")},
	}
	app, _ := cartApp(t, fsys)
	m, err := app.Manifest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"count":{"kind":"int"}`, `"Item":{"kind":"string","prop":true}`, `"lines":{"kind":"any"}`} {
		if !strings.Contains(string(m), want) {
			t.Fatalf("manifest lacks %s:\n%s", want, m)
		}
	}
	if strings.Contains(string(m), `"svc"`) || strings.Contains(string(m), `"scratch"`) || strings.Contains(string(m), `"note"`) {
		t.Fatalf("a service and a vuka:\"-\" field are no state:\n%s", m)
	}
}

type Bad struct {
	Component
	hook func()
}

func (b *Bad) Go(ctx context.Context) error { return nil }

// State has to travel as JSON: a func is refused at the build, with the way out.
func TestUnexportedStateMustBeJSON(t *testing.T) {
	fsys := fstest.MapFS{
		"comphome.vuka.html":       {Data: []byte(`<p>x</p>`)},
		"components/bad.vuka.html": {Data: []byte(`<p>x</p>`)},
	}
	_, err := compApp(t, fsys, &Bad{})
	if err == nil || !strings.Contains(err.Error(), "Bad.hook") || !strings.Contains(err.Error(), `vuka:"-"`) {
		t.Fatalf("a func field: %v", err)
	}
}

type PageWithPrivate struct {
	Component
	Title string
	cache map[string]string
	fn    func()
}

// A page keeps today's rule: its exported fields are state, its unexported
// ones are its own Go and never touched.
func TestPageIgnoresUnexportedFields(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"pagewithprivate.vuka.html": {Data: []byte(`<p>{Title}</p>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	app.Page(&PageWithPrivate{Title: "t"}, Route("/"))
	b, err := app.ready(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s, _ := b.br.schema("embed.PageWithPrivate")
	for _, f := range s.fields {
		if f.name == "cache" || f.name == "fn" {
			t.Fatalf("a page's unexported field %s is state", f.name)
		}
	}
}

// Two instances of one component hold their own state, keyed apart.
func TestUnexportedStateIsPerInstance(t *testing.T) {
	br := cartBridge(t)
	ctx := context.Background()
	a, _ := br.Mount(ctx, host.MountRequest{Component: "components.Cart", Session: "a", State: map[string]any{"Item": "a"}})
	b, _ := br.Mount(ctx, host.MountRequest{Component: "components.Cart", Session: "b", State: map[string]any{"Item": "b"}})
	a2, _ := br.Event(ctx, host.EventRequest{Component: "components.Cart", Session: "a", State: a.State, Event: "Add", Args: []any{float64(5)}})
	if a2.State["count"] != float64(9) || b.State["count"] != float64(3) {
		t.Fatalf("a %v, b %v", a2.State["count"], b.State["count"])
	}
}
