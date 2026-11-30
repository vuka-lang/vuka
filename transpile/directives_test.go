package transpile_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// TestDirectivePairs is the contract of docs/rfc/directives.md: each case
// of testdata/directives writes one package twice, attr/ with vuka:if and
// block/ with the blocks it lowers to, and the Go generated for the two is
// the same bytes. attr/'s is also name.golden, to read.
//
// The one thing the generated Go says about the source's layout is its
// //line directives, pointing each statement at the line it was written
// on. A pair laid out on the same lines (block/ writing if c { <x/> } on
// the element's own line) is held to every byte, directives included. A
// pair whose block spelling takes more lines — the usual three, if c {,
// the element, } — is held to every byte but the //line directives, which
// differ because the lines do: removed from both, the rest must still be
// identical (as TestScriptFormGoldens holds the script form). Nothing
// else is normalized.
func TestDirectivePairs(t *testing.T) {
	dirs, _ := filepath.Glob("testdata/directives/*")
	if len(dirs) == 0 {
		t.Fatal("no directive pairs")
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			attr, block := transpileDir(t, filepath.Join(dir, "attr")), transpileDir(t, filepath.Join(dir, "block"))
			if len(attr) != len(block) {
				t.Fatalf("attr/ generates %d files, block/ %d", len(attr), len(block))
			}
			for name, f := range attr {
				got, want := f.gen, block[name].gen
				if f.lines != block[name].lines {
					got, want = dropLineDirectives(got), dropLineDirectives(want)
				}
				if got != want {
					t.Errorf("%s: the vuka:if spelling generates other Go than the block spelling:\n%s", name, firstDiff(got, want))
				}
				compare(t, filepath.Join(dir, name+".golden"), []byte(f.gen))
			}
		})
	}
}

func dropLineDirectives(s string) string { return lineDirective.ReplaceAllString(s, "") }

// generated is a file a pair's package compiles to, and the line count of
// the source it was compiled from.
type generated struct {
	gen   string
	lines int
}

func transpileDir(t *testing.T, dir string) map[string]generated {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	var files []transpile.File
	for _, e := range entries {
		n := e.Name()
		if strings.HasSuffix(n, ".go") || strings.HasSuffix(n, ".vuka") || strings.HasSuffix(n, ".vuka.html") {
			src, _ := os.ReadFile(filepath.Join(dir, n))
			files = append(files, transpile.File{Name: n, Src: src})
		}
	}
	res, err := transpile.Package(files, transpile.Options{Importer: load.NewImporter("testdata/golden", ""), Dir: dir})
	if err != nil {
		t.Fatalf("%s: %v", dir, err)
	}
	out := map[string]generated{}
	for _, o := range res.Files {
		src, _ := os.ReadFile(filepath.Join(dir, o.Name))
		out[o.GoName] = generated{string(o.Src), strings.Count(string(src), "\n")}
	}
	return out
}

// firstDiff shows where two texts part: the line, then each side's.
func firstDiff(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range max(len(al), len(bl)) {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return "line " + strconv.Itoa(i+1) + ":\n  vuka:if: " + x + "\n  block:   " + y
		}
	}
	return ""
}

// TestDirectiveRefusals: what the vuka: namespace refuses, each refusal
// naming the spelling the language has.
func TestDirectiveRefusals(t *testing.T) {
	const page = `<script lang="go">
package main

// Page is a page.
type Page struct {
	Admin bool
	Ok    bool
	Items []Item
}

// Item is an item.
type Item struct{ ID int }
</script>

<div>
  %s
</div>
`
	cases := []struct{ markup, want string }{
		{`<p vuka:if={Admin} vuka:if={Ok}>x</p>`,
			`page.vuka.html:16:22: vuka:if is written twice on <p>: an element takes one condition; join them: vuka:if={Admin && Ok}`},
		{`<li vuka:if={Admin} vuka:for={Items}>x</li>`,
			`page.vuka.html:16:7: vuka:if and vuka:for on one <li>: which runs first is invisible in attributes, and both readings are reasonable; write the nesting as blocks: for _, x := range xs { if ok(x) { <li key={x.ID}>…</li> } } keeps some items; if ok { for _, x := range xs { <li key={x.ID}>…</li> } } guards the whole loop`},
		{`<Card><slot:title vuka:if={Admin}>t</slot:title></Card>`,
			`page.vuka.html:16:21: vuka:if on <slot:title>: a slot is structure of its component, not content it shows; condition what the slot holds: <slot:title>if ok { … }</slot:title>`},
		{`<p vuka:if="Admin">x</p>`,
			`page.vuka.html:16:6: vuka:if="Admin" is a string, and a condition is a Go expression in braces; write vuka:if={Admin}`},
		{`<p vuka:if>x</p>`,
			`page.vuka.html:16:6: vuka:if needs a condition: a Go expression in braces; write vuka:if={ok}`},
		{`<p vuka:else>x</p>`,
			`page.vuka.html:16:6: vuka:else is not a directive: vuka:if is the one there is (docs/rfc/directives.md); chains are blocks: if ok { … } else { … } is one unit, and an else on a sibling element would pair two elements nothing checks`},
		{`<p vuka:else-if={Ok}>x</p>`,
			`page.vuka.html:16:6: vuka:else-if is not a directive: vuka:if is the one there is (docs/rfc/directives.md); chains are blocks: if a { … } else if b { … } is one unit, and an else on a sibling element would pair two elements nothing checks`},
		{`<li vuka:for={Items}>x</li>`,
			`page.vuka.html:16:7: vuka:for is not a directive: vuka:if is the one there is (docs/rfc/directives.md); loops are blocks, their key where the machinery reads it: for _, x := range xs { <li key={x.ID}>…</li> }`},
		{`<button vuka:click={Save()}>x</button>`,
			`page.vuka.html:16:11: vuka:click is not a directive: vuka:if is the one there is (docs/rfc/directives.md); an event is its attribute, holding typed Go already: onClick={Save()} (issue #580 scopes its braces to the event)`},
		{`<p vuka:show={Ok}>x</p>`,
			`page.vuka.html:16:6: vuka:show is not a directive: vuka:if is the one there is (docs/rfc/directives.md); toggle display from an event with ui.JS.Show, or render conditionally with vuka:if`},
		{`<input vuka:model={Name}/>`,
			`page.vuka.html:16:10: vuka:model is not a directive: vuka:if is the one there is (docs/rfc/directives.md); bind a field of the page with bind:value={p.Name}`},
		{`<p vuka:text={Name}/>`,
			`page.vuka.html:16:6: vuka:text is not a directive: vuka:if is the one there is (docs/rfc/directives.md); write the value as a hole: <p>{expr}</p>`},
		{`<p vuka:class={Ok}>x</p>`,
			`page.vuka.html:16:6: vuka:class is not a directive: vuka:if is the one there is (docs/rfc/directives.md); switch classes with class={ui.Class{"on": ok}}`},
		{`<p vuka:init={Ok}>x</p>`,
			`page.vuka.html:16:6: vuka:init is not a directive: vuka:if is the one there is (docs/rfc/directives.md); a component's first values are its struct's: set them where it is built`},
		{`<p vuka:iff={Ok}>x</p>`,
			`page.vuka.html:16:6: vuka:iff is not a directive: vuka:if is the one there is (docs/rfc/directives.md); did you mean vuka:if?`},
		{`<p vuka:shw={Ok}>x</p>`,
			`page.vuka.html:16:6: vuka:shw is not a directive: vuka:if is the one there is (docs/rfc/directives.md); if you meant vuka:show, it is refused as well: toggle display from an event with ui.JS.Show, or render conditionally with vuka:if`},
		{`<p vuka:frobnicate={Ok}>x</p>`,
			`page.vuka.html:16:6: vuka:frobnicate is not a directive: vuka:if is the one there is (docs/rfc/directives.md); the namespace is closed: each directive it refuses names its spelling in docs/rfc/directives.md §5`},
		{"<p vuka:if={Ok}>saved</p>\n  else { <p>failed</p> }",
			`page.vuka.html:16:28: vuka:if takes no else: an else after <p> would pair two elements, and nothing about either says so; chains are blocks: if ok { <p>…</p> } else { … }`},
		{"{func() ui.Node { return <p vuka:if={Ok}>x</p> }()}",
			`page.vuka.html:16:31: vuka:if conditions an element among a template's children, and this <p> is a Go expression's value; condition it in Go — if ok { return <p>…</p> } — or move the element into the markup`},
		{`<p>maybe <b vuka:if={Ok}>yes</b> else no</p>`, `<nil>`},
		{`<p vuka:if={}>x</p>`,
			`page.vuka.html:16:6: attribute vuka:if has an empty expression`},
	}
	for _, c := range cases {
		src := strings.Replace(page, "%s", c.markup, 1)
		_, err := transpile.Package([]transpile.File{{Name: "page.vuka.html", Src: []byte(src)}, {Name: "main.go", Src: []byte("package main\n\nfunc main() {}\n")}},
			transpile.Options{Importer: load.NewImporter("testdata/golden", ""), Dir: "testdata/golden"})
		got := "<nil>"
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.markup, got, c.want)
		}
	}
}
