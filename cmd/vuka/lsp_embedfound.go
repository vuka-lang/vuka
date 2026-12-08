package main

import (
	"bytes"
	"hash/fnv"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/vuka-lang/vuka/v2/toolchain/embedimports"
	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// The editor reads what vuka generate finds: the keys of the app's share
// function type ctx.shared in markup, and //vuka:layout completes the
// names of the layouts the app's trees hold.

var shareCache sync.Map // module root → *shareEntry

type shareEntry struct {
	mu    sync.Mutex
	fp    uint64
	done  bool
	shape *embedimports.Shape
	ok    bool
}

// shareFingerprint changes when a Go file of the module does.
func (m *embedModule) shareFingerprint() (uint64, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	paths := make([]string, 0, len(m.files))
	for p := range m.files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	h := fnv.New64a()
	for _, p := range paths {
		f := m.files[p]
		h.Write([]byte(p + "\x00" + f.mod.String() + "\x00" + strconv.FormatInt(f.size, 10) + "\x00"))
	}
	return h.Sum64(), paths
}

// withSharedShape adds what the share function says of ctx.shared to the
// variables: the app's shared variable takes its keys, unless the app
// lists them (SharedFields), and an Inertia app's, which declares none in
// its Go, gets one.
func (m *embedModule) withSharedShape(vars []hostir.ContextVar) []hostir.ContextVar {
	fp, files := m.shareFingerprint()
	v, _ := shareCache.LoadOrStore(m.root, &shareEntry{})
	e := v.(*shareEntry)
	e.mu.Lock()
	if !e.done || e.fp != fp {
		e.fp, e.done = fp, true
		_, modPath, _ := load.ModuleRoot(m.root)
		e.shape, e.ok = shareShape(m.root, modPath, files)
	}
	shape, ok := e.shape, e.ok
	e.mu.Unlock()
	if !ok || shape == nil || shape.Members == nil {
		return vars
	}
	for i, cv := range vars {
		if cv.Name == hostir.SharedName {
			if cv.Fields == nil {
				vars[i].Fields, vars[i].Members = shape.Members[""], membersBelow(shape.Members)
			}
			return vars
		}
	}
	return append(vars, hostir.ContextVar{Name: hostir.SharedName, Fields: shape.Members[""], Members: membersBelow(shape.Members), Personal: true})
}

func membersBelow(all map[string][]string) map[string][]string {
	var out map[string][]string
	for at, names := range all {
		if at == "" {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		out[at] = names
	}
	return out
}

// embedLayoutNames are the layouts the trees of the app at root hold.
func embedLayoutNames(root string) []string {
	m := embedModuleOf(root)
	m.mu.Lock()
	var dirs []string
	for _, d := range m.dirs {
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, filepath.FromSlash(d))
		}
		dirs = append(dirs, d)
	}
	for _, t := range m.trees {
		dirs = append(dirs, t.dir)
	}
	m.mu.Unlock()
	var names []string
	for _, d := range dirs {
		es, err := os.ReadDir(filepath.Join(d, "layouts"))
		if err != nil {
			continue
		}
		for _, e := range es {
			if n, ok := strings.CutSuffix(e.Name(), ".vuka.html"); ok && !e.IsDir() && n != "head" && !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	sort.Strings(names)
	return names
}

// layoutDirectiveCompletion are the completion items for a //vuka:layout
// line of the Go file at path, when off is in its names; ok says it is one.
func layoutDirectiveCompletion(path string, src []byte, off int) (items []map[string]any, ok bool) {
	if off > len(src) {
		return nil, false
	}
	start := bytes.LastIndexByte(src[:off], '\n') + 1
	line := string(src[start:off])
	rest, found := strings.CutPrefix(strings.TrimLeft(line, " \t"), "//vuka:layout")
	if !found || rest != "" && rest[0] != ' ' {
		return nil, false
	}
	root := moduleRootOf(filepath.Dir(path))
	if root == "" || !load.UsesEmbed(root) {
		return nil, false
	}
	have := strings.Fields(rest)
	for _, n := range embedLayoutNames(root) {
		if slices.Contains(have, n) && !strings.HasSuffix(line, n) {
			continue
		}
		items = append(items, map[string]any{"label": n, "kind": 12, "detail": "layout", "documentation": "layouts/" + n + ".vuka.html"})
	}
	return items, true
}
