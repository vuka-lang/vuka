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

func TestAPageWithNothingLiveIsADocument(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"docreport.vuka.html": {Data: []byte(`<main><h1>{Title}</h1></main>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&DocReport{}, Route("/report"))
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
	if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "needs a live page") || !strings.Contains(err.Error(), "send node") {
		t.Fatalf("%v", err)
	}
}

// A page that sends an event, joins a socket; the report says which and why,
// and Live keeps one that could be a document live.
func TestPagesAreLiveOrDocumentsByWhatIsOnThem(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{
		"docreport.vuka.html": {Data: []byte(`<h1>{Title}</h1>`)},
		"doclive.vuka.html":   {Data: []byte(`<button onClick={Add()}>add</button>`)},
		"dockept.vuka.html":   {Data: []byte(`<p>kept</p>`)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&DocReport{}, Route("/report"))
	app.Page(&DocLive{}, Route("/live"))
	app.Page(&DocKept{}, Route("/kept"), Live())
	rep, err := app.Report(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rep {
		got = append(got, r.Route+" live="+map[bool]string{true: "yes", false: "no"}[r.Live]+" "+r.Why)
	}
	want := "/kept live=yes vuka.Live() | /live live=yes a send node in its markup | /report live=no "
	if strings.Join(got, " | ") != want {
		t.Fatalf("\n got %q\nwant %q", strings.Join(got, " | "), want)
	}
}

type DocKept struct{ Component }
