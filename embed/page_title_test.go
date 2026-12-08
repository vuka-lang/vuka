package vuka

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

type TitledPage struct {
	Component
	Name  string
	Count int
}

func (p *TitledPage) Title() string { return "Orders of " + p.Name }
func (p *TitledPage) Crumbs() []Crumb {
	return []Crumb{{Label: "Home", Href: "/"}, {Label: "Orders"}}
}
func (p *TitledPage) Mount(ctx context.Context) error { p.Name = "Ada"; return nil }
func (p *TitledPage) Add(ctx context.Context) error   { p.Count++; return nil }

func TestPageTitleAndCrumbsAreInTheManifest(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"titledpage.vuka.html": {Data: []byte(`<h1>{Name}</h1>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&TitledPage{}, Route("/orders"))
	mf, err := app.Manifest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"title_call":true`, `"crumbs_call":true`} {
		if !strings.Contains(string(mf), want) {
			t.Fatalf("no %s in the manifest:\n%s", want, mf)
		}
	}
}

type BadTitle struct{ Component }

func (p *BadTitle) Title(prefix string) string { return prefix }

func TestPageTitleMustTakeNoArguments(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"badtitle.vuka.html": {Data: []byte(`x`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&BadTitle{}, Route("/"))
	if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "Title takes no arguments") {
		t.Fatalf("%v", err)
	}
}

func TestFirstDocumentTitleIsThePagesTitleMethod(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"titledpage.vuka.html": {Data: []byte(`<h1>{Name}</h1>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&TitledPage{}, Route("/orders"))
	body := getBody(t, h, "/orders")
	// Title runs before the mount, as a Go page's does: Name isn't set yet
	if !strings.Contains(body, "<title>Orders of </title>") {
		i := strings.Index(body, "<title")
		t.Fatalf("the document's <title> is the page's Title method: %s", body[i:min(len(body), i+80)])
	}
}
