package main

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// ordersArea is a tree whose admin area holds an orders subtree: the area's
// layout and guard, a folder guard on orders and one on [order], a
// parameter folder, a nested folder, page-local _components, and links
// between the pages by urls and by route name.
var ordersArea = map[string]string{
	"pages/_layout.vuka.html":       "package pages\n\nimport \"github.com/vuka-lang/ui/v2\"\n\n// Layout is the document.\ntype Layout struct {\n\tChildren ui.Node\n}\n<main>{Children}</main>\n",
	"pages/index.vuka.html":         "package pages\n\nimport \"example.com/app/pages/urls\"\n\n// Index is the home page.\ntype Index struct{}\n<a href={urls.Admin.Orders.Path()}>orders</a>\n",
	"pages/admin/_layout.vuka.html": "package admin\n\nimport \"github.com/vuka-lang/ui/v2\"\n\n// Shell is the admin area's shell.\ntype Shell struct {\n\tChildren ui.Node\n}\n<section id=\"admin\">{Children}</section>\n",
	"pages/admin/guard.vuka":        "package admin\n\nimport \"context\"\n\n// Guard lets a staff member in.\ntype Guard struct{}\n\nfunc (g *Guard) Load(ctx context.Context) error { return nil }\n",
	"pages/admin/index.vuka.html":   "package admin\n\nimport \"example.com/app/pages/urls\"\n\n// Index is the dashboard.\ntype Index struct{}\n<a href={urls.Admin.Orders.Order(7).Path()}>order 7</a>\n",

	"pages/admin/orders/guard.vuka":                  "package orders\n\nimport \"context\"\n\n// Guard lets a clerk in.\ntype Guard struct{}\n\nfunc (g *Guard) Load(ctx context.Context) error { return nil }\n",
	"pages/admin/orders/index.vuka.html":             "package orders\n\nimport \"example.com/app/pages/admin/orders/private_components\"\n\n// Index lists the orders.\ntype Index struct{}\n<components.Badge label=\"open\"/><a href={route(\"admin.orders.edit\", 7)}>edit 7</a>\n",
	"pages/admin/orders/_components/badge.vuka.html": "package components\n\n// Badge is an order's state.\ntype Badge struct {\n\tLabel string\n}\n<span class=\"badge\">{Label}</span>\n",
	"pages/admin/orders/[order]/guard.vuka":          "package order\n\nimport \"context\"\n\n// Guard lets the order's owner in.\ntype Guard struct {\n\tOrder int\n}\n\nfunc (g *Guard) Load(ctx context.Context) error { return nil }\n",
	"pages/admin/orders/[order]/index.vuka.html":     "package order\n\n// Index is one order.\ntype Index struct {\n\tOrder int\n}\n<p>order {Order}</p>\n",
	"pages/admin/orders/[order]/edit.vuka.html":      "package order\n\n// Edit edits an order.\ntype Edit struct {\n\tOrder int\n}\n<a href={route(\"admin.orders\")}>back</a>\n",
	"pages/admin/orders/reports/index.vuka.html":     "package reports\n\nimport \"example.com/app/pages/urls\"\n\n// Index sums the orders up.\ntype Index struct{}\n<a href={urls.Admin.Orders.Path()}>orders</a>\n",
}

// movedOrders is ordersArea with its orders subtree moved into the package
// modules/orders, its pages/ marked to mount where the subtree was.
func movedOrders(marker string) map[string]string {
	files := map[string]string{}
	for name, src := range ordersArea {
		if rest, ok := strings.CutPrefix(name, "pages/admin/orders/"); ok {
			name = "modules/orders/pages/" + rest
			src = strings.ReplaceAll(src, "example.com/app/pages/admin/orders/", "example.com/app/modules/orders/pages/")
		}
		files[name] = src
	}
	files["modules/orders/pages/"+mountFileName] = marker + "\npackage orders\n"
	return files
}

// mountsModule is the routes fixture with files for its pages/.
func mountsModule(t *testing.T, files map[string]string) string {
	t.Helper()
	app := routesModuleAt(t, nil)
	os.RemoveAll(filepath.Join(app, "pages"))
	for name, src := range files {
		writeFile(t, filepath.Join(app, name), src)
	}
	return app
}

// movedImports undoes the moved page packages' import paths in a generated
// file's import block, the one part of it the move changes: the paths, the
// names they need spelt now that the package's folder isn't its name, and
// so their order.
func movedImports(src []byte) []byte {
	head, rest, ok := bytes.Cut(src, []byte("\nimport (\n"))
	if !ok {
		return src
	}
	block, tail, _ := bytes.Cut(rest, []byte("\n)\n"))
	var lines []string
	for _, l := range strings.Split(string(block), "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		l = strings.ReplaceAll(l, "example.com/app/modules/orders/pages", "example.com/app/pages/admin/orders")
		if m := regexp.MustCompile(`^(\w+) "(.*/)(\w+)"$`).FindStringSubmatch(l); m != nil && m[1] == m[3] {
			l = `"` + m[2] + m[3] + `"`
		}
		lines = append(lines, l)
	}
	slices.Sort(lines)
	return []byte(string(head) + "\nimport (\n" + strings.Join(lines, "\n") + "\n)\n" + string(tail))
}

// TestMountedRootIdentity is the acceptance test of docs/rfc/module-ui.md
// §10 step 1: a subtree moved from pages/admin/orders/ into a package
// whose pages/ mounts at /admin/orders area=admin generates the route file,
// the urls and each page package's routes as it did where it sat, their
// import paths aside, and the same route table.
func TestMountedRootIdentity(t *testing.T) {
	t.Parallel()
	before := mountsModule(t, ordersArea)
	after := mountsModule(t, movedOrders("//vuka:mount /admin/orders area=admin"))
	gen := func(app string) []folderRoute {
		var out, errOut bytes.Buffer
		if err := vukaIn(app, io.Discard, &errOut, "gen", "-inplace"); err != nil {
			t.Fatalf("vuka gen -inplace in %s: %v\n%s", filepath.Base(filepath.Dir(app)), err, errOut.Bytes())
		}
		if err := vukaIn(app, &out, &errOut, "routes", "-json"); err != nil {
			t.Fatalf("vuka routes -json: %v\n%s", err, errOut.Bytes())
		}
		var list []folderRoute
		if err := json.Unmarshal(out.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		for i := range list {
			list[i].File = strings.Replace(filepath.ToSlash(relPath(app, list[i].File)), "modules/orders/pages/", "pages/admin/orders/", 1)
		}
		return list
	}
	want, got := gen(before), gen(after)
	if !slices.EqualFunc(want, got, func(a, b folderRoute) bool {
		return a.Method == b.Method && a.Path == b.Path && a.Name == b.Name && a.Page == b.Page && a.Kind == b.Kind && a.File == b.File &&
			slices.Equal(a.Guards, b.Guards) && slices.Equal(a.Layouts, b.Layouts) && slices.Equal(a.Middleware, b.Middleware) && a.Root == b.Root
	}) {
		t.Errorf("the route tables differ:\n%+v\n%+v", want, got)
	}
	if i := slices.IndexFunc(got, func(r folderRoute) bool { return r.Path == "/admin/orders/{order}/edit" }); i < 0 ||
		!slices.Equal(got[i].Guards, []string{"admin.Guard", "orders.Guard", "order.Guard"}) || !slices.Equal(got[i].Layouts, []string{"pages.Layout", "admin.Shell"}) {
		t.Errorf("the edit page's chain: %+v", got)
	}
	for _, f := range [][2]string{
		{"pages/route.go", "pages/route.go"},
		{"pages/urls/urls_gen.go", "pages/urls/urls_gen.go"},
		{"pages/admin/orders/vuka_route_gen.go", "modules/orders/pages/vuka_route_gen.go"},
		{"pages/admin/orders/param_order/vuka_route_gen.go", "modules/orders/pages/param_order/vuka_route_gen.go"},
		{"pages/admin/orders/reports/vuka_route_gen.go", "modules/orders/pages/reports/vuka_route_gen.go"},
		{"pages/admin/vuka_route_gen.go", "pages/admin/vuka_route_gen.go"},
	} {
		a, err := os.ReadFile(filepath.Join(before, f[0]))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(after, f[1]))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(movedImports(a), movedImports(b)) {
			t.Errorf("%s differs from %s:\n%s\n----\n%s", f[1], f[0], a, b)
		}
		if f[0] == "pages/route.go" {
			checkGolden(t, "mount_route.go", b)
		}
	}
	var errOut bytes.Buffer
	if err := vukaIn(after, io.Discard, &errOut, "gen", "-inplace", "-check"); err != nil {
		t.Errorf("vuka gen -inplace -check: %v\n%s", err, errOut.Bytes())
	}
	if err := vukaIn(after, io.Discard, &errOut, "vet", "./..."); err != nil {
		t.Errorf("vuka vet: %v\n%s", err, errOut.Bytes())
	}
	if err := vukaIn(after, io.Discard, &errOut, "build", "-o", os.DevNull, "."); err != nil {
		t.Errorf("vuka build: %v\n%s", err, errOut.Bytes())
	}
	cmd := exec.Command("go", "build", "-o", os.DevNull, ".")
	cmd.Dir = after
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("go build after vuka gen -inplace: %v\n%s", err, b)
	}
}

// TestMountedRootChain: without area= a root mounts at the root chain,
// whatever folders of pages/ its path passes; in a route group's area it is
// wrapped by the group's chain.
func TestMountedRootChain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, marker string
		more         map[string]string
		names        string // the route names' prefix the path gives
		path         string
		guards       []string
		layouts      []string
	}{
		{"no area", "//vuka:mount /admin/orders", nil, "admin.orders", "/admin/orders", []string{"orders.Guard"}, []string{"pages.Layout"}},
		{"a route group's area", "//vuka:mount /orders area=shop", map[string]string{
			"pages/(shop)/_layout.vuka.html": "package shop\n\nimport \"github.com/vuka-lang/ui/v2\"\n\n// Shop frames the shop.\ntype Shop struct {\n\tChildren ui.Node\n}\n<div>{Children}</div>\n",
			"pages/(shop)/cart.vuka.html":    "package shop\n\n// Cart is the cart.\ntype Cart struct{}\n<p>cart</p>\n",
		}, "orders", "/orders", []string{"orders.Guard"}, []string{"pages.Layout", "shop.Shop"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := movedOrders(c.marker)
			for k, v := range c.more {
				files[k] = v
			}
			for k, v := range files {
				files[k] = strings.ReplaceAll(v, `route("admin.orders`, `route("`+c.names)
			}
			for _, k := range []string{"pages/index.vuka.html", "pages/admin/index.vuka.html", "modules/orders/pages/reports/index.vuka.html"} {
				delete(files, k) // their links name /admin/orders
			}
			app := mountsModule(t, files)
			var out, errOut bytes.Buffer
			if err := vukaIn(app, &out, &errOut, "routes", "-json"); err != nil {
				t.Fatalf("vuka routes -json: %v\n%s", err, errOut.Bytes())
			}
			var list []folderRoute
			if err := json.Unmarshal(out.Bytes(), &list); err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(list, func(r folderRoute) bool { return r.Path == c.path })
			if i < 0 || !slices.Equal(list[i].Guards, c.guards) || !slices.Equal(list[i].Layouts, c.layouts) {
				t.Errorf("want %s guarded by %v in %v:\n%s", c.path, c.guards, c.layouts, out.Bytes())
			}
		})
	}
}

// TestMountErrors: two roots on one route path (E0728), each naming both
// sources, and the markers that say no place (E0729).
func TestMountErrors(t *testing.T) {
	t.Parallel()
	page := func(pkg, typ string) string {
		return "package " + pkg + "\n\n// " + typ + " is a page.\ntype " + typ + " struct{}\n<p>x</p>\n"
	}
	moved := func(marker string, more map[string]string) map[string]string {
		files := movedOrders(marker)
		for k, v := range more {
			files[k] = v
		}
		return files
	}
	for _, c := range []struct {
		name  string
		files map[string]string
		code  string
		want  []string
	}{
		{"a root and pages/ on one path", moved("//vuka:mount /admin/orders area=admin", map[string]string{"pages/admin/orders/index.vuka.html": page("orders", "Index")}),
			"E0728", []string{"GET /admin/orders is served by two page roots", "modules/orders/pages/ (mounted by modules/orders/pages/_mount.vuka:1)", "pages/ (pages/admin/orders/index.vuka.html:4)"}},
		{"two roots on one path", moved("//vuka:mount /admin/orders area=admin", map[string]string{
			"modules/refunds/pages/_mount.vuka": "// Refunds are orders too.\n//vuka:mount /admin/orders/reports area=admin\npackage refunds\n", "modules/refunds/pages/index.vuka.html": page("refunds", "Index")}),
			"E0728", []string{"GET /admin/orders/reports is served by two page roots", "modules/refunds/pages/ (mounted by modules/refunds/pages/_mount.vuka:2)", "modules/orders/pages/ (mounted by modules/orders/pages/_mount.vuka:1)"}},
		{"no directive", moved("// Orders.", nil), "E0729", []string{"modules/orders/pages/_mount.vuka", "has no //vuka:mount line"}},
		{"an unknown area", moved("//vuka:mount /admin/orders area=amdin", nil), "E0729", []string{"modules/orders/pages/_mount.vuka:1", "area=amdin: pages/ has no folder amdin", "admin"}},
		{"a path outside its area", moved("//vuka:mount /orders area=admin", nil), "E0729", []string{"the path isn't below /admin"}},
		{"the root path", moved("//vuka:mount /", nil), "E0729", []string{"a page root mounts at a path below /"}},
		{"an unknown option", moved("//vuka:mount /admin/orders areas=admin", nil), "E0729", []string{"areas=admin is no option of a mount"}},
		{"a marker inside pages/", moved("//vuka:mount /admin/orders area=admin", map[string]string{"pages/admin/_mount.vuka": "//vuka:mount /x\npackage admin\n"}),
			"E0729", []string{"pages/admin/_mount.vuka: a folder of pages/ is placed by its position"}},
		{"a marker inside a root", moved("//vuka:mount /admin/orders area=admin", map[string]string{"modules/orders/pages/reports/_mount.vuka": "//vuka:mount /x\npackage reports\n"}),
			"E0729", []string{"modules/orders/pages/reports/_mount.vuka is inside the page root modules/orders/pages/_mount.vuka marks already"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			app := mountsModule(t, c.files)
			var out, errOut bytes.Buffer
			if err := vukaIn(app, &out, &errOut, "routes", "-json"); err == nil {
				t.Fatalf("no error:\n%s", out.Bytes())
			}
			for _, w := range append([]string{c.code}, c.want...) {
				if !strings.Contains(errOut.String(), w) {
					t.Errorf("want %q in:\n%s", w, errOut.Bytes())
				}
			}
		})
	}
}

// TestMountedRouteNamesScanned: the names the lsp offers before a build
// (scannedNames) come from a mounted root's place too.
func TestMountedRouteNamesScanned(t *testing.T) {
	t.Parallel()
	app := mountsModule(t, movedOrders("//vuka:mount /admin/orders area=admin"))
	names := scannedNames(scanRoutes(app, "example.com/app", nil))
	for _, n := range []string{"admin", "admin.orders", "admin.orders.edit", "admin.orders.reports"} {
		if names[n] == nil {
			t.Errorf("no route named %s in %v", n, slices.Sorted(maps.Keys(names)))
		}
	}
}
