package embed

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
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

// islandsDirLocked is the directory the engine serves islands from:
// Islands' own, or IslandsFS unpacked. The engine reads built islands
// off the filesystem (its manifest.json at the app's build, the chunks
// per request), so an embedded FS is written out once — the chunks are
// content-named and immutable, and the unpack is keyed by the FS's
// content, so one build reuses its directory across restarts and a new
// build gets a fresh one. Called under a.mu; the result is kept on the
// App, so Dev's markup reloads don't unpack again.
func (a *App) islandsDirLocked() (string, error) {
	if a.cfg.islandsFS == nil {
		return a.cfg.islands, nil
	}
	if a.islandsDir != "" {
		return a.islandsDir, nil
	}
	dir, err := unpackIslands(a.cfg.islandsFS)
	if err != nil {
		return "", err
	}
	a.islandsDir = dir
	if a.cfg.dev {
		a.logf("embed: Dev with embed.IslandsFS: an embedded FS is immutable, so islands don't live-reload (pages still hot-swap; embed.Islands(dir) follows a directory)")
	}
	return dir, nil
}

// islandsStamp marks an unpacked islands directory complete, with the
// content hash that named it.
const islandsStamp = ".vuka-islands"

// unpackIslands writes the FS's built islands under the OS temp
// directory, into a directory named by a hash of the FS's content:
// unpacking is idempotent, concurrent-safe (the write lands whole, by
// rename) and reused across restarts of the same build.
func unpackIslands(fsys fs.FS) (string, error) {
	if _, err := fs.Stat(fsys, "manifest.json"); err != nil {
		return "", fmt.Errorf("embed: IslandsFS: no manifest.json at the FS root — embed the directory vuka islands built (manifest.json + chunks under i/) and pass fs.Sub of the go:embed FS")
	}
	var paths []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("embed: IslandsFS: %w", err)
	}
	sort.Strings(paths)
	h := sha256.New()
	read := make(map[string][]byte, len(paths))
	for _, p := range paths {
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return "", fmt.Errorf("embed: IslandsFS: %s: %w", p, err)
		}
		read[p] = b
		fmt.Fprintf(h, "%s %d\n", p, len(b))
		h.Write(b)
	}
	sum := hex.EncodeToString(h.Sum(nil))[:16]
	dir := filepath.Join(os.TempDir(), "vuka-islands-"+sum)
	stamp := filepath.Join(dir, islandsStamp)
	if b, err := os.ReadFile(stamp); err == nil && string(b) == sum {
		return dir, nil
	}
	tmp, err := os.MkdirTemp(os.TempDir(), ".vuka-islands-*")
	if err != nil {
		return "", fmt.Errorf("embed: IslandsFS: %w", err)
	}
	write := func() error {
		for _, p := range paths {
			dst := filepath.Join(tmp, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, read[p], 0o644); err != nil {
				return err
			}
		}
		return os.WriteFile(filepath.Join(tmp, islandsStamp), []byte(sum), 0o644)
	}
	if err := write(); err != nil {
		os.RemoveAll(tmp)
		return "", fmt.Errorf("embed: IslandsFS: %w", err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		if b, rerr := os.ReadFile(stamp); rerr == nil && string(b) == sum {
			os.RemoveAll(tmp) // another process won the race; its directory serves
			return dir, nil
		}
		os.RemoveAll(dir) // stale or partial: replace it
		if err := os.Rename(tmp, dir); err != nil {
			os.RemoveAll(tmp)
			return "", fmt.Errorf("embed: IslandsFS: %w", err)
		}
	}
	return dir, nil
}
