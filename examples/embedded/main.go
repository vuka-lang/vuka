// An ordinary Go web app — plain net/http, its own router, its own
// middleware — with two .vuka.html live pages embedded in it. Any router
// that mounts an http.Handler works the same way (a Laravel-style Go
// framework's Handle(pattern, http.Handler), chi, gorilla, …).
//
//	go run .                  # http://localhost:8080
//
// Under an air-style watcher, only Go edits rebuild the binary: the
// pages' markup reloads in process (embed.Dev + embed.Dir), so leave
// pages/ out of the watcher's include list (see .air.toml).
package main

import (
	"context"
	stdembed "embed" // the standard library's embed, aliased beside the module
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/vuka-lang/vuka/embed/v2"
)

// The production copy of the markup, inside the binary: beside embed.Dir
// below, the checked-out pages/ serves (and hot-swaps) while it exists —
// running from this directory — and the go:embed copy serves where it
// doesn't, so the built binary runs anywhere with no pages/ on disk. An
// islands build embeds the same way: //go:embed islands/dist +
// embed.IslandsFS (this example places none).
//
//go:embed pages
var pagesFS stdembed.FS

// OrderStore is the app's own service, injected into pages.
type OrderStore struct {
	mu     sync.Mutex
	orders map[int]string
}

func (s *OrderStore) Get(id int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.orders[id]
}

func main() {
	store := &OrderStore{orders: map[int]string{1: "a desk lamp", 2: "a standing desk", 7: "a mechanical keyboard"}}

	pages, err := fs.Sub(pagesFS, "pages")
	if err != nil {
		log.Fatal(err)
	}
	app, err := embed.New(
		embed.Dir("pages"), // development: preferred while the tree is on disk
		embed.Pages(pages), // production: the embedded copy, one binary
		embed.Provide(store),
		embed.Dev(),
		// the app's own auth middleware decides who is signed in; vuka
		// consumes it (ctx.user in markup, guards)
		embed.Identity(func(r *http.Request) *embed.User {
			if c, err := r.Cookie("demo_user"); err == nil && c.Value != "" {
				return &embed.User{ID: c.Value, Name: c.Value, Perms: []string{"orders.*"}}
			}
			return nil
		}),
	)
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	// the app's router owns every route; these two happen to be live pages
	mux.Handle("/", app.Page(&Counter{}, embed.Route("/")))
	mux.Handle("/orders/{id}", app.Page(&Orders{}, embed.Route("/orders/{id}")))
	// one hidden mount: the live socket, the runtime's scripts, uploads
	mux.Handle("/_vuka/", app.Runtime())

	// an ordinary handler of the app's own, rendering a page with pre-set
	// props — Inertia's render-with-props
	mux.HandleFunc("/featured", func(w http.ResponseWriter, r *http.Request) {
		app.Render(w, r, &Orders{ID: embed.Url[int]{V: 7}})
	})

	// the app's own plain handlers live beside the pages
	mux.HandleFunc("/signin", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "demo_user", Value: "ada", Path: "/"})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })

	// fail fast at boot instead of on the first request
	if err := app.Ready(context.Background()); err != nil {
		log.Fatal(err)
	}

	addr := ":8080"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	srv := &http.Server{Addr: addr, Handler: mux}
	go func() {
		log.Println("serving on http://localhost" + addr)
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(shutdown)
	app.Close(shutdown) // live pages close and unmount
}
