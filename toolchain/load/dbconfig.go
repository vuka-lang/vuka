package load

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
)

// OrmModule is the module whose dialect packages [db] dialects links.
const OrmModule = "github.com/vuka-lang/orm/v2"

// DB is vuka.toml's [db] table: the orm dialects the app opens and its
// migrations package, which the link generator blank-imports into every
// main so neither is a hand-kept import:
//
//	[db]
//	dialects   = ["postgres"]
//	migrations = "migrations"  # relative to the module root
type DB struct {
	File     string // the vuka.toml; "" when there is none
	Declared bool   // the file has a [db] table: nothing is linked without one
	Dialects []string
	// Migrations is the migrations package's slash path relative to the
	// module root; MigrationsLine is 0 when it is the default.
	Migrations     string
	DialectsLine   int
	MigrationsLine int
}

// LoadDB reads the [db] table of the vuka.toml at the module root.
func LoadDB(snap *Snapshot, root string) (DB, error) {
	file := filepath.Join(root, ConfigFile)
	src, err := snap.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return DB{}, nil
		}
		return DB{}, err
	}
	return ParseDB(file, src)
}

// ParseDB reads vuka.toml's [db] table; file names it in errors. A dialect
// orm doesn't ship is E0507 at its line.
func ParseDB(file string, src []byte) (DB, error) {
	db := DB{File: file, Migrations: "migrations"}
	decl, _ := ConfigDecl("db")
	err := parseConfig(file, src, "db", func(key, value string, line int, at func(string, ...any) error) error {
		k, _ := decl.Key(key)
		switch key {
		case "dialects":
			items, err := TOMLStrings(value)
			if err != nil {
				return at("dialects is a list of quoted strings on one line: dialects = [\"postgres\"]")
			}
			for _, d := range items {
				if !slices.Contains(OrmDialects, d) {
					return diag.New("E0507", "[db] dialects names %q, a dialect the orm doesn't ship%s", d, didYouMean(d, OrmDialects)).
						AtLine(file, line).
						WithHelp("the dialects are %s, each the package %s/<dialect>", strings.Join(OrmDialects, ", "), OrmModule)
				}
			}
			db.Dialects, db.DialectsLine = items, line
		case "migrations":
			if msg := k.checkValue(value); msg != "" {
				return at("%s", msg)
			}
			s, _ := strconv.Unquote(value)
			p := path.Clean(filepath.ToSlash(s))
			if s == "" || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") || filepath.IsAbs(s) {
				return at("migrations is a directory inside the module, relative to its root: migrations = \"migrations\"")
			}
			db.Migrations, db.MigrationsLine = p, line
		}
		return nil
	})
	db.Declared = err == nil && hasTable(src, "db")
	return db, err
}

// hasTable reports whether vuka.toml's text opens the table name.
func hasTable(src []byte, name string) bool {
	for _, line := range strings.Split(string(src), "\n") {
		l := strings.TrimSpace(stripTOMLComment(line))
		if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") && strings.TrimSpace(l[1:len(l)-1]) == name {
			return true
		}
	}
	return false
}

// Links are the import paths [db] makes the link generator add to every
// main: each dialect's package, the migrations package, and each
// modules/<name>/migrations package found by convention, so a feature
// package owns its schema history. A migrations path declared but missing,
// or holding no Go package, is E0508 at its line; the default path is
// linked only when it is there.
func (db DB) Links(snap *Snapshot, root, modPath string) ([]string, error) {
	if !db.Declared {
		return nil, nil
	}
	var out []string
	for _, d := range db.Dialects {
		out = append(out, OrmModule+"/"+d)
	}
	dir := filepath.Join(root, filepath.FromSlash(db.Migrations))
	switch {
	case goPackageIn(snap, dir):
		out = append(out, path.Join(modPath, db.Migrations))
	case db.MigrationsLine > 0:
		what := "no such directory"
		if snap.IsDir(dir) {
			what = "a directory holding no Go package"
		}
		return nil, diag.New("E0508", "[db] migrations = %q is %s: the migrations would never be linked", db.Migrations, what).
			AtLine(db.File, db.MigrationsLine).
			WithHelp("name the directory holding the migrations package, relative to the module root, or write the first migration there: go tool orm makemigrations")
	}
	mods, _ := snap.ReadDir(filepath.Join(root, "modules"))
	for _, e := range mods {
		rel := "modules/" + e.Name() + "/migrations"
		if e.IsDir() && rel != db.Migrations && goPackageIn(snap, filepath.Join(root, filepath.FromSlash(rel))) {
			out = append(out, path.Join(modPath, rel))
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// goPackageIn reports whether dir holds a Go or Vuka source file other than
// a test.
func goPackageIn(snap *Snapshot, dir string) bool {
	entries, err := snap.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && (strings.HasSuffix(n, ".go") || strings.HasSuffix(n, ".vuka")) &&
			!strings.HasSuffix(n, "_test.go") && !strings.HasSuffix(n, "_test.vuka") {
			return true
		}
	}
	return false
}
