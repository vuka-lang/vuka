package load

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/diag"
)

// sample is a value of k's kind that its decoder accepts.
func sample(k ConfigKey) string {
	switch k.Kind {
	case KindBool:
		return "true"
	case KindInt:
		return fmt.Sprint(max(k.Min, 100))
	case KindStrings:
		if len(k.Enum) > 0 {
			return fmt.Sprintf("[%q]", k.Enum[0])
		}
		return `["a"]`
	}
	if len(k.Enum) > 0 {
		return fmt.Sprintf("%q", k.Enum[0])
	}
	return `"migrations"`
}

// TestConfigDeclsDecoded: every key the declarations name for the tables
// this package decodes is one its decoder reads, and a key they don't name
// is refused, so the schema and the decoders can't drift apart.
func TestConfigDeclsDecoded(t *testing.T) {
	decoders := map[string]func(src []byte) error{
		"compile": func(src []byte) error { _, err := ParseCompile("vuka.toml", src); return err },
		"vet":     func(src []byte) error { _, err := ParseCompile("vuka.toml", src); return err },
		"db":      func(src []byte) error { _, err := ParseDB("vuka.toml", src); return err },
	}
	for table, decode := range decoders {
		decl, ok := ConfigDecl(table)
		if !ok {
			t.Fatalf("[%s] isn't declared", table)
		}
		for _, k := range decl.Keys {
			src := fmt.Sprintf("[%s]\n%s = %s\n", table, k.Name, sample(k))
			if err := decode([]byte(src)); err != nil {
				t.Errorf("[%s] %s: %v", table, k.Name, err)
			}
			if ds := CheckConfig("vuka.toml", []byte(src)); len(ds) > 0 {
				t.Errorf("CheckConfig of [%s] %s: %v", table, k.Name, ds)
			}
		}
		src := fmt.Sprintf("[%s]\nundeclared = true\n", table)
		if err := decode([]byte(src)); err == nil || !strings.Contains(err.Error(), "unknown key undeclared in ["+table+"]") {
			t.Errorf("[%s] undeclared: %v", table, err)
		}
	}
	for _, name := range []string{"ui.libraries.widgets", "ui.icons.app", "ui.sources", "ui"} {
		if _, ok := ConfigDecl(name); !ok {
			t.Errorf("[%s] isn't declared", name)
		}
	}
	for _, name := range []string{"ui.libraries", "ui.libraries.a.b", "build", "ui.other"} {
		if _, ok := ConfigDecl(name); ok {
			t.Errorf("[%s] is declared", name)
		}
	}
}

func TestCheckConfig(t *testing.T) {
	src := `#:schema ` + ConfigSchemaURL + `
[fmt]
widht = 90
tailwind = yes

[dbs]

[db]
dialects = ["postgre"]
migrations = migrations

[ui]
package = "design"

[ui.sources]
button = "shadcn-templ@v2"

[ui.icons.app]
package = "components/icons"
close = "Close"
`
	var got []string
	for _, d := range CheckConfig("vuka.toml", []byte(src)) {
		if d.Code != "E0611" || d.Span.File != "vuka.toml" {
			t.Errorf("%+v", d)
		}
		got = append(got, fmt.Sprintf("%d: %s", d.Span.Line, d.Message))
	}
	want := []string{
		"3: unknown key widht in [fmt] (did you mean width?); its keys are width, tailwind",
		"4: [fmt] tailwind is true or false, not yes",
		"6: unknown table [dbs] (did you mean db?): the tables are [fmt], [compile], [vet], [db], [ui], [ui.sources], [ui.upgrading], [ui.icons.<name>] and [ui.libraries.<name>]",
		`9: [db] dialects holds mysql, postgres, sqlite, not "postgre" (did you mean postgres?)`,
		`10: [db] migrations is a quoted string: migrations = "migrations"`,
		"12: [ui] has no components: the components' directory, relative to the module: components/ui",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if ds := CheckConfig("vuka.toml", []byte("width = 90\n[fmt]\n[fmt]\n")); len(ds) != 2 ||
		ds[0].Message != "width is outside a table: write it under its table, [fmt]" || !strings.Contains(ds[1].Message, "opened twice") {
		t.Errorf("%v", ds)
	}
}

func TestParseDB(t *testing.T) {
	db, err := ParseDB("vuka.toml", []byte("[fmt]\nwidth = 90\n\n[db]\ndialects = [\"mysql\", \"postgres\"] # both\nmigrations = \"db/migrations/\"\n"))
	if err != nil || !db.Declared || !slices.Equal(db.Dialects, []string{"mysql", "postgres"}) || db.Migrations != "db/migrations" || db.DialectsLine != 5 || db.MigrationsLine != 6 {
		t.Fatalf("%+v %v", db, err)
	}
	if db, err := ParseDB("vuka.toml", []byte("[fmt]\nwidth = 90\n")); err != nil || db.Declared || db.Migrations != "migrations" {
		t.Fatalf("no [db]: %+v %v", db, err)
	}
	_, err = ParseDB("vuka.toml", []byte("[db]\ndialects = [\"oracle\"]\n"))
	if ds, _ := diag.From(err); len(ds) != 1 || ds[0].Code != "E0507" || ds[0].Span.Line != 2 || !strings.Contains(ds[0].Message, `"oracle"`) {
		t.Errorf("oracle: %v", err)
	}
	for src, want := range map[string]string{
		"[db]\nmigrations = \"../shared\"\n": "vuka.toml:2: migrations is a directory inside the module",
		"[db]\ndialects = \"mysql\"\n":       "vuka.toml:2: dialects is a list of quoted strings",
		"[db]\ndialect = [\"mysql\"]\n":      "vuka.toml:2: unknown key dialect in [db] (did you mean dialects?)",
	} {
		if _, err := ParseDB("vuka.toml", []byte(src)); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q: %v", src, err)
		}
	}
}

// TestDBLinks: [db] links each dialect, the migrations package and each
// modules/*/migrations package holding Go; a declared path that is missing
// is E0508 at its line, the default one simply unlinked.
func TestDBLinks(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "migrations", "0001_initial.go"), "package migrations\n")
	write(t, filepath.Join(root, "modules", "billing", "migrations", "0001_invoices.go"), "package migrations\n")
	write(t, filepath.Join(root, "modules", "notes", "migrations", "doc_test.go"), "package migrations\n")
	write(t, filepath.Join(root, "modules", "notes", "model.go"), "package notes\n")
	links := func(src string) ([]string, error) {
		write(t, filepath.Join(root, ConfigFile), src)
		db, err := LoadDB(nil, root)
		if err != nil {
			return nil, err
		}
		return db.Links(nil, root, "example.com/shop")
	}
	got, err := links("[db]\ndialects = [\"postgres\", \"sqlite\"]\n")
	want := []string{"example.com/shop/migrations", "example.com/shop/modules/billing/migrations", OrmModule + "/postgres", OrmModule + "/sqlite"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v %v, want %v", got, err, want)
	}
	if got, err := links("[fmt]\nwidth = 90\n"); err != nil || got != nil {
		t.Errorf("no [db]: %v %v", got, err)
	}
	_, err = links("[db]\ndialects = [\"mysql\"]\nmigrations = \"db/migrations\"\n")
	if ds, _ := diag.From(err); len(ds) != 1 || ds[0].Code != "E0508" || ds[0].Span.Line != 3 || !strings.Contains(ds[0].Message, "no such directory") {
		t.Errorf("missing path: %v", err)
	}
	os.RemoveAll(filepath.Join(root, "migrations"))
	if got, err := links("[db]\ndialects = [\"mysql\"]\n"); err != nil || !slices.Equal(got, []string{"example.com/shop/modules/billing/migrations", OrmModule + "/mysql"}) {
		t.Errorf("default path missing: %v %v", got, err)
	}
}

// TestVetConfig: vuka vet's check reports a hand import of a dialect [db]
// doesn't declare (W0504), but not one in a test.
func TestVetConfig(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "go.mod"), "module example.com/shop\n")
	write(t, filepath.Join(root, ConfigFile), "[db]\ndialects = [\"postgres\"]\n")
	write(t, filepath.Join(root, "main.vuka"), "package main\n\nimport (\n\t_ \"github.com/vuka-lang/orm/v2/postgres\"\n\t_ \"github.com/vuka-lang/orm/v2/mysql\"\n)\n\nfunc main() {}\n")
	write(t, filepath.Join(root, "main_test.vuka"), "package main\n\nimport _ \"github.com/vuka-lang/orm/v2/sqlite\"\n")
	ds := VetConfig(nil, root, "example.com/shop")
	if len(ds) != 1 || ds[0].Code != "W0504" || ds[0].Span.Line != 5 || !strings.Contains(ds[0].Message, "mysql") {
		t.Fatalf("%v", ds)
	}
	write(t, filepath.Join(root, ConfigFile), "[db]\ndialects = [\"postgres\"]\nmigrations = \"nowhere\"\n")
	if ds := VetConfig(nil, root, "example.com/shop"); len(ds) != 1 || ds[0].Code != "E0508" {
		t.Fatalf("%v", ds)
	}
}

// TestConfigSchema: the schema is JSON naming every declared table and key,
// with the family tables as maps of named tables.
func TestConfigSchema(t *testing.T) {
	var s map[string]any
	if err := json.Unmarshal(ConfigSchema(), &s); err != nil {
		t.Fatal(err)
	}
	props := func(m any) map[string]any { return m.(map[string]any)["properties"].(map[string]any) }
	db := props(s)["db"]
	dialects := props(db)["dialects"].(map[string]any)
	if dialects["type"] != "array" || dialects["items"].(map[string]any)["enum"] == nil || dialects["description"] == "" {
		t.Errorf("[db] dialects: %v", dialects)
	}
	if m := props(db)["migrations"].(map[string]any); m["default"] != "migrations" {
		t.Errorf("[db] migrations: %v", m)
	}
	ui := props(s)["ui"]
	lib := props(ui)["libraries"].(map[string]any)["additionalProperties"]
	if _, ok := props(lib)["module"]; !ok {
		t.Errorf("[ui.libraries.<name>]: %v", lib)
	}
	if icons := props(ui)["icons"].(map[string]any); len(icons["anyOf"].([]any)) != 2 {
		t.Errorf("[ui] icons and [ui.icons.<name>]: %v", icons)
	}
	if w := props(props(s)["fmt"])["width"].(map[string]any); w["default"] != float64(100) || w["minimum"] != float64(40) {
		t.Errorf("[fmt] width: %v", w)
	}
}
