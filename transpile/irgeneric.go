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
// component's name without them, each as InstText writes it, and each one's
// declared props.
type instSet struct {
	list  map[string][]string
	props map[string][]HostParam // by the component's name, "#" and the instantiation
}

// hostInsts are the instantiations the components declare, for those files
// with more than one.
func hostInsts(components []HostTemplate) *instSet {
	var out *instSet
	for _, c := range components {
		if c.Inst == "" {
			continue
		}
		if out == nil {
			out = &instSet{list: map[string][]string{}, props: map[string][]HostParam{}}
		}
		base := HostComponentName(c.Name)
		out.list[base] = append(out.list[base], c.Inst)
		out.props[base+"#"+c.Inst] = c.Params
	}
	if out != nil {
		for _, v := range out.list {
			sort.Strings(v)
		}
	}
	return out
}

// pickInst is the tag of el as the component it names, with the
// instantiation its type arguments pick when the generic is registered for
// several; false after reporting why it can't be.
func (w *irWriter) pickInst(el *jsxElem) (string, bool) {
	if w.insts == nil {
		return el.tag, true
	}
	base := el.tag
	if !strings.Contains(base, ".") {
		base = w.pkg + "." + base
	}
	list := w.insts.list[base]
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
		return w.inferInst(el, base, list, forms)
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
