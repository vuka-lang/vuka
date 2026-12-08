package vuka

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

type Shell struct {
	Component
	opened int
	user   string
}

func (s *Shell) Mount(ctx context.Context) error { s.user = "ada"; return nil }
func (s *Shell) Toggle(ctx context.Context) error {
	s.opened++
	return nil
}

type ShellPage struct{ Component }

var shellFS = func() fstest.MapFS {
	return fstest.MapFS{
		"shellpage.vuka.html":     {Data: []byte(`<p>page</p>`)},
		"layouts/shell.vuka.html": {Data: []byte(`<nav><b>{user}</b><i>{opened}</i><button onClick={Toggle()}>menu</button></nav><main>{children}</main>`)},
	}
}

func TestLayoutStructIsALiveLayout(t *testing.T) {
	app, err := New(Pages(shellFS()), LayoutStructs(&Shell{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&ShellPage{}, Route("/"), Layouts("shell"))
	body := getBody(t, h, "/")
	if !strings.Contains(body, "<b>ada</b>") || !strings.Contains(body, ">page</p>") || strings.Index(body, "<nav") > strings.Index(body, ">page</p>") {
		t.Fatalf("the layout's instance wraps the page:\n%s", body)
	}
	m, err := app.Manifest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"layouts":[{"component":"layouts.Shell","name":"shell"}]`, `"name":"layouts.Shell"`, `"children":true`, `"embedded":true`} {
		if !strings.Contains(string(m), want) {
			t.Fatalf("no %s in the manifest:\n%s", want, m)
		}
	}
}

func TestLayoutStructNeedsItsLayoutAndChildren(t *testing.T) {
	for name, tc := range map[string]struct {
		fsys fstest.MapFS
		want string
	}{
		"no layout":   {fstest.MapFS{"shellpage.vuka.html": {Data: []byte("x")}}, "no layout for"},
		"no children": {fstest.MapFS{"shellpage.vuka.html": {Data: []byte("x")}, "layouts/shell.vuka.html": {Data: []byte("<nav>{user}</nav>")}}, "{children}"},
	} {
		t.Run(name, func(t *testing.T) {
			app, err := New(Pages(tc.fsys), LayoutStructs(&Shell{}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { app.Close(context.Background()) })
			app.Page(&ShellPage{}, Route("/"), Layouts("shell"))
			if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v, want %q", err, tc.want)
			}
		})
	}
}

type AdminLayout struct {
	Component
	hits int
}

func (l *AdminLayout) Mount(ctx context.Context) error { l.hits = 7; return nil }

func folderLayoutFS() fstest.MapFS {
	return fstest.MapFS{
		"(admin)/shellpage.vuka.html": {Data: []byte(`<p>page</p>`)},
		"(admin)/_layout.vuka.html":   {Data: []byte(`<section data-hits="{hits}">{children}</section>`)},
	}
}

// A folder's _layout takes a struct beside it, listed or found.
func TestFolderLayoutTakesAStruct(t *testing.T) {
	for name, setup := range map[string]func() []Option{
		"listed": func() []Option { return []Option{LayoutStructs(&AdminLayout{})} },
		"found": func() []Option {
			RegisterLayoutStruct("res/pages", "(admin)/_layout", &AdminLayout{})
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			resetFound(t)
			app, err := New(append([]Option{Pages(folderLayoutFS())}, setup()...)...)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { app.Close(context.Background()) })
			h := app.Page(&ShellPage{}, Route("/admin"), File("(admin)/shellpage"))
			if body := getBody(t, h, "/admin"); !strings.Contains(body, `data-hits="7"`) || !strings.Contains(body, ">page</p>") {
				t.Fatalf("the folder's layout is live:\n%s", body)
			}
		})
	}
}
