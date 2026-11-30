# Configuration

[[toc]]

## Introduction

Configuration comes from environment variables. The `.env` files are read
into the process environment when the program starts, before `main` runs,
so every option passed to `web.New`, constructor and `Start` method sees
their values through `os.Getenv` or `web.Env`.

You keep one machine's settings in `.env` files during development, and set
real environment variables in production.

With several apps or environments, a [config server](/web/config-server)
serves each app its values from one git repository or directory, and
updates running apps when they change.

## Reading Configuration at Startup

A constructor reads its settings, and `web.Require` names the variables the
app can't run without:


```go
func OpenDB() (*sql.DB, error) {        // a constructor: func(deps…) T or (T, error)
	return sql.Open("pgx", web.MustEnv[string]("DATABASE_URL"))
}

func main() {
	app := web.New(web.Require("DATABASE_URL", "SECRET_KEY"))
	app.Service(OpenDB)
	log.Fatal(app.Run(":" + web.Env("PORT", "8080")))
}
```

## Env Files and Precedence {#files-and-precedence}

Which files are read depends on `VUKA_ENV`, and the first file listed wins:

| `VUKA_ENV` | Files |
|---|---|
| `development`, `staging`, … | `.env.<env>.local`, `.env.local`, `.env.<env>`, `.env` |
| `test` (also when unset under `go test`) | `.env.test`, `.env` |
| unset | `.env.local`, `.env` |

The **real environment wins** over every file: a key is set only when the
process doesn't have it yet. `.env.local` files hold one machine's settings
and are skipped in tests, so test runs don't depend on the developer's box.

### Variables Files Can't Set

Keys starting with `VUKA_` (`VUKA_ENV`, `VUKA_DEV_DIR`, `VUKA_DEV_LIVE_KEY`)
come from the real environment only. An env file setting one is ignored,
with a line in the log: a `.env` left next to a deployed binary never
switches it into development. `web.IsDev()` says whether the process runs in
development.

### Where Files Are Found

Files are read from the working directory or, when it has none of them,
from the nearest parent up to the module root (the directory with `go.mod`),
so `go test ./pkg/...` finds the project's `.env`. Without a `go.mod` in the
working directory or above it (a deployed binary), only the working
directory is read. Missing files are fine.

With `VUKA_ENV=development` the app logs which files it read.

### Choosing the Files

These options change which files are read:

| Option | |
|---|---|
| `web.DotEnv(files…)` | replaces the list (first wins) |
| `web.NoDotEnv()` | reads none |
| `web.LoadEnv(files…)` | loads them now, before `web.New` — for options built from another list; New reading the same files afterwards changes nothing |
| `web.Require(keys…)` | fails Build when any is unset |

## When Files Are Read {#when}

The default files are read as the web package starts, before the packages
that import it and before `main`, so an option built from the environment
sees them:

```go
package main

import (
	"log"

	"github.com/vuka-lang/web/v2"
)

func main() {
	app := web.New(
		web.TrustedProxies(web.Env[[]string]("TRUSTED_PROXIES")...), // .env has already been read
	)
	log.Fatal(app.Run(""))
}
```

`web.DotEnv`, `web.NoDotEnv` and `web.LoadEnv` with another list take back
what that first reading set before reading their own files, so they read
exactly the files they name, as before. (Options built before `web.New`
saw the default files' values.) An app that still calls `web.LoadEnv()`
first is unaffected: the files are read once.

> [!WARNING]
> A package-level variable read from the environment
> (`var key = os.Getenv("SECRET_KEY")`) in a package that doesn't import
> web may be initialised before the files are read. Read the environment
> in a function: a constructor, `main`, or the code building an option.

## Env File Syntax {#syntax}

An env file holds one `KEY=value` per line:

```sh
# a comment
PORT=8080
export HOST=localhost              # export is allowed; " #" starts a comment
NAME=two words                     # unquoted values are trimmed
RAW='no $expansion, no \n escapes'  # single quotes (and `backticks`) are literal
KEY="-----BEGIN KEY-----
multi-line, with \n \t \" \\ and \$ escapes"
DATABASE_URL=postgres://${HOST}:5432/app
REPLICA_URL="${REPLICA_HOST:-$HOST}"   # :- gives a default for unset or empty
app.name=pets                      # keys: [A-Za-z_][A-Za-z0-9_.]*
```

`$VAR` and `${VAR}` expand in unquoted and double-quoted values: from the
real environment, then from the keys defined above (in this file or a
lower-precedence one). An undefined variable is empty.

A malformed line is a Build error with the file and line, and nothing of
that file is set.

## Reading Values {#reading}

`web.Env` converts a value to the type of its default, or to the type you
name:

<!-- go:fragment -->
```go
port := web.Env("PORT", 8080)                   // int; the default when unset or empty
debug := web.Env[bool]("DEBUG")                 // true/false, 1/0, yes/no, on/off
ttl := web.Env("CACHE_TTL", 5*time.Minute)      // time.Duration
hosts := web.Env[[]string]("ALLOWED_HOSTS")     // comma-separated (any slice of these)
db := web.Env[*url.URL]("DATABASE_URL")         // absolute URLs; also encoding.TextUnmarshaler types
key := web.MustEnv[string]("SECRET_KEY")        // panics when unset or invalid
```

| | |
|---|---|
| `web.Env[T](key, def…)` | the value as a `T`; the default when unset, empty or invalid |
| `web.MustEnv[T](key)` | the value; panics when unset or invalid |

`T` is a string, a number, a bool, a `time.Duration`, a `*url.URL`, an
`encoding.TextUnmarshaler`, or a slice of these. A value that doesn't
convert gives the default, and the next `app.Build()` (or `app.Start`, for
constructors) fails naming the variable.

## vuka.toml at Run Time {#vuka-toml}

The app reads its own tables of [`vuka.toml`](/reference/vuka-toml) through
the `config` package of web. `vuka build` embeds the module's `vuka.toml` in
the binary, so the binary runs with the settings it was built from; under
`vuka run` the module's file is read as it is. Each key resolves on its own
through six layers, the first that sets it winning:

| Layer | Where |
|---|---|
| env | the environment variable of the key: `db.port` is `DB_PORT` |
| env file | the [env files](#files-and-precedence), the ones a top-level `dotenv = [".env", "!secrets.env"]` names (`!`: must exist), and `.env.local` and `.env` beside the binary; never over the real environment |
| `--config` | the file `app --config ops.toml` or `VUKA_CONFIG=ops.toml` names |
| beside binary | `vuka.toml` in the binary's directory |
| embedded | the `vuka.toml` `vuka build` embedded |
| default | a declared default: a section's, `config.Declare`'s, `config.Get`'s argument |

A file overrides another key by key, so an override restates only what it
changes. `${VAR}` and `${VAR:-default}` in a string expand at run time in
every file, so secrets stay out of all of them; a variable that is unset,
with no default, leaves the key to the layers below.

```vuka
type PayConfig struct {
	Retries  int
	Timeout  time.Duration // "30s" in the file
	Currency string `toml:"currency"`
}

var Pay = config.Section("pay", PayConfig{Retries: 3, Timeout: 30 * time.Second})

func Charge(ctx context.Context) error {
	cfg := Pay.Get() // [pay] over its defaults; PAY_RETRIES overrides retries
	port := config.Get("db.port", 5432)
	_, _ = cfg, port
	return nil
}
```

A section is strict: a key of `[pay]` no field takes fails `app.Build()`
with its file and line and the nearest field's name. One table has one
section; declaring it twice panics. A field is named by its `toml` tag,
else its name in snake case; a nested struct is a sub-table, a
`map[string]V` field takes whatever keys the files give it.

`[fmt]`, `[compile]`, `[vet]`, `[ui]` and `[mounts]` are read by `vuka
build`, not the app: an override file setting one of their keys gets a
warning, since changing it changes nothing until the next build.

`app --config-dump` prints every key, its value (secrets masked), the
layer it came from and where — the variable, the file and line, or the
declaration — then exits without running `main`:

```text
# beside binary: /srv/shop/vuka.toml
# embedded: vuka.toml (embedded)
KEY           VALUE    LAYER          FROM
db.password   ******   embedded       vuka.toml (embedded):4
pay.retries   7        beside binary  /srv/shop/vuka.toml:2
pay.currency  "USD"    env            PAY_CURRENCY
pay.timeout   "30s"    default        [pay] at pay/config.go:9
```

The app takes `--config` and `--config-dump` out of `os.Args` before
`main` runs, so its own flags never see them.

## Required Variables

`web.Require` fails Build listing every missing variable, the files looked
for, and the keys of `.env.example` that are unset too:

```text
web: missing environment variables: SECRET_KEY (read .env; looked for .env.local, .env); also unset, listed in .env.example: SMTP_HOST
```

Errors and logs name variables and files, never values.

> [!WARNING]
> Keep `.env` and `.env*.local` out of git, and commit an `.env.example`
> with the keys and harmless values instead. In production, set real
> environment variables.
