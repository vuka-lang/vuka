package vukalaravel

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/process"
)

// islandsConfig is the islands' Vite config the commands look for, in the
// app's base path.
const islandsConfig = "vite.islands.config.mjs"

//go:embed vite/vuka-islands.mjs
var islandsPlugin []byte

// commands are the package's console commands, run with the app's own
// CLI: laravel vuka:check, vuka:islands, vuka:build and vuka:install.
func (p *Package[U]) commands() []laravel.Command {
	return []laravel.Command{
		&checkCommand{ready: p.check},
		&islandsCommand{},
		&buildCommand{ready: p.check},
		&installCommand{},
	}
}

type checkCommand struct {
	ready func(ctx context.Context) error
}

func (*checkCommand) Name() string        { return "vuka:check" }
func (*checkCommand) Description() string { return "Compile the vuka pages and report their errors" }

func (k *checkCommand) Run(ctx context.Context, c *console.Console) error {
	return check(ctx, c, k.ready)
}

// check compiles the pages: each line of a compile error printed on its
// own, and exit status 1.
func check(ctx context.Context, c *console.Console, ready func(ctx context.Context) error) error {
	if err := ready(ctx); err != nil {
		for line := range strings.SplitSeq(strings.TrimSpace(err.Error()), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				c.Error(line)
			}
		}
		return console.Exit(1)
	}
	c.Success("The vuka pages compile.")
	return nil
}

type islandsCommand struct {
	config string
	watch  bool
}

func (*islandsCommand) Name() string { return "vuka:islands" }
func (*islandsCommand) Description() string {
	return "Build the vuka islands with the app's own Vite"
}

func (i *islandsCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&i.config, "config", islandsConfig, "The islands' Vite `file`, in the app's base path")
	flags.BoolVar(&i.watch, "watch", false, "Rebuild the islands when their sources change")
}

func (i *islandsCommand) Run(ctx context.Context, c *console.Console) error {
	_, err := islands(ctx, c, i.config, i.watch)
	return err
}

// islands runs vite build with the islands' config; built is false when
// the app has no such config.
func islands(ctx context.Context, c *console.Console, file string, watch bool) (built bool, err error) {
	base := basePath(ctx)
	if _, err := os.Stat(filepath.Join(base, file)); err != nil {
		c.Infof("No `%s`, so there are no islands to build. `vuka:install` writes a starter one.", file)
		return false, nil
	}
	program, args := viteCommand(base, file, watch)
	c.Stepf("Building the islands with `%s`.", file)
	run := process.Timeout(0).Quietly().Stdout(c.Stdout()).Stderr(c.Stderr())
	res, err := run.Run(ctx, program, args...)
	if err != nil {
		return false, err
	}
	if res.Failed() {
		return false, fmt.Errorf("`%s` failed with exit status %d", res.Command, res.ExitCode)
	}
	return true, nil
}

// viteCommand is the command line that runs the app's own Vite: its
// installed vite (or Vite+'s vp) binary, else through the package manager
// its lockfile names.
func viteCommand(base, file string, watch bool) (string, []string) {
	args := []string{"build", "-c", file}
	if watch {
		args = append(args, "--watch")
	}
	// vite, else Vite+'s vp, which takes the same build arguments
	for _, name := range []string{"vite", "vp"} {
		bin := filepath.Join(base, "node_modules", ".bin", name)
		if runtime.GOOS == "windows" {
			bin += ".cmd"
		}
		if _, err := os.Stat(bin); err == nil {
			return bin, args
		}
	}
	for _, m := range []struct {
		lock    string
		program string
		prefix  []string
	}{
		{"pnpm-lock.yaml", "pnpm", []string{"exec", "vite"}},
		{"yarn.lock", "yarn", []string{"run", "vite"}},
		{"bun.lock", "bun", []string{"x", "vite"}},
		{"bun.lockb", "bun", []string{"x", "vite"}},
	} {
		if _, err := os.Stat(filepath.Join(base, m.lock)); err == nil {
			return m.program, append(m.prefix, args...)
		}
	}
	return "npx", append([]string{"--no-install", "vite"}, args...)
}

type buildCommand struct {
	ready  func(ctx context.Context) error
	config string
}

func (*buildCommand) Name() string { return "vuka:build" }
func (*buildCommand) Description() string {
	return "Build the vuka islands and compile the pages, before go build"
}

func (b *buildCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.config, "config", islandsConfig, "The islands' Vite `file`, in the app's base path")
}

func (b *buildCommand) Run(ctx context.Context, c *console.Console) error {
	if _, err := islands(ctx, c, b.config, false); err != nil {
		return err
	}
	return check(ctx, c, b.ready)
}

type installCommand struct {
	force bool
}

func (*installCommand) Name() string { return "vuka:install" }
func (*installCommand) Description() string {
	return "Embed the pages (resources/pages.go), add them to Tailwind's sources, and write the islands' Vite plugin and a starter " + islandsConfig
}

func (i *installCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&i.force, "force", false, "Overwrite the files when they already exist")
}

const starterConfig = `import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import vukaIslands from './vite/vuka-islands.mjs'

export default defineConfig({ plugins: [react(), vukaIslands({
  dir: 'resources/js/islands',
  out: 'storage/vuka-islands',
})] })
`

func (i *installCommand) Run(ctx context.Context, c *console.Console) error {
	base := basePath(ctx)
	if err := installPages(c, base); err != nil {
		return err
	}
	if err := tailwindSource(c, base); err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		data []byte
	}{
		{filepath.Join("vite", "vuka-islands.mjs"), islandsPlugin},
		{islandsConfig, []byte(starterConfig)},
	} {
		shown := filepath.ToSlash(f.name)
		err := write(filepath.Join(base, f.name), f.data, i.force)
		if errors.Is(err, fs.ErrExist) {
			c.Warnf("`%s` already exists, so it was left as it is. `--force` overwrites it.", shown)
			continue
		}
		if err != nil {
			return err
		}
		c.Successf("Wrote `%s`.", shown)
	}
	return nil
}

const pagesFile = `package %s

import (
	"embed"
	"io/fs"
)

//go:embed all:pages
var pagesFiles embed.FS

// Pages is the vuka markup tree embedded in the binary: Config.Pages.
var Pages, _ = fs.Sub(pagesFiles, "pages")
`

// installPages writes resources/pages.go, which embeds resources/pages, in
// the package the directory already has (resources by default). An
// existing pages.go, or a package that already declares its names, is left
// as it is.
func installPages(c *console.Console, base string) error {
	dir := filepath.Join(base, "resources")
	pkg, taken := packageOf(dir)
	if taken {
		c.Warnf("`resources/pages.go` wasn't written: package %s already declares `Pages` or `pagesFiles`.", pkg)
		return nil
	}
	err := write(filepath.Join(dir, "pages.go"), fmt.Appendf(nil, pagesFile, pkg), false)
	if errors.Is(err, fs.ErrExist) {
		c.Warnf("`resources/pages.go` already exists, so it was left as it is.")
		return nil
	}
	if err != nil {
		return err
	}
	// go:embed fails on a tree with no files, and a dotfile counts under all:
	pages := filepath.Join(dir, "pages")
	if entries, err := os.ReadDir(pages); err != nil || len(entries) == 0 {
		if err := write(filepath.Join(pages, ".gitkeep"), nil, false); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	c.Success("Wrote `resources/pages.go`. Set Config.Pages to resources.Pages to embed the pages in the binary.")
	return nil
}

// packageOf is the package of the Go files in dir ("resources" when there
// are none) and whether they already declare the names pages.go does.
func packageOf(dir string) (pkg string, taken bool) {
	pkg = "resources"
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, f := range files {
		if filepath.Base(f) == "pages.go" {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		pkg = af.Name.Name
		for _, d := range af.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, sp := range g.Specs {
				if v, ok := sp.(*ast.ValueSpec); ok {
					for _, n := range v.Names {
						taken = taken || n.Name == "Pages" || n.Name == "pagesFiles"
					}
				}
			}
		}
	}
	return pkg, taken
}

// tailwindSource adds the pages tree to the sources of the app's Tailwind
// entry: Tailwind 4 reads the classes of the files it can see, and a
// Go app's markup isn't one it detects. The first resources/css stylesheet
// importing tailwindcss gets `@source '<path to resources/pages>'`, once.
func tailwindSource(c *console.Console, base string) error {
	sheets, _ := filepath.Glob(filepath.Join(base, "resources", "css", "*.css"))
	for _, f := range sheets {
		b, err := os.ReadFile(f)
		if err != nil || !strings.Contains(string(b), "tailwindcss") {
			continue
		}
		rel, err := filepath.Rel(filepath.Dir(f), filepath.Join(base, "resources", "pages"))
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		shown, _ := filepath.Rel(base, f)
		shown = filepath.ToSlash(shown)
		if regexp.MustCompile(`@source\s+["']` + regexp.QuoteMeta(rel) + `/?["']`).Match(b) {
			c.Infof("`%s` already has `@source '%s'`.", shown, rel)
			return nil
		}
		// before the first @source, else right after the tailwindcss import
		lines := strings.SplitAfter(string(b), "\n")
		at, line := -1, "@source '"+rel+"';\n"
		for i, l := range lines {
			if strings.HasPrefix(l, "@source") {
				at = i
				break
			}
		}
		if at < 0 {
			for i, l := range lines {
				if strings.HasPrefix(l, "@import") && strings.Contains(l, "tailwindcss") {
					at, line = i+1, "\n"+line
					break
				}
			}
		}
		if at < 0 {
			continue
		}
		if at > 0 && !strings.HasSuffix(lines[at-1], "\n") {
			lines[at-1] += "\n"
		}
		out := strings.Join(lines[:at], "") + line + strings.Join(lines[at:], "")
		if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
			return err
		}
		c.Successf("Added `@source '%s'` to `%s`.", rel, shown)
		return nil
	}
	return nil
}

// write writes a file, failing with fs.ErrExist when it exists unless
// force.
func write(name string, data []byte, force bool) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	mode := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if !force {
		mode |= os.O_EXCL
	}
	f, err := os.OpenFile(name, mode, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// basePath is the app's base path, where its package.json and Vite
// configs live.
func basePath(ctx context.Context) string {
	if cfg := config.From(ctx); cfg != nil && cfg.App.BasePath != "" {
		return cfg.App.BasePath
	}
	return "."
}
