package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// vuka ir compiles a host template's <ui.…> tags against the ui kit this
// command links, and -kit prints the kit's schema.
func TestIRKit(t *testing.T) {
	var out bytes.Buffer
	if err := irCmd([]string{"-kit"}, &out); err != nil || !strings.Contains(out.String(), `"name": "ui.Button"`) {
		t.Fatalf("vuka ir -kit: %v\n%.200s", err, out.String())
	}
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.vuka.html")
	os.WriteFile(ok, []byte(`<main><ui.Button variant={ui.Primary} on={save}>Save</ui.Button></main>`), 0o644)
	out.Reset()
	if err := irCmd([]string{"-compact", ok}, &out); err != nil || !strings.Contains(out.String(), `{"t":"kit","component":"ui.Button","props":{"on":{"event":"save"},"variant":{"lit":"primary"}}`) {
		t.Fatalf("vuka ir: %v\n%s", err, out.String())
	}
	bad := filepath.Join(dir, "bad.vuka.html")
	os.WriteFile(bad, []byte(`<main><ui.Button varient="primary">x</ui.Button></main>`), 0o644)
	if err := irCmd([]string{bad}, &out); err == nil || !strings.Contains(err.Error(), "has no prop varient; did you mean variant?") {
		t.Fatalf("vuka ir of a bad prop: %v", err)
	}
}
