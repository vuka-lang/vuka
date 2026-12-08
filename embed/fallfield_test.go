package vuka

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

type FallBox struct {
	Component
	Label       string
	Fallthrough Fallthrough
}

func fallBody(t *testing.T, comp, page string) string {
	t.Helper()
	app, err := New(Pages(fstest.MapFS{
		"chiphome.vuka.html":            {Data: []byte(`<main>` + page + `</main>`)},
		"components/fall-box.vuka.html": {Data: []byte(comp)},
	}), Components(&FallBox{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&ChipHome{Title: "T"}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux)
}

// A component that declares Fallthrough writes what its tag passed on
// where it likes, with the methods of ui.Fallthrough.
func TestFallthroughFieldMethods(t *testing.T) {
	body := fallBody(t,
		`<div {Fallthrough.Attrs()...} class={Fallthrough.Merge("card p-2 ", Label)}><b {Fallthrough.All()...}>{Fallthrough.Class()}|{Fallthrough.Has("id")}</b></div>`,
		`<components.FallBox label="x" class="mt-4 p-4" id="a" title="t"/>`)
	for _, want := range []string{`<div id="a" title="t" class="card x mt-4 p-4">`, `<b id="a" title="t" class="mt-4 p-4">mt-4 p-4|true</b>`} {
		if !strings.Contains(body, want) {
			t.Fatalf("no %q:\n%s", want, body)
		}
	}
}

func TestFallthroughFieldTakesEverything(t *testing.T) {
	body := fallBody(t, `<section><i {Fallthrough...}>{Label}</i></section>`, `<components.FallBox label="x" data-k="1"/>`)
	if !strings.Contains(body, `<section><i data-k="1">x</i></section>`) {
		t.Fatalf("the forward element takes nothing:\n%s", body)
	}
}

type LiveDlg struct {
	Component
	ID    AutoID
	Title string
	open  bool
}

func (d *LiveDlg) Toggle() error { d.open = !d.open; return nil }

// An AutoID prop of a live component a tag leaves out is its instance's id.
func TestAutoIDOfALiveComponent(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"chiphome.vuka.html":            {Data: []byte(`<main><components.LiveDlg title="a"/><components.LiveDlg title="b" id="confirm"/><components.LiveDlg title="c"/></main>`)},
		"components/live-dlg.vuka.html": {Data: []byte(`<dialog id={ID} aria-labelledby={ID.Suffix("title")}><h2 id={ID.Suffix("title")}>{Title}</h2><button onClick={Toggle()}>t</button></dialog>`)},
	}), Components(&LiveDlg{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&ChipHome{Title: "T"}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	re := regexp.MustCompile(`<dialog [^>]*?id="([^"]+)" aria-labelledby="([^"]+)"`)
	ms := re.FindAllStringSubmatch(body, -1)
	if len(ms) != 3 || ms[1][1] != "confirm" || ms[1][2] != "confirm-title" || ms[0][1] == ms[2][1] || ms[0][2] != ms[0][1]+"-title" || !strings.HasPrefix(ms[0][1], "vk-") {
		t.Fatalf("ids %v in\n%s", ms, body)
	}
}
