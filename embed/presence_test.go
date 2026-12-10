package vuka

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/vuka-lang/ui/v2"
	web "github.com/vuka-lang/web/v2"
)

// Full vuka has no presence of its own: a full vuka app keeps who is on a
// topic in an app service, publishes each change, and leaves in Unmount
// (docs/web/live.md, "Tracking Presence"). fullRoster is that service,
// keeping a topic's members as the engine does: by key, a meta for each
// page in the order they joined, the keys sorted. fullRoom is the page as
// the compiler writes it.

type rosterMember struct {
	ref  int64
	meta string
}

type fullRoster struct {
	topic   string // what it publishes its changes on
	mu      sync.Mutex
	publish func(ctx context.Context, topic string, msg any) error
	byKey   map[string][]rosterMember
	nextID  atomic.Int64
}

type rosterDiff struct{ Joins, Leaves []string }

type rosterEntry struct {
	Key   string
	Metas []string
}

func (r *fullRoster) list() []rosterEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	keys := make([]string, 0, len(r.byKey))
	for k := range r.byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]rosterEntry, len(keys))
	for i, k := range keys {
		out[i].Key = k
		for _, m := range r.byKey[k] {
			out[i].Metas = append(out[i].Metas, m.meta)
		}
	}
	return out
}

func (r *fullRoster) join(ctx context.Context, ref int64, key, meta string) {
	r.mu.Lock()
	if r.byKey == nil {
		r.byKey = map[string][]rosterMember{}
	}
	r.byKey[key] = append(r.byKey[key], rosterMember{ref, meta})
	r.mu.Unlock()
	r.publish(ctx, r.topic, rosterDiff{Joins: []string{key}})
}

func (r *fullRoster) leave(ctx context.Context, ref int64) {
	r.mu.Lock()
	var left []string
	for k, ms := range r.byKey {
		if i := slices.IndexFunc(ms, func(m rosterMember) bool { return m.ref == ref }); i >= 0 {
			left = append(left, k)
			if ms = slices.Delete(ms, i, i+1); len(ms) == 0 {
				delete(r.byKey, k)
			} else {
				r.byKey[k] = ms
			}
		}
	}
	r.mu.Unlock()
	if len(left) > 0 {
		r.publish(ctx, r.topic, rosterDiff{Leaves: left})
	}
}

var roster = &fullRoster{topic: "presence:lobby"}

type fullRoom struct {
	ui.Live
	User   string
	ref    int64
	online []rosterEntry
	diffs  int
}

func (p *fullRoom) mount(ctx context.Context) error {
	p.ref = roster.nextID.Add(1)
	p.Subscribe("presence:lobby")
	roster.join(ctx, p.ref, p.User, "m-"+p.User)
	p.online = roster.list()
	return nil
}

func (p *fullRoom) Update(d rosterDiff) {
	p.online = roster.list()
	p.diffs++
}

func (p *fullRoom) Leave(ctx context.Context) {
	roster.leave(ctx, p.ref)
	p.online = roster.list()
}

func (p *fullRoom) Rejoin(ctx context.Context) {
	roster.join(ctx, p.ref, p.User, "m-"+p.User)
	p.online = roster.list()
}

func (p *fullRoom) Unmount() {
	roster.leave(context.Background(), p.ref)
}

func (p *fullRoom) Render() ui.Node {
	var items []ui.Node
	for _, e := range p.online {
		items = append(items, ui.HTML(`<li key={e.Key}>{e.Key}:{len(e.Metas)}</li>`, e.Key, len(e.Metas)))
	}
	return ui.HTML(`<main><ul class="online">{items}</ul><p class="diffs">{p.diffs}</p><button onClick={p.Leave}>leave</button><button onClick={p.Rejoin}>rejoin</button></main>`, items, p.diffs, p.Leave, p.Rejoin)
}

func (p *fullRoom) LiveSchema(l *ui.LiveSchema) { l.Mount(p.mount) }

// the embedded twin: Track in Mount, a Presence field, Info told of each
// change on the topic it subscribes to.

type RoomMeta struct{ Name string }

type Lobby struct {
	Component
	User   URL[string]        `url:"user"`
	Online Presence[RoomMeta] `topic:"lobby"`
	Diffs  int
}

var lobbyDiffs []*PresenceDiff
var lobbyMu sync.Mutex

func (p *Lobby) Mount(ctx context.Context) error {
	p.Subscribe("lobby")
	p.Track("lobby", p.User.Get(), RoomMeta{Name: "m-" + p.User.Get()})
	return nil
}

func (p *Lobby) Info(ctx context.Context, m Message) error {
	if m.Presence != nil {
		lobbyMu.Lock()
		lobbyDiffs = append(lobbyDiffs, m.Presence)
		lobbyMu.Unlock()
		p.Diffs++
	}
	return nil
}

func (p *Lobby) Leave(ctx context.Context) error {
	p.Untrack("lobby")
	return nil
}

func (p *Lobby) Rejoin(ctx context.Context) error {
	p.Track("lobby", p.User.Get(), RoomMeta{Name: "m-" + p.User.Get()})
	return nil
}

var lobbyFS = fstest.MapFS{
	"lobby.vuka.html": {Data: []byte("<main><ul class=\"online\">\nfor _, p := range Online {\n<li key={p.Key}>{p.Key}:{len(p.Metas)}</li>\n}\n</ul><p class=\"diffs\">{Diffs}</p><button onClick={Leave()}>leave</button><button onClick={Rejoin()}>rejoin</button></main>")},
}

func lobbyApp(t *testing.T) http.Handler {
	t.Helper()
	app, err := New(Pages(lobbyFS))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/room", app.Page(&Lobby{}, Route("/room")))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	return mux
}

var clickTarget = regexp.MustCompile(`data-vk-on-click="([^"]+)"`)

// frames reads a socket's frames into a channel: a read whose context ends
// closes the socket, so one read runs at a time, for good.
func framesOf(ws *websocket.Conn) <-chan string {
	ch := make(chan string, 64)
	go func() {
		defer close(ch)
		for {
			_, b, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			ch <- string(b)
		}
	}()
	return ch
}

// frameOr is the next frame, "" when none comes within d.
func frameOr(ch <-chan string, d time.Duration) string {
	select {
	case f := <-ch:
		return f
	case <-time.After(d):
		return ""
	}
}

// joinRender is joinV2, returning the join's render frame too.
func joinRender(t testing.TB, srv *httptest.Server, path string) (string, *websocket.Conn, string) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res, err := client.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, string(b)), &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"type":"join","ref":1,"v":2}`)); err != nil {
		t.Fatal(err)
	}
	_, f, err := ws.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), ws, string(f)
}

// lobbySide is one app's sessions in the lobby: their sockets, their
// frames, and the handler name each page's leave button sends.
type lobbySide struct {
	path  string // the page each session opens; "": the lobby as its user
	srv   *httptest.Server
	ws    []*websocket.Conn
	ch    []<-chan string
	leave []string
}

func (s *lobbySide) open(t *testing.T, user string) string {
	path := "/room?user=" + user
	if s.path != "" {
		path = s.path
	}
	page, ws, _ := joinRender(t, s.srv, path)
	s.ws = append(s.ws, ws)
	s.ch = append(s.ch, framesOf(ws))
	if m := clickTarget.FindAllStringSubmatch(page, -1); len(m) > 0 {
		s.leave = append(s.leave, m[0][1])
	}
	return shape([]byte(page[strings.Index(page, "<main"):strings.Index(page, "</main>")]))
}

// quiet is the frames each open session got since the last step, until
// none comes for a while.
func (s *lobbySide) quiet() [][]string {
	out := make([][]string, len(s.ch))
	for i, ch := range s.ch {
		if s.ws[i] == nil {
			continue
		}
		for {
			f := frameOr(ch, 200*time.Millisecond)
			if f == "" {
				break
			}
			out[i] = append(out[i], statics(shape([]byte(f))))
		}
	}
	return out
}

// Presence over real v2 sockets, against full vuka's twin (an app service
// publishing each change, Unmount leaving): joins, a second tab under one
// key, Untrack from an event, a closed page. Every page's first response
// and every frame each page gets are the same bytes.
func TestParityPresenceFrames(t *testing.T) {
	emb := httptest.NewServer(lobbyApp(t))
	t.Cleanup(emb.Close)
	fapp := web.New(web.Only("none"))
	roster.publish = fapp.Broadcast
	fapp.Live("/room", &fullRoom{})
	ful := httptest.NewServer(fapp.Handler())
	t.Cleanup(ful.Close)
	lobbyMu.Lock()
	lobbyDiffs = nil
	lobbyMu.Unlock()

	e, f := &lobbySide{srv: emb}, &lobbySide{srv: ful}
	var got []string
	same := func(step string) {
		t.Helper()
		ef, ff := e.quiet(), f.quiet()
		for i := range ef {
			got = append(got, ef[i]...)
			if !slices.Equal(ef[i], ff[i]) {
				t.Fatalf("%s: page %d's frames\nembed %q\nfull  %q", step, i, ef[i], ff[i])
			}
		}
	}
	steps := []struct {
		name string
		do   func(s *lobbySide) string
	}{
		{"ada joins", func(s *lobbySide) string { return s.open(t, "ada") }},
		{"bob joins", func(s *lobbySide) string { return s.open(t, "bob") }},
		{"cy joins", func(s *lobbySide) string { return s.open(t, "cy") }},
		{"ada opens a second tab", func(s *lobbySide) string { return s.open(t, "ada") }},
		{"bob untracks", func(s *lobbySide) string {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			send(t, ctx, s.ws[1], map[string]any{"type": "event", "ref": 2, "target": s.leave[1], "event": "click"})
			return ""
		}},
		{"cy closes the page", func(s *lobbySide) string {
			s.ws[2].Close(websocket.StatusNormalClosure, "")
			s.ws[2] = nil
			return ""
		}},
		{"ada's first tab closes", func(s *lobbySide) string {
			s.ws[0].Close(websocket.StatusNormalClosure, "")
			s.ws[0] = nil
			return ""
		}},
	}
	for _, st := range steps {
		if ep, fp := st.do(e), st.do(f); ep != fp {
			t.Fatalf("%s: the first response\nembed %s\nfull  %s", st.name, ep, fp)
		}
		same(st.name)
	}
	if len(got) < 12 {
		t.Fatalf("%d frames in all: %q", len(got), got)
	}
	lobbyMu.Lock()
	defer lobbyMu.Unlock()
	var joins, leaves int
	for _, d := range lobbyDiffs {
		joins += len(d.Joins)
		leaves += len(d.Leaves)
	}
	if joins == 0 || leaves == 0 {
		t.Fatalf("Info was told of %d joins and %d leaves", joins, leaves)
	}
	first := lobbyDiffs[0]
	if m := first.Joins["bob"]; len(m) != 1 || string(m[0]) != `{"Name":"m-bob"}` || len(first.Leaves) != 0 {
		t.Fatalf("the first diff ada's Info got: %+v", first)
	}
}

type presenceNoTopic struct {
	Component
	Online Presence[RoomMeta]
}

type presenceComputed struct {
	Component
	Room   string
	Online Presence[RoomMeta] `topic:"room:{Room}"`
}

type presenceNoField struct {
	Component
	Online Presence[RoomMeta] `topic:"{Room}"`
}

type presenceIntField struct {
	Component
	Room   int
	Online Presence[RoomMeta] `topic:"{Room}"`
}

type presenceTypo struct {
	Component
	Online Presence[RoomMeta] `topic:"lobby"`
}

func TestPresenceRefusals(t *testing.T) {
	for _, c := range []struct {
		proto  any
		markup string
		want   string
	}{
		{&presenceNoTopic{}, `<p/>`, `name its topic`},
		{&presenceComputed{}, `<p/>`, `a topic is a constant or one field`},
		{&presenceNoField{}, `<p/>`, `the field Room, which`},
		{&presenceIntField{}, `<p/>`, `a topic is a string`},
		{&presenceTypo{}, "<ul>\nfor _, p := range Online {\n<li>{p.Metas[0].Nme}</li>\n}\n</ul>", `Nme`},
	} {
		name := strings.ToLower(reflectName(c.proto))
		app, err := New(Pages(fstest.MapFS{name + ".vuka.html": {Data: []byte(c.markup)}}))
		if err != nil {
			t.Fatal(err)
		}
		app.Page(c.proto, Route("/"))
		err = app.Ready(context.Background())
		app.Close(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%T: %v, want %q", c.proto, err, c.want)
		}
	}
}

func reflectName(v any) string {
	n := fmt.Sprintf("%T", v)
	return n[strings.LastIndex(n, ".")+1:]
}

// Roster is a live component tracking its page in the room its prop names,
// and listing the room: a topic held in a field, a component's own list.
type Roster struct {
	Component
	Room   string
	online Presence[RoomMeta] `topic:"{Room}"`
}

func (r *Roster) Mount(ctx context.Context) error {
	r.Track(r.Room, "guest", RoomMeta{Name: r.ID()})
	return nil
}

type Hall struct{ Component }

func TestPresenceInALiveComponent(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"hall.vuka.html":              {Data: []byte(`<main><components.Roster room="hall"/></main>`)},
		"components/roster.vuka.html": {Data: []byte("<ul>\nfor _, p := range online {\n<li>{p.Key}:{len(p.Metas)}</li>\n}\n</ul>")},
	}), Components(&Roster{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/hall", app.Page(&Hall{}, Route("/hall")))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	first, ws, _ := joinRender(t, srv, "/hall")
	ch := framesOf(ws)
	if !strings.Contains(first, "<li>guest:1</li>") {
		t.Fatalf("the first page: %s", first)
	}
	second, _, _ := joinRender(t, srv, "/hall")
	if !strings.Contains(second, "<li>guest:2</li>") {
		t.Fatalf("the second page: %s", second)
	}
	if f := frameOr(ch, 5*time.Second); !strings.Contains(f, `"guest:2"`) && !strings.Contains(f, `"2"`) {
		t.Fatalf("the first page was told: %s", f)
	}
}

// full vuka's live component keeping its page in a room: the service's
// membership, joined in Mount and left in Unmount, the list read on each
// change.

var hallRoster = &fullRoster{topic: "presence:hall"}

type fullRosterComp struct {
	ui.Live
	ref    int64
	online []rosterEntry
}

func (c *fullRosterComp) mount(ctx context.Context) error {
	c.ref = hallRoster.nextID.Add(1)
	c.Subscribe("presence:hall")
	hallRoster.join(ctx, c.ref, "guest", "m")
	c.online = hallRoster.list()
	return nil
}

func (c *fullRosterComp) Update(d rosterDiff) { c.online = hallRoster.list() }

func (c *fullRosterComp) Unmount() { hallRoster.leave(context.Background(), c.ref) }

func (c *fullRosterComp) Render() ui.Node {
	var items []ui.Node
	for _, e := range c.online {
		items = append(items, ui.HTML(`<li>{e.Key}:{len(e.Metas)}</li>`, e.Key, len(e.Metas)))
	}
	return ui.HTML(`<ul>{items}</ul>`, items)
}

func (c *fullRosterComp) LiveSchema(l *ui.LiveSchema) { l.Mount(c.mount) }

type fullHall struct{ ui.Live }

func (p *fullHall) Render() ui.Node {
	return ui.HTML(`<main>{r}</main>`, ui.Component("r", nil, &fullRosterComp{}))
}

func hallApp(t *testing.T) http.Handler {
	t.Helper()
	app, err := New(Pages(fstest.MapFS{
		"hall.vuka.html":              {Data: []byte(`<main><components.Roster room="hall"/></main>`)},
		"components/roster.vuka.html": {Data: []byte("<ul>\nfor _, p := range online {\n<li>{p.Key}:{len(p.Metas)}</li>\n}\n</ul>")},
	}), Components(&Roster{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/hall", app.Page(&Hall{}, Route("/hall")))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	return mux
}

// Presence held by a live component, against full vuka's live component
// doing it with the app service: pages join and close, and each page's
// first response and frames are the same bytes.
func TestParityPresenceInAComponent(t *testing.T) {
	emb := httptest.NewServer(hallApp(t))
	t.Cleanup(emb.Close)
	fapp := web.New(web.Only("none"))
	hallRoster.publish = fapp.Broadcast
	fapp.Live("/hall", &fullHall{})
	ful := httptest.NewServer(fapp.Handler())
	t.Cleanup(ful.Close)

	e, f := &lobbySide{path: "/hall", srv: emb}, &lobbySide{path: "/hall", srv: ful}
	var got []string
	steps := []func(s *lobbySide) string{
		func(s *lobbySide) string { return s.open(t, "") },
		func(s *lobbySide) string { return s.open(t, "") },
		func(s *lobbySide) string { return s.open(t, "") },
		func(s *lobbySide) string {
			s.ws[1].Close(websocket.StatusNormalClosure, "")
			s.ws[1] = nil
			return ""
		},
	}
	for i, st := range steps {
		if ep, fp := st(e), st(f); ep != fp {
			t.Fatalf("step %d: the first response\nembed %s\nfull  %s", i, ep, fp)
		}
		ef, ff := e.quiet(), f.quiet()
		for k := range ef {
			got = append(got, ef[k]...)
			if !slices.Equal(ef[k], ff[k]) {
				t.Fatalf("step %d: page %d's frames\nembed %q\nfull  %q", i, k, ef[k], ff[k])
			}
		}
	}
	if len(got) < 4 {
		t.Fatalf("%d frames in all: %q", len(got), got)
	}
}
