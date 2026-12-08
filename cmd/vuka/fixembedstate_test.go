package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const stateComponent = `package pages

import (
	"context"

	"github.com/vuka-lang/vuka/embed/v2"
)

type Tally struct {
	vuka.Component
	Name  string
	Start int
	Total vuka.State[int]
	Hits, Misses vuka.State[int] ` + "`default:\"2\"`" + `
	ID    vuka.State[string]
}

func (t *Tally) Mount(ctx context.Context) error {
	t.Total.Set(t.Start)
	return nil
}

func (t *Tally) Inc(ctx context.Context) error {
	t.Total.Set(t.Total.Get() + 1)
	t.Hits.Set(t.Hits.Get() + t.Misses.V)
	if t.Total.Get() > 3 {
		t.ID.Set("big")
	}
	return nil
}

func fresh() *Tally { return &Tally{Name: "a", Total: vuka.State[int]{V: 5}, Hits: vuka.State[int]{}} }
`

const stateMarkup = `<section>
  <b>{Name}: {Total}</b>
  <i class={"x" + ID} data-total={len(Hits)}>{item.Total}</i>
  <button onClick={Inc()}>+1</button>
  if Total > 2 { <u>{Misses}</u> }
</section>
<style>.Total { color: red }</style>
`

func TestRewriteEmbedState(t *testing.T) {
	files := []string{"/p/tally.go"}
	out, renamed, notes := rewriteEmbedState(files, map[string][]byte{files[0]: []byte(stateComponent)})
	got := string(out[files[0]])
	for _, want := range []string{
		"total  int",
		"hits, misses int `default:\"2\"`",
		"id           string",
		"t.total = t.Start",
		"t.total = t.total + 1",
		"t.hits = t.hits + t.misses",
		"if t.total > 3 {",
		`t.id = "big"`,
		"total: 5",
	} {
		if !strings.Contains(strings.Join(strings.Fields(got), " "), strings.Join(strings.Fields(want), " ")) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "State") || strings.Contains(got, "Hits: ") {
		t.Errorf("State is left:\n%s", got)
	}
	if renamed["Tally"]["Total"] != "total" || renamed["Tally"]["ID"] != "id" {
		t.Errorf("renamed: %v", renamed)
	}
	_ = notes
}

func TestRenameMarkupReads(t *testing.T) {
	got := string(renameMarkupReads([]byte(stateMarkup), map[string]string{"Total": "total", "ID": "id", "Hits": "hits", "Misses": "misses"}))
	for _, want := range []string{"{Name}: {total}", `{"x" + id}`, "{len(hits)}", "{item.Total}", "if total > 2 { <u>{misses}</u> }", ".Total { color: red }"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

func TestFixEmbedStateOnAModule(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/app\n\ngo 1.27\n")
	write("pages/tally.go", stateComponent)
	write("pages/components/tally.vuka.html", stateMarkup)
	write("main.go", "package main\n\nimport \"example.com/app/pages\"\n\nfunc main() { var t pages.Tally; _ = t.Total.Get() }\n")
	m := &fixModule{root: dir}
	changes, err := fixEmbedState(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 {
		t.Fatalf("changes: %d", len(changes))
	}
	for _, c := range changes {
		if err := c.apply(); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "pages/components/tally.vuka.html")); !strings.Contains(string(b), "{total}") {
		t.Fatalf("markup:\n%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "pages/tally.go")); strings.Contains(string(b), "State[") {
		t.Fatalf("go:\n%s", b)
	}
	if notes := strings.Join(m.notes, "\n"); !strings.Contains(notes, "main.go: reads Tally.Total") {
		t.Fatalf("notes: %q", notes)
	}
	again, err := fixEmbedState(&fixModule{root: dir})
	if err != nil || len(again) != 0 {
		t.Fatalf("not idempotent: %v %d", err, len(again))
	}
}
