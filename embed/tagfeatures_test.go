package vuka

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

type TfDialog struct {
	Component
	Title    string
	Children func(string) Node
}

func tfBody(t *testing.T, page string, comps map[string]string, protos ...any) (string, error) {
	t.Helper()
	fsys := fstest.MapFS{"chiphome.vuka.html": {Data: []byte("<main>" + page + "</main>")}}
	for n, m := range comps {
		fsys["components/"+n+".vuka.html"] = &fstest.MapFile{Data: []byte(m)}
	}
	app, err := New(Pages(fsys), Components(protos...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&ChipHome{Title: "T"}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		return "", err
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux), nil
}

func TestLetOnAComponentTag(t *testing.T) {
	body, err := tfBody(t, `<components.TfDialog title="Rename" let={u}><p>Rename {u} in {Title}?</p></components.TfDialog>`,
		map[string]string{"tf-dialog": `<section><h2>{Title}</h2>{Children(Title)}</section>`}, &TfDialog{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `<section><h2>Rename</h2><p>Rename Rename in T?</p></section>`) {
		t.Fatalf("the content takes the values the component passes:\n%s", body)
	}
}
