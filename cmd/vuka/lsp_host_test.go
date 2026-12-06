package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lspHostApp is a Python app as vuka new scaffolds it: no go.mod, a
// vuka.toml and app.py beside pages/, a layout and a component reading
// the state of what they wrap or are given, and a page whose class is its
// <script lang="python">.
var lspHostApp = map[string]string{
	"vuka.toml":                 "[server]\naddr = \":8080\"\n",
	"pyproject.toml":            "[project]\nname = \"shop\"\ndependencies = [\"vuka\"]\n",
	"app.py":                    "import vuka\n\nvuka.run()\n",
	"layouts/default.vuka.html": "<main>\n  if messages {\n    <p>{messages}</p>\n  }\n  {children}\n</main>\n",
	"layouts/head.vuka.html":    "<link rel=\"icon\" href=\"/logo.svg\" />\n",
	"components/card.vuka.html": "<section>\n  <h2>{title}</h2>\n  {children}\n</section>\n",
	"islands/Counter.ts":        "interface Props {\n  count: number\n  onAdd?: (n: number) => void\n}\n\nexport function mount(el: HTMLElement, props: Props) {}\n",
	"pages/index.vuka.html": "<script lang=\"python\">\nimport vuka\n\n\n@vuka.live()\nclass Home(vuka.Live):\n    count: int = 0\n\n    def add(self, n: int):\n        self.count += n\n</script>\n\n" +
		"<components.Card title=\"Counter\">\n  <p>{count}</p>\n  <button onClick={add(1)}>+1</button>\n  <ui.Island>\n    <Counter count={count} onAdd={add} client:load />\n  </ui.Island>\n</components.Card>\n",
}

// TestLSPHostProject: in a host project (a Python app: no go.mod, a
// vuka.toml beside pages/) the editor checks a .vuka.html as the host
// build compiles it — a layout or a component is markup alone, never asked
// for a Go struct; a page places the project's components and islands —
// and still reports the host compiler's errors (vuka-lang/vuka#715).
func TestLSPHostProject(t *testing.T) {
	dir := t.TempDir()
	for name, src := range lspHostApp {
		writeFile(t, filepath.Join(dir, name), src)
	}
	c := startLSPAt(t, dir, lspOptions{renameCommands: true})
	for _, name := range []string{"layouts/default.vuka.html", "layouts/head.vuka.html", "components/card.vuka.html", "pages/index.vuka.html"} {
		uri := pathToURI(filepath.Join(dir, name))
		c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": lspHostApp[name]}})
		c.waitDiags(uri, func(ds []any) bool {
			if len(ds) > 0 {
				t.Errorf("%s: %s", name, jsonOf(ds))
			}
			return true
		})
	}

	// the host compiler's own errors are reported, at the markup
	name := "layouts/default.vuka.html"
	uri := pathToURI(filepath.Join(dir, name))
	bad := strings.Replace(lspHostApp[name], "{children}", "{children}\n  <p>{</p>", 1)
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 2},
		"contentChanges": []any{map[string]any{"text": bad}}})
	got := jsonOf(c.waitDiags(uri, func(ds []any) bool { return len(ds) > 0 }))
	if strings.Contains(got, "no struct above it") || !strings.Contains(got, `"line":5`) {
		t.Errorf("a host layout's error: %s", got)
	}
}

// TestHostTemplateRoot: a template is a host project's as the host build
// finds one — pages/ beside app.py, pyproject.toml or vuka.toml with no
// go.mod above, a host page itself, or under a folder whose pages/ have a
// host page (a Python app kept inside a Go module) — and a Go app's
// templates, pages/ and all, are not.
func TestHostTemplateRoot(t *testing.T) {
	dir := t.TempDir()
	py := filepath.Join(dir, "py")
	for name, src := range lspHostApp {
		writeFile(t, filepath.Join(py, name), src)
	}
	mod := filepath.Join(dir, "mod")
	writeFile(t, filepath.Join(mod, "go.mod"), "module example.com/app\n\ngo 1.24\n")
	writeFile(t, filepath.Join(mod, "pages", "index.vuka.html"), "<script lang=\"go\">\npackage pages\n\ntype Index struct{}\n</script>\n\n<p>hi</p>\n")
	writeFile(t, filepath.Join(mod, "layouts", "base.vuka.html"), "<main>{children}</main>\n")
	nested := filepath.Join(mod, "scaffold", "python")
	writeFile(t, filepath.Join(nested, "pages", "index.vuka.html"), lspHostApp["pages/index.vuka.html"])
	writeFile(t, filepath.Join(nested, "layouts", "default.vuka.html"), lspHostApp["layouts/default.vuka.html"])
	writeFile(t, filepath.Join(mod, "loose", "page.vuka.html"), "<!-- a page -->\n"+lspHostApp["pages/index.vuka.html"])
	for _, c := range []struct {
		file, root string
	}{
		{filepath.Join(py, "layouts", "default.vuka.html"), py},
		{filepath.Join(py, "components", "card.vuka.html"), py},
		{filepath.Join(py, "pages", "index.vuka.html"), py},
		{filepath.Join(nested, "layouts", "default.vuka.html"), nested},
		{filepath.Join(mod, "loose", "page.vuka.html"), mod},
		{filepath.Join(mod, "layouts", "base.vuka.html"), ""},
		{filepath.Join(mod, "pages", "index.vuka.html"), ""},
	} {
		src, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatal(err)
		}
		root, ok := hostTemplateRoot(c.file, src)
		if want := c.root != ""; ok != want || ok && !sameFile(root, c.root) {
			t.Errorf("%s: host project %q, %v; want %q", c.file, root, ok, c.root)
		}
	}
}
