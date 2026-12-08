package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const modalOfPage = `<script lang="go">
package views

import "github.com/vuka-lang/ui/v2"

type Repo struct {
	ID   int
	Name string
}

type Repos struct {
	ui.Live
	Rows []Repo
	sync ui.State[*Repo]
}

func (p *Repos) RunSync(id int) {}
</script>

<table>
  for _, r := range Rows {
    <tr onClick={sync = &Repo{ID: r.ID, Name: r.Name}}><td>{r.Name}</td></tr>
  }
</table>

<ui.ModalOf for={sync} let={t} title={ui.Text("Sync")}>
  <p>Sync {t.Name} now?</p>
  <input name="note" value={t.Name} />
  <slot:footer let={t}>
    <button onClick={RunSync(t.ID)}>Sync now</button>
  </slot:footer>
</ui.ModalOf>
`

const modalOfMain = `package main

import (
	"context"
	"fmt"

	"example.com/app/views"
	"github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/livetest"
)

func main() {
	page := &views.Repos{Rows: []views.Repo{{1, "a"}, {2, "b"}}}
	s := live.NewSession(context.Background(), func(context.Context) ui.Node { return ui.Component("r", nil, page) })
	c, err := livetest.Join(s, 2)
	if err != nil {
		panic(err)
	}
	fmt.Println("HTML:", c.HTML())
}
`

// TestModalOfGo renders the docs' ui.ModalOf example as a Go page and keeps
// its markup in testdata/complang/modalof.go.html, which the embed test
// renders its own page against: MODALOF_UPDATE=1 writes it again.
func TestModalOfGo(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	golden, err := filepath.Abs("../../transpile/testdata/complang/modalof.go.html")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"views/repos.vuka.html": modalOfPage, "main.go": modalOfMain}
	files["go.mod"], files["go.sum"] = testModule(t, "example.com/app")
	root := tempModule(t, files)
	t.Setenv("GOFLAGS", "")
	t.Chdir(root)
	var stdout, stderr bytes.Buffer
	if err := runGo("run", []string{"."}, &stdout, &stderr); err != nil {
		t.Fatalf("vuka run: %v\n%s", err, stderr.String())
	}
	out := stdout.String()
	i := strings.Index(out, "HTML: ")
	j := strings.Index(out, "</vk-c>")
	if i < 0 || j < 0 {
		t.Fatalf("no page in\n%s", out)
	}
	got := out[i+len("HTML: ") : j+len("</vk-c>")]
	path := golden
	if os.Getenv("MODALOF_UPDATE") != "" {
		if err := os.WriteFile(path, []byte(got+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if normModalOf(got) != normModalOf(strings.TrimSpace(string(want))) {
		t.Errorf("Go renders another page than %s:\n%s", filepath.Base(golden), got)
	}
}

// normModalOf leaves out what two renders of one page differ in by design:
// the hash a Go build names its ids and state keys by, the state's dev
// name, and the synced mark every host state carries.
func normModalOf(s string) string {
	s = regexp.MustCompile(`c1:[a-z0-9]+:1`).ReplaceAllString(s, "c1:S:1")
	s = regexp.MustCompile(`vk-(c1-)?[a-z0-9]{8,}(-\d+)?`).ReplaceAllString(s, "vk-ID")
	s = regexp.MustCompile(`&#34;n&#34;:&#34;[^&]*&#34;,`).ReplaceAllString(s, "")
	return strings.ReplaceAll(s, "&#34;sy&#34;:1,", "")
}
