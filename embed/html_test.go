package vuka

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type HTMLPage struct {
	Component
	Body  HTML
	Plain string
}

func TestHTMLFieldIsWrittenAsMarkup(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"htmlpage.vuka.html": {Data: []byte(`<main><div innerHTML={Body}></div><p>{Plain}</p></main>`)}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&HTMLPage{Body: "<b>bold</b>", Plain: "<b>plain</b>"}, Route("/"))
	if err := app.Ready(context.Background()); err != nil {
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
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	body := string(b)
	if !strings.Contains(body, "<div><b>bold</b></div>") || !strings.Contains(body, "<p>&lt;b&gt;plain&lt;/b&gt;</p>") {
		t.Fatalf("an HTML field is markup, a string is escaped:\n%s", body)
	}
}

type HTMLProp struct {
	Component
	Body HTML
	Note string
}

type HTMLLive struct {
	Component
	Body HTML
	open bool
}

func (c *HTMLLive) Toggle() error { c.open = !c.open; return nil }

type HTMLHome struct {
	Component
	Body  HTML
	Plain string
}

func htmlPropBody(t *testing.T, page string, comps ...any) (string, error) {
	t.Helper()
	app, err := New(Pages(fstest.MapFS{
		"htmlhome.vuka.html":             {Data: []byte("<main>" + page + "</main>")},
		"components/html-prop.vuka.html": {Data: []byte(`<div innerHTML={Body}></div><i>{Note}</i><u>{Body}</u>`)},
		"components/html-live.vuka.html": {Data: []byte(`<section>{Body}<button onClick={Toggle()}>{open}</button></section>`)},
	}), Components(comps...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&HTMLHome{Body: "<b>bold</b>", Plain: "<b>plain</b>"}, Route("/"))
	if err := app.Ready(context.Background()); err != nil {
		return "", err
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", h)
	return compBody(t, app, mux), nil
}

func TestHTMLPropOfAComponentIsMarkup(t *testing.T) {
	body, err := htmlPropBody(t, `<components.HtmlProp body={Body} note={Plain}/>`, &HTMLProp{}, &HTMLLive{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "<div><b>bold</b></div><i>&lt;b&gt;plain&lt;/b&gt;</i><u><b>bold</b></u>") {
		t.Fatalf("a vuka.HTML prop is markup, a string prop is escaped:\n%s", body)
	}
}

func TestHTMLPropOfALiveComponentIsMarkup(t *testing.T) {
	body, err := htmlPropBody(t, `<components.HtmlLive body={Body}/>`, &HTMLProp{}, &HTMLLive{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "<b>bold</b><button") {
		t.Fatalf("a live component's vuka.HTML prop is markup:\n%s", body)
	}
}

func TestHTMLPropTakesOnlyATrustedField(t *testing.T) {
	for _, c := range []struct{ name, page, want string }{
		{"a plain string field", `<components.HtmlProp body={Plain}/>`, "kind html"},
		{"a number", `<components.HtmlProp body={3}/>`, "a literal that is no string"},
		{"an expression holding a plain string", `<components.HtmlProp body={Plain + "x"}/>`, "holds something else"},
	} {
		_, err := htmlPropBody(t, c.page, &HTMLProp{}, &HTMLLive{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
