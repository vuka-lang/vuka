package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

func TestFmt(t *testing.T) {
	const messy = "package main\n\nfunc main( ) {\n\tx:=f()?\n\t_ = <p   a=\"b\">hi</p >\n}\n"
	const tidy = "package main\n\nfunc main() {\n\tx := f()?\n\t_ = <p a=\"b\">hi</p>\n}\n"
	dir := t.TempDir()
	files := map[string]string{
		"main.vuka":                 messy,
		"ok.vuka":                   tidy,
		"sub/more.vuka":             messy,
		"sub/skip.go":               "package  sub\n",
		".hidden/x.vuka":            messy,
		"node_modules/m/x.vuka":     messy,
		"vendor/v/x.vuka":           messy,
		"build/main.vuka":           messy,
		"build/" + load.Marker:      "",
		"notbuild/build/other.vuka": messy,
	}
	for name, src := range files {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(src), 0o644)
	}
	chdir(t, dir)

	var out, errs bytes.Buffer
	if err := vukaFmt([]string{"-l"}, &out, &errs); err != nil {
		t.Fatal(err, errs.String())
	}
	want := []string{"main.vuka", filepath.Join("notbuild", "build", "other.vuka"), filepath.Join("sub", "more.vuka")}
	if got := strings.Fields(out.String()); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("-l listed %q, want %q", got, want)
	}

	out.Reset()
	if err := vukaFmt([]string{"main.vuka"}, &out, &errs); err != nil || out.String() != tidy {
		t.Errorf("printed %q (%v)", out.String(), err)
	}
	if src, _ := os.ReadFile("main.vuka"); string(src) != messy {
		t.Error("printing changed the file")
	}

	out.Reset()
	if err := vukaFmt([]string{"-d", "main.vuka"}, &out, &errs); err != nil || !strings.Contains(out.String(), "+\tx := f()?") {
		t.Errorf("-d printed %q (%v)", out.String(), err)
	}

	out.Reset()
	if err := vukaFmt([]string{"-w", "."}, &out, &errs); err != nil {
		t.Fatal(err, errs.String())
	}
	for _, name := range []string{"main.vuka", "sub/more.vuka", "notbuild/build/other.vuka"} {
		if src, _ := os.ReadFile(name); string(src) != tidy {
			t.Errorf("%s not written: %q", name, src)
		}
	}
	for _, name := range []string{".hidden/x.vuka", "node_modules/m/x.vuka", "vendor/v/x.vuka", "build/main.vuka"} {
		if src, _ := os.ReadFile(name); string(src) != messy {
			t.Errorf("%s was formatted", name)
		}
	}
	out.Reset()
	if vukaFmt([]string{"-l"}, &out, &errs); out.Len() != 0 {
		t.Errorf("-l after -w listed %q", out.String())
	}

	os.WriteFile("bad.vuka", []byte("package main\n\nfunc main() {\n\t_ = <p>\n}\n"), 0o644)
	errs.Reset()
	if err := vukaFmt([]string{"bad.vuka"}, &out, &errs); err == nil || !strings.Contains(errs.String(), "bad.vuka:5:1: unexpected }") {
		t.Errorf("bad file: %v %q", err, errs.String())
	}
}

func TestFmtTemplate(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "layouts"), 0o755)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "vuka.toml"), []byte("[fmt]\nwidth = 40\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "layouts", "nav.go"), []byte("package layouts\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "layouts", "nav.vuka.html"), []byte("// Nav is the menu.\ntype Nav struct{ Items []string }\n<nav>\nfor _, i := range Items {\n<a href={i} class=\"link link-muted underline\">{i}</a>\n}\n</nav>"), 0o644)
	chdir(t, dir)
	var out, errs bytes.Buffer
	if err := vukaFmt([]string{"-check", "."}, &out, &errs); err == nil || out.String() != filepath.Join("layouts", "nav.vuka.html")+"\n" {
		t.Fatalf("-check: %v %q", err, out.String())
	}
	if err := vukaFmt([]string{"-w", "-rewrite", "."}, &out, &errs); err != nil {
		t.Fatal(err, errs.String())
	}
	want := "<script lang=\"go\">\npackage layouts\n\n// Nav is the menu.\ntype Nav struct{ Items []string }\n</script>\n\n<nav>\n  for _, i := range Items {\n    <a\n      href={i}\n      class=\"link link-muted underline\"\n    >{i}</a>\n  }\n</nav>\n"
	if src, _ := os.ReadFile(filepath.Join("layouts", "nav.vuka.html")); string(src) != want {
		t.Errorf("got\n%s\nwant\n%s", src, want)
	}
	out.Reset()
	if err := vukaFmt([]string{"-check", "."}, &out, &errs); err != nil || out.Len() != 0 {
		t.Errorf("-check after -w: %v %q", err, out.String())
	}
}

// TestFmtHostPage: vuka fmt formats a host page's block with the
// language's formatter on PATH and its markup as always; the editor's
// formatting (formatTemplateFile) leaves the block to the editor.
func TestFmtHostPage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for ruff")
	}
	dir, bin := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n"), 0o644)
	os.WriteFile(filepath.Join(bin, "ruff"), []byte("#!/bin/sh\nexec /usr/bin/sed -e 's/ *= */ = /g'\n"), 0o755)
	t.Setenv("PATH", bin)
	page := filepath.Join(dir, "index.vuka.html")
	src := "<script lang=\"python\">\nclass A:\n    x=1\n</script>\n<main><p/>\n</main>\n"
	os.WriteFile(page, []byte(src), 0o644)
	if out, err := formatTemplateFile(page, []byte(src), false); err != nil || !strings.Contains(string(out), "    x=1\n") {
		t.Errorf("the editor's formatting changed the block (%v):\n%s", err, out)
	}
	chdir(t, dir)
	var out, errs bytes.Buffer
	if err := vukaFmt([]string{"-w", "."}, &out, &errs); err != nil {
		t.Fatal(err, errs.String())
	}
	want := "<script lang=\"python\">\nclass A:\n    x = 1\n</script>\n<main><p />\n</main>\n"
	if got, _ := os.ReadFile(page); string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if err := vukaFmt([]string{"-check", "."}, &out, &errs); err != nil || out.Len() != 0 || errs.Len() != 0 {
		t.Errorf("-check after -w: %v %q %q", err, out.String(), errs.String())
	}
}

// TestFmtRuntimeMarkup: a host app's runtime markup (markup alone in a
// directory with no Go, which the embed package compiles at run time) is
// formatted as markup and never given a package clause, under every mode;
// a template beside Go still gets its package as before.
func TestFmtRuntimeMarkup(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\nrequire github.com/vuka-lang/vuka/embed/v2 v2.28.3\n"), 0o644)
	writeFile(t, filepath.Join(dir, "pages", "counter.go"), lspEmbedApp["pages/counter.go"])
	page := filepath.Join(dir, "resources", "pages", "counter.vuka.html")
	src := lspEmbedApp["resources/pages/counter.vuka.html"]
	writeFile(t, page, src)
	messy := filepath.Join(dir, "resources", "pages", "messy.vuka.html")
	writeFile(t, messy, "<main><p>{Count}</p>\n</main>")
	chdir(t, dir)
	var out, errs bytes.Buffer
	if err := vukaFmt([]string{"resources/pages/counter.vuka.html"}, &out, &errs); err != nil || strings.Contains(out.String(), "package") || out.String() != src {
		t.Errorf("vuka fmt (%v %s):\n%s", err, errs.String(), out.String())
	}
	out.Reset()
	if err := vukaFmt([]string{"-d", "resources/pages"}, &out, &errs); err != nil || strings.Contains(out.String(), "package") {
		t.Errorf("vuka fmt -d (%v):\n%s", err, out.String())
	}
	out.Reset()
	if err := vukaFmt([]string{"-l", "resources/pages"}, &out, &errs); err != nil || out.String() != filepath.Join("resources", "pages", "messy.vuka.html")+"\n" {
		t.Errorf("vuka fmt -l (%v): %q", err, out.String())
	}
	for _, args := range [][]string{{"-w", "resources/pages"}, {"-w", "-rewrite", "resources/pages"}} {
		if err := vukaFmt(args, &out, &errs); err != nil {
			t.Fatal(args, err, errs.String())
		}
		for _, f := range []string{page, messy} {
			if got, _ := os.ReadFile(f); strings.Contains(string(got), "package") || strings.Contains(string(got), "<script") {
				t.Errorf("vuka fmt %v: %s:\n%s", args, f, got)
			}
		}
	}
	if got, _ := os.ReadFile(page); string(got) != src {
		t.Errorf("vuka fmt -w changed the formatted page:\n%s", got)
	}
	if got, _ := os.ReadFile(messy); string(got) != "<main><p>{Count}</p>\n</main>\n" {
		t.Errorf("vuka fmt -w: messy.vuka.html:\n%s", got)
	}
	// beside Go: a template still takes its directory's package
	beside := filepath.Join(dir, "pages", "about.vuka.html")
	writeFile(t, beside, "<p>about</p>\n")
	if got, err := formatTemplateFile(beside, []byte("<p>about</p>\n"), false); err != nil || !strings.HasPrefix(string(got), "package pages\n") {
		t.Errorf("a template beside Go (%v):\n%s", err, got)
	}
}
