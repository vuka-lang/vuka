package transpile

import (
	"sort"
	"strings"
)

// Generic components registered for several instantiations (docs/guide/
// embedding.md, "Generic components"): the host registers each instance of
// a generic struct, Grid[Task] and Grid[Order], and the file of its markup
// compiles once for each, as a component named components.Grid_Task. A tag
// picks one by the type arguments it writes, <components.Grid[Task]>; a Go
// build infers them from its attributes' types, which a host build has no
// static types for, so a tag of such a generic writes them.

// instSet is the instantiations registered for a generic's file: by the
// component's name without them, each as InstText writes it.
type instSet map[string][]string

// hostInsts are the instantiations the components declare, for those files
// with more than one.
func hostInsts(components []HostTemplate) instSet {
	var out instSet
	for _, c := range components {
		if c.Inst == "" {
			continue
		}
		if out == nil {
			out = instSet{}
		}
		base := HostComponentName(c.Name)
		out[base] = append(out[base], c.Inst)
	}
	for _, v := range out {
		sort.Strings(v)
	}
	return out
}

// pickInst is the tag of el as the component it names, with the
// instantiation its type arguments pick when the generic is registered for
// several; false after reporting why it can't be.
func (w *irWriter) pickInst(el *jsxElem) (string, bool) {
	if len(w.insts) == 0 {
		return el.tag, true
	}
	base := el.tag
	if !strings.Contains(base, ".") {
		base = w.pkg + "." + base
	}
	list := w.insts[base]
	if list == nil {
		return el.tag, true
	}
	short := base[strings.Index(base, ".")+1:]
	var forms []string
	for _, in := range list {
		forms = append(forms, "<"+el.tag+"["+in+"]>")
	}
	args := string(w.f.src[el.start+1+len(el.tag) : el.tagEnd])
	if args == "" {
		e := w.errs.add("E0181", w.f.at(el.start), "<%s> is generic and registered for %d instantiations, and a host build has no static types for a tag's attributes to infer them from: write its type arguments", el.tag, len(list))
		e.Len = len(el.tag) + 1
		e.Help = "write one of " + strings.Join(forms, ", ")
		e.Suggest = strings.TrimSuffix(strings.TrimPrefix(forms[0], "<"), ">")
		return "", false
	}
	text := InstText(args)
	for _, in := range list {
		if in == text {
			return el.tag + "_" + InstIdent(in), true
		}
	}
	e := w.errs.add("E0181", w.f.at(el.start), "%s[%s] is no instantiation of %s the app registers", el.tag, text, short)
	e.Len = len(el.tag) + 1
	e.Help = "the registered instantiations are " + strings.Join(forms, ", ")
	if s := closestName(text, list); s != "" {
		e.Suggest = el.tag + "[" + s + "]"
	}
	return "", false
}
