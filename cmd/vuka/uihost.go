package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"html"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/vuka-lang/vuka/v2/toolchain/format"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// A host project's copy of a registry component: a template component
// (docs/design/host-engine.md, "Template components"), markup alone, its
// params inferred from what it reads. It is converted from the registry's
// own .vuka.html — the Go component a Go app gets — so the two are one
// source:
//
//   - the struct's fields are the params, lowerCamelCase (Variant is
//     variant; a Go keyword takes an underscore, Type is type_, which a
//     tag still names type="submit"); Children is {children}
//   - a read of a field as zero ("", 0) is its truthiness, so a param
//     left out (null) reads as a Go field left out
//   - cn(…) and a ui.Variants' Class(…) are a class list, class={…},
//     which the host IR merges as ui.MergeClasses does: a variant's value
//     is the item value == "x" && "its classes", its default also taken
//     when the param is empty
//   - a method or function of the header returning a field, or a literal
//     when it is empty (or nil, which omits the attribute: name?={v}), or
//     a literal when a field is set, is inlined as that expression
//   - what only Go has is left out, with the attributes reading it: event
//     handlers passed in (on, onClick), attribute sets (Attrs) and named
//     slots other than Children; the component's doc comment says so.
//
// A component using more than this (a JS command, browser state, a
// script, ui.Teleport) has no host copy yet: the conversion says why.

// hostConversion is a registry component converted for a host project.
type hostConversion struct {
	src     []byte
	params  []string // the params, as a tag writes them
	dropped []string // the Go component's fields the host copy has no param for
}

// hostComponent converts the registry component file (button.vuka.html)
// for a host project.
func hostComponent(file string, src []byte) (*hostConversion, error) {
	header, markup, err := splitHeader(src)
	if err != nil {
		return nil, err
	}
	if i := bytes.Index(markup, []byte("<script")); i >= 0 {
		return nil, errors.New("it has a script of its own, which a host template component can't have yet")
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, header, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	c := &hostConv{
		typeName: transpile.ShapeTypeName(file),
		consts:   map[string]string{},
		variants: map[string]*hostVariants{},
		funcs:    map[string]*ast.FuncDecl{},
		methods:  map[string]*ast.FuncDecl{},
		types:    map[string]string{},
		fields:   map[string]*hostField{},
	}
	if err := c.readHeader(f); err != nil {
		return nil, err
	}
	nodes, err := parseHostMarkup(string(bytes.TrimSpace(markup)))
	if err != nil {
		return nil, err
	}
	var body strings.Builder
	if err := c.writeNodes(&body, nodes); err != nil {
		return nil, err
	}
	out := &hostConversion{}
	for _, fd := range c.order {
		switch {
		case fd.kind == "go" || fd.kind == "slot":
			out.dropped = append(out.dropped, fd.name)
		case fd.kind != "children" && c.read[fd.name]:
			out.params = append(out.params, fd.attr)
		}
	}
	var doc strings.Builder
	doc.WriteString("<!-- ")
	doc.WriteString(c.doc)
	if len(out.params) > 0 {
		doc.WriteString("\n   Params: " + strings.Join(out.params, ", ") + "; each may be left out.")
	}
	for _, name := range c.variantNames {
		doc.WriteString("\n   " + name)
	}
	if len(out.dropped) > 0 {
		doc.WriteString("\n   The Go copy's " + strings.Join(out.dropped, ", ") + " aren't a host template's: written by vuka ui add from the registry's " + file + ".")
	} else {
		doc.WriteString("\n   Written by vuka ui add from the registry's " + file + ".")
	}
	doc.WriteString(" -->\n")
	text := strings.TrimSpace(body.String()) + "\n"
	out.src = []byte(doc.String() + tidyMarkup(text))
	if f, err := format.Template(out.src, ""); err == nil {
		out.src = f
	}
	return out, nil
}

// splitHeader splits a Go-header .vuka.html into its header's Go and its
// markup.
func splitHeader(src []byte) (header, markup []byte, err error) {
	const open, close = "<script lang=\"go\">\n", "\n</script>\n"
	if !bytes.HasPrefix(src, []byte(open)) {
		return nil, nil, errors.New("it has no <script lang=\"go\"> header")
	}
	i := bytes.Index(src, []byte(close))
	if i < 0 {
		return nil, nil, errors.New("its header isn't closed")
	}
	return src[len(open):i], src[i+len(close):], nil
}

// hostField is a field of the component's struct.
type hostField struct {
	name string // as Go names it: Variant
	attr string // as a tag names it: variant
	path string // as the template reads it: variant, type_
	kind string // string, bool, int, children, slot or go (Go's alone)
}

type hostVariants struct {
	base     string
	values   map[string]map[string]string
	defaults map[string]string
}

type hostConv struct {
	typeName     string
	doc          string
	order        []*hostField
	fields       map[string]*hostField
	types        map[string]string // the header's named types: their underlying basic kind
	consts       map[string]string
	variants     map[string]*hostVariants
	variantNames []string // "variant: default, destructive, …" lines for the doc
	funcs        map[string]*ast.FuncDecl
	methods      map[string]*ast.FuncDecl
	read         map[string]bool
	depth        int
}

func (c *hostConv) readHeader(f *ast.File) error {
	c.read = map[string]bool{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					if id, ok := s.Type.(*ast.Ident); ok {
						c.types[s.Name.Name] = id.Name
					}
					if st, ok := s.Type.(*ast.StructType); ok && s.Name.Name == c.typeName {
						c.doc = hostDocText(d.Doc, s.Doc)
						for _, fl := range st.Fields.List {
							for _, n := range fl.Names {
								c.addField(n.Name, fl.Type)
							}
						}
					}
				case *ast.ValueSpec:
					for i, n := range s.Names {
						if i >= len(s.Values) {
							continue
						}
						if d.Tok == token.CONST {
							if v, ok := c.constString(s.Values[i]); ok {
								c.consts[n.Name] = v
							}
							continue
						}
						if v, ok := c.readVariants(s.Values[i]); ok {
							c.variants[n.Name] = v
						}
					}
				}
			}
		case *ast.FuncDecl:
			if d.Recv == nil {
				c.funcs[d.Name.Name] = d
			} else {
				c.methods[d.Name.Name] = d
			}
		}
	}
	if c.order == nil {
		return fmt.Errorf("its header declares no struct %s", c.typeName)
	}
	return nil
}

// docText is a doc comment's first paragraph, without its examples.
func hostDocText(groups ...*ast.CommentGroup) string {
	for _, g := range groups {
		if g == nil {
			continue
		}
		text := g.Text()
		para, _, _ := strings.Cut(text, "\n\n")
		para = strings.TrimSuffix(strings.TrimSpace(para), ":")
		para = strings.Join(strings.Fields(para), " ")
		if !strings.HasSuffix(para, ".") {
			para += "."
		}
		return para
	}
	return ""
}

func (c *hostConv) addField(name string, typ ast.Expr) {
	fd := &hostField{name: name, attr: hostAttrName(name), kind: "go"}
	fd.path = fd.attr
	if token.IsKeyword(fd.path) {
		fd.path += "_"
	}
	switch t := typ.(type) {
	case *ast.Ident:
		basic := t.Name
		if u, ok := c.types[t.Name]; ok {
			basic = u
		}
		switch basic {
		case "string", "bool":
			fd.kind = basic
		case "int", "int64", "float64":
			fd.kind = "int"
		}
	case *ast.SelectorExpr:
		if x, ok := t.X.(*ast.Ident); ok && x.Name == "ui" && t.Sel.Name == "Node" {
			fd.kind = "slot"
			if name == "Children" {
				fd.kind = "children"
			}
		}
	}
	c.order = append(c.order, fd)
	c.fields[name] = fd
}

// attrName is an exported Go name as an attribute names it: ID is id,
// Variant variant.
func hostAttrName(s string) string {
	if strings.ToUpper(s) == s {
		return strings.ToLower(s)
	}
	return lowerFirst(s)
}

// constString is a constant string expression's value: literals, other
// constants, and + of them.
func (c *hostConv) constString(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.Ident:
		s, ok := c.consts[e.Name]
		return s, ok
	case *ast.ParenExpr:
		return c.constString(e.X)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		a, ok := c.constString(e.X)
		if !ok {
			return "", false
		}
		b, ok := c.constString(e.Y)
		return a + b, ok
	}
	return "", false
}

// readVariants is a ui.Variants{…} literal's content.
func (c *hostConv) readVariants(e ast.Expr) (*hostVariants, bool) {
	cl, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	if sel, ok := cl.Type.(*ast.SelectorExpr); !ok || sel.Sel.Name != "Variants" {
		return nil, false
	}
	v := &hostVariants{values: map[string]map[string]string{}, defaults: map[string]string{}}
	for _, el := range cl.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return nil, false
		}
		key, _ := kv.Key.(*ast.Ident)
		if key == nil {
			return nil, false
		}
		switch key.Name {
		case "Base":
			if v.base, ok = c.constString(kv.Value); !ok {
				return nil, false
			}
		case "Variants":
			m, ok := kv.Value.(*ast.CompositeLit)
			if !ok {
				return nil, false
			}
			for _, el := range m.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					return nil, false
				}
				name, ok := c.constString(kv.Key)
				if !ok {
					return nil, false
				}
				vals, ok := c.stringMap(kv.Value)
				if !ok {
					return nil, false
				}
				v.values[name] = vals
			}
		case "Defaults":
			if v.defaults, ok = c.stringMap(kv.Value); !ok {
				return nil, false
			}
		}
	}
	return v, true
}

func (c *hostConv) stringMap(e ast.Expr) (map[string]string, bool) {
	m, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	out := map[string]string{}
	for _, el := range m.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return nil, false
		}
		k, ok := c.constString(kv.Key)
		if !ok {
			return nil, false
		}
		val, ok := c.constString(kv.Value)
		if !ok {
			return nil, false
		}
		out[k] = val
	}
	return out, true
}

// hx is an expression of a host template, converted from the Go
// component's: a constant (cst), or text with its precedence.
type hx struct {
	text  string
	prec  int   // Go's precedence of its operator; 6 for an operand
	cst   *bool // a constant true or false
	null  bool  // nil
	omit  bool  // an attribute it is the value of is left out when it is zero (name?={v})
	drop  bool  // reads what only Go has: what it stands in is left out
	list  []hx  // a class list's values
	field *hostField
}

func cstx(b bool) hx { return hx{cst: &b} }

func (x hx) String() string {
	switch {
	case x.cst != nil:
		return strconv.FormatBool(*x.cst)
	case x.null:
		return "nil"
	case x.list != nil:
		var parts []string
		for _, it := range x.list {
			parts = append(parts, it.String())
		}
		return strings.Join(parts, ", ")
	}
	return x.text
}

func (x hx) paren(prec int) string {
	if x.cst == nil && x.list == nil && !x.null && x.prec < prec {
		return "(" + x.text + ")"
	}
	return x.String()
}

func lit(s string) hx { return hx{text: strconv.Quote(s), prec: 6} }

func (c *hostConv) unsupported(e ast.Expr) error {
	var b bytes.Buffer
	if err := printExpr(&b, e); err != nil {
		return err
	}
	return fmt.Errorf("{%s} has no host template's equivalent", b.String())
}

// expr converts a Go expression of the markup; env holds an inlined
// function's params.
func (c *hostConv) expr(e ast.Expr, env map[string]hx) (hx, error) {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return c.expr(e.X, env)
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, err := strconv.Unquote(e.Value)
			if err != nil {
				return hx{}, err
			}
			return lit(s), nil
		}
		return hx{text: e.Value, prec: 6}, nil
	case *ast.Ident:
		switch e.Name {
		case "true", "false":
			return cstx(e.Name == "true"), nil
		case "nil":
			return hx{null: true}, nil
		}
		if v, ok := env[e.Name]; ok {
			return v, nil
		}
		if fd := c.fields[e.Name]; fd != nil {
			return c.fieldRead(fd), nil
		}
		if s, ok := c.consts[e.Name]; ok {
			return lit(s), nil
		}
	case *ast.SelectorExpr:
		if _, ok := e.X.(*ast.Ident); ok {
			if fd := c.fields[e.Sel.Name]; fd != nil {
				return c.fieldRead(fd), nil
			}
		}
	case *ast.UnaryExpr:
		if e.Op != token.NOT {
			break
		}
		x, err := c.expr(e.X, env)
		if err != nil || x.drop {
			return x, err
		}
		return not(x), nil
	case *ast.BinaryExpr:
		return c.binary(e, env)
	case *ast.CallExpr:
		return c.call(e, env)
	}
	return hx{}, c.unsupported(e)
}

func (c *hostConv) fieldRead(fd *hostField) hx {
	switch fd.kind {
	case "go":
		return hx{drop: true, field: fd}
	case "children":
		return hx{text: "children", prec: 6, field: fd}
	case "slot":
		return hx{drop: true, field: fd}
	}
	c.read[fd.name] = true
	return hx{text: fd.path, prec: 6, field: fd}
}

func not(x hx) hx {
	if x.cst != nil {
		return cstx(!*x.cst)
	}
	if x.null {
		return cstx(true)
	}
	return hx{text: "!" + x.paren(6), prec: 5}
}

// binary converts a comparison or a logical operation. A field compared
// with its zero value is its truthiness, as a param left out is null.
func (c *hostConv) binary(e *ast.BinaryExpr, env map[string]hx) (hx, error) {
	l, err := c.expr(e.X, env)
	if err != nil {
		return hx{}, err
	}
	r, err := c.expr(e.Y, env)
	if err != nil {
		return hx{}, err
	}
	switch e.Op {
	case token.LAND, token.LOR:
		and := e.Op == token.LAND
		// a read of what only Go has is its zero value
		if l.drop {
			l = cstx(false)
		}
		if r.drop {
			r = cstx(false)
		}
		return logical(and, l, r), nil
	case token.EQL, token.NEQ:
		if l.drop || r.drop {
			return hx{drop: true}, nil
		}
		zero := func(x hx) bool { return x.text == `""` || x.text == "0" }
		switch {
		case l.field != nil && zero(r):
			if e.Op == token.EQL {
				return not(l), nil
			}
			return l, nil
		case r.field != nil && zero(l):
			if e.Op == token.EQL {
				return not(r), nil
			}
			return r, nil
		}
		return hx{text: l.paren(4) + " " + e.Op.String() + " " + r.paren(4), prec: 3}, nil
	case token.ADD:
		if l.drop || r.drop {
			return hx{drop: true}, nil
		}
		return hx{text: l.paren(4) + " + " + r.paren(5), prec: 4}, nil
	}
	return hx{}, c.unsupported(e)
}

// logical is l && r or l || r, constants folded.
func logical(and bool, l, r hx) hx {
	if l.cst != nil {
		if *l.cst == and {
			return r
		}
		return l
	}
	if r.cst != nil && *r.cst == and {
		return l
	}
	if and {
		return hx{text: l.paren(2) + " && " + r.paren(2), prec: 2}
	}
	return hx{text: l.paren(1) + " || " + r.paren(1), prec: 1}
}

func (c *hostConv) call(e *ast.CallExpr, env map[string]hx) (hx, error) {
	if e.Ellipsis.IsValid() {
		return hx{}, c.unsupported(e)
	}
	switch fn := e.Fun.(type) {
	case *ast.Ident:
		switch {
		case fn.Name == "string" || c.types[fn.Name] != "":
			if len(e.Args) == 1 {
				return c.expr(e.Args[0], env) // a conversion
			}
		case fn.Name == "cn":
			var list []hx
			for _, a := range e.Args {
				x, err := c.expr(a, env)
				if err != nil {
					return hx{}, err
				}
				if !x.drop {
					list = append(list, x)
				}
			}
			return hx{list: list}, nil
		case c.funcs[fn.Name] != nil:
			return c.inline(c.funcs[fn.Name], e.Args, env)
		}
	case *ast.SelectorExpr:
		x, _ := fn.X.(*ast.Ident)
		switch {
		case x != nil && x.Name == "ui" && fn.Sel.Name == "Has" && len(e.Args) == 1:
			a, err := c.expr(e.Args[0], env)
			if err != nil {
				return hx{}, err
			}
			if a.field != nil && a.field.kind == "children" {
				// a template can't ask whether its call has content:
				// the content's place renders, empty without one
				return cstx(true), nil
			}
			if a.drop {
				return cstx(false), nil
			}
			return a, nil
		case x != nil && c.variants[x.Name] != nil && fn.Sel.Name == "Class":
			return c.variantClass(c.variants[x.Name], e.Args, env)
		case x != nil && c.methods[fn.Sel.Name] != nil:
			return c.inline(c.methods[fn.Sel.Name], e.Args, env)
		}
	}
	return hx{}, c.unsupported(e)
}

// variantClass is a ui.Variants' Class(name, value, …, "class", extra) as
// a class list: the base, each variant named as each of its values
// chosen by the param's value (its default's also when the param is
// empty), the variants left unnamed at their defaults, then the extras —
// ui.Variants.Class's order.
func (c *hostConv) variantClass(v *hostVariants, args []ast.Expr, env map[string]hx) (hx, error) {
	if len(args)%2 != 0 {
		return hx{}, errors.New("a Variants' Class takes names and values in pairs")
	}
	list := []hx{lit(v.base)}
	var extra []hx
	named := map[string]bool{}
	for i := 0; i < len(args); i += 2 {
		name, ok := c.constString(args[i])
		if !ok {
			return hx{}, c.unsupported(args[i])
		}
		val, err := c.expr(args[i+1], env)
		if err != nil {
			return hx{}, err
		}
		if name == "class" {
			if !val.drop {
				extra = append(extra, val)
			}
			continue
		}
		values, ok := v.values[name]
		if !ok {
			return hx{}, fmt.Errorf("the variants have no %q", name)
		}
		named[name] = true
		keys := slices.Sorted(mapKeys(values))
		def := v.defaults[name]
		if def != "" {
			// the default first, then the others sorted
			keys = slices.DeleteFunc(keys, func(k string) bool { return k == def })
			keys = append([]string{def}, keys...)
		}
		var line []string
		for _, k := range keys {
			is := hx{text: val.paren(4) + " == " + strconv.Quote(k), prec: 3}
			if k == def {
				is = logical(false, not(val), is)
				line = append(line, strconv.Quote(k)+" (the default)")
			} else {
				line = append(line, strconv.Quote(k))
			}
			list = append(list, logical(true, is, lit(values[k])))
		}
		c.variantNames = append(c.variantNames, fmt.Sprintf("%s is %s.", val.String(), strings.Join(line, ", ")))
	}
	var defaults []string
	for name := range v.defaults {
		if !named[name] {
			defaults = append(defaults, name)
		}
	}
	sort.Strings(defaults)
	for _, name := range defaults {
		list = append(list, lit(v.values[name][v.defaults[name]]))
	}
	return hx{list: append(list, extra...)}, nil
}

// inline is a call of a function or method of the header, as the
// expression its body computes: one return, or an if returning one value
// and a return of another, in the shapes a component's helpers take.
func (c *hostConv) inline(fd *ast.FuncDecl, args []ast.Expr, env map[string]hx) (hx, error) {
	if c.depth > 8 {
		return hx{}, fmt.Errorf("%s calls itself", fd.Name.Name)
	}
	c.depth++
	defer func() { c.depth-- }()
	inner := map[string]hx{}
	var params []*ast.Ident
	for _, f := range fd.Type.Params.List {
		params = append(params, f.Names...)
	}
	if len(params) != len(args) {
		return hx{}, fmt.Errorf("%s: its call has %d arguments", fd.Name.Name, len(args))
	}
	for i, p := range params {
		x, err := c.expr(args[i], env)
		if err != nil {
			return hx{}, err
		}
		inner[p.Name] = x
	}
	if fd.Type.Results == nil || fd.Body == nil {
		return hx{}, fmt.Errorf("%s returns nothing", fd.Name.Name)
	}
	if res := fd.Type.Results.List; len(res) == 1 {
		if at, ok := res[0].Type.(*ast.ArrayType); ok && at.Len == nil {
			// attributes ([]ui.Attr): what only Go has
			return hx{drop: true}, nil
		}
	}
	stmts := fd.Body.List
	switch {
	case len(stmts) == 1:
		if ret, ok := stmts[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
			return c.expr(ret.Results[0], inner)
		}
	case len(stmts) == 2:
		ifs, ok1 := stmts[0].(*ast.IfStmt)
		ret, ok2 := stmts[1].(*ast.ReturnStmt)
		if !ok1 || !ok2 || ifs.Init != nil || ifs.Else != nil || len(ifs.Body.List) != 1 || len(ret.Results) != 1 {
			break
		}
		thenRet, ok := ifs.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(thenRet.Results) != 1 {
			break
		}
		cond, err := c.expr(ifs.Cond, inner)
		if err != nil {
			return hx{}, err
		}
		a, err := c.expr(thenRet.Results[0], inner)
		if err != nil {
			return hx{}, err
		}
		b, err := c.expr(ret.Results[0], inner)
		if err != nil {
			return hx{}, err
		}
		if cond.drop || a.drop || b.drop {
			return hx{drop: true}, nil
		}
		// if !x { return a }; return x  →  x || a; nil a omits
		if neg, ok := strings.CutPrefix(cond.text, "!"); ok && cond.prec == 5 && neg == b.text {
			if a.null {
				b.omit = true
				return b, nil
			}
			return logical(false, b, a), nil
		}
		// if x { return a }; return nil  →  x && a
		if b.null && cond.cst == nil {
			return logical(true, cond, a), nil
		}
	}
	return hx{}, fmt.Errorf("%s's body has no host template's equivalent", fd.Name.Name)
}

func printExpr(b *bytes.Buffer, e ast.Expr) error {
	return printer.Fprint(b, token.NewFileSet(), e)
}

// The markup, as the conversion reads it: text, tags, holes and if blocks.

type hmNode struct {
	kind  byte // 't' text, '<' a start tag, '>' an end tag, '{' a hole, 'i' an if
	text  string
	tag   string
	attrs []hmAttr
	self  bool     // a start tag closing itself
	cond  string   // an if's
	then  []hmNode // an if's
	els   []hmNode // an if's else, nil without one
}

type hmAttr struct {
	name  string
	kind  byte   // 'b' bare, 's' quoted, 'e' {expression}, 'r' {spread...}
	value string // the quoted value's text, or the expression's
}

// parseHostMarkup reads the markup of a registry component.
func parseHostMarkup(src string) ([]hmNode, error) {
	p := &hmParser{src: src}
	nodes, end, err := p.nodes()
	if err != nil {
		return nil, err
	}
	if end != "" {
		return nil, fmt.Errorf("unexpected %s", end)
	}
	return nodes, nil
}

type hmParser struct {
	src string
	i   int
}

// lineStart reports whether only spaces come before i on its line.
func (p *hmParser) lineStart() bool {
	for j := p.i - 1; j >= 0; j-- {
		switch p.src[j] {
		case ' ', '\t':
			continue
		case '\n':
			return true
		}
		return false
	}
	return true
}

// nodes reads until the end or a closing } (end "}"), or "} else {" (end
// "else").
func (p *hmParser) nodes() ([]hmNode, string, error) {
	var out []hmNode
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, hmNode{kind: 't', text: text.String()})
			text.Reset()
		}
	}
	for p.i < len(p.src) {
		rest := p.src[p.i:]
		switch {
		case p.lineStart() && strings.HasPrefix(rest, "if "):
			flush()
			n, err := p.ifBlock()
			if err != nil {
				return nil, "", err
			}
			out = append(out, n)
		case p.lineStart() && strings.HasPrefix(rest, "}"):
			flush()
			line, _, _ := strings.Cut(rest, "\n")
			p.i += len(line)
			switch strings.Join(strings.Fields(line), " ") {
			case "}":
				return out, "}", nil
			case "} else {":
				return out, "else", nil
			}
			return nil, "", fmt.Errorf("%q has no host template's equivalent here", line)
		case p.lineStart() && (strings.HasPrefix(rest, "for ") || strings.HasPrefix(rest, "switch ")):
			return nil, "", errors.New("a for or switch block isn't converted for a host template yet")
		case strings.HasPrefix(rest, "</"):
			flush()
			end := strings.IndexByte(rest, '>')
			if end < 0 {
				return nil, "", errors.New("an end tag isn't closed")
			}
			out = append(out, hmNode{kind: '>', tag: strings.TrimSpace(rest[2:end])})
			p.i += end + 1
		case rest[0] == '<' && len(rest) > 1 && (unicode.IsLetter(rune(rest[1]))):
			flush()
			n, err := p.startTag()
			if err != nil {
				return nil, "", err
			}
			out = append(out, n)
		case rest[0] == '{':
			flush()
			expr, err := p.braced()
			if err != nil {
				return nil, "", err
			}
			out = append(out, hmNode{kind: '{', text: expr})
		default:
			text.WriteByte(rest[0])
			p.i++
		}
	}
	flush()
	return out, "", nil
}

func (p *hmParser) ifBlock() (hmNode, error) {
	line, _, _ := strings.Cut(p.src[p.i:], "\n")
	t := strings.TrimSpace(line)
	if !strings.HasSuffix(t, "{") {
		return hmNode{}, fmt.Errorf("%q: an if's block starts on its line", line)
	}
	n := hmNode{kind: 'i', cond: strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "if "), "{"))}
	p.i += len(line)
	then, end, err := p.nodes()
	if err != nil {
		return n, err
	}
	n.then = then
	switch end {
	case "}":
	case "else":
		els, end, err := p.nodes()
		if err != nil {
			return n, err
		}
		if end != "}" {
			return n, errors.New("an else block isn't closed")
		}
		n.els = append([]hmNode{}, els...)
	default:
		return n, errors.New("an if block isn't closed")
	}
	return n, nil
}

// braced reads a {…} at p.i, Go strings inside it skipped, and returns
// what is between the braces.
func (p *hmParser) braced() (string, error) {
	start := p.i + 1
	depth := 0
	for p.i < len(p.src) {
		ch := p.src[p.i]
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				p.i++
				return p.src[start : p.i-1], nil
			}
		case '"', '`', '\'':
			end := strings.IndexByte(p.src[p.i+1:], ch)
			for ch == '"' && end >= 0 && p.src[p.i+end] == '\\' {
				next := strings.IndexByte(p.src[p.i+end+2:], ch)
				if next < 0 {
					end = -1
					break
				}
				end += next + 1
			}
			if end < 0 {
				return "", errors.New("a string isn't closed")
			}
			p.i += end + 1
		}
		p.i++
	}
	return "", errors.New("a { isn't closed")
}

func (p *hmParser) startTag() (hmNode, error) {
	p.i++
	start := p.i
	for p.i < len(p.src) && !strings.ContainsRune(" \t\n/>", rune(p.src[p.i])) {
		p.i++
	}
	n := hmNode{kind: '<', tag: p.src[start:p.i]}
	for p.i < len(p.src) {
		for p.i < len(p.src) && strings.ContainsRune(" \t\n", rune(p.src[p.i])) {
			p.i++
		}
		switch {
		case p.i >= len(p.src):
			return n, errors.New("a start tag isn't closed")
		case strings.HasPrefix(p.src[p.i:], "/>"):
			p.i += 2
			n.self = true
			return n, nil
		case p.src[p.i] == '>':
			p.i++
			return n, nil
		case p.src[p.i] == '{':
			expr, err := p.braced()
			if err != nil {
				return n, err
			}
			n.attrs = append(n.attrs, hmAttr{kind: 'r', value: expr})
			continue
		}
		s := p.i
		for p.i < len(p.src) && !strings.ContainsRune(" \t\n=/>", rune(p.src[p.i])) {
			p.i++
		}
		a := hmAttr{name: p.src[s:p.i], kind: 'b'}
		if p.i < len(p.src) && p.src[p.i] == '=' {
			p.i++
			switch {
			case p.i < len(p.src) && p.src[p.i] == '"':
				end := strings.IndexByte(p.src[p.i+1:], '"')
				if end < 0 {
					return n, errors.New("an attribute's value isn't closed")
				}
				a.kind, a.value = 's', p.src[p.i+1:p.i+1+end]
				p.i += end + 2
			case p.i < len(p.src) && p.src[p.i] == '{':
				expr, err := p.braced()
				if err != nil {
					return n, err
				}
				a.kind, a.value = 'e', expr
			default:
				return n, fmt.Errorf("%s's value is quoted or braced", a.name)
			}
		}
		n.attrs = append(n.attrs, a)
	}
	return n, errors.New("a start tag isn't closed")
}

// writeNodes writes the converted markup.
func (c *hostConv) writeNodes(b *strings.Builder, nodes []hmNode) error {
	for _, n := range nodes {
		switch n.kind {
		case 't':
			b.WriteString(n.text)
		case '>':
			b.WriteString("</" + n.tag + ">")
		case '{':
			x, err := c.parse(n.text)
			if err != nil {
				return err
			}
			if !x.drop {
				b.WriteString("{" + x.String() + "}")
			}
		case 'i':
			x, err := c.parse(n.cond)
			if err != nil {
				return err
			}
			if x.drop {
				x = cstx(false)
			}
			switch {
			case x.cst != nil && *x.cst:
				if err := c.writeNodes(b, n.then); err != nil {
					return err
				}
			case x.cst != nil:
				if err := c.writeNodes(b, n.els); err != nil {
					return err
				}
			default:
				b.WriteString("if " + x.String() + " {")
				if err := c.writeNodes(b, n.then); err != nil {
					return err
				}
				if n.els != nil {
					b.WriteString("} else {")
					if err := c.writeNodes(b, n.els); err != nil {
						return err
					}
				}
				b.WriteString("}")
			}
		case '<':
			if err := c.writeTag(b, n); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *hostConv) parse(src string) (hx, error) {
	e, err := parser.ParseExpr(src)
	if err != nil {
		return hx{}, fmt.Errorf("{%s}: %v", src, err)
	}
	return c.expr(e, nil)
}

func (c *hostConv) writeTag(b *strings.Builder, n hmNode) error {
	if strings.Contains(n.tag, ".") || unicode.IsUpper(rune(n.tag[0])) {
		return fmt.Errorf("<%s> isn't converted for a host template yet", n.tag)
	}
	b.WriteString("<" + n.tag)
	for _, a := range n.attrs {
		switch a.name {
		case "show", "transition", "ref":
			return fmt.Errorf("%s= on <%s> has no host template's equivalent yet", a.name, n.tag)
		}
		switch a.kind {
		case 'r':
			continue // attribute sets: Go's alone
		case 'b':
			b.WriteString(" " + a.name)
			continue
		case 's':
			b.WriteString(" " + a.name + `="` + a.value + `"`)
			continue
		}
		x, err := c.parse(a.value)
		if err != nil {
			return err
		}
		switch {
		case x.drop || x.null || x.cst != nil && !*x.cst:
		case x.cst != nil:
			b.WriteString(" " + a.name)
		case x.list != nil:
			b.WriteString(" " + a.name + "={" + x.String() + "}")
		case x.prec == 6 && strings.HasPrefix(x.text, `"`):
			s, _ := strconv.Unquote(x.text)
			b.WriteString(" " + a.name + `="` + html.EscapeString(s) + `"`)
		case x.omit:
			b.WriteString(" " + a.name + "?={" + x.String() + "}")
		default:
			b.WriteString(" " + a.name + "={" + x.String() + "}")
		}
	}
	if n.self {
		b.WriteString(" />")
	} else {
		b.WriteString(">")
	}
	return nil
}

// tidyMarkup drops the blank lines and the trailing spaces the conversion
// leaves where it took out an if's lines.
func tidyMarkup(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(l, " \t")
		if l == "" && len(out) > 0 && out[len(out)-1] == "" {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
