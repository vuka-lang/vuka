package vukalaravel

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// viteApp is a project with the islands plugin at vite/vuka-islands.mjs, a
// Vue island, and the e2e Vite install's node_modules linked in.
func viteApp(t *testing.T) (dir, vite string) {
	t.Helper()
	needNode(t)
	vite = testVite(t)
	dir = t.TempDir()
	modules := filepath.Dir(filepath.Dir(vite))
	if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "package.json"), `{"private": true, "type": "module"}`)
	writeFile(t, filepath.Join(dir, "vite", "vuka-islands.mjs"), string(islandsPlugin))
	writeFile(t, filepath.Join(dir, "resources", "js", "islands", "Counter.vue"), `<script setup lang="ts">
defineProps<{ count: number }>()
</script>
<template><button>{{ count }}</button></template>
<style>button { color: teal }</style>
`)
	writeFile(t, filepath.Join(dir, "index.html"), `<script type="module" src="/main.js"></script>`)
	writeFile(t, filepath.Join(dir, "main.js"), "console.log('app')\n")
	return dir, vite
}

func readManifest(t *testing.T, file string) map[string]map[string]any {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Islands   map[string]map[string]any `json:"islands"`
		IslandCSS []string                  `json:"islandCSS"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m.Islands
}

// A separate islands build compiles a .vue island: its mount wraps the
// component in an app whose props update in place.
func TestIslandsPluginBuildsVue(t *testing.T) {
	dir, vite := viteApp(t)
	writeFile(t, filepath.Join(dir, "vite.islands.config.mjs"), `import vue from '@vitejs/plugin-vue'
import vukaIslands from './vite/vuka-islands.mjs'
export default { logLevel: 'warn', plugins: [vue(), vukaIslands({ out: 'out' })] }
`)
	cmd := exec.Command(vite, "build", "-c", "vite.islands.config.mjs")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("vite build: %v\n%s", err, out)
	}
	islands := readManifest(t, filepath.Join(dir, "out", "manifest.json"))
	module, _ := islands["Counter"]["module"].(string)
	if module == "" || strings.Contains(module, "/") {
		t.Fatalf("Counter's module %q, want a file name under i/", module)
	}
	js, err := os.ReadFile(filepath.Join(dir, "out", "i", module))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "mount") || strings.Contains(string(js), "react") {
		t.Fatalf("the island's chunk %s:\n%s", module, js)
	}
}

// vukaIslands() in the app's own config: its build writes the islands to
// <outDir>/vuka, the layout IslandsFS embeds.
func TestIslandsPluginInTheMainBuild(t *testing.T) {
	dir, vite := viteApp(t)
	writeFile(t, filepath.Join(dir, "vite.config.mjs"), `import vue from '@vitejs/plugin-vue'
import vukaIslands from './vite/vuka-islands.mjs'
export default { logLevel: 'warn', build: { outDir: 'public/build' }, plugins: [vue(), vukaIslands()] }
`)
	cmd := exec.Command(vite, "build")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("vite build: %v\n%s", err, out)
	}
	islands := readManifest(t, filepath.Join(dir, "public", "build", "vuka", "manifest.json"))
	module, _ := islands["Counter"]["module"].(string)
	if module == "" {
		t.Fatalf("islands %v, want Counter", islands)
	}
	if _, err := os.Stat(filepath.Join(dir, "public", "build", "vuka", "i", module)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "public", "build", "index.html")); err != nil {
		t.Fatalf("the app's own build is gone: %v", err)
	}
}

// devScript serves the app with the plugin, as `vite` does, and reports the
// hot manifest, an island's module over HTTP, and the manifest after close.
const devScript = `
import { createServer } from 'vite'
import { existsSync, readFileSync } from 'node:fs'
const server = await createServer({ configFile: './vite.config.mjs', server: { port: 0, host: 'localhost' }, logLevel: 'silent' })
await server.listen()
const hot = 'storage/vuka-islands/manifest.json'
const manifest = JSON.parse(readFileSync(hot, 'utf8'))
const url = manifest.islands.Counter.module
const res = await fetch(url)
const body = await res.text()
await server.close()
console.log(JSON.stringify({ pid: process.pid, manifest, status: res.status, type: res.headers.get('content-type'), body, left: existsSync(hot) }))
`

func TestIslandsPluginServesIslandsInDev(t *testing.T) {
	dir, _ := viteApp(t)
	writeFile(t, filepath.Join(dir, "vite.config.mjs"), `import vue from '@vitejs/plugin-vue'
import vukaIslands from './vite/vuka-islands.mjs'
export default { plugins: [vue(), vukaIslands()] }
`)
	writeFile(t, filepath.Join(dir, "dev.mjs"), devScript)
	cmd := exec.Command("node", "dev.mjs")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var r struct {
		PID      int `json:"pid"`
		Manifest struct {
			Dev struct {
				PID    int    `json:"pid"`
				Origin string `json:"origin"`
			} `json:"dev"`
			Islands map[string]map[string]string `json:"islands"`
		} `json:"manifest"`
		Status int    `json:"status"`
		Type   string `json:"type"`
		Body   string `json:"body"`
		Left   bool   `json:"left"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	module := r.Manifest.Islands["Counter"]["module"]
	if !strings.HasPrefix(module, "http://localhost:") || !strings.HasSuffix(module, "/@id/__x00__vuka-island:Counter") {
		t.Fatalf("Counter's module %q, want the dev server's URL", module)
	}
	if dev := r.Manifest.Dev; dev.PID != r.PID || !strings.HasPrefix(dev.Origin, "http://localhost:") || !strings.HasPrefix(module, dev.Origin) {
		t.Fatalf("the manifest's dev server: %+v, want pid %d and the origin of %s", dev, r.PID, module)
	}
	if r.Status != 200 || !strings.Contains(r.Type, "javascript") {
		t.Fatalf("the island over HTTP: %d %s", r.Status, r.Type)
	}
	for _, want := range []string{"/@vite/client", "createApp", "Counter.vue", "export function mount"} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("the island's module lacks %q:\n%s", want, r.Body)
		}
	}
	if r.Left {
		t.Fatal("the hot manifest outlived the dev server")
	}
}
