# Configuration

[[toc]]

## Introduction

An app's settings live in `vuka.toml`, next to `go.mod`, and in
environment variables. `vuka build` embeds the file in the binary, so the
binary runs with the settings it was built from; on a server, a file
beside the binary or an environment variable changes one key without a
rebuild.

## A First vuka.toml {#a-first-file}

`vuka new` writes this one for an app on PostgreSQL:

```toml
#:schema https://vuka-lang.github.io/vuka.toml.schema.json

[db]
dialects = ["postgres"]
migrations = "migrations"
```

`[db]` names the database the app opens and its migrations package. vuka
links both into `main`, so `main` imports neither a driver nor the
migrations ([`[db]`](/reference/vuka-toml#db)).

The first line names the file's schema. An editor with a TOML language
server (Even Better TOML in VS Code, Zed, JetBrains) reads it: it completes
tables and keys, shows each key's doc on hover and marks a misspelt key as
you type. `vuka vet` checks the whole file ([E0611](/errors/E0611)). An
older project adds the line as [Editor Support](/reference/vuka-toml#schema)
says.

## Where a Value Comes From {#layers}

Each key resolves on its own through six layers, the first that sets it
winning:

| Layer | Where |
|---|---|
| env | the key's environment variable: `pay.retries` is `PAY_RETRIES` |
| env file | the [env files](#files-and-precedence), never over the real environment |
| `--config` | the file `app --config ops.toml` (or `VUKA_CONFIG`) names |
| beside binary | `vuka.toml` in the binary's directory |
| embedded | the `vuka.toml` `vuka build` embedded; under `vuka run`, the module's file |
| default | a default declared in code: a section's, or `config.Get`'s argument |

A file overrides another key by key, so an override restates only what it
changes. With this file beside the binary:

```toml
# /srv/shop/vuka.toml
[pay]
retries = 7
```

`./shop` runs with seven retries, and `PAY_RETRIES=9 ./shop` with nine:
the environment wins over every file.

## Reading a Value {#get}

`config.Get` reads one key, by its dotted name, as the type of its
default:

```vuka
retries := config.Get("pay.retries", 3) // [pay] retries, or PAY_RETRIES; 3 when nothing sets it
```

`config` is `github.com/vuka-lang/web/v2/config`. A value that doesn't
convert gives the default and is reported with where it was set (the
variable, or the file and line), never the value.

## A Typed Table {#section}

`config.Section` decodes a whole table into a struct, over its defaults.
Declare it once, at package level:

```vuka
package pay

import (
	"time"

	"github.com/vuka-lang/web/v2/config"
)

type Config struct {
	Retries  int
	Timeout  time.Duration // "30s" in the file
	Currency string
}

var Settings = config.Section("pay", Config{Retries: 3, Timeout: 30 * time.Second, Currency: "USD"})
```

`pay.Settings.Get()` is the `[pay]` table, and `PAY_CURRENCY=EUR`
overrides one field. A key of `[pay]` no field takes, or a value that
doesn't convert, fails the app's `Build` with the file and line:

```text
ops.toml:2: unknown key retrys in [pay]: did you mean retries? its keys are retries, timeout, currency (declared by Section at pay/config.go:15)
```

The module's `vuka.toml` holds the tables vuka reads ([Every Key](#keys));
an app's own table, like `[pay]`, goes in the file beside the binary or the
`--config` file, and its keys in the environment.

## Seeing the Effective Config {#dump}

`--config-dump` prints every key, its value, the layer it came from and
where, then exits without running `main`:

```sh
PAY_CURRENCY=EUR ./shop --config-dump
```

```text
# beside binary: /srv/shop/vuka.toml
# embedded: vuka.toml (embedded)
KEY            VALUE         LAYER          FROM
db.dialects    ["postgres"]  embedded       vuka.toml (embedded):4
db.migrations  "migrations"  embedded       vuka.toml (embedded):5
pay.currency   "EUR"         env            PAY_CURRENCY
pay.retries    7             beside binary  /srv/shop/vuka.toml:2
pay.timeout    "30s"         default        [pay] at pay/config.go:15
```

Secrets (a key with `password`, `secret`, `token` or the like in its name)
are masked.

## Environment Variables and .env Files {#env}

Settings that aren't keys of a table — a database URL, an API key — are
plain environment variables, read with `web.Env`. During development,
`.env` files hold them; in production, set real variables:

```go
func OpenDB() (*sql.DB, error) {        // a constructor: func(deps…) T or (T, error)
	return sql.Open("pgx", web.MustEnv[string]("DATABASE_URL"))
}

func main() {
	app := web.New(web.Require("DATABASE_URL", "SECRET_KEY"))
	app.Service(OpenDB)
	if err := app.Run(":" + web.Env("PORT", "8080")); err != nil {
		log.Fatal(err)
	}
}
```

`web.Require` names the variables the app can't run without. Which files
are read, their syntax and every reader are in the
[reference](#files-and-precedence) below. With several apps or
environments, a [config server](/web/config-server) serves each app its
values from one git repository or directory.

## Reference

### Every Key {#keys}

[vuka.toml](/reference/vuka-toml) lists every table vuka declares, each key
with its default. The schema the editor reads,
[`vuka.toml.schema.json`](https://vuka-lang.github.io/vuka.toml.schema.json),
is made from the same declarations; `vuka config schema` prints it.

### Build-Time and Run-Time Tables {#build-time}

| Read by | Tables | Changed by |
|---|---|---|
| `vuka build` | `[fmt]`, `[compile]`, `[vet]`, `[db]`, `[ui]` | editing the module's `vuka.toml` and building again |
| the running app | an app's own tables (`config.Section`), keys `config.Get` reads, `dotenv` | any of the six layers, without a rebuild |

An override file (`--config`, or the one beside the binary) setting a key
of `[fmt]`, `[compile]`, `[vet]` or `[ui]` gets a warning naming its file
and line, and the dump marks the row "no effect at run time": changing it
changes nothing until the next build.

### The --config Flags {#flags}

The app takes `--config file`, `--config=file` and `--config-dump` (with
one dash or two) out of `os.Args` before `main` runs, so its own flag
parsing never sees them; an app that defined a `--config` flag of its own
no longer receives it. `VUKA_CONFIG=file` names the file as `--config`
does. A file `--config` names must exist.

### ${VAR} in Values {#expansion}

A string in any of the files can name environment variables, expanded at
run time, so secrets stay out of every file:

```toml
[pay]
endpoint = "${PAY_URL:-https://pay.example.com}"
key      = "${PAY_KEY}"
```

| Written | Becomes |
|---|---|
| `${VAR}` | the variable's value; when it is unset, the key is left to the layers below |
| `${VAR:-default}` | the variable's value, or `default` when it is unset or empty |
| `$$` | a dollar sign |

The env files are read before the expansion, so a `.env` value expands
too. A top-level `dotenv = [".env", "!secrets.env"]` in an override file
names more env files (`!`: the file must exist).

### Env Files and Precedence {#files-and-precedence}

Which files are read depends on `VUKA_ENV`, and the first file listed wins:

| `VUKA_ENV` | Files |
|---|---|
| `development`, `staging`, … | `.env.<env>.local`, `.env.local`, `.env.<env>`, `.env` |
| `test` (also when unset under `go test`) | `.env.test`, `.env` |
| unset | `.env.local`, `.env` |

The **real environment wins** over every file: a key is set only when the
process doesn't have it yet. `.env.local` files hold one machine's settings
and are skipped in tests, so test runs don't depend on the developer's box.

Keys starting with `VUKA_` (`VUKA_ENV`, `VUKA_DEV_DIR`, `VUKA_DEV_LIVE_KEY`)
come from the real environment only. An env file setting one is ignored,
with a line in the log: a `.env` left next to a deployed binary never
switches it into development. `web.IsDev()` says whether the process runs in
development.

Files are read from the working directory or, when it has none of them,
from the nearest parent up to the module root (the directory with `go.mod`),
so `go test ./pkg/...` finds the project's `.env`. Without a `go.mod` in the
working directory or above it (a deployed binary), only the working
directory is read, and `.env.local` and `.env` beside the binary. Missing
files are fine. With `VUKA_ENV=development` the app logs which files it
read.

These options change which files are read:

| Option | |
|---|---|
| `web.DotEnv(files…)` | replaces the list (first wins) |
| `web.NoDotEnv()` | reads none |
| `web.LoadEnv(files…)` | loads them now, before `web.New` — for options built from another list; New reading the same files afterwards changes nothing |
| `web.Require(keys…)` | fails Build when any is unset |

### When Files Are Read {#when}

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

### Env File Syntax {#syntax}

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

### Reading Environment Values {#reading}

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
constructors) fails naming the variable. `config.Get` converts to the same
types.

### Required Variables {#required}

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

### Section Fields {#section-fields}

A field is named by its `toml` tag, else its name in snake case
(`MaxRetries` is `max_retries`); a nested struct is a sub-table, and a
`map[string]V` field takes whatever keys the files give it. A
`time.Duration` reads `"30s"`. One table has one section: declaring it
twice panics, as does declaring a table `vuka build` reads.
