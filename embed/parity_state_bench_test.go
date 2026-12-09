package vuka

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/vuka/embed/v2/internal/twin"
)

// Browser state, embed against full vuka: the click twins' pages
// (internal/twin, the compiler's own Go, against the same markup embedded)
// driven through live.Session.HandleJSON as the parity harness drives its
// pages. A write the browser keeps costs the server nothing on either side
// (TestClickTwins holds that it sends no frame); what is measured is what a
// browser state costs when it reaches the server:
//
//   - join: the first live render of a page whose 200 rows each follow a
//     state (a class and an attribute bound to it, a write of it);
//   - take: a click on a row's button carrying the state the browser wrote
//     since the last event, read by the method; the rows' bindings carry
//     the state's new version;
//   - save: a click carrying three dirty states, the method reading two and
//     writing one back, which the reply carries.
//
//	go test -run '^$' -bench ParityBrowserState -count 10 ./embed | benchstat -

// twinEmbedded is the twin pages as an embedded app serves them.
func twinEmbedded(tb testing.TB) *embedded {
	tb.Helper()
	fsys := fstest.MapFS{}
	for _, n := range []string{"toggles", "rows"} {
		fsys["twin"+n+".vuka.html"] = &fstest.MapFile{Data: twinMarkup(tb, n)}
	}
	app, err := New(Pages(fsys))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&TwinToggles{}, Route("/toggles"))
	app.Page(&TwinRows{}, Route("/rows"))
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

var stateRef = regexp.MustCompile(`"s":"(c1:[A-Za-z0-9]+:1)"`)

// twinKeys are a joined page's state keys in the order its markup shows
// them first.
func twinKeys(tb testing.TB, s *live.Session) []string {
	tb.Helper()
	var keys []string
	seen := map[string]bool{}
	for _, m := range stateRef.FindAllStringSubmatch(html.UnescapeString(s.HTML()), -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			keys = append(keys, m[1])
		}
	}
	return keys
}

// fullTwin is a full vuka page as web serves one: its node made once per
// session, its instance kept between the session's events.
func fullTwin(page func() ui.Stateful) parityPage {
	return parityPage{join: func(tb testing.TB) *live.Session {
		n := &ui.ComponentNode{Site: "web.Live /", Props: page(), Routed: true}
		ctx := ui.WithPageURL(context.Background(), &url.URL{Path: "/"}, func(string) string { return "" })
		s := live.NewSession(ctx, func(context.Context) ui.Node { return n })
		if out := s.HandleJSON(joinMsg(2)); len(out) < 20 {
			tb.Fatalf("join: %s", out)
		}
		return s
	}}
}

// stateCase is one interaction on both sides: the page and the event
// message of click i on each.
type stateCase struct {
	full, embed parityPage
}

func browserStateCases(tb testing.TB) map[string]stateCase {
	e := twinEmbedded(tb)
	rowsFull := fullTwin(func() ui.Stateful { return &twin.Rows{} })
	rowsEmbed := e.page("/rows", nil, nil)
	togFull := fullTwin(func() ui.Stateful { return &twin.Toggles{} })
	togEmbed := e.page("/toggles", nil, nil)

	// rows: the browser picked row r, then Take on row r: sel rides it
	take := func(p parityPage, target func(r int) string) parityPage {
		keys := twinKeys(tb, p.join(tb)) // open, sel
		if len(keys) != 2 {
			tb.Fatalf("rows: want the keys of open and sel, got %q", keys)
		}
		p.title = func(i int) string {
			r := i%200 + 1
			return `{"type":"event","target":` + target(r) + `,"event":"click","states":{"` + keys[1] + `":{"v":` + strconv.Itoa(r) + `,"n":` + strconv.Itoa(i+1) + `}}}`
		}
		return p
	}
	// toggles: open, tab and count written in the browser, then Save
	save := func(p parityPage, target string) parityPage {
		keys := twinKeys(tb, p.join(tb)) // open, tab, count
		if len(keys) != 3 {
			tb.Fatalf("toggles: want the keys of open, tab and count, got %q", keys)
		}
		p.title = func(i int) string {
			n := strconv.Itoa(i + 1)
			return `{"type":"event","target":"` + target + `","event":"click","value":"","states":{"` +
				keys[0] + `":{"v":` + strconv.FormatBool(i%2 == 0) + `,"n":` + n + `},"` +
				keys[1] + `":{"v":"tab` + strconv.Itoa(i%7) + `","n":` + n + `},"` +
				keys[2] + `":{"v":` + strconv.Itoa(i%50) + `,"n":` + n + `}}}`
		}
		return p
	}
	return map[string]stateCase{
		"take": {
			full:  take(rowsFull, func(r int) string { return `"c1:` + strconv.Itoa(r) + `:0","args":[` + strconv.Itoa(r) + `]` }),
			embed: take(rowsEmbed, func(r int) string { return `"c1:Take:` + strconv.Itoa(r) + `","value":""` }),
		},
		"save": {full: save(togFull, "c1:0"), embed: save(togEmbed, "c1:Save")},
		"join": {full: rowsFull, embed: rowsEmbed},
	}
}

func BenchmarkParityBrowserState(b *testing.B) {
	cases := browserStateCases(b)
	for _, name := range []string{"join", "take", "save"} {
		for _, impl := range []string{"full", "embed"} {
			p := cases[name].full
			if impl == "embed" {
				p = cases[name].embed
			}
			b.Run(name+"/"+impl, func(b *testing.B) {
				if name != "join" {
					benchClicks(b, p, titleOf)
					return
				}
				noVerify(b)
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
}
