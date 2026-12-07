package vukainertia_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/laravel/v2/inertia"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// bundle builds the Inertia client of a Vue app with the component
// vuka:install writes, a Welcome page and, when layout is set, a persistent
// layout around the vuka page. Vue is its development build, which warns of
// a hydration mismatch.
func bundle(t *testing.T, layout bool) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	vite, err := filepath.Abs(filepath.Join("..", "..", "..", "cmd", "vuka", "testdata", "node", "vite", "node_modules", ".bin", "vite"))
	if os.Getenv("VUKA_TEST_VITE") != "" {
		vite = os.Getenv("VUKA_TEST_VITE")
	} else if _, err := os.Stat(vite); err != nil {
		t.Skip("no Vite: set VUKA_TEST_VITE or npm ci in cmd/vuka/testdata/node/vite")
	}
	dir := t.TempDir()
	if err := os.Symlink(filepath.Dir(filepath.Dir(vite)), filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	component, err := os.ReadFile(filepath.Join("..", "vue", "Vuka.vue"))
	if err != nil {
		t.Fatal(err)
	}
	wrap := "false"
	if layout {
		wrap = "true"
	}
	files := map[string]string{
		"package.json":      `{"private": true, "type": "module"}`,
		"pages/Vuka.vue":    string(component),
		"Layout.vue":        `<template><div class="layout"><nav id="nav">nav</nav><slot /></div></template>`,
		"pages/Welcome.vue": `<script setup>import { Link } from '@inertiajs/vue3'</script><template><main><h1 id="welcome">Welcome</h1><Link id="to-counter" href="/counter">Counter</Link></main></template>`,
		"app.js": `import { createInertiaApp } from '@inertiajs/vue3'
import Layout from './Layout.vue'
const pages = import.meta.glob('./pages/*.vue', { eager: true })
createInertiaApp({
	resolve: (name) => {
		const page = pages['./pages/' + name + '.vue']
		if (` + wrap + ` && name === 'Vuka') page.default.layout = Layout
		return page
	},
})
`,
		"vite.config.mjs": `import vue from '@vitejs/plugin-vue'
export default {
	logLevel: 'warn',
	plugins: [vue()],
	define: { __VUE_PROD_HYDRATION_MISMATCH_DETAILS__: 'true' },
	build: { outDir: 'dist', rollupOptions: { input: 'app.js', output: { entryFileNames: 'app.js', chunkFileNames: '[name].js', assetFileNames: '[name][extname]' } } },
}
`,
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(vite, "build", "--mode", "development")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "NODE_ENV=development")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("vite build: %v\n%s", err, out)
	}
	return filepath.Join(dir, "dist")
}

type site struct {
	url    string
	served atomic.Int32 // assets sent
	delay  atomic.Int64 // before an asset is sent, in nanoseconds
}

type PaintCounter struct {
	embed.Page
	N int
}

func (c *PaintCounter) Add(ctx context.Context) error { c.N++; return nil }

// paintSite serves the app with its client bundle, whose files wait the
// site's delay.
func paintSite(t *testing.T, dist string, presenter vukainertia.Presenter) *site {
	t.Helper()
	// the default presenter is none: the app's inertia.Middleware is detected
	var pr vukalaravel.Presenter
	if presenter != (vukainertia.Presenter{}) {
		pr = presenter
	}
	vuka := vukalaravel.New[User](vukalaravel.Config[User]{
		Pages: fstest.MapFS{"paintcounter.vuka.html": {Data: []byte(
			`<main><p class="n">{N}</p><button class="add" onClick={Add()}>+</button><a id="to-welcome" href="/welcome">Welcome</a></main>`)}},
		Presenter: pr,
	})
	s := &site{}
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV": "testing", "APP_KEY": crypt.GenerateKey(crypt.AES256CBC), "APP_DEBUG": "true",
			"SESSION_DRIVER": "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync", "MAIL_MAILER": "log",
			"BROADCAST_CONNECTION": "discard", "FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory",
			"BCRYPT_ROUNDS": "4", "OTEL_SDK_DISABLED": "true",
		}),
		Views:    fstest.MapFS{"app.html": {Data: []byte(`<!DOCTYPE html><html><head><meta charset="utf-8">{{.Head}}<script type="module" src="/assets/app.js"></script></head><body>{{.Body}}</body></html>`)}},
		Packages: []laravel.Package{vuka},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(inertia.Middleware{Version: func(*web.Request) string { return "v1" }})
		},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.Handle("/assets/{path...}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				time.Sleep(time.Duration(s.delay.Load()))
				http.StripPrefix("/assets/", http.FileServer(http.Dir(dist))).ServeHTTP(w, r)
				s.served.Add(1)
			}))
			route.Get("/welcome", func(r *web.Request) *web.Response { return inertia.Render("Welcome") })
			counter := vuka.Handler(&PaintCounter{}, embed.Route("/counter"))
			route.Get("/counter", counter)
			route.Post("/counter", counter)
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app)
	t.Cleanup(func() {
		srv.Close()
		vuka.Close(context.Background())
		app.Close()
	})
	s.url = srv.URL
	return s
}

const visible = `(() => { const n = document.querySelector("[data-vuka-page] .n"); if (!n) return false; const r = n.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(n).visibility === "visible" })()`

// The page is on screen before any script has run, with the scripts slow
// or switched off; then it is live, joined once; and moving to an Inertia
// page and back works.
func TestFirstPaint(t *testing.T) {
	dist := bundle(t, false)
	c := launchChrome(t)

	t.Run("delayed scripts", func(t *testing.T) {
		s := paintSite(t, dist, vukainertia.Presenter{})
		s.delay.Store(int64(1500 * time.Millisecond))
		p := c.open(t)
		p.goTo(s.url + "/counter")
		p.wait(visible)
		if got := s.served.Load(); got != 0 {
			t.Fatalf("%d assets were served when the page was first on screen", got)
		}
		if got := p.str(`document.querySelector("[data-vuka-page] .n").textContent`); got != "0" {
			t.Fatalf("the counter reads %q", got)
		}
		if p.str(`typeof window.vuka`) != "undefined" || p.str(`document.querySelector("[data-vuka-page]").parentElement.getAttribute("data-server-rendered")`) != "true" {
			t.Fatal("scripts ran, or the page isn't in the app element")
		}

		p.eval(`window.__main = document.querySelector("[data-vuka-page] main"); true`)
		p.wait(`document.documentElement.getAttribute("data-vk-state") === "connected"`)
		if p.str(`window.__main === document.querySelector("[data-vuka-page] main") && window.__main.isConnected`) != "true" {
			t.Fatal("the markup painted first isn't the page's: Vue didn't adopt it")
		}
		p.wait(`document.querySelector("#to-welcome")`)
		p.eval(`document.querySelector(".add").click()`)
		p.wait(`document.querySelector(".n").textContent === "1"`)

		p.eval(`document.querySelector("#to-welcome").click()`)
		p.wait(`document.querySelector("#welcome") && !document.querySelector("[data-vuka-page]")`)
		p.wait(`document.documentElement.getAttribute("data-vk-state") === "closed"`)
		if got := p.str(`location.pathname`); got != "/welcome" {
			t.Fatalf("at %s", got)
		}
		p.eval(`document.querySelector("#to-counter").click()`)
		p.wait(`document.querySelector("[data-vuka-page] .n")`)
		p.wait(`document.documentElement.getAttribute("data-vk-state") === "connected"`)
		p.eval(`document.querySelector(".add").click()`)
		p.wait(`document.querySelector(".n").textContent === "1"`)

		time.Sleep(300 * time.Millisecond)
		if got := p.str(`window.__sockets.length`); got != "2" {
			t.Fatalf("the runtime joined %s times for two page views: %s", got, p.str(`window.__sockets`))
		}
		if got := p.str(`window.__logs`); got != "" {
			t.Fatalf("the console: %s", got)
		}
		if got := p.str(`document.querySelectorAll("[data-vuka-page]").length`); got != "1" {
			t.Fatalf("%s pages in the document", got)
		}
	})

	t.Run("back and forward", func(t *testing.T) {
		s := paintSite(t, dist, vukainertia.Presenter{})
		p := c.open(t)
		p.goTo(s.url + "/counter")
		p.wait(`document.documentElement.getAttribute("data-vk-state") === "connected"`)
		if p.str(`document.querySelector("[data-page]").textContent.includes("data-vk-id")`) != "false" {
			t.Fatal("the page object holds the markup")
		}
		p.wait(`document.querySelector("#to-welcome")`)
		p.eval(`document.querySelector("#to-welcome").click()`)
		p.wait(`document.querySelector("#welcome") && !document.querySelector("[data-vuka-page]")`)

		p.eval(`history.back()`)
		p.wait(`document.querySelector("[data-vuka-page] .n") && document.documentElement.getAttribute("data-vk-state") === "connected"`)
		p.eval(`document.querySelector(".add").click()`)
		p.wait(`document.querySelector(".n").textContent === "1"`)

		p.eval(`history.forward()`)
		p.wait(`document.querySelector("#welcome") && !document.querySelector("[data-vuka-page]")`)
		p.eval(`history.back()`)
		p.wait(`document.querySelector("[data-vuka-page] .n") && document.documentElement.getAttribute("data-vk-state") === "connected"`)
		p.eval(`document.querySelector(".add").click()`)
		p.wait(`document.querySelector(".n").textContent === "1"`)
		if got := p.str(`document.querySelectorAll("[data-vuka-page]").length`); got != "1" {
			t.Fatalf("%s pages in the document", got)
		}
		if got := p.str(`window.__logs`); got != "" {
			t.Fatalf("the console: %s", got)
		}
	})

	t.Run("scripts off", func(t *testing.T) {
		s := paintSite(t, dist, vukainertia.Presenter{})
		p := c.open(t)
		p.do("Emulation.setScriptExecutionDisabled", map[string]any{"value": true})
		p.goTo(s.url + "/counter")
		p.wait(visible)
		if got := p.str(`document.querySelector("[data-vuka-page] .n").textContent`); got != "0" {
			t.Fatalf("the counter reads %q", got)
		}
		p.do("Emulation.setScriptExecutionDisabled", map[string]any{"value": false})
	})

	t.Run("a full load that isn't server rendered waits for the scripts", func(t *testing.T) {
		s := paintSite(t, dist, vukainertia.Presenter{NoServerRender: true})
		s.delay.Store(int64(700 * time.Millisecond))
		p := c.open(t)
		p.goTo(s.url + "/counter")
		p.wait(`document.querySelector("#app")`)
		if p.str(`!!document.querySelector("[data-vuka-page]")`) != "false" {
			t.Fatal("the page is there before the scripts")
		}
		p.wait(visible)
		p.wait(`document.documentElement.getAttribute("data-vk-state") === "connected"`)
		if got := p.str(`window.__logs`); got != "" {
			t.Fatalf("the console: %s", got)
		}
	})
}

// A Vue layout around the page appears when Vue loads: the content is on
// screen before, Vue mounts over it rather than hydrating, and nothing is
// logged.
func TestFirstPaintWithALayout(t *testing.T) {
	dist := bundle(t, true)
	c := launchChrome(t)
	s := paintSite(t, dist, vukainertia.Presenter{Layout: true})
	s.delay.Store(int64(1500 * time.Millisecond))
	p := c.open(t)
	p.goTo(s.url + "/counter")
	p.wait(visible)
	if s.served.Load() != 0 || p.str(`!!document.querySelector("#nav")`) != "false" {
		t.Fatal("the layout is there before the scripts")
	}
	p.wait(`document.querySelector("#nav") && document.documentElement.getAttribute("data-vk-state") === "connected"`)
	if p.str(`document.querySelector("#nav").parentElement.contains(document.querySelector("[data-vuka-page]"))`) != "true" {
		t.Fatal("the page isn't in the layout")
	}
	p.eval(`document.querySelector(".add").click()`)
	p.wait(`document.querySelector(".n").textContent === "1"`)
	time.Sleep(300 * time.Millisecond)
	if got := p.str(`window.__sockets.length`); got != "1" {
		t.Fatalf("the runtime joined %s times", got)
	}
	if got := p.str(`window.__logs`); got != "" {
		t.Fatalf("the console: %s", got)
	}
}
