package vuka

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2"
)

type KitHome struct {
	Component
	Rows []KitRow
	Note string
}

type KitRow struct {
	ID   int
	Name string
}

func (p *KitHome) Pick(ctx context.Context) error   { return nil }
func (p *KitHome) Remove(ctx context.Context) error { return nil }

func goHTML(t *testing.T, n ui.Node) string {
	t.Helper()
	var b strings.Builder
	if err := n.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The kit tags this build adds render as the Go kit renders them: the same
// bytes, in the page the engine sends.
func TestKitCoverageRendersAsGo(t *testing.T) {
	fsys := fstest.MapFS{"kithome.vuka.html": {Data: []byte(`<main>
<ui.Drawer title="Order" side="left" class="wide"><p>{Note}</p></ui.Drawer>
<ui.Popover><slot:title>Help</slot:title><p>hi</p></ui.Popover>
<ui.Modal ref="m" title="T" icon={ui.Icon("plus", "size-4")} open/>
<ui.Tabs><slot:tab label="A" href="/a" active count={3}/><slot:tab label="B" href="/b" icon="users"/></ui.Tabs>
</main>`)}}
	app, err := New(Pages(fsys))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&KitHome{Note: "n"}, Route("/"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	for name, n := range map[string]ui.Node{
		"drawer":  ui.Drawer{Title: ui.Text("Order"), Side: "left", Class: "wide", Children: ui.El("p", nil, ui.Text("n"))},
		"popover": ui.Popover{Title: ui.Text("Help"), Children: ui.El("p", nil, ui.Text("hi"))},
		"modal":   ui.Modal{Ref: "m", Title: ui.Text("T"), Icon: ui.Icon("plus", "size-4"), Open: true},
		"tabs": ui.Tabs{Tabs: []ui.Tab{
			{Label: "A", Href: "/a", Active: true, Count: ui.Count(3)},
			{Label: "B", Href: "/b", Icon: "users"},
		}},
	} {
		if want := goHTML(t, n); !strings.Contains(body, want) {
			t.Errorf("%s: the page lacks the Go kit's HTML\nwant %s\nin   %s", name, want, body)
		}
	}
}

// Handlers a kit tag renders inside a keyed loop are named by the item's
// key, as a Go page's are, and a Tab's on is the page's event.
func TestKitKeyedHandlerIDs(t *testing.T) {
	fsys := fstest.MapFS{"kithome.vuka.html": {Data: []byte(`<ul>
for _, r := range Rows {
<li key={r.ID}><ui.Button on={Remove}>x</ui.Button><ui.Button on={Pick}>y</ui.Button></li>
}
</ul>
<ui.Tabs><slot:tab label="A" on={Pick}/></ui.Tabs>`)}}
	app, err := New(Pages(fsys))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&KitHome{Rows: []KitRow{{7, "a"}, {9, "b"}}}, Route("/"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	body := compBody(t, app, mux)
	for _, want := range []string{`data-vk-on-click="c1:7:0"`, `data-vk-on-click="c1:7:1"`, `data-vk-on-click="c1:9:0"`, `data-vk-on-click="c1:9:1"`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in\n%s", want, body)
		}
	}
}
