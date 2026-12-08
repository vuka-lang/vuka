package vuka

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

func TestLiveComponentTakesChildren(t *testing.T) {
	fsys := fstest.MapFS{
		"comphome.vuka.html":          {Data: []byte(`<components.Toggle label="a"><p>{len(Rows)}</p></components.Toggle>`)},
		"components/toggle.vuka.html": {Data: []byte("<i>{Label}</i><div>{children}</div>\n<button onClick={Flip()}>f</button>")},
	}
	app, err := compApp(t, fsys, &Toggle{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&CompHome{}, Route("/")))
	body := compBody(t, app, mux)
	if !strings.Contains(body, "<i>a</i><div><p>0</p></div>") {
		t.Fatalf("the content renders in the parent's scope:\n%s", body)
	}
	m, _ := app.Manifest(t.Context())
	if !strings.Contains(string(m), `"children":true`) {
		t.Fatalf("the manifest lacks children:\n%s", m)
	}
}

func TestLiveComponentContentNeedsChildren(t *testing.T) {
	fsys := fstest.MapFS{
		"comphome.vuka.html":          {Data: []byte(`<components.Toggle label="a"><p>x</p></components.Toggle>`)},
		"components/toggle.vuka.html": {Data: []byte("<i>{Label}</i>\n<button onClick={Flip()}>f</button>")},
	}
	if _, err := compApp(t, fsys, &Toggle{}); err == nil || !strings.Contains(err.Error(), "has no {children}") {
		t.Fatalf("content for a live component without children: %v", err)
	}
}
