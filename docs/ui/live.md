# Live Sessions

[[toc]]

## Introduction

`github.com/vuka-lang/ui/v2/live` keeps a page's [live
components](/ui/stateful) alive for one connected browser: a session holds
their instances, calls their event handlers and `Update` methods, and
answers each with what changed. It knows no transport — a WebSocket server
drives it with the messages of the [live protocol](/reference/live-protocol);
the [web framework](/web/live) is one such server.

Several things are named `Live`:

| Name | What it is |
|---|---|
| `ui.Live` | What a struct embeds to be live |
| `App.Live(path, page)` | Routes a live page, as a call; `pages/route.go` uses it |
| `ui/live` | This package, the sessions a transport drives |

You work with a session directly only when you write a transport.
Applications using web receive this transport automatically from their
generated page routes.

## Creating a Session

A transport creates a session with `live.NewSession(ctx, render)`, where
`render` returns the node produced from a shape. The session exposes Render,
Event, Info, Navigate, Topics and Close.

A `live.Patch` holds the changed instances and `Error`, a handler's message.
Calls are safe from several goroutines and run one at a time; `ctx` is the
context of every render, the mount hook, handler and `Update`.

## Handling Errors {#errors}

What a handler, the mount hook or `Update` returns, or panics with, and a failed
render become the text of a reply's `error`. By default that text is the
error's own, which may say more than a visitor should read — a query, a
path, a panic's value.

A transport serving pages to the public sets
`s.SetErrorText(func(err error) string)`: it decides each error's text and
can log the error. `live.PublicMessage(err)` finds a `live.PublicError` in
the chain — an error whose `PublicMessage()` is meant for the visitor, such
as a form field that doesn't bind, or the web framework's `*web.Error` —
which such a transport shows while hiding the rest. The [web
framework](/web/live#errors) does, and shows the full text in development.

The session's own errors keep their detail out of `PublicMessage()`. An
event naming no handler is a `*live.NoHandlerError` (its `Target` and
`Component`): its public message is `live: no handler "c3:75"`, its
`Error()` says whose handler it was and why it's gone, naming the
component's Go type. A payload that doesn't parse is public as
`live: click event payload doesn't parse`, the decoder's message (Go type
names) in `Error()` only.

## What a Reply Holds {#what-a-reply-holds}

After an event the session renders the page again and compares. In
**protocol v1** a reply is the HTML of each instance whose own HTML changed
(children excluded), outermost first, which the browser morphs in place: a
click in one counter of a hundred sends one counter.

### Render Trees in Protocol v2

In **protocol v2** (`s.RenderTrees()`, or a client joining with `"v":2`)
each instance renders to a **render tree**: the compiler's
[frames](/features/jsx#what-it-becomes) become the strings the source fixes
(statics, sent once per connection) around what the expressions rendered
(dynamics), a block's items as a list, another instance as a reference. The
session keeps a shadow of what the client holds and answers with the
difference: changed dynamics by index, list items kept, moved by `key`,
inserted or removed, a branch's new frame, long markup by token patch.

A one-cell change in a 1000-row table is 89 bytes instead of 122 KB. The
format is in the [reference](/reference/live-protocol#protocol-v2-render-trees).

[`.templ` files](/ui/templ#on-live-pages) the vuka command compiles record
the same trees, so a templ layout or view diffs like shape markup. A frame holding
nothing but one other frame (a page returning its layout) is that frame, so
pages sharing a layout key alike, and navigating between them is a change
inside it.

### Pushed JS Commands

Either version's reply also carries the [JS commands](/ui/js#from-the-server)
components pushed with `PushJS` while it was made (`Patch.JS`, and
`s.JS()` for those a mount hook pushed during the join's render), run by the
browser once the reply is applied.

### Push Results {#push-results}

An event from a [Push step](/ui/js#push) may carry the step's arguments
(`ui.Event.Args`) and, when a struct takes them, the enclosing form's fields.
What the handler returns besides an error comes back as the reply's
`result` (`Patch.Result`), for the browser to put
[`Into` its target](/ui/js#results) once the reply is applied. What it
puts there stays until the server renders that place differently.

## Navigating Without a New Session {#navigation}

A connected page can move to another URL without a new session: the
transport resolves the URL to a `live.Route` and the session makes its page
its own ([navigation](/web/navigation) is what users see of it).

Use `s.SetRouter` to resolve a URL into a `live.Route`. The web framework
installs the router for pages generated from the folder tree.

| `live.Route` | |
|---|---|
| `Render` | the new page's render function; nil when the URL isn't a page |
| `Ctx` | the context of what runs from then on (the session's when nil) |
| `Redirect` | with `Render` nil, the URL the browser loads (the URL itself when empty) |
| `Updates` | for a patch: an instance kept for a tag whose props are a key takes the value in its `Update` method before it renders |

### Patches and Navigations

`s.Navigate(route, patch)` returns what changed, as an event does. As a
**patch**, the instances the new page renders where the old one did stay
mounted, their props set from its tags, and `Updates` reach their `Update`
methods. Otherwise every instance unmounts and the new page's mount. The
page itself (`c0`) is the same instance either way, so the client gets only
what changed of its markup — in v2, against statics it already holds.

`Handle` answers the protocol's `navigate` message through the router;
without one, every navigation is a `redirect`, a full page load.

> [!WARNING]
> **The router decides what stays mounted**, not the client asking for a
> patch.

A patch whose route has no `Updates` is a navigation: everything
mounts afresh. An instance whose tag `Updates` names is kept only when an
`Update` method of its takes the value; otherwise it mounts afresh, so its
mount hook sees the new URL. A component that checks in the mount hook whether the
visitor may see what its props name has to check again in that `Update`.

### Failed Navigations

An error — a mount hook's, an `Update`'s, a render's — fails the navigation:
`Navigate` returns it, every instance unmounts, and the page takes no events
until it navigates or joins again; a browser loads the URL itself. A
`redirect` the router asks for is sent only for a path or an `http` or
`https` URL (`ui.LoadableURL`); any other is an `error`.

## Change Tracking {#change-tracking}

Components whose state is all tracked are skipped when nothing they
read changed — see [Change tracking](/ui/stateful#change-tracking). Skipping
is what makes large pages cheap: a thousand row components, one clicked,
renders one. Inside a component that renders again, a loop or branch whose
tracked fields and props are the same keeps its last frame without running
([guarded blocks](/ui/stateful#guarded-blocks)): a thousand-row table under
a title that changed renders the title.

## Verification {#verification}

In tests (`testing.Testing()`) and with `VUKA_LIVE_VERIFY=1`, a session
renders every component it would skip, and every loop or branch it would
keep, and fails the event with an error naming it when the output differs
(a plain field changed, or `Render` read something else); it also checks that frames sharing a fingerprint render the
same statics. `VUKA_LIVE_VERIFY=0` turns it off; `live.Verify` is the
default for new sessions.

## Performance Numbers {#numbers}

Go benchmarks in ui's `live/bench_test.go`, on an M1 Pro (10 cores),
verification off; bytes are the JSON of the reply. The table compares the
two protocol versions:

| | v1 | v2 |
|---|---|---|
| 1000-row table, one component, one cell per event: bytes | 121,753 | 89 |
| — server time per event | 1.37 ms | 2.0 ms |
| 1000 row components, one row per event, rows with tracked state: bytes / time | 182 / 93 µs | 63 / 105 µs |
| — the same rows with plain state | 182 / 1.66 ms | 63 / 2.9 ms |
| a page of 100 counters, one clicked: bytes / time | 154 / 65 µs | 62 / 102 µs |

Guarded blocks, v2 only, measured on a busier machine than the table above
(main's 1000-row table took 2.25 ms there): `BenchmarkGuardTable`, a
1000-row table in one component under a title.

| | guarded | unguarded |
|---|---|---|
| the title changes: bytes / time | 65 / 27 µs | 63 / 2.2 ms |
| a cell changes, so the rows render: bytes / time | 89 / 2.3 ms | 89 / 2.1 ms |

A kept block costs the comparison of its deps and nothing for its rows: the
diff skips the kept frame by identity. A block that renders again costs a
walk of what it built, to see that it can be kept, about 5–10% of its render.

### Embedded pages {#embedded-numbers}

The same pages as a host framework's embedded pages (`vuka/embed`), driven
through the same sessions, from `embed/parity_bench_test.go` (the counter, a
1,000-row table under a title, and a page of 100 links shown by every page).
Allocations, bytes and heap are deterministic; times wait for a quiet machine
(`benchstat -count 10`), so none is given. Embed's state is the host's: the
engine keeps it as JSON, the bridge keeps the struct of a page being used, and
the engine renders by the fields that changed.

| | full vuka | embed |
|---|---:|---:|
| counter click: allocs / B/op | 69 / 3,652 | 72 / 4,005 |
| 1,000 rows, the title changes: allocs / B/op | 75 / 4,011 (guarded) | 75 / 4,121 |
| the same, unguarded: allocs | 36,416 | n/a: always kept |
| a cell changes: allocs / B/op | 36,463 / 1.87 MB | 4,813 / 635 KB |
| patch bytes: counter, title, cell | 62, 62, 89 | 62, 62, 89 |
| join of the 1,000-row page: bytes / allocs | 80,032 / 36,548 | 83,038 / 30,809 |
| heap per joined session: counter / table | 3.6 KB / 265 KB | 3.8 KB / 22 KB |
| heap per joined session, the shared nav: idle / after two clicks | 3.5 KB / 3.6 KB | 3.8 KB / 3.9 KB |
| one broadcast to 100 sessions of a 100-row page: allocs / B/op | 328,873 / 18.3 MB | 260,513 / 13.0 MB |

The same page and events give the same HTML and the same patches, byte for byte, on both sides, after idling and after sleeping (`embed/parity_output_test.go`), so the lower rows are saved work, not missing work. An embedded table page's heap is small because the engine holds the page's
state once for every page that shows the same and its render tree once; a
Go page holds one closure per keyed handler. Where embed is over (the counter's
bytes, the title change, the idle page's fixed cost) is listed in
[the embedding guide](../guide/embedding.md#known-gaps-v2-29-0-in-progress).

A v2 render builds a tree instead of a string, so a component that renders
again costs about 1.5× the CPU of v1; skipping tracked components is what makes large
pages cheap, and v2 makes the replies small.

The benchmark's 5,000 joined sessions of a page of about 25 instances hold 29 KB
of heap per session: the session alone, with no socket, request or app data.

A whole process costs more. A production build of `examples/loadtest` in web (a
25-instance dashboard over Postgres, one event per user per 5 seconds, a Postgres
query per tile and list; server, client and database on one 10-core M1 Pro shared
with other work, server `GOMAXPROCS=4`):

| Sockets | Events/s | p50 | p99 | Process memory per socket |
|---|---|---|---|---|
| 1,000 | 200 | 1.9 ms | 12 ms | 264 KB |
| 5,000 | 1,000 | 1.3 ms | 43 ms | 239 KB |
| 10,000 | 2,000 | 0.8 ms | 7 ms | 241 KB |

p99 varied a lot between runs on this shared machine, up to 100 ms at 10,000
sockets and 369 ms in one 1,000-socket run, with the time inside database calls;
treat these as a rough guide.

An idle socket holds about 162 KB, or 148 KB with `web.LiveTrimAfter` set, which
releases an idle page's shadows until its next event (one run each). It's off by
default: the gain is modest, a mistake in it would be a silently wrong update, and
it hasn't yet run on a real page. On the active page, 91 KB per socket is live heap: about 45 KB the
session, 7 KB the app's rows, 8 KB socket buffers, the rest the request and
socket. Go's GC headroom and about 40 KB of goroutine stacks make up most of the
rest. See `examples/loadtest`'s README for running it. These figures are of an older measurement, with 8 KB of socket buffers and 40 KB of stacks a page; [Running at Scale](/web/running-at-scale) has what a page costs now and the options that lower it.

## Known Limits {#known-limits}

- A live component re-renders with its whole page on every event,
  unless its state is all tracked; the reply is still only what
  changed. Inside it, a loop or branch reading only tracked fields and
  props that compare keeps its frame; one reading anything else, or inside
  a loop, renders. A row of a loop renders with its loop: a table where one
  cell changes renders every row, unless the rows are components.
- [Handler ids](/reference/live-protocol#handler-ids) go by the nearest `key`:
  an item's insertion leaves the others' ids alone, and a click raced by a patch
  reaches its item or fails as a no-handler error. A list without keys still
  counts in render order: inserting an item changes the ids after it, which
  travel as changed dynamics, and a click sent just before the patch can name
  another item's handler. Give items with handlers a key.
- Inside a key, handlers count in render order: a button appearing in a row
  renumbers the ones after it in that row, so a raced click can reach another
  handler of the same row.
- Keys two items of a component's render share, as duplicates in a list or in
  two lists, fall back to position, as the morph does. A raced click on such an
  item fails when the patch changes which items share the key, and the page
  renders twice when it does. Two such items swapping places can't be told
  apart. A state's key and a library's random id still count in render order.
- Token patches keep the common start and end of long markup and replace the
  middle.
- A keyed list's rows stay in the session — in the field, the render it keeps
  and the shadow of what the client holds, with each row's handlers: about
  0.94 KB per row with two handlers, per connection. A list that grows while
  the page is open (a chat, a log tail, infinite scroll) is a
  [stream](/web/streams), whose rows the session drops once their reply is
  written.
- Next: presence and flash messages.
