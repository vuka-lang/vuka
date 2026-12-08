package vuka

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type RcCategory struct {
	Name     string
	Children []RcCategory
}

type RcHome struct {
	Component
	Categories []RcCategory
}

const treeMarkup = `<ul>
  var tree func(c RcCategory) ui.Node
  tree = func(c RcCategory) {
    <li>
      {c.Name}
      if len(c.Children) > 0 {
        <ul>
          for _, sub := range c.Children { {tree(sub)} }
        </ul>
      }
    </li>
  }
  for _, c := range Categories { {tree(c)} }
</ul>`

func rcBody(t *testing.T, markup string) (string, error) {
	t.Helper()
	app, err := New(Pages(fstest.MapFS{"rchome.vuka.html": {Data: []byte("<main>\n" + markup + "\n</main>")}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	cats := []RcCategory{{Name: "a", Children: []RcCategory{{Name: "b", Children: []RcCategory{{Name: "c"}}}, {Name: "d"}}}, {Name: "e"}}
	h := app.Page(&RcHome{Categories: cats}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		return "", err
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux), nil
}

func TestRecursiveMarkupFunc(t *testing.T) {
	body, err := rcBody(t, treeMarkup)
	if err != nil {
		t.Fatal(err)
	}
	want := "<ul><li>a<ul><li>b<ul><li>c</li></ul></li><li>d</li></ul></li><li>e</li></ul>"
	if !strings.Contains(strings.Join(strings.Fields(body), ""), strings.Join(strings.Fields(want), "")) {
		t.Fatal(body)
	}
}

func TestRecursiveMarkupFuncWithoutEndIsARenderError(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"rchome.vuka.html": {Data: []byte("<main>\nvar f func() ui.Node\nf = func() { <i>x</i> {f()} }\n{f()}\n</main>")}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&RcHome{}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 500 {
		t.Fatalf("status %d: a markup func calling itself without end is a render error", res.StatusCode)
	}
}
