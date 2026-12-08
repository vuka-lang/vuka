package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const hostCounterTS = `interface Props {
  count: number
  label?: string
  onPick?: (n: number) => void
}

export function mount(el: HTMLElement, props: Props) {
  el.textContent = props.label + ": " + props.count
  return { update(next: Props) { el.textContent = next.label + ": " + next.count }, unmount() {} }
}
`

// hostProject writes a host project's files under a temporary directory
// and makes it the current one.
func hostProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	return dir
}

// TestIslandsCmd: vuka islands builds a host project's islands directory
// as a Go app's islands build — the chunks under i/ with their encodings,
// manifest.json — and prints what it built; -dev builds without the
// encodings; a chunk no longer built goes.
func TestIslandsCmd(t *testing.T) {
	dir := hostProject(t, map[string]string{
		"islands/Counter.ts":           hostCounterTS,
		"islands/widgets/Ticker.js":    "export function mount(el, props) { el.textContent = props.symbol; return { update(p) { el.textContent = p.symbol }, unmount() {} } }\n",
		"islands/helpers/_format.ts":   "export const f = (n: number) => String(n)\n",
		"islands/vuka-island.d.ts":     "",
		"pages/index.vuka.html":        "<Counter count={count} client:load />\n",
		"islands/node_modules/x/Y.ts":  "export function mount() {}\n",
		"islands/.hidden/Secret.ts":    "export function mount() {}\n",
		"islands/Counter.test.ts":      "",
		"islands/widgets/notes.md":     "",
		"islands/widgets/Ticker.d.ts":  "",
		"islands/widgets/ticker.css":   "",
		"islands/Counter.spec.ts":      "",
		"islands/widgets/README.md":    "",
		"islands/widgets/data.json":    "{}",
		"islands/widgets/logo.svg":     "",
		"islands/widgets/__init__.py":  "",
		"islands/widgets/x.vuka.html":  "",
		"islands/widgets/sub/.keep":    "",
		"islands/Banner.ts":            "export function mount(el: HTMLElement, props: {}) { el.textContent = " + strings.Repeat(`"vuka islands " + `, 120) + `""; return { update() {}, unmount() {} } }` + "\n",
		"islands/widgets/sub/Gauge.ts": "export function mount(el: HTMLElement, props: { value: number }) { return { update() {}, unmount() {} } }\n",
	})
	var out, errb strings.Builder
	if err := islandsCmd(nil, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	var s hostIslandsSummary
	if err := json.Unmarshal([]byte(out.String()), &s); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	dst := filepath.Join(dir, ".vuka", "islands")
	if s.Dir != dst || s.Manifest != filepath.Join(dst, "manifest.json") {
		t.Errorf("dir %s manifest %s", s.Dir, s.Manifest)
	}
	var names []string
	for _, is := range s.Islands {
		names = append(names, is.Name)
	}
	if got := strings.Join(names, " "); got != "Banner Counter Gauge Ticker" {
		t.Fatalf("islands %q (%s)", got, out.String())
	}
	banner := s.Islands[0]
	for _, enc := range []string{".br", ".gz"} {
		if _, err := os.Stat(filepath.Join(dir, ".vuka", "islands", banner.Module+enc)); err != nil {
			t.Errorf("a chunk of a kilobyte or more has its %s encoding: %v", enc, err)
		}
	}
	s.Islands = s.Islands[1:]
	c := s.Islands[0]
	if c.File != "islands/Counter.ts" || c.Framework != "vanilla" || !regexp.MustCompile(`^i/counter\.[0-9a-f]{8}\.js$`).MatchString(c.Module) {
		t.Errorf("Counter: %+v", c)
	}
	if len(c.Props) != 3 || c.Props[0].Name != "count" || c.Props[0].Type != "number" || c.Props[0].Optional || !c.Props[1].Optional {
		t.Errorf("Counter's props: %+v", c.Props)
	}
	if len(s.Islands[2].Props) != 0 {
		t.Errorf("an untyped island has no props it declares: %+v", s.Islands[2].Props)
	}
	mf, err := os.ReadFile(filepath.Join(dst, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m manifestFile
	if err := json.Unmarshal(mf, &m); err != nil || m.Islands["Counter"] == nil || "i/"+m.Islands["Counter"].Module != c.Module {
		t.Fatalf("manifest %s", mf)
	}
	js, err := os.ReadFile(filepath.Join(dst, c.Module))
	if err != nil || !strings.Contains(string(js), "textContent") || strings.Contains(string(js), "\n  ") {
		t.Errorf("the chunk, minified: %v %q", err, js)
	}
	for _, enc := range []string{".br", ".gz"} {
		_, err := os.Stat(filepath.Join(dst, c.Module+enc))
		if big := len(js) >= precompressMin; (err == nil) != big {
			t.Errorf("%d bytes: its %s encoding: %v", len(js), enc, err)
		}
	}
	if gauge := s.Islands[1]; len(gauge.Props) != 1 {
		t.Errorf("Gauge: %+v", gauge)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".vuka", ".gitignore")); string(b) != "*\n" {
		t.Errorf(".vuka isn't git-ignored: %q", b)
	}

	// a development build: unminified, no encodings, the old chunk gone
	os.WriteFile(filepath.Join(dir, "islands", "Counter.ts"), []byte(strings.Replace(hostCounterTS, `": "`, `" = "`, -1)), 0o644)
	out.Reset()
	if err := islandsCmd([]string{"-dev", "-o", "build/isl"}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal([]byte(out.String()), &s)
	s.Islands = s.Islands[1:]
	dev := filepath.Join(dir, "build", "isl")
	if s.Dir != dev {
		t.Fatalf("-o: %s", s.Dir)
	}
	js, _ = os.ReadFile(filepath.Join(dev, s.Islands[0].Module))
	if !strings.Contains(string(js), `" = "`) || !strings.Contains(string(js), "sourceMappingURL") {
		t.Errorf("a development chunk: %q", js)
	}
	if _, err := os.Stat(filepath.Join(dev, s.Islands[0].Module+".br")); err == nil {
		t.Errorf("a development build wrote encodings")
	}
	os.Remove(filepath.Join(dir, "islands", "widgets", "Ticker.js"))
	out.Reset()
	if err := islandsCmd([]string{"-dev", "-o", "build/isl"}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(dev, "i"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "ticker.") {
			t.Errorf("a chunk no longer built is kept: %s", e.Name())
		}
	}
}

// TestIslandsCmdErrors: two islands of one name are E0381; a chunk that
// doesn't build fails the command with esbuild's message; no islands
// directory builds nothing.
func TestIslandsCmdErrors(t *testing.T) {
	dir := hostProject(t, map[string]string{
		"islands/Chart.ts":       hostCounterTS,
		"islands/sales/Chart.ts": hostCounterTS,
	})
	var out, errb strings.Builder
	err := islandsCmd(nil, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "islands/sales/Chart.ts:1:1: islands/sales/Chart.ts is island Chart, which islands/Chart.ts is too") {
		t.Errorf("duplicate: %v", err)
	}
	os.RemoveAll(filepath.Join(dir, "islands", "sales"))
	os.WriteFile(filepath.Join(dir, "islands", "Chart.ts"), []byte("import { nope } from './missing'\nexport function mount(el: HTMLElement, props: {}) { nope() }\n"), 0o644)
	if err := islandsCmd(nil, &out, &errb); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("a broken island: %v", err)
	}
	os.RemoveAll(filepath.Join(dir, "islands"))
	out.Reset()
	if err := islandsCmd(nil, &out, &errb); err != nil {
		t.Fatal(err)
	}
	var s hostIslandsSummary
	json.Unmarshal([]byte(out.String()), &s)
	if len(s.Islands) != 0 {
		t.Errorf("no islands directory: %s", out.String())
	}
	if b, _ := os.ReadFile(s.Manifest); string(b) != "{}" {
		t.Errorf("an empty build's manifest: %q", b)
	}
}

// TestIRCmdIslands: vuka ir's tags place the islands of -islands's
// directory, or of the nearest islands directory, checked against their
// props.
func TestIRCmdIslands(t *testing.T) {
	dir := hostProject(t, map[string]string{
		"islands/Counter.ts":    hostCounterTS,
		"pages/index.vuka.html": "<main><Counter count={count} label=\"Clicks\" onPick={Pick} client:load /></main>\n",
		"pages/bad.vuka.html":   "<main><Counter cont={1} /></main>\n",
	})
	var out strings.Builder
	if err := irCmd([]string{"-compact", filepath.Join("pages", "index.vuka.html")}, &out); err != nil {
		t.Fatal(err)
	}
	want := `{"s":["<main>","</main>"],"d":[{"t":"island","name":"Counter","client":"load","props":{"count":{"p":["count"]},"label":{"lit":"Clicks"}},"events":{"onPick":"Pick"},"fallback":null,"children":null}]}` + "\n"
	if out.String() != want {
		t.Errorf("got  %s\nwant %s", out.String(), want)
	}
	// a page compiled away from the project (as a host SDK does), the
	// islands named
	tmp := t.TempDir()
	page := filepath.Join(tmp, "index.vuka.html")
	os.WriteFile(page, []byte("<main><Counter count={count} label=\"Clicks\" onPick={Pick} client:load /></main>\n"), 0o644)
	out.Reset()
	if err := irCmd([]string{"-compact", "-islands", filepath.Join(dir, "islands"), page}, &out); err != nil || out.String() != want {
		t.Errorf("-islands: %v %s", err, out.String())
	}
	if err := irCmd([]string{"-compact", page}, &out); err == nil || !strings.Contains(err.Error(), "E0388") && !strings.Contains(err.Error(), "names no island") {
		t.Errorf("no islands directory: %v", err)
	}
	err := irCmd([]string{filepath.Join("pages", "bad.vuka.html")}, &out)
	if err == nil || !strings.Contains(err.Error(), "bad.vuka.html:1:16: <Counter> has no prop cont: islands/Counter.ts declares it nowhere") {
		t.Errorf("a bad prop: %v", err)
	}
	if err := irCmd([]string{"-islands", "nowhere", filepath.Join("pages", "index.vuka.html")}, &out); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("-islands nowhere: %v", err)
	}
}

// TestIslandsCmdTemplateScripts: -templates builds the <script lang="ts">
// of the host's template components into c/, each a scope of the
// manifest named as the compiler's scope node names it; a component
// without a script has none, and one built no more goes.
func TestIslandsCmdTemplateScripts(t *testing.T) {
	dir := hostProject(t, map[string]string{
		"templates/components/ui/dialog.vuka.html": "<div class=\"d\" show={Show}>{children}</div>\n<script lang=\"ts\">\nimport { component, state } from 'vuka:component'\nexport default component((el) => { state('show').watch((v) => { el.dataset.shown = String(v) }) })\n</script>\n",
		"templates/components/ui/badge.vuka.html":  "<b>{children}</b>\n",
	})
	var out, errb strings.Builder
	if err := islandsCmd([]string{"-templates", "templates"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	b, err := os.ReadFile(filepath.Join(dir, ".vuka/islands/manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mf struct {
		Scopes map[string]struct{ Module string }
	}
	if err := json.Unmarshal(b, &mf); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	sc, ok := mf.Scopes["ui.dialog"]
	if !ok || len(mf.Scopes) != 1 || !regexp.MustCompile(`^ui\.dialog\.[0-9a-f]+\.js$`).MatchString(sc.Module) {
		t.Fatalf("scopes: %s", b)
	}
	js, err := os.ReadFile(filepath.Join(dir, ".vuka/islands/c", sc.Module))
	if err != nil || !strings.Contains(string(js), "data-vk-st") || !strings.Contains(string(js), "dataset.shown") {
		t.Fatalf("the module: %v\n%s", err, js)
	}
	os.WriteFile(filepath.Join(dir, "templates/components/ui/dialog.vuka.html"), []byte("<div>{children}</div>\n"), 0o644)
	out.Reset()
	if err := islandsCmd([]string{"-templates", "templates"}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".vuka/islands/c/*.js")); len(left) != 0 {
		t.Fatalf("a module no more built stays: %v", left)
	}
}
