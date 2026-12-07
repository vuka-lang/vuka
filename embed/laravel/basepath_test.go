package vukalaravel

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
)

type Based struct{ vuka.Component }

// The package's relative directories are in the framework's base path, the
// directory of go.mod, not in the directory the app or its tests run from.
func TestPagesDirectoryIsFoundFromTheBasePath(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "resources", "pages")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "based.vuka.html"), []byte(`<main><p class="where">from the base path</p></main>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())

	pkg := New[TUser](Config[TUser]{})
	t.Cleanup(func() { pkg.Close(t.Context()) })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			pkg.Routes(route).Get("/based", &Based{})
		}},
	}, laraveltest.Env(map[string]string{"APP_BASE_PATH": base, "APP_DEBUG": "false"}))
	client.Get("/based").AssertOK().AssertSee("from the base path")
}
