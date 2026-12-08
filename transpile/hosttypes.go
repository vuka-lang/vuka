package transpile

import (
	"go/ast"
	"go/types"
	"slices"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// Typed markup of a Go host (docs/design/host-engine.md, "Typed markup"): a
// Go host gives each template the Go type of its struct, and every name the
// markup reads is typed from it — fields, nested fields, list and map
// elements, loop items and indexes, statements' names and computed methods'
// results. A member is written by its Go name (t.Label), as a Go shape
// writes it; the compiler checks it and writes the path the engine reads in
// the state, whose members are the JSON names (t.label). A JSON spelling in
// markup, or a member the type lacks, is E0380 with the Go name suggested.
// A host whose code isn't Go gives no types: its paths are the state's names
// as written, unchecked.

// HostType is a Go type as a template reads it.
type HostType struct {
	// Name is the type as Go writes it, for messages: "pages.Tile", "[]string".
	Name string
	// Kind is struct, list, map, or basic; any for an interface or a type
	// whose JSON form is its own (a json.Marshaler): unchecked.
	Kind    string
	Elem    *HostType // a list's or map's element
	Fields  []HostField
	Methods []HostMethod
}

// Kinds of HostType.
const (
	TypeStruct = "struct"
	TypeList   = "list"
	TypeMap    = "map"
	TypeBasic  = "basic"
	TypeAny    = "any"
)

// HostField is a struct's field markup may read: its Go name, the member it
// is in the state (its JSON name; "" for a field the state doesn't carry: an
// unexported one, or json:"-"), and its type.
type HostField struct {
	Name string
	Wire string
	Type *HostType
}

// HostMethod is a method a call in markup may make: its name and its
// result's type (nil when unknown).
type HostMethod struct {
	Name   string
	Result *HostType
}

func (t *HostType) field(name string) *HostField {
	for i := range t.Fields {
		if t.Fields[i].Name == name {
			return &t.Fields[i]
		}
	}
	return nil
}

func (t *HostType) method(name string) *HostMethod {
	for i := range t.Methods {
		if t.Methods[i].Name == name {
			return &t.Methods[i]
		}
	}
	return nil
}

// checked reports whether t's members are known.
func (t *HostType) checked() bool { return t != nil && t.Kind != TypeAny }

// memberNames are the names a read of t may take: its fields and methods.
func (t *HostType) memberNames() []string {
	var out []string
	for _, f := range t.Fields {
		out = append(out, f.Name)
	}
	for _, m := range t.Methods {
		out = append(out, m.Name)
	}
	sort.Strings(out)
	return out
}

// spelledAs is the Go name of t's field that name spells otherwise: by its
// JSON name, or in another case; "" for none.
func (t *HostType) spelledAs(name string) string {
	for _, f := range t.Fields {
		if f.Wire == name || strings.EqualFold(f.Name, name) {
			return f.Name
		}
	}
	for _, m := range t.Methods {
		if strings.EqualFold(m.Name, name) {
			return m.Name
		}
	}
	return ""
}

// HostTypeInt is the type of a loop's index and len's result.
var HostTypeInt = &HostType{Name: "int", Kind: TypeBasic}

// typeOfLocal is the type of the statement's or loop's name, nil when it is
// none or untyped.
func (w *irWriter) typeOfLocal(name string) *HostType {
	for i := len(w.loops) - 1; i >= 0; i-- {
		if w.loops[i] == name {
			if b, ok := w.ltypes[i]; ok && b.name == name {
				return b.t
			}
			return nil
		}
	}
	return nil
}

type localType struct {
	name string
	t    *HostType
}

// bindType types the name the last binding added to loops.
func (w *irWriter) bindType(name string, t *HostType) {
	if w.ltypes == nil {
		w.ltypes = map[int]localType{}
	}
	for i := len(w.loops) - 1; i >= 0; i-- {
		if w.loops[i] == name {
			w.ltypes[i] = localType{name, t}
			return
		}
	}
}

// rootType is the type of a path's first name: a local's, else the
// struct's field's; nil when untyped.
func (w *irWriter) rootType(name string) *HostType {
	if slices.Contains(w.loops, name) {
		return w.typeOfLocal(name)
	}
	if !w.root.checked() {
		return nil
	}
	if f := w.root.field(name); f != nil {
		return f.Type
	}
	return nil
}

// typePath checks p's members against the type of its first name and
// writes each as the state's member: the JSON name of the Go field it
// names. It returns p's type, and false after reporting a member the type
// lacks (E0380).
func (w *irWriter) typePath(off int, p hostir.Path) (*HostType, bool) {
	t := w.rootType(p[0])
	orig := slices.Clone(p)
	for i := 1; i < len(p); i++ {
		if !t.checked() {
			return nil, true
		}
		switch t.Kind {
		case TypeList:
			t = t.Elem
			continue
		case TypeMap:
			t = t.Elem
			continue
		case TypeBasic:
			w.noMember(off, orig, i, t)
			return nil, false
		}
		f := t.field(p[i])
		if f == nil || f.Wire == "" {
			w.noMember(off, orig, i, t)
			return nil, false
		}
		p[i] = f.Wire
		t = f.Type
	}
	return t, true
}

// noMember reports p's member i, which t has no field of: E0380, with the
// Go name it spells otherwise, or the nearest.
func (w *irWriter) noMember(off int, p hostir.Path, i int, t *HostType) {
	segOff, segLen := w.segmentAt(off, p, i)
	w.noMemberAt(segOff, segLen, p, i, t)
}

// noMemberAt is noMember with the member's place in the source known.
func (w *irWriter) noMemberAt(segOff, segLen int, p hostir.Path, i int, t *HostType) {
	whole := strings.Join(p, ".")
	name := p[i]
	var e *Error
	if t.Kind == TypeBasic {
		e = w.errs.add("E0380", w.f.at(segOff), "%s: %s is a %s, which has no member %s", whole, strings.Join(p[:i], "."), t.Name, name)
		e.Len = segLen
		return
	}
	if f := t.field(name); f != nil {
		e = w.errs.add("E0380", w.f.at(segOff), "%s: %s's field %s isn't in the page's state: it is unexported or json:\"-\"", whole, t.Name, name)
		e.Len = segLen
		e.Help = "export the field, or compute what the markup shows in a field it reads"
		return
	}
	go_ := t.spelledAs(name)
	if go_ != "" {
		e = w.errs.add("E0380", w.f.at(segOff), "%s: markup reads %s's field by its Go name, %s", whole, t.Name, go_)
	} else {
		e = w.errs.add("E0380", w.f.at(segOff), "%s: %s has no field or method %s", whole, t.Name, name)
		go_ = closestName(name, t.memberNames())
	}
	e.Len = segLen
	if go_ == "" {
		if names := t.memberNames(); len(names) > 0 {
			e.Help = t.Name + "'s members are " + strings.Join(names, ", ")
		}
		return
	}
	fixed := append(append(append([]string{}, p[:i]...), go_), p[i+1:]...)
	e.Suggest = strings.Join(fixed, ".")
	if segLen > 0 {
		at := w.f.at(segOff).Offset
		e.Edits = []Edit{{Off: at, End: at + segLen, Text: go_}}
		e.FixTitle = "Read " + go_
	}
}

// segmentAt is where member i of the path p written at off is in the
// source, and its length; (off, 0) when the source doesn't hold it as
// written.
func (w *irWriter) segmentAt(off int, p hostir.Path, i int) (int, int) {
	src := w.f.src
	end := min(len(src), off+4096)
	at := off
	for at < end {
		j := indexIdent(src[at:end], p[0])
		if j < 0 {
			return off, 0
		}
		k := at + j + len(p[0])
		ok := true
		for n := 1; n <= i && ok; n++ {
			for k < end && (src[k] == ' ' || src[k] == '\t') {
				k++
			}
			if k >= end || src[k] != '.' {
				ok = false
				break
			}
			k++
			for k < end && (src[k] == ' ' || src[k] == '\t') {
				k++
			}
			if !hasIdent(src[k:end], p[n]) {
				ok = false
				break
			}
			if n == i {
				return k, len(p[n])
			}
			k += len(p[n])
		}
		at += j + len(p[0])
	}
	return off, 0
}

// indexIdent is the index of name in b as a whole identifier, -1 for none.
func indexIdent(b []byte, name string) int {
	for i := 0; i+len(name) <= len(b); i++ {
		if string(b[i:i+len(name)]) == name && (i == 0 || !identByte(b[i-1])) && hasIdent(b[i:], name) {
			return i
		}
	}
	return -1
}

func hasIdent(b []byte, name string) bool {
	return len(b) >= len(name) && string(b[:len(name)]) == name && (len(b) == len(name) || !identByte(b[len(name)]))
}

func identByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c >= 0x80
}

// exprType is the type of x as markup reads it, nil when unknown.
func (w *irWriter) exprType(x ast.Expr) *HostType {
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		return w.rootType(e.Name)
	case *ast.BasicLit:
		return &HostType{Name: strings.ToLower(e.Kind.String()), Kind: TypeBasic}
	case *ast.SelectorExpr:
		t := w.exprType(e.X)
		if !t.checked() {
			return nil
		}
		if f := t.field(e.Sel.Name); f != nil {
			return f.Type
		}
		// a path rewritten to the state's names reads a JSON name
		for _, f := range t.Fields {
			if f.Wire == e.Sel.Name {
				return f.Type
			}
		}
	case *ast.IndexExpr:
		if t := w.exprType(e.X); t.checked() && (t.Kind == TypeList || t.Kind == TypeMap) {
			return t.Elem
		}
	case *ast.CallExpr:
		if isLen(e) {
			return HostTypeInt
		}
		if id, ok := ast.Unparen(e.Fun).(*ast.Ident); ok && w.selfMethod(id) && w.root.checked() {
			if m := w.root.method(id.Name); m != nil {
				return m.Result
			}
		}
		if sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr); ok {
			if t := w.exprType(sel.X); t.checked() {
				if m := t.method(sel.Sel.Name); m != nil {
					return m.Result
				}
			}
		}
	}
	return nil
}

// typeMember checks the member name of the value x, written at off in the
// state's form, and returns the state's name of it: a field's JSON name; name
// as it is when x is untyped. false after reporting it.
func (w *irWriter) typeMember(off int, x ast.Expr, name string) (string, bool) {
	t := w.exprType(x)
	if !t.checked() || t.Kind == TypeList || t.Kind == TypeMap {
		return name, true
	}
	if f := t.field(name); f != nil && f.Wire != "" {
		return f.Wire, true
	}
	w.noMemberAt(off, len(name), hostir.Path{types.ExprString(x), name}, 1, t)
	return "", false
}

// typeStep checks a field read or a method call over the result of a
// computed method, run in Go: by Go names, which stay as they are. It
// returns the type after it.
func (w *irWriter) typeStep(off int, t *HostType, name string, field bool) (*HostType, bool) {
	if !t.checked() || t.Kind != TypeStruct {
		return nil, true
	}
	if field {
		if f := t.field(name); f != nil {
			return f.Type, true
		}
	} else if m := t.method(name); m != nil {
		return m.Result, true
	}
	e := w.errs.add("E0380", w.f.at(off), "%s has no %s %s", t.Name, map[bool]string{true: "field", false: "method"}[field], name)
	if s := t.spelledAs(name); s != "" {
		e.Suggest = s
	} else if s := closestName(name, t.memberNames()); s != "" {
		e.Suggest = s
	}
	return nil, false
}

// typeRead types a read of p, once: its members become the state's names.
func (w *irWriter) typeRead(off int, p hostir.Path) bool {
	if len(p) < 2 || w.root == nil && len(w.ltypes) == 0 || w.typedAt[&p[0]] {
		return true
	}
	if w.typedAt == nil {
		w.typedAt = map[*string]bool{}
	}
	w.typedAt[&p[0]] = true
	_, ok := w.typePath(off, p)
	return ok
}

// pathType is the type of p, its members the state's names or Go names;
// nil when untyped.
func (w *irWriter) pathType(p hostir.Path) *HostType {
	t := w.rootType(p[0])
	for _, seg := range p[1:] {
		if !t.checked() {
			return nil
		}
		switch t.Kind {
		case TypeList, TypeMap:
			t = t.Elem
			continue
		case TypeBasic:
			return nil
		}
		var next *HostType
		for _, f := range t.Fields {
			if f.Wire == seg || f.Name == seg {
				next = f.Type
				break
			}
		}
		t = next
	}
	return t
}
