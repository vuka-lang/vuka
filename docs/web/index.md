# Your First Web App

[[toc]]

## Introduction

A page is a `.vuka.html` file under `pages/`: a Go struct and the markup
it renders. The folder tree supplies the URLs and layouts, and vuka writes
`pages/route.go`, which registers them. This page builds the smallest app
by hand, one file at a time; `vuka new` writes a fuller one
([Directory Structure](/web/getting-started)).

## The Smallest App {#a-first-app}

Create a module:

```sh
mkdir app && cd app
go mod init example.com/app
```

Save this as `pages/index.vuka.html`:

```html
<script lang="go">
package pages

type Index struct { Name string }
</script>

<main><h1>Hello, {Name}!</h1></main>
```

And this as `main.go`, which serves the routes vuka generates:

```go
// main.go
package main

import (
    "log"
    "example.com/app/pages"
    "github.com/vuka-lang/web/v2"
)

func main() {
    app := web.New(pages.Routes())
    if err := app.Run(""); err != nil { // :$PORT, else :8080
        log.Fatal(err)
    }
}
```

Add the web library, let `vuka mod tidy` settle the rest, and run it:

```sh
go get github.com/vuka-lang/web/v2
vuka mod tidy
vuka run -watch .
```

Open `http://localhost:8080/?name=Ada`: the page says "Hello, Ada!". The
exported field `Name` is a prop, bound from the query parameter of its name.
`-watch` rebuilds on every save.

The `pages` import is your app's package, not a library package: `vuka run`
and `vuka build` write `pages/route.go` before they compile, and `vuka gen`
writes it for a plain `go build`.

> [!WARNING]
> Do not edit `pages/route.go`.

## Adding a Layout

Save this as `pages/_layout.vuka.html`; it wraps every page below that
folder, so the page now comes in a full document:

```html
<script lang="go">
package pages

import "github.com/vuka-lang/ui/v2"

type Layout struct { Children ui.Node }
</script>

<html lang="en">
  <head><title>{ui.PageTitle(ctx)}</title></head>
  <body>{Children}</body>
</html>
```

`ui.PageTitle(ctx)` is the title of the page being shown, from its `Title`
method.

## A Page With a Parameter {#a-parameter}

A name in brackets is a path parameter. Save this as
`pages/posts/[id].vuka.html`:

```html
<script lang="go">
package posts

import "strconv"

type Post struct { ID int }

func (p *Post) Title() string { return "Post " + strconv.Itoa(p.ID) }
</script>

<main><h1>Post {ID}</h1></main>
```

`/posts/7` shows "Post 7", titled "Post 7" by the layout. The field `ID`
binds `[id]` and gives it its type, so `/posts/x` is not found. The folder
is a Go package of its own, `posts`. `vuka routes` prints what the tree
serves:

```text
METHOD  PATH         NAME   PAGE         FILE                          MIDDLEWARE  GUARDS  LAYOUTS
GET     /            index  pages.Index  pages/index.vuka.html:4                           pages.Layout
GET     /posts/{id}  posts  posts.Post   pages/posts/[id].vuka.html:6                      pages.Layout
```

[Folder Routes](/web/folder-routes) covers the tree in full: layouts that
load data, groups, guards, JSON endpoints and typed links.

## Registering Services {#services}

You register constructors with `app.Service(NewX)`. Hook and handler
parameters are filled by type: the context, a form struct, the request, the
signed-in user and services. See [Dependency Injection](/web/dependency-injection).

## Where to Go Next {#what-s-in-it}

- a page that answers clicks without a reload: [Live Pages](/web/live);
- a form checked as the visitor types: [Forms](/ui/forms);
- what each file of a `vuka new` project is for:
  [Directory Structure](/web/getting-started).

[Authentication](/web/auth), [Styles & Scripts](/web/assets),
[Static Files](/web/static-files), [UI Components](/ui/vendored),
[Islands](/web/islands), [Mail](/web/mail), [Crons](/web/crons),
[Testing Web Apps](/web/testing) and [Deployment](/web/deployment) all share
the same app and container.
