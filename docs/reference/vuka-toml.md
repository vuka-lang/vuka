# vuka.toml

[[toc]]

## Introduction

`vuka.toml` holds a project's settings for the `vuka` command: how
`vuka fmt` lays files out, what the compiler and `vuka vet` check, which
database dialects and migrations are linked into the app, and where `vuka
ui` writes components. It sits next to `go.mod`. Every table and key is
optional; a project without the file gets the defaults below.

`vuka build` also embeds the file in the binary, which reads it at run
time with each key overridable by an environment variable or a file on the
server: see [Configuration](/web/configuration).

A project that uses every table:

```toml
#:schema https://vuka-lang.github.io/vuka.toml.schema.json

[fmt]
width = 100
tailwind = true

[compile]
implicit_ctx = false

[vet]
wrap_errors = true

[db]
dialects = ["postgres"]
migrations = "migrations"

[ui]
style = "default"
components = "components/ui"
package = "design"
css = "styles/app.css"
```

## The File {#file}

The file is tables of `key = value` lines and `#` comments. Booleans are
`true` or `false`, numbers are bare, strings are quoted, and a list is
quoted strings in brackets on one line: `["mysql", "postgres"]`.

It is strict: a table other than `[fmt]`, `[compile]`, `[vet]`, `[db]`,
`[ui]` and `[ui]`'s own (`[ui.sources]`, `[ui.upgrading]`,
`[ui.icons.<name>]`, `[ui.libraries.<name>]`), a key a table doesn't have,
a key outside a table and a value of the wrong kind are errors naming the
file and line, often with the nearest key:

```text
/home/ana/shop/vuka.toml:2: unknown key widht in [fmt] (did you mean width?); its keys are width, tailwind
```

A command reports a mistake in the tables it reads; `vuka vet` checks the
whole file at once ([E0611](/errors/E0611)).

`vuka fmt` and the compiler read the nearest `vuka.toml` between a file's
directory and the module's root, so a directory can carry its own; `vuka
ui` reads the one at the module's root. The editor reads the same files.

A `vuka.toml` with no `go.mod` in its directory or any above it is a host
project's: a Python app's, beside its script and `pages/`. There `vuka fmt`
and the editor read `[fmt]` as in a Go module, still strictly, and leave
the tables vuka doesn't declare to the app: its own tables, `[server]` and
a top-level `dotenv`, which the host engine resolves at run time as a Go
app's are ([Configuration](/web/configuration)). `[db]` is the Go build's,
and the engine refuses it in a host app.

## Editor Support {#schema}

`vuka config schema` prints the file's JSON schema, made from the same
declarations the commands read the file by: each table, and each key's
type, default and doc. The site serves it at
`https://vuka-lang.github.io/vuka.toml.schema.json`, and `vuka new` names
it on the file's first line:

```toml
#:schema https://vuka-lang.github.io/vuka.toml.schema.json
```

Editors with a TOML language server read that line: Even Better TOML in
VS Code, Zed and JetBrains complete tables and keys, show each key's doc on
hover and mark a misspelt key as it is typed. `vuka fix config-schema`
adds the line to an older project's `vuka.toml`.

## [fmt] {#fmt}

How [`vuka fmt`](/tools/cli#fmt) and the editor's format-on-save lay out
`.vuka.html` files.

| Key | Default | |
|---|---|---|
| `width` | `100` | the column a tag's attributes wrap at; 40 or more |
| `tailwind` | `false` | sort each static `class="…"` list in Tailwind's order |

Turning `tailwind` on reorders every class list the next time the module is
formatted: one large diff, best made on its own. See
[Formatting Shape Files](/tools/cli#fmt-shapes).

## [compile] {#compile}

What the compiler accepts. `vuka build`, `run`, `test`, `vet`, `gen`,
`explain` and the editor read it.

| Key | Default | |
|---|---|---|
| `implicit_ctx` | `true` | a call in markup one `context.Context` short gets the render's `ctx` |

With `implicit_ctx = false`, every `ctx` a template passes is written in its
source: `{len(Salaries())}` is [E0162](/errors/E0162), "write ctx
explicitly", and the markup reads as the Go it becomes:

<!-- vuka:context
type Salary struct{ Amount int }
-->

::: code-group

```vuka-html [Vuka]
<script lang="go">
package pages

import "context"

type Payroll struct{}

func (p Payroll) Salaries(ctx context.Context) ([]Salary, error) { return nil, nil }
</script>

<p>{len(Salaries(ctx))} people</p>
```

```go [Generated Go]
func (p Payroll) View() ui.Node {
	return ui.Ctx(func(ctx context.Context) ui.Node {
		return ui.HTML(`<p {p.Fallthrough.All()...}>{len(ui.Must(p.Salaries(ctx)))} people</p>`, p.Fallthrough.All(), len(ui.Must(p.Salaries(ctx))))
	})
}

// …
```

:::

Turn it off in a module whose reviews search the source for what reaches the
request's context. See [The Render's Context](/ui/templates#implicit-ctx) and
[Reviewing Authority in Markup](/ui/templates#reviewing-authority).

## [vet] {#vet}

Opt-in checks of [`vuka vet`](/tools/cli#build-run-test-vet-install).

| Key | Default | |
|---|---|---|
| `wrap_errors` | `false` | warn on a bare `?` passing on another package's error ([W0111](/errors/W0111)) |

With `wrap_errors = true`, a bare `?` on a call into another package,
`json.Unmarshal(body, &order)?`, is W0111. Context says what the function
was doing when it failed:

<!-- vuka:context
type Order struct{ ID int }
-->

::: code-group

```vuka [Vuka]
func decodeOrder(id int, body []byte) (Order, error) {
	var order Order
	json.Unmarshal(body, &order)?("decoding order %d", id)
	return order, nil
}
```

```go [Generated Go]
func decodeOrder(id int, body []byte) (Order, error) {
	var order Order
	if err := json.Unmarshal(body, &order); err != nil {
		return Order{}, fmt.Errorf("decoding order %d: %w", id, err)
	}
	return order, nil
}
```

:::

A `?` on a call into the same package passes the error on as it is. See
[Adding Context](/features/try#adding-context).

## [db] {#db}

The app's database: the [orm](/orm/databases) dialects it opens and its
migrations package. The link generator blank-imports both into every main
package, as it does the packages that declare routes, so neither is a
hand-kept import: forgetting a driver used to be a runtime "unknown
dialect", and forgetting the migrations import left them silently unrun.
`vuka new --db=…` writes the table.

| Key | Default | |
|---|---|---|
| `dialects` | | the dialects the app opens, each linked as `github.com/vuka-lang/orm/v2/<dialect>`: `mysql`, `postgres`, `sqlite` |
| `migrations` | `"migrations"` | the migrations package's directory, relative to the module root |

```toml
[db]
dialects   = ["mysql", "postgres"]
migrations = "migrations"
```

Every `modules/<name>/migrations` directory holding a package is linked
too, so a feature package can own its migrations and deleting the package
deletes their wiring with it.

A dialect the orm doesn't ship is [E0507](/errors/E0507) and a declared
migrations path that isn't a package is [E0508](/errors/E0508), both at
their line, failing the build; the default path is linked only when it is
there. `vuka vet` warns when a main still imports a dialect the table
doesn't list ([W0504](/errors/W0504)). Hand-written imports of the same
packages keep working, redundant; a `//vuka:nolink` main gets none of
them. An app without a `[db]` table links nothing this way.

## [ui] {#ui}

Where [`vuka ui`](/ui/vendored) writes the app's components. `vuka ui init`
writes the table; `vuka ui add` and `vuka ui diff` refuse to run without it
(`vuka ui add library/name` runs `vuka ui init` first).

| Key | Default | |
|---|---|---|
| `components` | (required) | the components' directory, relative to the module: `components/ui` |
| `package` | (required) | their Go package's name: `design`, so `<design.Button>` sits beside `<ui.Link>` |
| `css` | the app's stylesheet | the stylesheet holding the design tokens: `styles/app.css` |
| `style` | `"default"` | the registry's style the tokens and components come in |
| `icons` | the library's own | the set of icons a library's components are written with: a `[ui.icons.<name>]` table ([Icons](/ui/vendored#icons)) |
| `theme` | the style's own colours | the registry's theme whose colours the tokens have, written by `vuka ui theme` and `vuka ui init --theme` ([Themes](/ui/vendored#themes)) |
| `registry` | vuka's | another registry: an `https://` URL or a directory relative to the module, holding an `index.json` |

`vuka ui init --dir`, `--package` and `--css` choose the first three and
record them here; `--registry` on any `vuka ui` command overrides `registry`
for that run. See [The Registry](/ui/vendored#registry).

The editor reads the table too: completing a component tag offers the
components' package by its `package` name and imports it under that name
([Writing Component Tags](/tools/editors#component-tags)).

## [ui.sources] {#ui-sources}

Where each directory of the components directory came from, written by
`vuka ui add library/name`: the directory's name, and the library and the
version of its module it was read at. `vuka ui diff` compares each with
that version, and `vuka ui upgrade` merges from it.

```toml
[ui.sources]
button = "shadcn-templ@v2.0.0-beta.16"
dialog = "shadcn-templ@v2.0.0-beta.16"
```

`[ui.upgrading]`, written by `vuka ui upgrade`, names the directories it
left with conflicts and the version each is being taken to; the next
`vuka ui upgrade` records that version in `[ui.sources]` once the conflict
markers are gone. See [Upgrading a Library](/ui/vendored#upgrade).

## [ui.icons.&lt;name&gt;] {#ui-icons}

A set of the app's icons, which `[ui] icons = "<name>"` makes a library's
components drawn with: `package` is the import path of the app's icon
package (relative to the module, or a full path), and each other key a
role and the exported function of that package drawing it. The functions
take the library's icon props (`...icon.Props`). See
[Icons](/ui/vendored#icons).

```toml
[ui]
icons = "app"

[ui.icons.app]
package = "components/icons"
close = "Close"
check = "Check"
chevron-down = "ChevronDown"
```

## [ui.libraries.&lt;name&gt;] {#ui-libraries}

A templ component library `vuka ui add <name>/<component>` reads, or a
change to one vuka knows (`shadcn-templ`): where its parts are in its Go
module. See [Other Libraries](/ui/vendored#other-libraries).

| Key | Default | |
|---|---|---|
| `module` | (required, or `dir`) | the library's Go module: `github.com/acme/templ-ui` |
| `version` | (required with `module`) | the version `vuka ui add` reads: `v1.4.0` |
| `dir` | | a directory holding the module's source in place of `module` and `version`, relative to the app's module |
| `components` | `"components"` | the module's directory holding a package per component |
| `scripts` | | directories of `components` holding scripts the components share, bundled before theirs: `["shared"]` |
| `theme` | | a stylesheet whose `:root`, `.dark` and `@theme inline` tokens the app gets the ones it lacks of |
| `css` | | stylesheets the components' classes need, copied beside the app's and imported: `["assets/css/animations.css"]` |
| `style` | | a stylesheet styling the components' own classes; the app gets the rules for the classes its components use |
| `icons` | `"icon"` for shadcn-templ | the directory of `components` holding the library's icons (`var X = Icon("x")`), which `[ui] icons` maps to the app's |
