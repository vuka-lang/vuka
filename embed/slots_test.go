package vuka

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
)

type SlTask struct{ Title string }
type SlPerson struct{ Name, Email string }
type SlOrder struct {
	ID     int
	Number string
}

type SlPage struct {
	Component
	Title  string
	Count  int
	Open   []SlTask
	People []SlPerson
	Orders []SlOrder
}

type SlNotice struct {
	Component
	Title     string
	Important bool
	Children  Node
}

type SlAdmin struct {
	Component
	Title    string
	Actions  Node
	Children Node
}

type SlList struct {
	Component
	Items []SlTask
	Row   func(SlTask, int) Node
}

type SlColumn struct {
	Header Node
	Cell   func(SlOrder, int) Node
	Align  string
}

type SlGrid struct {
	Component
	Rows    []SlOrder
	Columns []SlColumn
	Actions func(SlOrder) Node
}

type SlDialog struct {
	Component
	Title    string
	Actions  Node
	Children Node
}

type SlPanel struct {
	Component
	Footer   Node
	Children Node
}

type SlCard struct {
	Component
	Header   Node `vuka:"required"`
	Children Node `vuka:"required"`
	Footer   Node
}

type SlWrap struct {
	Component
	Actions Node
}

type SlWrap2 struct {
	Component
	Actions Node
}

var slotProtos = map[string]any{"notice": &SlNotice{}, "admin": &SlAdmin{}, "list": &SlList{}, "grid": &SlGrid{}, "dialog": &SlDialog{}, "panel": &SlPanel{}, "card": &SlCard{}, "wrap": &SlWrap{}, "wrap2": &SlWrap2{}}

type slotCase struct {
	Name       string `json:"name"`
	Components []struct {
		Name   string `json:"name"`
		Markup string `json:"markup"`
	} `json:"components"`
	Page     string `json:"page"`
	Want     string `json:"want"`
	Err      string `json:"err"`
	ErrText  string `json:"errText"`
	EmbedErr string `json:"embedErr"`
}

func loadSlotCases(t *testing.T) []slotCase {
	t.Helper()
	raw, err := os.ReadFile("../transpile/testdata/complang/slots.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []slotCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

var slotTag = regexp.MustCompile(`(components\.|<|</)([A-Z]\w*)`)

func slotMarkup(s string) string {
	return slotTag.ReplaceAllStringFunc(s, func(m string) string {
		sub := slotTag.FindStringSubmatch(m)
		if _, ok := slotProtos[strings.ToLower(sub[2])]; !ok {
			return m
		}
		return sub[1] + "Sl" + sub[2]
	})
}

func slotApp(t *testing.T, markup string, names []string, comps map[string]string) (*App, http.Handler, error) {
	t.Helper()
	fsys := fstest.MapFS{"slpage.vuka.html": {Data: []byte("<main>\n" + slotMarkup(markup) + "\n</main>")}}
	var protos []any
	for _, n := range names {
		fsys["components/sl-"+n+".vuka.html"] = &fstest.MapFile{Data: []byte(slotMarkup(comps[n]))}
		protos = append(protos, slotProtos[n])
	}
	app, err := New(Pages(fsys), Components(protos...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	page := &SlPage{Title: "Page title", Count: 3, Open: []SlTask{{"one"}, {"two"}}, People: []SlPerson{{"Ann", "ann@x.io"}, {"Bob", "bob@x.io"}}, Orders: []SlOrder{{7, "A-7"}, {9, "B-9"}}}
	h := app.Page(page, Route("/"))
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return app, mux, app.Ready(context.Background())
}

func slotCaseApp(t *testing.T, c slotCase) (*App, http.Handler, error) {
	var names []string
	comps := map[string]string{}
	for _, comp := range c.Components {
		names = append(names, comp.Name)
		comps[comp.Name] = comp.Markup
	}
	return slotApp(t, c.Page, names, comps)
}

var slotMain = regexp.MustCompile(`(?s)<main[^>]*>(.*)</main>`)

func TestSlotsRenderAsGo(t *testing.T) {
	for _, c := range loadSlotCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			app, h, err := slotCaseApp(t, c)
			if c.Err != "" {
				want := c.ErrText
				if c.EmbedErr != "" {
					want = c.EmbedErr
				}
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("Ready = %v, want %q", err, want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			body := compBody(t, app, h)
			m := slotMain.FindStringSubmatch(body)
			if m == nil {
				t.Fatalf("no <main> in\n%s", body)
			}
			if got := strings.TrimSpace(m[1]); got != c.Want {
				t.Fatalf("got  %s\nwant %s", got, c.Want)
			}
		})
	}
}

type SlLive struct {
	Page
	Count int
}

func (p *SlLive) Add(ctx context.Context, n int) error {
	p.Count += n
	return nil
}

type SlTally struct {
	Component
	Label   string
	Actions Node
	n       int
}

func (c *SlTally) Bump(ctx context.Context) error {
	c.n++
	return nil
}

// liveSlots serves a live page placing components, joins its socket and
// runs the click chain of the element holding marker, returning each
// reply that carried want.
func liveSlots(t *testing.T, markup string, comps map[string]string, protos []any, marker string, want ...string) []string {
	t.Helper()
	fsys := fstest.MapFS{"sllive.vuka.html": {Data: []byte(markup)}}
	for n, m := range comps {
		fsys["components/sl-"+n+".vuka.html"] = &fstest.MapFile{Data: []byte(m)}
	}
	app, err := New(Pages(fsys), Components(protos...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&SlLive{}, Route("/")))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	page := string(b)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/_vuka/live?t="+joinInfo(t, page), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send(t, ctx, ws, map[string]any{"type": "join", "ref": 1, "v": 2})
	if m := read(t, ctx, ws); m["type"] == "error" {
		t.Fatalf("join refused: %v", m)
	}
	var replies []string
	for i, h := range chainOf(t, page, marker) {
		send(t, ctx, ws, map[string]any{"type": "event", "ref": 2 + i, "target": h.H, "event": "click", "args": h.Args})
		var got string
		for j := 0; j < 6 && !strings.Contains(got, want[i]); j++ {
			m, _ := json.Marshal(read(t, ctx, ws))
			got += string(m)
		}
		if !strings.Contains(got, want[i]) {
			t.Fatalf("event %d: no %s in %s", i, want[i], got)
		}
		replies = append(replies, got)
	}
	return replies
}

// A slot's content is the writer's: its handler runs the page's event, and
// the page's render shows the new count inside the slot.
func TestSlotHandlerRunsTheWritersEvent(t *testing.T) {
	liveSlots(t, `<main><components.SlAdmin title="T"><slot:actions><b class="n">{Count}</b><button class="add" onClick={Add(5)}>+</button></slot:actions></components.SlAdmin></main>`,
		map[string]string{"admin": `<div>{Actions}{Children}</div>`}, []any{&SlAdmin{}}, `class="add"`, `5`)
}

// A live component keeps its own state while its parent renders the slot's
// content again, and the component's own event leaves the content as it was.
func TestLiveComponentSlotFollowsParent(t *testing.T) {
	replies := liveSlots(t, `<main><components.SlTally label="x"><slot:actions><i>count {Count}</i><button class="add" onClick={Add(2)}>+</button></slot:actions></components.SlTally></main>`,
		map[string]string{"tally": `<b>{n}</b><div>{Actions}</div><button class="bump" onClick={Bump()}>b</button>`}, []any{&SlTally{}}, `class="add"`, `{"0":"2"}`)
	if len(replies) != 1 {
		t.Fatal(replies)
	}
}
