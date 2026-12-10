package vuka

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/vuka-lang/ui/v2"
	web "github.com/vuka-lang/web/v2"
)

// The visitor's name, which the "me" template variable shows and an event
// changes: one per app, as the two apps of the test each read their own.
type nameStore struct {
	mu   sync.Mutex
	name string
}

func (n *nameStore) get() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.name
}

func (n *nameStore) set(v string) {
	n.mu.Lock()
	n.name = v
	n.mu.Unlock()
}

var fullName, embName = &nameStore{name: "Ada"}, &nameStore{name: "Ada"}

// full vuka's page: a processor's variable read in the page and in a live
// component of it, web.RefreshVars after the rename.

type fullBadge struct {
	ui.Live
	n int
}

func (b *fullBadge) Render() ui.Node {
	return ui.Ctx(func(ctx context.Context) ui.Node {
		name := web.Var[any](ctx, "me").(map[string]any)["name"]
		return ui.HTML(`<b>{name}</b>`, name)
	})
}

type fullMe struct{ ui.Live }

func (p *fullMe) Rename(ctx context.Context) {
	fullName.set(fullName.get() + "!")
	web.RefreshVars(ctx, "me")
}

func (p *fullMe) Quiet(ctx context.Context) { fullName.set(fullName.get() + "?") }

func (p *fullMe) Render() ui.Node {
	return ui.Ctx(func(ctx context.Context) ui.Node {
		name := web.Var[any](ctx, "me").(map[string]any)["name"]
		badge := ui.Component("b", nil, &fullBadge{})
		return ui.HTML(`<main><h1>{name}</h1>{badge}<button onClick={p.Rename}>rename</button><button onClick={p.Quiet}>quiet</button></main>`, name, badge, p.Rename, p.Quiet)
	})
}

// the embedded twin.

type Badge struct {
	Component
	n int
}

type MeCard struct{ Component }

func (p *MeCard) Rename(ctx context.Context) error {
	embName.set(embName.get() + "!")
	p.RefreshContext("me")
	return nil
}

func (p *MeCard) Quiet(ctx context.Context) error {
	embName.set(embName.get() + "?")
	return nil
}

var meFS = fstest.MapFS{
	"mecard.vuka.html":           {Data: []byte(`<main><h1>{me.name}</h1><components.Badge/><button onClick={Rename()}>rename</button><button onClick={Quiet()}>quiet</button></main>`)},
	"components/badge.vuka.html": {Data: []byte(`<b>{me.name}</b>`)},
}

func meApp(t testing.TB) http.Handler {
	t.Helper()
	app, err := New(Pages(meFS), Components(&Badge{}), Context("me", func(ctx context.Context) (map[string]any, error) {
		return map[string]any{"name": embName.get()}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/me", app.Page(&MeCard{}, Route("/me")))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	return mux
}

// RefreshContext runs the variable's function again, and the page and its
// live component show the new value; an event that doesn't refresh keeps
// the value the page has. Each step's reply is full vuka's, byte for byte,
// over real v2 sockets.
func TestParityRefreshContext(t *testing.T) {
	fullName.set("Ada")
	embName.set("Ada")
	emb := httptest.NewServer(meApp(t))
	t.Cleanup(emb.Close)
	fapp := web.New(web.Only("none"), web.ContextProcessors(web.VarFunc("me", func(ctx context.Context) (any, error) {
		return map[string]any{"name": fullName.get()}, nil
	})))
	fapp.Live("/me", &fullMe{})
	ful := httptest.NewServer(fapp.Handler())
	t.Cleanup(ful.Close)

	type side struct {
		page    string
		ch      <-chan string
		targets []string
		send    func(target string)
	}
	open := func(srv *httptest.Server) *side {
		page, ws, _ := joinRender(t, srv, "/me")
		s := &side{page: page, ch: framesOf(ws)}
		for _, m := range clickTarget.FindAllStringSubmatch(page, -1) {
			s.targets = append(s.targets, m[1])
		}
		ref := 1
		s.send = func(target string) {
			ref++
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			send(t, ctx, ws, map[string]any{"type": "event", "ref": ref, "target": target, "event": "click"})
		}
		return s
	}
	e, f := open(emb), open(ful)
	main := func(p string) string { return shape([]byte(p[strings.Index(p, "<main"):strings.Index(p, "</main>")])) }
	if main(e.page) != main(f.page) {
		t.Fatalf("the first response\nembed %s\nfull  %s", main(e.page), main(f.page))
	}
	var replies []string
	for i, b := range []int{0, 1, 0, 0, 1, 0} { // rename, quiet, rename, …
		e.send(e.targets[b])
		f.send(f.targets[b])
		er, fr := statics(shape([]byte(frameOr(e.ch, 5*time.Second)))), statics(shape([]byte(frameOr(f.ch, 5*time.Second))))
		if er != fr {
			t.Fatalf("event %d's reply\nembed %s\nfull  %s", i, er, fr)
		}
		replies = append(replies, er)
	}
	// a rename shows the new name in the page and its component; a quiet
	// event changes nothing on screen, its mark showing at the next rename
	if want := `{"id":"c1","tree":{"u":{"1":"Ada!?!!?!"}}},{"id":"c2","tree":{"u":{"1":"Ada!?!!?!"}}}`; !strings.Contains(replies[5], want) {
		t.Fatalf("the last rename's reply: %s", replies[5])
	}
	if replies[1] != `{"type":"patch","ref":3}` {
		t.Fatalf("an event refreshing nothing: %s", replies[1])
	}
}

type BadRefresh struct{ Component }

func (p *BadRefresh) Go(ctx context.Context) error {
	p.RefreshContext("mee")
	return nil
}

// Refreshing a name no vuka.Context declares fails the event, naming the
// variables there are.
func TestRefreshContextUnknownName(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"badrefresh.vuka.html": {Data: []byte(`<main><p>{me.name}</p><button onClick={Go()}>go</button></main>`)}}),
		Context("me", func(ctx context.Context) (map[string]any, error) { return map[string]any{"name": "Ada"}, nil }), Dev())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/bad", app.Page(&BadRefresh{}, Route("/bad")))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	page, ws, _ := joinRender(t, srv, "/bad")
	ch := framesOf(ws)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	send(t, ctx, ws, map[string]any{"type": "event", "ref": 2, "target": clickTarget.FindStringSubmatch(page)[1], "event": "click"})
	if got := frameOr(ch, 5*time.Second); !strings.Contains(got, `"error"`) || !strings.Contains(got, "mee") {
		t.Fatalf("the reply: %s", got)
	}
}

// A rename that refreshes the variable (and, beside it, an event that
// refreshes nothing), its reply read back, over real v2
// sockets on both sides (the socket's cost the same on each): what the
// refresh, the processor's run and the render after it cost. The release's
// run, on a quiet machine:
//
//	go test -run '^$' -bench ParityRefreshContext -count 10 ./embed | benchstat -
func BenchmarkParityRefreshContext(b *testing.B) {
	for _, ev := range []string{"refresh", "none"} {
		for _, impl := range []string{"full", "embed"} {
			b.Run(ev+"/"+impl, func(b *testing.B) {
				store := embName
				var h http.Handler
				if impl == "embed" {
					h = meApp(b)
				} else {
					store = fullName
					fapp := web.New(web.Only("none"), web.ContextProcessors(web.VarFunc("me", func(ctx context.Context) (any, error) {
						return map[string]any{"name": fullName.get()}, nil
					})))
					fapp.Live("/me", &fullMe{})
					h = fapp.Handler()
				}
				srv := httptest.NewServer(h)
				b.Cleanup(srv.Close)
				page, ws, _ := joinRender(b, srv, "/me")
				targets := clickTarget.FindAllStringSubmatch(page, -1)
				target := targets[0][1] // Rename
				if ev == "none" {
					target = targets[1][1] // Quiet
				}
				ctx := context.Background()
				b.ReportAllocs()
				ref := 1
				for b.Loop() {
					ref++
					store.set([]string{"Ada", "Bob"}[ref%2]) // a rename shows a change each time
					msg := `{"type":"event","ref":` + strconv.Itoa(ref) + `,"target":"` + target + `","event":"click"}`
					if err := ws.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
						b.Fatal(err)
					}
					if _, _, err := ws.Read(ctx); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
