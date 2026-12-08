package vuka

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

type PrHome struct{ Component }

type PrNote struct {
	Component
	Text Optional[string]
	Tone string `vuka:"default=neutral"`
	Size int    `vuka:"default=2"`
	Raw  bool   `vuka:"default=true"`
	On   bool
}

type PrDialog struct {
	Component
	ID    AutoID
	Title string
}

func propsBody(t *testing.T, page string, comps map[string]string, protos ...any) (string, error) {
	t.Helper()
	fsys := fstest.MapFS{"prhome.vuka.html": {Data: []byte("<main>" + page + "</main>")}}
	for k, v := range comps {
		fsys["components/"+k+".vuka.html"] = &fstest.MapFile{Data: []byte(v)}
	}
	app, err := New(Pages(fsys), Components(protos...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(t.Context()) })
	h := app.Page(&PrHome{}, Route("/"))
	if err := app.Ready(t.Context()); err != nil {
		return "", err
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux), nil
}

func TestPropDefaultsAndOptional(t *testing.T) {
	body, err := propsBody(t, `<components.PrNote text="plain"/><components.PrNote tone="x" size={5} raw={false}/>`,
		map[string]string{"pr-note": `<p>{Tone}-{Size}-{Raw}-{Text}</p>`}, &PrNote{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<p>neutral-2-true-plain</p>", "<p>x-5-false-</p>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("no %q:\n%s", want, body)
		}
	}
}

func TestPropDefaultErrors(t *testing.T) {
	type bad1 struct {
		Component
		N int `vuka:"default=abc"`
	}
	type bad2 struct {
		Component
		S string `vuka:"required,default=x"`
	}
	for _, c := range []struct {
		proto any
		file  string
		want  string
	}{
		{&bad1{}, "bad1", "isn't an integer"},
		{&bad2{}, "bad2", "beside required"},
	} {
		_, err := propsBody(t, `<p/>`, map[string]string{c.file: `<i/>`}, c.proto)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%T: %v, want %q", c.proto, err, c.want)
		}
	}
}

func TestAutoIDProp(t *testing.T) {
	tpl := `<dialog id={ID} aria-labelledby={ID.Suffix("title")}><h2 id={ID.Suffix("title")}>{Title}</h2></dialog>`
	page := `<components.PrDialog title="A"/><components.PrDialog title="B"/><components.PrDialog id="confirm" title="C"/>`
	body, err := propsBody(t, page, map[string]string{"pr-dialog": tpl}, &PrDialog{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `<dialog id="confirm" aria-labelledby="confirm-title"><h2 id="confirm-title">C</h2>`) {
		t.Fatalf("a set id wins and names its parts:\n%s", body)
	}
	if strings.Count(body, `<dialog id="vk-`) != 2 {
		t.Fatalf("two generated ids:\n%s", body)
	}
	again, _ := propsBody(t, page, map[string]string{"pr-dialog": tpl}, &PrDialog{})
	idsOf := func(s string) []string {
		var out []string
		for _, p := range strings.Split(s, `<dialog id="vk-`)[1:] {
			out = append(out, p[:strings.Index(p, `"`)])
		}
		return out
	}
	a, b := idsOf(body), idsOf(again)
	if len(a) != 2 || a[0] == a[1] || a[0] != b[0] || a[1] != b[1] {
		t.Fatalf("ids are unique, and the same in every render: %v %v", a, b)
	}
}
