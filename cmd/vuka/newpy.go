package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
	"unicode"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
)

// vuka new --lang python: a host project, a Python app whose pages the vuka
// engine serves (docs/design/host-engine.md). Its files are scaffold/python;
// what follows from the flags is pyScaffold.

// pyScaffold is what vuka new --lang python makes.
type pyScaffold struct {
	Dir     string
	Name    string // the app's name as people read it
	DB      string // sqlite, postgres, mysql; "" for none
	Islands bool
	Auth    bool // sign-in: a users table, register and sign-in pages (needs DB)
}

// The questions vuka new --lang python asks; each choice's key is its flag's value.
var (
	pyDBChoices = []choice{
		{"none", "None", ""},
		{"sqlite", "SQLite", "a file, no server to run"},
		{"postgres", "PostgreSQL", ""},
		{"mysql", "MySQL", ""},
	}
	pyIslandsChoices = []choice{
		{"no", "No", ""},
		{"yes", "Yes, a sample island", "a browser component in the home page; no Node needed"},
	}
	pyAuthChoices = []choice{
		{"no", "No", ""},
		{"yes", "Yes, with register and sign-in pages", "users in the database"},
	}
)

// pyOverlays are the folders of scaffold/python rendered over the app when
// their tag is set, rather than as folders of their own: the files of a
// feature kept together.
var pyOverlays = []string{"auth"}

// vukaPythonRepo is where pip installs vuka from until it is on PyPI.
const vukaPythonRepo = "git+https://github.com/vuka-lang/python.git"

// SchemaURL is vuka.toml's JSON schema, which its first line names.
func (s *pyScaffold) SchemaURL() string { return load.ConfigSchemaURL }

// Package is the app's name as pyproject.toml's [project] name.
func (s *pyScaffold) Package() string {
	n := strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return unicode.ToLower(r)
		}
		return '-'
	}, filepath.Base(filepath.Clean(s.Dir)))
	n = strings.Trim(n, "-")
	for strings.Contains(n, "--") {
		n = strings.ReplaceAll(n, "--", "-")
	}
	if n == "" {
		return "app"
	}
	return n
}

// VukaRequirement is pyproject.toml's requirement of vuka: the extra that
// installs the database's driver, from the repository.
func (s *pyScaffold) VukaRequirement() string {
	switch s.DB {
	case "postgres", "mysql":
		return "vuka[" + s.DB + "] @ " + vukaPythonRepo
	}
	return "vuka @ " + vukaPythonRepo
}

// DBURL is vuka.toml's [db] url for a local database.
func (s *pyScaffold) DBURL() string {
	slug := strings.ReplaceAll(s.Package(), "-", "_")
	switch s.DB {
	case "postgres":
		return "postgresql://postgres@localhost:5432/" + slug
	case "mysql":
		return "mysql://root@localhost:3306/" + slug
	}
	return "sqlite:///app.db"
}

// DBName is the database as people read it.
func (s *pyScaffold) DBName() string {
	return map[string]string{"sqlite": "SQLite", "postgres": "PostgreSQL", "mysql": "MySQL"}[s.DB]
}

func (s *pyScaffold) tags() map[string]bool {
	return map[string]bool{"db": s.DB != "", s.DB: s.DB != "", "islands": s.Islands, "auth": s.Auth}
}

// render is the app's files by slash-separated path.
func (s *pyScaffold) render() (map[string][]byte, error) {
	tags := s.tags()
	files, err := renderPython("scaffold/python", tags, s)
	if err != nil {
		return nil, err
	}
	for _, o := range pyOverlays {
		if !tags[o] {
			continue
		}
		more, err := renderPython("scaffold/python/"+o, tags, s)
		if err != nil {
			return nil, err
		}
		for p, b := range more {
			if _, ok := files[p]; ok {
				return nil, fmt.Errorf("scaffold: %s/%s would replace the base scaffold's %s", o, p, p)
			}
			files[p] = b
		}
	}
	logo, err := scaffoldFS.ReadFile("scaffold/app/static@pages/logo.svg")
	if err != nil {
		return nil, err
	}
	files["public/logo.svg"] = logo
	if s.Islands {
		files["tsconfig.json"] = liveTSConfig()
	}
	return files, nil
}

// renderPython renders the files under root of scaffoldFS as renderTree
// does, but keeps blank lines as the templates have them (PEP 8 puts two
// before a top-level def) and formats only the .vuka.html files.
func renderPython(root string, tags map[string]bool, data any) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(scaffoldFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if root == "scaffold/python" && slices.Contains(pyOverlays, strings.TrimPrefix(p, root+"/")) {
				return fs.SkipDir // rendered over the app by pyScaffold.render
			}
			return nil
		}
		rel := strings.TrimPrefix(p, root+"/")
		out, ok := tagged(strings.TrimSuffix(rel, ".tmpl"), tags)
		if !ok {
			return nil
		}
		b, err := scaffoldFS.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(rel, ".tmpl") {
			t, err := template.New(rel).Delims("{%", "%}").Parse(string(b))
			if err != nil {
				return err
			}
			var buf bytes.Buffer
			if err := t.Execute(&buf, data); err != nil {
				return err
			}
			if b = buf.Bytes(); len(bytes.TrimSpace(b)) == 0 {
				return nil
			}
		}
		if strings.HasSuffix(out, ".vuka.html") {
			if b, err = formatShape(b); err != nil {
				return fmt.Errorf("scaffold: %s: %v", out, err)
			}
		}
		files[out] = b
		return nil
	})
	return files, err
}

// langChoices are the Language question's choices, one per scaffold the
// CLI ships (scaffold/app is Go's, scaffold/python is Python's): a new
// language added here is asked about by itself. Each key is --lang's value;
// langSynonym maps the spellings people also write.
var langChoices = []choice{
	{"go", "Go", "modules, ORM, UI kit"},
	{"python", "Python", "pages the vuka engine serves"},
}

// newLang is --lang's language, one of langChoices' keys; go when the
// flag isn't given.
func newLang(given map[string]string) (string, error) {
	l := langSynonym(strings.ToLower(given["lang"]))
	if l == "" {
		return "go", nil
	}
	var keys []string
	for _, c := range langChoices {
		if c.key == l {
			return l, nil
		}
		keys = append(keys, c.key)
	}
	return "", fmt.Errorf("--lang=%s: one of %s", given["lang"], strings.Join(keys, ", "))
}

// langSynonym is the language a --lang spelling means.
func langSynonym(l string) string {
	switch l {
	case "golang":
		return "go"
	case "py":
		return "python"
	}
	return l
}

// askLang is the Language question: --lang's value when given, else the
// answer, else the first choice (go) — the flow every question follows.
func askLang(given map[string]string, p *prompter) (string, error) {
	if given["lang"] != "" || p == nil {
		return newLang(given)
	}
	i, err := p.choose("Language", langChoices, 0)
	if err != nil {
		return "", err
	}
	return langChoices[i].key, nil
}

// newPython is vuka new --lang python: it asks what no flag says, then
// writes the app.
func newPython(a newArgs, p *prompter, stdout io.Writer) error {
	s := &pyScaffold{Dir: a.s.Dir, Name: a.s.Name}
	err := func() error {
		for _, k := range []string{"ui", "mail", "frontend"} {
			if a.given[k] != "" {
				return fmt.Errorf("--%s is for Go apps: a Python app's pages are pages/*.vuka.html, styled by app.css", k)
			}
		}
		if a.s.Module != filepath.Base(filepath.Clean(a.s.Dir)) {
			return errors.New("vuka new --lang python takes a directory alone: a module path is a Go app's")
		}
		return s.answer(a.given, p)
	}()
	if err == nil && p != nil {
		p.plan(s.what(), s.flagLine())
	}
	if p != nil {
		p.close()
	}
	if err != nil {
		return err
	}
	files, err := s.render()
	if err != nil {
		return err
	}
	kept, err := writeFiles(s.Dir, files)
	if err != nil {
		return err
	}
	for _, k := range kept {
		fmt.Fprintf(stdout, "kept your %s (the scaffold has its own)\n", k)
	}
	s.summary(stdout)
	return nil
}

// answer fills in the choices: a flag's value, else the question's answer
// (with no prompter, the default).
func (s *pyScaffold) answer(given map[string]string, p *prompter) error {
	ask := func(key, question string, choices []choice) (string, error) {
		if v := given[key]; v != "" {
			v = synonym(strings.ToLower(v))
			var keys []string
			for _, c := range choices {
				if c.key == v {
					return v, nil
				}
				keys = append(keys, c.key)
			}
			return "", fmt.Errorf("--%s=%s: one of %s", key, given[key], strings.Join(keys, ", "))
		}
		if p == nil {
			return choices[0].key, nil
		}
		i, err := p.choose(question, choices, 0)
		if err != nil {
			return "", err
		}
		return choices[i].key, nil
	}
	// Sign-in keeps its users in the database: --auth with no --db takes
	// SQLite (or asks which, without none), and --auth with --db=none is
	// refused rather than accounts with nowhere to live.
	auth := synonym(strings.ToLower(given["auth"]))
	switch auth {
	case "", "yes", "no":
	default:
		return fmt.Errorf("--auth=%s: one of no, yes", given["auth"])
	}
	dbChoices := pyDBChoices
	if auth == "yes" {
		if synonym(strings.ToLower(given["db"])) == "none" {
			return errors.New("--auth=yes needs a database: sign-in keeps its users there; --db=sqlite needs no setup, or pass --auth=no")
		}
		dbChoices = pyDBChoices[1:]
	}
	db, err := ask("db", "Database", dbChoices)
	if err != nil {
		return err
	}
	if db != "none" {
		s.DB = db
	}
	if s.DB == "" {
		if auth == "" && p != nil {
			p.note("Authentication", "no: it keeps its users in the database")
		}
	} else {
		a, err := ask("auth", "Authentication", pyAuthChoices)
		if err != nil {
			return err
		}
		s.Auth = a == "yes"
	}
	i, err := ask("islands", "Island sample", pyIslandsChoices)
	if err != nil {
		return err
	}
	s.Islands = i == "yes"
	return nil
}

// what is the app in a phrase: the plan before the files, the summary after.
func (s *pyScaffold) what() string {
	what := "live pages"
	if s.DB != "" {
		what += ", " + s.DBName() + " with Alembic migrations"
	}
	if s.Auth {
		what += ", sign-in (register, sign in, an account page)"
	}
	if s.Islands {
		what += ", an island in the home page"
	}
	return what
}

// flagLine is the vuka new command that answers every question as the
// answers did: the plan shows it so the flags teach themselves.
func (s *pyScaffold) flagLine() string {
	db := s.DB
	if db == "" {
		db = "none"
	}
	return strings.Join([]string{"vuka", "new", s.Dir, "--lang=python",
		"--db=" + db, "--auth=" + yesNo(s.Auth), "--islands=" + yesNo(s.Islands)}, " ")
}

func (s *pyScaffold) summary(w io.Writer) {
	fmt.Fprintf(w, "\nCreated %s (Python): %s.\n", s.Dir, s.what())
	if s.DB == "postgres" || s.DB == "mysql" {
		fmt.Fprintf(w, "\nCreate the database [db] url names in vuka.toml before the first run.\n")
	}
	fmt.Fprintf(w, "\nNext:\n\n\tcd %s\n\tpython -m venv .venv\n\t. .venv/bin/activate\n\tpip install -e '.[test]'\n", s.Dir)
	if s.DB != "" {
		fmt.Fprintf(w, "\talembic upgrade head\n")
	}
	fmt.Fprintf(w, "\tpython app.py --dev       # then open http://localhost:8080\n\tpytest\n")
	fmt.Fprintf(w, "\nvuka from its repository runs the engine and the compiler from PATH or\nthe Go bin dirs; install the engine once:\n\n\tgo install github.com/vuka-lang/web/v2/cmd/vuka-engine@main\n")
	fmt.Fprintf(w, "\nThe stylesheet needs the Tailwind CLI (brew install tailwindcss). vuka doctor\nchecks all of it.\n")
}

// bareBool is args with a bare --name of a yes/no flag (--islands, --auth)
// read as --name=yes, unless the next argument is the flag's value.
func bareBool(args []string, names ...string) []string {
	out := make([]string, 0, len(args))
	for i, a := range args {
		name := strings.TrimLeft(a, "-")
		if strings.HasPrefix(a, "-") && !strings.Contains(a, "=") && slices.Contains(names, name) {
			if i+1 < len(args) && isYesNo(args[i+1]) {
				out = append(out, a)
				continue
			}
			a += "=yes"
		}
		out = append(out, a)
	}
	return out
}

func isYesNo(v string) bool {
	switch synonym(strings.ToLower(v)) {
	case "yes", "no":
		return true
	}
	return false
}
