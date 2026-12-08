package vuka

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type FoundHome struct{ Component }
type FoundList struct{ Component }
type FoundEdit struct{ Component }
type FoundAltEdit struct{ Component }
type PartsRow struct{ Component }

func resetFound(t *testing.T) {
	t.Helper()
	clear := func() {
		found.mu.Lock()
		found.files, found.layouts, found.shared, found.shape, found.note = nil, nil, nil, false, ""
		found.mu.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

func TestFoundComponentsNeedNoList(t *testing.T) {
	resetFound(t)
	RegisterComponent("res/pages", "components/heading", &Heading{})
	fsys := compFS()
	fsys["components/heading.vuka.html"] = &fstest.MapFile{Data: []byte("<h1>{Title}</h1><b>{Count}</b>")}
	app, err := New(Pages(fsys))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&CompHome{}, Route("/"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	if body := getBody(t, h, "/"); !strings.Contains(body, "<h1>Hi</h1><b>3</b>") {
		t.Fatalf("a found struct types the component:\n%s", body)
	}
}

func TestFoundComponentIsTyped(t *testing.T) {
	resetFound(t)
	RegisterComponent("res/pages", "components/heading", &Heading{})
	fsys := compFS()
	fsys["comphome.vuka.html"] = &fstest.MapFile{Data: []byte(`<components.Heading lable="x"/>`)}
	app, err := New(Pages(fsys))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&CompHome{}, Route("/"))
	err = app.Ready(context.Background())
	if err == nil || !strings.Contains(err.Error(), "has no attribute lable") {
		t.Fatalf("a misspelt prop of a found struct is an error: %v", err)
	}
}

func TestFoundListedStructWins(t *testing.T) {
	resetFound(t)
	RegisterComponent("res/pages", "components/heading", &Heading{})
	app, err := compApp(t, compFS(), &Heading{})
	if err != nil {
		t.Fatalf("a struct listed and found is one component: %v", err)
	}
	_ = app
}

func TestFoundRootsByTheirFiles(t *testing.T) {
	resetFound(t)
	// two trees of the same layout: each tree takes its own root's structs
	RegisterComponent("a/pages", "components/heading", &Heading{})
	RegisterPage("a/pages", "index", &FoundHome{})
	RegisterPage("b/pages", "index", &FoundList{})
	RegisterPage("c/pages", "solo", &FoundAltEdit{})
	RegisterPage("d/pages", "solo", &FoundAltEdit{})
	RegisterPage("b/pages", "users/index", &FoundEdit{})
	files := map[string]bool{"index": true, "components/heading": true}
	fs, root, err := foundIn(files)
	if err != nil || root != "a/pages" || len(fs) != 2 {
		t.Fatalf("root %q, %d found, %v", root, len(fs), err)
	}
	fs, root, err = foundIn(map[string]bool{"index": true, "users/index": true})
	if err != nil || root != "b/pages" || len(fs) != 2 {
		t.Fatalf("root %q, %d found, %v", root, len(fs), err)
	}
	if _, _, err = foundIn(map[string]bool{"solo": true}); err == nil || !strings.Contains(err.Error(), "c/pages and d/pages") {
		t.Fatalf("one file both roots hold is a tie: %v", err)
	}
}

func TestFolderPairsFoundStructs(t *testing.T) {
	resetFound(t)
	RegisterPage("res/pages", "index", &FoundHome{})
	RegisterPage("res/pages", "users/index", &FoundList{})
	RegisterPage("res/pages", "users/[id]/edit", &FoundEdit{})
	fsys := fstest.MapFS{
		"index.vuka.html":           {Data: []byte("<p>home</p>")},
		"users/index.vuka.html":     {Data: []byte("<p>users</p>")},
		"users/[id]/edit.vuka.html": {Data: []byte("<p>edit</p>")},
		"about.vuka.html":           {Data: []byte("<p>about</p>")},
	}
	pages, err := Folder(fsys)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range pages {
		got = append(got, p.Route+"="+p.Name)
	}
	want := "/=index /users=users /users/{id}/edit=users.id.edit"
	if strings.Join(got, " ") != want {
		t.Fatalf("routes\n got %v\nwant %s (about has no struct: no route)", got, want)
	}
	pages, err = Folder(fsys, &FoundAltEdit{})
	if err == nil {
		t.Fatalf("a listed struct with no file is an error, got %v", pages)
	}
}

func TestFolderListedWinsOverFound(t *testing.T) {
	resetFound(t)
	RegisterPage("res/pages", "foundedit", &FoundAltEdit{})
	fsys := fstest.MapFS{"foundedit.vuka.html": {Data: []byte("<p>e</p>")}}
	pages, err := Folder(fsys, &FoundEdit{})
	if err != nil || len(pages) != 1 {
		t.Fatalf("%v %v", pages, err)
	}
	if _, ok := pages[0].Proto.(*FoundEdit); !ok {
		t.Fatalf("the listed struct pairs with the file: %T", pages[0].Proto)
	}
}

func TestFileRouteName(t *testing.T) {
	for file, want := range map[string]string{
		"index":           "index",
		"users/index":     "users",
		"users/[id]/edit": "users.id.edit",
		"[...rest]":       "rest",
		"reset-password":  "reset-password",
	} {
		if got := fileRouteName(file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}

var foundLayoutFS = func() fstest.MapFS {
	return fstest.MapFS{
		"foundhome.vuka.html":     {Data: []byte("<p>page</p>")},
		"layouts/app.vuka.html":   {Data: []byte(`<div class="app">{children}</div>`)},
		"layouts/admin.vuka.html": {Data: []byte(`<div class="admin">{children}</div>`)},
	}
}

func TestFoundLayoutDirective(t *testing.T) {
	resetFound(t)
	RegisterLayouts(&FoundHome{}, "pages/home.go:5", "admin")
	app, err := New(Pages(foundLayoutFS()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&FoundHome{}, Route("/"))
	if body := getBody(t, h, "/"); !strings.Contains(body, "class=\"admin\"") || strings.Contains(body, "class=\"app\"") {
		t.Fatalf("the directive's layout wraps the page:\n%s", body)
	}
}

func TestRouteLayoutsWinOverDirective(t *testing.T) {
	resetFound(t)
	RegisterLayouts(&FoundHome{}, "pages/home.go:5", "admin")
	app, err := New(Pages(foundLayoutFS()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&FoundHome{}, Route("/"), Layouts("app"))
	if body := getBody(t, h, "/"); !strings.Contains(body, "class=\"app\"") || strings.Contains(body, "class=\"admin\"") {
		t.Fatalf("a route's Layouts win:\n%s", body)
	}
}

func TestUnknownLayoutDirective(t *testing.T) {
	resetFound(t)
	RegisterLayouts(&FoundHome{}, "pages/home.go:5", "admn")
	app, err := New(Pages(foundLayoutFS()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&FoundHome{}, Route("/"))
	err = app.Ready(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "pages/home.go:5: ") || !strings.Contains(err.Error(), "did you mean admin?") {
		t.Fatalf("an unknown layout is an error at the directive, with the nearest name: %v", err)
	}
}

func TestSharedMembersFromTheShareFunction(t *testing.T) {
	resetFound(t)
	RegisterShared(map[string][]string{"": {"name", "nav"}, "nav": {"users", "open"}})
	share := Shared(func(ctx context.Context) (map[string]any, error) {
		return map[string]any{"name": "Portal", "nav": map[string]any{"users": true, "open": false}}, nil
	})
	fsys := func(markup string) fstest.MapFS {
		return fstest.MapFS{"orders.vuka.html": {Data: []byte(markup)}}
	}
	app, err := New(Pages(fsys(`<h1>{ctx.shared.name}</h1><p>{ctx.shared.nav.users}</p>`)), share)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	if body := getBody(t, app.Page(&Orders{}), "/orders"); !strings.Contains(body, "<h1>Portal</h1>") || !strings.Contains(body, "<p>true</p>") {
		t.Fatalf("typed reads render:\n%s", body)
	}
	for markup, want := range map[string]string{
		`{ctx.shared.nmae}`:       "no field nmae",
		`{ctx.shared.nav.usres}`:  "has no member usres",
		`{ctx.shared.name.other}`: "",
	} {
		app, err := New(Pages(fsys(markup)), share)
		if err != nil {
			t.Fatal(err)
		}
		app.Page(&Orders{})
		err = app.Ready(context.Background())
		app.Close(context.Background())
		if want == "" {
			if err != nil {
				t.Fatalf("%s: a scalar's members aren't known: %v", markup, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v, want %q", markup, err, want)
		}
	}
}

func TestSharedFieldsOverrideTheFoundOnes(t *testing.T) {
	resetFound(t)
	RegisterShared(map[string][]string{"": {"name"}})
	share := Shared(func(ctx context.Context) (map[string]any, error) { return map[string]any{"appName": "P"}, nil }, "appName")
	app, err := New(Pages(fstest.MapFS{"orders.vuka.html": {Data: []byte(`{ctx.shared.appName}`)}}), share)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&Orders{})
	if err := app.Ready(context.Background()); err != nil {
		t.Fatalf("an explicit field list wins: %v", err)
	}
}

func TestSharedNote(t *testing.T) {
	resetFound(t)
	RegisterSharedNote("keys are computed")
	app, err := New(Pages(fstest.MapFS{"orders.vuka.html": {Data: []byte(`x`)}}))
	if err != nil {
		t.Fatal(err)
	}
	if app.SharedNote() != "keys are computed" {
		t.Fatalf("note %q", app.SharedNote())
	}
}

type NamedA struct{ Component }
type NamedB struct{ Component }

func TestDuplicateRouteNamesAreAnError(t *testing.T) {
	app, err := New(Pages(fstest.MapFS{"nameda.vuka.html": {Data: []byte("a")}, "namedb.vuka.html": {Data: []byte("b")}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	app.Page(&NamedA{}, Route("/a"), RouteName("x"))
	app.Page(&NamedB{}, Route("/b"), RouteName("x"))
	err = app.Ready(context.Background())
	if err == nil || !strings.Contains(err.Error(), `both named "x"`) || !strings.Contains(err.Error(), "/a") || !strings.Contains(err.Error(), "/b") {
		t.Fatalf("two routes of one name: %v", err)
	}
}

func TestRoutedStructPairsWithTheMarkupItWasFoundBeside(t *testing.T) {
	resetFound(t)
	RegisterPage("res/pages", "users/[id]/foundedit", &FoundEdit{})
	app, err := New(Pages(fstest.MapFS{"users/[id]/foundedit.vuka.html": {Data: []byte("<p>edit</p>")}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&FoundEdit{}, Route("/users/{id}/edit"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = h
}

type DomRow struct {
	Component
	Label string
}

type DomHome struct{ Component }

func TestFoundComponentOfADomainTree(t *testing.T) {
	resetFound(t)
	RegisterComponent("mod/users/pages", "components/dom-row", &DomRow{})
	RegisterPage("mod/users/pages", "domhome", &DomHome{})
	users := fstest.MapFS{
		"domhome.vuka.html":            {Data: []byte(`<components.DomRow label="a"/>`)},
		"components/dom-row.vuka.html": {Data: []byte(`<i>{Label}</i>`)},
	}
	app, err := New(Pages(fstest.MapFS{"x.vuka.html": {Data: []byte("x")}}), Tree("users", users))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	h := app.Page(&DomHome{}, Route("/"), InTree("users"))
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	if body := getBody(t, h, "/"); !strings.Contains(body, "<i>a</i>") {
		t.Fatalf("%s", body)
	}
	// a misspelt prop of the domain's struct is an error
	users["domhome.vuka.html"] = &fstest.MapFile{Data: []byte(`<components.DomRow lable="a"/>`)}
	app2, _ := New(Pages(fstest.MapFS{"x.vuka.html": {Data: []byte("x")}}), Tree("users", users))
	t.Cleanup(func() { app2.Close(context.Background()) })
	app2.Page(&DomHome{}, Route("/"), InTree("users"))
	if err := app2.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "has no attribute lable") {
		t.Fatalf("%v", err)
	}
}

func TestFolderGroupsAndPrivateFolders(t *testing.T) {
	resetFound(t)
	RegisterPage("res/pages", "(admin)/users/index", &FoundHome{})
	RegisterPage("res/pages", "(admin)/users/[id]/edit", &FoundEdit{})
	RegisterPage("res/pages", "_parts/row", &FoundList{})
	fsys := fstest.MapFS{
		"(admin)/users/index.vuka.html":     {Data: []byte("a")},
		"(admin)/users/[id]/edit.vuka.html": {Data: []byte("b")},
		"_parts/row.vuka.html":              {Data: []byte("c")},
	}
	pages, err := Folder(fsys)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range pages {
		got = append(got, p.Route+"="+p.Name)
	}
	if want := "/users=users /users/{id}/edit=users.id.edit"; strings.Join(got, " ") != want {
		t.Fatalf("a group adds no segment, a private folder no route:\n got %v\nwant %s", got, want)
	}
	if _, err := Folder(fsys, &PartsRow{}); err == nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("a struct listed for a private file: %v", err)
	}
}

func TestFolderLayoutsWrapTheirPagesOutsideIn(t *testing.T) {
	resetFound(t)
	fsys := fstest.MapFS{
		"_layout.vuka.html":           {Data: []byte(`<div class="root">{children}</div>`)},
		"(admin)/_layout.vuka.html":   {Data: []byte(`<div class="admin">{children}</div>`)},
		"(admin)/foundhome.vuka.html": {Data: []byte("<p>page</p>")},
		"foundlist.vuka.html":         {Data: []byte("<p>list</p>")},
		"layouts/app.vuka.html":       {Data: []byte(`<div class="app">{children}</div>`)},
	}
	app, err := New(Pages(fsys))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	home := app.Page(&FoundHome{}, Route("/admin"), File("(admin)/foundhome"))
	list := app.Page(&FoundList{}, Route("/list"))
	if body := getBody(t, home, "/admin"); strings.Index(body, `class="root"`) < 0 || strings.Index(body, `class="root"`) > strings.Index(body, `class="admin"`) || strings.Contains(body, `class="app"`) {
		t.Fatalf("a folder's layouts, outermost first, in place of app:\n%s", body)
	}
	if body := getBody(t, list, "/list"); !strings.Contains(body, `class="root"`) || strings.Contains(body, `class="admin"`) {
		t.Fatalf("a page in the root folder takes the root's layout:\n%s", body)
	}
}

func TestFolderGuardsRunBeforeTheFoldersPages(t *testing.T) {
	resetFound(t)
	fsys := fstest.MapFS{
		"(admin)/foundhome.vuka.html": {Data: []byte("<p>admin</p>")},
		"foundlist.vuka.html":         {Data: []byte("<p>open</p>")},
	}
	app, err := New(Pages(fsys),
		FolderGuards("(admin)", "staff"),
		GuardFunc("staff", func(ctx context.Context, u *User) error { return Redirect("/login") }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close(context.Background()) })
	home := app.Page(&FoundHome{}, Route("/admin"), File("(admin)/foundhome"))
	list := app.Page(&FoundList{}, Route("/list"))
	mux := http.NewServeMux()
	mux.Handle("/admin", home)
	mux.Handle("/list", list)
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := cl.Get(srv.URL + "/admin")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode/100 != 3 || res.Header.Get("Location") != "/login" {
		t.Fatalf("the folder's guard didn't run: %d %v", res.StatusCode, res.Header)
	}
	if res, err = cl.Get(srv.URL + "/list"); err != nil || res.StatusCode != 200 {
		t.Fatalf("a page outside the folder: %v %v", res, err)
	}
	if _, err := New(Pages(fsys), FolderGuards("", "staff")); err == nil {
		t.Fatal("a folder is named")
	}
}
