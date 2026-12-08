package vuka

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/ui/v2/live/livetest"
)

type ReadsPage struct {
	Component
	Got string
}

func (p *ReadsPage) Pick(ctx context.Context, plain int, read string) error {
	p.Got = strings.Join([]string{string(rune('0' + plain)), read}, ":")
	return nil
}

// An argument the browser reads as the event fires (this.dataId) keeps its
// Push step with its read markers, where plain arguments are written whole in
// the event's name; both reach the method.
func TestBrowserReadArgument(t *testing.T) {
	noVerify(t)
	app, err := New(Pages(fstest.MapFS{"readspage.vuka.html": {Data: []byte(`<div><p>{Got}</p><button class="i" data-id="x9" onClick={Pick(7, this.dataId)}>b</button></div>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&ReadsPage{}, Route("/r"))
	b, err := app.ready(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m, err := host.DecodeManifest(b.manifest)
	if err != nil {
		t.Fatal(err)
	}
	ha, err := host.NewApp(m, b.br)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ha.NewSession(context.Background(), "/r")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	c, err := livetest.Join(s, 2)
	if err != nil {
		t.Fatal(err)
	}
	if h := c.HTML(); !strings.Contains(h, `data-vk-js-click=`) || !strings.Contains(h, `$read`) {
		t.Fatalf("a browser-read argument keeps its Push step:\n%s", h)
	}
	if err := c.Click(".i"); err != nil {
		t.Fatal(err)
	}
	if h := c.HTML(); !strings.Contains(h, "<p>7:x9</p>") {
		t.Fatalf("the method got the plain and the read argument:\n%s", h)
	}
}
