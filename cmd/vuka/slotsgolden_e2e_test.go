package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

type slotComp struct {
	Name       string `json:"name"`
	Fields     string `json:"fields"`
	Markup     string `json:"markup"`
	Extra      string `json:"extra"`
	TypeParams string `json:"typeParams"`
}

type slotCase struct {
	Name       string     `json:"name"`
	Components []slotComp `json:"components"`
	Page       string     `json:"page"`
	Want       string     `json:"want"`
	Err        string     `json:"err"`
	ErrText    string     `json:"errText"`
	EmbedErr   string     `json:"embedErr"`
}

const slotModels = `package models

type Task struct{ Title string }

type Person struct{ Name, Email string }

type Order struct {
	ID     int
	Number string
}
`

func loadSlotCases(t *testing.T) []slotCase {
	t.Helper()
	raw, err := os.ReadFile("../../transpile/testdata/complang/slots.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []slotCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

// slotFiles are the Go shapes of one case: each component a struct in a
// template of package components, the page views.Page.
func slotFiles(i int, c slotCase, files map[string]string) {
	for _, comp := range c.Components {
		files[fmt.Sprintf("c%d/components/%s.vuka.html", i, comp.Name)] = fmt.Sprintf("<script lang=\"go\">\npackage components\n\nimport \"github.com/vuka-lang/ui/v2\"\n\nvar _ ui.Node\n\ntype %s%s struct {\n%s\n}\n</script>\n\n%s\n", compTypeName(comp.Name), comp.TypeParams, comp.Fields, comp.Markup)
		if comp.Extra != "" {
			files[fmt.Sprintf("c%d/components/%s_extra.go", i, comp.Name)] = "package components\n\nimport \"github.com/vuka-lang/ui/v2\"\n\nvar _ ui.Node\n\n" + comp.Extra
		}
	}
	imp := "import (\n\t\"example.com/app/models\"\n\t\"github.com/vuka-lang/ui/v2\"\n"
	if strings.Contains(c.Page, "components.") {
		imp += fmt.Sprintf("\t\"example.com/app/c%d/components\"\n", i)
	}
	imp += ")\n\nvar _ ui.Node\n\nvar _ = models.Task{}\n\n"
	files[fmt.Sprintf("c%d/views/page.vuka.html", i)] = fmt.Sprintf("<script lang=\"go\">\npackage views\n\n%stype Page struct {\n\tTitle string\n\tCount int\n\tOpen []models.Task\n\tPeople []models.Person\n\tOrders []models.Order\n}\n</script>\n\n<main>\n%s\n</main>\n", imp, c.Page)
}

func slotModule(t *testing.T, files map[string]string) string {
	files["models/models.go"] = slotModels
	files["go.mod"], files["go.sum"] = testModule(t, "example.com/app")
	return tempModule(t, files)
}

const slotPage = `Page{Title: "Page title", Count: 3, Open: []models.Task{{"one"}, {"two"}}, People: []models.Person{{"Ann", "ann@x.io"}, {"Bob", "bob@x.io"}}, Orders: []models.Order{{7, "A-7"}, {9, "B-9"}}}`

// TestSlotsGo renders each case of slots.json as Go shapes: the bytes the
// embed test pins its host render to. SLOTS_UPDATE=1 rewrites them.
func TestSlotsGo(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	cases := loadSlotCases(t)
	var ok []int
	files := map[string]string{}
	var main strings.Builder
	main.WriteString("package main\n\nimport (\n\t\"context\"\n\t\"fmt\"\n\t\"strings\"\n\n\t\"example.com/app/models\"\n\t\"github.com/vuka-lang/ui/v2\"\n")
	for i, c := range cases {
		if c.Err == "" {
			fmt.Fprintf(&main, "\tv%d \"example.com/app/c%d/views\"\n", i, i)
			ok = append(ok, i)
			slotFiles(i, c, files)
		}
	}
	main.WriteString(")\n\nvar _ = models.Task{}\n\nfunc render(n ui.Node) {\n\tvar b strings.Builder\n\tif _, err := ui.RenderPage(context.Background(), n, &b); err != nil {\n\t\tpanic(err)\n\t}\n\tfmt.Printf(\"%q\\n\", b.String())\n}\n\nfunc main() {\n")
	for _, i := range ok {
		fmt.Fprintf(&main, "\trender(v%d.%s)\n", i, slotPage)
	}
	main.WriteString("}\n")
	files["main.go"] = main.String()
	root := slotModule(t, files)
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
	update := os.Getenv("SLOTS_UPDATE") != ""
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
		if update {
			cases[i].Want = got
			continue
		}
		if got != c.Want {
			t.Errorf("%s:\n got  %s\n want %s", c.Name, got, c.Want)
		}
	}
	if update {
		b, _ := json.MarshalIndent(cases, "", " ")
		if err := os.WriteFile(os.Getenv("SLOTS_UPDATE"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestSlotsErrorsGo builds each error case as a Go shape: the code a Go
// build reports, and its text.
func TestSlotsErrorsGo(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	for i, c := range loadSlotCases(t) {
		if c.Err == "" {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			files := map[string]string{}
			slotFiles(i, c, files)
			files["main.go"] = fmt.Sprintf("package main\n\nimport _ \"example.com/app/c%d/views\"\n\nfunc main() {}\n", i)
			root := slotModule(t, files)
			t.Setenv("GOFLAGS", "")
			t.Chdir(root)
			var stdout, stderr bytes.Buffer
			err := runGo("run", []string{"."}, &stdout, &stderr)
			if err == nil {
				t.Fatalf("a Go build took it")
			}
			if os.Getenv("SLOTS_PRINT") != "" {
				fmt.Printf("ERR %s: %s\n", c.Name, stderr.String())
			}
			if c.Err != "?" && !strings.Contains(stderr.String(), c.Err) || !strings.Contains(stderr.String(), c.ErrText) {
				t.Fatalf("a Go build: want %s %q\n%s", c.Err, c.ErrText, stderr.String())
			}
		})
	}
}
