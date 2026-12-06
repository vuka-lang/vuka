package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// enginePkg is the host engine's command, part of the web module: the
// binary a host SDK (Python first) starts to serve its live pages. Its
// version is the web module's, so vuka at a set's version and vuka-engine
// match when both come from that set: one tag, vX.Y.Z, on the vuka and web
// repositories (cmd/vuka/vX.Y.Z beside it), or both built from main.
const enginePkg = webModPath + "/cmd/vuka-engine"

const engineName = "vuka-engine"

// engineCmds are the go commands that install vuka-engine at target into
// GOBIN, beside the command selfCmds installs: a release's with go install,
// its pins the web release's; main's in the temporary module at dir,
// which selfCmds already made require cmd/vuka and vuka at main, so the
// engine builds against the same vuka as the command.
func engineCmds(dir, target string) []*exec.Cmd {
	if target == mainTarget {
		get := exec.Command("go", "get", webModPath+"@"+mainTarget)
		install := exec.Command("go", "install", enginePkg)
		for _, c := range []*exec.Cmd{get, install} {
			c.Dir, c.Env = dir, upgradeEnv()
		}
		return []*exec.Cmd{get, install}
	}
	c := exec.Command("go", "install", enginePkg+"@"+target)
	c.Dir, c.Env = dir, append(directEnv(), "GOWORK=off")
	return []*exec.Cmd{c}
}

// enginePath is where go install puts vuka-engine: beside the command.
func enginePath(cmdPath string) string {
	return exe(filepath.Join(filepath.Dir(cmdPath), engineName))
}

// lookGo finds the go command vuka upgrade -self installs with.
var lookGo = func() error {
	if _, err := exec.LookPath("go"); err != nil {
		return errors.New("vuka upgrade -self installs vuka and vuka-engine with the go command, which is not on PATH: install Go (https://go.dev/dl), or, in a Python project, run vuka upgrade there to upgrade the vuka package")
	}
	return nil
}

// checkGOBIN says where the binaries go and warns when that directory is
// not on PATH, where a shell (and a host SDK) looks for them.
func checkGOBIN(cmdPath string, stderr io.Writer) {
	dir := filepath.Dir(cmdPath)
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p != "" && filepath.Clean(p) == filepath.Clean(dir) {
			return
		}
	}
	fmt.Fprintf(stderr, "note: %s (GOBIN, else GOPATH/bin) is not on PATH; add it so vuka and vuka-engine are found\n", dir)
}

// engineTarget is the version to install vuka-engine at for the command
// whose build information is bi, installed at target: main stays main; a
// release's engine is the set the command compiles with — its vuka
// requirement, read from the installed binary (the command links no web
// package, and a release tags vuka and web at one version). So a
// command-only patch (cmd/vuka/vX.Y.Z on top of a set) keeps its set's
// engine, which exists, rather than the patch's number, which the web
// module never tagged.
func engineTarget(bi *debug.BuildInfo, target string) string {
	if target == mainTarget {
		return target
	}
	if v := depVersion(bi, vukaModPath); releaseVersion.MatchString(v) && compareVersions(v, firstSetVersion) >= 0 {
		return v
	}
	return target
}

// installEngine installs vuka-engine at target beside the command at
// cmdPath, after upgradeSelf installed the command, and says which it
// installed; an engine already at target is kept, and a failure says the
// command is installed already.
func installEngine(dir, target, cmdPath string, stdout, stderr io.Writer) error {
	if target != mainTarget {
		if p := enginePath(cmdPath); fileExists(p) {
			if v, err := engineVersionOf(p); err == nil && v == target {
				fmt.Fprintf(stdout, "vuka-engine %s is installed already (%s)\n", target, p)
				return nil
			}
		}
	}
	cmds := engineCmds(dir, target)
	what := "vuka-engine " + target
	if target == mainTarget {
		what = "main's vuka-engine"
		if err := runStep(stderr, "fetching web's main", "web's main fetched", "fetching web's main failed", cmds[0]); err != nil {
			return fmt.Errorf("%v (vuka is installed; vuka-engine is not: run vuka upgrade -self main again)", err)
		}
		cmds = cmds[1:]
	}
	if err := runStep(stderr, "building and installing "+what, what+" installed", "installing "+what+" failed", cmds[0]); err != nil {
		return fmt.Errorf("%v (vuka is installed; vuka-engine is not: run vuka upgrade -self again)", err)
	}
	path := enginePath(cmdPath)
	bi, err := installedInfo(path)
	if err != nil {
		return fmt.Errorf("reading the installed vuka-engine: %v", err)
	}
	v := depVersion(bi, webModPath)
	if v == "" {
		v = "an unknown version"
	}
	fmt.Fprintf(stdout, "installed %s: vuka-engine %s\n", path, v)
	return nil
}

// lookEngine finds the vuka-engine vuka version reports, as a host SDK
// finds it: VUKA_ENGINE_BIN, else beside this command (GOBIN, or the
// Python package's bundled binaries), else on PATH.
var lookEngine = func() (string, bool) {
	if p := os.Getenv("VUKA_ENGINE_BIN"); p != "" {
		return p, true
	}
	if self, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(self); err == nil {
			self = r
		}
		if p := enginePath(self); fileExists(p) {
			return p, true
		}
	}
	if p, err := exec.LookPath(engineName); err == nil {
		return p, true
	}
	return "", false
}

// engineVersionOf is the version of the vuka-engine at path: what its
// --version prints, else (an engine from before the flag) its build
// information's web module.
var engineVersionOf = func(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out bytes.Buffer
	c := exec.CommandContext(ctx, path, "--version")
	c.Stdout = &out
	if err := c.Run(); err == nil {
		if f := strings.Fields(out.String()); len(f) == 2 && f[0] == engineName {
			return f[1], nil
		}
	}
	bi, err := installedInfo(path)
	if err != nil {
		return "", err
	}
	if v := depVersion(bi, webModPath); v != "" {
		return v, nil
	}
	return "(devel)", nil
}

// engineDrift is the warning for an engine at version v beside this
// command, "" when they match: a release command wants the engine of its
// set's web version; a command built from main, an engine built from main.
// fix is the command that reinstalls both.
func engineDrift(v, fix string) string {
	if v == "(devel)" || v == "" {
		return ""
	}
	if commandFromMain() {
		if unreleased(v) {
			return ""
		}
		return fmt.Sprintf("vuka-engine %s does not match vuka (built from main): run %s main", v, fix)
	}
	if v == webVersion {
		return ""
	}
	return fmt.Sprintf("vuka-engine %s does not match vuka %s: run %s", v, version, fix)
}

// reportEngine prints the vuka-engine beside this command and its
// version, warning on stderr when the two drifted apart.
func reportEngine(stdout, stderr io.Writer) {
	fix := "vuka upgrade -self"
	if wd, err := os.Getwd(); err == nil {
		if _, ok := pythonProject(wd); ok {
			fix = "vuka upgrade"
		}
	}
	path, ok := lookEngine()
	if !ok {
		fmt.Fprintf(stdout, "vuka-engine not found (%s installs it)\n", fix)
		return
	}
	v, err := engineVersionOf(path)
	if err != nil {
		fmt.Fprintf(stderr, "warning: reading %s's version: %v\n", path, err)
		return
	}
	fmt.Fprintf(stdout, "vuka-engine %s (%s)\n", v, path)
	if w := engineDrift(v, fix); w != "" {
		fmt.Fprintf(stderr, "warning: %s\n", w)
	}
}
