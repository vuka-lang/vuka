package vukalaravel

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/laraveltest"
	"go.laravel.com/process"
	"go.laravel.com/processtest"
	"go.laravel.com/routing"
)

// commandApp is an app with the package installed, its base path a temp
// dir, and Board's markup taken from pages.
func commandApp(t *testing.T, pages fs.FS) (*laraveltest.Client, string) {
	t.Helper()
	return appWith(t, Config[TUser]{Pages: pages}, false)
}

// appWith is an app whose web routes register Board, as an app's routes
// file does, with the app's debug mode on or off.
func appWith(t *testing.T, cfg Config[TUser], debug bool) (*laraveltest.Client, string) {
	t.Helper()
	base := t.TempDir()
	return appAt(t, base, cfg, debug), base
}

// appAt is appWith with the base path given, for an app whose files exist
// before it boots.
func appAt(t *testing.T, base string, cfg Config[TUser], debug bool) *laraveltest.Client {
	t.Helper()
	cfg.Services = ServicesOf[*Svc]()
	pkg := New[TUser](cfg)
	t.Cleanup(func() { pkg.Close(t.Context()) })
	client := laraveltest.New(t, laravel.Options{
		Services: laravel.BuildServices(func(env *config.Env, app *laravel.App) Svc {
			return Svc{Store: &OrderStore{Items: map[int]string{1: "a desk lamp"}}}
		}),
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			route.Handle("GET /board", pkg.Page(&Board{}, vuka.Route("/board")))
		}},
	}, laraveltest.Env(map[string]string{"APP_BASE_PATH": base, "APP_DEBUG": strconv.FormatBool(debug)}))
	return client
}

func touch(t *testing.T, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, nil, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestCommandsAreListed(t *testing.T) {
	client, _ := commandApp(t, boardFS)
	res := client.Command("list").AssertSuccessful()
	for _, name := range []string{"vuka:check", "vuka:islands", "vuka:routes", "vuka:build", "vuka:install"} {
		res.AssertOutputContains(name)
	}
}

func TestCheckPasses(t *testing.T) {
	client, _ := commandApp(t, boardFS)
	client.Command("vuka:check").AssertSuccessful().AssertErrorOutputContains("compile")
}

func TestCheckReportsCompileErrors(t *testing.T) {
	broken := fstest.MapFS{"board.vuka.html": {Data: []byte("<main>\n  <p>{Missing}</p>\n</main>")}}
	client, _ := commandApp(t, broken)
	client.Command("vuka:check").AssertExitCode(1).AssertErrorOutputContains("board.vuka.html:2:7")
}

// In debug mode the app's engine keeps a compile error for the broken
// page's requests; the check still fails on it.
func TestCheckFailsInDebugMode(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "board.vuka.html")
	if err := os.WriteFile(page, []byte("<main>\n  <p>{Itme}</p>\n</main>"), 0o644); err != nil {
		t.Fatal(err)
	}
	client, _ := appWith(t, Config[TUser]{Dir: dir}, true)
	client.Command("vuka:check").AssertExitCode(1).AssertErrorOutputContains("board.vuka.html:2:7")

	if err := os.WriteFile(page, []byte("<main>\n  <p>{Item}</p>\n</main>"), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("vuka:check").AssertSuccessful()
}

func TestCheckFailsWithoutPages(t *testing.T) {
	pkg := New[TUser](Config[TUser]{Pages: boardFS})
	t.Cleanup(func() { pkg.Close(t.Context()) })
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}},
		laraveltest.Env(map[string]string{"APP_BASE_PATH": t.TempDir()}))
	client.Command("vuka:check").AssertExitCode(1).AssertErrorOutputContains("no pages registered")
}

// ranVite reports whether the fake ran program with exactly args.
func ranVite(program string, args ...string) func(cmd *process.Command) bool {
	return func(cmd *process.Command) bool {
		return cmd.Program == program && slices.Equal(cmd.Args, args)
	}
}

func TestIslandsRunsTheLocalVite(t *testing.T) {
	client, base := commandApp(t, boardFS)
	touch(t, filepath.Join(base, islandsConfig))
	touch(t, filepath.Join(base, "node_modules", ".bin", "vite"))
	processes := processtest.New(client).PreventStrayProcesses().Respond("*", processtest.Result{})

	client.Command("vuka:islands --watch").AssertSuccessful()
	processes.AssertRanWhere(ranVite(filepath.Join(base, "node_modules", ".bin", "vite"),
		"build", "-c", islandsConfig, "--watch"))
}

func TestIslandsRunsVitePlus(t *testing.T) {
	client, base := commandApp(t, boardFS)
	touch(t, filepath.Join(base, islandsConfig))
	touch(t, filepath.Join(base, "node_modules", ".bin", "vp"))
	processes := processtest.New(client).PreventStrayProcesses().Respond("*", processtest.Result{})

	client.Command("vuka:islands --watch").AssertSuccessful()
	processes.AssertRanWhere(ranVite(filepath.Join(base, "node_modules", ".bin", "vp"),
		"build", "-c", islandsConfig, "--watch"))
}

func TestIslandsPrefersViteOverVp(t *testing.T) {
	client, base := commandApp(t, boardFS)
	touch(t, filepath.Join(base, islandsConfig))
	touch(t, filepath.Join(base, "node_modules", ".bin", "vp"))
	touch(t, filepath.Join(base, "node_modules", ".bin", "vite"))
	processes := processtest.New(client).PreventStrayProcesses().Respond("*", processtest.Result{})

	client.Command("vuka:islands").AssertSuccessful()
	processes.AssertRanWhere(ranVite(filepath.Join(base, "node_modules", ".bin", "vite"),
		"build", "-c", islandsConfig))
}

func TestIslandsUsesThePackageManager(t *testing.T) {
	client, base := commandApp(t, boardFS)
	touch(t, filepath.Join(base, "islands.vite.mjs"))
	touch(t, filepath.Join(base, "pnpm-lock.yaml"))
	processes := processtest.New(client).PreventStrayProcesses().Respond("*", processtest.Result{})

	client.Command("vuka:islands --config islands.vite.mjs").AssertSuccessful()
	processes.AssertRanWhere(ranVite("pnpm", "exec", "vite", "build", "-c", "islands.vite.mjs"))
}

func TestIslandsFallsBackToNpx(t *testing.T) {
	client, base := commandApp(t, boardFS)
	touch(t, filepath.Join(base, islandsConfig))
	processes := processtest.New(client).PreventStrayProcesses().Respond("*", processtest.Result{})

	client.Command("vuka:islands").AssertSuccessful()
	processes.AssertRanWhere(ranVite("npx", "--no-install", "vite", "build", "-c", islandsConfig))
}

func TestIslandsWithoutAConfigSkips(t *testing.T) {
	client, _ := commandApp(t, boardFS)
	processes := processtest.New(client)

	client.Command("vuka:islands").AssertSuccessful().AssertErrorOutputContains("no islands to build")
	processes.AssertNothingRan()
}

func TestIslandsFailure(t *testing.T) {
	client, base := commandApp(t, boardFS)
	touch(t, filepath.Join(base, islandsConfig))
	processtest.New(client).Respond("*", processtest.Result{ExitCode: 2})

	client.Command("vuka:islands").AssertFailed().AssertErrorOutputContains("exit status 2")
}

func TestBuildRunsIslandsThenCheck(t *testing.T) {
	client, base := commandApp(t, boardFS)
	touch(t, filepath.Join(base, islandsConfig))
	processes := processtest.New(client).Respond("*", processtest.Result{})

	res := client.Command("vuka:build").AssertSuccessful()
	if ran := processes.Ran(); len(ran) != 1 {
		t.Fatalf("want one vite run, ran %v", ran)
	}
	if i, j := strings.Index(res.Stderr, "Building the islands"), strings.Index(res.Stderr, "pages compile"); i < 0 || j < i {
		t.Fatalf("want the islands build, then the check:\n%s", res.Stderr)
	}
}

func TestBuildStopsWhenIslandsFail(t *testing.T) {
	client, base := commandApp(t, boardFS)
	touch(t, filepath.Join(base, islandsConfig))
	processtest.New(client).Respond("*", processtest.Result{ExitCode: 1})

	client.Command("vuka:build").AssertFailed().AssertErrorOutputMissing("pages compile")
}

func TestInstallWritesOnce(t *testing.T) {
	client, base := commandApp(t, boardFS)
	client.Command("vuka:install").AssertSuccessful()
	plugin, err := os.ReadFile(filepath.Join(base, "vite", "vuka-islands.mjs"))
	if err != nil || !strings.Contains(string(plugin), "vuka-islands") {
		t.Fatalf("the plugin: %v\n%s", err, plugin)
	}
	if b, err := os.ReadFile(filepath.Join(base, "vite", "vuka-islands.d.mts")); err != nil || !strings.Contains(string(b), "export default function vukaIslands") {
		t.Fatalf("the plugin's types, which vue-tsc needs to check vite.config.ts: %v\n%s", err, b)
	}
	cfg := filepath.Join(base, islandsConfig)
	if b, err := os.ReadFile(cfg); err != nil || !strings.Contains(string(b), "./vite/vuka-islands.mjs") {
		t.Fatalf("the config: %v\n%s", err, b)
	}

	if err := os.WriteFile(cfg, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("vuka:install").AssertSuccessful().AssertErrorOutputContains("already exists")
	if b, _ := os.ReadFile(cfg); string(b) != "mine" {
		t.Fatalf("install overwrote the config without --force: %s", b)
	}
	types := filepath.Join(base, "vite", "vuka-islands.d.mts")
	for _, name := range []string{"vuka-islands.mjs", "vuka-islands.d.mts"} {
		if err := os.WriteFile(filepath.Join(base, "vite", name), []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	client.Command("vuka:install --force").AssertSuccessful()
	if b, _ := os.ReadFile(cfg); string(b) == "mine" {
		t.Fatal("install --force left the config")
	}
	for _, p := range []string{filepath.Join(base, "vite", "vuka-islands.mjs"), types} {
		if b, _ := os.ReadFile(p); string(b) == "mine" {
			t.Fatalf("install --force left %s", p)
		}
	}
}

func TestInstallEmbedsThePages(t *testing.T) {
	client, base := commandApp(t, boardFS)
	client.Command("vuka:install").AssertSuccessful()
	b, err := os.ReadFile(filepath.Join(base, "resources", "pages.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"package resources", "//go:embed all:pages", "var Pages, _ = fs.Sub(pagesFiles"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("pages.go lacks %q:\n%s", want, b)
		}
	}
	if _, err := os.Stat(filepath.Join(base, "resources", "pages", ".gitkeep")); err != nil {
		t.Errorf("an empty tree can't be embedded: %v", err)
	}

	if err := os.WriteFile(filepath.Join(base, "resources", "pages.go"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("vuka:install --force").AssertSuccessful().AssertErrorOutputContains("already exists")
	if b, _ := os.ReadFile(filepath.Join(base, "resources", "pages.go")); string(b) != "mine" {
		t.Fatalf("install overwrote pages.go: %s", b)
	}
}

func TestInstallBesideAnExistingResourcesPackage(t *testing.T) {
	client, base := commandApp(t, boardFS)
	dir := filepath.Join(base, "resources")
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	touch(t, filepath.Join(dir, "pages", "board.vuka.html"))
	existing := "package assets\n\nimport \"embed\"\n\n//go:embed views\nvar files embed.FS\n"
	if err := os.WriteFile(filepath.Join(dir, "resources.go"), []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("vuka:install").AssertSuccessful()
	b, err := os.ReadFile(filepath.Join(dir, "pages.go"))
	if err != nil || !strings.HasPrefix(string(b), "package assets\n") {
		t.Fatalf("pages.go beside resources.go: %v\n%s", err, b)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "resources.go")); string(got) != existing {
		t.Fatalf("resources.go changed:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "pages", ".gitkeep")); err == nil {
		t.Error("a tree with pages got a placeholder")
	}

	if err := os.Remove(filepath.Join(dir, "pages.go")); err != nil {
		t.Fatal(err)
	}
	taken := existing + "\nvar Pages = 1\n"
	if err := os.WriteFile(filepath.Join(dir, "resources.go"), []byte(taken), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("vuka:install").AssertSuccessful().AssertErrorOutputContains("already declares")
	if _, err := os.Stat(filepath.Join(dir, "pages.go")); err == nil {
		t.Error("pages.go was written over a declared Pages")
	}
}

func TestInstallAddsTheTailwindSource(t *testing.T) {
	client, base := commandApp(t, boardFS)
	css := filepath.Join(base, "resources", "css", "app.css")
	if err := os.MkdirAll(filepath.Dir(css), 0o755); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		b, err := os.ReadFile(css)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(s string) {
		if err := os.WriteFile(css, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("@import 'tailwindcss';\n\n@source '../js';\n\n@theme {\n  --font-sans: x;\n}\n")
	client.Command("vuka:install").AssertSuccessful()
	want := "@import 'tailwindcss';\n\n@source '../pages';\n@source '../js';\n\n@theme {\n  --font-sans: x;\n}\n"
	if got := read(); got != want {
		t.Fatalf("css:\n%s\nwant:\n%s", got, want)
	}
	client.Command("vuka:install").AssertSuccessful()
	if got := read(); got != want {
		t.Fatalf("a second install changed the css:\n%s", got)
	}

	write("@import \"tailwindcss\";\n@theme {}\n")
	client.Command("vuka:install").AssertSuccessful()
	if got, want := read(), "@import \"tailwindcss\";\n\n@source '../pages';\n@theme {}\n"; got != want {
		t.Fatalf("css without @source:\n%s", got)
	}

	other := filepath.Join(base, "resources", "css", "print.css")
	if err := os.WriteFile(other, []byte("body{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("vuka:install").AssertSuccessful()
	if b, _ := os.ReadFile(other); string(b) != "body{}\n" {
		t.Errorf("a stylesheet without tailwind changed: %s", b)
	}
}

func TestRegisterFailsWithoutPagesInProduction(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	boot := func(cfg Config[TUser], debug bool) error {
		pkg := New[TUser](cfg)
		defer pkg.Close(context.Background())
		_, err := laravel.New(laravel.Options{
			Env: config.NewEnv(map[string]string{
				"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC),
				"APP_DEBUG": strconv.FormatBool(debug), "SESSION_DRIVER": "memory",
				"CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync", "MAIL_MAILER": "log",
				"BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory",
				"OTEL_SDK_DISABLED": "true",
			}),
			Packages: []laravel.Package{pkg},
		})
		return err
	}

	err := boot(Config[TUser]{Dir: missing}, false)
	if err == nil || !strings.Contains(err.Error(), "Config.Pages") || !strings.Contains(err.Error(), "vuka:install") {
		t.Fatalf("a missing tree booted, or its error doesn't say the fix: %v", err)
	}
	if err := boot(Config[TUser]{Dir: missing}, true); err != nil {
		t.Errorf("debug changed behaviour: %v", err)
	}
	if err := boot(Config[TUser]{Dir: missing, Pages: boardFS}, false); err != nil {
		t.Errorf("an embedded tree failed: %v", err)
	}
	if err := boot(Config[TUser]{Dir: t.TempDir()}, false); err != nil {
		t.Errorf("a tree on disk failed: %v", err)
	}
}

func writeFile(t *testing.T, name, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstallStarterFollowsTheFramework(t *testing.T) {
	for name, tc := range map[string]struct{ pkg, want, not string }{
		"vue":         {`{"dependencies":{"vue":"^3"}}`, "@vitejs/plugin-vue", "react"},
		"vue plugin":  {`{"devDependencies":{"@vitejs/plugin-vue":"^6"}}`, "@vitejs/plugin-vue", "react"},
		"react":       {`{"dependencies":{"react":"^19"}}`, "@vitejs/plugin-react", "vue"},
		"no manifest": {``, "@vitejs/plugin-react", "vue"},
	} {
		t.Run(name, func(t *testing.T) {
			client, base := commandApp(t, boardFS)
			if tc.pkg != "" {
				writeFile(t, filepath.Join(base, "package.json"), tc.pkg)
			}
			client.Command("vuka:install").AssertSuccessful()
			b, _ := os.ReadFile(filepath.Join(base, islandsConfig))
			if !strings.Contains(string(b), tc.want) || strings.Contains(string(b), tc.not) {
				t.Fatalf("starter for %s:\n%s", name, b)
			}
		})
	}
}

func TestInstallWiresTheMainConfig(t *testing.T) {
	client, base := commandApp(t, boardFS)
	writeFile(t, filepath.Join(base, "package.json"), `{"dependencies":{"vue":"^3"}}`)
	cfg := filepath.Join(base, "vite.config.ts")
	writeFile(t, cfg, "import vue from '@vitejs/plugin-vue';\nimport { defineConfig } from 'vite';\n\nexport default defineConfig({\n    plugins: [\n        vue(),\n    ],\n});\n")

	client.Command("vuka:install").AssertSuccessful().AssertErrorOutputContains("Added `vukaIslands()`")
	b, _ := os.ReadFile(cfg)
	want := "import vue from '@vitejs/plugin-vue';\nimport { defineConfig } from 'vite';\nimport vukaIslands from './vite/vuka-islands.mjs';\n\nexport default defineConfig({\n    plugins: [\n        vukaIslands(),\n        vue(),\n    ],\n});\n"
	if string(b) != want {
		t.Fatalf("config:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(base, islandsConfig)); err == nil {
		t.Fatal("a separate islands config was written beside the wired one")
	}
	if _, err := os.Stat(filepath.Join(base, "vite", "vuka-islands.mjs")); err != nil {
		t.Fatal(err)
	}

	client.Command("vuka:install").AssertSuccessful().AssertErrorOutputContains("already uses")
	if again, _ := os.ReadFile(cfg); string(again) != want {
		t.Fatalf("a second install changed the config:\n%s", again)
	}

	// the islands build is the app's own build now
	processes := processtest.New(client)
	client.Command("vuka:islands").AssertSuccessful().AssertErrorOutputContains("app's own Vite config")
	processes.AssertNothingRan()
}

func TestInstallSeparateLeavesTheMainConfig(t *testing.T) {
	client, base := commandApp(t, boardFS)
	cfg := filepath.Join(base, "vite.config.ts")
	writeFile(t, cfg, "export default { plugins: [] }\n")
	client.Command("vuka:install --separate").AssertSuccessful()
	if b, _ := os.ReadFile(cfg); string(b) != "export default { plugins: [] }\n" {
		t.Fatalf("config changed:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(base, islandsConfig)); err != nil {
		t.Fatal(err)
	}
}

func TestWirePlugin(t *testing.T) {
	const imp = "import vukaIslands from './vite/vuka-islands.mjs'"
	for name, tc := range map[string]struct{ in, out string }{
		"inline list": {
			"import a from 'a'\nexport default { plugins: [a()] }\n",
			"import a from 'a'\n" + imp + "\nexport default { plugins: [vukaIslands(), a()] }\n",
		},
		"lazy list": {
			"import { lazyPlugins } from 'vite-plus'\nexport default {\n  plugins: lazyPlugins(() => [\n    a(),\n  ]),\n}\n",
			"import { lazyPlugins } from 'vite-plus'\n" + imp + "\nexport default {\n  plugins: lazyPlugins(() => [\n    vukaIslands(),\n    a(),\n  ]),\n}\n",
		},
		"multi-line import": {
			"import {\n  a,\n  b,\n} from 'x'\nexport default { plugins: [] }\n",
			"import {\n  a,\n  b,\n} from 'x'\n" + imp + "\nexport default { plugins: [vukaIslands(), ] }\n",
		},
		"no import": {
			"export default { plugins: [] }\n",
			imp + "\nexport default { plugins: [vukaIslands(), ] }\n",
		},
		"already": {
			"import v from './vite/vuka-islands.mjs'\nexport default { plugins: [v()] }\n",
			"import v from './vite/vuka-islands.mjs'\nexport default { plugins: [v()] }\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := wirePlugin(tc.in)
			if !ok || got != tc.out {
				t.Fatalf("got %v:\n%s\nwant:\n%s", ok, got, tc.out)
			}
		})
	}
	if _, ok := wirePlugin("export default {}\n"); ok {
		t.Fatal("a config with no plugins list was wired")
	}
}

func TestIslandSource(t *testing.T) {
	hot := t.TempDir()
	writeFile(t, filepath.Join(hot, "manifest.json"), devManifest(t, os.Getpid(), listenOrigin(t)))
	stale := t.TempDir()
	writeFile(t, filepath.Join(stale, "manifest.json"), devManifest(t, 1<<22+7, closedOrigin(t)))
	embedded := fstest.MapFS{"manifest.json": {Data: []byte(`{"islands":{}}`)}}
	for name, tc := range map[string]struct {
		cfg     Config[TUser]
		dev     bool
		wantFS  bool
		wantDir string
	}{
		"the dev server's manifest wins in debug": {Config[TUser]{IslandsHot: hot, IslandsFS: embedded, Islands: "built"}, true, false, hot},
		"not in production":                       {Config[TUser]{IslandsHot: hot, IslandsFS: embedded}, false, true, ""},
		"a directory over the embedded build":     {Config[TUser]{IslandsHot: hot, IslandsFS: embedded, Islands: "built"}, false, false, "built"},
		"a manifest a dead server left":           {Config[TUser]{IslandsHot: stale, IslandsFS: embedded, Islands: "built"}, true, false, "built"},
		"no dev server running":                   {Config[TUser]{IslandsHot: filepath.Join(hot, "none"), IslandsFS: embedded}, true, true, ""},
		"no islands":                              {Config[TUser]{IslandsHot: filepath.Join(hot, "none")}, true, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir, fsys := New(tc.cfg).islandSource(tc.dev)
			if dir != tc.wantDir || (fsys != nil) != tc.wantFS {
				t.Fatalf("got dir %q, fs %v; want dir %q, fs %v", dir, fsys != nil, tc.wantDir, tc.wantFS)
			}
		})
	}
}

// install writes the Inertia component that shows vuka pages where an
// Inertia app's resolver finds its pages, spelt as the app spells the
// directory, and writes it nowhere for an app without one.
func TestInstallWritesTheInertiaComponent(t *testing.T) {
	for _, dir := range []string{"pages", "Pages"} {
		client, base := commandApp(t, boardFS)
		if err := os.MkdirAll(filepath.Join(base, "resources", "js", dir), 0o755); err != nil {
			t.Fatal(err)
		}
		client.Command("vuka:install").AssertSuccessful()
		b, err := os.ReadFile(filepath.Join(base, "resources", "js", dir, "Vuka.vue"))
		if err != nil || !strings.Contains(string(b), "data-vk-host") {
			t.Fatalf("the component beside %s: %v\n%s", dir, err, b)
		}
	}

	client, base := commandApp(t, boardFS)
	client.Command("vuka:install").AssertSuccessful()
	if _, err := os.Stat(filepath.Join(base, "resources", "js")); err == nil {
		t.Fatal("install made resources/js for an app with no Inertia pages")
	}
}

// vuka:check type-checks the calls a page's markup makes of the packages
// its script imports, and fails when the generated registry doesn't hold
// what it calls.
func TestCheckTypeChecksImports(t *testing.T) {
	page := func(expr string) fs.FS {
		return fstest.MapFS{"board.vuka.html": {Data: []byte("<script lang=\"go\">\nimport \"strings\"\n</script>\n<main>\n  <p>{" + expr + "}</p>\n</main>")}}
	}
	client, _ := commandApp(t, page("strings.ToUpper(Item)"))
	client.Command("vuka:check").AssertExitCode(1).AssertErrorOutputContains("vuka generate imports")

	vuka.RegisterImports(map[string]any{"strings.ToUpper": strings.ToUpper})
	client, _ = commandApp(t, page("strings.ToUpper(Item)"))
	client.Command("vuka:check").AssertSuccessful()

	client, _ = commandApp(t, page("strings.ToUpper(1)"))
	client.Command("vuka:check").AssertExitCode(1).AssertErrorOutputContains("board.vuka.html:5:")
}

// vuka:check lists which pages are live and which are documents, and why.
func TestCheckListsLiveAndDocumentPages(t *testing.T) {
	client, _ := commandApp(t, boardFS)
	res := client.Command("vuka:check").AssertSuccessful()
	res.AssertErrorOutputContains("/board")
}
