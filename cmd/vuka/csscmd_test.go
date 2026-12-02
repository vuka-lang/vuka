package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCSSSheet(t *testing.T) {
	root := tempModule(t, map[string]string{"styles/app.css": "p{}"})
	if got, err := cssSheet(root, ""); err != nil || got != filepath.Join(root, "styles", "app.css") {
		t.Fatalf("styles/app.css: %q, %v", got, err)
	}
	writeFile(t, filepath.Join(root, "app.css"), "p{}")
	if got, err := cssSheet(root, ""); err != nil || got != filepath.Join(root, "app.css") {
		t.Fatalf("app.css first: %q, %v", got, err)
	}
	if _, err := cssSheet(root, "site.css"); err == nil {
		t.Fatal("a missing stylesheet named: no error")
	}
	if _, err := cssSheet(t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "no stylesheet") {
		t.Fatalf("none: %v", err)
	}
}

func TestCSSEntry(t *testing.T) {
	root := filepath.FromSlash("/p")
	got := cssEntry(root, filepath.Join(root, "app.css"), filepath.Join(root, "build", "app.css"),
		[]string{"pages/**/*.vuka.html", filepath.FromSlash("/lib/x.py")}, []string{".venv"})
	for _, want := range []string{
		`@import "/p/app.css";`,
		`@source "/p/pages/**/*.vuka.html";`,
		`@source "/lib/x.py";`,
		`@source not "/p/.venv";`,
		`@source not "/p/build/app.css";`,
	} {
		if !strings.Contains(filepath.ToSlash(got), want) {
			t.Errorf("entry lacks %s:\n%s", want, got)
		}
	}
}

// A stylesheet without Tailwind is copied as it is, needing no Tailwind CLI.
func TestCSSPlain(t *testing.T) {
	root := tempModule(t, map[string]string{"app.css": "p { color: red }\n"})
	t.Chdir(root)
	out := filepath.Join(root, "build", "app.css")
	if err := cssCmd([]string{"-o", "build/app.css"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "p { color: red }\n" {
		t.Fatalf("output %q", b)
	}
	if err := cssCmd(nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".vuka", "tailwind", "app.css")); err != nil {
		t.Fatalf("default output: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".vuka", ".gitignore")); string(b) != "*\n" {
		t.Fatalf("output in .vuka, not git-ignored: %q", b)
	}
	if err := cssCmd([]string{"-watch", "-minify"}, io.Discard); err == nil {
		t.Fatal("-watch with -minify: no error")
	}
}

func TestCSSCopyWatch(t *testing.T) {
	dir := t.TempDir()
	sheet, out := filepath.Join(dir, "app.css"), filepath.Join(dir, "out.css")
	writeFile(t, sheet, "a{}")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- copyCSS(ctx, sheet, out, true) }()
	waitFor(t, fileIs(out, "a{}"))
	writeFile(t, sheet, "b{ }")
	waitFor(t, fileIs(out, "b{ }"))
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func fileIs(path, want string) func() bool {
	return func() bool { b, err := os.ReadFile(path); return err == nil && string(b) == want }
}

// With Tailwind, the classes the sources use are built and those of a
// folder left out aren't.
func TestCSSTailwind(t *testing.T) {
	root := tempModule(t, map[string]string{
		"app.css":                  "@import \"tailwindcss\";\n",
		"pages/index.vuka.html":    `<p class="text-red-500">x</p>`,
		"views.py":                 `CLS = "font-bold"`,
		".venv/lib/site/module.py": `CLS = "bg-blue-700"`,
	})
	if _, err := tailwindBinary(root); err != nil {
		needs(t, "no Tailwind CLI: %v", err)
	}
	t.Chdir(root)
	if err := cssCmd([]string{"-minify", "-source", "pages/**/*.vuka.html", "-source", "*.py", "-not", ".venv", "-o", "build/app.css"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	css, err := os.ReadFile(filepath.Join(root, "build", "app.css"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"text-red-500", "font-bold"} {
		if !strings.Contains(string(css), c) {
			t.Errorf("no %s in the output", c)
		}
	}
	if strings.Contains(string(css), "bg-blue-700") {
		t.Error("a class of a folder left out (-not) was built")
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".vuka", ".gitignore")); string(b) != "*\n" {
		t.Errorf(".vuka/.gitignore: %q", b)
	}
}
