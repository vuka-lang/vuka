package embedimports

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"reflect"
	"sort"
	"strings"
)

// ShareTarget names the function that computes an app's shared page data:
// the declared function Name of package Pkg, or, with Name empty, the
// function literal at offset Off of File (a file of Pkg).
type ShareTarget struct {
	Pkg, Name string
	File      string
	Off       int
}

// Shape is what a share function returns, as far as its source says: the
// keys of ctx.shared, and the members of a value whose type has fields,
// by dotted path ("" the top). Why says what stopped the analysis, when
// Members is nil.
type Shape struct {
	Members map[string][]string
	Why     string
}

const shapeDepth = 4

// AnalyzeShare reads the function t names, in a set holding its package
// (Load), for the map it returns.
//
// Every return that isn't nil must give a map literal with constant keys —
// directly, or through a local variable assigned once from such a literal
// and otherwise written only as v[key] = value with a constant key. A
// value's static type gives its members when it is a struct (as JSON names
// it); a map, slice, interface or a type that marshals itself has none to
// check.
func AnalyzeShare(set *Set, t ShareTarget) *Shape {
	p := set.Pkgs[t.Pkg]
	if p == nil {
		return &Shape{Why: fmt.Sprintf("package %s isn't loaded: %s", t.Pkg, set.Errors[t.Pkg])}
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range p.Files {
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if f == nil {
			return &Shape{Why: fmt.Sprintf("%s doesn't parse: %v", name, err)}
		}
		files = append(files, f)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: setImporter{set}, Error: func(error) {}, FakeImportC: true}
	_, _ = conf.Check(t.Pkg, fset, files, info)
	var body *ast.BlockStmt
	var name string
	for _, f := range files {
		if t.Name == "" && fset.Position(f.Pos()).Filename != t.File {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if t.Name != "" && n.Recv == nil && n.Name.Name == t.Name {
					body, name = n.Body, n.Name.Name
				}
			case *ast.FuncLit:
				if t.Name == "" && fset.Position(n.Pos()).Offset == t.Off {
					body, name = n.Body, "the function literal"
				}
			}
			return body == nil
		})
	}
	if body == nil {
		return &Shape{Why: fmt.Sprintf("the share function %s.%s isn't in the package's files", t.Pkg, t.Name)}
	}
	c := &shareReader{info: info, fset: fset, name: name, body: body, members: map[string]map[string]bool{}}
	if err := c.run(); err != nil {
		return &Shape{Why: err.Error()}
	}
	out := map[string][]string{}
	for at, set := range c.members {
		names := make([]string, 0, len(set))
		for n := range set {
			names = append(names, n)
		}
		sort.Strings(names)
		out[at] = names
	}
	if len(out[""]) == 0 {
		return &Shape{Why: name + " returns no key"}
	}
	return &Shape{Members: out}
}

type shareReader struct {
	info    *types.Info
	fset    *token.FileSet
	name    string
	body    *ast.BlockStmt
	members map[string]map[string]bool
}

func (c *shareReader) at(n ast.Node) string {
	p := c.fset.Position(n.Pos())
	return fmt.Sprintf("%s:%d", p.Filename, p.Line)
}

func (c *shareReader) add(path, name string) {
	if c.members[path] == nil {
		c.members[path] = map[string]bool{}
	}
	c.members[path][name] = true
}

func (c *shareReader) run() error {
	c.members[""] = map[string]bool{}
	var rets []*ast.ReturnStmt
	ast.Inspect(c.body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			rets = append(rets, n)
		}
		return true
	})
	if len(rets) == 0 {
		return fmt.Errorf("%s never returns", c.name)
	}
	for _, r := range rets {
		if len(r.Results) == 0 {
			return fmt.Errorf("%s: a bare return, which the analysis can't follow", c.at(r))
		}
		e := ast.Unparen(r.Results[0])
		if tv, ok := c.info.Types[e]; ok && tv.IsNil() {
			continue
		}
		switch e := e.(type) {
		case *ast.CompositeLit:
			if err := c.literal(e, ""); err != nil {
				return err
			}
		case *ast.Ident:
			if err := c.variable(e); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s: %s returns a value that isn't a map literal or a local variable of one, which the analysis can't follow", c.at(e), c.name)
		}
	}
	return nil
}

func (c *shareReader) constKey(e ast.Expr) (string, bool) {
	tv, ok := c.info.Types[e]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(tv.Value), true
}

func isStringMap(t types.Type) bool {
	m, ok := t.Underlying().(*types.Map)
	if !ok {
		return false
	}
	b, ok := m.Key().Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// literal reads a map literal's keys as the members at path.
func (c *shareReader) literal(lit *ast.CompositeLit, path string) error {
	t := c.info.TypeOf(lit)
	if t == nil || !isStringMap(t) {
		return fmt.Errorf("%s: a literal that isn't a map with string keys", c.at(lit))
	}
	for _, e := range lit.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return fmt.Errorf("%s: an element with no key", c.at(e))
		}
		k, ok := c.constKey(kv.Key)
		if !ok {
			return fmt.Errorf("%s: a key that isn't a constant string, so the keys can't be known", c.at(kv.Key))
		}
		c.add(path, k)
		c.value(kv.Value, join(path, k), 1)
	}
	return nil
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

// value registers what the expression's type says of the members at path.
func (c *shareReader) value(e ast.Expr, path string, depth int) {
	if lit, ok := ast.Unparen(e).(*ast.CompositeLit); ok {
		if t := c.info.TypeOf(lit); t != nil && isStringMap(t) && depth < shapeDepth {
			keys := true
			for _, el := range lit.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					keys = false
					break
				}
				if _, ok := c.constKey(kv.Key); !ok {
					keys = false
					break
				}
			}
			if keys {
				c.members[path] = map[string]bool{}
				for _, el := range lit.Elts {
					kv := el.(*ast.KeyValueExpr)
					k, _ := c.constKey(kv.Key)
					c.add(path, k)
					c.value(kv.Value, join(path, k), depth+1)
				}
				return
			}
		}
	}
	if t := c.info.TypeOf(e); t != nil {
		c.shape(t, path, depth, map[*types.Named]bool{})
	}
}

// shape registers a struct type's JSON members at path, and those of its
// struct fields below it.
func (c *shareReader) shape(t types.Type, path string, depth int, seen map[*types.Named]bool) {
	if depth > shapeDepth {
		return
	}
	for {
		p, ok := t.(*types.Pointer)
		if !ok {
			break
		}
		t = p.Elem()
	}
	if n, ok := t.(*types.Named); ok {
		if seen[n] || marshals(n) {
			return
		}
		seen[n] = true
		defer delete(seen, n)
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return
	}
	fields := jsonFields(st)
	if c.members[path] == nil {
		c.members[path] = map[string]bool{}
	}
	for _, f := range fields {
		c.add(path, f.name)
		c.shape(f.typ, join(path, f.name), depth+1, seen)
		if len(c.members[join(path, f.name)]) == 0 {
			delete(c.members, join(path, f.name))
		}
	}
}

type jsonField struct {
	name string
	typ  types.Type
}

// jsonFields are a struct's fields as encoding/json names them: exported,
// renamed by the tag, an untagged embedded struct's promoted.
func jsonFields(st *types.Struct) []jsonField {
	var out []jsonField
	for i := range st.NumFields() {
		f := st.Field(i)
		tag := reflect.StructTag(st.Tag(i)).Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name == "-" && tag == "-" {
			continue
		}
		if f.Embedded() && name == "" {
			t := f.Type()
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if inner, ok := t.Underlying().(*types.Struct); ok {
				out = append(out, jsonFields(inner)...)
				continue
			}
		}
		if !f.Exported() {
			continue
		}
		if name == "" {
			name = f.Name()
		}
		out = append(out, jsonField{name, f.Type()})
	}
	return out
}

// variable reads a returned local variable: one literal it is assigned
// from once, and the constant-key writes to it.
func (c *shareReader) variable(id *ast.Ident) error {
	obj := c.info.Uses[id]
	if obj == nil {
		return fmt.Errorf("%s: %s isn't a variable of the function", c.at(id), id.Name)
	}
	var init *ast.CompositeLit
	inits := 0
	var problem error
	parents := map[ast.Node]ast.Node{}
	var stack []ast.Node
	ast.Inspect(c.body, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if len(stack) > 0 {
			parents[n] = stack[len(stack)-1]
		}
		stack = append(stack, n)
		return true
	})
	ast.Inspect(c.body, func(n ast.Node) bool {
		if problem != nil {
			return false
		}
		switch n := n.(type) {
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if li, ok := l.(*ast.Ident); ok && (c.info.Defs[li] == obj || c.info.Uses[li] == obj) {
					if len(n.Lhs) != len(n.Rhs) {
						problem = fmt.Errorf("%s: %s is assigned from a call", c.at(n), id.Name)
						return false
					}
					lit, ok := ast.Unparen(n.Rhs[i]).(*ast.CompositeLit)
					if !ok {
						problem = fmt.Errorf("%s: %s is assigned something that isn't a map literal", c.at(n), id.Name)
						return false
					}
					init = lit
					inits++
				}
				if ix, ok := l.(*ast.IndexExpr); ok {
					if xi, ok := ix.X.(*ast.Ident); ok && c.info.Uses[xi] == obj {
						k, ok := c.constKey(ix.Index)
						if !ok {
							problem = fmt.Errorf("%s: %s is written under a key that isn't a constant string", c.at(ix), id.Name)
							return false
						}
						c.add("", k)
						if i < len(n.Rhs) && len(n.Lhs) == len(n.Rhs) {
							c.value(n.Rhs[i], k, 1)
						}
					}
				}
			}
		case *ast.ValueSpec:
			for i, nm := range n.Names {
				if c.info.Defs[nm] != obj {
					continue
				}
				if i < len(n.Values) {
					if lit, ok := ast.Unparen(n.Values[i]).(*ast.CompositeLit); ok {
						init = lit
						inits++
					} else {
						problem = fmt.Errorf("%s: %s is declared with something that isn't a map literal", c.at(n), id.Name)
					}
				} else {
					inits++
				}
			}
		case *ast.Ident:
			if c.info.Uses[n] != obj {
				return true
			}
			switch p := parents[n].(type) {
			case *ast.ReturnStmt:
			case *ast.IndexExpr:
				if _, ok := c.constKey(p.Index); !ok {
					problem = fmt.Errorf("%s: %s is read under a key that isn't a constant string", c.at(p), id.Name)
				}
			case *ast.AssignStmt:
				for _, l := range p.Lhs {
					if l == ast.Expr(n) {
						return true
					}
				}
				problem = fmt.Errorf("%s: %s is used as a value, so keys may be added by what it is passed to", c.at(n), id.Name)
			default:
				problem = fmt.Errorf("%s: %s is used as a value, so keys may be added by what it is passed to", c.at(n), id.Name)
			}
		}
		return true
	})
	if problem != nil {
		return problem
	}
	if inits != 1 {
		return fmt.Errorf("%s: %s isn't assigned exactly once from a map literal", c.at(id), id.Name)
	}
	if init != nil {
		if err := c.literal(init, ""); err != nil {
			return err
		}
	}
	return nil
}
