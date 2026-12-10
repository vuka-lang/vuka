# Embedding in a Go App

Your app already exists — its own router, its own middleware, its own auth —
and you want a folder of `.vuka.html` live pages inside it. The
`github.com/vuka-lang/vuka/embed/v2` module serves them from in-process: the
host engine linked as a library, the markup compiled at startup with the
compiler as a library, and a page written as a plain Go struct. No vuka
project layout, no vuka CLI at build or run time, no Node, no child process
— one Go binary.

```sh
go get github.com/vuka-lang/vuka/embed/v2
```

The package's name is `vuka` (its import path is unchanged), so a file that
also embeds files with `//go:embed` imports the standard library's `embed`
beside it with no alias. Code written before v2.29.0 imported it as `embed`:
see [Upgrading](#upgrading).

<!-- go:context
import "github.com/vuka-lang/vuka/embed/v2"

var db *sql.DB

type frameworkSession struct{}

func (frameworkSession) ID(ctx context.Context) string             { return "" }
func (frameworkSession) Token(ctx context.Context) string          { return "" }
func (frameworkSession) Values(ctx context.Context) map[string]any { return nil }
func (frameworkSession) Put(ctx context.Context, set map[string]any, del []string) error {
	return nil
}

var mux = http.NewServeMux()

type Users struct{}

func (u *Users) Exists(ctx context.Context, email string) bool { return false }

type Files struct{}

func (f *Files) Put(ctx context.Context, name, contentType string, r io.Reader) error { return nil }

var app *vuka.App

// stand-ins for a domain package's: modules/users' Index and Edit,
// and the trees its Go embeds
type Index struct{ vuka.Component }

type Edit struct{ vuka.Component }

var sharedPages, usersPages, employersPages fs.FS

type OrderStore struct{}

var orderStore = &OrderStore{}

type Orders struct {
	vuka.Component
	ID vuka.URL[int]
}

type appUser struct {
	ID, Name string
	Perms    []string
}

type myauthPkg struct{}

func (myauthPkg) UserOf(r *http.Request) *appUser { return nil }

var myauth myauthPkg

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
-->

## Your router owns every route

`embed` registers nothing on its own. `app.Page` hands back an ordinary
`http.Handler`, so any router that mounts one works — `net/http`'s mux, a
Laravel-style Go framework's `Handle(pattern, http.Handler)`, chi, gorilla:

<!-- go:fragment -->
```go
app, err := vuka.New(
    vuka.Dir("pages"),            // the markup tree (vuka.Pages takes any fs.FS, a go:embed one too)
    vuka.Provide(orderStore),     // the app's own services, injected into pages
    vuka.Dev(),                   // development: in-process markup reloads, located errors
)

mux.Handle("/counter", app.Page(&Counter{}))
mux.Handle("GET /orders/{id}", app.Page(&Orders{}, vuka.Route("/orders/{id}")))
mux.Handle("/_vuka/", app.Runtime())   // once: the live socket, the runtime's scripts, uploads
```

A page with path parameters declares them with `vuka.Route` — that is the
page's parameter declaration, not a mount; nothing serves unless your
router registers the handler. The default route is `/` plus the type's
name, lowercased. `app.Runtime()` is the one hidden mount, at the same
prefix as the pages (`http.StripPrefix` for a sub-path works for both —
links, redirects and the socket follow the prefix per request).

`vuka.RouteName("orders.show")` names a page's route, so a page links to it
by name in markup, `<a href={route("orders.show", o.ID)}>`. The name and the
arguments are checked when the engine builds (`app.Ready`): a name no page
has is an error naming the closest one. Without `RouteName` the engine names
a route by its path, `/orders/{order}/edit` being `orders.edit`.
`vuka.RouteNameFunc` takes a function the engine calls once, at its build,
for a router that names a route after registering it.

`vuka.ExternalRoutes(fn)` adds the program's other named routes as link
targets (`route("login")`): `fn` returns their names and `{param}` paths when
the engine builds, and the engine serves nothing at them. A name or path a
page has is left out. The Laravel package supplies them from the framework's
route table.

The engine builds lazily, on the first request a handler serves; call
`app.Ready(ctx)` at boot to fail fast on a page that doesn't compile, and
`app.Close(ctx)` at shutdown so live pages close and unmount.

## A page is a struct

A page is a struct embedding `vuka.Component` (`vuka.Component`, its former name,
is an alias of it). Exported fields are state, exported methods are events;
the markup is found by the type's name (`Orders` ↔ `orders.vuka.html`, `RoomsView` ↔
`rooms/view.vuka.html`; `vuka.File("rooms/view")` pins one).

```go
type Counter struct {
    vuka.Component            // helpers: Flash, Subscribe, PushPatch, PushNavigate, PushEvent, ID, User
    Count int
    Step  vuka.URL[int]  // bound from {step} in the route, else ?step=
}

func (c *Counter) Mount(ctx context.Context) error { return nil }       // optional
func (c *Counter) Add(ctx context.Context, n int) error {               // an event
    c.Count += n
    return nil
}
```

```html
<main>
  <p class="count">{Count}</p>
  <button onClick={Add(Step)}>+{Step}</button>
</main>
```

- **Markers mirror the Python SDK**: `vuka.URL[T]` (URL-bound; `url:"name"`
  renames), `vuka.Bind[T]` (written by `bind:value` inputs;
  `debounce:"300ms"`), `vuka.Stream[T]` (append-only rows: `Insert`,
  `Prepend`, `Delete`, `Reset`; `key:"id"`, `limit:"200"`). A `vuka:"-"` field
  is skipped. `vuka.State[T]` is browser state, as in full vuka and the Python
  SDK: see [Browser state](#browser-state). A page keeps its state in
  its exported fields; a live component also has fields of its own, see [Live
  components](#live-components).
- **Dependencies by shape**: a field or method parameter whose type is a
  non-marker **pointer or interface** is a dependency — injected before
  every call, never state. Everything else (strings, numbers, bools,
  slices, maps, plain structs, `any`) is state. A dependency resolves from
  `vuka.Provide(valueOrConstructor)`, or per call through an
  `vuka.Resolve` adapter backed by a host framework's own service
  container; one that nothing resolves is an error naming the type and the
  fix (at the build without a resolver, at the call with one). A
  `vuka:"-"` field is skipped entirely.
- **Lifecycle by convention**: `Mount`, `Update` (a URL patch of the same
  route), `Info(ctx, msg vuka.Message)` (a broadcast on a subscribed
  topic), `OnChange`, `Unmount`.
- **Deferred parts**: a slow part of a page loads after the first paint, as
  a full app's `@ui.Defer` does. Tag the part's fields `defer:"stats"` and
  give the page a `LoadStats(ctx, deps…) error` method (`Load` plus the
  group's name, first letter raised) that sets them; the loader is no event,
  the browser can't call it. The markup shows the part in
  `<ui.Await key="stats">`: the page paints at once with its
  `<slot:pending>` in place, the live page runs the loader once it has
  joined, and the part's content replaces the fallback; a loader that
  returns an error shows its message in `<slot:error let={err}>`. Several
  fields share a group and load together; groups load concurrently.
  `defer:"stats,visible"` waits until the fallback is near the viewport. A
  `<ui.Suspense for={Total, Names}>` boundary names the fields instead of the
  group. The loader runs on the page's state as it was when the load started
  and keeps only the group's fields; the part it loaded stays through later
  events, over the socket or as HTTP events. See below.
- **Typed markup**: see [Typed markup](#typed-markup) below.
- **Validation**: returning `vuka.Invalid{...}` from an event refuses a
  form's submit with per-field errors; any other error fails the call and
  the page keeps its state. Reflection runs once, at the build; the
  compiler checks the markup's reads against the struct's fields (a typo is
  a located `file:line` error with the field that exists) and the events it
  sends against the methods.

### Typed markup

Markup reads Go names, as a full vuka shape does, and every name it reads
has the Go type its struct gives it: a field, a nested field, a list's or
map's element, a loop's item and index, a statement's name (`x := First()`)
and a computed method's result. The compiler checks each member against
its type and writes the path the engine reads, a field's JSON name:

```go
type Figure struct {
    Label string `json:"label"`
    Value string `json:"value"`
}

type Overview struct {
    vuka.Component
    Tiles []Figure
}
```

```html
for _, t := range Tiles {
  <p>{t.Label}: {t.Value}</p>
}
```

`t.label`, the JSON spelling, is an error that suggests `t.Label`, and so is
a typo, `t.lable`: `App.Ready`, `vuka:check` and the editor report it at its
`file:line`, the editor with a quick fix. A field that doesn't reach the
state (unexported, or `json:"-"`) is an error too, and so is a member of a
string or a number. An `any` value, a map's keys and a type with its own
JSON form (`time.Time`, a `json.Marshaler`) are read as written, unchecked.
`vuka fix embed-names` rewrites markup written with JSON spellings to the Go
names.

A page's `Subscribe` topics are the program's to authorise: `vuka.Subscriptions(s)`
takes a value with `Subscribe(ctx, session, topic) error` (an error refuses
the subscription and fails the call that asked, leaving the page's other
subscriptions as they were) and `Unsubscribe(session, topic)` (the page moved
to other topics, or is gone). It lets a program put a broadcast source behind
the topics (a framework's channels) that listens only while a page needs it.
The source hands what it receives to `App.Publish`; `vuka.Event(name, data)`
as the data names the event, which the page's `Info` reads as `msg.Event`.

The engine gives every page loops and conditionals, streams, bound inputs,
layouts (`layouts/app.vuka.html` wraps pages; `layouts/head.vuka.html` is every
page's `<head>`), components (`components/`), error pages
(`errors/404.vuka.html`, `errors/default.vuka.html`), deferred parts, the
26 components of the ui kit it carries, guards and broadcast/subscribe. It
does not yet give an embedded page everything a full vuka page has, and the
list of what is missing is [Known gaps](#known-gaps-v2-29-0-in-progress):
browser state and signals, `show`, event modifiers, slots, forms, uploads
and more are on it, each marked until it lands.

## Browser state

A `vuka.State[T]` field is browser state, as full vuka's `ui.State[T]`: a
value that only matters in the browser, like an open panel or a selected tab,
changed with no round trip. The markup reads it as a plain variable and
writes it by assignment in an `on…` attribute; the page's methods read the
value the browser holds and write it back. The zero value is the initial
value, or the `default` tag's.

```go
type Tabs struct {
    vuka.Component
    open  vuka.State[bool]
    tab   vuka.State[string]
    count vuka.State[int]
    Saved string
}

func (p *Tabs) Save() error {
    p.Saved = p.tab.Get()   // the value the browser holds, as of the click
    p.open.Set(false)       // the browser takes it with the reply
    return nil
}
```

```html
<section>
  <button onClick={open = !open}>Toggle</button>
  <button onClick={tab = "details"; open = true}>Details</button>
  <button onClick={count++}>Count: {count}</button>
  <button onClick={open = false; Save()}>Save</button>
  <div hidden={!open} class:selected={tab == "details"}>Details</div>
</section>
```

The server renders the initial value, so the page is right before any script
runs. A write in the browser sends nothing; the dirty values ride the next
event, so `Save` above reads what the visitor did, however many clicks ago.
What a method writes with `Set` reaches the browser with the reply, whatever
the browser wrote since. A browser state is the visitor's: never trust its
value for authorization.

A field may be exported or not (exported ones of a component are
[props](#components)); the tags are:

| Tag | |
|---|---|
| `default:"…"` | the initial value, as JSON |
| `keep:"theme"` | keeps it in the browser's `localStorage` (`vuka:theme`): the stored value wins over the rendered one, every write is stored; each key names one field |
| `shared:"true"` | sends its writes to the page's other tabs, which apply them as their own |
| `scope:"page"` | one value every component of the page shares by the field's name; the browser's alone, which a method can't read |
| `notify:"OnTab"` | calls the method `OnTab(ctx?, deps…, v T)` with each value the browser writes; `debounce:"300ms"` or `throttle:"1s"` pace it. A write the server makes calls nothing |

A `vuka.Derived[T]` with `from:"Count * Price"` is a value the browser
computes from the struct's states (`!`, `-`, `&&`, `||`, comparisons, `+`,
`-`, `*`, `len`) and keeps; the server renders it from their initial values.
It is read like a state and never written, and derived values may read
other derived ones; a cycle is a build error.

`class:name={…}`, `hidden={…}` and any attribute or text reading a state
follow it in the browser. `show={open}` hides an element while the value
doesn't hold, and `transition={ui.Fade(150 * time.Millisecond)}` animates
it (`Fade`, `Scale`, `Slide`, `Animate`, with constant durations). The
components of the same names as full vuka's work: `<ui.Show when={open}>`,
`<ui.Lazy when={open} seen each>` (its `<slot:loading>`; `lazy` or `lazy="each"` on
a component tag that takes `show` does the same for its content), `<ui.Teleport
to="#modals">`, `<ui.Temporary of={Rows}>` (content the browser keeps and
the server forgets, sent again when the value changes) and `<ui.ShowOnce
id="token" key={token}>`.

Event modifiers run in the browser before the handler:
`onInput.debounce.300ms={Search(this.value)}`,
`onKeydown.ctrl.enter.prevent={Send()}`, `onClick.stop`, `.once`, `.throttle`
and `.optimistic`, which makes the state writes before a push predictions of
it: when the push's reply is an error, the browser puts them back
(`onClick.optimistic={liked = !liked; Like()}`).

### Passing state to a child

An exported `vuka.State[T]` field of a component is a state prop: the
parent passes its own state, and the child's field is that state, not a
copy of its value. The dialog's button and the page's button write one
value; a live component's method that sets it sets the page's; and a state
the page only hands on, and events set, needs no read of its own:

```go
type Modal struct {
    vuka.Component
    Show vuka.State[bool]
}

type Shipments struct {
    vuka.Component
    open     vuka.State[bool]
    Archived int
}

func (p *Shipments) Archive() error { p.Archived++; p.open.Set(false); return nil }
```

```html
<button onClick={open = true}>Archive…</button>
<components.Modal show={open}>
  <p>Archive every shipped order?</p>
  <button onClick={Archive()}>Archive</button>
</components.Modal>
```

```html
<div class="modal" show={Show}>
  {children}
  <button onClick={Show = false}>Close</button>
</div>
```

A stateless component takes the state in its template (`Show` is read in
bindings and `show=`, written in `on…` attributes); a live component takes
it in its struct and reads it with `Get` and writes it with `Set`, as the
page does. A state is passed whole, or as an expression of states
(`show={open && size > 1}`), which the child reads and never writes; an
island takes one as a prop (a state, two-way, or an expression of states,
read only).

A browser state is read in text and attributes, never in an `if`, a loop or
a component's argument (the server renders those and never sees it: a method
reads it with `Get`).

### Component scripts

A stateless component may carry the `<script lang="ts">` of
[component scripts](../ui/scripts.md) below its markup, and watch its
states in the browser:

```html
<div class="modal" show={Show}>{children}</div>

<script lang="ts">
import { component, state } from 'vuka:component'

export default component((el) => {
  state('show').watch((shown) => { if (shown) el.querySelector('button')?.focus() })
})
</script>
```

`state('show')` is the `Show` state the caller passed, read, written and
watched in the browser: a write that shows the modal reaches the script and
sends nothing. The markup starts with the one element the script's `el`
is. Build the scripts with `vuka islands -templates templates` (the
directory of your templates; repeatable) into the directory you give
`vuka.Islands`; a component without a script builds nothing. A state only a
script reacts to needs no `notify`: the script is the browser's own handler,
and nothing reaches the server.

## Deferred parts

A dashboard whose totals take a slow query shouldn't hold the whole first
render. Mark the fields the query fills, and write its loader:

```go
type Dashboard struct {
    vuka.Component
    Name   string
    Orders int      `defer:"stats"`
    Latest []string `defer:"stats"`
}

func (d *Dashboard) LoadStats(ctx context.Context, db *sql.DB) error {
    return db.QueryRowContext(ctx, `SELECT count(*) FROM orders`).Scan(&d.Orders)
}
```

```html
<main>
  <h1>{Name}</h1>
  <ui.Await key="stats">
    <slot:pending><p>Loading…</p></slot:pending>
    <slot:error let={err}><p role="alert">{err}</p></slot:error>
    <p>{Orders} orders</p>
    for _, o := range Latest { <li>{o}</li> }
  </ui.Await>
</main>
```

The GET renders the page with the fallback in place of the part, so
`Mount` and the rest of the page answer at once; the part's fields stay at
their zero values until its load finishes. Once the page's live socket (or
event stream, with HTTP events) has joined, each group's `Load…` runs on its
own goroutine and the part replaces its fallback. It is the same await the
full apps use, with the same `wait`, `delay` and `minShow` timings on a
`<ui.Suspense>`, and `defer:"stats,visible"` loads a group when its fallback
scrolls near the viewport. A loader returning an error shows it in the
`slot:error` part and leaves the rest of the page working; a panic in one is
the same error. The loader gets the call's dependencies and the context the
page's socket captured at its upgrade, so the program's ctx-based services
work in it; `Page.User()` is the signed-in user the upgrade carried. A deferred
field read outside an await shows its zero value on the first paint, so keep
the reads inside it. A page with no `defer` tag is unchanged.

## Components

A file under `components/` is a component, which pages and other components
place as a tag: `components/page-header.vuka.html` is `<components.PageHeader/>`,
or `<PageHeader/>` from another file of the directory. One with no Go struct
takes as props the names its markup reads. Give it a struct and its props are
the struct's exported fields, with their Go types:

```go
type PageHeader struct {
    vuka.Component
    Title  string
    NoBack bool
    Links  []Link
}

type Link struct{ Href, Label string }

func headerApp() (*vuka.App, error) {
    return vuka.New(vuka.Dir("pages"), vuka.Components(&PageHeader{}))
}
```

```html
<header>
  <h1>{Title}</h1>
  if !NoBack { <a href="/">Back</a> }
  for _, l := range Links { <a href={l.Href}>{l.Label}</a> }
</header>
```

```html
<components.PageHeader title="Dashboard" noBack links={links}/>
```

A struct beside its markup needs no list. `components/page-header.go`, in the
same directory, declaring `PageHeader` (which embeds `vuka.Component`) is that
component's struct, and `vuka generate imports` (run for you by `vuka build`,
`run`, `test` and `vet`, and `laravel dev`, from the build's overlay) registers
it: a `vuka_pages_gen.go` beside the struct, linked by a blank import in the
package that calls `New`. [Found structs](#structs-found-beside-their-markup)
says how, and what is an error. `vuka.Components` stays as the override, for
structs kept elsewhere, and a listed struct wins.

A tag names a prop in any case (`noBack` is `NoBack`), a prop it leaves out is
its type's zero value, and the compiler checks the tag against the struct:
`noBack="yes"` on a bool, a string for an int, a misspelt prop (it says which
field you meant), or a template that reads a name the struct doesn't declare
is an error with its `file:line`. The markup's location decides what a
struct is — a file at the top of the tree makes it a page, one under
`components/` a component — and one that pairs with both is an error naming
both files. `vuka.Components` is `vukalaravel.Config.Components` in the
framework package. It takes the components of the root pages tree; a
domain tree's components take the structs found beside their markup.

### Passing attributes on to a component

What a tag writes that no prop takes goes on to the component's **forward
element**: its markup's one top-level element, or the element marked with a
bare `forward`. It is the same fallthrough a full vuka component has, and
writes the same bytes:

```html
<!-- components/card.vuka.html -->
<div class="rounded-xl border bg-card shadow-xs">{children}</div>
```

```html
<components.Card class="border-red-200 mt-4" id="billing" aria-label="Billing">…</components.Card>
```

renders `<div id="billing" aria-label="Billing" class="rounded-xl border
bg-card shadow-xs border-red-200 mt-4">`:

- **`class`** is merged with the element's own by `ui.MergeClasses`: the
  caller's utilities replace the component's of the same group (`bg-muted`
  replaces `bg-card`).
- **HTML, ARIA and `data-*` attributes** replace the element's own of that
  name when it writes it as text or bare (`role="region"`); one it computes
  (`aria-label={Label}`) is the component's, and a tag passing it is an error
  (E0139).
- **DOM events**, `onClick={Save()}`, **`bind:value`** (when the forward
  element is an `input`, `select` or `textarea`) and **`ref`** go on the
  element as if written on it.
- `attr:name={v}` passes an attribute on as written, skipping the checks;
  `name?={v}` writes it only when `v` isn't zero.
- A misspelt prop (a letter or two off a prop's name) is an error naming the
  prop, never a silent attribute; so is a name that is no HTML attribute
  (E0106). A component with no forward element, several roots and none marked,
  takes none (E0138).

```html
<label>{Label} <input class="h-10 rounded-md border" forward/></label>
```

```html
<components.Input label="Email" bind:value={Email} placeholder="you@example.com" disabled={Busy}/>
```

A component whose struct declares `Attrs vuka.Attrs` takes everything its tag
passes on there, and spreads it where its markup writes `{Attrs...}`. A
`Class string` field tagged `` `vuka:"class"` `` is the caller's class for a
component that computes with it: `class={"inline-flex " + Class}` merges it
last, and a tagged `Class` no class attribute uses is E0123.

**asChild.** A bare `asChild` runs it in reverse: the tag's one element child
becomes the component's root, taking the forward element's attributes.

```html
<components.Button asChild variant="outline">
  <a href="/reports/42" target="_blank" download>Report</a>
</components.Button>
```

The link gets the button's classes merged with its own, the child's utilities
winning, the button's other attributes and handlers; of two handlers for one
event both run, the child's first. The child keeps its content and is the
page's element like any other, so its handlers run and each render patches it
in place. The child is one element (E0171) and the component needs a forward
element to give (E0138); a live component has none.

### What each field and method is

| | Page | Stateless component | Live component |
|---|---|---|---|
| exported plain fields | state | props, set by the tag | props |
| unexported fields (not pointers or interfaces) | never touched | — | its own state, per instance |
| `vuka.State[T]`, `vuka.Derived[T]` | browser state | a prop (the parent's state, see below) | an exported field is a prop; an unexported one is its own browser state |
| `vuka.URL[T]` | bound from the URL | an error | an error |
| event methods | events | — | its own events |
| `Mount(ctx, deps…)` | on load | — | on first appearance |
| `Update(ctx)` | — | — | when the tag passes new props |
| pointer and interface fields, exported or not | injected | injected | injected |

A component is **stateless** when it is its props alone: its template compiles
once and the engine renders it with no call into your Go. It is **live** when
it has an unexported field of its own, an event method, `Mount`, `Update` or
`Info`, or anything that needs your code to run, such as an injected service.

### Slots

A slot is markup the caller writes inside a component's tag, which the
component renders where its markup says. A component struct declares one as a
field of type `vuka.Node`; `Children` is the tag's own content, and
`<slot:name>` directly inside the tag fills any other:

```go
type Admin struct {
    vuka.Component
    Title    string
    Actions  vuka.Node
    Children vuka.Node
}
```

```html
<div class="admin">
  <header><h1>{Title}</h1>{Actions}</header>
  <main>{Children}</main>
</div>
```

```html
<components.Admin title="Orders">
  <slot:actions><button>New</button></slot:actions>
  <p>{Count} orders</p>
</components.Admin>
```

- **Scoped.** A func field returning a `vuka.Node` passes the caller values:
  `Row func(Task, int) vuka.Node` is called in the markup as `{Row(item, i)}`,
  and the caller names them with `let` in the order the func takes them:
  `<slot:row let={t, i}>{i + 1}. {t.Title}</slot:row>`. `let` may name fewer
  values, not more, and goes only on a slot of a func type.
- **Repeated.** A slice of structs that hold slots is one `<slot:column>` per
  element, its attributes the struct's fields (text sets a `vuka.Node`) and
  its content the struct's func field, else its `Children`, else its one
  `Node`; a `<slot:header>` inside fills another of its slots. The component
  ranges over it, `for _, c := range Columns { {c.Header} … {c.Cell(r, i)} }`.
- **Fallback.** In the component's markup, `<slot:actions>fallback</slot:actions>`
  is the slot, or its content when the caller left it out;
  `<slot:children>…</slot:children>` does the same for the content, and
  `<slot:footer />` is `{Footer}`. A slot with no content, or white space
  alone, counts as left out, in Go as in a host page.
- **Has.** `ui.Has(Footer)` is true when the caller filled the slot.
- **Required.** `` Header vuka.Node `vuka:"required"` `` makes every tag fill
  it; one that doesn't is E0158 (any prop takes the tag).
- **Forwarding.** `actions={Actions}` and `<slot:actions>{Actions}</slot:actions>`
  pass the slot on as it is.
- **Scope.** Slot content belongs to the page or component that writes it: its
  holes read the writer's fields, its handlers run the writer's events, and
  it follows the writer's renders. A live component renders the slots its tag
  gave with its own state, and keeps that state when the parent renders them
  again.
- A `<slot:x>` anywhere but directly inside a component's tag, a slot the
  component doesn't have (E0106, naming the nearest), a slot filled twice and
  a `let` on a plain slot are errors with `file:line`, as in a Go build.
- A component with no struct takes its slots from the `<slot:x>` its markup
  writes, with the tag's `<slot:x>` filling the field of that name.

The ui kit's slots work as before, `<ui.Card title="Members"><slot:header>…`.

## The ui kit

A `<ui.X>` tag renders the kit's own Go component, the code a full vuka page's
tag runs, so the HTML is byte for byte a Go page's. The kit's props are its Go
struct's fields (`variant="primary"`, `size="sm"`), its content is the tag's
content, and its named markup is a `<slot:name>`: `ui.Button`, `ui.Badge`,
`ui.Card`, `ui.Alert`, `ui.Modal`, `ui.Dialog`, `ui.Drawer`, `ui.Popover`,
`ui.Toast`, `ui.ToastContainer`, `ui.Tabs`, `ui.Table`, `ui.DataTable`, `ui.Link`,
`ui.Image`, `ui.Skeleton`, `ui.Tile`, `ui.ActionMenu` and the form controls
(`ui.Input`, `ui.Field`, `ui.Select`, `ui.Textarea`, `ui.Checkbox`,
`ui.Password`, `ui.Submit`, `ui.Form`).

```html
<ui.Drawer title="Order" side="left"><p>{Note}</p></ui.Drawer>
<ui.Modal ref="m" title="Edit" icon={ui.Icon("plus", "size-4")} open/>
<ui.Tabs>
  <slot:tab label="Open" on={ShowOpen} active count={3}/>
  <slot:tab label="Archive" href="/archive" icon="folder"/>
</ui.Tabs>
<ul>
  for _, r := range Rows {
    <li key={r.ID}><ui.Button on={Remove}>Remove</ui.Button></li>
  }
</ul>
```

- A node prop takes `ui.Icon("name")` or `ui.Icon("name", "class")` with string
  literals: the icon is written by the engine as the kit writes it.
- `ui.Tabs` takes one `<slot:tab>` per tab, its attributes the tab's fields
  (`label`, `icon`, `count`, `href`, `patch`, `on`, `active`, `id`), or a
  `tabs={…}` list from your state; a `<slot:tab>` has no content. (A Go page
  writes the list in Go.)
- A kit component inside a keyed loop names its handlers by the item's key, as
  a Go page's do (`c1:7:0`), so an id sent before the list changed reaches the
  same row or none. A key that is a whole number is an `int`, a string is a
  string.
- `ui.Show`, `ui.Lazy`, `ui.Teleport`, `ui.Temporary` and `ui.ShowOnce` are
  written as the `show` and `lazy` attributes and their tags (see Browser
  state); `ui.ModalOf` is a tag of its own (see Modals below); `ui.Choices`, `ui.Error`, `ui.Summary`,
  `ui.Fieldset` and `ui.FormFor` follow forms; `ui.ConfirmBox` and `ui.Notice`
  are values a `ui.JS.Call` opens. They are not available yet, and a tag
  naming one says so (see Known gaps).

### Raw HTML

A field of type `vuka.HTML` is markup you trust, as full vuka's `ui.RawHTML`:
`<div innerHTML={Body}></div>` writes it as is, where a `string` field would
be escaped. Never put what a visitor typed in one.

```text
type Article struct {
    vuka.Component
    Body vuka.HTML
}
```

A page or a live component holds one as a field. A stateless component takes
one as a prop, written the same way, and only its caller decides what is
trusted: the tag's argument is a `vuka.HTML` field of the page (or one of the
caller's own `vuka.HTML` props), read whole, a string literal the template's
author wrote, or an expression of those: a concatenation (`body={Lead() + Body + "<hr>"}`)
and calls of the page's own methods that return `vuka.HTML`. A plain string field
or a method returning a string is refused (`body={Name}`: "a prop of markup the
caller trusts takes a state field of kind html"; an expression holding one:
"holds something else"), as Go refuses a `string` where a `ui.RawHTML` goes
(E0002); a `string` prop beside it stays escaped.

```html
<components.Article title={Title} body={Body}/>
```

```html
<article><h1>{Title}</h1><div class="prose" innerHTML={Body}></div></article>
```

## Live components

A live component keeps its own state on the server, per placement, and its
events run on that instance and patch only its part of the page. As in a full
vuka app, **exported fields are the component's props** and **unexported
fields are its own state**:

```go
type Tally struct {
    vuka.Component
    Name  string // a prop, set by the tag
    Start int    // a prop
    total int    // its own, per instance
}

func (t *Tally) Mount(ctx context.Context) error {
    t.total = t.Start
    return nil
}

func (t *Tally) Update(ctx context.Context) error { return nil } // a prop changed

func (t *Tally) Inc(ctx context.Context) error {
    t.total++
    return nil
}

func (t *Tally) Info(ctx context.Context, msg vuka.Message) error { return nil }

func tallyApp() (*vuka.App, error) {
    return vuka.New(vuka.Dir("pages"), vuka.Components(&Tally{}))
}
```

```html
<!-- components/tally.vuka.html -->
<section>
  <b>{Name}: {total}</b>
  <button onClick={Inc()}>+1</button>
</section>
```

```html
<components.Tally key="a" name="a"/>
<components.Tally key="b" name="b" start={10}/>
```

- **Identity.** Each tag is an instance, told apart by its `key` (a string
  or a whole number, a literal or a state path; in a loop `key={row.id}`
  makes the instance follow its row through reorders), else by its place.
  Two siblings with the same key are an error.
- **Lifecycle.** `Mount` runs when the instance first appears. When the
  page renders again with the same props the instance keeps its state; with
  changed props `Update` runs once, with the new props already set. An
  instance whose tag goes away is unmounted (`Unmount`).
- **Events** are the page's: over HTTP they are POSTs to the page's route, so
  its middleware, policies and throttles run on a component's event as on
  the page's own, and the reply patches the instance alone. A component
  `Subscribe`s to topics and receives broadcasts in `Info`, as a page does.
- **Props.** Only exported plain fields are props. A tag passes any of them
  and leaves the rest unset. Content between its tags renders where its
  markup writes `{children}`, in the parent's scope: it reads the parent's
  fields, loops and handlers, and follows the parent's renders, while the
  component keeps its own state. A component that writes no `{children}` takes
  no content.
- **Own state.** An unexported field is the instance's: the markup reads it
  by its name (`{total}`), events and `Mount` write it, and it survives the
  instance's events. The engine holds it as JSON between calls, so its type
  must have a JSON form: a field of a `func`, a `chan` or the like is an error
  naming the field, and `vuka:"-"` leaves one out (it is its zero value at
  every call). `default:"3"` (a JSON value) is what a new instance starts
  with, else the zero value. An unexported pointer or interface field is an
  injected service, as an exported one is. A page's unexported fields are its
  own Go and are never touched.

### Shared components

A component whose output is the same for every viewer — a price board, a
status banner — embeds `vuka.SharedLive` in place of `vuka.Component`, as
full vuka's embeds `ui.SharedLive`. It is one instance per engine, rendered
once for every page that shows it; a change reaches it as a broadcast to its
type, and its frame goes to every page as one slice:

```go
type Price struct {
    Code string
    Rate int
}

type PriceBoard struct {
    vuka.SharedLive
    rates map[string]int
}

func (b *PriceBoard) Mount(ctx context.Context) error {
    b.rates = map[string]int{}
    return nil
}

func (b *PriceBoard) Info(ctx context.Context, msg vuka.Message) error {
    var p Price
    if err := msg.Decode(&p); err != nil {
        return err
    }
    b.rates[p.Code] = p.Rate
    return nil
}

// anywhere in the program: a request, an event, a job
func priceChanged(ctx context.Context, p Price) error {
    return vuka.Broadcast[*PriceBoard](ctx, p)
}
```

```html
<!-- components/price-board.vuka.html -->
<ul>for code, rate := range rates { <li>{code}: {rate}</li> }</ul>
```

```html
<components.PriceBoard/>
```

- **One instance.** It mounts when the first page shows it or the first
  broadcast reaches it, with no visitor, and a page joining later gets its
  current state. A broadcast is one `Info` call and one render, however many
  pages show it; across replicas it goes through the relay
  (`vuka.Relay`), and each engine makes its own call.
- **Nothing of a viewer.** Its tag takes no props, content or key, so it has
  no exported fields, no events, no `Update` or `OnChange` and no browser
  state (each an error at the build), and its markup reads no `ctx`.
  Per-viewer interaction belongs to a per-page component that wraps it.
- **`vuka.Broadcast[*T](ctx, msg)`** reaches every app that registers `T`
  (`vuka.Components`), from anywhere in the program; `T` is a pointer to a
  struct embedding `vuka.SharedLive`, which the compiler checks.

### One render per group of viewers

When a broadcast reaches many sessions showing the same thing, a page or live
component says so with a key on its embed, as full vuka's `ui.Live{Key: …}`,
and the group renders once, with one `Info` call:

```go
type Feed struct {
    vuka.Component `key:"Room"`
    Room  vuka.URL[string] `url:"room"`
    items []string
}
```

| Embed | Renders shared by |
|---|---|
| `vuka.Component` | none: each session renders its own |
| `` vuka.Component `key:""` `` | every session on the same URL |
| `` vuka.Component `key:"Room"` `` | the sessions on the same URL whose `Room` is the same |

The key names an exported string or integer field. As in full vuka it adds to
what the engine groups by (the component, its place, the URL), and an
instance whose render is its visitor's own (a form, uploads, a read of
`ctx.user`) keeps its own render.

## Presence

Presence answers "who is here right now": the people viewing a document, the
members online in a room. A page or a live component joins a topic's
members with `Track(topic, key, meta)` and leaves with `Untrack(topic)`, or
by going away (its page closed, its tag gone). A `vuka.Presence[M]` field
lists a topic's members, filled in by the engine as the page renders; `M`
is the type of a member's meta:

```go
type Member struct{ Name string }

type Chat struct {
    vuka.Component
    Room   vuka.URL[string]       `url:"room"`
    User   vuka.URL[string]       `url:"user"`
    Online vuka.Presence[Member]  `topic:"{Room}"`
    Joined []string
}

func (p *Chat) Mount(ctx context.Context) error {
    p.Subscribe(p.Room.Get()) // optional: Info is told who came and went
    p.Track(p.Room.Get(), p.User.Get(), Member{Name: p.User.Get()})
    return nil
}

func (p *Chat) Info(ctx context.Context, msg vuka.Message) error {
    if msg.Presence != nil {
        for key := range msg.Presence.Joins {
            p.Joined = append(p.Joined, key)
        }
    }
    return nil
}
```

```html
<ul class="online">
for _, m := range Online {
  <li key={m.Key}>{m.Metas[0].Name} ({len(m.Metas)} tabs)</li>
}
</ul>
```

- **The list** has one entry per key, sorted by key, with a meta for each
  page tracking under it, in the order they joined: one person with two
  tabs open is one key with two metas. The markup reads `Key` and `Metas`,
  and the meta's fields by their Go names, typed like any other field.
- **The topic** is a constant, `` `topic:"lobby"` ``, or a string field
  holding it, `` `topic:"{Room}"` ``. A topic computed from several values
  (`"room:" + Room`) goes in a field set in `Mount`; the tag takes the
  constant or one field, and says so when given more.
- **One membership per page and topic.** Tracking again replaces it (a new
  key or meta); a page tracks on as many topics as it likes.
- **Every page showing the list** renders again when someone joins or
  leaves, with no call to your code. A page that also `Subscribe`s to the
  topic gets each change in `Info`: `msg.Presence` holds `Joins` and
  `Leaves`, each key with the metas that came or went (JSON, for
  `json.Unmarshal`), and `msg.Data` is empty.
- **The field is the engine's.** It is never part of the page's state, so
  events and `Info` don't read it; they hold what they need in fields of
  their own.
- **Live components** track and list as pages do, each placement on its own:
  `` online vuka.Presence[Member] `topic:"{room}"` `` in a component lists
  the topic its own state or prop names.
- **Several replicas.** With a relay (`vuka.Relay`), lists show the members
  of every replica and the changes reach every one.

A page with a presence field is live: it needs its socket to hear of
changes.

Full vuka has no presence of its own: an app keeps members in a service of
its own, broadcasts each change, and leaves in `Unmount` (the web guide's
"Tracking Presence"). An embedded page doing that renders the same bytes,
and does it with less code and, per change, fewer allocations
(`BenchmarkParityPresence`).

## Computed methods

An exported method of a page or component struct that returns a value is
callable from its markup, as a function of the page is:

```go
type Trail struct {
    vuka.Component
    Title string
    Path  string
}

type Crumb struct{ Href, Label string }

func (h *Trail) Crumbs() []Crumb {
    return []Crumb{{"/", "Home"}, {h.Path, h.Title}}
}

func (h *Trail) IsActive(path string) bool { return h.Path == path }
```

```html
<nav>
  <p>{Crumbs()}</p>
  if IsActive("/users") {
    <b>Users</b>
  }
</nav>
```

The method runs in your program when the page renders, on a struct built
from the page's or component's current state (a props-only component's:
its props), so it sees the fields as the markup does. A method returning a
value, or a value and an error, is computed; one returning an error alone, or
nothing, is an event, as always. Arguments and the result are data, as for
[calls of imported packages](#calling-go-packages-from-markup) and checked as
Go checks them. A computed method does not make a props-only component
live; a live component's reads its `vuka.State`.

## Forms

A form is a Go struct, as in a full vuka app: its exported fields are the
values the visitor edits, and its tags say how each is checked and shown.
vuka binds what the visitor sends, checks it as they go and on submit,
renders accessible markup, and keeps the form's state, and your handler runs
only once every check passed.

```go
type JoinForm struct {
    Name     string  `label:"Full name" validate:"required,max=80"`
    Email    string  `validate:"required,email" help:"We'll send a link"`
    Password string  `input:"password" validate:"required,min=12"`
    Plan     string  `input:"radio" validate:"required"`
    Nickname *string `help:"What we call you"`
    Agree    bool    `label:"I accept the terms" validate:"required" msg:"required=Accept the terms to continue"`
}

func (f *JoinForm) PlanChoices(ctx context.Context) ([]vuka.Choice, error) {
    return []vuka.Choice{{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro"}}, nil
}

func (f *JoinForm) Init(ctx context.Context) error {
    f.Plan = "free"
    return nil
}

type Join struct {
    vuka.Component
    Signup vuka.Form[JoinForm]
}

func (p *Join) Save(ctx context.Context, f JoinForm, users *Users) error {
    if users.Exists(ctx, f.Email) {
        return vuka.Invalid{}.Field("Email", "That address is already registered")
    }
    p.PushNavigate("/welcome")
    return nil
}
```

```html
<ui.Form for={Signup} onSubmit={Save} submitLabel="Create account"/>
```

- **Names.** A field's name in the form is its `form:` tag, else its `json`
  tag's name, else its Go name; markup and `Invalid` use it
  (`for={Signup.Email}`). `form:"-"` leaves a field out. Two forms of one
  page have two struct types (their ids start with the type's name).
- **What is required** follows the type, as for a full vuka form of a plain
  struct: a string, number or slice must be filled; a pointer field may
  stay empty (`nil`); a `bool` is a checkbox, unticked `false`
  (`validate:"required"` means it must be ticked); a `[]string` is a
  checkbox per choice, or a multiple select.
- **Tags** are the full vuka ones: `label`, `help`, `placeholder`, `input`
  (`textarea`, `radio`, `password`, `email`, `numeric`, …), `autocomplete`,
  `validate` (`required`, `min=n`, `max=n`, `len=n`, `oneof=a b`, `email`),
  `msg` (`rule=message`, comma separated, `\,` writes a comma) and
  `depends` (the fields whose values its choices follow, for a browser
  without script).
- **Choices.** `<Field>Choices(ctx, deps…) ([]vuka.Choice, error)` gives a
  field's options. It runs on a form holding the current values, so one
  field's choices follow another's, with its dependencies injected; a
  value that isn't among them is an error ("Select city from the list").
- **Init.** `Init(ctx, deps…) error` sets the values a new form starts
  with, before the page's `Mount`. They aren't a change.
- **The handler** takes the checked values as its last argument and runs
  only when every rule passed. `vuka.Invalid{}.Field(name, msg)` shows a
  field's error (the first message at the field, `""` in the summary);
  `p.Signup.Fail(msg)` is a message for the summary. `PushNavigate` is the
  submit's redirect. On success the form empties, unless the handler
  called `Load` or the markup says `keep`.
- **Clean methods.** `Clean<Field>(ctx, deps…) error` checks one field once
  its rules passed, and `Clean(ctx, deps…) error` checks the form as a
  whole, after every field. Return `vuka.Errorf("…")` for a message the
  visitor reads (at the field `Clean<Field>` checks, or in the summary for
  `Clean`), or `vuka.Invalid{}.Field("Password", "…")` to put one at any
  field; any other error means the check failed to run. An error from
  `Clean<Field>` stays until that field changes, one from `Clean` until any
  does. `vuka.FormLive(ctx)` is true while the visitor is still typing: a
  check that is slow or reaches outside returns nil early, and its error
  shows on submit.
- **Dates.** A `time.Time` field (or `*time.Time` for an optional one) is a
  date: its control is `input:"date"` by default, or `datetime-local`,
  `time`; the engine holds it as text (`2026-12-08`, `2026-12-08T14:30`).
- **Groups.** A struct field of fields (`Address Delivery`) is a group: its
  fields are the form's, named by the group and their own name
  (`Address_Street`), the struct field's `label:` the group's label.
  `<fieldset for={Form.Address}>` lays them out under a legend (alone, every
  field; with content, yours, where `<ui.Field for={City}/>` and `<input
  model={Street}/>` are relative to it, and an empty `<legend/>` is the
  group's label).
- **Formsets.** A slice of row structs is a formset, as a full vuka form's
  `ui.Rows`: `Lines []Line` with `min:"1" max:"20"` bounding the rows. Each
  row is a form of its own, with the row struct's tags, bound, checked and
  submitted with the form (its controls are named `Lines.r1.Product`); a
  row's error shows at its field and in the summary, a submit with too few or
  too many rows is refused, and the handler's argument holds the rows.
  `<ui.FormRows for={Order.Lines} addLabel="Add line">` lays them out: the
  `<slot:row let={r}>` is a row's markup, its fields `<ui.Field
  for={r.Product}/>`, and the component adds a remove button to each row and
  an add button, up to `max`. Set the rows in `Mount` or `Init` with
  `Load`, and read them in the handler.
- **Files.** A `vuka.FormFile` field takes a file, as a full vuka form's
  `ui.File` does: `Avatar vuka.FormFile` with `accept:"image/*"` (what it
  takes, as the HTML attribute lists it), `max:"5MB"` (its largest size; 10MB
  when absent) and `validate:"required"` when it must be filled. The browser
  sends the file as soon as it is chosen, over HTTP with a progress bar, its
  size enforced as it streams; the form carries a reference to it, so a
  submit failing on another field keeps it ("photo.jpg ✓ Change"), and
  without script it posts as multipart. The handler reads it with
  `f.Avatar.Open()` (an `io.ReadCloser`) while the submit's event runs, and
  `Name`, `Size` and `Type` describe it: `Name` is what the visitor's device
  called it, to show back, never to use as a path.
- **The form's own markup.** `<ui.Form for={Signup}>` renders every field.
  `<form for={Signup} onSubmit={Save} class="stack">` is the page's own
  element (its `class`, `autocomplete`, `aria-*` and `data-*` stay) with its
  content yours: `<label for={Signup.Email}/>` is the field's label (an empty
  one; with text, the text), `<input model={Signup.Email} class="input"/>`,
  `<textarea model>` and `<select model/>` (its options the field's choices)
  its control, with the name, id, value, type, `autocomplete` and ARIA links
  the tags give, `model.lazy` sending the value when it changes, `model.raw`
  keeping its spaces, `model.number` taking only a number; `<ui.Field
  for={Signup.Email}/>` is label, hint, error and control in one,
  `<ui.Error for>` the message, `<ui.Choices for>` a choice field's radios
  or checkboxes, `<ui.Summary/>` the error summary where you want it. `<fieldset for={Signup.Plan}>` with an empty `<legend/>` groups a choice field's controls under its label, and `<button form={Signup}>` is a control outside the form that belongs to it.
- **State.** `p.Signup.Dirty()`, `Valid()`, `Submitted()`, `Saved()`,
  `Changed(&p.Signup.V.Email)`, `Touched(…)` and `ErrorOf(…)` read how the
  form stands, and the markup reads them as members of the field:
  `if Signup.dirty { … }`, `{Signup.values.Email}`. `p.Signup.V` is the
  values. `Load(v)` makes `v` the record the form edits (what `Dirty`
  compares with), `LoadFrom(record)` copies the fields a record shares
  with the form by Go name and kind, and `Reset()` puts the loaded values
  back and clears the errors; `vuka.Apply(f, &record)` writes a submitted
  form's fields into a record and returns the Go names it set.
- **Messages.** `vuka.Forms(vuka.FormsConfig{…})` sets how every form
  renders (`MarkRequired`, `RequiredAttr`, `BrowserChecks`) and the message
  catalogue by language, chosen by the visitor's `Accept-Language`.

A form works without script (it posts to its page and the page answers 422
with the errors, or redirects) and over the socket from the same code. With
a Laravel app, a form struct with a `Rules() validation.Rules` method is
checked by the framework's validation as its `Clean`, once its tags' rules and
its own `Clean` methods passed: the messages are Laravel's, they land at the
fields the rules' `json` names give, and the handler runs only once they
passed. (`vukalaravel.Validate(ctx, &f)` still checks a plain struct a handler
takes.) A plain `string` or number field must be filled, as for any form
(declare an optional one as a pointer, as Laravel's own docs do), and what a
form left empty says is the framework's own message.

### Forms in stream rows

A stream's rows are forgotten once sent, so a row's form isn't a state field.
Take the form struct as the last parameter of an event no `vuka.Form[F]` field
holds and place it with `<ui.RowForm>`, which builds the form from the row's
record and checks it as it is submitted:

```go
type RenameForm struct {
	Name string `validate:"required,max=12"`
}

type Task struct {
	ID   int
	Name string
}

type Tasks struct {
	vuka.Component
	List vuka.Stream[Task] `key:"ID"`
}

func (p *Tasks) Rename(ctx context.Context, id int, f RenameForm) error {
	if f.Name == "taken" {
		return vuka.Invalid{}.Field("Name", "That name is taken")
	}
	p.List.Insert(Task{ID: id, Name: f.Name})
	return nil
}
```

```html
for _, t := range List.Rows() {
  <li key={t.ID}>
    <ui.RowForm form="Rename" values={t} key={t.ID} onSubmit={Rename(t.ID)} submitLabel="Save"/>
  </li>
}
```

Failing rules and the handler's `Invalid` errors show on that row's form only;
the row isn't rendered again. A row form has no `onChange`, and its bound
arguments are strings, numbers or booleans.

A form's outcomes are `ui.JS` chains the browser runs after a submit's reply,
as for a Go page: `<ui.Form for={Signup} onSubmit={Save}
onSuccess={ui.JS.Hide(ui.Sel("#dialog"))} onError={ui.JS.Show(ui.Sel("#help"))}
onInvalid={ui.JS.AddClass(ui.Sel("#f"), "bad")}/>`. `onSuccess` runs once the
reply is in place without errors, `onError` once it shows errors (a field's or
the summary), and `onInvalid` when the browser's own checks stop the submit
before it is sent.

## Uploads

A file a visitor chooses goes up on its own, over HTTP with a progress bar, as
soon as it is chosen: the page, the form and the socket carry nothing of it.
A field of the page takes it, a `vuka.Upload`:

```go
type Profile struct {
    vuka.Component
    Avatar vuka.Upload `accept:"image/*" max:"5MB" entries:"1"`
    Saved  string
}

func (p *Profile) Save(ctx context.Context, files *Files) error {
    for _, f := range p.Avatar.Entries() {
        r, err := f.Open()
        if err != nil {
            return err
        }
        err = files.Put(ctx, f.Name, f.Type, r)
        r.Close()
        if err != nil {
            return err
        }
        p.Saved = f.Name
    }
    return nil
}
```

```html
<input type="file" upload={Avatar}/>
for _, e := range Avatar.entries {
  <p>{e.name} <progress value={e.progress} max="100"/></p>
}
<button onClick={Save()}>Save</button>
```

- **Tags.** `accept` is the HTML attribute's list (`image/*`, `.pdf`,
  `application/pdf`), matched against the file's name, its declared type and
  the type its first bytes show; `max` the largest size (`5MB`, `500KB`,
  bytes; 10MB when absent); `entries` how many files the field holds at once
  (one by default: a new file replaces the one held). A file the field
  refuses is never stored and the page never hears of it: the control shows
  why.
- **The control.** `<input type="file" upload={Avatar}/>` takes only `type`,
  `upload` and a static `class`: the engine writes the control a full vuka
  `ui.File` field writes, with its progress bar. The field's state is the
  markup's: `Avatar.busy`, `Avatar.error` (the last refusal's rule), and
  `Avatar.entries`, each with `name`, `size`, `type`, `progress` (0 to 100) and
  `done`. Choosing another file while one goes up cancels the first.
- **Reading.** In an event, `Entries()` lists the files that finished
  (`Ref`, `Name`, `Size`, `Type`), `First()` the first, and `Open()` (or
  `Avatar.Open(ref)`) reads one: in process, a handle on the file itself, no
  copy. `Name` is what the visitor's device called it: show it back, never
  use it as a path.
- **Consumption.** A file is consumed once: an event that opened it and
  succeeded removes it from the field, and one that fails keeps every file.
  Files a page never consumed go with the page, and the store removes any left
  behind after 24 hours.
- **Where.** A page's field, or a live component's own (an unexported field:
  `avatar vuka.Upload`); each instance's files are its own.

## Calling Go packages from markup

A page's markup may call any Go package it imports. Put the imports in a
`<script lang="go">` that holds imports and nothing else, and call them in
any expression — a hole, an `if`, an attribute, a loop's body:

```html
<script lang="go">
import (
    "strings"
    "app/money"
    wf "app/workflow"
)
</script>
<h1>{strings.ToUpper(Title)}</h1>
<p>{money.Format(Fee, "TZS")} · {wf.StatusLabel(App.State)}</p>
```

A function, a constant, a variable, a conversion (`time.Duration(90)`), and a
method or field of what a call returns (`money.New(Fee).Format("TZS")`) all
work. The page's Go stays in its struct: the script has no `package` clause
and declares nothing, and a dot or blank import is refused. A call is
checked as Go is — a wrong argument is a `file:line` compile error with the
compiler's own message — and its arguments and result must be data: strings,
numbers, bools, times, lists, maps and structs of them. A channel or a func
is an error. A component needs no import: `<components.Card>` names it by
its directory, and an import the markup uses only for component tags is
reported as such ("components are placed as tags, no import needed").

The engine runs the call in your program, when the page renders, through a
registry of the packages' exported functions, constants and variables.
`vuka generate imports` writes it, as `vuka_imports_gen.go`, in the Go
package that calls `vuka.New` (or `vukalaravel.New`):

```sh
vuka generate imports          # write it
vuka generate imports -check   # fail when the file on disk is stale
```

vuka's `go build`, `go test` and `go run` (the [go shim](/tools/editors))
put the file in the build's overlay, so nothing lands in your source tree;
commit it, with the command, for a plain `go build`. The registry holds
every exported name of an imported package, so a new call of a package
you already import needs no rebuild. A package too big to register whole
takes a `//vuka:used` comment on its import, and the registry holds only
the names the markup uses:

```html
<script lang="go">
import (
    "net/http" //vuka:used
)
</script>
```

Under `embed.Dev()` a markup save that calls only registered names
recompiles in process, as always. A save that **imports a new package**
writes the registry for you, which the program's own watcher rebuilds from;
open pages show a `rebuilding: <package> imported` notice until the new
process is up, then reload. Removing an import needs no rebuild.
`App.Check` (`laravel vuka:check`) and `vuka vet` type-check every call, and `App.Check` fails
when the registry on hand doesn't hold what the markup calls.

The editor completes import paths, organizes imports (adds the one a `pkg.X`
needs, drops unused ones), completes `strings.` members, shows a call's
signature and documentation on hover and as you type its arguments, jumps
to the package's source, and offers quick fixes for the errors above.

## The context is the contract

Whatever your middleware chain puts on the request context reaches a
page's `Mount` **unchanged** — the first render is the request. Over the
live socket, every event's, `Info`'s and `Update`'s context carries the
**socket-upgrade request's values** with the socket's own lifetime (the
engine composes it as `context.WithoutCancel` over the upgrade context),
so your framework's ctx-based calls — the service container, the
authenticated user, caches, events — work inside live handlers the same
way they do in an ordinary handler. Honest limits: anything genuinely
bound to one HTTP exchange — a per-request transaction, a helper that
writes response headers — ends with the upgrade request and can't be used
from a live event; and ctx values are a snapshot from the upgrade, so a
sign-in change on the app's side reaches open sockets at their next
reconnect.

## What a page declares besides events

`vuka.OnMount(func(ctx context.Context, page any))` runs after each page's
`Mount`, on the mount's own context, with the mounted page. A framework
adapter uses it to read what a page declares beyond its events: a `Head`
method, for one, is never an event, so an adapter can ask a page for its
title and metadata. The Laravel package merges it into the request's head.

## A host framework's container, instead of Provide

`vuka.Provide` is the plain-`net/http` way. A framework adapter installs
`vuka.Resolve(func(ctx context.Context, t reflect.Type) (any, bool))`
instead, answering every injected field and parameter from the host app's
own service container, per call, with the call's context — a page
request's, or the one a live page's socket captured at its upgrade. An app
on such a framework writes **no Provide lines at all**: a page declares
`Store *OrderStore` and the field arrives from the container; `Provide`
remains the fallback for types the container doesn't hold.

For a Laravel-style Go framework there is a ready-made package —
`github.com/vuka-lang/vuka/embed/laravel/v2` — that wires all of this
(engine boot, the `/_vuka` routes, the embedded pages, the identity bridge, the services
resolver, islands) as one entry in the app's package list; see
[Laravel-Style Go Apps](/guide/laravel).

## Render with props

Inside any ordinary handler, render a page with pre-set state — its
non-zero fields are the mount's starting values:

<!-- go:fragment -->
```go
mux.HandleFunc("/featured", func(w http.ResponseWriter, r *http.Request) {
    app.Render(w, r, &Orders{ID: vuka.URL[int]{V: 7}})
})
```

A prototype passed to `app.Page(&Orders{Status: "open"})` works the same
way: its non-zero fields are that route's presets.

## Your auth, vuka's pages

Your middleware authenticates; vuka consumes it. `vuka.Identity` reads the
signed-in user off the request — however your session or token middleware
left it — and pages see it as `ctx.user`, guards match its perms:

<!-- go:fragment -->
```go
vuka.Identity(func(r *http.Request) *vuka.User {
    u := myauth.UserOf(r)         // the app's own middleware put it there
    if u == nil {
        return nil
    }
    return &vuka.User{ID: u.ID, Name: u.Name, Perms: u.Perms, Data: u}
})
```

`Data` keeps your whole record, so `{ctx.user.name}` renders its fields and
your handlers get it back without a second query. Guards are plain
functions — `vuka.GuardFunc("auth", func(ctx context.Context, u *vuka.User) error {...})`
with `vuka.Guards("auth")` on a Page; `vuka.Redirect(url)` sends the
visitor elsewhere. By default the engine keeps its own visitor cookie
(`vk_visitor`), which coexists with your framework's session cookie: vuka
only ever reads its own, and it mirrors your app's sign-in state (a
sign-out on your side reaches vuka at the next page load, or immediately
through an `vuka.Users` loader). Live events see the identity the
socket's upgrade request carried.

### Using your framework's session

`vuka.SessionStore(s)` makes your framework's session the engine's, with
no cookie, store or CSRF token of the engine's own. `s` is four methods,
each given the context of the request your middleware ran on:

<!-- go:fragment -->
```go
// ID is the session's id, Token its CSRF token; Values and Put are the
// values the engine keeps in it.
vuka.SessionStore(frameworkSession{})
```

With it the visitor is your session (the engine hashes the ID), the
runtime sends `Token` with every POST so your CSRF middleware passes, and
the identity is `Identity(r)`'s on each request, with nothing mirrored into
an engine session: a page's `SignIn` and `SignOut` are refused. Call
`app.CloseSession(id)` when your framework destroys a session, and
`app.CloseUsers(match)` for a user's other sessions, so no stale tab keeps
running. The Laravel-style package does all of this for you.

## Where the engine keeps its state

The engine keeps each visitor's session and sign-in in a store: memory by
default (`vuka.Store("memory")`, lost at a restart, one per replica),
`vuka.Store("redis")` with `vuka.Relay(url)`, or the **program's own
database**:

<!-- go:fragment -->
```go
vuka.StoreDB(db, "postgres") // db is your *sql.DB; the table vuka_store is made in it
```

`StoreDB` takes the handle and the dialect (`sqlite`, `postgres`/`pgsql`,
`mysql`/`mariadb`) and never closes the handle. The engine links **no
database driver of its own**, so a program that links SQLite for something
else (a Laravel-style framework's `db/sqlite`, say) builds and boots with
live pages: nothing registers the name `sqlite` twice. The one place
`embed` opens a database itself is the `vuka-engine` binary of host
(Python) apps, which links its own drivers.

## Idle pages cost almost nothing {#hibernation}

A live page holds its session in the process for as long as its socket is open:
its components' state, handlers and the render trees its browser holds, tens of
kilobytes. `vuka.HibernateAfter(d)` lets go of all of it for a page that sends
and receives nothing for `d`, keeping what the next message needs: the state
of the page's components, which is JSON, and the ids of what the browser
holds, in a few hundred bytes. The page keeps its socket and its subscriptions.

Pass it to `vuka.New` beside the other options:
`vuka.New(vuka.Dir("pages"), vuka.HibernateAfter(30*time.Second))`. With the
Laravel-style package, put it in `Config.Options`.

The next event, broadcast or navigation wakes the page first: the engine makes
its session again from the state it kept and renders it, without mounting your
components again, and then handles what came, so a broadcast to a page that
slept is delivered exactly as to one that didn't. Your code is asked nothing
while a page sleeps, and is told its components are gone (unmount) if the page
ends asleep. A component whose state the engine holds a part of (stream rows,
presence, uploads, form fields) keeps its page awake. Memory per page, with the
measurements, is in [Running at Scale](/web/running-at-scale#hibernation).

## What a click costs

A page's state lives in two places: the engine holds it as JSON between calls,
and the struct your methods run on is built from it. A page being used keeps
its struct: the first event reads the state, and the next events find the
struct as the last one left it, so an event costs what its method does, not
the size of the page's state. The bridge then answers with the fields the
method changed (it tells them by a fingerprint of each field's value), and the
engine renders what reads those fields and keeps the rest, as a Go page's
tracked state does: a click on a title above a 1,000-row table renders none of
its rows, and a click on one row's cell renders that row.

`vuka.KeepInstances(d)` sets how long a page's struct is kept once idle (30
seconds; a negative duration keeps none). The struct lives on the page's own
record in the engine, so there is no table of them: an idle page's is used no
more after `d`, and the engine lets go of it when the session trims or sleeps. An idle page holds the engine's copy
of its state alone, and a page whose state is the same as other pages' (a nav,
a lookup list) shares one copy of it, so ten thousand pages sitting on a
dashboard hold the dashboard once. The next event of an idle page reads its
state again. A method that fails, or a form it refuses, drops the struct: the
page's next event reads the state the engine kept. A page put to sleep by the
engine (hibernation) drops it too.

Three things to know of it:

- A field's type is fingerprinted without JSON when it is a number, string,
  bool, pointer, slice, array, map with string keys, or a struct of them with
  plain `json` tags (name, `omitempty`, `-`). A field of any other type (an
  interface, a `json.Marshaler`, `time.Time`, a struct embedding another) takes
  the JSON path, which costs the field's size on each call.
- A method that changes state outside the struct, in a variable it shares
  with others, isn't seen: state lives in the page's fields.
- A button with arguments renders `data-vk-on-click="c1:Bump:5"`; a read of
  the element (`this.value`) keeps its Push step.

## Events as requests

By default a live page's events travel over its socket and run on the
context the socket's upgrade request carried, once. `vuka.HTTPEvents()`
turns each event, form submit and upload into an ordinary HTTP request on
the page's own URL, so your router and middleware run on every one of them:

<!-- go:fragment -->
```go
app, err := vuka.New(vuka.Dir("pages"), vuka.HTTPEvents())
```

The runtime keeps one event stream per page, for what the server pushes,
and POSTs each event to the page's URL with the connection's id in a
`Vk-Event` header. Mount the page where POSTs reach it (`mux.Handle("/counter", …)`
has no method, so it does; a pattern naming `GET` only sends events to
`Runtime`'s own route, which skips the page route's middleware, and the
runtime says so once in the console). The event runs with the request's
context, so its session, sign-in and request-scoped services are the
event's, and the reply and later pushes come down the stream, in order.
[Browser state](#browser-state) the visitor wrote rides these requests as it
rides socket frames, and what a method writes comes down the stream.

What your middleware answers shows in the page: a 401, 403, 419 or 429
reaches the page as an error (`vk:error`) and a `vk:http-error` event
(`detail.status`, `detail.message`) for you to act on. A request from
another visitor than the page joined as — the session changed — closes the
page, which loads again.

## Template variables and flash from your framework

`vuka.Context(name, fn)` declares a template variable the app computes per
render, with the request's context:

<!-- go:fragment -->
```go
vuka.Context("site", func(ctx context.Context) (map[string]any, error) {
    return map[string]any{"title": "Portal"}, nil // {site.title} in any template
})
```

On a live page a variable keeps its value across the page's events, as a
full vuka page's does: its function runs again when the page moves to
another URL or signs in as someone else. An event that changed what it
computes says so with `RefreshContext`, as full vuka's `web.RefreshVars`,
and the render after the event shows the new value, in the page and in
every live component of it that reads the variable:

```go
type Accounts interface {
    Rename(ctx context.Context, name string) error
}

type Settings struct {
    vuka.Component
    Accounts Accounts // injected
}

func (p *Settings) Rename(ctx context.Context, name string) error {
    if err := p.Accounts.Rename(ctx, name); err != nil {
        return err
    }
    p.RefreshContext("site") // {site.user} shows the new name
    return nil
}
```

A name no `vuka.Context` declares fails the event (`"shared"` refreshes
`vuka.Shared`'s data).

`vuka.Shared(fn, fields...)` declares the app's shared page data, what an
Inertia app shares with every page. Templates read it as `ctx.shared`:

<!-- go:fragment -->
```go
vuka.Shared(func(ctx context.Context) (map[string]any, error) {
    return map[string]any{"appName": "Portal"}, nil // {ctx.shared.appName}
}, "appName")
```

Listing the fields types the reads: a member no field names fails the build
with the list. `shared` is no name for `vuka.Context`, and the data is
never read bare.

`vuka.Can(fn)` answers `ctx.can("update", order)`: whether the visitor may
do the ability to the record, as the template holds it (the JSON of the
value: an object's map, a number, a string). `fn` runs with the request's
context, so your own policies decide, once per ability and record in a
render:

<!-- go:fragment -->
```go
vuka.Can(func(ctx context.Context, ability string, record any) (bool, error) {
    order, _ := record.(map[string]any)
    return ability == "update" && order["OwnerID"] == "7", nil
})
```

A perm alone, `ctx.can("orders.read")`, is matched against the user's
`Perms` and asks no one. Without `vuka.Can` a record ability fails the
page.

`vuka.FlashStore(read, write)` ties `{messages}` to your framework's flash:
a page's first render shows what `read` returns, and a message an event
leaves with `Page.Flash` just before it navigates away goes through `write`,
so the page it lands on shows it.

`vuka.Feedback(read)` brings what a form's handler left before it
redirected back: the field errors (by control name, `""` for the form's
own) and the input the visitor sent. The page's first render shows the
errors beside the controls and in the form's summary, as after a failed
submit, and fills the controls that carry no value of their own (text
inputs, checkboxes and radios, empty textareas). The page's next submit
replaces them, and a page showing them is the visitor's own, never a
shared render.

## Development under your own watcher

Run your usual air-style loop — rebuild and restart on Go edits — and leave
the pages directory out of it. With `vuka.Dev()` and `vuka.Dir`:

- a `.vuka.html` save **recompiles in process** and swaps the engine; open
  pages reconnect and remount — no binary rebuild;
- a save that doesn't compile **keeps the last good build serving**, and
  the broken page's routes render the compiler's `file:line` diagnostic;
- Go edits restart the process as always; reconnecting browsers get a
  fresh mount.

In production, leave `vuka.Dev()` out and ship the markup inside the
binary with `go:embed` + `vuka.Pages`:

```go
import "embed"

//go:embed pages
var pagesFS embed.FS

func pagesApp() (*vuka.App, error) {
    return vuka.New(vuka.Pages(mustSub(pagesFS, "pages")))
}
```

## Editor support

`vuka lsp` (the editor's language server, see [Editors](/tools/editors))
pairs a page's markup with its struct the way the engine does — by the
type's name, or `vuka.File` — in any pages directory your Go names with
`vuka.Dir` (and in `pages/` or `resources/pages/`), or the FS you pass
as `vuka.Pages` or `Config.Pages`. A directory is a domain tree only when
your Go registers it with `Tree` or `vuka.TreeDir`; a `//go:embed` alone
is not one. In the markup you get
completion of the struct's fields and methods and of `ctx.user` and
`ctx.can`, hover, go-to-definition into the struct's Go, and the
compiler's errors as you type, the same ones `App.Ready` reports. A dotted
path completes, hovers and jumps by its Go type wherever it starts: after
`t.` in a loop over `Tiles`, after `Stats.`, after `First().`, each member
with its Go type and doc, and definition lands on the Go field. A page
no struct pairs with gets a hint saying which name would. A component tag
in a page or a layout, `<components.PageHeader …/>`, hovers with the
component's props, jumps to its file, and completes: its names after
`<components.`, and its props, the ones the tag doesn't give yet, inside
the tag.

## Layouts and components

A component is a template under `components/`
(`components/nav-item.vuka.html` is `<components.NavItem/>`): its free reads
are its params, `{children}` is the content between its tags, and a call
passes each param a path, a literal, or an expression of them — an
operation, `label={user.name + "!"}`, or a link, `href={route("users.index")}`.
A component that tests whether it has content, `if children { … }` (or
`if !children`), renders that branch by whether the call wrote any:

<!-- go:fragment -->
```html
<!-- components/panel.vuka.html -->
<section>
  if children {
    <div class="body">{children}</div>
  } else {
    <p>{empty}</p>
  }
</section>
```

A layout places the same components as a page does, the tree's first and
then the root's for a domain's. In a layout the tag may leave out
`components.`, since a layout, like a component, resolves its tags in the
components package:

<!-- go:fragment -->
```html
<!-- layouts/app.vuka.html -->
<nav>
  <components.NavItem href={route("dashboard")} icon="home" label="Home"/>
  <NavItem href={route("users.index")} icon="users" label="Users"/>
</nav>
<main>{children}</main>
```

A layout is stateless, so a component it places binds no events and places
no island; a tag naming no component of the tree is an error from
`App.Ready` (and `vuka:check`), as it is in a page.

## Structs found beside their markup

A Go file in the same directory as a markup file, declaring a struct that
embeds `vuka.Component` and is named for the file, is that file's struct:

```text
resources/pages/
  components/page-header.vuka.html   ← PageHeader in page-header.go, beside it
  components/page-header.go
  users/index.vuka.html              ← Index in users.go
  users/users.go
  users/[id]/edit.vuka.html          ← IDEdit (or Edit) in users.go, the folder above
```

The name pairs as `vuka.File` and the engine's own pairing do: letters and
digits, case apart (`PageHeader` is `page-header`). A page file also pairs with
the name of its path from the Go file's folder (`[id]/edit` is `IDEdit`) and
without its `[param]` segments (`Edit`). A bracket folder, `[id]` or `(group)`, holds its Go as full vuka's route
folders do: no import path can name it, so vuka's go commands build it where
the go command sees it, `param_id` (`vuka generate imports` writes its
`vuka_pages_gen.go` there too; gitignore the folder). Name its package as you
like (`package id`) and import it by that path (`…/users/param_id`).

`vuka generate imports` (the generator that writes `vuka_imports_gen.go`) finds
them: `vuka build`, `run`, `test` and `vet`, `laravel dev` and `vuka:check` put
the result in the build's overlay, so nothing lands in your tree, and
`vuka generate imports` writes it to disk, with `-check` for CI. In each
package with structs it is a `vuka_pages_gen.go`:

```text
// Code generated by vuka generate imports. DO NOT EDIT.
func init() {
    vukaembed.RegisterComponent("resources/pages", "components/page-header", &PageHeader{})
    vukaembed.RegisterPage("resources/pages", "users/[id]/edit", &IDEdit{})
}
```

and the package that calls `New` links the others with blank imports. A tree
takes the registrations of the root that matches its files best, so two apps
(or two trees) laid out alike keep their own.

`vuka.Folder(fsys)` with no struct list routes a tree whose structs sit beside
the markup; a listed struct wins over a found one, and a file with no struct
beside it and none listed is still a markup-only page, routed by hand
(`Routes().Get(path, &Edit{})` is unchanged). These are errors, with the
`file:line` of the struct: two structs pairing one file, a struct of a file's
name that doesn't embed `vuka.Component`, and a struct that embeds it beside
markup and is named for none of it. The language server reads the same pairing
for hover and completion.

### Page titles and crumbs

A page's `Title() string` and `Crumbs() []vuka.Crumb` (a `Label` and the `Href`
it links to, `""` for the page itself) are the page's title and breadcrumbs, as
full vuka's: a layout reads them with `ui.PageTitle(ctx)` and
`ui.PageCrumbs(ctx)`. They take no arguments, read the page's state, may also
return an error, and are never events. The engine calls them after the page
mounts and after every call that changed its state, so a title follows what the
page does (full vuka reads them from the URL's fields before mount; this is the
superset). The document's first `<title>` and a navigation's reply take
`Title()` before the mount, with the URL's fields bound and the rest of the
state empty, as a Go page's `Title()` runs: read the URL's fields there, and let
the layouts' `ui.PageTitle(ctx)` show the one that follows the state.

### Layouts by directive

`//vuka:layout` above a page's struct names its layouts, outermost first, as
full vuka's `@ui.Layout` does:

<!-- go:fragment -->
```go
//vuka:layout app admin
type Counter struct{ vuka.Component }
```

A route's `vuka.Layouts(...)` wins over the directive, and the directive over
the tree's `app` layout. A name no `layouts/` file has is an error from
`App.Ready` and `vuka:check`, at the directive's `file:line`, with the nearest
name. The editor completes the names. Paths, prefixes and middleware stay in
the routes file: the framework owns the request, so there is no directive for
them.

### ctx.shared typed from the share function

`ctx.shared` holds what the app shares with every page (the `Share` function of
`inertia.Middleware`, `Config.Shared`, or `vuka.Shared`). `vuka generate
imports` reads that function's source with go/types: when every return is a map
literal (`inertia.Props{…}`, or a local variable assigned once from one and
written only as `props["k"] = v`) with constant keys, the keys are the fields of
`ctx.shared`, and a value whose static type is a struct (or a nested map
literal) gives its members, as JSON names them. So `ctx.shared.nmae` is an
error naming the fields, `ctx.shared.nav.usres` one naming `nav`'s members, and
a value of type `any` or `map[string]any` stays open.

A function it can't follow (keys computed, maps merged from calls) leaves the
reads untyped, as without a list; `vuka:check` says why, once, as a note.
`Config.SharedFields` (or `vuka.Shared`'s field names) stays as the override,
and wins when set.

## Layouts with state

A layout can have a struct, as a full vuka layout does: its own state, its `Mount`
(full vuka's `Load`), events and injected services, on one instance the engine
wraps around the page. Register it with `vuka.LayoutStructs(&Shell{})`
(`Config.LayoutStructs` in the framework package); it pairs with
`layouts/shell.vuka.html`, which writes `{children}` where the page goes:

```go
type Shell struct {
    vuka.Component
    user   string
    opened int
}

func (s *Shell) Mount(ctx context.Context) error { s.user = "ada"; return nil }
func (s *Shell) Toggle(ctx context.Context) error { s.opened++; return nil }
```

```html
<nav><b>{user}</b><button onClick={Toggle()}>menu</button></nav>
<main>{children}</main>
```

The instance is kept while a navigation goes to another page of the same layouts:
its state and focus stay, its `Mount` doesn't run again, and only the page below it
is replaced; a page outside it unmounts it. A layout takes no props, and a stateful
layout is outside the stateless ones of a chain. A `vuka.State[T]` field of a layout
struct is the layout's own browser state, as a page's (`open = !open` in its markup),
not a prop. A domain tree's layouts take the struct found beside them, and its
components may be live, as the root's.

## Pages that are documents

A page with nothing live on it is sent as a document, as a full vuka shape without
`ui.Live` is: plain HTML, no socket, no runtime script, no token, no instance ids.
The engine mounts it for the request, renders it, lets it go.

A page needs the connection, and so is live, when its markup holds an event
(`onClick={Add()}`), a command of the browser, a binding, a kit component, an
island, a form, an upload or a deferred section, or places a live component, or
when its struct has an `Update`, `Info` or `OnChange`, a stream or bound field, or
deferred fields. A method its markup never sends is no event, and `Mount` and the
computed methods run once for the render as they do for any page. Anything else
is a document, except that a page with a layout struct stays live (the layout's instance lives on the connection). Two page options override the decision: `vuka.Live()` keeps a page
live (its script or islands count on the runtime), and `vuka.NotLive()` asserts it
is a document, so the build fails, saying what makes it live, when it isn't.
`laravel vuka:check` lists each page, `document /about` or `live /orders  (a send
node in its markup)`.

**This changes pages that were already fully static**: they no longer load
`live.js`. Add `vuka.Live()` to one that needs it. Streaming slow parts into a
document's first response and `//vuka:defer` methods are designed in
`docs/design/embed-nonlive-parts.md` and are not there yet; browser-only commands
and kit components keep a page live until a document carries the small runtime
they need.

## Islands

Markup may place browser components — `<Chart points={sales} client:load />`
— built by your app's **own bundler** into the layout the engine serves
(`manifest.json` + chunks under `i/`, what `vuka islands` emits):
`vuka.Islands(dir)` names the built directory, `vuka.IslandSources(dir)`
names the component sources (.tsx/.jsx/.vue/.svelte) so placements and
props are checked at compile. In development the engine follows the
directory: a rebuilt island remounts on open pages.

`vuka.IslandsFS(fsys)` is the same build read from an `fs.FS` — a
`go:embed` of the build output ships the islands inside the binary, served
exactly as the directory form (see **One binary** below). An FS is
immutable, so under `Dev()` islands don't live-reload (the app says so
once; pages still hot-swap) — point `vuka.Islands` at the build directory
while you work on islands.

## One binary

Everything the pages need can ride the program's own binary — the engine's
runtime JS is already compiled in (nothing to copy at deploy), the markup
tree is any `fs.FS`, and the islands build embeds too:

```go
import "embed"

//go:embed pages
var pagesFS embed.FS   // the markup tree: pages, components/, layouts/, errors/

//go:embed islands/dist
var islandsFS embed.FS // the islands build: manifest.json + chunks under i/

func oneBinaryApp() (*vuka.App, error) {
    return vuka.New(
        vuka.Pages(mustSub(pagesFS, "pages")),
        vuka.Dir("pages"),    // development: preferred while the tree is on disk
        vuka.IslandsFS(mustSub(islandsFS, "islands/dist")),
        vuka.Dev(),           // markup hot-swaps from pages/ where it exists
    )
}
```

One wiring serves both lives of the program:

- **Development** (running in the checkout): `vuka.Dir("pages")` beside
  `vuka.Pages` prefers the disk tree while it exists, so `Dev()` watches
  it and a `.vuka.html` save recompiles in process.
- **Production** (the built binary, run anywhere): no `pages/` on disk, so
  the `go:embed` copy serves. No hand-rolled `if`.

Islands from `vuka.IslandsFS` serve as the directory form does — the
chunks immutable and content-named. They are fixed for the life of the
binary (an embedded FS can't change), so a rebuilt island ships with the
next binary; keep `vuka.Islands(dir)` while iterating on island code.
Your app's other static files stay yours: the program's router owns every
route, so serve them however it already does (`http.FileServerFS` over
another `go:embed` works).

## Many domains: names, trees and folder routes

A page is named by its package and type (`users.Index`, `employers.Index`),
so every domain can have its `Index`, `Show` and `Edit`. Two packages of one
name are told apart by their paths (`admin.users.Index`). A page's old bare
name (`Index`) still finds it while no other page has that name, so a link
or a saved token naming the old one keeps working.

A domain's markup can sit beside its Go, as a tree of its own:

<!-- go:fragment -->
```go
// modules/users/pages.go
//
//go:embed all:pages
var Pages embed.FS

// modules/users/pages/index.vuka.html      → users.Index
// modules/users/pages/[id]/edit.vuka.html  → users.Edit
// modules/users/pages/components/row.vuka.html
```

<!-- go:fragment -->
```go
app, err := vuka.New(
    vuka.Pages(sharedPages),                      // the root tree: shared components and layouts
    vuka.Tree("users", usersPages,
        vuka.TreePrefix("/users"),                 // where its pages serve by default (Index: /users)
        vuka.TreeGuards("staff")),                 // and runs this guard first
    vuka.Tree("employers", employersPages),
)
```

A page whose package has the tree's name (or that says `vuka.InTree("users")`)
finds its markup there, paired by name as in the root tree. Its components and
layouts resolve in the tree first, then in the root tree: a domain's
`components/row.vuka.html` shadows the root's, and the page that calls
`<components.Row/>` gets its own domain's. `layouts/head` and `errors/` belong
to the root tree. `vuka.TreeDir(path)` serves a tree from a checked-out
directory while it exists, reloading under `Dev`, with the FS as the fallback.

`vuka.Folder` routes a tree by its files, so a domain doesn't list a line
per page: a file's path is its route (`index` the tree's root,
`[id]/edit` is `/{id}/edit`, `[...rest]` is `/{rest...}`), and it is paired
with the struct of its name (`[id]/edit.vuka.html` finds `Edit`, or `IDEdit`),
declared beside it ([found structs](#structs-found-beside-their-markup)), or,
for a struct kept elsewhere, listed once:

<!-- go:fragment -->
```go
pages, err := vuka.Folder(usersPages, &Index{}, &Edit{})
if err != nil {
    return err
}
for _, p := range pages {
    path := p.Under("/users")
    mux.Handle("GET "+path, app.Page(p.Proto, vuka.Route(path), vuka.File(p.File)))
}
```

A file no struct pairs with is not routed (a page you route by hand, or a
partial), and a listed struct with no file is an error; explicit routes and
folder routes mix freely. Each `FolderPage` also carries `Name`, the route's
default name as full vuka names folder routes (`users.id.edit` for
`users/[id]/edit`, `users` for `users/index`).

### Groups, private folders and folder layouts

As in full vuka's folder routes: a folder in parentheses, `(admin)`, is a route
group, which adds nothing to its pages' URLs or route names (`(admin)/users/index`
is `/users`, named `users`). A folder or file whose name starts with `_` is private,
a partial of its neighbours with no route; a struct listed for one is an error.

A folder's `_layout.vuka.html` wraps the pages of its folder and below, outermost
first (`_layout.vuka.html` at the root, then `(admin)/_layout.vuka.html`, …),
in place of the tree's `app` layout. A route's `vuka.Layouts(...)` and a
`//vuka:layout` directive still win over them. A folder layout is stateless
like the layouts of `layouts/`.

A folder's guards are declared on the app, `vuka.FolderGuards("(admin)",
"staff")`: they run before every page below that folder, outer folders' first, ahead
of the page's own; a domain tree takes `TreeGuards`.

### Typed URLs

`vuka generate routes` writes `vuka_routes_gen.go` beside the app's `New` call:
a function for each page file, named for its route and taking its parameters in
path order, so a link that goes stale fails the build (`-check` for CI):

```text
href := UsersIDEditURL(7) // "/users/7/edit", from users/[id]/edit.vuka.html (ID vuka.URL[int64])
home := IndexURL()     // "/"
```

A `[...rest]` parameter keeps its slashes, the others are path-escaped, a group
adds no word to the name, and a private file has no function. A parameter has the
type of the page's `vuka.URL[T]` field that binds it (`UsersIDEditURL(id int64)` for
`ID vuka.URL[int64]`), as full vuka's typed routes do; one with no such field, or
a type the file can't name without an import, is `any`.

## Testing pages

`embed/vukatest` is `viewtest` over any `http.Handler`: `Open` drives a page
over HTTP and its live connection, `Browse` does the same in headless Chrome,
`Mount` drives a page's struct form. Your framework's router is the handler,
so its middleware and session are the ones under test.

```text
func TestAddNote(t *testing.T) {
	p := vukatest.Open(t, handler, "/notes")
	p.Fill("Title", "Buy milk").Click("Add")
	p.Expect("ul li").Text("Buy milk")
}
```

A page's state is its exported fields: an unexported field is not state, and
a click that changes one shows nothing.

## Upgrading

Before v2.29.0 the package was named `embed`, which clashed with the standard
library's. Its name is now `vuka`, a page embeds `vuka.Component` (was
`embed.Page`) and a URL-bound field is `vuka.URL[T]` (was `embed.Url[T]`);
`vuka.Page` and `vuka.Url` stay as aliases, so only the name of the import
needs to change. Either run

```sh
vuka fix embed-package
```

which rewrites the module's Go (an import that kept the name `embed` loses
it; one that can't take the name `vuka` keeps an alias and the fixer says
so), or keep your code as it is and alias the import as it was named,
`embed "github.com/vuka-lang/vuka/embed/v2"`.

A live component of the first embed release kept its own state in
`vuka.State[T]` fields. In v2.29.0 `vuka.State[T]` is browser state, as in
full vuka, and a component's own state is an unexported field. Run

```sh
vuka fix embed-state
```

which writes `Count vuka.State[int]` as `count int`, `c.Count.Get()` as
`c.count`, `c.Count.Set(x)` as `c.count = x`, and `{Count}` in the
component's markup as `{count}`. It leaves a note where it can't follow: a
name that is taken, a use from another package (an unexported field is out of
its reach, so give the component a method), an external test package.

## What the host owns

Your app owns the database (inject your stores), endpoints, crons, jobs, rate
limits, page caching, mail and configuration: the engine runs none of them,
and embedded mode has no `vuka.query`-style engine-run reads. Multi-process
hosts aren't supported. The full example lives at
[`examples/embedded`](https://github.com/vuka-lang/vuka/tree/main/examples/embedded).

### Type arguments

A component tag may write type arguments, `<components.Table[Order]>`, as full
vuka's generic components do; a host build has JSON values, so they are dropped
and checked by nothing.

### Component-tag features

- **`let` on a tag.** A component whose `Children` is a func returning a
  `vuka.Node` passes values to its content: `{Children(Title)}` in the
  component, `<components.Dialog let={u}>…{u}…</components.Dialog>` in the
  caller; `let` may name fewer values than the func passes.
- **Markup funcs.** `card := func(p Person) { <b>{p.Name}</b> }` binds a markup
  func, called in a hole, `{card(person)}`, and set on a slot prop,
  `row={card}`. A func literal set on the prop takes markup too,
  `row={func(p Person) { <i>{p.Email}</i> }}`. A markup func sees the names
  bound before it; a func that calls itself, or funcs that call each other, are
  declared first, as in Go, `var tree func(c Category) ui.Node`, then assigned,
  `tree = func(c Category) { … {tree(sub)} … }`. The engine renders them to a
  depth of 64 calls; a func that never ends fails the render with an error.
- **Generic components.** A struct with type parameters is registered with
  its instantiation, `vuka.Components(&Grid[Task]{})`, and pairs with the file of
  its base name (`components/grid.vuka.html`). With one instantiation its tags
  may write type arguments or not. An app may register several,
  `vuka.Components(&Grid[Task]{}, &Grid[Order]{})`: the file compiles once for
  each, as the component `components.Grid_Task` and `components.Grid_Order`,
  with its own props, and a tag picks one by the type arguments it writes,
  `<components.Grid[Task] …/>` (the package qualifier is optional,
  `Grid[tasks.Task]`). A tag that writes no type arguments takes the
  instantiation its attributes fit, as Go infers them from the attributes'
  types: `<components.Grid rows={Tasks}/>` with `Tasks []Task` on the page is
  `Grid[Task]`. The host compiler knows the Go type of a path of fields into the
  page's or component's struct (a marker field is the value it holds), of a
  literal (an untyped constant fits a prop of a number, string or bool kind) and,
  through typed markup, of a loop's item or index, a statement's name, an element
  of a list or map and a computed method's result: `for _, g := range Groups
  { <components.Grid rows={g}/> }`, `rows={Open()}`, `rows={Board.Todo}`. It
  keeps the registered instantiations whose props take every attribute of known
  type. One left is the component; none is E0181 naming the attribute and its
  type, and several (no attribute of a known type, or one several take) is E0181
  naming the instantiations it fits, to write in the tag. It doesn't know the
  type of an operation of several values (`rows={Tasks[1:]}`), which pins nothing:
  write the type arguments there. Ones the app didn't register are E0181
  with the nearest. Two instantiations whose type arguments have one name
  (`a.Task`, `b.Task`) are refused at build.
- **Action props on live components** work as on stateless ones: the tag's
  binding is the caller's, kept by the instance across its own events and the
  parent's renders.
- **A `Fallthrough` field** (`vuka.Fallthrough`) declares that the component
  writes what its tag passed on itself, where its markup puts it, as full
  vuka's `Fallthrough ui.Fallthrough` field does for a component whose struct
  declares it: the forward element takes nothing, and the markup uses
  `{Fallthrough.Attrs()...}` (the caller's attributes but its class) and
  `{Fallthrough.All()...}` (with it) on an element, `Fallthrough.Merge("card ", x)`
  for the element's own class merged with the caller's, `Fallthrough.Class()`,
  `Fallthrough.Has("id")` and `Fallthrough.Or("role", "note")`. `{Fallthrough...}`
  spreads what was passed, as it was. It is byte-identical to Go's.
  Where full vuka's Go code builds the component value and sets the field
  (`Card{Fallthrough: ui.Fallthrough{…}}`), embed has no such site: the engine
  builds every component from its tag, and a component's struct is its schema.
  The field is filled from the tag; Go code never sets it. A field of another
  type named `Fallthrough` is refused. A live component takes no tag attributes
  (E0138), so the field is for stateless components.

### Modals

`<ui.ModalOf for={state} let={t}>` is a dialog driven by one browser state, as
full vuka's: shown while a `vuka.State[*T]` holds a value, closed while it is
nil, the value the content's, named by `let` (never nil there), in the tag and
in `<slot:footer let={t}>`:

```go
type Repo struct {
    ID   int
    Name string
}

type Repos struct {
    vuka.Component
    Rows []Repo
    sync vuka.State[*Repo]
}
```

```html
<tr onClick={sync = &Repo{ID: r.ID, Name: r.Name}}>…</tr>

<ui.ModalOf for={sync} let={t} title={ui.Text("Sync")}>
  <p>Sync {t.Name} now?</p>
  <slot:footer let={t}><button onClick={RunSync(t.ID)}>Sync now</button></slot:footer>
</ui.ModalOf>
```

Opening shows the modal at once and asks the server for the content, the
state's new value riding the request, so the content is rendered for it; the
close button, the backdrop and Escape write nil in the browser and give the
focus back, and the server is told once the fade is over (`onClose`, when set,
is called then). `title` is text, `ui.Text(…)` of text or of an expression
(`title={ui.Text(Name)}`), or markup, `<slot:title>…</slot:title>`; `icon` is
`icon={ui.Icon("plus")}` or markup, `<slot:icon>…</slot:icon>`; `subtitle`,
`size`, `class`, `id`, `closed` and `onClose` are as Go's. The tag is written
as ui's ModalOf renders it, the close button's icon through the same
`ui.Icon`, so its markup is the Go page's but for the ids, which a host names
itself, and the mark a host's state carries; a test keeps the two together
(`transpile/testdata/complang/modalof.go.html`). A modal with no `id` takes one
from its place and the component instance around it, as an `AutoID` does, so a
component placed twice has two modals with two ids.

### Event props

A prop declared `any` takes the same forms: a tag that gives it an event, a chain
of browser commands or statements (`on={ui.JS.Toggle(ui.Ref("panel"))}`,
`on={Pick(3)}`; a bare name that is no state field of the page is an event), and
the component forwards it to an element as `onClick={ui.On(On)}`. A value given to an
`any` prop (a state field, a literal) stays a value, and forwarding one with `ui.On`
writes nothing. In a full vuka component the same forwarding is a Go method
returning a one-entry `[]ui.Attr` (name `onClick`, value `ui.On(h)`) spread on the element
(`{Handler()...}`): a host component has no Go, so `ui.On(prop)` on an element's
`on…` attribute is its spelling; the golden compares both as bytes.

A prop of type `vuka.Action` (or `vuka.JSChain`) takes what an event does: a
server event, a chain of browser commands or signal statements. The component
forwards it to an element with `onClick={OnClick}`; a tag sets it under the
prop's name in any case, as an `on…` attribute or as any name:

```go
type Chip struct {
	vuka.Component
	Label   string
	OnClick vuka.Action
}
```

```html
<button class="chip" onClick={OnClick}>{Label}</button>
```

```html
<components.Chip label="Pick" onClick={Pick(item.ID)}/>
<components.Chip label="Toggle" onClick={ui.JS.Toggle(ui.Ref("panel"))}/>
```

The event is the caller's: its handler is the page's method, its arguments are
read where the tag is written, and a tag that leaves the prop out writes
nothing. A component forwards its own action prop to another component's with
`onClick={OnClick}` on that tag. A stateless component takes action props; a
live one doesn't yet (known gap).

### Props: defaults, required, Optional, constants, AutoID

A component struct's exported fields are props, with what full vuka's
`components.md` gives them:

```go
type Tone string

const ToneNeutral Tone = "neutral"

type Button struct {
	vuka.Component
	Type  string          `vuka:"default=button"`   // a tag that leaves it out gets it
	Tone  Tone            `vuka:"default=ToneNeutral"`
	Label string          `vuka:"required"`         // every tag sets it
	Note  vuka.Optional[string]                     // a plain value given is Some, left out None
	ID    vuka.AutoID                               // an id a tag that leaves it out gets
}
```

- **`vuka:"default=…"`** is read as the field's type: a string's text, a number,
  `true` or `false`, or the name of one of the constants of a defined type
  (`ToneNeutral`). A tag that sets the prop, even to its zero value, sets what
  it says. A default beside `required`, one that isn't of the type, or one that
  is none of its type's constants is an error at the build. `required` is an
  E0158 at the tag, as in Go.
- **`vuka.Optional[T]`** (full vuka's `Option[T]`: `vuka.Option` is the app's
  option type here) is the `T` or null on the wire. A tag gives it a plain `T`;
  markup shows None as nothing, `""` in a string prop and false in a condition.
  `IsSome`, `Value` and `UnwrapOr` are Go methods; markup reads the value.
- **A quoted value on a prop of a defined type** is one of the constants its
  package declares (E0196 with the closest value), unless the type's doc
  comment has a `//vuka:open` line. The constants are read from the module's
  source, where the app checks its markup (`Dev`, `Check`, `vuka:check`);
  without source (a deployed binary) a prop takes any value.
- **`vuka.AutoID`** is an id a tag that leaves it out gets: unique on the page
  and the same in every render, named by the tag's place, the component
  instance and the loop items around it. `id="confirm"` on the tag sets it.
  `ID.Suffix("title")` is the id of a part, and an empty id writes no
  attribute. Ids differ from a Go page's byte for byte (Go names them by
  program counter); their behaviour is the same.

## Known gaps (v2.29.0 in progress)

An embedded page is meant to give a host app every benefit a full vuka app
gets, with the same performance. These don't match yet; each row goes when its
work lands, and none will ship under a full-vuka name with less. The matrix
by feature, for all host languages, is `docs/design/host-parity.md`.

| Area | Full vuka | Embedded today |
|---|---|---|
| Browser state: `<script lang="ts">` of a component and its `watch` | yes | not available (`notify` calls the server) |
| Browser state no method reads | stays in the browser: its writes ride no event | synced like every state: its writes ride the next event, and a render after it carries the browser's value |
| A `Derived` rendered again after an event | from the states' initial values (the browser keeps the current one) | from the values the browser sent |
| JS chain steps that need a Go value (`Into`, `Options`, `Optimistic`), push results, `PushJS`, `PushNavigate` with replace | yes | not available |
| Template expressions | any Go expression and statement | paths, literals, comparison, `&&`, `\|\|`, `+`, `-`, `*`, `/`, `%`, `len`, indexing, list, map and struct literals, `for i, v := range`, `x := …` / `x = …`, `switch`; not bitwise operators, slicing or lazy bindings (a binding is computed where it is written). A whole-numbered float divides as an int |
| Component content | (nothing: every form of the component language is supported) | named, scoped and repeated slots, `let` on a tag, markup funcs and func literals as slot props, generic components (one instantiation), action props, `{children}`, `ui.Has`, fallback, required and forwarded slots, in stateless and live components; a slot holding white space alone shows the fallback, as the docs say, where a current Go build renders it empty |
| Props | `Option[T]` methods in markup (`o.IsSome()`), constants checked in a deployed binary, `?=` leaving a prop at its default, a default naming an untyped constant | `vuka.Optional[T]`, defaults, required, constants (where the module's source is read) and `AutoID` (on live components it is the instance's own id, the same for its life); markup reads an Optional's value only |
| Fallthrough on live components | passes on to the component's forward element | a live component takes its props alone (E0138), and no `asChild` |
| `?=` on a bool | E0135 for a bool | no E0135 (a bool is left out when false) |
| ui kit | the whole kit and the registry components that take state | 26 components. Not yet: the form widgets `ui.Choices`, `ui.Error`, `ui.Summary`, `ui.Fieldset`, `ui.FormFor` (forms), `ui.ConfirmBox` and `ui.Notice` (opened by `ui.JS.Call`), `go`-kind props (a `time.Duration`, a `[]ui.Attr`), `ui.Icon` with an argument that isn't a literal |
| Forms | `<form for>` on any element, the form's own markup (`model`, labels, errors, summary, fieldsets), `Clean` methods, formsets, dates, file fields | `vuka.Form[F]` rendered with `<ui.Form for>` or its fields: tags, choices, `Init`, dirty and load state, messages, no-JS POST; none of those |
| Cost of a click and of an idle page | one struct per session, tracked state | a click costs 7% more allocations (counter) and 16-56% more bytes; an idle page holds 1.4-1.6x the bytes of a Go page's (`HostComponent` and the page's state as a map); a page used once holds a copy of its struct beside the engine's state |
| `RefreshContext` | `web.RefreshVars`: the processor's run and the render after it | the same output, byte for byte; an event that refreshes a variable costs 17% more allocations than full vuka's (239 against 204 per event, `BenchmarkParityRefreshContext`), where a plain click costs 9% more (202 against 186): the engine's context call computes the visitor and runs under the call timeout, as a framed host's does |
| Broadcast keys | `ui.Live{Key: Room + ":" + Lang}`, or `BroadcastKey()` written by hand | `key:""` or one field (`key:"Room"`); a key computed from several isn't available (the engine's keys are a constant or one path) |
| Shared components (`SharedLive`) | one render and one frame per broadcast | the same, and frames byte for byte the same; a broadcast costs 1.6-1.7x the CPU of a Go one (the `Info` call's JSON round trip over the bridge) |
| Deferred parts | a live page loads them after its socket joins, as an embedded page does; a non-live page streams them into its first response, and defers methods | deferred fields on live pages (parity); non-live pages with parts and deferred methods: not available |
| Layouts | kept across navigation; state, `Load`, events and islands in layouts; per-folder layouts | stateless, re-rendered with each page; named by `vuka.Layouts` or `//vuka:layout` |
| Page titles, crumbs, head | `ui.Title`, crumbs | `layouts/head` and a framework adapter's `Head` |
| Islands | state props, server rendering, in layouts | none of those |
| Groups, private folders, folder layouts | yes, with guards and typed URLs per folder | groups, `_private` and `_layout` folders; typed URL functions (`vuka generate routes`); `vuka.FolderGuards` |
| Structs beside markup | pages, components and layouts own their folder | pages, components and layouts found, in bracket folders too, and in domain trees too |
| Raw HTML | `ui.RawHTML`, in a page and in a component's prop | `vuka.HTML` in a page, a live component and a stateless component's prop (a field, a literal, a trusted prop, a concatenation of those and a method returning `vuka.HTML`) |
| Change tracking and guarded blocks, stateless component memo | components and blocks skipped when nothing they read changed | every render renders again; the whole state crosses the bridge as JSON on every call |
| Typed markup | every name typed, in the compile and the editor | the compile types fields, loop items, statements' names and computed methods' results; a layout's reads of the page's fields are unchecked; the editor doesn't complete after a statement's name (`x.`); a call of an imported package is typed by `vuka:check` and the editor, not at `App.Ready` |
| Testing | `viewtest` | `embed/vukatest`, the same API over any handler |
| Debug toolbar | yes | under `vuka.Dev()`: a span for every host call; SQL and Logs panels from Laravel with `vukalaravel.Observe` |
