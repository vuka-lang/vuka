# vuka live pages as a framework package

`github.com/vuka-lang/vuka/embed/laravel/v2` installs vuka's embedded
`.vuka.html` live pages ([`vuka/embed`](../)) as a package of a
Laravel-style Go framework (`go.laravel.com`): added once in
`Options.Packages`, it boots the engine with the app's configuration,
registers the `/_vuka` runtime routes itself, compiles `resources/pages`
(`pages/` as the fallback), bridges the app's session auth into the pages'
`ctx.user`, and answers injected fields from the app's own services —
**no `embed.Provide` anywhere**.

```go
vuka := vukalaravel.New[models.User](vukalaravel.Config[models.User]{
    Services: vukalaravel.ServicesOf[*services.App](),
    Map: func(u *models.User) vukalaravel.Identity {
        return vukalaravel.Identity{ID: strconv.Itoa(u.ID), Name: u.Name, Perms: u.Perms()}
    },
})

laravel.Run(laravel.Options{
    Packages: []laravel.Package{vuka},
    Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
        route.Handle("GET /orders/{id}", vuka.Page(&pages.Orders{}, embed.Route("/orders/{id}")))
    }},
})
```

- **The router stays the app's**: `vuka.Page` is an ordinary
  `http.Handler` for `route.Handle`; `vuka.Render(w, r, &Orders{ID: …})`
  renders with pre-set props inside any handler. Only the `/_vuka/*`
  runtime mounts itself.
- **The context is the contract**: a page's `Mount` runs on the request's
  own context, and live events run on a context carrying the
  socket-upgrade request's values — so `laravel.ServicesOf[T](ctx)`,
  `auth.User[U](ctx)` and the framework's other ctx-based calls work
  inside page handlers the normal way (proven by the package's live-event
  test). Anything bound to one HTTP exchange — a per-request transaction,
  a response-writing helper — ends with the upgrade request.
- **Injection is sugar over that contract**: a page field like `Store
  *OrderStore` resolves from the app's services value per call
  (`Config.Services`); `Map` names the identity fields that can't be
  guessed, and `Data` keeps the whole user record so `ctx.user.name`
  renders it and handlers get `*models.User` back without a second query.
- The package appends the framework's session-auth guard for `U` to the
  web middleware group, so `ctx.user` works without app wiring; the app's
  own `Options.Middleware` still runs after and may replace it.
- `Ready(ctx)` from `main` compiles the pages at boot; with the app's
  debug mode on, a markup save reloads in process (keep `resources/pages`
  out of an air-style watcher's include list).

## Islands: the app's own React components

`.vuka.html` pages place browser components with `<island:Name …/>`. The
app's **own Vite** builds them into the layout the engine serves, with the
plugin in [`vite/vuka-islands.mjs`](vite/vuka-islands.mjs) and a second,
tiny Vite config (`laravel vuka:install` writes both into the app):

```js
// vite.islands.config.mjs
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import vukaIslands from './vite/vuka-islands.mjs'
export default defineConfig({ plugins: [react(), vukaIslands({
  dir: 'resources/js/islands', out: 'storage/vuka-islands',
})] })
```

`laravel vuka:islands` (with `--watch` in development) runs the app's Vite
with that config and emits `manifest.json` + chunks under `i/` (an app
with no islands yet gets an empty manifest, and `--watch` picks up the
first one added); point the package at it:

```go
vukalaravel.Config[models.User]{ Islands: "storage/vuka-islands", IslandSources: "resources/js/islands", … }
```

`IslandSources` lets the compiler check placements and props against the
components' own types. In development the engine follows the directory: a
rebuilt island remounts on open pages. Components shared with an Inertia
setup work as-is — one file per island, named by the file.

## Commands

The package adds commands to the app's own CLI:

- `laravel vuka:check` compiles every page and prints each error with its
  `file:line`; it exits with status 1 on failure (a CI step).
- `laravel vuka:islands [--watch] [--config file]` builds the islands with
  the app's Vite (`node_modules/.bin/vite`, else Vite+'s `vp`, else
  through the lockfile's package manager, else `npx`); without a `vite.islands.config.mjs` it
  says so and does nothing.
- `laravel vuka:build` is the step before `go build`: the islands (when
  configured), then the check.
- `laravel vuka:install [--force]` writes `vite/vuka-islands.mjs` and a
  starter `vite.islands.config.mjs`, never overwriting without `--force`.

An app command with the same name replaces the package's.

A runnable app lives in [`example/`](example/).
