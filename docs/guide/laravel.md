# Laravel-Style Go Apps

A [Laravel-style Go app](https://go.laravel.com) already has its router,
its middleware, its session auth and its service container. The
`github.com/vuka-lang/vuka/embed/laravel/v2` package adds `.vuka.html` live
pages to it as **one entry in `Options.Packages`**. The pages:

- run on the app's own router;
- read the app's signed-in user as `ctx.user`;
- receive the app's services in their fields.

You write no `vuka.Provide` lines and start no second process: everything
ships in the app's one binary.

It is a thin layer over [Embedding in a Go App](/guide/embedding): every page
feature there works here too. This page covers what the package does for
you.

```sh
go get github.com/vuka-lang/vuka/embed/laravel/v2
```

<!-- go:context
import (
	vukalaravel "github.com/vuka-lang/vuka/embed/laravel/v2"
	"github.com/vuka-lang/vuka/embed/v2"
	laravel "go.laravel.com"
	lauth "go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

type User struct {
	ID    int
	Name  string
	Email string
}

func (u *User) Perms() []string { return nil }

type OrderStore struct{}

func (s *OrderStore) Get(id int) string { return "" }

type Services struct{ Orders *OrderStore }

var _ = lauth.User[User]
var _ = config.From
var _ *routing.Router
-->

## 1. Declare the package

Put the package value in a package of its own, such as `pages`. The routes
file and the bootstrap file both import it, and `bootstrap` already
imports `routes`. Declaring it in either of those two would create an
import cycle.

```go
// pages/vuka.go
var Vuka = vukalaravel.New[User](vukalaravel.Config[User]{
    // which of your user's fields vuka's gates and ctx.user need
    Map: func(u *User) vukalaravel.Identity {
        return vukalaravel.Identity{ID: strconv.Itoa(u.ID), Name: u.Name, Perms: u.Perms()}
    },
    // pages' injected fields come from your service container
    Services: vukalaravel.ServicesOf[*Services](),
})
```

`User` is your app's user model (`models.User` in a scaffolded app), and
`Services` is the type your `laravel.BuildServices` constructor returns.

## 2. Add it once

```go
// bootstrap/app.go
func Options() laravel.Options {
    return laravel.Options{
        // … your routes, middleware, drivers, migrations …
        Packages: []laravel.Package{Vuka},
    }
}
```

When the app boots, the package:

- starts the embedded engine;
- registers the `/_vuka/*` runtime routes (the live socket, the runtime
  scripts and uploads);
- appends the session guard for `User` to the `web` middleware group, so
  `ctx.user` works without further wiring;
- finds the markup in `Config.Pages` (embedded; in debug mode the directory
  on disk is preferred while it exists, so a save is served at once), else
  in `resources/pages`,
  or in `pages/` when `resources/pages` doesn't exist. Outside debug mode,
  with no `Pages` and no such directory, boot fails; see
  [One binary](#one-binary).

Nothing else mounts by itself: every page route is yours.

## 3. Write a page

A page is a Go struct that embeds `vuka.Component`. Its exported fields are
state and its exported methods are events. The markup is found from the
type's name: `Counter` uses `resources/pages/counter.vuka.html`.

```go
// pages/counter.go
type Counter struct {
    vuka.Component
    Count int
}

func (c *Counter) Add(ctx context.Context, n int) error {
    c.Count += n
    return nil
}
```

```html
<!-- resources/pages/counter.vuka.html -->
<main>
  <p class="count">{Count}</p>
  <button onClick={Add(1)}>+1</button>
  if ctx.user {
    <p>signed in as {ctx.user.name}</p>
  }
</main>
```

## 4. Route it

`Vuka.Routes(route)` wraps the framework's router. Its `Get` routes a page
and returns the framework's own `*routing.Route`, so `.Name`, `.Middleware`
and the rest chain on it and the page is listed by `laravel route:list`:

```go
// routes/web.go
import "go.laravel.com/auth"

func Web(route *routing.Router, cfg *config.Config) {
    vuka := Vuka.Routes(route)

    vuka.Get("/counter", &Counter{}).Name("counter")

    route.Prefix("/shop").Group(func(r *routing.Router) {
        Vuka.Routes(r).Get("/orders/{order}", &Orders{}).Name("orders.show").Middleware(auth.Authenticate{})
    })
}
```

A route with no `.Name(...)` is named after its struct, kebab-cased under the
router's `Name` prefix: `Counter` is `counter`, `IDEdit` is `id-edit`, and
`vuka.Prefix("/admin").Name("admin.")` makes `admin.counter`. `.Name(...)`
replaces it, `route("counter")` resolves in markup, `route:list` shows it, and
the framework refuses two routes of one name at registration, naming both. A
`Folder` route is named as full vuka names folder routes, by its path
(`users.id.edit` for `users/[id]/edit`, `users` for `users/index`).

A page's layouts can go on its struct instead of on each route: `//vuka:layout
admin` above `type Counter struct{…}` (several names allowed) is the page's
layout chain, read by `vuka generate imports` (run for you by `vuka build`, `run`,
`test`, `vet` and `laravel dev`). A route's `vuka.Layouts(...)` wins over it. A
name no `layouts/` file has fails `laravel vuka:check` at the directive's
`file:line`, with the nearest name. Paths, prefixes and middleware stay in the
routes file, which is the framework's: `Web` is a fixed `func(*routing.Router,
*config.Config)`, so write `v := Vuka.Routes(route)` once at its top and route
from `v`. (An injected router parameter would take framework support; it is on
the list of upstream asks.)

The path is the framework's, a group's prefix included, so you write it
once. Its parameters (`{order}`) are the page's `vuka.URL` fields, with no
`vuka.Route` beside it; `{post:slug}` is `{post}` to the page. An optional
parameter (`{page?}`) is refused at registration, because a page has one
path: route the page at each. `Vuka.Routes` also has `Prefix`, `Name`,
`Middleware` and `Group`, each returning a wrapper over the framework's;
`Router()` is the framework's router.

`model.FromRoute` works in `Mount`, through `vukalaravel.Request(ctx)`:

```go
import "go.laravel.com/model"

type Order struct {
    ID     int
    Item   string
    UserID int
}

func (o *Orders) Mount(ctx context.Context) error {
    order, err := model.FromRoute[Order](vukalaravel.Request(ctx), "order")
    if err != nil {
        return err
    }
    o.Item = order.Item
    return nil
}
```

A live event runs on the socket, whose request is not the page's: read the
record you loaded from the page's fields there.

`Vuka.Page` still returns an ordinary `http.Handler` for `route.Handle`, with
`vuka.Route` declaring the parameters, and the two forms mix freely in one
app. Inside any ordinary handler,
`Vuka.Render(w, r, &Orders{ID: vuka.URL[int]{V: 7}})` renders a page with
preset props.

### Links by name

A named route is a link target in markup, `route("name", args…)`:

```html
<a href={route("orders.show", o.ID)}>order {o.ID}</a>
<a href={route("orders.show", o.ID, query{"tab": "items"})}>items</a>
```

The arguments fill the path's parameters in order. The name and the number
of arguments are checked when the engine builds, so `laravel vuka:check`
and the app's boot report `no route is named orders.show`, with the closest
name. The names are the framework's: a page links to any named route of
the app, a vuka page, an Inertia page or a plain handler, as in
`route("login")`. A route whose path has a parameter that isn't a plain
name is left out, and an optional or wildcard parameter counts as one
argument.

### Routes for Vue and Inertia

`laravel vuka:routes` writes `resources/js/routes.ts` from the app's named
routes, vuka pages and Inertia pages alike:

```ts
import { route } from '@/routes'

route('orders.show', { order: 7 })              // '/orders/7'
route('orders.show', { order: 7, tab: 'items' }) // '/orders/7?tab=items'
route('home')                                    // '/'
route('orders.show')                             // a type error: order is required
```

A name that no route has, and a missing or misspelled path parameter, are
type errors. Parameters beyond the path's become the query string. `--out`
names another file. `laravel vuka:build` writes the file too when
`resources/js` exists, so it is current before `vite build`; `--routes=-`
leaves it out.

## A package per domain

An app with many pages keeps each domain in a package of its own, and each
package is a `laravel.Package`: it registers its routes, its policies and
its page tree in one place. Its markup sits beside its Go, in a tree of its
own (`go:embed`), and its pages are named by their package, so
`users.Index` and `employers.Index` never meet:

<!-- go:context
type Index struct{ vuka.Component }

type Edit struct{ vuka.Component }

type Export struct{ vuka.Component }

var Pages fs.FS
-->

```go
// modules/users/module.go
//
//go:embed all:pages
var Pages stdembed.FS

type Module struct{}

func (Module) Register(r *laravel.Registrar) error {
    if err := Vuka.Tree("users", Pages, vuka.TreePrefix("/users")); err != nil {
        return err
    }
    r.Web(func(route *routing.Router, _ *config.Config) {
        users := Vuka.Routes(route)
        users.Folder("users", &Index{}, &Edit{})       // by file: /users, /users/{id}/edit
        users.Get("/users/export", &Export{})          // by hand, in the same domain
    })
    return nil
}
```

<!-- go:fragment -->
```go
// bootstrap/app.go: Options.Packages, with each domain's Module
packages := []laravel.Package{Vuka, Module{}}
_ = packages
```

List `Vuka` first: a domain's `Register` adds its tree to the engine it
built. `pages/` is the root tree (shared layouts and components); a domain's
components and layouts resolve in its own tree first, then in the root.
`vuka:check` compiles every tree.

`Folder` routes the tree's page files under its prefix (`pages/index.vuka.html`
is `/users`, `pages/[id]/edit.vuka.html` is `/users/{id}/edit`), each paired
with the struct of its name among the ones you list, and returns the
framework's routes. It goes through `Get`, so `Name`, `Middleware` and
`Prefix` on the wrapper apply to all of them and `route:list` shows them.
A page you route by hand is left out of the list, so explicit and folder routes
mix (see [Embedding](/guide/embedding#many-domains-names-trees-and-folder-routes)
for the rules).

<!-- go:context
import (
	"go.laravel.com/head"
	linertia "go.laravel.com/inertia"
	"go.laravel.com/web"
)

func share(r *web.Request) (linertia.Props, error) { return linertia.Props{"name": "app"}, nil }

var _ head.Head
-->

## One document with the rest of your app

By default a page is its own document: the engine writes `<title>app</title>`
and none of your stylesheets, scripts or CSRF token. To make a vuka page look
like the app's other pages, give it your **root view** (the
`resources/views/app.html` Inertia uses). Two ways to ask:

- `Vuka.Handler` is the page's framework handler. Register it with the
  router's verbs: `route.Get("/counter", Vuka.Handler(&Counter{}))`. It
  always renders in a root view, `app` unless `Config.RootView` names
  another.
- `Config.RootView` makes every page given to `Vuka.Page` render in that
  view too, so existing routes keep working with one line of config.

```go
var Vuka = vukalaravel.New[User](vukalaravel.Config[User]{
    RootView: "app",
})
```

::: v-pre

The view prints the page's head and body where Inertia's root view does, so
one view serves both kinds of page:

```text
<!-- resources/views/app.html -->
<!DOCTYPE html>
<html lang="en">
    <head>
        <meta charset="utf-8">
        <meta name="csrf-token" content="{{csrfToken}}">
        {{vite "resources/css/app.css" "resources/js/app.ts"}}
        {{.Head}}
    </head>
    <body>{{.Body}}</body>
</html>
```

`{{.Head}}` is the head Laravel renders (the title through your title
template, the metadata, the defaults of `head.Config`) followed by the head
tags the page's layouts add. `{{.Body}}` is the page's markup and the script
of its live runtime. A vuka layout (`layouts/app.vuka.html`, which writes `{children}` where the
page goes) renders inside `{{.Body}}`; the root view holds what every page of the app shares.

A page sets its title and metadata with a `Head` method, which runs after
`Mount`, or with `head.Merge` in `Mount`:

```go
func (c *Counter) Head() head.Head {
    return head.Head{Title: "Counter", Description: "A counter"}
}
```

The title above renders as `Counter · Portal Admin`, as any Laravel page's
does. A page with no title is titled with the app's name. `Head` is never an
event.

`{{.Body}}` is the page's markup in an element of its own,
`<div id="vuka-page">`, followed by the live runtime's script, and the
runtime keeps to that element. A link to another vuka page
(`ui.Link`, `PushNavigate`) loads it in place, over the connection, and
patches the element only, so the nav and the footer around `{{.Body}}` stay
the very elements the document had, across links, Back and Forward. The URL,
history and scroll are the runtime's. The document's title follows the title
the page's reply carries, formatted by the app's title template (`Docs ·
Acme`) as the root view formatted the first page's; a reply with no title
gives the app's name. The engine knows no `Head` method's title when it
moves a page in place (that title comes with a full load of the page), so a
page that wants its `Head` title kept has `reload` on the link that leads to
it (`data-vk-reload` on an `<a>`). A link to a route that isn't a vuka page,
or to a page under another vuka layout, is an ordinary navigation. The
head's tags are the root view's: a stylesheet or script a later page adds is
added to it, and nothing is removed. With Inertia, below, the document,
history and head are Inertia's.

:::

## Inertia and vuka pages in one app

In an app that uses Inertia, a link from one kind of page to the other should
never reload the document, and it needs no setup: a request that went
through `inertia.Middleware` gets vuka pages as Inertia pages. Add the
middleware as you do for your Inertia pages, and route the vuka page:

```go
func InertiaRoutes(route *routing.Router, cfg *config.Config) {
    route.Get("/counter", Vuka.Handler(&Counter{}))
}
```

Pages routed with `Vuka.Routes(route).Get(...)` or `.Folder(...)` take part
too, and answer Inertia visits the same way. An app without Inertia renders
as it does without this section. `Config.NoInertia` turns the detection off,
and `Config.Presenter` (see below) replaces it.

`laravel vuka:install` writes the Inertia component that shows a vuka page,
`resources/js/pages/Vuka.vue`, beside your other Inertia pages (in `Pages`
when you spell it so). It writes nothing for an app with no such
directory. Then:

- an Inertia `<Link href="/counter">` or `router.visit` to a vuka page gets
  an Inertia page object, `component: "Vuka"` with props `html`, `token`
  and `runtime` (a full load paints the markup into the document instead
  and leaves `html` out), together with your shared props, the version check, partial
  reloads and the `head` prop for `serverHead`;
- `Vuka.vue` starts the live runtime on the page's markup, and stops it when
  the visit leaves. Inertia's history, scroll, progress bar and head keep
  working, and the document is never reloaded;
- a link in a vuka page (`<a href>` or `ui.Link`) to any page of the app is
  an Inertia visit. `data-vk-reload`, `target` and `download` leave a link
  to the browser;
- a full load of a vuka page is Inertia's own root view, so the page needs
  your Vite entries and nothing of its own, and it paints before they load
  (see below).

The `Share` function of the app's `inertia.Middleware` feeds the vuka pages'
`ctx.shared` as well, with nothing to set: the package reads it from the
middleware in the app's `Global`, `Web` or `API` stack (a middleware added
to one route group isn't found; give `Config.Shared` then). A plain prop
reads as it is, a lazy function by its value, and a prop wrapped by
Inertia's own helpers (`Defer`, `Optional`, `Merge`) is left out, as it is
for Inertia's client. `Config.Shared` wins when set
(`vukalaravel.InertiaShared(share)` adapts an Inertia function for it).
The reads are typed with no list: `vuka generate imports` reads the `Share`
function's source (go/types), and when every return is an `inertia.Props` or
`map[string]any` literal with constant keys, those keys are the fields, so a
misspelt `ctx.shared.nmae` is a compile error and `ctx.shared.nav.users` is
checked through the struct a value's type gives. A function it can't follow
(keys computed, maps merged from calls) leaves the reads untyped, and
`laravel vuka:check` says why, once. `SharedFields` is the override, and wins
when set:

```go
var Vuka = vukalaravel.New[User](vukalaravel.Config[User]{
    SharedFields: []string{"name", "status"},
})
```

Without Inertia, a visit to a vuka page answers `409` with
`X-Inertia-Location` and the browser loads the page in full.

### The first paint

A full load of a vuka page paints before any script runs. The presenter
renders the page in Go and puts its markup into Inertia's app element,
inside the container that `Vuka.vue` renders, with the head tags the page's
layouts add and a preload of the live runtime in the head. A visitor sees the
page as soon as the HTML and its stylesheets arrive, with scripts slow or
switched off, and a search engine reads it.

When your scripts load, Inertia and Vue hydrate the container, the way they
do a page Inertia's own SSR server rendered, and `Vuka.vue` leaves its
children alone: the elements that were painted are the ones the live runtime
starts on, once, so there is no flash, no second render, and what the visitor
typed or scrolled meanwhile stays. The page's event handlers and its
connection go live at that point; a click before then does nothing, as on
any server-rendered page. The markup comes from Go alone: no Node SSR server
is involved, and one the app runs for its Vue pages (`INERTIA_SSR=true`) is
not asked about vuka pages and renders the others as before. An Inertia
visit, a prefetch and a partial reload answer the props alone, as they do
without the first paint.

A Vue layout around the vuka page (a `layout` on `Vuka.vue`, or a default
layout for every page) can't be rendered in Go, so the server's markup has
no layout in it, and hydrating it under one would mismatch (Vue warns in
development and does not repair it in production). Name the presenter, which then replaces the detection:

```go
var Vuka = vukalaravel.New[User](vukalaravel.Config[User]{
    Presenter: vukalaravel.InertiaPresenter{Layout: true},
})
```

The markup is then not marked as server rendered, and Vue mounts the page
fresh over it. The content still paints first, the same markup is put back in
the same turn Vue mounts, and the layout appears around it when Vue loads.
The page's elements are new ones, so what the visitor typed before then is
lost. An app with its own `setup` in `createInertiaApp` decides itself
whether to hydrate: the default setup does so exactly when the app element is
marked as server rendered. `InertiaPresenter{NoServerRender: true}` leaves the app
element empty, as before, and the component fills it when the scripts load.

`Vuka.vue` is for Vue; an app on React or Svelte writes the same thirty
lines against the hosted runtime (`window.vuka.attach` and
`window.vuka.detach`, described in the file), and the same server markup
serves it: an element with `data-server-rendered` and the page's container
inside.

## Calling Go packages from markup

A page may call any Go package its `<script lang="go">` imports:

```html
<script lang="go">
import "app/money"
</script>
<p>{money.Format(Fee, "TZS")}</p>
```

`vuka generate imports` writes the registry the engine runs the calls
through, as `vuka_imports_gen.go`, beside the call of `vukalaravel.New`;
`laravel vuka:check` type-checks every call and fails when the registry
is stale. The rules, the dev loop and the editor support are in
[Calling Go packages from markup](/guide/embedding#calling-go-packages-from-markup).

## Services in pages

A page field or event parameter whose type is a pointer or an interface is
a dependency. The package resolves it from your service container on every
call, using that call's context:

```go
type Orders struct {
    vuka.Component
    ID     vuka.URL[int] // bound from {id}
    Item   string
    Orders *OrderStore    // from Services — no Provide anywhere
}

func (o *Orders) Mount(ctx context.Context) error {
    o.Item = o.Orders.Get(o.ID.Get())
    return nil
}
```

The resolver checks the services value itself first. If that isn't the
wanted type, it looks through the value's fields, including embedded
structs, and uses the first one of that type.

## The framework's ctx calls work inside pages

A page's `Mount` runs on the request's own context, after your middleware
chain has run. A live event runs on a context that carries the values from
the socket's upgrade request. So the framework's ctx-based calls work in
both:

```go
func (o *Orders) Cancel(ctx context.Context) error {
    user := lauth.User[User](ctx)                     // the signed-in user
    svc := laravel.ServicesOf[*Services](ctx)         // the service container
    _, _ = user, svc
    return nil
}
```

There is one limit. Anything tied to a single HTTP exchange, such as a
per-request transaction or a helper that writes the response, ends with
the upgrade request. A live event can't use it.

## One session, one token, one identity

The engine has no session, cookie or CSRF token of its own under the
framework. The framework's are the only ones:

- **Session.** The page's visitor is the framework's session (the engine
  hashes its ID before a page sees it), and what the engine keeps for a
  visitor lives in that session under the `vuka.` key prefix. The engine
  sets no `vk_visitor` cookie. Set `Config.EngineSession` to keep the
  engine's own cookie and session instead.
- **CSRF.** The runtime sends the framework's token with every request
  it makes, so `ValidateCSRFToken` passes: the `X-XSRF-TOKEN` header from
  the framework's `XSRF-TOKEN` cookie, else the page's `csrf-token` meta
  tag, else the token the page was rendered with. The token is read as
  each request goes out, because a sign-in rotates it.
- **Identity.** Pages read the signed-in user from the request, as
  `auth.User[U]` does, on every request. Nothing is copied into an engine
  session, so a page's `SignIn` and `SignOut` are refused: sign in
  through the framework. A sign-out, a sign-in or a password change that
  destroys sessions closes the live pages of the sessions it destroyed, so
  no stale tab keeps running.

A page's `Mount` runs after the request's session middleware has finished,
so a value it puts in the framework's session isn't saved. Writes that
must stick belong in events.

## Events are requests

Each event, form submit and upload is an HTTP request: a POST on the page's
own route, which runs the route's whole middleware stack (the web group's
session, CSRF, auth, tenancy, throttling, and the route's own `Middleware`).
A page routed with `Vuka.Routes(route).Get` takes POST too. Registered by hand, use a pattern that takes POST: `route.Handle("/counter", …)`
does, and one that names `GET` only doesn't (its events then reach the
runtime's own `/_vuka` route, which skips the page route's middleware).

A page's route takes its middleware from the router it is registered on
(`route.Middleware(…).Handle(…)`, a group's, the web group's); the event's
request runs the same chain.

The event runs on the request's context: `auth.User`, `auth.Authorize`,
`laravel.ServicesOf` and the session are the request's. A `419`, `401`,
`403` or `429` reaches the page as an error. The reply and pushes still
come down the page's event stream. `Config.SocketEvents` brings back the
socket path, which skips the middleware.

### Deferred parts

A slow part of a page loads after the first paint: tag its fields
`defer:"stats"`, write `LoadStats(ctx, deps…) error`, and wrap the part in
`<ui.Await key="stats">` with a `<slot:pending>` (see
[Embedding](embedding.md#deferred-parts)). The page's loader takes its
dependencies from the framework's container like an event does. The route
answers with the fallback, so the root view's document and the Inertia
presenter's first paint (below) both hold it, and nothing waits on the
query. The loader runs when the page's live connection joins, and the part
fills in over the event stream; events that are HTTP requests keep what
loaded.

## Shared data, abilities, flash and validation

- **`Config.Shared`** is the function an Inertia app passes as its `Share`:
  `func(r *web.Request) (map[string]any, error)`. Its map is `ctx.shared`:
  `{ctx.shared.name}`. Plug the same function into both kinds of page.
  The keys type the reads (read from the function's source by `vuka generate
  imports`; `Config.SharedFields` overrides): a page naming another is a
  compile error with the fields listed. Shared
  data is read only as `ctx.shared.*`; a bare `{shared.name}` is an error
  that suggests it.
- **`Config.Abilities`** names abilities (`func(ctx, *User) error`); the ones
  the signed-in user passes are added to their perms, so `ctx.can("posts.create")`
  tests them.
- **`Config.Policies`** are the policies a page tests on a record:
  `ctx.can("update", order)` asks the policy named `update` with the record
  the template holds, and `auth.Can` decides it for the signed-in user, so
  a policy reads the same in markup, in a handler and in a gate.
  `vukalaravel.PolicyFor` decodes the record (its JSON, as the page's state
  holds it) into the model the policy takes:

```go
func UpdateOrder(o *Order) lauth.Ability[User] {
	return func(_ context.Context, u *User) error {
		return lauth.Allow(u.ID == o.UserID)
	}
}

var Config = vukalaravel.Config[User]{
	Policies: map[string]vukalaravel.Policy[User]{
		"update": vukalaravel.PolicyFor(UpdateOrder),
	},
}
```

  The call is asked once per ability and record in a render, and a guest is
  denied as `auth.Can` denies one. An ability with no policy fails the page
  rather than answering no. Events keep `auth.Authorize(ctx, ability)`; its
  refusal is the event's error.
- **Flash.** A message flashed in the framework's session (`status`, `info`,
  `success`, `warning`, `error`) shows in `{messages}` on the page's first
  render, and `Page.Flash` before a `PushNavigate` flashes into the session
  for the page it lands on.
- **Validation.** A [`vuka.Form[F]`](/guide/embedding#forms) whose struct has
  a `Rules() validation.Rules` method is checked by the framework's own
  validation, as its `Clean`: it runs as the visitor fills the form and
  on submit once the struct's tags and `Clean` methods passed, its messages
  are the framework's, they show at the fields the rules' `json` names give,
  and the handler runs only once they passed. `vukalaravel.Validate(ctx,
  &form)` runs the rules of any struct a handler takes and returns the
  failures as the form's field errors, the same map an Inertia page gets;
  the form keeps what the visitor typed.
- **Errors and old input after a redirect.** A form posted to a Laravel
  handler that validates and redirects back
  (`r.Validate[Form]()` then `web.Fail(err)`, or `web.Redirect(...).WithErrors(...).WithInput()`)
  leaves the errors and the old input in the session. The vuka page it
  lands on shows them once, as after a failed event: the error summary and
  each message beside its control (`name="title"`), and the old input in the
  controls that carry no value of their own (a plain
  `<form method="post" action={route("x")}>` with named controls gets them as
  a form with a submit binding does, and stays the browser's to submit): text inputs, checkboxes and
  radios (checked when their value was sent), empty textareas. Passwords and
  files are never filled, a `<select>` isn't filled yet, and a control
  with a `value=` of its own keeps it. The page's next submit replaces them.
  Errors for a field the page has no control for show in the summary of
  the first form. The default error bag is read, or every bag when the
  default has none.

```text
type Profile struct {
    vuka.Component
    Form vuka.Form[SaveForm] // SaveForm has a Rules() method: the framework checks it
}

func (p *Profile) Save(ctx context.Context, f SaveForm) error {
    return nil // f passed the rules
}
```

## Auth

You sign users in with the framework's own auth; vuka only reads the
result. What pages see is decided by:

- **`Map`**, which takes your user record and returns its vuka identity:
  the ID and permissions that gates and guards match, and the name that
  `{ctx.user.name}` renders. The whole record also travels with the
  identity, so `{ctx.user.email}` renders your user's own fields.

`Config.Users`, which loaded a user by ID for the engine's own checks,
isn't needed: the identity is read from each request. It stays accepted.

```go
var VukaWithUsers = vukalaravel.New[User](vukalaravel.Config[User]{
    Map: func(u *User) vukalaravel.Identity {
        return vukalaravel.Identity{ID: strconv.Itoa(u.ID), Name: u.Name}
    },
})
```

To restrict a page, use guards: `vuka.Guards("auth")` on the page, with
`vuka.GuardFunc` passed in `Config.Options` to define the rule. See
[Your auth, vuka's pages](/guide/embedding#your-auth-vuka-s-pages).

## Development

The package follows the app's debug setting (`APP_DEBUG`). In debug mode:

- saving a `.vuka.html` file recompiles it in process, and open pages
  reconnect;
- a save that doesn't compile keeps the last good build serving, and the
  broken page shows the compiler's `file:line` error.

With islands, run Vite's dev server beside the app (`vite dev`, with the
islands plugin in its config) so a saved component updates on open pages. `laravel vuka:check`
compiles every page without starting the server.

Go edits still restart the app through your usual watcher. Keep the pages
out of that watcher, so a markup save doesn't rebuild the binary:

```toml
# .air.toml
[build]
exclude_dir = ["resources/pages", "storage", "node_modules"]
```

When the watcher stops the app, the package closes open live pages on
SIGINT and SIGTERM, so the restart doesn't wait for long-lived connections.
This needs vuka v2.28.2 or later; earlier versions could leave air without
a running server.

To fail at boot rather than on the first request when a page doesn't
compile, call `Vuka.Ready(ctx)` from `main` after the app is built.

### The toolbar's SQL and Logs panels

Under `vuka.Dev()` every host call is a span on the toolbar's Timeline. To
fill the SQL and Logs panels from Laravel too, wrap the options once:

```text
laravel.Run(vukalaravel.Observe(laravel.Options{
	Routes: laravel.Routes{Web: routes.Web},
}))
```

Each query is a row of the request's SQL panel, and the application's log
records are rows of its Logs panel; a click on a live page records its own.
A `QueryListener` or `LogHandler` you set still runs.

## Editor support

With `vuka lsp` as your editor's language server (see
[Editors](/tools/editors)), a page in `resources/pages` is paired with its
struct as the package pairs them: completion of the struct's fields and
methods and of `ctx.user`, hover, go-to-definition into the Go, and the
same errors `laravel vuka:check` reports, as you type.

## Commands

The package adds six commands to your app's CLI, so you run them with
`laravel` like the framework's own (`laravel list` shows them):

| Command | What it does |
|---|---|
| `laravel vuka:check` | compiles every page and prints each error with its `file:line`; exits with status 1 when a page doesn't compile, so it fits a CI step |
| `laravel vuka:islands` | builds the islands with your own Vite and a separate `vite.islands.config.mjs`; `--watch` rebuilds on save, `--config` names another file. Not needed when the app's own config uses the plugin |
| `laravel vuka:routes` | writes the typed `resources/js/routes.ts` of the app's named routes; `--out` names another file |
| `laravel vuka:build` | the step before `go build`: builds the islands when there is a separate config, writes the typed routes when `resources/js` exists, then runs the check |
| `laravel vuka:install` | writes `resources/pages.go` (the embedded pages, see [One binary](#one-binary)), adds `@source '../pages'` to your Tailwind 4 stylesheet, writes the islands' Vite plugin to `vite/vuka-islands.mjs` (with its `.d.mts` types, so `vue-tsc` checks `vite.config.ts`) and adds it to the app's `vite.config`; `--separate` writes a starter `vite.islands.config.mjs` instead. It never overwrites `pages.go`, and leaves the other files alone unless you pass `--force`, which refreshes the plugin and its types too |

The commands run in the app's base path. `vuka:islands` uses the Vite in
`node_modules/.bin` when it is installed (or Vite+'s `vp`), and otherwise
runs it through the package manager your lockfile names (pnpm, yarn or
bun), else `npx`. Only `manifest.json` and the `i/` chunks land in the
output directory; a rebuild empties it first.
An app command with the same name replaces the package's.

## Islands: your own Vue or React components

Pages can place the components your app already has, including the ones
its Inertia pages use: `<Chart points={sales} client:load />`, with one
island per file under `resources/js/islands`, named by the file. A `.vue`
file is a Vue island, `.tsx` and `.jsx` are React, and a `.ts` or `.js`
file that exports `mount(el, props)` brings its own. A page's props reach
the component, and when the page's state changes they update it in place.
A Vue app carries no React for this.

Add the package's plugin to the app's **own** `vite.config.ts`.
`laravel vuka:install` writes `vite/vuka-islands.mjs` and adds the two
lines for you (it leaves a config it can't read alone and tells you what
to add):

```js
import vukaIslands from './vite/vuka-islands.mjs' // written by vuka:install

export default defineConfig({
  plugins: [vue(), vukaIslands()],
})
```

- `vite dev` (or `vp dev`) serves the islands with hot reload. It writes
  their manifest, which names the dev server's URLs, to
  `storage/vuka-islands/manifest.json`, with the server's pid and origin,
  and removes it when it stops. An app in debug mode that finds the file
  when it starts uses it while that server is alive (its pid runs and its
  origin answers), so start Vite first; a file a killed server left is
  ignored and the embedded islands serve. Editing a `.vue` file updates the island on the open page,
  with no reload.
- `vite build` builds the islands too, into `<outDir>/vuka`, with their
  own small build, so nothing the engine serves depends on the app's
  bundle. Extra plugins for that build (Tailwind, say) go in
  `vukaIslands({ plugins: [...] })`. Embed the app's build and hand the
  islands to the package:

```go
//go:embed all:build
var builtFS stdembed.FS // in package public: public/build, the build's outDir

func builtIslands() fs.FS {
    sub, err := fs.Sub(builtFS, "build/vuka")
    if err != nil {
        panic(err)
    }
    return sub
}

var VukaWithIslands = vukalaravel.New[User](vukalaravel.Config[User]{
    IslandsFS:     builtIslands(),         // <outDir>/vuka
    IslandSources: "resources/js/islands", // props checked against the components' types
})
```

`Islands` names a directory of built islands instead, for an app that
doesn't embed them. `IslandsHot` moves the dev manifest's directory when
the plugin's `hot` option does.

Once the app's own config has the plugin, a `vite.islands.config.mjs` an
earlier install wrote is obsolete: `vuka:islands` and `vuka:build` ignore
it, `vuka:install` says so, and `vuka:install --force` removes it when it is
still the starter (an edited one is only reported).

A separate build stays available for an app that wants one: `laravel
vuka:install --separate` writes `vite.islands.config.mjs` (with the Vue or
React plugin, whichever `package.json` names), `laravel vuka:islands`
builds it (`--watch` in development), and `Islands` names its `out`:

```js
// vite.islands.config.mjs
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import vukaIslands from './vite/vuka-islands.mjs'
export default defineConfig({ plugins: [vue(), vukaIslands({
  dir: 'resources/js/islands',
  out: 'storage/vuka-islands',
})] })
```

Run `laravel vuka:islands` to build them. In development, run
`laravel vuka:islands --watch` beside the app: a rebuilt island remounts
on open pages. Then point the package at the build:

```go
var VukaWithIslands = vukalaravel.New[User](vukalaravel.Config[User]{
    Islands:       "storage/vuka-islands", // the built manifest.json + chunks
    IslandSources: "resources/js/islands", // props checked against the components' types
})
```

## Realtime: the app's broadcasts

A page that calls `Subscribe` with a channel's name listens on the app's own
broadcasting, the channel an Echo tab listens on. One `event.Dispatch` or
`broadcast.Send` then updates Vue tabs and vuka pages alike, and every
replica gets it, because each listens to the same Reverb server: there is no
separate vuka relay to configure.

```go
type OrderPage struct {
    vuka.Component
    ID     vuka.URL[int]
    Status string
}

func (p *OrderPage) Mount(ctx context.Context) error {
    p.Subscribe(fmt.Sprintf("private-orders.%d", p.ID.Get()))
    return nil
}

func (p *OrderPage) Info(ctx context.Context, msg vuka.Message) error {
    var shipped struct{ Status string }
    if msg.Event == "OrderShipped" && msg.Decode(&shipped) == nil {
        p.Status = shipped.Status
    }
    return nil
}
```

The topic is the channel's name as Echo sends it over the wire: `deploys` is
public, `private-orders.7` is private. A private channel is authorised by
the callbacks the app registers in `Routes.Channels` (or a package's), for
the visitor whose page asks, exactly as `POST /broadcasting/auth` would; a
refused subscription fails the page's mount or event with a 500 instead of
listening. The page's `Info` gets the broadcast: `msg.Event` is the event's
name and `msg.Data` its payload, the event's JSON. Broadcasts the app makes
from a page's event go out with `broadcast.Send(ctx, …)`, as anywhere.

This needs `BROADCAST_CONNECTION=reverb` with the app's `REVERB_*`
settings (locally, `laravel reverb:start`). Under `log` or `discard` a
private channel is refused, as it is for a browser, and a public one only
hears what the program publishes itself with `App().Publish`. Presence
channels aren't supported by pages yet.
## Testing pages

`vukatest` drives a page inside `laraveltest`, as a visitor does. The page
loads through the app's router, and each click or submit is a request
through it too (a POST on the page's own route), so the route's middleware,
CSRF, policies and validation run in the test exactly as in production. The
page's patch comes down its event stream, as in a browser; assertions wait
for it.

```go
import (
    "testing"

    "github.com/vuka-lang/vuka/embed/laravel/v2/vukatest"
    "go.laravel.com/laraveltest"
)

func TestCounter(t *testing.T, app *laraveltest.Client, user *User) {
    p := vukatest.Visit(t, app, "/counter", vukatest.As(user))
    p.Click("+1")
    p.AssertSee("1")
    p.Submit("form", vukatest.Fields{"title": ""}).AssertError("title", "The title field is required.")
}
```

`Visit(t, app, path, opts...)` takes `As(user)` (laraveltest's `ActingAs`) and
`WithHeader`. `Click(label)` finds a button or link by its text, its
`aria-label` or its value; `Submit(selector, vukatest.Fields{...})` submits a
form (`form`, `#id`, `.class`) with the controls' rendered values under the
fields you give. `AssertSee`, `AssertError(field, message)` and `AssertFailed`
(an event's refusal or its handler's error) wait for the page;
`AssertDontSee`, `AssertStatus` and `Failure` read it now. Mount the page
where POSTs reach it (a route pattern with no method). Layout, CSS and
scripts are not run: use a browser test for those.

### Over the wire

`vukatest.Open(t, app, path)` is the same package's other way in: the app
(`laravel.New` returns an `http.Handler`) is served on a real server, and the
page is driven over its WebSocket as a browser does (viewtest's `Open`, with
`Click`, `Fill`, `Submit` and the retrying `Expect`). `Browse` does it in
headless Chrome and `Mount` drives a page's struct form. Use `Visit` for the
app's middleware, session and policies request by request, and `Open` when
the page's live behaviour is the test.

```text
app, _ := laravel.New(options)
p := vukatest.Open(t, app, "/counter")
p.Click("+1")
p.Expect("p").Text("count 1")
```

## One binary

For production, embed the markup, the islands build and your `public/`
files in the binary. Before `go build`, run your frontend's own `vite
build` and `laravel vuka:build`. The second builds the islands and checks
that every page compiles, so the embedded files are current and a broken
page fails the build instead of the first request.

`laravel vuka:install` writes `resources/pages.go` for the markup: a file
with `//go:embed all:pages` and an exported `Pages` filesystem, in the
package your `resources` directory already has. If `resources/resources.go`
exists, it is left alone and `pages.go` goes beside it. An existing
`pages.go`, even with `--force`, is never replaced. Give the tree to
`Config.Pages`:

```text
Pages: resources.Pages, // from vuka:install
```

In debug mode the package also serves `resources/pages` (or `Dir`) from disk
while it exists, and reloads a page on its save, so the embedded copy never
hides an edit. Production serves the embedded tree.

An app that runs in production without `Pages` and without a pages
directory on disk fails at boot, with a message that names this fix,
rather than on the first request of each page. The check is off when
`APP_DEBUG` is on. (`laravel vuka:install` itself is exempt, since it is
what creates the tree.)

To keep hot reload in your checkout, also pass `vuka.Dir`. With both
set, the directory on disk is used whenever it exists; a deployed binary
has no `resources/pages` folder, so it serves the embedded copy. The
sample below declares the embeds inline, with the islands:

```go
import stdembed "embed" // the standard library's, beside vuka's embed package

//go:embed all:pages
var pagesFS stdembed.FS // in package resources: resources/pages

//go:embed all:vuka-islands
var islandsFS stdembed.FS // in package storage: storage/vuka-islands

func mustSub(f fs.FS, dir string) fs.FS {
    sub, err := fs.Sub(f, dir)
    if err != nil {
        panic(err)
    }
    return sub
}

var VukaOneBinary = vukalaravel.New[User](vukalaravel.Config[User]{
    Pages: mustSub(pagesFS, "pages"),
    Options: []vuka.Option{
        vuka.Dir("resources/pages"),                        // preferred while it exists on disk
        vuka.IslandsFS(mustSub(islandsFS, "vuka-islands")), // v2.28.2 and later
    },
})
```

`//go:embed` can't reach outside its own package's directory. Put each
directive in a small Go file inside the directory it embeds:
`resources/pages.go`, and a `storage` package for the islands. The sample
above declares them side by side for brevity.

### Tailwind

Tailwind 4 reads the class names in the files it can see, and the pages
aren't among them. `laravel vuka:install` finds the first stylesheet in
`resources/css` that imports `tailwindcss` and adds the pages to its
sources, once, with the path relative to that file:

```css
@import 'tailwindcss';

@source '../pages';
```

### Inertia links

While an app has both Inertia pages and vuka pages, an Inertia link to a
vuka page can't be answered with a page component. A request to a vuka
page (`Page` or `Render`) that carries `X-Inertia: true` gets `409` and an
`X-Inertia-Location` header with the page's absolute URL, which makes the
Inertia client load it as a full page visit. The scheme follows the
framework's trusted-proxy setting. Nothing here imports an Inertia package.

Your app's other static files, such as the frontend build and the
favicon, stay yours to serve. Serving them from another `go:embed` makes
the binary self-contained even for routes that aren't vuka pages:

```go
import stdembed "embed"

//go:embed all:build
var publicFS stdembed.FS // in package public: public/build

func PublicAssets() http.Handler {
    files := http.FileServerFS(publicFS)
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if strings.HasPrefix(r.URL.Path, "/build/") { // hashed build output
            w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
        }
        files.ServeHTTP(w, r)
    })
}

func StaticRoutes(route *routing.Router, cfg *config.Config) {
    route.Handle("/build/", PublicAssets())
}
```

## Configuration reference

| `Config` field | Default | What it does |
|---|---|---|
| `Map` | none (visitors are anonymous) | your user → vuka identity (ID, name, permissions) |
| `Services` | none | the service container that pages' pointer and interface fields resolve from; `ServicesOf[*S]()` |
| `Users` | in-memory cache of users seen on requests | loads a user by ID when the engine needs to recheck a visitor |
| `Pages` | unset | the markup tree as an `fs.FS`: `resources.Pages` from `vuka:install`; production needs it unless the directory exists on disk; in debug the directory on disk is preferred while it exists |
| `Dir` | `resources/pages`, else `pages` | the markup directory used when `Pages` is unset (in debug, also beside `Pages`); outside debug it must exist |
| `Islands` | none | the islands build directory (`manifest.json` + chunks) |
| `IslandsFS` | none | the same layout as an `fs.FS`, for a `go:embed` of the build |
| `IslandsHot` | `storage/vuka-islands` | where a running Vite dev server writes its islands' manifest; in debug the app follows it while the dev server that wrote it is alive |
| `IslandSources` | none | the island component sources, for compile-time checks |
| `RootView` | none (`Handler`: `app`) | the root view the pages given to `Page` render in; `Handler` always renders in one |
| `Presenter` | none | answers `Handler`'s and `Routes`' pages in the app's own protocol; unset, a request that went through `inertia.Middleware` gets Inertia pages (`vukalaravel.InertiaPresenter{}` tunes them: `Layout`, `NoServerRender`) |
| `NoInertia` | `false` | turns the Inertia detection off (`Presenter` still applies) |
| `Components` | found beside the markup | override: the structs behind `components/` templates: typed props, and live components (see [Components](/guide/embedding#components)) |
| `Options` | none | further `vuka` options, applied after the package's own (`vuka.IslandsFS`, `vuka.GuardFunc`, …) |

A runnable app lives in
[`embed/laravel/example`](https://github.com/vuka-lang/vuka/tree/main/embed/laravel/example).
