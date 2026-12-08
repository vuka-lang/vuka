package transpile

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"sort"
	"strings"
)

// Inferring a generic's instantiation (docs/guide/embedding.md, "Generic
// components"): a tag that writes no type arguments takes the instantiation
// its attributes' types fit, as a Go build infers them from the attributes
// it passes. A host build knows the Go type of a path into the page's (or
// the component's) fields, and of a literal; typed markup (hosttypes.go)
// gives the type of a loop's item, an index, a method's result and a
// statement's name too. An attribute whose type it can't know (an
// operation of several values) doesn't pin, and the instances
// registered are concrete, so inference is a match: the instantiations
// whose props take every attribute of known type. One left is the
// component; none or several are E0181.

// attrType is what a tag's attribute is known to be: its Go type's text; an
// untyped constant's kind ("untyped int", "untyped float", "untyped string",
// "untyped bool"); "" when unknown.
func (w *irWriter) attrType(a *jsxAttr) string {
	switch a.kind {
	case 'b':
		return "untyped bool"
	case 's':
		return "untyped string"
	case 'e':
	default:
		return ""
	}
	x, err := parser.ParseExpr(w.text(a.expr))
	if err != nil {
		return ""
	}
	x = ast.Unparen(x)
	if lit, ok := irLiteral(x); ok {
		var v any
		d := json.NewDecoder(strings.NewReader(string(lit)))
		d.UseNumber()
		if d.Decode(&v) == nil {
			switch v := v.(type) {
			case string:
				return "untyped string"
			case bool:
				return "untyped bool"
			case json.Number:
				if strings.ContainsAny(v.String(), ".eE") {
					return "untyped float"
				}
				return "untyped int"
			}
		}
		return ""
	}
	if t := w.exprType(x); t.checked() && t.Name != "" {
		return t.Name
	}
	p, why := irPath(x)
	if why != "" || w.genPathType == nil || len(p) == 0 {
		return ""
	}
	for _, l := range w.loops {
		if l == p[0] {
			return ""
		}
	}
	return w.genPathType(p)
}

// fitsAttr reports whether a prop takes an attribute of type t.
func fitsAttr(p HostParam, t string) bool {
	if !strings.HasPrefix(t, "untyped ") {
		return p.GoType == t || p.Type == "any" && p.GoType == "interface {}"
	}
	k := p.GoKind
	switch t {
	case "untyped string":
		return k == "string"
	case "untyped bool":
		return k == "bool"
	case "untyped float":
		return strings.HasPrefix(k, "float")
	}
	return strings.HasPrefix(k, "int") || strings.HasPrefix(k, "uint") || strings.HasPrefix(k, "float")
}

// inferInst is the tag of el, which writes no type arguments, as the
// instantiation of base its attributes fit; false after reporting why not.
func (w *irWriter) inferInst(el *jsxElem, base string, list, forms []string) (string, bool) {
	type pin struct {
		attr, typ string
		prop      string
	}
	var pins []pin
	cands := append([]string(nil), list...)
	var conflict *pin
	for _, a := range el.attrs {
		t := w.attrType(a)
		if t == "" {
			continue
		}
		var keep []string
		first := true
		prop := ""
		for _, in := range cands {
			ps := w.insts.props[base+"#"+in]
			names := make([]string, 0, len(ps))
			byName := map[string]HostParam{}
			for _, p := range ps {
				names = append(names, p.Name)
				byName[p.Name] = p
			}
			n := foldedName(a.name, names)
			if n == "" {
				// no prop of this name: a fallthrough attribute, which pins nothing
				keep = append(keep, in)
				continue
			}
			prop = n
			first = false
			if fitsAttr(byName[n], t) {
				keep = append(keep, in)
			}
		}
		if first {
			continue
		}
		pins = append(pins, pin{a.name, t, prop})
		if len(keep) == 0 && conflict == nil {
			c := pins[len(pins)-1]
			conflict = &c
		}
		if len(keep) > 0 {
			cands = keep
		}
	}
	short := base[strings.Index(base, ".")+1:]
	switch {
	case conflict != nil:
		e := w.errs.add("E0181", w.f.at(el.start), "<%s>'s %s is %s, which no registered instantiation of %s takes together with the other attributes", el.tag, conflict.attr, conflict.typ, short)
		e.Len = len(el.tag) + 1
		e.Help = "the registered instantiations are " + strings.Join(forms, ", ") + "; give them one type, or write the type arguments in the tag"
		return "", false
	case len(cands) == 1:
		return el.tag + "_" + InstIdent(cands[0]), true
	}
	sort.Strings(cands)
	var fits []string
	for _, in := range cands {
		fits = append(fits, "<"+el.tag+"["+in+"]>")
	}
	what := "none of its attributes has a type the host can tell"
	if len(pins) > 0 {
		what = "its attributes fit " + strings.Join(fits, ", ")
	}
	e := w.errs.add("E0181", w.f.at(el.start), "<%s> is generic and registered for %d instantiations, and %s: it can't tell which", el.tag, len(list), what)
	e.Len = len(el.tag) + 1
	e.Help = "write the type arguments in the tag: one of " + strings.Join(forms, ", ") + "; a host build knows the type of a field, a loop item, an index, a method result and a literal, not of an operation on several values"
	e.Suggest = strings.TrimSuffix(strings.TrimPrefix(fits[0], "<"), ">")
	return "", false
}
