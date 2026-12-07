package embed_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vuka-lang/vuka/embed/v2"
	adminusers "github.com/vuka-lang/vuka/embed/v2/internal/treetest/admin/users"
	"github.com/vuka-lang/vuka/embed/v2/internal/treetest/employers"
	"github.com/vuka-lang/vuka/embed/v2/internal/treetest/shared"
	"github.com/vuka-lang/vuka/embed/v2/internal/treetest/users"
)

func treeApp(t *testing.T, opts ...embed.Option) (*embed.App, *httptest.Server) {
	t.Helper()
	app, err := embed.New(append([]embed.Option{
		embed.Pages(shared.Root()),
		embed.Tree("users", users.Pages, embed.TreePrefix("/users")),
		embed.Tree("employers", employers.Pages, embed.TreePrefix("/employers")),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		app.Close(ctx)
	})
	mux := http.NewServeMux()
	mux.Handle("/_vuka/", app.Runtime())
	mux.Handle("/", app.Page(&shared.Home{}, embed.Route("/")))
	mux.Handle("/shared", app.Page(&shared.Index{}, embed.Route("/shared")))
	mux.Handle("/users", app.Page(&users.Index{}))
	mux.Handle("/users/{id}/edit", app.Page(&users.Edit{}, embed.Route("/users/{id}/edit")))
	mux.Handle("/employers", app.Page(&employers.Index{}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return app, srv
}

func fetch(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// Three pages named Index (two domains' and the root's) serve side by
// side: each in its own tree, its components and layout its tree's first,
// the root's after.
func TestTreesNeverCollide(t *testing.T) {
	_, srv := treeApp(t)
	for _, c := range []struct {
		path string
		want []string
		not  []string
	}{
		{"/users", []string{`class="users"`, `class="user-row"`, "ada", "grace", `class="badge"`, `users-layout`}, []string{"employer-row", "root-layout"}},
		{"/employers", []string{`class="employers"`, `class="employer-row"`, "acme", "root-layout"}, []string{"user-row", "users-layout"}},
		{"/shared", []string{`shared-index`, "root-layout"}, nil},
		{"/", []string{`class="home"`, `class="badge"`, "root-layout"}, nil},
		{"/users/7/edit", []string{`class="edit"`, "editing", "7", "users-layout"}, nil},
	} {
		code, body := fetch(t, srv.URL+c.path)
		if code != 200 {
			t.Fatalf("%s: %d\n%s", c.path, code, body)
		}
		for _, w := range c.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %q:\n%s", c.path, w, body)
			}
		}
		for _, w := range c.not {
			if strings.Contains(body, w) {
				t.Errorf("%s has %q:\n%s", c.path, w, body)
			}
		}
	}
}

func TestQualifiedNames(t *testing.T) {
	app, _ := treeApp(t)
	mb, err := app.Manifest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{`"users.Index"`, `"employers.Index"`, `"shared.Index"`, `"users.components.Row"`, `"employers.components.Row"`, `"users/app"`} {
		if !strings.Contains(string(mb), name) {
			t.Errorf("the manifest lacks %s:\n%s", name, mb)
		}
	}
}

// The pages tree is optional when trees hold every page.
func TestTreesWithoutRoot(t *testing.T) {
	app, err := embed.New(embed.Tree("employers", employers.Pages))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	app.Page(&employers.Index{})
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTreeErrors(t *testing.T) {
	for name, c := range map[string]struct {
		opts []embed.Option
		page any
		popt []embed.PageOption
		want string
	}{
		"no markup":          {[]embed.Option{embed.Tree("users", users.Pages)}, &users.Edit{}, []embed.PageOption{embed.File("nope")}, "users/nope.vuka.html"},
		"unknown tree":       {[]embed.Option{embed.Tree("users", users.Pages)}, &shared.Index{}, []embed.PageOption{embed.InTree("staff")}, `InTree("staff")`},
		"two trees one name": {[]embed.Option{embed.Tree("users", users.Pages), embed.Tree("users", users.Pages)}, nil, nil, "added twice"},
		"bad name":           {[]embed.Option{embed.Tree("a/b", users.Pages)}, nil, nil, "an identifier"},
	} {
		t.Run(name, func(t *testing.T) {
			app, err := embed.New(append([]embed.Option{embed.Pages(shared.Root())}, c.opts...)...)
			if err == nil && c.page != nil {
				app.Page(c.page, c.popt...)
				err = app.Ready(context.Background())
				defer app.Close(context.Background())
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// A page of a package with no tree falls to the root; one in no tree
// of the root names its trees.
func TestRootFallbackError(t *testing.T) {
	app, err := embed.New(embed.Pages(fstest.MapFS{}), embed.Tree("users", users.Pages))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	app.Page(&shared.Home{})
	if err := app.Ready(context.Background()); err == nil || !strings.Contains(err.Error(), "no markup for page Home") {
		t.Fatalf("got %v", err)
	}
}

// Guards on a tree run before each of its pages, ahead of the page's own.
func TestTreeGuards(t *testing.T) {
	app, err := embed.New(
		embed.Pages(shared.Root()),
		embed.Tree("users", users.Pages, embed.TreePrefix("/users"), embed.TreeGuards("staff")),
		embed.GuardFunc("staff", func(ctx context.Context, u *embed.User) error { return embed.Redirect("/login") }),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/users", app.Page(&users.Index{}))
	mux.Handle("/", app.Page(&shared.Home{}, embed.Route("/")))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := app.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := cl.Get(srv.URL + "/users")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode/100 != 3 || res.Header.Get("Location") != "/login" {
		t.Fatalf("the tree's guard didn't run: %d %v", res.StatusCode, res.Header)
	}
	if code, _ := fetch(t, srv.URL+"/"); code != 200 {
		t.Fatalf("the root page is guarded too: %d", code)
	}
}

// Packages of one name are told apart by their paths.
func TestQualifiedNamesWiden(t *testing.T) {
	got := embed.QualifiedNames(&users.Index{}, &adminusers.Index{}, &employers.Index{})
	want := []string{"treetest.users.Index", "admin.users.Index", "employers.Index"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("names %v, want %v", got, want)
	}
}

// What a token names by a page's bare type name still finds the page
// while no other page has the name.
func TestBareNamesStillResolve(t *testing.T) {
	app, _ := treeApp(t)
	ctx := context.Background()
	for in, want := range map[string]string{"users.Index": "users.Index", "Edit": "users.Edit", "Home": "shared.Home"} {
		if got, err := app.Resolve(ctx, in); err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", in, got, err, want)
		}
	}
	// Index is three pages' name: the bare one names none of them
	if _, err := app.Resolve(ctx, "Index"); err == nil {
		t.Error("the bare Index resolved though three pages have it")
	}
}

// A tree on disk reloads under Dev.
func TestTreeDirReloads(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "index.vuka.html"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`<main class="v1">{len(Names)}</main>`)
	app, err := embed.New(embed.Pages(shared.Root()), embed.Dev(), embed.Tree("employers", employers.Pages, embed.TreeDir(dir), embed.TreePrefix("/employers")))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	mux := http.NewServeMux()
	mux.Handle("/employers", app.Page(&employers.Index{}))
	mux.Handle("/_vuka/", app.Runtime())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if code, body := fetch(t, srv.URL+"/employers"); code != 200 || !strings.Contains(body, `class="v1"`) {
		t.Fatalf("%d\n%s", code, body)
	}
	write(`<main class="v2">{len(Names)}</main>`)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, body := fetch(t, srv.URL+"/employers"); strings.Contains(body, `class="v2"`) {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatal("the tree's edit never landed")
}

func TestFolderPairsFilesWithStructs(t *testing.T) {
	got, err := embed.Folder(users.Pages, &users.Edit{}, &users.Index{})
	if err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, p := range got {
		routes = append(routes, p.Route+"="+p.File)
	}
	if want := "/=index /{id}/edit=[id]/edit"; strings.Join(routes, " ") != want {
		t.Fatalf("routes %v, want %s", routes, want)
	}
	if _, err := embed.Folder(users.Pages, &shared.Home{}); err == nil || !strings.Contains(err.Error(), "no markup for page Home") {
		t.Fatalf("a struct with no file: %v", err)
	}
	// a file no struct pairs with is no route
	only, err := embed.Folder(users.Pages, &users.Index{})
	if err != nil || len(only) != 1 {
		t.Fatalf("%v %v", only, err)
	}
}

func TestFileRoute(t *testing.T) {
	for file, want := range map[string]string{
		"index": "/", "orders/index": "/orders", "orders/[id]": "/orders/{id}", "orders/[id]/edit": "/orders/{id}/edit",
		"[...rest]": "/{rest...}", "about": "/about", "docs/[...path]": "/docs/{path...}",
	} {
		if got := embed.FileRoute(file); got != want {
			t.Errorf("%s: %s, want %s", file, got, want)
		}
	}
}

func TestFolderPageUnder(t *testing.T) {
	for _, c := range []struct{ route, prefix, want string }{
		{"/", "/users", "/users"}, {"/{id}/edit", "/users", "/users/{id}/edit"}, {"/", "", "/"}, {"/a", "/x/", "/x/a"},
	} {
		if got := (embed.FolderPage{Route: c.route}).Under(c.prefix); got != c.want {
			t.Errorf("%s under %q: %s, want %s", c.route, c.prefix, got, c.want)
		}
	}
}

func TestTreeInfo(t *testing.T) {
	app, _ := treeApp(t)
	info, ok := app.TreeInfo("users")
	if !ok || info.Prefix != "/users" || info.FS == nil || info.Name != "users" {
		t.Fatalf("%+v %v", info, ok)
	}
	if _, ok := app.TreeInfo("nope"); ok {
		t.Fatal("a tree nobody added")
	}
}
