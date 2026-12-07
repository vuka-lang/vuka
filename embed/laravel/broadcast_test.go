package vukalaravel

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

const (
	reverbKey    = "vuka-key"
	reverbSecret = "vuka-secret"
	socketID     = "4242.99"
)

// fakeReverb speaks enough of the Pusher protocol for the package's client:
// it establishes connections, checks each private subscription's signature
// and lets a test send events down.
type fakeReverb struct {
	srv *httptest.Server

	mu         sync.Mutex
	conns      []*websocket.Conn
	subscribed []string // channels, in order, as subscribe events named them
	badAuth    []string // channels whose signature didn't match
	gone       []string // channels unsubscribed
	dials      int
}

func newFakeReverb(t *testing.T) *fakeReverb {
	t.Helper()
	f := &fakeReverb{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeReverb) serve(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/app/"+reverbKey) {
		http.NotFound(w, r)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	f.mu.Lock()
	f.conns = append(f.conns, ws)
	f.dials++
	f.mu.Unlock()
	ctx := r.Context()
	est, _ := json.Marshal(map[string]string{"socket_id": socketID, "activity_timeout": "30"})
	f.write(ctx, ws, map[string]any{"event": "pusher:connection_established", "data": string(est)})
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			Event string `json:"event"`
			Data  struct {
				Channel string `json:"channel"`
				Auth    string `json:"auth"`
			} `json:"data"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.Event {
		case "pusher:subscribe":
			f.mu.Lock()
			f.subscribed = append(f.subscribed, m.Data.Channel)
			if strings.HasPrefix(m.Data.Channel, "private-") && m.Data.Auth != reverbKey+":"+sign(reverbSecret, socketID+":"+m.Data.Channel) {
				f.badAuth = append(f.badAuth, m.Data.Channel)
			}
			f.mu.Unlock()
			f.write(ctx, ws, map[string]any{"event": "pusher_internal:subscription_succeeded", "channel": m.Data.Channel, "data": "{}"})
		case "pusher:unsubscribe":
			f.mu.Lock()
			f.gone = append(f.gone, m.Data.Channel)
			f.mu.Unlock()
		}
	}
}

func (f *fakeReverb) write(ctx context.Context, ws *websocket.Conn, v any) {
	b, _ := json.Marshal(v)
	ws.Write(ctx, websocket.MessageText, b)
}

// emit sends an event of a channel to every connection, as Reverb does when
// the app broadcasts.
func (f *fakeReverb) emit(channel, event string, data any) {
	payload, _ := json.Marshal(data)
	f.mu.Lock()
	conns := slices.Clone(f.conns)
	f.mu.Unlock()
	for _, ws := range conns {
		f.write(context.Background(), ws, map[string]any{"event": event, "channel": channel, "data": string(payload)})
	}
}

// drop closes every connection, as a restarting server does.
func (f *fakeReverb) drop() {
	f.mu.Lock()
	conns := slices.Clone(f.conns)
	f.conns = nil
	f.mu.Unlock()
	for _, ws := range conns {
		ws.CloseNow()
	}
}

func (f *fakeReverb) saw() (subscribed, badAuth, gone []string, dials int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.subscribed), slices.Clone(f.badAuth), slices.Clone(f.gone), f.dials
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// Ticker is a page on the channel of order 7 (private) and one public
// channel; its Info records what arrives.
type Ticker struct {
	vuka.Component
	Last  string
	Count int
}

func (p *Ticker) Mount(ctx context.Context) error {
	p.Subscribe("private-orders.7", "deploys")
	return nil
}

func (p *Ticker) Info(ctx context.Context, m vuka.Message) error {
	var v struct{ Status string }
	m.Decode(&v)
	p.Last = m.Topic + "/" + m.Event + "/" + v.Status
	p.Count++
	return nil
}

// Snoop asks for an order that isn't the visitor's.
type Snoop struct{ vuka.Component }

func (p *Snoop) Mount(ctx context.Context) error {
	p.Subscribe("private-orders.8")
	return nil
}

type Lobby struct{ vuka.Component }

func (p *Lobby) Mount(ctx context.Context) error {
	p.Subscribe("presence-lobby.1")
	return nil
}

var tickerFS = fstest.MapFS{
	"ticker.vuka.html": {Data: []byte(`<main><p class="last">{Last}</p><p class="count">{Count}</p></main>`)},
	"snoop.vuka.html":  {Data: []byte(`<main>snoop</main>`)},
	"lobby.vuka.html":  {Data: []byte(`<main>lobby</main>`)},
}

// broadcastApp is an app whose broadcasting goes to the fake Reverb, with
// channel orders.{order} open to the user with that id.
func broadcastApp(t *testing.T, reverb *fakeReverb, connection string) (*httptest.Server, *Package[TUser]) {
	t.Helper()
	users := memUsers{byID: map[string]*TUser{"7": {ID: 7, Name: "ada", Email: "ada@example.test"}}}
	pkg := New[TUser](Config[TUser]{
		Pages: tickerFS,
		Map:   func(u *TUser) Identity { return Identity{ID: strconv.Itoa(u.ID), Name: u.Name} },
	})
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(reverb.srv.URL, "http://"))
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
			"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync", "MAIL_MAILER": "log",
			"BROADCAST_CONNECTION": connection,
			"REVERB_APP_ID":        "vuka", "REVERB_APP_KEY": reverbKey, "REVERB_APP_SECRET": reverbSecret,
			"REVERB_HOST": host, "REVERB_PORT": port, "REVERB_SCHEME": "http",
			"FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
		}),
		Users: []laravel.UserProvider{laravel.Users[TUser](users)},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, cfg *config.Config) {
				route.Handle("GET /ticker", pkg.Page(&Ticker{}, vuka.Route("/ticker")))
				route.Handle("GET /snoop", pkg.Page(&Snoop{}, vuka.Route("/snoop")))
				route.Handle("GET /lobby", pkg.Page(&Lobby{}, vuka.Route("/lobby")))
				route.Get("/login-as", func(r *web.Request) *web.Response {
					u, _ := users.Find(r.Context(), "7")
					if err := auth.Login(r, u, false); err != nil {
						return web.Fail(err)
					}
					return web.Text("ok")
				})
			},
			Channels: func(channel *routing.Channels) {
				channel.Private("orders.{order}", func(r *web.Request, u *TUser) (bool, error) {
					return r.PathValue("order") == strconv.Itoa(u.ID), nil
				})
			},
		},
		Packages: []laravel.Package{pkg},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app)
	t.Cleanup(func() {
		srv.Close()
		pkg.Close(context.Background())
		app.Close()
	})
	return srv, pkg
}

func bcastGet(t *testing.T, client *http.Client, url string) (int, string) {
	t.Helper()
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return res.StatusCode, sb.String()
}

func bcastClient(t *testing.T, srv *httptest.Server) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	if code, body := bcastGet(t, client, srv.URL+"/login-as"); code != 200 {
		t.Fatalf("login: %d\n%s", code, body)
	}
	return client
}

// A broadcast on a channel the page subscribed to reaches the page over
// its live socket, through Reverb: the channel is authorised by the app's
// own callbacks, subscribed with a signature, and the page's Info gets the
// event.
func TestBroadcastReachesALivePage(t *testing.T) {
	reverb := newFakeReverb(t)
	srv, pkg := broadcastApp(t, reverb, "reverb")
	client := bcastClient(t, srv)

	code, page := bcastGet(t, client, srv.URL+"/ticker")
	if code != 200 {
		t.Fatalf("GET /ticker: %d\n%s", code, page)
	}
	eventually(t, "the subscriptions", func() bool { s, _, _, _ := reverb.saw(); return len(s) == 2 })
	subscribed, badAuth, _, _ := reverb.saw()
	if !slices.Contains(subscribed, "private-orders.7") || !slices.Contains(subscribed, "deploys") || len(badAuth) != 0 {
		t.Fatalf("subscribed %v, bad signatures %v", subscribed, badAuth)
	}

	// the page's live socket
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	u := strings.Replace(srv.URL, "http://", "ws://", 1) + "/_vuka/live?t=" + tokenOf(t, page)
	hdr := http.Header{}
	for _, c := range client.Jar.Cookies(mustURL(t, srv.URL)) {
		hdr.Add("Cookie", c.Name+"="+c.Value)
	}
	ws, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["error"] != nil {
		t.Fatalf("join: %v", m)
	}

	reverb.emit("private-orders.7", "OrderShipped", map[string]string{"Status": "shipped"})
	seen := false
	for i := 0; i < 8 && !seen; i++ {
		b, _ := json.Marshal(read(t, ctx, ws))
		seen = strings.Contains(string(b), "private-orders.7/OrderShipped/shipped")
	}
	if !seen {
		t.Fatal("the page never showed the broadcast")
	}

	// the same channel through the app's own side reaches no one else
	pkg.broadcasts.mu.Lock()
	n := pkg.broadcasts.counts["private-orders.7"]
	pkg.broadcasts.mu.Unlock()
	if n != 1 {
		t.Fatalf("pages following the channel: %d, want 1", n)
	}
}

func TestBroadcastRefusesWhatTheCallbacksRefuse(t *testing.T) {
	reverb := newFakeReverb(t)
	srv, _ := broadcastApp(t, reverb, "reverb")
	client := bcastClient(t, srv)

	if code, _ := bcastGet(t, client, srv.URL+"/snoop"); code == 200 {
		t.Fatal("a visitor got a page on another user's channel")
	}
	// a guest has no channel either
	if code, _ := bcastGet(t, &http.Client{}, srv.URL+"/ticker"); code == 200 {
		t.Fatal("a guest got a page on a private channel")
	}
	if code, _ := bcastGet(t, client, srv.URL+"/lobby"); code == 200 {
		t.Fatal("a presence channel was subscribed to")
	}
	time.Sleep(100 * time.Millisecond)
	if s, _, _, _ := reverb.saw(); len(s) != 0 {
		t.Fatalf("Reverb was asked for %v after every page was refused", s)
	}
}

// Without a Reverb connection a private channel can't be authorised, as it
// can't be for a browser; a public one is accepted and only hears what the
// program publishes itself.
func TestBroadcastWithoutReverb(t *testing.T) {
	reverb := newFakeReverb(t)
	srv, _ := broadcastApp(t, reverb, "log")
	client := bcastClient(t, srv)
	if code, _ := bcastGet(t, client, srv.URL+"/ticker"); code == 200 {
		t.Fatal("a private channel was authorised on the log connection")
	}
}

// The client signs its subscriptions again when the connection is lost.
func TestBroadcastResubscribesAfterAReconnect(t *testing.T) {
	reverb := newFakeReverb(t)
	srv, _ := broadcastApp(t, reverb, "reverb")
	client := bcastClient(t, srv)
	if code, body := bcastGet(t, client, srv.URL+"/ticker"); code != 200 {
		t.Fatalf("GET /ticker: %d\n%s", code, body)
	}
	eventually(t, "the first subscriptions", func() bool { s, _, _, _ := reverb.saw(); return len(s) == 2 })
	reverb.drop()
	eventually(t, "the second connection's subscriptions", func() bool { s, _, _, d := reverb.saw(); return d == 2 && len(s) == 4 })
	if _, badAuth, _, _ := reverb.saw(); len(badAuth) != 0 {
		t.Fatalf("bad signatures after the reconnect: %v", badAuth)
	}
}

// A page's topics follow the pages: the last one to leave a channel
// unsubscribes it.
func TestBroadcastsUnsubscribeWhenNoPageFollows(t *testing.T) {
	reverb := newFakeReverb(t)
	b := &broadcasts{
		connection: "reverb",
		settings:   config.BroadcastConnection{Driver: "reverb", Key: reverbKey, Secret: reverbSecret, URL: reverb.srv.URL},
		publish:    func(context.Context, string, any) error { return nil },
		logf:       t.Logf,
	}
	t.Cleanup(b.stop)
	ctx := context.Background()
	for _, s := range []string{"a", "b"} {
		if err := b.Subscribe(ctx, s, "deploys"); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Subscribe(ctx, "a", "deploys"); err != nil { // again: counted once
		t.Fatal(err)
	}
	eventually(t, "the subscription", func() bool { s, _, _, _ := reverb.saw(); return len(s) == 1 })
	b.Unsubscribe("a", "deploys")
	time.Sleep(50 * time.Millisecond)
	if _, _, gone, _ := reverb.saw(); len(gone) != 0 {
		t.Fatalf("unsubscribed %v while page b follows", gone)
	}
	b.Unsubscribe("b", "deploys")
	eventually(t, "the unsubscribe", func() bool { _, _, g, _ := reverb.saw(); return len(g) == 1 })
}
