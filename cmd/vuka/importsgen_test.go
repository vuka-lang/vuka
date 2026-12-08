package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

var importsGenApp = map[string]string{
	"go.mod": "module lsptest\n",
	"main.go": `package main

import "github.com/vuka-lang/vuka/embed/v2"

func main() { vuka.New(vuka.Dir("resources/pages")) }
`,
	"money/money.go":                    "package money\n\nfunc New(c int64) int64 { return c }\n\nfunc Unused() {}\n",
	"resources/pages/counter.vuka.html": "<script lang=\"go\">\nimport (\n\t\"strings\"\n\n\t\"lsptest/money\"\n)\n</script>\n<p>{strings.ToUpper(Title)} {money.New(Fee)}</p>\n",
}

func importsGenModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	mod, sum := testModule(t, "lsptest")
	own, _ := os.ReadFile(filepath.Join("..", "..", "embed", "go.sum"))
	os.WriteFile(filepath.Join(dir, "go.sum"), append([]byte(sum), own...), 0o644)
	for rel, src := range files {
		if rel == "go.mod" {
			src = embedModFile(mod)
		}
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func genImports(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := generateCmd(append([]string{"imports"}, append(args, dir)...), &out, &out)
	return out.String(), err
}

func TestGenerateImportsWritesAndChecksTheRegistry(t *testing.T) {
	dir := importsGenModule(t, importsGenApp)
	file := filepath.Join(dir, "vuka_imports_gen.go")
	if _, err := genImports(t, dir, "-check"); !errors.Is(err, errImportsStale) {
		t.Fatalf("a missing registry is stale: %v", err)
	}
	out, err := genImports(t, dir)
	if err != nil || !strings.Contains(out, "wrote vuka_imports_gen.go") {
		t.Fatalf("%v %s", err, out)
	}
	src, _ := os.ReadFile(file)
	got := strings.Join(strings.Fields(string(src)), " ")
	for _, want := range []string{"package main", `"strings.ToUpper": p1.ToUpper`, `"lsptest/money.New": p0.New`, `"lsptest/money.Unused": p0.Unused`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s\n%s", want, src)
		}
	}
	if out, err := genImports(t, dir); err != nil || !strings.Contains(out, "is current") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := genImports(t, dir, "-check"); err != nil {
		t.Fatalf("a current registry is stale: %v", err)
	}
	page := filepath.Join(dir, "resources/pages/counter.vuka.html")
	os.WriteFile(page, []byte(strings.Replace(importsGenApp["resources/pages/counter.vuka.html"], "\"strings\"", "\"strings\"\n\t\"time\"", 1)), 0o644)
	if _, err := genImports(t, dir, "-check"); !errors.Is(err, errImportsStale) {
		t.Fatalf("a new import leaves the registry stale: %v", err)
	}
	os.WriteFile(page, []byte("<p>{Title}</p>\n"), 0o644)
	forgetEmbedScans()
	if out, err := genImports(t, dir); err != nil || !strings.Contains(out, "removed vuka_imports_gen.go") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("the registry stayed")
	}
}

func TestGenerateImportsUsedOnly(t *testing.T) {
	files := map[string]string{}
	for k, v := range importsGenApp {
		files[k] = v
	}
	files["resources/pages/counter.vuka.html"] = strings.Replace(importsGenApp["resources/pages/counter.vuka.html"], "\"lsptest/money\"", "\"lsptest/money\" //vuka:used", 1)
	dir := importsGenModule(t, files)
	if _, err := genImports(t, dir); err != nil {
		t.Fatal(err)
	}
	src, _ := os.ReadFile(filepath.Join(dir, "vuka_imports_gen.go"))
	if !strings.Contains(string(src), "money.New") || strings.Contains(string(src), "money.Unused") {
		t.Fatalf("only the used names of a //vuka:used import:\n%s", src)
	}
	if !strings.Contains(string(src), "strings.Compare") {
		t.Fatalf("an import without the comment registers everything:\n%s", src)
	}
}

func TestGenerateImportsNeedsAnEmbedApp(t *testing.T) {
	dir := importsGenModule(t, map[string]string{"go.mod": "module plain\n\ngo 1.25\n", "main.go": "package main\n\nfunc main() {}\n"})
	dir2 := t.TempDir()
	os.WriteFile(filepath.Join(dir2, "go.mod"), []byte("module plain\n\ngo 1.25\n"), 0o644)
	if _, err := genImports(t, dir2); err == nil || !strings.Contains(err.Error(), "isn't an embed app") {
		t.Fatalf("%v", err)
	}
	_ = dir
}

// vuka's go commands put the registry in the build's overlay, fresh from
// the markup, whatever is on disk: nothing lands in the source tree.
func TestImportsRegistryGoesInTheOverlay(t *testing.T) {
	dir := importsGenModule(t, importsGenApp)
	os.WriteFile(filepath.Join(dir, "vuka_imports_gen.go"), []byte("package main\n// stale\n"), 0o644)
	tmp := t.TempDir()
	overlay, gens, err := importsRegistry(load.NewSnapshot(), dir, tmp, "", nil)
	if err != nil || overlay == "" || len(gens) != 1 {
		t.Fatalf("%v %q %d", err, overlay, len(gens))
	}
	var ov struct{ Replace map[string]string }
	b, _ := os.ReadFile(overlay)
	json.Unmarshal(b, &ov)
	target := filepath.Join(dir, "vuka_imports_gen.go")
	file := ov.Replace[target]
	src, _ := os.ReadFile(file)
	if file == "" || !strings.Contains(string(src), "strings.ToUpper") {
		t.Fatalf("%s: %s", file, src)
	}
	if disk, _ := os.ReadFile(target); !strings.Contains(string(disk), "stale") {
		t.Fatal("the source tree was written")
	}
}

func TestVukaFmtKeepsAnEmbedScriptPackageless(t *testing.T) {
	dir := importsGenModule(t, importsGenApp)
	page := filepath.Join(dir, "resources/pages/counter.vuka.html")
	src := []byte("<script lang=\"go\">\nimport (\n\"strings\"\n   \"lsptest/money\"\n)\n</script>\n<p>{strings.ToUpper(Title)} {money.New(Fee)}</p>\n")
	got, err := formatTemplateFile(page, src, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "package") || !strings.Contains(string(got), "\t\"lsptest/money\"") || !strings.Contains(string(got), "\t\"strings\"") {
		t.Fatalf("%s", got)
	}
	again, _ := formatTemplateFile(page, got, false)
	if !bytes.Equal(again, got) {
		t.Fatalf("not idempotent:\n%s", again)
	}
}

func TestVetTypeChecksEmbedPages(t *testing.T) {
	files := map[string]string{}
	for k, v := range importsGenApp {
		files[k] = v
	}
	files["pages/counter.go"] = "package pages\n\nimport \"github.com/vuka-lang/vuka/embed/v2\"\n\ntype Counter struct {\n\tvuka.Component\n\tTitle string\n\tFee   int64\n}\n"
	files["resources/pages/counter.vuka.html"] = strings.Replace(importsGenApp["resources/pages/counter.vuka.html"], "strings.ToUpper(Title)", "strings.ToUpper(1)", 1)
	dir := importsGenModule(t, files)
	ds := vetEmbedPages(dir)
	if len(ds) != 1 || ds[0].Code != "E0398" || !strings.Contains(ds[0].Message, "cannot use 1 (untyped int constant) as string value in argument to strings.ToUpper") ||
		ds[0].Span.File != "resources/pages/counter.vuka.html" || ds[0].Span.Line != 8 {
		t.Fatalf("%+v", ds)
	}
	files["resources/pages/counter.vuka.html"] = importsGenApp["resources/pages/counter.vuka.html"]
	if ds := vetEmbedPages(importsGenModule(t, files)); len(ds) != 0 {
		t.Fatalf("%+v", ds)
	}
}
