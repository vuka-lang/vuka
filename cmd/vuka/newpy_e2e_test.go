package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The Python scaffold runs as generated: vuka new --lang python, a
// virtualenv with the vuka package (VUKA_PYTHON, a local checkout, else
// its repository), and the generated tests against an engine and a
// compiler built from source (VUKA_WEB, a local checkout of web, else its
// repository; the compiler is this package). Then vuka add island places
// an island the tests still pass with, vuka doctor finds the project
// healthy, --db=sqlite's migrations apply, and an --auth --islands app
// migrates, passes its tests (register, sign in, the gated page, sign
// out, other sites refused) and is healthy to vuka doctor.
func TestNewPythonEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the engine, installs vuka into a virtualenv and runs the app's tests")
	}
	if runtime.GOOS == "windows" {
		t.Skip("vuka.run serves over a unix socket")
	}
	py := findPython(t)
	if c, err := net.DialTimeout("tcp", "pypi.org:443", 5*time.Second); err != nil {
		t.Skipf("no network for pip: %v", err)
	} else {
		c.Close()
	}
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	var log strings.Builder
	defer func() {
		if t.Failed() || testing.Verbose() {
			t.Logf("transcript:\n%s", log.String())
		}
	}()
	exec1 := func(must bool, in string, env []string, name string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		c := exec.CommandContext(ctx, name, args...)
		c.Dir = in
		c.Env = append(os.Environ(), append([]string{"GOWORK=off", "PIP_DISABLE_PIP_VERSION_CHECK=1"}, env...)...)
		out, err := c.CombinedOutput()
		rel, err := filepath.Rel(dir, in)
		if err != nil || strings.HasPrefix(rel, "..") {
			rel = in
		}
		log.WriteString("$ (" + rel + ") " + filepath.Base(name) + " " + strings.Join(args, " ") + "\n" + string(out))
		if err != nil && must {
			t.Fatalf("%s %s: %v\n%s", filepath.Base(name), strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	run := func(in string, env []string, name string, args ...string) string {
		t.Helper()
		return exec1(true, in, env, name, args...)
	}

	bin := filepath.Join(dir, "bin")
	vuka := filepath.Join(bin, "vuka")
	engine := filepath.Join(bin, "vuka-engine")
	wd, _ := os.Getwd()
	run(wd, nil, "go", "build", "-o", vuka, ".")
	web := os.Getenv("VUKA_WEB")
	if web == "" {
		web = filepath.Join(dir, "web")
		run(dir, nil, "git", "clone", "-q", "--depth", "1", "https://github.com/vuka-lang/web.git", web)
	}
	run(web, nil, "go", "build", "-o", engine, "./cmd/vuka-engine")
	pkg := os.Getenv("VUKA_PYTHON")
	if pkg == "" {
		pkg = vukaPythonRepo
	}
	binEnv := []string{"VUKA_ENGINE_BIN=" + engine, "VUKA_BIN=" + vuka, "PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}

	out := run(dir, nil, vuka, "new", "shop", "--lang", "python", "--islands")
	if !strings.Contains(out, "python app.py --dev") {
		t.Errorf("vuka new:\n%s", out)
	}
	app := filepath.Join(dir, "shop")
	venvPy := filepath.Join(app, ".venv", "bin", "python")
	run(app, nil, py, "-m", "venv", ".venv")
	// vuka from the checkout (pyproject's requirement names the repository:
	// --no-deps keeps pip from fetching it again), then the app.
	run(app, nil, venvPy, "-m", "pip", "install", "-q", pkg, "pytest>=8", "websockets>=13")
	run(app, nil, venvPy, "-m", "pip", "install", "-q", "--no-deps", "-e", ".")
	out = run(app, binEnv, venvPy, "-m", "pytest", "-q", "-rs")
	if !strings.Contains(out, "3 passed") {
		t.Errorf("the generated tests:\n%s", out)
	}

	// An island added and placed in the page: the tests still pass, the
	// page compiled against it.
	run(app, binEnv, vuka, "add", "island", "Chart")
	page := filepath.Join(app, "pages", "index.vuka.html")
	src := read(t, page)
	src = strings.Replace(src, "  </ui.Island>", "  </ui.Island>\n    <Chart title=\"Clicks\" count={count} client:load />", 1)
	os.WriteFile(page, []byte(src), 0o644)
	out = run(app, binEnv, venvPy, "-m", "pytest", "-q", "-rs")
	if !strings.Contains(out, "3 passed") {
		t.Errorf("with the island:\n%s", out)
	}

	// (Tailwind may be missing here: a problem doctor reports, not this test's.)
	out = exec1(false, app, binEnv, vuka, "doctor")
	for _, s := range []string{"python ", "vuka ", "engine          " + engine + " (VUKA_ENGINE_BIN)", "vuka.toml       ok", "island Chart", "island Counter"} {
		if !strings.Contains(out, s) {
			t.Errorf("vuka doctor lacks %q:\n%s", s, out)
		}
	}

	// --db=sqlite: Alembic's migrations write and apply.
	out = run(dir, nil, vuka, "new", "notes", "--lang", "python", "--db", "sqlite")
	db := filepath.Join(dir, "notes")
	dbPy := filepath.Join(db, ".venv", "bin", "python")
	run(db, nil, py, "-m", "venv", ".venv")
	run(db, nil, dbPy, "-m", "pip", "install", "-q", "alembic>=1.13", "sqlalchemy>=2")
	alembic := filepath.Join(db, ".venv", "bin", "alembic")
	run(db, nil, alembic, "revision", "-m", "create notes")
	run(db, nil, alembic, "upgrade", "head")
	if !exists(db, "app.db") {
		t.Error("alembic upgrade head made no app.db")
	}

	// --auth --islands: the users table migrates, the generated tests pass.
	run(dir, nil, vuka, "new", "accts", "--lang", "python", "--auth", "--islands")
	acc := filepath.Join(dir, "accts")
	accPy := filepath.Join(acc, ".venv", "bin", "python")
	run(acc, nil, py, "-m", "venv", ".venv")
	run(acc, nil, accPy, "-m", "pip", "install", "-q", pkg, "pytest>=8", "websockets>=13", "alembic>=1.13", "sqlalchemy>=2")
	run(acc, nil, accPy, "-m", "pip", "install", "-q", "--no-deps", "-e", ".")
	run(acc, nil, filepath.Join(acc, ".venv", "bin", "alembic"), "upgrade", "head")
	if !exists(acc, "app.db") {
		t.Error("--auth: alembic upgrade head made no app.db")
	}
	out = exec1(false, acc, binEnv, accPy, "-m", "pytest", "-q", "-rs")
	if strings.Contains(out, "[db] is the Go build's") {
		// vuka-lang/web#207: an engine refusing [db] in a host app's
		// vuka.toml runs no app with a database.
		t.Skip("this vuka-engine refuses [db] in a host app's vuka.toml (vuka-lang/web#207)")
	}
	if !strings.Contains(out, "11 passed") {
		t.Errorf("--auth: the generated tests:\n%s", out)
	}
	out = exec1(false, acc, binEnv, vuka, "doctor")
	for _, s := range []string{"python ", "vuka ", "engine          " + engine + " (VUKA_ENGINE_BIN)", "vuka.toml       ok", "island Counter"} {
		if !strings.Contains(out, s) {
			t.Errorf("--auth: vuka doctor lacks %q:\n%s", s, out)
		}
	}
}

// findPython is a Python 3.11 or newer on PATH that makes virtualenvs,
// else the test skips.
func findPython(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"python3.13", "python3.12", "python3.11", "python3"} {
		p, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if exec.Command(p, "-c", "import sys, venv, ensurepip; sys.exit(sys.version_info < (3, 11))").Run() == nil {
			return p
		}
	}
	t.Skip("no Python 3.11 or newer with venv on PATH")
	return ""
}
