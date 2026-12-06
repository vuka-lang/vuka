package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

// The package's tests never see the machine's vuka-engine: vuka version
// reports none unless a test names one.
func init() {
	lookEngine = func() (string, bool) { return "", false }
}

// engineInfo is the build information of the vuka-engine installed beside
// a command built as bi: from the same release, or from main in the same
// temporary module.
func engineInfo(bi *debug.BuildInfo) *debug.BuildInfo {
	v := commandVersion(bi)
	if bi.Main.Path == cmdModPath {
		return &debug.BuildInfo{Main: debug.Module{Path: webModPath, Version: v}}
	}
	return &debug.BuildInfo{Main: bi.Main, Deps: []*debug.Module{{Path: webModPath, Version: v}}}
}

// fakeGOBIN is a GOBIN and a go that installs into it: go install writes a
// file named after the package's last element holding the version it was
// asked for (main for main's module), and the installed binaries' build
// information is read from those files.
func fakeGOBIN(t *testing.T, fail string) (gobin string, ran *[][]string) {
	t.Helper()
	oldGo, oldInfo, oldLatest := goCmd, installedInfo, latestSet
	t.Cleanup(func() { goCmd, installedInfo, latestSet = oldGo, oldInfo, oldLatest })
	gobin = t.TempDir()
	t.Setenv("GOBIN", gobin)
	t.Chdir(t.TempDir())
	var cmds [][]string
	goCmd = func(c *exec.Cmd, stdout, stderr io.Writer) error {
		cmds = append(cmds, c.Args)
		if c.Args[1] != "install" {
			return nil
		}
		pkg, v, ok := strings.Cut(c.Args[len(c.Args)-1], "@")
		if !ok {
			v = vukaNew // main's commit
		}
		if fail != "" && strings.HasSuffix(pkg, fail) {
			io.WriteString(stderr, "build failed\n")
			return errors.New("exit status 1")
		}
		name := pkg[strings.LastIndex(pkg, "/")+1:]
		if name == "v2" { // …/cmd/vuka/v2
			name = "vuka"
		}
		return os.WriteFile(exe(filepath.Join(gobin, name)), []byte(v), 0o755)
	}
	installedInfo = func(p string) (*debug.BuildInfo, error) {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		v := string(b)
		if strings.HasPrefix(filepath.Base(p), engineName) {
			return &debug.BuildInfo{Main: debug.Module{Path: webModPath, Version: v}}, nil
		}
		return &debug.BuildInfo{Main: debug.Module{Path: cmdModPath, Version: v}, Deps: []*debug.Module{{Path: vukaModPath, Version: v}, {Path: webModPath, Version: v}}}, nil
	}
	latestSet = func(dir string, mods []string) (string, error) {
		if !slices.Equal(mods, []string{cmdModPath}) {
			t.Errorf("latest of %v, want the command's own module", mods)
		}
		return "v2.17.0", nil
	}
	return gobin, &cmds
}

// vuka upgrade -self installs vuka-engine into the same GOBIN, at the
// release the command is installed at.
func TestUpgradeSelfInstallsEngine(t *testing.T) {
	gobin, ran := fakeGOBIN(t, "")
	var out, errb bytes.Buffer
	if err := upgrade([]string{"-self"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	want := [][]string{{"go", "install", cmdModPath + "@v2.17.0"}, {"go", "install", enginePkg + "@v2.17.0"}}
	if !slices.EqualFunc(*ran, want, slices.Equal) {
		t.Errorf("ran %v", *ran)
	}
	for _, name := range []string{"vuka", engineName} {
		if b, err := os.ReadFile(exe(filepath.Join(gobin, name))); err != nil || string(b) != "v2.17.0" {
			t.Errorf("%s in GOBIN: %q, %v", name, b, err)
		}
	}
	for _, line := range []string{
		"cmd/vuka v2.17.0, compiling with vuka v2.17.0\n",
		"installed " + exe(filepath.Join(gobin, engineName)) + ": vuka-engine v2.17.0\n",
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("no %q in\n%s", line, out.String())
		}
	}
	if !strings.Contains(errb.String(), "is not on PATH") {
		t.Errorf("no PATH note for a GOBIN off PATH:\n%s", errb.String())
	}

	// A named release installs both at it.
	*ran = nil
	if err := upgrade([]string{"-self", "v2.16.0"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"go", "install", cmdModPath + "@v2.16.0"}, {"go", "install", enginePkg + "@v2.16.0"}}; !slices.EqualFunc(*ran, want, slices.Equal) {
		t.Errorf("ran %v", *ran)
	}
}

// vuka upgrade -self main builds the engine from web's main in the module
// that built main's command, so both compile against vuka's main.
func TestUpgradeSelfMainInstallsEngine(t *testing.T) {
	gobin, ran := fakeGOBIN(t, "")
	t.Setenv("PATH", gobin+string(os.PathListSeparator)+os.Getenv("PATH"))
	var out, errb bytes.Buffer
	if err := upgrade([]string{"-self", "main"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	want := [][]string{
		{"go", "get", cmdModPath + "@main", vukaModPath + "@main"}, {"go", "install", cmdModPath},
		{"go", "get", webModPath + "@main"}, {"go", "install", enginePkg},
	}
	if !slices.EqualFunc(*ran, want, slices.Equal) {
		t.Errorf("ran %v", *ran)
	}
	if !strings.Contains(out.String(), "vuka-engine "+vukaNew+"\n") || strings.Contains(errb.String(), "not on PATH") {
		t.Errorf("output:\n%s%s", out.String(), errb.String())
	}

	*ran = nil
	out.Reset()
	if err := upgrade([]string{"-self", "-n"}, &out, io.Discard); err != nil || *ran != nil {
		t.Fatalf("dry run: %v, ran %v", err, *ran)
	}
	if !strings.Contains(out.String(), "go install "+enginePkg+"@<the set the v2.17.0 command compiles with>\n") || !strings.Contains(out.String(), "and its vuka-engine into "+gobin) {
		t.Errorf("dry run:\n%s", out.String())
	}
}

// A command-only patch release (cmd/vuka/vX.Y.Z on top of a set) installs
// the command at the patch and the engine at the web version the command's
// go.mod requires — never the patch's number, which web has no tag for.
func TestUpgradeSelfCommandPatchDerivesEngine(t *testing.T) {
	gobin, ran := fakeGOBIN(t, "")
	oldInfo := installedInfo
	t.Cleanup(func() { installedInfo = oldInfo })
	installedInfo = func(p string) (*debug.BuildInfo, error) {
		bi, err := oldInfo(p)
		if err != nil || bi.Main.Path != cmdModPath {
			return bi, err
		}
		web := bi.Main.Version
		if web == "v2.28.1" { // the patch compiles with the set it was cut on
			web = "v2.28.0"
		}
		return &debug.BuildInfo{Main: bi.Main, Deps: []*debug.Module{{Path: vukaModPath, Version: web}, {Path: webModPath, Version: web}}}, nil
	}
	var out, errb bytes.Buffer
	if err := upgrade([]string{"-self", "v2.28.1"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	want := [][]string{{"go", "install", cmdModPath + "@v2.28.1"}, {"go", "install", enginePkg + "@v2.28.0"}}
	if !slices.EqualFunc(*ran, want, slices.Equal) {
		t.Errorf("ran %v", *ran)
	}
	for _, line := range []string{
		"cmd/vuka v2.28.1, compiling with vuka v2.28.0\n",
		"installed " + exe(filepath.Join(gobin, engineName)) + ": vuka-engine v2.28.0\n",
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("no %q in\n%s", line, out.String())
		}
	}

	// With the set's engine installed already, the patch leaves it alone.
	*ran = nil
	out.Reset()
	if err := upgrade([]string{"-self", "v2.28.1"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"go", "install", cmdModPath + "@v2.28.1"}}; !slices.EqualFunc(*ran, want, slices.Equal) {
		t.Errorf("ran %v", *ran)
	}
	if line := "vuka-engine v2.28.0 is installed already (" + exe(filepath.Join(gobin, engineName)) + ")\n"; !strings.Contains(out.String(), line) {
		t.Errorf("no %q in\n%s", line, out.String())
	}
}

// engineTarget derives a release command's engine from the web module it
// compiles with, and leaves main alone.
func TestEngineTarget(t *testing.T) {
	patch := &debug.BuildInfo{Main: debug.Module{Path: cmdModPath, Version: "v2.28.1"}, Deps: []*debug.Module{{Path: vukaModPath, Version: "v2.28.0"}}}
	for _, c := range []struct {
		bi     *debug.BuildInfo
		target string
		want   string
	}{
		{patch, "v2.28.1", "v2.28.0"},
		{patch, mainTarget, mainTarget},
		// No vuka in the build information (a stripped or local build): the
		// literal target stands.
		{&debug.BuildInfo{Main: debug.Module{Path: cmdModPath, Version: "v2.28.1"}}, "v2.28.1", "v2.28.1"},
		// A replace to a directory reports no version: the target stands.
		{&debug.BuildInfo{Deps: []*debug.Module{{Path: vukaModPath, Version: "v2.28.0", Replace: &debug.Module{Path: "../vuka"}}}}, "v2.28.1", "v2.28.1"},
		// Before set versions vuka and web were numbered apart: the target stands.
		{&debug.BuildInfo{Deps: []*debug.Module{{Path: vukaModPath, Version: "v0.42.0"}}}, "v0.42.0", "v0.42.0"},
	} {
		if got := engineTarget(c.bi, c.target); got != c.want {
			t.Errorf("engineTarget(web %v, %s) = %s, want %s", c.bi.Deps, c.target, got, c.want)
		}
	}
}

// An engine that fails to install fails the upgrade, saying the command
// is installed and how to finish.
func TestUpgradeSelfEngineFails(t *testing.T) {
	_, _ = fakeGOBIN(t, "vuka-engine")
	var out, errb bytes.Buffer
	err := upgrade([]string{"-self"}, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "vuka is installed; vuka-engine is not: run vuka upgrade -self again") {
		t.Errorf("error %v", err)
	}
	if !strings.Contains(errb.String(), "build failed") {
		t.Errorf("the go command's output not shown:\n%s", errb.String())
	}
}

// Without go on PATH, -self says what it needs before doing anything.
func TestUpgradeSelfNoGo(t *testing.T) {
	_, ran := fakeGOBIN(t, "")
	t.Setenv("PATH", t.TempDir())
	err := upgrade([]string{"-self"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "the go command, which is not on PATH") || *ran != nil {
		t.Errorf("error %v, ran %v", err, *ran)
	}
}

func TestEngineDrift(t *testing.T) {
	old := commandFromMain
	t.Cleanup(func() { commandFromMain = old })
	for _, c := range []struct {
		main    bool
		engine  string
		warning string
	}{
		{false, webVersion, ""},
		{false, "v2.0.0", "vuka-engine v2.0.0 does not match vuka " + version + ": run vuka upgrade -self"},
		{false, vukaNew, "vuka-engine " + vukaNew + " does not match vuka " + version + ": run vuka upgrade -self"},
		{false, "(devel)", ""},
		{true, vukaNew, ""},
		{true, "v2.0.0", "vuka-engine v2.0.0 does not match vuka (built from main): run vuka upgrade -self main"},
	} {
		commandFromMain = func() bool { return c.main }
		if got := engineDrift(c.engine, "vuka upgrade -self"); got != c.warning {
			t.Errorf("main %v, engine %s: %q, want %q", c.main, c.engine, got, c.warning)
		}
	}
}

// fakeEngine is a vuka-engine whose --version prints line and exits with
// status code.
func fakeEngine(t *testing.T, line string, code int) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script engine")
	}
	p := filepath.Join(t.TempDir(), engineName)
	script := "#!/bin/sh\n[ \"$1\" = --version ] || exit 9\necho '" + line + "'\nexit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := lookEngine
	t.Cleanup(func() { lookEngine = old })
	lookEngine = func() (string, bool) { return p, true }
	return p
}

// vuka version reports vuka-engine's version, from its --version, and
// warns when it isn't the command's.
func TestVersionCmdEngine(t *testing.T) {
	old := commandFromMain
	t.Cleanup(func() { commandFromMain = old })
	commandFromMain = func() bool { return false }
	t.Chdir(t.TempDir())
	for _, c := range []struct{ engine, warning string }{
		{webVersion, ""},
		{"v2.0.0", "warning: vuka-engine v2.0.0 does not match vuka " + version + ": run vuka upgrade -self\n"},
	} {
		p := fakeEngine(t, "vuka-engine "+c.engine, 0)
		var out, errb bytes.Buffer
		if err := versionCmd(nil, &out, &errb); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "vuka-engine "+c.engine+" ("+p+")\n") {
			t.Errorf("engine %s:\n%s", c.engine, out.String())
		}
		if errb.String() != c.warning {
			t.Errorf("engine %s: stderr %q, want %q", c.engine, errb.String(), c.warning)
		}
	}

	// In a Python project the fix is the package's upgrade.
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "pyproject.toml"), "[project]\nname = \"shop\"\ndependencies = [\"vuka>=0.1\"]\n")
	t.Chdir(dir)
	fakeEngine(t, "vuka-engine v2.0.0", 0)
	var errb bytes.Buffer
	if err := versionCmd(nil, io.Discard, &errb); err != nil {
		t.Fatal(err)
	}
	if want := "run vuka upgrade\n"; !strings.HasSuffix(errb.String(), want) {
		t.Errorf("python project: %q", errb.String())
	}
}

// An engine from before --version is read from its build information.
func TestEngineVersionFallback(t *testing.T) {
	p := fakeEngine(t, "flag provided but not defined: -version", 2)
	old := installedInfo
	t.Cleanup(func() { installedInfo = old })
	installedInfo = func(path string) (*debug.BuildInfo, error) {
		if path != p {
			t.Errorf("read %s", path)
		}
		return &debug.BuildInfo{Main: debug.Module{Path: webModPath, Version: "v2.25.0"}}, nil
	}
	if v, err := engineVersionOf(p); err != nil || v != "v2.25.0" {
		t.Errorf("version %q, %v", v, err)
	}
}

func TestVersionCmdNoEngine(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	if err := versionCmd(nil, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "vuka-engine not found (vuka upgrade -self installs it)\n") {
		t.Errorf("output:\n%s", out.String())
	}
}
