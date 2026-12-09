package vuka

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/ui/v2/uigen"
)

// The nodes W2 brought to the component language read state the engine keeps
// by version: a loop over a whole number, a slot's content, an action prop.
// These pages change that state and compare every patch with full vuka's, so a
// node the deps analysis leaves out of a field it reads would show here as a
// patch missing a change.

// full vuka's side.

type fullCount struct {
	ui.Live
	n, step uigen.Assign[int]
}

func (c *fullCount) Inc()  { c.n.Update(func(n int) int { return n + 1 }) }
func (c *fullCount) Tick() { c.step.Update(func(n int) int { return n + 1 }) }

func (c *fullCount) Render() ui.Node {
	n, step := c.n.Get(), c.step.Get()
	items := ui.Guard(0x636f756e74, func() []ui.Node {
		var out []ui.Node
		for i := range n + 1 {
			out = append(out, ui.HTML(`<li>{i}</li>`, i))
		}
		return out
	}, c.n.Version())
	return ui.HTML(`<main><ul>{items}</ul><p>{step}</p><button onClick={c.Inc}>+</button><button onClick={c.Tick}>s</button></main>`, items, step, c.Inc, c.Tick)
}

func (c *fullCount) LiveSchema(l *ui.LiveSchema) {}

// the embedded side.

type ParityCount struct {
	Component
	Count int
	Step  int
}

func (c *ParityCount) Inc(ctx context.Context) error  { c.Count++; return nil }
func (c *ParityCount) Tick(ctx context.Context) error { c.Step++; return nil }

var parityDepsFS = fstest.MapFS{
	"paritycount.vuka.html": {Data: []byte(`<main><ul>
for i := range Count + 1 {
<li>{i}</li>
}
</ul><p>{Step}</p><button onClick={Inc()}>+</button><button onClick={Tick()}>s</button></main>`)},
}

func depsEmbedded(t *testing.T) *embedded {
	t.Helper()
	app, err := New(Pages(parityDepsFS))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&ParityCount{}, Route("/count"))
	b, err := app.ready(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m, err := host.DecodeManifest(b.manifest)
	if err != nil {
		t.Fatal(err)
	}
	ha, err := host.NewApp(m, b.br)
	if err != nil {
		t.Fatal(err)
	}
	return &embedded{app: ha, br: b.br}
}

// A loop over Count + 1 keeps its frame while Step changes, and renders again
// when Count does: the patches are full vuka's, byte for byte, hot, after the
// kept instance idled, and after the page slept and woke.
func TestParityCountLoopIdentical(t *testing.T) {
	noVerify(t)
	e := depsEmbedded(t)
	full := fullPage(func(context.Context) ui.Node { return ui.Component("b#1", nil, &fullCount{}) }, nil, nil)
	emb := e.page("/count", nil, nil)
	events := []struct{ f, e string }{
		{`{"type":"event","target":"c1:1","event":"click"}`, `{"type":"event","target":"c1:Tick","event":"click"}`},
		{`{"type":"event","target":"c1:0","event":"click"}`, `{"type":"event","target":"c1:Inc","event":"click"}`},
		{`{"type":"event","target":"c1:1","event":"click"}`, `{"type":"event","target":"c1:Tick","event":"click"}`},
		{`{"type":"event","target":"c1:0","event":"click"}`, `{"type":"event","target":"c1:Inc","event":"click"}`},
		{`{"type":"event","target":"c1:0","event":"click"}`, `{"type":"event","target":"c1:Inc","event":"click"}`},
	}
	f, em := full.join(t), emb.join(t)
	if shapeOf(t, f) != shapeOf(t, em) {
		t.Fatalf("the joined page differs:\nfull  %s\nembed %s", f.HTML(), em.HTML())
	}
	for round := 0; round < 3; round++ {
		for k, ev := range events {
			fo, eo := f.HandleJSON([]byte(ev.f)), em.HandleJSON([]byte(ev.e))
			if shape(fo) != shape(eo) {
				t.Fatalf("round %d event %d patch:\nfull  %s\nembed %s", round, k, fo, eo)
			}
			if shapeOf(t, f) != shapeOf(t, em) {
				t.Fatalf("round %d event %d: the pages differ:\nfull  %s\nembed %s", round, k, f.HTML(), em.HTML())
			}
		}
	}
	if want := "<li>" + strconv.Itoa(3*3) + "</li>"; !strings.Contains(shapeOf(t, em), want) {
		t.Fatalf("the loop didn't follow Count: %s", em.HTML())
	}
}

// The engine's own check: every kept node of the count page, rendered again,
// is the bytes it kept (VUKA_LIVE_VERIFY).
func TestParityCountLoopVerified(t *testing.T) {
	old := live.Verify
	live.Verify = true
	t.Cleanup(func() { live.Verify = old })
	e := depsEmbedded(t)
	s := e.page("/count", nil, nil).join(t)
	for i := 0; i < 6; i++ {
		for _, ev := range []string{`{"type":"event","target":"c1:Tick","event":"click"}`, `{"type":"event","target":"c1:Inc","event":"click"}`} {
			out := s.HandleJSON([]byte(ev))
			if len(out) > 16 && string(out[:16]) == `{"type":"error",` {
				t.Fatalf("event %d: %s", i, out)
			}
		}
	}
}

// A slot's content and an action prop, under a branch: the panel's title, its
// content and the action the tile forwards each read a field of the page.

type PdPanel struct {
	Component
	Title    string
	Children Node
}

type PdTile struct {
	Component
	Label   string
	OnClick Action
}

type ParitySlots struct {
	Component
	Open  bool
	Title string
	Note  string
	Step  int
	Picks int
}

func (p *ParitySlots) Toggle(ctx context.Context) error  { p.Open = !p.Open; return nil }
func (p *ParitySlots) Retitle(ctx context.Context) error { p.Title += "!"; return nil }
func (p *ParitySlots) Renote(ctx context.Context) error  { p.Note += "+"; return nil }
func (p *ParitySlots) Tick(ctx context.Context) error    { p.Step++; return nil }
func (p *ParitySlots) Pick(ctx context.Context, s string) error {
	p.Picks += len(s)
	return nil
}

var paritySlotsFS = fstest.MapFS{
	"components/pd-panel.vuka.html": {Data: []byte(`<section><h2>{Title}</h2>{children}</section>`)},
	"components/pd-tile.vuka.html":  {Data: []byte(`<button onClick={OnClick}>{Label}</button>`)},
	"parityslots.vuka.html": {Data: []byte(`<main><components.PdPanel title={Title}>
if Open {
<b>{Note}</b>
}
<components.PdTile label={Title} onClick={Pick(Note)}/></components.PdPanel><p>{Step} {Picks}</p><button onClick={Toggle()}>t</button><button onClick={Retitle()}>r</button><button onClick={Renote()}>n</button><button onClick={Tick()}>s</button></main>`)},
}

type fullSlots struct {
	ui.Live
	open        uigen.Assign[bool]
	title, note uigen.Assign[string]
	step, picks uigen.Assign[int]
}

func (p *fullSlots) Toggle()  { p.open.Update(func(b bool) bool { return !b }) }
func (p *fullSlots) Retitle() { p.title.Update(func(s string) string { return s + "!" }) }
func (p *fullSlots) Renote()  { p.note.Update(func(s string) string { return s + "+" }) }
func (p *fullSlots) Tick()    { p.step.Update(func(n int) int { return n + 1 }) }
func (p *fullSlots) Pick(s string) {
	p.picks.Update(func(n int) int { return n + len(s) })
}

func (p *fullSlots) Render() ui.Node {
	title, note := p.title.Get(), p.note.Get()
	var open []ui.Node
	if p.open.Get() {
		open = []ui.Node{ui.HTML(`<b>{note}</b>`, note)}
	}
	pick := func() { p.Pick(note) }
	tile := ui.HTML(`<button onClick={pick}>{title}</button>`, pick, title)
	children := []ui.Node{ui.HTML(`{open}{tile}`, open, tile)}
	panel := ui.HTML(`<section><h2>{title}</h2>{children}</section>`, title, children)
	return ui.HTML(`<main>{panel}<p>{step} {picks}</p><button onClick={p.Toggle}>t</button><button onClick={p.Retitle}>r</button><button onClick={p.Renote}>n</button><button onClick={p.Tick}>s</button></main>`,
		panel, p.step.Get(), p.picks.Get(), p.Toggle, p.Retitle, p.Renote, p.Tick)
}

func (p *fullSlots) LiveSchema(l *ui.LiveSchema) {}

func slotsEmbedded(t *testing.T) *embedded {
	t.Helper()
	app, err := New(Pages(paritySlotsFS), Components(&PdPanel{}, &PdTile{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&ParitySlots{}, Route("/slots"))
	b, err := app.ready(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m, err := host.DecodeManifest(b.manifest)
	if err != nil {
		t.Fatal(err)
	}
	ha, err := host.NewApp(m, b.br)
	if err != nil {
		t.Fatal(err)
	}
	return &embedded{app: ha, br: b.br}
}

func TestParitySlotsAndActsIdentical(t *testing.T) {
	for _, verify := range []bool{false, true} {
		t.Run("verify="+strconv.FormatBool(verify), func(t *testing.T) {
			old := live.Verify
			live.Verify = verify
			t.Cleanup(func() { live.Verify = old })
			e := slotsEmbedded(t)
			f := fullPage(func(context.Context) ui.Node { return ui.Component("b#1", nil, &fullSlots{}) }, nil, nil).join(t)
			em := e.page("/slots", nil, nil).join(t)
			if shapeOf(t, f) != shapeOf(t, em) {
				t.Fatalf("the joined page differs:\nfull  %s\nembed %s", f.HTML(), em.HTML())
			}
			fullT := func(i int) string { return `{"type":"event","target":"c1:` + strconv.Itoa(i) + `","event":"click"}` }
			embT := func(m string) string { return `{"type":"event","target":"c1:` + m + `","event":"click"}` }
			steps := []struct{ f, e string }{
				{fullT(4), embT("Tick")}, {fullT(1), embT("Toggle")}, {fullT(4), embT("Tick")},
				{fullT(2), embT("Retitle")}, {fullT(4), embT("Tick")}, {fullT(3), embT("Renote")},
				{fullT(4), embT("Tick")}, {fullT(1), embT("Toggle")}, {fullT(2), embT("Retitle")},
				{fullT(1), embT("Toggle")}, {fullT(3), embT("Renote")},
			}
			var p struct{ note string } // the page's Note, followed
			for round := 0; round < 2; round++ {
				for k, st := range steps {
					if st.e == embT("Renote") {
						p.note += "+"
					}
					fo, eo := f.HandleJSON([]byte(st.f)), em.HandleJSON([]byte(st.e))
					// a new Note changes the action's arguments, which the
					// embedded page writes in its event attribute and full
					// vuka keeps on the server: that patch differs there alone
					if st.e != embT("Renote") && shape(fo) != shape(eo) {
						t.Fatalf("round %d step %d patch:\nfull  %s\nembed %s", round, k, fo, eo)
					}
					if shapeOf(t, f) != shapeOf(t, em) {
						t.Fatalf("round %d step %d: the pages differ:\nfull  %s\nembed %s", round, k, f.HTML(), em.HTML())
					}
					if want := `c1:Pick:&#34;` + p.note + `&#34;`; !strings.Contains(em.HTML(), want) {
						t.Fatalf("round %d step %d: the tile's action isn't the one for Note %q: %s", round, k, p.note, em.HTML())
					}
				}
			}
		})
	}
}
