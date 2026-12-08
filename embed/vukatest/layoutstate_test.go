package vukatest_test

import (
	"context"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	"github.com/vuka-lang/vuka/embed/v2/vukatest"
)

type SideShell struct {
	vuka.Component
	open vuka.State[bool] `default:"true"`
}

type PageA struct{ vuka.Component }
type PageB struct{ vuka.Component }

// A layout's browser state flips in the browser with no frame sent over the
// socket, and survives a navigation to another page of the same layout.
func TestLayoutStateFlipsInTheBrowserAndSurvivesNavigation(t *testing.T) {
	fsys := fstest.MapFS{
		"layouts/sideshell.vuka.html": {Data: []byte(`<nav><button onClick={open = !open}>menu</button><i id="side" hidden={!open}>side</i></nav>{children}`)},
		"pagea.vuka.html":             {Data: []byte(`<main><p id="where">a</p><ui.Link href="/b">to b</ui.Link></main>`)},
		"pageb.vuka.html":             {Data: []byte(`<main><p id="where">b</p></main>`)},
	}
	app, err := vuka.New(vuka.Pages(fsys), vuka.LayoutStructs(&SideShell{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/a", app.Page(&PageA{}, vuka.Route("/a"), vuka.Layouts("sideshell")))
	mux.Handle("/b", app.Page(&PageB{}, vuka.Route("/b"), vuka.Layouts("sideshell")))

	b := vukatest.Browse(t, mux, "/a")
	b.Expect("#side").Visible()
	b.Eval(`window.__sent = 0; const s = WebSocket.prototype.send; WebSocket.prototype.send = function (d) { window.__sent++; return s.call(this, d) }; true`, nil)
	b.Click("menu")
	sideHidden(t, b)
	var sent int
	b.Eval(`window.__sent`, &sent)
	if sent != 0 {
		t.Fatalf("flipping the layout's state sent %d frames over the socket", sent)
	}
	b.Click("to b")
	b.Expect("#where").Text("b")
	sideHidden(t, b)
	b.Eval(`window.__sent`, &sent)
	if sent == 0 {
		t.Fatal("the counter saw no frame: the navigation went over the socket, so the hook is not counting")
	}
}

func sideHidden(t *testing.T, b *vukatest.Browser) {
	t.Helper()
	b.Wait("the side panel to be hidden", func() bool {
		var hidden bool
		b.Eval(`document.querySelector('#side').hidden`, &hidden)
		return hidden
	})
}
