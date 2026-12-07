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
