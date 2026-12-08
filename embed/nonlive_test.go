package vuka

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

type DocReport struct {
	Component
	Title string
}

func (r *DocReport) Mount(ctx context.Context) error { r.Title = "Q4"; return nil }

type DocLive struct{ Component }

func (r *DocLive) Add(ctx context.Context) error { return nil }

func TestNotLivePageIsADocument(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"docreport.vuka.html": {Data: []byte(`<main><h1>{Title}</h1></main>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&DocReport{}, Route("/report"), NotLive())
	body := getBody(t, h, "/report")
	if !strings.Contains(body, "<main><h1>Q4</h1></main>") {
		t.Fatalf("the page renders:\n%s", body)
	}
	for _, no := range []string{"data-vk-token", "data-vk-id", "live.js"} {
		if strings.Contains(body, no) {
			t.Fatalf("a document has no %s:\n%s", no, body)
		}
	}
	m, _ := app.Manifest(context.Background())
	if !strings.Contains(string(m), `"live":false`) {
		t.Fatalf("manifest:\n%s", m)
	}
}

func TestNotLiveRefusesWhatNeedsALivePage(t *testing.T) {
	fsys := fstest.MapFS{
		"doclive.vuka.html": {Data: []byte(`<button onClick={Add()}>add</button>`)},
	}
	app, err := New(Pages(fsys))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&DocLive{}, Route("/"), NotLive())
	if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "needs a live page") || !strings.Contains(err.Error(), "event Add") {
		t.Fatalf("%v", err)
	}
}
