package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// pyPackage is the Python SDK's distribution: its platform wheels bundle
// vuka and vuka-engine, so a Python project upgrades the two by upgrading
// it, and vuka never go-installs anything there.
const pyPackage = "vuka"

// pythonProject reports whether dir is in a Python project, and its root:
// walking up from dir, the first directory with a pyproject.toml that
// declares the vuka package, or with a vuka.toml no go.mod is above
// (load.HostProject); a go.mod met first makes it a Go project.
func pythonProject(dir string) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	for d := abs; ; {
		if fileExists(filepath.Join(d, "go.mod")) {
			return "", false
		}
		if src, err := os.ReadFile(filepath.Join(d, "pyproject.toml")); err == nil && parsePyDep(string(src)).declared {
			return d, true
		}
		if f := filepath.Join(d, load.ConfigFile); fileExists(f) && load.HostProject(f) {
			return d, true
		}
		up := filepath.Dir(d)
		if up == d {
			return "", false
		}
		d = up
	}
}

// A pyDep is how a pyproject.toml declares the vuka package.
type pyDep struct {
	declared bool
	extras   string // "[testing]", as written
	spec     string // the version specifier of a PyPI requirement: ">=0.1"
	git      string // a git source's repository URL, without git+ or a ref
	ref      string // its branch, tag or commit, "" for the default branch
	local    string // a path source
}

var (
	// pyReq is a quoted PEP 508 requirement naming the package.
	pyReq = regexp.MustCompile(`["']\s*(?i:vuka)\s*(\[[^\]]*\])?\s*([^"']*)["']`)
	// pySource is a table entry naming it: [tool.uv.sources] or
	// [tool.poetry.dependencies], vuka = { git = "…", branch = "…" } or
	// vuka = "^0.1".
	pySource = regexp.MustCompile(`^\s*(?i:vuka)\s*=\s*(.+)$`)
	pyField  = regexp.MustCompile(`\b(git|branch|tag|rev|path)\s*=\s*["']([^"']*)["']`)
)

// parsePyDep reads the vuka dependency of a pyproject.toml: a requirement
// in a dependency list, or a source table's entry, a git or path source
// winning over the requirement it refines.
func parsePyDep(src string) pyDep {
	var d pyDep
	section := ""
	for _, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		if i := strings.Index(t, "#"); i >= 0 && !strings.ContainsAny(t[:i], `"'`) {
			t = strings.TrimSpace(t[:i])
		}
		if strings.HasPrefix(t, "[") && !strings.HasPrefix(t, "[[") && strings.HasSuffix(t, "]") && !strings.Contains(t, "=") {
			section = strings.Trim(t, "[] ")
			continue
		}
		if m := pySource.FindStringSubmatch(t); m != nil && !strings.HasPrefix(strings.TrimSpace(m[1]), "[") && (strings.HasSuffix(section, ".sources") || strings.HasSuffix(section, "dependencies")) {
			d.declared = true
			v := strings.TrimSpace(m[1])
			if strings.HasPrefix(v, "{") {
				for _, f := range pyField.FindAllStringSubmatch(v, -1) {
					switch f[1] {
					case "git":
						d.git = strings.TrimPrefix(f[2], "git+")
					case "branch", "tag", "rev":
						d.ref = f[2]
					case "path":
						d.local = f[2]
					}
				}
			}
			continue // a version in a tool's own syntax (poetry's ^0.1) is the tool's to honour
		}
		for _, m := range pyReq.FindAllStringSubmatch(t, -1) {
			rest := strings.TrimSpace(m[2])
			if rest != "" && !strings.ContainsAny(rest[:1], "<>=!~;@(") {
				continue // another package: vuka-something
			}
			d.declared = true
			if m[1] != "" {
				d.extras = m[1]
			}
			rest, _, _ = strings.Cut(rest, ";")
			rest = strings.TrimSpace(rest)
			if url, ok := strings.CutPrefix(rest, "@"); ok {
				url = strings.TrimSpace(url)
				switch {
				case strings.HasPrefix(url, "git+"):
					d.git, d.ref = splitGitRef(strings.TrimPrefix(url, "git+"))
				case strings.HasPrefix(url, "file:"):
					d.local = url
				}
				continue
			}
			if d.git == "" && d.local == "" {
				d.spec = strings.Trim(rest, "()")
			}
		}
	}
	return d
}

// splitGitRef splits a git URL's @ref off, the one after its path.
func splitGitRef(url string) (string, string) {
	scheme := strings.Index(url, "://")
	if scheme < 0 {
		return url, ""
	}
	slash := strings.Index(url[scheme+3:], "/")
	if slash < 0 {
		return url, ""
	}
	path := scheme + 3 + slash
	if at := strings.LastIndex(url[path:], "@"); at >= 0 {
		return url[:path+at], url[path+at+1:]
	}
	return url, ""
}

// requirement is the requirement that installs the package at target ("":
// as declared, a git source's ref refetched); main is a git ref, which a
// PyPI dependency has none of.
func (d pyDep) requirement(target string) (string, error) {
	name := pyPackage + d.extras
	if d.local != "" {
		return "", fmt.Errorf("the vuka package comes from a local path (%s): rebuild it from that checkout; vuka upgrade changes nothing", d.local)
	}
	if d.git != "" {
		ref := d.ref
		if target != "" {
			ref = target
		}
		req := name + " @ git+" + d.git
		if ref != "" {
			req += "@" + ref
		}
		return req, nil
	}
	switch {
	case target == mainTarget:
		return "", errors.New("vuka upgrade main: the project takes the vuka package from PyPI, which has no main; declare a git source (vuka @ git+https://github.com/vuka-lang/python@main) to follow main")
	case target != "":
		return name + "==" + strings.TrimPrefix(target, "v"), nil
	case d.spec != "":
		return name + d.spec, nil
	}
	return name, nil
}

// pyEnv is the project's Python environment: .venv beside the project's
// pyproject.toml (or vuka.toml), else the active one, VIRTUAL_ENV.
func pyEnv(root string) (string, error) {
	cands := []string{filepath.Join(root, ".venv")}
	if v := os.Getenv("VIRTUAL_ENV"); v != "" {
		cands = append(cands, v)
	}
	for _, c := range cands {
		if fileExists(filepath.Join(c, "pyvenv.cfg")) {
			return c, nil
		}
	}
	return "", fmt.Errorf("vuka upgrade: %s is a Python project, but it has no environment to upgrade the vuka package in: no .venv beside it and no VIRTUAL_ENV; create one (uv sync, or python -m venv .venv and .venv/bin/pip install vuka) or activate it, then run vuka upgrade again", root)
}

// venvBin is the path of the environment's command name.
func venvBin(venv, name string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venv, "Scripts", name+".exe")
	}
	return filepath.Join(venv, "bin", name)
}

// lookUV finds uv; tests replace it.
var lookUV = func() (string, bool) {
	p, err := exec.LookPath("uv")
	return p, err == nil
}

// pyUpgradeCmd is the command that upgrades the package in venv: uv when
// the project has a uv.lock (uv sync, or uv add for a named version, so
// the lock follows) or uv is on PATH (uv pip install), else the
// environment's pip. A git source is reinstalled even when its version
// string didn't change, which a branch's new commits leave as it was.
func pyUpgradeCmd(root, venv string, d pyDep, target string) (*exec.Cmd, error) {
	req, err := d.requirement(target)
	if err != nil {
		return nil, err
	}
	uv, haveUV := lookUV()
	lock := fileExists(filepath.Join(root, "uv.lock"))
	if lock && !haveUV {
		return nil, fmt.Errorf("vuka upgrade: %s has a uv.lock, but uv is not on PATH: install uv (https://docs.astral.sh/uv/) so the lock follows the upgrade", root)
	}
	var args []string
	switch {
	case lock && target != "":
		args = []string{uv, "add", req}
	case lock:
		args = []string{uv, "sync", "--upgrade-package", pyPackage, "--inexact"}
	case haveUV:
		args = []string{uv, "pip", "install", "--python", venvBin(venv, "python"), "--upgrade"}
		if d.git != "" {
			args = append(args, "--reinstall-package", pyPackage)
		}
		args = append(args, req)
	default:
		pip := []string{venvBin(venv, "pip")}
		if !fileExists(pip[0]) {
			pip = []string{venvBin(venv, "python"), "-m", "pip"}
		}
		args = append(pip, "install", "--upgrade")
		if d.git != "" {
			args = append(args, "--force-reinstall", "--no-deps")
		}
		args = append(args, req)
	}
	c := exec.Command(args[0], args[1:]...)
	c.Dir = root
	c.Env = os.Environ()
	if lock && filepath.Clean(venv) != filepath.Join(root, ".venv") {
		c.Args = append(c.Args, "--active") // the activated environment, not the project's .venv
		c.Env = append(c.Env, "VIRTUAL_ENV="+venv)
	}
	return c, nil
}

// pyInstalled is the version of the package installed in venv and, from
// a git source, its commit.
func pyInstalled(venv string) (version, commit string) {
	pats := []string{
		filepath.Join(venv, "lib", "python*", "site-packages", pyPackage+"-*.dist-info"),
		filepath.Join(venv, "Lib", "site-packages", pyPackage+"-*.dist-info"),
	}
	for _, p := range pats {
		ms, _ := filepath.Glob(p)
		for _, m := range ms {
			base := strings.TrimSuffix(filepath.Base(m), ".dist-info")
			version = strings.TrimPrefix(base, pyPackage+"-")
			var du struct {
				VCSInfo struct {
					CommitID string `json:"commit_id"`
				} `json:"vcs_info"`
			}
			if b, err := os.ReadFile(filepath.Join(m, "direct_url.json")); err == nil && json.Unmarshal(b, &du) == nil {
				commit = du.VCSInfo.CommitID
			}
			return version, commit
		}
	}
	return "", ""
}

// pyBundled reports whether the installed package carries the binaries: a
// platform wheel's do; a build from source (a git source, an sdist) has
// none and finds vuka and vuka-engine on PATH instead.
func pyBundled(venv string) bool {
	for _, p := range []string{
		filepath.Join(venv, "lib", "python*", "site-packages", pyPackage, "_bin", engineName+"*"),
		filepath.Join(venv, "Lib", "site-packages", pyPackage, "_bin", engineName+"*"),
	} {
		if ms, _ := filepath.Glob(p); len(ms) > 0 {
			return true
		}
	}
	return false
}

func pyVersionLabel(version, commit string) string {
	switch {
	case version == "":
		return "not installed"
	case commit != "":
		if len(commit) > 12 {
			commit = commit[:12]
		}
		return version + " (" + commit + ")"
	}
	return version
}

// upgradePython upgrades the vuka package in the Python project at root,
// at target ("" for the newest its declaration allows), and says what it
// did; it never runs the go command.
func upgradePython(root, target string, dry bool, stdout, stderr io.Writer) error {
	if target != "" && target != mainTarget && !releaseVersion.MatchString(target) {
		return fmt.Errorf("%q is not a release version (vX.Y.Z) or main", target)
	}
	var d pyDep
	if src, err := os.ReadFile(filepath.Join(root, "pyproject.toml")); err == nil {
		d = parsePyDep(string(src))
	}
	venv, err := pyEnv(root)
	if err != nil {
		return err
	}
	c, err := pyUpgradeCmd(root, venv, d, target)
	if err != nil {
		return err
	}
	source := "PyPI"
	if d.git != "" {
		source = "git " + d.git
		if r, _ := d.requirement(target); strings.Count(r, "@") > 1 {
			source += " @ " + r[strings.LastIndex(r, "@")+1:]
		}
	}
	fmt.Fprintf(stdout, "%s is a Python project: upgrading the vuka package, which bundles vuka and vuka-engine (no Go module is touched)\n", root)
	fmt.Fprintf(stdout, "  environment %s\n", venv)
	fmt.Fprintf(stdout, "  source      %s\n", source)
	fmt.Fprintf(stdout, "  run         %s\n", shellLine(c.Args))
	if dry {
		fmt.Fprintln(stdout, "dry run: nothing changed")
		return nil
	}
	before := pyVersionLabel(pyInstalled(venv))
	c.Stdout, c.Stderr = stderr, stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %v", shellLine(c.Args), err)
	}
	after := pyVersionLabel(pyInstalled(venv))
	if before == after {
		fmt.Fprintf(stdout, "vuka package %s in %s, already the newest\n", after, venv)
	} else {
		fmt.Fprintf(stdout, "vuka package %s → %s in %s\n", before, after, venv)
	}
	if after != "not installed" && !pyBundled(venv) {
		fmt.Fprintln(stdout, "note: this build bundles no binaries (a build from source); the SDK runs the vuka and vuka-engine on PATH (VUKA_BIN, VUKA_ENGINE_BIN)")
	}
	return nil
}

// shellLine is args as a shell line, an argument with a space quoted.
func shellLine(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, " \t'\"") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		out[i] = a
	}
	return strings.Join(out, " ")
}
