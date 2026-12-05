package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIRCmdTitles: vuka ir -text compiles title templates, -head a
// document's head, -layout a root layout's <body>, and a layout reads
// the page's title and crumbs as a Go layout does.
func TestIRCmdTitles(t *testing.T) {
	run := func(args ...string) (string, error) {
		var out strings.Builder
		err := irCmd(append([]string{"-compact"}, args...), &out)
		return out.String(), err
	}
	got, err := run("-text", "Room {room} {{x}}", "-text", "{user.name}", "-text", "Rooms")
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"cat":[{"lit":"Room "},{"p":["room"]},{"lit":" {x}"}]},{"p":["user","name"]},{"lit":"Rooms"}]` + "\n"; got != want {
		t.Errorf("-text: got %s want %s", got, want)
	}
	for tmpl, msg := range map[string]string{
		"Room {len(x)}": "a hole of a title is a state path",
		"Room {room":    "a { with no }",
		"Room }":        "a } closing no hole",
	} {
		if _, err := run("-text", tmpl); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("-text %q: %v, want %q", tmpl, err, msg)
		}
	}

	dir := t.TempDir()
	write := func(name, src string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(src), 0o644)
		return p
	}
	head := write("head.vuka.html", `<meta name="theme-color" content="#123" /><link rel="icon" href="/favicon.ico" />`+"\n")
	if got, err = run("-head", head); err != nil || got != `{"head":{"s":["<meta name=\"theme-color\" content=\"#123\"><link rel=\"icon\" href=\"/favicon.ico\">"],"d":[]}}`+"\n" {
		t.Errorf("-head: %s %v", got, err)
	}

	root := write("root.vuka.html", `<html lang="sw">
<head><link rel="stylesheet" href="/site.css" /></head>
<body><div class="site"><h1>{ui.PageTitle(ctx)}</h1><ol>
for _, c := range ui.PageCrumbs(ctx) {
  <li><a href={c.Href}>{c.Label}</a></li>
}
</ol><main>{children}</main></div></body>
</html>
`)
	if got, err = run("-head", root); err != nil || got != `{"head":{"s":["<link rel=\"stylesheet\" href=\"/site.css\">"],"d":[]},"lang":"sw"}`+"\n" {
		t.Errorf("-head of a root layout: %s %v", got, err)
	}
	got, err = run("-layout", root)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"s":["<div class=\"site\"><h1>"`, `{"t":"v","p":["$page","title"],"esc":"text"}`, `"over":["$page","crumbs"],"as":"c"`, `{"t":"slot"}`} {
		if !strings.Contains(stripAt(got), want) {
			t.Errorf("-layout of a root layout: %s lacks %s", got, want)
		}
	}
	if strings.Contains(got, "<html") || strings.Contains(got, "<body") || strings.Contains(got, "stylesheet") {
		t.Errorf("-layout of a root layout writes the document: %s", got)
	}

	for src, msg := range map[string]string{
		`<title>x</title>`:                                  "the engine writes the page's title",
		`<meta name="x" content={x} />`:                     "the head is markup alone",
		`<html lang="sw" class="dark"><head></head></html>`: "the attribute class of a root layout's <html>",
	} {
		if _, err := run("-head", write("bad.vuka.html", src+"\n")); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("-head %s: %v, want %q", src, err, msg)
		}
	}
	if _, err := run("-layout", write("nobody.vuka.html", "<html><head></head></html>\n")); err == nil || !strings.Contains(err.Error(), "no <body>") {
		t.Errorf("a root layout without a body: %v", err)
	}
	// a component reads its params, never the page's title
	os.MkdirAll(filepath.Join(dir, "components"), 0o755)
	card := write("components/card.vuka.html", "<h2>{ui.PageTitle(ctx)}</h2>\n")
	if _, err := run(card); err == nil || !strings.Contains(err.Error(), "can't be read in a host build's component") {
		t.Errorf("a component reading the page's title: %v", err)
	}
	if _, err := run("-text", "x", head); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("-text with a file: %v", err)
	}
}
