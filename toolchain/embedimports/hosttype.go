package embedimports

import (
	"go/types"
	"reflect"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// embedPkg is the embed package, whose markers wrap a field's value.
const embedPkg = "github.com/vuka-lang/vuka/embed/v2"

// HostType is the type of the struct page as the compiler types its markup
// (transpile.HostType), from the source: what embed builds from the struct
// at run time. methods are the struct's computed methods. nil when the
// struct isn't loaded.
func HostType(set *Set, page *PageType, methods []string) *transpile.HostType {
	if set == nil || page == nil || set.Pkgs[page.PkgPath] == nil {
		return nil
	}
	obj := set.Pkgs[page.PkgPath].Types.Scope().Lookup(page.Name)
	if obj == nil {
		return nil
	}
	st, ok := obj.Type().Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	b := &hostTypes{seen: map[types.Type]*transpile.HostType{}}
	root := &transpile.HostType{Name: qualified(obj.Type()), Kind: transpile.TypeStruct}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Embedded() || reflect.StructTag(st.Tag(i)).Get("vuka") == "-" {
			continue
		}
		root.Fields = append(root.Fields, transpile.HostField{Name: f.Name(), Wire: f.Name(), Type: b.field(f.Type())})
	}
	ms := types.NewMethodSet(types.NewPointer(obj.Type()))
	for _, n := range methods {
		if sel := ms.Lookup(obj.Pkg(), n); sel != nil {
			if sig, ok := sel.Type().(*types.Signature); ok && sig.Results().Len() > 0 {
				root.Methods = append(root.Methods, transpile.HostMethod{Name: n, Result: b.of(sig.Results().At(0).Type())})
			}
		}
	}
	return root
}

type hostTypes struct {
	seen map[types.Type]*transpile.HostType
}

// field is a top-level field's type: a marker's value (URL[T], Bind[T],
// State[T]: T; HTML: a string), another of embed's types unchecked.
func (b *hostTypes) field(t types.Type) *transpile.HostType {
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == embedPkg {
		switch n.Obj().Name() {
		case "URL", "Url", "Bind", "State":
			if n.TypeArgs().Len() == 1 {
				return b.of(n.TypeArgs().At(0))
			}
		case "HTML":
			return &transpile.HostType{Name: "vuka.HTML", Kind: transpile.TypeBasic}
		}
		return &transpile.HostType{Name: qualified(t), Kind: transpile.TypeAny}
	}
	return b.of(t)
}

func qualified(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}

var (
	jsonMarshaler = types.NewInterfaceType([]*types.Func{types.NewFunc(0, nil, "MarshalJSON", types.NewSignatureType(nil, nil, nil, nil,
		types.NewTuple(types.NewVar(0, nil, "", types.NewSlice(types.Typ[types.Byte])), types.NewVar(0, nil, "", types.Universe.Lookup("error").Type())), false))}, nil).Complete()
	textMarshaler = types.NewInterfaceType([]*types.Func{types.NewFunc(0, nil, "MarshalText", types.NewSignatureType(nil, nil, nil, nil,
		types.NewTuple(types.NewVar(0, nil, "", types.NewSlice(types.Typ[types.Byte])), types.NewVar(0, nil, "", types.Universe.Lookup("error").Type())), false))}, nil).Complete()
)

func implements(t types.Type, i *types.Interface) bool {
	return types.Implements(t, i) || types.Implements(types.NewPointer(t), i)
}

// of is t as markup reads it, as embed's run-time builder makes it.
func (b *hostTypes) of(t types.Type) *transpile.HostType {
	for {
		p, ok := types.Unalias(t).Underlying().(*types.Pointer)
		if !ok {
			break
		}
		t = p.Elem()
	}
	if h, ok := b.seen[t]; ok {
		return h
	}
	h := &transpile.HostType{Name: qualified(t)}
	b.seen[t] = h
	u := t.Underlying()
	_, isStruct := u.(*types.Struct)
	if implements(t, jsonMarshaler) || isStruct && implements(t, textMarshaler) {
		h.Kind = transpile.TypeAny
		return h
	}
	switch u := u.(type) {
	case *types.Struct:
		h.Kind = transpile.TypeStruct
		if _, named := t.(*types.Named); !named {
			h.Name = "struct{…}"
		}
		b.fields(h, u)
		h.Methods = b.methods(t)
	case *types.Slice:
		h.Kind, h.Elem = transpile.TypeList, b.of(u.Elem())
	case *types.Array:
		h.Kind, h.Elem = transpile.TypeList, b.of(u.Elem())
	case *types.Map:
		h.Kind, h.Elem = transpile.TypeMap, b.of(u.Elem())
	case *types.Interface:
		h.Kind = transpile.TypeAny
	default:
		h.Kind = transpile.TypeBasic
	}
	return h
}

func (b *hostTypes) fields(h *transpile.HostType, st *types.Struct) {
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		tag := reflect.StructTag(st.Tag(i)).Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if f.Embedded() && name == "" {
			et := f.Type()
			if p, ok := et.Underlying().(*types.Pointer); ok {
				et = p.Elem()
			}
			if est, ok := et.Underlying().(*types.Struct); ok {
				b.fields(h, est)
				continue
			}
		}
		wire := f.Name()
		switch {
		case !f.Exported() || tag == "-":
			wire = ""
		case name != "":
			wire = name
		}
		dup := false
		for _, g := range h.Fields {
			dup = dup || g.Name == f.Name()
		}
		if !dup {
			h.Fields = append(h.Fields, transpile.HostField{Name: f.Name(), Wire: wire, Type: b.of(f.Type())})
		}
	}
}

func (b *hostTypes) methods(t types.Type) []transpile.HostMethod {
	var out []transpile.HostMethod
	ms := types.NewMethodSet(types.NewPointer(t))
	errType := types.Universe.Lookup("error").Type()
	for i := 0; i < ms.Len(); i++ {
		fn, ok := ms.At(i).Obj().(*types.Func)
		if !ok || !fn.Exported() {
			continue
		}
		sig := fn.Type().(*types.Signature)
		n := sig.Results().Len()
		if n == 0 || n > 2 || n == 2 && !types.Identical(sig.Results().At(1).Type(), errType) {
			continue
		}
		out = append(out, transpile.HostMethod{Name: fn.Name(), Result: b.of(sig.Results().At(0).Type())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
