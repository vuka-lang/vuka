# Non-live pages and streamed parts for host apps (W6)

Full vuka has two kinds of page. A live page holds a socket and its instances
(docs/web/live.md). A page with no live part is a document: plain HTML, no
runtime join, and the slow parts of it (`@ui.Defer` on a method, with the
elements that read it) stream into the first response, or are asked for once
the page has loaded (docs/web/parts.md, "How a Part Arrives"). Every embedded
page today is live: the engine mounts it, hands the visitor a token and joins a
socket (or the event stream) whether or not anything on it can change.

This is the design that gives a host page the second kind, with the same
streaming, the same conditions and the same fallbacks, and gives the host a way
to mark a method as a part.

## When a page is live

As full vuka: a page is live when it has an event, browser state (a signal), a
live component (an embedded one with state or events), a form with a method,
presence, a stream, or `@ui.Defer` on a *field* (deferred groups load after a
join). A page with none of these renders once, per request. The embed compiler
decides it from the IR and the schema, as the engine does for a Go page:

- the IR has no `send`, `submit`, `bind`, `js`, `signal`, `stream` or `live`
  call node, and no call of an embedded live component;
- the schema has no event method, no signal or stream field, no deferred
  *field* group, and no `Update`/`Info`/`OnChange` (a page that can be told
  something is live).

`Mount` and the computed methods don't make it live; they run once for the
render. The manifest says it: `"live": false` on the route's component (absent
keeps today's `true`), so a host that can't tell (Python) can say it too.

## What the engine does with a non-live page

1. The route's handler mounts the instance (`mount` call), renders its tree,
   unmounts it (`unmount` call) and sends HTML. No token, no `live.js`, no
   `data-vk-id` attributes, no session kept. Its layouts render the same way
   (a live layout makes the page live: the layout's instance must stay).
2. Events, `Update` and `Info` can't arrive: there is nothing to receive them.
   A form without script posts to the page's own handler as full vuka's plain
   forms do (forms.go), the host's method answering it.
3. A navigation to it, as to any page, is a fetch of the document (a
   `ui.Link` over HTTP); nothing in the runtime needs it joined.

The engine's existing HTTP-only route (the page's first render before a join)
is this path with the token left off.

## Parts

A part is a deferred method and the elements reading it. The host declares them
in the manifest, as a deferred group of fields is declared today:

```json
"parts": {"stats": {"method": "Stats", "bind": ["Region"]}}
```

and the IR marks the elements: `{"t":"part","name":"stats","fallback":<tree>,
"error":<tree>,"body":<tree>}`. `method` is a host method the engine calls with
the `call` (self) frame, with the bindings in `bind` as the arguments' state
(`@ui.Defer`'s bindings: the page's fields the method reads), and the value it
returns is what the body's tree reads under the part's name.

The engine builds a `ui.Parts` set (the one web's Go pages use: `parts.go`,
`ui.Parts`, `resolvePart`) whose loader for each part is the host `call`. That
reuses, unchanged: the fallback in place, the error slot (`ui.Fallback ... error`),
the one-time token and `PartsWindow`, the re-render when the token is lost, the
`no-store`, `Vary: Vk-Parts` and `X-Accel-Buffering` headers, the 1024-page
cap, and cancellation when the visitor leaves. A part's markup failing to
render (a `(T, error)` call in it) shows the same error slot.

### Streamed in the first response

Under the same conditions as full vuka (parts.md): a document load
(`Sec-Fetch-Dest: document` or `iframe`, not a fetch, a prefetch or `HEAD`), a
flushing writer, and a CSP that allows inline script. The shell is written up
to where the runtime's tag would be, flushed, each part written as its host call
returns (a group's together) and moved into its place by one inline script; the
tag and the end of the page follow the last part. Otherwise the page is sent
whole with fallbacks and the runtime asks for the parts (a request of its own,
`Vk-Parts`), as `parts.go` does. A non-live page has no runtime of its own, so
it carries the small parts loader alone (`live.js` is not loaded just for
parts): the same script a Go non-live page ships.

### On a live page

A live page's slow work is a deferred *field* group, loaded after the join
(`load` call; today's behaviour). A deferred *method* on a live page behaves
as full vuka's `@ui.Defer` method on a live page: the part's fallback is in the
first render, the engine runs the method as the group is started (after the
join), and the value arrives as a patch of the part's place, with the same
error slot. So one mark works on either kind, and only the delivery differs.

## The embed side

A part method is marked in Go as a defer field is:

```go
type Dashboard struct {
    vuka.Component
    Region string `vuka:"url"`
}

//vuka:defer Region
func (d *Dashboard) Stats(ctx context.Context) (Stats, error) { ... }
```

`//vuka:defer [fields…]` on a method (read by the generator that reads
`//vuka:layout`, so it works from the overlay or `vuka generate`) names the
fields it reads as its bindings; none means the method reads none. A method
with that directive is a part, not an event or a computed method; it can't take
arguments beyond `ctx`. The page's markup reads it as `{Stats().Open}` inside
`<ui.Fallback for={Stats}>`/`<ui.Await>` as in full vuka (parts.md, "Wrapping
the Part"). `vukatest` and the compile check hold the same rules: reading a
part outside its element, or a part method that isn't a method of the struct,
is an error with `file:line`.

`vuka:check` says, for each page, whether it is live and why (`live: the
event Add`; `not live`), so the choice isn't a guess.

## Order

1. web `internal/hostengine`: the non-live route (no token, no runtime), the
   `ui.Parts` set with host-call loaders, streaming and the parts request, the
   deferred method on a live page.
2. ui `live/host`: the manifest's `live` and `parts`, the `part` IR node and its
   check, the renderer building `ui.Parts` through `CallBridge`.
3. vuka: the IR emit (transpile), the schema's liveness and part methods
   (embed), the directive (generator), `vuka:check`'s report, docs.
4. Python host twin through the same manifest.

Each is its own PR, tested against a full-vuka page with the same parts: the
shell bytes, the order of the parts, the fallback and error slot, the streamed
and the asked-for paths, a page left by the visitor cancelling the method.

## Parity bar

Within ±10% of full vuka on the cases of `embed/parity_bench_test.go`, plus: a
non-live page's first-render bytes carry no runtime, token or ids; its response
time with an unloaded part equals the fallback shell's; a page with ten parts
streams each as its method returns, not after the slowest.

## Known limits of the design

- A non-live page can't show the visitor's own flash after the page has
  streamed (the headers are sent): flash is read before the shell, as full
  vuka's.
- A host with no `call` (the old protocol) can't have parts; the manifest check
  says so.
