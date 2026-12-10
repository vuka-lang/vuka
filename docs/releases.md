# Releases

From v0.50.0, vuka, ui, web and the `vuka` command (from v1.0.0 `vukavet`
too, and from v2.16.0 the orm) are released together under one version: a
release is a **set**, and `vuka v2.16.0` means all of them at v2.16.0. The
set keeps [the compatibility promise](/project/compatibility), which from
v2.0.0 covers the `/v2` modules. An app requires vuka, ui and web — and,
when it uses the orm, the orm — at the same version; `vuka version` shows
the set and warns when an app's go.mod mixes sets, and `vuka
upgrade` moves an app from one set to another, running the `vuka fix`
rewrites in between. Patch releases come weekly, security fixes at once,
features in minor releases with upgrade notes. See
[Versions and compatibility](/project/versions).

```sh
go install github.com/vuka-lang/vuka/cmd/vuka/v2@latest
vuka upgrade
```

Releases before v0.50.0 were tagged module by module; their headings name each
module's version, and each states the **runtime** its generated code needs —
the `github.com/vuka-lang/vuka` package your module requires.

## v2.29.0 — unreleased

### Embedding

- **A page with nothing live on it is a document.** As in full vuka, where a
  shape without `ui.Live` is no live page, an embedded page whose markup holds
  no event, browser command, binding, kit component, island, form, upload or
  deferred section, no live component, and whose struct has no `Update`, `Info`
  or `OnChange`, no stream or bound field and no deferred fields, is sent as
  plain HTML: no socket, no runtime script, no token, no instance ids. **Pages
  that were already fully static change behaviour**: they no longer load
  `live.js`, so a script of yours that reads `__vk` or `data-vk-id` on such a
  page stops finding them. `vuka.Live()` on the page keeps it live, `vuka.NotLive()`
  asserts it is a document (the build says what makes it live when it isn't), and
  `laravel vuka:check` lists each page as live, with why, or as a document.
- **The embed package is named `vuka`.** `github.com/vuka-lang/vuka/embed/v2`
  (and `embed/laravel/v2`, `vukatest`, the example) keeps its import path, but
  its package clause is now `vuka`, so a file that embeds files with
  `//go:embed` no longer needs an alias to hold the standard library's `embed`
  beside it. A page embeds `vuka.Component` (was `embed.Page`), and a
  URL-bound field is `vuka.URL[T]` (was `embed.Url[T]`); `vuka.Page` and
  `vuka.Url` stay as aliases, so nothing else changes.

  **Upgrading.** Run `vuka fix embed-package` in the module: it writes
  `embed.Page` as `vuka.Component` and `embed.Url` as `vuka.URL`, drops the
  `embed` alias the import carried, and where a file can't take the name
  `vuka` (it declares one) keeps an alias and says so. Or leave the code and
  alias the import: `import embed "github.com/vuka-lang/vuka/embed/v2"`.
  The editor reads both spellings. See [Embedding in a Go
  App](/guide/embedding#upgrading).

- **Typed components.** `vuka.Components(&PageHeader{}, …)` (and
  `vukalaravel.Config.Components`) pairs a struct embedding `vuka.Component`
  with the template `components/page-header.vuka.html` of its name: the
  struct's exported fields are the component's props, with their Go types.
  A tag names a prop in any case (`noBack` is `NoBack`), leaves out what it
  doesn't pass as the type's zero value, and the compiler refuses a bool
  given a string, a misspelt prop (naming the field meant) and a template
  that reads a field the struct lacks. A component with no struct keeps the
  props its template reads. The markup's location decides what a struct is:
  one that pairs with a page file and a component file is an error naming
  both.

- **Live components.** A component struct with an unexported field of its own,
  an event method, `Mount` — or an injected service — is live: each placement
  is an instance, identified by its tag's `key` (else its place), with its own
  state on the server. As in full vuka, exported fields are the component's
  props and unexported fields are its own state (`count int`, read as
  `{count}` in the markup, started from `default:"3"` or the zero value). Its
  events run on that instance and patch only its part of the page, as
  requests through the page's route and its middleware; the page rendering
  again with the same props leaves its state, changed props run `Update`; it
  subscribes to broadcasts as a page does. `vuka.State[T]` is browser state,
  as in full vuka and the Python SDK, and a struct that declares one is
  refused at build until browser state lands; `vuka fix embed-state` writes a
  component that declared its own state in `vuka.State` fields as unexported
  fields. See [Embedding in a Go App](/guide/embedding#live-components).

- **Shared components.** A component embedding `vuka.SharedLive` is rendered
  once for every page that shows it, as full vuka's `ui.SharedLive`: one
  instance per engine, one `Info` call and one frame per broadcast, sent with
  `vuka.Broadcast[*T](ctx, msg)` from anywhere in the program. See
  [Shared components](/guide/embedding#shared-components).
- **Broadcast keys.** `` vuka.Component `key:""` `` (or `` `key:"Room"` ``)
  shares a broadcast's render and its `Info` call among the sessions on the
  same URL (and the same `Room`), as `ui.Live{Key: …}` does. See
  [One render per group of viewers](/guide/embedding#one-render-per-group-of-viewers).
- **Presence.** `Track(topic, key, meta)` and `Untrack(topic)` make a page or
  a live component a member of a topic; a `` vuka.Presence[M] `topic:"{Room}"` ``
  field lists the members (typed, a meta for each page under a key), every
  page showing it renders again on each change, and a page subscribed to the
  topic is told in `Info` (`msg.Presence`, joins and leaves). Its frames are
  full vuka's (an app service, a broadcast and `Unmount`) byte for byte; in
  ui, an embedded live component may hold a presence field, and a topic's
  list is built once per change. See [Presence](/guide/embedding#presence).
- **`RefreshContext`.** An event, `Info` or `Update` calling
  `p.RefreshContext("me")` has the template variable's function run again,
  as full vuka's `web.RefreshVars`: the page and its live components show the
  new value in the reply. In web, an in-process host's context call no
  longer goes through JSON, and an in-process call carries no connection
  note, which cuts allocations on every embedded event.
- **Computed methods.** An exported method that returns a value on a page or
  component struct is callable from its markup, `{Crumbs()}`,
  `if IsActive("/users")`; it runs on the struct its state makes, a props-only
  component stays stateless, and the arguments and result are type-checked
  and must be data, as calls of imported packages are.
- **An embed page may call any Go package from markup.** A `<script lang="go">` of imports alone — no
  `package`, no declarations — and `{strings.ToUpper(Title)}`,
  `{money.New(Fee).Format("TZS")}`: functions, constants, variables, conversions and the
  methods and fields of what a call returns. Calls are type-checked as Go (E0398), their
  arguments and results must be data (E0399), and a package clause, a declaration, a dot or
  blank import and a missing import are E0395–E0397 and E0400. `vuka generate imports` writes
  the registry the engine runs them through, `vuka_imports_gen.go` in the package that calls
  `vuka.New`; vuka's go commands overlay it. Under `vuka.Dev()` a new import writes it and
  the program's watcher rebuilds, with a notice on open pages; `laravel vuka:check` fails on a
  stale one. The editor completes, hovers, jumps, helps with signatures, organizes imports and
  fixes. See [Calling Go packages from markup](/guide/embedding#calling-go-packages-from-markup).

### Live

- **`ui.SharedLive` and `ui.Broadcast` are kept**, no longer experimental or
  deprecated: a component whose output is the same for every viewer renders
  once and its frame goes to every page as one slice. Hosts get the same: a
  manifest component with `"shared": true` (cap `shared`) is one instance per
  engine, and `publish` with `"shared"` sends it a broadcast, one `info` call
  however many pages show it (docs/design/host-engine.md, "Shared
  components").

## v2.28.4 — 2026-12-06

A patch release of the whole set. An app using `embed/laravel` moves to it
with `go get github.com/vuka-lang/vuka/embed/laravel/v2@v2.28.4`, then
`laravel vuka:install --force` to refresh its copy of the islands Vite
plugin; nothing else changes.

### Embedding

- **Islands build with no islands yet.** An app that had run
  `vuka:install` but had no islands — the islands directory missing or
  empty — failed `vuka:islands` and `vuka:build`: the plugin gave Vite an
  empty input, which both Rollup and Rolldown reject. The build now writes
  an empty manifest (`{"islands": {}}`) and no chunks, and `--watch` picks
  up islands as they are added or removed, including the islands directory
  being created. A build with islands writes the same output as before.
  See [Laravel-Style Go Apps](/guide/laravel).

## v2.28.3 — 2026-12-06

A patch release of the whole set; nothing to change in an app.

### Fixes

- **Host apps build through the `go` shim.** An app that uses vuka only
  through `embed` keeps its pages' markup in a directory of its own —
  `.vuka.html` files and nothing else, their structs in ordinary Go in
  another package — and the engine compiles that markup at run time. The
  package loader took such a directory for a Vuka package, so `go build`
  and `go vet` through the shim, `vuka build`, `vuka vet` and `vuka lsp`
  stopped on every page with [E0152](/errors/E0152) — and, before
  v2.28.2, the same path could reach the loader's stack overflow that
  release fixed. A directory with no `.go`, `.vuka` or `.templ` file whose
  templates declare no Go is no longer a package. A directory with Go of
  its own, or a template that declares Go, still is, so a template there
  without its struct still reports E0152.

### Embedding

- **Console commands for Laravel-style apps.** `embed/laravel` registers
  four commands on the host app's CLI (an app command of the same name
  replaces one):
  - `vuka:check` compiles every page the app's routes register and prints
    each compile error with its `file:line`, exiting with status 1 on
    failure, for CI. It compiles on an engine of its own with debug mode
    off, so a broken page fails it even when the app runs with
    `APP_DEBUG`.
  - `vuka:islands [--watch] [--config file]` runs the app's own Vite with
    `vite.islands.config.mjs`: `node_modules/.bin/vite`, else Vite+'s
    `vp`, else the lockfile's package manager, else `npx`. Without the
    config it says so and does nothing.
  - `vuka:build` builds the islands (when configured), then runs the
    check — the step before `go build`.
  - `vuka:install [--force]` writes the islands Vite plugin and a starter
    `vite.islands.config.mjs`, leaving existing files alone without
    `--force`.

  The islands plugin no longer copies the app's `public/` files into the
  islands output. See [Laravel-Style Go Apps](/guide/laravel).

### Pages in Other Languages

- **Python 0.2.3** carries this set's engine and compiler, and its `vuka`
  command now works as a drop-in gopls: it passes the bundled binary the
  name it was run under, so a link named `gopls` to it serves Go files
  instead of printing vuka's usage.

### Editors

- **VS Code extension 0.14.1** links its gopls to the Go-built `vuka`
  binary, never to a script. With the Python package's `vuka` command
  first on PATH, the link named that script and the Go extension's gopls
  exited at once with vuka's usage. The extension now takes the first
  `vuka` on PATH that is a binary, then the Go bin directories, then the
  binary the Python package bundles, and remakes a link that names a
  script or a missing file when it starts. It is also the first
  release carrying the completion of `ctx` and the app's context
  processors in Python pages' markup, described under v2.28.0.

## v2.28.2 — 2026-12-06

A patch release of the whole set; nothing to change in an app.

### Fixes

- **Generic dependencies no longer crash the toolchain.** A dependency
  whose generic method instantiates its own type with its own type
  parameter (`Map[U]` returning `*Paginator[U]`) sent the package loader
  into unbounded recursion, crashing `vuka build`, `run`, `test` and `vet`
  in any module that imported it. The loader now expands an instantiated
  type through its origin and type arguments, a finite set, and still
  prepares each instance before the compiler's concurrent checks read it.
- **Embedded apps stop at once.** `embed/laravel` closes the engine when
  the process is told to stop (SIGINT, SIGTERM): live pages unmount and
  their streams end, so the framework's graceful shutdown drains
  immediately instead of waiting out its timeout on a page pinned to the
  event-stream transport — and a dev loop restarting the binary no longer
  races the old process for the port.
- **`vuka lsp` and host apps.** In a project whose pages are served by the
  engine for another language, the language server now checks each
  template the way the host build compiles it — layouts, the head,
  components and pages — instead of reporting every file as markup with no
  Go struct ([E0152](/errors/E0152)).
- **The engine's requirements are released ones.** web requires ui
  v2.28.2, the release carrying engine-run writes, so `go install
  github.com/vuka-lang/web/v2/cmd/vuka-engine@v2.28.2` builds from a clean
  module cache.
- **`vuka upgrade -self` and command-only patches.** A patch released for
  the `vuka` command alone (like v2.28.1) is now what bare `-self` installs,
  and the engine installed beside it is the one from the command's set
  rather than a version the engine was never tagged at.

### Embedding

- **One binary, islands included.** `embed.IslandsFS(fsys)` serves a built
  islands directory from an `fs.FS`, so a `go:embed` of the build output
  ships the islands inside the binary. `embed.Dir(path)` beside
  `embed.Pages(fsys)` is one wiring for development and production: the
  directory serves (and `Dev()` watches it) while it exists, and the
  embedded copy serves where it doesn't. See
  [Embedding in a Go App](/guide/embedding) and the new
  [Laravel-Style Go Apps](/guide/laravel) guide.

### Pages in Other Languages

- **Engine-run writes.** A component may declare mutations — SQL with
  parameters bound from the event's arguments, a submitted form, a URL
  field, the visitor or the configuration — and the engine runs them
  itself: the write and the reads it names rerun in one transaction, the
  host process is never called, and the event's render shows the new rows.
  The engine executes only statements prepared from the manifest at
  startup. Python: `vuka.exec`.
- **Python 0.2.2** carries this set's engine and compiler, plus
  `vuka.graphql` (an app schema from decorated resolvers) and a `build`
  that builds the app's islands.

## v2.28.0 — 2026-12-05

### Upgrading

- **Host calls run under a timeout.** `[server] call_timeout` bounds every
  call a host app answers — 60 seconds unset, `0` for none — so one hung
  handler can't hold a worker forever. A handler that legitimately runs
  longer raises the key or turns it off. `[server.ratelimit]` is new too;
  both keys are additive, so an app that sets neither changes only by the
  60-second ceiling.
- **A mistyped member read fails the render.** In a host app, `{item.name}`
  on a string item, a member the object doesn't have, or a named member of
  a list fails the render naming the page, line, path and value — the dev
  error page in development, a masked 500 outside it — where the spot used
  to render empty. Null keeps rendering as nothing: absence is the mistake,
  so `if user` presence tests keep working.
- **`key={item}` is legal on scalars.** A host build refused it (E0318);
  it now keys each item by its own value, as a Go build always did.

### Embedding

`.vuka.html` live pages now embed in any Go program — your app keeps its
own router, middleware and auth, and a folder of live pages serves from in
process: the engine linked as a library, the markup compiled at startup,
a page written as a plain Go struct. No vuka project layout, no vuka CLI
at build or run time, no child process — one Go binary
([Embedding in a Go App](/guide/embedding)).

```golang
app, err := embed.New(embed.Dir("pages"), embed.Provide(orderStore), embed.Dev())

mux.Handle("/counter", app.Page(&Counter{}))
mux.Handle("GET /orders/{id}", app.Page(&Orders{}, embed.Route("/orders/{id}")))
mux.Handle("/_vuka/", app.Runtime())   // once: the live socket, scripts, uploads
```

- **`github.com/vuka-lang/vuka/embed/v2`** is the module: exported fields
  are state, exported methods are events, `Mount`/`Update`/`Info` by
  convention, provided services injected; the compiler checks the markup's
  reads against the struct's fields at startup, each a located error. The
  program's own middleware authenticates and pages read it as `ctx.user`
  (`embed.Identity`). With `embed.Dev()` a markup save recompiles in
  process — open pages reconnect and remount, a save that doesn't compile
  keeps the last good build serving with the diagnostic on the broken
  page's routes.
- **`github.com/vuka-lang/vuka/embed/laravel/v2`** installs the pages as a
  package of a Laravel-style Go framework: added once in
  `Options.Packages`, it boots the engine with the app's configuration,
  registers the runtime routes, and bridges the framework's session auth
  and service container to `ctx.user` and the pages' injected fields — no
  `embed.Provide` anywhere, and the app's context values work inside live
  events as in an ordinary handler.
- **`github.com/vuka-lang/web/v2/engine`** is the layer under both: the
  host engine as a public package, built in process from a manifest and a
  host and handing back an `http.Handler` — what a host SDK embeds when a
  child process won't do. The conformance corpus runs against it in both
  direct-call and framed modes.

### Pages in Other Languages

- **Rate limits.** `[server.ratelimit]` (and per-route or per-prefix
  limits; Python: `vuka.Limit`) are enforced in the engine: a request over
  the limit is refused with 429 and Retry-After before the app's process
  hears of it. Keyed by the signed-in user, else the client address; on a
  shared store every replica counts against one budget. A route's limit
  can count live events too.
- **Background jobs.** An engine-held queue over the `[server] store` —
  Python: `@vuka.job`, `enqueue`, progress, `vuka.jobs` — with retries and
  backoff, per-attempt timeouts, unique windows, delays, cross-replica
  cancel, and a graceful shutdown that requeues what was still running
  with the attempt unspent. On the redis or db store, enqueued jobs
  survive a restart and any replica may claim them.
- **Serving on Windows.** Where the host's runtime offers no unix sockets
  (CPython on Windows), the host listens on loopback TCP and the engine
  authenticates each connection with a fresh per-run token, so
  `vuka.run()` now serves on Windows. The framing and every method are
  unchanged; unix-socket hosts see no change.
- **The stuck-process watchdog.** Past a call's deadline the engine pings
  the connection the call went over: a host that still reads frames is
  busy, not stuck; one that can't read at all is closed and redialed, the
  failed call never retried. The health endpoint shows the same ping.
- **Loud errors in development.** A failing context processor fails the
  page's render in development with the host's located message — the spot
  used to render empty with only a console line; production keeps the
  empty value. Render errors now name the template's file and line, and
  mistakes the SDK catches while serving render as one located line,
  without the SDK's own traceback.
- **Python 0.2.0.** The Python package's next release, 0.2.0, carries this
  set's engine and compiler and the features above, plus Tortoise ORM as
  the default ORM over `[db]`, dependency injection in endpoints and
  guards, and `pip install vuka` putting the `vuka` and `vuka-engine`
  commands on `PATH`.

### Templates

- **A loop item may key by itself.** For a list of strings or numbers,
  `key={item}` keys each row by its own value — the item is its own
  identity, so a reorder moves rows instead of rewriting them. A record
  should keep keying by a field; a stream row still names the stream's
  key member ([E0318](/errors/E0318)).

### Commands

- **`vuka new --lang=python`** scaffolds `--auth`'s `safe_next` on the
  SDK's own redirect rules, with tests for another site's sign-in and
  sign-out, and the scaffold's README points at Tortoise ORM, the
  default.

### Editors

- **`ctx` or a template variable?** A host build's diagnostics now tell
  them apart: `{ctx.site.title}` where `site` is a template variable says
  so and suggests `site.title`; a bare `user` or `can(…)` points at the
  engine's built-in `ctx.user` and `ctx.can("…")`. VS Code completes the
  app's context processors in markup, and a processor's fields after its
  name.

## v2.27.0 — 2026-12-04

### Upgrading

- **An element's class attributes merge.** `class="w-12" class={headCell}`
  renders one `class` holding both, in written order; it used to render two
  attributes, of which the browser kept the first. A page that wrote a
  second `class` and relied on it being dropped now gets its classes too:
  remove it.
- **`vuka version` checks the engine.** It reports the `vuka-engine` it
  finds and warns when it isn't from the command's set; `vuka upgrade
  -self` installs the matching engine beside the command
  ([Upgrading an App](/tools/cli#upgrade)). Apps that don't use the engine
  can ignore the line.

### Pages in Other Languages

A page's state and handlers can now live in another language — Python
first — while the vuka engine serves it. The engine, `vuka-engine` (from
`github.com/vuka-lang/web/v2/cmd/vuka-engine`), renders the page from the
template the compiler emits, keeps the live sockets and the sessions'
state, diffs and fans out broadcasts, and calls the app's process only for
what only the app can answer: `mount`, an event, a broadcast message. The
Python package lives in [vuka-lang/python](https://github.com/vuka-lang/python);
its first release, 0.1.0, bundles this release's engine and compiler. The
design, the protocol and the parity rules are in the vuka repository's
`docs/design/host-engine.md` and `docs/design/host-parity.md`.

- **Pages.** Live pages with URL-bound state, update on a URL patch,
  broadcasts with shared renders, layouts and guards, template components
  with children, endpoints beside the pages, page titles, crumbs and the
  document head, flash messages and error pages, pushes from handlers.
- **The template language.** Expressions in holes and conditions,
  conditional attributes, class toggles and class lists, style variables,
  raw HTML, JS command chains and browser signals, element reads and
  `bind:value`, `<ui.Await>` and `<ui.Suspense>`, islands, the ui kit and
  vendored components, `route()` links and the `ctx` built-in
  (`{ctx.user.name}`, `if ctx.user`, `ctx.can("perm")`) — each checked at
  compile time, with a diagnostic for what a host build can't compile
  ([E0317](/errors/E0317)–[E0319](/errors/E0319),
  [E0365](/errors/E0365)–[E0369](/errors/E0369),
  [E0376](/errors/E0376)–[E0389](/errors/E0389),
  [E0393](/errors/E0393), [E0394](/errors/E0394)).
- **Forms and data.** Forms the engine keeps, renders with the kit and
  validates, with choices from the app; field errors from handlers; upload
  fields; deferred loading; streams and presence.
- **Sessions and users.** The visitor's session, users and sign-in, gates,
  a login throttle; token-only API prefixes with bearer tokens or JWTs, and
  CORS.
- **Work without the app's process.** The page cache serves cached page
  loads, joins and endpoint responses with no call to the app; the shared
  cache keeps the app's own values in the engine; engine-run reads fill
  list and detail pages from the database themselves.
- **Running it.** Crons, template variables from the app's context
  processors, the app's `vuka.toml` resolved by the engine, its stylesheet
  built (Tailwind included), its `public/` files served as static files,
  several worker processes scheduled by the engine with each session's
  calls kept in order, and several replicas behind a load balancer
  (`[server] relay`, `live_key`, `replicas`). Production settings —
  `trusted_proxies`, `compression`, `max_body`, response `headers` — live
  in `[server]` too.
- **A conformance suite.** `vuka-lang/ui`'s corpus, played against a host
  by `cmd/vuka-conformance`, checks that a host's SDK renders and behaves
  as a Go page does.

### Commands

- **`vuka new --lang=python`** writes a Python app: a page, a layout, a
  component, `public/`, Tailwind, a test, and with `--db`, `--auth` and
  `--islands` a database with migrations, sign-in pages and an island
  ([A Python App](/tools/cli#new-python)). `vuka add island`, `vuka ui
  init` and `vuka ui add` work in a Python app, and `vuka doctor` checks
  what running it takes.
- **`vuka ir`** prints the template IR a page, layout or component compiles
  to; **`vuka islands`** builds a host project's islands; **`vuka css`**
  builds its stylesheet with the machinery `vuka run` and `vuka build`
  use.
- **`vuka upgrade` in a Python project** upgrades the `vuka` package with
  the project's own tool (uv or pip), never the go command
  ([In a Python project](/tools/cli#upgrade-python)).
- **`vuka fmt`** formats a Python page's block with `ruff format` or
  `black` when one is on `PATH`, and its markup as any page's.

### Templates

- **Class lists.** `class={design.TextareaClass, "resize-none"}` merges its
  values, and works on component tags too, where `class` is a prop.
  `class:"w-12 text-sm"` and a bare `class:w-12` add always-on classes to
  an element's class ([Templates](/ui/templates)).
- **Shared renders.** `ui.Live{Key: Room}` on a live component's embed says
  which sessions see the same thing, and a broadcast reaching them renders
  once for all of them instead of once per session
  ([Sharing One Render Among Sessions](/ui/stateful#broadcast-key),
  [E0313](/errors/E0313)–[E0316](/errors/E0316), [W0315](/errors/W0315)).
  A key that promises the same render for sessions that differ falls back
  to private renders, and `live.Verify` fails the test.

### Apps

- **`web.ErrorPages`** gives the app its own HTML error pages, for a
  handler's or guard's error and for a GET of a path no route serves
  ([Error Pages](/web/deployment#error-pages)).
- **`web.VarFunc`** is a context processor giving one template variable
  from a function, for variables no Go struct declares.

### Faster

- **Live renders.** A per-type placement plan, cheaper URL bookkeeping and
  teleports rendered as trees of their own: a 1,000-row table's event went
  from 2.3ms to 1.4ms, and reopening a modal sends a third less.
- **Broadcasts render once per page state.** With a broadcast key, a
  message to 100 connections takes 1.8ms instead of 26ms in ui's
  benchmarks: 3 renders instead of 300.

### Editors

- **Python pages in VS Code** (extension 0.13.0 and 0.14.0): the block is
  highlighted as Python, with completion, hover, signature help, go to
  definition and diagnostics from the Python extension; the markup's holes
  and event values go to the class's members; Format Document formats the
  block with the installed Python formatter ([Python Pages](/tools/editors#python-pages)).
  Zed highlights the block.

## v2.26.0 — 2026-11-30

### Upgrading

- **The app claims `--config` and `--config-dump`.** web's new `config`
  package takes `--config file`, `--config=file` and `--config-dump` (one
  dash or two) out of `os.Args` before `main` runs. An app with a
  `--config` flag of its own no longer receives it: rename the flag, or
  read the same file through `VUKA_CONFIG`.
- **`main` no longer imports the database.** `vuka new` writes `vuka.toml`
  with a `[db]` table, and vuka links the orm dialect and the migrations
  package into `main`; the scaffold's `main` drops both blank imports.
  Existing apps keep compiling: a hand-written import is redundant beside
  `[db]`, never an error, and an app without the table links nothing new.
  `vuka vet` warns when a main imports a dialect `[db]` doesn't list
  ([W0504](/errors/W0504)).
- **`vuka vet` checks the whole `vuka.toml`.** A table or key the file
  doesn't have, a value of the wrong kind, a key outside a table or a
  duplicate is [E0611](/errors/E0611) at its line, with the nearest name.
  A project that carried a misspelt or unknown key — silently ignored
  until now — sees it reported.
- **`vuka build` embeds `vuka.toml`.** A built binary runs with the file it
  was built from, wherever it runs; a `vuka.toml` beside the binary or an
  environment variable overrides a key ([Configuration](/web/configuration)).

### Configuration

- **One file, six layers.** Each key of `vuka.toml` resolves on its own,
  highest first: its environment variable (`pay.retries` is
  `PAY_RETRIES`), the env files, the `--config` file (or `VUKA_CONFIG`),
  `vuka.toml` beside the binary, the embedded file, and the default the
  code declares. `${VAR}` and `${VAR:-default}` expand at run time in
  every file, so secrets stay out of all of them.
- **`config.Get` and `config.Section`.** `github.com/vuka-lang/web/v2/config`
  reads a key, `config.Get("pay.retries", 3)`, or a whole table into a
  struct over its defaults, `config.Section("pay", PayConfig{Retries: 3})`
  — strict, so a misspelt key fails `Build` with its file, line and the
  nearest field. `app --config-dump` prints every key, its value (secrets
  masked), the layer it came from and where, then exits.
- **`[db]`.** `dialects = ["postgres"]` and `migrations = "migrations"`
  link `github.com/vuka-lang/orm/v2/<dialect>` and the migrations package
  into every main, plus each `modules/<name>/migrations` package. A dialect
  the orm doesn't ship is [E0507](/errors/E0507), a migrations path that
  holds no package [E0508](/errors/E0508).
- **A schema for the editor.** `vuka config schema` prints `vuka.toml`'s
  JSON schema, made from the same declarations the commands read the file
  by; the site serves it at `https://vuka-lang.github.io/vuka.toml.schema.json`.
  `vuka new` names it on the file's first line, `#:schema …`, so Even
  Better TOML (VS Code), Zed and JetBrains complete tables and keys and
  show each key's doc. `vuka fix config-schema` adds the line to an older
  file.

### Templates

- **`vuka:if`.** A condition on one element is written on it:
  `<button vuka:if={admin} onClick={Remove}>remove</button>` is the block
  `if admin { … }`, and the Go is the same bytes. Hover, completion and
  go-to-definition work inside the braces, and `vuka explain` shows the
  block each one lowered to. It is the only `vuka:` attribute: `vuka:else`,
  `vuka:for`, `vuka:click`, `vuka:show`, `vuka:model`, `vuka:text`,
  `vuka:class` and any other are [E0730](/errors/E0730), which names the
  spelling the language has — a block chain, a keyed block loop,
  `onClick={…}`, `ui.JS.Show`, `bind:value`, a hole, `class={ui.Class{…}}`.
  A chain stays a block: there is no `vuka:else`, by design (the rule:
  `docs/rfc/directives.md` in the vuka repository).

### Client components

- **`@ui.Client`.** A `.vuka.html` component marked `@ui.Client` compiles
  twice: the Go render, and a program the browser evaluates again when a
  state or prop a spot reads changes, so it updates without a round trip.
  Conditionals and keyed loops over its inputs are frames, client
  components nest, and markup the HTML parser would rewrite is refused at
  its line ([E0372](/errors/E0372)–[E0374](/errors/E0374)).
- **`@ui.Server` functions.** A function marked `@ui.Server` is called from
  an `on…` attribute or a `<form method="post" action={…}>` as written:
  the inputs travel by parameter name, and the page's middleware and
  guards run ([E0390](/errors/E0390), [E0391](/errors/E0391)).
- **Effects are assignments.** In a client component's `on…` statements, a
  write of a prop — `l.Done = true`, `n++`, `append`, `delete` — before the
  push is its optimistic effect: shown at once, kept until the server's
  reply, replayed over newer props. One that can't be sound is
  [E0392](/errors/E0392).
- **Helpers need no hand-written twin.** `ui.RegisterHelper(F)` derives the
  browser's version of `F` from its Go body when it fits the client
  grammar; one that doesn't is [E0375](/errors/E0375) at the construct.
  The editor hints `@ui.Client` on a component that qualifies, and `vuka
  explain client file.vuka.html` lists what keeps one from qualifying.
- **Components inside frames.** A client component's tag in a keyed row or
  an arm of another's frame compiles: the browser makes the instance when
  the row is new, with the same state ids a server render gives it.

### Routes

- **Named routes.** Every page has a name from its folder, and markup links
  with `route("posts.post", id)`: a name no page has, wrong parameters or a
  query key the page doesn't keep are [E0725](/errors/E0725)–[E0727](/errors/E0727)
  at the link. `vuka routes` shows the names, `vuka mv` moves a folder and
  rewrites every link to it, and the language server renames a route.
- **Page roots in any package (step 1).** A package's `pages/` folder with a
  `_mount.vuka` (`//vuka:mount /admin/orders area=admin`) joins the route
  tree at that path, so a module owns its pages. Two roots serving one
  route are [E0728](/errors/E0728); a marker placing its root nowhere is
  [E0729](/errors/E0729).

### Commands

- **`vuka gen -clean`** removes the generated Go `gen -inplace` wrote, a
  deleted source's twin included, and leaves `build/` alone.
- **`gen -inplace` never writes over your file.** A file at a generated
  file's path without a `// Code generated … DO NOT EDIT.` line fails the
  run, named, and nothing is written. Given packages, it checks every
  route of the module but writes and tidies only those packages (it used
  to report E0711 across the tree and tidy outside them), and it names
  each route folder's Go it removes.
- **`vuka upgrade` shows each step.** Resolving versions, the `go get`,
  building main's command (`upgrade main`, `upgrade -self main`), vet and
  test each show a spinner with the seconds so far on a terminal, a
  heartbeat elsewhere, and a failing step's output.
- **A quieter `vuka run -watch`.** One status line pinned at the bottom
  while a build runs, each build a timed line above it, a ready banner
  with the app's URL, and a package counter on a cold build.

### Faster

- **Independent packages transpile concurrently:** a first build's
  transpile on a 50-package app went from 1.81s to 1.11s.
- **A failing build reports fast.** A type error in one page cost a large
  app 34s on every save; the report now reuses one export listing, and a
  type error in a `.vuka` file's own Go keeps the session's warm run.
- **The first rebuild after a pause** preloads the last link's inputs.

## v2.25.0 — 2026-11-23

### Upgrading

- **One state.** `ui.State[T]` is the one state type: the server and the
  browser each hold a replica, writes are versioned on both sides, and a
  field is classified by how it is used — read only by markup it stays in
  the browser and is never sent; read by Go it is synced, and a handler
  reads the browser's value as of the event. `ui.Assign` is an alias and
  deprecated; `ui.Derived` and `@ui.From` deprecate with it (a derived
  value is an expression). Existing pages compile unchanged; the one
  observable change is that handlers now see the browser's truth for
  synced states at event boundaries.
- **Form field attributes become tags.** The twelve single-setting field
  attributes — `@ui.Label`, `Help`, `Placeholder`, `Widget`,
  `Autocomplete`, `Required`, `Email`, `Min`, `Max`, `Pattern`, `OneOf`,
  `Msg` — warn (W0314) and name their replacement: the `label:`/`help:`/
  `validate:`/`msg:` tags, or one `@ui.Spec`. They keep working this
  release; `vuka fix attributes` rewrites them mechanically. `Spec` gains
  `Pattern`.
- **Deprecated, with survivors named:** `ui.OptionGroup` (use
  `Option.Group`), the `ui.Boundary` struct (use `ui.ErrorBoundary`),
  `ui.SharedLive` and `ui.Broadcast` (use `ui.Live` with `Subscribe` and
  `web.Broadcast`).
- **A func literal on a prop follows the prop's type.** On a prop
  returning `ui.Node` its body is markup; on any other prop it is Go, a
  written result type deciding at once — so callback props take any Go
  body, `?` included. Go statements silently rendering as text is now
  E0100, and a stray bracket after a literal is a syntax error at that
  token, not an unclosed-element report.

### Components

- **Typed handler props.** `ui.Action`, `ui.ActionOf[T]` and `ui.JSChain`
  type a component's handlers; event sugar follows the field's type, and
  calling one from Go, or pushing the wrong payload, is a compile error
  (E0192–E0194).
- **Plain attributes.** `attr:name` sets any pass-through attribute, on
  components too; `name?={v}` writes an attribute only when the value
  isn't its type's zero. Props declare defaults in the tag
  (`vuka:"default=button"`, applied only when the tag leaves the prop
  out), and a quoted value on a typed prop completes in the editor and is
  checked against the type's constants.
- **`ui.AutoID`.** A field of this type renders as an id unique on the
  page and stable across renders, derived from the tag's place; `Suffix`
  names its parts. The kit's required modal ids are gone.
- **Fallthrough.** A component has one forward element (its single root,
  or the one marked `forward`): a caller's `class` merges into it with
  tailwind-merge semantics (`ui.MergeClasses`), real HTML/ARIA/data
  attributes and DOM events fall through to it after the prop and
  did-you-mean checks, and `bind:value`, `ref` and `disabled` reach a
  forward form control. An empty fallthrough costs nothing on the live
  wire. `asChild` runs the routing in reverse: the caller's single
  element child becomes the root, carrying the component's classes and
  handlers — a Button that is really a link needs no `Href` prop.
- **Markup func literals.** A func literal bound at template level takes
  markup as its body and is an ordinary `func(…) ui.Node` — called in a
  hole, passed to a func prop, replacing a one-use slot. Bodies have the
  file's full grammar, close over props and state, and events in them are
  checked as the main markup's are.
- **`ui.ModalOf[T]`.** A dialog over one `ui.State[*T]`: nil is closed, a
  write of a value opens it, its content takes the value by `let` and is
  never nil, closes are browser-instant with the fade kept, and each open
  is a new versioned write so fields come up fresh with no key or
  remount. `let` on a component tag fills its Children slot, and a `let`
  named like the receiver no longer captures the markup's bare names.

### Plain go commands

- **`vuka shim install`** puts a `go` on PATH that runs vuka's
  overlay-aware build, test, vet and run inside a vuka app — `go test
  ./...` just works — and is the real go everywhere else and for every
  other subcommand. macOS, Linux and Windows.

### Faster

- **A kit table's event skips its unchanged rows.** A context read a
  render itself satisfies no longer marks the component unskippable: one
  row's event on a 1000-row table with row menus went from 19.8ms and
  1002 renders to 2.5ms and 3, with 11× fewer allocations. A render
  benchmark suite and its profile report are in the ui repo.
- **The language server answers at once on large modules.** The first
  completion after opening a file no longer returns empty while the first
  build runs: an attribute value's constants are answered from the
  sources in about two seconds on a 216-package module.
- **A model edit reruns the orm tool only where it can reach**, not
  across the whole module.
- **Ctrl-C stops `vuka run -watch`'s first build.** The first press
  cancels the compile and exits before anything starts; a transpile
  that can't stop is given a second, and a second press exits at once.
  Shimmed go commands refuse vuka-only flags with the spelling to use,
  and a vuka run through a link keeps one transpile cache.

## v2.24.0 — 2026-11-20

### Upgrading

- **Upgrade vuka and the orm together.** Models now embed `orm.Rec[T]`
  (what `orm.Base` lowers to) and get their row methods — `Save`,
  `Delete`, `Refresh` and the rest — from the orm's generated code instead
  of a generic embed. An app on the v2.24.0 orm needs the v2.24.0 `vuka`:
  an older one reports `has no SaveFields … make X a model`. Restart a
  running `vuka lsp` or `vuka run -watch` after `vuka upgrade -self`.
- **`Manager[T]` is `QuerySet[T]`.** `type Manager[T any] = QuerySet[T]`:
  the manager's methods (`Create`, `BulkCreate`, `Save`, `Remove`,
  `GetOrCreate`, `UpdateOrCreate`, `Raw`, `OnChange`, `ColumnValues`) are on
  `QuerySet`, and on a filtered queryset they ignore its conditions. The
  embedded field `Manager.QuerySet` is gone: write `Users.Filter()` or
  `*Users` instead. `Prefetch` given a `Values` is an error instead of a
  compile failure.
- **`orm_scanners_gen.go` is required.** It now holds each model's
  registration and row methods; only its `RegisterScanner` lines are an
  optional speed-up.
- **Dev builds leave out debug information.** `vuka run`, `run -watch`,
  `test` and `vet` compile with `-gcflags=all=-dwarf=false` (and `-l` for the
  module's own packages) and link with `-ldflags=-w`; the orm's migration
  tool uses the same flags, so it reuses what `vuka run` compiled. Your own
  `-gcflags`/`-ldflags` win. `vuka build` is unchanged.

### Smaller builds

- **One method set per model.** Go writes every method of an instantiated
  generic type into each package that uses it, per model. With the manager
  and the queryset one type, and the orm's plumbing behind one accessor, a
  142-model app's dev build went from 1,281 MB to 992 MB, and its largest
  package from 69 MB to 46 MB (26,252 generic functions to 16,744).

### The build cache

- **`vuka run -watch` removes what a rebuild replaced.** After each good
  build it deletes the previous cache archives of the module's own
  packages, so a session keeps about one copy of the app instead of one per
  edit. Dependencies are never touched; a failed build removes nothing; vuka's
  builds and its language server hold `.vuka/build.lock` while they read the
  cache, and pruning waits for them. `-keep-cache` or `VUKA_KEEP_CACHE=1`
  turns it off; on Windows it doesn't prune.
- **The transpile cache keys on the build.** Reinstalling the same `vuka`
  keeps its cache; local and modified builds keep a key of their own. Keys
  no run has used for 7 days are removed, at most once a day.

### Migrations

- **`orm migrate --fake` and `--fake-initial`** record migrations as applied
  without running them, for bringing an existing database under migrations.
- **`Meta.Managed`** names the columns an `Unmanaged` model's migrations own,
  by field: `@orm.Meta{Unmanaged: true, Managed: []string{"UnlocksAt"}}`.
- **A faster migration tool.** It is kept between runs by the hash of its
  inputs (`ORM_CACHE`), built with `vuka gen`'s overlay, and made of the
  models and migrations alone: `vuka gen -code-only -overlay-out f
  ./entities/... ./migrations/...` transpiles only the packages named and
  what they import (2.0s instead of 13.4s on a 538-file app, empty cache). A
  narrow tool that would plan removing something the history built is
  discarded for the whole module's, so a model it missed never becomes a
  drop; `ORM_TOOL=full` always builds the whole module.

### Fixes

- `for={Form.Field}` on a component whose `For` is a `string` passes the
  control's id, as `<label for>` does, instead of an empty value (#494).
- `listen` in the component types takes the runtime's `vk:patched` and
  `vk:error` events, typed, and any other event name.
- The mirror a build copies the module into leaves out data directories.

### Docs

- [The config server](/web/config-server): layout, running it, connecting an
  app, changes while it runs, and secrets.

## v2.23.0 — 2026-11-19

### Upgrading

- **A `ui.Suspense` fallback now waits 150ms before it shows.** Every
  Suspense (and `ui.Await`) on a live page gets a `<vk-await>` wrapper, and
  its fallback is rendered at once but invisible for its first 150ms, so a
  fast load never flashes a skeleton. Nothing to change in an app; a browser
  test that expects a fallback visible within 150ms needs `delay="0s"` (or
  `Delay: ui.Instant` in Go), and `ui.SetAwaitDefaults` sets the timings for
  a whole app. A CSS rule an app added to delay its fallbacks can go.
- **A live page's HTTP handler returns after the WebSocket upgrade.** The
  session runs on its own, so the upgrade request, its response and the
  server's state for them are freed after the join. Middleware wrapping the
  live route sees the request finish at the upgrade, not when the socket
  closes, and a cancelled server `BaseContext` no longer ends sockets by
  itself (stopping the app or the server still does). In a live event,
  `web.Request(ctx)` keeps the page's URL and the upgrade's headers, with an
  empty body, and `web.ResponseWriter(ctx)` discards what it is given.

### Suspense timings

- **`wait`, `delay` and `minShow` on `<ui.Suspense>`** of a live component:
  `wait="200ms"` holds the first render that long for the group's loaders,
  so one that finishes in time ships its content with no fallback at all;
  `delay` (150ms by default) keeps the fallback invisible, its space kept,
  so a faster load never shows it; `minShow="400ms"` keeps a fallback that
  did show on screen at least that long, so it never blinks. A boundary over
  several groups is one boundary. Values are durations; a bad one, or
  timings on a boundary that isn't a live component's, is
  [E0364](/errors/E0364).

### More connections on one process

Measured with the load-test harness in web (`examples/loadtest`), 10,000
pages on one machine:

- **Broadcasts.** The hub that holds the connections is split into shards,
  so a broadcast locks one shard; the broadcasts waiting for a page are
  merged into one render and one patch; and broadcast renders take a slot of
  a bounded pool, so a storm of broadcasts on one topic no longer starves
  other pages' events.
- **Slow browsers.** Each connection has a bounded outbound queue and its
  own writer, so a broadcast never waits on a slow socket. A browser that
  can't keep up is told to load the page again (close status 4001), and now
  receives that close instead of a dropped connection.
- **Memory.** A page's render tree is stored once per process, by content:
  identical HTML across users is held once, and what a browser holds costs a
  pointer. On an admin-style page mix this takes a page from about 137 KB to
  107 KB; with the handler returning after the upgrade, a page's goroutine
  stack halves. `VUKA_LIVE_SHARE=off` turns the shared store off.

### Shared fragments (experimental)

- **`ui.SharedLive`** in place of `ui.Live` makes a component that renders
  once for every page showing it, and **`ui.Broadcast[T](ctx, msg)`** sends
  it a change: one render, one diff and one frame for all viewers, however
  many there are. At 10,000 pages a broadcast reached the last one in 196ms
  at p99, against 697ms rendered per page. A shared component reads nothing
  of the viewer — no session, identity or props — and takes no events;
  per-viewer interaction goes in a component around it. Experimental: it
  may change or go in a minor release.

### Configuration

- **Values that change while the app runs.** `web.ApplyEnv(source, values)`
  applies a source's values below the real environment and above env files;
  `web.OnEnvChange(key, fn)` runs after a key changes; `web.Hot[T](key, def)`
  is a value whose `Get` is always current; `web.EnvFromFile(key)` reports
  whether a value came from an env file. The config server,
  [github.com/vuka-lang/config](https://github.com/vuka-lang/config), uses
  them to update running apps.
- **Restart-only keys.** The compiler records the environment keys an app
  reads only while it starts (`web.RestartOnlyEnv`, checked with
  `web.NeedsRestart`), so a change to one is reported as needing a restart;
  `web.Restart` drains the app and exits with status 75 for a supervisor to
  start it again. `vuka vet` notes keys it can't read as constants
  ([W0405](/errors/W0405)).

### Diagnostics

- **[W0353](/errors/W0353)**: a `@ui.Loads` method that sets a field not
  deferred to its group, which the page would never receive.

### Fixes

- A select bound to an `int` shows the option valued 0 (ui#102).
- A deferred group keeps its last content while its loader runs again,
  instead of going back to its fallback (ui#103).
- A component's `@ui.URL` parameters, and a DataTable's, leave the address
  when it stops rendering; links in an event's reply see the URL the event
  wrote and none it dropped (ui#104).
- A patch link that only moves parameters a page's components keep in the
  address keeps the page, with no `Update` needed; a `@ui.URL` field set in
  an event is a state change, not a navigation.
- A branch switch replaces its region and remounts its component scripts,
  and attributes a script set belong to its component instance, so they
  don't reach the next one on a tab switch.
- A focused field is never overwritten by its own echo (a trailing space is
  kept while typing; the server's value applies on blur).
- A morph leaves `hidden` to an element's own show binding, so an open
  dialog no longer flickers on each patch.
- A file field's upload ticket renders the same through the hour, so patches
  don't rewrite it.
- A live join names its build, so a tab from another build loads the page
  again during a rolling deploy.
- A navigation away from a page goes first, past searches queued before it.

### Project

- v2 is the last major version: deprecated forms keep compiling, and v2 gets
  fixes for as long as Vuka is maintained. See
  [Compatibility](/project/compatibility).
- A [Status](/project/status) page, and `SECURITY.md`: vulnerabilities are
  reported through GitHub's private vulnerability reporting, answered within
  7 days.

## v2.22.0 — 2026-11-18

- **`vuka vet` shows the failing package first.** When a package doesn't
  compile, the pages and packages importing it no longer list the errors that
  only follow from it (E0150 on state assigned from its invalid types,
  E0001 "produced Go that doesn't parse", "X doesn't compile"). The package's
  own errors come first and the rest is one count:
  `2 errors in 1 package · 3 pages couldn't build because of them`; `-v` lists
  the files and the package each follows from. An internal error (E0001) is
  listed after the other errors of its file. Fix the first package, and vet
  shows what the pages then report.
- **vuka cleans up after itself.** The `vuka-…` folders vuka makes in the
  temporary directory, and the `go-build…` folders of the go commands it
  starts (they now work in a folder of vuka's, `GOTMPDIR`; one you set is
  kept), are removed when vuka ends, also on Ctrl-C or SIGTERM, which vuka now
  passes on to the go command and waits for. A vuka killed outright leaves
  folders the next one removes, once their process is gone and they are two
  hours old: only folders vuka marked, never other tools'. Folders of earlier
  versions carry no mark and stay.
- **A patch link to a page without `Update` is warned about.** In
  development, `data-vk-link="patch"` (a tab bar, a pager) to a live page with
  no `Update(ctx, params)` logs a warning once for each route, which the
  toolbar's Logs panel shows too: the page mounts again and loses its
  state. See [Patch or Navigate](/web/navigation#patch-or-navigate).
- **Navigation settles deferred loads.** A navigation ends the old page's
  deferred loads before the next route runs, and interrupts the render a load
  is applying, including on a page with an `Update`; a patch ask on a page
  without one ends them first too.
- **`ui.Source.Count` for `ui.LoadPage`.** An app that keeps a large table's
  total for a while hands it to `LoadPage`, which then counts nothing without
  a search; with one, `Page.All` is `Count`'s and `Page.Total` the search's own
  count. See [`ui.LoadPage`](/ui/datatable#loadpage).
- **`ui.Dialog` sizes `"xl"` and `"full"`.** `"xl"` is up to 72rem wide;
  `"full"` the viewport less a margin, wide and tall, for a document's
  preview. The size classes also apply now: `.vk-dialog--sm` and `--lg` were
  out-ranked by the dialog's own width, and a dialog of either stayed 32rem.

## v2.21.0 — 2026-11-16

- **`<ui.Suspense>` works on live pages.** It waits for the `@ui.Loads`
  groups of the `@ui.Defer` fields named in `for={tiles, tabs}`, or of
  those its body reads: `<slot:fallback>` while any loads, `<slot:error>`
  when a loader fails, then the body. Before, it rendered at once and its
  fallback never showed. A live page's boundary reading no deferred field
  is [W0352](/errors/W0352). See [Parts of a Page](/web/parts#suspense-live).
- **A new app vets clean.** The scaffold links its logo, favicon and
  `forms.js` through `web.Asset`, so `vuka vet` no longer warns (W0404) on
  a fresh app ([#480](https://github.com/vuka-lang/vuka/issues/480)).
- The `vuka fix ctx-vars` tests compare against the rewrite again
  ([#479](https://github.com/vuka-lang/vuka/issues/479)); the fixer itself
  was unaffected.

## v2.20.0 — 2026-11-16

### Live pages: navigation

- **The next page renders on hover.** On a live page, resting on or
  focusing a `ui.Link` renders the page it leads to ahead of time, its
  components' Mount included, and the click shows that render
  ([web#109](https://github.com/vuka-lang/web/issues/109),
  [ui#101](https://github.com/vuka-lang/ui/issues/101)). A flash or a
  broadcast between hover and click, another identity or a failed check
  drops it; at most three are held, for 30 seconds. `web.LiveAdopt(0)`
  turns it off. A `prefetch="viewport"` link now mounts its whole page.
- **View Transitions** ([web#114](https://github.com/vuka-lang/web/issues/114)).
  With `<html data-vk-transitions>`, a navigation that changes the page
  runs inside the browser's View Transitions API; a patch of the same page
  doesn't.
- **Back and forward paint at once**
  ([web#115](https://github.com/vuka-lang/web/issues/115)). The last ten
  pages visited are kept as snapshots; back or forward shows one under
  `data-vk-preview` while the fresh render arrives, then morphs it in.
  `data-vk-snapshots` keeps them for every navigation, `data-vk-no-snapshot`
  opts a page out.
- **Live pages enter the back/forward cache**
  ([web#124](https://github.com/vuka-lang/web/issues/124)). The socket
  closes on `pagehide` and rejoins on `pageshow`; `beforeunload` is set
  only while a form asks to confirm leaving, where before it kept every
  page out of the cache.
- **Keyed reorders apply as moves**
  ([web#116](https://github.com/vuka-lang/web/issues/116)): reordering a
  keyed list takes 1–3 ms instead of 11–15 ms. A name clash in the runtime
  that could blank a list on the fallback path is fixed.

### Live pages: rendering

- **Loops and branches that didn't change aren't rendered again**
  ([#288](https://github.com/vuka-lang/vuka/issues/288)). The compiler
  guards a loop or branch that reads only tracked state, its own loop
  variables and pure functions; while those reads are unchanged the runtime
  keeps the block's last frame. On a 1,000-row table in one component, an
  event that changes only the title takes 27 µs instead of 2.2 ms. A block
  reading anything the compiler can't vouch for — a plain field, an outside
  variable, a component tag, a stream — renders as before, and
  `VUKA_LIVE_VERIFY` renders every kept block anyway and fails the event if
  it differs. See [guarded blocks](/ui/stateful#guarded-blocks).

### Live pages: loading and memory

- **Deferred groups load when seen**
  ([web#113](https://github.com/vuka-lang/web/issues/113)).
  `@ui.Defer("comments").WhenSeen()` loads a group once its fallback
  scrolls into view; `ui.Skeleton{For: "comments"}` is a placeholder for
  it. Without IntersectionObserver the group loads at once.
- **`ui.Lazy` waits to be seen** and **a region renders in the same reply**
  ([web#119](https://github.com/vuka-lang/web/issues/119)). `Seen: true`
  renders a lazy region the first time it scrolls into view, on live pages
  and others. `Reload("#id")` from a handler or an `Update` puts that
  region's render in the reply being built, with no second round trip.
- **Deferred parts stream into the first response**
  ([web#123](https://github.com/vuka-lang/web/issues/123)). The shell is
  sent first and each part follows in the same response as it finishes,
  when the request is a document load and the CSP allows inline scripts.
  The load event now waits for the slowest part, up to the parts window.
- **`ui.Temporary`** ([web#118](https://github.com/vuka-lang/web/issues/118)).
  `<ui.Temporary of={Rows}>` sends its content once; the server then keeps
  none of its rendered form, and sends it again only when `of` holds a new
  value. A 2,000-row list takes a few hundred bytes of a connection's
  memory instead of about 1.1 MB.
- **`ui.ShowOnce`** ([web#111](https://github.com/vuka-lang/web/issues/111)).
  A value, such as a new API key, is shown and kept through patches until
  the page is left; back, forward and snapshots can't bring it back.
  `ui.ShowOnceKey()` gives a fresh key for each value.

### Live pages: connection

- **Recovery in place** ([web#112](https://github.com/vuka-lang/web/issues/112)).
  When the server closes with "must load again" (4001), the page first
  fetches itself and morphs in place, and reloads only if that fails.
- **Server-Sent Events fallback**
  ([web#121](https://github.com/vuka-lang/web/issues/121)). After three
  failed sockets, or an upgrade stalled for five seconds, a page talks over
  `GET /_vuka/live?transport=sse` with its messages as POSTs, and remembers
  the choice for five minutes.

### Development and testing

- **`viewtest` drives live pages** ([web#126](https://github.com/vuka-lang/web/issues/126)).
  `viewtest.Open(t, app, "/path")` opens a page over its real connection
  in the test process — `Click`, `Fill`, `Submit`, `Navigate`, `Hover`,
  `ScrollTo`, `Expect(…).Text(…)` — and `viewtest.Browse` runs the same
  test in headless Chrome. A locator is a CSS selector, a field name or a
  button's text. See [Testing](/web/testing).
- **The toolbar shows each page's connection**
  ([web#125](https://github.com/vuka-lang/web/issues/125)): joins (adopted
  or fresh), drops, recoveries and their causes, in a Connection panel.
- **A 500 says where it came from in development**
  ([web#102](https://github.com/vuka-lang/web/issues/102)). The log line
  keeps the query and names the route's handler and where it is
  registered, and for a `ui.Must` failure the app's file and line.
  Production lines are unchanged.
- **The command warns when it isn't your compiler**
  ([#478](https://github.com/vuka-lang/vuka/issues/478)). Run in a
  workspace pointing at a local copy of the compiler, a `vuka` built from
  the published one says its edits aren't in the run, and how to fix it.
- **`vuka gen -check` checks the source tree only**
  ([#477](https://github.com/vuka-lang/vuka/issues/477)); a stale `build/`
  is output, not drift.
- **`go mod tidy` is safe** ([#474](https://github.com/vuka-lang/vuka/pull/474),
  fixes [#473](https://github.com/vuka-lang/vuka/issues/473)). `vuka`
  writes a keep-file importing what only generated code uses, so a plain
  `go mod tidy` keeps those requirements.

### Compiler

- A route decorator on an `@ui.Island` type makes a routed island instead
  of reporting E0720 ([#471](https://github.com/vuka-lang/vuka/pull/471)).

### Fixes

- Hover prefetch ran a section layout in the old navigation's slot, so a
  layout's live components could keep another section's state.
- A page whose render is opaque and whose only live need was a lazy region
  got no runtime script, so the region never loaded.
- A live session closed twice unmounted its components twice.

## v2.19.0 — 2026-11-13

### Live pages

- **Patches on large pages are 20–70× faster.** A patch now morphs only the
  rows of a loop it changed ([web#99](https://github.com/vuka-lang/web/pull/99),
  [web#101](https://github.com/vuka-lang/web/pull/101)): keyed children are
  found by a map rather than a search per child
  ([web#98](https://github.com/vuka-lang/web/pull/98)), bindings are re-applied
  only to the morphed rows, and a loop framed by fixed siblings — a table body
  with a header and footer row — takes the fast path too. One changed cell in
  a 3000-row table: about 60 ms → under 1 ms. Anything the row scanner can't
  vouch for falls back to the whole morph, and in development and tests every
  scoped morph is checked against the whole render (`VUKA_MORPH_VERIFY`).
- **The live runtime is minified outside development**
  ([web#100](https://github.com/vuka-lang/web/pull/100)): 40 KB gzipped from
  70. Development serves the readable source; caching is unchanged.

### JS commands

- **`ui.JS.Reload()`** renders the current page again, and
  **`ui.JS.Reload("#id")`** renders one region of it
  ([ui#95](https://github.com/vuka-lang/ui/pull/95),
  [ui#97](https://github.com/vuka-lang/ui/pull/97)); a navigation's title now
  comes from the document.
- **`ui.JS.Remove(sel)`** takes elements off the page, usable as a push's
  prediction ([ui#96](https://github.com/vuka-lang/ui/pull/96)).

### Windows

- `vuka gen` keeps a `replace` working across drives: a target on another
  volume is written by its absolute path
  ([#468](https://github.com/vuka-lang/vuka/pull/468), fixes
  [#467](https://github.com/vuka-lang/vuka/issues/467)), and the orm module's
  migration tool runs by the `tool.exe` name Windows builds
  ([orm#45](https://github.com/vuka-lang/orm/pull/45)).
- A frontend whose `node_modules` was copied from another operating system is
  reinstalled instead of failing on missing `.bin` shims
  ([#466](https://github.com/vuka-lang/vuka/pull/466)).

### Editors

- Emmet abbreviations expand in `.vuka.html` markup in VS Code — between tags
  only, never in the Go header or inside `{…}`
  ([#470](https://github.com/vuka-lang/vuka/pull/470)).

### Formatting

- `vuka fmt` lays out multi-line tags and their attribute expressions
  ([#444](https://github.com/vuka-lang/vuka/pull/444)).

### UI kit

- **One token contract.** Every colour, radius, shadow, size and motion value of the
  kit is a documented `--ui-*` token defined in one place, with light and dark
  values; the kit's CSS holds no literal values of its own and a test enforces
  it. The default look is unchanged. `preset-shadcn.css` is an opt-in layer that
  maps the tokens onto shadcn's variables. See [Theming](/ui/theming).
- **`ui.Into(sel, ui.Bare())`** opens a component in place without the
  inline-card header, close button and padding. A Toast, Dialog, Drawer or
  Notice root is bare by default. The kit's CSS now carries the pointer-events
  rule for dialogs and toasts in the overlay host.
- **One `ui.DataTable` for stores, slices and the browser** ([#454](https://github.com/vuka-lang/vuka/issues/454)).
  `load={…}` takes a `Load(ctx, ui.TableQuery) (ui.Page[T], error)` and
  renders the page it returns; `rows={…}` pages a slice on the server;
  `rows={…} client` lets the browser search and page every row. The first
  two keep page, size, search and sort in the address (`key` prefixes
  them), so each control is a patch of the live page or a link. The root
  carries `id` (`records` unless set), so `ui.JS.Reload("#records")`
  renders the table again. `<slot:actions let={row}>` is a row's menu of
  `ui.ActionMenu` items. A failing `Load` shows an error state, not the
  page's error. The event-driven form (`page`, `onSearch`, `onSort`,
  `onPage`, `onSize`) works as before.
- **`ui.LoadPage`** ([#454](https://github.com/vuka-lang/vuka/issues/454)).
  A `Load` over an orm `QuerySet`: counts before and after the search,
  searches with `Source.Search`, orders by `Source.Sorts` (a key it
  doesn't list is ignored; without `Sorts` a column's `sort` key is the
  field) or `Default`, and lets the database cut the page. The kit now
  requires the orm module, and Go 1.27.
- The DataTable, its search box, pager and menu take the look of shadcn's
  Table, Input, Pagination and Dropdown Menu, through `--ui-*` tokens only;
  `--ui-weight-medium` is a new token. See [Data Tables](/ui/datatable).
- **Component pages with live previews** ([#453](https://github.com/vuka-lang/vuka/issues/453)).
  A vendored component's page reads like a component catalogue's: a preview
  with its source, installation (`vuka ui add`, or the file to copy), usage,
  a section per size, variant and state, each a live preview drawn with the
  component's own CSS in the docs' light or dark theme, and an API reference
  from its Go. Each example is a `.vuka.html` file built with the component,
  so a snippet is the source of what its preview shows; a test fails when a
  page or preview is out of date. [Button](/ui/components/button) is the
  first.
- **`vuka ui gallery`: the kit's components on your machine** ([#453](https://github.com/vuka-lang/vuka/issues/453)).
  An index, a page per kit component with its examples, props and related
  components, and a page of every component in every state, light and dark.
  `--css` loads an app's stylesheet after the kit's to preview its token
  overrides (read again on every reload); `--out` writes the pages for
  before-and-after screenshots. The examples are package
  `github.com/vuka-lang/ui/v2/gallery`. See [Kit Gallery](/ui/gallery).

## v2.18.0 — 2026-11-10

### Forms

- **`ui.FormFor[T]`, one form for models and plain structs** ([#403](https://github.com/vuka-lang/vuka/issues/403)).
  A form of any struct `T` with no form struct of its own: its fields are
  `T`'s, described by `T`'s field attributes, and its types decide what is
  required (an `Option[T]` is optional, empty is `None`). Markup names a
  field through the form, `model={Form.Name}`, which Go writes
  `Form.Value.Name`. `Load(ctx, row)` edits a row and `Load(ctx,
  Product{})` starts a new one; `Save(ctx)` inserts a new record or updates
  only the form's fields (`SaveFields`), then reads the row again. A form of
  a plain struct hands its submit handler the checked `T`, and
  `ui.FieldError(Signup.Email, msg)` is an error of one field. The fields a
  form edits are the ones its markup binds, or `@ui.Fields(T.A, T.B)`; never
  the key or the database's times. `Save` on a `FormFor` of a type that
  isn't a model is [E0182](/errors/E0182). See
  [FormFor](/ui/forms#formfor).
- **Form types** ([#411](https://github.com/vuka-lang/vuka/issues/411)).
  A struct embedding `ui.FormFor[T]` is a form of `T` with methods of its
  own: `Clean`, `Clean<Field>` and `<Field>Choices` declared on it are the
  form's, as on `T`, and `Init(ctx, deps…) error` runs once per instance —
  just before the first render, in every `Load` (seeing the row) and after a
  reset — never on a change or a submit, so typed values stay. A form
  rendered hidden (a closed modal, a `show={…}` not holding) runs `Init`
  when the browser first shows it; `eager` runs it at once. It may sit in
  the page's `<script lang="go">` beside the page's struct. A wrong `Init`
  or Clean shape is [E0184](/errors/E0184); a form type's field or method
  that `T` declares too is [E0185](/errors/E0185). See
  [Form Types](/ui/forms#formfor-types).
- **Forms on plain tags** ([#412](https://github.com/vuka-lang/vuka/issues/412)).
  `<form for={Form}>` is the form `<ui.Form for>` renders — binding,
  checks, submit policy, busy state, CSRF, summary, `Init` — on the page's
  own element; `<ui.Form>` is the same form with the kit's class. Its
  options (`key`, `validate`, `submit`, `keep`, `confirmLeave`,
  `noSummary`, `eager`, `error`) are attributes, a misspelt one an error
  with did-you-mean, and every other attribute is the element's. An empty
  `<label for={Form.Name}/>` or `<legend/>` shows the field's label and its
  optional or required marker; `<fieldset for={Form.Address}>` scopes its
  children to a struct field; `form={Form}` attaches a button or control
  outside the form. Required controls get `aria-required`, options with a
  group render under `<optgroup>`, and while a submit is on its way its
  button is `aria-busy` and the form's other controls `aria-disabled`.
  [E0186](/errors/E0186) is a `for=` that names no form or field,
  [E0188](/errors/E0188) a `form=` naming a value that isn't a form. See
  [Rendering a Form](/ui/forms#rendering) and
  [Writing the Markup](/ui/forms#markup).
- **Form events.** `<form for>` takes `onSuccess`, `onError` and
  `onInvalid` — `ui.JS` chains the browser runs after a reply without
  errors, after one showing errors, and when the browser's own checks stop
  a submit — and `onReset`, a method or a chain. A `<button type="reset">`
  resets the form on the server: the loaded values back, the errors
  cleared. A control's or a `<fieldset for>`'s own handler runs after its
  form's, so it reads the bound value. See
  [Events on the Form Tags](/ui/forms#events).
- **Field details in one attribute, on the model or on the form** ([#419](https://github.com/vuka-lang/vuka/issues/419)).
  `@ui.Spec{Label, Help, Placeholder, Widget, Autocomplete, Required,
  Optional, Min, Max, Choices, Msg, Disabled, ReadOnly}` describes a field;
  `Min`, `Max` and `Choices` may only tighten what the model allows, and
  `Msg` is a `ui.Msgs` of a rule's own messages. On a form type, a member of
  type `ui.Meta` describes `T`'s field of the same name for that form
  alone. A form takes the rest from the model's `@orm` attributes — limits,
  patterns, choices, `Trim`, `Null`, `Default` as a new record's starting
  value, `LongText` as a textarea, the key and automatic times never fields
  — and a unique column (`Char`, `Slug`, `Int`, `DateField`, `Datetime`
  with `Unique`, `@orm.Unique`) is checked against the table on submit, the
  record's own row left out. The form's attributes win over the model's
  `@ui`, which win over what `@orm` implies. [E0189](/errors/E0189) is a
  `ui.Spec` the compiler can tell is wrong, [E0190](/errors/E0190) a
  `ui.Meta` that describes no field, and [E0183](/errors/E0183) one
  setting given twice. See [Field Attributes](/ui/forms#field-attributes).
- **Widgets: form controls as components** ([#421](https://github.com/vuka-lang/vuka/issues/421)).
  Package `github.com/vuka-lang/ui/v2/widget` has the built-in controls —
  `Text`, `Email`, `Number`, `Textarea`, `Select`, `Radios`, `Checkbox`,
  `Switch`, `Date`, `File`, `Related`, `RelatedSearch` and more — and the
  form's components, `widget.Field`, `Error`, `Summary`, `Fieldset` and
  `Choices`. A component embedding `widget.Props` is a widget of the app's:
  it takes `model={Form.Email}` and the form fills its label, hint, error,
  value and choices. Which widget a field gets: the markup's, then
  `@ui.Spec{Widget: …}`, then `widget.Use[T]` for every field of a type. An
  `orm.FK[T]` field is a select of `T`'s rows, and a `<Field>Choices`
  returning a query makes its rows the options and checks a submitted key
  against it. A widget whose `Value` or `Choices` don't fit its field is
  [E0195](/errors/E0195). See [Widgets](/ui/widgets).
- **Formsets: `ui.Rows[T]`** ([#422](https://github.com/vuka-lang/vuka/issues/422)).
  A field of a form type editing many rows at once, each a form of `T` with
  its own rules and errors; `Add()` and `Remove(r)` are events, and
  `@ui.Spec{Min, Max}` bounds the rows. Rows of a model with an `orm.FK`
  back to the form's model load with the record, and `Save` writes the
  record and the rows added, changed and removed in one transaction.
  Formsets need a live page. See [Formsets](/ui/forms#formsets).

```html
<form for={Form} onSubmit={save}>
  <widget.Field for={Form.Customer}/>
  for _, r := range Form.Lines.Each() {
    <widget.Related model={r.Product}/>
    <widget.Number model={r.Quantity}/>
    <button type="button" onClick={Form.Lines.Remove(r)}>Remove</button>
  }
  <button type="button" onClick={Form.Lines.Add()}>Add line</button>
</form>
```

### Overlays and Lazy Content

- **`<ui.Teleport>`: overlays outside clipping ancestors** ([#413](https://github.com/vuka-lang/vuka/issues/413)).
  Its content renders where it is written and the runtime moves it to the
  end of `<body>` (or `to="#id"`), so an ancestor's `mask-image`,
  `transform`, `filter` or `contain` can't clip a fixed overlay. It keeps
  its scope, state, handlers and form; live patches reach it where it was
  moved, and a focused field keeps its focus. Without JavaScript it renders
  in place. The kit's `ui.Modal` and `ui.ToastContainer` and the vendored
  Dialog render in one. See
  [Overlays Outside Clipping Ancestors](/ui/components#teleport).
- **`<ui.Lazy when={open}>`: hidden content rendered when first shown** ([#423](https://github.com/vuka-lang/vuka/issues/423)).
  The first render has a busy placeholder in the children's place, and the
  children and their server work don't run; the first time it shows, the
  runtime asks for the content, over a live page's connection or with one
  GET on a page that isn't live. `lazy` on a component taking `show` (the
  registry's Dialog) does the same for its children, `lazy="each"`
  renders them again each time, and `<slot:loading>` replaces the
  placeholder. A chain that shows it and pushes, `ui.JS.Set(open,
  true).Push(Edit)`, sends one event. A form type's form rendered hidden on
  a page that isn't live now defers its `Init` the same way. See
  [Rendering When First Shown](/ui/state#lazy).

### Events

- **`ui.Action`, one prop type for what an event does** ([#436](https://github.com/vuka-lang/vuka/issues/436)).
  A prop of type `ui.Action` takes browser commands, statements
  (`onClick={open = true}`), a closure or a method of the page, and the
  component forwards it with `onClick={OnClick}`. See
  [Handing a Click to a Child](/ui/state#click-to-a-child) and [Required Props](/ui/components#required).
- **Push hooks: `Before`, `Success`, `Error` and `After`** ([#441](https://github.com/vuka-lang/vuka/pull/441)).
  A push runs `Before → request → Success | Error → After`, the same on a
  live page (over its socket) and on a page that isn't live (over HTTP).
  Each hook takes a `ui.Action`. A `Before` that stops — a declined
  `Confirm`, an `If` that doesn't hold — sends nothing, runs no other hook
  and takes the `Busy` marks off. `After` is a finally: it runs after a
  timeout or a lost connection too, and when `Success` fails (which doesn't
  run `Error`). `OnSuccess` and `OnError` stay as the names of `Success`
  and `Error`. A method given as a hook is its own push; on a page that
  isn't live it is a second request to a fresh copy of the page, and sees
  none of the first push's field changes. Steps written after a `Push`
  still run at once: use `.Success(…)` for what waits for the reply;
  `vuka vet` warns of a `Hide`, `Navigate`, `Patch` or toast written
  straight after a `Push` ([W0116](/errors/W0116)). See
  [Lifecycle](/ui/js#push-lifecycle).
- **A typed `Success`** ([#443](https://github.com/vuka-lang/vuka/pull/443)).
  A method given to `Success` that takes one value, after a `Push` whose
  handler returns a scalar or a struct, gets that result:
  `ui.JS.Push(Create).Success(Created)` with `Create` returning the new
  order's `int64` and `Created(id int64)`. The compiler checks the method's
  parameter takes it ([E0168](/errors/E0168)); `ui.Result` is the same read
  for a step to pass. After a push returning nothing, the method takes the
  element's value as before.

```html
<button onClick={
  ui.JS.Push(Remove, ui.Value(o.ID))
    .Before(ui.JS.Confirm("Delete order " + o.Number + "?"))
    .Success(ui.JS.Hide("#order-" + o.Number).Push(RefreshTotals))
    .Error(ui.JS.SetText("#error", ui.LoadError))
}>Delete</button>
```

### Opening Components

- **`ui.JS.Call(component)` opens a component from any template** ([#442](https://github.com/vuka-lang/vuka/pull/442)).
  `Call`'s first argument is a function's name, which calls a script's
  function as before, or a component's value, which opens that component
  over the page, with the props it carries, until it closes:
  `onClick={ui.JS.Call(components.EditProduct{ID: p.ID, OnSave: Reload})}`.
  It works on live pages, where the session mounts it as an instance of its
  own, and on pages that aren't, over HTTP to the page's URL. A component
  whose root is the new `<ui.Dialog>` shows in it, any other in a dialog
  frame with a close button. It reports back through `ui.Action` props, and
  `ui.Close(ctx)` or `ui.JS.Close()` closes it; `ui.Call(ctx, c)` opens one
  from a handler. `Before`, `Success`, `Error` and `After` work on a `Call`
  as on a `Push`, and `.Closed(a)` runs once it has closed. See
  [Opening Components](/ui/call).
- **Signed, and still authorized by `Mount`.** The compiler registers each
  component a `Call` names, and no other opens. The click carries a token
  of the component's name, its props, the session it is bound to and an
  expiry, so changed props, another visitor's token or an unregistered
  component are refused. The token proves only what the page rendered:
  the component's `Mount` must still check what the visitor may see and
  edit ([Safety](/ui/call#safety)). A Call of something that can't be sent
  — not a component, a generic one, a prop holding markup, a func that
  isn't a `ui.Action`, a channel, an argument that isn't an option, or
  `.Closed` after a `Push` — is [E0191](/errors/E0191).
- **How it shows** ([#443](https://github.com/vuka-lang/vuka/pull/443)).
  Options after the component: `ui.As(ui.Drawer{})` picks the presentation
  (`Dialog`, `Drawer` with a `Side`, `Popover`, `Notice`) whatever its
  root; `ui.Into("#preview")` opens it in place, no dialog;
  `ui.CallKey("cart")` makes a second `Call` with the key give the open one
  new props instead of opening another; `ui.SizeLg` (and the new `SizeXl`,
  `SizeFull`) sets its width. Modals stack: Escape closes the top one, and
  the focus goes back to what had it when each opened. The kit's
  `ui.ConfirmBox` (`OnYes`, `OnNo`) and `ui.Notice` (a toast closing itself
  after its `Timeout`, 4s) open like any other component. See
  [Presentations and Options](/ui/call#options).

```html
<button onClick={ui.JS.Call(components.OrderDetails{ID: o.ID}, ui.As(ui.Drawer{}), ui.SizeLg).Closed(RefreshTotals)}>Details</button>
```

### The vuka command

- **`vuka upgrade main`** ([#405](https://github.com/vuka-lang/vuka/issues/405))
  moves an app to the main branches' current commits — vuka, ui, web and,
  when go.mod requires them, the orm, `cmd/vuka` and `cmd/vukavet` — runs
  every rewrite after the app's version, then `vuka vet` and `vuka test`.
  The summary names each module's commit; main's commits are not a set
  tested together, so this is for trying unreleased work. `vuka version`
  reports such an app as on main. See [Upgrading an App](/tools/cli#upgrade).
- **The command says when it compiles with an older vuka than the app's** ([#409](https://github.com/vuka-lang/vuka/issues/409)).
  The compiler is in the vuka module, so a command can link an older one
  than the app requires. The commands that compile an app (build, run,
  test, vet, lsp, …) warn once on stderr when it is, and `vuka version`
  prints the vuka the command compiles with. `vuka upgrade -self [version |
  main]` installs the command — the newest release's by default, or main's
  built against vuka's main — and changes no app. See
  [The Command's Compiler](/project/versions#command-compiler).

### Fixes

- `model` and a label's `for` on an `Option` field no longer fail to
  compile with "cannot take address of …" in a `ui.FormState` form or a
  `ui.ModelForm` ([#406](https://github.com/vuka-lang/vuka/pull/406)).
- `vuka lsp` no longer shows gopls's `go mod tidy` failure about folder
  routes' package paths (`pages/products/[id]`) on go.mod; other go.mod
  problems still show ([#432](https://github.com/vuka-lang/vuka/issues/432)).
- A component in a private folder below `pages/` (`pages/_parts/`) has
  its `<script lang="ts">` and `<style scoped>` collected, and Tailwind
  finds the classes only its markup uses ([#434](https://github.com/vuka-lang/vuka/issues/434);
  [Private Folders](/web/folder-routes#private-folders)).

**Upgrading:**

- A push hook given twice runs both, in the order given:
  `OnSuccess(a).OnSuccess(b)` kept only `b`.
- `ui.Field`, `ui.Error`, `ui.Summary`, `ui.Fieldset` and `ui.Choices`
  still work, as the same components, but are deprecated for their
  `widget` names; `vuka vet` notes each use ([W0320](/errors/W0320)).
- `model` on an `<input type="hidden">` is the warning
  [W0115](/errors/W0115), shown by `vuka vet` and the editor, never a build
  failure. It was briefly the error E0187 on main; that code is retired.
- `ui.Modal` and `ui.ToastContainer` render in a `ui.Teleport`, at the end
  of `<body>` once the runtime starts, so CSS that reached them through
  their ancestors no longer does. The vendored Dialog does the same; a copy
  you vendored before keeps rendering in place (`vuka ui diff dialog`).
- A `<select model>`'s empty first option reads "Choose…" (`form.choose`
  in the message catalogue) unless the field has a placeholder.
- Two forms of one type on a page without a `key` fail the render, saying
  to key them.
- `FormFor`'s `Load` takes a ctx and returns an error, `Load(ctx, row)`, as
  `Save(ctx)` does; `ui.FormState` and `ui.ModelForm` keep `Load(row)`.
- `ui.JS.Confirm(msg)` asks in a styled ConfirmBox, not the browser's
  `confirm()`, on a page with the overlay host, which the document shell now
  writes for any page rendering a `Confirm` or a `Call`.
  `ui.JS.Confirm(msg, ui.NativeConfirm())` keeps the browser's dialog, which
  is also kept where an event needs the answer at once: a submit, a link, a
  form's submit button, an element whose event also goes to the server
  ([Confirming and Notifying](/ui/call#confirm)).

## v2.17.0 — 2026-11-06

### Events

- **An event calls a method as it reads** ([#353](https://github.com/vuka-lang/vuka/issues/353)).
  A call of one of the page's or a live component's exported methods in an
  `on…` attribute is a push made when the event fires, never a call made
  while the markup renders: `onChange={Choose(this.value)}` is
  `onChange={ui.JS.Push(Choose, ui.This.Value())}`. `this.value`,
  `this.checked` and `this.<attr>` (`this.dataId` for `data-id`) are the
  element's reads. On a page that isn't live the call goes over HTTP, so
  `onClick={Remove(o.ID)}` no longer needs `ui.Live`. A call of anything
  else keeps its meaning: an unexported method, a function, a method
  returning browser commands or a func, or one passed its dependencies. See
  [Events](/ui/events).
- **The same call on a component's tag.** An `on…` attribute the
  component doesn't declare goes on to the element it spreads its `Attrs`
  on, `<components.Combobox onChange={Choose(this.value)}/>`, in place of
  <span v-pre>`attrs={[]ui.Attr{{Name: "onChange", Value: ui.JS.Push(…)}}}`</span>; a prop
  taking browser commands takes it too. A component with neither is
  [E0106](/errors/E0106), naming it.
- **Checked as a push is.** The arguments against the method's parameters
  ([E0168](/errors/E0168)), a read outside a method call or misspelt
  ([E0170](/errors/E0170)), a method the shape doesn't have, with the
  closest name ([E0172](/errors/E0172)), and, on a page that isn't live, a
  call passing its dependencies itself ([E0169](/errors/E0169)). In the
  editor, hover and go to definition on the method open its Go, and
  completion after `this.` offers the element's reads and attributes.

- **Event and binding modifiers** ([#354](https://github.com/vuka-lang/vuka/issues/354)).
  `onInput.debounce.300ms={Search(this.value)}`, `onInput.throttle.1s`,
  `onSubmit.prevent`, `onClick.stop`, `onClick.once`, and key filters —
  `onKeydown.enter`, `.esc`, `.tab`, `.space`, the arrows, with `.ctrl`,
  `.shift`, `.alt` or `.meta` held (`onKeydown.ctrl.enter`). They compile to
  the JS command chain before the handler, whatever it is; on `bind:value`
  a pace times when the value is sent (`bind:value.debounce.500ms={Q}`).
  An unknown modifier or a malformed duration is [E0173](/errors/E0173),
  with did-you-mean, and the editor completes modifiers after a dot. ui
  adds `JS.Prevent()`, `JS.Stop()`, `JS.Once()` and `JS.Then(chain)`, and
  `Key` takes a held modifier (`"ctrl+Enter"`); see
  [Modifiers](/ui/events#modifiers).

**Upgrading:** a call of an exported method returning nothing or an error
was a handler of the live instance; it is a push of the method, which runs
it there too. Its Go arguments are now checked against the method's
parameters as a push's are, so an argument for a pointer or interface
parameter keeps the call a handler.

### Templates

- **Markup takes a `vuka.Option[T]` as its `T`** ([#389](https://github.com/vuka-lang/vuka/issues/389)).
  In the same places as a `Result`, `Some` is the value and `None` is
  `T`'s zero value — nothing in text, `""` in a string prop, `false` in a
  condition — never an error: `<td>{e.Name}</td>`,
  `<components.Badge label={e.Status} />`, `if e.Verified { … }`. The
  explicit reads (`UnwrapOr`, `IsSome`, `match`) keep telling absent from
  empty. See
  [Fallible and Optional Values](/ui/templates#calls-returning-an-error).
- **Markup takes a `vuka.Result[T]` as its `T`** ([#388](https://github.com/vuka-lang/vuka/issues/388)).
  Where markup takes one value — a hole, an attribute, a prop, a `for`'s
  range, a condition — a `Result` is its value, as a `(T, error)` call
  already was: `<components.DataTable rows={orders.List(ctx)}>`, an `Err`
  failing the render through the page's error path. A `Result`'s methods,
  an argument or a prop taking a `Result`, and a name a statement binds
  keep it. The editor's hover names the type it is there. See
  [Fallible and Optional Values](/ui/templates#calls-returning-an-error).
- **A generic component's tag infers its type arguments** ([#387](https://github.com/vuka-lang/vuka/issues/387)).
  `<components.DataTable data={orders()}>` is a
  `DataTable[entities.Order]` when its `Data TableData[T]` is set to a
  `TableData[entities.Order]`, as Go infers a call's: through slices,
  pointers, maps, funcs and nested generic types, untyped constants
  taking their default type. A scoped slot's `let` is the inferred type,
  and the editor's hover says so. Type arguments the tag writes win; an
  attribute contradicting them, two attributes disagreeing, or a type
  parameter nothing gives is [E0181](/errors/E0181), which names the
  parameter, the prop that would give it and the explicit tag.
- **A template's script can be a file beside it** ([#356](https://github.com/vuka-lang/vuka/issues/356)).
  `orders.vuka.html` can be markup alone, with the imports only its markup
  uses above it, and `orders.go` or `orders.vuka` beside it declares the
  package, the struct, its hooks and methods. The markup reads the struct's
  fields, methods and the script file's imports as it reads an inline
  script's. A `.go` script file is plain Go — gopls reads it as it is — so it
  has no decorators and its server state isn't tracked; a `.vuka` one keeps
  the decorators (`@ui.Mount`, `@ui.Bind`) and change tracking. A struct
  declared in both is [E0174](/errors/E0174); the editor moves a script out
  and back. `vuka fmt` leaves a file of markup alone without a package
  clause. See [Keeping the Script in a File Beside the
  Markup](/ui/templates#script-file).

- **Slots in the editor** ([#390](https://github.com/vuka-lang/vuka/issues/390)).
  `<slot:` completes the component's slots with their doc comments, but
  those its tag already fills; hover on `<slot:footer>` shows the field, its
  doc and a scoped slot's `let` types; go to definition opens the field.
  It works alike for the app's components, a library's and a templ
  component's. A slot a component doesn't have is now
  [E0106](/errors/E0106) with did-you-mean for every component,
  `<ui.Await>` and `<ui.Suspense>` included (they reported it as
  [E0370](/errors/E0370) and [E0351](/errors/E0351)). See
  [Editors](/tools/editors). In a repeated slot's tag (`<slot:column>`)
  completion offers the element's fields and `let`, not an element's HTML
  attributes, and hover on one shows the field; its `let` values hover
  with the inferred type and the element's func named; inside it,
  `<slot:` lists the element's slots.

### Live pages

- **Deferred fields on pages and components rendered by their own markup.**
  `@ui.Defer("group")` on a field and `@ui.Loads("group")` on its loader,
  which only a page backed by its island honoured, work on any live page or
  component: the first render goes out without the group, its loader runs
  once the socket has joined (on a copy, each group on its own goroutine),
  and the page is patched when it returns. The markup shows a placeholder
  while `Loading("stats")` is true, and the error `LoadErr("stats")` gives
  if the loader failed; a group the component doesn't defer fails the render
  ([E0325](/errors/E0325)). An embedded component's groups load too, when
  the render that mounts it is sent, and its deferred fields are its own: its
  tag never sets them. A navigation away ends unfinished loads, a patch keeps
  them. Rendered without a live session (`ui.String`, a test) or for a form
  posted without script, a component loads its groups before it renders. See
  [Deferred Fields](/ui/stateful#deferred-fields).
- **`<ui.Await key="orders">` shows a deferred group**
  ([#355](https://github.com/vuka-lang/vuka/issues/355)). Its
  `<slot:pending>` shows while the group loads, its `<slot:error>` once the
  loader failed — `let={err}` names the error — and its content once the
  group's fields are set; the content runs only then. It stands for the
  `if Loading(…) / else if LoadErr(…) != nil / else` branches and renders
  and patches as they do. A slot left out shows the app's default,
  `ui.SetAwaitDefaults`, else what a `<ui.Suspense>` shows. A key naming no
  group of the component is a compile error ([E0325](/errors/E0325)) with
  the nearest group, the editor completes keys, and a misplaced
  `<ui.Await>` is [E0370](/errors/E0370). Needs ui at the release's
  version. See [Showing a Group](/ui/stateful#await).
- **`vuka vet`, the editor and vukavet check them.** A deferred field marked
  `@ui.Bind` or `@ui.URL` ([E0323](/errors/E0323)) and a group without a
  loader ([E0324](/errors/E0324)) are reported for these components as for
  islands, and fail the component's mount.
- **Streams: `ui.Stream[T]`, a list a live page sends and forgets.** An
  unexported field whose `Insert`, `Prepend`, `InsertAt`, `Delete`, `Reset`
  and `Limit` queue operations the next reply carries; the browser applies
  each batch once, by the rows' `key`, and the session drops the rows once
  the reply is written — 4.2 KB per connection for a 1,000-row stream
  against 940 KB for a keyed slice. The container is an element whose only
  content is a loop over `Rows()` (`List` in Go); `Limit(n)` caps the rows
  the browser keeps, `.TrimStart()`/`.TrimEnd()` fixing the end it trims.
  The container's `onViewportTop` and `onViewportBottom` fire with the edge
  row's key for infinite scroll in either direction, with scroll anchoring
  and focus hand-off. A row's handlers are pushes of the owner's methods,
  `ui.JS.Push(Remove, m.ID)`, and a `<ui.Form for>` in a row submits with
  `ui.JS.Push(Rename, t.ID)`, its errors coming back as the form's report.
  `livetest.Client.Stream`, `Viewport` and `Reconnect` drive one in tests;
  [E0353](/errors/E0353)–[E0363](/errors/E0363) check the rules. Needs ui
  at the release's version. See [Streams](/web/streams).

### Client state

- **`ui.Derived`: browser values computed from states**
  ([#367](https://github.com/vuka-lang/vuka/issues/367)). A field
  `total ui.Derived[int] @ui.From(count * price)` is read in markup as a
  state is, `{total}`, `class:over={total > 100}`. The browser computes it
  again when a state it reads changes, once per batch of writes, and keeps
  it by key: what reads it follows only when its value changed, and a
  Derived may read another. The server renders it with the same expression
  over the states' initial values. A Derived declared wrong — without a
  `@ui.From`, reading no state or a prop, reading itself through others —
  is [E0176](/errors/E0176), with the cycle's path and the nearest field
  for a misspelt name; writing one is [E0177](/errors/E0177). `*` joins the
  operators the browser runs. A component script reads one with
  `state('total')`, typed read only. Needs ui and web at the release's
  version. See [Derived Values](/ui/state#derived).

- **Watching state** ([#368](https://github.com/vuka-lang/vuka/issues/368)).
  A script's `state('tab').watch((now, was) => …)` runs after the page
  shows each write, with the value before, never on a render or a patch;
  watches writing each other's states in a loop are cut after ten rounds
  with a warning naming them. On a live component,
  `tab ui.State[string] @ui.Notify(OnTab)` calls `OnTab` with each value
  the browser writes (not the server's own writes), paced with
  `.Debounce(d)` or `.Throttle(d)`; a misplaced or mistyped one is
  [E0178](/errors/E0178). Needs ui and web at the release's version. See
  [Watching State](/ui/state#watching).

- **Kept and shared state** ([#370](https://github.com/vuka-lang/vuka/issues/370)).
  `theme ui.State[string] @ui.Keep("theme")` keeps a state in
  localStorage: the stored value wins over the rendered one at load, every
  write is stored, and a browser refusing storage leaves a plain state.
  `@ui.Shared` sends a state's writes to the page's other tabs over a
  BroadcastChannel, applied there as their own writes (their watches run).
  A key that isn't a constant or names two fields, or a value JSON can't
  hold, is [E0179](/errors/E0179). Kept values are client data: never trust
  them on the server. Needs ui and web at the release's version. See
  [Keeping State](/ui/state#keep).

- **Optimistic writes** ([#369](https://github.com/vuka-lang/vuka/issues/369)).
  `onClick.optimistic={liked = !liked; Like(id)}` makes the handler's state
  writes predictions of its push: an error reply puts them back, last
  first, before the error shows, and optimistic pushes in flight put back
  only their own. Plain pushes keep their writes as before. `.optimistic`
  on a handler writing no state before a push is [E0173](/errors/E0173);
  `ui.JS.Optimistic()` is the Go form. Needs ui and web at the release's
  version. See [Optimistic Writes](/ui/state#optimistic).

- **`show={…}` with transitions** ([#371](https://github.com/vuka-lang/vuka/issues/371)).
  `<div show={open} transition={ui.Fade(150*time.Millisecond)}>` hides
  the element while the value doesn't hold, animating the change: enter
  classes or styles as it shows, the leave waited for before it is hidden.
  `ui.Fade`, `ui.Scale`, `ui.Slide(side, d)` and `ui.Animate(d,
  ui.Enter(…), ui.Leave(…))` for your classes; a change mid-way settles to
  the newest; the first render, server renders and reduced motion apply
  it at once. A `show` that isn't a bool, or a `transition` without one,
  is [E0180](/errors/E0180). Needs ui and web at the release's version.
  See [Showing and Hiding](/ui/state#show).

- **The toolbar's States panel** ([#372](https://github.com/vuka-lang/vuka/issues/372)).
  The development toolbar lists each component instance's `ui.State` and
  `ui.Derived` fields with their values, live, flashing each write with
  the event that made it; a state's value is edited in place, written as
  an event's write is. In development only: production builds name no
  states and serve no toolbar. See [States](/web/toolbar#states).
- **The registry's overlays follow browser state** ([#385](https://github.com/vuka-lang/vuka/issues/385)).
  `<design.Dialog show={open}>` is shown while the page's `ui.State[bool]`
  holds: anything writing it shows or hides the dialog, and Escape, the
  backdrop and the close button write `false` back. Showing fades and
  scales it in (none under reduced motion), focuses its first control and
  gives the focus back when hidden, a watch that runs however the state
  was written. `open={…}` (a server bool) and `OpenDialog`/`CloseDialog`
  keep working; the commands now write the dialog's own state. Tabs take a
  `ui.State[string]` as `value` and switch in the browser, on any page;
  they no longer keep the tab on the server. A new Dropdown Menu
  (`vuka ui add dropdown-menu`) takes `show` the same way, with arrow-key
  navigation and a click outside closing it. Button's `onClick` takes
  statements: `<design.Button onClick={open = true}>`. A vendored copy is
  the app's; `vuka ui diff dialog` shows the change. See
  [Dialog](/ui/components/dialog).

### Component Classes

- **`ui.Variants`, a component's classes by its props**
  ([#357](https://github.com/vuka-lang/vuka/issues/357)), as cva writes
  them: `Base`, the classes each value of each variant adds and the
  `Defaults`; `alert.Class("tone", Tone, "class", Class)` is the classes for
  a tag's props, so `<Alert tone="error">` needs no class string. A name
  that isn't a variant or a value it doesn't have fails the render
  ([E0371](/errors/E0371)) with the nearest one; vukavet's `variants` check
  reports it in the source, a tag's attribute included, and the editor
  completes a tag's attribute with the variant's values.
- **`ui.MergeClasses` merges Tailwind utilities, a later one winning in its
  group**: padding, margin, sizing, colours, display, position, typography,
  borders and radius, flex and grid, effects; only under the same variants,
  a side refining its whole. Cached by its input. See
  [Component Classes](/ui/classes).
- **A caller's `class` wins over a kit component's own utilities**
  (behaviour change). `<ui.Skeleton class="rounded-full">` replaces the
  bone's `rounded-md` instead of adding to it; classes that aren't
  Tailwind's, the kit's `vk-` ones, are kept as before. Needs ui at the
  release's version.

### The ORM

- **`Indexes`, `Checks` and `Generated` on `orm.Base`.** The base declares
  none, so the methods show in completion and its docs; a model's own, with
  either receiver, overrides them as before, and a struct the model embeds
  still declares them by its own ([Embedding](/orm/models#embedding)).
  Needs orm at the release's version.
- **A method named like an ORM hook with another signature** —
  `Indexes() []orm.IndexKey`, `BeforeSave()` without its context and error —
  is ignored by the ORM. vukavet's `ormhooks` check and the editor report it
  ([W0503](/errors/W0503)), with the signature the orm the app requires
  declares.

### The vuka command

- **`vuka mod tidy` sees the Go vuka generates** ([#330](https://github.com/vuka-lang/vuka/issues/330)).
  It transpiles the module as `vuka build` does and runs `go mod tidy` in a
  temporary copy holding that Go as files, so requirements only the
  runtime, the orm's typed fields, route tables, URL helpers or call
  adapters need are kept; only `go.mod` and `go.sum` are written back, and
  the requirements added and removed are printed. `-check` fails when they
  aren't tidy, writing nothing; `-e`, `-v`, `-go` and `-compat` pass through
  ([Tidying go.mod](/tools/cli#mod-tidy)).
- **`vuka ui upgrade` takes a library's components to a new version,
  keeping your edits** ([#362](https://github.com/vuka-lang/vuka/issues/362)).
  Each file is merged three ways — the library's at the version
  `[ui.sources]` records, at the version `vuka ui add` takes now, and
  yours — so a change only the library made is taken, yours stay, and
  changes both made to the same lines are conflicts marked `<<<<<<<
  yours` / `=======` / `>>>>>>>` in the file. A component with conflicts
  keeps its old version in `[ui.sources]` (and is noted in
  `[ui.upgrading]`) until they are resolved and `vuka ui upgrade` runs
  again. `--check` lists the components with changes upstream and the
  files you edited, changing nothing, and fails when there are changes to
  take ([Keeping Up](/ui/vendored#upgrade)).
- **Themes for the vendored components** ([#363](https://github.com/vuka-lang/vuka/issues/363)).
  `vuka ui theme <name>` writes a base palette — `neutral`, `zinc`, `slate`,
  `stone`, `gray`, `blue`, as shadcn's — into the design tokens, light and
  dark, and `vuka ui init --theme <name>` writes the tokens with one. Only
  the block `vuka ui init` wrote changes, a token you gave a value of your
  own keeps it, and `[ui] theme` records the choice
  ([Themes](/ui/vendored#themes)).
- **`vuka vet` warns of a vendored component drawn with a token no stylesheet
  defines** ([W0601](/errors/W0601)): a `var(--name)`, a colour utility
  (`bg-background`) or `bg-(--name)` the build's stylesheets don't declare
  renders unstyled; the warning names the stylesheet expected to define it
  and the nearest token defined ([Undefined Tokens](/ui/vendored#undefined-tokens)).
- **`vuka ui list <component>` prints what a component takes** ([#366](https://github.com/vuka-lang/vuka/issues/366)):
  its attributes and types, the values each variant takes (its type's
  constants, or its `ui.Variants` values), the attributes' docs, its
  children, slots and events, from the registry's source, or a library's
  (`vuka ui list shadcn-templ/dialog`) at the version the app has it
  ([What a Component Takes](/ui/vendored#component-doc)). Hover on a
  component's tag shows the values and events too, and works on a templ
  library's components, read from their `.templ` files.
- **`[ui] icons` draws a library's components with the app's icons** ([#365](https://github.com/vuka-lang/vuka/issues/365)).
  A `[ui.icons.<set>]` table maps icon roles (`close`, `check`,
  `chevron-down`…) to the app's icon functions, and `vuka ui add` writes the
  library's components calling them in place of the library's icons; a role
  the set doesn't map keeps the library's, with a note. `vuka ui diff` and
  `vuka ui upgrade` compare against the files as written with the set, so
  swapped icons are no local edit ([Icons](/ui/vendored#icons)).

- **The registry's Button, Badge and Alert are drawn with `ui.Variants`** ([#364](https://github.com/vuka-lang/vuka/issues/364)):
  each variant's classes are data, merged with the caller's `class` last, so
  `class` always wins and the editor completes `variant="…"`. They need ui
  at the release's version. **`vuka vet` warns of a component that drops
  its caller's attributes or classes** ([W0602](/errors/W0602)): `Attrs`
  spread on no element or on another than the one its events are on, or
  `Class` not merged last; the registry is checked for it as it is built
  ([Components That Pass On](/ui/vendored#forwarding)).

### Editors

- **Zed reads Vuka with Vuka's own grammars.** `grammars/tree-sitter-vuka`
  holds two tree-sitter grammars: `vuka`, tree-sitter-go with `?`,
  `match`/`case` and guards, `enum`, `decorator`, attributes (on
  declarations, fields and parameters), statics and markup with its holes and
  blocks; and `vuka_html`, a shape's Go header or `<script lang="go">`, its
  markup, holes, statement lines and scripts. The Zed extension highlights
  `.vuka` and `.vuka.html` files with them in place of Go's and HTML's, and
  injects TypeScript and CSS into scripts and styles
  ([Zed](/tools/editors#zed)).
- **The Zed extension does what the VS Code extension does, where Zed lets
  it.** `vuka lsp` serves both languages; markup tags close as you type;
  brackets, comments (`{/* */}` in markup), indentation, outline and text
  objects follow each language; the VS Code extension's snippets; run buttons
  on tests and `vuka run -watch`, `vuka test` and `vuka routes` tasks;
  semantic token rules for a shape's props, state, events and components; the
  TypeScript server for `<script lang="ts">`, installed with Zed's Node. It
  finds `vuka` as GoLand does: the setting, `go tool vuka` when `go.mod`
  declares it, `PATH`, `$GOBIN`, `$GOPATH/bin`, `~/go/bin`, and says where it
  looked when it can't. **Extract Component** and the version in the status
  bar stay VS Code's: Zed has no prompt or status item for an extension.

- **`vuka ui add` no longer refuses the registry's newer components in an
  app tracking main.** Button, Badge, Alert, Tabs, Dialog and Dropdown Menu
  required ui v2.17.0, a version not yet tagged, which every pseudo-version
  of ui's main sorts below; they now require the pseudo-version of the ui
  commit that added what they use, the `go get` vuka ui add suggests names
  that exact version, versions compare as the go command orders them, and a
  test checks each requirement resolves and is no newer than ui's main.

### Fixes

- A live page or component whose only unexported fields are browser states
  it reads, passes to a child's state field or sets from events (and
  streams) no longer fails to build with ui's `uigen` "imported and not
  used": the generated Go imports it only when it calls it. A build error about an import only the generated Go has is placed at
  the file's package clause and says so, never at one of the file's own
  imports.

## v2.16.1 — 2026-11-01

### Breaking

This patch release breaks the compatibility promise on purpose, for the one
change listed here. It follows v2.16.0 within the week because the build cache
was filling disks.

- **`User{}.Objects()` is gone** ([orm#27](https://github.com/vuka-lang/orm/issues/27)).
  The method's signature made every package reaching a model compile
  `Manager[T]` and `QuerySet[T]` for it.

  **What to do:** in plain Go, write `orm.Objects[User]()`, or
  `orm.Objects[User](schema)` for `User{}.Objects(schema)`. `Post.Objects` in
  `.vuka` files is unchanged.

### Build Size

- **The ORM costs importers far less.** `Model[T]` no longer reaches
  `Manager[T]` or `QuerySet[T]`, whose APIs are unchanged, so a package that
  only imports a models package doesn't compile generic ORM code for every model.
  An app with 65 models needed no source edits:

  | Go build cache growth | Before | After |
  |---|---|---|
  | Cold build | 1,655 MB | 1,201 MB |
  | Editing the models package's API | 1,239 MB | 786 MB |
  | Editing a function body in it | 862 MB | 557 MB |
  | Editing one module's body | 67 MB | 36 MB |

  `orm.M2M[T]` still reaches `QuerySet[T]`, so a model with one still costs
  more.

- **Go's build cache keeps under a size limit** ([#305](https://github.com/vuka-lang/vuka/issues/305)).
  `vuka build`, `run`, `test`, `vet`, `install` and `lsp` hold `GOCACHE` to
  10 GB, removing what was used longest ago. `VUKA_GOCACHE_MAX` sets the limit
  or turns it off. See [the command line](/tools/cli).

### Development Toolbar

- **The handle stays on screen during a build.** It used to slide off the edge
  until hovered, so a running or failed build couldn't be read at a glance. It
  slides back once the build is ok.

## v2.16.0 — 2026-11-01

### Breaking

This release breaks the compatibility promise on purpose, for the changes listed
here.

- **A pushed handler method is an error**
  ([#266](https://github.com/vuka-lang/vuka/issues/266)). A `Push` or `Options`
  step naming a page's `Post`, `Put`, `Patch` or `Delete` also gave the page that
  HTTP route, without the signed step a push carries. It's now
  [E0709](/errors/E0709).

  **What to do:** rename the method (`Remove`, `Save`, …) and its uses. There's
  nothing for `vuka upgrade` to rewrite, because only you know whether the route
  was meant. If it was, keep the method and push another method that calls it.

- **`ui.Live` is the only way to be live**
  ([#264](https://github.com/vuka-lang/vuka/issues/264)). A rename could add a
  socket and server memory per visitor with nothing in the file showing it. A
  hook, or an exported method sent as an event, without `ui.Live` no longer
  builds: it's [E0169](/errors/E0169).

  **What to do:** run `vuka fix explicit-live`, which `vuka upgrade` runs too.
  It embeds `ui.Live` in each such struct, and those pages behave as before.

  **What changes at run time:** a page live only because of an exported
  `onSubmit` on `<ui.Form for={…}>` now posts over HTTP like an unexported one,
  so the fix leaves it alone and it opens no socket. Its handler can't keep
  changes to the page's fields any more; if yours relies on that, embed `ui.Live`.

### Live pages

- **A handler's id goes by its nearest `key`**
  ([#291](https://github.com/vuka-lang/vuka/issues/291)): `c1:row-42:0`, not its
  place among the render's handlers. Inserting a row at the top of 1,000 keyed
  rows with two handlers each replied 79,084 bytes on protocol v2; it replies 197.
  And a click sent just before a patch reaches its row, or fails as a no-handler
  error when the row is gone, where it could reach another row. Handlers
  outside a key, and those of a list without keys, keep their numbers, which now
  don't count the keyed rows. Nothing changes in an app, unless a test of its
  hard-codes such a row's id or matches ids with a pattern like `c\d+:\d+`: read
  it from the page (`livetest`'s `Attr`).
  [Known Limits](/ui/live#known-limits) says what duplicate keys do.
### Command line

- **`vuka build -islands`** ([#271](https://github.com/vuka-lang/vuka/issues/271)).
  It replaces `vuka build-islands`, which still works and says it's deprecated.
  Change `//go:generate go tool vuka build-islands` when convenient.

### Source files

- **A `.vuka.html` file can declare helper structs**
  ([#270](https://github.com/vuka-lang/vuka/issues/270)). A file declaring several
  structs renders the one named after it: `orders.vuka.html` renders `Orders`,
  `order-row.vuka.html` and `order_row.vuka.html` `OrderRow`, `[id].vuka.html`
  `Id` or `ID` (case and separators don't count). The others are types of the
  package and nothing more, so a struct no longer needs a `.go` file beside the
  page just because it has no markup. A file declaring one struct behaves as it
  did: `pages/index.vuka.html` can keep rendering `Home`. Several structs and none
  so named is still [E0147](/errors/E0147), which now names the struct expected,
  never "declared nowhere" ([#132](https://github.com/vuka-lang/vuka/issues/132)).
  `transpile.ParseShapeFile` takes the file's name; `ParseShape`, which has none,
  reports E0147 for several structs.
- **Everything `.vuka` allows works in `<script lang="go">`**
  ([#270](https://github.com/vuka-lang/vuka/issues/270)). The script already
  compiled as `.vuka`, for `?`, match, Result and Option. What read it for its
  struct stopped short on some of the rest. These now work above or beside the
  struct: payload enums, decorator declarations and aliases, static fields,
  `func T.New`, a line of Go starting with `<` (a receive, a raw string), and a
  `type (…)` group after a func. Errors, `vuka vet`, `vuka fmt` and the language
  server report at the place in the `.vuka.html` file. Markup in a script is
  [E0151](/errors/E0151) at its tag, never the page "declared nowhere", and a
  script reported broken (E0151, E0156, E0157) no longer adds E0142.

### Diagnostics

- **W0113 no longer fires on state a live page embeds**
  ([#262](https://github.com/vuka-lang/vuka/issues/262)). A component holding a
  pointer to a type a live page embeds runs that type's methods on the page's
  own state, over its socket, so nothing is lost. The compiler only recognised
  methods promoted through embedding. The message now also says "on a page that
  isn't live" as a condition, since the compiler can't see which page renders a
  component.

### Templates

- **A markup local can be read in an event attribute**
  ([#268](https://github.com/vuka-lang/vuka/issues/268)). `at := p.calc()`
  followed by `onClick={jump(at-1)}` failed with `mismatched types func() int
  and untyped int`, while `disabled={at == 1}` beside it compiled. Event
  attributes read a lazy binding like any other attribute now.

### Documentation

- **One table for what fields and methods mean**
  ([#265](https://github.com/vuka-lang/vuka/issues/265)). `docs/ui/index.md`
  now lists every kind of field and method and what decides it, including the
  ones that make a struct live and the names vuka gives meaning to.

- **"Live" everywhere**
  ([#267](https://github.com/vuka-lang/vuka/issues/267)). The docs and messages
  said live, stateful and stateless for the same two ideas. They now say live
  and not live. Go API names such as `ui.Stateful` and the `/ui/stateful` page's
  URL are unchanged.

### Frontends

- **Apps from `vuka new --islands` answer unknown paths with a 404**
  ([#273](https://github.com/vuka-lang/vuka/issues/273)). The stub
  `web/dist/index.html`, there so `go:embed` has a file, counted as a
  single-page app's shell, so every unknown path was a 200 with a blank page.
  `web.Frontend` now treats that exact stub as no page, with no change to the
  app, and you can drop a `web.FrontendAt` added to work around it. A real
  `index.html` keeps its fallback.

### Maintainers

- **The orm is released with the set**
  ([#272](https://github.com/vuka-lang/vuka/issues/272)). `vuka release` tags
  `github.com/vuka-lang/orm/v2` right after the set, under the same version,
  and keeps `ormVersion` in step. An app on an older orm moves to it on its next
  `vuka upgrade`, as it does when a new orm comes out today.

### Build reports

- **A Go file the parser gave up on is reported, not a panic**
  ([#259](https://github.com/vuka-lang/vuka/issues/259)). `vuka build`, `vet`,
  `test` and `run` crashed with a nil dereference while reporting a failed
  transpile when a package in the report had a broken package clause or too
  many syntax errors, hand-written or generated. The crash hid both that error
  and the one that failed the build. The file now gets a normal diagnostic with
  the parser's message.

### Folder routes

- **A page's `Load` that never runs, and a pushed handler method, are reported**
  ([#266](https://github.com/vuka-lang/vuka/issues/266)). A plain page's `Load`
  silently did nothing: layouts and guards have one, pages don't. It's now
  [W0704](/errors/W0704), unless your own code calls it. A `Push` or `Options`
  step naming a page's `Post`, `Put`, `Patch` or `Delete` added that HTTP route
  without saying so. It no longer builds: see [Breaking](#breaking).

- **Every command keeps `pages/route.go` current**
  ([#269](https://github.com/vuka-lang/vuka/issues/269)). Only `vuka run`
  wrote it and `pages/urls/urls_gen.go`, so after `vuka build`, `test` or
  `vet` an editor and plain Go tools saw old routes, or none on a fresh
  checkout. All of them write the two files now, when their text changes,
  unless git tracks them: a committed file stays for `vuka gen -inplace`, and
  `vuka gen -inplace -check` still reports it as stale.

- **An endpoint in a folder's `index.vuka` no longer breaks the package
  `urls`** ([#258](https://github.com/vuka-lang/vuka/issues/258)). Below
  `pages/`, it made the stub of `urls` the pages are transpiled with invalid
  Go. A build with nothing else wrong passed, but any error in a page importing
  `urls` was reported as `urls_gen.go: syntax error: unexpected :`, in a file
  you didn't write. The endpoint serves the folder's path and the folder's
  `Path()` is that path, with or without a parameter or route group in the
  folder's path. `GET` beside an `index.vuka.html` is still
  [E0701](/errors/E0701), whose help now names the function and the page.

### Build cache

- **vuka's cache directory stays bounded**
  ([#255](https://github.com/vuka-lang/vuka/issues/255)). The orm tool is
  now one binary per orm, dependency and Go version instead of one per
  project path and `go.mod`, so a project's temp copies stop adding 8 MB
  each, and a build that finds the binary skips `go build`. At most once a
  day a build trims the cache in the background: anything unused for two
  weeks goes, the orm tool keeps eight binaries, and transpiled packages
  keep to 2 GB. Binaries and export data are renamed into place, so an
  interrupted or concurrent vuka can't leave a partial one. Binaries under
  the old keys go at the first trim.

### Development

- **`vuka build -h` is help, not a build**
  ([#263](https://github.com/vuka-lang/vuka/issues/263)). `build`, `test`,
  `vet` and `install` transpiled the module and built its islands before
  printing the go command's usage, and failed outside a module. A help flag
  is now answered first, as `run`'s already was.

- **Any number of tabs of a development app works**
  ([#254](https://github.com/vuka-lang/vuka/issues/254)). Each tab held up to
  three event streams open (`/_vuka/c/events`, `/_vuka/app-css`,
  `/_vuka/toolbar/build`), so 2-3 tabs used up the browser's six HTTP/1.1
  connections per host and every later request queued: page loads, images,
  fetches. A tab now holds one WebSocket, `/_vuka/dev`, which doesn't count
  against that limit, for the component modules, the stylesheet and the build
  state. It reconnects with backoff when the app restarts and refuses pages of
  other origins, `LiveOrigins` included. `/_vuka/c/events` and `/_vuka/app-css`
  are gone; `GET /_vuka/toolbar/build` now always answers JSON, whatever the
  `Accept` header. A production app holds none of this. A development server
  behind a proxy has to pass on the `Host` header for the tooling to connect.

### Components and islands

- **A module that fails to load is tried again.** A component's or island's
  module that didn't arrive, as during a restart or a network failure, is tried
  up to five more times over about 8 seconds under a `?vk-retry=N` URL, since a
  browser keeps a failed import's answer. This applies in production too. A
  module that arrived and threw isn't tried again.

### Live performance

- **A method passed as a prop no longer re-renders its child**
  ([#287](https://github.com/vuka-lang/vuka/issues/287)). `<OrderRow
  onCancel={p.Cancel} />` used to count as changed on every render, so a list of
  1,000 tracked rows rendered all 1,000 with its parent. The compiler now records
  the method and its receiver, and the same one counts as unchanged. A child
  whose render calls the func still renders with its parent, and a closure still
  counts as changed. On 1,000 rows: 0 rows rendered per parent event instead of
  1,000, 1.1 ms instead of 2.4 ms.
- **A burst of queries no longer waits on reopened connections**
  ([#290](https://github.com/vuka-lang/vuka/issues/290)). The ORM's pool kept 5
  idle connections of 20 open, so extras closed on release and reopened on the
  next burst. That was the tail of live pages under load. `MaxIdle` now defaults
  to `MaxOpen`, and a `pool_max_idle` you set stays. Quiet periods can now hold up
  to `MaxOpen` connections open per process until `MaxLifetime`, so with several
  replicas or a low `max_connections`, check that replicas × `pool_max` fits. At 10,000 sockets and
  2,000 events/s on one laptop shared with other work: p99 7-8 ms in the quieter
  runs with 20 kept (one run reached 100 ms, unexplained so far), against 337 ms and
  1,025 ms with 5.
- **`examples/loadtest` in web** is a repeatable load test of live pages, with
  profiles.
- **A connection's first `LiveCheck` comes at a random point of the period**, so
  pages opened together don't check together. Each page is still checked once per
  `LiveCheckEvery`. It has no measured benefit: with every check in step, 10,000
  sockets showed no tail. It's a small change kept as protection, not a fix.
- **An idle page can release part of its memory: `web.LiveTrimAfter(d)`, off by
  default.** It releases a page's shadows after d without activity, until its next
  event or broadcast, and replies don't change. It's opt-in because the gain is
  modest (10,000 idle sockets, one run each: 148 KB per socket instead of 162 KB,
  681 MB live heap instead of 796 MB), a mistake in it would be a silently wrong
  update, and it hasn't yet run on a real page.

## v2.15.0 — 2026-10-31

### JS commands

- **`ui.JS.Push` is one verb: stateful or stateless, with its result put
  `Into` a target** ([#252](https://github.com/vuka-lang/vuka/issues/252)).
  On a live page a push runs on the instance over its socket; on a page
  that isn't live it now runs on a fresh copy of the page over HTTP, a
  `POST` carrying the CSRF token, instead of doing nothing. `ui.Read()`
  makes it a `GET`, on a live page too, and `ui.Cache(d)` lets the browser
  keep the reply. Arguments are positional: Go values and element reads
  (`ui.This.Value()`), a read's text converted to the parameter's type,
  options told apart by type; one struct parameter given no argument takes
  the enclosing form's fields. A handler may return `[]ui.Option`,
  `[]ui.OptionGroup`, a `ui.Node` (with `ui.Append()`, `ui.Prepend()`), a
  scalar, a struct filling form controls, or `ui.Commands`, applied
  `.Into(target)`; on a live page it stays until the server renders that
  place differently. `ui.LoadError` reads a failure's message in
  `OnError`. No annotation: the compiler registers each method a page calls
  over HTTP and checks the step ([E0168](/errors/E0168)); only those methods
  can be called, and only from the page rendering the step (its reference
  is signed for the page's route). The page's guards and the app's
  middleware run, not its `Load`. New warnings: [W0113](/errors/W0113), a
  handler assigning the fields of a copy that is thrown away;
  [W0114](/errors/W0114), a read naming a method that writes. See
  [Pushing to the Server](/ui/js#push).


  **Upgrade note:** a `.vuka.html` page or component whose only server call
  was a `Push` or `Options` step of a method used to go live for it; it now
  stays static and calls the method over HTTP on a fresh copy. If the method
  relies on the page's fields between events, embed `ui.Live`, as
  `onClick={Method}` or a hook still does for you. W0113 points at a method
  assigning those fields; a method only reading them gets no warning and
  sees their zero values, so check those by hand.
- **`ui.JS.Options` loads a select's options from a page method**
  ([#248](https://github.com/vuka-lang/vuka/issues/248)), as shorthand for
  `Push(method, args…, ui.Read()).Into(target)`: a placeholder is kept, a
  `ui.OptionGroup` is an `<optgroup>`, the value stays while it is offered,
  else it is cleared, and `change` fires. See
  [Loading Options](/ui/js#options).
- **`SetValue` takes reads** of other fields — `ui.Sel("#bill-city").Value()`,
  `ui.This.Checked()` — and bools, besides strings, and chooses a select's
  option of that value ([Setting Values](/ui/js#set-value)).

### Forms

- **Dependent choices over HTTP.** On a page that isn't live, a form's
  check now carries the choices of the fields depending on others
  (`depends:`), and the runtime puts them in their selects: `depends:` and
  `<Field>Choices` work the same with or without a connection
  ([forms](/ui/forms#http)). `ui.FormReport` gains `Choices`.

### Fixes

- **An event's call returning an error runs on the event, not as the page
  renders.** `onClick={p.Remove(ctx, item.ID)}`, with `Remove` returning an
  error, was evaluated while the page rendered and its error taken for the
  handler, so the call ran on every render and the click did nothing. A
  call with no result or only an error is now the handler, as a call with
  no result already was, and a `ctx` it names is the event's context, not
  the finished render's. An error value given to an event is E0107.
- **A blocked submit keeps its errors**
  ([web#59](https://github.com/vuka-lang/web/issues/59)). On an HTTP form with
  browser checks, a field's check sent as the visitor clicked submit could
  answer after the browser had blocked that submit, and its reply removed
  the errors and the summary. Such a reply is now ignored.

## v2.14.0 — 2026-10-31

### Security

- **A form's values are no longer written into a page's props**
  ([#229](https://github.com/vuka-lang/vuka/issues/229)). A page or
  component with a script of its own writes its exported fields on its
  root as `data-vk-p`, in the page's HTML and in every live patch; a form
  is an exported field, so what the visitor typed — passwords included —
  was in both. Now a form (a field embedding `ui.FormState`, or a
  `ui.FormOf`) is never a prop, nor is a field tagged `input:"password"`,
  `"new-password"`, `"current-password"` or `"one-time-code"`, at any depth
  of a prop's type; island props leave the same fields out. The generated
  script types (`.vuka/vuka-component.d.ts`) drop them too. A script reads
  a form's values from its fields. Upgrade if a page holding a form has a
  `<script lang="ts">`.

### GraphQL

- **A GraphQL argument's Go type says whether it is required**
  (behaviour change). A parameter of a value type is a non-null argument —
  `categoryId int` is `categoryId: Int!`, `in NewPet` is `in: NewPet!`,
  `ids []int64` is `ids: [ID!]!` — and a pointer an optional one, `first
  *int` is `first: Int`, as a field's type already said for its result. A
  request leaving out a required argument, or giving it null, is refused
  before anything runs (`GRAPHQL_VALIDATION_FAILED`). Earlier releases made
  every argument nullable and gave a value parameter its zero value.
  ([Nullability](/web/graphql#nullability), [#228](https://github.com/vuka-lang/vuka/issues/228))
- **Nullable lists and lists of nullable items.** A pointer to a slice is a
  nullable list, `*[]Product` is `[Product!]` (nil is null, an empty slice
  `[]`), and a slice of pointers a list of nullable items, of scalars too:
  `[]*int` is `[Int]!`, `*[]*int` is `[Int]`, as results, fields and
  arguments; an input field `[]*int` tells a null item from a zero one.
  Both were compile errors ([E0802](/errors/E0802)). The runtime's
  `graphql.ListOfPtr` lists a slice of pointers.
- **An argument's attributes go before its parameter**: `func Orders(ctx
  context.Context, @graphql.Arg("cursor") after *string, @graphql.AsInt
  shelfID int)`. `@graphql.AsID`, `@graphql.AsInt` and `@graphql.AsString`
  take no names there, `@graphql.Arg` only the argument's
  (`graphql.Param.Arg` in the generated Go). The form above the function,
  naming the parameters, still works; `vuka vet` and the editor warn about
  it ([W0803](/errors/W0803)), with a quick fix, and `vuka fix
  graphql-params` moves them all. A function carrying only these
  attributes is no longer wrapped as a decorated one.
  ([Arguments](/web/graphql#arguments))

- **`Option[T]` is a nullable `T` in GraphQL and JSON**
  ([#233](https://github.com/vuka-lang/vuka/issues/233)). As a field,
  result, argument, input field or list item, `Option[string]` is `String`
  and `[]Option[int]` is `[Int]`: None is null, and an input left out or
  null binds None. `Option[NewPet]` is an optional input object. The tags
  and the ID rule apply to the value it holds; the runtime adds
  `graphql.OptionValue`, `GetOption`, `AsOption` and `ListOfOption`.
  ([Nullability](/web/graphql#nullability))

### Language

- **An `Option` is its value or `null` in JSON** (fix): `MarshalJSON` and
  `UnmarshalJSON` write and read the value or `null`, and `IsZero` lets
  `omitzero` leave a None out. An `Option` used to encode as `{}` and
  decode as None, losing its value. ([Option in JSON](/features/result-option#option-json))

### Web

- **CORS for a route prefix: `web.CORS(prefix, web.CORSConfig{…})`**
  (vuka#235). Preflights under the prefix are answered `204` before
  routing, middleware, gates and the cross-origin check; every answer
  there carries `Vary: Origin`, and a listed origin's
  `Access-Control-Allow-Origin` (exact matching, `web.AnyOrigin` for any).
  Defaults: `GET, HEAD, POST`, `Content-Type` (and `Authorization` under a
  token-only prefix), a 5-minute `MaxAge`. `web.AnyHeader` answers with the
  headers a preflight asks for, `Authorization` included, which a literal
  `*` doesn't cover. `Credentials` lets the listed origins send cookies,
  and their requests through the cross-origin check under the prefix.
  Build refuses what can't work ([E0430](/errors/E0430)): no origins, an
  origin with a path, a wildcard or `null` origin, `Credentials` with
  `web.AnyOrigin`. See [CORS and Token APIs](/web/cross-origin).
- **Token-only routes: `web.TokenOnly(prefix)`** (vuka#235). Under the
  prefix the `Cookie` header is taken off before any middleware reads it
  and `Set-Cookie` is dropped from the answers, so a session can't ride
  along, and with that the cross-origin check is off there: another
  origin's script may sign in or call the API with its bearer token. The
  two are one declaration: the check is never off for a request that
  still carries cookies. A bad prefix is [E0431](/errors/E0431).
- **`.env` files are read when the program starts** (behaviour change,
  vuka#235), as the web package is initialised, before `main` builds the
  options passed to `web.New`: an option built from the environment
  (`auth.Config{…}` with a key from `os.Getenv`) sees them without a
  `web.LoadEnv()` call first. Apps calling it keep working: the files are
  read once. `web.DotEnv`, `web.NoDotEnv` and `web.LoadEnv` with another
  list take back what the first reading set before reading their own
  files. A package that reads the environment at its own initialisation
  without importing web may still run first: read it in a function. See
  [When Files Are Read](/web/configuration#when).
- **Content an island teleports to the body goes when the island
  unmounts** (fixes #239). An island that mounted before the live runtime
  started — a Vue component with `<Teleport to="body">` on a fast page
  load — had its teleported elements kept by the runtime, but not the
  empty text nodes Vue keeps around them, so the first patch of the page
  took those out; Vue's unmount then failed and left the teleported
  content in the body after a navigation. Everything a script put in the
  body before the runtime ran is now kept, text nodes too.
- **An island that mounts before the live runtime starts follows its
  state props** (fixes #244). On a fast page load an island's modules can
  load before the runtime has run; the island then got a state prop's
  initial value but never its changes — a state set by the page's `Mount`
  left it showing the initial value for good. When the runtime starts,
  each island already mounted now reads its state props again and follows
  them, and a state it set before then reaches the page. Before the runtime
  runs, a prop bound to a field of a struct state gets that field's
  initial value, not the whole struct.

### Forms

- **Forms on pages that aren't live check and submit over HTTP**
  ([#232](https://github.com/vuka-lang/vuka/issues/232)). A page whose only
  live part is a struct form no longer opens a connection: the runtime
  posts the form to its page with fetch as the visitor leaves a field or
  fixes one showing an error (checks only, `Save` never runs), and on
  submit. The page answers JSON — the form's errors, or where `Save` sent
  the visitor — and the runtime puts the errors in place (each field's
  error, `aria-invalid`, the summary) without re-rendering a field, so
  typed values, focus and caret are never touched, and follows a
  successful submit as a link does. The reply is a real response, so
  `auth.Login` and `auth.SignIn` work from a form's `Save` — a sign-in or
  change-password form needs no hand-written HTTP form any more
  ([#231](https://github.com/vuka-lang/vuka/issues/231), item 1). No state
  is kept between requests. Every page route — a `pages/` page, a GET
  handler returning a `ui.Node` — now takes a POST at its path naming a
  form; any other POST is still 405, before its handler runs. Without
  script the form posts as before (303, or 422 with the page). A page with
  anything else live keeps sending its form over its connection
  (behaviour change: such a page with only a form used to connect).
- **`<ui.Form>` passes other attributes to its `<form>`**
  ([#231](https://github.com/vuka-lang/vuka/issues/231), item 4):
  `<ui.Form for={Form} autocomplete="off" data-step="2">`. Generally, a
  component whose props have an `Attrs []ui.Attr` field now takes the tag's
  HTML attributes that aren't its fields there (`ui.Button`, `ui.Field`
  and an app's own components alike); a misspelt field is still an error.
- **`model` on an app's own components**
  ([#231](https://github.com/vuka-lang/vuka/issues/231), item 7). A
  component whose props have a field `Model ui.FieldRef` takes
  `model={Form.Email}`, checked as on a control, and gives it to its
  control with `model={Model}` (`ui.For` takes a `FieldRef`, so
  `ui.ModelID(Model)` and `<ui.Error for={Model}/>` work in it). A
  component without one refuses `model` with an error saying what it needs;
  modifiers go on the component's control.
- **A page's form may be declared beside the page's struct**
  ([#231](https://github.com/vuka-lang/vuka/issues/231), item 6): a struct
  embedding `ui.FormState` in a `.vuka.html` file's Go is data, not a
  second template. Any other second struct is still E0147, now reported as
  such for a `pages/` page too (it read "E0719 … declared nowhere").
- **The summary keeps its place** while it doesn't show: an empty, hidden
  `<div id="<form>-summary-at">` at the form's top, and
  `<div id="<form>-summary-slot">` where a `<ui.Summary/>` is.

### Fixes

- **The error summary appearing no longer shifts typed values into the
  next field** ([#230](https://github.com/vuka-lang/vuka/issues/230)). After
  a failed submit the summary is inserted at the top of the form; the live
  morph paired it with the first field's element by position, and every
  field after it moved down by one — a signup's "Password" then held what
  was typed in "Confirm password". The morph now matches an element with an
  id (or `data-vk-id`) only by it and one without only with one without, so
  an element appearing or going with an id leaves its neighbours in place,
  whether the summary is the form's own or a `<ui.Summary/>` placed among
  the fields. The form's `Error` alert is keyed the same way
  (`<div id="…-error" class="vk-form__error">`). The `<div
  class="contents"><ui.Summary/></div>` workaround can go.
- **A comma can be in a `msg:` message**
  ([#231](https://github.com/vuka-lang/vuka/issues/231), item 3): a comma
  ends a message only when the next rule's `name=` follows it, so
  `msg:"required=Enter your name, as on your ID"` is one message; `\,`
  and `\\` escape a comma and a backslash.
- **A handler that signs in can be tested with `authtest.As`**
  ([#231](https://github.com/vuka-lang/vuka/issues/231), item 5):
  `auth.WithIdentity` keeps the request's response, so `auth.SignIn`
  sets its cookie instead of failing with "needs an HTTP request's
  response".
- **`Form.Fail`'s message shows once**
  ([#231](https://github.com/vuka-lang/vuka/issues/231), item 2). `return
  f.Form.Fail(msg)` added the message to the form's failures, and the
  submit added the error it returned again: the summary listed it twice.

### Upgrading

- **A page route answers a POST that doesn't name a form with 405**
  ([#232](https://github.com/vuka-lang/vuka/issues/232)), before its
  handler runs. A page that handles its own POST at its path must take it
  as a form (a struct form, which the route now accepts) or move it to a
  separate route.
- **`Option` fields encode as their values in JSON.** JSON written by
  earlier releases holds `{}` for each `Option`, which decodes as None, as
  it did; anything comparing encoded JSON sees the values now.
- **Arguments of a value type become required.** The schema of an app with
  one changes (`first: Int` → `first: Int!`), and a client leaving one out
  gets a validation error where it got the zero value. `vuka upgrade` (or
  `vuka fix graphql-args`) lists each such argument with its file and line,
  changing nothing: make a pointer of each a client may leave out (`first
  *int`, read with a nil check). `vuka graphql schema -check
  schema.graphql` reports each as "an argument made non-null". Input
  objects' fields are unchanged: always nullable.
- **`graphql.Arg` takes `(name string, more ...string)`**: one name before
  a parameter, the parameter and the name above a function. Calls with two
  strings compile as before.

## v2.13.0 — 2026-10-30

### Web

- **A page with deferred parts loads at once; its parts follow in a
  request of their own** (behaviour change). A page's `@ui.Defer` methods
  (and `@ui.Defer("group")`, `ui.Defer("")` in Go, `<ui.Suspense>`
  boundaries) still start as its render meets their parts, but the page
  is now sent whole and its response ends: the browser's `load` fires, the
  tab stops spinning, a reload no longer looks slow while a part's method
  runs. The runtime then asks for the page's parts and moves each in as it
  returns, a group's together, as before. That request runs nothing of the
  page again: the parts wait on the server under a one-time token bound to
  the page's URL and its visitor, for 30 seconds (`web.PartsWindow`); after
  that, or on another server, the request renders the page again — guards,
  layouts' `Load`, the page's methods — and sends the parts it shows. The
  parts' response is `Cache-Control: no-store`, the page `Vary: Vk-Parts`
  (and `private` when it set no `Cache-Control`); no inline script is sent,
  so a strict Content-Security-Policy needs nothing. Markup, fallbacks,
  errors, groups, ui.Link navigation and the no-JavaScript fallback are
  unchanged; a part's method keeps the request's values, but its context
  ends when the visitor leaves the page rather than with the page's
  response. Parts' ids now name their place and method
  (`vk-p1-x8lq`); in a list, items with a `key` keep their parts' ids.
  `ui.Parts.StreamParts` and `PartsOptions.Want` write a page's parts on
  their own; `ui.PartsScript` and `Parts.Stream` are deprecated.
  ([parts](/web/parts#arrives), [#222](https://github.com/vuka-lang/vuka/issues/222))

### UI

- **templ component libraries work on live pages.** Components from a
  library like templUI or shadcn-templ keep their elements through server
  updates: the random ids they give elements without one are named after
  their place on the page (`id-c1-2`), the same in the HTTP render, the join
  and every patch; a dialog, popover or listbox the library's script moves
  to `<body>` is patched where it is — one copy, still open, its server
  values current — and never put back; and attributes and children a script
  changed (`aria-expanded`, `data-open`, a select's shown value) stay the
  script's until the server renders something else there. Elements a
  script adds beside the server's — a select's backdrop and focus guards —
  stay where it put them, so an update while a select is open or playing
  its closing animation no longer leaves it unable to open again
  ([#225](https://github.com/vuka-lang/vuka/issues/225)). No
  `data-vk-ignore` wrapper. ([templ libraries](/ui/templ#libraries-on-live-pages),
  [#219](https://github.com/vuka-lang/vuka/issues/219))
- **Any HTML attribute on a library component.** `aria-label`, `data-*`,
  `role` and the other attributes that aren't a props field go into its
  `Attributes templ.Attributes` field, merged with `attributes={…}`; a near
  miss of a field's name stays E0106. `onClick={…}` (any `on…`) binds the
  live event, also inside `attributes={templ.Attributes{…}}`, and a handler
  in a `templ.Attributes` nothing binds is the new warning W0112 rather than
  silently dropped. A tag between a component's tags reads `ctx` as the
  context it renders in, so `attributes={dialog.Trigger(ctx)}` triggers the
  Dialog around it. The editor completes `id`, `class`, `attributes`, `on…`,
  `aria-*` and `data-` on such a tag. ([#219](https://github.com/vuka-lang/vuka/issues/219))

- **`vuka ui add` from a templ component library.** `vuka ui add
  shadcn-templ/dialog shadcn-templ/select shadcn-templ/button` writes each
  component's package into `components/ui` with the library's packages it
  imports (imports changed to the app's), `go get`s the modules they
  import as direct requirements (templ at the version vuka builds with),
  and records the source per component in `vuka.toml`'s `[ui.sources]`.
  The library's scripts are bundled by `vuka build` and `vuka run -watch`
  and load on the pages that show a component with one — no static mount,
  no script tag, nothing generated for `//go:embed` to need. Its theme
  tokens the app lacks and the styles of the classes its components use go
  into `styles/shadcn-templ.css`, dark following the visitor's preference
  as vuka's tokens do, and a layout `vuka new` wrote is drawn with the
  tokens' colours. `vuka ui diff` and `vuka ui list` cover them; an app
  without `[ui]` gets `vuka ui init` first. vuka reads the library's Go
  module at a version, from its own description of where things are in it
  (`[ui.libraries.<name>]` describes another library). ([From a templ
  Component Library](/ui/vendored#libraries), [#219](https://github.com/vuka-lang/vuka/issues/219))
- **Skeletons.** `ui.Skeleton`, the placeholder `docs/web/parts.md` and
  `ui.Suspense` showed but ui didn't have, is a muted, pulsing bone, or
  `lines={3}` lines of text, hidden from assistive technology — the
  fallback of a deferred part or a `<ui.Suspense>` with no setup. `vuka ui
  add skeleton` writes the full one: `design.Skeleton` (rectangular,
  rounded, circular and text bones, `Lines`, pulse/wave/none; with
  children and `Loading` it hides them under a bone of their exact size, so
  nothing moves when the data arrives) and `design.SkeletonOf`, which draws
  a real component given placeholder data (`design.Words`, `design.Chars`)
  as bones — text as bars, media and controls as blocks, borders and
  spacing kept, tuned with `data-skeleton="keep|ignore|replace|unite"`.
  `vuka ui init` writes `--skeleton`, `--skeleton-highlight` and
  `--skeleton-duration`, and the wave sweeps every bone on screen as one;
  nothing moves under `prefers-reduced-motion`; `-f` adds them to an
  existing app. Tailwind now scans the dependencies shipping `.vuka.html`
  components too, so their classes reach the stylesheet. The parts docs'
  samples are checked by the docs tests.
  ([#217](https://github.com/vuka-lang/vuka/issues/217))
- **Skeleton badges.** In a `SkeletonOf`, an element holding only text
  with a `bg-` or `rounded` class (a count badge, a pill) is drawn as one
  bone of its own shape, no longer a bar inside its coloured box. Run
  `vuka ui init -f` to update an app's stylesheet.

### Fixes

- **The editor no longer reports `undefined` and `unreachable code` in a
  method chain after a multi-line argument list.** A line closing one and
  going on with a dot (`), orm.Left).` after `Join(Product.On(` and its
  conditions) was read as a selector still being typed, so the language
  server ended the statement there and the chain's next call
  (`OrderBy(…)`) became one of its own. The LSP's Go for complete code is
  the build's again. ([#215](https://github.com/vuka-lang/vuka/issues/215))
- **The editor's language server no longer exits on a definition with no
  answer.** gopls answers "go to definition" with `null` mid-edit or with a
  broken import; the server read that answer unchecked, panicked and, after
  five restarts in three minutes, the editor stopped starting it. A panic
  handling any one answer now gives that request an empty answer and is
  logged. ([#227](https://github.com/vuka-lang/vuka/pull/227))

## v2.12.0 — 2026-10-30

### ORM

- **Queries that combine tables read like the SQL.** `Join(Product.On(conds…),
  orm.Left)` adds a table where its conditions hold (`orm.Inner` by default),
  `Join(Category.Links, orm.Left)` joins a relation by its foreign key, and
  `Values[R](Category.ID, Category.Name, orm.Count(Product.ID))` fills `R`'s
  fields by position, an aggregate grouping by the other columns. Aggregates
  are functions taking typed fields — `orm.Count`, `Sum`, `Avg`, `Min`, `Max`
  — with `orm.Distinct` as an option; `OrderBy(Category.Name)` (ascending,
  `.Desc()`), `GroupBy`, `SelectRelated` and `PrefetchRelated` take typed
  fields; `Product.As("other")` joins a table twice; `EqCol` compares two
  columns. `orm.SQLOf[T](template, args…)` is a typed SQL fragment (`?` binds,
  `{n}` writes a column or expression; `orm.SQLOf[bool]` is a condition),
  `orm.SQLFor[T]` one per database. In Vuka, `Product.On(…)` and
  `Product.As(…)` are the model's typed fields' (`ProductColumns.On(…)`). See
  [Combining Tables](/orm/queries#joins) and [Raw SQL in a
  Query](/orm/queries#raw-sql-fragments).
- **vukavet checks them.** A field of a model the query doesn't join
  ([E0504](/errors/E0504)), `Values` columns that don't fit their struct
  ([E0505](/errors/E0505)), a SQL fragment's template built at run time or
  its `?`/`{n}` against its arguments ([E0506](/errors/E0506)); warnings for
  a `Count` a later join can repeat ([W0501](/errors/W0501)) and a join read
  as the model's rows ([W0502](/errors/W0502)).
- **Seeing the SQL, and the database's plan.** Each terminal has a
  `…SQL` that builds its statement without running it — `CountSQL`,
  `ExistsSQL`, `AggregateSQL`, `UpdateSQL`, `DeleteSQL`, beside the query's
  own `SQL` — as an `orm.Statement` whose arguments stay out of its text.
  `Explain(ctx)` asks the database for its plan of the same statement, on a
  query or any Statement; `orm.Analyze()` runs it to measure (inside a
  transaction that is always rolled back, so explaining an update or a
  delete changes nothing) and `orm.Format(orm.PlanJSON)` gives the plan as
  JSON, on Postgres, MySQL and SQLite as each supports them. See [Seeing
  the SQL](/orm/queries#seeing-the-sql) and [Why Is This Query
  Slow?](/orm/cookbook#slow-query).

### Editor

- **`match` in the editor.** A match's bindings map onto their patterns:
  hover, completion after `u.`, definition, references, rename, semantic
  tokens and inlay hints work on `u` in `case Ok(u):` and its uses, for
  guards, struct and enum patterns, `Some(x)` and `case r:`, and an error at
  a use lands on the name. Hover on `Ok`, `Err`, `Some` or `None` says what it
  matches (`Ok` of `(User, error)`), and completion after `case` offers the
  patterns that fit the subject. A misspelt pattern — `Error(…)` for
  `Err(…)`, `ok(u)`, `none`, `Shape.Circel{…}` — is
  [E0112](/errors/E0112) on the name with a did-you-mean and a quick fix.
  [E0113](/errors/E0113) says what's missing (`match on (User, error) isn't
  exhaustive: missing Err(_)`) on the match and its subject, its help names
  the cases to add, and its quick fix **Add missing cases** adds them, a
  missing `Err(_)` returning the error. Serving the Go extension as gopls,
  `vuka lsp` no longer reports on `.vuka` files it wasn't given, which the
  Vuka extension's server already does from the editor's text: a second
  copy, from disk, stood until a save. See
  [Match Statements](/tools/editors#match).
- **A quicker language server on big files and modules.** Positions map
  through an index of each buffer's lines: semantic tokens on a 2000-line
  file take 4ms where they took 258ms, and hovers, diagnostics and edits
  map the same way. A build sends a file's diagnostics only when they
  changed or to answer an edit of it, where every build sent them again for
  every file with errors and every open buffer. A build reads each file once, and a file's
  decorators and a `.templ` file's Go again only when its text changed;
  gopls's messages are checked for generated files in microseconds where
  a module of 1000 took 16ms each. A `.vuka.html` file's scripts reach the
  TypeScript server in order, the editor's last text last: two quick edits
  could leave it with the older one. The VS Code extension finds `vuka`
  and reads `vuka version` once, in the background, where it ran a login
  shell up to three times and `vuka version` twice while the editor waited.

### Tools

- **A build's root error first.** When a `.vuka` file doesn't transpile,
  its package's Go files can't compile without the names it declares.
  `vuka build`, `run`, `run -watch`, `vet`, `test` and `install` listed those
  `undefined: Account` errors first and the `.vuka` file's error last — past
  the ten a package `vuka run` shows. The transpiler's errors now come before
  Go's, each by file and line, and the Go errors that only use a name a
  dropped `.vuka` file declares (`undefined: X`, a method it declares on a Go
  type) are one note under its error: `15 more errors in example.com/app/users
  follow from this (gate.go, public.go use names service.vuka declares)`. The
  cap counts only listed errors, and the summary says how many follow
  (`17 errors in 1 package (15 follow from 1)`). A Go error naming anything
  else is still listed.

### Docs

- **Vuka samples beside their Go.** The guides to `?`, `match`, enums,
  templates' implicit ctx and bindings, static files, mail and
  [vuka.toml](/reference/vuka-toml) show each example in a code group: the
  Vuka, and the Go the transpiler makes of it. `go test ./docs` transpiles
  every such sample and checks the Go shown is in the output, so the two
  can't drift apart.
- A [vuka.toml reference](/reference/vuka-toml) lists every table and key;
  the CLI reference lists `vuka routes`, `vuka fix` and its fixers, `vuka
  doctor`, and `vuka ui`'s `--registry` and `--offline`.
- The lazy-bindings sample in [Templates](/ui/templates#bindings) put HTML
  comments after markup statements, which doesn't parse; it builds now.
- **The ORM's queries, models and a page of common queries, in Vuka.**
  [Queries](/orm/queries) goes from creating rows to filtering through
  relations in both directions (foreign keys back to their rows, one-to-one,
  many-to-many from either side, conditions on several related rows),
  comparing fields, aggregates and annotations, updates with expressions,
  eager loading and raw SQL; [Models](/orm/models) covers every field type
  with its column per database, relationships, model options, methods,
  hooks, embedding and enums; [Common Queries](/orm/cookbook) is short
  recipes, from a row or 404 to per-month counts, upserts and soft deletes.
  Each sample is Vuka beside the Go it compiles to: the docs tests eject a
  page marked `<!-- vuka:package -->` with the repository's vuka command, vet
  the Go, and check every Generated Go tab against it.

### Upgrading

- **The ORM changes above come from `github.com/vuka-lang/orm/v2` at its
  main branch** until its next tag; `vuka new` still writes orm v2.1.0. To
  use them now: `go get github.com/vuka-lang/orm/v2@main`.
- **`OrderBy`, `GroupBy`, `SelectRelated` and `Values` take `...any`** so
  they accept typed fields. String arguments work as before; spreading a
  `[]string` into them (`OrderBy(names...)`) no longer compiles — convert it
  to `[]any` first. `orm.Orderings` returns `[]any`.

## v2.11.0 — 2026-10-29

### Static Files

- **`web.Asset`: static file links checked at build time and cached for
  good.** `<img src={web.Asset("/static/images/logo.png")} />` links a file
  an `app.Static` mount of an embedded directory serves. `vuka build` hashes
  the mounts' files, so the link is `/static/images/logo.3f9a1c2b.png`,
  served `immutable` (the plain name still works), and `url(…)`s in the
  served stylesheets and the Tailwind CSS name the hashed files. `vuka build`
  and `vuka vet` check each literal path, with the nearest file as a
  suggestion ([E0429](/errors/E0429)); `vuka vet` warns on paths written by
  hand in markup ([W0404](/errors/W0404)), which the editor's quick fix and
  `vuka fix static-paths` rewrite. `web.AssetURL(ctx, path)` is the absolute
  URL, for emails, with `web.BaseURL` where there is no request. The editor
  completes the paths and shows a file's size and an image's dimensions.
  web's page asset type (`web.Style`'s) is now `web.PageAsset`. See
  [Static Files](/web/static-files).

### UI Components

- **`vuka ui init` and `vuka ui add`: components that are the app's own
  source.** `vuka ui add button card dialog` writes the components into
  `components/ui/` as `.vuka.html` files to change as you like, drawn with
  Tailwind utilities over design tokens `vuka ui init` puts in the app's
  stylesheet (shadcn's token names, so its themes paste in; light, dark by
  preference or `data-theme`). Button, Badge, Card, Alert, Input, Label,
  Tabs (its tab server state over the live connection) and Dialog (a
  `<dialog>` driven by JS commands: focus, Escape, backdrop); a component
  brings those it uses, and `cn.go` merges classes so a `class` wins over a
  component's defaults. A file the app has changed is never overwritten
  without `-f`: `vuka ui add` prints the difference. The `[ui]` table in
  `vuka.toml` records where they go. See
  [UI Components (Vendored)](/ui/vendored).
- **A registry for `vuka ui`, and a page per component.** `vuka ui add`
  fetches components from vuka's registry at the version of the command,
  checking each file's sha256 against the index, so they match the
  libraries the app builds against; `--offline`, or a fetch that fails,
  uses the copy built in. `--registry` or `[ui] registry` reads another
  one (an `https://` URL or a directory) in the same format. Dependencies
  resolve transitively, and a component needing a newer `ui` or `web` than
  `go.mod` requires says which `go get` to run. `vuka ui diff` shows how
  the app's copies differ from the registry's. Each component has a page
  under [Components](/ui/components/): props, usage, both themes, and its
  `.vuka.html` beside the Go `vuka eject` makes of it.

### Markup Calls

- **Implicit ctx is reviewable.** A markup call that compiles both as
  written and with the render's ctx — overloads `Items()` and
  `Items(ctx)` — is [W0108](/errors/W0108), in `vuka vet`, `vuka build`
  and the editor, whose quick fixes write `Items(ctx)` or
  `Items(/*vuka:noctx*/)`, the marker keeping a call without the ctx; an
  overload added or removed later can no longer change silently which one
  a page calls. `vuka explain file.vuka.html` lists the calls given the
  ctx and prints the file's Go, and `vuka.toml`'s `[compile]
  implicit_ctx = false` turns implicit ctx off for a module, a call one
  ctx short being [E0162](/errors/E0162) — see
  [Reviewing Authority in Markup](/ui/templates#reviewing-authority).
  `vuka fmt` keeps a comment in a hole.

### Enums

- **Methods on a value enum's variants.** `func (PasswordError.Mismatch)
  Error() string` works on a value enum as on an enum with data: the
  methods of one name become one method on the enum that switches on the
  value and calls each variant's, so the enum satisfies `error` and other
  interfaces while it stays a number for JSON, the database and `match`.
  Every variant declares the method, or the enum declares a default for the
  rest (and for a value that is no variant, which otherwise panics); the
  declarations share one signature, take value receivers, and can't be a
  generated method (`String`, `Valid`, …). New codes: E0164 (missing
  variants), E0165 (signatures that differ), E0166 (a pointer receiver),
  E0167 (a generated method). Hover on a variant's method names the method
  it is part of, and definition from a call offers every declaration.
- A value enum's variant written as a type, which Go reports as
  `(constant) is not a type`, now says the variants are values and what to
  write instead.

### Errors

- **Error enums with a cause.** A variant of an enum with data whose one
  field of type `error` is its cause gets a generated `Unwrap() error`
  returning it, so `errors.Is(err, sql.ErrNoRows)` sees through
  `RegisterError.Database{Err: …}`; a variant's own `Unwrap` wins, and two
  `error` fields without one is the new E0175. Callers take the enum out
  with `var e RegisterError; errors.As(err, &e)` and `match e`. See
  [Errors With a Cause](/features/enums#errors-with-a-cause).
- **`match` on errors.** `match findUser(email) { case Ok(u): … }` takes a
  call returning `(T, error)` directly — the call runs once and the Go is
  `if u, err := findUser(email); err == nil {` (or a `switch`), the value
  named after the `Ok` binding, its type or the call. Against an error,
  `Err(ErrNotFound)` and `Err(pkg.ErrX)` are `errors.Is` and
  `Err(&ValidationError{Field: f})` is `errors.As`, through the wrap chain;
  likewise in a `match` on an `error` value. Exhaustiveness is unchanged.
  See [Matching Errors](/features/match#matching-errors).

### The ? Operator

- **`?` anywhere in an expression.** In an `if`, `for` or `switch` header,
  inside a larger expression, nested in another call:
  `if users.Exists(ctx, email)? {`, `total := price(item)? * qty(cart)?`,
  `for rows.Next(ctx)? {`. The call moves into a statement before the
  expression, in Go's order of evaluation — calls before it into variables
  first, `&&` and `||` skipping their right side, an `else if` tested only
  after the branches before it — and the Go is what a person writes:
  values named after their type or the function (`exists`, `user`,
  `posts`), the error `err`, guard clauses kept flat, a nested `if` for
  `a && f()?`, `v` only where a name would clash. A `case`, a `select`
  case, a `for` post statement and markup stay [E0110](/errors/E0110),
  with messages saying what to write.
- **`?(…)` adds context.** `f()?("loading user %d", id)` returns
  `fmt.Errorf("loading user %d: %w", id, err)`; `?(wrap)` a `func(error)
  error`'s result, `?(ErrUnavailable)` both errors (`%w: %w`),
  `?(RegisterError.Database)` the enum variant whose only field is an
  `error`, and `opt?(ErrNoUser)` turns an Option's `None` into that error.
  The argument is evaluated only on failure. See
  [Adding Context](/features/try#adding-context).
- **`?` in `main` and tests.** In `main` the body runs as `main_() error`,
  so deferred calls run before the program prints `error: …` and exits
  with status 1; in a function taking a `*testing.T`, `*testing.B` or
  `testing.TB` a `?` fails the test (`t.Helper(); t.Fatal(err)`).
- `vuka vet` warns about more than one `?` in an expression
  ([W0109](/errors/W0109)) and a `?` on the right of `&&` or `||`
  ([W0110](/errors/W0110)); `vuka.toml`'s new `[vet]` table turns on
  `wrap_errors = true`, a warning on a bare `?` passing on another
  package's error ([W0111](/errors/W0111)).

### Tools

- **Component tags import their package.** In markup, `<des` offers the
  module's component packages the file doesn't import yet, and the ui
  kit's, by the name they declare (`design` for `components/ui`); accepting
  one writes `design.` and lists its components, each with its first props
  and doc, and the component accepted adds `import design
  "example.com/shop/components/ui"` to the file's imports — into its group,
  never twice, and to a file with none. See
  [Writing Component Tags](/tools/editors#component-tags).

### Docs

- **A [playground](/playground) on the docs site.** Edit a project's
  `.vuka`, `.vuka.html` and `.go` files in the browser and see the Go each
  becomes, with the diagnostics `vuka build` and `vet` report — in the
  editor and in a list, each code linking to its page — `vuka fmt` on a
  button, and the project in a link to share. The compiler runs in the
  page, as WebAssembly, with the types of std, ui, web and orm; examples
  start from a live counter, a component with props, a page with markup
  calls and `@ui.Defer`, an enum and ORM models.
- **Run in the playground.** Run (Ctrl/⌘+Enter) builds the project on a
  runner service and shows the program beside the editor — its pages, live
  events over the page's connection and its output — with the build's log
  as it happens. The runner, `playground/runner`, builds and runs each
  project in nsjail with no network, its own SQLite file and limits on
  time, memory, processes and disk, and serves each program from an origin
  of its own. New examples: a form on a live page, and the ORM models on a
  page backed by SQLite.

### Fixes

- **Bindings keep v2.9.0's scope.** A markup statement's names are visible
  from the statement to the end of the Go block it is in — an `if`, `for`
  or `switch` body, or the whole template — as on v2.9.0, not only to the
  end of its element; `link := Link()` in a header `<div>` is readable in
  the body's. The binding is still lazy. A part's bindings keep their
  element's scope: a deferred method's binding (its element is the part,
  E0344) and one listed in `<ui.Suspense for={…}>`, or bound to a deferred
  method inside a boundary, used after its element is
  [E0163](/errors/E0163), which also names a binding used after the `if`
  or `for` body it is in. See [Bindings](/ui/templates#bindings).
- **`@ui.Defer` on a pointer-receiver method of a page whose markup's
  receiver is a value** — the method declared in another file, the page
  built by `NewIndex(...) *Index` — builds: the part is called on the
  page's address (`ui.Part(&p, (*Index).GetCategories, …)`), so the
  render's parts of one method still share one call.
- **A deferred method called in a hole inside `<ui.Suspense>`**,
  `<i>{Count()}</i>`, is unwrapped to its `T` as elsewhere in markup; it
  was left as `(T, error)` and failed to build.

### Upgrading

- **Error patterns follow the wrap chain.** In a `match`, an error pattern
  that named a type, `Err(&NotFound{…})`, was a type assertion and missed a
  wrapped error; it is `errors.As` now. A value, `Err(io.EOF)` or `case
  io.EOF:` on an `error`, was `==` and is `errors.Is`. A bare name in an
  error pattern that names a package-level `error` variable,
  `Err(ErrNotFound)`, bound a new variable of that name (matching any
  error); it is the sentinel now — rename a binding that meant to shadow
  one.
- **`web.Asset` is a function now.** The type `web.Style`, `web.Script`,
  `web.CSS` and `web.JS` return was named `web.Asset`; it is `web.PageAsset`.
  Calls to those functions are unchanged; code that names the type renames it.

## v2.10.0 — 2026-10-28

### Markup Calls

- **`ctx` is passed for you in markup.** A call in a template's markup whose
  function takes a `context.Context` first, written one argument short,
  gets the render's `ctx`: `{GetCategories()}` is
  `GetCategories(ctx)`, `range Adverts(page)` is `range Adverts(ctx,
  page)`. Holes, attributes, props, blocks' headers and statements;
  methods and functions, variadic and generic. Only a call that doesn't
  compile as written: an explicit `ctx` is left as it is, Go code passes
  its own, method values aren't calls, and of overloads the one matching
  as written wins. The generated Go has the real call. See
  [The Render's Context](/ui/templates#implicit-ctx).
- **A call short of anything else says what it needs** (E0162):
  `GetCategories needs a *settings.CategoryService: markup can't pass
  services; take it in NewIndex`.
- **`:=` unwraps `(T, error)`** as holes do: `categories :=
  GetCategories()` is a `[]Category`, an error failing the render where the
  name is first shown; `categories, err := GetCategories()` keeps both.
- **Bindings are lazy and scoped.** A binding of one name to the app's code
  runs at the render's first read of the name, once, and never when no
  read renders (a branch not taken); a name used after the element its
  statement is in is E0163. See [Bindings](/ui/templates#bindings).
- **A deferred method's binding is its element's part.** `categories :=
  GetCategories()` on a `@ui.Defer` method makes the element holding the
  statement the part; `<ui.Fallback for={categories}>` names the binding;
  an unused binding never starts its method. See
  [Parts of a Page](/web/parts#bindings).
- **`<ui.Suspense>` boundaries.** The page's choice of a region that
  streams as one: everything inside renders after the shell, every call
  with it whether deferred or not, and is revealed at once when all of it
  the render reaches has returned; `<slot:fallback>` and `<slot:error>` are
  its own; nested boundaries reveal outer first. `ui.Suspense(fallback,
  errorNode, body)` in Go. See [Boundaries](/web/parts#suspense).
- **Selective boundaries:** `<ui.Suspense for={categories, stats}>` waits
  for the named bindings, including ones declared above it. Unlisted
  deferred bindings keep their own parts. The compiler checks names and
  boundary ownership (E0352), and warns about a listed binding the boundary
  never shows (W0351).
- **Editor.** Hover on a call given ctx says the page supplies it; an inlay
  hint shows the `ctx` (VS Code: `vuka.inlayHints.implicitContext`; other
  editors: `initializationOptions` `{"vuka": {"implicitContextHints":
  false}}` turns it off). Definition and references work through these
  calls and lazy bindings.

### Component Scripts

- **Setup helpers for component scripts.** `ref` is typed from the markup,
  including nullable conditional refs. Loop refs use `ref.all` for live
  reads and notifications after patches. `listen` and `onDestroy` clean
  up with the instance, including navigation away; `state`, `on`, `emit`,
  `navigate` and `patch` also have setup forms. Existing `ctx` and returned
  lifecycle hooks keep working. See [Component Scripts](/ui/scripts#setup).

### ORM

- Typed reverse paths, relation counts and value aggregates, model conditions,
  portable dates, typed annotations, strict projections, and query SQL inspection.
  Generated receivers are `ProductFields`; root lookups are `ProductColumns`.

### Upgrading

- `vuka upgrade` runs `vuka fix orm-fields`: generated `XFields` root values
  become `XColumns`, the old `orm.Annotation[T]` interface becomes
  `orm.ModelAnnotation[T]`, and relation hops become methods at every level
  (`CategoryColumns.Shelves().Products()`). Columns stay fields. Receivers
  such as `func (p ProductFields) OnSale()` keep their names.
- A named reverse relation must not share a name with a real column or
  another reverse relation on that model. The CRUD example's `Author.Posts`
  counter and `Related: "posts"` genuinely clashed; its relation is now
  `authored_posts`. Generation names both declarations and asks for a
  distinct `Related` name.


## v2.9.0 — 2026-10-28

### Parts of Stateless Pages

- **Parts of stateless pages: `@ui.Defer` on a method.** A page that isn't
  live shows itself at once and fills in its slow parts afterwards, in the
  same response. A method of a page or component marked `@ui.Defer` (or
  `@ui.Defer("group")`) starts as the render meets its part and doesn't hold
  the page back; the element whose markup calls it is its part, sent after
  the page once the method returns
  — a group's together — and moved into place by a one-line script. The
  status, guards and layouts' `Load` are decided first; the response is
  flushed through compression with `X-Accel-Buffering: no`; navigation over
  HTTP reads the same stream; the visitor leaving cancels the methods
  still running. See [Parts of a Page](/web/parts).

- **Fallbacks and failing parts.** `<ui.Fallback for={Stats}>` is what a
  part shows until it arrives, `<ui.Fallback for={Stats} error>` what it
  shows when its method fails; without one, the part's element is there
  empty with `aria-busy="true"`, and a failing part shows a short message
  with `role="alert"`. A failure is logged and the rest of the page is
  unaffected.

- **Parts in Go: `ui.Part`.** Markup written in Go spells a part out with
  `ui.Part(p, (*Index).Stats, fallback, func(s Stats) ui.Node { … })` — the
  receiver and the method expression, keying one call per request — the method
  registered with `vuka.RegisterFunc((*Index).Stats, ui.Defer(""))`;
  `ui.PartFallback` gives it an error fallback. `ui.Textf` formats text.

- **Where a timing attribute may go.** On a method of a page or component
  that its own markup calls, taking a context and returning `(T, error)`,
  once, on a page that isn't live: anything else is a build error
  ([E0341](/errors/E0341)–[E0350](/errors/E0350)), in `vukavet` for Go
  (its new `parts` check), and a start-up failure for a misregistered
  method.

- **Parts in the toolbar and in tests.** Each deferred method is a `part`
  span of its request in the development toolbar, with its time, its
  statements and its error. In a test, a page's parts render in place;
  `viewtest.Pending()` renders the page as it first shows.

### Tools

- **The toolbar's GraphiQL panel is an editor.** Completion opens at the
  cursor as you type: fields of the type there (fragments and inline
  fragments on interfaces and unions included), arguments with their types
  and required marks, enum values, input objects' fields, the operation's
  variables, directives and fragments, matched fuzzily; a field with
  required arguments comes with `()`, an object field with `{ }`. The
  query is highlighted and checked as you type by the app's own parser,
  validation and limits — errors underlined in place, "Did you mean" one
  click away — and hover shows a field's or type's type and description.
  Format (Shift+Ctrl/Cmd+P, Shift+Alt+F) prints the document, or the
  definitions selected, in the canonical style, idempotently, as one undo
  step, the variables' JSON with it. The variables and headers are JSON
  editors that complete and check against the operation's variables;
  Ctrl/Cmd+Enter runs the operation at the cursor, the result foldable with
  its status, time and errors' paths, and "Copy as curl" copies it. An
  explorer lists the schema's queries, mutations and subscriptions —
  inserting a ready-to-run operation for one, at the cursor or in a new
  tab — and its types, searchable; documents are tabs, the queries run a
  history, and the panel goes full screen (Shift+Ctrl/Cmd+F, Esc back).
  Development only: the editor is a script of the toolbar's, loaded when
  the panel first shows. See [GraphQL in the toolbar](/web/graphql#toolbar).

- **Organize imports** for `.vuka` and `.vuka.html` files: `vuka lsp`
  answers `source.organizeImports` — imports nothing in the file uses go
  (uses in markup, component tags and attributes count), a package used
  without an import comes in when only one package can be meant (several
  are each a quick fix on the error), and the imports are grouped as
  `goimports` groups them. The VS Code extension (0.11.0) runs it on save,
  before formatting (`vuka.organizeImportsOnSave`); `vuka fmt -imports`
  does it from the command line, `-l` listing what it would change. See
  [Organizing Imports](/tools/editors#organize-imports).

### Build Errors

- **A broken or missing import is one error.** An `import` with no path
  (a leftover `import`, `import orm`, a path missing its closing quote, an
  `import (` without its `)`) is one E0003 at the `import`, its help naming
  the imports the file's code needs (`add the path: import
  "github.com/vuka-lang/orm/v2" (the file uses orm)`), rather than an error
  at the next declaration and more where the parser lost track. A file
  that doesn't parse is read a top-level declaration at a time, so a broken
  declaration is one error and the ones after it are checked as written.

- **Packages importing a broken one are counted, not reported.** What a
  package can't do with the types of a package that doesn't compile (a
  field of an embedded type it can't find, a GraphQL result `invalid type`,
  a variable whose only use is in such code "declared and not used") is no
  longer its own error: the build counts its files in the summary line
  ("2 files couldn't build because of it", `-v` lists them).

- **One E0215 a missing package a file.** The attributes of a package a
  file doesn't import are one error at the first (`@orm.Meta, @orm.PK and 1
  more: this file imports no package named orm`), the others its related
  positions, in the terminal and the editor; its help resolves the import
  as a Go error's does.

- **A failing package no longer stops the orm's typed fields.** A package
  of models has its typed fields (`UserFields`) generated as it transpiles,
  so the packages reading them build whatever fails elsewhere: an error in
  one `.vuka.html` file was reported with every typed-field use of an
  unrelated package as `undefined: entities.UserFields`. The note of an
  undefined `XFields` no longer calls a Vuka model "not a model" (its Go
  embeds `orm.Model[T]`), and says when the build stopped before the orm
  wrote them.

- **Plain Go can import a package of only `.vuka` files.** A `.go` file
  importing a Vuka package (a package of orm models imported by a package
  of DTOs) builds, runs, tests and vets under the `vuka` command, and
  type-checks in the editor, in a plain Go package and in one with `.vuka`
  files of its own; the Vuka packages and pages importing that Go package
  build as before. An error in the Go file is reported there, once, its
  importers counted, and an import the build can't use says why at the
  import — no folder of that path in the module, or a folder of only
  `.vuka` files with no Go for this build — instead of the go command's
  "package … is not in std". `vuka vet ./dir/` reports that package's
  warnings and the errors of it and what it imports, counting the rest;
  `vuka explain` transpiles the file's package and its imports only.
  ([Go Packages Importing Vuka Packages](/guide/go-interop#go-imports-vuka))

## v2.8.0 — 2026-10-27

### Upgrading

Two changes can reach an app that upgrades without touching its code, and
GraphQL's orm relations need the orm at v2.1.0, which `vuka upgrade` moves
an app to (`vuka new` starts there):

- **Schema change: string ids are `ID`s.** A string field, argument or input
  field named as an id (`ID`, `trackingID`) is an `ID` now, as integers
  named so are; `graphql:",string"` or `@graphql.AsString("param")` keeps
  a `String`. `vuka graphql schema -check` reports the change.

- **CSRF protection is always on.** net/http's `CrossOriginProtection`
  guards every app (`web.CSRF` adds trusted origins, `web.CSRFBypass` lets
  routes such as webhooks through). An unsafe request that says nothing of
  where it comes from (no `Sec-Fetch-Site`, no `Origin`) and carries a
  session cookie needs a CSRF token, which every `<ui.Form>` carries.

### Forms

A form is a Go struct: declared once, checked on the server, rendered accessibly, and edited, translated and tracked without client code. See [Forms](/ui/forms).

- **Struct forms.** A form is a Go struct embedding `ui.FormState`: its
  exported fields are what a submit binds, its `validate:` tags and
  `Clean<Field>`/`Clean` methods (dependencies injected) check it, and
  `<ui.Form for={Form} onSubmit={Save}/>` renders it — every field and a
  submit button, or the markup you write with `<ui.Field for>`,
  `<ui.Error for>`, `<ui.Fieldset>`, `<ui.Summary>` and `model={Form.Email}`
  on a control. `Save` runs only once every check passed, with the checked
  value. See [Forms](/ui/forms).

- **Errors show when the visitor is ready for them.** The server decides,
  from the fields the runtime says were used: a field's error shows once
  the visitor leaves it filled, or types in it while it shows one; an empty
  required field only on submit; letters where a number goes, and a
  fixed-length field at its length, at once. Every error is a
  `forms.Error{Path, Rule, Params, Key}`, its message plain wording ("Enter
  your email address", "Name must be 80 characters or less") through
  `forms.Text`, `msg:` tags overriding one.

- **Accessible markup by default.** Label, hint, error, control;
  `aria-describedby` linking hint and error, `aria-invalid` only once the
  error shows, a visually hidden "Error:"; "(optional)" on optional fields
  (`ui.Config{MarkRequired}` marks required ones instead); `type`,
  `inputmode` and `autocomplete` inferred; a password show/hide toggle;
  forms `novalidate`. A failed submit shows an error summary, "There is a
  problem", links to each field, focus on it and "Error: " before the
  page's title.

- **`model` and `for` name a form's fields in markup.** `model` on an
  `<input>`, `<textarea>` or `<select>` (with `.lazy`, `.raw`, `.number`)
  writes the control's name, id, value, type and ARIA links; `for` on a
  label is the field's id. A misspelt field is
  [E0159](/errors/E0159), naming the field meant. vukavet reports a
  `Clean<Field>` or `<Field>Choices` naming no field
  ([W0309](/errors/W0309)), a placeholder without a label
  ([W0310](/errors/W0310)) and a database model embedded in a form
  ([W0311](/errors/W0311)).

- **A live page's forms work without script.** The form posts to the page,
  which answers 422 with the errors and the summary, or 303 where `Save`
  sent the visitor. A field the post leaves out is empty only if the form
  rendered it (an unticked checkbox), from a signed list of the fields it
  rendered. Each render carries an idempotency key: a submit sent again —
  the back button, a retry — gets the first one's outcome instead of
  running `Save` twice (`web.FormStore` keeps the keys elsewhere than
  memory). A live handler returning `web.Redirect` moves the page.

- **Editing records.** `Form.Load(record)` copies the fields a record
  shares with the form and makes them its baseline; `f.Apply(&record)`
  writes back the fields the form declares and rendered, returning their
  names. `ui.FormOf[T]("Name", "Email")` is a form over a model's named
  fields, with its tags — no "every field"; a name the model lacks is a
  compile error ([E0161](/errors/E0161)). See
  [Editing Records](/ui/forms#editing).

- **Choices that follow each other.** `<Field>Choices` reads the form's
  current values, so a city's choices follow its country: on a live page a
  value no longer among them is cleared, and a submitted value that isn't
  one is an error. `depends:"Country"` gives the parent an Update button
  for browsers without script ([W0313](/errors/W0313)). `<ui.Choices
  for={Form.Plan}/>` renders a field's radios or checkboxes. See
  [Choices](/ui/forms#choices).

- **Browser checks that agree with the server.** Controls carry only the
  constraint attributes the browser decides as Go does: `minlength` and
  `maxlength` on fields of digits, `min` and `max` on number inputs,
  `required` with `ui.Config{RequiredAttr}`, never `pattern`;
  `vukavet -forms.attrs` says what's left out and why
  ([W0312](/errors/W0312)). `ui.Config{BrowserChecks: true}` checks a
  submit sent without a connection in the browser first, with the server's
  messages. See [Browser Checks](/ui/forms#browser-checks).

- **Messages in the visitor's language.** `ui.Config{Messages}` takes the
  app's catalogue: `forms.Messages`, or `forms.Translations` by language,
  chosen from the request's `Accept-Language` (`forms.WithLocale` to choose
  another). Labels, hints and the form's own words translate; plural forms
  (`{n, plural, one {# character} other {# characters}}`) follow each
  language's rules. See [Messages and Translations](/ui/forms#messages).

- **Form state.** `Form.Dirty()`, `Form.Changed(&Form.X)` against the
  loaded values, `Form.Reset()`, and `Form.Saved()` for the 2 seconds after
  a successful submit; `Load` and `Reset` make the browser's fields take the
  server's values. `<ui.Form confirmLeave>` asks before the visitor leaves
  unsaved changes. `<ui.Field ok>` shows a tick on a valid field. See
  [State](/ui/forms#state).

- **Fixes to forms.** A busy form's submit button takes clicks again (the
  runtime drops the repeated submit; the kit's `pointer-events: none` is
  gone). A stateful component's form keeps what the visitor typed when its
  parent renders again. `validate="off"` is documented as what it is: no
  checks at all.

- **`viewtest.Mount` tests a page's form.** `p.Fill(&p.Page.Form.Email,
  "pa@").Blur(&p.Page.Form.Email)`, `p.Expect(field).Error("validate.email")`,
  `p.Submit()`, `p.ExpectRedirect("/welcome")`, over the page's connection
  or, with `viewtest.Plain()`, as a plain post.

### GraphQL

A GraphQL API from Go types and functions, with the schema and resolvers generated. See [GraphQL](/web/graphql).

- **GraphQL from Go.** Types are structs, fields their exported fields and
  methods, operations functions marked `@graphql.Query` or
  `@graphql.Mutation`, and `web.GraphQL("/graphql")` serves them. The
  compiler generates the schema and a resolver for every field — readable
  Go calling your functions and reading your fields, no reflection when a
  request resolves — appended to the package's Go and kept by `vuka eject`.
  Methods take arguments and dependencies as handlers do; pointers and
  `graphql:",omitempty"` are nullable; `time.Time` is `DateTime`,
  `graphql:",id"` an `ID`, text-marshalling types custom scalars, enums and
  typed constants enums. See [GraphQL](/web/graphql).

- **IDs round-trip.** An integer argument, input field or object field
  named `id`, or ending in `ID` or `Id` (`OwnerID`, `userId`), is an `ID`:
  written as `"7"`, read back as `"7"` or `7`, the resolver getting the Go
  integer. `@graphql.AsID("param")` and `graphql:",id"` force an `ID`,
  `@graphql.AsInt("param")` and `graphql:",int"` keep an `Int`. See
  [IDs](/web/graphql#ids).

- **Names from Go, overrides where you need them.** Lower camel fields and
  operations, Go type names, SCREAMING_SNAKE enum values without their
  type's name; `@graphql.Query("…")`, `@graphql.Type`, `@graphql.Input`,
  `@graphql.Field`, `@graphql.Arg`, `@graphql.Value`, a `graphql:"name"`
  tag, and `graphql.Naming{Fields: graphql.SnakeCase}` for the app.
  `@graphql.Deprecated("…")` deprecates without renaming. Two declarations
  taking one name are an error naming both ([E0803](/errors/E0803)); a
  `__` name is refused ([E0804](/errors/E0804)).

- **Inputs are forms.** A struct argument is checked as the form it is —
  `validate:` tags, `Clean<Field>`, `Clean`, dependencies injected — before
  the operation runs, each error a GraphQL error whose `extensions` carry
  `code: "INVALID_INPUT"`, the field's `path`, the `rule` and the message
  `key`. `ui.CheckForm` runs a form's checks once, for code outside a page.

- **Gates and errors as routes have them.** `@auth.Required`,
  `@auth.Requires` and the app's deny-by-default rule gate operations, and
  fields (a struct field's attribute or a method's decorator); a refused
  field is null with `UNAUTHENTICATED` or `FORBIDDEN` at its path. A
  `*web.Error` or a form's error is shown as is, anything else as
  "internal error" with the full text in the log (shown in development).
  `web.GuardCalls` is how a library gates them.

- **An engine of its own.** `github.com/vuka-lang/web/v2/graphql` parses,
  validates (every rule of the specification), coerces and executes
  documents — fragments, variables, directives, aliases, null propagation,
  introspection — with no dependencies, backed by a conformance suite. Query
  fields at one level resolve concurrently, mutations in order. Documents
  are cached by hash. Limits are on by default: depth 10, complexity 1000
  (lists multiplied by `first`/`last`/`limit`), aliases, fields, size and a
  10s timeout (`graphql.Limits`). Introspection is on in development only
  (`graphql.Introspection(true)`). The transport is GraphQL over HTTP: GET
  and POST, `application/graphql-response+json` and `application/json`,
  with its status codes.

- **`vuka graphql schema`** prints the schema's SDL; `-check
  schema.graphql` fails CI on a breaking change: a type, field, argument or
  enum value removed or renamed, a type changed, an input made non-null, an
  output made nullable. In development each GraphQL request is a call in
  the toolbar, with its operation, errors, statements and timeline.

- New diagnostic codes for GraphQL: [E0801](/errors/E0801)–[E0807](/errors/E0807).
  `@graphql.Subscription` is reserved for a later version
  ([E0806](/errors/E0806)).

- **Loaders.** `@graphql.Loader` on `func OrdersByUser(ctx, userIDs []int64,
  deps…) (map[int64][]Order, error)` makes `OrdersByUser` a loader type,
  which field methods and operations take as a dependency and `Load` or
  `LoadMany` from. A request gathers every key its fields ask for and calls
  the function once each field that can ask is waiting — a level of the
  query in one call, 1000 keys a call (`@graphql.Loader{Chunk: n}`) — keeps
  the values for the request, gives a missing key the zero value, and fails
  each waiting field at its own path with the function's error.
  `NewOrdersByUser(deps…)` makes one outside GraphQL. See
  [Loaders](/web/graphql#loaders).

- **orm relations load a level at a time.** A field of an orm model holding
  a relation — `orm.FK[T]`, `orm.M2M[T]`, a Go model's `*T` or `[]T` —
  resolves through `orm.LoadRelation`: one `IN (…)` query for the whole
  level, no code; `graphql:",noload"` reads only what the query loaded
  itself. `orm.LoadRelated(ctx, rows, relations…)` loads relations into
  rows read already. See [Relations](/web/graphql#relations).

- **Pagination.** `graphql.Connection[T]` (`UserConnection`, `UserEdge`,
  `pageInfo`, a lazy `totalCount`) and `graphql.Paginate(ctx, querySet,
  page)`, a `graphql.Page` parameter being the arguments `first`, `after`,
  `last` and `before`. A query set pages by keyset cursors on its ordering
  (`QuerySet.CursorPage`), by offset when its ordering isn't one of the
  model's own non-null columns; a connection's page size counts in the
  query's complexity. See [Pagination](/web/graphql#pagination).

- **The toolbar's GraphQL panels.** Each GraphQL request's record has a
  GraphQL panel: every field resolved, with its path, its time and the
  statements it ran, and every loader batch with its keys; the SQL panel
  names the field running each statement, and an N+1 the field repeating
  it. A GraphiQL panel runs queries against the app, completing fields and
  arguments from the schema; a browser opening the endpoint in development
  gets it. See [GraphQL in the toolbar](/web/graphql#toolbar).

- **`vuka vet` for GraphQL.** A field method of a type a list reaches
  querying the orm itself ([W0801](/errors/W0801)), and an operation or
  field method returning a list without a limit or a page
  ([W0802](/errors/W0802)).

- **An attribute's missing import is named.** `@graphql.Query` (or
  `@web.Get`, `@auth.Required`, `@orm.Char`…) in a file not importing its
  package is [E0215](/errors/E0215), with the import to add, rather than
  Go's `undefined: graphql`.

### Navigation

Pages that aren't live move in place over HTTP, as live pages do over their connection. See [Navigation](/web/navigation).

- **Pages that aren't live move in place.** A `ui.Link` on a page without a
  live connection is fetched with a `Vk-Navigate` header instead of
  loaded: the route runs as for a page load (guards, every layout's
  `Load`, the page) and the runtime patches the new page into `<body>`,
  keeping what didn't change — a field's focus and what was typed,
  `data-vk-ignore`, islands the new page renders in the same place — with
  the head merged, scroll, focus and `vk:navigate` as over a connection,
  and back and forward fetching their pages. A live page reached so
  joins, its mount hook run once. Another root layout, another build, a
  body with scripts of its own, a reply that isn't a page, a network
  failure or no reply in 10s load the page as before. Prefetch fetches the
  navigation's reply, three at a time, and the toolbar shows each
  navigation as the page. A request without the header is answered as
  ever. See [Pages that aren't live](/web/navigation#pages-that-arent-live).

- **`reload` and `@web.FullLoad`** keep a link, or every link to a page,
  the browser's: `<ui.Link href="/report" reload>` (`data-vk-reload` on an
  `<a>`), and `@web.FullLoad` on a page type or `web.FullLoad()` on a
  route.

- **`vuka run` says why a link loaded the whole page.** A navigation that
  falls back to a page load prints its reason once in the terminal (for a
  body with a script of its own, the tag, such as
  `<script src="/static/theme.js">`, and the fixes) and in the browser's
  console, and the toolbar's record of the navigation shows
  `full load: scripts`. Production stays silent. See
  [Why a link loaded the whole page](/web/navigation#why-it-loaded).

- **Pages with links load the runtime.** A page whose only runtime need
  is a `ui.Link` now gets the runtime's script (cached for good), so its
  links move in place; every runtime script names the build that rendered
  it (`data-vk-build-id`).

### Templates and tools

- **Markup unwraps `(T, error)` calls.** A call returning `(T, error)` in
  a hole, an attribute, a component's prop, a `for`'s range or an `if`'s
  or a `switch`'s condition is its `T`: `<span>{Store.Users()}</span>`
  compiles to `ui.Must(s.Store.Users())`, and an error fails the render as
  a `Load` or `Mount` error does — the page's status from a `*web.Error`,
  else 500, the error in the log, its text in the browser only in
  development, no partial HTML; on a live re-render, the error message a
  failing event gets. `ui.Must` panics to leave the markup and every
  render ui and web run stops the panic (`ui.Catch`). A call markup can't
  take — `(T, bool)`, three results, an error alone shown as a value — is
  [E0160](/errors/E0160) instead of Go's "multiple-value in single-value
  context", and hover on an unwrapped call shows its `T`. A call in markup
  runs on every render, each live re-render included: load queries once,
  in `Load` or `@ui.Mount` (#151).

- **Build errors say what is wrong, once.** A failed `vuka build`, `run`,
  `run -watch` or `vet` shows the errors of the packages that fail
  themselves, lower packages first, each at the `.vuka` or `.vuka.html`
  line and column you wrote (never a generated line) with a code frame;
  the files that fail only because they import one are counted in one
  line (`-v` lists them). Every error is shown, ten a package and then how
  many more (`vuka vet` shows them all). The common Go errors come with a
  hint when their cause is certain: the signature of a call given the wrong
  number of arguments and, in markup, the request's `ctx` it leaves out; an
  attribute or a package used without its import, named; an orm model's
  typed fields that weren't generated; a url the folder routes don't have.
  Under `run -watch` on a terminal each build's errors replace the last
  one's; the toolbar's build panel and the editor show the same. See
  [When a Build Fails](/tools/cli#build-errors).

- **`vuka lsp` answers every request in time while gopls is slow.** A
  completion in markup asks gopls about a scratch copy of the generated Go,
  and held the generated Go for its whole question; while typing, those
  questions queued, and the build of the edit queued behind them for as
  long as a busy gopls (a shared daemon serving another workspace) took to
  answer them. Each request on the edited file then waited for that build
  on the server's main loop, one after another, so a hover stayed on
  "Loading…" and a save's formatting ran on until the file was closed. A
  build now goes first (a completion's question to gopls gives way and the
  completion goes without it), a request waits for the build of an edit
  only once, a cancelled request is answered at once, and a request nothing
  has answered by the deadline is answered with nothing to show (formatting
  with no edits) rather than left waiting; an answer coming after that is
  dropped (#149).

- **Go to definition between components answers at once.** Since v2.6.0,
  hover, definition or declaration on a tag naming another package's
  component (`<components.PasswordField>`, `<layouts.Applicant>`) stopped
  `vuka lsp` for good: the check for an island read the package's
  directory under a lock the request already held. Every later request
  then waited for its deadline and got nothing — definition and peek on
  "Loading…", hovers that never came back, a save's formatting running on
  — until the editor was restarted. On an app with 35 shapes, each
  definition, type definition, references, hover and highlight on a
  component's tag, a prop's attribute and in the component's file now
  answers in milliseconds (the first after opening a file in about 3
  seconds, its build) instead of 15. Definition on a tag lands on the
  component's type in its `.vuka.html`, on an attribute on the prop's
  field; references of a component, or of a prop from its attribute or
  from the component's own file, list the tags and attributes using it in
  other packages' markup, and highlights no longer include entries
  without a place.

## v2.7.0 — skipped

The number was never released: no v2.7.0 tag exists. What was written for it
shipped in [v2.8.0](#v2-8-0-—-2026-10-27).

## v2.6.0 — 2026-10-26

- **Commands pushed from a hook reach their handlers.** A Push step in a
  command a component pushed with `PushJS` — from its `@ui.Mount` hook, an
  event or an Update method — took the next id in the handler list of the
  component's last render, and the component's next render numbered that
  list afresh. A render between the push and the event it sends lost the
  handler: the join adopting the session the page's HTTP render mounted
  renders every component again, and so does another component's event or
  a message. A data table whose mount hook pushed
  `ui.JS.Push(d.startCount)` to start an async count got
  `live: no handler "c3:75"` on every page load, and the count never
  started until something else ran it. Pushed commands' handlers now have
  ids of their own (`c3:0p`, `c3:1p`, …), kept per component across its
  renders for its last 64 pushes, so they work whenever the browser sends
  them, generic components included, and never name another handler. An
  event naming no handler says whose it would have been and why it's gone:
  `live: no handler "c3:75": views.Table[…] (c3): its last render has 75`,
  or that the component was unmounted.

- **Live errors keep their detail out of the browser in production.** Since
  the change above, that reason — Go type names with their packages,
  instance ids and handler counts — reached every visitor's browser. Outside
  development the reply is now the short form, `live: no handler "c3:75"`,
  and the full reason goes to the log with the session, the page, the
  handler and the component. The same holds for an event payload that
  doesn't parse (`live: click event payload doesn't parse`, not the JSON
  decoder's message naming Go types), a value whose `UnmarshalText` fails,
  and a handler taking a type a field can't bind. In development
  (`vuka run`, `web.Dev()`, `VUKA_ENV=development`) the browser's console and
  the toolbar get the full text, as before. ui's no-handler error is a
  `*live.NoHandlerError` (`Target`, `Component`) whose `PublicMessage` is the
  short form.

- **`vuka run -watch` starts at once when nothing changed.** Each start
  transpiled the module and ran go build and the linker before the app
  answered, a few seconds on a mid-size app (more on a cold cache or a busy
  disk) even when nothing had changed since the last run. A good build's
  binary is now kept in vuka's cache under a key hashing everything the
  build reads (the sources, `go.mod`/`go.sum`/`go.work`, modules replaced
  by directory, embedded files, flags, the go command's environment, the
  module's Go and vuka), and a start whose sources match a kept build runs
  it before transpiling, printing `● reusing the last build (no changes)`.
  The build runs all the same in the background: one that comes out
  different is swapped in, with a warning naming the side whose inputs the
  key missed. The last three builds of a module are kept, so a branch
  switched back and forth hits too. On an app of 13 transpiled packages
  the app ran about 0.1 s after `vuka run -watch` started and answered in
  0.6–1.0 s (half a second of it the app's own start) instead of 4.2–6.7 s;
  on a busy machine it answered in 1.0–1.8 s instead of 9–11 s. A start with
  changes costs what it did. `-fresh` or
  `VUKA_REUSE=off` builds first; `vuka build` always builds
  ([#118](https://github.com/vuka-lang/vuka/issues/118)).
- **A module built by a newer Go than vuka's is an error, not a panic.**
  vuka reads the export data of a module's imports with the importer of
  the Go that built it, and the go command writes that data in the format
  of the Go that builds the module, which its go.mod's `go` or `toolchain`
  line (or `GOTOOLCHAIN`) may make newer. Go changes the format even in
  point releases (go1.27.2 writes data go1.27.1 can't read), and vuka
  panicked reading it. Now `vuka build`, `run`, `run -watch`, `test` and
  `vet` stop before transpiling when the module's Go is newer than vuka's,
  `vuka lsp` shows it as a diagnostic, and either names both Gos and the
  command that reinstalls vuka (and vukavet) with the module's:
  `GOTOOLCHAIN=go1.27.2 go install github.com/vuka-lang/vuka/cmd/vuka/v2@…`.
  `vuka version` prints the Go that built vuka and, inside a module, the
  Go that builds it, with the same warning when that is newer
  ([#114](https://github.com/vuka-lang/vuka/issues/114)).
- **`vuka run -watch` runs on Windows.** It built the app to a file without
  `.exe`, which Windows doesn't run, so every build failed to start with
  `executable file not found in %PATH%` and nothing served. Every binary
  vuka builds and runs now gets the system's suffix. On Windows the app is
  asked to stop with a `CTRL_BREAK_EVENT` (`os.Interrupt` in Go), as
  Windows has no SIGTERM, in a process group of its own, so a swap stops
  it alone; it is killed with what it started when it doesn't stop within
  two seconds. Its look for changes asks each file for its size and time,
  as Windows' directory listing can still show a file as it was before a
  save, which left the save unseen. Vite, Tailwind and typescript-language-server installed
  with npm run through their `.cmd` shims, the standalone Tailwind CLI is
  found on PATH under its released name (`tailwindcss-windows-x64.exe`),
  the hint for installing Tailwind fits the system (`brew` on macOS only),
  and the language server's file URIs carry drive letters
  (`file:///C:/…`). `vuka routes` prints its files' paths with slashes on
  every system. CI now builds and runs a new app on Windows
  ([#115](https://github.com/vuka-lang/vuka/issues/115)).
- **The language server no longer keeps gopls busy for minutes.** After a
  build it opened every generated Go file in gopls at once, and gopls
  loads each file it doesn't know with a `go list` of its own, writing
  every open buffer to disk first: on a module of a few hundred files
  that kept gopls at several cores for minutes, and the editor's own
  file waited behind it. The generated files now reach gopls a package
  at a time, in dependency order, each package once gopls has loaded the
  one before, and the packages of the files the editor shows go first.
  On a module of 46 packages and 489 files gopls used about 3 CPU-minutes
  instead of 19 and answered in 14 seconds instead of 5 minutes. A build
  that changes nothing sends gopls nothing, and an edit sends the files it
  changed ([#108](https://github.com/vuka-lang/vuka/issues/108)).
- **Builds transpile only what changed while an import doesn't
  resolve.** An import nothing provides — one being typed — made every
  later build of `vuka lsp` and `vuka run -watch` transpile the whole
  module again. Only the packages whose inputs changed are transpiled now,
  and an edit undone reuses what was transpiled before it
  ([#109](https://github.com/vuka-lang/vuka/issues/109)).
- **Cold builds read the module once.** A build on an empty cache read
  each of the module's directories again from every step that looked at it
  (the `build/` mirror once for every file in it), and started a `go list
  -export -deps` for each import that type-checking reached and the first
  `go list` hadn't covered: those of the module's plain Go packages, the
  runtime, ui's state package and component files named by relative path.
  Each `go list` reads every package the import depends on. On a busy disk
  that made a first build take minutes. A build now reads each directory
  once, one `go list` covers every import, a relative path is never asked
  of the go command, and the orm tool's binary is found once a process
  instead of `go tool orm` (or `go run`) being run for each package of
  models. `VUKA_CACHE=<dir>` puts vuka's caches in that directory, and
  `vuka run -watch` names a step of a rebuild that takes more than three
  seconds ([#104](https://github.com/vuka-lang/vuka/issues/104)).
- **A test file no longer hides a processor variable.** A `_test.go`
  declaration of a folder-page package named like a context processor's
  variable (`func page(…)`, `request`, `user`) made the package's
  templates read it instead of the variable, so the package stopped
  compiling — `undefined: page` — once the test file was there. The
  compiler now decides what a name means from the package's non-test
  files: a template reads the variable, in the test build too, and a test
  file may declare the name ([#101](https://github.com/vuka-lang/vuka/issues/101)).
- **`vuka test ./...` and `vuka vet ./...` in route folders.** A vuka
  command tidying the Go-name directories of route groups and `[id]`
  folders (`group_admin`, `param_id`) removed the ones a running `vuka
  test` or `vuka vet` had made — the editor's language server does on
  every build — so the go command failed with `chdir …/group_admin: no such
  file or directory`. Each run now marks the directories it uses, and
  they stay until no running vuka has them marked. A route folder's own
  path is a package pattern too: `vuka test './pages/(admin)'`
  ([#102](https://github.com/vuka-lang/vuka/issues/102)).
- **`vuka fix ctx-vars` finds what `vuka vet` reports.** In a folder page
  the fixer reported "nothing to fix" where vet reported W0402: it
  transpiled the module without the folder routes' stubs, so a page
  package wasn't linked to the main listing the processors, and no
  warning — so no rewrite — was made. It now transpiles as vet does, and
  names a file it skips because it doesn't compile
  ([#103](https://github.com/vuka-lang/vuka/issues/103)).
- **The language server always answers.** Semantic tokens, hover,
  completion and definition on a `.vuka` or `.vuka.html` file no longer
  wait forever for a busy gopls, such as a shared daemon still loading
  another workspace. After 15 seconds the editor gets what vuka knows
  without gopls, such as the markup's own tokens, and gopls is told to
  cancel. The editor's `$/cancelRequest` now reaches gopls for these
  requests too. A request sent while a build runs gets the same answer at
  the deadline instead of waiting for the build. Writes to gopls no longer
  wait for gopls to read them, so a gopls that stops reading doesn't stop
  `vuka lsp` answering the editor ([#100](https://github.com/vuka-lang/vuka/issues/100)).
- **The toolbar no longer says “building…” after a build is done.**
  `vuka run -watch` wrote the build's state, which the development
  toolbar reads, after printing how the build went, and wrote a good
  build's state after starting its app, so the app's first look could find
  the last state. On Windows the state wasn't written at all when the app
  (or a virus scanner) had the file open as vuka replaced it, so the
  toolbar could stay on “building…” after the build had failed or
  finished. The state is now written before the message and before the
  app starts, and on Windows the replacement is tried again until the file
  is let go ([#93](https://github.com/vuka-lang/vuka/issues/93)).
- **An opened file's type errors no longer go missing.** gopls's
  diagnostics of a file's Go that arrived while the editor's text of the
  file was newer than the last build were dropped, and gopls doesn't send
  the same diagnostics twice: when the build of the newer text left the
  Go as it was (opening a file, or an edit undone), the file showed no
  errors until the next edit that changed its Go. They are now kept and
  shown once that build is done
  ([#93](https://github.com/vuka-lang/vuka/issues/93)).
- **Routes in a page package's Go.** When `vuka lsp` serves `.go` files
  (as VS Code's gopls through `go.alternateTools.gopls`) and `.vuka` files
  of a folder-route package, a hover on a page's or an endpoint's type name
  adds below gopls's hover the routes it serves (`POST /auth/logout` ·
  endpoint `logout.Index.Post`) with its guards, layouts and middleware; on
  a handler's or an endpoint's method (`Post`, `Get`, `Delete`…) the route
  it serves; on a live page's event method the page it is an event of. The
  route code lens is above handler and endpoint methods, and an endpoint's
  type gets one with all its methods (`GET, POST /api/orgs · endpoint`).
  Paths are the ones `vuka routes` prints: `[id]` folders as `{id}`, route
  groups left out. A `.go` file outside the pages keeps gopls's answers
  as they are ([#123](https://github.com/vuka-lang/vuka/issues/123)).
- **`web.LiveCompression` sets how live sockets compress.** Live sockets
  already negotiated permessage-deflate without context takeover, so
  browsers got compressed messages. That behaviour is now an option,
  documented with its numbers: `web.NoContextTakeover` (the default),
  `web.ContextTakeover` and `web.Off`. Messages under 256 bytes are no
  longer compressed (the threshold was 512). On a session of a 200-row live
  list page, 3.3 MB of messages took 245 KB on the wire. Context takeover
  saved 2% more but held about 800 KB per open socket (8 GB at
  `web.LiveMaxConns`' 10,000, against 2 KB without it), so the default
  stays. The framework's Go test clients now negotiate compression as
  browsers do ([#127](https://github.com/vuka-lang/vuka/issues/127)).
- **Responses are compressed, and static files revalidate.** Pages,
  JSON and assets went out uncompressed, and `app.Static` files with no
  `ETag`, `Last-Modified` or `Cache-Control`, so browsers fetched them again
  on every page. Responses now go out in brotli, else gzip, when the browser
  takes it, with `Vary: Accept-Encoding`: a 200-row list page of a
  `vuka new` app takes 4.6 KB on the wire instead of 268 KB (7.7 KB in
  gzip), `/_vuka/live.js` 23 KB instead of 79 KB, `app.css` 4.5 KB instead
  of 25 KB. What handlers write is compressed as it goes out (brotli quality
  5, about a millisecond on that page), a flush sending what was written so
  far; bodies under 1 KB, images and other compressed types, `Range`, `HEAD`,
  `204`/`206`/`304`, a handler's own encoding, `no-transform`, event streams
  and WebSocket upgrades are sent as they are. `vuka build` embeds the
  stylesheet's, the components' scripts' and the island chunks' brotli and
  gzip (`web.RegisterEncoded`), the Vite plugin and `vuka build-islands`
  write a `.br` and a `.gz` beside a frontend's files, and each encoding has
  its own `ETag`. `app.Static` files get a content `ETag`, `Last-Modified`
  when the file system has times, a `304` on revalidation, and
  `public, max-age=0, must-revalidate` (cached for good when the name
  carries a hash); the `.br` or `.gz` beside a file is sent when there is
  one. Island chunks and modules under `vuka run` now have an `ETag` too,
  so a reload revalidates them instead of downloading them again.
  `web.Compression(level)` sets how hard, `web.Compression(web.Off)` turns
  it off behind a proxy that compresses; it is on under `vuka run` as well,
  and the toolbar's Request panel shows the bytes sent
  ([#126](https://github.com/vuka-lang/vuka/issues/126)).
- **A page's script is a component script.** `component<T>` works on a
  page shape with the same `ctx` as a component's: `ctx.live`,
  `ctx.state`, `ctx.ref`, `ctx.on` (the page's `PushEvent`), `navigate` and
  `patch`, and `update(next)` when a patch that keeps the page mounted
  changes its props. `page<T>((el, live, ctx) => …)` stays as its alias,
  `ctx` its new third argument; two-argument scripts keep working. Fixes
  found on the way: a script calling `ctx.state` mounted on the wrong
  element, as its states were written over the root's scope (they are
  `data-vk-st` now); a live shape's script couldn't push its methods
  (`live: … takes no push named Reorder`); a shape whose struct is in its
  `<script lang="go">` got no props or methods in the script's types; and
  `ctx.state(…).watch` missed changes when the script mounted before the
  live runtime.
- **TypeScript in shape scripts works out of the box in VS Code.** The
  extension bundles `typescript-language-server` and runs it with VS
  Code's Node and the TypeScript inside VS Code (the module's own
  `typescript` wins), on macOS, Linux and Windows. `vuka lsp` takes it as
  `-tsls`, `-tsls-node` and `-tsserver` (`VUKA_TSLS`, `VUKA_TSLS_NODE`,
  `VUKA_TSSERVER`), so other editors can point at one too.
- **The names a script passes as strings are typed.** `ctx.ref` completes
  the markup's `ref="…"` names, each its element's DOM type; `ctx.on` the
  events the Go's `PushEvent` calls send, with their payloads' types;
  `ctx.emit` the `on…` attributes of a component's root (a type error on a
  page, which has no parent); `navigate` the app's folder routes; and
  `patch({ q: "x" })`, a new form of `patch`, a page's `@ui.URL` keys. A
  live method's hover shows its Go doc, go to definition on
  `ctx.live.reorder` opens `func (p *Index) Reorder`, and the method's
  references list the scripts calling it. In a script, `listen` completes
  an event listener removed on `destroy`, and an import's specifier
  `vuka:component` and the module's npm packages. `vuka vet` reports a ref,
  state or event a shape lacks, and `ctx.emit` in a page
  ([W0308](/errors/W0308)). A guide, [Component Scripts](/ui/scripts),
  covers when to write a script, the whole `ctx` and worked examples
  ([#138](https://github.com/vuka-lang/vuka/issues/138)).

- **A template with a script or a scoped stylesheet can fill a
  component's slots.** Either makes the template a scoped component, and
  every element its markup writes got the scope's `data-vk-s` — the
  `<slot:…>` elements too, which render nothing. A page filling a table's
  repeated slot failed to build with
  `error[E0106]: <slot:column> has no attribute data-vk-s; its fields are Key, Label, Cell`
  (a single slot: `<slot:caption> takes no attributes`). Slots are no
  longer marked; the elements of their content are, with the scope of the
  template that wrote them. And a script's props went on the markup's first
  tag even when it was a component's: `<components.Table rows={rows}>`
  failed with `<components.Table> has no attribute data-vk-p`, and
  `<components.Table[Row] rows={rows}>` with
  `error[E0101]: unexpected '[' in <components.Table>`. When the markup
  starts with a component's tag or a slot, a
  `<vk-c style="display:contents">` around it carries the props and the
  scope: the root the script mounts on, once
  ([#135](https://github.com/vuka-lang/vuka/issues/135)).

- **Island imports can start at the module root.**
  `import Form "@/web/islands/Form.vue"` names the file from the directory
  holding `go.mod`, so a page deep in `pages/(admin)/users/[id]/` needs no
  `../../../..`, and moving it doesn't break the import. Relative paths
  work as before, and both spellings of one file are the same island.
  A missing file is E0303 with the written path and the file it resolved
  to; a path that leaves the module root (`@/../x.vue`) is refused
  ([#111](https://github.com/vuka-lang/vuka/issues/111)).

## v2.5.0 — 2026-10-24

- **Hooks on generic shapes.** `@ui.Mount`, `@ui.OnChange` and
  `@ui.Loads("group")` on a method of a generic component compile and run
  per instantiation: they go into its `LiveSchema`, now written as a method
  of the generic type (`func (t *Table[T]) LiveSchema(…)`), so `Table[Task]`
  and `Table[User]` on one page each mount. A hook attribute on a method of
  a type that isn't live is [E0130](/errors/E0130) instead of being lowered
  as a call of the islands' `ui.Mount(props)`
  ([#87](https://github.com/vuka-lang/vuka/issues/87)).
- **Field attributes on generic components.** `@ui.URL` (with `.Default`),
  `@ui.Bind`, `@ui.Defer` and the `validate` rules work on a generic live
  component's fields, each instantiation keeping its own URL parameters
  under its `urlKey`. [E0206](/errors/E0206) now covers only a generic
  type that isn't live, whose attributes would be registered for the type
  at package level (plain value attributes, `orm` models)
  ([#96](https://github.com/vuka-lang/vuka/issues/96)).
- **Context processors in folder pages.** A page under `pages/` — a route
  group's `(admin)` and a parameter folder's `[id]` included — reads
  `request`, `perms` and the app's processors' variables by name: main
  reaches those packages only through the generated `pages/route.go`,
  which the discovery now follows, also before `route.go` is first
  written. Hover and completion work there too
  ([#94](https://github.com/vuka-lang/vuka/issues/94)).
- **An app processor importing the app's packages.** A processor whose
  package imports another package of the module — one with shapes, or
  one the pages import too — no longer breaks that package's build: a
  processor's package and its imports don't get its variables (reading
  them would be an import cycle) and are compiled first. Where
  processors' packages and their readers still need each other, the new
  [E0428](/errors/E0428) names the processor and the cycle instead of
  an unrelated `could not import`
  ([#95](https://github.com/vuka-lang/vuka/issues/95)).
- **One spelling for request context in vuka files.** `vuka vet`'s
  [W0402](/errors/W0402) now reports `auth.Can(ctx, "x")`,
  `auth.Current(ctx)`, `auth.Current(ctx).Can("x")` and `web.Request(ctx)`
  (read through what `request` has) in markup and Go of `.vuka` and
  `.vuka.html` files, where `perms.Has("x")`, `user` and `request` give
  the same, tracked; when `main` doesn't list `auth.Context` or
  `web.RequestContext`, it says to. `vuka fix ctx-vars` rewrites them and
  drops the imports left unused, and the editor offers the same quick
  fix. [W0403](/errors/W0403) accepts `perms.Has("x")` in the event as its
  check. Plain `.go` packages keep `auth.Can`; from 3.0 the direct calls
  are a compile error in vuka files
  ([#97](https://github.com/vuka-lang/vuka/issues/97)).

## v2.4.0 — 2026-10-23

- **Context processors.** `web.ContextProcessors(…)` in `main` lists the
  functions that give every template request-level values: each a plain
  `func(ctx, deps…) (S, error)`, each exported field of `S` a variable.
  Built in, and listed the same way: `web.RequestContext` (`request`),
  `auth.Context` (`user`, `perms`), `web.MessagesContext` (`messages`, with
  `web.Flash`), `web.CSRFContext` (`csrfToken`), `ui.PageContext` (`page`).
  A processor runs only when a render reads one of its variables, once per
  request or live event; reads are tracked, so a staying layout showing
  `request.Path` updates that spot and stays. `web.Var[T](ctx, "name")`
  reads one in Go, `web.WithVars` gives other values below a context,
  `web.RefreshVars` runs a processor again, `web.Auth(p, gates…)` guards
  one, and `web.Browser(p)` (with `web.Personal` for one reading the
  visitor) lets islands read it; a `web.NotForBrowser` value such as
  `auth.Perms` is never sent. See [context processors](/web/context-processors).
- **Live renders follow the variables.** Each read is recorded against the
  component rendering it, and a processor's inputs with it
  (`web.RecordInput`; `web.Request` records the URL, `auth.Current` the
  identity and its permission version): an event, a broadcast or a
  navigation renders again only the components whose variables changed,
  and results carry across a live connection's pages while their inputs
  hold.
- **Permissions that change under a live page.** auth keeps a permission
  version per user, bumped by `Refresh`, sign-out, `auth.Impersonate` /
  `auth.StopImpersonating` and `RevokeUser`; `auth.Context` gives `user`,
  `perms` (`Has`, with wildcards) and `actor`, the real user while
  impersonating.
- **Flash messages and CSRF tokens.** `web.Flash(ctx, level, text)` (a
  signed cookie over HTTP, the next render on a live page) feeds
  `messages`; `web.ValidCSRFToken` checks `csrfToken`.
- **Testing with variables.** `viewtest.With(vars…)` and
  `viewtest.Context(ctx, vars…)` (`web/v2/viewtest`) give pages and
  contexts their own values.
- **Variables by name in templates.** The compiler reads `main`'s list,
  and a bare name in a shape, its script or a `.vuka` file that names
  nothing else reads the variable, typed: `{me.Name}` is
  `web.Var[*users.User](ctx, "me").Name`. Every package a main imports
  reads them, and one imported by several mains reads what all give
  ([E0422](/errors/E0422)); libraries read them with `web.Var`. Errors for
  a clash ([E0421](/errors/E0421)), a read without a `ctx`
  ([E0423](/errors/E0423)), a typo with a suggestion
  ([E0424](/errors/E0424)) and a list entry that is no processor
  ([E0425](/errors/E0425)).
- **vet for context processors.** `vuka vet` warns about a field or local
  shadowing a variable ([W0401](/errors/W0401)), `web.Request(ctx)` in
  markup where `request` would do ([W0402](/errors/W0402)), a control
  shown behind `perms.Has("x")` whose event checks no `x`
  ([W0403](/errors/W0403)) and a variable stored in a staying layout's
  `Load` ([W0703](/errors/W0703)); vukavet refuses a `web.Browser`
  processor reading the visitor without `web.Personal`
  ([E0426](/errors/E0426)) and checks every `web.Var` read the app links in
  against its list ([E0427](/errors/E0427)).
- **Context processors in the editor.** `vuka lsp` completes the variables
  and their fields, hover gives a variable's type and processor (`from
  users.Context (users/context.go)`), go to definition jumps to the
  processor and its entry in `web.ContextProcessors`, and variables have a
  semantic token type of their own, `vukaContextVar`.
- **Scaffolds list the processors.** `vuka new` writes
  `web.ContextProcessors` with the built-in processors into `main`, so
  they are visible and removable.
- **URL state on components.** A component's field marked
  `@ui.URL("tab")` is filled from the page's query as it renders and
  whenever the URL changes (a patch, back, forward); an event assigning it
  patches the page's URL, the other parameters kept, in place of the
  current history entry. A prop the parent passes wins, then the URL, then
  `@ui.URL("page").Default(1)` or the zero value; a field holding its default
  leaves the parameter out. A bare `@ui.URL` reads the route's path
  parameter of the field's name, and `vuka` reports a folder page rendering
  such a component without that parameter (E0340). See
  [URL State](/web/url-state).
- **`urlKey` keeps two components apart.** `<Table urlKey="requests"/>`
  keeps that instance's parameters as `?requests.page=`; `vukavet`'s new
  `urlstate` check warns when two components one markup renders keep one
  parameter (W0307).
- **`web.Query` from events.** `web.Query.Set(ctx, "status", "open")`,
  `Del`, `Update(ctx, func(url.Values))` and `Get` edit the live page's
  query as one patch per event, without a history entry unless given
  `web.Push`. An `Update` taking `web.URLParams` itself keeps a page mounted
  while its components follow the URL; a Live page's field marked
  `@ui.URL("q")` binds `?q`. `ui.JS.PatchReplace` and livetest's `Back`,
  `Forward` and `History` are new.
- **URL state in the editor.** `vuka lsp` hovers `@ui.URL` with the
  parameter, its default and its `urlKey` form, and completes the package's
  keys inside `@ui.URL("…")`.

## v2.3.0 — 2026-10-23

- **Shape outline and sticky scroll.** `vuka lsp` gives a `.vuka.html`
  shape's struct the whole file down to the end of its markup, holding its
  fields, methods and the markup's elements (`section#todos.list`), so sticky
  scroll keeps the struct pinned over the markup; the methods the markup
  compiles to, and symbols that map nowhere, leave the outline. The Go header
  folds as one. See [keeping the struct in view](/tools/editors#outline).
- **Format Selection.** `textDocument/rangeFormatting` for `.vuka` and
  `.vuka.html` files: `vuka fmt`'s changes on the selected lines only.
- **Markup completion.** Every ARIA attribute with its values and the
  WAI-ARIA roles; the event handlers each element fires (`onSubmit` on a
  form, `onClose` on a dialog, playback events on media), each saying the
  handler forms; `ref`, and the file's refs inside `ui.Ref("…")`. See
  [completing attributes, events and refs](/tools/editors#attributes-events-refs).
- **Keyed loops.** In a range loop over items with an `ID`-like field, the
  first element completes with `key={item.ID}`, and `for` on a markup line
  offers a keyed loop, so [W0102](/errors/W0102) doesn't come up. See
  [keying a loop's items](/tools/editors#keying-loops).
- **VS Code extension 0.8.0.** Defaults that make Tailwind CSS IntelliSense
  find classes in shapes (`class="…"`, `class={…}` strings, `…Class` helpers)
  and turn Emmet on in `.vuka.html` files. See [Tailwind
  CSS](/tools/editors#tailwind).
- **Shape names coloured by what they read.** `vuka lsp` gives the names in
  a `.vuka.html` file's markup semantic tokens of their own — a prop,
  server state, browser state, an event, a component tag, a template local —
  after gopls's in the legend; the VS Code extension maps them to scopes
  themes colour apart. See [telling shape names apart](/tools/editors#shape-tokens).
- **Hover on holes and events.** A hole's name says what it reads, its type
  and where it is set (`set in mount (@ui.Mount)`); an `on…` attribute says
  whether it runs on the server and patches the page, or runs in the
  browser. See [seeing what a name reads](/tools/editors#holes-events).
- **Component tags.** Completion in a component's tag lists its attributes
  with their types, required ones marked (a function's parameters; a
  struct's props may be left out); hover on the tag shows them and links
  its file. See [writing component tags](/tools/editors#component-tags).
- **Routes in the editor.** A code lens above each page and handler (`GET
  /orgs/{org} · live · layout org.Layout · guard org.Guard`), `urls` chains
  and literal `href`s as links and definitions to the page, references on a
  page listing them, and renaming a page file or folder under `pages/`
  renaming the `urls` chains naming it. See [following
  routes](/tools/editors#routes) and [renaming pages](/tools/editors#renaming-pages).
- **Refactoring shapes.** `vuka lsp` extracts a selection of a shape's
  markup into a component of its own (**Extract component…**): a shape file
  in the script form, in `_parts/` beside a page or in the shape's package,
  its props the fields, variables and methods the selection reads, typed by
  the package's type check, and the tag passing them in the selection's
  place. **Move to the logic file** moves a shape's methods, one or all but
  `Title` and its hooks, from its script to the `.vuka` file beside it,
  imports following. Quick fixes for [W0102](/errors/W0102) (a key from the
  item's ID-like field or the index), [W0703](/errors/W0703) (the page's
  title read in the layout's markup; a current link marked with `ui.Link`'s
  `active`), [E0155](/errors/E0155), [E0142](/errors/E0142),
  [E0329](/errors/E0329) and [W0701](/errors/W0701) (on a `pages/` tree's
  `route.go`: `pages.Routes()` passed to the owning main's `web.New`, as
  `vuka fix routes` does). See [refactoring](/tools/editors#refactoring).

- **`<script lang="go">` shapes.** A `.vuka.html` file's Go goes in a
  `<script lang="go">`, the file's first element, and its markup follows
  `</script>`; the file is HTML to every HTML tool. Before and after:

  ```html
  package counter

  type Index struct{ count int }

  func (p *Index) Add() { p.count++ }
  <button onClick={Add}>{count}</button>
  ```

  ```html
  <script lang="go">
  package counter

  type Index struct{ count int }

  func (p *Index) Add() { p.count++ }
  </script>

  <button onClick={Add}>{count}</button>
  ```

  The end is found by Go's tokens, so `</script>` in a string or comment
  doesn't end it ([E0156](/errors/E0156) when nothing does); one script per
  file, first ([E0157](/errors/E0157)). Diagnostics, `vuka lsp` and source
  maps keep the file's positions. The header form still compiles in 2.x and
  is removed in 3.0; `vukavet` reports it ([W0107](/errors/W0107)), the editor
  offers a code action, and `vuka fix shape-script` or `vuka fmt -rewrite`
  converts files. Scaffolds, the docs, the ui kit and the examples use the new
  form. See [laying out the file](/ui/templates#the-file).
- **`<style>` in a shape.** `<style scoped>` after the markup is scoped to the
  shape's elements by the `data-vk-s` attribute, an id from the package and
  the struct's name (`:global(…)` escapes it; slot content keeps the caller's
  scope); a plain `<style>` is the app's global CSS, bundled once even when
  two shapes hold the same stylesheet. See [scoped
  stylesheets](/web/assets#scoped-stylesheets).
- **`vuka fmt` formats the whole shape.** The Go as gofmt does, the markup
  indented two spaces a level with its statements and holes gofmt'ed and long
  tags wrapped an attribute a line, void and childless component tags closed
  (`<br />`, `<ui.Badge />`), and the CSS of a component's `<style>` —
  changing only whitespace that doesn't render. `vuka.toml`'s `[fmt]` table
  sets the `width` (100) and turns on Tailwind class ordering
  (`tailwind = true`, off by default). New flags: `-check` for CI, `-rewrite`
  for the script form. Format-on-save and Format Selection use the same rules.
  See [formatting shape files](/tools/cli#fmt-shapes).
- **Scoped slots.** A slot field of a func type returning `ui.Node`
  (`Row func(T, int) ui.Node`) takes `<slot:row let={t, i}>…</slot:row>`:
  the content is the function's body, `let` names its values with the
  field's types, generic components included (`<components.List[Task]>`).
  See [passing values to a slot](/ui/templates#scoped-slots).
- **Repeated slots.** A slice-of-structs field (`Columns []Column[T]`) takes
  one element per `<slot:column …>`, in order: attributes set the struct's
  fields, the content its one func or `ui.Node` field. `ui.Table` and
  `ui.DataTable` take their columns this way, their Go API unchanged. See
  [repeating a slot](/ui/templates#repeated-slots).
- **Slot fallback content.** In a component's own markup,
  `<slot:actions>…</slot:actions>` renders Actions, or the content when the
  caller left the slot out (`ui.SlotOr`); `ui.Has(node)` reports whether a
  slot was filled, false for nil and white space. See [giving a slot
  fallback content](/ui/templates#fallback).
- **Required slots.** A field tagged `vuka:"required"` is filled at every
  tag, else [E0158](/errors/E0158). See [requiring a
  slot](/ui/templates#required).
- **Slot errors name the slot.** A slot the component doesn't have suggests
  the nearest (`did you mean <slot:actions>?`); a `let` on a slot that takes
  no values, or naming more than it passes, says so.
- **Slots in the editor.** `<slot:` inside a component's tag completes its
  slots with their types (scoped and repeated ones with a `let`); a `let`'s
  names are template locals for the slot's content, coloured as such, and
  hover on one shows its type. See [writing component
  tags](/tools/editors#component-tags).
- **Text for a node.** Quoted text setting a `ui.Node` prop is that text:
  `<ui.Card title="Members">`.
- **Closing a generic tag.** `</List[Task]>` closes `<List[Task]>` as
  `</List>` does, in the compiler and in `vuka fmt`.

### Fixes

- A shape being written — its struct and no markup yet, or a first tag half
  typed — crashed the compiler (`index out of range [-1]`), and with it
  `vuka lsp` on every keystroke until the editor stopped restarting it. It
  is [E0148](/errors/E0148) now, in both forms.
- `vuka lsp` no longer exits on a compiler panic: the file gets an
  [E0001](/errors/E0001) diagnostic with the panic's message, the stack goes
  to the server's log, and the server keeps serving.
- `vuka add page` in an app whose `main` didn't pass `pages.Routes()` to
  its app yet — one made with templ views or as an API, or any app without
  a `pages/` tree — wrote the page and left it unserved. It now adds the
  `pages` import and `pages.Routes()` to the `web.New` of the main that owns
  `pages/`, in `main.go` or `main.vuka` (into the option list `web.New`
  spreads, when it spreads one), and leaves a main that passes it already
  as it is; `vuka add module` does the same when it writes the module's
  page. When it can't tell which main serves the pages, or can't find the
  call, it prints the line to add and where. `vuka fix routes` makes the
  same change, and [W0701](/errors/W0701) points to it.
- `vuka lsp` drops gopls's `go.mod` diagnostics about `malformed import
  path ".../(admin)"` (and `[id]`) for Go files in route-group and parameter
  folders; those packages are still type-checked through the packages vuka
  maps them to.

## v2.2.0 — 2026-10-23

An admin shell — a menu of links in collapsible groups, a header with the
page's title and breadcrumbs, the page below — stays across navigations
and follows the page. See [a header that follows the
page](/web/folder-routes#page-headers) and [the current
group](/web/navigation#the-current-group).

- **Breadcrumbs from the page.** A page with `Crumbs() []ui.Crumb` gives
  its trail, each `ui.Crumb` a `Label` and an `Href` (`""` for the page
  itself), read in a layout with `ui.PageCrumbs(ctx)` as `ui.PageTitle(ctx)`
  reads its title; web reads it when it reads `Title`, and
  `ui.WithPageCrumbs` sets it. A layout that stays renders its markup again
  for every page, so a heading and crumbs read there are the new page's
  while its `Load` doesn't run again.
- **The current link's group.** An element marked `data-vk-active-within`
  is `"true"` while it holds the current link (`ui.Link`'s `active`) and
  `""` when not; a `<details>` so marked opens when the current link comes
  inside it, as the page loads and on navigation, and is the visitor's to
  close.
- A layout reading the page's title or breadcrumbs in its `Load`, or in
  what `Load` calls, reloads on every navigation (`web.ReloadLayout`), as
  one reading the request does; vukavet's [W0703](/errors/W0703) says so
  and points at reading them in the markup.

> [!NOTE]
> Upgrading: a layout storing `ui.PageTitle(ctx)` in its `Load` showed the
> first page's title after 2.1.0's navigations; it now loads on every
> navigation, and vukavet warns. Move the read to the markup and it stays.

### Fixes

- `vuka new` writes a `package-lock.json` beside each frontend's
  `package.json` (the Vue, React and Svelte frontends and the islands'
  `web/`), and the first install runs `npm ci` from it: npm 10, which
  Node.js 20 and 22 ship, crashed resolving those packages from scratch
  (`Cannot read properties of null (reading 'edgesOut')`). Before running
  npm, vuka checks its version: npm 10 installing from a lockfile is a
  warning, and npm 10 installing without one, or adding packages, stops
  with [E0610](/errors/E0610) and the fix, `npm install -g npm@11`.
  `vuka doctor` shows npm's version. pnpm, yarn and bun aren't checked.
- A `<details>` the visitor opened or closed keeps that state when a
  render leaves its `open` as it was; in 2.1.0 the render of a layout that
  stays, on every navigation, closed the menu groups the visitor had
  opened.
- A `.vuka.html` file imports a sibling file's package only for a real
  selector (`time.Now()`): a string or a comment naming it, `"any time."`,
  no longer adds an import the go command reports unused.
- Assigning several tracked fields at once compiles in every form: fields
  of a tracked struct (`c.q.Path, c.q.Page = "", 1`), a field beside a
  field of another (`c.note, c.q.Path = "gone", ""`), and values with no
  type of their own, `nil` or `-1` into an `int64`, which take their
  place's type. See [selectors and mutable
  values](/ui/stateful#selectors-and-mutable-values).
- `delete(p.items, k)`, `clear(p.items)` and `copy(p.slots, src)` on a
  tracked field are writes of it, so the session sees the change; in 2.1.0
  they changed the value unmarked, and the page kept its last render.
- A component's prop of type `ui.JSChain` (or `any`) takes an `on…`
  attribute's statements, `<Chip onClick={manage = !manage}/>`, as an
  element's does, to forward to its button; a prop of a func type is
  [E0101](/errors/E0101) with the prop to declare. See [handing a click to a
  child](/ui/state#click-to-a-child).

## v2.1.0 — 2026-10-23

Folder routes learn three folder conventions, so a page tree can say which
pages share a shell, which share a document, and which files are no page.
See [Folder routes](/web/folder-routes#route-groups).

- **Route groups.** A folder in parentheses, `pages/admin/(console)/`, adds
  no segment to the URL; its `_layout.vuka.html`, guard and middleware apply
  to the pages inside it alone, nested inside the layouts above it. A
  sign-in page at `pages/admin/auth/login.vuka.html` is then
  `/admin/auth/login` outside the admin shell and its guard, beside
  `pages/admin/(console)/index.vuka.html` at `/admin`. The go command sees a
  group as `group_console/`; typed URLs leave it out
  (`urls.Admin.Auth.Login`); `vuka routes` names its layout and guard;
  `vuka add page /admin/(console)/members` makes a page in it.
- **Root layouts.** A layout with no layout above it is a root layout, the
  document of the pages below it: with no `pages/_layout.vuka.html`, each
  top-level folder or group may have its own, also below a parameter
  folder (`pages/[lang]/_layout.vuka.html`). Each route's root layout is in
  `vuka routes -json` (`root`), in web's `RouteInfo.RootLayout`, and on the
  page as `data-vk-root`; in-app navigation between two roots is a full
  page load, under one root a patch as before.
- **Private folders.** A folder of `pages/` named with a leading
  underscore, `pages/_parts/`, routes nothing: its components and helpers
  are a package the pages import, by its Go name
  `example.com/app/pages/private_parts`.
- **Layouts that stay.** A live page navigating to another page under the
  same folder layouts keeps them: from the outermost down to the first
  that differs (another layout, or other path parameters), a layout's
  `Load` doesn't run again, and its elements, scroll, client state, live
  components and islands stay in the page; only what is below the deepest
  shared layout is swapped. Guards run on every navigation all the same.
  A layout whose methods read the request — `web.Request`, its URL or
  query, an `*http.Request` — loads and renders on every navigation as
  before: `vuka` registers it with the new `web.ReloadLayout`, and
  vukavet warns ([W0703](/errors/W0703)). See [layouts that
  stay](/web/folder-routes#layouts-that-stay).
- **The current link.** `ui.Link`'s `active` (`"exact"` or `"prefix"`)
  and `activeClass` mark the link matching the address with
  `aria-current="page"` and the class, in the browser, on load, after
  every navigation and on back and forward: a layout's menu follows the
  page without reading the request. See [the current
  link](/web/navigation#the-current-link).
- **Prefetch.** A `ui.Link` the browser loads as a page is fetched ahead
  on hover, focus or touch (`prefetch="viewport"`: once in view;
  `prefetch="off"`: never), same-origin `GET`s only, none when the visitor
  saves data, kept 30 seconds. A prefetched live page's session waits
  parked for the page to open, so its mount hook runs once. See
  [prefetch](/web/navigation#prefetch).
- A navigation's reply carries the new page's title, which the runtime
  sets on the document, and resets the scroll of the page's `<main>` along
  with the window's.
- ui: `ui.Keyed(key, node)` scopes the stateful components in a node as an
  element's `key` does, without markup; `live.Route.Keep` keeps a
  navigation's instances in place as a patch does.
- New diagnostics: [E0722](/errors/E0722) two routes on one URL told apart
  only by a group, naming both files; [E0723](/errors/E0723) a name in
  parentheses that is no group; [E0724](/errors/E0724) the home page
  outside the top-level groups' root layouts.
- **Go in route folders.** A `.go` file in a group or a `[id]` folder —
  logic or `_test.go` — is the folder's package: vuka copies it, with a
  line directive naming it, where the go command sees the folder
  (`group_console/`, `param_id/`), for `vuka build`, `run`, `test`, `vet`
  and `gen`, and `vuka lsp` type-checks it there, its errors and
  definitions at the real file. So does one beside Vuka source in a private
  folder. In 2.0.0 each was [E0716](/errors/E0716), which now names only a
  `.go` file of another package than its folder's, or one named `[id].go`.
  The Go-name directories are the overlay's alone: vuka no longer makes
  empty `param_id/`, `group_admin/` or `private_parts/` directories in the
  source tree (`vuka test` and `vet` make them for their run only), and
  removes empty ones an older vuka left; `vuka gen -inplace` still writes
  its files there.
- **Route files on disk under `vuka run`.** `vuka run` and `vuka run
  -watch` write `pages/route.go` and `pages/urls/urls_gen.go` to disk
  when their text changes (the overlay holds the same), so an editor
  resolves the `pages` and `pages/urls` imports of hand-written code; in
  2.0.0 they were in the build's overlay alone. They are generated:
  gitignore them. Nothing else `vuka run` generates is written.
- Upgrading: a folder under `pages/` named `(x)` or `_x` meant nothing
  before and is a group or a private folder now; a private folder holding
  Vuka source compiles as `private_x`, so its importers name that path.
  The vuka command of v2.1.0 needs web v2.1.0: it registers a layout
  reading the request with `web.ReloadLayout`, and the full-load
  navigation between root layouts and the layouts that stay come with it.

### Fixes

- A page's `Post`, `Put`, `Patch` or `Delete` handler may take a provided
  dependency as a pointer beside its body struct (`Post(ctx, store
  *Store, form PetForm)`); 2.0.0 read the pointer as a second body,
  [E0709](/errors/E0709). A page whose markup sends one of those names as
  an event is E0709 now, rather than the event being taken as the handler.
- The constructor Vuka writes for a type whose fields differ only by case
  (`Greeter`, `greeter`) gives each its own parameter.
- `p.rows = load()?` on tracked state sets it once the call succeeds, as
  `rows := load()?; p.rows = rows` would; and `p.a, p.b = p.b, p.a`
  assigns tracked fields too. Both were [E0150](/errors/E0150).
- A stateful shape's value in a hole (`{Card{…}}`, `{c}`) renders as the
  component, by its address; one whose address can't be taken is
  [E0128](/errors/E0128) instead of text printed with `fmt`.
- Statements among a component tag's children (`label := …`) run before
  its `<slot:x>` content, which may read them.
- A component attribute reading browser state (`<ui.Show when={tab ==
  "b"}>`) is lowered as an element attribute's is, once the markup's bare
  names are known; one whose prop can't take a state is
  [E0125](/errors/E0125), not a Go type error.
- `vuka lsp` offers no completion in markup text or a quoted attribute's
  value: a sentence ending in a package's name (`…failing to sync.`) no
  longer gets Go items whose acceptance imports the package.
- Another package's model reads as one of this package's:
  `users.User.Objects` is `orm.Objects[users.User]()` (in 2.0.0 it was a
  method expression of `orm.Model`'s `Objects`), and `users.User.Name` the
  typed field.
- A shape's field named like a built-in (`Result`, `Option`) is the field
  in its markup.
- A component attribute names an initialism's field in lowerCamel: `id`
  for `ID`, `uid` for `UID`.
- A `{…}` naming a value in a `<style>` is [E0128](/errors/E0128): a
  stylesheet has no holes, and `style:--x={v}` sets a CSS variable.
- `vuka fmt` leaves a `.vuka.html` header's one-line struct as gofmt
  writes it.
- A `_test.go` file writing a page's tracked state is
  [E0155](/errors/E0155) naming the `_test.vuka` file to move it to, where
  the write is lowered.
- A shape's methods may live in a `.vuka` file beside its `.vuka.html`
  file: reads and writes of its tracked server state (`p.rows = v`,
  `len(p.rows)`, `p.n++`, `p.rows[i].Done = true`) and writes of its
  `ui.State` fields are lowered there exactly as in the header. In 2.0.0
  only the header's methods were, so a method beside the shape failed with
  a Go type error ([E0002](/errors/E0002)) naming `uigen.Assign`. See
  [where its methods live](/ui/stateful#where-its-methods-live).
- A `.go` file reading or writing tracked state — which the compiler can't
  rewrite there — is now [E0155](/errors/E0155), naming the field, the
  shape file declaring it and the function, and saying to move the method
  to a `.vuka` file or into the header.
- `vuka vet` runs [vukavet](/tools/vukavet)'s checks by default. In 2.0.0
  plain `vuka vet ./...` ran go vet's own analyzers, so vukavet's reports
  (a live list without keys, [W0102](/errors/W0102), among them) appeared
  only with `-vettool=$(go tool -n vukavet)`. It now uses the app's `go
  tool vukavet` when its `go.mod` declares the tool, else a `vukavet`
  beside `vuka` or on `PATH` of its version, else one it builds at its
  version into the user's cache, and says on stderr when there is none.
  `-vettool=…` still overrides it; `VUKA_VUKAVET` names one, or `off` for
  go vet's own analyzers only. An app that passed `vuka vet` may now see
  vukavet's warnings.
- A folder page's unexported dependency fields are injected: a page
  `pages/route.go` builds with `&T{}` gets each unexported field of a
  provided type (`users *users.Service`) set for the page, its mount hook
  and its `Post`, `Put`, `Patch` and `Delete` handlers, as a page-backed
  island's are; so do a live folder page and a folder's layouts and
  guards. In 2.0.0 the field was nil unless the page had a `NewT` taking
  the dependency. Tracked state, `ui.State` fields, exported props and
  fields of types nothing provides are left alone; a dependency field the
  URL would bind too is [E0419](/errors/E0419). See [dependency
  fields](/web/dependency-injection#dependency-fields). Needs web v2.1.0.
- A composite literal setting a shape's tracked state, `Badge{count: 0}`
  or `&Badge{Label: "a", count: n}` (keyed or in order), in a `.vuka`
  file or a shape's header sets the field's tracked value; in 2.0.0 it
  was a Go type error naming `uigen.Assign`. In a `.go` file it is
  [E0155](/errors/E0155), naming the literal and saying where to move it.

## v2.0.0 — 2026-10-23

vuka 2.0 has one way to write each part of a UI: markup lives in
`.vuka.html` files, each declaring the one struct it renders above its
markup; a page is a file under `pages/`, its path its URL; a hook is a
method marked with its attribute; and a handler's parameters are filled by
their types. Two vuka apps now look alike, and the docs teach one form of
each thing. The design and its decisions are in the
[one-way RFC](https://github.com/vuka-lang/vuka/blob/main/docs/rfc/one-way.md).

Every module of the set moves to a `/v2` path, and the orm with it:

| 1.x | 2.0 |
|---|---|
| `github.com/vuka-lang/vuka` | `github.com/vuka-lang/vuka/v2` |
| `github.com/vuka-lang/ui` | `github.com/vuka-lang/ui/v2` |
| `github.com/vuka-lang/web` | `github.com/vuka-lang/web/v2` |
| `github.com/vuka-lang/orm` | `github.com/vuka-lang/orm/v2` |
| `github.com/vuka-lang/vuka/cmd/vuka` | `github.com/vuka-lang/vuka/cmd/vuka/v2` |
| `github.com/vuka-lang/vuka/cmd/vukavet` | `github.com/vuka-lang/vuka/cmd/vukavet/v2` |

The runtime is v2.0.0: generated code needs `github.com/vuka-lang/vuka/v2`
at v2.0.0. A 1.x app keeps building on its 1.x requirements; the
[compatibility promise](/project/compatibility) now applies to the v2 set.

v1 had no known production users, so it was ended to settle the design before
adoption.

```sh
go install github.com/vuka-lang/vuka/cmd/vuka/v2@v2.0.0
```

### One struct per `.vuka.html` file

- A `.vuka.html` file is a Go header — package clause, imports, one struct,
  its hooks and methods — then markup, from the first line starting with
  `<`. The struct no longer lives in a sibling `.go` file, and a file holds
  no second template: a partial is its own file, used as a tag.
- `.vuka` and `.go` files are logic only: services, models, helpers,
  `main`. Markup anywhere else is [E0151](/errors/E0151); a template file
  declaring no struct is [E0152](/errors/E0152), a second template in one
  [E0153](/errors/E0153).
- A file whose markup is one island tag is the page that island backs; its
  struct's exported fields are the island's props
  ([E0154](/errors/E0154)).
- A struct's fields say what they are: exported fields are props (on a page,
  filled from the path segment of their name, else the query), unexported
  fields are server state the page tracks — or dependencies, when their type
  is a pointer or interface the container provides — and `ui.State[T]`
  fields are browser state. A struct is live when it embeds `ui.Live`,
  declares a hook or wires a server handler in its markup.
- Writing `ui.HTML` by hand is [W0106](/errors/W0106); it stays the
  compiler's output.

### Client state is a field

`ui.State[T]` is declared as a field (or a package variable in a logic
file), read as a plain variable in markup and written by assignment in an
`on…` attribute: `onClick={open = !open}`, `onClick={tab = "env"; Save()}`.
Its Go API is `Get` and `Set`. `ui.UseState`, `ui.UsePageState`,
`Toggle`, `Inc`, `Dec`, `Reset`, `Derived`, `At` and `ui.Assign` moved to
`github.com/vuka-lang/ui/v2/uigen`, the package generated code calls;
`vukavet` reports a hand-written use ([W0105](/errors/W0105))
([Client state](/ui/state)).

### Folder routes

- A path parameter is a bracketed name: `pages/pets/[id].vuka.html` is
  `/pets/{id}`, a `[employer]/` folder holds a segment shared by a layout,
  several pages and an `api/` subtree, and `[path...]` is the catch-all. The
  parameter's type and `validate:` rules are the field of its name on the
  struct that reads it. `params.go` folders and their `Params` structs are
  gone ([E0714](/errors/E0714)).
- A folder's layout is its `_layout.vuka.html` ([E0715](/errors/E0715)).
  `guard.go` and `middleware.go` stay Go.
- The `vuka` command writes one file, `pages/route.go`, whose `Routes()` is
  the tree's registration; `main` passes it to `web.New`. A 1.x
  `pages_gen.go` in its way is [E0718](/errors/E0718).
- Pages are declared under `pages/` only: a page registered with a
  decorator or a `web.Routes` call is [E0720](/errors/E0720), a page under
  `pages/` whose markup is written in Go [E0721](/errors/E0721), and a
  hand-written `web.PageRoute`, `LayoutOf`, `GuardOf`, `UseOf` or `Receiver`
  [W0702](/errors/W0702). `app.Get` and the other route methods stay, for
  APIs in Go.
- A `pages/` directory beside a `package main` is that main's routes, so a
  module holds several apps ([Several apps in one module](/web/folder-routes#several-apps-in-one-module)).

### Hooks are attributes

`@ui.Mount`, `@ui.OnChange` and `@ui.Loads("group")` on a method, and
`@ui.Bind`, `@ui.URL` and `@ui.Defer` on a field, are the only way to
declare a hook. A method named `Mount` or `Changed` is an ordinary method —
and, being exported, an event the browser can call
([E0337](/errors/E0337)); the constructor hooks `OnMount`, `Loads` and
`OnChange` on `ui.Live` are [E0338](/errors/E0338). A hand-written
`LiveSchema` method is reported by `vukavet`; the compiler still writes one
([Hooks](/ui/stateful#hooks)).

### Parameters by type

A hook, a page handler, a live event and an endpoint read their parameters
by type: `context.Context`, a struct (the form or JSON body), `url.Values`,
a scalar (the path segment of its name, else the event's value),
`*http.Request`, `http.ResponseWriter`, the signed-in user, and any type
registered with `app.Service(NewX)` or `web.Provide`. A parameter with no
source is a start-up error naming it. `web.Params` is gone: the command
records parameter names from the source. `@web.Service` and the `inject:`
tag are [E0420](/errors/E0420); a service is a struct with a constructor,
registered in `main` ([Parameters](/web/parameters),
[Dependency injection](/web/dependency-injection)).

### Removed

- The diagnostics of retired forms are gone with them: E0140 (a template
  file with no type to render), E0145 (a template named like an element)
  and W0104 (an exported template without a doc comment). Their codes are
  not reused.
- The conformance suite's hand-written Go twins are deleted: each app of
  `examples/conformance` is written the one way and compared with the Go
  it ejects to, with and without the generated speed-ups.
- vuka's `internal/format`, `internal/load` and `internal/tsprops` are
  `toolchain/format`, `toolchain/load` and `toolchain/tsprops`, for the
  command and the editors; they are outside the promise.
- The docs show one form of each sample; the Vuka / Go switch is gone.

### Moving an app from 1.x

There is no migration command: an app moves to 2.0 by hand, and the
compiler guides it. Each retired form is an error whose help names the one
way to write it, and each error's page shows the change, wrong and right.

**1. The import paths.** Move go.mod to the v2 set, then rewrite the
imports in the app's source:

```sh
go get github.com/vuka-lang/vuka/v2@v2.0.0 github.com/vuka-lang/ui/v2@v2.0.0 github.com/vuka-lang/web/v2@v2.0.0
go get github.com/vuka-lang/orm/v2@v2.0.0     # when the app uses the orm
go get -tool github.com/vuka-lang/vuka/cmd/vuka/v2@v2.0.0 github.com/vuka-lang/vuka/cmd/vukavet/v2@v2.0.0

find . \( -name '*.go' -o -name '*.vuka' -o -name '*.vuka.html' -o -name '*.templ' \) -not -path './node_modules/*' -print0 |
  xargs -0 perl -pi -e '
    s#github\.com/vuka-lang/vuka/cmd/(vuka|vukavet)\b(?!/v2\b)#github.com/vuka-lang/vuka/cmd/$1/v2#g;
    s#github\.com/vuka-lang/(vuka|ui|web|orm)\b(?!/v2\b|/cmd/vuka)#github.com/vuka-lang/$1/v2#g'
```

The rewrite also changes `github.com/vuka-lang/...` in comments and string
literals, links included; read the diff. Then drop the 1.x requirements and
tools from go.mod (`go mod edit -droprequire github.com/vuka-lang/web`, and
so on, `-droptool` for the old command and `vukavet`). Sub-packages follow
their module: `github.com/vuka-lang/ui/validate` is
`github.com/vuka-lang/ui/v2/validate`, `github.com/vuka-lang/web/auth`
`github.com/vuka-lang/web/v2/auth`.

**2. Pages into `pages/`, as `.vuka.html` files.** A page's struct moves
from its `.go` file into the header of its template, the template moves to
the page's path under `pages/`, and a `params.go` folder becomes a
bracketed one, its field moving onto the struct that reads it:

```text
1.x                                      2.0
pages/pets/pet/params.go   Params{Pet}   (gone)
pages/pets/pet/index.go    type Index    pages/pets/[pet]/index.vuka.html
pages/pets/pet/index.vuka.html           (one file: struct, methods, markup)
pages/layout.go + layout.vuka.html       pages/_layout.vuka.html
pages/pages_gen.go                       pages/route.go (written by vuka)
```

```diff
- // pages/pets/pet/index.go
- package pet
-
- type Index struct {
- 	Params
- 	store *store.Pets
- }
-
- // pages/pets/pet/index.vuka.html
- package pet
- <h1>{store.Name(Pet)}</h1>
+ // pages/pets/[pet]/index.vuka.html
+ package pet
+
+ import "example.com/shop/store"
+
+ type Index struct {
+ 	Pet   int64 `validate:"min=1"`
+ 	store *store.Pets
+ }
+
+ func NewIndex(s *store.Pets) *Index { return &Index{store: s} }
+ <h1>{store.Name(Pet)}</h1>
```

A partial (a `func` template after the main one) becomes its own
`.vuka.html` file, a struct whose exported fields are its parameters, used
as a tag; a component whose struct was in Go moves the same way. JSX in a
`.vuka` file moves to a `.vuka.html` file beside it.

**3. Hooks as attributes.**

```diff
- func (p *Search) Mount(ctx context.Context) error { … }
- func (p *Search) Changed(ctx context.Context, c ui.Changed) error { … }
+ @ui.Mount
+ func (p *Search) mount(ctx context.Context) error { … }
+
+ @ui.OnChange
+ func (p *Search) changed(ctx context.Context, c ui.Changed) error { … }
```

A `LiveSchema` method or constructor hooks become the same attributes, and
a field's `l.Field(&p.Q, ui.Bind{…}, ui.URL("q"))` becomes
`Q string @ui.Bind{…} @ui.URL("q")`.

**4. `main` passes the routes.** The blank import of the pages package
becomes a call, and services are registered on the app:

```diff
  import (
- 	_ "example.com/shop/pages"
+ 	"example.com/shop/pages"
- 	"github.com/vuka-lang/web"
+ 	"github.com/vuka-lang/web/v2"
  )

  func main() {
- 	a := web.New()
+ 	a := web.New(pages.Routes())
+ 	a.Service(store.NewPets)
  	log.Fatal(a.Run(""))
  }
```

**5. Build, and follow the errors.** `vuka build` (or `go vet
-vettool=$(go tool -n vukavet) ./...` in a Go app) reports each form still
in the 1.x shape, with its fix: [E0151](/errors/E0151)–[E0154](/errors/E0154)
for markup, [E0714](/errors/E0714)–[E0716](/errors/E0716) and
[E0718](/errors/E0718) for folders, [E0720](/errors/E0720),
[E0721](/errors/E0721) and [W0702](/errors/W0702) for pages outside
`pages/`, [E0337](/errors/E0337) and [E0338](/errors/E0338) for hooks,
[E0420](/errors/E0420) for dependencies, [W0105](/errors/W0105) and
[W0106](/errors/W0106) for the compiler's own API written by hand. Then run
the tests.

### Known issues

- `vuka upgrade` doesn't rewrite 1.x import paths; use the recipe above.
- A hole, `{expr}`, inside `<script>` or `<style>` is written out literally,
  not evaluated. Pass a value to a script through an element's attribute
  (`data-total={total}`) and read it there.

## v1.5.0 — 2026-10-22

- The development toolbar starts as a small right-edge indicator. Hover
  nearby or focus it to reveal the handle; click to open the full drawer.
  Touch devices keep a larger tap target, and reduced motion is respected.
- Live tables now display partial checkbox selection using the browser's
  indeterminate state on initial render and subsequent patches.

- Request panic recovery now covers middleware, custom routers and page
  rendering as well as compiled handlers. Uncommitted responses answer a
  safe 500 through `OnError`; panic details and stack traces stay in the
  server log. A broken error handler falls back to a generic 500.
- A panic after a response is written or flushed aborts that response,
  preserving `http.ErrAbortHandler`. HTTP/2 push, streaming and WebSocket
  upgrades remain available. Hijacked connections are closed on unexpected
  panics.
- A panic during a live render or guard closes only the affected socket
  with code 1011 and a generic reason, discarding its session. Startup
  errors and panics in application-created goroutines retain their
  existing behavior.

## v1.4.0 — 2026-10-22

- Templates can read the current render's `ctx` in main markup, struct
  views and helper templates, without retaining a request on the component.
  Existing explicit context parameters and `Render()` methods remain
  compatible. The compiler uses `ui.Ctx`, preserving HTML escaping and
  live frame trees ([Render context](/ui/templates#render-context)).
- Live components that read context are rendered again instead of reusing
  output solely because their props and Assigns are unchanged. Permission
  and identity refresh remains the auth layer's responsibility; handlers
  still authorize protected actions server-side.
- Regression coverage: per-user output, escaping, cancellation, implicit
  and explicit context, and context-dependent live updates in both HTML
  and tree protocols.

## v1.3.0 — 2026-10-21

- Middleware in folder routes: a `middleware.go` declaring `Middleware` —
  `func(next http.Handler) http.Handler`, or `func(deps…) web.Middleware`
  with its dependencies from the container — wraps every page, handler and
  endpoint below its folder, the root's outermost: headers, logging, rate
  limits, a short-circuited response. It runs before the guards and layouts
  load and sees the response on the way out; on a live page it wraps the
  `GET` and the socket's join, not the events
  ([Middleware](/web/folder-routes#middleware)). A wrong signature is
  [E0710](/errors/E0710); `vuka routes` prints a MIDDLEWARE column.
- `vuka.RegisterType[T](attrs…)` reaches stateless folder pages, method
  handlers and endpoints, as it already did live pages:
  `vuka.RegisterType[Login](auth.Public())` opens a stateless login page
  and its `Post` ([Attributes on a page type](/web/folder-routes#attributes-on-a-page-type)).
- Example: `examples/folder-routes` stamps and logs every request from
  `pages/middleware.go` and rate-limits its API from
  `pages/api/middleware.go`.

## v1.2.0 — 2026-10-21

- Endpoints in folder routes: an exported type under `pages/` with `Get`,
  `Post`, `Put`, `Patch` or `Delete` methods and no markup answers those
  methods on its path, so a JSON API is folders like the pages
  (`pages/api/employers/`). A `GET`'s struct parameter is its query string,
  the others' their body; a value answers JSON, an error its status, a nil
  error alone 204, a `ui.Node` a page, a `web.Redirect` a redirect.
  `pages/urls` links to them and `vuka routes` marks them `(endpoint)`
  ([Endpoints](/web/folder-routes#endpoints)).
- Guards: a `guard.go` declaring `type Guard struct` with a `Load(ctx,
  deps…) error` checks every page, handler and endpoint below its folder
  and renders nothing — an API key, a permission. Guards and layouts load
  root-first, a folder's guard before its layout, and the first error
  answers the request, before the page mounts or a body is read. web adds
  `web.GuardOf[T]()` ([Guards](/web/folder-routes#guards)).
- A page or endpoint in `pages/` with nothing to inject needs no
  constructor: `vuka gen` writes `New<T>` for it.
- `Mount` and `Changed` by name are a live page's hooks again, the simple
  form: `func (p *T) Mount(ctx context.Context) error`. Their signatures
  are checked and the browser can't call them; `LiveSchema` and the
  constructor stay the way to unexported hooks and to field attributes
  ([Hooks](/ui/stateful#hooks)).
- Example: `examples/folder-routes` has a JSON API under `pages/api`
  behind a guard.

### Changes

- On a stateless page the layouts' `Load` now runs before the page's
  `Mount` (in 1.1 it ran after), so a guard or a layout protects `Mount`
  too.
- An exported page-shaped type in `pages/` is a route even without a
  `New<T>`. A component the pages share belongs in another package
  (`components/`) or unexported; one that became a route shows in `vuka
  routes`, and a path it takes from another page is E0701.
- `Mount` and `Changed` found by name no longer warn (W0303 is only for
  `Load<Group>` now), and `vuka fix hooks` leaves them as they are.

## v1.1.0 — 2026-10-21

- A live page's hooks in its constructor: `l.OnMount((*Login).mount)`,
  `l.Loads("stats", (*Login).loadStats)`, `l.OnChange(…)` on its `ui.Live`,
  by method expression; a page whose only schema is its hooks needs no
  `LiveSchema` method ([Hooks](/ui/stateful#hooks)). `vukavet` checks them
  (E0336, W0304, W0305). Additive: `LiveSchema` is unchanged.
- Folder routes: the module's `pages/` folders are the site's paths, each
  page type a route — `Index`, `New`, `Edit`…; a folder with a `params.go`
  is a typed parameter (`employer/` is `{employer}`, a `web.Rest` field
  `{file...}`, a segment that doesn't parse a 404); a `layout.go` wraps every
  page below it, composed parent to child, its `Load` fetching what it shows
  and guarding every page and handler beneath it; `Post`, `Put`, `Patch` and
  `Delete` methods on a page answer on its path; `Title()` names the
  document (`ui.PageTitle`); an `about.vuka.html` with no Go type is a page
  of its own; a catch-all folder serves a client app's shell under its
  path, the pages beside it still winning. `vuka gen` writes the
  `web.Routes` calls and `pages/urls`, a typed link to every page
  (`urls.Employers.Employer(7).Edit.Path()`); `vuka routes` prints the
  table, and conflicts are errors at generation (E0701–E0709). web adds
  `web.Rest`, `web.PageRoute()`, `web.LayoutOf[T]()` and
  `web.Receiver(ctor)`; a stateless page may have a `Mount`. Example:
  `examples/folder-routes` ([Folder routes](/web/folder-routes)).

## v1.0.0 — 2026-10-20

The first release under [the compatibility promise](/project/compatibility):
vuka, ui, web, the `vuka` command and `vukavet` at v1.0.0, released with
orm v1.0.0. From here on, an app that builds and passes its tests on v1.x
keeps doing so on every later v1. The runtime is v1.0.0: generated code
needs the vuka module at v1.0.0, and `vuka fix runtime` (which every
upgrade runs) requires it.

```sh
go install github.com/vuka-lang/vuka/cmd/vuka@v1.0.0
vuka upgrade v1.0.0
```

In an app written in Go, with the command and the analyzer as tools of the
module:

```sh
go get github.com/vuka-lang/vuka@v1.0.0 github.com/vuka-lang/ui@v1.0.0 github.com/vuka-lang/web@v1.0.0 github.com/vuka-lang/orm@v1.0.0
go get -tool github.com/vuka-lang/vuka/cmd/vuka@v1.0.0 github.com/vuka-lang/vuka/cmd/vukavet@v1.0.0
go vet -vettool=$(go tool -n vukavet) ./... && go test ./...
```

### Plain Go is the language, `.vuka` the sugar

A vuka app can now be a normal Go module: `.go` files and `.vuka.html`
templates, built with `go build` and run with `go run .`, with no vuka
command at all. The orm, web (routes, live pages, islands, auth, deferred
fields, validation) and ui behave the same as in a `.vuka` app, because a
`.vuka` file compiles to exactly that Go
([vuka as a library](/guide/two-ways)):

- **Generated code uses the public API only** and reads as hand-written
  Go: gofmt'd, one import block, real names (`areaCircle`, not
  `area__Circle`), doc comments carried over, `//line` directives only where
  the lines stop following the source, no absolute paths.
- **`vuka eject [-rm] [files | dir | dir/...]`** writes a `.vuka` file's
  Go beside it; `-rm` deletes the `.vuka` and leaves plain source — its
  markup moved to `.vuka.html` templates — that builds and behaves the same.
- **The generated speed-ups are optional.** Without `orm generate`'s
  scanners the orm reads rows by reflection (1.05–1.07× end to end on
  SQLite), without render tracking a live component is diffed whole, and
  without `vuka_calls_gen.go` `vuka.Wrap` calls by reflection. One line opts
  back in: `//go:generate go tool vuka gen`.
- **Each page has a Vuka / Go switch**: the docs show every sample both
  ways, and the Go ones are type-checked against the libraries.

### `.vuka.html` templates

Markup lives in template files beside the Go (or `.vuka`) it belongs to,
compiled as the package's Go:

- `orders.vuka.html` starts with its package clause; the markup before its
  first `func` line is the `Render` of `Orders` (or the `View` of a struct
  component, which is then itself a `ui.Node`), its fields and methods by
  bare name; `func` lines start partials and function components.
- Go statements start lines (`if`, `for`, `switch`, `x := …`), holes are any
  Go, attributes take `class:late={…}`, `{attrs...}`, `bind:value` and
  `style:prop`, and an event's call with no result is its handler
  (`onClick={p.Cancel(o.ID)}`).
- Component tags are struct components (`<Card title="…">`, attributes
  camelCase, `<slot:footer>` filling a `Node` field), stateful components,
  and the package's partials and functions returning `ui.Node`
  (`<navLink item={i}/>`, `<layouts.NavLink …/>`), every parameter but
  `ctx`, `children` and slots required (E0144; an unknown tag is E0143 with
  a did-you-mean). A function component taking `ctx` first is a tag too.
- A template's `<script lang="ts">` and `<style scoped>` are its
  component's, bundled and scoped by the vuka command; `<script is:inline>`
  takes `{json(x)}`.
- In plain Go the same markup is `ui.HTML`, its holes labelled with their
  Go and filled by the values after it; JSX in `.vuka` files lowers to it.
- `vuka run|build|test|vet` compile templates through the overlay, `vuka
  gen` writes `x_html.go` for a plain `go build`, `vuka fmt` formats them,
  and `vuka lsp` serves them (below).

The ui kit is written this way: each component is a struct whose fields
are its props, its markup a `.vuka.html` beside it — `ui.Card{Title: "…"}`
is a `Node`, a `<Card title="…">` tag in a template.

### Registration in Go

Every decorator is a call a person can write, and the transpiler writes
that call:

- **`web.Routes`**, the registry every app takes at `web.New`, and `App`'s
  methods of the same names: `web.Routes.Get("/pets/{id}", ShowPet,
  web.Params("id", "store"))`, `Live`, `Controller`, `Service`, `Handle`.
  Options are typed values — `web.Use(mw)`, `web.Layout(l)`,
  `web.Template(f)`, an auth gate such as `auth.Required()`,
  `ui.Island(…)` — and a gate on a route applies to its requests and its
  live page's events. Constructors are `NewX`.
- **Type decorators and declarers** take `vuka.TypeFor[T](NewT)` and
  `vuka.DeclOf(fn)`; a call decorator is `vuka.Wrap(fn, vuka.FuncInfo{…},
  decorators…)`, with typed adapters in `vuka_calls_gen.go` as a speed-up.
- **Overloads are named as Go names such functions**: `areaCircle`,
  `AddIntInt`, a live component's `UpdateNewMessage` (`ui.IsUpdate` takes
  it, and still `Update__T` from older commands).
- **Field references by address**: `vuka.RefTo(func(p *Post) *string {
  return &p.Title })`.

### Schema, LiveSchema and typed fields

Attributes are values, given in one method per type:

- **orm models**: `func (p *Post) Schema(s *orm.Schema)` with
  `s.Model(orm.Meta{Table: "posts"})` and `s.Field(&p.Title, orm.Char{Max:
  200})`; `.vuka` attributes lower to it. A pointer to no field, a nil
  attribute or a field behind a pointer is E0501–E0503.
- **Typed fields**: `orm generate` writes `PostFields` beside the model
  (`post_gen.go`) — `PostFields.Author.Email.IEndsWith(…)` through
  relations, `PostPath` for paths — and number fields take arithmetic
  (`PostFields.Views.Add(1)`). In `.vuka`, `Post.Title` is that field and
  `Post.Objects` is `orm.Objects[Post]()`, the model's manager.
- **Live pages**: `func (p *Search) LiveSchema(l *ui.LiveSchema)` with
  `l.Field(&p.Q, ui.Bind{Debounce: 300 * time.Millisecond}, ui.URL("q"))`,
  `l.Loads("lists", p.loadLists)`, `l.OnChange(p.changed)`,
  `l.Mount(p.mount)`. In `.vuka`: `Q string @ui.Bind{…} @ui.URL("q")` and
  `@ui.Mount` on an unexported method. Hooks may be unexported, so the
  browser can't call them; only exported methods without a hook are
  `live.*`. Fields and hooks are checked at boot and by vukavet (E0335,
  E0336). `ui.NoDebounce` sends a bound field at once.
- **A routed live page owns its exported fields**: what its handlers,
  hooks and bound fields set stays set across renders, a patch sets only
  the fields its URL binds, and a focused input takes a value the server
  changed (a form cleared once sent clears). An event's struct payload is
  checked against its `validate:` tags, as a route's.

### Islands for plain Go

- `ui.RegisterIsland[Chart]()` finds its component as a bare `@ui.Island`
  does; a route's option places a page backed by its island:
  `app.Live("/board", NewBoard, ui.Island(ui.Layout(page)))`.
- `go tool vuka build-islands` reads the registrations from Go source and
  builds the islands into the frontend's build (`web/dist/.vuka/`), with
  `islands.d.ts` and `vuka-live.d.ts` typed from the Go structs; a missing
  component is E0310 naming the call, a missing frontend E0609. Opt in with
  `//go:generate go tool vuka build-islands`.
- `web.Dev()` runs Tailwind, Vite and `vuka build-islands -watch` for
  `VUKA_DEV=1 go run .`, when they're installed, and does nothing in a
  production binary. Script islands (`.ts`) need no Node.

### vukavet

`go vet` with vuka's checks, for apps in plain Go, with the codes the boot,
the compiler and `vuka vet` use: routes (E0401 across imported packages,
E0403, E0405, E0406, E0418, E0419, E0331), live and island pages
(E0322–E0330, E0333, E0335, E0336), `ui.HTML` against its holes (E0127,
E0128, E0132) and orm `Schema` methods (E0501–E0503). It is released with
the set from v1.0.0 (`cmd/vukavet/v1.0.0`).

```sh
go get -tool github.com/vuka-lang/vuka/cmd/vukavet@v1.0.0
go vet -vettool=$(go tool -n vukavet) ./...
```

### Conformance

Every app of `examples/conformance` — `library-users`, `crud`, `live`,
`components`, `islands`, `islands-vue` — exists as `.vuka` and as
hand-written Go, and CI builds each five ways (`vuka build`; Go with and
without the generated speed-ups; ejected, with and without them) and
requires the same HTTP responses, live replies, SQL and generated files from
each. A difference is a bug.

### Editor

- `vuka lsp` serves `.vuka.html`: diagnostics in the template's own
  positions, hover, definition and completion of the Go in holes and
  statement lines as in a Go file of its package (the component's fields and
  methods first), of tags and their parameters, and semantic tokens. A
  template with a syntax error leaves the rest of its package checked.
- The VS Code extension, 0.5.0 (its own version), highlights `.vuka.html`
  and `ui.HTML` markup, and is published to Open VSX. Zed reads templates as
  HTML, coloured from `vuka lsp`.

### Breaking changes since v0.50.0

`vuka upgrade v1.0.0` moves vuka, ui and web to v1.0.0, and the orm to
v1.0.0 when the app requires it; then it runs these `vuka fix` fixers, then
`vuka vet ./...` and `vuka test ./...`. The go.mod and go.sum it started
from are kept in `.vuka/upgrade/`.

| Fixer | What it rewrites | Runs |
|---|---|---|
| `runtime` | requires the vuka runtime v1.0.0 | every upgrade |
| `templates-package` | starts each `.vuka.html` with its directory's package clause (a missing one is now E0142) | every upgrade |
| `db-schema` | `orm.Schema{…}` (the names-set struct) → `orm.DBSchema{…}`; `orm.Schema` is now a model's `Schema` method's | every upgrade |
| `attributes` | a live page's `bind:`, `url:`, `defer:`, `validate:` tags and a model's `orm:` tags → `@ui.Bind`, `@ui.URL`, `@ui.Defer`, `@validate.…`, `@orm.Column(…)`, … (the tags still work, with W0302) | v1.0.0 |
| `hooks` | `Mount`, `Changed`, `Load<Group>` found by name → `@ui.Mount`, `@ui.OnChange`, `@ui.Loads("group")` (still found, with W0303) | v1.0.0 |
| `ui-structs` | `ui.Card(ui.CardProps{…})` → `ui.Card{…}`, `ui.Table(ui.TableProps[T]{…})` → `ui.Table[T]{…}`, in `.go` and `.vuka` | v1.0.0 |
| `queries` | queries made for `orm.Query`: `vuka.Or` of fields → `orm.Or`, package `fn` → the orm's (`fn.Lower` → `orm.Lower`, `fn.In` → `InQuery`), a `First` read as an Option → `orm.Optional(….First(ctx))`, `Post.Objects.Manager()` → `Post.Objects` | v1.0.0 |

The other fixers (`static-names`, `orphans`, `attr-of`, `ui`) are unchanged;
`vuka fix -n` lists what any of them would do.

What `vuka fix` can't do, and what to do instead:

- **`Post.Objects` is the model's manager.** In `.vuka`, a model's
  `Objects` was an `orm.Query`, whose terminals returned `Result`s; it is
  now `orm.Objects[Post]()`, whose terminals return `(T, error)`. With `?`
  nothing changes. Code calling a `Result`'s methods on a terminal uses `?`
  or the value and error instead. `Update` takes an `orm.Set`, and
  `GetOrCreate` / `UpdateOrCreate` take a lookup and defaults:

  ```diff
  - Post.Objects.Filter(Post.ID.Eq(id)).Update(ctx, orm.Assign(Post.Views, n))?
  + Post.Objects.Filter(Post.ID.Eq(id)).Update(ctx, orm.Set{Post.Views.Name(): n})?
  - out := Session.Objects.UpdateOrCreate(ctx, s, Session.Key)?
  + s, created, err := Session.Objects.UpdateOrCreate(ctx, orm.Q{Session.Key.Name(): key}, orm.Defaults{…})
  ```

- **Go code naming an overload by its generated name** uses the new one:
  `area__Circle` is `areaCircle`. `@export` names are unchanged.
- **Go code that called `ui.Bind(init, expr, deps…)`** (a state binding,
  what older commands generated) calls `ui.BindExpr`; `ui.Bind` is the
  attribute `ui.Bind{Debounce: …}`.
- **Committed generated code** (`vuka gen -inplace`) is regenerated with
  `vuka gen -inplace`; forms older commands wrote (`vuka.TypeWith`,
  `vuka.FuncDecl`, `vuka.NewCall`, `vuka.RefOf` with index paths,
  `Base_Objects`) are deprecated or gone.

Deprecated, and still working through v1: the struct tags and named hooks
above (`vuka vet` warns, W0302 and W0303), and, marked `// Deprecated:` with
their replacement, the kit's `XProps` types (aliases of the structs),
`orm.Query` and package `fn`, `Meta()` and `SetFieldOptions` on models,
`vuka.TypeWith`, `TypeOf`, `FuncDecl`, `MethodDecl`, `DeclareWith`,
`DecorateType`, `vuka.Func` and `NewCall`, and `RefOf` with index paths.

### ORM v1.0.0

orm v1.0.0 is released with the set, requires vuka and web v1.0.0, and
makes the same promise. Since v0.9.1:

- **`Schema` method and typed fields**, above: `func (p *Post)
  Schema(s *orm.Schema)`, `PostFields` beside the model, `PostPath` through
  relations. `Model[T]` is what a Go model embeds (`orm.Base` in `.vuka` is
  written `orm.Model[T]`); `orm.Objects[T]()` is its manager and
  `orm.For[T]()` registers it.
- **The names-set struct is `orm.DBSchema`** (`orm.Of[T](orm.DBSchema{…})`,
  `DBSchema.Verify`); `vuka fix db-schema` renames it.
- **Terminals return `(T, error)`** — `All`, `First`, `Get`, `Count`,
  `Exists`, `Update`, `Delete`; `orm.Optional(qs.First(ctx))` turns
  `ErrNotFound` into `None`. `Update` takes `orm.Set{column: value}`;
  `GetOrCreate` and `UpdateOrCreate` take `orm.Q` and `orm.Defaults` and
  return the row and whether it was created.
- **`NumberField` and arithmetic**: `orm.Set{"views":
  PostFields.Views.Add(1)}`, in conditions too; `SaveFields` takes typed
  fields, Go names or columns.
- **`orm.Transaction(ctx, fn, opts…)`**, also as an around decorator in
  `.vuka` (`@orm.Transaction`, `@orm.TxOn("crm")`).
- **Reflection fallback**: a model without generated scanners works, by
  reflection (`ORM_REFLECT=1` runs the suite that way); `orm generate
  --missing` reports what is out of date, for a build tool's overlay.
- Option fields get generated scanners, typed fields work in `orm.Lower`
  and `Q` values, and `ModelConfig.Fields` skips fields per model at run
  time. `orm.Query` and package `fn` are deprecated.

New apps from `vuka new` require orm v1.0.0. The orm needs Go 1.27.

## v0.50.0 — 2026-10-19

The first set: vuka, ui, web and cmd/vuka at v0.50.0. Runtime unchanged,
v0.16.0 (the vuka module v0.50.0 satisfies it). New apps use orm v0.9.1.

```sh
go install github.com/vuka-lang/vuka/cmd/vuka@v0.50.0
vuka upgrade v0.50.0
go get github.com/vuka-lang/orm@v0.9.1
```

### One version for the toolchain

- **A release is a set.** vuka, ui, web and the `vuka` command are tagged
  together at v0.50.0. An app requires the three libraries at one version
  and uses the command of that version; `vuka new` writes a go.mod pinned to
  its own set. The ORM keeps versions of its own.
- **`vuka version`** prints the command's set and, inside an app, the
  versions its go.mod requires, warning when they aren't one set (after a
  `go get` of one module alone, say).
- **`vuka upgrade [version]`** moves an app to a set, the latest by default:
  `go get` of vuka, ui and web (never `go mod tidy`), the `vuka fix`
  rewrites registered for the releases in between, then `vuka vet ./...`
  and `vuka test ./...`, with a summary. `-n` only says what it would do.
  The go.mod and go.sum it started from are kept in `.vuka/upgrade/`; to
  undo an upgrade, move them back.
- **A release train and a compatibility promise.** Fixes ship as a weekly
  patch release, security fixes at once, features in minor releases with
  upgrade notes; breaking changes are deprecated first and come with a
  `vuka fix` rewrite. See [Versions and compatibility](/project/versions).

### Diagnostics with codes

- **Every error has a code.** Errors of the compiler, `vuka vet`, the editor
  and the libraries' checks at boot carry a stable code (`E0203`; `W0301`
  for a warning), a place, a code frame on the terminal (coloured on a TTY,
  plain under `NO_COLOR`) and a `help:` line with the fix, with a
  did-you-mean where one fits.
- **`vuka explain <code>`** prints the code's page of the
  [catalogue](/errors/): what it means, and an example before and after.
- **`-diag=json`** prints diagnostics as JSON, for scripts and tools.
- **The editor** shows each diagnostic's code, linked to its page, and its
  help.
- **More is caught before boot.** `vuka vet` and the editor now report from
  the source what used to fail only when the app started: an island
  component that isn't found or is ambiguous (E0310, E0311), two islands of
  one name (E0312), bad `@ui.Island` arguments (E0320), and on pages backed
  by a component a bad `bind:`, `defer:` or `validate:` tag (E0322, E0323,
  E0328), a deferred group without its loader (E0324), a loader of the
  wrong shape (E0325) and two handles of one name (E0326); W0301 warns about
  a live page routed with `@web.Get`. Toolchain problems are coded too:
  Node, packages, the Vite plugin and TypeScript 7 (E0602–E0608).
- **Boot errors of ui and web are diagnostics**, placed at the declaration
  they are about — a route declared twice names both declarations (E0401).
  In Go, `diag.Of(err)` gives the code.

What to do: a test matching an error's whole text may need the new form
(`error[E0401]: GET /pets is declared twice …`). Match the code instead.

### Fixes

- **`vuka run -watch` on Linux** no longer restarts the app on every save.
  It compared whole binaries there, which differ on any change; it now reads
  the Go build ID, so a save that leaves the program as it was (a comment, a
  test file) keeps the app running, as on macOS.
- **Live pages: a broadcast right after joining is no longer lost.** A
  page's topics are now subscribed before its join's (or event's, or
  navigation's) reply is sent, so a broadcast the client causes as soon as
  it has the reply reaches it.
- **Dev assets:** generated asset files are written through a rename, so a
  page loading while an island is rebuilt no longer reads half a file or the
  previous manifest.
- **The compiler and `vuka fmt`** no longer fail on the inputs fuzzing found:
  a file with a decorator or an enum's import and no package clause, a
  truncated or empty `match` case, an empty receiver list, a positional
  struct pattern, a positional `ui.Class` literal, an empty composed
  decorator. The formatter runs to a fixed point, so formatting a formatted
  file changes nothing.

### Island ids changed

An island host's `data-vk-s` is now the island's place among its file's
components instead of a byte offset into the file: `pets.vuka#865` becomes
`pets.vuka#3`. Reformatting a file no longer changes it. Apps don't read
it, but a test or script that does — a selector like
`[data-vk-s="pets.vuka#865"]`, a snapshot or golden of rendered HTML — needs
the new value: run the page and copy it, or select the island another way
(its component's own markup, an `id` or a `data-testid` you give it).

### ORM v0.9.1

Go 1.27.2 writes compiled packages in a format the ORM's tools (orm v0.9.0
and older) can't read. They then saw no models: `go tool orm
makemigrations` planned to drop every model, and pages using the ORM
returned 500. orm v0.9.1 reads the new format, and its tools now stop with
an error naming the cause when they can't read a package, instead of seeing
no models. Apps building with Go 1.27.2 or newer should move to it:

```sh
go get github.com/vuka-lang/orm@v0.9.1
```

New apps from `vuka new` require it.

### Tests

The libraries' and the command's suites run on every push: vet, race
tests, the end-to-end suites with Vite and Chrome, and the fuzzers. A test
whose tool (Node, Chrome, Tailwind) is missing fails under CI instead of
skipping.

## cmd/vuka v0.45.3, web v0.36.3 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use web v0.36.3.

- **Moving between pages backed by Vue components with popovers, modals or
  selects no longer crashes the next island.** A navigation morphs the body
  into the new page's, and removed what a component had teleported to the
  body — Nuxt UI's (reka-ui's) portals and their empty anchors, which every
  row's popover keeps there even closed. Unmounting the old app then walked a
  teleported fragment whose anchors were gone and failed, the failure was
  swallowed, and the next island's mount on that host patched against the
  old app's tree: "There is already an app instance mounted on the host
  container", then `can't access property "nextSibling", e is null`. The
  morph now leaves the nodes the page's scripts put in the body where they
  are (web), and the Vue adapter forgets an app whose unmount fails, logging
  why, so the next mount starts clean.

## cmd/vuka v0.45.2, web v0.36.2 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use web v0.36.2.

- **Lazy components in Vite islands load.** An island built with Vite is
  built with a relative base, so a dynamic import — a
  `defineAsyncComponent(() => import('./Modal.vue'))`, a UI library's
  lazily loaded component — fetches its chunks and stylesheets beside the
  chunk importing it, under `/_vuka/i/`. Before, Vite's preload helper asked
  for them at the site's root (`/chunk.*.js`), where the app answers 404,
  and the lazy component never rendered. A `base` in `vite.config` no longer
  matters to the island build; drop one set to work around this.
- **One island per host.** Moving between pages backed by components, and
  a rebuild under `vuka run` while a page was open, could mount a second app
  on an island's host (Vue: "There is already an app instance mounted on the
  host container", then a `nextSibling` error): a host whose island wasn't
  built yet was remembered after another island mounted on it, and the next
  build mounted that island again. The loader now unmounts what a host has
  before mounting on it, and forgets such a host once an island mounts. The
  Vue adapter unmounts an app left on its host, too.
- **An island that fails to load says so.** A module that doesn't load, or
  a mount that throws, marks the host `data-vk-error="failed"` and, under
  `vuka run`, shows why on the page; a build bringing another module for it
  mounts it.

## cmd/vuka v0.45.1 — 2026-10-16

Runtime unchanged, v0.16.0.

- **`vuka run` rebuilds the islands for every file their build reads.** A
  Vite (or Node) island build is redone when anything under the frontend
  root changes — `vite.config`, the `app.css` entry, a shared component an
  island imports, an island in a subfolder, `_setup`, `package.json`, the
  lockfile — and when a file under a directory `app.css` names with
  `@source` does; before, only the island's own file was watched.
  `node_modules`, `dist`, hidden paths, `.d.ts` files (vuka's and those Vite
  plugins write) and Go sources are left out, so a build doesn't start
  another. A vanilla island is rebuilt when a file it imports changes.
- **The island cache keeps up.** A build is cached under what it saw before
  it ran, so an edit made while Vite builds is built next time, and a
  component outside the frontend root is keyed with its directory.

## cmd/vuka v0.45.0, web v0.36.0, ui v0.30.0 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use ui v0.30.0 and web v0.36.0.

- **Deferred fields.** A field of a page backed by a component tagged
  `defer:""` isn't in the first render: its group's loader,
  `Load<Group>(ctx) error`, runs after it and the field reaches the
  component as an update — a slow count or a list no longer holds up the
  page, with no code in the component. `defer:"lists"` groups fields under
  one loader (`LoadLists`); a bare `defer:""` is the field's own group.
  On a live page the groups load concurrently once the page joins, each
  sent as it finishes, their context ending with the page; on a stateless
  page the component posts one signed, gated load once it mounts. A loader
  runs on a copy of the page and only its group's fields are kept.
  `live.stats.value` is `undefined` and `live.stats.pending` true until
  then; a failed loader is `live.stats.error`, the page carrying on.
  `vuka-live.d.ts` types the field optional and its handle
  `LiveDeferred<T>`; loaders aren't on `live`, and hover on one names its
  fields. [Deferred fields](/web/islands#deferred-fields).
- **`Changed(ctx, changed ui.Changed)`** says which bound fields an update
  set: `changed.Has("status")` (wire name, handle or Go name) and
  `changed.Names()` (wire names, sorted). `Changed()` and `Changed(ctx)`
  still work. [Which fields changed](/web/islands#which-fields-changed).

## cmd/vuka v0.44.0, web v0.35.0, ui v0.29.0, vuka v0.32.0 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use ui v0.29.0 and web v0.35.0; the
command requires vuka v0.32.0.

- **`@web.Live` on a page backed by a component.** An `@ui.Island` struct
  embedding `ui.Live` is routed with `@web.Live("/path")`, its options
  (`web.Layout`, the type's gates) as for any live page. `@web.Get` stays
  the stateless form; `@web.Get` with `ui.Live` still serves a live page,
  and `vuka vet` and the editor suggest `@web.Live` for it.
  [Pages backed by a component](/web/islands#pages-backed-by-a-component).
- **Layouts in the decorator.** `@ui.Island(ui.Layout(layouts.Page("Orders")))`
  is the layout of the page the type backs: a `func(ui.Node) ui.Node`, or
  a `func(ctx, ui.Node) ui.Node` reading the request (the user, the path,
  `ui.PageTitle(ctx)`); several nest, the first outermost. It wins over the
  route's `web.Layout`, then `web.LiveLayout`, then a bare document, and
  applies only where the type is routed as a page. A `Title() string`
  method titles the page: the bare document's `<title>`, `ui.PageTitle`,
  and a document without one. Pages sharing a layout keep its elements
  across live navigation. [Layouts](/web/islands#layouts).
- **`ui.Strategy("load")`** sets an island's default strategy:
  `@ui.Island(ui.Strategy("load"))` keeps the inferred path. ui v0.29.0's
  `Island` takes `...any`: a path, a strategy, then options.
- **`vuka add page --island`** writes `@web.Live` for a live page (`@web.Get`
  with `--stateless`) and `@ui.Island(ui.Layout(layouts.Page("Title")))`
  when the app has `layouts/`; `--layout expr` names another layout, `--layout
  none` leaves it out.
- vuka v0.32.0: the compiler finds the type an `@ui.Island` decorates past
  any argument expression — nested calls, strings with parentheses, over
  several lines — so a live island page with options still gets its
  Render. The vuka command reads the literal path and strategy and skips
  the other options; hover on a decorator with `ui.Layout` says where the
  layout applies.

## cmd/vuka v0.43.0, web v0.34.0, ui v0.28.2 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use ui v0.28.2 and web v0.34.0.

- **Islands move the page.** `live.navigate(href, opts?)` and
  `live.patch(href, opts?)` on `useLive()`, and `navigate` / `patch` on
  `useVuka()` in any island, do what a `data-vk-link` click does: over the
  live connection when the page is joined (gates, a patch's `Update`, the
  address, scroll, focus, `vk:navigate`), else a page load. `{ replace:
  true }` replaces the history entry. The promise resolves with `{url,
  patch}` once applied, and rejects for a URL that isn't `http` or `https`
  or when another move takes its place. `window.vuka.navigate(href,
  {patch, replace})` is the same call for any script.
  [From an island](/web/navigation#from-an-island).
- **`<VukaLink>`** in `vuka:live` for Vue, React and Svelte: an `<a href>`
  marked `data-vk-link` (`patch`, `replace`), with `activeClass` (default
  `active`, `exact` for the same path) and `aria-current="page"`, typed in
  `vuka-live.d.ts` for the frameworks the islands use. A link with
  `data-vk-replace` replaces the history entry.
- web v0.34.0: a navigation that morphs an island's host into another
  island's (another name, or another live instance) unmounts the old one
  and mounts the new one; before, the old component stayed.
- ui v0.28.2: a patch of a page backed by its island runs its `Update`
  taking `web.URLParams`; before, the page stayed as it was.

## cmd/vuka v0.42.1, web v0.33.0, ui v0.28.1 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use ui v0.28.1 and web v0.33.0.

- **Breaking: a route's bound struct is validated with the islands' rules.**
  After a handler's struct parameter is bound — JSON body, form, multipart,
  query string or path segments — its `validate:` tags are checked, nested
  structs and slices of them included: `required`, `omitempty`, `min`,
  `max`, `len`, `oneof`, `email`. Before, only `required` was checked and
  other rules were ignored. A failure answers **422** (it was 400 `name is
  required`) with every failing field's message:
  `{"error": "invalid: email: required", "fields": {"email": "required"},
  "status": 422}` — keys are the field's path by json names for a JSON
  body (`address.city`, `items.1.city`), by form names otherwise; an HTML
  route answers its 422 error page. Clients that matched 400 or the `"x is
  required"` text should read status 422 and `fields`. A rule web didn't
  check before (a typo, `min=x`) now fails `Build` naming the route, and a
  rule it ignored now applies. The error is a `web.Invalid`, so
  `web.OnError` reads its fields with `errors.As`. Any JSON error from a
  `web.Invalid` now carries `fields` too. [Validation](/web/parameters#validation).
- ui v0.28.1: `ui.ValidateTags(v, "form", "json")` validates naming fields
  by the first tag they carry.

## cmd/vuka v0.42.0, web v0.32.0, ui v0.28.0 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use ui v0.28.0 and web v0.32.0.

- **Pages backed by a component check `validate:` tags.** A `bind:` field's
  tag (`` Q string `bind:"q" validate:"max=50"` ``) is checked when the
  component sets it, every field of one set before any is applied, and a
  method's struct arguments are checked, with the structs they hold at any
  depth, before it runs. A failure applies nothing, runs neither `Changed`
  nor the method, and answers 422 with each field's message —
  `{"status": 422, "message": "invalid: q: at most 50 characters", "fields":
  {"q": "at most 50 characters"}}`; a method argument's fields by their path
  inside it (`years`, `level.code`, `items.0.code`) — live and stateless
  alike. Rules: `required`, `omitempty`, `min`, `max`, `len`, `oneof`,
  `email`; another rule, or a bad value, stops the app at start (ui
  v0.28.0's `ui.Validate` and `ui.CheckValidate`).
  [Islands](/web/islands#validation).
- **`live.q.error`.** A bound field's handle has the server's message for
  it, or `null`; what was typed stays in the input, shown with its error,
  until the field is set again or a method succeeds. A failed call's
  promise rejects with an `Error` carrying `status` and `fields`.
  `vuka-live.d.ts` types it: `LiveBound<V>` has `readonly error: string |
  null`.

## cmd/vuka v0.41.0, ui v0.27.0, vuka v0.31.0 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use ui v0.27.0; the command requires
vuka v0.31.0.

- **`@ui.Island` finds its component.** Written bare, `@ui.Island` on
  `Orders` is `islands/Orders.<ext>` under the frontend root — in the
  module's folder for a package under `modules/<m>/`
  (`web/islands/sales/Orders.vue`) — the extension whichever of `.vue`,
  `.tsx`, `.jsx`, `.svelte`, `.ts`, `.js` exists. None, or two, is an error
  naming them. `@ui.Island("", "load")` keeps the inference and sets the
  default strategy; `@ui.Island("charts/Revenue.vue")` works as before.
  [Islands](/web/islands#declare-the-props-in-go). ui v0.27.0's `Island`
  takes its arguments as `...string`.
- **Generated code infers.** `vuka add page --island`, and `vuka new`'s
  sample island, write a bare `@ui.Island`; with `--dir` elsewhere the path
  is written.
- **The editor knows islands.** Hover on `@ui.Island` shows the component
  file (inferred or written, relative to the module root) and its
  framework, go to definition opens it, and a missing or ambiguous file is a
  diagnostic on the decorator without a build. Hover on a page's `Mount` or
  `Changed` says it is a hook the server runs, not callable from `live`.
- **Fixed: a method's parameter types in `vuka-live.d.ts`.** A type used
  only by a page's method (`Chasing(ctx, name string, data Data)`) was named
  but never declared, so `live.chasing(…)` didn't type-check. Every struct a
  field or a parameter reaches is declared now, at any depth: another
  package of the module's (`shared.Level`), in slices, maps and pointers,
  recursive ones by name, embedded structs' fields promoted as
  `encoding/json` does (json names, `omitempty` and pointers optional), and
  generic ones as generic interfaces (`Page<Tag>`).

## cmd/vuka v0.40.1, web v0.31.2 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use web v0.31.2.

- **A page whose component has fields but no methods has `live`.** A page
  backed by a component with `bind:` and read-only fields and only `Mount`
  and `Changed` gave the component `useLive()` as `null`, so reading
  `live.title` failed in the browser. Every page backed by a component now
  gets its handles, live and stateless alike (web v0.31.2; no change to
  your code or to ui).

- **An island build that fails shows in the browser.** Under `vuka run`
  (and `-watch`) a failed build of the islands — a Vite build of a `.vue`
  component that doesn't compile, say — used to reach the terminal only,
  while the page went on with the last good bundle. The
  [development toolbar](/web/toolbar#while-vuka-run-watch-rebuilds) now
  says `island build failed` (`asset build failed` for styles and scripts)
  with the build's error in its drawer, the end of what Vite said
  included, colours stripped; it clears when a later build succeeds.
- **An island the bundle doesn't have says so in its place.** In
  development, `<Levels … />` whose component isn't in the last good bundle
  renders a box — "Island Levels isn't built", and that the island build
  failed when it did — instead of nothing, and mounts once a build has it,
  without a reload. In production nothing changes: no box, and `vuka build`
  stops on an island that doesn't build.
- The last good bundle keeps serving meanwhile: the other islands work.

## cmd/vuka v0.40.0, web v0.31.0, ui v0.26.0 — 2026-10-16

Runtime unchanged, v0.16.0. New apps use ui v0.26.0, web v0.31.0.

- **A page's component reads and sets its fields through `live`.** In a
  page backed by a component, every exported field is a handle on
  `useLive()`: `live.rows.value` (or `get()`) reads it and follows the
  server. A field tagged `bind:"q"` is one the component sets —
  `live.q.set(v)`, or `v-model="live.q.value"` — and the value is the
  browser's at once while the set waits for a pause in typing (300ms;
  `bind:"q,debounce=500"`, `set(v, { now: true })`). Sets of several fields
  within one pause go as one update; the server sets the fields, runs the
  type's `Changed` and answers with the props — over the connection on a
  live page, as the signed round trip on a stateless one. A field without
  `bind:` is read only: no `set` in the types, and the server refuses a set
  of it (403). See [Pages backed by a component](/web/islands#pages-backed-by-a-component).
- **Each method has its own `pending` and `error`** (`live.cancel.pending`),
  beside the page's `live.pending` and `live.error`. Calls and sets go one at
  a time, in order; a method sends the sets waiting first.
- A method and a field of one name on `live`, or a `bind:` tag that doesn't
  fit, stop the app at start with what to rename. `Changed` isn't callable.
- Components reading their props with `defineProps<T>()` (React: props,
  Svelte: `$props()`) and calling `live.method(…)` work as before.
- `vuka-live.d.ts` types the handles (`LiveBound<V>`, `LiveField<V>`) and
  each method's state.
- `vuka add page --island` writes a page whose search field is `bind:` with
  a `Changed`, and a component setting it through `live` (`v-model="live.q.value"`,
  React `value`/`onChange`, Svelte `bind:value`). With `--module m` the
  component goes in `web/islands/m/`, as `vuka add island --module m` does.

## cmd/vuka v0.39.3 — 2026-10-16

Runtime unchanged, v0.16.0.

- **A Vue page backed by a component builds when TypeScript 7 is about.**
  Vue's compiler reads `defineProps<T>()` of a type imported from
  `vuka:live` through TypeScript's JavaScript API, which TypeScript 7
  doesn't have; a UI library depending on `typescript` could hoist 7 into
  the frontend, and the island build failed, leaving the page blank.
  `vuka add island` / `page --island` now pin `typescript` `~6.0.3` beside
  Vue when the frontend has none, and the build's error says what to run.
- **Editors find `vuka:live`.** A frontend without a `tsconfig.json` gets
  one (mapping `vuka:live` to `vuka-live.d.ts`) from `vuka add island` and
  from the build that writes `vuka-live.d.ts`.
- **`@ui.Island` paths from the frontend root.** A path that doesn't start
  with `.` and isn't beside the declaring file is found from the frontend
  root `web.FrontendRoot` names: `@ui.Island("islands/Orders.vue")` from any
  package, instead of `"../../web/islands/Orders.vue"`. A path beside the
  file, or starting with `./` or `../`, reads as before.
- **`vuka add page` makes a live page by default** (`@web.Live`, or
  `ui.Live` in a page backed by a component); `--stateless` makes the
  `@web.Get` one. A path with `{parameters}` stays stateless unless `--live`.
- The Vue component `vuka add page --island` writes binds its search box
  with `v-model` and calls the method from a `watch`.
- `vuka add island` picks the framework the frontend already uses; the help
  now says the flags are for adding one in another.

## cmd/vuka v0.39.2 — 2026-10-16

Runtime unchanged, v0.16.0.

- **`vuka add island` writes the `.vuka` side too.** Besides the component
  under `web/islands/`, it writes a component placing it —
  `components/chart.vuka` with `Chart(ChartProps)` — so a page writes
  `<components.Chart Title="Sales" Count={3} />` instead of importing the
  file itself. `--module m` puts both in the module: `modules/m/chart.vuka`
  and `web/islands/m/Chart.vue`.
- **`--module` for services and entities, and the app's own folders.**
  `vuka add service Mailer --module notes` and `vuka add entity Comment
  --module posts` name the module as the other kinds do (`notes/Mailer`
  still works); without a module they go in `services/` and `entities/`.
- **`vuka add entity --unmanaged`** maps an existing table:
  `@orm.Meta{Table: "…", Unmanaged: true}`, no timestamps, test or
  migration, and the app needs no `migrations/`. (In zsh, quote an optional
  field: `'code:string?'`.)

## web v0.30.1 — 2026-10-16

Security fix. Runtime unchanged, v0.16.0; ui unchanged, v0.25.0. The vuka
command is `cmd/vuka/v0.39.1`. New apps use web v0.30.1.

- **A stateless page's signed props are the visitor's.** A page backed by a
  component without `ui.Live` sends its props to the browser signed, and
  each call carries them back. The signature bound the page's path and an
  expiry but not who the page was rendered for, so anyone holding a page's
  props could replay them — as another user, or signed out — until they
  expired (calls still passed the page's gates). The signature now also
  binds the visitor's sign-in (with `web/auth`: the user and the session,
  token or JWT they signed in with; no one, for an anonymous visitor) and
  the page's type. Props replayed by another visitor, anonymously, after a
  sign-out and in again, or at another page answer like a forged signature
  (403). Pages already open when the app is upgraded are refused once and
  work again after a reload. No change to apps or components:
  `go get github.com/vuka-lang/web@v0.30.1`.
- `web.LiveIdentity` keys a sign-in, not only a user: live adoption, too,
  only adopts a page for the sign-in that rendered it.

## v0.30.0 — 2026-10-16

Runtime: unchanged, v0.16.0. The vuka command is
`cmd/vuka/v0.39.0`. New apps use ui v0.25.0, web v0.30.0.

- **Import a component as an island.** `import Week "./web/islands/Week.vue"`
  in a `.vuka` file makes `<Week …/>` a tag: the compiler reads the props
  from the component's TypeScript — Vue's `defineProps`/`defineModel`/
  `defineEmits`, a React component's typed props, Svelte's `$props()`, a
  vanilla `mount(el, props)` — and type-checks every attribute against them,
  with no Go type to write and no Node to run. `<ui.Island>` is needed only
  for a fallback. React (`.tsx`/`.jsx`) and Svelte islands build beside Vue.
  `vuka lsp` completes the props.
- **Island props both ways.** On a live page every prop follows the server
  (`once` keeps the first value). A function prop takes a method of the page
  — the component calls it, the method runs on the server — or JS commands. A
  `ui.State` passed as a prop is shared: the component writes it back
  through `defineModel`, a React `setX` prop or a Svelte `$bindable`, and
  every binding on the page follows.
- **Pages backed by a component.** `@web.Get` on an `@ui.Island` type serves
  the component as the page: exported fields are its props (`url:"q"` fields
  kept in the address), exported methods what it calls with
  `useLive<T>()` from `vuka:live`, typed from the Go struct in
  `vuka-live.d.ts`. Embedding `ui.Live` makes it a live page; without it a
  call is a POST carrying the page's signed props back, so the page needs no
  connection. Errors arrive as `live.error` (`web.Invalid` for fields), a
  `web.Redirect` navigates, and the type's gates (`@auth.Required`) hold for
  calls as for the page. Every island knows the signed-in visitor
  (`useVuka()`). See [Pages backed by a component](/web/islands#pages-backed-by-a-component).
- **Client state.** A write (`open.Set(false)`), a `ui.Node` or an attribute
  list built from states and passed as a prop or child is passed as it is,
  not read as a state. `ui.BindAttr(name, s)` binds a state into a Go
  attribute list. An `auto` popover the browser closes (Escape, a click
  outside) writes its `when` state back, and `<ui.Show>` without a transition hides
  at once, so swapped panels never show together.
- **`vuka add` makes the pieces of an app:** `service`, `component`,
  `island` (Vue, React or Svelte, with its packages installed), `page`
  (`--live`, `--island`) and `entity` (an orm model with its migration).
  `--dry-run` lists what it would write; `--force` overwrites. See
  [add](/tools/cli#add).
- **Long steps say they are going.** A package install, the Vite island
  build and `vuka new`'s module fetch show a spinner on a terminal and a
  heartbeat line elsewhere; a failure prints the tool's last lines.
- **Faster rebuilds.** What a package was transpiled to, and the API it was
  checked against, is kept on disk (the user's cache directory,
  `vuka/transpile`): `vuka build`, `run`, `test`, `vet` and `gen` transpile
  only the packages whose inputs changed, and `run -watch` starts from that.
  The Vite island build is skipped when nothing it reads changed.
  `VUKA_CACHE=off` turns both off. `vuka run` leaves the files
  `web.Frontend` serves out of the binary (they are read from disk in
  development), so the linker doesn't copy them on every rebuild; `-embed` or
  `VUKA_EMBED_STUB=off` builds them in.

**Upgrading.** `web.Get`, `Post`, `Put`, `Patch`, `Delete` and `Handle` now
return a `vuka.Bundle` (made with the new `vuka.Dual`: a route on a
function, a page on a type) rather than a `func(*vuka.Decl)`. `@web.Get(…)`
in a `.vuka` file is unchanged. Go code that used the result as a function
changes:

<!-- go:context
var d *vuka.Decl
-->

<!-- go:fragment -->
```go
// before: web.Get("/pets")(d)
vuka.DeclareWith(web.Get("/pets"), d) // now
```

```go
// before: func ApiRoute(p string) func(*vuka.Decl) { return web.Get(p) }
func ApiRoute(p string) vuka.Bundle { return web.Get(p) } // now
```

A composed decorator (`decorator ApiRoute(p string) = @web.Get(p) …`)
needs no change. web v0.30.0 requires vuka v0.30.0:
`go get github.com/vuka-lang/web@v0.30.0` brings it along.

## v0.29.0 — 2026-10-15

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.38.1`. New
apps use ui v0.24.0, web v0.29.0.

- **Client state.** `ui.State(v)` declares a value the browser keeps — a
  menu's `open`, the picked tab, a filter. Commands change it with no round
  trip (`open.Toggle()`, `tab.Set("env")`, `n.Inc()`), and the attributes,
  text and classes that read it follow, written as plain Go expressions:
  `<ul hidden={!open}>`. `ui.Derived(expr)` names a value built from
  states, `ui.Class` toggles classes, `<ui.Show when={open}>` shows and hides
  with transitions, and a struct state's fields are read one by one. The
  server renders the initial values, so the HTML is right before any script
  runs; an expression that can't run in the browser is a compile error
  naming what to compute on the server. See [Client state](/ui/state).
- **`vuka lsp`:** type-aware highlighting (semantic tokens) in
  cmd/vuka v0.37.0, and no flicker of stale diagnostics while typing in
  v0.36.0. cmd/vuka v0.38.1 reports its own version correctly.

## v0.27.0 — 2026-10-13

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.32.0`. New apps
use ui v0.21.0, web v0.24.0.

- **UI islands (Phase 3 — the live bridge).** Islands are now reactive both
  ways. Server → island: a `*ui.Assign[T]` island prop serializes its value, and
  a live re-render pushes the changed value to the mounted component's
  `update()` with no remount (the live-view morph updates an island host's
  attributes but leaves its client-owned DOM). Island → server: `on<Emit>`
  attributes on the tag bind the component's emits to live-view handlers —
  `<DataTable rows={live(d.rows)} onRowClick={d.RowClick}/>` lowers the handler
  to a registered id (like an element `onClick`, no `AllowPush`), and the client
  adapter forwards the Vue emit to it; the emit's argument arrives as JSON bound
  into the handler's struct parameter (`ui.Event.Data`). Verified end to end:
  an island emit runs a server handler that bumps a live prop, which updates the
  island in place.

## v0.28.0 — 2026-10-13

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.34.0`. New apps
use ui v0.22.0, web v0.25.0.

- **Stable island `data-vk-s`.** A `<ui.Island>` now lowers to
  `ui.MountIsland("<site>", …)` with a stable per-placement id (the file + the
  wrapper's source offset), used as the host's `data-vk-s`. Previously the host
  got a per-render counter, so every island re-render churned `data-vk-s` in the
  live-view diff (spurious patch weight) and broke `ctx.ref` after an update
  (the captured scope no longer matched). The id is now identical across
  renders. Requires ui v0.22.0 (`MountIsland` gained the leading `site`
  parameter).

## cmd/vuka v0.35.0 — 2026-10-13

Runtime unchanged (vuka v0.28.0); a command-only release.

- **`vuka lsp`: auto-imports consolidate into one block.** Accepting a
  completion (or a decorator / static accessor) that needs an import now folds
  it into a single sorted `import ( … )` block — folding any existing lone
  `import "x"` lines in too — instead of appending another lone `import` line
  each time. (`addImports` now returns a set of edits rather than one insertion.)

## cmd/vuka v0.33.0 — 2026-10-13

Runtime unchanged (vuka v0.26.0); new apps use ui v0.21.0, web v0.25.0.

- **Vite island build (for Nuxt UI and other Vite-plugin UI libraries).** When
  a framework island's frontend root is a Vite project (has a `vite.config.*`),
  the vuka command builds the `.vue` islands by running the project's **Vite**
  (with its `[vue(), ui(), tailwindcss(), vuka()]` plugins) instead of the
  Node-esbuild path — so Nuxt UI's components auto-resolve and its Tailwind v4
  CSS is produced. vuka reads Vite's manifest, serves the island + adapter +
  shared chunks at `/_vuka/i/`, and injects the island CSS (`<link>` on first
  hydration). A frontend root without a `vite.config` keeps the esbuild path;
  vanilla `.ts` islands always use esbuild. Needs web v0.25.0 (its Vite plugin
  gains the island-build mode + island-CSS serving).
- **`vuka new --islands` now scaffolds a Vite + Nuxt UI frontend root** by
  default: `vite.config.mts` (`[vue(), ui(), tailwindcss(), vuka()]`), the dep
  set (vite, @vitejs/plugin-vue, @nuxt/ui, @tailwindcss/vite, tailwindcss, vue,
  vue-router), `app.css` (`@import "tailwindcss"; @import "@nuxt/ui";`), and a
  sample island using a Nuxt UI `<UButton>`.
- Dev (`vuka run`) rebuilds Vite islands on change (a full island build, not yet
  HMR off the Vite dev server — a follow-up).

## cmd/vuka v0.31.0 — 2026-10-13

Runtime unchanged (vuka v0.26.0); a command-only release.

- **`vuka new --islands`.** Scaffolds a sample Vue island wired end to end: a
  `web/` frontend root (`package.json` with esbuild + esbuild-plugin-vue3 + vue,
  a `web/dist/index.html` stub, `web/islands/Counter.vue`), an `@ui.Island` Go
  type, a live page placing `<ui.Island><Counter … client:visible/></ui.Island>`,
  and `web.Frontend(dist, "web/dist", web.FrontendRoot("web"))` in main. Offered
  for `--ui=live --frontend=none` (refused otherwise, with a clear message);
  default off, so every existing `vuka new` combination is byte-for-byte
  unchanged. After scaffolding, run `cd web && npm install` once; `vuka build`
  then bundles the island on every build.

## cmd/vuka v0.30.0 — 2026-10-13

Runtime unchanged (vuka v0.26.0); a command-only release.

- **UI islands (Phase 2 — Vue).** `@ui.Island("…/X.vue")` now builds: the vuka
  command compiles the SFC with Node esbuild + `esbuild-plugin-vue3` (one
  code-split build per app — the Vue adapter and every `.vue` island as entry
  points, with the Vue runtime deduped into a shared chunk), serves the chunks
  at `/_vuka/i/`, and records each island with its module + a Vue adapter chunk;
  the client loader mounts it with `createApp`, re-pushing changed props on a
  live re-render and unmounting when it leaves. The build deps (`vue`,
  `esbuild`, `esbuild-plugin-vue3`) come from the frontend root
  (`web.FrontendRoot`); a server-rendered app without a frontend adds a minimal
  `package.json` there. An optional `_setup.ts` (default export `(app)=>{}`)
  runs per island app. Vanilla islands are unchanged; React/Svelte await a later
  phase. Design: docs/design/islands.md.

## v0.26.0 — 2026-10-13

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.29.0`. New apps
use ui v0.19.0, web v0.22.0.

- **UI islands (Phase 1 — vanilla).** Astro-style client islands: a
  server-rendered page stays zero-JS, and a component becomes an interactive
  island hydrated on a `client:*` strategy. A `<ui.Island>` wrapper around an
  island-component tag lowers to a `ui.MountIsland(...)` call — the body's
  attributes become the island's props, `client:load`/`idle`/`visible`/`media`/
  `only` the hydration strategy, its children the slot, and a nested
  `<ui.Template fallback>` the fallback shown until hydration. An island is a Go
  struct annotated `@ui.Island("islands/Counter.ts")` (Go owns the props); the
  vuka command bundles the component into a lazy chunk served at `/_vuka/i/`,
  records it in the asset manifest, and generates `islands.d.ts` from the struct
  into the frontend root (`web.FrontendRoot`). The client loader arms the
  strategy (IntersectionObserver / idle / media / load), lazy-imports the module
  on trigger, and mounts it; a live re-render re-pushes changed props. Phase 1 is
  vanilla `.ts`/`.js` only (a vanilla module exports `mount` itself); Vue/React/
  Svelte adapters, the `live()` prop bridge, and the opt-in SSR sidecar are later
  phases. Design: docs/design/islands.md.

## v0.25.0 — 2026-10-13

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.28.0`.

- **Inferred type arguments for generic stateful components.** The type-argument
  inference that v0.24.0 brought to function components now covers **stateful**
  components — struct-type tags whose pointer implements the target's `Stateful`.
  `<Box Value={7} />` for `type Box[T any] struct{ ui.Live; Value T }` infers
  `T = int` from the attribute, where before it required `<Box[int] Value={7} />`.
  Each attribute binds to its exported field, and the field's declared type
  (`Value T`, `Items []T`, `At *T`, `Cols []Column[T]`, …) is unified structurally
  with the value's concrete type to pin the parameters, reusing the same unifier
  as the function-component path. Because Go can't infer a composite literal's
  type, the inferred arguments are written onto the generated literal
  (`&Box[int]{Value: 7}`). Explicit type arguments on the tag still work and take
  precedence; an under-constrained or conflicting tag still asks for them — now
  naming the conflicting parameter. Pure compile-time resolution; no runtime or
  JSX-contract change.

## v0.24.0 — 2026-10-13

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.27.0`.

- **Inferred type arguments for generic JSX components.** A component whose
  single parameter is a generic props struct — `func Table[T any](p
  TableProps[T]) Node` — can now be used as a tag without writing its type
  arguments: `<Table Rows={rows} Cell={fn} />` infers `T` from the attribute
  values, where before it required `<Table[User] …/>`. Each attribute binds to
  its field, and the field's declared type (`Rows []T`, `Cell func(T) string`,
  `Cols []Column[T]`, `Rows []*T`, …) is unified structurally with the
  attribute value's concrete type to pin the parameters; multi-parameter
  components (`Pair[K, V]`) are inferred from several attributes. Explicit type
  arguments on the tag still work and take precedence. When no attribute
  constrains a parameter, or two attributes imply conflicting types, the tag
  still asks for explicit type arguments — now naming the conflict. Pure
  compile-time resolution; no runtime or JSX-contract change.

## v0.23.0 — 2026-10-13

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.26.0`.

- **Self-target JSX.** A package that itself declares `const VukaJSX = 1` — a
  JSX runtime such as a component kit — can now author JSX in its own `.vuka`
  files. Its JSX lowers to unqualified `El`/`F`/`Child`/… and same-package
  component tags (`<Badge/>`) resolve in-package, instead of requiring an
  imported target. A file that imports an external JSX target still uses it
  (external wins); nothing changes for apps that import a kit. No runtime or
  JSX-contract change.

## v0.22.0 — 2026-10-12

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.25.0`.

- **Faster pages.** JSX lowers to a lazy frame (`ui.FT`) when the target
  declares it ([ui](https://github.com/vuka-lang/ui) v0.13.0 and up): the
  element tree moves into a build closure with the dynamics passed as
  arguments, so a server-rendered page writes its static HTML straight through
  and renders only the parts that change. A 50-row table page is about 2×
  faster with ~35% fewer allocations, and the HTML and the live render tree
  are byte-for-byte what the old lowering produced. Generated code built
  against an older ui still lowers the old way; nothing else changes.

## v0.21.0 — 2026-10-12

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.24.0`.

- **[Enums](/features/enums).** `enum Status { Draft, Sent, Paid }` and
  `enum Role string { Admin = "admin", … }` declare value enums with
  `Status.Values()`, `Status.Parse`, `String`, `Valid`, JSON (`MarshalText` /
  `UnmarshalText`) and `database/sql` (`Scan` / `Value`) methods, so an enum
  field works in JSON and the ORM as it is. `enum Shape { Circle{Radius
  float64}; Empty }` declares variants that carry data. Variants are
  reached as `Status.Draft` and `Shape.Circle{Radius: 2}`, and plain Go uses
  `StatusDraft`, `ParseStatus` and `ShapeCircle`.
- `match` takes variants as patterns, `case Shape.Circle{Radius: r}:`, and a
  match over an enum that misses a variant is an error naming the missing
  ones. Patterns separated by commas may now be type tests:
  `case Shape.Circle{}, Shape.Rect{}:`.
- The editor completes an enum's variants, `Values` and `Parse` after
  `Status.`, with their doc comments on hover; `vuka fmt` lays enums out;
  the VS Code grammar highlights them.
- **Model packages link themselves.** A package whose struct types embed a
  type with a `vukaDeclares()` marker method is auto-linked like a declarer
  package; with orm v0.5.1, whose `Base` and `Model` have it, a model package
  nothing imports is still registered and migrated, with no blank import.
- **Fixed:** `Some` and `None` (and statics) in a field attribute's value are
  qualified and inferred like any other code: `@orm.Int{Min: Some(0)}`.
- **Fixed:** an attribute type's `vukaTargets` result may be an alias or a
  named type of the targets array, and its targets are checked.

## Libraries — 2026-10-12

- **[ui](https://github.com/vuka-lang/ui) v0.12.0 and
  [web](https://github.com/vuka-lang/web) v0.19.0:** server-rendered HTML
  pages are about 40% faster, with half the allocations, and the output
  byte-for-byte the same. An element or frame is built in one allocation,
  text and attribute values are escaped only when they hold `& ' < > "`, and a
  page with nothing live renders straight into a pooled buffer instead of
  through a live session. New API `ui.RenderPage`.
- **[orm](https://github.com/vuka-lang/orm) v0.5.1:** `orm.Base` marks the
  types embedding it as declaring a model, so Vuka links a model's package
  into the program and the ORM sees models no code imports (with the next
  vuka release, which recognises the marker).

## cmd/vuka v0.23.2 — 2026-10-12

Runtime: unchanged, v0.16.0.

- **Editor:** after a struct field, `@pkg.` completes that package's field
  attributes — the types and the functions returning one, with their docs —
  and a half-typed field attribute no longer breaks the file's other
  diagnostics and hover.
- New apps use [web](https://github.com/vuka-lang/web) v0.18.0, whose
  `auth.Config.UserCache` keeps a loaded user for a while, so a signed-in
  request reads only its session or token; `auth.Refresh(ctx, uid)` drops
  one after a change.
## v0.20.1 — 2026-10-12

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.23.1`.

- **Fixed:** auto-linking no longer links a package under an `internal`
  directory into a program outside that directory's tree (Go refuses such
  an import, so a module with examples failed to build).
- With [web](https://github.com/vuka-lang/web) v0.17.0, a live page checks
  the sign-in when it mounts (join, navigate) and its events read no
  session; sign-outs through auth close the page at once, and a periodic
  check (`LiveCheckEvery`, 30s) catches revocations made outside auth.

## v0.20.0 — 2026-10-12

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.23.0`.

- **Page and route packages link themselves.** Every package of the module
  that declares something — `@web.Live`, `@web.Get`, `@web.Cron`, or a
  composed decorator holding one — is linked into the program by
  `vuka run`, `build`, `test` and `vet`: no blank import to remember, and
  an error in such a package always fails the build. The command says what
  it linked (`● linking 3 declarer packages (…)`); `vuka gen -inplace`
  writes the same file (`vuka_link_gen.go`) for a plain `go build`.
  `//vuka:nolink` above a package clause opts that package out, or, on a
  main package, turns linking off for that program.

## v0.19.1 — 2026-10-12

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.22.2`.

- **`vuka explain` shows what the build compiles.** It now takes the file's
  generated Go from the same full transpile the build runs, so it no longer
  reports errors the build doesn't (a static reached through an embedded
  type from another package said "has no field"). A file that truly fails
  prints the error and exits non-zero.

## cmd/vuka v0.22.1 — 2026-10-12

The vuka command only. Completion after `entities.Letter.` now works in a file
that hasn't imported the type's package yet — picking a member also inserts
the import. Restart the language server after installing.

## cmd/vuka v0.22.0 — 2026-10-11

The vuka command only (vuka v0.19.0, runtime v0.16.0 unchanged). New apps use
ui v0.11.0 and web v0.16.0.

- **Completion knows statics.** `entities.Letter.` offers `Objects`, the
  fields and every static reached through embedding, with docs; hover on a
  static shows its declaration; the file keeps compiling while the member is
  half-typed.
- **Fixed:** picking a decorator from another package in a file with no
  import block inserted the import before the `package` line.

Restart the language server in your editor after installing.

## v0.19.0 — 2026-10-11

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.22.0`. With
[`github.com/vuka-lang/ui`](/ui/) v0.11.0 and [web](https://github.com/vuka-lang/web) v0.16.0.

- **The editor completes statics.** Typing `entities.Letter.` offers
  `Objects`, the model's fields and every static the type reaches through
  embedding, with their docs; hover on a static shows its declaration. A file
  keeps compiling while the member is still being typed.
- **web v0.16.0: `Mount` runs once per page view.** The socket join adopts
  the page the HTTP render mounted when it arrives in time (`web.LiveAdopt`,
  10s) and as the same signed-in user — so a `Mount`'s queries no longer run
  twice. Anything uncertain mounts fresh, exactly as before.

## v0.18.0 — 2026-10-11

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.21.0`.

- **A faster editor.** `vuka lsp` shows Vuka syntax errors as you type
  (about 1 ms, from the file being edited alone), type errors about 100 ms
  after you pause, and answers hover and completion without waiting for the
  whole module to rebuild: it keeps the transpile cache `vuka run -watch`
  uses and rebuilds the packages you edited first. Restart the language server
  in your editor after upgrading.

## cmd/vuka v0.20.0 — 2026-10-11 — security release

The vuka command only; the language and runtime are unchanged (v0.17.0, runtime
v0.16.0). New apps use [`github.com/vuka-lang/ui`](/ui/) v0.10.0,
[web](https://github.com/vuka-lang/web) v0.15.0 and
[orm](https://github.com/vuka-lang/orm) v0.4.0, which fix the issues a security
review found. Upgrade apps with `go get` of those versions, and build them with
Go 1.27.2 or newer.

What apps may notice:

- **Live pages.** A navigation keeps a page mounted only when it declares an
  `Update` taking `web.URLParams` — and that `Update` must repeat the checks
  `Mount` makes; any other page mounts again. Errors that aren't `*web.Error`
  read "Internal Server Error" outside development (logged in full). Live
  connections have limits: join within 10s, idle 30m, 10,000 in all, 100 per
  client address, 4 per page; checks run every 30s and before broadcasts.
- **JS commands.** `SetAttr`, `RemoveAttr` and `ToggleAttr` refuse event
  handler attributes and `srcdoc`; URL values and `Navigate`/`Patch` take only
  paths and http(s) URLs.
- **Auth.** Gated calls are strict by default (`auth.System(ctx)` for jobs and
  `main`; crons get it automatically; `LaxGates` opts out). Failed logins take
  at least 300ms. Throttling counts per account and folds spellings. Policies
  match `T` and `*T`. Live pages reload when a user's permissions change.
- **Requests.** Security headers by default; request bodies capped at 32 MiB;
  forwarded headers trusted only from `web.TrustedProxies`; static files never
  list directories or serve dotfiles; `.env` files can't set `VUKA_*`.
- **ORM.** A `ReadOnly` database is read-only on the server; pools are capped by
  default (20 open); `/healthz` shows states only outside development;
  `orm migrate` asks before unapplying.

## v0.17.0 — 2026-10-11

Runtime: unchanged, v0.16.0. The vuka command is `cmd/vuka/v0.19.0`. With
[`github.com/vuka-lang/ui`](/ui/) v0.9.0 and [web](https://github.com/vuka-lang/web) v0.14.0.

- **JS commands reach more elements, more safely.** `ui.Ref` and `ui.Sel` take
  several names; `ui.GetAttr(name, values…)` picks elements by attribute, and
  a literal value nothing in the component has is a compile error with a
  did-you-mean. Conditions combine with `And`, `Or`, `Not`, `ui.All`,
  `ui.Any` and `.Some()`; `ui.JS.When(cond, chain).Else(chain)` needs no
  `End`; `ui.JS.Busy()` marks a form or button busy and undoes it on a reply,
  a timeout or the back button. See [JS commands](/ui/js).
- **Fixed:** a decorated method with an unnamed receiver no longer fails to
  compile when a parameter is called `r`.
- web v0.14.0 also brings trailing-slash redirects, failed form posts that
  re-render the whole page, and `auth.Config.Hashers` for passwords from
  another system.

## cmd/vuka v0.18.1 — 2026-10-11

The vuka command only. The editor no longer reports `expected declaration` on a
method chain that goes on to the next line (`ui.JS.` then `If(…)` below it);
`vuka build` always accepted it.

## v0.16.0 — 2026-10-11

Runtime: **v0.16.0** — generated code registers attributes with it; run
`vuka fix runtime` in your apps after upgrading the vuka command. The vuka
command is `cmd/vuka/v0.18.0`. With [`github.com/vuka-lang/ui`](/ui/) v0.8.0 and
[web](https://github.com/vuka-lang/web) v0.13.0.

- **Attributes readable from a value.** `vuka.FuncOf(fn)` (a method value,
  method expression or function), `vuka.MethodAttrs(t, name)` and
  `vuka.TypeAttrs(t)` return the attributes written on a declaration, so a
  library can read `@auth.Requires(…)` where it dispatches. See [Reading
  attributes from a value](/features/attributes).
- **web's auth gates checked before a live handler runs** and at each gated
  call, with the identity carried by `ctx`; `auth.Config.StrictGates` refuses
  a gated call that has none. See [Authentication](/web/auth).
- **`web.IsLiveJoin(ctx)`** tells a live page's route it is running again for
  the socket's join, so side effects such as mail happen once. See [Live
  components](/web/live).

## cmd/vuka v0.17.0 — 2026-10-11

The vuka command only; the language and runtime are unchanged (v0.15.0, runtime v0.10.0).
New apps use [web](https://github.com/vuka-lang/web) v0.12.0 and [orm](https://github.com/vuka-lang/orm) v0.3.0.

- **`vuka new` builds a working app.** It asks for the UI (live pages with
  Tailwind, templ views, or an API), the database (SQLite by default, Postgres,
  MySQL, none), mail, sign-in and an optional React, Vue or Svelte frontend —
  or takes flags and `--yes`. The default app has a login page already
  connected to a users table and sessions in the database, an admin created
  from `.env` with a generated password, migrations run at start, a signed-in
  layout with the Vuka logo, shared components, and tests that pass. See
  [Getting started](/web/getting-started).
- **`vuka add module <name>`** adds a module — model, service, page, migration
  and test — to an app made by `vuka new`.

## cmd/vuka v0.16.0 — 2026-10-11

The vuka command only; the language and runtime are unchanged (v0.15.0, runtime v0.10.0).
With [web](https://github.com/vuka-lang/web) v0.11.0: [authentication](/web/auth),
[mail](/web/mail), [crons](/web/crons) and [embedded frontends](/web/frontend).

- **Frontend apps in `vuka run` and `vuka build`.** A `frontend/package.json`
  starts the project's own Vite beside the app (dependencies installed on
  first run), kept running through `-watch` rebuilds; you open the app's
  address and get hot module reloading. `vuka build` runs `vite build` before
  embedding. A prebuilt `dist` with no `package.json` is served as is.

## v0.15.0 — 2026-10-11

Runtime: unchanged, v0.10.0. The vuka command is `cmd/vuka/v0.15.0`. With
[`github.com/vuka-lang/ui`](/ui/) v0.7.0 and [web](https://github.com/vuka-lang/web) v0.10.0.

- **Styles and scripts per page.** `web.Style(...)` and `web.Script(...)` on
  `@web.Live`, `web.Layout` and `web.New` (several files, globs, `web.CSS` and
  `web.JS` inline, `web.Global` unscoped). CSS is scoped to the component —
  a marker the compiler adds to its own markup, so it never travels in live
  diffs — with `:global`, `:deep`, `:scope`, scoped `@keyframes`, Tailwind's
  `@apply` inside, and a warning for a selector that matches nothing. Scripts
  are TypeScript or JavaScript, compiled by the vuka command with no Node:
  `mounted`/`updated`/`destroyed` per instance, `ctx.push("Method")`,
  `ctx.on`, `ctx.ref`, and `ui.JS.Call` reaching them. Only methods a
  component's scripts name with `ctx.push("…")` can be called by name; the
  compiler checks each name. See [Styles and scripts](/web/assets).
- **Faster `vuka run -watch`.** A save answers in about 0.8–1s on a small app,
  down from 1.6–1.8s: file events from the operating system instead of
  polling, transpiling only what changed (checked against a full transpile in
  the tests), no debug info in watch builds (`-debug` keeps it), and a save
  during a build cancels the stale build.

## v0.14.0 — 2026-10-11

Runtime: unchanged, v0.10.0 (`vuka.ObserveCalls` is new in the package; generated
code doesn't need it). The vuka command is `cmd/vuka/v0.14.0`. With
[web](https://github.com/vuka-lang/web) v0.9.0's [development toolbar](/web/toolbar).

- **`vuka.ObserveCalls`** lets a tool see each step of every decorated call —
  each decorator, then the function — on the call's goroutine. The toolbar's
  Timeline uses it to show `@timed` and `@logged` inside a request. With no
  observer it costs one atomic load per step.
- **`vuka run` names a session directory** (`VUKA_DEV_DIR`). Under `-watch`
  it holds the next build's state — building, failed with the compiler's
  output, or ok — so the toolbar shows `building… 1.2s` or `build failed` on
  the page while the last good build keeps serving.

## v0.13.0 — 2026-10-11

Runtime: unchanged, v0.10.0. The vuka command is `cmd/vuka/v0.13.0`. With
[`github.com/vuka-lang/ui`](/ui/) v0.5.0 and [web](https://github.com/vuka-lang/web) v0.8.0.

- **Templ components diff on live pages.** In a module on ui v0.5.0 or
  later, the vuka command compiles `.templ` files so a live render records
  their fixed markup apart from the values that change, as it does for JSX.
  An event inside a templ layout sends only what changed, and moving between
  pages that share a templ layout sends what differs inside it, not the whole
  document. Plain HTTP renders write exactly the same HTML as before; templ
  code compiled elsewhere still renders as one block. See [templ](/ui/templ).
- **`vuka run -watch`** rebuilds the app when a `.vuka`, `.templ` or `.go`
  file, `go.mod` or an embedded file changes, and swaps it in once the build
  succeeds. The running app keeps serving while the next one compiles; a
  failed build prints its errors at the `.vuka` line and keeps the last good
  build running; a change that leaves the binary the same (a comment) restarts
  nothing. Tailwind keeps running through the restarts, and with web v0.8.0
  live pages rejoin the new build instead of reloading. See
  [vuka run](/tools/cli#build-run-test-vet-install).

## v0.12.0 — 2026-10-10

Runtime: unchanged, v0.10.0. The vuka command is `cmd/vuka/v0.12.0`. With
[`github.com/vuka-lang/ui`](/ui/) v0.3.0's [optimistic updates and
`Call`](/ui/js#optimistic-updates) and [web](https://github.com/vuka-lang/web)
v0.6.0, which runs them in the browser and styles pages with Tailwind.

- **Tailwind for web apps, with no setup.** In a module that uses web,
  `vuka run` keeps `tailwindcss --watch` running and pages pick up each new
  stylesheet without reloading; `vuka build` and `vuka install` build it
  minified into the binary; `vuka gen` writes the file that registers it, so a
  plain `go build` works too. Classes are found in your `.vuka`, `.templ`,
  `.html` and `.go` files and in the component packages you link. Your own
  `app.css`, `styles/app.css` or `web.Tailwind(path)` replaces the built-in
  stylesheet; `web.NoTailwind()` or `VUKA_TAILWIND=off` turns it off. See
  [Styling](/web/styling).

## v0.11.0 — 2026-10-10

Runtime: unchanged, v0.10.0. The vuka command is `cmd/vuka/v0.11.0`. With
[`github.com/vuka-lang/ui`](/ui/) v0.2.0's [JS commands](/ui/js) and
[web](https://github.com/vuka-lang/web) v0.5.0's browser engine for them.

- **Refs.** A JSX target declaring `Ref` gets refs: `ref="menu"` on an
  element names it for the function's code, and each `ui.Ref("menu")` with a
  literal name in a function with JSX must name one of its elements — `no
  ref="mnu" in Menu's render; did you mean "menu"?`.
- The editor no longer offers gopls' deep completions (`x.Y().Z`) as a
  props struct's attributes.

## v0.10.1 — 2026-10-10

Runtime: unchanged, v0.10.0. The vuka command is `cmd/vuka/v0.10.1`.

- **A dependency that doesn't compile is reported as such**, once, at the
  import that needs it, with its own error and file — not as "no export data"
  on every package above it. A dependency built for an older Vuka gets a hint
  (`web v0.3.0 was built for an older Vuka; upgrade it (go get …@latest)`);
  code of your own written for one, `run vuka fix ui`. Healthy packages are no
  longer blamed, and errors that only follow from a failed import ("its type is
  unknown") are left out. The editor shows the same.

## v0.10.0 — 2026-10-10

Runtime: `github.com/vuka-lang/vuka v0.10.0` — the UI layer is gone from it.
New library: [`github.com/vuka-lang/ui`](/ui/) v0.1.0. Run `vuka fix ui`.

- **JSX targets.** JSX is syntax; what it renders with is a library the
  file imports, its [JSX target](/features/jsx): a package
  declaring `const VukaJSX = 1` and `Node`, `El`, `Text`, `Child`,
  `Fragment`, `Nodes`, `Try` (optionally `On`, `Stateful` + `Component`,
  `WithChildren`, `F`). A file with JSX imports one target; without one it
  is a compile error saying so. Component resolution, attribute binding,
  generic and overloaded components are checked against the target's
  declarations; event payload rules, `Mount`'s shape and `*Live` embedding
  are the target's runtime checks now.
- **`github.com/vuka-lang/ui`**: everything that was `vuka.Node`,
  `vuka.Live`, `vuka.Event`, `vuka.Assign`, `vuka.Tree`, `vuka.String`, … and
  the `live`, `live/livetest`, `term` and `templx` packages, unchanged but for
  the package name. `vuka.TemplComponent`, `RegisterTempl` and
  `TemplComponents` are `templx.Component`, `Register` and `Components`.
- **`vuka fix ui`** rewrites a module: names, imports, the ui import in
  every `.vuka` file with JSX, `go get github.com/vuka-lang/ui`.
- **The runtime requires nothing** (no templ) and needs Go 1.23.
- **The vuka command is its own module**, `github.com/vuka-lang/vuka/cmd/vuka`
  (`go install github.com/vuka-lang/vuka/cmd/vuka@latest` as before). It
  compiles `.templ` files with templ's parser and generator — a plugin of the
  command, on for modules that require templ.
- **Decorators:** optional arguments, parameter attributes, composition,
  type-level advice and attribute targets.
  - A decorator whose parameters are all optional can be written bare:
    `@transaction` calls `transaction()`, and `@transaction(On("db"))` is
    the same decorator with settings.
  - **Parameter attributes:** `func Show(@Path("id") id int, @Body in NewPet)`,
    read by declarers (`vuka.Param.Attrs`) and call decorators
    (`c.ParamAttr(i, &x)`).
  - **Composed decorators:** `decorator ApiRoute(path string) = @web.Get(path)
    @web.Use(auth) @timed`, exported and used like any decorator.
  - **Type-level advice:** a call decorator on a type wraps every method of
    it declared in `.vuka` files; `@vuka.NoAdvice` opts a method out.
  - **Attribute targets:** `@vuka.Targets(vuka.OnField)` on an attribute type
    makes using it elsewhere a compile error.
  [Decorators](/features/decorators), [Attributes](/features/attributes).
- VS Code extension 0.4.2: highlighting for parameter attributes and composed decorators.
- Docs: [UI](/ui/) is its own section; the language's [JSX](/features/jsx)
  page is library-neutral; [Live protocol](/reference/live-protocol) is the
  reference for transport authors.

## v0.9.0 — 2026-10-10

Runtime: `github.com/vuka-lang/vuka v0.9.0` (`vuka fix runtime` upgrades). New `vuka.Frame`/`vuka.F` (JSX's compile-time shape), `vuka.Tree`,
`vuka.TreeList`, `vuka.TreeRef`, `vuka.BuildTree`, `vuka.Assign`,
`vuka.RootAttrs`; `live.Session.RenderTrees`, `HTML`, `live.TreeUpdate`,
`live.Verify`, `live.Marshal`, package `live/livetest`. Generated code needs
it: JSX now lowers through `vuka.F`.

- **Live render trees (protocol v2).** A client joining with
  `{"type":"join","v":2}` gets each instance's render tree — statics sent
  once per connection, dynamics, block items, instance references — and
  after an event only the changed dynamics: list steps with keyed moves,
  branch switches, long markup by reference or token patch. v1 clients are
  unchanged. A one-cell change in a 1000-row table is 89 bytes instead of
  122 KB. See [Protocol v2](/reference/live-protocol#protocol-v2-render-trees).
- **`vuka.Assign[T]`:** a component whose state is all Assigns is rendered
  again only when one is set or its props change; tests verify skipped
  components against a full render (`VUKA_LIVE_VERIFY`).
- `live/livetest`, a reference client of both protocol versions in Go.
- Fixed: a stateful component tag with an expression key (`<Row key={i} />`)
  crashed the compiler.
- Server messages are written without HTML escaping (`<` rather than
  `\u003c`); the JSON is the same once parsed.
- `vuka gen -inplace` writes line directives relative to the generated
  file, so committed generated code no longer carries the checkout's path.
- [vuka-lang/web](https://github.com/vuka-lang/web) v0.3.0 speaks protocol v2
  in the browser.

## v0.8.0 — 2026-10-10

Runtime: unchanged, v0.7.0.

- **Seamless JSX editing.** Completion for every HTML element (and SVG
  basics) with descriptions, each element's own attributes before global
  ones, event handlers, `aria-*`/`data-*`, enumerated attribute values,
  closing tags, and `{for}`/`{if}`/`{match}` blocks with placeholders; hover
  on elements and attributes with MDN links; linked editing renames a tag's
  closing tag as you type; JSX elements and blocks fold; at most one
  diagnostic while a tag is half-typed.
- **Statics:** a generic type's static takes any initializer —
  `&Store[Self]{}`, `NewStore[Self]()`, `new(Store[Self])`, literals — with
  its type inferred, `Self` per instantiation.
- **VS Code extension 0.4.1:** closing tags after other tags on a line and
  inside attribute braces, `{` pairs inside elements, Enter indents between
  tags, `editor.linkedEditing` on for `.vuka` files.
- Docs: the language pages are library-free; the web framework and the ORM
  have their own sections.

## v0.7.0 — 2026-10-10

Runtime: `github.com/vuka-lang/vuka v0.7.0` (new: `vuka.Live`, `vuka.Component`,
`vuka.On`, `vuka.Event`, the `live` package; field references `vuka.Ref` with
`OrderedRef`, `StringRef`, `CompareRef`, `NullableRef`, `vuka.Pred`,
`vuka.Order`, `vuka.FieldPath`, `vuka.Related`, `vuka.FieldAttrs`,
`vuka.FieldsOf`; `vuka.Field` has `Attrs`).

- **Stateful components.** A struct embedding `vuka.Live`, with `Mount`,
  `Render` and event handlers: `<Counter Start={5}/>` keeps its state on the
  server, `onClick={c.Inc}` (methods or closures, values, form structs) runs
  there, and only the components that changed are sent back. Components nest,
  `key` keeps list items attached, `Update(msg)` overloads receive broadcasts.
  Rendered without a session they are plain HTML. The `live` package is the
  transport-independent session; [vuka-lang/web](https://github.com/vuka-lang/web)
  serves it over WebSocket. [Stateful components](/ui/stateful).
- **Field attributes.** Typed attributes after a struct field, after its tag:
  `` Title string `json:"title"` @Char{Max: 200} ``, recorded at init.
  [Field attributes](/features/fields#field-attributes).
- **Field references.** `Post.Title` is a typed reference to the field;
  `Post.Author.Name` follows struct, pointer and `vuka.Related` fields. They
  build typed predicates (`Post.Views.Gt(100)`) and orderings, the
  foundation of [vuka-lang/orm](https://github.com/vuka-lang/orm)'s queries.
  [Field references](/features/fields#field-references).
- **JSX:** brace-less `if`/`for`/`match` inside block bodies; JSX in
  package-level variables; props from embedded struct fields; a block header
  may hold composite literals.
- **Statics** may use other statics, field references and `Self` in their
  initializers; initialization cycles are reported with their chain.
- **match:** exhaustiveness checks nested patterns (`Ok(Some(p))`, `Ok(None)`,
  `Err(e)`), and a `match` on a value from `x := f()?` sees its unwrapped type.
- Errors quote field references and statics as the source spells them.
- **Editor:** `vuka.File` paths are links (click to open, hover lists a
  `.templ` file's components); positions stay right while a file with
  several edits doesn't compile; completion offers stateful components, their
  props and event handlers.
- **VS Code extension 0.4.0:** highlighting for field attributes, match
  patterns, JSX blocks, events and component tags; 16 snippets (components,
  routes, live pages, ORM models, transactions); auto-closing tags; the vuka
  version in the status bar.

## v0.6.0 — 2026-10-10

Runtime: `github.com/vuka-lang/vuka v0.6.0` (new: `vuka.Decl`, `vuka.File`,
`vuka.TemplComponent`).

- **Declaration decorators.** A decorator of type `func(*vuka.Decl)` — or a
  call returning one, such as `@web.Get("/pets/{id}")` — runs once at init with
  the function's name, attributes, parameter names and types, and the function
  itself: the way to register routes, commands or jobs without wrapping calls.
  [Decorators](/features/decorators#declaration-decorators).
- **`vuka.File`.** A string literal where a decorator or attribute takes a
  `vuka.File` is checked when the program compiles (it must exist, in the
  package's directory or below) and embedded in the binary. For a `.templ` file
  `vuka.TemplComponents(f)` gives its components with their parameter names; a
  `.templ` file may sit in a subdirectory that is its own package
  (`views/pets.templ`, `package views`), which Vuka compiles and imports.
  [Files](/features/decorators#files).
- The export-data cache no longer keeps modules replaced by a directory
  (`replace … => ../vuka`), which could serve a stale runtime.
- [**vuka-lang/web**](https://github.com/vuka-lang/web), a web framework built on
  declarers: routes from `@web.Get`, handler parameters bound from the path,
  query and body, dependencies injected, results rendered as JSON or through
  `@web.Template` views (`.html`, `.templ` or JSX).

## v0.5.0 — 2026-10-10

- **Components and JSX.** Markup is an expression in `.vuka` files; components
  are functions, with attributes bound to parameters by name or to a props
  struct, `{for}`, `{if}` and `{match}` blocks, and errors at the tag.
  [Components and JSX](/features/jsx).
- **Rendered by templ.** `vuka.Node` is `templ.Component`: Vuka components and
  templ components call each other, and `.templ` files compile with the rest of
  the package (no `templ generate`), with editor support mapped into them.
- Components can be generic (type arguments inferred, or `<List[User]>`) or
  overloaded; `?` and `match` work inside `{…}`; a Vuka component that would
  drop its children is an error.
- `vuka.Handler`, `vuka.Write`, `vuka.String`; a walkable node tree
  (`vuka.Walk`, `vuka.Renderer`) and a terminal renderer, `vuka/term`, which
  lays out templ components' HTML too.
- **`vuka fmt`**: Go as gofmt prints it, JSX Prettier-style, never changing
  what a page renders. Format on save in the editor.
- Editor: completion after `<`, in a tag's attributes and after `</`; hover,
  go to definition and rename on tags, closing tags and attributes; a tag
  being typed no longer breaks the rest of the file.
- templ's language server can use vuka as its gopls, so `.templ` files see
  code from `.vuka` files.
- VS Code extension 0.3.0: JSX highlighting, templ's icon for `.templ` files,
  format on save, and an offer to serve `.templ` files through Vuka.

**Breaking:** the decorator helper `vuka.Attr[T](c)` is now `vuka.AttrOf[T](c)`
(`vuka.Attr` is JSX's attribute). `vuka fix attr-of` rewrites it. Go 1.25 or
newer is required (templ needs it).

Runtime: v0.5.0.

## v0.4.1 — 2026-10-10

- **`vuka mod`**: `go mod` that sees the imports of `.vuka` files. `vuka mod tidy`
  keeps requirements plain `go mod tidy` would drop.
- Editor: a hover or go-to-definition gopls can't answer (a broken import, code
  mid-edit) is now no answer instead of an error, and VS Code no longer opens
  the output panel on errors.
- An import nothing provides that names a folder of your module gets a hint:
  *it's in this module: import "hello/data"*.

Runtime: v0.3.0.

## v0.4.0 — 2026-10-10

- **One gopls.** Run as `gopls`, vuka is a drop-in gopls, so `.go` files in a
  package with `.vuka` files see their code; every editor session shares one
  gopls daemon.
- **`vuka explain`** shows each line beside the Go it becomes.
- **`vuka fix`**: `runtime`, `static-names`, `orphans`.
- Faster builds: one `go list` per build, export data cached across builds.
- Workspaces reached through symlinks.
- This documentation site.

Runtime: v0.3.0.

## v0.3.1 — 2026-10-09

- Typing `@` lists the project's decorators, narrowing as you type.

## v0.3.0 — 2026-10-09

- **Dependency injection**: a type decorator on a struct gets `t.New`, a
  constructor taking its dependency fields (`inject:"-"` opts out).
- Picking a decorator after `@` inserts its name; a factory gets a call.

Runtime: v0.3.0.

## v0.2.1 — 2026-10-09

- Completion keeps working while an `@` line is being typed; code actions over
  attributes no longer fail; a clear message when the runtime is too old.

## v0.2.0 — 2026-10-09

- **Python-style decorators**: `decorator name(c) { … }`, `c.Next`, `c.Return`,
  `c.Err`, `c.Context`, `c.Attr`; type decorators.
- **Statics** and static methods, statics of generic types and through
  embedding; **Self** inference; **`self` methods**.

Runtime: v0.2.0.

## v0.1.1 — 2026-10-09

- The language server works beside VS Code's Go extension.

## v0.1.0 — 2026-10-09

- Result and Option, `?`, `match`, overloading, attributes, `@export`.
- `vuka build`, `run`, `test`, `gen`, `new`; the `build/` module.
- `vuka lsp` and the VS Code extension.
