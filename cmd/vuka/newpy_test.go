package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// newPy runs vuka new <dir>/name args… and returns the app's directory and
// what vuka new printed.
func newPy(t *testing.T, name string, args ...string) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	var out bytes.Buffer
	if err := newProject(append([]string{dir}, args...), strings.NewReader(""), &out); err != nil {
		t.Fatalf("vuka new %s: %v\n%s", strings.Join(args, " "), err, out.String())
	}
	return dir, out.String()
}

// tree is every file under dir, slash-separated and sorted.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

func lacks(t *testing.T, path string, nots ...string) {
	t.Helper()
	got := read(t, path)
	for _, n := range nots {
		if strings.Contains(got, n) {
			t.Errorf("%s has %q:\n%s", filepath.Base(path), n, got)
		}
	}
}

var pyTree = []string{
	".gitignore",
	"README.md",
	"app.css",
	"app.py",
	"components/card.vuka.html",
	"layouts/default.vuka.html",
	"layouts/head.vuka.html",
	"pages/index.vuka.html",
	"public/logo.svg",
	"pyproject.toml",
	"tests/test_index.py",
	"vuka.toml",
}

func TestNewPython(t *testing.T) {
	dir, out := newPy(t, "my-app", "--lang", "python")
	if got := tree(t, dir); !slices.Equal(got, pyTree) {
		t.Errorf("tree:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(pyTree, "\n"))
	}
	f := func(rel string) string { return filepath.Join(dir, filepath.FromSlash(rel)) }
	has(t, f("pages/index.vuka.html"),
		"<script lang=\"python\">\nimport vuka\n\n\n@vuka.live(title=\"Home\")\nclass Home(vuka.Live):",
		"    count: int = 0\n", "    def add(self, n: int):\n", `vuka.flash("Back to zero"`,
		"<components.Card title=\"A live counter\">", "{count}", "onClick={add(1)}", "onClick={reset}")
	lacks(t, f("pages/index.vuka.html"), "<Counter", "ui.Island")
	has(t, f("layouts/default.vuka.html"), "{children}", "if messages {", "for _, m := range messages {", "{m.text}", `src="/logo.svg"`, "My App")
	has(t, f("layouts/head.vuka.html"), `<link rel="icon" href="/logo.svg" type="image/svg+xml" />`)
	has(t, f("components/card.vuka.html"), "{title}", "{children}")
	has(t, f("public/logo.svg"), "<svg")
	has(t, f("app.css"), `@import "tailwindcss";`, "@theme {", "--color-brand-500")
	has(t, f("app.py"), "import vuka\n", `vuka.run(name="My App")`, `if __name__ == "__main__":`)
	has(t, f("pyproject.toml"), `name = "my-app"`, `requires-python = ">=3.11"`, `"vuka @ git+https://github.com/vuka-lang/python.git",`,
		"[project.optional-dependencies]", `test = ["pytest>=8", "websockets>=13"]`, "vuka[postgres] or vuka[mysql]", "py-modules = []", `testpaths = ["tests"]`)
	lacks(t, f("pyproject.toml"), "alembic")
	has(t, f("vuka.toml"), "#:schema https://", "[server]\naddr = \":8080\"")
	lacks(t, f("vuka.toml"), "[db]")
	has(t, f(".gitignore"), "/.vuka/", ".venv/", "__pycache__/")
	has(t, f("tests/test_index.py"), "import vuka.testing", "pytestmark = vuka.testing.requires_engine",
		"vuka.testing.start(APP)", `live.click("add", 1)`, `page.find("p.count").text == "0"`, `page.find("title").text == "Home"`)
	lacks(t, f("tests/test_index.py"), "test_island")
	has(t, f("README.md"), "# My App", "pip install -e '.[test]'", "python app.py --dev", "vuka-engine@main")
	for _, s := range []string{"Created " + dir + " (Python): live pages.", "python -m venv .venv", "pip install -e '.[test]'", "python app.py --dev", "pytest", "vuka doctor"} {
		if !strings.Contains(out, s) {
			t.Errorf("the summary lacks %q:\n%s", s, out)
		}
	}
	if strings.Contains(out, "alembic") {
		t.Errorf("no database, yet:\n%s", out)
	}
	// The markup is as vuka fmt lays it out.
	for _, rel := range []string{"pages/index.vuka.html", "layouts/default.vuka.html", "layouts/head.vuka.html", "components/card.vuka.html"} {
		src := []byte(read(t, f(rel)))
		if got, err := formatShape(src); err != nil || !bytes.Equal(got, src) {
			t.Errorf("%s isn't formatted (%v):\n%s", rel, err, got)
		}
	}
}

func TestNewPythonDB(t *testing.T) {
	for db, want := range map[string]struct{ url, req string }{
		"sqlite":   {`url = "sqlite:///app.db"`, `"vuka @ git+`},
		"postgres": {`url = "postgresql://postgres@localhost:5432/shop"`, `"vuka[postgres] @ git+`},
		"pg":       {`url = "postgresql://postgres@localhost:5432/shop"`, `"vuka[postgres] @ git+`},
		"mysql":    {`url = "mysql://root@localhost:3306/shop"`, `"vuka[mysql] @ git+`},
	} {
		dir, out := newPy(t, "shop", "--lang=python", "--db="+db)
		got := tree(t, dir)
		files := slices.Sorted(slices.Values(append(slices.Clone(pyTree), "alembic.ini", "migrations/env.py", "migrations/script.py.mako", "migrations/versions/.gitkeep")))
		if !slices.Equal(got, files) {
			t.Errorf("--db=%s: tree:\n%s", db, strings.Join(got, "\n"))
		}
		f := func(rel string) string { return filepath.Join(dir, filepath.FromSlash(rel)) }
		has(t, f("vuka.toml"), "[db]\n"+want.url)
		has(t, f("pyproject.toml"), want.req, `"alembic>=1.13"`, `"sqlalchemy>=2"`)
		has(t, f("alembic.ini"), "script_location = migrations")
		has(t, f("migrations/env.py"), `os.environ.get("DB_URL")`, `tomllib.load(f).get("db", {}).get("url")`, `"postgresql+psycopg"`, `"mysql+pymysql"`)
		has(t, f("README.md"), "alembic upgrade head")
		if !strings.Contains(out, "alembic upgrade head") {
			t.Errorf("--db=%s: the summary lacks the migration:\n%s", db, out)
		}
		if strings.Contains(out, "Create the database") != (db != "sqlite") {
			t.Errorf("--db=%s: creating the database:\n%s", db, out)
		}
		if db == "sqlite" {
			has(t, f(".gitignore"), "/app.db")
		}
	}
}

func TestNewPythonIslands(t *testing.T) {
	for _, flag := range [][]string{{"--islands"}, {"--islands=yes"}, {"--islands", "yes"}} {
		dir, out := newPy(t, "shop", append([]string{"--lang", "python"}, flag...)...)
		f := func(rel string) string { return filepath.Join(dir, filepath.FromSlash(rel)) }
		want := slices.Sorted(slices.Values(append(slices.Clone(pyTree), "islands/Counter.ts", "tsconfig.json")))
		if got := tree(t, dir); !slices.Equal(got, want) {
			t.Errorf("%v: tree:\n%s", flag, strings.Join(got, "\n"))
		}
		has(t, f("islands/Counter.ts"), "export function mount(el: HTMLElement, props: Props)", "onAdd?: (n: number) => void", "vuka-island.d.ts")
		has(t, f("tsconfig.json"), `"vuka:island": ["./vuka-island"]`)
		has(t, f("pages/index.vuka.html"), "<ui.Island>", `<Counter count={count} label="Add from the browser" onAdd={add} client:load />`)
		has(t, f("tests/test_index.py"), "def test_island(app):", `island.attr("data-vk-island") == "Counter"`)
		has(t, f(".gitignore"), "/vuka-island.d.ts")
		if !strings.Contains(out, "an island in the home page") {
			t.Errorf("%v: summary:\n%s", flag, out)
		}
	}
	dir, _ := newPy(t, "shop", "--lang", "python", "--islands=no")
	if exists(dir, "islands") {
		t.Error("--islands=no wrote islands/")
	}
}

// What --auth adds to the base scaffold (with --db, else SQLite).
var pyAuthFiles = []string{
	"accounts.py",
	"alembic.ini",
	"migrations/env.py",
	"migrations/script.py.mako",
	"migrations/versions/.gitkeep",
	"migrations/versions/0001_create_users.py",
	"pages/account/index.vuka.html",
	"pages/login.vuka.html",
	"pages/register.vuka.html",
	"tests/test_accounts.py",
}

func TestNewPythonAuth(t *testing.T) {
	dir, out := newPy(t, "shop", "--lang", "python", "--auth")
	f := func(rel string) string { return filepath.Join(dir, filepath.FromSlash(rel)) }
	want := slices.Sorted(slices.Values(append(slices.Clone(pyTree), pyAuthFiles...)))
	if got := tree(t, dir); !slices.Equal(got, want) {
		t.Errorf("tree:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// --auth alone takes SQLite.
	has(t, f("vuka.toml"), "[db]\nurl = \"sqlite:///app.db\"")
	has(t, f("pyproject.toml"), `"vuka @ git+`, `"alembic>=1.13"`, `"sqlalchemy>=2"`)
	has(t, f("accounts.py"),
		"hashlib.scrypt(password.encode(), salt=salt, **SCRYPT)", `SCRYPT = {"n": 2**14, "r": 8, "p": 1}`, "os.urandom(16)",
		"hmac.compare_digest(got.hex(), key)", "@vuka.users\ndef load(id: str, users: Users) -> User | None:",
		"@vuka.provide(eager=True)\ndef users_table(database: Database) -> Users:",
		`@vuka.post("/login")`, "vuka.login_wait(email, uid)", "vuka.login_failed(email, uid)", "vuka.sign_in(uid, login=email)",
		`@vuka.post("/logout")`, "vuka.sign_out()", `or url.startswith("//")`, `or path.startswith("//")`, `any(c < " " or c in "\x7f\\" for c in url + path)`)
	has(t, f("migrations/versions/0001_create_users.py"), `revision: str = "0001"`, "down_revision: str | None = None",
		`op.create_table(`, `sa.Column("email", sa.String(255), nullable=False, unique=True)`, `"password_hash"`, `"perms"`, `"created_at"`, `op.drop_table("users")`)
	has(t, f("pages/register.vuka.html"), "from accounts import Users", "def register(self, form: Signup, users: Users):",
		`raise vuka.Invalid(errors, _="Please fix the form")`, `"That email address is already registered"`, "onSubmit={register}", `self.navigate("/login?welcome=true&email="`)
	has(t, f("pages/login.vuka.html"), `then: vuka.Url("next")[str] = ""`, `if error == "invalid" {`, `} else if error == "throttled" {`,
		`method="post"`, `action="/login"`, `value={then}`)
	has(t, f("pages/account/index.vuka.html"), "guards=[vuka.require_user]", "ctx.user.name", `action="/logout"`)
	has(t, f("layouts/default.vuka.html"), `href="/account"`, "if ctx.user {", "{ctx.user.name}", `action="/logout"`, `href="/login"`)
	has(t, f("tests/test_accounts.py"), `command.upgrade(Config(str(APP / "alembic.ini")), "head")`, `env.setenv("DB_URL", "sqlite:///"`,
		"app.as_user(user.id)", "app.sign_out()", `post(app, "/logout", {})`, "def test_register_sign_in_and_out(app):", `"Origin": origin or own`, "def test_other_sites_cant_sign_in_or_out(app):")
	lacks(t, f("tests/test_accounts.py"), "db_truncate")
	has(t, f("README.md"), "## Accounts", "hashlib.scrypt", "vuka.require_user", "accounts.py            users")
	for _, s := range []string{"SQLite with Alembic migrations, sign-in (register, sign in, an account page).", "alembic upgrade head"} {
		if !strings.Contains(out, s) {
			t.Errorf("the summary lacks %q:\n%s", s, out)
		}
	}
	for _, rel := range []string{"pages/register.vuka.html", "pages/login.vuka.html", "pages/account/index.vuka.html", "layouts/default.vuka.html"} {
		src := []byte(read(t, f(rel)))
		if got, err := formatShape(src); err != nil || !bytes.Equal(got, src) {
			t.Errorf("%s isn't formatted (%v):\n%s", rel, err, got)
		}
	}

	// With PostgreSQL: its URL and driver; the tests use the app's database, emptied first.
	dir, _ = newPy(t, "shop", "--lang", "python", "--auth=yes", "--db", "postgres")
	if got := tree(t, dir); !slices.Equal(got, want) {
		t.Errorf("--db postgres: tree:\n%s", strings.Join(got, "\n"))
	}
	has(t, f("vuka.toml"), `url = "postgresql://postgres@localhost:5432/shop"`)
	has(t, f("pyproject.toml"), `"vuka[postgres] @ git+`)
	has(t, f("tests/test_accounts.py"), `vuka.testing.db_truncate("users")`, "DB_URL names, else vuka.toml's [db] url")
	lacks(t, f("tests/test_accounts.py"), `env.setenv("DB_URL"`, "tmp_path_factory")

	// No --auth: none of it.
	dir, _ = newPy(t, "shop", "--lang", "python", "--db", "sqlite")
	for _, rel := range []string{"accounts.py", "pages/login.vuka.html", "migrations/versions/0001_create_users.py", "tests/test_accounts.py"} {
		if exists(dir, rel) {
			t.Errorf("--db alone wrote %s", rel)
		}
	}
	lacks(t, f("layouts/default.vuka.html"), "/account", "ctx.user")
	lacks(t, f("README.md"), "## Accounts")
}

func TestNewPythonRefuses(t *testing.T) {
	for args, msg := range map[string]string{
		"--lang python --auth --db=none": "--auth=yes needs a database",
		"--lang python --auth=maybe":     "--auth=maybe: one of no, yes",
		"--lang python --ui=api":         "--ui is for Go apps",
		"--lang python --frontend=vue":   "--frontend is for Go apps",
		"--lang python --db=oracle":      "--db=oracle: one of none, sqlite, postgres, mysql",
		"--lang python --islands=many":   "--islands=many: one of no, yes",
		"--lang ruby":                    "--lang=ruby: one of go, python",
		"example.com/x --lang python":    "takes a directory alone",
	} {
		dir := filepath.Join(t.TempDir(), "x")
		err := newProject(append([]string{dir}, strings.Fields(args)...), strings.NewReader(""), &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("%s: wrote %s", args, dir)
		}
	}
	// --auth=no is the default; --lang go is the Go scaffold.
	newPy(t, "a", "--lang", "python", "--auth=no")
	s, err := parseNewArgs([]string{"x", "--lang", "go", "--islands"})
	if err != nil || s.given["islands"] != "yes" || s.given["lang"] != "go" {
		t.Errorf("a bare --islands: %+v, %v", s.given, err)
	}
}

// Questions answered in order by scripted lines.
func TestNewPythonAnswers(t *testing.T) {
	s := &pyScaffold{}
	if err := s.answer(map[string]string{}, newPrompter(strings.NewReader("3\n1\n2\n"), &bytes.Buffer{}, false)); err != nil {
		t.Fatal(err)
	}
	if s.DB != "postgres" || s.Auth || !s.Islands {
		t.Errorf("answers: %+v", s)
	}
	// A database, then sign-in.
	var out bytes.Buffer
	s = &pyScaffold{}
	if err := s.answer(map[string]string{}, newPrompter(strings.NewReader("2\n2\n1\n"), &out, false)); err != nil {
		t.Fatal(err)
	}
	if s.DB != "sqlite" || !s.Auth || s.Islands {
		t.Errorf("sign-in: %+v", s)
	}
	if !strings.Contains(out.String(), "? Authentication\n") {
		t.Errorf("no sign-in question:\n%s", out.String())
	}
	// No database: sign-in isn't offered, a note says why.
	out.Reset()
	s = &pyScaffold{}
	if err := s.answer(map[string]string{}, newPrompter(strings.NewReader("1\n1\n"), &out, false)); err != nil {
		t.Fatal(err)
	}
	if s.DB != "" || s.Auth || strings.Contains(out.String(), "? Authentication\n") || !strings.Contains(out.String(), "it keeps its users in the database") {
		t.Errorf("no database: %+v\n%s", s, out.String())
	}
	// --auth asks for the database without none: its first choice is SQLite.
	out.Reset()
	s = &pyScaffold{}
	if err := s.answer(map[string]string{"auth": "yes"}, newPrompter(strings.NewReader("1\n1\n"), &out, false)); err != nil {
		t.Fatal(err)
	}
	if s.DB != "sqlite" || !s.Auth || strings.Contains(out.String(), "None") {
		t.Errorf("--auth: %+v\n%s", s, out.String())
	}
	s = &pyScaffold{}
	if err := s.answer(map[string]string{}, nil); err != nil || s.DB != "" || s.Islands {
		t.Errorf("defaults: %+v, %v", s, err)
	}
}

func TestAddIslandPython(t *testing.T) {
	dir, _ := newPy(t, "shop", "--lang", "python")
	os.MkdirAll(filepath.Join(dir, "pages", "orders"), 0o755)
	out := mustAdd(t, filepath.Join(dir, "pages", "orders"), "island", "Chart")
	has(t, filepath.Join(dir, "islands/Chart.ts"), "interface Props {\n  title: string\n  count?: number\n}", "export function mount(el: HTMLElement, props: Props)", "update(next: Props)")
	has(t, filepath.Join(dir, "tsconfig.json"), `"vuka:island": ["./vuka-island"]`)
	for _, s := range []string{"wrote islands/Chart.ts\nwrote tsconfig.json\n", `<Chart title="Hello" count={3} client:load />`, "vuka-island.d.ts"} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
	out = mustAdd(t, dir, "island", "Clock", "--react")
	has(t, filepath.Join(dir, "islands/Clock.tsx"), "export default function Clock({ title, count = 0 }: Props)")
	if !strings.Contains(out, "npm install react react-dom") || strings.Contains(out, "wrote tsconfig.json") {
		t.Errorf("output:\n%s", out)
	}
	mustAdd(t, dir, "island", "Pie", "--vue")
	has(t, filepath.Join(dir, "islands/Pie.vue"), "defineProps<{ title: string; count?: number }>()")
	out = mustAdd(t, dir, "island", "Gauge", "--dry-run")
	if !strings.Contains(out, "would write islands/Gauge.ts") || exists(dir, "islands/Gauge.ts") {
		t.Errorf("--dry-run:\n%s", out)
	}
	for args, msg := range map[string]string{
		"island Chart":              "islands/Chart.ts exists already",
		"island Chart --svelte":     "an island Chart",
		"island chart":              "upper-case",
		"island Pye --vue --react":  "one framework",
		"island Pye --module notes": "--module is for Go apps",
		"island Pye --dir web":      "--dir is for Go apps",
		"page /orders":              "vuka add page is for Go apps",
		"module notes":              "vuka add module is for Go apps",
	} {
		if _, err := runAdd(t, dir, strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
	mustAdd(t, dir, "island", "Chart", "--force")

	// A Go app's islands stay its island frontend's.
	goApp := islandsApp(t)
	mustAdd(t, goApp, "island", "Gauge", "--no-install")
	has(t, filepath.Join(goApp, "web/islands/Gauge.vue"), "defineProps")
	has(t, filepath.Join(goApp, "components/gauge.vuka.html"), "type Gauge struct")
	if exists(goApp, "islands/Gauge.ts") {
		t.Error("a Go app got a host island")
	}
}

// A project is a host one only outside every Go module.
func TestHostProjectRoot(t *testing.T) {
	dir, _ := newPy(t, "shop", "--lang", "python")
	if got, ok := hostProjectRoot(filepath.Join(dir, "pages")); !ok || got != dir {
		t.Errorf("from pages/: %q, %v", got, ok)
	}
	os.WriteFile(filepath.Join(filepath.Dir(dir), "go.mod"), []byte("module example.com/x\n"), 0o644)
	if got, ok := hostProjectRoot(dir); ok {
		t.Errorf("inside a Go module: %q", got)
	}
	if _, ok := hostProjectRoot(t.TempDir()); ok {
		t.Error("an empty dir")
	}
}

// fakeHost is a Python app whose virtualenv's python prints info (the JSON
// vuka doctor's probe prints), with an engine, a compiler and Tailwind as
// fakes on PATH alone.
func fakeHost(t *testing.T, info string) (dir, bin string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fakes are shell scripts")
	}
	dir, _ = newPy(t, "shop", "--lang", "python", "--islands")
	py := filepath.Join(dir, ".venv", "bin", "python")
	os.MkdirAll(filepath.Dir(py), 0o755)
	os.WriteFile(py, []byte("#!/bin/sh\necho '"+info+"'\n"), 0o755)
	bin = t.TempDir()
	for _, n := range []string{"vuka-engine", "vuka", "tailwindcss"} {
		os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\n"), 0o755)
	}
	t.Setenv("PATH", bin)
	t.Setenv("GOBIN", t.TempDir())
	t.Setenv("VIRTUAL_ENV", "")
	t.Setenv("VUKA_ENGINE_BIN", "")
	t.Setenv("VUKA_BIN", "")
	return dir, bin
}

func TestDoctorHostHealthy(t *testing.T) {
	dir, bin := fakeHost(t, `{"python": "3.12.4", "vuka": "0.1.0", "vuka_dir": "/venv/vuka", "server": {"addr": ":8080", "workers": 4}, "toml": true}`)
	var out bytes.Buffer
	if err := doctor([]string{dir}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, s := range []string{
		"python          3.12.4 (" + filepath.Join(dir, ".venv/bin/python") + ")\n",
		"vuka            0.1.0 (/venv/vuka)\n",
		"engine          " + filepath.Join(bin, "vuka-engine") + "\n",
		"compiler        " + filepath.Join(bin, "vuka") + "\n",
		"tailwind        " + filepath.Join(bin, "tailwindcss") + "\n",
		"vuka.toml       ok\n",
		"island Counter  islands/Counter.ts (vanilla, in-process esbuild)\n",
	} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("doctor lacks %q:\n%s", s, out.String())
		}
	}
	// VUKA_ENGINE_BIN wins, as it does for the SDK.
	t.Setenv("VUKA_ENGINE_BIN", filepath.Join(bin, "vuka"))
	out.Reset()
	if err := doctor([]string{dir}, &out); err != nil || !strings.Contains(out.String(), "engine          "+filepath.Join(bin, "vuka")+" (VUKA_ENGINE_BIN)") {
		t.Errorf("%v:\n%s", err, out.String())
	}
}

func TestDoctorHostBroken(t *testing.T) {
	dir, bin := fakeHost(t, `{"python": "3.10.2", "vuka_error": "ModuleNotFoundError: No module named vuka", "server": {"adr": ":8080"}, "toml": true}`)
	os.Remove(filepath.Join(bin, "tailwindcss"))
	os.Remove(filepath.Join(bin, "vuka"))
	t.Setenv("VUKA_ENGINE_BIN", filepath.Join(bin, "nope"))
	var out bytes.Buffer
	err := doctor([]string{dir}, &out)
	if err == nil || !strings.Contains(err.Error(), "6 problem(s)") {
		t.Errorf("err = %v", err)
	}
	for _, s := range []string{
		"vuka needs Python 3.11 or newer",
		"not importable  ModuleNotFoundError: No module named vuka: pip install -e . in the project's virtualenv",
		"engine    not found       VUKA_ENGINE_BIN=" + filepath.Join(bin, "nope") + ": not an executable file",
		"compiler  not found       vuka isn't in the vuka package, on PATH or in",
		"go install github.com/vuka-lang/vuka/cmd/vuka/v2@main",
		"tailwind  not found       app.css imports tailwindcss",
		"vuka.toml  invalid",
		"unknown key adr in [server] (did you mean addr?)",
	} {
		if !strings.Contains(strings.Join(strings.Fields(out.String()), " "), strings.Join(strings.Fields(s), " ")) {
			t.Errorf("doctor lacks %q:\n%s", s, out.String())
		}
	}

	// A file the project's Python can't read; a [fmt] key vuka doesn't know.
	py := filepath.Join(dir, ".venv", "bin", "python")
	os.WriteFile(py, []byte(`#!/bin/sh
echo '{"python": "3.12.0", "vuka": "0.1.0", "toml_error": "Expected '"'"'='"'"' after a key in a key/value pair (at line 3, column 6)"}'
`), 0o755)
	out.Reset()
	doctor([]string{dir}, &out)
	if !strings.Contains(out.String(), "(at line 3, column 6)") {
		t.Errorf("a TOML error:\n%s", out.String())
	}
	os.WriteFile(py, []byte("#!/bin/sh\necho '{\"python\": \"3.12.0\", \"vuka\": \"0.1.0\"}'\n"), 0o755)
	os.WriteFile(filepath.Join(dir, "vuka.toml"), []byte("[fmt]\nwidht = 90\n"), 0o644)
	out.Reset()
	doctor([]string{dir}, &out)
	if !strings.Contains(out.String(), "unknown key widht in [fmt]") && !strings.Contains(out.String(), "widht") {
		t.Errorf("a [fmt] typo:\n%s", out.String())
	}
	// No Python at all.
	os.RemoveAll(filepath.Join(dir, ".venv"))
	out.Reset()
	doctor([]string{dir}, &out)
	if !strings.Contains(out.String(), "python          none") || !strings.Contains(out.String(), "install Python 3.11 or newer") {
		t.Errorf("no python:\n%s", out.String())
	}
}

func TestPyAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"3.11.0": true, "3.13.1": true, "4.0": true, "3.10.9": false, "2.7.18": false, "x": false} {
		if got := pyAtLeast(v, pyMinVersion); got != want {
			t.Errorf("%s: %v", v, got)
		}
	}
}
