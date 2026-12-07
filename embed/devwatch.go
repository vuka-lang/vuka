package embed

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// pagesFS is the markup tree: the disk directory when it serves (see
// pagesDisk), else Pages' FS.
func (a *App) pagesFS() fs.FS {
	if d := a.pagesDisk(); d != "" {
		return os.DirFS(d)
	}
	return a.cfg.pages
}

// pagesDisk is the pages directory that serves: Dir's path — and, when
// Pages also hands an FS, only while the directory exists, so one wiring
// serves the checked-out tree in development (watched under Dev) and the
// embedded FS where no tree is on disk.
func (a *App) pagesDisk() string {
	d := a.cfg.pagesDir
	if d == "" || a.cfg.pages == nil {
		return d
	}
	if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
		return ""
	}
	return d
}

// watchPages follows the pages directory under Dev: a change recompiles
// the IR in process and swaps the engine; open pages reconnect and
// remount against the new build. A save that doesn't compile keeps the
// last good build serving, with the diagnostic rendered on the routes of
// the pages the error names.
func (a *App) watchPages() {
	last := a.pagesSig()
	for {
		time.Sleep(400 * time.Millisecond)
		a.mu.Lock()
		closed := a.closed
		a.mu.Unlock()
		if closed {
			return
		}
		sig := a.pagesSig()
		if sig == last {
			continue
		}
		last = sig
		a.reload()
	}
}

// watched is the directories Dev follows: the pages directory and the
// trees' that serve from disk.
func (a *App) watched() []string {
	var dirs []string
	if d := a.pagesDisk(); d != "" {
		dirs = append(dirs, d)
	}
	for _, t := range a.cfg.trees {
		if d := t.disk(); d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// pagesSig is a cheap signature of the trees: paths, sizes, mod times.
func (a *App) pagesSig() string {
	var b strings.Builder
	for _, root := range a.watched() {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" {
					if p != root {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if !strings.HasSuffix(p, ext) {
				return nil
			}
			if info, err := d.Info(); err == nil {
				fmt.Fprintf(&b, "%s %d %d\n", p, info.Size(), info.ModTime().UnixNano())
			}
			return nil
		})
	}
	return b.String()
}

// reload rebuilds the engine and swaps it in.
func (a *App) reload() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	old := a.built.Load()
	nb, err := a.buildLocked(context.Background())
	if err != nil {
		// the last good build keeps serving; the broken pages' routes
		// render the error
		if old != nil && old.e != nil {
			kept := *old
			kept.err = err
			kept.broken = brokenRoutes(err, old)
			a.built.Store(&kept)
		} else {
			a.built.Store(&build{err: err, handler: old.handler, schemas: old.schemas})
		}
		if a.cfg.log != nil {
			a.cfg.log.Printf("vuka: the pages don't compile: %v", err)
		} else {
			fmt.Fprintf(os.Stderr, "vuka: the pages don't compile: %v\n", err)
		}
		return
	}
	a.built.Store(nb)
	if old != nil && old.e != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			old.e.Close(ctx) // open sockets close; browsers reconnect to the new build
		}()
	}
}

// brokenRoutes is the routes of the pages a compile error names, by the
// file paths in its text; empty means every page shows it.
func brokenRoutes(err error, b *build) map[string]bool {
	text := err.Error()
	out := map[string]bool{}
	for _, s := range b.schemas {
		if strings.Contains(text, s.file) {
			out[s.route] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
