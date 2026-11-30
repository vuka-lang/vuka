package load

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ConfigKind is the kind of a vuka.toml value.
type ConfigKind string

const (
	KindString  ConfigKind = "string"  // a quoted string
	KindBool    ConfigKind = "boolean" // true or false
	KindInt     ConfigKind = "integer" // a bare number
	KindStrings ConfigKind = "array"   // a list of quoted strings on one line: ["a", "b"]
)

// ConfigKey is one key of a vuka.toml table: what the decoder reading it
// accepts, and what the schema and vuka vet say of it.
type ConfigKey struct {
	Name    string
	Kind    ConfigKind
	Default any    // nil: none; the docs say what applies instead
	Doc     string // one line
	Enum    []string
	Min     int // for an integer: the least value, when not 0
	// Required: the table is incomplete without it.
	Required bool
}

// ConfigTable is a table vuka.toml may hold. A name ending in .* is a
// family of tables named by the app: [ui.libraries.<name>].
type ConfigTable struct {
	Name string
	Doc  string
	Keys []ConfigKey
	// Rest is what any other key of the table is: [ui.sources] maps names
	// the app chooses; nil when the keys are Keys alone.
	Rest *ConfigKey
}

// ConfigSchemaURL is where the docs site serves the JSON schema
// ConfigSchema makes; vuka new writes it as vuka.toml's first line.
const ConfigSchemaURL = "https://vuka-lang.github.io/vuka.toml.schema.json"

// OrmDialects are the dialects github.com/vuka-lang/orm/v2 ships, each a
// package of that module a [db] dialects entry links.
var OrmDialects = []string{"mysql", "postgres", "sqlite"}

// ConfigDecls are every table vuka.toml may hold and every key of each:
// the decoders (ParseConfig's callers, vuka ui's) accept these keys and no
// others, `vuka config schema` writes them as a JSON schema, and vuka vet
// checks the file against them.
var ConfigDecls = []ConfigTable{
	{Name: "fmt", Doc: "how vuka fmt and the editor's format-on-save lay out .vuka.html files", Keys: []ConfigKey{
		{Name: "width", Kind: KindInt, Default: 100, Min: 40, Doc: "the column a tag's attributes wrap at; 40 or more"},
		{Name: "tailwind", Kind: KindBool, Default: false, Doc: "sort each static class=\"…\" list in Tailwind's order"},
	}},
	{Name: "compile", Doc: "what the compiler accepts", Keys: []ConfigKey{
		{Name: "implicit_ctx", Kind: KindBool, Default: true, Doc: "a call in markup one context.Context short gets the render's ctx"},
	}},
	{Name: "vet", Doc: "opt-in checks of vuka vet", Keys: []ConfigKey{
		{Name: "wrap_errors", Kind: KindBool, Default: false, Doc: "warn on a bare ? passing on another package's error (W0111)"},
	}},
	{Name: "db", Doc: "the app's database: the orm dialects and migrations the link generator links into each main", Keys: []ConfigKey{
		{Name: "dialects", Kind: KindStrings, Enum: OrmDialects, Doc: "the orm dialects the app opens, each linked as github.com/vuka-lang/orm/v2/<dialect>"},
		{Name: "migrations", Kind: KindString, Default: "migrations", Doc: "the migrations package's directory, relative to the module; linked with every modules/*/migrations"},
	}},
	{Name: "ui", Doc: "where vuka ui writes the app's components", Keys: []ConfigKey{
		{Name: "components", Kind: KindString, Required: true, Doc: "the components' directory, relative to the module: components/ui"},
		{Name: "package", Kind: KindString, Required: true, Doc: "the components' Go package name: design"},
		{Name: "css", Kind: KindString, Doc: "the stylesheet holding the design tokens, relative to the module: styles/app.css"},
		{Name: "style", Kind: KindString, Default: "default", Doc: "the registry's style the tokens and components come in"},
		{Name: "icons", Kind: KindString, Doc: "the [ui.icons.<name>] set a library's components are drawn with; the library's own when unset"},
		{Name: "theme", Kind: KindString, Doc: "the registry's theme whose colours the tokens have; the style's own when unset"},
		{Name: "registry", Kind: KindString, Doc: "another registry: an https:// URL or a directory relative to the module; vuka's own when unset"},
	}},
	{Name: "ui.sources", Doc: "where each directory of the components directory came from, written by vuka ui add",
		Rest: &ConfigKey{Kind: KindString, Doc: "a components directory and the library@version it was read at"}},
	{Name: "ui.upgrading", Doc: "the directories vuka ui upgrade left with conflicts, and the version each is being taken to",
		Rest: &ConfigKey{Kind: KindString, Doc: "a components directory and the library@version it is being upgraded to"}},
	{Name: "ui.icons.*", Doc: "a set of the app's icons, which [ui] icons names", Keys: []ConfigKey{
		{Name: "package", Kind: KindString, Required: true, Doc: "the import path of the app's icon package, relative to the module or full"},
	}, Rest: &ConfigKey{Kind: KindString, Doc: "an icon's role and the exported function of the package drawing it: close = \"Close\""}},
	{Name: "ui.libraries.*", Doc: "a templ component library vuka ui add reads, or a change to one vuka knows", Keys: []ConfigKey{
		{Name: "module", Kind: KindString, Doc: "the library's Go module (or dir)"},
		{Name: "version", Kind: KindString, Doc: "the version of module vuka ui add reads: v1.4.0"},
		{Name: "dir", Kind: KindString, Doc: "a directory holding the module's source in place of module and version, relative to the app's module"},
		{Name: "components", Kind: KindString, Default: "components", Doc: "the module's directory holding a package per component"},
		{Name: "scripts", Kind: KindStrings, Doc: "directories of components holding scripts the components share"},
		{Name: "theme", Kind: KindString, Doc: "a stylesheet whose tokens the app gets the ones it lacks of"},
		{Name: "css", Kind: KindStrings, Doc: "stylesheets the components' classes need, copied beside the app's and imported"},
		{Name: "style", Kind: KindString, Doc: "a stylesheet styling the components' own classes"},
		{Name: "icons", Kind: KindString, Doc: "the directory of components holding the library's icons"},
	}},
}

// ConfigDecl is the declaration of the table named, a family's for a
// named one ([ui.libraries.widgets] is ui.libraries.*).
func ConfigDecl(table string) (*ConfigTable, bool) {
	for i, t := range ConfigDecls {
		if fam, ok := strings.CutSuffix(t.Name, ".*"); ok {
			if name, ok := strings.CutPrefix(table, fam+"."); ok && name != "" && !strings.Contains(name, ".") {
				return &ConfigDecls[i], true
			}
			continue
		}
		if t.Name == table {
			return &ConfigDecls[i], true
		}
	}
	return nil, false
}

// Key is the declaration of the table's key name: Rest's for one the
// table doesn't name.
func (t *ConfigTable) Key(name string) (ConfigKey, bool) {
	for _, k := range t.Keys {
		if k.Name == name {
			return k, true
		}
	}
	if t.Rest != nil {
		k := *t.Rest
		k.Name = name
		return k, true
	}
	return ConfigKey{}, false
}

// KeyNames are the keys the table declares.
func (t *ConfigTable) KeyNames() []string {
	names := make([]string, len(t.Keys))
	for i, k := range t.Keys {
		names[i] = k.Name
	}
	return names
}

// unknownKey is the error for a key table doesn't have.
func (t *ConfigTable) unknownKey(table, key string) string {
	return fmt.Sprintf("unknown key %s in [%s]%s; its keys are %s", key, table, didYouMean(key, t.KeyNames()), strings.Join(t.KeyNames(), ", "))
}

// configTableNames are the tables, a family as [ui.libraries.<name>].
func configTableNames() []string {
	var names []string
	for _, t := range ConfigDecls {
		n, fam := strings.CutSuffix(t.Name, ".*")
		if fam {
			n += ".<name>"
		}
		names = append(names, n)
	}
	return names
}

// unknownTable is the error for a table vuka.toml doesn't have.
func unknownTable(table string) string {
	names := configTableNames()
	listed := make([]string, len(names))
	for i, n := range names {
		listed[i] = "[" + n + "]"
	}
	return fmt.Sprintf("unknown table [%s]%s: the tables are %s and %s", table, didYouMean(table, names),
		strings.Join(listed[:len(listed)-1], ", "), listed[len(listed)-1])
}

// checkValue is "" when value, as written in vuka.toml, is of k's kind and
// in its range, else what is wrong with it.
func (k ConfigKey) checkValue(value string) string {
	switch k.Kind {
	case KindBool:
		if value != "true" && value != "false" {
			return fmt.Sprintf("%s is true or false, not %s", k.Name, value)
		}
	case KindInt:
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Sprintf("%s is a number, not %s", k.Name, value)
		}
		if k.Min != 0 && n < k.Min {
			return fmt.Sprintf("%s is %d or more, not %d", k.Name, k.Min, n)
		}
	case KindString:
		s, err := strconv.Unquote(value)
		if err != nil {
			return fmt.Sprintf("%s is a quoted string: %s = %q", k.Name, k.Name, strings.Trim(value, `"'`))
		}
		if len(k.Enum) > 0 && !slices.Contains(k.Enum, s) {
			return fmt.Sprintf("%s is one of %s, not %q%s", k.Name, strings.Join(k.Enum, ", "), s, didYouMean(s, k.Enum))
		}
	case KindStrings:
		items, err := TOMLStrings(value)
		if err != nil {
			return fmt.Sprintf("%s is a list of quoted strings on one line: %s = [\"a\", \"b\"]", k.Name, k.Name)
		}
		for _, s := range items {
			if len(k.Enum) > 0 && !slices.Contains(k.Enum, s) {
				return fmt.Sprintf("%s holds %s, not %q%s", k.Name, strings.Join(k.Enum, ", "), s, didYouMean(s, k.Enum))
			}
		}
	}
	return ""
}

// TOMLStrings is a TOML array of strings on one line: ["a", "b"].
func TOMLStrings(v string) ([]string, error) {
	inner, ok := strings.CutPrefix(v, "[")
	if inner, ok = strings.CutSuffix(inner, "]"); !ok {
		return nil, fmt.Errorf("not a list")
	}
	out := []string{}
	for _, p := range strings.Split(inner, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		s, err := strconv.Unquote(p)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// didYouMean is " (did you mean x?)" for the name of names nearest s, when
// near enough to be a slip; "" otherwise.
func didYouMean(s string, names []string) string {
	best, bestD := "", 3
	for _, n := range names {
		if d := editDistance(strings.ToLower(s), strings.ToLower(n)); d < bestD {
			best, bestD = n, d
		}
	}
	if best == "" || best == s {
		return ""
	}
	return " (did you mean " + best + "?)"
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
