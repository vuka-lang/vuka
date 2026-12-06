package vukalaravel

import (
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
	cfg.Services = ServicesOf[*Svc]()
	pkg := New[TUser](cfg)
	t.Cleanup(func() { pkg.Close(t.Context()) })
	client := laraveltest.New(t, laravel.Options{
		Services: laravel.BuildServices(func(env *config.Env, app *laravel.App) Svc {
			return Svc{Store: &OrderStore{Items: map[int]string{1: "a desk lamp"}}}
		}),
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			route.Handle("GET /board", pkg.Page(&Board{}, embed.Route("/board")))
		}},
	}, laraveltest.Env(map[string]string{"APP_BASE_PATH": base, "APP_DEBUG": strconv.FormatBool(debug)}))
	return client, base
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
	for _, name := range []string{"vuka:check", "vuka:islands", "vuka:build", "vuka:install"} {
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
	client.Command("vuka:install --force").AssertSuccessful()
	if b, _ := os.ReadFile(cfg); string(b) == "mine" {
		t.Fatal("install --force left the config")
	}
}
