package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// vuka doctor in a host project (a Python app): what running it takes —
// a Python new enough, the vuka package importable in the project's
// environment, the engine and the compiler found as the SDK finds them,
// Tailwind when the stylesheet imports it, a vuka.toml that reads, and
// what each island builds with.

// pyMinVersion is the oldest Python the vuka package supports.
var pyMinVersion = [2]int{3, 11}

// pyProbe is what the project's Python says of itself.
const pyProbe = `import json, os, sys
out = {"python": "%d.%d.%d" % sys.version_info[:3], "executable": sys.executable}
try:
    import vuka
    out["vuka"] = getattr(vuka, "__version__", "")
    out["vuka_dir"] = os.path.dirname(vuka.__file__)
except Exception as e:
    out["vuka_error"] = "%s: %s" % (type(e).__name__, e)
p = sys.argv[1]
if os.path.exists(p):
    try:
        import tomllib
        with open(p, "rb") as f:
            out["server"] = tomllib.load(f).get("server")
        out["toml"] = True
    except ImportError:
        pass
    except Exception as e:
        out["toml_error"] = str(e)
print(json.dumps(out, default=str))
`

type pyInfo struct {
	Python     string         `json:"python"`
	Executable string         `json:"executable"`
	Vuka       string         `json:"vuka"`
	VukaDir    string         `json:"vuka_dir"`
	VukaError  string         `json:"vuka_error"`
	Server     map[string]any `json:"server"`
	TOML       bool           `json:"toml"`
	TOMLError  string         `json:"toml_error"`
}

// doctorHost is vuka doctor for the host project at root.
func doctorHost(root string, stdout io.Writer) error {
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	problems := 0
	row := func(name, value, problem string) {
		if problem != "" {
			problems++
			fmt.Fprintf(w, "%s\t%s\t%s\n", name, value, problem)
			return
		}
		fmt.Fprintf(w, "%s\t%s\n", name, value)
	}
	config := filepath.Join(root, load.ConfigFile)

	py, where := hostPython(root)
	var info pyInfo
	switch {
	case py == "":
		row("python", "none", "install Python 3.11 or newer, then python -m venv .venv in the project")
	default:
		var err error
		if info, err = probePython(root, py, config); err != nil {
			row("python", py, err.Error())
			break
		}
		value := info.Python + " (" + py + where + ")"
		if !pyAtLeast(info.Python, pyMinVersion) {
			row("python", value, fmt.Sprintf("vuka needs Python %d.%d or newer", pyMinVersion[0], pyMinVersion[1]))
		} else {
			row("python", value, "")
		}
		if info.VukaError != "" {
			row("vuka", "not importable", info.VukaError+": pip install -e . in the project's virtualenv")
		} else {
			row("vuka", strings.TrimSpace(info.Vuka+" ("+info.VukaDir+")"), "")
		}
	}

	for _, b := range []struct{ row, env, name, install string }{
		{"engine", "VUKA_ENGINE_BIN", "vuka-engine", "go install github.com/vuka-lang/web/v2/cmd/vuka-engine@main"},
		{"compiler", "VUKA_BIN", "vuka", "go install github.com/vuka-lang/vuka/cmd/vuka/v2@main"},
	} {
		p, problem := hostBinary(b.env, b.name, info.VukaDir)
		if problem != "" {
			row(b.row, "not found", problem+"; install a platform wheel of vuka, or "+b.install)
			continue
		}
		row(b.row, p, "")
	}

	sheet := hostStylesheet(root)
	switch src, err := os.ReadFile(sheet); {
	case sheet == "" || err != nil:
		row("tailwind", "not needed (no app.css)", "")
	case !twImport.Match(src):
		row("tailwind", "not needed ("+rel(root, sheet)+" doesn't import tailwindcss)", "")
	default:
		if p, err := tailwindBinary(root); err != nil {
			row("tailwind", "not found", rel(root, sheet)+" imports tailwindcss: brew install tailwindcss, or Tailwind's standalone binary on PATH")
		} else {
			row("tailwind", p, "")
		}
	}

	if src, err := os.ReadFile(config); err != nil {
		row(load.ConfigFile, "none (the defaults)", "")
	} else if msg := checkHostConfig(config, src, info); msg != "" {
		row(load.ConfigFile, "invalid", msg)
	} else {
		row(load.ConfigFile, "ok", "")
	}

	if dir := filepath.Join(root, hostIslandsDir); dirExists(dir) {
		pa, err := hostIslandAssets(root, dir, "", nil)
		switch {
		case err != nil:
			row("islands", hostIslandsDir+"/", err.Error())
		case len(pa.islands) == 0:
			row("islands", "none", "")
		default:
			vite := hasViteConfig(root)
			for _, ic := range pa.islands {
				mode, problem := islandMode(ic, root, vite)
				if d := ic.diagnostic(); d != nil {
					problem = d.Message
				}
				row("island "+ic.name, ic.rel+" ("+ic.framework+", "+mode+")", problem)
			}
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if problems > 0 {
		return fmt.Errorf("vuka doctor: %d problem(s) to fix before python app.py runs", problems)
	}
	return nil
}

// hostPython is the project's Python: its virtualenv's (.venv, venv), the
// active one's, else python3 on PATH; and a note of which it is.
func hostPython(root string) (path, where string) {
	bin, exe := "bin", "python"
	if runtime.GOOS == "windows" {
		bin, exe = "Scripts", "python.exe"
	}
	for _, venv := range []string{".venv", "venv"} {
		if p := filepath.Join(root, venv, bin, exe); fileExists(p) {
			return p, ""
		}
	}
	if v := os.Getenv("VIRTUAL_ENV"); v != "" {
		if p := filepath.Join(v, bin, exe); fileExists(p) {
			return p, ", the active virtualenv"
		}
	}
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, ", on PATH: no virtualenv in the project"
		}
	}
	return "", ""
}

// probePython runs pyProbe with py in root.
func probePython(root, py, config string) (pyInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, py, "-c", pyProbe, config)
	c.Dir = root
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	var info pyInfo
	if err != nil {
		return info, fmt.Errorf("doesn't run: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := json.Unmarshal(bytes.TrimSpace(lastLine(out)), &info); err != nil {
		return info, fmt.Errorf("printed %q, not what vuka doctor asked", strings.TrimSpace(string(out)))
	}
	return info, nil
}

func lastLine(b []byte) []byte {
	b = bytes.TrimRight(b, "\r\n")
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return b[i+1:]
	}
	return b
}

// pyAtLeast reports whether the version v (3.12.1) is min or newer.
func pyAtLeast(v string, min [2]int) bool {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return major > min[0] || major == min[0] && minor >= min[1]
}

// hostBinary finds name as the SDK does: env, else the installed package's
// own copy (a platform wheel's), else PATH, else the Go bin dirs.
func hostBinary(env, name, vukaDir string) (string, string) {
	exe := name
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if v := os.Getenv(env); v != "" {
		p := v
		if !strings.ContainsRune(v, os.PathSeparator) {
			if lp, err := exec.LookPath(v); err == nil {
				p = lp
			}
		}
		if !executable(p) {
			return "", env + "=" + v + ": not an executable file"
		}
		return p + " (" + env + ")", ""
	}
	if vukaDir != "" {
		if p := filepath.Join(vukaDir, "_bin", exe); executable(p) {
			return p, ""
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, ""
	}
	dirs := goBinDirs()
	for _, d := range dirs {
		if p := filepath.Join(d, exe); executable(p) {
			return p, ""
		}
	}
	return "", fmt.Sprintf("%s isn't in the vuka package, on PATH or in %s", name, strings.Join(dirs, " or "))
}

// goBinDirs is where go install puts binaries: $GOBIN, else $GOPATH/bin,
// else ~/go/bin.
func goBinDirs() []string {
	if v := os.Getenv("GOBIN"); v != "" {
		return []string{v}
	}
	gopath := os.Getenv("GOPATH")
	if gopath == "" {
		home, _ := os.UserHomeDir()
		gopath = filepath.Join(home, "go")
	}
	return []string{filepath.Join(filepath.SplitList(gopath)[0], "bin")}
}

func executable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0)
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// hostStylesheet is the app's stylesheet as the SDK finds it: app.css,
// else styles/app.css; "" when it has neither.
func hostStylesheet(root string) string {
	for _, c := range []string{"app.css", filepath.Join("styles", "app.css")} {
		if p := filepath.Join(root, c); fileExists(p) {
			return p
		}
	}
	return ""
}

// checkHostConfig is what is wrong with a host project's vuka.toml: the
// TOML (read by the project's Python when it can), the tables vuka's
// commands read, and [server], the SDK's own.
func checkHostConfig(file string, src []byte, info pyInfo) string {
	if info.TOMLError != "" {
		return info.TOMLError
	}
	if err := load.ParseConfig(file, src, "fmt", func(key, value string, at func(string, ...any) error) error { return nil }); err != nil {
		return err.Error()
	}
	if !info.TOML {
		return ""
	}
	keys := make([]string, 0, len(info.Server))
	for k := range info.Server {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := info.Server[k]
		switch k {
		case "addr":
			if _, ok := v.(string); !ok {
				return fmt.Sprintf("[server] addr is a string: addr = \":8080\", not %v", v)
			}
		case "workers":
			if n, ok := v.(float64); !ok || n != float64(int(n)) || n < 1 {
				return fmt.Sprintf("[server] workers is a whole number of threads, 1 or more: workers = 8, not %v", v)
			}
		default:
			return fmt.Sprintf("unknown key %s in [server]%s; its keys are addr and workers", k, suggest(k, []string{"addr", "workers"}, ""))
		}
	}
	return ""
}
