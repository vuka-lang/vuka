package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// fixEmbedNames writes the paths of embed pages' markup by Go names: a
// member read by its JSON name (t.label) or in another case becomes the Go
// field it names (t.Label), as the compile's quick fix writes it. A typo
// stays: its fix is a guess.
func fixEmbedNames(m *fixModule) ([]fixChange, error) {
	var htmls []string
	err := walkModule(m.root, func(p string) error {
		if strings.HasSuffix(p, ".vuka.html") {
			htmls = append(htmls, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var changes []fixChange
	for _, h := range htmls {
		pg := embedPageAt(m.root, h)
		if pg == nil {
			continue
		}
		src, err := os.ReadFile(h)
		if err != nil {
			return nil, err
		}
		out := renameEmbedReads(pg, h, src)
		if bytes.Equal(out, src) {
			continue
		}
		h := h
		changes = append(changes, fixChange{
			what:  fmt.Sprintf("%s: the markup reads fields by their Go names", filepath.ToSlash(relPath(m.root, h))),
			apply: func() error { return os.WriteFile(h, out, 0o644) },
		})
	}
	return changes, nil
}

// renameEmbedReads is src with each read the compile says names a field
// by another spelling written by the field's Go name.
func renameEmbedReads(pg *embedPage, path string, src []byte) []byte {
	for range 8 { // a path's members are checked one at a time
		type edit struct {
			off, end int
			text     string
		}
		var edits []edit
		for _, e := range pg.check(path, src) {
			if e.Code != "E0380" || !strings.Contains(e.Msg, "by its Go name") {
				continue
			}
			for _, x := range e.Edits {
				edits = append(edits, edit{x.Off, x.End, x.Text})
			}
		}
		if len(edits) == 0 {
			return src
		}
		slices.SortFunc(edits, func(a, b edit) int { return b.off - a.off })
		out := slices.Clone(src)
		last := len(out) + 1
		for _, x := range edits {
			if x.end > last || x.end > len(out) {
				continue
			}
			out = slices.Concat(out[:x.off], []byte(x.text), out[x.end:])
			last = x.off
		}
		src = out
	}
	return src
}
