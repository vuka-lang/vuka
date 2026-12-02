package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIRCmd: vuka ir prints a template's IR, and a construct outside it as
// the error naming it.
func TestIRCmd(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "counter.vuka.html")
	os.WriteFile(ok, []byte("<p>{count}</p>\n<button onClick={Add(1)}>+1</button>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{"-compact", ok}, &out); err != nil {
		t.Fatal(err)
	}
	want := `{"s":["<p>","</p><button",">+1</button>"],"d":[{"t":"v","p":["count"],"esc":"text"},{"t":"send","event":"Add","on":"click","args":[{"lit":1}]}]}` + "\n"
	if out.String() != want {
		t.Errorf("got %s want %s", out.String(), want)
	}
	bad := filepath.Join(dir, "card.vuka.html")
	os.WriteFile(bad, []byte("<div>\n  <Badge/>\n</div>\n"), 0o644)
	err := irCmd([]string{bad}, &out)
	if err == nil || !strings.Contains(err.Error(), "card.vuka.html:2:3: a component tag, <Badge>,") {
		t.Errorf("got %v", err)
	}
	shell := filepath.Join(dir, "shell.vuka.html")
	os.WriteFile(shell, []byte(`<div class="shell"><header>{title}</header><main>{children}</main></div>`+"\n"), 0o644)
	out.Reset()
	if err := irCmd([]string{"-compact", "-layout", shell}, &out); err != nil {
		t.Fatal(err)
	}
	want = `{"s":["<div class=\"shell\"><header>","</header><main>","</main></div>"],"d":[{"t":"v","p":["title"],"esc":"text"},{"t":"slot"}]}` + "\n"
	if out.String() != want {
		t.Errorf("layout: got %s want %s", out.String(), want)
	}
	if err := irCmd([]string{"x.vuka"}, &out); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("got %v", err)
	}
}
