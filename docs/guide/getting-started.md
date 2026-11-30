# Installation

[[toc]]

## Introduction

This page gets the `vuka` command onto your machine and runs a first
program. All it needs is [Go](https://go.dev/dl/) 1.25 or newer; what a web
app with a frontend or Tailwind adds is under
[Requirements and Toolchains](#requirements).

> [!TIP]
> To try Vuka before installing anything, open the
> [playground](/playground): it shows the Go a `.vuka` or `.vuka.html`
> file becomes as you type, with the errors `vuka build` would report.

## Installing Vuka

Install the command with your own Go toolchain, then check it:

```sh
go install github.com/vuka-lang/vuka/cmd/vuka/v2@latest
vuka version
```

`vuka version` prints the Go that built vuka and the Go that builds the app.

## Creating a First Project

A Vuka project is an ordinary Go module, so the toolchain, dependencies
and editor setup you use for Go keep working. Create one:

```sh
mkdir hello && cd hello
go mod init hello
```

Save this as `main.vuka`:

```vuka
package main

import (
	"errors"
	"fmt"
	"os"
)

func greeting(name string) Result[string] {
	if name == "" {
		return Err(errors.New("who should I greet?"))
	}
	return Ok("Hello, " + name + "!")
}

func main() {
	name := "Vuka"
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	match greeting(name) {
	case Ok(text):
		fmt.Println(text)
	case Err(e):
		fmt.Println("error:", e)
	}
}
```

Then add the Vuka runtime (the small package holding `Result` and `Option`)
and run it:

```sh
vuka mod tidy
vuka run .         # Hello, Vuka!
vuka run . Ada     # Hello, Ada!
vuka run . ""      # error: who should I greet?
```

The program uses [Result & Option](/features/result-option) and
[match](/features/match), two of the additions Vuka makes to Go.

### Starting a Web App

For a web app — pages, sign-in, a database with migrations, tests — let
`vuka new` write one that runs, then open `http://localhost:8080`:

```sh
vuka new shop
cd shop
vuka run -watch .
```

Its pages are styled with Tailwind, whose CLI vuka runs; install it first
([Tailwind CLI](#tailwind)). [Your First Web App](/web/) builds one by hand,
a file at a time.

## Everyday Commands

These are the commands you use most; each mirrors a go command:

| | |
|---|---|
| `vuka run .` | run, like `go run` |
| `vuka build` | build, like `go build`, and refresh [`build/`](/guide/how-it-works#the-build-module) |
| `vuka test ./...` | test, like `go test` |
| `vuka mod tidy` | `go mod tidy` that sees `.vuka` files and the Go vuka generates — use it, never plain `go mod tidy` |
| `vuka explain main.vuka` | show what each line becomes in Go |

`.vuka` and `.go` files live side by side in the same packages and call each
other — see [Source Files](/guide/two-ways). Dependencies are Go's: `go get` a
module and import it from any `.vuka` file. See [Using Go Code](/guide/using-go).
Every command and flag is on [the `vuka` command](/tools/cli).

## Setting Up Your Editor

Install the VS Code extension from [`editors/vscode`](https://github.com/vuka-lang/vuka/tree/main/editors/vscode)
and [gopls](https://go.dev/gopls). See [Editors](/tools/editors).

## Where to Go Next {#next}

- **The language:** [Result & Option](/features/result-option), [the `?`
  operator](/features/try) — with context, `?("loading user %d", id)`, and in
  `main` and tests — [`match`](/features/match), including
  [matching errors](/features/match#matching-errors) from a `(T, error)`
  call, and [enums](/features/enums), with
  [methods on variants](/features/enums#methods-on-variants) and
  [errors with a cause](/features/enums#errors-with-a-cause).
- **Web apps:** [Your First Web App](/web/), [Templates](/ui/templates) and
  [the render's context](/ui/templates#implicit-ctx) in markup calls,
  [Static Files](/web/static-files) linked with `web.Asset`, and
  [UI components](/ui/vendored) `vuka ui add` writes into the app.
- **Tools:** [the `vuka` command](/tools/cli), [Editors](/tools/editors),
  the project's [`vuka.toml`](/reference/vuka-toml), and the
  [diagnostic codes](/errors/).

## Requirements and Toolchains {#requirements}

The rest of this page is reference: what an app needs beyond Go, and how
vuka matches the Go that builds your app.

### Node.js and npm {#node}

An app with a [frontend](/web/frontend) or framework [islands](/web/islands)
(Vue, React, Svelte) also needs [Node.js](https://nodejs.org/) 20 or newer
and npm 11 or newer (Node.js 24 and newer ship it; on Node.js 20 or 22,
`npm install -g npm@11`).

> [!NOTE]
> npm 10 fails installing a new app's frontend packages from scratch. The
> `package-lock.json` that `vuka new` writes lets npm 10 install them with
> `npm ci`, and vuka warns; adding packages (`vuka add island --react`)
> needs npm 11, and vuka stops with [E0610](/errors/E0610) until it's there.
> `vuka doctor` shows the npm it finds.

### Tailwind CLI {#tailwind}

An app with pages is styled with [Tailwind](/web/styling), whose CLI vuka
runs: `brew install tailwindcss` on macOS; elsewhere `npm i -D
@tailwindcss/cli` in the app, or the standalone binary for your system from
[Tailwind's releases](https://github.com/tailwindlabs/tailwindcss/releases)
(`tailwindcss-linux-x64`, `tailwindcss-windows-x64.exe`) on your PATH, under
that name or as `tailwindcss`.

### Matching the Go Toolchain {#toolchain}

Installing with your own toolchain matters: Vuka parses Go with the standard
library of the Go that built it, so it understands the same Go you write.
It also reads what the go command compiles of your imports, which only a Go
at least as new as the one building your app can read. When an app's go.mod
asks for a newer Go (its `go` or `toolchain` line), vuka says so and stops;
reinstall it with that Go, here go1.27.2:

```sh
GOTOOLCHAIN=go1.27.2 go install github.com/vuka-lang/vuka/cmd/vuka/v2@latest
```

In PowerShell:

```powershell
$env:GOTOOLCHAIN="go1.27.2"; go install github.com/vuka-lang/vuka/cmd/vuka/v2@latest
```

Install `github.com/vuka-lang/vuka/cmd/vukavet/v2` the same way if you use it.

### On Windows

Vuka runs in PowerShell or the Command Prompt, with Go and, for a frontend,
Node.js installed for Windows. A few things work differently there:

- `vuka run -watch` looks for changed files every 200ms; Windows' file
  events aren't used yet.
- The running app is asked to stop with a Ctrl+Break event, which a Go
  program receives as `os.Interrupt`: handle `os.Interrupt` to shut down
  gracefully. It gets two seconds before it is stopped.
