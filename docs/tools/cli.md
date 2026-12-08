# The vuka Command

[[toc]]

## Introduction

The `vuka` command creates apps, grows them a piece at a time, and builds,
runs, tests and vets them through the go command. It also formats `.vuka`
files, explains what the compiler makes of them, and serves your editor.

## Command Overview

These are the subcommands and their flags:

```text
vuka new <dir> [module path] [--ui=… --db=… --mail=… --auth=… --frontend=… --name=… --yes --force]
vuka new <dir> --lang=python [--db=… --auth --islands --name=… --yes --force]
vuka add module|service|component|island|page|entity … [--dry-run] [--force]
vuka ui init [-f] [--dry-run] [--css file] [--dir dir] [--package name] [--theme name] [--registry r] [--offline]
vuka ui add [-f] [--dry-run] [--registry r] [--offline] <component… | library/component…>
vuka ui diff [--registry r] [--offline] [component… | library/component…]
vuka ui upgrade [--check] [--dry-run] [library/component…]
vuka ui theme [--dry-run] [--registry r] [--offline] [name]
vuka ui list [--registry r] [--offline] [library | component | library/component]
vuka build|run|test|vet|install [go flags] [packages]
vuka build|install -debug [go flags] [packages]
vuka run -watch [-debug] [-fresh] [-keep-cache] [-no-clear] [go flags] [package] [args]
vuka mod tidy [-check] [-e] [-v] [-go=version] [-compat=version]
vuka mod why|vendor|graph|… [args]
vuka build -islands [-watch]
vuka graphql schema [-check file] [-o file] [package]
vuka config schema [-o file]
vuka routes [-json]
vuka mv [-n] <from> <to>
vuka gen [-code-only] [-o build]
vuka gen -check [dir | dir/...]
vuka gen -inplace [-check] [dir | dir/...]
vuka gen -clean [dir | dir/...]
vuka eject [-rm] [file.vuka… | dir | dir/...]
vuka explain [-full] file.vuka | file.vuka.html
vuka explain E0201
vuka explain client file.vuka.html
vuka ir [-compact] [-components dir] [-islands dir] [-layout] [-signals a,b] [-imports name=path,…] [-methods a,b] [-live json] [-context json|@file [-state a,b]] [file.vuka.html]
vuka islands [-o dir] [-dev | -watch] [-frontend dir] [islands-dir]
vuka fix [-n] [fixer…]
vuka doctor [dir]
vuka fmt [-l] [-w] [-d] [-check] [-rewrite] [-imports] [paths…]
vuka lsp [-gopls path] [-log file] [-shared=false]
vuka shim install|status|remove [-dir dir]
vuka version
vuka upgrade [-n] [-no-test] [version | main]
vuka upgrade -self [-n] [version | main]
vuka release [-yes] [-no-test] [-security] vX.Y.Z   (maintainers)
```

## Creating an App {#new}

`vuka new` starts an app you can grow: pages, sign-in, a database with migrations,
mail, styles and tests, wired together and working before you write a
line. [Getting started](/web/getting-started) walks through what it makes.

You can name the module path and answer questions with flags:

```sh
vuka new shop                       # asks the language, then its questions
vuka new shop example.com/shop      # a module path other than the directory's name
vuka new shop --db=postgres --frontend=react --yes
```

### Answering the Questions

It asks, with the arrow keys (or the item's number) and Enter — the
language first, then that language's questions:

| Question | Choices (first is the default) | Flag |
|---|---|---|
| Language | Go · Python ([a Python app](#new-python)) | `--lang=go\|python` |
| UI | Live pages + Tailwind · templ views + Tailwind · API only | `--ui=live\|templ\|api` |
| Database | SQLite · PostgreSQL · MySQL · none | `--db=sqlite\|postgres\|mysql\|none` |
| Mail | logged in development, SMTP in production · none | `--mail=yes\|no` |
| Authentication | yes, with a login page · no | `--auth=yes\|no` |
| Frontend app | none · React · Vue · Svelte | `--frontend=none\|react\|vue\|svelte` |

A flag answers its question; `--yes` (`-y`) takes the default for every
question no flag answers. Without a terminal — a pipe, CI — nothing is
asked: the flags and the defaults are used, and the command never waits
for input. After the last question it shows what the answers make and the
`vuka new` command that says the same with flags, so a script can repeat
the choice. `--name` is the app's name as people read it (`APP_NAME`; the
directory's name, capitalised, by default). `NO_COLOR` turns the colors
off.

### What It Sets Up

- **Sign-in needs a database.** It keeps its users, sessions and tokens
  there, so sign-ins survive restarts and replicas share them. With
  `--db=none` the question isn't asked and the app has none;
  `--db=none --auth=yes` is refused, saying why.
- **The first admin** is created when the app first starts, from
  `ADMIN_EMAIL` and `ADMIN_PASSWORD` in `.env`. `vuka new` fills in a
  strong random password and prints it once. `.env` is in `.gitignore`;
  `.env.example`, committed, has placeholders. The app never asks for a
  password at start-up.
- **SQLite** needs no setup: the file is made under `data/` on the first
  run, pure Go, no CGO. PostgreSQL and MySQL get a `DATABASE_URL` to fill in.
  `vuka.toml`'s `[db]` names the dialect and the migrations package, which
  vuka links into `main` ([Configuration](/web/configuration)); the
  generated tests run on SQLite either way.
- **A frontend** is a Vite project in `frontend/`, served at `/app`
  (`web.FrontendAt`), with `APP_NAME` passed to it (`web.FrontendEnv`).
  `vuka run` starts its dev server, `vuka build` builds it into the binary.
- **A directory that isn't empty** is refused; `--force` writes the app
  beside what is there, keeping every file it finds (and saying which).

After writing the files it runs `vuka mod tidy`, then prints the next
steps. `vuka test ./...` passes in the new app as it is.

### A Python App {#new-python}

`--lang=python` — or Python at the Language question — writes a Python
app whose pages the vuka engine serves:

```sh
vuka new shop --lang=python
cd shop && python -m venv .venv && . .venv/bin/activate
pip install -e '.[test]'
python app.py --dev
```

It has a page (`pages/index.vuka.html`, a `<script lang="python">` class
with a field and two events), a layout showing flash messages, a
component, `public/`, Tailwind in `app.css`, `app.py`, `pyproject.toml`,
`vuka.toml` and a test using `vuka.testing`, skipped where the engine
isn't installed. It asks up to three questions:

| Question | Choices (first is the default) | Flag |
|---|---|---|
| Database | none · SQLite · PostgreSQL · MySQL | `--db=none\|sqlite\|postgres\|mysql` |
| Authentication (asked with a database) | no · yes | `--auth` |
| Island sample | no · yes | `--islands` |

`--db` adds `[db] url` to `vuka.toml`, vuka's driver extra to
`pyproject.toml`, and Alembic's `alembic.ini` and `migrations/`.
`--islands` adds `islands/Counter.ts`, placed in the home page, and a
`tsconfig.json` mapping `vuka:island`. `vuka doctor` checks what the app
needs to run.

`--auth` adds sign-in. It keeps its users in the database, so it implies
`--db` (SQLite when `--db` isn't given; `--db=none` is refused):

- `accounts.py`: the users table's queries, passwords hashed with
  `hashlib.scrypt` (a random salt per password; nothing to install), the
  `@vuka.users` loader that gives handlers `ctx.user`, and the `/login`
  and `/logout` endpoints — signing in and out set the session's cookie,
  so they answer HTTP requests, not live events. `/login` asks
  `vuka.login_wait` first and counts a wrong password with
  `vuka.login_failed`, so the engine locks a login that keeps failing,
  and goes on only to a `next` path of the app.
- `migrations/versions/0001_create_users.py`: the `users` table (`email`
  unique and lower-cased, `name`, `password_hash`, `perms`, `created_at`);
  `alembic upgrade head` creates it.
- `pages/register.vuka.html` (its form's errors are `vuka.Invalid`, then
  on to the sign-in page), `pages/login.vuka.html` (a form posting to
  `/login`, showing `?error=invalid|throttled`) and
  `pages/account/index.vuka.html`, gated with `guards=[vuka.require_user]`,
  with the sign-out form.
- `tests/test_accounts.py`: register → sign in → the account page → sign
  out over the real engine, field errors, a wrong password, the lock after
  failed sign-ins, and `app.as_user`. With SQLite the tests migrate a
  database of their own; with PostgreSQL or MySQL they migrate the one
  `DB_URL` (else `[db] url`) names and empty its `users` table first.

## Adding to an App {#add}

### Adding a Module

`vuka add module <name>` grows an app `vuka new` made, a module at a time:

```sh
vuka add module invoices
```

This writes `modules/invoices/` — an `Invoice` model, an `Invoices` service, a
page at `/invoices` linked in the navigation (or `/api/invoices` routes in
an API app), a test of the service — and `migrations/000N_invoices.go`
making its table, after the latest migration. It adds the module's import
to `main.vuka`, which is all a module needs to be part of the app: its
routes, pages and services declare themselves.

The app applies the migration when it next starts. The name is a plural noun in lower case;
an existing module, or an app without a database, is refused.

It is `add`, not a form of `new`: `new` makes a project, `add` grows the
one you are in, and a project directory named `module` stays possible.

### Adding Services, Components, Islands, Pages and Entities

The other kinds add one piece each:

| | |
|---|---|
| `vuka add service Mailer [--module notes]` | a service in `services/` (or `modules/notes/`; `notes/Mailer` is the same) with its constructor `NewMailer` and a test, registered in `main.vuka`'s `services` with `app.Service(notes.NewMailer)`: pages, routes and hooks take a `*notes.Mailer` parameter |
| `vuka add component StatCard [--module m]` | a component that isn't live, in `components/` or the module: the struct of its props in `stat_card.vuka`, its markup in `stat_card.vuka.html` |
| `vuka add island Chart [--module m] [--vue\|--react\|--svelte] [--dir d]` | `web/islands/Chart.vue` (`.tsx`, `.svelte`; `web/islands/<m>/` with `--module`), its props typed for an import, and `components/chart.vuka` with `chart.vuka.html` (or in `modules/<m>/`) — a `Chart` component placing it, so pages write `<components.Chart title="Sales" count={3} />`; the framework's packages and Vite plugin are added when missing and installed, showing it is under way (`--no-install` prints the command instead) |
| `vuka add page /reports` | a one-struct `.vuka.html` page under `pages/`; use `[id]` names for parameters and `_layout.vuka.html` for shared layout. When the app's `main` doesn't pass `pages.Routes()` yet (an app with templ views, an API, or none of `pages/` so far), it adds the import and the option to `web.New` — see [serving the pages](#add-page-routes) |
| `vuka add island Chart [--vue\|--react\|--svelte]` in a Python app | `islands/Chart.ts` (`.vue`, `.tsx`, `.svelte`), a script island needing no Node, and `tsconfig.json` when missing; pages place it as `<Chart title="Sales" count={3} client:load />` |
| `vuka add page /board --island Board` | a page shape under `pages/` that imports its frontend component; layouts use `_layout.vuka.html`, hooks use decorators |
| `vuka add entity Comment --module posts body:text post:ref email:string:unique` | an orm model in `entities/` (or the module; `posts/Comment` is the same); `--unmanaged --table t` maps an existing table — no timestamps, test or migration, and no `migrations/` needed. Otherwise it comes with `ID`, `CreatedAt` and `UpdatedAt`, a test, and its migration written by `go tool orm makemigrations` |

### Entity Field Types

An entity's fields are `name:type`, `?` after the type for an optional one
(an `Option`), and `:unique` or `:index` after it:

| type | Go | column |
|---|---|---|
| `string` | `string` | `VARCHAR(255)` (`@orm.Char{Max: 255}`) |
| `text` | `string` | unbounded text (`@orm.LongText`) |
| `int`, `bigint` | `int64` | integer |
| `float` | `float64` | floating point |
| `decimal` | `float64` | `NUMERIC(12,2)` |
| `bool` | `bool` | boolean, default false |
| `time`, `date` | `time.Time` | a timestamp, a date |
| `json` | `orm.JSON[map[string]any]` | JSON |
| `ref` | `orm.FK[T]` | `<name>_id`, a foreign key to the model `T` the name names (`user:ref` or `user_id:ref` → `User`, in the module or another one); optional: `ON DELETE SET NULL` |

`--table` names the table (the plural of the name in snake_case otherwise).

### Serving the Pages {#add-page-routes}

A page under `pages/` is served once the app's `main` passes
`pages.Routes()` to `web.New`. An app made with live pages does from the
start; for any other, the first `vuka add page` (or `vuka add module`
writing a page) adds it:

```diff
 import (
 	"github.com/vuka-lang/web/v2"
+
+	"example.com/shop/pages"
 )
 …
-	web.New(web.Dev()).Run("")
+	web.New(pages.Routes(), web.Dev()).Run("")
```

It edits the main that owns `pages/` — the module root's, else the
module's only package main — in `main.go` or `main.vuka`, keeping its
comments and layout. When `web.New` spreads a list of options
(`web.New(options()...)`), `pages.Routes()` goes at the end of that list.
A main that passes it already is left as it is. When the module has
several mains and none passes it, or `web.New` can't be found, nothing is
edited: the command prints the line to add and the file it goes in.
`vuka fix routes` makes the same change in an existing app, the fix for
[W0701](/errors/W0701).

### Refusals and Dry Runs

Every kind refuses a name that isn't a Go identifier of the right case, a
declaration or file that exists (`--force` overwrites it), and a module that
doesn't; `--dry-run` lists what it would write and changes nothing. Files
are formatted as `vuka fmt` formats them, and a package nothing imports yet
is imported in `main.vuka`.

## Vendored UI Components {#ui}

`vuka ui init` writes design tokens into the app's stylesheet,
`components/ui/cn.go` and a `[ui]` table in `vuka.toml`; `vuka ui add
button card dialog` writes those components (and what they use) into
`components/ui/` as the app's own `.vuka.html` files. Neither overwrites a
file of the app's without `-f`: `vuka ui add` prints the difference instead.
`vuka ui diff` shows how the app's copies differ from the registry's, and
`vuka ui list` lists the components (`vuka ui list button`, or
`shadcn-templ/dialog`: what one takes); `vuka ui theme slate` writes a
theme's colours into the tokens ([Themes](/ui/vendored#themes)). They read vuka's registry at the
version of the command (`--offline`: the copy built into it), or the one
`--registry` or `[ui] registry` names. See
[UI Components (Vendored)](/ui/vendored). `vuka ui add shadcn-templ/dialog`
writes a templ component library's component the same way, from the
library's Go module: its package under `components/ui/`, the packages it
imports, its scripts (bundled by `vuka build` and `vuka run -watch`) and the
library's theme, with its source recorded in `[ui.sources]`
([From a templ Component Library](/ui/vendored#libraries)). `vuka ui upgrade` takes those
components to the library's new version, merging its changes with yours
(`--check` reports, changing nothing; see
[Upgrading a Library](/ui/vendored#upgrade)).

## Building, Running and Testing {#build-run-test-vet-install}

`vuka build`, `run`, `test`, `vet` and `install` are the go command's, with every `.vuka` file in the module transpiled into an
overlay (`go … -overlay`): nothing is written among your sources. `vuka build`
also refreshes [`build/`](/guide/how-it-works#the-build-module). Flags and
packages are passed to go as they are. `vuka build` and `install` link
without debug information (`-ldflags=-w`), a quarter of a small app's
binary that panics and pprof don't need, and without the
[development toolbar](/web/toolbar#when-it-is-on) (`-tags=vuka_release`),
each added to your own flag; `-debug` keeps both, for delve or
`VUKA_ENV=development`. `vuka build` precompresses what the
binary serves as it is: the stylesheet, the components' scripts and the
island chunks are embedded with their brotli and gzip, and `vite build` and
`vuka build -islands` write a `.br` and a `.gz` beside the files of a
frontend's build ([Compression and Caching](/web/deployment#compression)).

### When a Build Fails {#build-errors}

A failed build shows the errors of the packages that fail themselves,
each at the line and column of the `.vuka`, `.vuka.html` or `.go` file you
wrote, with the line and a caret under the code. Files that fail only
because they import one of those packages are counted in one line, since
fixing the package fixes them; `-v` lists them.

```text
$ vuka build
error[E0002]: not enough arguments in call to a.HomePath
  --> layouts/main.vuka.html:16:14
   |
16 |     <a href={a.HomePath()}>Home</a>
   |              ^^^^^^^^^^^^ HomePath takes (ctx context.Context)
   |
   = help: pass the request's context: a.HomePath(ctx)

error[E0002]: undefined: entities.UserColumns
  --> modules/accounts/service.vuka:14:6
   |
14 |     _ = entities.UserColumns
   |         ^^^^^^^^^^^^^^^^^^^
   |
   = note: UserColumns is generated by the orm for entities.User and wasn't generated for this build

2 errors in 2 packages · 3 pages couldn't build because of them
```

What a package can't do with the types of one that doesn't compile — a
field of an embedded type it can't find, a GraphQL result of an invalid
type, a variable whose only use is in such code — isn't its own error: its
files are counted with the others in the last line. A file that doesn't
parse has one error a broken declaration, and an `import` without a path
one error at the `import`, naming the imports the file's code needs.

The packages lower in the import graph come first: fixing them often
clears the rest. Every error of a package is shown, up to ten, and then
how many more there are; `vuka vet` shows them all. A Go error whose cause
is certain gets a hint:

- a call given too few or too many arguments shows what the function
  takes, and when the missing one is a `context.Context` in markup (or in
  Go with a `ctx` in scope), the call with `ctx` passed;
- an attribute (`@graphql.Query`) or a package (`strings.ToUpper`) used
  without its import names the import: one the package's other files have,
  the standard library's, or the toolchain's (`github.com/vuka-lang/web/v2/graphql`)
  when `go.mod` requires its module;
- an unused import says to delete it;
- a model's typed fields (`UserColumns`) that weren't generated say what
  generates them, and a type that isn't a model says so;
- a `urls` value the folder routes don't have says that the folders
  under `pages/` make them.

`vuka run -watch` reports a failed rebuild the same way. On a terminal each
build's errors replace the last one's on the screen, and the last line
says when it failed (`● build failed at 14:02:07; the last good build keeps
running`); written to a file or a pipe, the output is plain, every build's
errors one after the other. The [toolbar](/web/toolbar#while-vuka-run-watch-rebuilds)'s
build panel shows the same text, and the [editor](#lsp) shows each error at
its source, the import of a failing package naming that package's error.

### Running While You Edit {#run-watch}

`vuka run -watch` builds the app, runs it, and rebuilds it when a source
changes: `.vuka`, `.vuka.html`, `.templ` and `.go` files (not tests),
`go.mod`, `go.sum` and the files the app embeds. The running version keeps
serving while the next one compiles, and is swapped out only once the new
build is green; a build that fails prints its errors and leaves it running,
and one that comes out the same restarts nothing. `-debug` keeps the debug
information watch builds leave out, for delve.

**A start with nothing changed runs the last build at once.** Each good
build's binary is kept in vuka's cache directory (`vuka/run`, or
`VUKA_CACHE`), under a key hashing everything the build reads: the module's
sources (Go, `.vuka`, `.templ`, the island components `.vuka` files import;
and those of modules a `replace` or `go.work` points at),
`go.mod`, `go.sum` and `go.work`, the embedded files (by name only for the
`web.Frontend` files the build stubs), the build flags, the go command's
environment (`GOOS`, `GOARCH`, `GOFLAGS`, `CGO_*`, its `go env -w`
settings), the module's Go and this vuka. When the next `vuka run -watch`
finds a build under the key its sources have now, it starts that build
before transpiling anything and prints

```text
● reusing the last build (no changes)
```

It then builds as usual, in the background. A build that comes out the same
leaves the app running; one that comes out different, from an input the key
doesn't cover, is swapped in with a warning saying whether the transpiler's
or go build's inputs were missed. The last three builds of a module are
kept (at most 2 GB together), so switching branches back and forth reuses
too, and modules not run for two weeks are dropped. `-fresh` builds before
the app starts as before; `VUKA_REUSE=off` turns reuse off. `vuka build`
always builds.

**The dev loop keeps Go's build cache from growing.** Every edit compiles
a new archive of the edited package and of each package importing it, and
Go trims cache entries only after days unused, so on a large app a session
would add hundreds of megabytes per edit. After each good rebuild
`vuka run -watch` removes the archives of the module's own packages that the
build before it replaced, and only those: it removes nothing it didn't record
itself, nothing outside the cache and nothing of a dependency. It does so
only while no other `vuka` build of the module runs (they share a lock in
`.vuka/`), and otherwise on the next good rebuild. A failed rebuild removes
nothing, and going back to an earlier edit recompiles. On Windows nothing is
removed. `-keep-cache` or `VUKA_KEEP_CACHE=1` turns it off.

**On a terminal the watch keeps one line at the bottom.** While a build
runs it names the step under way and its time (`⠹ compiling  3.1s`); each
build ends as a timed line above it — `✓ rebuilt in 4.9s` with the files it
answers and how long its steps took, `✓ updated` when only markup changed and
the same binary restarted, a dim `○ unchanged`, a red `✗ build failed` naming
the first error. A failure stays on the bottom line until a build passes; the
same event twice in a row counts on its line (`(x2)`). A compile that runs
past 3s counts the packages it has compiled (`143/216 packages`), so a cold
build doesn't look hung. The app's output scrolls above it, but for web's
`listening on` line: the first one is a banner with vuka's version and the
address, a restart at the same address says nothing, one at another address
says the new one. A build's errors replace the screen when they appear and
when they go; `-no-clear` leaves it. Piped, under `TERM=dumb` or with
`NO_COLOR` set, the watch writes plain `●` lines instead.

### Incremental Transpiling

**Only what changed is transpiled again.** The Go each package became is
kept in the user's cache directory (`vuka/transpile`), keyed by the
package's sources, the API of the module's packages it imports, the go
command, the build environment, `go.mod`/`go.sum`/`go.work` and this vuka:
a build after a build transpiles the packages whose inputs changed, and a
change to a function's body leaves its importers alone.

The island build is
skipped the same way when nothing in the frontend root (its sources,
config, lockfile, installed packages, `@source` paths) changed.
`VUKA_CACHE=off` turns both off; `VUKA_CACHE=<dir>` keeps the caches
(transpiled packages, export data, island builds) in that directory instead
of the user's cache directory.

**The caches stay bounded on their own.** At most once a day a build trims
them in the background: anything unused for two weeks goes, the orm tool
keeps its eight latest binaries, and transpiled packages keep to 2 GB, with
the entries used longest ago going first. A trim never fails a build, and
leaves anything used in the last hour alone. The orm tool is shared: every
project on the same orm and Go versions runs one binary, whatever its path
(or built from the files themselves, when a `replace` or `go.work` points at
a directory), and a build that finds it skips building it.

**So does Go's build cache.** Go keeps every version of every package for five
days, and an edit to a widely imported package can write a gigabyte. So `vuka
build`, `run`, `test`, `vet`, `install` and `lsp` hold `GOCACHE` to 10 GB, at
most every ten minutes and in the background, removing what was used longest
ago. `VUKA_GOCACHE_MAX=20GB` (or `500MB`, or a byte count) sets the limit and
`VUKA_GOCACHE_MAX=off` turns it off; `VUKA_CACHE=off` turns it off too, and
with `GOCACHEPROG` set the directory isn't Go's cache, so it's left alone.

The limit covers everything in `GOCACHE`, which all Go work on the machine
shares. Nothing used in the last hour goes, so the cache can pass the limit by
an hour's writes. A removed entry costs a recompile.

A build reads each directory of the module once, however many of its steps
look at it, and asks the go command for the export data of everything the
module imports with one `go list`, not one per import. Under `vuka run
-watch` a step of a rebuild that takes more than three seconds is named
while it runs (`● transpiling 35 packages… (3s so far)`) and timed when it
ends.

Under `vuka run` the files `web.Frontend`
serves are left out of the binary (empty in the overlay; it reads them from
disk in development), so they cost the linker nothing; `-embed` (with
`-watch`) or `VUKA_EMBED_STUB=off` builds them in.

### Vetting

`vuka vet` checks shape files, decorated hooks, field bindings, deferred
loaders and typed handler arguments as well as the generated Go. Missing
loaders, unfillable parameters and invalid markup are reported at source locations,
and so is a shape's script naming a ref, state or event the shape doesn't
have ([W0308](/errors/W0308)). A vendored component drawn with a design token no stylesheet of
the build defines is reported too ([W0601](/errors/W0601)).
It runs [vukavet](/tools/vukavet)'s checks too, as go vet's `-vettool`: the
app's `go tool vukavet` when its `go.mod` declares it, else a `vukavet`
beside `vuka` or on `PATH`, else one it builds at its own version
([which](/tools/vukavet#a-vuka-app)); it says so when it can't.
`-vettool=…` overrides it, and `VUKA_VUKAVET=off` runs go vet's own
analyzers only.

**`vuka vet` reports what it was asked about.** Given directories
(`vuka vet ./entities/`, `./modules/...`), it transpiles the whole module, as
a build does, but reports only the warnings of those packages, and the
errors of those packages and of the module's packages they import, through
Go packages and Vuka packages alike — the errors that stop them building.
Another package's errors don't fail it; one line counts them (`(1 error in
packages not asked about, nor imported by them: vuka vet ./... lists it)`).
`vuka vet ./...`, no packages, or packages named by import path report the
whole module.

### Plain go Commands {#shim}

The go shim lets you type `go build`, `go test`, `go vet` and `go run` in a
vuka app and have them see its `.vuka` files. Every other go command
(`go mod`, `go env`, `go version`, `go list`, `go tool`…), and every go
command outside a vuka app, runs the real go untouched. That makes an
editor's test runner or a script that calls `go test` work on `.vuka` files.

| You type | In a vuka app |
|---|---|
| `go test`, `go vet`, `go run` | `vuka test`, `vet`, `run`: the same output, errors and exit status |
| `go build` | the overlay and the app's Tailwind stylesheet: the binary plain `go build` makes with the generated code on disk, your `-ldflags` and `-tags` as given; none of `vuka build`'s `-ldflags=-w`, `-tags=vuka_release`, `build/` module or frontend (vite) build |
| `go run example.com/tool@v1`, a package of another module (a tool, a dependency's command) | the real go: it isn't your app |
| `go build -h`, `-overlay=…`, `-modfile=…`; `go -C dir …` | the real go |
| a flag only vuka has (`go run -watch`, `go build -islands`, `-debug`, `-fresh`, `-keep-cache`, `-no-clear`, `-embed`, `-diag`) | refused with one line naming the vuka command: `vuka run -watch …` |
| any other go command | the real go |

```sh
vuka shim install
```

puts `go` (`go.exe` on Windows) in `~/.vuka/shims`, linked to the vuka you
ran, and prints the line that puts that directory first on PATH. vuka
doesn't edit your shell's startup file or the registry; add the line
yourself. On macOS and Linux:

```sh
export PATH="$HOME/.vuka/shims:$PATH"    # in ~/.zshrc or ~/.bashrc
```

On Windows, in PowerShell:

```powershell
[Environment]::SetEnvironmentVariable("Path", "$HOME\.vuka\shims;" + [Environment]::GetEnvironmentVariable("Path", "User"), "User")
```

On Windows the shim is a symbolic link when Developer Mode allows one,
else a hard link, else a copy; a hard link or a copy doesn't follow an
upgrade of vuka, so run `vuka shim install` again after one.
`vuka shim status` says what the shim runs, whether it is first on PATH and
which real go it hands the rest to (the first `go` on PATH that isn't a
shim, or `$VUKA_REAL_GO`); `vuka shim remove` deletes it.
`VUKA_GO_SHIM=off` makes the shim pass everything to the real go.
An interrupt or terminate stops the shim and what it started (the go list of
a load, the program `go run` runs) at once, with the status a signal gives.

The shim covers go's commands only: `vuka new`, `fmt`, `lsp` and the rest
are still `vuka …`. It is on your machine alone: CI and teammates without
it get the plain go, so run `vuka build` and `vuka test` there.

## Tidying go.mod {#mod-tidy}

Plain `go mod tidy` reads only `.go` files. In an app, imports used only in
`.vuka` and `.vuka.html` files, or only by the Go vuka generates without
writing it — the runtime behind `Result` and `Option`, the orm's typed
fields, the route tables and URL helpers, call adapters — are invisible to
it: it drops those requirements and the next build fails. Run
**`vuka mod tidy`** instead:

```sh
vuka mod tidy            # tidy go.mod and go.sum, printing what changed
vuka mod tidy -check     # in CI: exit 1 when they aren't tidy, writing nothing
```

It transpiles the module as `vuka build` does, copies what `go mod tidy`
reads of it — `go.mod`, `go.sum` and the `.go` files, with the generated Go
as files beside them — into a temporary directory, runs `go mod tidy` there
and copies back `go.mod` and `go.sum` alone. Nothing generated is written
to the app. It then prints each requirement it added, removed or changed:

```text
added   github.com/google/uuid v1.6.0
removed github.com/pkg/errors v0.9.1
```

Local `replace` directives (`=> ../lib`) keep working in the copy, `tool`
directives keep their requirements, nested modules are left out as the go
command leaves them, and `go.work` doesn't change what tidy does. `-e`,
`-v`, `-go` and `-compat` are `go mod tidy`'s own flags.

Like plain `go mod tidy`, it reads more than a build does: the `go.mod` of
every module in the requirement graph, and what the tests of the packages
you import import (an orm app's tidy needs the orm's database drivers).
Offline, or with `GOPROXY=off`, those modules must already be in the module
cache; when one isn't, `vuka mod tidy` says so after tidy's error
(`go mod download all` fetches them ahead).

If a package doesn't transpile, its `.vuka` files' imports are still read,
and a warning names what failed. An app whose build runs the orm's tool
with `go run` (no `tool github.com/vuka-lang/orm/v2/cmd/orm` in `go.mod`;
`vuka new` writes one) is told to declare it, as tidy keeps a tool's
`go.sum` entries only then.

The other `go mod` commands — `vuka mod why`, `vuka mod vendor`,
`vuka mod graph` — run `go mod` in the module, with a file of blank
imports standing for each package's `.vuka` imports while they run.
`vuka help mod` prints this in short.

## Moving Pages {#mv}

`vuka mv` moves a folder, a `[param]` folder or one page file under
`pages/` and rewrites what names its routes, so the app serves the same
pages at their new paths and every link still resolves:

```sh
vuka mv -n pages/orders pages/purchases   # the plan: routes renamed, every rewrite, file:line
vuka mv pages/orders pages/purchases
vuka mv pages/orders/new.vuka.html pages/orders/create.vuka.html
```

It renames the links by name — `route("…")` and `routePath("…")` in Vuka
files, `web.Route`, `web.RouteURL` and `web.RoutePath` in Go — whose route
the move renames, including a route it renames without moving
(`orders.order` becomes `orders` when `/orders` moves away). It writes the
`urls` chains naming them as the new chain (`vuka fix routes` writes a
chain as `route(…)`), and the import paths of the moved packages. It lists
the routes whose middleware, guards or layouts change with the move.

Before writing, it checks the moved tree in a copy of the module, and it
writes nothing when the target exists, either side is outside `pages/`,
git's index has files at the target, or the moved routes fail their
checks (a path or name taken twice, a link the new path doesn't fit). A
tracked source moves with `git mv`. If a write fails partway, the files it
wrote and the move are put back. The generated `pages/route.go`,
`urls_gen.go` and `vuka_route_gen.go` are written again by the next build.
See [Moving a Folder](/web/folder-routes#moving-a-folder).

## Ejecting to Go {#eject}

`vuka eject` turns `.vuka` files into Go:

```sh
vuka eject                 # the module: gen -inplace
vuka eject pages/orders.vuka
vuka eject -rm ./...       # the Go becomes the source
```

It writes the Go generated for `.vuka` files beside them, as `gen -inplace`
does: for the files named, or the packages (`dir`, `dir/...`; the module by
default). With `-rm` the Go becomes the source: each `.vuka` file is deleted
and its Go kept as `orders.go` (`orders_vuka.go` when `orders.go` is taken),
without the generated-code header or line directives.

What's left is a plain Go module: `go build`, `go vet` and `go test` take it with no `vuka` command,
and it behaves as the `.vuka` version did. Eject the whole module (`./...`)
so the [link files](#build-run-test-vet-install) and the files embedding
CSS and assets are written too; they stay generated files.

`vuka gen -check` keeps those files honest in CI: it writes nothing and
fails when a generated file in the source tree is out of date with its
`.vuka` source; `vuka gen -inplace -check` also fails when one is missing.
It never looks at [`build/`](/guide/how-it-works#the-build-module), which
is the build's output.

`vuka gen -clean` takes them out again: it removes every generated file in
the source tree (for the packages named, or the module), the twin of a
deleted `.vuka` file included, and leaves `build/` alone:

```text
$ vuka gen -clean
removed pages/todo_html.go
removed pages/vuka_route_gen.go
…
```

`gen -inplace` never writes over a file that isn't generated (one without
a `// Code generated … DO NOT EDIT.` line): the run fails naming it and
writes nothing. Given packages, it writes and tidies only those, though it
checks every route of the module.

Rendering remains authored in shape files. Page registrations are generated
from `pages/`, while services are explicitly registered on the app. Use
`vuka explain` to inspect lowering rather than copying generated rendering
or registration calls into application source.

## Printing the GraphQL Schema {#graphql}

`vuka graphql schema` prints the SDL of the schema the app serves with
[`web.GraphQL`](/web/graphql): it builds the main package (the current
directory's, or the one named) and runs it until the schema is built,
serving nothing.

```sh
vuka graphql schema                        # print it
vuka graphql schema -o schema.graphql      # write it
vuka graphql schema -check schema.graphql  # compare; exit 1 on a breaking change
```

See [The Schema Command](/web/graphql#schema-command).

## Printing vuka.toml's Schema {#config-schema}

`vuka config schema` prints the JSON schema of
[`vuka.toml`](/reference/vuka-toml): every table vuka reads, each key's
type, default and doc, made from the declarations the commands read the
file by. `-o file` writes it. Editors with a TOML language server read it
from the file's first line, which `vuka new` writes; see
[Editor Support](/reference/vuka-toml#schema).

```sh
vuka config schema                     # print it
vuka config schema -o vuka.schema.json # write it
```

## Explaining Code and Diagnostics {#explain}

`vuka explain` shows what Vuka makes of a file: each rewritten line beside the Go it becomes,
then the code added after the source (decorator wrappers, statics), each
labelled with the line it comes from. `-full` prints the whole generated file.
A `.vuka.html` file's Go is printed whole, formatted, after the calls of its
markup given the render's ctx (see
[Reviewing Authority in Markup](/ui/templates#reviewing-authority)).
It transpiles the file's package and what that imports of the module (Go
packages too), as the build does, so an error elsewhere in the module
doesn't stop it.

Given a diagnostic's code, it prints that code's page of the
[catalogue](/errors/): what is wrong, why, and an example before and after
the fix. A build error names the code to look up:

```text
$ vuka build
error[E0203]: an attribute must start its own line
 --> pages/users.vuka:12:18
   |
12 | func helper() {} @doc("Lists the users")
   |                  ^^^^
   |
   = help: put the attribute on its own line, above the declaration

For more information about this error, try `vuka explain E0203`.
$ vuka explain E0203
```

`vuka explain client file.vuka.html` lists everything that keeps a
component from `@ui.Client`, at once: the file is compiled as if its
struct had the attribute, and every refusal of the client tier — a read
of a method or a server function, server state, part of an attribute's
value, a frame the program can't follow, markup the HTML parser would
rewrite, a helper whose body doesn't derive a twin, at the helper's own
line — is printed at its place with what to do. A component with nothing
to change is said to qualify; the editor hints the same, with a fix
writing `@ui.Client`.

```text
$ vuka explain client cards/card.vuka.html
card.vuka.html: for @ui.Client, Card has 2 things to change:

  cards/card.vuka.html:24:7  E0372  Total() runs on the server
      → register a helper (ui.RegisterHelper), move it behind a prop or a Push
  cards/helpers.go:12:2  E0375  Stars's body doesn't derive a JavaScript twin: a for loop: a derived twin has no loops
      → give it a twin by hand: ui.RegisterHelper(Stars, `(n) => …`)
```

`vuka ir file.vuka.html` prints the template IR a host build compiles the
template to: the JSON an engine renders against the state a host in another
language returns, statics interleaved with dynamics (`-compact` puts it on
one line). The template is markup alone, reading its state by bare paths; a
file whose first element holds the host's code, `<script lang="python">` (or
`php`), compiles the markup below it, and `<!-- comments -->` in the markup
are left out of the IR. What template IR v0 can't hold is
[E0317](/errors/E0317) or [E0318](/errors/E0318), at its place.

```text
$ vuka ir -compact counter.vuka.html
{"s":["<p>","</p><button",">+1</button>"],"d":[{"t":"v","p":["count"],"esc":"text"},{"t":"send","event":"Add","on":"click","args":[{"lit":1}]}]}
```

A component tag renders a template component, a template under the
nearest `components` directory (`-components dir` names another):
`<components.Card title={post.title}>…</components.Card>` compiles to a
call, checked against the component's params, the names its template
reads ([E0365](/errors/E0365)–[E0369](/errors/E0369)). Given a component's
file, `vuka ir` prints its declaration — its name, params, whether it
takes `{children}`, and its tree; given no file, every component's.

```text
$ vuka ir -compact components/card.vuka.html
{"name":"components.Card","params":[{"name":"title","kind":"any"}],"children":true,"ir":{"s":["<div>","","</div>"],"d":[{"t":"v","p":["title"],"esc":"text"},{"t":"children"}]}}
```

`-layout` compiles a layout: markup around the page, which renders where
the layout writes `{children}` — a slot node, once, outside any `if` or
`for` ([E0319](/errors/E0319)). A layout reads the page's state and binds
no events; its chains change the page alone.

```text
$ vuka ir -compact -layout shell.vuka.html
{"s":["<div class=\"shell\"><header>","</header><main>","</main></div>"],"d":[{"t":"v","p":["title"],"esc":"text"},{"t":"slot"}]}
```

An on… attribute holding a chain of `ui.JS` commands compiles to a js
node, the command list the browser runs ([E0376](/errors/E0376) for a step
the host build can't compile). `-signals` names the page's signals, fields
the host declared browser-owned (`vuka.State` in Python): the markup reads
them in text and attributes, which compile to bindings, and writes them in
on… attributes (`open = !open`, `n++`), compiled to the chain's state ops
([E0377](/errors/E0377) for a signal read where the server renders,
[E0378](/errors/E0378) for a write the browser can't run).

```text
$ vuka ir -compact -signals open panel.vuka.html
{"s":["<button",">menu</button><nav",">…</nav>"],"d":[{"t":"js","on":"click","ops":[["state_toggle",{"sig":["open"]}]]},{"t":"battr","name":"hidden","x":{"op":"!","args":[{"sig":["open"]}]}}]}
```

A host whose code isn't Go declares what its markup may call beside the
template: `-imports name=path,…` names modules (a bare path is named by its
last element), and a call `{money.fmt(fee)}` compiles to a call expression
named by the path and the member — what a Go host's imports-only
`<script lang="go">` gives.
`-methods a,b` names the page's computed methods, which markup calls as
functions (`{label()}`, a call on the page itself). `-live` takes the build's live components as JSON, `[{"name":
"components.Counter", "params": [{"name": "start", "type": "int"}]}]`: a
tag places one by a call with its props (and `key`), and the component's
file compiles to the tree its instances render, reading their state.

`-context` gives the app's template variables — what the host's context
processors compute, as the manifest's `context` lists them (JSON, or
`@file`) — which every template reads by name with no declaration, beside
the engine's built-ins `request`, `csrfToken`, `messages` and `page`. A read naming a
member a variable doesn't give is [E0379](/errors/E0379); a component
reading a variable doesn't take it as a param. With `-state`, the page's
fields, a field named like a variable wins, and a name that is neither is
[E0380](/errors/E0380). Without `-context` a template reads no variables,
as before.

```text
$ vuka ir -compact -context '[{"name":"site","fields":["title"]}]' -state count index.vuka.html
{"s":["<h1>","</h1><p>","</p>"],"d":[{"t":"v","p":["site","title"],"esc":"text"},{"t":"v","p":["count"],"esc":"text"}]}
```
A host build's islands are the component files of its `islands` directory,
each named by its file: `islands/Counter.ts` is `<Counter/>`. A tag naming
one compiles to an island node — its strategy, its props (state paths or
literals, checked against the props the component declares), its function
props (events of the page) and its fallback
([E0388](/errors/E0388), [E0389](/errors/E0389)); `-islands dir` names the
directory when it isn't the nearest `islands`.

```text
$ vuka ir -compact counter.vuka.html
{"s":["<main>","</main>"],"d":[{"t":"island","name":"Counter","client":"load","props":{"count":{"p":["count"]}},"fallback":null,"children":null}]}
```

`vuka islands` builds them as `vuka build` and `vuka run` build a Go app's
islands, into `.vuka/islands` (`-o` names another directory): its
`manifest.json` and the chunks under `i/`, the directory the engine serves.
It prints what it built as JSON — each island's chunk, framework, file and
props. `-dev` builds unminified with source maps, `-watch` keeps the
directory built until stdin closes, and two islands of one name are
[E0381](/errors/E0381).

### Diagnostic Codes

Every diagnostic of the compiler, `vuka vet`, the editor and the libraries'
checks at boot has a code: `E` for an error, `W` for a warning. On a terminal
the frame is coloured (`NO_COLOR` turns it off).

`vuka build`, `vet`, `test`,
`run` and `install` take `-diag=json` to print the diagnostics as a JSON
array instead, each with its code, severity, message, span (file relative to
the current directory, line, column), related spans, help, suggestion and the
URL of its page.

## Formatting Files {#fmt}

`vuka fmt` formats `.vuka` and `.vuka.html` files, as `gofmt` formats Go: it
prints the formatted file, or with `-w` writes it back, `-l` lists the files
whose formatting differs, and `-d` shows the diff. `-check` lists them and
fails when there are any, writing nothing — the flag for CI. `-rewrite`
writes a shape in the Go-header form in the `<script lang="go">` form before
formatting it.

`-imports` organizes each file's imports before formatting it, as
`goimports` does Go's — what [the editor does on save](/tools/editors#organize-imports):
imports nothing in the file uses go, a package the file uses without an
import comes in when only one package can be meant, and the imports are
grouped. `vuka fmt -l -imports` lists the files it would change, `vuka fmt
-w -imports ./...` changes them, and `vuka fmt -check -imports` fails CI on
any.

Paths are files or directories (all `.vuka` and `.vuka.html` files below,
skipping hidden directories, `node_modules`, `vendor` and `build/` modules vuka
made); no path means the current directory. A file that doesn't parse is
reported and left alone.

A host-language page (a `.vuka.html` whose first element is
`<script lang="python">`) has its markup formatted as any other, and its
block by the language's own formatter when one is on `PATH`: `ruff format`,
else `black`, run in the page's directory so the project's `pyproject.toml`
or `ruff.toml` applies. The code starts on the line after the opening tag,
keeps the block's indentation, and `</script>` stays on its own line. With
neither installed, or code the formatter can't read, the block stays as
written. Other host languages' blocks always stay as written. The editor
formats the block with the Python formatter it is set up with instead.

### Formatting Rules

- **Go** comes out exactly as gofmt would print it, alignment included. Vuka's
  own syntax is spaced the same way: `@attr(…)` arguments and static fields'
  types and values are gofmt-formatted, a static's `static name` lines up like a
  field name, `match` and its cases are indented like a `switch`, and an
  attribute always starts its own line, with the declaration below it.
- **Shape markup** is laid out the way Prettier lays out markup. An element that fits
  in 80 columns (a tab counts 4) stays on one line, unless its children were
  written across lines and hold an element; otherwise its children go one per
  line, a tab deeper than the line the element starts on. Attributes that
  don't fit go one per line, with `>` or `/>` on its own line under the `<`.
  `<br/>` becomes `<br />`; `<p></p>` stays as it is. `{for}`, `{if}` and
  `{match}` blocks follow the same rule, their bodies a tab deeper and `}}`
  under the `{`; a match always takes several lines, its cases under the `{`.
  Go expressions in `{…}` are gofmt-formatted (`{a+b}` becomes `{a + b}`);
  one holding a comment is left as written.
- **Text never changes what it renders.** Spaces that render (`<b>a</b> <i>b</i>`,
  `<p>  x  </p>`) are kept, so elements they join stay on one line; lines of
  text keep their breaks and are re-indented; entities are left as written.
  Each formatted file is checked against the original, and an internal error
  is reported rather than a page that would render differently.

This shows a file before and after formatting:

```vuka
// before
return <section className="pets" id="main" data-count={len(pets)} title="All our pets">
<h1>Pets ({len(pets)})</h1>
	<table>{for _,p:=range pets {<PetRow pet={p}/>}}</table>
		{if admin { <button disabled={len(pets)==0} >Add</button> } else { <i>read only</i> }}
</section>

// after
return <section
	className="pets"
	id="main"
	data-count={len(pets)}
	title="All our pets"
>
	<h1>Pets ({len(pets)})</h1>
	<table>{for _, p := range pets { <PetRow pet={p} /> }}</table>
	{if admin {
		<button disabled={len(pets) == 0}>Add</button>
	} else {
		<i>read only</i>
	}}
</section>
```

### Formatting Shape Files {#fmt-shapes}

A `.vuka.html` file is formatted whole, in the form it is in:

- **The Go** in its `<script lang="go">` (or its Go header) is formatted as a
  `.vuka` file, unindented.
- **The markup** is indented two spaces a level, by its elements and by the
  blocks of its `if`, `for` and `switch` statements. Statements and the Go
  in holes are gofmt-formatted (`{a+b}` becomes `{a + b}`). An opening tag
  that doesn't fit in the width goes one attribute a line, with `>` or `/>`
  on its own line under the `<`. A tag written across lines with an
  attribute that spans lines goes one attribute a line the same way, and a
  `{…}` value spanning lines keeps its break: `{` ends its line, the
  expression follows two spaces in as gofmt prints it, and `}` closes on a
  line of its own (see below). A tag written on one line keeps its layout.
  Void elements and childless components close themselves: `<br>` becomes `<br />`, `<ui.Badge></ui.Badge>`
  becomes `<ui.Badge />`. Runs of blank lines become one.
- **Text stays on its lines.** Only whitespace that doesn't render changes:
  line breaks are re-indented, and what `<pre>`, `<textarea>`, a
  `<script>` and an inline `<style>` hold is left as written. Each file is
  checked against the original, and an internal error is reported rather
  than a page that would render differently.
- **A component's `<style>`**, after the markup, has its CSS formatted: one
  selector and one declaration a line, blocks indented two spaces.
- **Tailwind class order**, when turned on, sorts each static `class="…"`
  list the way Tailwind orders its rules: classes it doesn't know first, as
  written, then utilities by the property they set, then those under a
  variant (`hover:`, `md:`). A `class={…}` hole is never touched.

This shows a tag written across lines before and after formatting; `Edit`
stays against the `>` because no whitespace was written between them:

```html
<!-- before -->
<orders.ActionMenu icon="pencil" onClick={
        ui.JS.Call(editor.Form{Open: editOpen})
      } danger>Edit</orders.ActionMenu>

<!-- after -->
<orders.ActionMenu
  icon="pencil"
  onClick={
    ui.JS.Call(editor.Form{Open: editOpen})
  }
  danger
>Edit</orders.ActionMenu>
```

A `{…}` value that isn't one Go expression — a list of statements such as
`{open = false; Save()}` — or that holds a comment is left as written.

The project's [`vuka.toml`](/reference/vuka-toml), next to its `go.mod`,
sets the width and the Tailwind order in its `[fmt]` table. Both are
optional:

```toml
[fmt]
width = 100      # the column a tag's attributes wrap at
tailwind = true  # sort class lists in Tailwind's order (off by default)
```

The editor's format-on-save and range formatting use the same rules and
the same file. The file's other tables — `[compile]`, `[vet]`, `[db]` and `[ui]` —
are listed with every key in [vuka.toml](/reference/vuka-toml).

> [!NOTE]
> Tailwind ordering is off by default: it reorders every class list of a
> project the first time it runs, which is a change worth making on purpose.

### Converting Shapes {#shape-script}

`vuka fix shape-script` rewrites every `.vuka.html` file of the module in
the Go-header form in the `<script lang="go">` form, leaving its Go and
markup as written; a file it can't read as a shape is left alone and
reported by the compiler. `vuka fmt -rewrite -w` does the same and formats
the files.

### Processor Variables {#ctx-vars}

`vuka fix ctx-vars` rewrites, in the module's `.vuka` and `.vuka.html`
files, the reads `vuka vet` reports as [W0402](/errors/W0402):
`auth.Can(ctx, "x")` and `auth.Current(ctx).Can("x")` become
`perms.Has("x")`, `auth.Current(ctx)` becomes `user`, and
`web.Request(ctx).URL.Path`, `.URL.Query()` and `.PathValue("id")` become
`request.Path`, `request.Query` and `request.Params["id"]`. Imports of
`web` and `auth` left unused go. A read whose variable `main` doesn't
list, or whose name a local takes, is left alone.

### Static Paths {#static-paths}

`vuka fix static-paths` links the files `app.Static` serves with
[`web.Asset`](/web/static-files) in the module's `.vuka` and `.vuka.html`
markup: `src="/static/logo.png"` becomes
`src={web.Asset("/static/logo.png")}` in `src`, `href`, `srcset`, `poster`
and `data`, importing `web` where a file doesn't ([W0404](/errors/W0404)).
It runs only when named: `vuka fix` alone leaves the links as they are.

## Applying Fixes {#fix}

`vuka fix` rewrites the module's source for a change a release made, or to
a form `vuka vet` asks for. With no names it applies every fixer but
`static-paths` and `graphql-args`; named, only those. `-n` says what would change and writes
nothing. `vuka upgrade` runs the fixers of the releases it crosses.

```sh
vuka fix -n                  # what every fixer would change
vuka fix static-paths        # link the static files with web.Asset
vuka fix routes ctx-vars     # two fixers
```

| Fixer | What it does |
|---|---|
| `static-paths` | `src="/static/logo.png"` → `src={web.Asset("/static/logo.png")}` ([Static Paths](#static-paths), [W0404](/errors/W0404)); only when named |
| `graphql-params` | a GraphQL argument's attribute written before its parameter: `@graphql.AsInt("lastID")` above a function → `@graphql.AsInt lastID int` ([Arguments](/web/graphql#arguments), [W0803](/errors/W0803)) |
| `graphql-args` | lists the GraphQL arguments of a value type, required since v2.14.0, to make pointers of those a client may leave out; changes nothing; only when named ([Nullability](/web/graphql#nullability)) |
| `ctx-vars` | context processors' reads as their variables ([Processor Variables](#ctx-vars), [W0402](/errors/W0402)) |
| `routes` | a `pages/` tree's `Routes()` passed to `web.New` ([Serving the Pages](#add-page-routes), [W0701](/errors/W0701)); when named, the `urls` chains it can name written as `route(…)` ([Linking by Name](/web/folder-routes#linking-by-name), [W0706](/errors/W0706)) |
| `config-schema` | the `#:schema` line naming `vuka.toml`'s JSON schema, at the top of an existing `vuka.toml` ([Editor Support](/reference/vuka-toml#schema)) |
| `shape-script` | Go-header shapes in the `<script lang="go">` form ([Converting Shapes](#shape-script)) |
| `templates-package` | a package clause at the start of each `.vuka.html` file |
| `hooks` | a live page's hook methods marked `@ui.Mount`, `@ui.OnChange`, `@ui.Loads` |
| `attributes` | field tags (`bind:`, `url:`, `orm:`, …) written as attributes |
| `orm-fields`, `queries`, `db-schema` | ORM renames between releases (see [Release Notes](/releases)) |
| `embed-package` | the embedding package written under its name, `vuka`: `embed.Page` → `vuka.Component`, `embed.Url` → `vuka.URL`, the import's old `embed` alias dropped; a file that can't take the name keeps an alias ([Embedding](/guide/embedding#upgrading)) |
| `embed-state` | a live component of the first embed release written as full vuka writes one: its own state is an unexported field, `Count vuka.State[int]` → `count int`, `c.Count.Get()` → `c.count`, `c.Count.Set(x)` → `c.count = x`, and `{Count}` in its markup → `{count}`; `vuka.State` is browser state ([Embedding](/guide/embedding#upgrading)) |
| `ui-structs`, `ui`, `attr-of`, `static-names`, `runtime`, `orphans` | older releases' moves and renames |

`vuka fix -h` lists every fixer with a line on what it rewrites.

## Checking the Setup {#doctor}

`vuka doctor` lists the module's islands with what builds each — the
in-process esbuild, the project's Vite, or Node — and what is missing for
one to build, such as the npm version ([Islands](/web/islands#build)).

In a Python app (`pages/` beside `app.py`, no `go.mod`) it checks what
running it takes, a line each, with the fix beside a problem: the
project's Python (its `.venv`, 3.11 or newer), the vuka package importable
there, the engine and the compiler found as the package finds them
(`VUKA_ENGINE_BIN`/`VUKA_BIN`, the package's own, `PATH`, the Go bin
dirs), Tailwind when `app.css` imports it, `vuka.toml`, and each island.

```text
python          3.12.4 (/srv/shop/.venv/bin/python)
vuka            0.1.0 (/srv/shop/.venv/lib/python3.12/site-packages/vuka)
engine          /home/me/go/bin/vuka-engine
compiler        /home/me/go/bin/vuka
tailwind        not found  app.css imports tailwindcss: brew install tailwindcss, or Tailwind's standalone binary on PATH
vuka.toml       ok
island Counter  islands/Counter.ts (vanilla, in-process esbuild)
```

## The Language Server {#lsp}

`vuka lsp` is the language server. See [Editors](/tools/editors).

## Checking Versions {#version}

`vuka version` prints the command's version and the set of vuka, ui and web it expects
(from v0.50.0 one version for all four; see
[Versions and compatibility](/project/versions)), the Go that built it and the vuka it
compiles with. Inside a
module it prints the Go that builds the module, warning when that is newer than vuka's
(reinstall vuka with it: `GOTOOLCHAIN=<that go> go install …`). Inside an app it also lists
the versions the app's go.mod requires, with any `replace`, and warns when
they aren't one set or aren't this command's set; an app whose modules are all at
unreleased commits (after `vuka upgrade main`) is reported as on main, with the commits.

It also reports the `vuka-engine` it finds (`VUKA_ENGINE_BIN`, else beside the command, else on
`PATH`) and its version, from `vuka-engine --version` (an engine from before that flag is read
from its build information), and warns when the two don't match:

```
vuka-engine v2.26.0 (/home/me/go/bin/vuka-engine)
warning: vuka-engine v2.26.0 does not match vuka v2.27.0: run vuka upgrade -self
```

They match when both come from one set: the engine's version is the web module's, and a
release tags vuka, ui and web at one version, so a vuka at vX.Y.Z wants vuka-engine at
vX.Y.Z; a vuka built from main wants an engine built from main (any commit — main's commits
are not a set). An engine built from a local checkout (`(devel)`) is reported, not judged.
In a Python project the warning says `run vuka upgrade`.

## Upgrading an App {#upgrade}

`vuka upgrade` moves an app to a set: the latest when no version is named (fetched with
`GOPROXY=direct`, so a fresh tag counts). It `go get`s vuka, ui and web at that
version — and, to this command's own set, the orm at the version `vuka new`
pins, when the app requires an older one — (never `go mod tidy`), then runs `vuka vet ./...` and
`vuka test ./...` (`-no-test` skips the tests), and prints a summary.

Each slow step (resolving versions, the `go get`, building main's command,
vet and test) shows as it runs, on stderr: a spinner with the seconds so
far on a terminal, a start line and a line every ten seconds elsewhere, and
the end of a failing step's output. `-n`
(or `-dry-run`) prints the plan and changes nothing. go.mod and go.sum as they
were are kept in `.vuka/upgrade/`; a failed `go get` puts them back.

`vuka upgrade main` moves the app to main's current commits instead: vuka, ui and web
and, when go.mod requires them, the orm and the `cmd/vuka` and `cmd/vukavet` tools, each
at its main branch's pseudo-version (resolved with `GOPROXY=direct`, so a commit pushed
minutes ago counts). It runs every rewrite after the app's version, those main has for a
release not yet tagged included, then `vuka vet` and `vuka test` as above, and the summary
names each module's commit. Main's commits are not a set tested together. The rewrites
live in the command, so a command installed from a release runs main's to do it (same
flags, same directory), built in a temporary module that requires `cmd/vuka` and vuka
at main, so it compiles with main's vuka rather than the one its go.mod pins. `vuka version` reports an app whose modules are all at such commits as on
main. A pseudo-version sorts below the next release, so `vuka upgrade` after it moves the
app back to tags.

`vuka upgrade -self [version | main]` installs the command into `GOBIN` (or
`GOPATH/bin`) and changes no app: the command's newest release by default — the command
can be patched on its own, as `cmd/vuka/vX.Y.Z` on top of a set, and such a patch counts —
a named release's as released, or main's built against vuka's main as above. Use it, not
`go install …/cmd/vuka/v2@main`, to run main's command: the compiler is in the vuka
module, and a fix merged there reaches `cmd/vuka`'s go.mod pin only in a later commit. It
prints the command's version and the vuka it compiles with; `-n` prints the go commands
instead.

`-self` installs `vuka-engine` beside the command, into the same directory and at the
matching version, so the two never drift (a host SDK starts the engine; a stale one serves
pages the command's compiler no longer describes): a release command's engine is the set
the command compiles with — its vuka requirement, read from the installed binary (a
release tags vuka and web at one version) — so a command-only patch installs the command
at the patch (say v2.28.1) and `github.com/vuka-lang/web/v2/cmd/vuka-engine` at the set it
compiles with (v2.28.0), which the web module tagged; an engine already at that version is
kept, and the upgrade says so.
Main's engine is built from web's main in the same temporary module as main's command, so
both compile against vuka's main. Modules are fetched as for the command, with
`GOPROXY=direct`. An engine that fails to install fails the upgrade and says so (the
command is installed; run it again). Without the go command on `PATH` it stops before
doing anything, and it notes when `GOBIN` (else `GOPATH/bin`) is not on `PATH`.

### In a Python project {#upgrade-python}

A Python app's package bundles `vuka` and `vuka-engine` in its platform wheels, so there
`vuka upgrade` (and `-self`) upgrades that package and never runs the go command. A
directory is in a Python project when, walking up from it, a `pyproject.toml` declaring the
`vuka` package, or a `vuka.toml` with no `go.mod` above it, comes before any `go.mod`.

- **The environment** is `.venv` beside the project's `pyproject.toml` (or `vuka.toml`), else
  the active one, `VIRTUAL_ENV`. With neither it refuses, saying how to make one.
- **The tool**: a project with a `uv.lock` runs `uv sync --upgrade-package vuka --inexact`
  (`uv add` with a named version, so the lock follows; `uv` must be on `PATH`); else `uv` on
  `PATH` runs `uv pip install --python <env>/bin/python --upgrade …`; else the environment's
  `pip install --upgrade …`.
- **The source** is the one `pyproject.toml` declares: a PyPI requirement keeps its
  specifier (`vuka[testing]>=0.1`), a named version pins `vuka==X.Y.Z`; a git source
  (`vuka @ git+https://…@ref`, or a `[tool.uv.sources]` `git` entry) is reinstalled from its
  ref (`main` names main), since new commits on a branch keep the version string. A
  `main` with a PyPI dependency, or a path source, is refused.

It prints the environment, the source and the command, then the package's version before
and after (with the commit for a git source); `-n` stops after the command. A build from
source has no bundled binaries, and it says so: the SDK then runs the `vuka` and
`vuka-engine` on `PATH`.
`vuka version` shows the vuka the command compiles with, and the commands that compile
an app (build, run, test, vet, install, gen, eject, explain, routes, mv, graphql,
build-islands, lsp) warn once, on stderr, when it is older than the vuka the app's go.mod
requires ([The command's compiler](/project/versions#command-compiler)).

They also warn when the workspace points at a local copy of the compiler — a `go.work`
`use` of a vuka checkout, or a directory `replace` of `github.com/vuka-lang/vuka/v2` or
`github.com/vuka-lang/vuka/cmd/vuka/v2` in go.work or the app's go.mod — while the
command was built from the published module. Edits to that copy don't reach the command,
since the compiler is part of it:

```text
warning: this vuka command was built with the published github.com/vuka-lang/vuka/v2 v2.19.0, not the local copy this workspace points at; its edits aren't in this run: go run github.com/vuka-lang/vuka/cmd/vuka/v2 from here (or rebuild the command from the local source)
```

Run the command with `go run github.com/vuka-lang/vuka/cmd/vuka/v2` from inside the
workspace, which builds it from the local copy. A local copy of ui or web needs no
warning: it reaches the app through the app's own build.

## Releasing {#release}

For maintainers: `vuka release` releases vuka, ui, web, cmd/vuka and cmd/vukavet under one
version. A dry
run unless `-yes`. See [Releasing](/project/releasing).
