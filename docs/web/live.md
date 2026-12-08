# Live Pages

[[toc]]

## Introduction

A live page answers the visitor's clicks and typing without a reload. A
[live shape](/ui/stateful) keeps its state on the server and answers its
elements' events over a WebSocket; the page changes in place, with no
JavaScript to write.

[ui](/ui/) gives the component model, the [session](/ui/live) and the
[protocol](/reference/live-protocol); web gives the transport, the browser
runtime and the routes. Props, state, events, messages and change tracking are
on [Live Components](/ui/stateful).

## Your First Live Page {#first}

Save the counter as `pages/counter.vuka.html`:

```html
<script lang="go">
package pages

import (
    "context"
    "github.com/vuka-lang/ui/v2"
)

type Counter struct {
    ui.Live
    Start int
    n int
}

@ui.Mount
func (c *Counter) mount(ctx context.Context) error { c.n = c.Start; return nil }

func (c *Counter) Increment() { c.n++ }
</script>

<div><output>{n}</output><button onClick={Increment}>+</button></div>
```

Run the app (`vuka run -watch .`) and open `/counter?start=5`. The page
shows 5; each click on + runs `Increment` on the server, and the page
changes in place.

Three things make it work:

- **`ui.Live`** makes the page live: its first render is ordinary HTML, then
  the browser opens a connection and the page's instance stays on the server
  while the tab is connected.
- **`Start`**, exported, is a prop: bound from the path or query parameter
  of its name, as on any page. **`n`**, unexported, is state the server
  keeps between events.
- **`@ui.Mount`** runs once as the page starts, and **`onClick={Increment}`**
  calls the exported method on each click; after it, the page renders again
  and only what changed is sent.

The rest of this page adds to that: events with values and forms
([Handling Events](#events)), what happens between the first render and the
connection ([How a Page Becomes Live](#how-a-page-becomes-live)), and the
features a live page has on top — values shown once, broadcasts, streams,
presence, uploads and reconnects.

## Handling Events {#events}

A handler takes what its event sends, by type. This todo list adds an item
from a form and filters as the visitor types. The form's type belongs in a
logic file:

```go
// models/new_item.go
package models

type NewItem struct { Text string `form:"text" validate:"required"` }
```

The page declares just its rendering struct, in `pages/todo.vuka.html`:

```html
<script lang="go">
package pages

import (
    "strings"
    "example.com/app/models"
    "github.com/vuka-lang/ui/v2"
    "github.com/vuka-lang/web/v2"
)

type Todo struct {
    ui.Live
    items []string
    filter string
}

func (t *Todo) Add(f models.NewItem) error {
    text := strings.TrimSpace(f.Text)
    if text == "" { return web.BadRequest("write something first") }
    t.items = append(t.items, text)
    return nil
}

func (t *Todo) Filter(q string) { t.filter = q }

func (t *Todo) shown() []string {
    var out []string
    for _, it := range t.items {
        if strings.Contains(it, t.filter) { out = append(out, it) }
    }
    return out
}
</script>

<section>
  <form onSubmit={Add}>
    <input name="text" autocomplete="off" />
    <button>Add</button>
  </form>
  <input type="search" value={filter} onInput={Filter} data-vk-debounce="150" />
  <p vuka:if={len(items) == 0}>Nothing to do yet.</p>
  <ul>
    for _, it := range shown() {
      <li>{it}</li>
    }
  </ul>
</section>
```

`Add` gets the submitted form bound into `models.NewItem`; `Filter` gets the
field's value once typing pauses for 150ms. The paragraph with
[`vuka:if`](/ui/templates#vuka-if) shows only while the list is empty. What a handler receives follows its
type — nothing, the value, `ui.Event`, `url.Values`, a struct bound from the
form; see [Events](/ui/stateful#events).

On the wire, `onClick={Inc}` renders `data-vk-on-click="c1:0"`. The runtime
listens on the document for each event type a page names, and sends the
nearest handler's id, the element's value (a checkbox's `"true"`/`"false"`),
the key of a keyboard event, and a submitted form's fields.

### Forms and Clicks

A form a page binds, checks and renders from a Go struct — its fields'
errors shown as the visitor uses them, its submit handler run only once it
passes, working without script too — is a [struct form](/ui/forms):
`<ui.Form for={Form} onSubmit={Save}/>`. The rest of this section is about
plain `<form onSubmit>` handlers.

Submits are `preventDefault`ed; so are clicks on links and on buttons of a
form without a submit handler. A form whose submit handler succeeds is reset
to what the server rendered, except the fields the user changed while the
submit was on its way; one whose handler returns an error keeps what
the user typed, and the error reaches the page as `vk:error`. The element of
a click or submit carries `aria-busy="true"` until the reply.

### Errors

What the browser reads of an error follows what an HTTP route answers:

- a `*web.Error`'s message as it is — `web.BadRequest("write something
  first")`, `web.Status(409, "that name is taken")`, `web.Forbidden` — and a
  form field that doesn't bind (`"x" isn't a whole number`);
- an event a [gate](/web/auth) refuses: `unauthorized` or `forbidden`, the
  gates' own `*web.Error`s;
- an event naming a handler the page no longer has — a stale tab, a
  component unmounted since — the short form `live: no handler "c3:75"`,
  without whose handler it was;
- for any other error a handler, the mount hook or `Update` returns, or a panic,
  `Internal Server Error`.

What the browser doesn't get of an error goes to the log (`slog`, at error
level) in full, with the session, the page's URL, the handler and, for a
missing handler, the component — `live: no handler "c3:75": views.Table[…]
(c3): its last render has 75` — so a database error, a file path or a Go
type name never reaches the visitor.

> [!NOTE]
> In development (`vuka run`, `web.Dev()`, `VUKA_ENV=development`) the browser
> gets every error's full text, as an HTTP error page shows it: the browser's
> console and the toolbar's Live panel show it.

## How a Page Becomes Live {#how-a-page-becomes-live}

A shape is live when it embeds `ui.Live`, the only way to make it live. A
decorated hook, or an exported method its markup sends as an event, needs
the connection, so a struct with one and without `ui.Live` is
[E0169](/errors/E0169); a method called as a [`Push`](/ui/js#push) or
`Options` step's handler, and a [struct form](/ui/forms#http)'s submit, are
called over HTTP instead and need none. A static page containing a live
child participates in the live transport as well. Browser-only JS commands
and ui.State assignments do not create a server session by themselves.

### Routing and Fields

Pages live under pages/, generated route.go registers them, and main passes
`pages.Routes()` to `web.New`. Exported props bind path and query values;
unexported provided dependencies are injected and other unexported fields are
tracked server state. A page's methods live in its header or in a `.vuka` file
beside it, which reads and writes that state the same way
([where its methods live](/ui/stateful#where-its-methods-live)). Folder
`_layout.vuka.html` files supply the document and nested layouts, with
middleware and guards from the same tree.

Once mounted, a routed page owns its fields: values changed by handlers, hooks,
updates and bound fields stay changed. A URL patch rebinds only URL fields
before its update handler. A child component's props instead come from its
parent on each render. See [field ownership](/ui/stateful#whose-fields).

### The First Render and the Join

The first, HTTP render is complete HTML, and before `</body>` goes
`<script src="/_vuka/live.js" data-vk-token="…" defer>`. The script opens
`/_vuka/live?t=<token>` and sends `join`; the server runs the same route
again — a GET to the token's URI, with the WebSocket request's headers
(cookies, auth), through the app's and the route's middleware, with its
dependencies — and the page it renders becomes the connection's session.
A join the route answers with a redirect sends `redirect`, and the
browser follows it; any other non-page answer (a 404, JSON) is an `error`,
and the connection closes.

What is slow to load needn't hold up that first render: a field marked
`@ui.Defer("group")` renders as its placeholder, and its group's loader
runs once the socket has joined, patching the page when it returns
([Deferred Fields](/ui/stateful#deferred-fields)).

### The Mount Hook Runs Once per View

The GET mounted the page's components already, so the join adopts that session — the mounted instances, their
state and their subscriptions — when it arrives within the adoption window
(`web.LiveAdopt`, 10 seconds by default) and as the same identity: the same
signed-in user, or anonymous both times. The mount hook, and whatever it loads,
doesn't run again. The join still runs the route either way — middleware,
gates and the handler, with the connecting browser's own cookies — so a
sign-in ended between the render and the join is refused all the same;
adoption only skips mounting again. When the window has run out, the token
was already used (each render's token adopts at most once), another
identity joins, the server restarted, or anything else is in doubt, the
join mounts fresh, exactly as a reconnect does. `web.LiveAdopt(0)` turns it
off.

> [!WARNING]
> Adoption is an optimization, and no page may depend on it.

The route constructs the connection's page, which is rendered again after
every event. State belongs in its components, not transient route logic.

### Side Effects in a Live Page's Handler {#side-effects-in-a-live-page-s-handler}

One visit runs the page's route twice — the GET, then the join — and again
on each reconnect; the join adopting the GET's session skips the mount hook, never
the route. Side effects in request-time constructors or layout loading can therefore
happen more than once.

> [!WARNING]
> A mount hook may also run again when adoption is not possible; it is not a
> durable exactly-once transaction.

`web.IsLiveJoin(ctx)` is true only on the join's run, so the side effect
happens once:

A shape's mount hook can distinguish an initial view from a fresh join.
Keep Stats and NewStats in a services logic package and register the constructor
with app.Service before starting the app. In `pages/welcome.vuka.html`:

```html
<script lang="go">
package pages

import (
    "context"
    "example.com/app/services"
    "github.com/vuka-lang/ui/v2"
    "github.com/vuka-lang/web/v2"
)

type Welcome struct{ ui.Live }

@ui.Mount
func (p *Welcome) mount(ctx context.Context, stats *services.Stats) error {
    if !web.IsLiveJoin(ctx) { stats.Visit("/welcome") }
    return nil
}
</script>

<main><h1>Welcome</h1></main>
```

`IsLiveJoin` is true on these runs:

| | `IsLiveJoin` |
|---|---|
| the GET | false |
| the join, a reconnect's join | true (whether or not it adopts the GET's session) |
| a [navigation](/web/navigation) over the connection | false: it replaces an HTTP load, a visit of its own |
| the page's events and renders after the join | false |

Web marks its own run in the context, so a client can't fake it: a request
sending `X-Vuka-Live: join` is an ordinary GET. Side effects the browser
triggers belong in event handlers, which run once per event.

Moving between pages — a list and its rows' pages, the next page of a
list — happens over the same connection with `ui.Link`; see
[Navigation](/web/navigation).

## How Patches Apply {#patches}

The reply carries the HTML of each component whose output changed (the page
itself is `c0`). The runtime morphs the element in place: elements are matched
by `id`, else `data-vk-id`, else a loop's `key`, else position and tag. An
element holding the focus stays where it is while the elements around it come,
go and move, so it keeps the focus. A whole-document `c0` patch morphs the
`<body>` and sets the title.

A field takes the server's value when it changed; a focused one only while it
shows what it showed when the page last sent an event and the server has
answered that event (a form the server clears once sent), else it keeps what
the user typed since, and its caret. So the reply to one keystroke, arriving
after the next was typed, never takes the field back. A field an input method
is composing text in is left alone until the composition ends, and text the
user edits in a `contenteditable` element is kept while the server renders
what it rendered before.

> [!NOTE]
> Give list rows an `id` or a `key` for stable identity across inserts and
> removals.

A reorder of a keyed loop applies as moves: the browser keeps each row's
element and moves it into its new place, and only the rows whose content
changed are morphed.

## Showing a Value Once {#show-once}

Some values exist once: an API token or a recovery code an action just
made, a one-time download link. The page shows it, the visitor copies it,
and nothing on the server should keep it. `<ui.ShowOnce>` shows such a
value and keeps it on screen until the visitor leaves the page, even once
the server has forgotten it:

```html
<script lang="go">
package pages

import (
	"context"

	"github.com/vuka-lang/ui/v2"
)

type APITokens struct {
	ui.Live
	token    string
	tokenKey string
	tokens   *Tokens
}

func (p *APITokens) Create(ctx context.Context) error {
	t, err := p.tokens.New(ctx)
	if err != nil {
		return err
	}
	p.token, p.tokenKey = t, ui.ShowOnceKey()
	return nil
}
</script>

<main>
  <button onClick={Create}>Create a token</button>
  <ui.ShowOnce id="token" key={tokenKey} class="rounded border p-4">
    <p>Copy it now: it won't be shown again.</p>
    <code>{token}</code>
  </ui.ShowOnce>
</main>
```

`key` names the value shown; `ui.ShowOnceKey()` makes a fresh one. While
the page renders a key, `<ui.ShowOnce>` renders its children; with no key
(`""`, nil, any zero value) it renders an empty element and its children
don't render.

In the browser:

- **A render with no key, or the same key, leaves it as it is.** An event's
  render of a page that cleared the field, a broadcast's, a reconnect's (a
  fresh session, the value gone) and the page [recovering in
  place](#recovering-in-place) all keep what is shown. The page needn't
  hold the value to keep it on screen, and the browser never asks for it
  again.
- **A render with another key replaces it**: a second token made on the
  same page takes the first one's place. Give each value its own key rather
  than a count, which starts over when the page loads again.
- **Leaving the page takes it off**: a navigation to another page, back and
  forward included, even where that page has a `<ui.ShowOnce>` of the same
  `id`. The [copy](/web/navigation#snapshots) back and forward show of the
  page holds it empty. A patch of the page's URL keeps it.

It always renders one element, whose id is `ui.ShowOnceID(id)`
(`vk-once-token` above), for a JS command or a test to target. In Go it is
`ui.ShowOnce{ID: "token", Key: key, Class: "…", Children: …}`:

```go
type TokenPanel struct {
	ui.Live
	token    string
	tokenKey string
}

func (p *TokenPanel) Render() ui.Node {
	return ui.El("main", nil,
		ui.ShowOnce{ID: "token", Key: p.tokenKey, Children: ui.El("code", nil, ui.Text(p.token))})
}
```

## Content Sent Once {#temporary}

A report of two thousand rows, sent once and then only looked at, would
stay in the connection's memory for as long as the page is open: the
session keeps every render to diff the next one against. `<ui.Temporary>`
sends its content once, then forgets its rendered form:

```html
<script lang="go">
package pages

import (
	"context"

	"github.com/vuka-lang/ui/v2"
)

type SalesReport struct {
	ui.Live
	rows   []OrderRow
	picked string
	orders *Orders
}

@ui.Mount
func (r *SalesReport) mount(ctx context.Context) error {
	rows, err := r.orders.Report(ctx)
	r.rows = rows
	return err
}

func (r *SalesReport) Refresh(ctx context.Context) error {
	rows, err := r.orders.Report(ctx)
	r.rows = rows
	return err
}

func (r *SalesReport) Pick(n string) { r.picked = n }
</script>

<main>
  <p>Picked: {picked}</p>
  <button onClick={Refresh}>Refresh</button>
  <section>
    <ui.Temporary of={rows}>
      <table>
        for _, o := range rows {
          <tr key={o.Number}>
            <td>{o.Number}</td>
            <td>{o.Total}</td>
            <td><button onClick={Pick(o.Number)}>Pick</button></td>
          </tr>
        }
      </table>
    </ui.Temporary>
  </section>
</main>
```

For a list of 2,000 rows of about 100 bytes each, what the session keeps
of the region went from about 1.1MB per connection to a few hundred bytes.

- **Sent once.** The join's render sends the region whole. Later renders
  of the page leave it as the browser has it: it isn't compared, and isn't
  in the patch. Clicking Pick above sends only the `<p>`.
- **Sent again when `of` is a new value**: a new slice, map or pointer, a
  slice of another length, a different string, number or bool (a struct
  or array compares its fields). Refresh assigns a new slice, so the table
  is sent again. Changing the elements of the same slice in place doesn't
  count: assign a new slice, or pass a version the page bumps as `of`.
- **The field stays.** The Go value is still the page's, for its handlers
  to read; a page done with the data may clear the field itself. The
  content still renders on each render, so its handlers stay registered.
- **Placed inside an element** of the component, as the `<section>` above,
  not as the component's root.

When the region's surroundings must be sent whole (the page joins or
mounts again, an element around it changes its markup), the content is
sent with them. A page's first HTML response and a page without a live
connection render it as any content. In Go it is
`ui.Temporary(ui.TemporaryProps{Of: rows, Children: table})`. For a list
that grows while the page is open, a [stream](/web/streams) holds nothing
at all.

## Browser Attributes and Events {#browser-attributes-and-events}

These attributes and document events tune the runtime:

| | |
|---|---|
| `data-vk-debounce="150"` | send the element's events (not submits) 150ms after the last one |
| `data-vk-key="Enter Escape"` | send a keyboard event only for these keys |
| `data-vk-ignore` (with an `id`) | the morph leaves the element as the browser has it |
| `<html data-vk-state>` | `connecting`, `connected`, `disconnected`, `idle` or `closed`: style a banner on it |
| `vk:patched` | a document event after each render or patch; `detail.ids` |
| `vk:error` | a document event for a handler's error or a failed message; `detail.message` (also logged to the console) |

This CSS shows a banner while the page is disconnected and dims busy elements:

```css
html[data-vk-state=disconnected] body::before { content: "reconnecting…"; position: fixed; top: 0; right: 0 }
[aria-busy=true] { opacity: .6 }
```

## Broadcasting to Pages {#broadcasts}

`web.Broadcast(ctx, topic, msg)` — from an event handler, an `Update`, or any
request — delivers `msg` to every component subscribed to `topic`
(`c.Subscribe(topic)` in the mount hook), in every connected page. Each takes it in
the [`Update`](/ui/stateful#messages) overload of its type, and its
page gets the patch.

Message and form DTOs belong in a logic package:

```go
// models/chat.go
package models

type Said struct { Who, Text string }
type Joined struct { Who string }
type ChatForm struct { Text string `form:"text" validate:"required"` }
```

Save the shape as `pages/chat/[room].vuka.html`:

```html
<script lang="go">
package chat

import (
    "context"
    "example.com/app/models"
    "github.com/vuka-lang/ui/v2"
    "github.com/vuka-lang/web/v2"
)

type Chat struct {
    ui.Live
    Room string
    lines []string
    name string
}

@ui.Mount
func (c *Chat) mount(ctx context.Context) error {
    c.Subscribe("chat:" + c.Room)
    return nil
}

func (c *Chat) Update(m models.Said) { c.lines = append(c.lines, m.Who+": "+m.Text) }
func (c *Chat) Update(j models.Joined) { c.lines = append(c.lines, j.Who+" joined") }

func (c *Chat) Send(ctx context.Context, f models.ChatForm) error {
    return web.Broadcast(ctx, "chat:"+c.Room, models.Said{Who: c.name, Text: f.Text})
}
</script>

<section>
  for _, line := range lines {
    <p>{line}</p>
  }
  <form onSubmit={Send}><input name="text" /><button>Send</button></form>
</section>
```

### Topics and Relays

A topic of `""` reaches every component. `app.Broadcast(ctx, topic, msg)`
does the same from outside a request (a worker, a timer). Delivery is
in-process; `web.WithRelay(r)` sends broadcasts through a `web.Relay` to
reach every replica:

```go
type Relay interface {
	Publish(ctx context.Context, topic string, msg any) error
	Subscribe(deliver func(topic string, msg any))
}
```

Each replica's `deliver` is called with what arrives, its own messages
included; encoding the messages, whose dynamic types pick the `Update`
methods they reach, is the relay's business.

## Streaming Records {#streams}

A stream of application records can update a connected page through typed
broadcast messages and tracked server fields. Keep the record's stable ID as
the key in its markup loop so inserts, deletes and reordering retain the
corresponding browser/component instances. Replacing the whole slice does
not require replacing every keyed row's DOM.

A list that grows while the page is open — a chat, a log tail, a feed —
is a [stream](/web/streams) instead: the server sends its rows and forgets
them, the browser keeping them, so the page costs the server the same with
ten rows or ten thousand.

### Loading and Applying Messages

Load the initial snapshot in a decorated mount hook, then apply incoming
messages in Update methods. Define whether a message inserts, replaces or
removes a record in application logic. Bound the retained collection for long
feeds, handle duplicate/out-of-order deliveries according to the service's
contract, and reload a snapshot after reconnect: connection-local memory is
not a durable stream or replay log. Message DTOs and shared storage remain
logic types rather than extra rendering structs in the shape.

## Tracking Presence {#presence}

Presence is membership associated with a connection or mounted instance, not
an inference from the number of initial HTTP renders. Subscribe only after
authorizing the room/resource; publish application membership updates through
typed messages and render the membership snapshot from tracked state.

### Connections, Tabs and Replicas

The initial GET and join may adopt one mount or create fresh mounts, and a
browser can open several tabs. Use the session/instance lifecycle and optional
Unmount cleanup to release membership; define in the shared service whether
several connections count as one visitor or several. Reconnect and abnormal
disconnect require expiry/refresh behavior in that service. Across replicas,
coordinate presence and messages through the application's shared store/relay.
The transport's serialized event dispatch does not make external service data
thread-safe.

## Uploading Files {#uploads}

A struct form takes a file with a `ui.File` field: the runtime sends the file
over HTTP as soon as it is chosen, and the form, live or not, carries a
reference to it. See [Files](/ui/forms#files).

Outside a struct form, upload files through an HTTP multipart action, not by
assuming a live event's JSON/form-value payload contains file bytes. Keep file
handling in a typed HTTP handler (a page's Post method or an endpoint under
pages/api) and receive `*http.Request` by type. For example,
`pages/upload.vuka.html`:

```html
<script lang="go">
package pages

import (
    "context"
    "net/http"
    "example.com/app/services"
    "github.com/vuka-lang/web/v2"
)

type Upload struct{}

func (p *Upload) Post(ctx context.Context, r *http.Request, files *services.Files) (web.Redirect, error) {
    file, header, err := r.FormFile("attachment")
    if err != nil { return "", web.BadRequest("choose an attachment") }
    defer file.Close()
    if err := files.Save(ctx, header.Filename, file); err != nil { return "", err }
    return web.Redirect("/uploads"), nil
}
</script>

<form method="post" enctype="multipart/form-data">
  <input type="file" name="attachment" />
  <button>Upload</button>
</form>
```

Files is an application service, registered with app.Service.

> [!WARNING]
> Its Save method must validate the file and choose a safe storage name rather
> than trust the submitted filename.

Complete copying before request-scoped multipart temporary
files are released. Apply the normal authentication, CSRF and resource checks.
### Size Limits and Streaming

`web.MaxRequestBody(n)` bounds requests (32 MiB by default); an over-limit body
answers 413. Multipart parsing can spill to temporary files, so a memory
threshold is not a total upload-size limit. A streaming HTTP response likewise
belongs in an endpoint with a typed response writer; it is not a live render
patch and must respect cancellation and transport flush behavior.

## Connections and Reconnects {#connections-and-reconnects}

One session per connection; its events and broadcasts are handled one at a
time, in order, by the connection's goroutine. The server pings every 25
seconds; a closed connection unmounts its components. `app.Stop` (and
`Run`'s shutdown) closes every connection as "going away".

The runtime reconnects with jittered exponential backoff (up to about 10s)
and joins again.

> [!WARNING]
> On a reconnect the route runs again and the state starts over: what wasn't
> saved elsewhere is lost, and events sent while disconnected are dropped.

### Recovering in Place {#recovering-in-place}

When the server says the page must load again — it closes the connection
with 4001, for an expired or bad token, a failing `LiveCheck`, or
`app.CloseLive` — the runtime first recovers in place: it fetches the
page's URL over HTTP, patches the body with the reply and joins with the
fresh token it carries. The document stays, with its scroll, its history
entry and what its scripts keep; the patch follows the usual
[rules](#patches), so a form's unsaved fields fare as in any patch. The
route runs for the fetch as for a page load, so a visitor whose sign-in
ended gets what the route answers them, such as a redirect to sign in.

A reply that can't be patched — a redirect, another document, a page that
isn't live, another build of the app — loads the document instead. So does
a second 4001 within 10 seconds of a recovery: then the page reloads for
real, and once more within 10 seconds leaves it closed, with the error in
the console.

### The Event Stream Fallback {#the-event-stream-fallback}

Some networks have proxies that refuse WebSocket upgrades. After three
sockets in a row fail to open, or one upgrade stalls for 5 seconds, the
runtime goes live over server-sent events instead: a
`GET /_vuka/live?transport=sse` stream carries the server's messages down,
and each of the browser's messages is a `POST`. Everything above the
transport is the same: joins, events, navigations, broadcasts and deferred
loads, the same tokens, origins and limits on connections. A browser with
no WebSocket at all uses the stream from the start.

The switch is remembered in the tab (`sessionStorage`) for 5 minutes, so
the pages loaded after it don't each wait through failed sockets; after
that the runtime tries a socket again at its next reconnect. The stream
isn't compressed with permessage-deflate as a socket is.

### Limits on Connections {#limits-on-connections}

Each is an option with a default; 0 lifts it.

| Option | |
|---|---|
| `web.LiveJoinTimeout(d)` | how long a socket may stay open without joining its page; 10s. A socket sending nothing, or anything but `join`, is closed (1008) |
| `web.LiveIdleTimeout(d)` | how long a joined page may send nothing before its connection closes (4002) and its session, with its components' state, is dropped; 30m. Broadcasts don't count. The runtime joins again at once if the page is in view, else when it is shown |
| `web.LiveMaxConns(n)` | the app's open live sockets; 10,000. One beyond is refused with 503, and the runtime retries |
| `web.LiveMaxConnsPerIP(n)` | the sockets from one client address (`web.ClientIP`, so through [trusted proxies](/web/deployment#behind-a-proxy)); 100. One beyond is refused with 429 |
| `web.LiveMaxConnsPerPage(n)` | the sockets opened with one page token; 4. One beyond is refused with 429 |
| `web.LiveCheckEvery(d)` | how often the app's `LiveCheck`s run on each joined page; 30s; 0 for never |
| `web.LiveAdopt(d)` | how long after a page's GET its join may adopt the session the render mounted, so the mount hook runs once per view; 10s. At most 1024 pages wait at a time, oldest dropped first; `web.LiveAdopt(0)` mounts fresh on every join, and renders no page ahead on a link's hover ([Navigation](/web/navigation#prefetch-on-a-live-page)) |
| `web.LiveHibernateAfter(d)` | puts a joined page that sends and receives nothing for `d` to sleep: its session is written down as a few bytes and let go, and its next event, broadcast or navigation wakes it; off by default. See [Putting Idle Pages to Sleep](/web/running-at-scale#hibernation) |
| `web.LiveSocketBuffers(n)` | the kernel's send and receive buffers of each live socket; 32 KB, 0 for the system's. See [Kernel Buffers](/web/running-at-scale#kernel-buffers) |
| `web.LiveCompression(m)` | how sockets compress messages (permessage-deflate, negotiated with each client): `web.NoContextTakeover` (the default), `web.ContextTakeover` or `web.Off`. See [Compression](#compression) |

### Compression {#compression}

Live sockets compress their messages with permessage-deflate (RFC 7692),
which every current browser negotiates when the socket opens; a client that
doesn't offer it gets messages as they are. Messages under 256 bytes are
sent as they are, since deflate wouldn't save anything on them. Live traffic
is repetitive HTML, so it compresses well. On a session of a 200-row list
page (join, 100 page turns, a navigation), 3.3 MB of messages took 245 KB on
the wire.

| Mode | On the wire (that session) | Server memory per open socket, 1,000 sockets |
|---|---|---|
| `web.NoContextTakeover` (default) | 245 KB | +2 KB |
| `web.ContextTakeover` | 239 KB | +805 KB (8 GB at 10,000 sockets) |
| `web.Off` | 3.3 MB | — |

The memory figures are on top of what an uncompressed socket holds, which
was 85 KB with this page's state. `NoContextTakeover` compresses each
message on its own, with a compressor borrowed from a pool for the write.
`ContextTakeover` keeps each socket's compressor and window between
messages: that saves a little more, but each open socket holds the
compressor's 800 KB. Use `web.Off` when a proxy in front of the app
compresses WebSocket traffic itself.

### Checking Open Pages

A page is checked when it mounts: its join and each navigation run its
route through the app's middleware and gates, as a page load does. Its
events and broadcasts trust what it mounted with. A `LiveCheck` failing — a
session ended, a permission revoked — closes the page with 4001, and it
[recovers in place](#recovering-in-place), its route answering for the
browser; it catches what changes while
a page sits open without the app hearing of it. A library that ends a
session itself closes its pages at once with `app.CloseLive(match)`, which
closes every joined page whose context `match` picks.

## Security

The token is the page's URI and an expiry, HMAC-SHA256-signed with the app's
key: a connection can only rebuild a page the app rendered, and it does so
with the connecting browser's own cookies, through the route's own
middleware.

These options control the tokens:

| Option | |
|---|---|
| `web.LiveKey(key)` | the signing key; each app draws a random one, so replicas behind one hostname need a shared key |
| `web.LiveTokenTTL(d)` | how long a rendered page may (re)join; 12h by default |
| `web.LiveOrigins(patterns…)` | other origins allowed to open live connections (`"*.example.com"`); by default only the page's own |

### Tokens and Adoption

Each render's token also carries a nonce: the one-shot key under which the
render's session waits for its join (`web.LiveAdopt`). A join adopts only
the session its own token's render parked, for the same URI, and only as
the identity that rendered it — a library that signs visitors in registers
the comparison with `web.LiveIdentity`, and anything uncertain mounts
fresh.

A bad or expired token closes the connection with code 4001, and the page
[recovers in place](#recovering-in-place) with a fresh one. A library
ending sign-ins ([auth](/web/auth#live-pages)) closes a page the same way:
at once when it ends the sign-in itself (`app.CloseLive`), else at its next
`LiveCheckEvery` check (30 seconds).

### Checks in the Mount Hook and Update

A page that checks in the mount hook whether
the visitor may see what its URL names (order `{id}`) makes the same check
in its `Update` taking `web.URLParams`, if it has one: a patch keeps the
page mounted and hands the new URL to that `Update`, not to the mount hook. A page
without such an `Update` mounts again on every patch that changes more than
its `@ui.URL` fields keep, so its mount hook sees each such URL; the
browser's asking for a patch doesn't change that. A patch changing only
those fields' parameters keeps it, the mount hook not running: a check it
makes of what a field names is made again where the field is used. See
[Navigation](/web/navigation#the-server-decides-what-stays-mounted).

## The Wire {#the-wire}

The transport is Vuka's [wire protocol](/reference/live-protocol) as is, plus:

| | |
|---|---|
| `GET /_vuka/live?t=<token>` | the WebSocket; the token is in the URL, so a bad one is refused before any message |
| `GET /_vuka/live.js?v=<hash>` | the runtime, immutable for its hash (ETag otherwise) |
| `join` | runs the route; a second `join` on the same connection starts over |
| `redirect` | sent for a join the route redirects; the connection then closes normally (1000). For a `navigate` whose route doesn't answer with a page: its `Location`, else the URL. Never to a URL that isn't a path or `http`/`https`: an `error` instead |
| `navigate` | runs the URL's route (`X-Vuka-Live: navigate`) and makes its page the session's; the reply carries `url` and `token`, the new page's join token, which a reconnect uses. `patch: true` asks to keep the page mounted, which the server does for an `Update` taking `web.URLParams`, or when the URL changes only parameters the page's `@ui.URL` fields and DataTables keep ([Navigation](/web/navigation#the-server-decides-what-stays-mounted)); a mount hook, `Update` or render failing answers `error`, nothing staying mounted |
| `GET /_vuka/live?transport=sse&t=<token>` | the [event stream](#the-event-stream-fallback) a page falls back to; the browser's messages are `POST`s to `/_vuka/live?c=<id>`, one message each |
| close 4001 | invalid or expired token, or a `LiveCheck` failed: recover in place, then reload |
| close 4002 | the page sat idle (`LiveIdleTimeout`): join again once the page is in view |
| close 1008 | no `join` within `LiveJoinTimeout` |
| close 4004 | the route isn't a live page: the error message precedes it; no retry |
| close 1001 | the server is stopping: reconnect |
| request header `X-Vuka-Live: join` | set on the route's run for a join; `navigate` on a navigation's. A client can send it too: test `web.IsLiveJoin(ctx)`, not the header |

> [!NOTE]
> A broadcast arriving before `join` is dropped (the join renders fresh).

## Limits

Keep these in mind:

- Patches are whole components' HTML, morphed in the browser; state starts
  over on reconnect.
- The live endpoints are at `/_vuka/…` from the root: an app mounted under a
  path prefix needs them routed there.
- Event handlers get the join's context: `web.Request` is the join's
  request, and writing to `web.ResponseWriter` goes nowhere.

## An Example App {#example}

The [`examples/live`](https://github.com/vuka-lang/web/tree/main/examples/live)
app has a counter page, a counter inside an ordinary page, a todo list, a
chat whose tabs see each other's messages, and a paged shelf of books with a
page per book; its menu's links move between them on one connection.
