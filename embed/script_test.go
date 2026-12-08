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
