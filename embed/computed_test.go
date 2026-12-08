package vuka

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2/live/host"
)

type testCrumb struct {
	Href  string
	Label string
}

// CompHome-like page with computed methods.
type CrumbPage struct {
	Component
	Path  string
	Names []string
}

func (p *CrumbPage) Crumbs() []testCrumb {
	return []testCrumb{{"/", "Home"}, {p.Path, strings.ToUpper(p.Path[1:])}}
}
func (p *CrumbPage) IsActive(path string) bool { return p.Path == path }
func (p *CrumbPage) Count() (int, error)       { return len(p.Names), nil }
func (p *CrumbPage) Save() error               { return nil }

// A props-only component with a computed method stays stateless.
type Banner struct {
	Component
	Title string
	Tags  []string
}

func (b *Banner) Shout() string            { return strings.ToUpper(b.Title) }
func (b *Banner) Joined(sep string) string { return strings.Join(b.Tags, sep) }

// A live component's computed method reads its own state, an unexported field.
type Switch struct {
	Component
	Label string
	on    bool
}

func (s *Switch) Flip() error { s.on = !s.on; return nil }
func (s *Switch) Word() string {
	if s.on {
		return "on:" + s.Label
	}
	return "off:" + s.Label
}

func computedApp(t *testing.T, fsys fstest.MapFS, comps ...any) (*App, http.Handler) {
	t.Helper()
	app, err := New(Pages(fsys), Components(comps...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&CrumbPage{Path: "/users", Names: []string{"a", "b"}}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return app, mux
}

func TestComputedMethodsOfAPage(t *testing.T) {
	_, mux := computedApp(t, fstest.MapFS{"crumbpage.vuka.html": {Data: []byte(
		"<p class=\"c\">{Crumbs()}</p>\n<p class=\"n\">{Count()}</p>\nif IsActive(\"/users\") {\n<b>active</b>\n}\nif IsActive(\"/other\") {\n<b>other</b>\n}\n<i>{IsActive(Path)}</i>")}})
	body := compBody(t, nil, mux)
	for _, want := range []string{`{&#34;Href&#34;:&#34;/&#34;,&#34;Label&#34;:&#34;Home&#34;}`, `&#34;Label&#34;:&#34;USERS&#34;`, `<p class="n">2</p>`, "<b>active</b>", "<i>true</i>"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "<b>other</b>") {
		t.Errorf("a false method's branch rendered\n%s", body)
	}
}

func TestComputedMethodsOfAStatelessComponent(t *testing.T) {
	fsys := fstest.MapFS{
		"crumbpage.vuka.html":         {Data: []byte(`<components.Banner title="hi" tags={Names}/><components.Banner title="yo"/>`)},
		"components/banner.vuka.html": {Data: []byte(`<h1>{Shout()}</h1><u>{Joined("+")}</u>`)},
	}
	app, mux := computedApp(t, fsys, &Banner{})
	body := compBody(t, app, mux)
	for _, want := range []string{"<h1>HI</h1><u>a+b</u>", "<h1>YO</h1><u></u>"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
	m, err := app.Manifest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(m), `"embedded":true`) {
		t.Errorf("a component with a computed method alone is live:\n%s", m)
	}
	if !strings.Contains(string(m), `"call":"Shout","self":true,"on":"components.Banner"`) {
		t.Errorf("no self call in the manifest:\n%s", m)
	}
}

func TestComputedMethodsOfALiveComponentReadItsState(t *testing.T) {
	fsys := fstest.MapFS{
		"crumbpage.vuka.html":         {Data: []byte(`<components.Switch label="x"/>`)},
		"components/switch.vuka.html": {Data: []byte("<p>{Word()}</p><button onClick={Flip()}>f</button>")},
	}
	app, mux := computedApp(t, fsys, &Switch{})
	if body := compBody(t, app, mux); !strings.Contains(body, "<p>off:x</p>") {
		t.Fatalf("%s", body)
	}
}

// A method that returns an error alone is an event, not computed.
func TestComputedMethodsAreNotEvents(t *testing.T) {
	s, err := schemaOf(&CrumbPage{}, &depSet{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.computedNames(), ","); got != "Count,Crumbs,IsActive" {
		t.Errorf("computed: %s", got)
	}
	if _, ok := s.events["Save"]; !ok {
		t.Errorf("Save isn't an event: %v", eventNames(s))
	}
	if _, ok := s.events["Crumbs"]; ok {
		t.Error("Crumbs is an event")
	}
}

// The method runs on the struct the request's state makes: a live
// component's own state comes back as it was kept.
func TestComputedMethodRunsOnTheRequestsState(t *testing.T) {
	fsys := fstest.MapFS{
		"crumbpage.vuka.html":         {Data: []byte(`<components.Switch label="x"/>`)},
		"components/switch.vuka.html": {Data: []byte("<p>{Word()}</p><button onClick={Flip()}>f</button>")},
	}
	app, _ := computedApp(t, fsys, &Switch{})
	br := app.built.Load().br
	res, err := br.Call(t.Context(), host.CallRequest{Self: true, Component: "components.Switch", Name: "Word", State: map[string]any{"Label": "y", "on": true}})
	if err != nil || res.Value != "on:y" {
		t.Fatalf("%v %v", res.Value, err)
	}
	if _, err := br.Call(t.Context(), host.CallRequest{Self: true, Component: "components.Switch", Name: "Flip"}); err == nil {
		t.Fatal("an event was called as a computed method")
	}
	if _, err := br.Call(t.Context(), host.CallRequest{Self: true, Component: "nope", Name: "Word"}); err == nil {
		t.Fatal("an unknown component")
	}
}
