# Embedded live pages

An ordinary Go web app — plain `net/http`, its own router and middleware —
with two `.vuka.html` live pages served from inside it by
`github.com/vuka-lang/vuka/embed/v2`: no vuka project layout, no vuka CLI
at build or run time, one Go binary.

```sh
go run .        # http://localhost:8080
```

The app's router owns every route (`app.Page` hands back an ordinary
`http.Handler`; any router that mounts one works the same way — a
Laravel-style Go framework's `Handle(pattern, http.Handler)`, chi,
gorilla…), `app.Runtime()` is the one hidden mount for the live socket and
the runtime's scripts, `/featured` renders a page with pre-set props from a
plain handler, and `/signin` shows the identity bridge: the app's own
middleware authenticates, the pages' `ctx.user` consumes it.

## Development

Run it under an air-style watcher (`air`) and only Go edits rebuild the
binary: a `.vuka.html` save recompiles **in process** (`embed.Dev()` with
`embed.Dir("pages")`) and open pages reconnect and remount, and a save that
doesn't compile keeps the last good build serving with the compiler's
file:line diagnostic rendered on the broken page's routes. Keep `pages/`
out of the watcher's include list — `.air.toml` here does.
