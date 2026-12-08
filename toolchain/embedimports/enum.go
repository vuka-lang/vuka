package embedimports

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"sort"
	"strings"
)

// Enum is the constants a defined type's package declares of it: a quoted
// value on a prop of the type is one of them (docs/ui/components.md, "Props
// Taking a Type's Constants"), unless the type is open (//vuka:open in its
// doc comment) or declares none.
type Enum struct {
	Type   string // as a message names it: pkg.Name
	Values []EnumValue
	Open   bool
}

// EnumValue is a constant: its name, and its value (a string, or a whole
// number as float64).
type EnumValue struct {
	Name  string
	Value any
}

// EnumOf reads the type name of the package at pkgPath out of set; nil
// for a type that isn't a defined string or integer, or declares no
// constant.
func EnumOf(set *Set, pkgPath, name string) *Enum {
	p := set.Pkgs[pkgPath]
	if p == nil || p.Types == nil {
		return nil
	}
	tn, _ := p.Types.Scope().Lookup(name).(*types.TypeName)
	if tn == nil {
		return nil
	}
	named, _ := tn.Type().(*types.Named)
	if named == nil {
		return nil
	}
	basic, _ := named.Underlying().(*types.Basic)
	if basic == nil || basic.Info()&(types.IsString|types.IsInteger) == 0 {
		return nil
	}
	var consts []*types.Const
	scope := p.Types.Scope()
	for _, n := range scope.Names() {
		if k, ok := scope.Lookup(n).(*types.Const); ok && k.Exported() && types.Identical(k.Type(), named) {
			consts = append(consts, k)
		}
	}
	if len(consts) == 0 {
		return nil
	}
	sort.SliceStable(consts, func(i, j int) bool { return consts[i].Pos() < consts[j].Pos() })
	en := &Enum{Type: p.Name + "." + name, Open: isOpen(p, name)}
	for _, k := range consts {
		v := k.Val()
		switch v.Kind() {
		case constant.String:
			en.Values = append(en.Values, EnumValue{k.Name(), constant.StringVal(v)})
		case constant.Int:
			n, ok := constant.Int64Val(v)
			if !ok {
				return nil
			}
			en.Values = append(en.Values, EnumValue{k.Name(), float64(n)})
		}
	}
	return en
}

// isOpen reports whether the doc comment of the type name has a
// //vuka:open line.
func isOpen(p *Package, name string) bool {
	fset := token.NewFileSet()
	for _, f := range p.Files {
		file, err := parser.ParseFile(fset, f, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, d := range file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, s := range gd.Specs {
				ts := s.(*ast.TypeSpec)
				if ts.Name.Name != name {
					continue
				}
				doc := ts.Doc
				if doc == nil {
					doc = gd.Doc
				}
				if doc == nil {
					return false
				}
				for _, c := range doc.List {
					if strings.TrimSpace(c.Text) == "//vuka:open" {
						return true
					}
				}
			}
		}
	}
	return false
}
