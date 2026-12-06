package vukalaravel

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
	return "Write the islands' Vite plugin and a starter " + islandsConfig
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
