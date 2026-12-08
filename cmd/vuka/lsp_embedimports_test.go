package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
)

// lspImportsApp is an embed app whose page's markup calls the packages its
// script imports: the standard library's strings and the module's money.
var lspImportsApp = map[string]string{
	"pages/counter.go": `package pages

import (
	"context"

	"github.com/vuka-lang/vuka/embed/v2"
)

type Counter struct {
	vuka.Component
	Count int
	Title string
	Fee   int64
	Names []string
}

// Add adds n to the count.
func (c *Counter) Add(ctx context.Context, n int) error {
	c.Count += n
	return nil
}

func (c *Counter) Mount(ctx context.Context) error { return nil }

// Crumbs is the page's trail.
func (c *Counter) Crumbs() []string { return []string{c.Title} }

// IsActive tells whether a path is the page's.
func (c *Counter) IsActive(path string) bool { return path == "/counter" }
`,
	"money/money.go": `// Package money formats amounts.
package money

import "fmt"

// Amount is an amount in cents.
type Amount struct {
	// Cents is the whole amount.
	Cents int64
}

// New makes an amount of cents.
func New(cents int64) Amount { return Amount{Cents: cents} }

// Format writes the amount in a currency.
func (a Amount) Format(cur string) string { return fmt.Sprintf("%s %d", cur, a.Cents/100) }

// Chan opens a channel.
func Chan() chan int { return nil }
`,
	"resources/pages/counter.vuka.html": `<script lang="go">
import (
	"strings"

	"lsptest/money"
)
</script>

<main>
  <h1>{strings.ToUpper(Title)}</h1>
  <p>{money.New(Fee).Format("TZS")}</p>
  <p>{strings.Repeat("a", Count)}</p>
  <button onClick={Add(1)}>{Count}</button>
</main>
`,
}

// openImportsPage starts the server on the app and opens the page with text.
func openImportsPage(t *testing.T, text string) (c *lspClient, dir, uri string) {
	t.Helper()
	c, dir, init := startLSPWithMod(t, lspImportsApp, embedModFile)
	caps, _ := init.(map[string]any)["capabilities"].(map[string]any)
	if sh, _ := caps["signatureHelpProvider"].(map[string]any); sh == nil || !strings.Contains(jsonOf(sh), "(") {
		t.Errorf("signature help isn't advertised with its triggers: %s", jsonOf(caps["signatureHelpProvider"]))
	}
	if cp, _ := caps["completionProvider"].(map[string]any); cp == nil || !strings.Contains(jsonOf(cp["triggerCharacters"]), ".") {
		t.Errorf("completion isn't triggered by a dot: %s", jsonOf(caps["completionProvider"]))
	}
	uri = pathToURI(filepath.Join(dir, "resources/pages/counter.vuka.html"))
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": text}})
	return c, dir, uri
}

func importsAt(uri, text, needle string, delta int) map[string]any {
	i := strings.Index(text, needle)
	return map[string]any{"textDocument": map[string]any{"uri": uri}, "position": positionOf([]byte(text), i+delta)}
}

func importLabels(v any) string {
	m, _ := v.(map[string]any)
	items, _ := m["items"].([]any)
	var out []string
	for _, it := range items {
		out = append(out, it.(map[string]any)["label"].(string))
	}
	return "," + strings.Join(out, ",") + ","
}

func setText(c *lspClient, uri string, version int, text string) {
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": version},
		"contentChanges": []any{map[string]any{"text": text}}})
}

// TestLSPEmbedImports: an embed page's script of imports and the calls its
// markup makes: no diagnostics when they are right, completion of a
// package's members and of a call's result, hover with the signature and
// doc, definition into the package's source, signature help, and the
// page's own names still answer.
func TestLSPEmbedImports(t *testing.T) {
	src := lspImportsApp["resources/pages/counter.vuka.html"]
	c, dir, uri := openImportsPage(t, src)
	c.waitDiags(uri, func(ds []any) bool {
		if len(ds) > 0 {
			t.Errorf("diagnostics on a right page: %s", jsonOf(ds))
		}
		return true
	})

	// members of a package, and of what a call returns
	typed := strings.NewReplacer("{strings.ToUpper(Title)}", "{strings.To}", `{money.New(Fee).Format("TZS")}`, "{money.New(Fee).Fo}", "{strings.Repeat(\"a\", Count)}", "{money.}").Replace(src)
	setText(c, uri, 2, typed)
	if got := importLabels(c.call("textDocument/completion", importsAt(uri, typed, "strings.To", 10))); !strings.Contains(got, ",ToUpper,") || !strings.Contains(got, ",Repeat,") || strings.Contains(got, ",toUpper,") {
		t.Errorf("completion after strings.: %s", got)
	}
	if got := importLabels(c.call("textDocument/completion", importsAt(uri, typed, "{money.}", 7))); !strings.Contains(got, ",New,") || !strings.Contains(got, ",Amount,") || !strings.Contains(got, ",Chan,") {
		t.Errorf("completion after money.: %s", got)
	}
	if got := importLabels(c.call("textDocument/completion", importsAt(uri, typed, "New(Fee).Fo", 11))); !strings.Contains(got, ",Format,") || !strings.Contains(got, ",Cents,") {
		t.Errorf("completion after money.New(Fee).: %s", got)
	}
	setText(c, uri, 3, src)

	// hover: the signature and the doc, of a function, a method of a
	// returned value, a field, a package
	hover := func(needle string, delta int) string {
		h, _ := c.call("textDocument/hover", importsAt(uri, src, needle, delta)).(map[string]any)
		return jsonOf(h)
	}
	for _, h := range []struct {
		needle string
		delta  int
		wants  []string
	}{
		{"strings.ToUpper", 10, []string{"func strings.ToUpper(s string) string", "ToUpper returns"}},
		{"money.New(Fee)", 8, []string{"func money.New(cents int64) money.Amount", "New makes an amount of cents."}},
		{".Format(", 3, []string{"Format(cur string) string", "Format writes the amount in a currency."}},
		{"strings.Repeat", 2, []string{"package strings"}},
		{"{Count}", 2, []string{"Count int", "state of the page"}},
		{"Add(1)", 1, []string{"Add adds n to the count."}},
	} {
		got := h.needle
		_ = got
		out := hover(h.needle, h.delta)
		for _, w := range h.wants {
			if !strings.Contains(out, w) {
				t.Errorf("hover of %s+%d: no %q in %s", h.needle, h.delta, w, out)
			}
		}
	}

	// definition: into the package's source
	def := func(needle string, delta int) (string, float64) {
		t.Helper()
		locs, _ := c.call("textDocument/definition", importsAt(uri, src, needle, delta)).([]any)
		if len(locs) != 1 {
			t.Fatalf("definition of %s: %v", needle, locs)
		}
		loc := locs[0].(map[string]any)
		return uriToPath(loc["uri"].(string)), loc["range"].(map[string]any)["start"].(map[string]any)["line"].(float64)
	}
	file, _ := def("strings.ToUpper", 10)
	if filepath.Base(file) != "strings.go" || !strings.Contains(file, "strings") {
		t.Errorf("definition of strings.ToUpper: %s", file)
	} else if text, _ := os.ReadFile(file); !strings.Contains(string(text), "func ToUpper(") {
		t.Errorf("definition of strings.ToUpper isn't its declaration: %s", file)
	}
	moneyGo := filepath.Join(dir, "money", "money.go")
	for _, d := range []struct {
		needle string
		delta  int
		word   string
	}{{"money.New(Fee)", 8, "func New("}, {".Format(", 3, "func (a Amount) Format("}, {"Cents", 0, ""}} {
		if d.word == "" {
			continue
		}
		file, line := def(d.needle, d.delta)
		text, _ := os.ReadFile(file)
		if !sameFile(file, moneyGo) || !strings.Contains(strings.Split(string(text), "\n")[int(line)], d.word) {
			t.Errorf("definition of %s: %s line %v", d.needle, file, line)
		}
	}
	// and the page's own, as before
	goPath := filepath.Join(dir, "pages", "counter.go")
	if file, line := def("Add(1)", 1); !sameFile(file, goPath) || line != 17 {
		t.Errorf("definition of Add: %s line %v", file, line)
	}
	if file, line := def("{Count}", 2); !sameFile(file, goPath) || line != 10 {
		t.Errorf("definition of Count: %s line %v", file, line)
	}

	// signature help: the open call's parameters, the one being typed
	sigSrc := strings.Replace(src, `{strings.Repeat("a", Count)}`, `{strings.Repeat("a", }`, 1)
	setText(c, uri, 4, sigSrc)
	sh, _ := c.call("textDocument/signatureHelp", importsAt(uri, sigSrc, `"a", }`, 5)).(map[string]any)
	if got := jsonOf(sh); !strings.Contains(got, "strings.Repeat(s string, count int) string") || !strings.Contains(got, `"activeParameter":1`) {
		t.Errorf("signature help: %s", got)
	}
	sh, _ = c.call("textDocument/signatureHelp", importsAt(uri, sigSrc, `Repeat("a"`, 8)).(map[string]any)
	if got := jsonOf(sh); !strings.Contains(got, `"activeParameter":0`) {
		t.Errorf("signature help at the first argument: %s", got)
	}
	setText(c, uri, 5, src)
}

// TestLSPEmbedImportsScript: inside the script, import paths complete
// (the standard library's and the module's own), formatting keeps it
// without a package clause, and organizing imports adds what the markup
// uses and drops what it doesn't.
func TestLSPEmbedImportsScript(t *testing.T) {
	src := lspImportsApp["resources/pages/counter.vuka.html"]
	c, _, uri := openImportsPage(t, src)

	typed := strings.Replace(src, `"lsptest/money"`, `"lsptest/mo`, 1)
	setText(c, uri, 2, typed)
	if got := importLabels(c.call("textDocument/completion", importsAt(uri, typed, `"lsptest/mo`, 11))); !strings.Contains(got, ",lsptest/money,") || !strings.Contains(got, ",lsptest/pages,") || !strings.Contains(got, ",strings,") || !strings.Contains(got, ",net/http,") {
		t.Errorf("import path completion: %.200s", got)
	}
	typed = strings.Replace(src, `"strings"`, `"net/h`, 1)
	setText(c, uri, 3, typed)
	if got := importLabels(c.call("textDocument/completion", importsAt(uri, typed, `"net/h`, 6))); !strings.Contains(got, ",net/http,") {
		t.Errorf("import path completion of the standard library: %.200s", got)
	}
	setText(c, uri, 4, src)

	// formatting formats the block and adds no package clause
	messy := strings.Replace(src, "\t\"strings\"\n\n\t\"lsptest/money\"", "\"lsptest/money\"\n\t\t\"strings\"", 1)
	setText(c, uri, 5, messy)
	edits, _ := c.call("textDocument/formatting", map[string]any{"textDocument": map[string]any{"uri": uri},
		"options": map[string]any{"tabSize": 2, "insertSpaces": true}}).([]any)
	formatted := messy
	if len(edits) > 0 {
		formatted = applyEdits(messy, edits)
	}
	if strings.Contains(formatted, "package") || !strings.Contains(formatted, "<script lang=\"go\">\nimport (\n\t\"lsptest/money\"\n\t\"strings\"\n)\n</script>") {
		t.Errorf("formatting:\n%s", formatted)
	}

	// organize imports: adds the import the markup needs, drops the unused
	organize := func(text string) string {
		t.Helper()
		got, _ := c.call("textDocument/codeAction", map[string]any{"textDocument": map[string]any{"uri": uri},
			"range":   lspRange{positionOf([]byte(text), 0), positionOf([]byte(text), 0)},
			"context": map[string]any{"diagnostics": []any{}, "only": []any{"source.organizeImports"}}}).([]any)
		for _, a := range got {
			m := a.(map[string]any)
			if m["kind"] == "source.organizeImports" {
				return applyWorkspaceEdit(t, text, uri, m["edit"])
			}
		}
		return text
	}
	noImport := strings.Replace(src, "\t\"strings\"\n", "", 1)
	setText(c, uri, 6, noImport)
	if got := organize(noImport); !strings.Contains(got, "\t\"strings\"\n") || !strings.Contains(got, "\"lsptest/money\"") || strings.Contains(got, "package") {
		t.Errorf("organize adding strings:\n%s", got)
	}
	unused := strings.Replace(src, "<h1>{strings.ToUpper(Title)}</h1>\n  ", "", 1)
	unused = strings.Replace(unused, `{strings.Repeat("a", Count)}`, "{Count}", 1)
	setText(c, uri, 7, unused)
	if got := organize(unused); strings.Contains(got, "strings") || !strings.Contains(got, "lsptest/money") {
		t.Errorf("organize dropping strings:\n%s", got)
	}
	none := "<p>{Count}</p>\n"
	setText(c, uri, 8, `<script lang="go">
import "strings"
</script>

`+none)
	if got := organize(`<script lang="go">
import "strings"
</script>

` + none); strings.Contains(got, "<script") || strings.Contains(got, "import") {
		t.Errorf("organize dropping the last import:\n%s", got)
	}
	bare := "<p>{strings.ToUpper(Title)}</p>\n"
	setText(c, uri, 9, bare)
	if got := organize(bare); !strings.HasPrefix(got, "<script lang=\"go\">\nimport \"strings\"\n</script>\n") {
		t.Errorf("organize adding a script:\n%s", got)
	}
	setText(c, uri, 10, src)
	if got := organize(src); got != src {
		t.Errorf("organize on a right page changed it:\n%s", got)
	}
}

// TestLSPEmbedImportsDiagnostics: what the engine's compile reports of the
// script and the calls shows while typing, each with a quick fix where
// there is an obvious one.
func TestLSPEmbedImportsDiagnostics(t *testing.T) {
	src := lspImportsApp["resources/pages/counter.vuka.html"]
	c, dir, uri := openImportsPage(t, src)
	c.waitDiags(uri, func([]any) bool { return true })
	version := 1
	diagnose := func(text, want string) []any {
		t.Helper()
		version++
		setText(c, uri, version, text)
		ds := c.waitDiags(uri, func(ds []any) bool { return strings.Contains(jsonOf(ds), want) })
		if !strings.Contains(jsonOf(ds), want) {
			t.Errorf("want %q in %s", want, jsonOf(ds))
		}
		return ds
	}
	actions := func(text string, ds []any) string {
		t.Helper()
		got := c.call("textDocument/codeAction", map[string]any{"textDocument": map[string]any{"uri": uri},
			"range":   lspRange{positionOf([]byte(text), 0), positionOf([]byte(text), len(text))},
			"context": map[string]any{"diagnostics": ds, "only": []any{"quickfix"}}})
		return jsonOf(got)
	}

	// a Go type error in a call, at the argument
	text := strings.Replace(src, "strings.ToUpper(Title)", "strings.ToUpper(Fee)", 1)
	ds := diagnose(text, "cannot use Fee (variable of type int64) as string value in argument to strings.ToUpper")
	if got := jsonOf(ds); !strings.Contains(got, `"line":9`) || !strings.Contains(got, "E0398") {
		t.Errorf("type error: %s", got)
	}
	// an unknown function
	diagnose(strings.Replace(src, "strings.ToUpper(Title)", "strings.NoSuch(Title)", 1), "undefined: strings.NoSuch")
	// a result that isn't data
	diagnose(strings.Replace(src, "strings.ToUpper(Title)", "money.Chan()", 1), "a channel isn't data")
	// an import that isn't used
	unused := strings.Replace(src, "<p>{strings.Repeat(\"a\", Count)}</p>\n  ", "", 1)
	unused = strings.Replace(unused, "<h1>{strings.ToUpper(Title)}</h1>\n  ", "", 1)
	ds = diagnose(unused, `imported and not used`)
	if got := actions(unused, ds); !strings.Contains(got, "Remove unused imports") {
		t.Errorf("no quick fix for an unused import: %s", got)
	}
	// a call of a package that isn't imported: E0400, and the fix imports it
	missing := strings.Replace(src, "\t\"strings\"\n\n", "", 1)
	ds = diagnose(missing, "strings isn't imported")
	if got := actions(missing, ds); !strings.Contains(got, `Import \"strings\"`) {
		t.Errorf("no quick fix importing strings: %s", got)
	}
	// the script's classification errors
	pkg := strings.Replace(src, "<script lang=\"go\">\n", "<script lang=\"go\">\npackage pages\n\n", 1)
	_ = dir
	ds = diagnose(pkg, "embed markup has no package: remove `package pages`; this page's Go is `Counter` in pages")
	if got := actions(pkg, ds); !strings.Contains(got, "Remove the package clause") {
		t.Errorf("no quick fix removing the package clause: %s", got)
	}
	fn := strings.Replace(src, "</script>", "func Up() {}\n</script>", 1)
	diagnose(fn, "embed pages keep their Go in the struct: move `func Up`")
	dot := strings.Replace(src, "\t\"strings\"\n", "\t. \"strings\"\n", 1)
	diagnose(dot, "a dot import of \\\"strings\\\" is refused")
	blank := strings.Replace(src, "\t\"strings\"\n", "\t_ \"embed\"\n\t\"strings\"\n", 1)
	diagnose(blank, "a blank import of \\\"embed\\\" is refused")
}

// applyWorkspaceEdit is text with the documentChanges edit of uri applied.
func applyWorkspaceEdit(t *testing.T, text, uri string, edit any) string {
	t.Helper()
	m, _ := edit.(map[string]any)
	docs, _ := m["documentChanges"].([]any)
	for _, d := range docs {
		dm := d.(map[string]any)
		td, _ := dm["textDocument"].(map[string]any)
		if td != nil && td["uri"] == uri {
			edits, _ := dm["edits"].([]any)
			return applyEdits(text, edits)
		}
	}
	t.Fatalf("no edit of %s in %s", uri, jsonOf(edit))
	return ""
}

// TestLSPEmbedImportsStdio: the built command, over its stdin and stdout as
// an editor runs it, hovers strings.ToUpper in an embed page's markup.
func TestLSPEmbedImportsStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the command")
	}
	gopls, err := findGopls("")
	if err != nil {
		needs(t, "%v", err)
	}
	bin := filepath.Join(t.TempDir(), "vuka")
	build := exec.Command(embedimports.GoTool(), "build", "-o", bin, ".")
	if work, err := filepath.Abs(filepath.Join("..", "..", "go.work")); err == nil {
		if _, err := os.Stat(work); err == nil {
			build.Env = append(os.Environ(), "GOWORK="+work, "GOFLAGS=") // a checkout builds against itself
		}
	}
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building vuka: %v\n%s", err, out)
	}
	dir := t.TempDir()
	mod, sum := testModule(t, "lsptest")
	mod = embedModFile(mod)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644)
	os.WriteFile(filepath.Join(dir, "go.sum"), []byte(sum), 0o644)
	for name, src := range lspImportsApp {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644)
	}
	cmd := exec.Command(bin, "lsp", "-gopls", gopls)
	cmd.Dir = dir
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	logw := &syncBuffer{}
	cmd.Stderr = logw
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		cmd.Process.Kill()
		cmd.Wait()
	})
	c := &lspClient{t: t, conn: newRPCConn(out, in), resps: map[string]chan rpcMsg{}, diags: make(chan map[string]any, 100), log: logw}
	go c.loop()
	c.call("initialize", map[string]any{"rootUri": pathToURI(dir), "capabilities": map[string]any{}})
	c.notify("initialized", map[string]any{})
	name := "resources/pages/counter.vuka.html"
	src := lspImportsApp[name]
	uri := pathToURI(filepath.Join(dir, name))
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "vuka-html", "version": 1, "text": src}})
	h, _ := c.call("textDocument/hover", importsAt(uri, src, "strings.ToUpper", 10)).(map[string]any)
	if got := jsonOf(h); !strings.Contains(got, "func strings.ToUpper(s string) string") || !strings.Contains(got, "ToUpper returns") {
		t.Errorf("hover over stdio: %s", got)
	}
}
