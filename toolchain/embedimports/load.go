package embedimports

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/build"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Package is a loaded package.
type Package struct {
	Path  string
	Name  string
	Dir   string
	Files []string // its Go files, absolute
	Types *types.Package
}

// Set is the packages one load found, with the file set their positions
// are in.
type Set struct {
	Fset *token.FileSet
	Pkgs map[string]*Package // by import path: the requested ones, and their dependencies
	// Errors say why a requested package isn't in Pkgs: it isn't there, or
	// doesn't compile.
	Errors map[string]string

	fingerprint []fileStat
}

type fileStat struct {
	path string
	mod  int64
	size int64
}

type listed struct {
	ImportPath string
	Name       string
	Dir        string
	Export     string
	GoFiles    []string
	CgoFiles   []string
	Standard   bool
	DepOnly    bool
	Error      *struct{ Err string }
}

var (
	cacheMu sync.Mutex
	cache   = map[string]*Set{}
)

// GoTool is the go command to run: the toolchain's own, not the first on
// PATH, which may be a shim that adds generated files.
func GoTool() string {
	if r := build.Default.GOROOT; r != "" {
		p := filepath.Join(r, "bin", "go")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("go"); err == nil {
		return p
	}
	return "go"
}

// Load loads the packages at the import paths, as the module at root sees
// them: their types, and those of what they import. The answer is kept
// until a Go file of a package outside the standard library, or go.mod,
// changes.
func Load(root string, paths ...string) (*Set, error) {
	paths = append([]string(nil), paths...)
	sort.Strings(paths)
	key := root + "\x00" + strings.Join(paths, "\x00")
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if s := cache[key]; s != nil && s.fresh(root) {
		return s, nil
	}
	s, err := load(root, paths)
	if err != nil {
		delete(cache, key)
		return nil, err
	}
	cache[key] = s
	return s, nil
}

func (s *Set) fresh(root string) bool {
	for _, f := range s.fingerprint {
		fi, err := os.Stat(f.path)
		if err != nil || fi.ModTime().UnixNano() != f.mod || fi.Size() != f.size {
			return false
		}
	}
	return true
}

func stat(path string) (fileStat, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStat{path: path}, false
	}
	return fileStat{path, fi.ModTime().UnixNano(), fi.Size()}, true
}

func load(root string, paths []string) (*Set, error) {
	if len(paths) == 0 {
		return &Set{Fset: token.NewFileSet(), Pkgs: map[string]*Package{}, Errors: map[string]string{}}, nil
	}
	args := append([]string{"list", "-e", "-export", "-deps", "-json=ImportPath,Name,Dir,Export,GoFiles,CgoFiles,Standard,DepOnly,Error", "--"}, paths...)
	cmd := exec.Command(GoTool(), args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOFLAGS="+dropOverlay(os.Getenv("GOFLAGS")))
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil && out.Len() == 0 {
		return nil, fmt.Errorf("go list: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	s := &Set{Fset: token.NewFileSet(), Pkgs: map[string]*Package{}, Errors: map[string]string{}}
	byPath := map[string]*listed{}
	dec := json.NewDecoder(&out)
	var order []*listed
	for {
		var l listed
		if err := dec.Decode(&l); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		byPath[l.ImportPath] = &l
		order = append(order, &l)
		if !l.Standard {
			for _, f := range append(append([]string(nil), l.GoFiles...), l.CgoFiles...) {
				if st, ok := stat(filepath.Join(l.Dir, f)); ok {
					s.fingerprint = append(s.fingerprint, st)
				}
			}
			if l.Dir != "" {
				if st, ok := stat(l.Dir); ok {
					s.fingerprint = append(s.fingerprint, st)
				}
			}
		}
	}
	for _, f := range []string{"go.mod", "go.sum", "go.work"} {
		if st, ok := stat(filepath.Join(root, f)); ok {
			s.fingerprint = append(s.fingerprint, st)
		}
	}
	lookup := func(path string) (io.ReadCloser, error) {
		l := byPath[path]
		if l == nil || l.Export == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(l.Export)
	}
	imp := importer.ForCompiler(s.Fset, "gc", lookup)
	for _, l := range order {
		if l.Error != nil && !l.DepOnly {
			s.Errors[l.ImportPath] = strings.TrimSpace(l.Error.Err)
			continue
		}
		if l.Export == "" {
			continue
		}
		tp, err := imp.Import(l.ImportPath)
		if err != nil {
			s.Errors[l.ImportPath] = err.Error()
			continue
		}
		p := &Package{Path: l.ImportPath, Name: l.Name, Dir: l.Dir, Types: tp}
		for _, f := range l.GoFiles {
			p.Files = append(p.Files, filepath.Join(l.Dir, f))
		}
		s.Pkgs[l.ImportPath] = p
	}
	for _, p := range paths {
		if s.Pkgs[p] == nil && s.Errors[p] == "" {
			s.Errors[p] = "not found"
		}
	}
	return s, nil
}

// dropOverlay is GOFLAGS without -overlay: a package's types are its own
// source's, not an overlay the shim added.
func dropOverlay(flags string) string {
	var out []string
	for _, f := range strings.Fields(flags) {
		if !strings.HasPrefix(f, "-overlay") {
			out = append(out, f)
		}
	}
	return strings.Join(out, " ")
}
