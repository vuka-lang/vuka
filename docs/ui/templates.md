# Templates

[[toc]]

## Introduction

A `.vuka.html` shape file holds its Go in a `<script lang="go">` element,
followed by the markup that Go renders. You write your components and pages
this way, so the data a view renders and the markup that renders it live in
one file.

The script has the package, imports, the struct the file renders, any helper
structs, decorated hooks and methods. Everything after `</script>` is markup, except the
component's `<style>` and `<script lang="ts">` blocks at the end. Logic
without a view belongs in `.go` or `.vuka` files.

Errors point to the shape file's own line, not the generated Go.

## Writing a Component {#a-component}

Save this as `components/sales.vuka.html`:

```html
<script lang="go">
package components

import "github.com/vuka-lang/ui/v2"

type Sales struct {
    Title string
    Week []int
    Children ui.Node
}

func (s Sales) Total() int {
    n := 0
    for _, amount := range s.Week { n += amount }
    return n
}
</script>

<section class="sales">
  <h2>{Title}</h2>
  for _, amount := range Week {
    <span class="day" class:big={amount > 10}>{amount}</span>
  }
  <p>Total: {Total()}</p>
  {Children}
</section>
```

The struct is the component and its fields are props. Use its tag from another
shape, or its generated node value from Go logic.

The same markup participates
in static rendering and live render-tree diffing.

### Scope and the Receiver {#scope-and-receiver}

Fields and methods are available by bare name: `{Title}`, `{Total()}`. A field
or method wins over a package name in a value expression; locals and loop
variables shadow fields. A tag such as `<Icon/>` resolves the package's
component type. The receiver named by the script's methods is available too,
so `{s.Title}` makes the choice explicit.

For a field whose name is also a type (`Glyph Glyph`), `{Glyph.Name}` and
`f(Glyph)` read the field, while `Glyph(x)`, `Glyph{Name: "x"}`, `[]Glyph`
and `new(Glyph)` name the type. [W0101](/errors/W0101) flags an ambiguous
bare name; use the receiver to disambiguate a value.

The generated receiver
is a pointer for a live shape, browser-state fields or pointer-receiver
methods, otherwise a value.

## The Struct in the File {#the-struct-in-the-file}

Exported fields are props, unexported fields are tracked server state or
provided dependencies, and ui.State[T] fields are browser state.

A shape is live if it embeds ui.Live, and only then. A decorated hook, or a
server method wired to an event, needs that: without it the shape gets
[E0169](/errors/E0169), which names the command that adds it. A command-only
event remains browser-side, and a page that isn't live calls a method named by a
[`Push`](/ui/js#push) or `Options` step over HTTP, as it posts a
[struct form](/ui/forms#http) to its `onSubmit`, so none of these need it. The
compiler supplies the appropriate rendering interface.

This counter is live, because it declares a mount hook and wires `Increment`
to a click:

```html
<script lang="go">
package components

import (
    "context"
    "github.com/vuka-lang/ui/v2"
)

type Counter struct {
    Start int
    n int
}

@ui.Mount
func (c *Counter) mount(ctx context.Context) error { c.n = c.Start; return nil }

func (c *Counter) Increment() { c.n++ }
</script>

<button onClick={Increment}>{n}</button>
```

No struct is [E0146](/errors/E0146), and a script without markup
[E0148](/errors/E0148).

A script can declare helper structs: a form DTO, a record type or other data
the file's struct uses. When a file declares several structs, its markup renders
the one named after the file (`orders.vuka.html` renders `Orders`,
`order-row.vuka.html` `OrderRow`, `[id].vuka.html` `Id`); none so named is
[E0147](/errors/E0147). A file declaring one struct renders it, whatever it is
called. Helpers and their methods aren't components, routes or live. Each
reusable rendering partial becomes its own shape file.

The struct's methods may also live in a `.vuka` file beside the shape: its
tracked fields read and write there as in the script. A method in a `.go`
file can't use them ([E0155](/errors/E0155)); see [where its methods
live](/ui/stateful#where-its-methods-live).

## Keeping the Script in a File Beside the Markup {#script-file}

A page that does real work has a long script, and the file reads as Go with
a template at the bottom. Its script can live in a file beside the
template, named as it is, and the template keeps its markup alone:

```text
pages/orders/index.vuka.html   ← the markup
pages/orders/index.go          ← package, type Orders, its hooks, methods and helpers
```

<!-- go:context
type Order struct{ ID int64 }

type Shop struct{}

func (*Shop) Orders(ctx context.Context) ([]Order, error) { return nil, nil }
func (*Shop) Cancel(ctx context.Context, id int64) error   { return nil }
-->

```go
// pages/orders/index.go
package orders

import (
	"context"

	"github.com/vuka-lang/ui/v2"
)

// Orders lists the visitor's orders.
type Orders struct {
	ui.Live
	orders []Order
	shop   *Shop
}

// Load reads the visitor's orders.
func (p *Orders) Load(ctx context.Context) error {
	var err error
	p.orders, err = p.shop.Orders(ctx)
	return err
}

// Cancel cancels an order.
func (p *Orders) Cancel(ctx context.Context, id int64) error {
	return p.shop.Cancel(ctx, id)
}
```

```html
<!-- pages/orders/index.vuka.html -->
import "example.com/shop/components"

<main>
  <button onClick={Load}>Show my orders</button>
  for _, o := range orders {
    <components.OrderRow order={o} onCancel={Cancel} />
  }
</main>
```

The markup sees the struct's fields and methods by their bare names, and the
script file's imports, as it sees an inline script's; the imports only the
markup uses go at the top of the template, before it. The file renders the
struct named after the template, else the script file's only struct, as an
inline script does ([E0147](/errors/E0147)). The two forms are the same
component: declaring the struct in both is [E0174](/errors/E0174).

The script file is `.go` or `.vuka`:

| | `index.go` | `index.vuka` |
|---|---|---|
| Is | plain Go: gopls, linters and `go vet` read it as it is | vuka source, compiled as the inline script is |
| Hooks and field attributes | none: Go has no decorators, so a struct with `@ui.Mount` or `@ui.Bind` takes a `.vuka` script file | the decorators, as in an inline script: `@ui.Mount`, `Q string @ui.Bind @ui.URL("q")` |
| Server state | plain fields: the component renders again after each of its events | [tracked](/ui/stateful#change-tracking), as an inline script's |
| vuka syntax (`?`, `match`, enums) | no | yes |

Move a script out once it is longer than the markup. In the editor, the
*Move the script to index.go* action (in the script; `index.vuka` when it
uses vuka syntax) writes the script file and leaves the template its markup
and the imports only the markup uses; *Move the script from index.go into
this file* moves it back.

## Laying Out the File {#the-file}

The `<script lang="go">` comes first: only blank lines and `<!-- comments -->`
may precede it, and a file has one ([E0157](/errors/E0157)). Its content is
unindented Go. The package clause matches the directory (external test
shapes may use the `orders_test` package). Single and grouped imports precede
the struct, hooks and ordinary methods.

The compiler reads the script as Go, so a `</script>` inside a string or a
comment doesn't end it; a script with no `</script>` is
[E0156](/errors/E0156). Any other `<script>` — `<script lang="ts">`,
`<script is:inline>`, a plain one — is markup.

The struct name need not match the filename. A routed page's filename supplies
its URL; it is not inferred from the struct name. Package-level declarations
in logic files are available in markup; keep the imports for a complete
example in its own script. A missing or mismatched package is
[E0142](/errors/E0142).

`vuka fmt` and editor format-on-save format the whole file: the Go as
gofmt does, the markup indented two spaces a level (a tag written across
lines one attribute a line), and the CSS of its `<style>`. See [formatting shape files](/tools/cli#fmt-shapes). Document an exported
component on its struct. One file renders one shape; there is no second
template body after a later function header.

### Converting a Header-Form File {#header-form}

Before 2.3, a shape wrote its Go bare above the markup, which started at the
first line beginning with `<`:

```html
<!-- card.vuka.html, before 2.3 -->
package components

type Card struct{ Title string }
<h2>{Title}</h2>
```

That form is deprecated and still compiles. `vukavet` and the
editor report it as [W0107](/errors/W0107), with a quick fix. Rewrite every
file under a directory, and format it, with:

```sh
vuka fmt -rewrite -w .
```

A package may mix both forms while you migrate. See
[converting shapes](/tools/cli#shape-script) for a rewrite that leaves the
formatting as it is.

## Writing Holes {#holes}

Holes accept Go expressions; their required type depends on their place:

| | |
|---|---|
| `<td>{o.Ref}</td>` | a child |
| `title={o.Ref}`, `title="{o.Ref}"` | an attribute's value |
| `href="/orders/{o.ID}"` | part of a value |
| `class:late={o.Late}` | a toggled class: a bool or a `ui.State[bool]` |
| `class="w-12" class={headCell}` | class attributes merge, in written order |
| `class={headCell} class:w-12`, `class:"w-12 text-sm"` | always-on classes added to the element's class (which it must have) |
| `class={design.TextareaClass, "resize-none"}` | a class list, merged — on component tags too |
| `<input {attrs...}>` | an attribute set |
| `onClick={c.Inc}`, `onClick={c.Add(2)}`, `onChange={c.Choose(this.value)}` | an event: a method value, or a call of an exported method, pushed when the event fires with the element's reads ([Events](/ui/events)); a `ctx` it names is the event's |
| `bind:value={Q}` | two-way: the field's value, and what is typed sets it — a field marked `@ui.Bind` on a live page (`@ui.Bind` on the field, its debounce and `validate:` rules), else an error |
| `style:--accent={Color}` | a CSS variable (any property) beside the element's `style`, sanitized as a `ui.Style` |
| `<div innerHTML={Body} />` | the element's content: a `ui.RawHTML`, written as is ([HTML as is](#raw-html)) |

<span v-pre>`{{`</span> is a literal brace and `{/* … */}` a comment.

### Rendering HTML as Is {#raw-html}

A hole's string is text: `<p>{Note}</p>` with `Note` set to `<b>hi</b>`
shows the tags, escaped. HTML meant as markup — a post's body from an
editor, a page rendered from Markdown — is a `ui.RawHTML`, and the type
is the contract: a hole, a prop or a slot holding a `ui.RawHTML` writes it
unescaped, wherever a hole goes, and nothing else does.

```html
<script lang="go">
package pages

import "github.com/vuka-lang/ui/v2"

type Article struct {
	Title string
	Body  ui.RawHTML
}
</script>

<article>
  <h1>{Title}</h1>
  <div class="prose" innerHTML={Body} />
</article>
```

`innerHTML={Body}` is the element's content, the same as
`<div class="prose">{Body}</div>`, and says so at the tag; it takes a
`ui.RawHTML` only ([E0133](/errors/E0133)) and no children beside it
([E0134](/errors/E0134)). In an attribute's value, `title={Body}`, a
`ui.RawHTML` is text, escaped like any other.

Where the HTML comes from decides how it becomes one:

- **Anything a user could have written** goes through `ui.Sanitize(s)`,
  which parses it, keeps formatting, headings, lists, quotes, code,
  tables, links and images, drops everything else and writes it again,
  well-formed. Links and images keep `href`, `src` and `alt`, on `http`,
  `https`, `mailto` or relative URLs; table cells keep `colspan` and
  `rowspan`; everything keeps `title`. `class`, `id`, `style` and every
  `on…` handler go, as do scripts, styles, frames, forms' controls, SVG
  and MathML. Sanitize once, where the value is set, and keep the field a
  `ui.RawHTML`.
- **HTML the app trusts as it is** — its own files, a renderer it runs
  over its own content — is converted, `ui.RawHTML(s)`. The conversion is
  the line a review greps for: each one says its string can't hold what a
  user typed.

`ui.SanitizeWith(s, p)` takes a `ui.Policy` — its elements, attributes and
URL schemes — for content that needs more, such as `class` for a code
block's language:

```html
<script lang="go">
package pages

import "github.com/vuka-lang/ui/v2"

var postPolicy = func() ui.Policy {
	p := ui.DefaultPolicy()
	p.Elements = append(p.Elements, "figure", "figcaption")
	p.ElementAttrs["code"] = []string{"class"}
	return p
}()

type Editor struct {
	ui.Live
	Preview ui.RawHTML
}

func (e *Editor) Write(html string) {
	e.Preview = ui.SanitizeWith(html, postPolicy)
}
</script>

<section>
  <textarea onInput={Write(this.value)}></textarea>
  <div class="prose" innerHTML={Preview} />
</section>
```

A policy adds to what is kept, never past what is unsafe: scripts, styles
and the elements whose content isn't markup go with their content, and
`on…` and `style` attributes go, whatever it names.

On a live page a `ui.RawHTML` is one value of the render tree, like a
string: when an event changes it, the patch carries its new markup and the
browser replaces that region, leaving its siblings as they were (long
markup changes by a token patch). The region is opaque: states, bindings
and the change tracking never reach inside it, and sanitized content
never carries the runtime's `data-vk-` attributes, which it drops with
every other `data-` one.

### Fallible and Optional Values {#calls-returning-an-error}

Wherever markup takes one value — a hole, an attribute, a component's
prop, a `for`'s range, an `if`'s or a `switch`'s condition — it takes a
fallible or optional value as the value it holds:

| In markup | Is | Without a value |
|---|---|---|
| a call returning `(T, error)` | its `T`: `ui.Must(call)` | the error fails the render |
| a `vuka.Result[T]` | its `T`: `ui.Must(r.Get())` | an `Err` fails the render |
| a `vuka.Option[T]` | its `T`: `o.Value()` | `None` is `T`'s zero value, never an error |

An `Option` is absence, not failure: `None` shows as nothing in text, is
`""` in a string prop and `false` in a condition, and an attribute follows
its own rule for an empty value.

```html
<td>{e.Name}</td>                      <!-- Some: the name; None: nothing -->
<components.Badge label={e.Status} />  <!-- None: "" -->
if e.Verified {                        <!-- None: false -->
  <i>verified</i>
}
```

```html
<ul class={Store.ListClass()}>
  for _, u := range Store.Users() {
    <li>{u.Name}</li>
  }
</ul>
<components.DataTable rows={orders.List(ctx)} />
```

When the error isn't nil the render fails as a `Load` or `Mount` error
does: the page answers with the status of a `*web.Error`, else 500; the
error goes to the log, and its text to the browser only in development;
nothing the render wrote is sent. On a live page's re-render the browser
gets the error message a failing event gets. Each call runs once each time
its place is evaluated, as written: two holes calling `Store.Users()` call
it twice.

A value keeps its type where it is used as it is, as in Go:

- a call passing its results on, `{fmt.Sprint(Store.Users())}`, and an
  argument whose parameter takes a `Result` or an `Option`,
  `{fmt.Sprint(r)}`;
- their own methods, `r.IsErr()`, `r.UnwrapOr(nil)`, `o.IsSome()`;
- a prop whose field is the same `Result` or `Option`, `any` or a type
  parameter;
- a statement binding both results, `users, err := Store.Users()`, or a
  name to a `Result` or `Option`, `r := orders.List(ctx)`: its reads are
  coerced where they are shown.

A statement binding one name to a `(T, error)` call unwraps it:
`users := Store.Users()` is a `[]User`, an error failing the render where
`users` is first shown. A call returning anything else where markup takes
one value — `(User, bool)`, three results, or only an `error` shown as a
value — is [E0160](/errors/E0160).

Reach for the explicit forms when the page shows the failure itself
instead of failing: `if r.IsErr() { … }` for a message in place,
`r.UnwrapOr(fallback)` for a default, and a `Result` prop for a component
that styles it. `ui.Must` written out is the coercion, so it is never
needed in markup. For an `Option`, the explicit reads tell absent from
empty: `o.UnwrapOr("anonymous")` for a placeholder, `if o.IsNone() { … }`
or a `match` for other markup, an `Option` prop for a component that
shows the difference.

> [!WARNING]
> A call in markup runs on every render, each re-render of a live page
> included: every event, every patch. A query belongs in `Load` or the
> page's `@ui.Mount`, run once into a field the markup reads.

### The Render's Context {#implicit-ctx}

A call in markup whose function takes a `context.Context` first gets the
render's `ctx` when it's written without one: the context markup already
has, as it has `user` and `perms`.

```html
<p>{len(GetCategories())} categories</p>     <!-- GetCategories(ctx) -->
for _, a := range Adverts(page) {             <!-- Adverts(ctx, page) -->
  <li>{a.Title}</li>
}
<p>{Format(user.Joined)}</p>                  <!-- as written: Format takes no context -->
```

It applies to the calls of holes, attributes, component props, blocks'
headers and statements — methods and functions, variadic and generic — and
only to a call that doesn't compile as written: one argument short, its
first parameter a `context.Context`. `GetCategories(ctx)` written out is
left as it is. Go code — a `.vuka` file, a template's header or
`<script lang="go">` — passes its contexts itself, and a method value that
isn't called, `for={GetCategories}`, is no call. Of overloads, the one the
call matches as written wins (`GetCategories()` over `GetCategories(ctx)`);
when none does and more than one matches with the ctx, the call is
ambiguous, [E0121](/errors/E0121). A call both ways fit is
[W0108](/errors/W0108): write `GetCategories(ctx)`, or
`GetCategories(/*vuka:noctx*/)` for the overload without, so that adding or
removing an overload can't change which one the page calls.

A page whose methods read the database takes the context in each, and
its markup doesn't write it:

<!-- vuka:context
type Category struct{ Name string }

type Advert struct{ Title string }
-->

::: code-group

```vuka-html [Vuka]
<script lang="go">
package pages

import "context"

type Index struct {
	Page int
}

func (p Index) Categories(ctx context.Context) ([]Category, error) { return nil, nil }

func (p Index) Adverts(ctx context.Context, page int) []Advert { return nil }
</script>

<section>
  <p>{len(Categories())} categories</p>
  <ul>
    for _, a := range Adverts(Page) {
      <li>{a.Title}</li>
    }
  </ul>
</section>
```

```go [Generated Go]
func (p Index) View() ui.Node {
	return ui.Ctx(func(ctx context.Context) ui.Node {
		var lis []ui.Node
		for _, a := range p.Adverts(ctx, p.Page) {
			lis = append(lis, ui.HTML(`<li>{a.Title}</li>`, a.Title))
		}
		return ui.HTML(`
<section {p.Fallthrough.All()...}>
  <p>{len(ui.Must(p.Categories(ctx)))} categories</p>
  <ul>{lis}</ul>
</section>`, p.Fallthrough.All(), len(ui.Must(p.Categories(ctx))), lis)
	})
}

// …
```

:::

Only the context is passed: a call still short of an argument is
[E0162](/errors/E0162). A service belongs to the page, taken by its
constructor and kept in a field the markup reads. The generated Go has the
real call, `p.Categories(ctx)`; hover in the editor says the page
supplies the ctx, and an inlay hint shows it.

### Reviewing Authority in Markup {#reviewing-authority}

The render's `ctx` carries the request: the signed-in user, what the
context processors read, the request's deadline, and through them the
data a call may read. A call in markup that takes it shows none of that in
the source — `{len(Salaries())}` reads like a call with no arguments — so a
review that searches the source for `ctx` misses it.

To review what a template's markup can reach, read the Go it compiles to,
which has every call as it runs, its ctx written out:

```sh
vuka explain views/payroll.vuka.html   # the calls given the ctx, then the file's Go
vuka gen                               # build/: the module with Go in place of Vuka
grep -rn '(ctx' build/views/
vuka eject views/                      # the Go beside the sources (x_html.go), to diff or commit
```

`vuka explain` on a `.vuka.html` file lists the calls of its markup given
the ctx before its Go:

```text
// payroll.vuka.html: the calls in its markup given the render's ctx (implicit ctx):
//	payroll.vuka.html:12:13	Salaries(ctx)

…
func (p Payroll) View() ui.Node {
	return ui.Ctx(func(ctx context.Context) ui.Node {
		… <p>{len(p.Salaries(ctx))} people</p> …
```

A component whose markup writes no `ctx` renders without one; when a call
in its markup needs one, the component is compiled to take the render's
context, its `View` wrapped in `ui.Ctx` as above. Nothing at its callers
changes, so the list `vuka explain` prints is where to see it: a component
with calls listed there renders with the request's context.

A module that wants every use of the context written in the source turns
implicit ctx off in its [`vuka.toml`](/reference/vuka-toml#compile), next to
`go.mod`:

```toml
[compile]
implicit_ctx = false   # markup passes no ctx: write it (default true)
```

A call one `context.Context` short is then [E0162](/errors/E0162), "write
ctx explicitly (implicit ctx is off in this module)", as any other short
call, and `{len(Salaries(ctx))}` says in the source what it passes. One
call can say it too, with the setting on: `Items(/*vuka:noctx*/)` takes no
implicit ctx.

What a call does with the ctx is the function's, implicit or not: one may
keep it past the response, in a goroutine or a cache, as it could with an
explicit `ctx`. What it returns renders like any expression — a hole, an
attribute, a component's or an island's props — escaped as always, and
visible to the browser where a hole is; return only what the page may
show. The ctx itself never reaches the page: it isn't a value markup can
render or an island prop can carry.

## Go Statements in Markup {#statements}

A Go statement at the start of a line, with markup for its body, controls what
renders. The following is a fragment inside a shape's markup root:

```html
<section>
  if len(orders) == 0 {
    <p>No orders yet.</p>
  } else {
    <ul>
      for _, order := range orders {
        <li key={order.ID}>{order.Ref}</li>
      }
    </ul>
  }
  n := len(orders)
  switch n {
  case 1:
    <p>one order</p>
  default:
    <p>{n} orders</p>
  }
</section>
```

The statements are `if`, `else if`, `else`, `for` (over a range or a
condition), `switch` with `case` and `default`, `x := expr` and `x = expr`. Text that starts with a
keyword is written as a string, `{"if you can"}`.

A loop item's `key` names the item's identity, so the engine can match
items across renders and move elements instead of rewriting them: a field
of the item (`key={order.ID}`), or the item itself (`key={item}`) when the
items are their own identity — a list of strings or numbers. An item keyed
by itself keys by its whole value, so prefer a field for records.

A `for` over a live page's [stream](/web/streams) ranges its `Rows()` and is
the only content of its element, each row one element with a `key`: the
browser holds the rows and the server sends only what changed since the last
reply.

They run in the markup's order, as Go's: a hole shows the value at its
place, not the value after the statements below it:

```html
<section>
  x := 1
  <p>{x}</p>   <!-- 1 -->
  x = 2
  <p>{x}</p>   <!-- 2 -->
</section>
```

### One Element: `vuka:if` {#vuka-if}

When an `if` holds one element and no `else`, the condition can sit on the
element instead:

```html
<button vuka:if={admin} onClick={Remove}>remove</button>
```

That is the block `if admin { <button onClick={Remove}>remove</button> }`,
and compiles to the same Go. Use the attribute for one element, and a block
for a chain (`else`), a loop, or several elements. `vuka:if` is the only
`vuka:` attribute: any other (`vuka:else`, `vuka:for`, `vuka:show`, …) is
[E0730](/errors/E0730), which names the spelling the language has for it.

### Bindings {#bindings}

A statement's names are visible as a Go statement's are: from the
statement to the end of the block it is in — an `if`, `for` or `switch`
body, or the whole markup — whatever elements come between:

```html
<div class="header">
  link := Link()
  if link.Problem == "" { <p>Choose a new password for {link.Email}</p> }
</div>
<div class="body">
  if link.Problem != "" { <div role="alert">{link.Problem}</div> }
</div>
```

A name used after the `if` or `for` body binding it is
[E0163](/errors/E0163). A part's bindings are their element's: a deferred
method's binding, whose element is its part, and a binding listed in
`<ui.Suspense for={…}>` (or bound to a deferred method inside a boundary)
can't be used after the element holding the statement.

A statement binding one name to a call of the app's code is lazy: the call
runs where the render first reads the name, once, and the result is reused.
A binding no rendered markup reads never runs — one used only in a branch
not taken, or not at all. Below, `GetCategories` runs once however many
times the markup reads it, and `GetStats` only when `ShowStats` is true:

<!-- vuka:context
type Category struct{ Name string }

type Stats struct{ Open int }
-->

::: code-group

```vuka-html [Vuka]
<script lang="go">
package pages

import "context"

type Index struct {
	ShowStats bool
}

func (p Index) GetCategories(ctx context.Context) ([]Category, error) { return nil, nil }

func (p Index) GetStats(ctx context.Context) Stats { return Stats{} }
</script>

<section>
  categories := GetCategories()
  stats := GetStats()
  <h3>{len(categories)} categories</h3>
  for _, c := range categories {
    <label>{c.Name}</label>
  }
  if ShowStats {
    <p>{stats.Open} open</p>
  }
</section>
```

```go [Generated Go]
func (p Index) View() ui.Node {
	return ui.Ctx(func(ctx context.Context) ui.Node {
		value := p.Fallthrough.All()
		categories := sync.OnceValue(func() []Category { return ui.Must(p.GetCategories(ctx)) })
		stats := sync.OnceValue(func() Stats { return p.GetStats(ctx) })
		var labels []ui.Node
		for _, c := range categories() {
			labels = append(labels, ui.HTML(`<label>{c.Name}</label>`, c.Name))
		}
		var p2 ui.Node
		if p.ShowStats {
			p2 = ui.HTML(`<p>{stats().Open} open</p>`, stats().Open)
		}
		return ui.HTML(`
<section {value...}>
  <h3>{len(categories())} categories</h3>
  {labels}
  {p2}
</section>`, value, len(categories()), labels, p2)
	})
}

// …
```

:::

The `(T, error)` unwrap applies at that first read, where the value would
have appeared. In the generated Go each binding is a `sync.OnceValue`, and
each read calls it: `categories()`. A binding the markup assigns again (`x = 2`), or
takes the address of, runs at its statement, as do a binding of several
names and one of standard-library calls only (`n := len(xs)`). A deferred
method's binding is its element's part: see
[Parts of a Page](/web/parts#bindings).

### Markup Funcs {#markup-funcs}

Markup a file renders in several places can be written once, as a func whose
body is markup. A template statement binds it, and its body takes the
file's whole template grammar: tags, holes, statements, components and
events. A call in a hole renders it:

<!-- vuka:context
type Order struct {
	ID     int
	Number string
	Total  string
}
-->

::: code-group

```vuka-html [Vuka]
<script lang="go">
package pages

import "github.com/vuka-lang/ui/v2"

type Review struct {
	ui.Live
	Submitted []Order
	Flagged   []Order
}

func (p *Review) Approve(id int) error { return nil }
</script>

row := func(o Order) {
  <li>
    <b>{o.Number}</b> {o.Total}
    <button onClick={Approve(o.ID)}>Approve</button>
  </li>
}

<section>
  <h2>Submitted</h2>
  <ul>
    for _, o := range Submitted { {row(o)} }
  </ul>
  <h2>Flagged</h2>
  <ul>
    for _, o := range Flagged { {row(o)} }
  </ul>
</section>
```

```go [Generated Go]
func (p *Review) Render() ui.Node {
	row := func(o Order) ui.Node {
		return ui.HTML(`
<li>
  <b>{o.Number}</b> {o.Total}
  <button onClick={ui.JS.Push(p.Approve, o.ID)}>Approve</button>
</li>`, o.Number, o.Total, ui.JS.Push(p.Approve, o.ID))
	}
	// …
}
```

:::

The binding is an ordinary Go value of type `func(o Order) ui.Node`.
Writing the result type, `func(o Order) ui.Node { … }`, means the same; a
func literal with any other result is Go, its body Go statements. A
statement binding a markup func may come before the file's first element,
as above.

The body is markup like the rest of the file's: it reads the shape's
fields, states and methods by their bare names, and its events are checked
and pushed as the main markup's are. A state it reads is read by the
markup, wherever the func is called: rendering one in a markup func's body
leaves it browser-local, as the main markup does. Each call renders the body again, so a
`key` in it keys the element each call renders, and a keyed live component
in it keeps its state across renders as it would written inline in a loop.

The binding follows Go's rules for names. It is declared before it is
used; binding the same name twice in one block is Go's error, as is a
binding nothing uses. A markup func calling itself is declared first with
`var`, inside the markup:

```html
<ul>
  var tree func(c Category) ui.Node
  tree = func(c Category) {
    <li>
      {c.Name}
      if len(c.Children) > 0 {
        <ul>
          for _, sub := range c.Children { {tree(sub)} }
        </ul>
      }
    </li>
  }
  for _, c := range Categories { {tree(c)} }
</ul>
```

A func literal takes markup for its body when a template statement binds
it, or when it is set on a component's prop of a func type returning
`ui.Node` ([Passing Values to a Slot](#scoped-slots)). The position
decides, never what the body holds: a literal set on a prop of any other
type, `validate={func(s string) { … }}`, and one in an event or a hole, is
Go, its body Go statements, as it always was. Markup in a func literal that
is Go is [E0197](/errors/E0197); its parameters are a Go parameter list,
each with its type ([E0198](/errors/E0198)). The body is the markup the
func renders, so a `return` in it, or a call standing alone on a line, is
[E0100](/errors/E0100). An event calling a markup func, `onClick={row(o)}`,
is [E0199](/errors/E0199): the call renders markup, and an event pushes
one of the shape's methods.

## Components and Slots {#components-and-slots}

### Using Component Tags

A capitalized tag names a component in the current package; a dotted tag,
`<components.Pill>` or `<ui.Card>`, names one from an import. Lowercase HTML,
SVG and MathML names remain elements, including custom-element names with a
hyphen. Component names and attributes are case-sensitive; an unknown tag is
[E0143](/errors/E0143), with the nearest matching name when possible.

A generic component infers its type arguments from its attributes, as Go
infers a call's. Given

```go
package components

import "github.com/vuka-lang/ui/v2"

type TableData[T any] struct {
    Rows  []T
    Count int
}

type DataTable[T any] struct {
    Data TableData[T]
    Row  func(T) ui.Node
}
```

`<components.DataTable data={orders()}>` with `orders()` returning a
`components.TableData[entities.Order]` is a `DataTable[entities.Order]`:
each attribute's value is matched against the type of the field it sets,
through slices, pointers, maps, funcs and other generic types, and untyped
constants take their default type (`a={x} b={1}` with `x` a `float64`
makes `float64`). Its scoped slots' values are the inferred types too, in
the editor as well.

The tag may write them, `<components.DataTable[entities.Order]>`, and what
it writes wins: an attribute that doesn't fit them is an error at the
attribute. A type parameter no attribute gives is
[E0181](/errors/E0181), naming the parameter, the prop that would give it
and the tag with its type arguments written. Close the tag as
`</components.DataTable>` or `</components.DataTable[entities.Order]>`.

### Setting Props

A struct component's attributes set exported fields. CamelCase mapping turns
`noPad` into NoPad and `onSelect` into OnSelect. A bare bool attribute is true;
quoted text is a string and `{expression}` is typed. Quoted text setting a
`ui.Node` field is that text.

HTML elements retain HTML names (`class`, `for`, `data-*`, `aria-*`). Unknown
component attributes are errors rather than arbitrary DOM attributes. Function props let a parent
supply a callback. A typed node helper in a logic file can still be called from
a hole; reusable application markup belongs in its own shape file.

Go visibility applies: an unexported component is local to its package; an
exported one can be used through an import. Keep stable `key` values on
repeated live component tags to preserve logical instances across reorderings.

### Filling Children and Slots {#slots}

A slot is a field a caller fills with markup. Content between a component's
tags fills its `Children ui.Node` field. A `<slot:actions>` directly inside
the tag fills its `Actions ui.Node` field. A slot anywhere else in the
caller's markup is an error.

In `components/admin.vuka.html`, declare both:

```html
<script lang="go">
package components

import "github.com/vuka-lang/ui/v2"

type Admin struct {
    Title string
    Actions ui.Node
    Children ui.Node
}
</script>

<div class="admin">
  <header><h1>{Title}</h1>{Actions}</header>
  <main>{Children}</main>
</div>
```

The caller, `pages/orders.vuka.html`, fills the slot and the children:

```html
<script lang="go">
package pages

import "example.com/app/components"

type Orders struct { Count int }
</script>

<components.Admin title="Orders">
  <slot:actions><button>New</button></slot:actions>
  <p>{Count} orders</p>
</components.Admin>
```

A slot the component doesn't have is an error naming the nearest slot it
does have: `<components.Admin> has no slot actoins; did you mean
<slot:actions>?`.

### Passing Values to a Slot {#scoped-slots}

A slot field of a func type returning `ui.Node` is a scoped slot: the
component calls it with values, and the caller's markup for it uses them.
This list renders each task through its caller's `Row`:

```html
<script lang="go">
package components

import "github.com/vuka-lang/ui/v2"

type List[T any] struct {
    Items []T
    Row func(T, int) ui.Node
}
</script>

<ul>
  for i, item := range Items {
    <li>{Row(item, i)}</li>
  }
</ul>
```

The caller names the values with `let`, in the order the function takes
them, and its markup reads them:

```html
<script lang="go">
package pages

import "example.com/app/components"

type Tasks struct { Open []components.Task }
</script>

<components.List items={Open}>
  <slot:row let={t, i}>
    <b>{i + 1}.</b> {t.Title}
  </slot:row>
</components.List>
```

The slot compiles to `func(t components.Task, i int) ui.Node`, its types
taken from the field: `List` infers `T` from `items`, or the tag gives it,
`<components.List[components.Task]>`. A `let` may name fewer values than the
function takes (`let={t}`), not more.

> [!NOTE]
> `let` goes only on a slot whose field is a func. On a `ui.Node` slot it is
> an error, as is a `let` naming more values than the function passes.

A [markup func](#markup-funcs) fills a scoped slot too: it is a value of
the field's func type, set as the prop. A func literal set on the prop
takes markup for its body, for a slot used once:

```html
cell := func(t components.Task, i int) { <b>{i + 1}.</b> {t.Title} }

<components.List items={Open} row={cell} />
<components.List items={Done} row={func(t components.Task, i int) { <s>{t.Title}</s> }} />
```

The literal is checked against the field's type as `let` is: a prop of
another func type takes a Go func, and markup in one set on it is
[E0197](/errors/E0197).

### Repeating a Slot {#repeated-slots}

A slot field that is a slice of structs takes one element per slot tag, in
the order the tags are written. Name the tag in the singular: each
`<slot:column>` adds a `Column` to `Columns`. The tag's attributes set the
struct's fields, and its content fills the struct's one func field returning
`ui.Node`, else its one `ui.Node` field.

The kit's `ui.Table` and `ui.DataTable` declare their columns this way:
`Columns []ui.Column[T]`, where a `ui.Column[T]` has a `Header ui.Node`, a
`Cell func(T) ui.Node` and the strings `Align`, `Class` and `Sort`. A table
writes each column as a slot, its row named by `let`:

```html
<script lang="go">
package pages

import (
    "example.com/app/models"
    "github.com/vuka-lang/ui/v2"
)

type Books struct { Shelf []models.Book }
</script>

<ui.Table rows={Shelf}>
  <slot:column header="Title" let={b}>
    <b>{b.Title}</b>
  </slot:column>
  <slot:column align="right" let={b}>
    <slot:header><abbr title="Pages">pp.</abbr></slot:header>
    {b.Pages}
  </slot:column>
</ui.Table>
```

A `<slot:header>` inside a `<slot:column>` fills that element's `Header`
with markup instead of text.

Your own component declares a repeated slot the same way. The element's
func field decides what `let` names: give it the row's index as well and a
column takes two values. The element is a plain struct, in a `.go` file
beside the component:

```go
// column.go
package components

import "github.com/vuka-lang/ui/v2"

// Column is one of a Grid's columns.
type Column[T any] struct {
	Header ui.Node
	Cell   func(T, int) ui.Node
	Align  string
}
```

```html
<script lang="go">
// grid.vuka.html
package components

import "github.com/vuka-lang/ui/v2"

// Grid lists rows in columns, with a menu per row.
type Grid[T any] struct {
	Rows    []T
	Columns []Column[T]
	Actions func(T) ui.Node
}
</script>

<table>
  <tr>
    for _, c := range Columns {
      <th>{c.Header}</th>
    }
  </tr>
  for i, r := range Rows {
    <tr>
      for _, c := range Columns {
        <td>{c.Cell(r, i)}</td>
      }
      <td>{Actions(r)}</td>
    </tr>
  }
</table>
```

```html
<components.Grid rows={orders.List(ctx)}>
  <slot:column header="#" let={o, n}>{n + 1}</slot:column>
  <slot:column header="Number" let={o}><b>{o.Number}</b></slot:column>
  <slot:actions let={o}>
    <button onClick={Cancel(o.ID)}>Cancel</button>
  </slot:actions>
</components.Grid>
```

`Grid`'s `T` is inferred from `rows` — with `orders.List` returning a
`vuka.Result[[]orders.Order]`, taken as its value ([Fallible and Optional Values](#calls-returning-an-error))
— so `o` is an `orders.Order` and `n` an `int` in every column. A `let` may
name fewer values than the element's func takes, as for any scoped slot. In
the editor, completion in a `<slot:column>` tag offers the element's fields
and `let`, and hover on a `let` value shows its inferred type.

### Giving a Slot Fallback Content {#fallback}

Inside a component's own markup, the slot's tag stands for the slot, and its
content is what renders when the caller leaves the slot out:

```html
<script lang="go">
package components

import "github.com/vuka-lang/ui/v2"

type Dialog struct {
    Title string
    Actions ui.Node
    Children ui.Node
}
</script>

<section>
  <h2>{Title}</h2>
  <slot:children><p>Nothing to show.</p></slot:children>
  <menu>
    <slot:actions><button>Close</button></slot:actions>
  </menu>
</section>
```

`<slot:actions />` with no content is `{Actions}`. A slot left out, or filled
with nothing but white space, shows the fallback.

### Checking Whether a Slot Is Filled {#has}

`ui.Has(Actions)` reports whether the caller filled a slot: false for a slot
left out and for one holding only white space. Use it to leave out the
markup around a slot:

```html
<section>
  {Children}
  if ui.Has(Footer) {
    <footer>{Footer}</footer>
  }
</section>
```

### Requiring a Slot {#required}

Tag a slot field `vuka:"required"` and every tag must fill it. A tag that
doesn't is [E0158](/errors/E0158):

```html
<script lang="go">
package components

import "github.com/vuka-lang/ui/v2"

type Card struct {
    Header   ui.Node `vuka:"required"`
    Children ui.Node `vuka:"required"`
    Footer   ui.Node
}
</script>

<article>
  <header>{Header}</header>
  {Children}
  <slot:footer />
</article>
```

The tag works on any prop; a required `Children` needs content between the
tags.

### Forwarding a Slot {#forwarding}

A component passes a slot it was given to another as an attribute, or as
that component's slot holding just the field:

```html
<components.Dialog title="Edit" actions={Actions} />

<components.Dialog title="Edit">
  <slot:actions>{Actions}</slot:actions>
</components.Dialog>
```

Both pass the same node: a slot holding one `ui.Node` adds no wrapper
around it.

### Where Slot Content Runs {#slot-scope}

Slot content belongs to the shape that writes it, though the component
renders it. Its holes read the writer's fields, its `onClick={Remove(t.ID)}`
calls the writer's method, and its browser state is the writer's: a live
page filling a live child's slot gets its own events and state back, and
renders again after its event, while the child keeps its own state.

### Island Tags

An imported frontend component is an island tag, with props read from its file:

```html
<script lang="go">
package pages

import Clock "../frontend/clock.tsx"

type WorldClock struct { Zone string }
</script>

<main><Clock zone={Zone} client:visible /></main>
```

See [Islands](/web/islands) for supported frameworks, prop inference,
optional values, fallback and hydration strategies.

## Scripts and Styles {#scripts-and-styles}

A `<script lang="ts">` after a template's markup is its component's
script, and a `<style scoped>` its CSS — one of each per shape. This chart
shape has both:

```html
<script lang="go">
package components

import "example.com/app/models"

type Chart struct {
    Title string
    Points []models.Point
}
</script>

<figure class="chart">
  <figcaption>{Title}</figcaption>
</figure>

<script lang="ts">
import { component } from 'vuka:component'

export default component<Chart>((el, props, ctx) => ({
  update(next) { el.dataset.n = String(next.Points.length) },
  destroy() {},
}))
</script>

<style scoped>
figcaption { font-weight: bold }
</style>
```

### The Component Script

The script runs once per instance, for a page or a component alike:
`el` is its root — the markup's element, or, when the markup starts with
a component's tag or a slot, a `<vk-c style="display:contents">` around
it — `props` the struct's data fields as JSON (`ui.Node`, func and
unexported fields are not sent), `update` runs when a re-render changes
them, `destroy` when the instance leaves the page. `ctx.live.reorder(ids)`
calls the Go method `Reorder`, `ctx.state("open")` is a `ui.State` field's
handle, `ctx.ref("box")` the element with `ref="box"`, `ctx.on(event, fn)`
hears the Go's `PushEvent`, and `ctx.navigate` / `ctx.patch` move the page.
`page<T>((el, live, ctx) => …)` is the same, with `ctx.live` second.

[Component Scripts](/ui/scripts) is the guide: when a script is the right
tool, the whole `ctx`, worked examples, npm packages and troubleshooting.

### Script Types

The types come from the Go struct: `component<Chart>` knows `props.Title`,
`ctx.live`'s methods (with their Go doc), `ctx.state`'s names, the refs of
the markup, the events the Go pushes and the app's routes. The `vuka`
command writes them to `.vuka/vuka-component.d.ts`, and `vuka lsp` gives
each script to a TypeScript language server with them — completion, hover,
definition (from `ctx.live.reorder` to the Go method) and errors in the
`.vuka.html`. In VS Code it needs nothing installed; other editors name a
server ([Editors](/tools/editors#scripts)). `vuka vet` checks the names a
script passes as strings ([W0308](/errors/W0308)).

### Bundling and Scoping

The `vuka` command bundles the script and scopes the style to
the template's own elements (`:global(…)` escapes). A style has no holes.

### Inline Scripts

`<script is:inline>` is written as it is, not bundled; its one hole is
`{json(x)}`, the value as script-safe JSON:

```html
<script is:inline>window.points = {json(Points)};</script>
```

## Building Shapes {#building}

`vuka run`, `vuka build` and `vuka test` compile `.vuka.html` through an
overlay without writing among your sources. `vuka gen` writes each shape's
generated Go (`x_html.go`) for ordinary Go builds.

A package may mix logic
`.go` and `.vuka` files with shape files in the same scope. Errors and editor
navigation map back to source. The generator also emits page routes, typed
links, scoped CSS and component-script types when the project uses them.

> [!WARNING]
> The emitted render methods and node-construction calls are compiler output.
> Keep the shape file as the rendering source instead of editing generated Go.

## Reading the Render Context {#render-context}

A template can read `ctx`, the `context.Context` of its current render,
without storing it on the page or passing it through every component. This
section shows its markup only to visitors who may view analytics:

```html
<script lang="go">
package dashboard

import "github.com/vuka-lang/web/v2/auth"

type Analytics struct{}
</script>

<section>
  me := auth.Current(ctx)
  if me != nil && me.Can("view_analytics") {
    <p>Analytics</p>
  }
</section>
```

This works throughout a shape's markup. Existing explicit context parameters
in Go methods keep their meaning. Context-sensitive markup runs at render
time with the HTTP request or live session's current context.
The context is not a component prop and is not sent to the browser.

### Keeping Rendering Cheap and Safe

Keep rendering free of writes and expensive database work: fetch data in
the mount hook, loaders or handlers. A [call in markup](#calls-returning-an-error)
runs on every render, each live re-render included. Context-sensitive live output is rendered
again even when its props and tracked fields have not changed. This avoids
reusing output after a context-dependent permission or locale changes;
it does not refresh an application's authentication store by itself.

> [!WARNING]
> Templates are trusted Go application code, not a sandbox for user-supplied
> markup. Never print tokens or other secret context values, put context in
> browser props, or share personalized output through a global cache.

Permission checks in a template control presentation only: guards and
handlers must authorize every protected action on the server. Live
applications must also refresh or invalidate identities using their auth
layer when permissions change. Preserve request cancellation and deadlines;
do not save the render context in globals or long-lived component fields.
