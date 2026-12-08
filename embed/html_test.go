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
}

func TestHTMLPropOfAComponentIsRefused(t *testing.T) {
	fsys := compFS()
	fsys["components/htmlprop.vuka.html"] = &fstest.MapFile{Data: []byte(`<div>{Body}</div>`)}
	_, err := compApp(t, fsys, &HTMLProp{})
	if err == nil || !strings.Contains(err.Error(), "vuka.HTML") {
		t.Fatalf("Ready = %v", err)
	}
}
