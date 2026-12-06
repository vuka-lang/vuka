package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// A host project's templates (a Python app's) compile to template IR, as
// the host build compiles them with vuka ir: a page is markup after its
// <script lang="python">, a layout or a component is markup alone, reading
// the state of what it wraps or is given. The editor checks them so,
// never as Go templates asked for the struct they render.

// hostTemplateRoot is the root of the host project the template at path,
// src, belongs to: its first element is a host-language script; or it is
// in a host project as the CLI finds one (hostProjectRoot: pages/ beside
// app.py, pyproject.toml or vuka.toml, no go.mod above); or the pages/ of
// the folder nearest it holding one have a host page.
func hostTemplateRoot(path string, src []byte) (string, bool) {
	dir := filepath.Dir(path)
	if root, ok := hostProjectRoot(dir); ok {
		return root, true
	}
	root := pagesRoot(dir)
	if hostPage(src) {
		if root == "" {
			root = dir
		}
		return root, true
	}
	return root, root != "" && hostPagesIn(filepath.Join(root, "pages"))
}

// hostScriptOpen is a host-language script's start tag.
var hostScriptOpen = regexp.MustCompile(`(?i)^<script\b[^>]*\blang\s*=\s*["']?(?:python|php)\b`)

// hostPage reports whether the template src is a host page: its first
// element, after blank space and comments, a host-language script.
func hostPage(src []byte) bool {
	s := string(src)
	for {
		s = strings.TrimLeft(s, " \t\r\n\ufeff")
		if !strings.HasPrefix(s, "<!--") {
			break
		}
		end := strings.Index(s, "-->")
		if end < 0 {
			return false
		}
		s = s[end+3:]
	}
	return hostScriptOpen.MatchString(s)
}

// pagesRoot is the folder nearest dir (dir itself or one above it) with a
// pages folder in it; "" when none has.
func pagesRoot(dir string) string {
	d, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		if fi, err := os.Stat(filepath.Join(d, "pages")); err == nil && fi.IsDir() {
			return d
		}
		up := filepath.Dir(d)
		if up == d {
			return ""
		}
		d = up
	}
}

// hostPagesSeen remembers, for a while, whether a pages folder has a host
// page: the check runs as the editor's text changes.
var hostPagesSeen sync.Map // pages folder → hostPagesEntry

type hostPagesEntry struct {
	host bool
	at   time.Time
}

const hostPagesTTL = 5 * time.Second

// hostPagesIn reports whether a template under the pages folder dir is a
// host page, its first element a host-language script.
func hostPagesIn(dir string) bool {
	if v, ok := hostPagesSeen.Load(dir); ok && time.Since(v.(hostPagesEntry).at) < hostPagesTTL {
		return v.(hostPagesEntry).host
	}
	found := errors.New("found")
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".vuka.html") {
			return nil
		}
		if src, err := os.ReadFile(p); err == nil && hostPage(src) {
			return found
		}
		return nil
	})
	host := err == found
	hostPagesSeen.Store(dir, hostPagesEntry{host, time.Now()})
	return host
}

// hostCheck is what the host build reports of the template at path, src,
// in the host project at root: as a page (placing the project's
// components and islands), a layout, the document's head
// (layouts/head.vuka.html) or a component, by where it is.
func hostCheck(root, path string, src []byte) transpile.ErrorList {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		rel = filepath.Base(path)
	}
	rel = filepath.ToSlash(rel)
	var errs error
	switch {
	case rel == "layouts/head.vuka.html":
		_, errs = transpile.EmitHeadIR(path, src)
	case strings.HasPrefix(rel, "layouts/"):
		_, errs = transpile.EmitLayoutIRContext(path, src, nil)
	default:
		comps, err := readTemplates(findComponentsIn(root))
		if err != nil {
			comps = nil
		}
		var pages []transpile.HostTemplate
		inComps := false
		for i, c := range comps {
			if sameFile(c.Name, path) {
				comps[i].Name, comps[i].Src, inComps = path, src, true
			}
		}
		if !inComps {
			pages = append(pages, transpile.HostTemplate{Name: path, Src: src})
		}
		var islands []transpile.HostIsland
		if dir := filepath.Join(root, hostIslandsDir); dirExists(dir) {
			if islands, _, err = hostIslands(root, dir); err != nil {
				islands = []transpile.HostIsland{}
			}
		}
		_, errs = transpile.EmitHostContextIslands(pages, comps, nil, islands)
	}
	if errs == nil {
		return nil
	}
	var list transpile.ErrorList
	var e *transpile.Error
	switch {
	case errors.As(errs, &list):
	case errors.As(errs, &e):
		list = transpile.ErrorList{e}
	default:
		return transpile.ErrorList{{Msg: errs.Error()}}
	}
	var out transpile.ErrorList
	for _, e := range list {
		if e.Pos.Filename == "" || sameFile(e.Pos.Filename, path) {
			out = append(out, e)
		}
	}
	return out
}

// findComponentsIn is the components folder of the host project at root,
// "" when it has none.
func findComponentsIn(root string) string {
	if dir := filepath.Join(root, "components"); dirExists(dir) {
		return dir
	}
	return ""
}
