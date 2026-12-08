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

type DomShell struct {
	Component
	hits int
}

func (l *DomShell) Mount(ctx context.Context) error { l.hits = 9; return nil }

type DomLayoutHome struct{ Component }

// A domain tree's layout takes the struct found beside it, as the app's own.
func TestDomainTreeLayoutTakesAStruct(t *testing.T) {
	resetFound(t)
	RegisterLayoutStruct("mod/users/pages", "layouts/domshell", &DomShell{})
	users := fstest.MapFS{
		"domlayouthome.vuka.html":    {Data: []byte(`<p>page</p>`)},
		"layouts/domshell.vuka.html": {Data: []byte(`<section data-hits="{hits}">{children}</section>`)},
	}
	app, err := New(Pages(fstest.MapFS{"x.vuka.html": {Data: []byte("x")}}), Tree("users", users))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&DomLayoutHome{}, Route("/"), InTree("users"), Layouts("domshell"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	if body := getBody(t, h, "/"); !strings.Contains(body, `data-hits="9"`) || !strings.Contains(body, ">page</p>") {
		t.Fatalf("the domain's layout is live:\n%s", body)
	}
}

type DomLive struct {
	Component
	N int
}

func (d *DomLive) Add(ctx context.Context) error { d.N++; return nil }

type DomLiveHome struct{ Component }

// A live component of a domain tree is compiled with its domain and renamed
// as the domain's other components are.
func TestDomainTreeLiveComponent(t *testing.T) {
	resetFound(t)
	RegisterComponent("mod/users/pages", "components/dom-live", &DomLive{})
	users := fstest.MapFS{
		"domlivehome.vuka.html":         {Data: []byte(`<components.DomLive/>`)},
		"components/dom-live.vuka.html": {Data: []byte(`<b onClick={Add()}>{N}</b>`)},
	}
	app, err := New(Pages(fstest.MapFS{"x.vuka.html": {Data: []byte("x")}}), Tree("users", users))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&DomLiveHome{}, Route("/"), InTree("users"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	if body := getBody(t, h, "/"); !strings.Contains(body, ">0</b>") || !strings.Contains(body, "data-vk-on-click") {
		t.Fatalf("the domain's live component:\n%s", body)
	}
}

type SideShell struct {
	Component
	open State[bool] `default:"true"`
	hits int
}

func (l *SideShell) Mount(ctx context.Context) error { l.hits = 3; return nil }

type SideHome struct{ Component }

func TestLayoutStructHoldsBrowserState(t *testing.T) {
	resetFound(t)
	app, err := New(Pages(fstest.MapFS{
		"sidehome.vuka.html":          {Data: []byte(`<p>page</p>`)},
		"layouts/sideshell.vuka.html": {Data: []byte(`<nav><button onClick={open = !open}>menu</button><i hidden={!open}>{hits}</i></nav>{children}`)},
	}), LayoutStructs(&SideShell{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&SideHome{}, Route("/"), Layouts("sideshell"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	body := getBody(t, h, "/")
	if !strings.Contains(body, ">3</i>") || !strings.Contains(body, ">page</p>") {
		t.Fatalf("a layout with browser state:\n%s", body)
	}
}
