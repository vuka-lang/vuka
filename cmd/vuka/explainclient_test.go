package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const explainCardGo = `package cards

import (
	"strconv"

	"github.com/vuka-lang/ui/v2"
)

// Stars loops, so its twin can't be derived.
func Stars(n int) string {
	out := ""
	for range n {
		out += "*"
	}
	return out
}

// Plural's twin is derived from its body.
func Plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return strconv.Itoa(n) + " " + w + "s"
}

var (
	_ = ui.RegisterHelper(Stars)
	_ = ui.RegisterHelper(Plural)
)
`

const explainCard = `<script lang="go">
package cards

import (
	"strings"

	"github.com/vuka-lang/ui/v2"
)

// Card is a card that isn't a client component yet.
type Card struct {
	Count int
	Name  string
	Tags  []string
	note  string
	open  ui.State[bool]
}

func (c *Card) Total() int { return c.Count * 2 }
</script>

<div class="card" title={"card " + Name}>
  <p hidden={!open}>{Plural(Count, "item")}</p>
  <p>{Total()}</p>
  <p>{strings.ToUpper(Name)}</p>
  <p data-name="n-{Name}">{note}</p>
  <p>{Stars(Count)}</p>
  <ul>
    for _, t := range Tags {
      <li>{t}</li>
    }
  </ul>
  <button onClick={open = !open}>toggle</button>
</div>
`

// TestExplainClient: vuka explain client lists every refusal at once, each
// at its place with what to do — a method, a function that isn't a
// helper, part of a value, server state, a helper whose body doesn't
// derive a twin (at its own line), an unkeyed for — and says when the
// component qualifies.
func TestExplainClient(t *testing.T) {
	root := t.TempDir()
	mod, sum := testModule(t, "example.com/app")
	writeFile(t, filepath.Join(root, "go.mod"), mod)
	writeFile(t, filepath.Join(root, "go.sum"), sum)
	writeFile(t, filepath.Join(root, "cards", "helpers.go"), explainCardGo)
	card := filepath.Join(root, "cards", "card.vuka.html")
	writeFile(t, card, explainCard)
	t.Chdir(root)
	var out bytes.Buffer
	if err := explain([]string{"client", card}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	got := out.String()
	t.Logf("%s", got)
	for _, want := range []string{
		"card.vuka.html: for @ui.Client, Card has 7 things to change:",
		"cards/card.vuka.html:24:7  E0372  Total() runs on the server\n      → register a helper (ui.RegisterHelper), move it behind a prop or a Push\n",
		"cards/card.vuka.html:25:7  E0372  strings.ToUpper() runs on the server",
		"cards/card.vuka.html:26:20  E0373  data-name reads Name in part of its value",
		"cards/card.vuka.html:26:28  E0372  note is server state (unexported, not a ui.State)",
		"cards/card.vuka.html:27:7  E0375  Stars has no twin by hand and its body doesn't derive one (helpers.go:12)",
		"cards/helpers.go:12:2  E0375  Stars's body doesn't derive a JavaScript twin: a for loop: a derived twin has no loops\n      → give it a twin by hand: ui.RegisterHelper(Stars, `(n) => …`)",
		"cards/card.vuka.html:29:5  E0373  for _, t := range Tags: each item of a client component's for is one element with a key",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(got, "drop @ui.Client") || strings.Contains(got, "Plural") {
		t.Errorf("the ladder's last step, or a helper that fits:\n%s", got)
	}

	fixed := strings.NewReplacer(`<p>{Total()}</p>`, "", `<p>{strings.ToUpper(Name)}</p>`, "", `<p data-name="n-{Name}">{note}</p>`, "", `<p>{Stars(Count)}</p>`, "", "<li>{t}</li>", "<li key={t}>{t}</li>", `"strings"`, "").Replace(explainCard)
	os.WriteFile(card, []byte(fixed), 0o644)
	writeFile(t, filepath.Join(root, "cards", "helpers.go"), strings.Replace(explainCardGo, "ui.RegisterHelper(Stars)", "ui.RegisterHelper(Stars, `(n) => \"*\".repeat(Math.max(n, 0))`)", 1))
	out.Reset()
	if err := explain([]string{"client", card}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if want := "card.vuka.html: Card qualifies for @ui.Client: write it above type Card.\n"; out.String() != want {
		t.Errorf("fixed: %q, want %q", out.String(), want)
	}
}
