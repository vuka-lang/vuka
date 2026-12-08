package vukatest_test

import (
	"context"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	"github.com/vuka-lang/vuka/embed/v2/vukatest"
)

type Counter struct {
	vuka.Component
	Total int
}

func (c *Counter) Add(ctx context.Context) error { c.Total++; return nil }

func counterHandler(t *testing.T) http.Handler {
	t.Helper()
	app, err := vuka.New(vuka.Pages(fstest.MapFS{
		"counter.vuka.html": {Data: []byte(`<main><p id="total">{Total}</p><button onClick={Add()}>Add</button></main>`)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/counter", app.Page(&Counter{}, vuka.Route("/counter")))
	return mux
}

// viewtest's Open drives an embedded page: the click is a live event and
// the expectation retries until the patch arrives.
func TestOpenReadsAnEmbeddedPage(t *testing.T) {
	p := vukatest.Open(t, counterHandler(t), "/counter")
	p.Expect("#total").Text("0")
	p.Expect("button").Visible()
}

func TestOpenDrivesAnEmbeddedPage(t *testing.T) {
	p := vukatest.Open(t, counterHandler(t), "/counter")
	p.Expect("#total").Text("0")
	p.Click("Add")
	p.Expect("#total").Text("1")
	p.Click("Add")
	p.Expect("#total").Text("2")
}

type NoteForm struct {
	Title string `validate:"required,max=80"`
}

type Notes struct {
	vuka.Page
	Add   vuka.Form[NoteForm]
	Notes []string
}

func (n *Notes) Save(ctx context.Context, f NoteForm) error {
	n.Notes = append(n.Notes, f.Title)
	return nil
}

func notesHandler(t *testing.T) http.Handler {
	t.Helper()
	app, err := vuka.New(vuka.Pages(fstest.MapFS{
		"notes.vuka.html": {Data: []byte("<main><ul>\nfor _, n := range Notes {\n<li>{n}</li>\n}\n</ul><ui.Form for={Add} onSubmit={Save} submitLabel=\"Add\"/></main>")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/notes", app.Page(&Notes{}, vuka.Route("/notes")))
	return mux
}

// The twin of web's testing guide: fill a field, click, read the page.
func TestAddNote(t *testing.T) {
	p := vukatest.Open(t, notesHandler(t), "/notes")
	p.Fill("Title", "Buy milk").Click("Add")
	p.Expect("ul li").Text("Buy milk")
	p.Expect(".empty").Absent()
}
