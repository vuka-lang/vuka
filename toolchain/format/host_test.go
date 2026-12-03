package format

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// spaced is a stand-in for a language's formatter: '=' spaced, trailing
// blanks and the empty lines around the code dropped. Formatting its
// output changes nothing.
func spaced(lang, code string) (string, bool) {
	if lang != "python" {
		return "", false
	}
	var b strings.Builder
	for _, l := range strings.Split(strings.Trim(code, "\n"), "\n") {
		if i := strings.Index(l, "="); i >= 0 {
			l = strings.TrimRight(l[:i], " ") + " = " + strings.TrimLeft(l[i+1:], " ")
		}
		b.WriteString(strings.TrimRight(l, " ") + "\n")
	}
	return b.String(), true
}

// TestTemplateHostFormatter: with Options.Host a host page's block is its
// language's formatter's, on the lines after the opening tag, indented as
// it was, </script> on its own line; the markup is formatted as without
// it, and formatting again changes nothing.
func TestTemplateHostFormatter(t *testing.T) {
	o := Options{Host: spaced}
	for _, c := range []struct{ src, want string }{
		{
			"<script lang=\"python\">\n\n\nimport vuka\nclass A(vuka.Live):\n    x=1   \n\n</script>\n<main><p>{x}</p></main>\n",
			"<script lang=\"python\">\nimport vuka\nclass A(vuka.Live):\n    x = 1\n</script>\n<main><p>{x}</p></main>\n",
		},
		// The block's common indentation, and </script>'s, are kept.
		{
			"<script lang=\"python\">\n    import vuka\n\n    class A:\n        y=2\n  </script>\n\n<p/>\n",
			"<script lang=\"python\">\n    import vuka\n\n    class A:\n        y = 2\n  </script>\n\n<p />\n",
		},
		// Code on the opening tag's line starts on the next one.
		{
			"<script lang=\"python\">x=1\n</script>\n\n<p />\n",
			"<script lang=\"python\">\nx = 1\n</script>\n\n<p />\n",
		},
		// A language the formatter doesn't take stays as written.
		{
			"<script lang='php'>\n$x=1;\n</script>\n\n<p>{x}</p>\n",
			"<script lang='php'>\n$x=1;\n</script>\n\n<p>{x}</p>\n",
		},
		// An empty block stays.
		{
			"<script lang=\"python\">\n</script>\n\n<p />\n",
			"<script lang=\"python\">\n</script>\n\n<p />\n",
		},
	} {
		got, err := TemplateWith([]byte(c.src), "pages", o)
		if err != nil {
			t.Fatalf("%q: %v", c.src, err)
		}
		if string(got) != c.want {
			t.Errorf("%q:\ngot\n%s\nwant\n%s", c.src, got, c.want)
		}
		again, err := TemplateWith(got, "pages", o)
		if err != nil || string(again) != string(got) {
			t.Errorf("not idempotent (%v):\n%s\nvs\n%s", err, got, again)
		}
	}
	// A formatter that can't read the block leaves it; Go pages are untouched.
	src := "<script lang=\"python\">\nx=(\n</script>\n\n<p />\n"
	if got, _ := TemplateWith([]byte(src), "", Options{Host: func(string, string) (string, bool) { return "", false }}); string(got) != src {
		t.Errorf("a refused block changed:\n%s", got)
	}
	goPage := "<script lang=\"go\">\npackage p\n\ntype A struct{ X int }\n</script>\n\n<p>{X}</p>\n"
	called := false
	if got, _ := TemplateWith([]byte(goPage), "p", Options{Host: func(string, string) (string, bool) { called = true; return "", false }}); string(got) != goPage || called {
		t.Errorf("a Go page went to the host formatter (%v):\n%s", called, got)
	}
}

// fakeTool writes an executable script named name in dir.
func fakeTool(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestExternalHost: python blocks go to ruff format, else black, on PATH,
// reading the code on stdin in the page's directory; with neither, or
// when the tool fails, the block stays as written, silently.
func TestExternalHost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts stand in for the formatters")
	}
	page := "<script lang=\"python\">\nx=1\n</script>\n\n<p />\n"
	formatted := "<script lang=\"python\">\nx = 1\n</script>\n\n<p />\n"
	run := func(t *testing.T, bin string) string {
		t.Helper()
		t.Setenv("PATH", bin)
		got, err := TemplateWith([]byte(page), "", Options{Host: ExternalHost(t.TempDir())})
		if err != nil {
			t.Fatal(err)
		}
		return string(got)
	}
	// Idempotent like the real tools: '=' spaced once.
	const space = "exec /usr/bin/sed -e 's/ *= */ = /g'\n"

	t.Run("ruff", func(t *testing.T) {
		bin := t.TempDir()
		fakeTool(t, bin, "ruff", `[ "$1 $2" = "format -" ] || exit 2`+"\n"+space)
		fakeTool(t, bin, "black", "exit 3\n")
		if got := run(t, bin); got != formatted {
			t.Errorf("got\n%s", got)
		}
	})
	t.Run("black", func(t *testing.T) {
		bin := t.TempDir()
		fakeTool(t, bin, "black", `[ "$1 $2" = "-q -" ] || exit 2`+"\n"+space)
		if got := run(t, bin); got != formatted {
			t.Errorf("got\n%s", got)
		}
	})
	t.Run("none", func(t *testing.T) {
		if got := run(t, t.TempDir()); got != page {
			t.Errorf("got\n%s", got)
		}
	})
	t.Run("fails", func(t *testing.T) {
		bin := t.TempDir()
		fakeTool(t, bin, "ruff", "echo 'error: cannot parse' >&2\nexit 2\n")
		if got := run(t, bin); got != page {
			t.Errorf("got\n%s", got)
		}
	})
	t.Run("php", func(t *testing.T) {
		bin := t.TempDir()
		fakeTool(t, bin, "ruff", "exit 2\n")
		t.Setenv("PATH", bin)
		php := "<script lang=\"php\">\n$x=1;\n</script>\n\n<p />\n"
		if got, _ := TemplateWith([]byte(php), "", Options{Host: ExternalHost(t.TempDir())}); string(got) != php {
			t.Errorf("got\n%s", got)
		}
	})
	t.Run("dir", func(t *testing.T) {
		bin, dir := t.TempDir(), t.TempDir()
		fakeTool(t, bin, "ruff", "pwd >\""+filepath.Join(bin, "ran-in")+"\"\ncat\n")
		t.Setenv("PATH", bin)
		if _, err := TemplateWith([]byte(page), "", Options{Host: ExternalHost(dir)}); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(filepath.Join(bin, "ran-in"))
		want, _ := filepath.EvalSymlinks(dir)
		if g, _ := filepath.EvalSymlinks(strings.TrimSpace(string(got))); g != want {
			t.Errorf("ran in %q, want %q", got, want)
		}
	})
}
