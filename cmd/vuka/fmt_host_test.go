package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A host project — a Python app's pages, no go.mod — is laid out by its
// own vuka.toml's [fmt], the file also holding the app's tables and
// runtime settings, which vuka fmt leaves to the host engine.
func TestFmtHostProject(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	os.WriteFile(filepath.Join(dir, "app.py"), []byte("import vuka\n\nvuka.run()\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "vuka.toml"), []byte("dotenv = [\".env\"]\n\n[fmt]\nwidth = 40\n\n[server]\naddr = \"127.0.0.1:8000\"\n\n[pay]\nhosts = [\n  \"a\",\n]\n"), 0o644)
	page := filepath.Join("pages", "index.vuka.html")
	os.WriteFile(filepath.Join(dir, page), []byte("<script lang=\"python\">\nimport vuka\n</script>\n\n<nav>\n<a href=\"/\" class=\"link link-muted underline\">home</a>\n</nav>\n"), 0o644)
	chdir(t, dir)
	var out, errs bytes.Buffer
	if err := vukaFmt([]string{"-w", "."}, &out, &errs); err != nil {
		t.Fatal(err, errs.String())
	}
	want := "<script lang=\"python\">\nimport vuka\n</script>\n\n<nav>\n  <a\n    href=\"/\"\n    class=\"link link-muted underline\"\n  >home</a>\n</nav>\n"
	if src, _ := os.ReadFile(page); string(src) != want {
		t.Errorf("got\n%s\nwant\n%s", src, want)
	}
	// a typo in [fmt] is still an error, with its line
	os.WriteFile(filepath.Join(dir, "vuka.toml"), []byte("[server]\naddr = \":8000\"\n[fmt]\nwidht = 40\n"), 0o644)
	errs.Reset()
	if err := vukaFmt([]string{"-l", "."}, &out, &errs); err == nil || !strings.Contains(errs.String(), "vuka.toml:4: unknown key widht in [fmt]") {
		t.Errorf("typo: %v %q", err, errs.String())
	}
}
