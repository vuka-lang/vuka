// Package embed serves .vuka.html live pages from inside any Go web
// program: the host engine (vuka-lang/web) linked as a library, the
// markup compiled at startup with the compiler as a library, and a page
// written as a plain Go struct — no vuka project layout, no vuka CLI at
// build or run time, no child process.
//
// The embedding program's router owns every route; this package owns
// none. A page struct maps to its markup by name (Orders ↔
// orders.vuka.html), app.Page hands back an http.Handler for whatever
// pattern the program mounts it on, and app.Runtime serves the engine's
// own paths (/_vuka/…: the live socket, the runtime's scripts, uploads)
// under one mount:
//
//	app, err := embed.New(
//		embed.Pages(os.DirFS("resources/pages")),
//		embed.Provide(store),
//		embed.Identity(currentUser),
//	)
//	mux.Handle("/counter", app.Page(&Counter{}))
//	mux.Handle("GET /orders/{id}", app.Page(&Orders{}, embed.Route("/orders/{id}")))
//	mux.Handle("/_vuka/", app.Runtime())
//
// A page is a struct embedding Page; its exported fields are state, its
// exported methods are events:
//
//	type Counter struct {
//		embed.Page
//		Count int
//		Step  embed.Url[int]
//	}
//
//	func (c *Counter) Add(ctx context.Context, n int) error { c.Count += n; return nil }
//
// A slow part of a page loads after its first paint: tag its fields
// `defer:"stats"`, write LoadStats(ctx) error, and show the part in
// <ui.Await key="stats"> with a <slot:pending> fallback.
//
// The engine builds once, on the first request a handler serves or on an
// explicit Ready; in development (Dev) a markup edit recompiles in
// process and open pages remount, and a save that doesn't compile keeps
// the last good build serving with the error rendered on the broken
// page's routes.
package embed
