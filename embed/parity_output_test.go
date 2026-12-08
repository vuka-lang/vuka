package vuka

import (
	"context"
	"regexp"
	"strconv"
	"testing"
	"time"

	ui "github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/host"
)

// The numbers in the parity benchmarks are lower for embed in places (a cell
// change, a broadcast, a table's heap). These tests are what says that is
// saved work and not missing work: for the same page and the same events, the
// page's HTML and every patch are the bytes full vuka's are, joined fresh,
// after the kept instance was dropped for idleness, and after the page slept
// and woke. The only difference allowed is a handler's name in an event
// attribute (c1:0 against c1:Retitle), which the browser sends back as it
// finds it.

var eventAttr = regexp.MustCompile(`data-vk-on-[a-z]+=\\?"[^"\\]*\\?"`)

func shape(b []byte) string { return eventAttr.ReplaceAllString(string(b), "") }

func shapeOf(t *testing.T, s *live.Session) string {
	t.Helper()
	return shape([]byte(s.HTML())) // as last rendered: reading it changes nothing
}

// idleEmbedded is the embedded pages with a kept instance that lasts 20ms.
func idleEmbedded(t *testing.T) *embedded {
	t.Helper()
	app, err := New(Pages(parityFS), KeepInstances(20*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&ParityCounter{}, Route("/counter"))
	app.Page(&ParityTable{}, Route("/table"))
	app.Page(&ParityFeed{}, Route("/feed"))
	app.Page(&ParityNav{}, Route("/nav"))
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

// phases are what happens to the page between two events.
var phases = []string{"hot", "idle", "wake"}

// nap waits for the kept instances to expire, once for the sessions waiting
// together.
func nap(phase string) {
	if phase != "hot" {
		time.Sleep(60 * time.Millisecond)
	}
}

// between is a page between two events: a woken page is the one the first
// slept, its socket joined again.
func between(t *testing.T, phase string, s *live.Session) *live.Session {
	t.Helper()
	if phase == "wake" {
		h, err := s.Hibernate()
		if err != nil {
			t.Fatalf("hibernate: %v", err)
		}
		if s, err = live.Wake(h, nil, nil); err != nil {
			t.Fatalf("wake: %v", err)
		}
		s.HandleJSON(joinMsg(2))
	}
	return s
}

func TestParityOutputIdentical(t *testing.T) {
	noVerify(t)
	e := idleEmbedded(t)
	_, table := parityPages(t)
	counter, _ := parityPages(t)
	cases := []struct {
		name        string
		full, embed parityPage
		events      []func(i int) (f, e string)
	}{
		{"counter", counter["full"], e.page("/counter", nil, nil), []func(int) (string, string){
			func(int) (string, string) {
				return `{"type":"event","target":"c1:0","event":"click"}`, `{"type":"event","target":"c1:Inc","event":"click"}`
			}}},
		{"table", table["full-guarded"], e.page("/table", nil, nil), []func(int) (string, string){
			func(int) (string, string) {
				return `{"type":"event","target":"c1:0","event":"click"}`, `{"type":"event","target":"c1:Retitle","event":"click"}`
			},
			func(i int) (string, string) {
				r := strconv.Itoa(i * 37 % parityRows)
				return `{"type":"event","target":"c1:` + r + `:0","event":"click"}`, `{"type":"event","target":"c1:Bump:` + r + `","event":"click"}`
			}}},
	}
	for _, c := range cases {
		for _, phase := range phases {
			t.Run(c.name+"/"+phase, func(t *testing.T) {
				f, em := c.full.join(t), c.embed.join(t)
				if shapeOf(t, f) != shapeOf(t, em) {
					t.Fatal("the joined page differs")
				}
				for i := 0; i < 8; i++ {
					for k, ev := range c.events {
						if i > 0 || k > 0 {
							nap(phase)
							em = between(t, phase, em)
						}
						fm, emsg := ev(i)
						fo, eo := f.HandleJSON([]byte(fm)), em.HandleJSON([]byte(emsg))
						if shape(fo) != shape(eo) {
							t.Fatalf("round %d event %d patch:\nfull  %s\nembed %s", i, k, fo, eo)
						}
						if shapeOf(t, f) != shapeOf(t, em) {
							t.Fatalf("round %d event %d: the pages differ", i, k)
						}
					}
				}
			})
		}
	}
}

// A page whose state the engine holds once for every page that shows it: an
// event on one leaves the others, and their patches, as full vuka's are.
func TestParityTableSharedStateKeepsPagesApart(t *testing.T) {
	noVerify(t)
	e := idleEmbedded(t)
	_, table := parityPages(t)
	fa, fb := table["full-guarded"].join(t), table["full-guarded"].join(t)
	ea, eb := e.page("/table", nil, nil).join(t), e.page("/table", nil, nil).join(t)
	for i := 0; i < 5; i++ {
		r := strconv.Itoa(i * 37 % parityRows)
		fo := fa.HandleJSON([]byte(`{"type":"event","target":"c1:` + r + `:0","event":"click"}`))
		eo := ea.HandleJSON([]byte(`{"type":"event","target":"c1:Bump:` + r + `","event":"click"}`))
		if shape(fo) != shape(eo) {
			t.Fatalf("a: %s vs %s", fo, eo)
		}
		if shapeOf(t, fb) != shapeOf(t, eb) {
			t.Fatalf("round %d: an event on one page changed the other", i)
		}
	}
	if shapeOf(t, fa) != shapeOf(t, ea) {
		t.Fatal("pages differ")
	}
	// the second page's own first event patches what full vuka's does
	fo := fb.HandleJSON([]byte(`{"type":"event","target":"c1:0","event":"click"}`))
	eo := eb.HandleJSON([]byte(`{"type":"event","target":"c1:Retitle","event":"click"}`))
	if shape(fo) != shape(eo) || shapeOf(t, fb) != shapeOf(t, eb) {
		t.Fatalf("b: %s vs %s", fo, eo)
	}
}

// One broadcast to 100 joined sessions of a 100-row page: every session's
// patch is the bytes full vuka's is, and so is its page, hot, after idling
// and after sleeping.
func TestParityBroadcastIdentical(t *testing.T) {
	noVerify(t)
	for _, phase := range phases {
		t.Run(phase, func(t *testing.T) {
			e := idleEmbedded(t)
			const k = 100
			full := make([]*live.Session, k)
			emb := make([]*live.Session, k)
			for i := range full {
				full[i] = fullPage(func(context.Context) ui.Node {
					return ui.Component("b#1", nil, &fullTable{N: 100, Sub: true})
				}, nil, nil).join(t)
				emb[i] = e.page("/feed", nil, nil).join(t)
				t.Cleanup(full[i].Close)
			}
			for n := 0; n < 4; n++ {
				if n > 0 {
					nap(phase)
				}
				msg := ParityTick{I: n * 37 % 100}
				for i := range full {
					if n > 0 {
						emb[i] = between(t, phase, emb[i])
					}
					fp, err := full[i].InfoBatch([]live.Delivery{{Topic: "tick", Msg: msg}})
					if err != nil {
						t.Fatal(err)
					}
					ep, err := emb[i].InfoBatch([]live.Delivery{{Topic: "tick", Msg: msg}})
					if err != nil {
						t.Fatal(err)
					}
					fb, eb := live.Marshal(live.PatchMessage(0, fp)), live.Marshal(live.PatchMessage(0, ep))
					if shape(fb) != shape(eb) {
						t.Fatalf("tick %d session %d:\nfull  %s\nembed %s", n, i, fb, eb)
					}
					if i%25 == 0 && shapeOf(t, full[i]) != shapeOf(t, emb[i]) {
						t.Fatalf("tick %d session %d: the pages differ", n, i)
					}
				}
			}
		})
	}
}
