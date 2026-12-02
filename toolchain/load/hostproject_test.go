package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A host project's vuka.toml (no go.mod above it) holds the app's own
// tables and a top-level dotenv beside vuka's: the commands read their
// tables and skip the rest, its multi-line values among them. The tables
// they read stay strict. In a Go module the same file is refused, as before.
func TestHostProjectConfig(t *testing.T) {
	src := "#:schema https://vuka-lang.github.io/vuka.toml.schema.json\ndotenv = [\".env\"]\n\n[server]\naddr = \"127.0.0.1:8000\"\n\n[pay]\nhosts = [\n  \"a\",\n  \"b\",\n]\n\n[compile]\nimplicit_ctx = false\n"
	host := t.TempDir()
	file := filepath.Join(host, ConfigFile)
	os.WriteFile(file, []byte(src), 0o644)
	if !HostProject(file) {
		t.Fatalf("%s: not a host project", file)
	}
	pages := filepath.Join(host, "pages")
	os.MkdirAll(pages, 0o755)
	if c, err := LoadCompile(pages); err != nil || !c.NoImplicitCtx {
		t.Fatalf("host project: %+v %v", c, err)
	}
	os.WriteFile(file, []byte(src+"[compile]\nimplicit = true\n"), 0o644)
	if _, err := LoadCompile(pages); err == nil || !strings.Contains(err.Error(), "vuka.toml:16: unknown key implicit in [compile]") {
		t.Fatalf("a typo in a table vuka reads: %v", err)
	}

	mod := t.TempDir()
	os.WriteFile(filepath.Join(mod, "go.mod"), []byte("module example.com/app\n"), 0o644)
	os.WriteFile(filepath.Join(mod, ConfigFile), []byte(src), 0o644)
	if HostProject(filepath.Join(mod, ConfigFile)) {
		t.Fatal("a Go module's file is a host project's")
	}
	if _, err := LoadCompile(mod); err == nil || !strings.Contains(err.Error(), "dotenv is outside a table") {
		t.Fatalf("Go module: %v", err)
	}
}
