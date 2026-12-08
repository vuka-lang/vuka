# vuka live pages as a framework package

`github.com/vuka-lang/vuka/embed/laravel/v2` installs vuka's embedded
`.vuka.html` live pages ([`vuka/embed`](../)) as a package of a
Laravel-style Go framework (`go.laravel.com`): added once in
`Options.Packages`, it boots the engine with the app's configuration,
registers the `/_vuka` runtime routes itself, compiles the pages
(`Config.Pages`, the embedded tree; else `resources/pages`, then `pages/`, from disk), bridges the app's session auth into the pages'
`ctx.user`, and answers injected fields from the app's own services —
**no `vuka.Provide` anywhere**.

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
        pages := vuka.Routes(route)
        pages.Get("/orders/{order}", &pages.Orders{}).Name("orders.show")
    }},
})
```

- **Pages are the framework's routes**: `vuka.Routes(route).Get(path, page)`
  returns the framework's `*routing.Route`, so `.Name` and `.Middleware`
  chain and `route:list` shows it; a page's `vuka.URL` fields bind from
  the route's `{params}`, `route("orders.show", id)` links by name in
  markup, `model.FromRoute` works in `Mount` through
  `vukalaravel.Request(ctx)`, and `laravel vuka:routes` writes a typed
  `resources/js/routes.ts` for Vue. `vuka.Component` is still an ordinary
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
- **One session, one token, one identity**: the engine sets no cookie of
  its own. The visitor is the framework's session (values under `vuka.`),
  the runtime sends the framework's CSRF token, identity is read per
  request, and a sign-out, sign-in or password change closes the live pages
  of the sessions it destroyed (`Config.EngineSession` opts out).
- **Events are requests**: each event is a POST on the page's own route
  and runs its middleware (`Config.SocketEvents` opts out); `Config.Shared`
  feeds `ctx.shared`, `Config.Abilities` and `Config.Policies` feed
  `ctx.can("perm")` and `ctx.can("update", record)`, flash reaches
  `{messages}`, `vukalaravel.Validate` returns field errors, a `vuka.Form[F]`
  whose struct has a `Rules()` method is checked by the framework's
  validation, and the errors and old input a redirect left show on the page.
- **Pages are embedded**: `laravel vuka:install` writes `resources/pages.go`
  (`//go:embed all:pages`, exported `Pages`; beside `resources/resources.go`
  when that exists, never over an existing `pages.go`); pass it as
  `Config.Pages`. Outside debug mode, no `Pages` and no pages directory on
  disk fails `Register` at boot, with the fix in the message.
- **Inertia visits**: a request to a vuka page (`Page`, `Render`) with
  `X-Inertia: true` gets `409` and `X-Inertia-Location: <absolute url>`, so
  an Inertia link to it loads as a full page. No Inertia dependency.
- **Tailwind 4**: `vuka:install` adds `@source '<relative>/pages'` to the
  first `resources/css` stylesheet importing `tailwindcss`, once.
- `Ready(ctx)` from `main` compiles the pages at boot; with the app's
  debug mode on, a markup save reloads in process (keep `resources/pages`
  out of an air-style watcher's include list).

## A package per domain

A large app keeps each domain in a `laravel.Package` of its own: its markup
beside its Go (`//go:embed all:pages`), its pages named by package so every
domain can have an `Index`, and its routes and tree registered together:

```go
func (Module) Register(r *laravel.Registrar) error {
	if err := Vuka.Tree("users", Pages, vuka.TreePrefix("/users")); err != nil {
		return err
	}
	r.Web(func(route *routing.Router, _ *config.Config) {
		route.Handle("GET /users", Vuka.Page(&Index{}))
	})
	return nil
}
```

List `Vuka` before the domains in `Packages`. See `internal/domains` for two.

## Islands: the app's own Vue or React components

`.vuka.html` pages place browser components with `<Name … client:load />`:
one island per file under `resources/js/islands`, named by the file —
`.vue` (Vue), `.tsx`/`.jsx` (React), or a `.ts`/`.js` that exports
`mount(el, props)`. Props reach the component and update in place. The
app's **own Vite** builds them: `laravel vuka:install` writes
[`vite/vuka-islands.mjs`](vite/vuka-islands.mjs) and adds it to the app's
`vite.config`:

```js
export default defineConfig({ plugins: [vue(), vukaIslands()] })
```

`vite dev` serves the islands with hot reload (their manifest goes to
`storage/vuka-islands/manifest.json` while it runs, and an app in debug
mode that finds it uses it); `vite build` also writes them to
`<outDir>/vuka`, which the package takes as an `fs.FS`:

```go
vukalaravel.Config[models.User]{ IslandsFS: public.Islands(), IslandSources: "resources/js/islands", … }
```

`IslandSources` lets the compiler check placements and props against the
components' own types. Components shared with an Inertia setup work
as-is. A separate build stays an option: `laravel vuka:install --separate`
writes a `vite.islands.config.mjs` with `out: 'storage/vuka-islands'`, and
`laravel vuka:islands [--watch]` builds it (name that directory in
`Islands`).

## Components

A file under `resources/pages/components/` is a component: `page-header.vuka.html`
is `<components.PageHeader title="Dashboard" noBack />`. `Config.Components`
gives it a Go struct (`[]any{&PageHeader{}}`, a struct embedding
`vuka.Component` named like the file): its exported fields are the props, with
their Go types, so `noBack="yes"` on a bool or a misspelt prop is a compile
error. A struct with an unexported field (its own state, as in full vuka), an
event method or `Mount` is a live component: each tag is an instance, told
apart by its `key`, with its own server state; its events are the page
route's requests, through its middleware, and patch only the instance.

## Realtime: the app's broadcasts

`Subscribe("private-orders.7")` in a page listens on the app's own channel,
authorised by the app's `Routes.Channels` callbacks for the visitor whose
page asks; `Info(ctx, msg)` gets each broadcast with `msg.Event` and its
payload. The package listens to the app's Reverb server (`BROADCAST_CONNECTION=reverb`)
for the channels pages follow, so one `event.Dispatch` reaches Echo tabs and
vuka pages on every replica, with no vuka relay. Presence channels aren't
supported yet. See the guide's "Realtime" section.
## Testing pages

`vukatest.Visit(t, app, "/counter", vukatest.As(user))` loads a page through
`laraveltest` and drives it: `Click`, `Submit`, `AssertSee`, `AssertError`. Each
event is a request through the app's router, so middleware, policies and
validation run. See the guide's "Testing pages".

## One document with the app's other pages

`pkg.Handler(&pages.Orders{}, vuka.Route("/orders/{id}"))` is the page's
framework handler (`route.Get(...)`): the page renders **inside the app's
root view**, with its Vite assets, the title template, the head metadata
and the CSRF token, instead of as a document of its own. `Config.RootView`
names the view (`app` by default) and also moves the pages given to
`pkg.Page` into it. The view prints `{{.Head}}` and `{{.Body}}` as
Inertia's root view does, so one view serves both kinds of page. A page
sets its title and metadata with a `Head() head.Head` method (run after
`Mount`) or `head.Merge` in `Mount`.

`{{.Body}}` is the page in an element of its own (`<div id="vuka-page">`)
and the runtime's script. The runtime keeps to the element: a link to
another vuka page loads in place and patches it alone, so the root view's
nav and footer around `{{.Body}}` stay put, with the URL, history and the
document's title (in the app's title template; the title the engine knows,
not a `Head()` method's, so a link whose page keeps its `Head()` title is a
`reload` link) following the page. A link to anything else is an ordinary
navigation.

**With Inertia**, nothing is set: a request that went through
`inertia.Middleware` gets vuka pages as Inertia pages
(`Config.NoInertia` turns that off; `Config.Presenter` replaces it, and
`vukalaravel.InertiaPresenter{Layout: true}` tunes it). The middleware's
`Share` function feeds `ctx.shared`. An Inertia visit to a vuka page then gets a page object,
`component: "Vuka"`, and the component that `laravel vuka:install` writes
beside the app's Inertia pages (`resources/js/pages/Vuka.vue`) puts the
markup in the document and starts the live runtime on it, in its hosted
mode. A full load paints before any script runs: the response holds the
page's markup in Inertia's app element (and its head tags in the head),
which Inertia and Vue hydrate, and the component starts the runtime on those
same elements, once; the page object of that load leaves the markup out, so
it is in the response once (a visit carries it, as does a page with a layout
or `NoServerRender`; a page restored by Back asks the server for it again).
The render is Go's, so no Node SSR server is involved
and the app's own, for its Vue pages, is left alone. A Vue layout around the
vuka page can't be rendered in Go: set `Presenter: vukalaravel.InertiaPresenter{Layout: true}` and Vue
mounts fresh over the painted content (the content still paints first, the
layout appears when Vue loads); `NoServerRender: true` leaves the app element
empty. Moving between Inertia and vuka pages never reloads the document;
Inertia's history, scroll, progress bar, partial reloads and head keep
working; links in a vuka page are Inertia visits (`data-vk-reload` opts one
out). Pages routed with `pkg.Routes(route).Get(...)` take part too. Without
Inertia an Inertia visit gets a `409` with `X-Inertia-Location`.

## Go packages in markup

A page's `<script lang="go">` may import packages (imports alone, no `package`),
and its markup calls them: `{strings.ToUpper(Title)}`, `{money.New(Fee).Format("TZS")}`.
Calls are type-checked as Go (`laravel vuka:check` and the editor report them),
and run in process through a registry `vuka generate imports` writes beside the call of
`vukalaravel.New` (`vuka_imports_gen.go`; vuka's go commands overlay it, commit it for a plain
`go build`). See the guide's "Calling Go packages from markup".

## Commands

The package adds commands to the app's own CLI:

- `laravel vuka:check` compiles every page, type-checks their calls of imported packages and
  prints each error with its `file:line`; it exits with status 1 on failure (a CI step).
- `laravel vuka:islands [--watch] [--config file]` builds the islands with
  the app's Vite (`node_modules/.bin/vite`, else Vite+'s `vp`, else
  through the lockfile's package manager, else `npx`); without a `vite.islands.config.mjs` it
  says so and does nothing.
- `laravel vuka:build` is the step before `go build`: the islands (when
  configured), then the check.
- `laravel vuka:install [--force] [--separate]` writes `resources/pages.go`, the Tailwind
  `@source` line and `vite/vuka-islands.mjs`, and adds the plugin to the app's
  `vite.config` (`--separate`: a starter `vite.islands.config.mjs` instead; a leftover one is
  reported as obsolete, and `--force` removes it when it is still the starter),
  and, in an Inertia app, the component that shows vuka pages
  (`resources/js/pages/Vuka.vue`); files are never overwritten without `--force`, and `pages.go` never.

An app command with the same name replaces the package's.

A runnable app lives in [`example/`](example/).
