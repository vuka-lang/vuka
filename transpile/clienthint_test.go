package transpile_test

import (
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile"
)

const hintHead = `<script lang="go">
package main

import (
	"strings"

	ui "vukatest.local/stateui"
)

var _ = strings.ToUpper

func Plural(n int, w string) string {
	if n == 1 {
		return w
	}
	return w + "s"
}

var _ = ui.RegisterHelper(Plural)

// Card is a card.
type Card struct {
	Count int
	Items []string
	open  ui.State[bool]
}

func (c *Card) Total() int { return c.Count }
</script>

`

// TestClientHint: a component without @ui.Client whose markup the client
// lowering takes as it is — a state in one spot, a prop or a helper in
// another — gets the hint and the fix adding the attribute; anything
// short of it, none.
func TestClientHint(t *testing.T) {
	for _, tc := range []struct {
		name, markup string
		hint         bool
	}{
		{"props, states and helpers", `<p hidden={!open} title={Plural(Count, "item")}>{Count}</p>`, true},
		{"a method", `<p hidden={!open}>{Total()}</p>`, false},
		{"a server function", `<p hidden={!open}>{strings.ToUpper("x")}</p>`, false},
		{"states only", `<p hidden={!open}>x</p>`, false},
		{"props only", `<p>{Count}</p>`, false},
		{"a frame", `<ul hidden={!open}>for _, it := range Items { <li key={it}>{it}</li> }</ul>`, false},
		{"part of a value", `<p hidden={!open} title={"n " + Plural(Count, "x")} class="a {Count}">x</p>`, false},
		{"two roots", `<p hidden={!open}>{Count}</p><p>x</p>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := compileShapes(map[string]string{"card.vuka.html": hintHead + tc.markup + "\n"})
			if err != nil {
				t.Fatal(codes(err))
			}
			hs := res.Files[0].Hints
			if !tc.hint {
				if len(hs) > 0 {
					t.Errorf("a hint: %v", hs)
				}
				return
			}
			if len(hs) != 1 {
				t.Fatalf("hints %v", hs)
			}
			h := hs[0]
			if h.Code != "H0372" || h.Pos.Line != 22 || !strings.HasPrefix(h.Msg, "Card qualifies for @ui.Client") || h.FixTitle != "Add @ui.Client" {
				t.Errorf("hint %s %v %q %q", h.Code, h.Pos, h.Msg, h.FixTitle)
			}
			src := []byte(hintHead + tc.markup)
			e := h.Edits[0]
			if got := string(src[:e.Off]) + e.Text + string(src[e.End:]); !strings.Contains(got, "// Card is a card.\n@ui.Client\ntype Card struct") {
				t.Errorf("fixed:\n%s", got)
			}
		})
	}
}

// TestAssumeClient: Options.AssumeClient compiles a component as if it
// had @ui.Client, every refusal at once.
func TestAssumeClient(t *testing.T) {
	src := hintHead + `<div title={"a " + Plural(Count, "x")}><p>{Total()}</p><p>{strings.ToUpper("x")}</p><b hidden={!open}>{Count}</b></div>` + "\n"
	_, err := transpile.Package([]transpile.File{{Name: "card.vuka.html", Src: []byte(src)}}, transpile.Options{Importer: load.NewImporter("testdata/golden", ""), Dir: "testdata/golden", AssumeClient: "card.vuka.html"})
	got := codes(err)
	for _, want := range []string{"E0372 card.vuka.html:31:44: a client component reads only its props, states and helpers; Total() runs on the server", "E0372 card.vuka.html:31:60: a client component reads only its props, states and helpers; strings.ToUpper() runs on the server"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	if strings.Count(got, "\n") != 2 {
		t.Errorf("refusals:\n%s", got)
	}
}
