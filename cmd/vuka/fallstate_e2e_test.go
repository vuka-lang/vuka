package main

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

var fallStateModule = map[string]string{
	"main.go": `package main

import (
	"context"
	"fmt"

	"example.com/app/views"
	"github.com/vuka-lang/ui/v2"
	"github.com/vuka-lang/ui/v2/live"
	"github.com/vuka-lang/ui/v2/live/livetest"
)

func main() {
	page := &views.Menu{}
	s := live.NewSession(context.Background(), func(context.Context) ui.Node { return ui.Component("m", nil, page) })
	c, err := livetest.Join(s, 2)
	if err != nil {
		panic(err)
	}
	fmt.Println("joined:", c.HTML())
}
`,
	"design/button.vuka.html": `<script lang="go">
package design

import "github.com/vuka-lang/ui/v2"

type Button struct {
	Children ui.Node
}
</script>

<button class="btn" type="button">{Children}</button>
`,
	"views/menu.vuka.html": `<script lang="go">
package views

import (
	"example.com/app/design"
	"github.com/vuka-lang/ui/v2"
)

type Menu struct {
	ui.Live
	open ui.State[bool]
}
</script>

<main>
  <design.Button onClick={open = !open} aria-haspopup="menu" aria-expanded={open}>Options</design.Button>
</main>
`,
}

// TestFallthroughStateBuild: a state a tag passes on to a component's
// forward element is a browser binding there, not the state's Go value.
// embed's TestFallthroughStateBinding has the same normalised line.
func TestFallthroughStateBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	files := map[string]string{}
	for k, v := range fallStateModule {
		files[k] = v
	}
	files["go.mod"], files["go.sum"] = testModule(t, "example.com/app")
	root := tempModule(t, files)
	t.Setenv("GOFLAGS", "")
	t.Chdir(root)
	var stdout, stderr bytes.Buffer
	if err := runGo("run", []string{"."}, &stdout, &stderr); err != nil {
		t.Fatalf("vuka run: %v\n%s", err, stderr.String())
	}
	s := regexp.MustCompile(`aria-expanded="[^"]*" data-vk-b-aria-expanded="[^"]*"`).FindString(stdout.String())
	s = regexp.MustCompile(`&#34;s&#34;:&#34;[^&]*&#34;`).ReplaceAllString(s, `S`)
	s = regexp.MustCompile(`,&#34;(sy|n)&#34;:(1|&#34;[^&]*&#34;)`).ReplaceAllString(s, ``)
	if want := `aria-expanded="false" data-vk-b-aria-expanded="{&#34;i&#34;:false,S}"`; s != want {
		t.Fatalf("got  %s\nwant %s\nin %s", s, want, strings.TrimSpace(stdout.String()))
	}
}
