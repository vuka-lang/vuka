package vuka

import (
	"fmt"
	"maps"
	"path"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// Components registers the structs behind the tree's components: a struct
// embedding Component pairs with the file components/<name>.vuka.html of
// its name (PageHeader ↔ components/page-header.vuka.html), and its
// exported fields are the component's props, with their Go types. A tag
// <components.PageHeader title="x" noBack/> sets them — an attribute names
// a field in any case — and one that misspells a prop, or gives a bool a
// string, is a compile error. A component with no struct keeps the props
// its template reads.
//
// The markup's location decides what a struct is: a file at the top of
// the pages tree is a page, one under components/ a component. A struct
// that pairs with both is an error.
func Components(protos ...any) Option {
	return func(c *config) error {
		for _, p := range protos {
			if p == nil {
				return fmt.Errorf("vuka.Components(nil)")
			}
		}
		c.components = append(c.components, protos...)
		return nil
	}
}

// compSchema is a component struct resolved at the build: stateless, a
// template the engine renders alone, or live, an instance the engine keeps
// state for.
type compSchema struct {
	*pageSchema
	template string // its template's key in the tree (HostTemplate.Key)
	live     bool
	// component is the name of the component its template declares
	component string
}

// componentFile finds the file components/…/<name>.vuka.html of a struct
// named name, by the normalised name; "" for none. Two files of the name
// are an error.
func (t *tree) componentFile(name string) (string, error) {
	key := transpile.HostPageKey(name)
	var found []string
	for _, c := range t.components {
		stem := strings.TrimSuffix(path.Base(c.Name), ext)
		if transpile.HostPageKey(stem) == key && !slices.Contains(found, c.Name) {
			found = append(found, c.Name)
		}
	}
	switch len(found) {
	case 0:
		return "", nil
	case 1:
		return found[0], nil
	}
	sort.Strings(found)
	return "", fmt.Errorf("embed: two files in %s answer to component %s: %s", t.describe(), name, strings.Join(found, ", "))
}

// compProto is a component struct and, for one found beside its markup,
// the file it pairs with.
type compProto struct {
	proto any
	file  string
}

// componentSchemas resolves the registered component structs and pairs
// each with its file; the pages' structs are given so a struct that is both
// is refused.
func (a *App) componentSchemas(deps *depSet, t *tree, trees []*tree, pages []*pageSchema) ([]*compSchema, error) {
	protos := make([]compProto, 0, len(a.cfg.components))
	for _, p := range a.cfg.components {
		protos = append(protos, compProto{proto: p})
	}
	out, err := a.treeComponents(deps, t, protos, pages)
	if err != nil {
		return nil, err
	}
	for _, dt := range trees {
		more, err := a.treeComponents(deps, dt, nil, pages)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

// treeComponents pairs the structs of tree t: those listed, and those found
// beside its markup.
func (a *App) treeComponents(deps *depSet, t *tree, protos []compProto, pages []*pageSchema) ([]*compSchema, error) {
	var out []*compSchema
	seen := map[reflect.Type]bool{}
	insts, err := t.instantiate(a.cfg.components)
	if err != nil {
		return nil, err
	}
	fs, _, err := foundIn(t.stems())
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		if f.comp {
			protos = append(protos, compProto{proto: f.proto, file: treeFileOf(t, f.file) + ext})
		}
	}
	for _, cp := range protos {
		proto := cp.proto
		s, err := schemaOf(proto, deps)
		if err != nil {
			return nil, err
		}
		if seen[s.typ] {
			continue
		}
		seen[s.typ] = true
		file := cp.file
		if file == "" {
			if file, err = t.componentFile(s.typeName); err != nil {
				return nil, err
			}
		}
		page, pageErr := t.fileFor(s.typeName)
		switch {
		case file == "":
			var names []string
			for _, c := range t.components {
				names = append(names, c.Name)
			}
			sort.Strings(names)
			return nil, fmt.Errorf("embed: no markup for component %s: no components/%s%s in %s (components: %s)", s.name, strings.ToLower(s.typeName), ext, t.describe(), strings.Join(names, ", "))
		case pageErr == nil:
			return nil, fmt.Errorf("embed: %s pairs with the page %s and the component %s: a struct is one or the other; rename one of the files", s.name, page+ext, file)
		}
		for _, p := range pages {
			if p.typ == s.typ {
				return nil, fmt.Errorf("embed: %s is registered as a page (%s) and as a component (%s): a struct is one or the other", s.name, p.file, file)
			}
		}
		inst := insts[s.typ]
		if err := s.takePrivate(proto, deps); err != nil {
			return nil, err
		}
		if err := checkComponent(s); err != nil {
			return nil, err
		}
		s.file = file
		cs := &compSchema{pageSchema: s, template: file, live: liveReason(s) != ""}
		if inst != "" {
			cs.template = file + "#" + inst
		}
		cs.component = transpile.HostTemplate{Name: file, Inst: inst}.ComponentName()
		if cs.live {
			s.embedded = true
			s.name = cs.component
			if t.name != "" {
				s.tree, s.name = t, t.name+"."+s.name
			}
		}
		for i := range t.components {
			if t.components[i].Name == file && t.components[i].Inst == inst {
				ps, err := a.propsOf(s, cs.live)
				if err != nil {
					return nil, err
				}
				t.components[i].Params = ps
				t.components[i].PathType = s.pathType()
				t.components[i].Live = cs.live
				t.components[i].Signals = signalNames(s)
				t.components[i].Methods = s.computedNames()
				t.components[i].HTMLMethods = s.htmlMethodNames()
				t.components[i].Type = s.hostType()
				t.components[i].Checker = importChecker(&a.cfg, s)
			}
		}
		out = append(out, cs)
	}
	return out, nil
}

// checkComponent refuses what a component can't hold. A component is live
// when it keeps unexported state, an event method or Mount (liveReason),
// otherwise it is stateless.
func checkComponent(s *pageSchema) error {
	if s.shared {
		if err := checkShared(s); err != nil {
			return err
		}
	}
	for _, f := range s.fields {
		if f.group != "" {
			return fmt.Errorf("embed: component %s.%s is deferred: defer:\"%s\" belongs to pages; a component loads in its Mount", s.name, f.name, f.group)
		}
		if f.name == "Fallthrough" && f.typ != reflect.TypeFor[Fallthrough]() {
			return fmt.Errorf("embed: component %s.Fallthrough is a %s: the field that takes what a tag passes on is a vuka.Fallthrough", s.name, f.typ)
		}
		switch f.kind {
		case kindURL:
			return fmt.Errorf("embed: component %s.%s is a vuka.URL: the URL belongs to the page; pass its value as a prop", s.name, f.name)
		case kindBind, kindStream:
			return fmt.Errorf("embed: component %s.%s: a component holds props and its own unexported state; Bind and Stream belong to pages", s.name, f.name)
		case kindDerived:
			if f.exported(s) {
				return fmt.Errorf("embed: component %s.%s: a Derived is computed from the component's own states, so it is unexported; a prop is a State its parent passes", s.name, f.name)
			}
		case kindState:
			if f.exported(s) && (f.sig.keep != "" || f.sig.shared || f.sig.page || f.sig.notify != "") {
				return fmt.Errorf("embed: component %s.%s: a State prop is the parent's state: its tags (keep, shared, scope, notify) belong where the parent declares it", s.name, f.name)
			}
		}
	}
	return nil
}

// liveReason is why a component is live — it keeps unexported state, has
// an event method, Mount, Update or Info, or an injected service — or ""
// when it is stateless.
func liveReason(s *pageSchema) string {
	if s.shared {
		return "it is shared"
	}
	for _, f := range s.fields {
		if f.kind == kindServer {
			return "its own state " + f.name
		}
		if f.isSignal() && !f.exported(s) {
			return "its browser state " + f.name
		}
		if f.kind == kindPresence {
			return "its presence list " + f.name
		}
	}
	for _, m := range []struct {
		name string
		mi   *methodInfo
	}{{"Mount", s.mount}, {"Update", s.update}, {"Info", s.info}, {"OnChange", s.onChange}, {"Unmount", s.unmount}} {
		if m.mi != nil {
			return m.name
		}
	}
	for _, f := range s.fields {
		if f.kind == kindDep {
			return "the injected " + f.name
		}
	}
	if len(s.events) > 0 {
		names := eventNames(s)
		return "the event method " + names[0]
	}
	return ""
}

// paramsOf are a component's props: its plain exported fields, typed.
func paramsOf(s *pageSchema) []transpile.HostParam {
	ps := []transpile.HostParam{}
	for _, f := range s.fields {
		switch f.kind {
		case kindPlain:
			ps = append(ps, transpile.HostParam{Name: f.name, Type: f.paramType, Class: f.class, Required: f.required})
		case kindHTML:
			ps = append(ps, transpile.HostParam{Name: f.name, Type: f.paramType, Required: f.required})
		case kindAction:
			ps = append(ps, transpile.HostParam{Name: f.name, Type: f.paramType, Required: f.required})
		case kindState:
			if f.exported(s) {
				ps = append(ps, transpile.HostParam{Name: f.name, Type: "signal"})
			}
		case kindSlot:
			ps = append(ps, transpile.HostParam{Name: f.name, Type: f.paramType, Slot: f.slot, Required: f.required})
		}
	}
	return ps
}

// layoutParamsOf are a layout's props: none are allowed, and a State field is
// its own browser state, as a page's.
func layoutParamsOf(s *pageSchema) []transpile.HostParam {
	var ps []transpile.HostParam
	for _, p := range paramsOf(s) {
		if p.Type != "signal" {
			ps = append(ps, p)
		}
	}
	return ps
}

// paramType is the type a prop is declared as: the compiler checks a
// literal against it.
func paramType(t reflect.Type) string {
	if el := optionalElemOf(t); el != nil {
		return paramType(el)
	}
	if t == reflect.TypeFor[Attrs]() || t == reflect.TypeFor[Fallthrough]() {
		return "attrs"
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		return "list"
	case reflect.Map, reflect.Struct:
		return "object"
	}
	if w := wireOf(t); w != "any" {
		return w
	}
	return "any"
}

// instantiate expands the template of each generic component the app
// registers for several instantiations into one per instantiation, and
// names them: the instantiation of each registered type, "" for a type
// that is its file's only one. Two instantiations of one name (Task of two
// packages) are refused.
func (t *tree) instantiate(protos []any) (map[reflect.Type]string, error) {
	files := map[string][]reflect.Type{}
	for _, p := range protos {
		rt := reflect.TypeOf(p)
		for rt != nil && rt.Kind() == reflect.Pointer {
			rt = rt.Elem()
		}
		if rt == nil || !strings.Contains(rt.Name(), "[") {
			continue
		}
		file, err := t.componentFile(baseTypeName(rt))
		if err != nil || file == "" {
			continue
		}
		if !slices.Contains(files[file], rt) {
			files[file] = append(files[file], rt)
		}
	}
	out := map[reflect.Type]string{}
	for file, types := range files {
		if len(types) < 2 {
			continue
		}
		names := map[string]reflect.Type{}
		for _, rt := range types {
			n := rt.Name()
			inst := transpile.InstText(n[strings.Index(n, "["):])
			if prev, dup := names[inst]; dup {
				return nil, fmt.Errorf("embed: %s and %s are both %s[%s] to a tag: register generic instantiations whose type arguments differ by name", prev, rt, baseTypeName(rt), inst)
			}
			names[inst] = rt
			out[rt] = inst
		}
		var comps []transpile.HostTemplate
		for _, c := range t.components {
			if c.Name != file {
				comps = append(comps, c)
				continue
			}
			for _, inst := range slices.Sorted(maps.Keys(names)) {
				cp := c
				cp.Inst = inst
				comps = append(comps, cp)
			}
		}
		t.components = comps
	}
	return out, nil
}

// treeFileOf is a file of tree t as its templates are named: a domain's
// carries its name.
func treeFileOf(t *tree, file string) string {
	if t.name == "" {
		return file
	}
	return treeFile(t.name, file)
}

// layoutProto is a layout struct and, for one found beside its markup, the
// layout it is the struct of.
type layoutProto struct {
	proto any
	name  string
}

// layoutNameOf is the layout a file of a tree's layouts is: layouts/shell
// is shell, (admin)/_layout is _layout/group_admin.
func layoutNameOf(file string) string {
	if file == "_layout" || strings.HasSuffix(file, "/_layout") {
		return transpile.FolderLayoutName(file)
	}
	return strings.TrimPrefix(file, "layouts/")
}

// layoutKey is what a layout's struct is named by, as HostPageKey spells it:
// Shell for layouts/shell, AdminLayout for (admin)/_layout, Layout for the
// root's _layout.
func layoutKey(lname string) string {
	rest, folder := strings.CutPrefix(lname, "_layout")
	if !folder {
		return transpile.HostPageKey(lname)
	}
	rest = strings.NewReplacer("group_", "", "param_", "").Replace(strings.Trim(rest, "/"))
	return transpile.HostPageKey(rest + "layout")
}

// layoutSchemas pairs the layout structs — the registered ones, by name, and
// those found beside their markup — with the layouts of tree t: each becomes
// a live component named layouts.<Name>, compiled from the layout's markup,
// which the manifest's layout names.
func (a *App) layoutSchemas(deps *depSet, t *tree) ([]*compSchema, error) {
	var protos []layoutProto
	if t.name == "" {
		for _, p := range a.cfg.layoutStructs {
			protos = append(protos, layoutProto{proto: p})
		}
	}
	fs, _, err := foundIn(t.stems())
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		if f.layout {
			protos = append(protos, layoutProto{proto: f.proto, name: layoutNameOf(f.file)})
		}
	}
	var out []*compSchema
	seen := map[reflect.Type]bool{}
	for _, lp := range protos {
		s, err := schemaOf(lp.proto, deps)
		if err != nil {
			return nil, err
		}
		if seen[s.typ] {
			continue
		}
		seen[s.typ] = true
		lname := lp.name
		if lname == "" {
			key := transpile.HostPageKey(s.typeName)
			for n := range t.layouts {
				if layoutKey(n) == key {
					lname = n
				}
			}
		}
		if _, ok := t.layouts[lname]; lname == "" || !ok {
			return nil, fmt.Errorf("embed: no layout for %s: no layouts/%s%s in %s (layouts: %s)", s.name, strings.ToLower(s.typeName), ext, t.describe(), strings.Join(sortedKeys(t.layouts), ", "))
		}
		if err := s.takePrivate(lp.proto, deps); err != nil {
			return nil, err
		}
		if err := checkComponent(s); err != nil {
			return nil, err
		}
		ps := layoutParamsOf(s)
		if len(ps) > 0 {
			return nil, fmt.Errorf("embed: layout %s has the prop %s: the engine places a layout, so it takes none (a State field is the layout's own browser state)", s.name, ps[0].Name)
		}
		file := t.layoutFile(lname)
		s.file, s.embedded, s.name = file, true, transpile.HostComponentName(file)
		if t.name != "" {
			s.tree, s.name = t, t.name+"."+s.name
		}
		cs := &compSchema{pageSchema: s, template: file, live: true}
		t.components = append(t.components, transpile.HostTemplate{Name: file, Src: t.layouts[lname], GoHost: true, Params: ps, Live: true, Signals: signalNames(s), Methods: s.computedNames(), Checker: importChecker(&a.cfg, s)})
		if t.layoutStruct == nil {
			t.layoutStruct = map[string]*compSchema{}
		}
		t.layoutStruct[lname] = cs
		out = append(out, cs)
	}
	return out, nil
}

// layoutFile is the template name of layout lname: layouts/shell.vuka.html,
// or the _layout file of a folder (a component's name is its file's package
// and type, so a folder layout is named layouts.<Folder>Layout).
func (t *tree) layoutFile(lname string) string {
	if rest, ok := strings.CutPrefix(lname, "_layout"); ok {
		rest = strings.Trim(strings.NewReplacer("group_", "", "param_", "").Replace(rest), "/")
		return "layouts/" + strings.ReplaceAll(rest+"/layout", "/", "-") + ext
	}
	return "layouts/" + lname + ext
}
