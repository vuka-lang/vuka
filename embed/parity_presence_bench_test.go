package vuka

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/host"
)

// Presence fan-out: 100 joined pages list a topic's members, and one more
// page leaves and joins it again. Each change is delivered to every page
// (its Info told, its list rendered again, its patch marshalled), as a
// socket server's connections do between them, so ns/op is the CPU two
// membership changes cost the process. Full vuka's side is its pattern:
// an app service holding the members, a broadcast per change, Update
// reading the list. The release's run, on a quiet machine:
//
//	go test -run '^$' -bench ParityPresence -count 10 ./embed | benchstat -

// presenceHub keeps what an app publishes, for flush to deliver to the
// sessions subscribed to its topic.
type presenceHub struct {
	mu    sync.Mutex
	queue []live.Delivery
}

func (h *presenceHub) publish(_ context.Context, topic string, msg any) error {
	h.mu.Lock()
	h.queue = append(h.queue, live.Delivery{Topic: topic, Msg: msg})
	h.mu.Unlock()
	return nil
}

// flush delivers the queue to ss, returning the patches' bytes.
func (h *presenceHub) flush(tb testing.TB, ss []*live.Session) int {
	n := 0
	for {
		h.mu.Lock()
		q := h.queue
		h.queue = nil
		h.mu.Unlock()
		if len(q) == 0 {
			return n
		}
		for _, d := range q {
			for _, s := range ss {
				if !slices.Contains(s.Topics(), d.Topic) {
					continue
				}
				p, err := s.InfoBatch([]live.Delivery{d})
				if err != nil {
					tb.Fatal(err)
				}
				n += len(live.Marshal(live.PatchMessage(0, p)))
			}
		}
	}
}

// presenceSides are the two apps' lobby pages, joined in process: a page
// per user, and the hub each app's changes go through.
func presenceSides(tb testing.TB) (map[string]func(user string) *live.Session, *host.App) {
	app, err := New(Pages(lobbyFS))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&Lobby{}, Route("/room"))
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
	return map[string]func(string) *live.Session{
		"full": func(user string) *live.Session {
			return fullPage(func(context.Context) ui.Node { return ui.Component("b#1", nil, &fullRoom{User: user}) }, nil, nil).join(tb)
		},
		"embed": func(user string) *live.Session {
			s, err := ha.NewSession(context.Background(), "/room?user="+user)
			if err != nil {
				tb.Fatal(err)
			}
			if out := s.HandleJSON(joinMsg(2)); len(out) < 20 {
				tb.Fatalf("join: %s", out)
			}
			return s
		},
	}, ha
}

func BenchmarkParityPresence(b *testing.B) {
	const k = 100
	for _, impl := range []string{"full", "embed"} {
		b.Run(impl, func(b *testing.B) {
			noVerify(b)
			sides, ha := presenceSides(b)
			hub := &presenceHub{}
			ha.Publish = hub.publish
			old := roster.publish
			roster.publish = hub.publish
			roster.byKey = nil
			b.Cleanup(func() { roster.publish = old; roster.byKey = nil })
			ss := make([]*live.Session, k+1)
			for i := range ss {
				ss[i] = sides[impl]("u" + strconv.Itoa(i))
				b.Cleanup(ss[i].Close)
				hub.flush(b, ss[:i+1])
			}
			leave, rejoin := `{"type":"event","target":"c1:Leave","event":"click"}`, `{"type":"event","target":"c1:Rejoin","event":"click"}`
			if impl == "full" {
				leave, rejoin = `{"type":"event","target":"c1:0","event":"click"}`, `{"type":"event","target":"c1:1","event":"click"}`
			}
			mover := ss[k]
			b.ReportAllocs()
			bytes, n := 0, 0
			for b.Loop() {
				for _, ev := range []string{leave, rejoin} {
					mover.HandleJSON([]byte(ev))
					bytes += hub.flush(b, ss)
					n++
				}
			}
			b.ReportMetric(float64(bytes)/float64(n*k), "B/patch")
		})
	}
}
