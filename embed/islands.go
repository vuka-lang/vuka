package embed

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vuka-lang/vuka/v2/toolchain/tsprops"
	"github.com/vuka-lang/vuka/v2/transpile"
)

// IslandSources names the directory of the islands' COMPONENT SOURCES
// (.tsx, .jsx, .vue, .svelte, .ts, .js), for the compiler to check the
// markup's <island:Name …/> placements and props against. Without it,
// islands compile unchecked when Islands names a built directory.
func IslandSources(dir string) Option {
	return func(c *config) error {
		c.islandSrc = dir
		return nil
	}
}

var islandExts = []string{".tsx", ".jsx", ".vue", ".svelte", ".ts", ".js"}

// islandList is the islands the compiler checks placements against: the
// source directory's components, each named by its file.
func (a *App) islandList() ([]transpile.HostIsland, error) {
	dir := a.cfg.islandSrc
	if dir == "" {
		return nil, nil
	}
	var out []transpile.HostIsland
	by := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(name, ".d.ts") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") || strings.HasPrefix(name, "_") {
			return nil
		}
		if !slices.Contains(islandExts, strings.ToLower(filepath.Ext(name))) {
			return nil
		}
		island := strings.TrimSuffix(name, filepath.Ext(name))
		if prev, ok := by[island]; ok {
			return fmt.Errorf("embed: %s and %s are both island %s: an island is named by its file", prev, p, island)
		}
		by[island] = p
		is := transpile.HostIsland{Name: island, File: p}
		if srcb, err := os.ReadFile(p); err == nil {
			if c, err := tsprops.Read(filepath.ToSlash(p), srcb, func(q string) ([]byte, error) { return os.ReadFile(filepath.FromSlash(q)) }); err == nil {
				is.Comp = c
			}
		}
		out = append(out, is)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
