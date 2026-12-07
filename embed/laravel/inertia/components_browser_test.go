package vukainertia_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
)

type BrowserTally struct {
	vuka.Component
	Name  string
	Total vuka.State[int]
}

func (c *BrowserTally) Inc(ctx context.Context) error { c.Total.Set(c.Total.Get() + 1); return nil }

type BrowserBoard struct {
	vuka.Component
	Title string
}

func (b *BrowserBoard) Retitle(ctx context.Context) error { b.Title += "!"; return nil }

// Two instances of a live component in a real browser: each counts alone,
// the page's own event leaves their state, and every update is the
// component's patch.
func TestLiveComponentsInABrowser(t *testing.T) {
	fsys := fstest.MapFS{
		"browser-board.vuka.html": {Data: []byte(`<main>
  <h1 id="title">{Title}</h1>
  <button id="retitle" onClick={Retitle()}>retitle</button>
  <components.BrowserTally key="a" name="a"/>
  <components.BrowserTally key="b" name="b"/>
</main>`)},
		"components/browser-tally.vuka.html": {Data: []byte(`<section id={Name}>
  <b class="n">{Total}</b>
  <button class="inc" onClick={Inc()}>+</button>
</section>`)},
	}
	app, err := vuka.New(vuka.Pages(fsys), vuka.Components(&BrowserTally{}))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&BrowserBoard{Title: "board"}, vuka.Route("/")))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := launchChrome(t)
	p := c.open(t)
	p.goTo(srv.URL + "/")
	p.wait(`document.documentElement.getAttribute("data-vk-state") === "connected"`)
	text := func(id string) string { return p.str(`document.querySelector("#` + id + ` .n").textContent`) }
	click := func(id string) { p.eval(`document.querySelector("#` + id + ` .inc").click()`) }
	if text("a") != "0" || text("b") != "0" {
		t.Fatalf("a %s, b %s", text("a"), text("b"))
	}
	click("a")
	click("a")
	p.wait(`document.querySelector("#a .n").textContent === "2"`)
	if text("b") != "0" {
		t.Fatalf("b changed with a: %s", text("b"))
	}
	click("b")
	p.wait(`document.querySelector("#b .n").textContent === "1"`)
	p.eval(`document.querySelector("#retitle").click()`)
	p.wait(`document.querySelector("#title").textContent === "board!"`)
	if text("a") != "2" || text("b") != "1" {
		t.Fatalf("the page's event reset the instances: a %s, b %s", text("a"), text("b"))
	}
	if got := p.str(`window.__logs || ""`); got != "" {
		t.Fatalf("the console: %s", got)
	}
}
