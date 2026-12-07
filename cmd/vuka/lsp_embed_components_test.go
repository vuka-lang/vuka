package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const lspHeaderComponent = `<header>
  <h1>{title}</h1>
  if home {
    <a href={home}>Home</a>
  }
  if !noBack {
    <button type="button">Back</button>
  }
  if children {
    <div>{children}</div>
  }
</header>
`

// lspEmbedComponents is the root tree's page, layout and component: the
// page and the layout place <components.PageHeader/>.
func lspEmbedComponents() map[string]string {
	files := map[string]string{}
	for k, v := range lspEmbedApp {
		files[k] = v
	}
	for k, v := range lspEmbedRootTree {
		files[k] = v
	}
	files["resources/pages/counter.vuka.html"] = `<components.PageHeader title="Counter" home="/ajira" noBack />
<h1>{Count}</h1>
`
	files["resources/pages/components/page-header.vuka.html"] = lspHeaderComponent
	files["resources/pages/layouts/app.vuka.html"] = `<nav><components.PageHeader title="Menu" /></nav>
<main>{children}</main>
`
	return files
}

// A component tag in an embed page or layout hovers with its props, jumps
// to its file, and completes its names and props; a layout places the
// components a page does, and an unknown one is reported.
func TestLSPEmbedComponents(t *testing.T) {
	files := lspEmbedComponents()
	c, dir, _ := startLSPWithMod(t, files, embedModFile)
	compPath := filepath.Join(dir, "resources/pages/components/page-header.vuka.html")
	open := func(name string) (string, string) {
		uri := pathToURI(filepath.Join(dir, name))
		c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": files[name]}})
		return uri, files[name]
	}
	at := func(uri, text, needle string, delta int) map[string]any {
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

	for _, name := range []string{"resources/pages/counter.vuka.html", "resources/pages/layouts/app.vuka.html"} {
		uri, src := open(name)
		c.waitDiags(uri, func(ds []any) bool {
			if len(ds) > 0 {
				t.Errorf("%s: %s", name, jsonOf(ds))
			}
			return true
		})
		hover, _ := c.call("textDocument/hover", at(uri, src, "PageHeader", 3)).(map[string]any)
		h := jsonOf(hover)
		for _, want := range []string{"components.PageHeader", "title", "home", "noBack", "content between its tags"} {
			if !strings.Contains(h, want) {
				t.Errorf("%s: hover on the tag has no %q: %s", name, want, h)
			}
		}
		if prop, _ := c.call("textDocument/hover", at(uri, src, "title=", 2)).(map[string]any); !strings.Contains(jsonOf(prop), "A prop of") {
			t.Errorf("%s: hover on a prop: %s", name, jsonOf(prop))
		}
		locs, _ := c.call("textDocument/definition", at(uri, src, "PageHeader", 3)).([]any)
		if len(locs) != 1 || uriToPath(locs[0].(map[string]any)["uri"].(string)) != compPath {
			t.Errorf("%s: definition of the tag: %v", name, locs)
		}
	}

	uri, _ := open("resources/pages/counter.vuka.html")
	typed := strings.Replace(files["resources/pages/counter.vuka.html"], `title="Counter" home="/ajira" noBack />`, `title="Counter" />`, 1)
	typed = strings.Replace(typed, "<components.PageHeader", "<components.PageHeader  ", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 2},
		"contentChanges": []any{map[string]any{"text": typed}}})
	got := labels(c.call("textDocument/completion", at(uri, typed, "PageHeader  ", len("PageHeader  "))))
	if !strings.Contains(got, ",home,") || !strings.Contains(got, ",noBack,") || strings.Contains(got, ",title,") {
		t.Errorf("props of a tag with title given: %s", got)
	}
	names := strings.Replace(files["resources/pages/counter.vuka.html"], "<components.PageHeader", "<components.", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 3},
		"contentChanges": []any{map[string]any{"text": names}}})
	if got := labels(c.call("textDocument/completion", at(uri, names, "<components.", len("<components.")))); !strings.Contains(got, ",PageHeader,") {
		t.Errorf("components after <components.: %s", got)
	}

	layout := "resources/pages/layouts/app.vuka.html"
	luri := pathToURI(filepath.Join(dir, layout))
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": luri, "version": 2},
		"contentChanges": []any{map[string]any{"text": strings.Replace(files[layout], "PageHeader", "Missing", 1)}}})
	c.waitDiags(luri, func(ds []any) bool {
		if !strings.Contains(jsonOf(ds), "components.Missing") {
			return false
		}
		return true
	})
}

// lspEmbedStructs is a module with a typed stateless component, a live one
// and a page with a URL field, their structs in Go.
func lspEmbedStructs() map[string]string {
	files := map[string]string{}
	for k, v := range lspEmbedApp {
		files[k] = v
	}
	for k, v := range lspEmbedRootTree {
		files[k] = v
	}
	files["pages/header.go"] = `package pages

import (
	"context"

	"github.com/vuka-lang/vuka/embed/v2"
)

// PageHeader is the heading of a page.
type PageHeader struct {
	vuka.Component
	// Title is the page's name.
	Title  string
	Home   string
	NoBack bool
}

// Tally is a counter with its own state per placement.
type Tally struct {
	vuka.Component
	// Label names the counter.
	Label string
	// Total is the counter's own state.
	Total vuka.State[int]
}

// Inc adds one.
func (t *Tally) Inc(ctx context.Context) error { return nil }

// Doubled is the total twice.
func (t *Tally) Doubled() int { return t.Total.Get() * 2 }

type Room struct {
	vuka.Component
	// ID is the room's.
	ID vuka.URL[int]
}
`
	files["resources/pages/components/page-header.vuka.html"] = "<header>\n  <h1>{Title}</h1>\n  if !NoBack {\n    <a href={Home}>back</a>\n  }\n</header>\n"
	files["resources/pages/components/tally.vuka.html"] = "<div>\n  <b>{Label}: {Total}</b>\n  <i>{Doubled}</i>\n  <button onClick={Inc()}>+</button>\n</div>\n"
	files["resources/pages/counter.vuka.html"] = "<components.PageHeader title=\"Counter\" noBack />\n<components.Tally key=\"a\" label=\"a\" />\n<h1>{Count}</h1>\n"
	files["resources/pages/room.vuka.html"] = "<p>{ID}</p>\n"
	return files
}

// A component with a Go struct hovers, completes and jumps by the struct's
// fields, in a tag and in its own template, across a stateless, a live
// component and a page.
func TestLSPEmbedTypedComponents(t *testing.T) {
	files := lspEmbedStructs()
	c, dir, _ := startLSPWithMod(t, files, embedModFile)
	header := filepath.Join(dir, "pages/header.go")
	open := func(name string) (string, string) {
		uri := pathToURI(filepath.Join(dir, name))
		c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": files[name]}})
		return uri, files[name]
	}
	at := func(uri, text, needle string, delta int) map[string]any {
		i := strings.Index(text, needle)
		if i < 0 {
			t.Fatalf("no %q in %q", needle, text)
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
	hover := func(uri, text, needle string, delta int) string {
		h, _ := c.call("textDocument/hover", at(uri, text, needle, delta)).(map[string]any)
		return jsonOf(h)
	}
	mustHave := func(what, got string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(got, w) {
				t.Errorf("%s has no %q: %s", what, w, got)
			}
		}
	}

	uri, src := open("resources/pages/counter.vuka.html")
	c.waitDiags(uri, func(ds []any) bool {
		if len(ds) > 0 {
			t.Errorf("counter: %s", jsonOf(ds))
		}
		return true
	})
	mustHave("hover on the typed tag", hover(uri, src, "PageHeader", 3), "Title string", "Home string", "NoBack bool", "PageHeader", "header.go")
	mustHave("hover on a prop", hover(uri, src, "title=", 2), "Title string", "A prop of", "Title is the page's name")
	mustHave("hover on the live tag", hover(uri, src, "Tally", 3), "A live component", "State field Total", "key")
	mustHave("hover on key", hover(uri, src, "key=", 1), "instances")
	locs, _ := c.call("textDocument/definition", at(uri, src, "title=", 2)).([]any)
	if len(locs) != 1 || uriToPath(locs[0].(map[string]any)["uri"].(string)) != header {
		t.Errorf("definition of a prop: %v", locs)
	}

	bad := "<components.PageHeader title=\"x\" noBack=\"yes\" />\n"
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 2}, "contentChanges": []any{map[string]any{"text": bad}}})
	c.waitDiags(uri, func(ds []any) bool { return strings.Contains(jsonOf(ds), "NoBack is a bool") })

	spaced := "<components.PageHeader title=\"x\"  />\n<components.Tally  />\n"
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 3}, "contentChanges": []any{map[string]any{"text": spaced}}})
	got := labels(c.call("textDocument/completion", at(uri, spaced, "title=\"x\"  ", len("title=\"x\"  "))))
	if !strings.Contains(got, ",Home,") || !strings.Contains(got, ",NoBack,") || strings.Contains(got, ",Title,") {
		t.Errorf("props of the header with a title: %s", got)
	}
	got = labels(c.call("textDocument/completion", at(uri, spaced, "Tally  ", len("Tally  "))))
	if !strings.Contains(got, ",Label,") || !strings.Contains(got, ",key,") || strings.Contains(got, ",Total,") {
		t.Errorf("props of the live tag: %s", got)
	}

	tally, tsrc := open("resources/pages/components/tally.vuka.html")
	c.waitDiags(tally, func(ds []any) bool {
		if len(ds) > 0 {
			t.Errorf("tally: %s", jsonOf(ds))
		}
		return true
	})
	mustHave("hover on state", hover(tally, tsrc, "Total}", 1), "Total vuka.State[int]", "own state", "live component")
	mustHave("hover on a prop", hover(tally, tsrc, "Label}", 1), "a prop", "Label names the counter")
	mustHave("hover on a computed value", hover(tally, tsrc, "Doubled}", 1), "computed value", "Doubled is the total twice")
	mustHave("hover on an event", hover(tally, tsrc, "Inc()", 1), "an event of the live component")
	locs, _ = c.call("textDocument/definition", at(tally, tsrc, "Total}", 1)).([]any)
	if len(locs) != 1 || uriToPath(locs[0].(map[string]any)["uri"].(string)) != header {
		t.Errorf("definition of state: %v", locs)
	}
	open2 := "<div>{}</div>\n"
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": tally, "version": 2}, "contentChanges": []any{map[string]any{"text": open2}}})
	got = labels(c.call("textDocument/completion", at(tally, open2, "{}", 1)))
	for _, want := range []string{",Label,", ",Total,", ",Doubled,", ",Inc,"} {
		if !strings.Contains(got, want) {
			t.Errorf("a live component's names have no %s: %s", want, got)
		}
	}

	hdr, hsrc := open("resources/pages/components/page-header.vuka.html")
	c.waitDiags(hdr, func(ds []any) bool {
		if len(ds) > 0 {
			t.Errorf("page header: %s", jsonOf(ds))
		}
		return true
	})
	mustHave("hover on a stateless prop", hover(hdr, hsrc, "Title}", 1), "a prop", "Title string", "component")
	undeclared := strings.Replace(hsrc, "{Title}", "{Titel}", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": hdr, "version": 2}, "contentChanges": []any{map[string]any{"text": undeclared}}})
	c.waitDiags(hdr, func(ds []any) bool {
		return strings.Contains(jsonOf(ds), "Titel") && strings.Contains(jsonOf(ds), "Title")
	})

	room, rsrc := open("resources/pages/room.vuka.html")
	c.waitDiags(room, func(ds []any) bool { return true })
	mustHave("hover on a URL field", hover(room, rsrc, "ID}", 1), "ID vuka.URL[int]", "bound from the URL", "ID is the room's")
}
