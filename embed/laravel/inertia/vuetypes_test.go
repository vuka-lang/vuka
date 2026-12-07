package vukainertia_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Vuka.vue is type-checked the way an app's types:check does, against the
// Inertia client's own types: a call the installed Inertia doesn't take is
// an error in the app that vuka:install wrote the component into.
func TestVukaVueTypeChecks(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	vite, err := filepath.Abs(filepath.Join("..", "..", "..", "cmd", "vuka", "testdata", "node", "vite", "node_modules", ".bin", "vite"))
	if os.Getenv("VUKA_TEST_VITE") != "" {
		vite = os.Getenv("VUKA_TEST_VITE")
	} else if _, err := os.Stat(vite); err != nil {
		t.Skip("no Vite: set VUKA_TEST_VITE or npm ci in cmd/vuka/testdata/node/vite")
	}
	modules := filepath.Dir(filepath.Dir(vite))
	vuetsc := filepath.Join(modules, ".bin", "vue-tsc")
	if _, err := os.Stat(vuetsc); err != nil {
		t.Skip("no vue-tsc in the Vite install")
	}
	component, err := os.ReadFile(filepath.Join("..", "vue", "Vuka.vue"))
	if err != nil {
		t.Fatal(err)
	}

	check := func(t *testing.T, source string) (string, error) {
		dir := t.TempDir()
		if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{
			"package.json": `{"private": true, "type": "module"}`,
			"tsconfig.json": `{"compilerOptions": {"strict": true, "target": "ESNext", "module": "ESNext", "moduleResolution": "bundler",
				"noEmit": true, "skipLibCheck": true, "types": [], "lib": ["ESNext", "DOM"]}, "include": ["src/**/*.vue"]}`,
			"src/Vuka.vue": source,
		}
		for name, content := range files {
			path := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(vuetsc, "--noEmit", "-p", "tsconfig.json")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	t.Run("the component", func(t *testing.T) {
		if out, err := check(t, string(component)); err != nil {
			t.Fatalf("vue-tsc: %v\n%s", err, out)
		}
	})

	// the check sees Inertia's types: a reload that keeps the scroll, which
	// Inertia 3's ReloadOptions doesn't take, fails
	t.Run("a reload option Inertia doesn't take", func(t *testing.T) {
		bad := strings.Replace(string(component), "router.reload();", "router.reload({ preserveScroll: true });", 1)
		if bad == string(component) {
			t.Fatal("Vuka.vue has no router.reload() to vary")
		}
		out, err := check(t, bad)
		if err == nil || !strings.Contains(out, "preserveScroll") {
			t.Fatalf("a reload option Inertia doesn't take passed: %v\n%s", err, out)
		}
	})
}
