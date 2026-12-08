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
	fsys := fstest.MapFS{"chiphome.vuka.html": {Data: []byte("<main>\n" + page + "\n</main>")}}
	for n, m := range comps {
		fsys["components/"+n+".vuka.html"] = &fstest.MapFile{Data: []byte(m)}
	}
	app, err := New(Pages(fsys), Components(protos...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&ChipHome{Title: "T", Names: []string{"a", "b"}}, Route("/"))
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

type TfList struct {
	Component
	Items []string
	Row   func(string) Node
}

func TestFuncLiteralSlotProp(t *testing.T) {
	body, err := tfBody(t, `<components.TfList items={Names} row={func(p string) { <i>{p}</i> }}/>`,
		map[string]string{"tf-list": "for _, it := range Items {\n<li>{Row(it)}</li>\n}"}, &TfList{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "<li><i>a</i></li><li><i>b</i></li>") {
		t.Fatal(body)
	}
}

func TestMarkupFuncSlotProp(t *testing.T) {
	body, err := tfBody(t, "card := func(p string) { <b>{p}</b> }\n<components.TfList items={Names} row={card}/>\n<p>{card(Title)}</p>",
		map[string]string{"tf-list": "for _, it := range Items {\n<li>{Row(it)}</li>\n}"}, &TfList{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "<li><b>a</b></li><li><b>b</b></li><p><b>T</b></p>") {
		t.Fatal(body)
	}
}

type TfTask struct{ Title string }

type TfGrid[T any] struct {
	Component
	Rows []T
	Row  func(T) Node
}

func TestGenericComponent(t *testing.T) {
	body, err := tfBody(t, `<components.TfGrid[TfTask] rows={[]TfTask{{Title: "x"}}} row={func(r TfTask) { <i>{r.Title}</i> }}/>`,
		map[string]string{"tf-grid": "for _, r := range Rows {\n<li>{Row(r)}</li>\n}"}, &TfGrid[TfTask]{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "<li><i>x</i></li>") {
		t.Fatal(body)
	}
}

func TestGenericComponentOneInstantiation(t *testing.T) {
	_, err := tfBody(t, `<p>x</p>`, map[string]string{"tf-grid": "<b>x</b>"}, &TfGrid[TfTask]{}, &TfGrid[string]{})
	if err == nil || !strings.Contains(err.Error(), "one instantiation") {
		t.Fatalf("two instantiations: %v", err)
	}
}

type TfFall struct {
	Component
	Fallthrough []string
}

func TestFallthroughFieldOfAnotherTypeIsRefused(t *testing.T) {
	_, err := tfBody(t, `<p>x</p>`, map[string]string{"tf-fall": "<b>x</b>"}, &TfFall{})
	if err == nil || !strings.Contains(err.Error(), "takes what a tag passes on is a vuka.Fallthrough") {
		t.Fatalf("a Fallthrough field: %v", err)
	}
}
