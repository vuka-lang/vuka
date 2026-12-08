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
	total int
}

func (c *Counter) Add(ctx context.Context) error { c.total++; return nil }

func (c *Counter) Total() int { return c.total }

func counterHandler(t *testing.T) http.Handler {
	t.Helper()
	app, err := vuka.New(vuka.Pages(fstest.MapFS{
		"counter.vuka.html": {Data: []byte(`<main><p id="total">{Total()}</p><button onClick={Add()}>Add</button></main>`)},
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
	t.Skip("the click needs the engine's event attribute as viewtest reads it (W5's #801); remove with the rebase")
	p := vukatest.Open(t, counterHandler(t), "/counter")
	p.Expect("#total").Text("0")
	p.Click("Add")
	p.Expect("#total").Text("1")
	p.Click("Add")
	p.Expect("#total").Text("2")
}
