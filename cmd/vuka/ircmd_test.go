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
	if err == nil || !strings.Contains(err.Error(), "card.vuka.html:2:3: <Badge> names no component of the host build") {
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

// TestIRCmdComponents: a page's component tags resolve against the nearest
// components directory; a component's file prints its declaration, and no
// file every component's.
func TestIRCmdComponents(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "components"), 0o755)
	os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	card := filepath.Join(dir, "components", "card.vuka.html")
	os.WriteFile(card, []byte("<div>{title}{children}</div>\n"), 0o644)
	page := filepath.Join(dir, "pages", "index.vuka.html")
	os.WriteFile(page, []byte("<components.Card title={t}>hi</components.Card>\n"), 0o644)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-compact", page}, `{"s":["",""],"d":[{"t":"call","component":"components.Card","args":{"title":{"p":["t"]}},"children":{"s":["hi"],"d":[]}}]}`},
		{[]string{"-compact", card}, `{"name":"components.Card","params":[{"name":"title","kind":"any"}],"children":true,"ir":{"s":["<div>","","</div>"],"d":[{"t":"v","p":["title"],"esc":"text"},{"t":"children"}]}}`},
		{[]string{"-compact", "-components", filepath.Join(dir, "components")}, `[{"name":"components.Card","params":[{"name":"title","kind":"any"}],"children":true,"ir":{"s":["<div>","","</div>"],"d":[{"t":"v","p":["title"],"esc":"text"},{"t":"children"}]}}]`},
	} {
		var out strings.Builder
		if err := irCmd(c.args, &out); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if out.String() != c.want+"\n" {
			t.Errorf("%v: got %s want %s", c.args, out.String(), c.want)
		}
	}
	os.WriteFile(page, []byte("<components.Card titel={t}/>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{page}, &out); err == nil || !strings.Contains(err.Error(), "did you mean title?") {
		t.Errorf("got %v", err)
	}
}

// TestIRCmdSignals: -signals names the page's signals, which its markup
// reads in bindings and writes in on… attributes; a layout or a component
// has none, and a name is a field's, once.
func TestIRCmdSignals(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "panel.vuka.html")
	os.WriteFile(page, []byte("<button onClick={open = !open}>menu</button>\n<nav hidden={!open}>…</nav>\n"), 0o644)
	var out strings.Builder
	if err := irCmd([]string{"-compact", "-signals", "open, tab", page}, &out); err != nil {
		t.Fatal(err)
	}
	want := `{"s":["<button",">menu</button><nav",">…</nav>"],"d":[{"t":"js","on":"click","ops":[["state_toggle",{"sig":["open"]}]]},{"t":"battr","name":"hidden","x":{"op":"!","args":[{"sig":["open"]}]}}]}` + "\n"
	if out.String() != want {
		t.Errorf("got %s want %s", out.String(), want)
	}
	if err := irCmd([]string{page}, &out); err == nil || !strings.Contains(err.Error(), "isn't a signal") {
		t.Errorf("without -signals: got %v", err)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-signals", "open", "-layout", page}, "a layout or a component has none"},
		{[]string{"-signals", "open,open", page}, "open twice"},
		{[]string{"-signals", "a-b", page}, `"a-b" isn't a field's name`},
	} {
		if err := irCmd(c.args, &out); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: got %v, want %q", c.args, err, c.want)
		}
	}
}
