package vuka

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type SigScriptPage struct {
	Page
	open State[bool]
}

type ScriptModal struct {
	Component
	Show State[bool]
}

var scriptFS = fstest.MapFS{
	"sigscriptpage.vuka.html": {Data: []byte(`<main>
  <button class="toggle" onClick={open = !open}>toggle</button>
  <components.ScriptModal show={open}><p>hi</p></components.ScriptModal>
</main>`)},
	"components/script-modal.vuka.html": {Data: []byte(`<div class="modal" show={Show}>{children}</div>

<script lang="ts">
import { component, state } from 'vuka:component'
export default component((el) => { el.dataset.mounted = 'yes'; state('show').watch((shown) => { el.dataset.shown = String(shown) }) })
</script>
`)},
}

// builtScripts builds the templates' scripts with the vuka command, as a
// user does (vuka islands -templates), and returns the directory it wrote.
func builtScripts(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "vuka")
	if out, err := exec.Command("go", "build", "-C", "../cmd/vuka", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Skipf("the vuka command doesn't build here: %v\n%s", err, out)
	}
	for name, f := range scriptFS {
		p := filepath.Join(root, "templates", filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bin, "islands", "-templates", "templates", "-o", "built")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("vuka islands: %v\n%s", err, out)
	}
	return filepath.Join(root, "built")
}

// A component with a <script lang="ts"> is found by its root's scope, and
// its script watches its state in the browser: the write that shows the
// modal reaches the script and sends nothing.
func TestStateScriptWatch(t *testing.T) {
	srv := sigServer(t, scriptFS, &SigScriptPage{}, "/sigscriptpage", Components(&ScriptModal{}), Islands(builtScripts(t)))
	got := getPage(t, srv.URL+"/sigscriptpage")
	if !strings.Contains(got, `<div data-vk-s="components.scriptmodal" data-vk-st="{`) {
		t.Fatalf("the root carries no scope:\n%s", got)
	}
	tb := sigTab(t, srv.URL+"/sigscriptpage")
	tb.wait(`document.querySelector(".modal").dataset.mounted == "yes"`)
	tb.eval(`document.querySelector(".toggle").click()`)
	tb.wait(`document.querySelector(".modal").dataset.shown == "true" && !document.querySelector(".modal").hidden`)
	tb.eval(`document.querySelector(".toggle").click()`)
	tb.wait(`document.querySelector(".modal").dataset.shown == "false"`)
	if n := tb.str(`window.__frames`); n != "0" {
		t.Fatalf("the script's watch sent %s frames", n)
	}
}

type SigChipPanel struct {
	Page
	manage State[bool]
}

type ScriptChip struct {
	Component
	Label   string
	OnClick Action
}

var chipFS = fstest.MapFS{
	"sigchippanel.vuka.html": {Data: []byte(`<section>
  <components.ScriptChip label="Manage" onClick={manage = !manage}/>
  <ui.Show when={manage}><p class="managing">Managing</p></ui.Show>
</section>`)},
	"components/script-chip.vuka.html": {Data: []byte(`<button class="chip" onClick={OnClick}>{Label}</button>`)},
}

// docs/ui/state.md "Handing a Click to a Child": a page decides what its
// child's button does; the statements run in the browser, in the page's
// scope, with no round trip.
func TestStateClickHandedToAChild(t *testing.T) {
	srv := sigServer(t, chipFS, &SigChipPanel{}, "/sigchippanel", Components(&ScriptChip{}))
	tb := sigTab(t, srv.URL+"/sigchippanel")
	hidden := `(!document.querySelector(".managing") || !!document.querySelector(".managing").closest("[hidden]"))`
	if tb.str(hidden) != "true" {
		t.Fatal("managing shows before the click")
	}
	tb.eval(`document.querySelector(".chip").click()`)
	tb.wait(`!` + hidden)
	tb.eval(`document.querySelector(".chip").click()`)
	tb.wait(hidden)
	if n := tb.str(`window.__frames`); n != "0" {
		t.Fatalf("the chain sent %s frames", n)
	}
}
