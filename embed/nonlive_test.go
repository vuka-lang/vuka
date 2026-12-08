package vuka

import (
	"context"
	"strings"
	"sync/atomic"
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

type PartReport struct {
	Component
	Region string
}

type PartStats struct{ Open int }

func (p *PartReport) Stats(ctx context.Context) (PartStats, error) { return PartStats{Open: 7}, nil }

// A <ui.Part> shows a host method's value, run in place where the page has no
// stream; the manifest holds the part node.
func TestPartTagShowsAMethodsValue(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"partreport.vuka.html": {Data: []byte(`<h1>Report</h1>
<ui.Part method="Stats" as="stats">
  <slot:pending><i>loading</i></slot:pending>
  <slot:error><b>unavailable</b></slot:error>
  <p>{stats.Open} open</p>
</ui.Part>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&PartReport{}, Route("/report"))
	body := getBody(t, h, "/report")
	if !strings.Contains(body, "<p>7 open</p>") {
		t.Fatalf("the part's value:\n%s", body)
	}
	m, _ := app.Manifest(context.Background())
	if !strings.Contains(string(m), `"t":"part"`) || !strings.Contains(string(m), `"live":false`) {
		t.Fatalf("manifest:\n%s", m)
	}
}

func TestPartTagNamesAMethodOfThePage(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"partreport.vuka.html": {Data: []byte(`<ui.Part method="Stat" as="s"><p>{s.Open}</p></ui.Part>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&PartReport{}, Route("/report"))
	if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "no method of that name") || !strings.Contains(err.Error(), "Stats") {
		t.Fatalf("%v", err)
	}
}

type PartBoard struct {
	Component
	Clicks int
}

func (p *PartBoard) Stats(ctx context.Context) (PartStats, error) {
	partBoardCalls.Add(1)
	return PartStats{Open: 7}, nil
}
func (p *PartBoard) Go(ctx context.Context) error { p.Clicks++; return nil }

var partBoardCalls atomic.Int32

// On a live page (here, one with an event) a <ui.Part> doesn't hold up the
// first render: the first HTML has its fallback and the host's method hasn't
// run; the page is live.
func TestPartOnALivePageDoesNotRunInTheFirstRender(t *testing.T) {
	partBoardCalls.Store(0)
	app, err := New(Pages(fstest.MapFS{"partboard.vuka.html": {Data: []byte(`<button onClick={Go()}>go</button>
<ui.Part method="Stats" as="stats">
  <slot:pending><i>loading</i></slot:pending>
  <p>{stats.Open} open</p>
</ui.Part>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&PartBoard{}, Route("/board"))
	body := getBody(t, h, "/board")
	if !strings.Contains(body, "<i>loading</i>") || strings.Contains(body, "7 open") {
		t.Fatalf("the first render holds the fallback:\n%s", body)
	}
	if !strings.Contains(body, "data-vk-token") {
		t.Fatalf("a page with an event is live:\n%s", body)
	}
	if n := partBoardCalls.Load(); n != 0 {
		t.Fatalf("the method ran %d times before the page joined", n)
	}
}
