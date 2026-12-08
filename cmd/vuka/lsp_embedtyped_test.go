package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lspTypedApp is an embed page whose markup reads nested and looped
// fields: the editor types them from the Go struct.
var lspTypedApp = map[string]string{
	"pages/dashboard.go": `package pages

import "github.com/vuka-lang/vuka/embed/v2"

// Tile is one figure of the dashboard.
type Tile struct {
	// Label names the figure.
	Label string ` + "`json:\"label\"`" + `
	Icon  string ` + "`json:\"icon\"`" + `
	Value string ` + "`json:\"value\"`" + `
}

type Stats struct {
	Orders int
}

type Dashboard struct {
	vuka.Component
	Tiles []Tile
	Stats Stats
}
`,
	"resources/pages/dashboard.vuka.html": `<main>
  for _, t := range Tiles {
    <p>{t.Label} {t.Value}</p>
  }
  <b>{Stats.Orders}</b>
</main>
`,
}

// TestLSPEmbedTyped: a looped and a nested path complete, hover and jump
// by the Go struct; a JSON spelling is an error whose quick fix writes the
// Go name.
func TestLSPEmbedTyped(t *testing.T) {
	c, dir, init := startLSPWithMod(t, lspTypedApp, embedModFile)
	_ = init
	uri := pathToURI(filepath.Join(dir, "resources/pages/dashboard.vuka.html"))
	src := lspTypedApp["resources/pages/dashboard.vuka.html"]
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": src}})
	c.waitDiags(uri, func(ds []any) bool {
		if len(ds) > 0 {
			t.Errorf("diagnostics on a right page: %s", jsonOf(ds))
		}
		return true
	})

	typed := strings.NewReplacer("{t.Label}", "{t.}", "{Stats.Orders}", "{Stats.}").Replace(src)
	setText(c, uri, 2, typed)
	got := jsonOf(c.call("textDocument/completion", importsAt(uri, typed, "{t.}", 3)))
	for _, w := range []string{`"label":"Label"`, `"label":"Icon"`, `"label":"Value"`, "Label names the figure."} {
		if !strings.Contains(got, w) {
			t.Errorf("completion after t.: no %s in %s", w, got)
		}
	}
	if got := importLabels(c.call("textDocument/completion", importsAt(uri, typed, "{Stats.}", 7))); !strings.Contains(got, ",Orders,") {
		t.Errorf("completion after Stats.: %s", got)
	}
	setText(c, uri, 3, src)

	h := jsonOf(c.call("textDocument/hover", importsAt(uri, src, "t.Label", 3)))
	if !strings.Contains(h, "Label string") || !strings.Contains(h, "Label names the figure.") {
		t.Errorf("hover of t.Label: %s", h)
	}
	locs, _ := c.call("textDocument/definition", importsAt(uri, src, "t.Label", 3)).([]any)
	if len(locs) != 1 {
		t.Fatalf("definition of t.Label: %v", locs)
	}
	loc := locs[0].(map[string]any)
	file := uriToPath(loc["uri"].(string))
	line := int(loc["range"].(map[string]any)["start"].(map[string]any)["line"].(float64))
	text, _ := os.ReadFile(file)
	if !sameFile(file, filepath.Join(dir, "pages", "dashboard.go")) || !strings.Contains(strings.Split(string(text), "\n")[line], "Label string") {
		t.Errorf("definition of t.Label: %s line %d", file, line)
	}

	bad := strings.Replace(src, "{t.Label}", "{t.label}", 1)
	setText(c, uri, 4, bad)
	ds := c.waitDiags(uri, func(ds []any) bool { return strings.Contains(jsonOf(ds), "by its Go name") })
	if got := jsonOf(ds); !strings.Contains(got, "did you mean t.Label?") || !strings.Contains(got, "E0380") {
		t.Fatalf("a JSON spelling: %s", got)
	}
	actions := jsonOf(c.call("textDocument/codeAction", map[string]any{"textDocument": map[string]any{"uri": uri},
		"range":   lspRange{positionOf([]byte(bad), 0), positionOf([]byte(bad), len(bad))},
		"context": map[string]any{"diagnostics": ds, "only": []any{"quickfix"}}}))
	if !strings.Contains(actions, "Read Label") || !strings.Contains(actions, `"newText":"Label"`) {
		t.Errorf("no quick fix writing the Go name: %s", actions)
	}
	typo := strings.Replace(src, "{t.Label}", "{t.lable}", 1)
	setText(c, uri, 5, typo)
	c.waitDiags(uri, func(ds []any) bool { return strings.Contains(jsonOf(ds), "has no field or method lable") })
}
