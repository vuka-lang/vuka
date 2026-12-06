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

type Store struct{}

// Counter counts.
type Counter struct {
	embed.Page
	Count int // the count so far
	Store *Store
}

// Add adds n.
func (c *Counter) Add(ctx context.Context, n int) error {
	c.Count += n
	return nil
}

func (c *Counter) Mount(ctx context.Context) error { return nil }
`,
	"resources/pages/counter.vuka.html": "<main>\n  <p>{Count}</p>\n  <button onClick={Add(1)}>+1</button>\n</main>\n",
	"resources/pages/orphan.vuka.html":  "<p>no struct</p>\n",
}

func embedModFile(mod string) string {
	return mod + "\nrequire github.com/vuka-lang/vuka/embed/v2 v2.28.3\n"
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
	for _, not := range []string{",Store,", ",Mount,"} {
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
	if got := labels(c.call("textDocument/completion", at(ctxSrc, "ctx.u", 5))); !strings.Contains(got, ",user,") || !strings.Contains(got, ",can,") {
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

	// definition: into the struct's Go
	goPath := filepath.Join(dir, "pages", "counter.go")
	for _, c2 := range []struct {
		needle string
		line   float64
	}{{"{Count}", 13}, {"Add(1)", 18}} {
		locs, _ := c.call("textDocument/definition", at(src, c2.needle, 2)).([]any)
		if len(locs) != 1 {
			t.Fatalf("definition of %s: %v", c2.needle, locs)
		}
		loc := locs[0].(map[string]any)
		r := loc["range"].(map[string]any)["start"].(map[string]any)
		if !sameFile(uriToPath(loc["uri"].(string)), goPath) || r["line"] != c2.line {
			t.Errorf("definition of %s: %s", c2.needle, jsonOf(loc))
		}
	}
	// hover: the field's declaration and doc
	h, _ := c.call("textDocument/hover", at(src, "{Count}", 2)).(map[string]any)
	if got := jsonOf(h); !strings.Contains(got, "Count int") || !strings.Contains(got, "the count so far") {
		t.Errorf("hover of Count: %s", got)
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
	if got := jsonOf(ds); len(ds) != 1 || !strings.Contains(got, `"severity":3`) || !strings.Contains(got, "embed.Page named Orphan") {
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
	Topic embed.State[string]
	Log   Logger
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
	fields, signals := lobby.typ.state()
	if strings.Join(fields, ",") != "Topic" || strings.Join(signals, ",") != "Topic" {
		t.Errorf("Lobby's state %v, signals %v", fields, signals)
	}
	if errs := lobby.check(filepath.Join(dir, "views/lobby.vuka.html"), []byte("<p>{Log}</p>\n")); len(errs) != 1 || !strings.Contains(errs[0].Msg, "Log is no field") {
		t.Errorf("reading an injected field: %v", errs)
	}
}
