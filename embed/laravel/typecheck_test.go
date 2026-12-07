package vukalaravel

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// typeCheck runs tsc --noEmit over a vite.config.ts importing the plugin, as
// vue-tsc does in an app's types:check. It needs the typescript and vite of
// the Vite test project (VUKA_TEST_VITE names its .bin/vite, as the first
// paint tests do).
func typeCheck(t *testing.T, withTypes bool) (string, error) {
	t.Helper()
	node := needNode(t)
	vite, err := filepath.Abs(filepath.Join("..", "..", "cmd", "vuka", "testdata", "node", "vite", "node_modules", ".bin", "vite"))
	if env := os.Getenv("VUKA_TEST_VITE"); env != "" {
		vite = env
	} else if err != nil {
		t.Fatal(err)
	}
	modules := filepath.Dir(filepath.Dir(vite))
	tsc := filepath.Join(modules, "typescript", "bin", "tsc")
	if _, err := os.Stat(tsc); err != nil {
		t.Skip("no TypeScript: set VUKA_TEST_VITE or npm ci in cmd/vuka/testdata/node/vite")
	}
	dir := t.TempDir()
	if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"vite/vuka-islands.mjs": islandsPlugin,
		"package.json":          []byte(`{"private": true, "type": "module"}`),
		"tsconfig.json":         []byte(`{"compilerOptions": {"target": "ES2022", "module": "ESNext", "moduleResolution": "bundler", "strict": true, "noEmit": true, "skipLibCheck": true, "types": []}, "include": ["vite.config.ts"]}`),
		"vite.config.ts": []byte(`import { defineConfig } from 'vite'
import vukaIslands from './vite/vuka-islands.mjs'

export default defineConfig({
  plugins: [
    vukaIslands({ dir: 'resources/js/islands', dist: 'vuka', hot: 'storage/vuka-islands', plugins: [{ name: "extra" }, null, false] }),
    vukaIslands({ dir: 'resources/js/islands', out: 'storage/vuka-islands' }),
    vukaIslands(),
  ],
})
`),
	}
	if withTypes {
		files["vite/vuka-islands.d.mts"] = islandsTypes
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(node, tsc, "--noEmit", "-p", "tsconfig.json")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The plugin's types are what a Vite config in TypeScript checks against:
// every option the plugin reads, and a Vite plugin back.
func TestInstalledPluginTypeChecks(t *testing.T) {
	if out, err := typeCheck(t, true); err != nil {
		t.Fatalf("tsc: %v\n%s", err, out)
	}
}

// Without the declaration file the same config fails as an app's does.
func TestPluginWithoutTypesFailsTheCheck(t *testing.T) {
	out, err := typeCheck(t, false)
	if err == nil || !strings.Contains(out, "TS7016") {
		t.Fatalf("want TS7016 without the types, got %v\n%s", err, out)
	}
}
