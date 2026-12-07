package format

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

func check(t *testing.T, src, pkg, want string, o Options) {
	t.Helper()
	got, err := TemplateWith([]byte(src), pkg, o)
	if err != nil || string(got) != want {
		t.Fatalf("got (%v)\n%s\nwant\n%s", err, got, want)
	}
	if again, _ := TemplateWith(got, pkg, o); string(again) != want {
		t.Fatalf("not idempotent:\n%s", again)
	}
}

// TestTemplateGolden: a script-form file, every part of it.
func TestTemplateGolden(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "script.vuka.html"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "script.vuka.html.golden"))
	if err != nil {
		t.Fatal(err)
	}
	check(t, string(src), "", string(want), Options{Tailwind: true})
}

// TestTemplateHeaderForm: the Go-header form keeps its form, its Go
// formatted, no blank line above the markup.
func TestTemplateHeaderForm(t *testing.T) {
	src := "package pets\n\n// Tag is a label.\ntype Tag struct{ Name string }\n\nfunc (t Tag) Upper() string { return t.Name }\n<b>{ Name }</b>\n"
	want := "package pets\n\n// Tag is a label.\ntype Tag struct{ Name string }\n\nfunc (t Tag) Upper() string { return t.Name }\n<b>{Name}</b>\n"
	check(t, src, "", want, Options{})
	src = "package pets\ntype Tag struct{\nName string}\n  <div>\n<b>{ Name }</b></div>\n"
	want = "package pets\n\ntype Tag struct {\n\tName string\n}\n<div>\n  <b>{Name}</b></div>\n"
	check(t, src, "", want, Options{})
}

// TestTemplateScriptFile: a file of markup alone, its script a file beside
// it, formatted with no package: its imports and comments above the markup.
func TestTemplateScriptFile(t *testing.T) {
	check(t, "import (\n\"strings\"\n)\n<p>{strings.ToUpper(\"x\")}</p>\n", "", "import (\n\t\"strings\"\n)\n\n<p>{strings.ToUpper(\"x\")}</p>\n", Options{})
	check(t, "// Orders.\n\n<p/>\n", "", "// Orders.\n\n<p />\n", Options{})
}

func TestTemplatePackage(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"<p/>\n", "package pages\n\n<p />\n"},
		{"// Copyright 2026.\n\n<p/>\n", "// Copyright 2026.\n\npackage pages\n\n<p />\n"},
		{"package pages\n<p/>\n", "package pages\n\n<p />\n"},
		{"package other\n\n<p/>\n", "package other\n\n<p />\n"},
		{"<script lang=\"go\">\ntype A struct{}\n</script>\n<p/>\n", "<script lang=\"go\">\npackage pages\n\ntype A struct{}\n</script>\n\n<p />\n"},
	} {
		check(t, c.src, "pages", c.want, Options{})
	}
}

// TestTemplateHostPage: a page whose first element is a host-language
// script has no Go header, so no package clause is added and formatting is
// idempotent; a browser script keeps today's behaviour.
func TestTemplateHostPage(t *testing.T) {
	py := "<script lang=\"python\">\nimport vuka\n\nclass Counter(vuka.Live):\n    count: int = 0\n</script>\n\n<main>\n  <p>{count}</p>\n</main>\n"
	php := "<script lang='php'>\n$x = 1;\n</script>\n\n<p>{x}</p>\n"
	commented := "<!-- a page -->\n<script lang=\"python\">\npass\n</script>\n\n<p />\n"
	for _, src := range []string{py, php, commented} {
		got, err := Template([]byte(src), "pages")
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if strings.Contains(string(got), "package pages") {
			t.Errorf("package clause added to a host page:\n%s", got)
		}
		again, err := Template(got, "pages")
		if err != nil || string(again) != string(got) {
			t.Errorf("not idempotent (%v):\n%s\nvs\n%s", err, got, again)
		}
	}
	if out := TemplatePackage([]byte(py), "pages"); string(out) != py {
		t.Errorf("TemplatePackage changed a host page:\n%s", out)
	}
	// A plain <script> first is a browser script: the package is still added.
	browser := "<script>\nconsole.log(1)\n</script>\n<p/>\n"
	if out := TemplatePackage([]byte(browser), "pages"); !strings.Contains(string(out), "package pages") {
		t.Errorf("browser-script page lost its package clause:\n%s", out)
	}
}

// TestTemplateWidth: a tag wraps its attributes past the width, and joins
// them back when it fits.
func TestTemplateWidth(t *testing.T) {
	src := "<script lang=\"go\">\npackage p\n\ntype A struct{}\n</script>\n\n<a href=\"/x\" class=\"y\">z</a>\n"
	want := "<script lang=\"go\">\npackage p\n\ntype A struct{}\n</script>\n\n<a\n  href=\"/x\"\n  class=\"y\"\n>z</a>\n"
	check(t, src, "", want, Options{Width: 20})
	check(t, want, "", src, Options{Width: 40})
}

// TestTemplateErrors: errors are at the file's lines.
func TestTemplateErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"<script lang=\"go\">\npackage p\n\ntype A struct{\n</script>\n<p/>\n", "5:"},
		{"<script lang=\"go\">\npackage p\n", "1:1: this <script"},
		{"<script lang=\"go\">\npackage p\n\ntype A struct{}\n</script>\n\n<div>\n  <p>{a</p>\n</div>\n", "8:1:"},
	} {
		_, err := Template([]byte(c.src), "")
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%q: %v, want %s…", c.src, err, c.want)
		}
	}
}

func TestCSS(t *testing.T) {
	src := "a{color:red;;margin:0 auto}\n\n\n@import url(x.css);\n.b>.c , .d{ --x : 1px  2px ; }\n@layer base{ :root{ --gap:1rem } }\n"
	want := "a {\n  color: red;\n  margin: 0 auto;\n}\n\n@import url(x.css);\n.b>.c,\n.d {\n  --x: 1px  2px;\n}\n@layer base {\n  :root {\n    --gap: 1rem;\n  }\n}\n"
	got, err := CSS(src)
	if err != nil || got != want {
		t.Fatalf("got (%v)\n%s\nwant\n%s", err, got, want)
	}
	if again, _ := CSS(got); again != got {
		t.Errorf("not idempotent:\n%s", again)
	}
	if _, err := CSS("a { color: red;\n"); err == nil {
		t.Error("an unclosed block: no error")
	}
}

func TestTailwind(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"p-4 flex card mx-auto", "card mx-auto flex p-4"},
		{"hover:bg-red-500 bg-white md:p-2 p-1", "bg-white p-1 hover:bg-red-500 md:p-2"},
		{"text-red-500 text-xl font-bold text-center", "text-center text-xl font-bold text-red-500"},
		{"b a", "b a"},
		{"-mt-2 !p-1 absolute", "absolute -mt-2 !p-1"},
	} {
		if got := Tailwind(c.in); got != c.want {
			t.Errorf("Tailwind(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseOptions(t *testing.T) {
	o, err := ParseOptions("vuka.toml", []byte("# formatting\n[fmt]\nwidth = 120 # columns\ntailwind = true\n\n[ui]\nstyle = \"default\"\ncomponents = \"components/ui\"\n"))
	if err != nil || o.Width != 120 || !o.Tailwind {
		t.Fatalf("%+v %v", o, err)
	}
	for _, c := range []struct{ src, want string }{
		{"[fmt]\nwidht = 1\n", "vuka.toml:2: unknown key widht in [fmt] (did you mean width?); its keys are width, tailwind"},
		{"[build]\n", "vuka.toml:1: unknown table [build]: the tables are [fmt], [compile], [vet], [db], [ui], [ui.sources], [ui.upgrading], [ui.icons.<name>] and [ui.libraries.<name>]"},
		{"width = 90\n", "vuka.toml:1: width is outside a table: write it under [fmt]"},
		{"[fmt]\ntailwind = yes\n", "vuka.toml:2: tailwind is true or false"},
	} {
		if _, err := ParseOptions("vuka.toml", []byte(c.src)); err == nil || err.Error() != c.want {
			t.Errorf("%q: %v", c.src, err)
		}
	}
}

// TestParseOptionsCompile: vuka fmt leaves the compiler's [compile] table
// to it.
func TestParseOptionsCompile(t *testing.T) {
	o, err := ParseOptions("vuka.toml", []byte("[compile]\nimplicit_ctx = false\n\n[fmt]\nwidth = 90\n"))
	if err != nil || o.Width != 90 {
		t.Fatalf("%+v %v", o, err)
	}
}

// TestHoleComment: a hole holding a comment keeps it — the marker a markup
// call takes no implicit ctx by — where other holes are gofmt'd.
func TestHoleComment(t *testing.T) {
	for in, want := range map[string]string{
		"<p>{Items(/*vuka:noctx*/)} {a+b}</p>": "<p>{Items(/*vuka:noctx*/)} {a + b}</p>",
		"<p>{Badge(/*vuka:noctx*/ 3)}</p>":     "<p>{Badge(/*vuka:noctx*/ 3)}</p>",
	} {
		if got := holesFormatted(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// TestTemplateScriptVuka: what .vuka allows, in a script, is formatted as a
// .vuka file's Go is, and formatting the result changes nothing.
func TestTemplateScriptVuka(t *testing.T) {
	const src = `<script lang="go">
package p

import "strconv"

enum Kind { Cat
  Dog }

decorator traced(c) {
c.Next()
}

@traced
func parse(s string) Result[int] {
n := strconv.Atoi(s)?("parsing %s", s)
match n {
case 1:
return Ok(1)
case _:
return Err(nil)
}
}

type Pet struct {
Name string @Char{Max: 2}
static Table = "pets"
}

func Pet.New() *Pet { return &Pet{} }

type P struct{}
</script>

<p>x</p>
`
	got, err := Template([]byte(src), "p")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"enum Kind {\n\tCat\n\tDog\n}", "decorator traced(c) {\n\tc.Next()\n}", "\tn := strconv.Atoi(s)?(\"parsing %s\", s)\n\tmatch n {\n\tcase 1:\n\t\treturn Ok(1)",
		"string @Char{Max: 2}\n", "\tstatic Table = \"pets\"\n", "func Pet.New() *Pet { return &Pet{} }",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	again, err := Template(got, "p")
	if err != nil || string(again) != string(got) {
		t.Errorf("not idempotent: %v\n%s", err, again)
	}
}

// TestTemplateMultilineHole: a hole spanning lines joins when it fits; the
// trailing comma gofmt drops (or adds, breaking the other way) is layout,
// not a render change.
func TestTemplateMultilineHole(t *testing.T) {
	src := "package p\n\ntype D struct{}\n<div>\n  {len(\n    \"a\",\n  )}\n</div>\n"
	want := "package p\n\ntype D struct{}\n<div>\n  {len(\"a\")}\n</div>\n"
	check(t, src, "", want, Options{})
}

// TestTemplateAttrSugar: attr:name and name?={v} keep their form.
func TestTemplateAttrSugar(t *testing.T) {
	src := "<script lang=\"go\">\npackage p\n\ntype Card struct{ ID, Hint string }\n</script>\n\n<section>\n  <Button attr:form={\"rule-\" + ID} title?={Hint}>Save</Button>\n  <input id?={ID} attr:data-x=\"lit\" />\n</section>\n"
	check(t, src, "", src, Options{})
}

// TestTemplateForward: a bare forward and what a component's tag passes on
// keep their form.
func TestTemplateForward(t *testing.T) {
	src := "<script lang=\"go\">\npackage p\n\ntype Field struct{ Label, Email string }\n</script>\n\n<label>\n  {Label}\n  <input class=\"h-10 rounded-md border\" forward />\n  <Input class=\"mt-4\" bind:value={Email} ref=\"email\" disabled />\n</label>\n"
	check(t, src, "", src, Options{})
}

// TestTemplateAsChild: a bare asChild and its child keep their form.
func TestTemplateAsChild(t *testing.T) {
	src := "<script lang=\"go\">\npackage p\n\ntype Page struct{}\n</script>\n\n<main>\n  <Button asChild variant=\"outline\">\n    <a href=\"/reports/42\" download>Report</a>\n  </Button>\n</main>\n"
	check(t, src, "", src, Options{})
}

// TestTemplateMarkupFuncs: a markup func's body is laid out as markup — a
// binding's on the lines after it, a literal set on a prop two spaces in
// from its attribute — and one-line forms keep their line.
func TestTemplateMarkupFuncs(t *testing.T) {
	src := "row := func(o Order) {\n<li class:x={o.F}>\n<b>{o.Number}</b> — {o.Total}\n</li>\n}\ncell := func(p Person, i int) { <b>{i + 1}.</b> {p.Name} }\n\n<section>\n<List items={Open} row={func(o Order) { <li>{o.Number}</li> }} />\n<List items={Open} row={func(o Order) ui.Node {\n<li>{o.Number}</li>\n}} />\n  var tree func(o Order) ui.Node\n  tree = func(o Order) {\n <li>{tree(o)}</li>\n }\n</section>\n"
	want := "package pages\n\nrow := func(o Order) {\n  <li class:x={o.F}>\n    <b>{o.Number}</b> — {o.Total}\n  </li>\n}\ncell := func(p Person, i int) { <b>{i + 1}.</b> {p.Name} }\n\n<section>\n  <List items={Open} row={func(o Order) { <li>{o.Number}</li> }} />\n  <List\n    items={Open}\n    row={func(o Order) ui.Node {\n      <li>{o.Number}</li>\n    }}\n  />\n  var tree func(o Order) ui.Node\n  tree = func(o Order) {\n    <li>{tree(o)}</li>\n  }\n</section>\n"
	check(t, src, "pages", want, Options{})
}

// TestFmtDeclsDecoded: ParseOptions reads every key load.ConfigDecls
// declares for [fmt].
func TestFmtDeclsDecoded(t *testing.T) {
	decl, _ := load.ConfigDecl("fmt")
	for _, k := range decl.Keys {
		v := "true"
		if k.Kind == load.KindInt {
			v = "100"
		}
		if _, err := ParseOptions("vuka.toml", []byte("[fmt]\n"+k.Name+" = "+v+"\n")); err != nil {
			t.Errorf("[fmt] %s: %v", k.Name, err)
		}
	}
}

// TestTemplateDirectives: vuka:if and the block it lowers to are both
// left as written, neither folded into the other (docs/rfc/directives.md).
func TestTemplateDirectives(t *testing.T) {
	src := "<script lang=\"go\">\npackage p\n\ntype Orders struct {\n\tAdmin bool\n\tNote  string\n}\n</script>\n\n<section>\n  <h1 vuka:if={Admin} class=\"title\">All orders</h1>\n  <Badge vuka:if={Admin && Note != \"\"} label={Note} />\n  if Admin {\n    <h1 class=\"title\">All orders</h1>\n  }\n  <p>#1 <b vuka:if={Admin}>paid</b></p>\n  <p vuka:if={Note != \"\"}>\n    {Note}\n  </p>\n</section>\n"
	check(t, src, "", src, Options{})
}

// TestTemplateEmbedImports: an embed page's script holds imports alone; it is
// formatted as Go (sorted, grouped), and no package clause is added, with or
// without a package name to add.
func TestTemplateEmbedImports(t *testing.T) {
	src := "<script lang=\"go\">\n// the imports\nimport (\n\"strings\"\n   wf   \"app/workflow\"\n\"app/money\"\n)\n</script>\n<h1>{strings.ToUpper(Title)}</h1>\n"
	want := "<script lang=\"go\">\n// the imports\nimport (\n\t\"app/money\"\n\twf \"app/workflow\"\n\t\"strings\"\n)\n</script>\n\n<h1>{strings.ToUpper(Title)}</h1>\n"
	check(t, src, "", want, Options{})
	// a name from the directory isn't added to it either: the caller gives
	// none for runtime markup, and formatting never invents a clause
	got, err := TemplateWith([]byte(src), "", Options{})
	if err != nil || strings.Contains(string(got), "package") {
		t.Fatalf("%v\n%s", err, got)
	}
	// a single import, and a script with none
	check(t, "<script lang=\"go\">\nimport   \"strings\"\n</script>\n<p>{strings.ToUpper(a)}</p>\n", "",
		"<script lang=\"go\">\nimport \"strings\"\n</script>\n\n<p>{strings.ToUpper(a)}</p>\n", Options{})
	check(t, "<script lang=\"go\">\n</script>\n<p>x</p>\n", "", "<script lang=\"go\">\n</script>\n\n<p>x</p>\n", Options{})
}
