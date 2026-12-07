package vukalaravel

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

type RHome struct{ embed.Page }

type RShow struct {
	embed.Page
	Order embed.Url[int]
	Seen  string
	Field string
}

func (s *RShow) Mount(ctx context.Context) error {
	rq := Request(ctx)
	s.Seen = rq.PathValue("order")
	s.Field = rq.(interface{ RouteField(string) string }).RouteField("order")
	return nil
}

var routesFS = fstest.MapFS{
	"rhome.vuka.html": {Data: []byte(`<main><a class="show" href={route("orders.show", 7)}>show</a><a class="home" href={route("home")}>home</a></main>`)},
	"rshow.vuka.html": {Data: []byte(`<main><p class="order">{Order}</p><p class="seen">{Seen}</p><p class="field">{Field}</p></main>`)},
}

func routesApp(t *testing.T, web func(vuka *Routes[TUser], route *routing.Router)) (*laravel.App, *Package[TUser]) {
	t.Helper()
	pkg := New[TUser](Config[TUser]{Pages: routesFS})
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
			"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync",
			"MAIL_MAILER": "log", "BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory",
			"WORKFLOW_STORE": "memory", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
		}),
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			web(pkg.Routes(route), route)
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pkg.Close(context.Background())
		app.Close()
	})
	return app, pkg
}

func get(t *testing.T, app http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(b)
}

func TestPagesAreLaravelRoutes(t *testing.T) {
	app, _ := routesApp(t, func(vuka *Routes[TUser], route *routing.Router) {
		vuka.Get("/", &RHome{}).Name("home")
		vuka.Prefix("/shop").Group(func(v *Routes[TUser]) {
			v.Get("/orders/{order}", &RShow{}).Name("orders.show")
		})
	})

	code, body := get(t, app, "/shop/orders/7")
	if code != 200 {
		t.Fatalf("GET /shop/orders/7: %d\n%s", code, body)
	}
	for _, want := range []string{`class="order">7<`, `class="seen">7<`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s:\n%s", want, body)
		}
	}
	if code, _ := get(t, app, "/shop/orders/x"); code != 404 {
		t.Errorf("a non-numeric Url[int] answers %d, want 404", code)
	}
}

func TestRouteLinksFollowTheFrameworksNames(t *testing.T) {
	app, _ := routesApp(t, func(vuka *Routes[TUser], route *routing.Router) {
		vuka.Get("/", &RHome{}).Name("home")
		vuka.Get("/shop/orders/{order}", &RShow{}).Name("orders.show")
	})
	code, body := get(t, app, "/")
	if code != 200 {
		t.Fatalf("GET /: %d\n%s", code, body)
	}
	for _, want := range []string{`href="/shop/orders/7"`, `href="/"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s:\n%s", want, body)
		}
	}
}

func TestRouteNamePrefixAndUnknownLink(t *testing.T) {
	app, pkg := routesApp(t, func(vuka *Routes[TUser], route *routing.Router) {
		vuka.Get("/", &RHome{}).Name("home")
		vuka.Name("shop.").Get("/orders/{order}", &RShow{}).Name("show")
	})
	if err := pkg.check(context.Background()); err == nil || !strings.Contains(err.Error(), "orders.show") {
		t.Fatalf("check = %v, want the link to orders.show refused (the route is shop.show)", err)
	}
	_ = app
}

func TestRouteFieldAndRequest(t *testing.T) {
	app, _ := routesApp(t, func(vuka *Routes[TUser], route *routing.Router) {
		vuka.Get("/", &RHome{}).Name("home")
		vuka.Get("/orders/{order:ref}", &RShow{}).Name("orders.show")
	})
	_, body := get(t, app, "/orders/9")
	if !strings.Contains(body, `class="field">ref<`) || !strings.Contains(body, `class="seen">9<`) {
		t.Errorf("Request: %s", body)
	}
}

func TestOptionalParameterPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "optional") {
			t.Fatalf("recover = %v", r)
		}
	}()
	routesApp(t, func(vuka *Routes[TUser], route *routing.Router) {
		vuka.Get("/orders/{order?}", &RShow{})
	})
}

func TestRoutesListed(t *testing.T) {
	app, _ := routesApp(t, func(vuka *Routes[TUser], route *routing.Router) {
		vuka.Get("/", &RHome{}).Name("home")
		vuka.Get("/orders/{order}", &RShow{}).Name("orders.show")
	})
	var names []string
	for _, r := range app.Routes() {
		names = append(names, r.Name)
	}
	if !strings.Contains(strings.Join(names, ","), "orders.show") {
		t.Errorf("routes: %v", names)
	}
}

func TestRouteMiddlewareGuardsThePage(t *testing.T) {
	deny := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		return web.Text("no").WithStatus(403)
	})
	app, _ := routesApp(t, func(vuka *Routes[TUser], route *routing.Router) {
		vuka.Get("/", &RHome{}).Name("home")
		vuka.Get("/orders/{order}", &RShow{}).Name("orders.show").Middleware(deny)
	})
	if code, _ := get(t, app, "/orders/1"); code != 403 {
		t.Errorf("GET /orders/1 = %d, want the route's middleware to answer 403", code)
	}
	if code, _ := get(t, app, "/"); code != 200 {
		t.Errorf("GET / = %d", code)
	}
}

// routesCommandApp is an app whose routes file routes pages with Routes,
// its base path a temp dir.
func routesCommandApp(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()
	base := t.TempDir()
	pkg := New[TUser](Config[TUser]{Pages: routesFS})
	t.Cleanup(func() { pkg.Close(t.Context()) })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			vuka := pkg.Routes(route)
			vuka.Get("/", &RHome{}).Name("home")
			vuka.Get("/orders/{order}", &RShow{}).Name("orders.show")
			route.Get("/login", func(r *web.Request) *web.Response { return web.Text("login") }).Name("login")
			route.Get("/files/{path...}", func(r *web.Request) *web.Response { return web.Text("") }).Name("files")
			route.Get("/p/{page?}", func(r *web.Request) *web.Response { return web.Text("") }).Name("p")
			route.Get("/unnamed", func(r *web.Request) *web.Response { return web.Text("") })
		}},
	}, laraveltest.Env(map[string]string{"APP_BASE_PATH": base}))
	return client, base
}

func TestRoutesCommandWritesTypedRoutes(t *testing.T) {
	client, base := routesCommandApp(t)
	client.Command("vuka:routes").AssertSuccessful().AssertErrorOutputContains("resources/js/routes.ts")
	b, err := os.ReadFile(filepath.Join(base, "resources/js/routes.ts"))
	if err != nil {
		t.Fatal(err)
	}
	ts := string(b)
	for _, want := range []string{
		`'home': {}`,
		`'login': {}`,
		`'orders.show': { 'order': string | number }`,
		`'files': { 'path': string | number }`,
		`'p': { 'page'?: string | number }`,
		`'orders.show': { uri: '/orders/{order}', methods: ['GET', 'HEAD'] },`,
		`export function route<N extends RouteName>`,
	} {
		if !strings.Contains(ts, want) {
			t.Errorf("routes.ts lacks %s:\n%s", want, ts)
		}
	}
	if strings.Contains(ts, "unnamed") {
		t.Errorf("routes.ts lists an unnamed route:\n%s", ts)
	}
}

func TestRoutesCommandOut(t *testing.T) {
	client, base := routesCommandApp(t)
	client.Command("vuka:routes --out web/r.ts").AssertSuccessful()
	if _, err := os.Stat(filepath.Join(base, "web/r.ts")); err != nil {
		t.Fatal(err)
	}
}

func TestBuildWritesRoutesWhenTheJSDirectoryExists(t *testing.T) {
	client, base := routesCommandApp(t)
	client.Command("vuka:build").AssertSuccessful()
	if _, err := os.Stat(filepath.Join(base, "resources/js/routes.ts")); err == nil {
		t.Fatal("vuka:build wrote routes.ts into a project with no resources/js")
	}
	if err := os.MkdirAll(filepath.Join(base, "resources/js"), 0o755); err != nil {
		t.Fatal(err)
	}
	client.Command("vuka:build").AssertSuccessful().AssertErrorOutputContains("named routes")
	if _, err := os.Stat(filepath.Join(base, "resources/js/routes.ts")); err != nil {
		t.Fatal(err)
	}
	client.Command("vuka:build --routes=-").AssertSuccessful()
}
func TestFolderNeedsItsTree(t *testing.T) {
	routesApp(t, func(vuka *Routes[TUser], route *routing.Router) {
		if _, err := vuka.Folder("missing"); err == nil || !strings.Contains(err.Error(), `no tree "missing"`) {
			t.Errorf("Folder of an unknown tree: %v", err)
		}
	})
}

type RLinks struct{ embed.Page }

var linksFS = fstest.MapFS{
	"rlinks.vuka.html": {Data: []byte(`<main><a class="login" href={route("login")}>in</a><a class="user" href={route("users.show", 7)}>u</a><a class="files" href={route("files", "a")}>f</a><a class="me" href={route("links")}>me</a></main>`)},
}

func linksApp(t *testing.T, markup fs.FS) (*laravel.App, *Package[TUser]) {
	t.Helper()
	pkg := New[TUser](Config[TUser]{Pages: markup})
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
			"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync",
			"MAIL_MAILER": "log", "BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory",
			"WORKFLOW_STORE": "memory", "BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
		}),
		Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			pkg.Routes(route).Get("/links", &RLinks{}).Name("links")
			ok := func(r *web.Request) *web.Response { return web.Text("") }
			route.Get("/login", ok).Name("login")
			route.Get("/users/{user:slug}", ok).Name("users.show")
			route.Get("/files/{path...}", ok).Name("files")
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pkg.Close(context.Background())
		app.Close()
	})
	return app, pkg
}

func TestRouteLinksToTheFrameworksOwnRoutes(t *testing.T) {
	app, _ := linksApp(t, linksFS)
	code, body := get(t, app, "/links")
	if code != 200 {
		t.Fatalf("GET /links: %d\n%s", code, body)
	}
	for _, want := range []string{`href="/login"`, `href="/users/7"`, `href="/files/a"`, `href="/links"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s:\n%s", want, body)
		}
	}
}

func TestCheckRefusesAnUnknownRoute(t *testing.T) {
	bad := fstest.MapFS{"rlinks.vuka.html": {Data: []byte(`<main><a href={route("nope")}>x</a></main>`)}}
	_, pkg := linksApp(t, bad)
	if err := pkg.check(context.Background()); err == nil || !strings.Contains(err.Error(), "no route is named") {
		t.Fatalf("check = %v", err)
	}
	wrongCount := fstest.MapFS{"rlinks.vuka.html": {Data: []byte(`<main><a href={route("users.show")}>x</a></main>`)}}
	_, pkg = linksApp(t, wrongCount)
	if err := pkg.check(context.Background()); err == nil || !strings.Contains(err.Error(), "users.show") {
		t.Fatalf("check = %v", err)
	}
}
