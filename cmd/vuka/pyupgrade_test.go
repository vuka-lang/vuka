package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParsePyDep(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      pyDep
	}{
		{"pypi", `[project]
dependencies = ["vuka>=0.1", "httpx"]`, pyDep{declared: true, spec: ">=0.1"}},
		{"extras and markers", `[project]
dependencies = [
    "vuka[testing] ~= 0.2 ; python_version >= '3.11'",
]`, pyDep{declared: true, extras: "[testing]", spec: "~= 0.2"}},
		{"bare", `[project]
dependencies = ['vuka']`, pyDep{declared: true}},
		{"git requirement", `[project]
dependencies = ["vuka @ git+https://github.com/vuka-lang/python@main"]`, pyDep{declared: true, git: "https://github.com/vuka-lang/python", ref: "main"}},
		{"git ssh, no ref", `[project]
dependencies = ["vuka @ git+ssh://git@github.com/vuka-lang/python.git"]`, pyDep{declared: true, git: "ssh://git@github.com/vuka-lang/python.git"}},
		{"uv source", `[project]
dependencies = ["vuka"]

[tool.uv.sources]
vuka = { git = "https://github.com/vuka-lang/python", branch = "main" }`, pyDep{declared: true, git: "https://github.com/vuka-lang/python", ref: "main"}},
		{"uv path source", `[project]
dependencies = ["vuka"]
[tool.uv.sources]
vuka = { path = "../python", editable = true }`, pyDep{declared: true, local: "../python"}},
		{"poetry", `[tool.poetry.dependencies]
python = "^3.11"
vuka = "^0.1"`, pyDep{declared: true}},
		{"an extra named vuka", `[project.optional-dependencies]
vuka = ["httpx"]`, pyDep{}},
		{"another package", `[project]
dependencies = ["vuka-extras>=1", "vukaish"]
# vuka = "a comment"`, pyDep{}},
		{"dependency group", `[dependency-groups]
dev = ["vuka==0.1.0"]`, pyDep{declared: true, spec: "==0.1.0"}},
	} {
		if got := parsePyDep(c.src); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestPythonProject(t *testing.T) {
	root := t.TempDir()
	py := filepath.Join(root, "py")
	writeFile(t, filepath.Join(py, "pyproject.toml"), "[project]\ndependencies = [\"vuka\"]\n")
	host := filepath.Join(root, "host")
	writeFile(t, filepath.Join(host, "vuka.toml"), "[fmt]\nwidth = 100\n")
	other := filepath.Join(root, "other")
	writeFile(t, filepath.Join(other, "pyproject.toml"), "[project]\ndependencies = [\"django\"]\n")
	gosub := filepath.Join(py, "goapp")
	writeFile(t, filepath.Join(gosub, "go.mod"), "module example.com/goapp\n")
	writeFile(t, filepath.Join(gosub, "vuka.toml"), "")
	for _, c := range []struct {
		dir, root string
	}{
		{filepath.Join(py, "pages", "x"), py},
		{host, host},
		{other, ""},
		{filepath.Join(gosub, "pages"), ""},
	} {
		os.MkdirAll(c.dir, 0o755)
		got, ok := pythonProject(c.dir)
		if ok != (c.root != "") || got != c.root {
			t.Errorf("%s: %q %v, want %q", c.dir, got, ok, c.root)
		}
	}
}

// pyProject is a Python project with an environment whose pip (or uv,
// when uv is set) is a script recording its arguments and installing
// version as the vuka package; argv reads what it ran.
func pyProject(t *testing.T, pyproject string, uv bool, version string) (root, venv string, argv func() string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script tools")
	}
	root = t.TempDir()
	writeFile(t, filepath.Join(root, "pyproject.toml"), pyproject)
	venv = filepath.Join(root, ".venv")
	writeFile(t, filepath.Join(venv, "pyvenv.cfg"), "home = /usr/bin\n")
	site := filepath.Join(venv, "lib", "python3.12", "site-packages")
	writeFile(t, filepath.Join(site, "vuka-0.1.0.dist-info", "METADATA"), "Name: vuka\n")
	writeFile(t, filepath.Join(site, "vuka", "_bin", "vuka-engine"), "")
	log := filepath.Join(t.TempDir(), "argv")
	script := "#!/bin/sh\necho \"$0 $*\" >> " + log + "\nrm -rf " + filepath.Join(site, "vuka-*.dist-info") + "\nmkdir -p " + filepath.Join(site, "vuka-"+version+".dist-info") + "\n"
	tool := venvBin(venv, "pip")
	if uv {
		tool = filepath.Join(t.TempDir(), "uv")
	}
	writeFile(t, tool, script)
	if err := os.Chmod(tool, 0o755); err != nil {
		t.Fatal(err)
	}
	old := lookUV
	t.Cleanup(func() { lookUV = old })
	lookUV = func() (string, bool) { return tool, uv }
	t.Chdir(root)
	return root, venv, func() string {
		b, _ := os.ReadFile(log)
		return strings.TrimSpace(string(b))
	}
}

// noGo fails the test if the go command runs.
func noGo(t *testing.T) {
	old := goCmd
	t.Cleanup(func() { goCmd = old })
	goCmd = func(c *exec.Cmd, stdout, stderr io.Writer) error {
		t.Errorf("ran %v in a Python project", c.Args)
		return nil
	}
}

// In a Python project vuka upgrade upgrades the vuka package with the
// environment's pip, never the go command; -self does the same.
func TestUpgradePythonPip(t *testing.T) {
	root, venv, argv := pyProject(t, "[project]\ndependencies = [\"vuka[testing]>=0.1\"]\n", false, "0.2.0")
	noGo(t)
	var out, errb bytes.Buffer
	if err := upgrade(nil, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	if want := venvBin(venv, "pip") + " install --upgrade vuka[testing]>=0.1"; argv() != want {
		t.Errorf("ran %q, want %q", argv(), want)
	}
	for _, s := range []string{root + " is a Python project", "environment " + venv, "source      PyPI", "vuka package 0.1.0 → 0.2.0 in " + venv} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("no %q in\n%s", s, out.String())
		}
	}

	out.Reset()
	if err := upgrade([]string{"-self", "-n", "v2.30.0"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "install --upgrade vuka[testing]==2.30.0\n") || !strings.Contains(out.String(), "dry run") {
		t.Errorf("-self -n in a Python project:\n%s", out.String())
	}
}

// A git source is reinstalled from its ref, or main's when named; uv on
// PATH installs into the project's environment.
func TestUpgradePythonGitUV(t *testing.T) {
	_, venv, argv := pyProject(t, "[project]\ndependencies = [\"vuka @ git+https://github.com/vuka-lang/python@main\"]\n", true, "0.1.0")
	noGo(t)
	var out bytes.Buffer
	if err := upgrade([]string{"main"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := " pip install --python " + venvBin(venv, "python") + " --upgrade --reinstall-package vuka vuka @ git+https://github.com/vuka-lang/python@main"
	if !strings.HasSuffix(argv(), want) {
		t.Errorf("ran %q, want …%q", argv(), want)
	}
	if !strings.Contains(out.String(), "source      git https://github.com/vuka-lang/python @ main") || !strings.Contains(out.String(), "already the newest") {
		t.Errorf("output:\n%s", out.String())
	}
}

// A uv project (uv.lock) upgrades through the lock.
func TestUpgradePythonUVLock(t *testing.T) {
	root, _, argv := pyProject(t, "[project]\ndependencies = [\"vuka\"]\n", true, "0.3.0")
	writeFile(t, filepath.Join(root, "uv.lock"), "version = 1\n")
	noGo(t)
	if err := upgrade(nil, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(argv(), "/uv sync --upgrade-package vuka --inexact") {
		t.Errorf("ran %q", argv())
	}
	if err := upgrade([]string{"v0.4.0"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(argv(), "/uv add vuka==0.4.0") {
		t.Errorf("ran %q", argv())
	}
}

func TestUpgradePythonRefuses(t *testing.T) {
	noGo(t)
	// No environment.
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "vuka.toml"), "")
	t.Chdir(dir)
	t.Setenv("VIRTUAL_ENV", "")
	err := upgrade(nil, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "no environment to upgrade the vuka package in") {
		t.Errorf("no venv: %v", err)
	}

	// The active environment is taken when the project has none.
	venv := filepath.Join(t.TempDir(), "env")
	writeFile(t, filepath.Join(venv, "pyvenv.cfg"), "")
	t.Setenv("VIRTUAL_ENV", venv)
	var out bytes.Buffer
	if err := upgrade([]string{"-n"}, &out, io.Discard); err != nil || !strings.Contains(out.String(), "environment "+venv) {
		t.Errorf("VIRTUAL_ENV: %v\n%s", err, out.String())
	}

	for _, c := range []struct{ pyproject, arg, err string }{
		{"[project]\ndependencies = [\"vuka\"]\n[tool.uv.sources]\nvuka = { path = \"../python\" }\n", "", "comes from a local path (../python)"},
		{"[project]\ndependencies = [\"vuka\"]\n", "main", "takes the vuka package from PyPI, which has no main"},
		{"[project]\ndependencies = [\"vuka\"]\n", "latest", `"latest" is not a release version`},
	} {
		pyProject(t, c.pyproject, false, "0.1.0")
		if err := upgrade([]string{c.arg}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("%q %s: %v, want %q", c.pyproject, c.arg, err, c.err)
		}
	}

	// uv.lock without uv.
	root, _, _ := pyProject(t, "[project]\ndependencies = [\"vuka\"]\n", false, "0.1.0")
	writeFile(t, filepath.Join(root, "uv.lock"), "")
	if err := upgrade(nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "uv is not on PATH") {
		t.Errorf("uv.lock without uv: %v", err)
	}
}
