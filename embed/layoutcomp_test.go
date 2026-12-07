package embed

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type LayoutHome struct{ Page }

var layoutFS = fstest.MapFS{
	"layouthome.vuka.html":          {Data: []byte(`<components.Box><b>hi</b></components.Box><components.Box/>`)},
	"components/icon.vuka.html":     {Data: []byte(`<i class={name}></i>`)},
	"components/nav-item.vuka.html": {Data: []byte(`<li><a href={href}><components.Icon name={icon}/>{label}</a></li>`)},
	"components/box.vuka.html": {Data: []byte(`<div>
if children {
<p class="full">{children}</p>
} else {
<p class="empty">none</p>
}
</div>`)},
	"layouts/app.vuka.html": {Data: []byte(`<div class="shell"><ul><components.NavItem href={route("home")} icon="home" label="Home"/><NavItem href="/x" icon="x" label="X"/></ul><main>{children}</main></div>`)},
}

func layoutApp(t *testing.T, fsys fstest.MapFS) *App {
	t.Helper()
	app, err := New(Pages(fsys))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	return app
}

func TestLayoutUsesComponents(t *testing.T) {
	app := layoutApp(t, layoutFS)
	mux := http.NewServeMux()
	mux.Handle("/{$}", app.Page(&LayoutHome{}, Route("/"), RouteName("home"), Layouts("app")))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	body := string(b)
	for _, want := range []string{`<a href="/"><i class="home"></i>Home</a>`, `<a href="/x"><i class="x"></i>X</a>`, `class="full"><b>hi</b>`, `class="empty">none`, `class="shell"`} {
		if res.StatusCode != 200 || !strings.Contains(body, want) {
			t.Fatalf("GET /: %d, no %q\n%s", res.StatusCode, want, body)
		}
	}
}

func TestLayoutUnknownComponentFailsReady(t *testing.T) {
	fsys := fstest.MapFS{
		"layouthome.vuka.html":     layoutFS["layouthome.vuka.html"],
		"components/box.vuka.html": layoutFS["components/box.vuka.html"],
		"layouts/app.vuka.html":    {Data: []byte(`<nav><components.Missing/></nav><main>{children}</main>`)},
	}
	app := layoutApp(t, fsys)
	app.Page(&LayoutHome{}, Route("/"), Layouts("app"))
	err := app.Ready(context.Background())
	if err == nil || !strings.Contains(err.Error(), "layouts/app.vuka.html:1:6") || !strings.Contains(err.Error(), "components.Missing") {
		t.Fatalf("Ready = %v, want the unknown component in the layout", err)
	}
}
