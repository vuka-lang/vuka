package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lspEmbedApp is a host app using vuka through the embed package: the
// page's markup alone under resources/pages, its struct ordinary Go in
// pages/.
var lspEmbedApp = map[string]string{
	"pages/counter.go": `package pages

import (
	"context"

	"github.com/vuka-lang/vuka/embed/v2"
)

type Counter struct {
	vuka.Component
	Count int
}

// Add adds n to the count.
func (c *Counter) Add(ctx context.Context, n int) error {
	c.Count += n
	return nil
}

func (c *Counter) Mount(ctx context.Context) error { return nil }
`,
	"resources/pages/counter.vuka.html": `<main style="font-family: system-ui; max-width: 480px; margin: 4rem auto; text-align: center">
  <h1>{Count}</h1>
  <button onClick={Add(1)}>+1</button>
  if ctx.user {
    <p>signed in as {ctx.user.name}</p>
  }
</main>
`,
	"resources/pages/orphan.vuka.html": "<p>no struct</p>\n",
}

// embedModFile requires the embed package, replaced by this checkout's so
// the go command finds its source (ctx.user's definition), and what that
// package requires: a module lists the modules its packages come from.
func embedModFile(mod string) string {
	dir, _ := filepath.Abs(filepath.Join("..", "..", "embed"))
	have := map[string]bool{}
	for _, line := range strings.Split(mod, "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			have[f[0]] = true
		}
	}
	var reqs strings.Builder
	embedMod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	in := false
	for _, line := range strings.Split(string(embedMod), "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 2 && f[0] == "require" && f[1] == "(":
			in = true
		case len(f) == 1 && f[0] == ")":
			in = false
		case in && len(f) >= 2 && !have[f[0]] && f[0] != "github.com/vuka-lang/vuka/embed/v2":
			reqs.WriteString("require " + f[0] + " " + f[1] + "\n")
		}
	}
	return mod + "\n" + reqs.String() + "\nrequire github.com/vuka-lang/vuka/embed/v2 v2.28.3\n\nreplace github.com/vuka-lang/vuka/embed/v2 => " + dir + "\n"
}

// TestLSPEmbedPages: a host app's embed page — markup alone, its struct in
// another package — completes its struct's fields and events and ctx's
// members, jumps to them, hovers them, and reports what the engine's
// compile does; a page no struct pairs with gets a hint, not an error.
func TestLSPEmbedPages(t *testing.T) {
	c, dir, _ := startLSPWithMod(t, lspEmbedApp, embedModFile)
	name := "resources/pages/counter.vuka.html"
	path := filepath.Join(dir, name)
	uri := pathToURI(path)
	src := lspEmbedApp[name]
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": src}})
	c.waitDiags(uri, func(ds []any) bool {
		if len(ds) > 0 {
			t.Errorf("counter.vuka.html: %s", jsonOf(ds))
		}
		return true
	})

	at := func(text, needle string, delta int) map[string]any {
		i := strings.Index(text, needle)
		if i < 0 {
			t.Fatalf("no %q", needle)
		}
		return map[string]any{"textDocument": map[string]any{"uri": uri}, "position": positionOf([]byte(text), i+delta)}
	}
	labels := func(v any) string {
		m, _ := v.(map[string]any)
		items, _ := m["items"].([]any)
		var out []string
		for _, it := range items {
			out = append(out, it.(map[string]any)["label"].(string))
		}
		return "," + strings.Join(out, ",") + ","
	}

	// a hole: the state, the events, ctx — never an injected field or a
	// lifecycle method
	got := labels(c.call("textDocument/completion", at(src, "{Count}", 3)))
	for _, want := range []string{",Count,", ",Add,", ",ctx,"} {
		if !strings.Contains(got, want) {
			t.Errorf("completion in a hole: no %s in %s", want, got)
		}
	}
	for _, not := range []string{",Mount,"} {
		if strings.Contains(got, not) {
			t.Errorf("completion in a hole: %s in %s", not, got)
		}
	}
	// an event attribute: the events
	if got := labels(c.call("textDocument/completion", at(src, "Add(1)", 2))); !strings.Contains(got, ",Add,") || strings.Contains(got, ",Count,") {
		t.Errorf("completion in onClick: %s", got)
	}
	// ctx's members
	ctxSrc := strings.Replace(src, "{Count}", "{ctx.u}", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 2},
		"contentChanges": []any{map[string]any{"text": ctxSrc}}})
	if got := labels(c.call("textDocument/completion", at(ctxSrc, "ctx.u", 5))); !strings.Contains(got, ",user,") || !strings.Contains(got, ",can,") || !strings.Contains(got, ",shared,") {
		t.Errorf("completion after ctx.: %s", got)
	}
	// markup completes as on any page: an element's attributes
	attrSrc := strings.Replace(src, "<button ", "<button dis", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 3},
		"contentChanges": []any{map[string]any{"text": attrSrc}}})
	if got := labels(c.call("textDocument/completion", at(attrSrc, "<button dis", 11))); !strings.Contains(got, ",disabled,") {
		t.Errorf("completion of a button's attribute: %s", got)
	}
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 4},
		"contentChanges": []any{map[string]any{"text": src}}})

	// definition: into the struct's Go, and ctx.user into the embed
	// package's
	goPath := filepath.Join(dir, "pages", "counter.go")
	embedDir, _ := filepath.Abs(filepath.Join("..", "..", "embed"))
	def := func(needle string, delta int) (string, float64) {
		t.Helper()
		locs, _ := c.call("textDocument/definition", at(src, needle, delta)).([]any)
		if len(locs) != 1 {
			t.Fatalf("definition of %s: %v", needle, locs)
		}
		loc := locs[0].(map[string]any)
		return uriToPath(loc["uri"].(string)), loc["range"].(map[string]any)["start"].(map[string]any)["line"].(float64)
	}
	for _, d := range []struct {
		needle string
		delta  int
		file   string
		line   float64
		word   string
	}{
		{"{Count}", 2, goPath, 10, "Count"},
		{"Add(1)", 1, goPath, 14, "Add"},
		{"ctx.user.name", 5, filepath.Join(embedDir, "page.go"), -1, "func (p *Component) User()"},
		{"ctx.user.name", 10, filepath.Join(embedDir, "markers.go"), -1, "Name"},
	} {
		file, line := def(d.needle, d.delta)
		if !sameFile(file, d.file) {
			t.Errorf("definition of %s+%d: %s, want %s", d.needle, d.delta, file, d.file)
			continue
		}
		text, _ := os.ReadFile(file)
		got := strings.Split(string(text), "\n")[int(line)]
		if d.line >= 0 && line != d.line || !strings.Contains(got, d.word) {
			t.Errorf("definition of %s+%d: line %v %q", d.needle, d.delta, line, got)
		}
	}
	// hover: the declarations, their types and docs
	hover := func(needle string, delta int) string {
		h, _ := c.call("textDocument/hover", at(src, needle, delta)).(map[string]any)
		return jsonOf(h)
	}
	for _, h := range []struct {
		needle string
		delta  int
		wants  []string
	}{
		{"{Count}", 2, []string{"Count int", "state of the page"}},
		{"Add(1)", 1, []string{"func (c *Counter) Add(ctx context.Context, n int) error", "Add adds n to the count."}},
		{"if ctx.user", 8, []string{"ctx.user *vuka.User", "signed-in"}},
		{"ctx.user.name", 10, []string{"ctx.user.name string", "vuka.User.Name"}},
	} {
		got := hover(h.needle, h.delta)
		for _, w := range h.wants {
			if !strings.Contains(got, w) {
				t.Errorf("hover of %s+%d: no %q in %s", h.needle, h.delta, w, got)
			}
		}
	}

	// formatting and the on-save actions leave the markup without a
	// package clause, imports or a script
	edits, _ := c.call("textDocument/formatting", map[string]any{"textDocument": map[string]any{"uri": uri},
		"options": map[string]any{"tabSize": 2, "insertSpaces": true}}).([]any)
	formatted := src
	if len(edits) > 0 {
		formatted = applyEdits(src, edits)
	}
	if strings.Contains(formatted, "package") || strings.Contains(formatted, "<script") || strings.Contains(formatted, "import") {
		t.Errorf("formatting:\n%s", formatted)
	}
	for _, only := range [][]any{{"source.organizeImports"}, {"source.fixAll"}, {"source"}, nil} {
		ctx := map[string]any{"diagnostics": []any{}}
		if only != nil {
			ctx["only"] = only
		}
		got := c.call("textDocument/codeAction", map[string]any{"textDocument": map[string]any{"uri": uri},
			"range": lspRange{positionOf([]byte(src), 0), positionOf([]byte(src), len(src))}, "context": ctx})
		if s := jsonOf(got); strings.Contains(s, "package ") || strings.Contains(s, "<script") || strings.Contains(s, "import") {
			t.Errorf("code actions %v: %s", only, s)
		}
	}

	// a misspelt field: the engine's compile error
	bad := strings.Replace(src, "{Count}", "{Cuont}", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 5},
		"contentChanges": []any{map[string]any{"text": bad}}})
	ds := c.waitDiags(uri, func(ds []any) bool { return strings.Contains(jsonOf(ds), "Cuont") })
	if got := jsonOf(ds); !strings.Contains(got, "Cuont is no field of the page's state") || !strings.Contains(got, "Count") || !strings.Contains(got, `"line":1`) {
		t.Errorf("a misspelt field: %s", got)
	}

	// a page no struct pairs with: a hint
	orphan := pathToURI(filepath.Join(dir, "resources/pages/orphan.vuka.html"))
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": orphan, "languageId": "vuka-html", "version": 1, "text": lspEmbedApp["resources/pages/orphan.vuka.html"]}})
	ds = c.waitDiags(orphan, func(ds []any) bool { return len(ds) > 0 })
	if got := jsonOf(ds); len(ds) != 1 || !strings.Contains(got, `"severity":3`) || !strings.Contains(got, "vuka.Component named Orphan") {
		t.Errorf("an orphan page: %s", got)
	}
}

// TestEmbedPageOf: the pairing follows the engine's rule — the tree the
// Go names (embed.Dir, an adapter's Config.Dir) or the defaults; a file's
// path and a type's name by HostPageKey; embed.File pinning one — and a
// directory with Go of its own is no pages tree.
func TestEmbedPageOf(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.24\n\nrequire github.com/vuka-lang/vuka/embed/v2 v2.28.3\n",
		"main.go": `package main

import "github.com/vuka-lang/vuka/embed/v2"

type RoomsView struct{ embed.Page }

type Lobby struct {
	embed.Page
	Topic embed.Bind[string]
	Log   Logger
	cache map[string]int
	Skip  int ` + "`vuka:\"-\"`" + `
}

type Logger interface{ Print(string) }

type Other struct{ embed.Page }

func main() {
	app, _ := embed.New(embed.Dir("views"))
	app.Page(&Other{}, embed.File("rooms/special"))
}
`,
		"views/rooms/view.vuka.html":      "<p>view</p>\n",
		"views/rooms/special.vuka.html":   "<p>special</p>\n",
		"views/lobby.vuka.html":           "<p>{Topic}</p>\n",
		"views/other.vuka.html":           "<p>other</p>\n",
		"views/components/card.vuka.html": "<div>{title}</div>\n",
		"pages/index.vuka.html":           "<p>default tree</p>\n",
		"web/page.vuka.html":              "<p>not a tree</p>\n",
		"mixed/page.vuka.html":            "<p>beside Go</p>\n",
		"mixed/x.go":                      "package mixed\n",
	}
	for name, src := range files {
		writeFile(t, filepath.Join(dir, name), src)
	}
	of := func(name string) *embedPage {
		p := filepath.Join(dir, name)
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return embedPageOf(p, src)
	}
	for _, c := range []struct{ file, typ string }{
		{"views/rooms/view.vuka.html", "RoomsView"},
		{"views/rooms/special.vuka.html", "Other"},
		{"views/lobby.vuka.html", "Lobby"},
		{"views/other.vuka.html", ""},
		{"pages/index.vuka.html", ""},
	} {
		pg := of(c.file)
		if pg == nil {
			t.Errorf("%s: no embed page", c.file)
			continue
		}
		got := ""
		if pg.typ != nil {
			got = pg.typ.name
		}
		if got != c.typ {
			t.Errorf("%s: paired with %q, want %q", c.file, got, c.typ)
		}
	}
	if pg := of("views/components/card.vuka.html"); pg == nil || pg.role != 1 || pg.typ != nil {
		t.Errorf("a component: %+v", pg)
	}
	for _, f := range []string{"web/page.vuka.html", "mixed/page.vuka.html"} {
		if pg := of(f); pg != nil {
			t.Errorf("%s: an embed page in %s", f, pg.root)
		}
	}
	lobby := of("views/lobby.vuka.html")
	if fields := lobby.typ.state(); strings.Join(fields, ",") != "Topic" {
		t.Errorf("Lobby's state %v", fields)
	}
	if errs := lobby.check(filepath.Join(dir, "views/lobby.vuka.html"), []byte("<p>{Log}</p>\n")); len(errs) != 1 || !strings.Contains(errs[0].Msg, "Log is no field") {
		t.Errorf("reading an injected field: %v", errs)
	}
}

// lspEmbedDomains is a host app of two domain packages, each with an
// Index page in a tree of its own, beside a root tree of shared components.
var lspEmbedDomains = map[string]string{
	"modules/users/users.go": `package users

import (
	stdembed "embed"

	"github.com/vuka-lang/vuka/embed/v2"
)

//go:embed all:pages
var Pages stdembed.FS

func Register(app *vuka.App) error { return app.Tree("users", Pages) }

type Index struct {
	vuka.Component
	Names []string
}

type Edit struct {
	vuka.Component
	Reason string
}
`,
	"modules/employers/employers.go": `package employers

import (
	stdembed "embed"

	"github.com/vuka-lang/vuka/embed/v2"
)

//go:embed all:pages
var Pages stdembed.FS

func Register(app *vuka.App) error { return app.Tree("employers", Pages) }

type Index struct {
	vuka.Component
	Companies []string
}
`,
	"modules/users/pages/index.vuka.html":              "<main><p>{Names}</p><components.Badge/></main>\n",
	"modules/users/pages/[id]/edit.vuka.html":          "<main><p>{Reason}</p></main>\n",
	"modules/employers/pages/index.vuka.html":          "<main><p>{Companies}</p><components.Row name={Companies}/></main>\n",
	"modules/employers/pages/components/row.vuka.html": "<p>{name}</p>\n",
	"resources/pages/components/badge.vuka.html":       "<span>badge</span>\n",
}

// TestEmbedDomainTrees: a domain package's embedded pages directory is a
// tree of its own — its pages pair with its package's structs (two Index
// pages, one name), a [param] path with the struct the route's parameter
// leaves, its components resolve in the tree first and then in the root's.
func TestEmbedDomainTrees(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/app\n\ngo 1.24\n\nrequire github.com/vuka-lang/vuka/embed/v2 v2.28.3\n")
	for name, src := range lspEmbedDomains {
		writeFile(t, filepath.Join(dir, name), src)
	}
	of := func(name string) *embedPage {
		p := filepath.Join(dir, name)
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return embedPageOf(p, src)
	}
	for _, c := range []struct{ file, typ, owner string }{
		{"modules/users/pages/index.vuka.html", "Index", "users"},
		{"modules/users/pages/[id]/edit.vuka.html", "Edit", "users"},
		{"modules/employers/pages/index.vuka.html", "Index", "employers"},
	} {
		pg := of(c.file)
		if pg == nil || pg.typ == nil {
			t.Errorf("%s: unpaired (%+v)", c.file, pg)
			continue
		}
		if filepath.Base(pg.typ.dir) != c.owner || pg.typ.name != c.typ {
			t.Errorf("%s: paired with %s's %s, want %s's %s", c.file, filepath.Base(pg.typ.dir), pg.typ.name, c.owner, c.typ)
		}
	}
	// each Index reads its own struct's state, and nothing else's
	users := of("modules/users/pages/index.vuka.html")
	if errs := users.check(filepath.Join(dir, "modules/users/pages/index.vuka.html"), []byte("<p>{Companies}</p>\n")); len(errs) != 1 || !strings.Contains(errs[0].Msg, "Companies is no field") {
		t.Errorf("users.Index reading employers.Index's field: %v", errs)
	}
	employers := of("modules/employers/pages/index.vuka.html")
	src, _ := os.ReadFile(filepath.Join(dir, "modules/employers/pages/index.vuka.html"))
	if errs := employers.check(filepath.Join(dir, "modules/employers/pages/index.vuka.html"), src); len(errs) != 0 {
		t.Errorf("employers.Index: %v", errs)
	}
	// the domain's components, then the root's
	src, _ = os.ReadFile(filepath.Join(dir, "modules/users/pages/index.vuka.html"))
	if errs := users.check(filepath.Join(dir, "modules/users/pages/index.vuka.html"), src); len(errs) != 0 {
		t.Errorf("users.Index placing the root's Badge: %v", errs)
	}
	if errs := users.check(filepath.Join(dir, "modules/users/pages/index.vuka.html"), []byte("<components.Row name={Names}/>\n")); len(errs) == 0 {
		t.Error("users.Index places employers' Row")
	}
	// a page no struct of the package pairs with
	writeFile(t, filepath.Join(dir, "modules/users/pages/orphan.vuka.html"), "<p>x</p>\n")
	if pg := of("modules/users/pages/orphan.vuka.html"); pg == nil || pg.typ != nil {
		t.Errorf("an orphan: %+v", pg)
	}
	// the root tree's pages never pair with a domain's structs by accident
	writeFile(t, filepath.Join(dir, "resources/pages/edit.vuka.html"), "<p>x</p>\n")
	if pg := of("resources/pages/edit.vuka.html"); pg == nil || pg.own != "" || pg.typ == nil {
		t.Errorf("the root tree's edit: %+v", pg)
	}
}

// The editor answers inside a domain tree's pages: its own struct's fields.
func TestLSPEmbedDomainTrees(t *testing.T) {
	c, dir, _ := startLSPWithMod(t, lspEmbedDomains, embedModFile)
	for name, field := range map[string]string{
		"modules/users/pages/index.vuka.html":     "Names",
		"modules/employers/pages/index.vuka.html": "Companies",
	} {
		path := filepath.Join(dir, name)
		uri := pathToURI(path)
		src := lspEmbedDomains[name]
		c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": src}})
		c.waitDiags(uri, func(ds []any) bool {
			if len(ds) > 0 {
				t.Errorf("%s: %s", name, jsonOf(ds))
			}
			return true
		})
		i := strings.Index(src, "{"+field+"}")
		got, _ := c.call("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": positionOf([]byte(src), i+2)}).(map[string]any)
		if !strings.Contains(jsonOf(got), `"`+field+`"`) {
			t.Errorf("%s: completion lacks %s: %s", name, field, jsonOf(got))
		}
		// definition: into the package's own struct
		locs, _ := c.call("textDocument/definition", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": positionOf([]byte(src), i+2)}).([]any)
		if len(locs) != 1 {
			t.Errorf("%s: definition %v", name, locs)
			continue
		}
		file := uriToPath(locs[0].(map[string]any)["uri"].(string))
		if filepath.Base(filepath.Dir(file)) != strings.Split(name, "/")[1] {
			t.Errorf("%s: definition in %s", name, file)
		}
	}
}

// lspEmbedRootTree is the layout vuka:install writes: the root tree
// embedded by resources/pages.go and passed as Config.Pages, its structs in
// another package. The //go:embed names no domain tree.
var lspEmbedRootTree = map[string]string{
	"resources/pages.go": `package resources

import (
	"embed"
	"io/fs"
)

//go:embed all:pages
var pagesFiles embed.FS

var Pages, _ = fs.Sub(pagesFiles, "pages")
`,
	"main.go": `package main

import (
	vukalaravel "github.com/vuka-lang/vuka/embed/laravel/v2"

	"example.com/app/resources"
)

var cfg = vukalaravel.Config{Pages: resources.Pages}

func main() {}
`,
}

func TestLSPEmbedRootTree(t *testing.T) {
	files := map[string]string{}
	for k, v := range lspEmbedApp {
		files[k] = v
	}
	for k, v := range lspEmbedRootTree {
		files[k] = v
	}
	c, dir, _ := startLSPWithMod(t, files, embedModFile)
	name := "resources/pages/counter.vuka.html"
	uri := pathToURI(filepath.Join(dir, name))
	src := files[name]
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": src}})
	for _, w := range []string{"Add", "Count"} {
		at := positionOf([]byte(src), strings.Index(src, "{"+w)+1)
		hover, _ := c.call("textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": at}).(map[string]any)
		if !strings.Contains(jsonOf(hover), "Counter") {
			t.Errorf("hover on %s: %s", w, jsonOf(hover))
		}
		locs, _ := c.call("textDocument/definition", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": at}).([]any)
		if len(locs) != 1 || filepath.Base(uriToPath(locs[0].(map[string]any)["uri"].(string))) != "counter.go" {
			t.Errorf("definition of %s: %v", w, locs)
		}
	}
	m := embedModuleOf(dir)
	m.mu.Lock()
	trees := len(m.trees)
	m.mu.Unlock()
	if trees != 0 {
		t.Errorf("a go:embed alone made %d domain trees", trees)
	}
}

// An adapter Config's Shared and IslandSources, and embed.Shared, tell the
// editor what the page reads: ctx.shared.name and <Badge/> are not errors.
func TestEmbedConfigDeclaresSharedAndIslands(t *testing.T) {
	for name, decl := range map[string]string{
		"config": `var cfg = vukalaravel.Config[int]{Shared: nil, SharedFields: []string{"name"}, IslandSources: "islands", Dir: "views"}`,
		"option": `var _ = embed.Shared(nil, "name")
var _ = embed.IslandSources("islands")
var _ = embed.Dir("views")
var _ vukalaravel.Presenter`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for f, src := range map[string]string{
				"go.mod": "module example.com/app\n\ngo 1.24\n\nrequire github.com/vuka-lang/vuka/embed/laravel/v2 v2.28.3\n",
				"main.go": `package main

import (
	vukalaravel "github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/v2"
)

type Home struct{ embed.Page }

` + decl + "\n",
				"views/home.vuka.html": "<main><p>{ctx.shared.name}</p><Badge count={1} client:load /></main>\n",
				"islands/Badge.vue":    "<template><i>{{ count }}</i></template>\n<script setup lang=\"ts\">defineProps<{ count: number }>()</script>\n",
			} {
				writeFile(t, filepath.Join(dir, f), src)
			}
			p := filepath.Join(dir, "views/home.vuka.html")
			src, _ := os.ReadFile(p)
			pg := embedPageOf(p, src)
			if pg == nil {
				t.Fatal("no embed page")
			}
			if errs := pg.check(p, src); len(errs) != 0 {
				t.Fatalf("a page reading ctx.shared and placing an island: %v", errs)
			}
			if errs := pg.check(p, []byte("<main><p>{ctx.shared.other}</p></main>\n")); len(errs) != 1 {
				t.Fatalf("a shared field the declaration doesn't list: %v", errs)
			}
		})
	}
}

// lspStateApp is a page with browser state beside its server state: the
// markup reads and writes the states the editor knows from the struct.
var lspStateApp = map[string]string{
	"pages/tabs.go": `package pages

import (
	"github.com/vuka-lang/vuka/embed/v2"
)

type Tabs struct {
	vuka.Component
	open  vuka.State[bool]
	Tab   vuka.State[string] ` + "`notify:\"OnTab\"`" + `
	Count vuka.State[int]
	Price vuka.State[int]
	Total vuka.Derived[int] ` + "`from:\"Count * Price\"`" + `
	Seen  string
}

func (p *Tabs) OnTab(tab string) error { p.Seen = tab; return nil }
`,
	"resources/pages/tabs.vuka.html": `<section>
  <button onClick={open = !open}>Toggle</button>
  <button onClick.optimistic={Tab = "details"; open = true; OnTab("details")}>Details</button>
  <p class:selected={Tab == "details"} hidden={!open}>{Total} {Seen}</p>
  <div show={open} transition={ui.Fade(150 * time.Millisecond)}>x</div>
</section>
`,
}

// TestLSPEmbedBrowserState: the editor reads a struct's States and Deriveds
// as the engine does, so the markup that reads and writes them is clean and
// a read where the server renders is the compiler's E0377.
func TestLSPEmbedBrowserState(t *testing.T) {
	c, dir, _ := startLSPWithMod(t, lspStateApp, embedModFile)
	name := "resources/pages/tabs.vuka.html"
	uri := pathToURI(filepath.Join(dir, name))
	src := lspStateApp[name]
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": src}})
	c.waitDiags(uri, func(ds []any) bool {
		if len(ds) > 0 {
			t.Errorf("tabs.vuka.html: %s", jsonOf(ds))
		}
		return true
	})
	bad := strings.Replace(src, "<div show", "if open {\n    <p>wide</p>\n  }\n  <div show", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 2}, "contentChanges": []any{map[string]any{"text": bad}}})
	c.waitDiags(uri, func(ds []any) bool {
		if len(ds) == 0 || !strings.Contains(jsonOf(ds), "E0377") {
			return false
		}
		return true
	})
}
