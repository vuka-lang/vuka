package vuka

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/coder/websocket"
	"github.com/vuka-lang/ui/v2"
	web "github.com/vuka-lang/web/v2"
)

// full vuka's page with ui.Live{Key: ""}, as the compiler writes it.

type fullKeyed struct {
	ui.Live
	n int
}

func (f *fullKeyed) BroadcastKey() string { return "" }

func (f *fullKeyed) mount(ctx context.Context) error { f.Subscribe("ticks"); return nil }

func (f *fullKeyed) Update(m BoardTick) { f.n = m.Seq }

func (f *fullKeyed) Render() ui.Node {
	return ui.HTML(`<main><p id="n">n {f.n}</p></main>`, f.n)
}

func (f *fullKeyed) LiveSchema(l *ui.LiveSchema) { l.Mount(f.mount) }

// the embedded twin.

var keyedInfos atomic.Int32

type KeyedFeed struct {
	Component `key:""`
	N         int
}

func (f *KeyedFeed) Mount(ctx context.Context) error { f.Subscribe("ticks"); return nil }

func (f *KeyedFeed) Info(ctx context.Context, m Message) error {
	keyedInfos.Add(1)
	var t BoardTick
	if err := m.Decode(&t); err != nil {
		return err
	}
	f.N = t.Seq
	return nil
}

type RoomFeed struct {
	Component `key:"Room"`
	Room      URL[string] `url:"room"`
	N         int
}

func (f *RoomFeed) Mount(ctx context.Context) error { f.Subscribe("ticks"); return nil }

func (f *RoomFeed) Info(ctx context.Context, m Message) error {
	keyedInfos.Add(1)
	var t BoardTick
	if err := m.Decode(&t); err != nil {
		return err
	}
	f.N = t.Seq
	return nil
}

// A broadcast to 100 sessions of a page keyed by "" is one Info call, and
// the frame each gets is full vuka's.
func TestBroadcastKeyOneInfoPerGroup(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"keyedfeed.vuka.html": {Data: []byte(`<main><p id="n">n {N}</p></main>`)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/feed", app.Page(&KeyedFeed{}, Route("/feed")))
	emb := httptest.NewServer(mux)
	t.Cleanup(emb.Close)
	fapp := web.New(web.Only("none"))
	fapp.Live("/feed", &fullKeyed{})
	ful := httptest.NewServer(fapp.Handler())
	t.Cleanup(ful.Close)

	const k = 100
	var es, fs []*websocket.Conn
	for range k {
		_, e := joinV2(t, emb, "/feed")
		_, f := joinV2(t, ful, "/feed")
		es, fs = append(es, e), append(fs, f)
	}
	keyedInfos.Store(0)
	for n := 1; n <= 3; n++ {
		if err := app.Publish(context.Background(), "ticks", BoardTick{n}); err != nil {
			t.Fatal(err)
		}
		if err := fapp.Broadcast(context.Background(), "ticks", BoardTick{n}); err != nil {
			t.Fatal(err)
		}
		for i := range k {
			e, f := readFrame(t, es[i]), readFrame(t, fs[i])
			if !strings.Contains(e, strconv.Itoa(n)) || shape([]byte(e)) != shape([]byte(f)) {
				t.Fatalf("broadcast %d session %d:\nembed %s\nfull  %s", n, i, e, f)
			}
		}
		if got := keyedInfos.Load(); got != int32(n) {
			t.Fatalf("after %d broadcasts to %d sessions: %d Info calls", n, k, got)
		}
	}
}

// key:"Room" groups by the field: two rooms, two Info calls.
func TestBroadcastKeyByField(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"roomfeed.vuka.html": {Data: []byte(`<main><p id="n">{Room} {N}</p></main>`)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/feed", app.Page(&RoomFeed{}, Route("/feed")))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	var ws []*websocket.Conn
	for i := range 10 {
		_, c := joinV2(t, srv, "/feed?room="+[]string{"a", "b"}[i%2])
		ws = append(ws, c)
	}
	keyedInfos.Store(0)
	if err := app.Publish(context.Background(), "ticks", BoardTick{4}); err != nil {
		t.Fatal(err)
	}
	for i, c := range ws {
		if f := readFrame(t, c); !strings.Contains(f, "4") {
			t.Fatalf("session %d: %s", i, f)
		}
	}
	if got := keyedInfos.Load(); got != 2 {
		t.Fatalf("%d Info calls for two rooms", got)
	}
}

type BadKeyFeed struct {
	Component  `key:"Room + Lang"`
	Room, Lang string
}

type BadKeyField struct {
	Component `key:"Rows"`
	Rows      []string
}

type SharedKeyed struct {
	SharedLive `key:""`
	n          int
}

func TestBroadcastKeyRefusals(t *testing.T) {
	for _, c := range []struct {
		proto any
		want  string
	}{
		{&BadKeyFeed{}, "isn't available yet"},
		{&BadKeyField{}, "a key is a string or an integer"},
		{&SharedKeyed{}, "takes no key"},
	} {
		_, err := schemaOf(c.proto, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%T: %v, want %q", c.proto, err, c.want)
		}
	}
}
