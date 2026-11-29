package main

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestClientCoherence: a client component's program, run by the browser's
// runtime, renders what its Go render renders, for generated props and
// states (client-components.md §5): testdata/clientcoherence renders each
// case, clientcoherence.js brings the first case's page to each other's in
// live.js and compares.
func TestClientCoherence(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		needs(t, "no node")
	}
	repo, _ := filepath.Abs("../..")
	web := os.Getenv("VUKA_WEB")
	if web == "" {
		web = filepath.Join(filepath.Dir(repo), "vuka-web")
	}
	if !hasWebFunc(web, "serveProgram") {
		needs(t, "github.com/vuka-lang/web/v2 at %s has no client components; set VUKA_WEB (and VUKA_UI)", web)
	}
	files := map[string]string{}
	fsys := os.DirFS("testdata/clientcoherence")
	fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(fsys, p)
			files[p] = string(b)
		}
		return nil
	})
	script, _ := filepath.Abs("testdata/clientcoherence.js")
	root := localModule(t, web, files)
	t.Chdir(root)
	app := filepath.Join(t.TempDir(), "cases")
	var stderr bytes.Buffer
	if err := runGo("build", []string{"-o", app, "."}, io.Discard, &stderr); err != nil {
		t.Fatalf("vuka build: %v\n%s", err, stderr.Bytes())
	}
	var errb bytes.Buffer
	cmd := exec.Command(app)
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("cases: %v\n%s", err, errb.Bytes())
	}
	cases := filepath.Join(t.TempDir(), "cases.json")
	os.WriteFile(cases, out, 0o644)
	res, err := exec.Command(node, script, filepath.Join(web, "live.js"), filepath.Join(web, "testdata", "livejs", "dom.js"), cases).CombinedOutput()
	if err != nil {
		t.Fatalf("%s", res)
	}
	t.Logf("%s", strings.TrimSpace(string(res)))
}
