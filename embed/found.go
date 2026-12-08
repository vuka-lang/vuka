package vuka

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
)

// What vuka generate finds in the module's Go registers itself here, from
// the init of generated files (vuka_imports_gen.go, vuka_pages_gen.go):
// the structs that sit beside their markup, the layouts a page's
// //vuka:layout directive names, and the keys the app's share function
// returns. An App reads them when it builds, so a pages tree needs no
// struct list. Everything an app lists itself (Components, a Folder's
// structs, Layouts, SharedFields) wins over what is found.

type foundFile struct {
	root   string // the markup tree's directory, slash-separated, from the module root
	file   string // the markup's path in the tree, without .vuka.html
	proto  any
	comp   bool
	layout bool
}

type foundLayout struct {
	at    string // file:line of the directive
	names []string
}

var found struct {
	mu      sync.Mutex
	files   []foundFile
	layouts map[reflect.Type]foundLayout
	shared  map[string][]string
	shape   bool
	note    string
}

// RegisterComponent registers the struct at proto, found beside
// components/…/x.vuka.html (file is "components/x") in the markup tree at
// root. Generated code calls it; an app never does.
func RegisterComponent(root, file string, proto any) {
	register(foundFile{root: root, file: file, proto: proto, comp: true})
}

// RegisterLayoutStruct registers the struct at proto, found beside a layout:
// layouts/shell.vuka.html (file is "layouts/shell") or a folder's
// _layout.vuka.html (file is "(admin)/_layout"). Generated code calls it.
func RegisterLayoutStruct(root, file string, proto any) {
	register(foundFile{root: root, file: file, proto: proto, layout: true})
}

// RegisterPage registers the struct at proto, found beside the page file
// (file, in the tree at root, without .vuka.html). Generated code calls it.
func RegisterPage(root, file string, proto any) {
	register(foundFile{root: root, file: file, proto: proto})
}

func register(f foundFile) {
	found.mu.Lock()
	defer found.mu.Unlock()
	for i, g := range found.files {
		if g.root == f.root && g.file == f.file && g.comp == f.comp && g.layout == f.layout {
			found.files[i] = f
			return
		}
	}
	found.files = append(found.files, f)
}

// RegisterLayouts registers the layouts a page struct's //vuka:layout
// directive (at, its file:line) names, outermost first. Generated code
// calls it.
func RegisterLayouts(proto any, at string, names ...string) {
	t := reflect.TypeOf(proto)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	found.mu.Lock()
	defer found.mu.Unlock()
	if found.layouts == nil {
		found.layouts = map[reflect.Type]foundLayout{}
	}
	found.layouts[t] = foundLayout{at: at, names: names}
}

// RegisterShared registers the keys the app's share function returns and,
// for a value whose type has fields, their members: the keys of ctx.shared
// by dotted path, "" the top. A path absent from members reads any member.
// Generated code calls it.
func RegisterShared(members map[string][]string) {
	found.mu.Lock()
	defer found.mu.Unlock()
	found.shared, found.shape = members, true
}

// RegisterSharedNote registers why the share function's keys couldn't be
// read, for the app to say once (App.SharedNote). Generated code calls it.
func RegisterSharedNote(why string) {
	found.mu.Lock()
	defer found.mu.Unlock()
	found.note = why
}

// SharedNote says why ctx.shared stays untyped when vuka generate couldn't
// read the share function: its keys are computed, or merged from calls.
// "" when it did, or SharedFields types it.
func (a *App) SharedNote() string {
	for _, v := range a.cfg.vars {
		if v.name == sharedName && v.fields != nil {
			return ""
		}
	}
	found.mu.Lock()
	defer found.mu.Unlock()
	return found.note
}

func foundLayoutsOf(typ reflect.Type) (foundLayout, bool) {
	found.mu.Lock()
	defer found.mu.Unlock()
	l, ok := found.layouts[typ]
	return l, ok
}

func foundSharedMembers() (map[string][]string, bool) {
	found.mu.Lock()
	defer found.mu.Unlock()
	return found.shared, found.shape
}

// foundIn is what is registered for a tree whose markup is files (their
// paths in the tree, without .vuka.html). A tree belongs to the root that
// holds the most of its files and none that it lacks: two trees of the
// same layout, one struct each beside the same file name, stay apart. A
// tie between roots is an error.
func foundIn(files map[string]bool) ([]foundFile, string, error) {
	found.mu.Lock()
	defer found.mu.Unlock()
	if len(found.files) == 0 {
		return nil, "", nil
	}
	type tally struct{ have, miss int }
	byRoot := map[string]*tally{}
	for _, f := range found.files {
		t := byRoot[f.root]
		if t == nil {
			t = &tally{}
			byRoot[f.root] = t
		}
		if files[f.file] {
			t.have++
		} else {
			t.miss++
		}
	}
	best, bestScore := []string{}, 0
	for root, t := range byRoot {
		score := t.have - t.miss
		if t.have == 0 || score < 1 {
			continue
		}
		switch {
		case score > bestScore:
			best, bestScore = []string{root}, score
		case score == bestScore:
			best = append(best, root)
		}
	}
	switch len(best) {
	case 0:
		return nil, "", nil
	case 1:
		var out []foundFile
		for _, f := range found.files {
			if f.root == best[0] && files[f.file] {
				out = append(out, f)
			}
		}
		return out, best[0], nil
	}
	sort.Strings(best)
	return nil, "", fmt.Errorf("embed: the structs found beside markup fit the tree equally in %s: list the structs (Components, Folder's protos) to say which", strings.Join(best, " and "))
}

// stemsOf is the markup of the tree t as foundIn matches it.
func (t *tree) stems() map[string]bool {
	out := make(map[string]bool, len(t.src))
	for p := range t.src {
		if t.name != "" {
			p = strings.TrimPrefix(p, t.name+treeSep)
		}
		out[strings.TrimSuffix(p, ext)] = true
	}
	return out
}

// checkLayoutNames is the error for a //vuka:layout directive naming a
// layout the page's trees don't have, at the directive's file:line.
func checkLayoutNames(s *pageSchema, fl foundLayout, pt, root *tree) error {
	var have []string
	known := map[string]bool{}
	for _, t := range []*tree{pt, root} {
		if t == nil {
			continue
		}
		for n := range t.layouts {
			if !known[n] {
				known[n] = true
				have = append(have, n)
			}
		}
	}
	sort.Strings(have)
	for _, n := range fl.names {
		if !known[n] {
			hint := "layouts: " + strings.Join(have, ", ")
			if near := nearest(n, have); near != "" {
				hint = "did you mean " + near + "? " + hint
			}
			return fmt.Errorf("%s: //vuka:layout names %q, and no layouts/%s%s is in %s (%s)", fl.at, n, n, ext, root.describe(), hint)
		}
	}
	return nil
}

// nearest is the name closest to got, "" when none is near.
func nearest(got string, names []string) string {
	best, score := "", 3
	for _, n := range names {
		if d := editDistance(strings.ToLower(got), strings.ToLower(n)); d < score {
			best, score = n, d
		}
	}
	return best
}

// foundPageFile is the markup a page struct was found beside, in the tree
// t: its path without .vuka.html, "" when it wasn't found there.
func foundPageFile(typ reflect.Type, t *tree) (string, error) {
	fs, _, err := foundIn(t.stems())
	if err != nil {
		return "", err
	}
	for _, f := range fs {
		if f.comp || f.layout {
			continue
		}
		if pt := reflect.TypeOf(f.proto); pt != nil && pt.Kind() == reflect.Pointer && pt.Elem() == typ {
			if t.name != "" {
				return t.name + treeSep + f.file, nil
			}
			return f.file, nil
		}
	}
	return "", nil
}
