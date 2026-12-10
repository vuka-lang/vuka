package vuka

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/vuka-lang/ui/v2/live/host"
	"github.com/vuka-lang/vuka/v2/transpile"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// The kit's <ui.…> tags compile against the schema of the ui module the
// engine links, as the vuka command's do.
func init() {
	if k, err := hostir.DecodeKitSchema(host.KitSchema()); err == nil && transpile.HostKit == nil {
		transpile.HostKit = k
	}
}

// tree is a pages FS, read once per build: the root's, or a domain's.
type tree struct {
	name       string            // "" for the root tree
	cfg        *treeCfg          // the domain's options; nil for the root
	pages      map[string]string // path without .vuka.html → full path (top-level tree, not components/layouts/errors)
	components []transpile.HostTemplate
	layouts    map[string][]byte // name → source
	errorPages map[string][]byte // "default" or a status → source
	head       []byte
	byPascal   map[string]string // PascalCase(path) → page path (sans ext)
	byShort    map[string]string // the same without the path's [params]: [id]/edit pairs with Edit
	src        map[string][]byte

	layoutStruct map[string]*compSchema // layout name → the struct behind it
}

const ext = ".vuka.html"

// readTree reads the tree of fsys; a domain's (name set) keeps every
// template under its name, so no two trees' files meet.
func readTree(fsys fs.FS, name string) (*tree, error) {
	t := &tree{name: name, pages: map[string]string{}, layouts: map[string][]byte{}, errorPages: map[string][]byte{}, byPascal: map[string]string{}, byShort: map[string]string{}, src: map[string][]byte{}}
	if fsys == nil {
		return t, nil
	}
	own := func(p string) string {
		if name == "" {
			return p
		}
		return treeFile(name, p)
	}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" {
				if p != "." {
					return fs.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(p, ext) {
			return nil
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		full := own(p)
		t.src[full] = b
		rel := strings.TrimSuffix(p, ext)
		switch transpile.HostTreeRoleOf(p) {
		case transpile.HostTreeHead:
			t.head = b
		case transpile.HostTreeLayout:
			if transpile.IsFolderLayout(p) {
				t.layouts[transpile.FolderLayoutName(rel)] = b
			} else {
				t.layouts[strings.TrimPrefix(rel, "layouts/")] = b
			}
		case transpile.HostTreeComponent:
			t.components = append(t.components, transpile.HostTemplate{Name: full, Src: b, GoHost: true})
		case transpile.HostTreeError:
			t.errorPages[strings.TrimPrefix(rel, "errors/")] = b
		default:
			file := strings.TrimSuffix(full, ext)
			t.pages[file] = full
			index(t.byPascal, pascalOf(rel), file)
			if short := shortOf(rel); short != "" {
				index(t.byShort, short, file)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(t.components, func(i, j int) bool { return t.components[i].Name < t.components[j].Name })
	return t, nil
}

func index(m map[string]string, key, file string) {
	if _, dup := m[key]; dup {
		m[key] = ambiguous
	} else {
		m[key] = file
	}
}

// pascalOf normalizes a name for the struct ↔ file match
// (transpile.HostPageKey, which the language server pairs by too).
func pascalOf(p string) string { return transpile.HostPageKey(p) }

// shortOf is the key of the path without its [param] segments, "" for a
// path with none: the route's parameters are no part of what a page is
// called ([id]/edit is Edit).
func shortOf(p string) string { return transpile.HostPageShortKey(p) }

// fileFor finds the markup of a page type named name.
func (t *tree) fileFor(name string) (string, error) {
	key := pascalOf(name)
	for _, m := range []map[string]string{t.byPascal, t.byShort} {
		if p, ok := m[key]; ok {
			if p == ambiguous {
				return "", fmt.Errorf("embed: two files in %s answer to page %s; vuka.File pins one", t.describe(), name)
			}
			return p, nil
		}
	}
	var all []string
	for f := range t.pages {
		all = append(all, f+ext)
	}
	sort.Strings(all)
	return "", fmt.Errorf("embed: no markup for page %s: no %s%s in %s (pages: %s); vuka.File pins one", name, strings.ToLower(name), ext, t.describe(), strings.Join(all, ", "))
}

// describe names the tree in a message.
func (t *tree) describe() string {
	if t.name == "" {
		return "the pages tree"
	}
	return "the " + t.name + " tree"
}

// ambiguous marks a normalized name two files share.
const ambiguous = "\x00"

// buildManifest compiles the tree and assembles the manifest of the
// registered pages. islandsDir is where the engine serves built islands
// from: Islands' directory, or IslandsFS unpacked.
func buildManifest(c *config, t *tree, trees []*tree, schemas []*pageSchema, comps []*compSchema, islands []transpile.HostIsland, islandsDir string) ([]byte, error) {
	hctx := &transpile.HostContext{State: map[string][]string{}}
	for _, v := range c.vars {
		cv := hostir.ContextVar{Name: v.name, Fields: v.fields, Personal: true}
		if v.name == sharedName && v.fields == nil {
			if shape, ok := foundSharedMembers(); ok {
				cv.Fields = shape[""]
				for at, names := range shape {
					if at != "" {
						if cv.Members == nil {
							cv.Members = map[string][]string{}
						}
						cv.Members[at] = names
					}
				}
			}
		}
		hctx.Vars = append(hctx.Vars, cv)
	}
	all := slices.Clone(schemas)
	for _, cs := range comps {
		if cs.live {
			all = append(all, cs.pageSchema)
		}
	}
	for _, s := range all {
		if err := checkSignals(s); err != nil {
			return nil, err
		}
		if err := checkPresence(s); err != nil {
			return nil, err
		}
	}
	if err := checkKeptKeys(all); err != nil {
		return nil, err
	}
	compiled := map[*pageSchema]json.RawMessage{}
	// the root's pages and every component of the root, then each domain
	// tree's pages against its own components over the root's
	var templates []transpile.HostTemplate
	for _, s := range schemas {
		if s.tree == nil {
			templates = append(templates, pageTemplate(c, hctx, t, s))
		}
	}
	for _, cs := range comps {
		if cs.live && cs.tree == nil {
			pageTemplate(c, hctx, t, cs.pageSchema)
		}
	}
	b, err := transpile.EmitHostLayouts(templates, layoutTemplates(c, t), checked(c, t.components), hctx, islands)
	if err != nil {
		return nil, err
	}
	for _, s := range schemas {
		if s.tree != nil {
			continue
		}
		if compiled[s], err = rawTree(b.Pages[s.file]); err != nil {
			return nil, err
		}
	}
	for _, cs := range comps {
		if cs.live && cs.tree == nil {
			if compiled[cs.pageSchema], err = rawTree(b.Pages[cs.template]); err != nil {
				return nil, err
			}
		}
	}
	liveNames := map[string]bool{}
	for _, cs := range comps {
		if cs.live {
			liveNames[cs.name] = true
		}
	}
	for _, s := range schemas {
		why := s.liveWhy()
		if why == "" {
			why = irLiveWhy(compiled[s], liveNames)
		}
		for _, ln := range s.layouts {
			if why == "" && t.layoutStruct[ln] != nil {
				why = "its layout " + ln + " (a struct)"
			}
		}
		switch {
		case s.assertDoc && why != "":
			return nil, fmt.Errorf("embed: %s is NotLive, and %s needs a live page", s.name, why)
		case s.forceLive && why == "":
			why = "vuka.Live()"
		}
		s.docWhy = why
	}
	var tmpl []json.RawMessage
	for _, comp := range b.Components {
		raw, err := hostir.MarshalComponent(comp, "")
		if err != nil {
			return nil, err
		}
		tmpl = append(tmpl, raw)
	}
	var domainLayouts []map[string]any
	domChildren := map[*compSchema]bool{}
	domSlots := map[*compSchema][]string{}
	for _, dt := range trees {
		var own []*pageSchema
		var pages []transpile.HostTemplate
		for _, s := range schemas {
			if s.tree == dt {
				own = append(own, s)
				pages = append(pages, pageTemplate(c, hctx, dt, s))
			}
		}
		var live []*compSchema
		for _, cs := range comps {
			if cs.live && cs.tree == dt {
				live = append(live, cs)
				pageTemplate(c, hctx, dt, cs.pageSchema)
			}
		}
		if len(own) == 0 && len(live) == 0 {
			continue
		}
		db, err := transpile.EmitHostLayouts(pages, layoutTemplates(c, dt), checked(c, overlay(t, dt)), hctx, islands)
		if err != nil {
			return nil, err
		}
		mine := map[string]bool{}
		for _, c := range dt.components {
			mine[c.ComponentName()] = true
		}
		rename := map[string]string{}
		for n := range mine {
			rename[n] = dt.name + "." + n
		}
		for _, s := range own {
			ir, err := rawTree(db.Pages[s.file])
			if err != nil {
				return nil, err
			}
			if compiled[s], err = renameCalls(ir, rename); err != nil {
				return nil, err
			}
		}
		for _, cs := range live {
			ir, err := rawTree(db.Pages[cs.template])
			if err != nil {
				return nil, err
			}
			if compiled[cs.pageSchema], err = renameCalls(ir, rename); err != nil {
				return nil, err
			}
			domChildren[cs] = db.LiveChildren[cs.template]
			domSlots[cs] = db.LiveSlots[cs.template]
		}
		for _, comp := range db.Components {
			if !mine[comp.Name] {
				continue
			}
			raw, err := hostir.MarshalComponent(comp, "")
			if err != nil {
				return nil, err
			}
			if raw, err = renameCalls(raw, rename); err != nil {
				return nil, err
			}
			var withName map[string]json.RawMessage
			if err := json.Unmarshal(raw, &withName); err != nil {
				return nil, err
			}
			withName["name"], _ = json.Marshal(rename[comp.Name])
			if raw, err = json.Marshal(withName); err != nil {
				return nil, err
			}
			tmpl = append(tmpl, raw)
		}
		for _, lname := range sortedKeys(dt.layouts) {
			if cs := dt.layoutStruct[lname]; cs != nil {
				if !domChildren[cs] {
					return nil, fmt.Errorf("embed: %s/%s: the layout's struct %s places the page where its markup writes {children}, and %s has none", dt.name, cs.template, cs.typeName, cs.template)
				}
				domainLayouts = append(domainLayouts, map[string]any{"name": dt.name + treeSep + lname, "component": cs.name})
				continue
			}
			ir, err := rawTree(db.Layouts["layouts/"+lname+ext])
			if err != nil {
				return nil, err
			}
			if ir, err = renameCalls(ir, rename); err != nil {
				return nil, err
			}
			domainLayouts = append(domainLayouts, map[string]any{"name": dt.name + treeSep + lname, "ir": ir})
		}
	}
	name := c.name
	if name == "" {
		name = "app"
	}
	m := map[string]any{"v": 0, "name": name}
	var routes, components []any
	for _, s := range schemas {
		comp := map[string]any{"name": s.name, "ir": compiled[s], "state": stateOf(s), "events": eventNames(s)}
		if k := manifestKey(s); k != nil {
			comp["key"] = k
		}
		if hm := s.htmlMethodNames(); len(hm) > 0 {
			comp["html_methods"] = hm
		}
		if s.docWhy == "" {
			comp["live"] = false
		}
		if rf := rowFormsOf(s); len(rf) > 0 {
			comp["row_forms"] = rf
		}
		if s.onChange != nil {
			comp["on_change"] = true
		}
		if _, ok := s.computed["Title"]; ok {
			comp["title_call"] = true
		}
		if _, ok := s.computed["Crumbs"]; ok {
			comp["crumbs_call"] = true
		}
		if len(s.groups) > 0 {
			comp["deferred"] = deferredOf(s)
		}
		components = append(components, comp)
		r := map[string]any{"path": s.route, "component": s.name}
		if s.routeName != "" {
			r["name"] = s.routeName
		}
		if len(s.layouts) > 0 {
			r["layouts"] = s.layouts
		}
		if len(s.guards) > 0 {
			r["guards"] = s.guards
		}
		routes = append(routes, r)
	}
	for _, cs := range comps {
		if cs.live {
			lc := map[string]any{"name": cs.name, "ir": compiled[cs.pageSchema], "state": stateOf(cs.pageSchema), "events": eventNames(cs.pageSchema), "embedded": true}
			if hm := cs.htmlMethodNames(); len(hm) > 0 {
				lc["html_methods"] = hm
			}
			if cs.shared {
				lc["shared"] = true
			}
			if k := manifestKey(cs.pageSchema); k != nil {
				lc["key"] = k
			}
			children, slots := b.LiveChildren[cs.template], b.LiveSlots[cs.template]
			if cs.tree != nil {
				children, slots = domChildren[cs], domSlots[cs]
			}
			if children {
				lc["children"] = true
			}
			if len(slots) > 0 {
				lc["slots"] = slots
			}
			if rf := rowFormsOf(cs.pageSchema); len(rf) > 0 {
				lc["row_forms"] = rf
			}
			components = append(components, lc)
		}
	}
	m["routes"], m["components"] = routes, components
	if ext := externalOf(c, schemas); len(ext) > 0 {
		m["external"] = ext
	}
	if len(hctx.Vars) > 0 {
		m["context"] = hctx.Vars
	}
	if len(tmpl) > 0 {
		m["templates"] = tmpl
	}
	var layouts []any
	for _, lname := range sortedKeys(t.layouts) {
		if cs := t.layoutStruct[lname]; cs != nil {
			if !b.LiveChildren[cs.template] {
				return nil, fmt.Errorf("embed: %s: the layout's struct %s places the page where its markup writes {children}, and %s has none", cs.template, cs.typeName, cs.template)
			}
			layouts = append(layouts, map[string]any{"name": lname, "component": cs.name})
			continue
		}
		ir, err := rawTree(b.Layouts["layouts/"+lname+ext])
		if err != nil {
			return nil, err
		}
		layouts = append(layouts, map[string]any{"name": lname, "ir": ir})
	}
	for _, l := range domainLayouts {
		layouts = append(layouts, l)
	}
	if layouts != nil {
		m["layouts"] = layouts
	}
	if t.head != nil {
		doc, err := transpile.EmitHeadIR("layouts/head"+ext, t.head)
		if err != nil {
			return nil, err
		}
		raw, err := hostir.MarshalDocument(doc, "")
		if err != nil {
			return nil, err
		}
		var d map[string]any
		json.Unmarshal(raw, &d)
		for k, v := range d {
			m[k] = v
		}
	}
	var errPages []any
	for _, key := range sortedKeys(t.errorPages) {
		file := "errors/" + key + ext
		eb, err := transpile.EmitHostContextIslands([]transpile.HostTemplate{{Name: file, Src: t.errorPages[key]}}, t.components, nil, islands)
		if err != nil {
			return nil, err
		}
		ir, err := rawTree(eb.Pages[file])
		if err != nil {
			return nil, err
		}
		e := map[string]any{"ir": ir}
		if key != "default" {
			var n int
			if _, err := fmt.Sscanf(key, "%d", &n); err != nil {
				return nil, fmt.Errorf("embed: error page %q: a status (errors/404%s) or default", key, ext)
			}
			e["status"] = n
		}
		errPages = append(errPages, e)
	}
	if errPages != nil {
		m["errors"] = errPages
	}
	if c.identity != nil {
		m["identity"] = map[string]any{}
	}
	if c.forms != nil {
		m["forms"] = c.forms.manifest()
	}
	if islandsDir != "" {
		m["islands"] = map[string]any{"dir": islandsDir}
	}
	return json.Marshal(m)
}

// layoutTemplates are the tree's layouts, named by their files.
func layoutTemplates(c *config, t *tree) []transpile.HostTemplate {
	var out []transpile.HostTemplate
	for _, lname := range sortedKeys(t.layouts) {
		if t.layoutStruct[lname] != nil {
			continue // compiled as the component it is
		}
		out = append(out, transpile.HostTemplate{Name: "layouts/" + lname + ext, Src: t.layouts[lname], GoHost: true, Checker: importChecker(c, nil)})
	}
	return out
}

// pageTemplate is a page's template, its state recorded for the compile.
func pageTemplate(c *config, hctx *transpile.HostContext, t *tree, s *pageSchema) transpile.HostTemplate {
	var fields []string
	for _, f := range s.fieldsOf(isManifest) {
		fields = append(fields, f.name)
	}
	hctx.State[s.file] = fields
	return transpile.HostTemplate{Name: s.file, Src: t.src[s.file], GoHost: true, GoHome: goHome(s), Checker: importChecker(c, s), Methods: s.computedNames(), HTMLMethods: s.htmlMethodNames(), PathType: s.pathType(), Type: s.hostType(), Signals: signalNames(s)}
}

// stateOf is the manifest's state: what each field's kind declares.
func stateOf(s *pageSchema) map[string]any {
	state := map[string]any{}
	for _, f := range s.fields {
		if m := f.kind.spec().manifest; m != nil {
			state[f.name] = m(s, f)
		}
	}
	return state
}

// deferredOf is the manifest's deferred groups of a page.
func deferredOf(s *pageSchema) map[string]any {
	out := map[string]any{}
	for name, g := range s.groups {
		d := map[string]any{"fields": g.fields}
		if g.visible {
			d["when"] = "visible"
		}
		out[name] = d
	}
	return out
}

// rowFormsOf is a page's forms of stream rows: the form struct an event
// takes last, when no Form[F] field of the page holds that struct; a
// <ui.RowForm form="rename"> names it by the event.
func rowFormsOf(s *pageSchema) map[string]any {
	held := map[reflect.Type]bool{}
	for _, f := range s.fields {
		if f.form != nil {
			held[f.form.typ] = true
		}
	}
	out := map[string]any{}
	for name, mi := range s.events {
		if mi.formSpec != nil && !held[mi.formSpec.typ] {
			out[name] = mi.formSpec.declaration(false, nil)
		}
	}
	return out
}

func eventNames(s *pageSchema) []string {
	names := []string{}
	for n := range s.events {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func rawTree(t *hostir.Tree) (json.RawMessage, error) {
	if t == nil {
		return nil, nil
	}
	return hostir.Marshal(t, "")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// defaultRoute is a page's path when Route doesn't declare one.
func defaultRoute(name string) string {
	if name == "Index" || name == "Home" {
		return "/"
	}
	return "/" + strings.ToLower(name)
}

// externalOf are the program's own named routes the manifest links to:
// none at a page's path or under a page's name.
func externalOf(c *config, schemas []*pageSchema) []map[string]string {
	if c.external == nil {
		return nil
	}
	taken := map[string]bool{}
	for _, s := range schemas {
		taken[s.route] = true
		if s.routeName != "" {
			taken[s.routeName] = true
		}
	}
	var out []map[string]string
	for _, x := range c.external() {
		if x.Name == "" || taken[x.Name] || taken[x.Path] {
			continue
		}
		out = append(out, map[string]string{"name": x.Name, "path": x.Path})
	}
	return out
}

// docNodes are the dynamic nodes a page of plain HTML is made of: a value, a
// condition, a loop, a binding of a local, a component's own call and its
// content. Any other node (an event, a command of the browser, a binding, a
// kit component, an island, an upload, a deferred section) needs the runtime,
// so the page is live.
var docNodes = map[string]bool{"v": true, "cat": true, "if": true, "for": true, "let": true, "call": true, "children": true, "cslot": true, "slot": true, "part": true}

// irLiveWhy is why the IR (a page's compiled tree) needs a live page: the
// first node that does, or a call of a live component; "" for none.
func irLiveWhy(ir json.RawMessage, live map[string]bool) string {
	var v any
	if json.Unmarshal(ir, &v) != nil {
		return "its markup"
	}
	var why string
	var walk func(v any)
	walk = func(v any) {
		if why != "" {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			if t, ok := x["t"].(string); ok {
				switch {
				case !docNodes[t]:
					why = "a " + t + " node in its markup"
					return
				case t == "call":
					if c, _ := x["component"].(string); live[c] {
						why = "the live component " + c
						return
					}
				}
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return why
}

// PageReport says whether a page is live, and why: what vuka:check lists.
type PageReport struct {
	Page  string // the page's name
	Route string
	Live  bool
	Why   string // what needs the connection; "" for a document
}

// Report is the pages of the app, each live or a document, after the build.
func (a *App) Report(ctx context.Context) ([]PageReport, error) {
	b, err := a.ready(ctx)
	if err != nil {
		return nil, err
	}
	var out []PageReport
	for _, s := range b.br.schemas {
		if s.embedded || s.route == "" {
			continue
		}
		out = append(out, PageReport{Page: s.name, Route: s.route, Live: s.docWhy != "", Why: s.docWhy})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Route < out[j].Route })
	return out, nil
}
