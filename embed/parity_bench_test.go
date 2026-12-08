package vuka

import (
	"bytes"
	"context"
	"html"
	"regexp"
	"runtime"
	"strconv"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/ui/v2/uigen"
)

// The parity harness: the same pages as a full vuka app compiles them (ui
// components, tracked state, ui.Guard) and as an embedded page, both
// driven through live.Session.HandleJSON over protocol v2, so the socket
// and HTTP cost is on neither side. The embedded side is the real build:
// the manifest the engine reads, the reflective bridge answering it.
//
//	go test -run '^$' -bench Parity -count 10 ./embed | benchstat -
//
// Compare each row's ratio, not its absolute time. The patch bytes are
// deterministic and TestParityPatchBytes holds them equal; the render CPU,
// the join and the memory per session are what the benchmarks track toward
// the bar of docs/design/host-parity.md: every row within 10% of full
// vuka, the title change within 2x of the guarded case.

const parityRows = 1000

// full vuka's side, written as the compiler writes a .vuka.html file.

type fullCounter struct {
	ui.Live
	n uigen.Assign[int]
}

func (c *fullCounter) Inc() { c.n.Update(func(n int) int { return n + 1 }) }

func (c *fullCounter) Render() ui.Node {
	return ui.HTML(`<main><p>{c.n.Get()}</p><button onClick={c.Inc}>+</button></main>`, c.n.Get(), c.Inc)
}

func (c *fullCounter) LiveSchema(l *ui.LiveSchema) {}

// fullTable is a table with a title above it: a click on the title changes
// it alone, a click on a row's button the row's cell. Guarded, it is how
// the compiler writes a loop that reads only tracked state.
type fullTable struct {
	ui.Live
	N         int
	Unguarded bool
	title     uigen.Assign[int]
	cells     uigen.Assign[[]int]
}

func (t *fullTable) mount(ctx context.Context) error {
	t.cells.Set(make([]int, t.N))
	return nil
}

func (t *fullTable) Title() { t.title.Set(t.title.Get() + 1) }

func (t *fullTable) Bump(i int) {
	t.cells.Update(func(cells []int) []int { cells[i]++; return cells })
}

func (t *fullTable) rows() []ui.Node {
	var items []ui.Node
	for i, v := range t.cells.Get() {
		items = append(items, ui.HTML(`
<tr key={i}>
  <td>row {i}</td>
  <td class="n">{v}</td>
  <td><button onClick={func() { t.Bump(i) }}>+</button></td>
</tr>`, i, v, func() { t.Bump(i) }))
	}
	return items
}

func (t *fullTable) Render() ui.Node {
	var items any
	if t.Unguarded {
		items = t.rows()
	} else {
		items = ui.Guard(0x70617269747974, t.rows, t.cells.Version())
	}
	return ui.HTML(`<div><h1 onClick={t.Title}>Table {t.title.Get()}</h1><table>{items}</table></div>`, t.Title, t.title.Get(), items)
}

func (t *fullTable) LiveSchema(l *ui.LiveSchema) { l.Mount(t.mount) }

// fullState is a counter beside a browser state its method reads: the state
// is synced, so the browser's dirty writes ride each event.
type fullState struct {
	ui.Live
	q   ui.State[string]
	got uigen.Assign[int]
}

func init() { uigen.SyncFields[fullState]("q") }

func (c *fullState) Submit() { c.got.Update(func(n int) int { return n + len(c.q.Get()) }) }

func (c *fullState) Render() ui.Node {
	return ui.HTML(`<main><b class="q">{q}</b><p>{got}</p><button onClick={c.Submit}>go</button></main>`, ui.BindExpr(c.q.Get(), `{"$":0}`, c.q), c.got.Get(), c.Submit)
}

func (c *fullState) LiveSchema(l *ui.LiveSchema) {}

// the embedded side: the same pages as structs and markup.

type ParityCounter struct {
	Component
	Count int
}

func (c *ParityCounter) Inc(ctx context.Context) error { c.Count++; return nil }

type ParityState struct {
	Component
	q   State[string]
	Got int
}

func (p *ParityState) Submit(ctx context.Context) error { p.Got += len(p.q.Get()); return nil }

type ParityCell struct{ I, V int }

type ParityTable struct {
	Component
	Title int
	Cells []ParityCell
}

func (t *ParityTable) Mount(ctx context.Context) error {
	t.Cells = make([]ParityCell, parityRows)
	for i := range t.Cells {
		t.Cells[i].I = i
	}
	return nil
}

func (t *ParityTable) Retitle(ctx context.Context) error { t.Title++; return nil }

func (t *ParityTable) Bump(ctx context.Context, i int) error { t.Cells[i].V++; return nil }

var parityFS = fstest.MapFS{
	"paritycounter.vuka.html": {Data: []byte(`<main><p>{Count}</p><button onClick={Inc()}>+</button></main>`)},
	"paritystate.vuka.html":   {Data: []byte(`<main><b class="q">{q}</b><p>{Got}</p><button onClick={Submit()}>go</button></main>`)},
	"paritytable.vuka.html": {Data: []byte(`<div><h1 onClick={Retitle()}>Table {Title}</h1><table>
for _, c := range Cells {
<tr key={c.I}>
  <td>row {c.I}</td>
  <td class="n">{c.V}</td>
  <td><button onClick={Bump(c.I)}>+</button></td>
</tr>
}
</table></div>`)},
}

// embedded builds the embedded pages once, as an app serves them: the
// engine's host app over the bridge.
type embedded struct {
	app *host.App
	br  *bridge
}

func newEmbedded(tb testing.TB) *embedded {
	tb.Helper()
	app, err := New(Pages(parityFS))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&ParityCounter{}, Route("/counter"))
	app.Page(&ParityTable{}, Route("/table"))
	app.Page(&ParityState{}, Route("/state"))
	b, err := app.ready(context.Background())
	if err != nil {
		tb.Fatal(err)
	}
	m, err := host.DecodeManifest(b.manifest)
	if err != nil {
		tb.Fatal(err)
	}
	ha, err := host.NewApp(m, b.br)
	if err != nil {
		tb.Fatal(err)
	}
	return &embedded{app: ha, br: b.br}
}

// parityPage is one page on one side: how to join it and which messages
// click it.
type parityPage struct {
	join  func(tb testing.TB) *live.Session
	title func(i int) string // the event message of a click on the title (counter: the button)
	cell  func(i int) string // a click on row i's button
}

func joinMsg(v int) []byte { return []byte(`{"type":"join","v":` + strconv.Itoa(v) + `}`) }

func fullPage(page func(context.Context) ui.Node, title, cell func(int) string) parityPage {
	return parityPage{
		join: func(tb testing.TB) *live.Session {
			s := live.NewSession(context.Background(), page)
			if out := s.HandleJSON(joinMsg(2)); len(out) < 20 {
				tb.Fatalf("join: %s", out)
			}
			return s
		},
		title: title,
		cell:  cell,
	}
}

func (e *embedded) page(route string, title, cell func(int) string) parityPage {
	return parityPage{
		join: func(tb testing.TB) *live.Session {
			s, err := e.app.NewSession(context.Background(), route)
			if err != nil {
				tb.Fatal(err)
			}
			if out := s.HandleJSON(joinMsg(2)); len(out) < 20 {
				tb.Fatalf("join: %s", out)
			}
			return s
		},
		title: title,
		cell:  cell,
	}
}

func cellOf(i int) string { return "c1:" + strconv.Itoa(i*37%parityRows) + ":0" }

// pages are the cases by name, for both sides.
func parityPages(tb testing.TB) (counter, table map[string]parityPage) {
	e := newEmbedded(tb)
	inc := func(int) string { return `{"type":"event","target":"c1:0","event":"click"}` }
	counter = map[string]parityPage{
		"full": fullPage(func(context.Context) ui.Node { return ui.Component("b#1", nil, &fullCounter{}) }, inc, inc),
		"embed": e.page("/counter",
			func(int) string { return `{"type":"event","target":"c1:Inc","event":"click"}` },
			func(int) string { return `{"type":"event","target":"c1:Inc","event":"click"}` }),
	}
	fullTitle := func(int) string { return `{"type":"event","target":"c1:0","event":"click"}` }
	fullCell := func(i int) string { return `{"type":"event","target":"` + cellOf(i) + `","event":"click"}` }
	mk := func(unguarded bool) parityPage {
		return fullPage(func(context.Context) ui.Node {
			return ui.Component("b#1", nil, &fullTable{N: parityRows, Unguarded: unguarded})
		}, fullTitle, fullCell)
	}
	table = map[string]parityPage{
		"full-guarded":   mk(false),
		"full-unguarded": mk(true),
		"embed": e.page("/table",
			func(int) string { return `{"type":"event","target":"c1:Retitle","event":"click"}` },
			func(i int) string {
				return `{"type":"event","target":"c1:Bump","event":"click","args":[` + strconv.Itoa(i*37%parityRows) + `]}`
			}),
	}
	return counter, table
}

// stateKey is the key the browser knows a state of the page by, found in
// its first render.
func stateKey(tb testing.TB, join func(testing.TB) *live.Session) string {
	tb.Helper()
	s := join(tb)
	m := regexp.MustCompile(`c1:[A-Za-z0-9]+:1`).FindString(html.UnescapeString(s.HTML()))
	if m == "" {
		tb.Fatalf("no state key in %s", s.HTML())
	}
	return m
}

// stateClick is a click on the page's button carrying the state's dirty
// write number i+1: the browser wrote it since the last event.
func stateClick(target, key string) func(int) string {
	return func(i int) string {
		return `{"type":"event","target":"` + target + `","event":"click","states":{"` + key + `":{"v":"` + strconv.Itoa(1000+i%9000) + `","n":` + strconv.Itoa(i+1) + `}}}`
	}
}

// parityState are the pages with a synced browser state and a method reading
// it, for both sides.
func parityState(tb testing.TB) map[string]parityPage {
	e := newEmbedded(tb)
	full := fullPage(func(context.Context) ui.Node { return ui.Component("b#1", nil, &fullState{}) }, nil, nil)
	emb := e.page("/state", nil, nil)
	fk, ek := stateKey(tb, full.join), stateKey(tb, emb.join)
	full.title, emb.title = stateClick("c1:0", fk), stateClick("c1:Submit", ek)
	return map[string]parityPage{"full": full, "embed": emb}
}

func noVerify(tb testing.TB) {
	tb.Helper()
	old := live.Verify
	live.Verify = false
	tb.Cleanup(func() { live.Verify = old })
}

func click(tb testing.TB, s *live.Session, msg string) int {
	out := s.HandleJSON([]byte(msg))
	if len(out) > 16 && string(out[:16]) == `{"type":"error",` {
		tb.Fatalf("event %s: %s", msg, out)
	}
	return len(out)
}

func benchClicks(b *testing.B, p parityPage, which func(parityPage) func(int) string) {
	noVerify(b)
	s := p.join(b)
	msg := which(p)
	bytes := 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		bytes += click(b, s, msg(i))
	}
	b.ReportMetric(float64(bytes)/float64(b.N), "B/patch")
}

func titleOf(p parityPage) func(int) string    { return p.title }
func cellOfPage(p parityPage) func(int) string { return p.cell }

// A click on a counter's button: a handler, one value patched.
func BenchmarkParityCounter(b *testing.B) {
	counter, _ := parityPages(b)
	for _, impl := range []string{"full", "embed"} {
		b.Run(impl, func(b *testing.B) { benchClicks(b, counter[impl], titleOf) })
	}
}

// A click on a button whose method reads a browser state the browser wrote
// since the last event: the state rides the event, the method reads it, one
// value is patched.
func BenchmarkParityState(b *testing.B) {
	pages := parityState(b)
	for _, impl := range []string{"full", "embed"} {
		b.Run(impl, func(b *testing.B) { benchClicks(b, pages[impl], titleOf) })
	}
}

// A 1000-row table under a title: the title changing (full vuka's guarded
// loop keeps its frame; the unguarded one, and today's embed, render every
// row again), or one cell.
func BenchmarkParityTable(b *testing.B) {
	_, table := parityPages(b)
	for _, what := range []struct {
		name  string
		which func(parityPage) func(int) string
	}{{"title", titleOf}, {"cell", cellOfPage}} {
		for _, impl := range []string{"full-guarded", "full-unguarded", "embed"} {
			b.Run(what.name+"/"+impl, func(b *testing.B) { benchClicks(b, table[impl], what.which) })
		}
	}
}

// The first live render of the 1000-row page: time, allocations, and the
// bytes sent.
func BenchmarkParityJoin(b *testing.B) {
	_, table := parityPages(b)
	for _, impl := range []string{"full-guarded", "embed"} {
		b.Run(impl, func(b *testing.B) {
			noVerify(b)
			p := table[impl]
			var out int
			b.ReportAllocs()
			for b.Loop() {
				s := p.join(b)
				if out == 0 {
					out = len(s.HandleJSON(joinMsg(2)))
				}
			}
			b.ReportMetric(float64(out), "B/join")
		})
	}
}

// The heap a joined session holds between events.
func BenchmarkParityHeap(b *testing.B) {
	counter, table := parityPages(b)
	state := parityState(b)
	for _, c := range []struct {
		name string
		page parityPage
	}{
		{"counter/full", counter["full"]}, {"counter/embed", counter["embed"]},
		{"state/full", state["full"]}, {"state/embed", state["embed"]},
		{"table/full", table["full-guarded"]}, {"table/embed", table["embed"]},
	} {
		b.Run(c.name, func(b *testing.B) {
			noVerify(b)
			const n = 50
			var per float64
			for b.Loop() {
				runtime.GC()
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				ss := make([]*live.Session, n)
				for i := range ss {
					ss[i] = c.page.join(b)
				}
				runtime.GC()
				runtime.ReadMemStats(&after)
				per = float64(after.HeapAlloc-before.HeapAlloc) / n
				runtime.KeepAlive(ss)
			}
			b.ReportMetric(per, "B/session")
		})
	}
}

// The bridge alone: one event answered by the reflective host, the page's
// state hydrated into its struct and read back, for a counter and for the
// 1000-row state. It is what embedded pays that a compiled page doesn't.
func BenchmarkParityBridge(b *testing.B) {
	e := newEmbedded(b)
	ctx := context.Background()
	for _, c := range []struct{ name, component, event string }{
		{"counter", "embed.ParityCounter", "Inc"},
		{"table", "embed.ParityTable", "Retitle"},
	} {
		b.Run(c.name, func(b *testing.B) {
			m, err := e.br.Mount(ctx, host.MountRequest{Component: c.component, Session: "s"})
			if err != nil {
				b.Fatal(err)
			}
			state := m.State
			b.ReportAllocs()
			for b.Loop() {
				r, err := e.br.Event(ctx, host.EventRequest{Component: c.component, Session: "s", State: state, Event: c.event})
				if err != nil {
					b.Fatal(err)
				}
				state = r.State
			}
		})
	}
}

// Every embedded click patches the same bytes a full vuka one does: the
// diff is the engine's own. Time, memory and the join are what differ.
func TestParityPatchBytes(t *testing.T) {
	noVerify(t)
	counter, table := parityPages(t)
	// what a state's reference names differently on the two sides: its
	// version (a counter of the process, its digits whatever the tests
	// before it made them), its key (its field's on the embedded side, its
	// declaration's site on the full one) and, in development, its name
	version := regexp.MustCompile(`&#34;ver&#34;:[0-9]+|c1:[A-Za-z0-9]+:1|&#34;n&#34;:&#34;[A-Za-z0-9_.]+&#34;,`)
	size := func(p parityPage, which func(parityPage) func(int) string, n int) int {
		s := p.join(t)
		var last int
		for i := 0; i < n; i++ {
			out := s.HandleJSON([]byte(which(p)(i)))
			if bytes.HasPrefix(out, []byte(`{"type":"error",`)) {
				t.Fatalf("event: %s", out)
			}
			last = len(version.ReplaceAll(out, nil))
		}
		return last
	}
	state := parityState(t)
	for _, c := range []struct {
		name        string
		full, embed parityPage
		which       func(parityPage) func(int) string
	}{
		{"state", state["full"], state["embed"], titleOf},
		{"counter", counter["full"], counter["embed"], titleOf},
		{"title", table["full-guarded"], table["embed"], titleOf},
		{"cell", table["full-guarded"], table["embed"], cellOfPage},
	} {
		f, e := size(c.full, c.which, 3), size(c.embed, c.which, 3)
		if f != e {
			t.Errorf("%s: a full vuka click patches %d bytes, an embedded one %d", c.name, f, e)
		}
	}
}
