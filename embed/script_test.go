package vuka

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/v2/transpile"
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
export default component((el) => { state('show').watch((shown) => { el.dataset.shown = String(shown) }) })
</script>
`)},
}

// scriptModule is what vuka islands -templates builds of the modal's
// script, as the loader runs it: the component's state by its name, from
// the root's data-vk-st, watched as ctx.state(name).watch does.
const scriptModule = `export default [{
  mounted(el) {
    const r = JSON.parse(el.getAttribute("data-vk-st")).show;
    window.vuka.states.watch(r.x !== undefined ? r.x : r, (shown) => { el.dataset.shown = String(shown); }, el, "show");
    el.dataset.mounted = "yes";
  },
}];
`

func builtScripts(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	scope := transpile.HostScopeID("components/script-modal.vuka.html")
	os.MkdirAll(filepath.Join(dir, "c"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "c", "components.scriptmodal.1a2b3c4d.js"), []byte(scriptModule), 0o644); err != nil {
		t.Fatal(err)
	}
	mf := `{"scopes":{"` + scope + `":{"name":"` + scope + `","module":"components.scriptmodal.1a2b3c4d.js"}}}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(mf), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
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
