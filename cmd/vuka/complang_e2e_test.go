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

type compLangComp struct {
	Name     string `json:"name"`
	Fields   string `json:"fields"`
	Children bool   `json:"children"`
	Markup   string `json:"markup"`
	GoMarkup string `json:"goMarkup"`
	Methods  string `json:"methods"`
	Imports  string `json:"imports"`
	Extra    string `json:"extra"`
	// TypeParams make the component generic: "[T any]".
	TypeParams string `json:"typeParams"`
}

type compLangCase struct {
	Name       string         `json:"name"`
	Components []compLangComp `json:"components"`
	Page       string         `json:"page"`
	Want       string         `json:"want"`
	Err        string         `json:"err"`
	ErrText    string         `json:"errText"`
}

func loadCompLang(t *testing.T, files ...string) []compLangCase {
	t.Helper()
	var cases []compLangCase
	for _, file := range files {
		raw, err := os.ReadFile("../../transpile/testdata/complang/" + file)
		if err != nil {
			t.Fatal(err)
		}
		var more []compLangCase
		if err := json.Unmarshal(raw, &more); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, more...)
	}
	return cases
}

func compTypeName(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// compLangFiles are the Go shapes of one case: each component as a struct
// in a template of package components, the page as views.Page.
func compLangFiles(i int, c compLangCase, files map[string]string) {
	for _, comp := range c.Components {
		fields := comp.Fields
		markup := comp.Markup
		if comp.GoMarkup != "" {
			markup = comp.GoMarkup
		}
		if comp.Children {
			fields += "\nChildren ui.Node"
			markup = strings.ReplaceAll(markup, "{{CHILDREN}}", "{Children}")
		}
		files[fmt.Sprintf("c%d/components/%s.vuka.html", i, comp.Name)] = fmt.Sprintf("<script lang=\"go\">\npackage components\n\nimport (\n\t\"github.com/vuka-lang/ui/v2\"\n%s)\n\nvar _ ui.Node\n\n%s\n\ntype %s%s struct {\n%s\n}\n\n%s\n</script>\n\n%s\n", comp.Imports, comp.Extra, compTypeName(comp.Name), comp.TypeParams, fields, comp.Methods, markup)
	}
	imp := "import \"github.com/vuka-lang/ui/v2\"\n\nvar _ ui.Node\n\n"
	if strings.Contains(c.Page, "components.") {
		imp = fmt.Sprintf("import (\n\t\"example.com/app/c%d/components\"\n\t\"github.com/vuka-lang/ui/v2\"\n)\n\nvar _ ui.Node\n\n", i)
	}
	files[fmt.Sprintf("c%d/views/page.vuka.html", i)] = fmt.Sprintf("<script lang=\"go\">\npackage views\n\n%stype Page struct {\n\tEmail string\n\tBusy bool\n\tID string\n\tTarget string\n\tEmpty string\n\tItems []string\n\tCount int\n\tNote ui.RawHTML\n\tOrders []Order\n\tCats []Cat\n\tTasks []Task\n\tGroups [][]Task\n\tBoard Board\n}\n\ntype Board struct {\n\tTodo []Order\n}\n\ntype Task struct {\n\tTitle string\n}\n\ntype Cat struct {\n\tName string\n\tKids []Cat\n}\n\ntype Order struct {\n\tID int\n\tRef string\n\tSeq int64\n\tTags []string\n}\n\nfunc (p Page) Go() {}\nfunc (p Page) Open() []Task { return p.Tasks[:2] }\nfunc (p Page) Total() int { return 2 }\nfunc (p Page) Lead() ui.RawHTML { return \"<em>lead</em>\" }\nfunc (p Page) Plain() string { return \"plain\" }\n</script>\n\n<main>\n%s\n</main>\n", imp, c.Page)
}

var compLangMain = regexp.MustCompile(`(?s)<main[^>]*>(.*)</main>`)

// TestCompLangFallthroughGo renders each case of fallthrough.json as Go
// shapes: the bytes the embed test pins its host render to.
func TestCompLangFallthroughGo(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	cases := loadCompLang(t, "fallthrough.json", "actions.json", "props.json", "html.json", "keys.json", "tagfeatures.json", "fallfield.json", "recursion.json", "onany.json", "generics.json", "rangeint.json")
	var ok []int
	files := map[string]string{}
	var main strings.Builder
	main.WriteString("package main\n\nimport (\n\t\"context\"\n\t\"fmt\"\n\t\"strings\"\n\n\t\"github.com/vuka-lang/ui/v2\"\n")
	for i, c := range cases {
		if c.Err == "" {
			fmt.Fprintf(&main, "\tv%d \"example.com/app/c%d/views\"\n", i, i)
			ok = append(ok, i)
			compLangFiles(i, c, files)
		}
	}
	main.WriteString(")\n\nfunc render(n ui.Node) {\n\tvar b strings.Builder\n\tif _, err := ui.RenderPage(context.Background(), n, &b); err != nil {\n\t\tpanic(err)\n\t}\n\tfmt.Printf(\"%q\\n\", b.String())\n}\n\nfunc main() {\n")
	for _, i := range ok {
		fmt.Fprintf(&main, "\trender(v%d.Page{Email: \"a@b.c\", ID: \"p1\", Target: \"x\", Count: 3, Note: ui.RawHTML(\"<b>hi</b>\"), Orders: []v%d.Order{{ID: 7, Ref: \"A-1\", Seq: 70, Tags: []string{\"x\", \"y\"}}, {ID: 9, Ref: \"B-2\", Seq: 90}}, Tasks: []v%d.Task{{\"a\"}, {\"b\"}, {\"c\"}}, Groups: [][]v%d.Task{{{\"g\"}, {\"h\"}}}, Board: v%d.Board{Todo: []v%d.Order{{ID: 5, Ref: \"T-1\"}}}, Cats: []v%d.Cat{{Name: \"a\", Kids: []v%d.Cat{{Name: \"b\", Kids: []v%d.Cat{{Name: \"c\"}}}, {Name: \"d\"}}}, {Name: \"e\"}}})\n", i, i, i, i, i, i, i, i, i)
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
	if len(lines) != len(ok) {
		t.Fatalf("%d lines for %d cases:\n%s", len(lines), len(ok), stdout.String())
	}
	for n, i := range ok {
		c := cases[i]
		var page string
		if err := json.Unmarshal([]byte(strings.ReplaceAll(lines[n], `\x`, `\u00`)), &page); err != nil {
			t.Fatalf("%s: %v\n%s", c.Name, err, lines[n])
		}
		m := compLangMain.FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("%s: no <main> in %s", c.Name, page)
		}
		got := strings.TrimSpace(m[1])
		if os.Getenv("COMPLANG_PRINT") != "" {
			fmt.Printf("GO %s: %s\n", c.Name, got)
		}
		if got != c.Want {
			t.Errorf("%s:\n got  %s\n want %s", c.Name, got, c.Want)
		}
	}
}

// TestCompLangFallthroughErrors builds each error case as a Go shape: the
// code a Go build reports.
func TestCompLangFallthroughErrors(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	for i, c := range loadCompLang(t, "fallthrough.json", "actions.json", "props.json", "html.json", "keys.json", "tagfeatures.json", "fallfield.json", "recursion.json", "onany.json", "generics.json", "rangeint.json") {
		if c.Err == "" {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			files := map[string]string{}
			compLangFiles(i, c, files)
			files["main.go"] = fmt.Sprintf("package main\n\nimport _ \"example.com/app/c%d/views\"\n\nfunc main() {}\n", i)
			files["go.mod"], files["go.sum"] = testModule(t, "example.com/app")
			root := tempModule(t, files)
			t.Setenv("GOFLAGS", "")
			t.Chdir(root)
			var stdout, stderr bytes.Buffer
			err := runGo("run", []string{"."}, &stdout, &stderr)
			if err == nil || !strings.Contains(stderr.String(), c.Err) {
				t.Fatalf("a Go build: %v, want %s\n%s", err, c.Err, stderr.String())
			}
		})
	}
}
