package transpile_test

import (
	"strings"
	"testing"
)

// TestClientPlacement: @ui.Client belongs on a .vuka.html component's
// struct, and not on a live one's (E0373); a component without it compiles
// as before, its spots no program's.
func TestClientPlacement(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"live", map[string]string{"orders.vuka.html": `<script lang="go">
package main

import ui "vukatest.local/stateui"

@ui.Client
type Orders struct {
	ui.Live
	Count int
}

func (o *Orders) Add() { o.Count++ }
</script>

<button onClick={Add}>{Count}</button>
`}, "E0373 orders.vuka.html:6:1: Orders is live"},
		{"not a template", map[string]string{"orders.vuka": `package main

import ui "vukatest.local/stateui"

@ui.Client
type Orders struct{ Count int }

func (o Orders) View() ui.Node { return <p>{o.Count}</p> }
`}, "E0373 orders.vuka:5:1: @ui.Client is a .vuka.html component's"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compileShapes(tc.files)
			if err == nil || !strings.Contains(codes(err), tc.want) {
				t.Errorf("got %v, want %s", err, tc.want)
			}
		})
	}
	res, err := compileShapes(map[string]string{"orders.vuka.html": `<script lang="go">
package main

import ui "vukatest.local/stateui"

type Orders struct {
	Count int
	open  ui.State[bool]
}
</script>

<p hidden={!open}>{Count}</p>
`})
	if err != nil {
		t.Fatal(codes(err))
	}
	if src := string(res.Files[0].Src); strings.Contains(src, "Client") || !strings.Contains(src, "uigen.Not(o.open)") {
		t.Errorf("a component without @ui.Client:\n%s", src)
	}
}
