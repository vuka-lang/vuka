package hostir

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// ContextVar is a template variable of a host app: a name every template
// of the build — page, layout or component — reads with no declaration,
// {site.title}, whose value a context processor of the host computes
// when a render reads it. The manifest's "context" lists the app's own:
//
//	{"name": "site", "fields": ["title", "year"], "personal": false}
//
// Fields are the members a read may name after the variable (site.title),
// when the host knows them (a dataclass's fields); nil when it doesn't (a
// dict), and then any member reads. Personal says the value is one
// visitor's own: a page reading it never shares a broadcast render.
//
// A read is a path like a state read; what it resolves to is decided by
// the template's scope, innermost first: a loop's item, then a field of
// the page's state (or a component's param), then a template variable.
// The IR carries no node of its own for it: the engine resolves the path's
// root the same way.
type ContextVar struct {
	Name     string   `json:"name"`
	Fields   []string `json:"fields,omitempty"`
	Personal bool     `json:"personal,omitempty"`

	// Scalar is a variable with no members (csrfToken, a string): a read
	// naming one is an error. The built-ins' alone; never in a manifest.
	Scalar bool `json:"-"`
}

// Builtins are the template variables an engine gives every host app
// with no host call: request (the page's path, query and path
// parameters), csrfToken, messages (the visitor's flash messages, a list
// of {level, text}, its members unchecked) and page (its title, component
// and route). A host app's own variable can't take one of their names.
//
// The table grows with the engine as it gives more variables.
var Builtins = []ContextVar{
	{Name: "csrfToken", Scalar: true},
	{Name: "messages"},
	{Name: "page", Fields: []string{"component", "route", "title"}},
	{Name: "request", Fields: []string{"params", "path", "query"}},
}

// Builtin is the built-in variable name, if there is one.
func Builtin(name string) (ContextVar, bool) {
	i := slices.IndexFunc(Builtins, func(v ContextVar) bool { return v.Name == name })
	if i < 0 {
		return ContextVar{}, false
	}
	return Builtins[i], true
}

// CheckContext checks an app's own variables, as a manifest's "context"
// lists them: each a name of letters, digits and _ from a letter or _,
// given once, none a built-in's; their fields names too, each once.
func CheckContext(vars []ContextVar) error {
	seen := map[string]bool{}
	for i, v := range vars {
		at := fmt.Sprintf("context[%d]", i)
		switch {
		case !isIdent(v.Name):
			return fmt.Errorf("%s: %q isn't a template variable's name: a letter or _, then letters, digits and _", at, v.Name)
		case seen[v.Name]:
			return fmt.Errorf("%s: a second variable named %s: a variable comes from one processor", at, v.Name)
		}
		if _, ok := Builtin(v.Name); ok {
			return fmt.Errorf("%s: %s is a built-in variable (%s): name the processor otherwise", at, v.Name, BuiltinNames())
		}
		seen[v.Name] = true
		fields := map[string]bool{}
		for _, f := range v.Fields {
			if !isIdent(f) {
				return fmt.Errorf("%s (%s).fields: %q isn't a field's name", at, v.Name, f)
			}
			if fields[f] {
				return fmt.Errorf("%s (%s).fields: %s twice", at, v.Name, f)
			}
			fields[f] = true
		}
	}
	return nil
}

// BuiltinNames is the built-ins' names, sorted and comma-separated.
func BuiltinNames() string {
	names := make([]string, len(Builtins))
	for i, v := range Builtins {
		names[i] = v.Name
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_', 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z':
		case i > 0 && '0' <= c && c <= '9':
		default:
			return false
		}
	}
	return true
}
