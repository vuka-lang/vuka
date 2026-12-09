package vuka

import (
	"context"
	"reflect"
	"testing"

	"github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/host"
)

// The shared component's side of the parity harness: 1,000 pages showing
// one shared board, and a broadcast to it. Full vuka's is a ui.SharedLive,
// embed's a struct embedding vuka.SharedLive over the bridge; each
// broadcast is one render and one frame, whatever the number of pages.

const sharedPages = 1000

type snapLinks struct{}

func (snapLinks) Attach(sh *live.Shared) []live.TreeUpdate {
	var out []live.TreeUpdate
	sh.Do(func(snap func() *live.SharedSnapshot) { out = snap().Trees })
	return out
}

func (snapLinks) Detach(*live.Shared) {}

func sharedSet() *live.SharedSet {
	return live.NewSharedSet(func(string) context.Context { return context.Background() }, false)
}

// fullShared joins n pages showing full vuka's board, and returns it.
func fullShared(tb testing.TB, n int) *live.Shared {
	tb.Helper()
	set := sharedSet()
	for range n {
		s := live.NewSession(context.Background(), func(context.Context) ui.Node { return (&fullBoardPage{}).Render() })
		s.SetShared(set, snapLinks{})
		if out := s.HandleJSON(joinMsg(2)); len(out) < 20 {
			tb.Fatalf("join: %s", out)
		}
	}
	sh, err := set.ForType(reflect.TypeFor[*fullBoard]())
	if err != nil {
		tb.Fatal(err)
	}
	return sh
}

// embedShared joins n pages showing embed's board, and returns it.
func embedShared(tb testing.TB, n int) *live.Shared {
	tb.Helper()
	app, err := New(Pages(sharedBoardFS), Components(&PriceBoard{}))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&BoardHome{}, Route("/board"))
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
	set := sharedSet()
	for k, mk := range ha.SharedMakers() {
		set.Register(k, mk)
	}
	for range n {
		ctx, render, err := ha.Page(context.Background(), "/board")
		if err != nil {
			tb.Fatal(err)
		}
		s := live.NewSession(ctx, render)
		s.SetShared(set, snapLinks{})
		if out := s.HandleJSON(joinMsg(2)); len(out) < 20 {
			tb.Fatalf("join: %s", out)
		}
	}
	sh, err := set.ForKey(host.SharedPrefix + "components.PriceBoard")
	if err != nil {
		tb.Fatal(err)
	}
	return sh
}

func broadcastOnce(tb testing.TB, sh *live.Shared, seq int) []byte {
	var msg []byte
	frames := 0
	err := sh.Publish([]live.Delivery{live.Message(BoardTick{seq})}, func(f live.SharedFrame) { frames++; msg = f.Msg })
	if err != nil {
		tb.Fatal(err)
	}
	if frames != 1 {
		tb.Fatalf("%d frames for one broadcast", frames)
	}
	return msg
}

// The frames are the bytes full vuka's are, but for the statics ids the
// process numbers.
func TestParitySharedFrameIdentical(t *testing.T) {
	full, emb := fullShared(t, 10), embedShared(t, 10)
	for n := 1; n <= 3; n++ {
		if f, e := statics(string(broadcastOnce(t, full, n))), statics(string(broadcastOnce(t, emb, n))); f != e {
			t.Fatalf("broadcast %d:\nfull  %s\nembed %s", n, f, e)
		}
	}
}

func BenchmarkParitySharedBroadcast(b *testing.B) {
	for _, side := range []struct {
		name string
		join func(testing.TB, int) *live.Shared
	}{{"full", fullShared}, {"embed", embedShared}} {
		b.Run(side.name, func(b *testing.B) {
			sh := side.join(b, sharedPages)
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				b.SetBytes(int64(len(broadcastOnce(b, sh, i+1))))
			}
		})
	}
}
