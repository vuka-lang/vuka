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

	// Members are the members of a field whose value the host knows the
	// shape of (a struct's), by the field's dotted path from the variable:
	// {"nav": ["users", "open"]} lets ctx.shared.nav.users read and
	// ctx.shared.nav.nmae fail. A path absent reads any member.
	Members map[string][]string `json:"members,omitempty"`

	// Scalar is a variable with no members (csrfToken, a string): a read
	// naming one is an error. The built-ins' alone; never in a manifest.
	Scalar bool `json:"-"`
}

// Builtins are the template variables an engine gives every host app
// with no host call: request (the page's path, query and path
// parameters), csrfToken, messages (the visitor's flash messages, a list
// of {level, text}, its members unchecked), page (its title, component
// and route) and ctx (the signed-in visitor: CtxName). A host app's own
// variable can't take one of their names.
//
// The table grows with the engine as it gives more variables.
var Builtins = []ContextVar{
	{Name: "csrfToken", Scalar: true},
	{Name: CtxName, Fields: []string{"shared", "user"}, Personal: true},
	{Name: "messages"},
	{Name: "page", Fields: []string{"component", "route", "title"}},
	{Name: "request", Fields: []string{"params", "path", "query"}},
}

// CtxName is the built-in of the signed-in visitor (vuka-lang/web#217),
// one mental model with a host handler's ctx.user: ctx.user is the user's
// record, null for an anonymous visitor (if ctx.user tests a sign-in),
// ctx.user.name a member of it, ctx.shared.name a member of the app's shared
// data (SharedName), and ctx.can("perm") — the IR's operation
// "can" (CanOp) — whether the user has the perm, matched as the identity
// cap's gates match. The engine fills it from the identity it holds, with
// no host call. The name is reserved in a host build: no state field,
// loop's item or variable of the host's takes it (E0394).
const CtxName = "ctx"

// ChildrenParam is the param a component gets when its template tests
// whether it has content, if children { … }: each call passes whether it
// has some.
const ChildrenParam = "__children"

// CanOp is the operation ctx.can("perm") compiles to: {"op":"can",
// "args":[<the perm>]}, the server's alone (a signal binding takes none).
// With a record, ctx.can("update", order), it is {"op":"can",
// "args":[<the ability>, <the record>]}, which the host answers.
const CanOp = "can"

// SharedName is the template variable the host declares for ctx.shared,
// the app's shared page data: read as ctx.shared.name, never bare.
const SharedName = "shared"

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
		if v.Name == CtxName {
			return fmt.Errorf("%s: ctx is the engine's template built-in, the signed-in visitor (ctx.user, ctx.can(\"perm\")), so no processor takes its name (E0394): name the processor otherwise", at)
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
