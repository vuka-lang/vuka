# Directory Structure

[[toc]]

## Introduction

A web project keeps its pages in a `pages/` tree, its logic in ordinary Go
or `.vuka` files, and one `main.vuka` that wires them together. This page
shows what each file of a new project is for, then how to test and build
it. To write an app a file at a time instead, see
[Your First Web App](/web/).

## Creating a Project

Create a web project and run it:

```sh
vuka new shop
cd shop
vuka run -watch .
```

## What's Where

Each file in a new project (`vuka new shop`, with its defaults) has one job:

- `main.vuka` constructs the app with `web.New(pages.Routes(), …)`, and
  `main_test.vuka` tests it with the same options. It imports no database
  driver and no migrations: `vuka.toml` links both.
- `vuka.toml`, next to `go.mod`, is the app's
  [configuration](/web/configuration): its first line names the schema an
  editor completes it from, and `[db]` names the database dialect and the
  migrations package.
- `pages/_layout.vuka.html` supplies the document and wraps every page.
- `pages/index.vuka.html` renders `/`; `pages/users/index.vuka.html`
  `/users`; `pages/login/` the sign-in page, its `guard.go` checking every
  request below it (a signed-in visitor is sent on, [guards](/web/folder-routes#guards)).
- `pages/route.go` is generated; edit source files, not this table.
- `layouts/` holds the shell around the pages, `components/` the shared
  pieces they use (buttons, fields, cards).
- `modules/users/` is the users' model, store and service: logic in `.vuka`
  files, with no markup.
- `migrations/` holds the database's migrations, which `[db]` links into
  `main`; `styles/app.css` the
  [Tailwind](/web/styling) stylesheet and its design tokens; `static/` the
  files an `app.Static` mount serves, linked with
  [`web.Asset`](/web/static-files).
- `.env` holds this machine's settings and secrets (not committed);
  `.env.example` lists every setting the app reads, with placeholders.

As the app grows it gains:

- `components/ui/`, the [UI components](/ui/vendored) `vuka ui add` writes,
  drawn over design tokens in the app's [Tailwind](/web/styling)
  stylesheet, and the `[ui]` table in `vuka.toml` recording where they
  are.

## The Shape of a Page

A page is a `<script lang="go">` holding the struct it renders, followed by
its markup. Exported fields are props, bound from matching path segments or
query parameters; unexported fields hold tracked server state, and fields of
provided types are dependencies. Browser state uses `ui.State[T]` and
assignments in `on…`. [Your First Web App](/web/) writes one, a layout and a
page with a parameter.

## Wiring the App {#wire-the-app}

`main.go` constructs the app from the generated routes, `web.New(pages.Routes(),
…)`, registers services with `app.Service(NewX)` and runs it; a new project's
`main.vuka` keeps that list in one `options()` its tests share. See
[Your First Web App](/web/#a-first-app) for the smallest `main.go`, and
[Parameters & Validation](/web/parameters) for form and service arguments.

## Testing and Building {#build-and-test}

Run the tests and build the binary:

```sh
vuka test ./...
vuka build
```

`vuka gen` writes the generated Go when you need an on-disk Go build.
[Deploy](/web/deployment) the resulting binary with production configuration.
