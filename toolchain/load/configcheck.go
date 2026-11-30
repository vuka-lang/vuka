package load

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vuka-lang/vuka/v2/diag"
)

// CheckConfig is every place vuka.toml's text departs from ConfigDecls, as
// E0611 at its line: a table none declares, a key its table hasn't, a value
// of the wrong kind, a key outside a table, a key written twice, a required
// key missing. The decoders refuse the same, but only when a command reads
// their table; vuka vet checks the whole file at once.
func CheckConfig(file string, src []byte) []diag.Diagnostic {
	var out []diag.Diagnostic
	report := func(line, col, width int, help, format string, args ...any) {
		d := diag.New("E0611", format, args...).At(diag.Span{File: file, Line: line, Col: col, EndCol: col + width})
		if help != "" {
			d.WithHelp("%s", help)
		}
		out = append(out, *d)
	}
	var (
		in      string
		inLine  int
		decl    *ConfigTable
		seen    map[string]bool
		opened  = map[string]int{}
		closeIn = func() {
			if decl == nil {
				return
			}
			for _, k := range decl.Keys {
				if k.Required && !seen[k.Name] {
					report(inLine, 1, len(in)+2, "", "[%s] has no %s: %s", in, k.Name, k.Doc)
				}
			}
		}
	)
	for n, line := range strings.Split(string(src), "\n") {
		l := strings.TrimSpace(stripTOMLComment(line))
		if l == "" {
			continue
		}
		col := strings.Index(line, l) + 1
		if strings.HasPrefix(l, "[") {
			closeIn()
			if !strings.HasSuffix(l, "]") {
				report(n+1, col, len(l), "", "a table's name ends with ]")
				in, decl = "", nil
				continue
			}
			in, inLine, seen = strings.TrimSpace(l[1:len(l)-1]), n+1, map[string]bool{}
			if prev, ok := opened[in]; ok {
				report(n+1, col, len(l), "", "[%s] is opened twice; it was at line %d", in, prev)
			}
			opened[in] = n + 1
			var ok bool
			if decl, ok = ConfigDecl(in); !ok {
				report(n+1, col, len(l), "see "+ConfigSchemaURL+" for every table", "%s", unknownTable(in))
			}
			continue
		}
		key, value, ok := strings.Cut(l, "=")
		if !ok {
			report(n+1, col, len(l), "", "expected key = value")
			continue
		}
		key, value = strings.Trim(strings.TrimSpace(key), `"`), strings.TrimSpace(value)
		switch {
		case in == "":
			report(n+1, col, len(key), "", "%s is outside a table: write it under its table, [%s]", key, tableOf(key))
			continue
		case decl == nil:
			continue // the table is reported
		}
		k, ok := decl.Key(key)
		if !ok {
			report(n+1, col, len(key), "", "%s", decl.unknownKey(in, key))
			continue
		}
		if seen[key] {
			report(n+1, col, len(key), "", "%s is set twice in [%s]", key, in)
		}
		seen[key] = true
		if msg := k.checkValue(value); msg != "" {
			vcol := strings.Index(line, value) + 1
			report(n+1, vcol, len(value), k.Doc, "[%s] %s", in, msg)
		}
	}
	closeIn()
	return out
}

// tableOf is the table declaring key, "<table>" when none or several do.
func tableOf(key string) string {
	var tables []string
	for _, t := range ConfigDecls {
		if slices.Contains(t.KeyNames(), key) {
			tables = append(tables, strings.Replace(t.Name, "*", "<name>", 1))
		}
	}
	if len(tables) == 1 {
		return tables[0]
	}
	return "<table>"
}

// VetConfig is vuka vet's check of the module's vuka.toml: CheckConfig, the
// [db] table's dialects and migrations path (E0507, E0508), and W0504 for a
// main package importing an orm dialect a [db] table doesn't declare. No
// file is nothing to check.
func VetConfig(snap *Snapshot, root, modPath string) []diag.Diagnostic {
	file := filepath.Join(root, ConfigFile)
	src, err := snap.ReadFile(file)
	if err != nil {
		return nil
	}
	out := CheckConfig(file, src)
	if len(out) > 0 {
		return out
	}
	db, err := ParseDB(file, src)
	if err == nil {
		_, err = db.Links(snap, root, modPath)
	}
	if err != nil {
		ds, rest := diag.From(err)
		for _, e := range rest {
			ds = append(ds, *diag.New("E0611", "%v", e).AtLine(file, 1))
		}
		return append(out, ds...)
	}
	if !db.Declared {
		return out
	}
	mains, _ := mainPackages(snap, root)
	for _, m := range mains {
		out = append(out, undeclaredDialects(snap, m.dir, db)...)
	}
	return out
}

// undeclaredDialects is W0504 for each import of an orm dialect in the main
// package at dir that db doesn't declare: the binary opens a database the
// configuration doesn't name. Tests are left out — they often open SQLite
// whatever the app's dialect.
func undeclaredDialects(snap *Snapshot, dir string, db DB) []diag.Diagnostic {
	var out []diag.Diagnostic
	entries, _ := snap.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == LinkGoName || !(strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".vuka")) ||
			strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, "_test.vuka") || strings.HasSuffix(name, "_vuka.go") {
			continue
		}
		file := filepath.Join(dir, name)
		src, err := snap.ReadFile(file)
		if err != nil {
			continue
		}
		for n, line := range strings.Split(string(src), "\n") {
			for _, d := range OrmDialects {
				q := fmt.Sprintf("%q", OrmModule+"/"+d)
				i := strings.Index(line, q)
				if i < 0 || slices.Contains(db.Dialects, d) {
					continue
				}
				out = append(out, *diag.Warn("W0504", "%s imports the orm's %s dialect, which vuka.toml's [db] doesn't declare", name, d).
					At(diag.Span{File: file, Line: n + 1, Col: i + 1, EndCol: i + 1 + len(q)}).
					WithRelated(diag.Span{File: db.File, Line: max(db.DialectsLine, 1), Label: "[db] dialects"}).
					WithHelp("add %q to [db] dialects and drop the import: the link generator links it", d))
			}
		}
	}
	return out
}
