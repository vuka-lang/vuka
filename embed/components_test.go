package vuka

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type CompHome struct {
	Component
	Rows []string
}

type Heading struct {
	Component
	Title  string
	NoBack bool
	Count  int
	Items  []string
}

var compFS = func() fstest.MapFS {
	return fstest.MapFS{
		"comphome.vuka.html":           {Data: []byte(`<components.Heading title="Hi" noBack count={3} items={Rows}/><components.Heading TITLE="Other"/><components.Plain label="p"/>`)},
		"components/heading.vuka.html": {Data: []byte(`<h1>{Title}</h1>`)},
		"components/plain.vuka.html":   {Data: []byte(`<i>{label}</i>`)},
	}
}

func compBody(t *testing.T, app *App, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("GET /: %d\n%s", res.StatusCode, b)
	}
	return string(b)
}

func compApp(t *testing.T, fsys fstest.MapFS, protos ...any) (*App, error) {
	t.Helper()
	app, err := New(Pages(fsys), Components(protos...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&CompHome{}, Route("/"))
	return app, app.Ready(context.Background())
}

func TestTypedComponentRenders(t *testing.T) {
	fsys := compFS()
	fsys["components/heading.vuka.html"] = &fstest.MapFile{Data: []byte("<h1>{Title}</h1><b>{Count}</b>\nif !NoBack {\n<u>back</u>\n}\nfor _, it := range Items {\n<s>{it}</s>\n}")}
	app, err := compApp(t, fsys, &Heading{})
	if err != nil {
		t.Fatal(err)
	}
	h := app.Page(&CompHome{}, Route("/"))
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	for _, want := range []string{"<h1>Hi</h1><b>3</b>", "<h1>Other</h1><b>0</b><u>back</u>", "<i>p</i>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("no %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<u>back</u><s>") || strings.Count(body, "<u>back</u>") != 1 {
		t.Fatalf("noBack hides the first's back link, the second shows it:\n%s", body)
	}
}

func TestTypedComponentErrors(t *testing.T) {
	cases := []struct {
		name, page, tpl, want string
	}{
		{"a bool given a string", `<components.Heading title="x" noBack="yes"/>`, `<h1>{Title}</h1>`, "NoBack is a bool"},
		{"a misspelt prop", `<components.Heading titel="x"/>`, `<h1>{Title}</h1>`, "did you mean Title"},
		{"an int given a string", `<components.Heading count="3"/>`, `<h1>{Title}</h1>`, "Count is a number"},
		{"a read of no field", `<components.Heading/>`, `<h1>{Titel}</h1>`, "no field of the component's struct"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fsys := compFS()
			fsys["comphome.vuka.html"] = &fstest.MapFile{Data: []byte(c.page)}
			fsys["components/heading.vuka.html"] = &fstest.MapFile{Data: []byte(c.tpl)}
			_, err := compApp(t, fsys, &Heading{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Ready = %v, want %q", err, c.want)
			}
		})
	}
}

func TestComponentPairsOnePlace(t *testing.T) {
	fsys := compFS()
	fsys["heading.vuka.html"] = &fstest.MapFile{Data: []byte(`<p>page</p>`)}
	_, err := compApp(t, fsys, &Heading{})
	if err == nil || !strings.Contains(err.Error(), "heading.vuka.html") || !strings.Contains(err.Error(), "components/heading.vuka.html") || !strings.Contains(err.Error(), "the page") {
		t.Fatalf("a struct with a page file and a component file: %v", err)
	}
	app, _ := New(Pages(compFS()), Components(&CompHome{}))
	app.Page(&CompHome{}, Route("/"))
	if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "no markup for component") {
		t.Fatalf("a component with no file: %v", err)
	}
}

type HelloBoth struct {
	Component
	Name string
}

func TestComponentRegisteredAlsoAsPage(t *testing.T) {
	fsys := fstest.MapFS{
		"helloboth.vuka.html":            {Data: []byte(`<p>{Name}</p>`)},
		"components/helloboth.vuka.html": {Data: []byte(`<p>{Name}</p>`)},
	}
	app, err := New(Pages(fsys), Components(&HelloBoth{}))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	app.Page(&HelloBoth{}, Route("/"), File("helloboth"))
	err = app.Ready(context.Background())
	if err == nil || !strings.Contains(err.Error(), "helloboth.vuka.html") || !strings.Contains(err.Error(), "components/helloboth.vuka.html") {
		t.Fatalf("one struct as a page and a component: %v", err)
	}
}

type Linked struct {
	Component
	Room URL[string]
}

type Bound struct {
	Component
	Q Bind[string]
}

func TestComponentRefusesWhatItCannotHold(t *testing.T) {
	for _, c := range []struct {
		proto any
		want  string
	}{
		{&Linked{}, "a vuka.URL"},
		{&Bound{}, "Bind and Stream belong to pages"},
	} {
		fsys := fstest.MapFS{
			"comphome.vuka.html": {Data: []byte(`<p>x</p>`)},
			"components/" + strings.ToLower(typeName(c.proto)) + ".vuka.html": {Data: []byte(`<p>x</p>`)},
		}
		_, err := compApp(t, fsys, c.proto)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%T: %v, want %q", c.proto, err, c.want)
		}
	}
}

func typeName(p any) string {
	s, _ := schemaOf(p, &depSet{})
	return s.typeName
}

type Signal struct {
	Component
	Open State[bool]
}

// A page holds its state in plain fields: State is a live component's own.
func TestPageRefusesState(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"signal.vuka.html": {Data: []byte(`<p>x</p>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	app.Page(&Signal{}, Route("/"))
	if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "a page keeps its state in plain fields") {
		t.Fatalf("a page with a State field: %v", err)
	}
}

type Greeted struct {
	Component
	First, Last string
}

func (g *Greeted) Full() string                          { return g.First + " " + g.Last }
func (g *Greeted) Initials(ctx context.Context) []string { return []string{g.First[:1], g.Last[:1]} }

// A value-returning method is read in markup like a field, computed after
// every call.
func TestComputedOnAPage(t *testing.T) {
	fsys := fstest.MapFS{"greeted.vuka.html": {Data: []byte("<p>{Full}</p>\nfor _, i := range Initials {\n<b>{i}</b>\n}")}}
	app, err := New(Pages(fsys))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	h := app.Page(&Greeted{First: "Ada", Last: "Lovelace"}, Route("/"))
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	for _, want := range []string{"<p>Ada Lovelace</p>", "<b>A</b>", "<b>L</b>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("no %q:\n%s", want, body)
		}
	}
}

type Shout struct {
	Component
	Text string
}

func (s *Shout) Loud() string { return strings.ToUpper(s.Text) + "!" }

// A component with a computed value is placed as an instance of its own, and
// shows it.
func TestComputedOnAComponent(t *testing.T) {
	fsys := fstest.MapFS{
		"comphome.vuka.html":         {Data: []byte(`<components.Shout text="hey"/>`)},
		"components/shout.vuka.html": {Data: []byte(`<b>{Text} {Loud}</b>`)},
	}
	app, err := compApp(t, fsys, &Shout{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&CompHome{}, Route("/")))
	if body := compBody(t, app, mux); !strings.Contains(body, "hey HEY!</b>") {
		t.Fatalf("a computed value:\n%s", body)
	}
}

type Toggle struct {
	Component
	Label string
	On    State[bool] `default:"true"`
}

func (c *Toggle) Flip(ctx context.Context) error { c.On.Set(!c.On.Get()); return nil }

// A live component's props are the plain fields; a State field is its own
// and starts from its default tag.
func TestLiveComponentFirstRenderAndManifest(t *testing.T) {
	fsys := fstest.MapFS{
		"comphome.vuka.html":          {Data: []byte(`<components.Toggle label="a"/>`)},
		"components/toggle.vuka.html": {Data: []byte("<i>{Label}</i>\nif On {\n<u>on</u>\n}\n<button onClick={Flip()}>f</button>")},
	}
	app, err := compApp(t, fsys, &Toggle{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&CompHome{}, Route("/")))
	if body := compBody(t, app, mux); !strings.Contains(body, "<i>a</i><u>on</u>") {
		t.Fatalf("the first render:\n%s", body)
	}
	m, err := app.Manifest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"embedded":true`, `"Label":{"kind":"string","prop":true}`, `"On":{"kind":"bool"}`, `"events":["Flip"]`} {
		if !strings.Contains(string(m), want) {
			t.Fatalf("the manifest lacks %s:\n%s", want, m)
		}
	}
}

type Slow struct {
	Component
	Rows []string `defer:"rows"`
}

func (s *Slow) LoadRows(ctx context.Context) error { return nil }

func TestComponentRefusesDeferredFields(t *testing.T) {
	fsys := fstest.MapFS{
		"comphome.vuka.html":        {Data: []byte(`<p>x</p>`)},
		"components/slow.vuka.html": {Data: []byte(`<p>x</p>`)},
	}
	_, err := compApp(t, fsys, &Slow{})
	if err == nil || !strings.Contains(err.Error(), "belongs to pages") {
		t.Fatalf("a deferred field of a component: %v", err)
	}
}
