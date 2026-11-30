# LLMs & AI Assistants

[[toc]]

## Introduction

Vuka is newer than what most language models were trained on, so an
assistant writing Vuka code guesses unless it reads these docs. The site
publishes them in forms a model reads well, and the `vuka` command answers
the questions an assistant would otherwise guess at.

## The Docs as Text {#files}

| URL | What it holds |
|---|---|
| [`/llms.txt`](https://vuka-lang.github.io/llms.txt) | An index: every page in the sidebar's order, a line on each, its Markdown URL |
| [`/llms-full.txt`](https://vuka-lang.github.io/llms-full.txt) | Every page in one file, for tools that take a whole corpus |
| `/<page>.md` | Any page as Markdown: [`/web/graphql.md`](https://vuka-lang.github.io/web/graphql.md) next to [`/web/graphql`](/web/graphql) |

They are built with the site, so they match the docs you read here. The
Markdown is the page's source with the site's markup taken out: samples
that differ between `.vuka` and plain Go keep both, and links are absolute.

Give an assistant `llms.txt` and let it open the pages a task needs; give it
`llms-full.txt` when it can hold the whole thing and you would rather it
didn't fetch.

## Pointing an Assistant at Them {#setup}

Put the index in the instructions your assistant reads for the project:
`CLAUDE.md` for Claude Code, `AGENTS.md` for tools that read that, or your
editor's rules file. A starting point:

```markdown
This app is written in Vuka (https://vuka-lang.github.io): .vuka files and
.vuka.html templates transpile to plain Go.

- Docs index: https://vuka-lang.github.io/llms.txt — read the page for the
  feature before writing code that uses it (forms, GraphQL, live pages,
  folder routes, the ORM).
- Build and check with `vuka build ./...` and `vuka vet ./...`, never plain
  `go build`: the go command doesn't read .vuka files.
- For an error code (E0150, W0801), run `vuka explain <code>`.
- Don't edit generated Go; change the .vuka or .vuka.html source.
- Settings go in vuka.toml; main imports no orm driver and no migrations
  package, since vuka.toml's [db] links them.
```

An assistant that can fetch URLs opens the pages itself. One that can't
works from what you paste: a page's `.md` URL gives the text without the
site around it.

## Writing Current Vuka {#current-vuka}

What a model trained on older Vuka gets wrong, each with the form to write
now.

**One element under a condition** takes `vuka:if`, the only `vuka:`
attribute ([Templates](/ui/templates#vuka-if)):

```html
<a vuka:if={Post > 1} href={route("posts.post", Post-1)}>Previous post</a>
```

It is the block `if Post > 1 { <a …>…</a> }` and compiles to the same Go.
A chain, a loop or several elements stay blocks. Every other `vuka:`
attribute is [E0730](/errors/E0730); write instead:

| Not | Write |
|---|---|
| `vuka:else`, `vuka:else-if` | `if … { } else { }` |
| `vuka:for` | `for _, x := range xs { <li key={x.ID}>…</li> }` |
| `vuka:click` | `onClick={Remove}` |
| `vuka:show` | `ui.JS.Show` from an event, or `vuka:if` |
| `vuka:model` | `bind:value={p.Field}` |
| `vuka:text` | a hole, `{name}` |
| `vuka:class` | `class={ui.Class{…}}` |

**Configuration** is `vuka.toml` next to `go.mod`
([Configuration](/web/configuration)). Its first line is
`#:schema https://vuka-lang.github.io/vuka.toml.schema.json`; `[db]` names
the dialects and the migrations package, and vuka links both into `main`:

```toml
#:schema https://vuka-lang.github.io/vuka.toml.schema.json

[db]
dialects = ["postgres"]
migrations = "migrations"
```

So `main` has no `_ "github.com/vuka-lang/orm/v2/postgres"` and no
`_ "<module>/migrations"`; `vuka vet` warns on a dialect import `[db]`
doesn't list ([W0504](/errors/W0504)). The module's file takes only the
tables vuka declares; any other key is [E0611](/errors/E0611).

`vuka build` embeds the file. At run time each key resolves through six
layers, highest first: the environment variable (`pay.retries` is
`PAY_RETRIES`), env files, the `--config` file, `vuka.toml` beside the
binary, the embedded file, then the default in code. Code reads keys from
`github.com/vuka-lang/web/v2/config`:

```vuka
retries := config.Get("pay.retries", 3)
```

```vuka
var Settings = config.Section("pay", Config{Retries: 3}) // [pay] over the defaults; Settings.Get()
```

An app's own table such as `[pay]` lives in the file beside the binary or
the `--config` file. The app claims `--config`, `--config=file` and
`--config-dump` before `main`; `app --config-dump` prints each key's value
and layer.

**Commands:**

| Command | |
|---|---|
| `vuka gen -clean [dir \| dir/...]` | remove the generated Go that `gen -inplace` wrote, a deleted source's twin included |
| `vuka gen -inplace [dir \| dir/...]` | write generated Go beside the sources; refuses to overwrite a file without a `// Code generated … DO NOT EDIT.` line |
| `vuka upgrade -self main` | install main's command, built against vuka's main |
| `vuka upgrade [version \| main]` | move the app's go.mod to a set, run the fixes, vet and test |
| `vuka fix config-schema` | add the `#:schema` line to an older `vuka.toml` |

## The Command Is the Reference {#cli}

What the docs describe, the `vuka` command checks. An assistant gets
further running it than reasoning about code it can't build:

| Command | What it tells an assistant |
|---|---|
| `vuka build ./...` | whether the app compiles, with each error at its source line and, where the cause is certain, the fix |
| `vuka vet ./...` | every error and warning, the ones a build stops before |
| `vuka explain E0201` | an error code's page, offline |
| `vuka explain file.vuka` | the Go a `.vuka` file becomes |
| `vuka routes` | every route: method, path, name, page, file and line, guards, layouts |
| `vuka mv -n pages/a pages/b` | what moving a page folder renames and rewrites, before `vuka mv` does it |
| `vuka graphql schema` | the GraphQL schema the app serves |
| `vuka doctor` | whether Go, Node and the app's setup are what Vuka needs |

Diagnostics name the source position in your `.vuka` and `.vuka.html`
files, never a line of generated Go, so an assistant fixes the file you
wrote.

## Keeping It Current {#current}

The files follow the docs on the site, which follow the latest release. An
app on an older version has its own docs in the module cache: the `docs`
folder of the `github.com/vuka-lang/vuka` version its `go.mod` requires.
