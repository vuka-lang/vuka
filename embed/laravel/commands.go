package vukalaravel

import (
	"context"
	_ "embed"
	"encoding/json"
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

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/process"
	"go.laravel.com/web"
)

// islandsConfig is the islands' Vite config the commands look for, in the
// app's base path.
const islandsConfig = "vite.islands.config.mjs"

//go:embed vite/vuka-islands.mjs
var islandsPlugin []byte

//go:embed vite/vuka-islands.d.mts
var islandsTypes []byte

//go:embed vue/Vuka.vue
var vukaPage []byte

// commands are the package's console commands, run with the app's own
// CLI: laravel vuka:check, vuka:islands, vuka:build and vuka:install.
func (p *Package[U]) commands() []laravel.Command {
	return []laravel.Command{
		&checkCommand{ready: p.check, note: p.sharedNote, pages: p.pageReport},
		&islandsCommand{},
		&routesCommand{routes: p.appRoutes},
		&buildCommand{ready: p.check, routes: p.appRoutes},
		&installCommand{},
	}
}

type checkCommand struct {
	ready func(ctx context.Context) error
	note  func() string
	pages func() []vuka.PageReport
}

func (*checkCommand) Name() string        { return "vuka:check" }
func (*checkCommand) Description() string { return "Compile the vuka pages and report their errors" }

func (k *checkCommand) Run(ctx context.Context, c *console.Console) error {
	err := check(ctx, c, k.ready)
	if err == nil && k.note != nil {
		if why := k.note(); why != "" {
			c.Warnf("ctx.shared stays untyped: %s. Set Config.SharedFields to type it.", why)
		}
	}
	if err == nil && k.pages != nil {
		for _, r := range k.pages() {
			if r.Live {
				c.Infof("live      %s  (%s)", r.Route, r.Why)
			} else {
				c.Infof("document  %s", r.Route)
			}
		}
	}
	return err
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
	if file == islandsConfig && inMainConfig(base) {
		c.Info("The app's own Vite config builds the islands (`vite build`), so there is no separate islands build.")
		if _, err := os.Stat(filepath.Join(base, file)); err == nil {
			c.Warnf("`%s` is obsolete and was not run. `vuka:install --force` removes it.", file)
		}
		return false, nil
	}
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

// inMainConfig reports whether one of the app's own Vite configs uses the
// islands plugin.
func inMainConfig(base string) bool {
	for _, name := range viteConfigs {
		if src, err := os.ReadFile(filepath.Join(base, name)); err == nil && strings.Contains(string(src), "vuka-islands") {
			return true
		}
	}
	return false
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
	routes func() []web.Route
	config string
	out    string
}

func (*buildCommand) Name() string { return "vuka:build" }
func (*buildCommand) Description() string {
	return "Build the vuka islands, write the typed routes and compile the pages, before go build"
}

func (b *buildCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.config, "config", islandsConfig, "The islands' Vite `file`, in the app's base path")
	flags.StringVar(&b.out, "routes", defaultRoutesFile, "The typed routes `file` to write, or - for none")
}

func (b *buildCommand) Run(ctx context.Context, c *console.Console) error {
	if _, err := islands(ctx, c, b.config, false); err != nil {
		return err
	}
	if b.out != "-" {
		if _, err := os.Stat(filepath.Join(basePath(ctx), filepath.Dir(b.out))); err == nil && b.routes != nil {
			if err := writeRoutes(ctx, c, b.routes(), b.out); err != nil {
				return err
			}
		}
	}
	return check(ctx, c, b.ready)
}

type installCommand struct {
	force    bool
	separate bool
}

func (*installCommand) Name() string { return "vuka:install" }
func (*installCommand) Description() string {
	return "Embed the pages (resources/pages.go), add them to Tailwind's sources, write the islands' Vite plugin and wire it into the app's Vite config; with Inertia, the component that shows vuka pages"
}

func (i *installCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&i.force, "force", false, "Overwrite the files when they already exist")
	flags.BoolVar(&i.separate, "separate", false, "Write a "+islandsConfig+" of its own, leaving the app's Vite config as it is")
}

// starterConfig is the islands' own Vite config: the framework the app's
// package.json names (Vue, else React), never both.
const starterConfig = `import { defineConfig } from 'vite'
import %[1]s from '%[2]s'
import vukaIslands from './vite/vuka-islands.mjs'

export default defineConfig({ plugins: [%[1]s(), vukaIslands({
  dir: 'resources/js/islands',
  out: 'storage/vuka-islands',
})] })
`

// viteConfigs are the app's own Vite config names, in the order Vite
// looks for them.
var viteConfigs = []string{"vite.config.ts", "vite.config.mts", "vite.config.js", "vite.config.mjs"}

func (i *installCommand) Run(ctx context.Context, c *console.Console) error {
	base := basePath(ctx)
	if err := installPages(c, base); err != nil {
		return err
	}
	if err := tailwindSource(c, base); err != nil {
		return err
	}
	plugin := filepath.Join("vite", "vuka-islands.mjs")
	if err := i.install(c, base, plugin, islandsPlugin); err != nil {
		return err
	}
	if err := i.install(c, base, filepath.Join("vite", "vuka-islands.d.mts"), islandsTypes); err != nil {
		return err
	}
	if dir := inertiaPages(base); dir != "" {
		if err := i.install(c, base, filepath.Join(dir, "Vuka.vue"), vukaPage); err != nil {
			return err
		}
	}
	main := ""
	for _, name := range viteConfigs {
		if _, err := os.Stat(filepath.Join(base, name)); err == nil {
			main = name
			break
		}
	}
	if main != "" && !i.separate {
		if err := wireConfig(c, filepath.Join(base, main), main); err != nil {
			return err
		}
		if inMainConfig(base) {
			return i.dropSeparate(c, base)
		}
		return nil
	}
	pkg, mod := "react", "@vitejs/plugin-react"
	if isVue(base) {
		pkg, mod = "vue", "@vitejs/plugin-vue"
	}
	return i.install(c, base, islandsConfig, fmt.Appendf(nil, starterConfig, pkg, mod))
}

// dropSeparate deals with the islands config an earlier install wrote
// beside the app's own, which the plugin in the app's config replaces:
// --force removes it when it is still the starter, and an edited one is
// left with a warning.
func (i *installCommand) dropSeparate(c *console.Console, base string) error {
	name := filepath.Join(base, islandsConfig)
	have, err := os.ReadFile(name)
	if err != nil {
		return nil
	}
	if !i.force {
		c.Warnf("`%s` is obsolete: the app's own Vite config builds the islands now, and the commands ignore it. `--force` removes it.", islandsConfig)
		return nil
	}
	got := strings.ReplaceAll(string(have), "\r\n", "\n")
	for _, f := range [][2]string{{"react", "@vitejs/plugin-react"}, {"vue", "@vitejs/plugin-vue"}} {
		if got == fmt.Sprintf(starterConfig, f[0], f[1]) {
			if err := os.Remove(name); err != nil {
				return err
			}
			c.Successf("Removed the obsolete `%s`.", islandsConfig)
			return nil
		}
	}
	c.Warnf("`%s` is obsolete, but it isn't the starter vuka:install wrote, so it was left as it is. Delete it once nothing needs it.", islandsConfig)
	return nil
}

// inertiaPages is the directory of the app's Inertia pages, which its
// resolver maps component names to (Pages or pages, as the app spells
// it); empty for an app without one.
func inertiaPages(base string) string {
	js := filepath.Join("resources", "js")
	entries, err := os.ReadDir(filepath.Join(base, js))
	if err != nil {
		return ""
	}
	for _, dir := range []string{"pages", "Pages"} {
		for _, e := range entries {
			if e.Name() == dir && e.IsDir() {
				return filepath.Join(js, dir)
			}
		}
	}
	return ""
}

// install writes one file, leaving an existing one as it is unless force.
func (i *installCommand) install(c *console.Console, base, name string, data []byte) error {
	shown := filepath.ToSlash(name)
	err := write(filepath.Join(base, name), data, i.force)
	if errors.Is(err, fs.ErrExist) {
		c.Warnf("`%s` already exists, so it was left as it is. `--force` overwrites it.", shown)
		return nil
	}
	if err != nil {
		return err
	}
	c.Successf("Wrote `%s`.", shown)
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

// isVue reports whether the app's package.json depends on Vue.
func isVue(base string) bool {
	data, err := os.ReadFile(filepath.Join(base, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Dependencies    map[string]json.RawMessage `json:"dependencies"`
		DevDependencies map[string]json.RawMessage `json:"devDependencies"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return false
	}
	for _, deps := range []map[string]json.RawMessage{pkg.Dependencies, pkg.DevDependencies} {
		for _, name := range []string{"vue", "@vitejs/plugin-vue"} {
			if _, ok := deps[name]; ok {
				return true
			}
		}
	}
	return false
}

// wireConfig adds the islands plugin to the app's own Vite config; a
// config it can't read the shape of gets the two lines to add instead.
func wireConfig(c *console.Console, file, shown string) error {
	src, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	out, ok := wirePlugin(string(src))
	switch {
	case !ok:
		c.Warnf("`%s` has no plugins list to add to. Add `import vukaIslands from './vite/vuka-islands.mjs'` and `vukaIslands()` to its plugins.", shown)
		return nil
	case out == string(src):
		c.Infof("`%s` already uses the islands plugin.", shown)
		return nil
	}
	if err := os.WriteFile(file, []byte(out), 0o644); err != nil {
		return err
	}
	c.Successf("Added `vukaIslands()` to `%s`.", shown)
	return nil
}

var (
	importStatement = regexp.MustCompile(`(?m)^import\s+(?:[^'";]*?\s+from\s+)?['"][^'"\n]+['"];?`)
	pluginsList     = regexp.MustCompile(`plugins\s*:\s*(?:[\w.]+\(\s*(?:\(\s*\)\s*=>\s*)?)?\[`)
)

// wirePlugin adds the islands plugin's import and its call to the config
// source's plugins list: unchanged when it is already there, ok false
// when the source has no list to add to.
func wirePlugin(src string) (string, bool) {
	if strings.Contains(src, "vuka-islands") {
		return src, true
	}
	list := pluginsList.FindStringIndex(src)
	if list == nil {
		return src, false
	}
	// the call goes first on the list's own line or the next, indented as
	// the entries are
	at, call := list[1], "vukaIslands(), "
	if rest := src[at:]; strings.HasPrefix(rest, "\n") {
		line := rest[1:]
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		at, call = at+1, indent+"vukaIslands(),\n"
	}
	src = src[:at] + call + src[at:]
	imp := "import vukaIslands from './vite/vuka-islands.mjs'"
	if last := importStatement.FindAllStringIndex(src, -1); len(last) > 0 {
		end := last[len(last)-1][1]
		if strings.HasSuffix(src[:end], ";") {
			imp += ";"
		}
		return src[:end] + "\n" + imp + src[end:], true
	}
	return imp + "\n" + src, true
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
