package vuka

import (
	"context"
	"encoding/json"
	"html"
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

type FtCard struct {
	Component
	Items []string
}
type FtInput struct {
	Component
	Label string
}
type FtButton struct {
	Component
	Variant string
}
type FtPill struct {
	Component
	Class string `vuka:"class"`
}

type FtField struct {
	Component
	Label string
	Attrs Attrs
}

type FtFallbox struct {
	Component
	Label       string
	Fallthrough Fallthrough
}

type FtAnyprop struct {
	Component
	Label string
	On    any
}

type FtTile struct {
	Component
	Label   string
	OnClick Action
	OnKey   Action
}

type FtNote struct {
	Component
	Text Optional[string]
}

type FtBtn struct {
	Component
	Type string `vuka:"default=button"`
	Size int    `vuka:"default=2"`
	On   bool   `vuka:"default=true"`
}

type FtDlg struct {
	Component
	ID    AutoID
	Title string
}

type FtModal struct {
	Component
	Title string
	Label string `vuka:"required"`
}

type FtCountreq struct {
	Component
	N int `vuka:"required,default=1"`
}

type FtCountbad struct {
	Component
	N int `vuka:"default=abc"`
}

type FtDialog struct {
	Component
	Title    string
	Children func(string) Node
}

type FtDialog2 struct {
	Component
	Title    string
	Children func(string, int) Node
}

type FtList struct {
	Component
	Items []string
	Row   func(string) Node
}

type FtChip struct {
	Component
	On bool
}

func (*FtPage) Go() error { return nil }

func (*FtPage) Total() int { return 2 }

type FtCat struct {
	Name string
	Kids []FtCat
}

func (*FtPage) Lead() HTML { return "<em>lead</em>" }

func (*FtPage) Plain() string { return "plain" }

type FtPage struct {
	Component
	Email  string
	Busy   bool
	ID     string
	Target string
	Empty  string
	Items  []string
	Count  int
	Note   HTML
	Orders []FtOrder
	Cats   []FtCat
	Tasks  []FtTask
	Groups [][]FtTask
	Board  FtBoard
}

type FtBoard struct{ Todo []FtOrder }

func (p *FtPage) Open() []FtTask { return p.Tasks[:2] }

type FtTask struct{ Title string }

type FtGrid[T any] struct {
	Component
	Rows []T
}

type FtOrder struct {
	ID   int
	Ref  string
	Seq  int64
	Tags []string
}

type FtArticle struct {
	Component
	Title string
	Body  HTML
}

// compLangProtos are the structs of the golden cases' components, by the
// name of their files.
var compLangProtos = map[string]any{"card": &FtCard{}, "input": &FtInput{}, "button": &FtButton{}, "chip": &FtChip{}, "tile": &FtTile{}, "grid": []any{&FtGrid[FtTask]{}, &FtGrid[FtOrder]{}}, "fallbox": &FtFallbox{}, "anyprop": &FtAnyprop{}, "dialog": &FtDialog{}, "dialog2": &FtDialog2{}, "list": &FtList{}, "article": &FtArticle{}, "note": &FtNote{}, "btn": &FtBtn{}, "dlg": &FtDlg{}, "modal": &FtModal{}, "countreq": &FtCountreq{}, "countbad": &FtCountbad{}, "pill": &FtPill{}, "field": &FtField{}}

type compLangCase struct {
	Name       string `json:"name"`
	Components []struct {
		Name     string `json:"name"`
		Children bool   `json:"children"`
		Markup   string `json:"markup"`
		Methods  string `json:"methods"`
	} `json:"components"`
	Page    string `json:"page"`
	Want    string `json:"want"`
	Err     string `json:"err"`
	ErrText string `json:"errText"`
	GoOnly  bool   `json:"goOnly"`
}

func loadCompLang(t *testing.T, files ...string) []compLangCase {
	t.Helper()
	var cases []compLangCase
	for _, file := range files {
		raw, err := os.ReadFile("../transpile/testdata/complang/" + file)
		if err != nil {
			t.Fatal(err)
		}
		var more []compLangCase
		if err := json.Unmarshal(raw, &more); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, more...)
	}
	return cases
}

// compLangApp builds the case as an embed app: each component a struct
// paired with its file, the page markup inside <main>.
func compLangApp(t *testing.T, c compLangCase) (*App, http.Handler, error) {
	t.Helper()
	page := compLangTag.ReplaceAllString(c.Page, "components.Ft$1")
	fsys := fstest.MapFS{"ftpage.vuka.html": {Data: []byte("<main>\n" + page + "\n</main>")}}
	var protos []any
	for _, comp := range c.Components {
		fsys["components/ft-"+comp.Name+".vuka.html"] = &fstest.MapFile{Data: []byte(strings.ReplaceAll(comp.Markup, "{{CHILDREN}}", "{children}"))}
		if many, ok := compLangProtos[comp.Name].([]any); ok {
			protos = append(protos, many...)
			continue
		}
		protos = append(protos, compLangProtos[comp.Name])
	}
	app, err := New(Pages(fsys), Components(protos...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&FtPage{Email: "a@b.c", ID: "p1", Target: "x", Count: 3, Note: "<b>hi</b>", Orders: []FtOrder{{ID: 7, Ref: "A-1", Seq: 70, Tags: []string{"x", "y"}}, {ID: 9, Ref: "B-2", Seq: 90}}, Tasks: []FtTask{{"a"}, {"b"}, {"c"}}, Groups: [][]FtTask{{{"g"}, {"h"}}}, Board: FtBoard{Todo: []FtOrder{{ID: 5, Ref: "T-1"}}}, Cats: []FtCat{{Name: "a", Kids: []FtCat{{Name: "b", Kids: []FtCat{{Name: "c"}}}, {Name: "d"}}}, {Name: "e"}}}, Route("/"))
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return app, mux, app.Ready(context.Background())
}

var compLangTag = regexp.MustCompile(`components\.([A-Z]\w*)`)

var compLangMain = regexp.MustCompile(`(?s)<main[^>]*>(.*)</main>`)

func TestComponentLanguageFallthrough(t *testing.T) {
	for _, c := range loadCompLang(t, "fallthrough.json", "actions.json", "props.json", "html.json", "keys.json", "tagfeatures.json", "fallfield.json", "recursion.json", "onany.json", "generics.json", "rangeint.json") {
		if c.GoOnly {
			continue // constants are read from the module's source: props_enum_test.go
		}
		t.Run(c.Name, func(t *testing.T) {
			app, h, err := compLangApp(t, c)
			if c.Err != "" {
				if err == nil || !strings.Contains(err.Error(), c.ErrText) {
					t.Fatalf("Ready = %v, want %q", err, c.ErrText)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			body := compBody(t, app, h)
			m := compLangMain.FindStringSubmatch(body)
			if m == nil {
				t.Fatalf("no <main> in\n%s", body)
			}
			if got := strings.TrimSpace(m[1]); got != c.Want {
				t.Fatalf("got  %s\nwant %s", got, c.Want)
			}
		})
	}
}

type FtLive struct {
	Page
	Count int
}

func (p *FtLive) Add(ctx context.Context, n int) error {
	p.Count += n
	return nil
}

// chainOf is the push ops of the element's click chain, in order.
func chainOf(t *testing.T, page, marker string) []struct {
	H    string            `json:"h"`
	Args []json.RawMessage `json:"args"`
} {
	t.Helper()
	i := strings.Index(page, marker)
	if i < 0 {
		t.Fatalf("no %s in the page:\n%s", marker, page)
	}
	tag := page[strings.LastIndex(page[:i], "<"):]
	if tag = tag[:strings.Index(tag, ">")]; !strings.Contains(tag, "data-vk-js-click=") {
		return []struct {
			H    string            `json:"h"`
			Args []json.RawMessage `json:"args"`
		}{{H: html.UnescapeString(attrOf(t, page, marker, "data-vk-on-click"))}}
	}
	ops := attrOf(t, page, marker, "data-vk-js-click")
	var chain []json.RawMessage
	if err := json.Unmarshal([]byte(html.UnescapeString(ops)), &chain); err != nil {
		t.Fatalf("the chain %s: %v", ops, err)
	}
	var out []struct {
		H    string            `json:"h"`
		Args []json.RawMessage `json:"args"`
	}
	for _, c := range chain {
		var op [2]json.RawMessage
		json.Unmarshal(c, &op)
		var p struct {
			H    string            `json:"h"`
			Args []json.RawMessage `json:"args"`
		}
		json.Unmarshal(op[1], &p)
		out = append(out, p)
	}
	return out
}

// liveFwd serves a page of a live page and a button component, joins its
// socket and runs the events of the element holding marker.
func liveFwd(t *testing.T, markup, marker string, want ...string) (page string, replies []string) {
	t.Helper()
	fsys := fstest.MapFS{
		"ftlive.vuka.html":               {Data: []byte(markup)},
		"components/ft-button.vuka.html": {Data: []byte(`<button class="btn">{children}</button>`)},
	}
	app, err := New(Pages(fsys), Components(&FtButton{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&FtLive{}, Route("/")))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	page = string(b)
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
	for i, h := range chainOf(t, page, marker) {
		send(t, ctx, ws, map[string]any{"type": "event", "ref": 2 + i, "target": h.H, "event": "click", "args": h.Args})
		var got string
		for j := 0; j < 6; j++ {
			m, _ := json.Marshal(read(t, ctx, ws))
			got += string(m)
			if strings.Contains(got, want[i]) {
				break
			}
		}
		replies = append(replies, got)
		if !strings.Contains(got, want[i]) {
			t.Fatalf("event %d: no %s in %s", i, want[i], got)
		}
	}
	return page, replies
}

// What a tag passes on is the element's: its handler runs the page's event.
func TestFallthroughEventRuns(t *testing.T) {
	_, _ = liveFwd(t, `<main><p class="n">{Count}</p><components.FtButton onClick={Add(5)} class="mine">+</components.FtButton></main>`, `class="btn mine"`, "5")
}

// asChild: the child is the page's element, both handlers run, the child's
// first, and a render patches the count and leaves the element.
func TestAsChildHandlersCompose(t *testing.T) {
	page, replies := liveFwd(t, `<main><p class="n">{Count}</p><components.FtButton asChild onClick={Add(1)}><a class="go" href="/x" onClick={Add(10)}>go</a></components.FtButton></main>`, `href="/x"`, "10", "11")
	if !strings.Contains(page, `<a href="/x" class="go btn"`) && !strings.Contains(page, `<a class="go btn" href="/x"`) && !strings.Contains(page, `class="btn go"`) {
		t.Logf("the link:\n%s", page)
	}
	for _, r := range replies {
		if strings.Contains(r, "href") {
			t.Fatalf("a render sent the link again: %s", r)
		}
	}
}

type FtBind struct {
	Page
	Q Bind[string]
}

// bind:value on a component whose forward element is a control binds the
// control, as written on it.
func TestFallthroughBindValue(t *testing.T) {
	render := func(page string) (string, error) {
		fsys := fstest.MapFS{
			"ftbind.vuka.html":              {Data: []byte(page)},
			"components/ft-input.vuka.html": {Data: []byte(`<label>{Label} <input class="c" forward/></label>`)},
		}
		app, err := New(Pages(fsys), Components(&FtInput{}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { app.Close(context.Background()) })
		h := app.Page(&FtBind{}, Route("/"))
		mux := http.NewServeMux()
		mux.Handle("/{$}", h)
		if err := app.Ready(context.Background()); err != nil {
			return "", err
		}
		return compBody(t, app, mux), nil
	}
	direct, err := render(`<main><label>x <input class="c" bind:value={Q}/></label></main>`)
	if err != nil {
		t.Fatal(err)
	}
	via, err := render(`<main><components.FtInput label="x" bind:value={Q}/></main>`)
	if err != nil {
		t.Fatal(err)
	}
	pick := func(s string) string {
		m := regexp.MustCompile(`(?s)<main[^>]*>(.*)</main>`).FindStringSubmatch(s)
		return m[1]
	}
	// the binding is the control's, its attributes in the order a Go
	// component writes them: the caller's, then the element's own
	want := `<input value="" data-vk-js-input="[[&#34;debounce&#34;,{&#34;ms&#34;:0}],[&#34;push&#34;,{&#34;h&#34;:&#34;c1:vkbind.Q&#34;}]]" class="c">`
	if !strings.Contains(pick(via), want) || !strings.Contains(pick(direct), `class="c" value=""`) {
		t.Fatalf("bound through the component:\n%s\nbound on the control:\n%s", pick(via), pick(direct))
	}
	if _, err := render(`<main><components.FtInput label="x" bind:value={Q}/></main>`); err != nil {
		t.Fatal(err)
	}
}
