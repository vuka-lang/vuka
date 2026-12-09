package vuka

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/vuka-lang/ui/v2"
	web "github.com/vuka-lang/web/v2"
)

// full vuka's shared component, as the compiler writes a .vuka.html file
// embedding ui.SharedLive.

type fullBoard struct {
	ui.SharedLive
	seq int
}

func (b *fullBoard) Update(m BoardTick) { b.seq = m.Seq }

func (b *fullBoard) Render() ui.Node {
	return ui.HTML(`<ul id="board"><li>seq {b.seq}</li></ul>`, b.seq)
}

type fullBoardPage struct{ ui.Live }

func (p *fullBoardPage) Render() ui.Node {
	return ui.El("main", nil, ui.Component("b", nil, &fullBoard{}))
}

// the embedded twin.

type BoardTick struct{ Seq int }

var boardInfos atomic.Int32

type PriceBoard struct {
	SharedLive
	seq int
}

func (b *PriceBoard) Info(ctx context.Context, m Message) error {
	boardInfos.Add(1)
	var t BoardTick
	if err := m.Decode(&t); err != nil {
		return err
	}
	b.seq = t.Seq
	return nil
}

type BoardHome struct{ Component }

var sharedBoardFS = fstest.MapFS{
	"boardhome.vuka.html":              {Data: []byte(`<main><components.PriceBoard/></main>`)},
	"components/price-board.vuka.html": {Data: []byte(`<ul id="board"><li>seq {seq}</li></ul>`)},
}

func boardApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	app, err := New(Pages(sharedBoardFS), Components(&PriceBoard{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/board", app.Page(&BoardHome{}, Route("/board")))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	return app, mux
}

// joinV2 opens the page at path on srv and joins its socket over protocol
// v2, returning the page's HTML and the socket.
func joinV2(t *testing.T, srv *httptest.Server, path string) (string, *websocket.Conn) {
	t.Helper()
	res, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, string(b)), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["type"] != "render" {
		t.Fatalf("join: %v", m)
	}
	return string(b), ws
}

func readFrame(t *testing.T, ws *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, b, err := ws.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// boardHTML is the board as the browser reads it: the attributes in either
// order (embed's compiler writes data-vk-id first).
var boardHTML = regexp.MustCompile(`<ul (?:id="board" data-vk-id="s1.c1"|data-vk-id="s1.c1" id="board")>(<li>seq \d+</li>)</ul>`)

func boardOf(page string) string {
	if m := boardHTML.FindStringSubmatch(page); m != nil {
		return m[1]
	}
	return ""
}

// A shared component on many pages: one Info call per broadcast, however
// many pages show it, one frame every page gets, and what each page shows
// is what a full vuka page embedding ui.SharedLive shows.
func TestSharedComponentRendersOnceForEveryPage(t *testing.T) {
	_, h := boardApp(t)
	emb := httptest.NewServer(h)
	t.Cleanup(emb.Close)
	fapp := web.New(web.Only("none"))
	fapp.Live("/board", &fullBoardPage{})
	ful := httptest.NewServer(fapp.Handler())
	t.Cleanup(ful.Close)

	const k = 5
	var es, fs []*websocket.Conn
	for range k {
		ep, e := joinV2(t, emb, "/board")
		fp, f := joinV2(t, ful, "/board")
		if eb, fb := boardOf(ep), boardOf(fp); eb == "" || eb != fb {
			t.Fatalf("first response:\nembed %s\nfull  %s", ep, fp)
		}
		es, fs = append(es, e), append(fs, f)
	}
	boardInfos.Store(0)
	for n := 1; n <= 3; n++ {
		if err := Broadcast[*PriceBoard](context.Background(), BoardTick{n}); err != nil {
			t.Fatal(err)
		}
		if err := ui.Broadcast[*fullBoard](ui.WithSharedBroadcaster(context.Background(), fapp), BoardTick{n}); err != nil {
			t.Fatal(err)
		}
		var first string
		for i := range k {
			e, f := readFrame(t, es[i]), readFrame(t, fs[i])
			if i == 0 {
				first = e
				if !strings.Contains(e, `"seq `) && !strings.Contains(e, `"`+strconv.Itoa(n)+`"`) {
					t.Fatalf("broadcast %d: %s", n, e)
				}
			} else if e != first {
				t.Fatalf("broadcast %d: page %d got another frame:\n%s\n%s", n, i, e, first)
			}
			if statics(e) != statics(f) {
				t.Fatalf("broadcast %d page %d:\nembed %s\nfull  %s", n, i, e, f)
			}
		}
		if got := boardInfos.Load(); got != int32(n) {
			t.Fatalf("after %d broadcasts to %d pages: %d Info calls", n, k, got)
		}
	}
}

// statics drops the process-wide statics ids from a frame: the two apps in
// one process number their fragments' statics from one counter.
var staticsID = regexp.MustCompile(`"t":\d+`)

func statics(f string) string { return staticsID.ReplaceAllString(f, `"t":0`) }

// A broadcast before any page shows the component (before the app is even
// built) mounts it, so the first page shows the state the broadcasts left.
// Under development, as here, a shared component reads nothing of a viewer.
func TestSharedComponentBroadcastBeforeAnyPage(t *testing.T) {
	app, err := New(Pages(sharedBoardFS), Components(&PriceBoard{}), Dev())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/board", app.Page(&BoardHome{}, Route("/board")))
	if err := Broadcast[*PriceBoard](context.Background(), BoardTick{7}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	if page, _ := joinV2(t, srv, "/board"); !strings.Contains(page, `<li>seq 7</li>`) {
		t.Fatalf("%s", page)
	}
}

type SharedWithProp struct {
	SharedLive
	Title string
}

type SharedWithEvent struct {
	SharedLive
	n int
}

func (s *SharedWithEvent) Bump(ctx context.Context) error { s.n++; return nil }

type SharedWithState struct {
	SharedLive
	open State[bool]
}

func TestSharedComponentRefusesPerViewerParts(t *testing.T) {
	for _, c := range []struct {
		proto any
		file  string
		want  string
	}{
		{&SharedWithProp{}, "shared-with-prop", "takes no props (Title)"},
		{&SharedWithEvent{}, "shared-with-event", "answers no events (Bump)"},
		{&SharedWithState{}, "shared-with-state", "holds no browser state (open)"},
	} {
		fsys := fstest.MapFS{
			"boardhome.vuka.html":                 {Data: []byte(`<main/>`)},
			"components/" + c.file + ".vuka.html": {Data: []byte(`<p>x</p>`)},
		}
		app, err := New(Pages(fsys), Components(c.proto))
		if err != nil {
			t.Fatal(err)
		}
		app.Page(&BoardHome{}, Route("/"))
		err = app.Ready(context.Background())
		app.Close(context.Background())
		if err == nil || !strings.Contains(err.Error(), "is shared") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%T: %v, want %q", c.proto, err, c.want)
		}
	}
}

func TestBroadcastToAnUnregisteredSharedComponent(t *testing.T) {
	err := Broadcast[*SharedWithEvent](context.Background(), 1)
	if err == nil || !strings.Contains(err.Error(), "no app registers it") {
		t.Fatalf("got %v", err)
	}
}
