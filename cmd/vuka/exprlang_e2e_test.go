package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

const exprLangShape = `<script lang="go">
package views

type C%d struct {
	N     int
	F     float64
	Names []string
	Rows  []Row
	Orders []Order
	M     map[string]string
	Kind  string
	Ok    bool
}
</script>

<main>
%s
</main>
`

// TestExprLangGo renders each case of the host expression language as a Go
// shape: the bytes the embed test pins its host render to.
func TestExprLangGo(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	raw, err := os.ReadFile("../../transpile/testdata/exprlang/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, Src, Want string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"views/row.go": "package views\n\ntype Row struct {\n\tName string\n\tN    int\n}\n\ntype Order struct {\n\tID  int\n\tRef string\n}\n",
	}
	if only := os.Getenv("EXPRLANG_CASE"); only != "" {
		kept := cases[:0]
		for _, c := range cases {
			if c.Name == only {
				kept = append(kept, c)
			}
		}
		cases = kept
	}
	var main strings.Builder
	main.WriteString(`package main

import (
	"context"
	"fmt"
	"strings"

	"example.com/app/views"
	"github.com/vuka-lang/ui/v2"
)

func render(n ui.Node) {
	var b strings.Builder
	if _, err := ui.RenderPage(context.Background(), n, &b); err != nil {
		panic(err)
	}
	fmt.Printf("%q\n", b.String())
}

func main() {
`)
	for i, c := range cases {
		files[fmt.Sprintf("views/c%d.vuka.html", i)] = fmt.Sprintf(exprLangShape, i, c.Src)
		fmt.Fprintf(&main, "\trender(views.C%d{N: 7, F: 2.5, Names: []string{\"a\", \"b\", \"c\"}, Rows: []views.Row{{\"x\", 1}, {\"y\", 2}}, Orders: []views.Order{{1, \"A-1\"}, {2, \"B-2\"}}, M: map[string]string{\"k\": \"v\"}, Kind: \"b\", Ok: true})\n", i)
	}
	main.WriteString("}\n")
	files["main.go"] = main.String()
	files["go.mod"], files["go.sum"] = testModule(t, "example.com/app")
	root := tempModule(t, files)
	t.Setenv("GOFLAGS", "")
	t.Chdir(root)
	var stdout, stderr bytes.Buffer
	if err := runGo("run", []string{"."}, &stdout, &stderr); err != nil {
		t.Fatalf("vuka run: %v\n%s", err, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != len(cases) {
		t.Fatalf("%d lines for %d cases:\n%s", len(lines), len(cases), stdout.String())
	}
	main2 := regexp.MustCompile(`(?s)<main[^>]*>(.*)</main>`)
	for i, c := range cases {
		var page string
		if err := json.Unmarshal([]byte(strings.ReplaceAll(lines[i], `\x`, `\u00`)), &page); err != nil {
			t.Fatalf("%s: %v\n%s", c.Name, err, lines[i])
		}
		m := main2.FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("%s: no <main> in %s", c.Name, page)
		}
		if got := strings.TrimSpace(m[1]); got != c.Want {
			t.Errorf("%s:\n got  %s\n want %s", c.Name, got, c.Want)
		}
	}
}
