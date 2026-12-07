package vukalaravel

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// pluginProject is a temp dir holding the islands' Vite plugin, as
// vuka:install writes it.
func pluginProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "vuka-islands.mjs"), islandsPlugin, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func needNode(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	return node
}

// hooksScript drives the plugin's hooks the way a build calls them: config,
// buildStart, then generateBundle over a bundle holding every input and
// emitted chunk. It prints what the build would write.
const hooksScript = `
import vukaIslands from './vuka-islands.mjs'
const root = process.argv[2]
const p = vukaIslands({ dir: 'islands', out: 'out' })
const cfg = p.config({ root })
const input = cfg.build.rollupOptions.input
const emitted = [], watched = [], assets = {}
p.configResolved({ logger: { info() {} } })
p.buildStart.call({
  emitFile(f) { emitted.push(f.name); return f.name },
  addWatchFile(f) { watched.push(f) },
})
const bundle = {}
for (const [name, id] of Object.entries(input)) {
  if (!p.resolveId(id) || p.load(id) == null) throw new Error('input ' + id + ' does not load')
  bundle['i/' + name + '.js'] = { type: 'chunk', isEntry: true, name, facadeModuleId: id }
}
for (const name of emitted) {
  bundle['i/' + name + '-x.js'] = { type: 'chunk', isEntry: true, name, facadeModuleId: '\0vuka-island:' + name }
}
p.generateBundle.call({ emitFile(f) { assets[f.fileName] = JSON.parse(f.source) } }, {}, bundle)
console.log(JSON.stringify({ inputs: Object.keys(input).length, emitted, watched, files: Object.keys(bundle).sort(), manifest: assets['manifest.json'] }))
`

type hooksResult struct {
	Inputs   int            `json:"inputs"`
	Emitted  []string       `json:"emitted"`
	Watched  []string       `json:"watched"`
	Files    []string       `json:"files"`
	Manifest map[string]any `json:"manifest"`
}

func runHooks(t *testing.T, node, dir string) hooksResult {
	t.Helper()
	script := filepath.Join(dir, "hooks.mjs")
	if err := os.WriteFile(script, []byte(hooksScript), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script, dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var r hooksResult
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return r
}

// An app with no islands yet still builds: the build has an input, writes
// no chunk and an empty manifest, and watches for the islands' directory.
func TestIslandsPluginWithoutIslands(t *testing.T) {
	node := needNode(t)
	dir := pluginProject(t)
	r := runHooks(t, node, dir)
	if r.Inputs == 0 {
		t.Fatal("no build input: Rollup and Rolldown refuse the build")
	}
	if len(r.Emitted) != 0 || len(r.Files) != 0 {
		t.Fatalf("emitted %v, files %v; want none", r.Emitted, r.Files)
	}
	if want := map[string]any{"islands": map[string]any{}}; !reflect.DeepEqual(r.Manifest, want) {
		t.Fatalf("manifest %v, want %v", r.Manifest, want)
	}
	// the directory doesn't exist, so its nearest existing parent is watched
	if want, _ := filepath.EvalSymlinks(dir); len(r.Watched) != 1 || mustEval(t, r.Watched[0]) != want {
		t.Fatalf("watched %v, want [%s]", r.Watched, dir)
	}

	if err := os.Mkdir(filepath.Join(dir, "islands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if r := runHooks(t, node, dir); len(r.Emitted) != 0 || len(r.Files) != 0 {
		t.Fatalf("empty directory: emitted %v, files %v; want none", r.Emitted, r.Files)
	}
}

func TestIslandsPluginEmitsEachIsland(t *testing.T) {
	node := needNode(t)
	dir := pluginProject(t)
	islands := filepath.Join(dir, "islands")
	if err := os.MkdirAll(islands, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"Clock.ts":    "export function mount() {}\n",
		"Counter.tsx": "export default function Counter() { return null }\n",
		"_helper.ts":  "export const x = 1\n",
		"types.d.ts":  "export {}\n",
	} {
		if err := os.WriteFile(filepath.Join(islands, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := runHooks(t, node, dir)
	if want := []string{"Clock", "Counter"}; !reflect.DeepEqual(r.Emitted, want) {
		t.Fatalf("emitted %v, want %v", r.Emitted, want)
	}
	if want := []string{"i/Clock-x.js", "i/Counter-x.js"}; !reflect.DeepEqual(r.Files, want) {
		t.Fatalf("files %v, want %v (the placeholder input is never written)", r.Files, want)
	}
	got := r.Manifest["islands"].(map[string]any)
	if len(got) != 2 || got["Clock"] == nil || got["Counter"] == nil {
		t.Fatalf("manifest islands %v", got)
	}
	// the engine serves a module at /_vuka/i/<module>: a file name, not a path
	if m := got["Clock"].(map[string]any)["module"]; m != "Clock-x.js" {
		t.Fatalf("Clock's module %v, want Clock-x.js", m)
	}
}

func mustEval(t *testing.T, p string) string {
	t.Helper()
	e, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// testVite is a Vite binary to build with: VUKA_TEST_VITE, else the one
// cmd/vuka's e2e tests install.
func testVite(t *testing.T) string {
	t.Helper()
	if v := os.Getenv("VUKA_TEST_VITE"); v != "" {
		return v
	}
	v, _ := filepath.Abs(filepath.Join("..", "..", "cmd", "vuka", "testdata", "node", "vite", "node_modules", ".bin", "vite"))
	if _, err := os.Stat(v); err != nil {
		t.Skip("no Vite: set VUKA_TEST_VITE or npm ci in cmd/vuka/testdata/node/vite")
	}
	return v
}

// A real Vite build with no islands writes an empty manifest and removes
// what an earlier build left; adding an island builds it.
func TestIslandsPluginViteBuild(t *testing.T) {
	needNode(t)
	vite := testVite(t)
	dir := pluginProject(t)
	// Vite+'s vp builds only inside a package
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"private": true, "type": "module"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "vite.islands.config.mjs")
	if err := os.WriteFile(config, []byte(`import vukaIslands from './vuka-islands.mjs'
export default { logLevel: 'warn', plugins: [vukaIslands({ dir: 'islands', out: 'out' })] }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "out", "i", "Old-abc.js")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	build := func() map[string]map[string]any {
		t.Helper()
		cmd := exec.Command(vite, "build", "-c", config)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("vite build: %v\n%s", err, out)
		}
		b, err := os.ReadFile(filepath.Join(dir, "out", "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Islands map[string]map[string]any `json:"islands"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m.Islands
	}

	if got := build(); len(got) != 0 {
		t.Fatalf("islands %v, want none", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "out", "i")); len(entries) != 0 {
		t.Fatalf("out/i holds %d files, want none", len(entries))
	}

	if err := os.MkdirAll(filepath.Join(dir, "islands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "islands", "Clock.ts"), []byte("export function mount(el) { return { update() {}, destroy() {} } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := build()
	if len(got) != 1 || got["Clock"] == nil {
		t.Fatalf("islands %v, want Clock", got)
	}
	js, err := os.ReadFile(filepath.Join(dir, "out", "i", got["Clock"]["module"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	// an entry keeps its exports: an island's chunk is its mount, never empty
	if !strings.Contains(string(js), "mount") {
		t.Fatalf("Clock's chunk lost its export:\n%s", js)
	}
}
