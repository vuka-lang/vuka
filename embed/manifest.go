package embed

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"unicode"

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

// tree is the pages FS, read once per build.
type tree struct {
	pages      map[string]string // path without .vuka.html → full path (top-level tree, not components/layouts/errors)
	components []transpile.HostTemplate
	layouts    map[string][]byte // name → source
	errorPages map[string][]byte // "default" or a status → source
	head       []byte
	byPascal   map[string]string // PascalCase(path) → page path (sans ext)
	src        map[string][]byte
}

const ext = ".vuka.html"

func readTree(fsys fs.FS) (*tree, error) {
	t := &tree{pages: map[string]string{}, layouts: map[string][]byte{}, errorPages: map[string][]byte{}, byPascal: map[string]string{}, src: map[string][]byte{}}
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
		t.src[p] = b
		name := strings.TrimSuffix(p, ext)
		switch {
		case p == "layouts/head"+ext:
			t.head = b
		case strings.HasPrefix(p, "layouts/"):
			t.layouts[strings.TrimPrefix(name, "layouts/")] = b
		case strings.HasPrefix(p, "components/"):
			t.components = append(t.components, transpile.HostTemplate{Name: p, Src: b})
		case strings.HasPrefix(p, "errors/"):
			t.errorPages[strings.TrimPrefix(name, "errors/")] = b
		default:
			t.pages[name] = p
			key := pascalOf(name)
			if _, dup := t.byPascal[key]; dup {
				t.byPascal[key] = ambiguous
			} else {
				t.byPascal[key] = name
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

// pascalOf normalizes a name for the struct ↔ file match: letters and
// digits, lowercased — rooms/view, RoomsView and order-row all become one
// key, since the file's name can't say where the type's words break.
func pascalOf(p string) string {
	var b strings.Builder
	for _, r := range p {
		switch r {
		case '/', '-', '_', '.':
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// fileFor finds the markup of a page type named name.
func (t *tree) fileFor(name string) (string, error) {
	if p, ok := t.byPascal[pascalOf(name)]; ok {
		if p == ambiguous {
			return "", fmt.Errorf("embed: two files in the pages tree answer to page %s; embed.File pins one", name)
		}
		return p, nil
	}
	var all []string
	for f := range t.pages {
		all = append(all, f+ext)
	}
	sort.Strings(all)
	return "", fmt.Errorf("embed: no markup for page %s: no %s%s in the pages tree (pages: %s); embed.File pins one", name, strings.ToLower(name), ext, strings.Join(all, ", "))
}

// ambiguous marks a normalized name two files share.
const ambiguous = "\x00"

// buildManifest compiles the tree and assembles the manifest of the
// registered pages. islandsDir is where the engine serves built islands
// from: Islands' directory, or IslandsFS unpacked.
func buildManifest(c *config, t *tree, schemas []*pageSchema, islands []transpile.HostIsland, islandsDir string) ([]byte, error) {
	hctx := &transpile.HostContext{State: map[string][]string{}}
	var templates []transpile.HostTemplate
	for _, s := range schemas {
		var fields, signals []string
		for _, f := range s.fields {
			switch f.kind {
			case kindPlain, kindURL, kindBind, kindSignal, kindStream:
				fields = append(fields, f.name)
			}
			if f.kind == kindSignal {
				signals = append(signals, f.name)
			}
		}
		hctx.State[s.file] = fields
		templates = append(templates, transpile.HostTemplate{Name: s.file, Src: t.src[s.file], Signals: signals})
	}
	b, err := transpile.EmitHostContextIslands(templates, t.components, hctx, islands)
	if err != nil {
		return nil, err
	}
	name := c.name
	if name == "" {
		name = "app"
	}
	m := map[string]any{"v": 0, "name": name}
	var routes, components []any
	for _, s := range schemas {
		ir, err := rawTree(b.Pages[s.file])
		if err != nil {
			return nil, err
		}
		comp := map[string]any{"name": s.name, "ir": ir, "state": stateOf(s), "events": eventNames(s)}
		if s.onChange != nil {
			comp["on_change"] = true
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
	m["routes"], m["components"] = routes, components
	if len(b.Components) > 0 {
		raw, err := hostir.MarshalComponents(b.Components, "")
		if err != nil {
			return nil, err
		}
		m["templates"] = json.RawMessage(raw)
	}
	var layouts []any
	for _, lname := range sortedKeys(t.layouts) {
		lt, err := transpile.EmitLayoutIRContext("layouts/"+lname+ext, t.layouts[lname], hctx)
		if err != nil {
			return nil, err
		}
		ir, err := rawTree(lt)
		if err != nil {
			return nil, err
		}
		layouts = append(layouts, map[string]any{"name": lname, "ir": ir})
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
	if islandsDir != "" {
		m["islands"] = map[string]any{"dir": islandsDir}
	}
	return json.Marshal(m)
}

func stateOf(s *pageSchema) map[string]any {
	state := map[string]any{}
	for _, f := range s.fields {
		switch f.kind {
		case kindPlain, kindURL, kindBind:
			d := map[string]any{"kind": f.wire}
			if f.kind == kindURL {
				d["url"] = f.url
			}
			if f.kind == kindBind {
				bind := map[string]any{}
				if f.debounce > 0 {
					bind["debounce"] = f.debounce.Milliseconds()
				}
				d["bind"] = bind
			}
			state[f.name] = d
		case kindSignal:
			d := map[string]any{"kind": "signal"}
			if f.initial != nil {
				d["initial"] = jsonValue(f.initial)
			}
			state[f.name] = d
		case kindStream:
			d := map[string]any{"kind": "stream", "key": []string{f.key}}
			if f.limit > 0 {
				d["limit"] = f.limit
			}
			state[f.name] = d
		}
	}
	return state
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
