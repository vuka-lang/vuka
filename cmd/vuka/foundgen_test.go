package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/toolchain/load"
	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

var foundApp = map[string]string{
	"go.mod": "module lsptest\n\ngo 1.25\n",
	"main.go": `package main

import (
	"bytes"
	"encoding/json"
	"github.com/vuka-lang/vuka/embed/v2"

	"lsptest/shared"
)

func main() { vuka.New(vuka.Dir("resources/pages"), vuka.Shared(shared.Props)) }
`,
	"shared/shared.go": `package shared

import "context"

type Nav struct {
	Users bool ` + "`json:\"users\"`" + `
}

func Props(ctx context.Context) (map[string]any, error) {
	return map[string]any{"name": "Portal", "nav": Nav{}}, nil
}
`,
	"resources/pages/index.vuka.html":                  "<p>home</p>\n",
	"resources/pages/components/page-header.vuka.html": "<h1>{Title}</h1>\n",
	"resources/pages/components/page-header.go": `package components

import "github.com/vuka-lang/vuka/embed/v2"

type PageHeader struct {
	vuka.Component
	Title string
}
`,
	"resources/pages/components/empty.vuka.html": "<i>empty</i>\n",
	"resources/pages/users/index.vuka.html":      "<p>users</p>\n",
	"resources/pages/users/users.go": `package users

import "github.com/vuka-lang/vuka/embed/v2"

type Index struct{ vuka.Component }
`,
	"resources/pages/users/[id]/edit.go": `package id

import "github.com/vuka-lang/vuka/embed/v2"

type Edit struct {
	vuka.Component
	ID vuka.URL[int64]
}
`,
	"resources/pages/users/[id]/edit.vuka.html": "<p>edit</p>\n",
	"pages/home.go": `package pages

import "github.com/vuka-lang/vuka/embed/v2"

//vuka:layout app admin
type Home struct{ vuka.Component }
`,
}

func foundFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	plan, err := planFound(dir)
	if err != nil || plan == nil {
		t.Fatalf("plan %v %v", plan, err)
	}
	files, err := plan.files()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for p, src := range files {
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = strings.Join(strings.Fields(string(src)), " ")
	}
	return out
}

func TestFoundRegistersStructsBesideMarkup(t *testing.T) {
	dir := importsGenModule(t, foundApp)
	got := foundFiles(t, dir)
	comps := got["resources/pages/components/vuka_pages_gen.go"]
	if !strings.Contains(comps, `vukaembed.RegisterComponent("resources/pages", "components/page-header", &PageHeader{})`) || strings.Contains(comps, "Empty") {
		t.Errorf("components:\n%s", comps)
	}
	users := got["resources/pages/users/vuka_pages_gen.go"]
	if !strings.Contains(users, `vukaembed.RegisterPage("resources/pages", "users/index", &Index{})`) {
		t.Errorf("users:\n%s", users)
	}
	byID := got["resources/pages/users/param_id/vuka_pages_gen.go"]
	if !strings.Contains(byID, "package id") || !strings.Contains(byID, `vukaembed.RegisterPage("resources/pages", "users/[id]/edit", &Edit{})`) {
		t.Errorf("a bracket folder's registration is in its GoDir:\n%s", byID)
	}
	pages := got["pages/vuka_pages_gen.go"]
	if !strings.Contains(pages, `vukaembed.RegisterLayouts(&Home{}, "pages/home.go:5", "app", "admin")`) {
		t.Errorf("layouts:\n%s", pages)
	}
	app := got["vuka_pages_gen.go"]
	for _, want := range []string{
		`_ "lsptest/pages"`, `_ "lsptest/resources/pages/components"`, `_ "lsptest/resources/pages/users"`, `_ "lsptest/resources/pages/users/param_id"`,
		`vukaembed.RegisterShared(map[string][]string{ "": {"name", "nav"}, "nav": {"users"}, })`,
	} {
		if !strings.Contains(app, want) {
			t.Errorf("no %s in the app's file:\n%s", want, app)
		}
	}
}

func TestGenerateWritesChecksAndRemovesFound(t *testing.T) {
	dir := importsGenModule(t, foundApp)
	if _, err := genImports(t, dir, "-check"); !errors.Is(err, errImportsStale) {
		t.Fatalf("missing files are stale: %v", err)
	}
	out, err := genImports(t, dir)
	if err != nil || !strings.Contains(out, "wrote resources/pages/components/vuka_pages_gen.go") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := genImports(t, dir, "-check"); err != nil {
		t.Fatalf("current: %v", err)
	}
	os.Remove(filepath.Join(dir, "resources/pages/components/page-header.go"))
	forgetEmbedScans()
	if _, err := genImports(t, dir, "-check"); !errors.Is(err, errImportsStale) {
		t.Fatalf("a registration of a deleted struct is stale: %v", err)
	}
	out, err = genImports(t, dir)
	if err != nil || !strings.Contains(out, "removed resources/pages/components/vuka_pages_gen.go") {
		t.Fatalf("%v %s", err, out)
	}
}

func TestFoundErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		file, src, want string
	}{
		"two structs": {"resources/pages/components/header2.go", "package components\n\nimport \"github.com/vuka-lang/vuka/embed/v2\"\n\ntype Page_Header struct{ vuka.Component }\n",
			"resources/pages/components/header2.go"},
		"no markup": {"resources/pages/components/orphan.go", "package components\n\nimport \"github.com/vuka-lang/vuka/embed/v2\"\n\ntype Orphan struct{ vuka.Component }\n",
			"resources/pages/components/orphan.go:5: Orphan embeds vuka.Component beside markup"},
		"not a component": {"resources/pages/components/empty.go", "package components\n\ntype Empty struct{ Label string }\n",
			"resources/pages/components/empty.go:3: Empty is beside empty.vuka.html and named for it, but doesn't embed vuka.Component"},
		"typo": {"pages/typo.go", "package pages\n\nimport \"github.com/vuka-lang/vuka/embed/v2\"\n\n//vuka:layuot admin\ntype Typo struct{ vuka.Component }\n",
			"pages/typo.go:5: //vuka:layuot isn't a directive: did you mean //vuka:layout?"},
		"bare": {"pages/bare.go", "package pages\n\nimport \"github.com/vuka-lang/vuka/embed/v2\"\n\n//vuka:layout\ntype Bare struct{ vuka.Component }\n",
			"//vuka:layout names no layout"},
		"plain struct": {"pages/plain.go", "package pages\n\n//vuka:layout admin\ntype Plain struct{ N int }\n",
			"pages/plain.go:3: //vuka:layout is above Plain, which doesn't embed vuka.Component"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{}
			for k, v := range foundApp {
				files[k] = v
			}
			files[tc.file] = tc.src
			dir := importsGenModule(t, files)
			plan, err := planFound(dir)
			if err != nil {
				t.Fatal(err)
			}
			_, err = plan.files()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v, want %q", err, tc.want)
			}
		})
	}
}

func TestFoundIgnoresAppsWithNothingBesideMarkup(t *testing.T) {
	dir := importsGenModule(t, importsGenApp)
	plan, err := planFound(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := plan.files()
	if err != nil || len(files) != 0 {
		t.Fatalf("%v %v", files, err)
	}
}

func TestSharedShapeNote(t *testing.T) {
	files := map[string]string{}
	for k, v := range foundApp {
		files[k] = v
	}
	files["shared/shared.go"] = "package shared\n\nimport \"context\"\n\nfunc Props(ctx context.Context) (map[string]any, error) { return load(), nil }\n\nfunc load() map[string]any { return nil }\n"
	dir := importsGenModule(t, files)
	got := foundFiles(t, dir)
	if app := got["vuka_pages_gen.go"]; !strings.Contains(app, "vukaembed.RegisterSharedNote(") || strings.Contains(app, "RegisterShared(map") {
		t.Fatalf("a share function that can't be followed leaves a note:\n%s", app)
	}
}

// vuka's go commands put the found registrations in the build's overlay,
// and stub a stale file on disk; nothing lands in the source tree.
func TestFoundGoesInTheOverlay(t *testing.T) {
	files := map[string]string{}
	for k, v := range foundApp {
		files[k] = v
	}
	files["resources/pages/old/vuka_pages_gen.go"] = "package old\n\nfunc init() { gone() }\n"
	dir := importsGenModule(t, files)
	overlay, gens, err := foundOverlay(dir, t.TempDir(), "", nil)
	if err != nil || overlay == "" || len(gens) < 4 {
		t.Fatalf("%v %q %d", err, overlay, len(gens))
	}
	var ov struct{ Replace map[string]string }
	b, _ := os.ReadFile(overlay)
	json.Unmarshal(b, &ov)
	reg, _ := os.ReadFile(ov.Replace[filepath.Join(dir, "resources/pages/components/vuka_pages_gen.go")])
	if !strings.Contains(string(reg), "RegisterComponent") {
		t.Fatalf("the registration is in the overlay: %s", reg)
	}
	stub, _ := os.ReadFile(ov.Replace[filepath.Join(dir, "resources/pages/old/vuka_pages_gen.go")])
	if strings.Contains(string(stub), "gone") || !strings.Contains(string(stub), "package old") {
		t.Fatalf("a stale file is stubbed: %s", stub)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources/pages/components/vuka_pages_gen.go")); err == nil {
		t.Fatal("the source tree was written")
	}
}

func TestLayoutDirectiveCompletion(t *testing.T) {
	files := map[string]string{}
	for k, v := range foundApp {
		files[k] = v
	}
	files["resources/pages/layouts/app.vuka.html"] = "<main>{children}</main>\n"
	files["resources/pages/layouts/admin.vuka.html"] = "<div>{children}</div>\n"
	files["resources/pages/layouts/head.vuka.html"] = "<title>x</title>\n"
	dir := importsGenModule(t, files)
	path := filepath.Join(dir, "pages/home.go")
	src, _ := os.ReadFile(path)
	off := strings.Index(string(src), "//vuka:layout app admin") + len("//vuka:layout ")
	items, ok := layoutDirectiveCompletion(path, src, off)
	var got []string
	for _, it := range items {
		got = append(got, it["label"].(string))
	}
	if !ok || strings.Join(got, ",") != "admin,app" {
		t.Fatalf("%v %v", ok, got)
	}
	if _, ok := layoutDirectiveCompletion(path, src, strings.Index(string(src), "type Home")); ok {
		t.Fatal("completion outside a directive")
	}
}

func TestLSPTypesCtxSharedFromTheShareFunction(t *testing.T) {
	dir := importsGenModule(t, foundApp)
	m := embedModuleOf(dir)
	vars := m.withSharedShape(nil)
	if len(vars) != 1 || vars[0].Name != "shared" || strings.Join(vars[0].Fields, ",") != "name,nav" || strings.Join(vars[0].Members["nav"], ",") != "users" {
		t.Fatalf("%+v", vars)
	}
	explicit := m.withSharedShape([]hostir.ContextVar{{Name: "shared", Fields: []string{"only"}}})
	if strings.Join(explicit[0].Fields, ",") != "only" {
		t.Fatalf("an explicit field list wins: %+v", explicit)
	}
}

// Go beside markup in an embed app's pages tree is the markup's struct, no
// package that holds the markup; elsewhere it still is (E0152's).
func TestDiscoverTakesStructsBesideRuntimeMarkup(t *testing.T) {
	files := map[string]string{}
	for k, v := range foundApp {
		files[k] = v
	}
	files["sibling/counter.go"] = "package sibling\n\ntype Counter struct{ N int }\n"
	files["sibling/counter.vuka.html"] = "<p>{N}</p>\n"
	dir := importsGenModule(t, files)
	pkgs, err := load.Discover(dir, "lsptest", dir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	real, _ := filepath.EvalSymlinks(dir)
	for _, p := range pkgs {
		pd, _ := filepath.EvalSymlinks(p.Dir)
		rel, _ := filepath.Rel(real, pd)
		got = append(got, filepath.ToSlash(rel))
	}
	if strings.Join(got, ",") != "resources/pages/users/[id],sibling" {
		t.Fatalf("packages %v, want the Go of the [id] folder, and sibling, which is outside every pages tree", got)
	}
}

func TestGenerateRoutesWritesTypedURLs(t *testing.T) {
	files := map[string]string{}
	for k, v := range foundApp {
		files[k] = v
	}
	files["resources/pages/docs/[...rest].vuka.html"] = "<p>doc</p>\n"
	files["resources/pages/(admin)/settings.vuka.html"] = "<p>s</p>\n"
	files["resources/pages/_parts/row.vuka.html"] = "<p>r</p>\n"
	dir := importsGenModule(t, files)
	var out bytes.Buffer
	if err := generateCmd([]string{"routes", dir}, &out, &out); err != nil {
		t.Fatal(err, out.String())
	}
	src, err := os.ReadFile(filepath.Join(dir, "vuka_routes_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(src)
	for _, want := range []string{
		"func IndexURL() string {\n\treturn \"/\"",
		"func UsersURL() string {\n\treturn \"/users\"",
		"func UsersIDEditURL(id int64) string {\n\treturn fmt.Sprintf(\"/users/%s/edit\", pathPart(id))",
		"func DocsRestURL(rest any) string {\n\treturn fmt.Sprintf(\"/docs/%s\", pathRest(rest))",
		"func SettingsURL() string {\n\treturn \"/settings\"",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "RowURL") {
		t.Errorf("a private file has no URL:\n%s", got)
	}
	if err := generateCmd([]string{"routes", "-check", dir}, &out, &out); err != nil {
		t.Fatalf("current: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "resources/pages/new.vuka.html"), []byte("x\n"), 0o644)
	forgetEmbedScans()
	if err := generateCmd([]string{"routes", "-check", dir}, &out, &out); !errors.Is(err, errImportsStale) {
		t.Fatalf("a new page leaves it stale: %v", err)
	}
}

func TestFoundLayoutStructsBesideTheirMarkup(t *testing.T) {
	files := map[string]string{}
	for k, v := range foundApp {
		files[k] = v
	}
	files["resources/pages/layouts/shell.vuka.html"] = "<main>{children}</main>\n"
	files["resources/pages/layouts/shell.go"] = "package layouts\n\nimport \"github.com/vuka-lang/vuka/embed/v2\"\n\ntype Shell struct{ vuka.Component }\n"
	files["resources/pages/(admin)/_layout.vuka.html"] = "<div>{children}</div>\n"
	files["resources/pages/(admin)/layout.go"] = "package admin\n\nimport \"github.com/vuka-lang/vuka/embed/v2\"\n\ntype AdminLayout struct{ vuka.Component }\n"
	dir := importsGenModule(t, files)
	got := foundFiles(t, dir)
	if g := got["resources/pages/layouts/vuka_pages_gen.go"]; !strings.Contains(g, `vukaembed.RegisterLayoutStruct("resources/pages", "layouts/shell", &Shell{})`) {
		t.Errorf("layouts/shell:\n%s", g)
	}
	if g := got["resources/pages/group_admin/vuka_pages_gen.go"]; !strings.Contains(g, `vukaembed.RegisterLayoutStruct("resources/pages", "(admin)/_layout", &AdminLayout{})`) {
		t.Errorf("(admin)/_layout:\n%s", g)
	}
}
