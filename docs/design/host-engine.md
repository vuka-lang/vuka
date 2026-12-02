# RFC: the host engine — vuka live pages from other languages

Status: v0 under construction. Python is the first host language.

## The idea

vuka splits into an **engine** and a **host**. The engine owns everything that
scales with viewers: sockets, sessions, render trees, diffing, patch encoding,
broadcast fan-out and shared renders, memoization. The host owns business
logic only: `mount`, `update` and event handlers — pure functions from state
and an event to new state. The boundary is a protocol, not an API, so a host
can be Go (in-process, as today), Python, or PHP, and the engine's performance
work applies to all of them identically: render, diff and fan-out cost the
same in every language, because they never leave the engine.

Templates never run in the host. The vuka compiler emits a **template IR**
beside its Go backend, and the engine renders the IR against host-returned
state. A host handles *events*; it never renders, never diffs, and is never
called per viewer — one broadcast event is one host call plus N engine-side
deliveries.

The engine is invisible. A host app is one command in dev and one deployable
in production. For Python: the SDK package bundles the engine binary; the
user runs `python app.py` and the SDK supervises the engine as a child over a
unix socket (an in-process c-shared build is a later option behind the same
protocol).

## v0 scope

One routed live component per page, written in the host language, rendered
from IR, updated over the live socket, with broadcasts and shared broadcast
renders (`key`). Engine-held state. Explicitly out of v0: embedded live
components, islands, streams, uploads, presence, forms machinery beyond field
collection, JS command chains, SSR, memo for host components, the compiled
host dialect. The engine's existing resume works unchanged (state is
engine-held, so a parked session carries it).

---

## Template IR v0

The compiler (`vuka` CLI) parses `.vuka.html` exactly as it does for Go and
emits, for a host build, a JSON document per component. The IR mirrors the
engine's tree model: statics interleaved with dynamics, `len(statics) ==
len(dynamics) + 1`, so the engine renders straight into its native tree and
every downstream feature (fingerprinted statics, diffing, token patches,
interning) applies untouched.

A **tree**:

```json
{"s": ["<div class=\"", "\"><p>", "</p></div>"], "d": [<dyn>, <dyn>]}
```

A **dynamic** is one of:

| node | shape | meaning |
|---|---|---|
| value | `{"t":"v", "p":["user","name"], "esc":"text"}` | state value by path; `esc` is `text` (HTML-escape), `attr` (attribute-escape) |
| concat | `{"t":"cat", "parts":[<value-or-literal>…]}` | string concatenation (class/style merges compile to this) |
| if | `{"t":"if", "c":<cond>, "then":<tree>, "else":<tree-or-null>}` | branch, each arm a tree |
| for | `{"t":"for", "over":["items"], "as":"it", "key":["id"], "tree":<tree>}` | list; renders the engine's tree-list with per-item keys (`key` null → index keys) |
| send | `{"t":"send", "event":"Add", "on":"click", "args":[<value-or-literal>…]}` | an event binding: the engine renders its native call attribute for this session/instance; `on` names the DOM event (default `click`; the compiler derives it from the attribute, `onInput` → `input`); args are resolved at render time |
| submit | `{"t":"submit", "event":"Save", "on":"submit"}` | a form-submit binding: the engine collects the form's fields and delivers them as the event's single object argument |
| slot | `{"t":"slot"}` | a layout's alone: where the page it wraps (or the next layout of the route's chain) renders — see the layouts clarification below |

A **value-or-literal** is `{"p":[…]}` (a path) or `{"lit": <json>}`. A
**cond** is a path (JSON truthiness: `false`, `null`, `0`, `""`, `[]`, `{}`
are false) or `{"op":"eq"|"ne", "l":<value-or-literal>, "r":<value-or-literal>}`.

Paths resolve into the component's state object. Inside a `for`, a path whose
first segment equals the loop's `as` name resolves into the item; everything
else resolves into the state as usual. Loops nest; inner `as` shadows outer.

A template feature outside this table is a compile error for a host build,
naming the construct and the v0 limitation — never silent miscompilation.

Clarifications resolved during M1 (the engine implements these; emitters and
SDKs must match):
- A cond path may be written bare (`["open"]`) or as `{"p":["open"]}`; the
  bare array is canonical.
- `for.key` resolves relative to the item; without a key, or when an item
  lacks one or keys repeat, items pair by position.
- `send`/`submit` nodes sit between a start tag's attributes and render the
  whole attribute; events must appear in the manifest's `events`; every path
  must start with a declared state field or an enclosing loop's `as` name;
  if/for bodies must be balanced markup; no dynamics inside script, style,
  comments or unquoted attribute values; elements close in order.
- Values render as: null → nothing; lists/objects → JSON text; attribute
  values get the same URL/CSS sanitising Go components get for the
  surrounding tag and attribute.
- Manifest `"v"` is required; returned state may hold only declared fields
  of the declared kinds (null allowed).
- URL binding: a path parameter wins over a query parameter of the same
  name; a missing parameter leaves the host's default; a bad path parameter
  is a 404, a bad query parameter a 422 with field errors; navigating to
  another URL of the same route remounts unless the host declared the
  `update` cap (see "Caps: update and resubscribe" below).
- An absent `key` never shares (implemented as a unique per-instance key);
  query-bound URL fields block shared renders, the engine's existing rule
  for Go pages — path-bound fields don't.
- The protocol `session` is a random id per mounted instance, kept across
  resume; `unmount` is fire-and-forget and bridges must not modify the
  state they are given.
- Protocol framing, resolved by the serving implementation: a request frame
  is `{"id", "method", "params"}`; a frame without `method` is a reply
  (`{"id", "r"}` or `{"id", "err"}`) — ids are per sender. The manifest file
  is authoritative when given; a manifest in `ready` must then match it.
  `ready`'s reply `addr` is the bound host:port. Frames are capped at 64 MiB
  and any framing violation closes the connection. Engine exit statuses:
  0 after `stop`, socket close or SIGINT/SIGTERM; 1 on a failed `ready`;
  2 on usage errors. The `stop` reply is sent only after shutdown completes
  and every mounted instance's `unmount` went out. Error codes beyond the
  host's own: `not_ready`, `already_ready`, `stopping`, `bad_params`,
  `ready_failed`, `unknown_method`, `internal`.
- v0 SDK limits that follow from the protocol: a computed `key(self)` method
  is not supported yet (the manifest carries `const` or a state `path`; the
  decorator's constant covers the common case); `vuka.State[T]` signals
  await the manifest's "signal" kind. `subscribe` field templates are
  re-expanded after every call once the engine takes `resubscribe` (below);
  against an engine without it they are expanded once at mount.
- Layouts (vuka-lang/web#164): a host app's layouts are templates
  compiled like pages (`vuka ir -layout`, `transpile.EmitLayoutIR`), where
  `{children}` compiles to the slot node `{"t":"slot"}` — the one node a
  layout adds to the IR. The slot renders between tags, exactly once,
  outside any `if` or `for` (E0319 in the compiler; a manifest error in
  the engine), and only in a layout's tree. The manifest's top-level
  `"layouts": [{"name", "ir"}]` declares them (names: letters, digits,
  `_`, `-`, `/`); a route's `"layouts": ["site", "admin"]` is its chain,
  outermost first, each declared, none twice.
- Layouts are stateless in v1: no state, events (a `send` or `submit` in
  a layout is E0317 / a manifest error) or host calls of their own. A
  layout reads the state of the page it wraps by bare paths, so every
  field it reads must be one each component it wraps declares (a manifest
  error naming the route, the layout and the field). The page's instance
  renders the whole chain as nested trees — the slot's dynamic is the
  next tree in — against its state, again on every render of the page
  (an event, an info, an update), so the layouts' statics are
  fingerprinted and sent once as a page's are and a patch carries only
  what changed, the layouts' values included. Layout persistence across
  navigations (Go's kept layouts) and layouts with state, a load step or
  events come later. A layout renders inside the engine's document (the
  `<body>`), not as the document.
- Guards (vuka-lang/web#164): a route's `"guards": ["signed_in", …]` are
  host guards, asked in order before its page mounts — on its request, its
  live join and every navigation to it, as a Go page's `GuardOf` runs —
  with the engine → host `guard` call (table below). The first that
  doesn't pass answers: `{"redirect": url}` is a 302 over HTTP and a
  redirect reply to a live navigation or join; `{"error": {"code",
  "message"}}` is the engine's error page — `not_found` 404,
  `unauthorized` 401, `bad_request` 400, any other code 403 — and a live
  navigation to it is the browser's to load (it gets that page). An `err`
  frame is the page's error, as a failed `mount`'s is. A result that is
  none or more than one of `ok`, `redirect`, `error`, or a redirect to a
  URL a script mustn't load (`javascript:`, `data:`, …), is an engine
  error. URL parameters are converted before any guard runs: a bad path
  parameter is still the 404 and a bad query parameter the 422, with no
  guard asked. `guard` carries no `session`: it runs before an instance
  exists; `state` is what the URL binds, as `mount` would get it. A guard
  sees no request headers or cookies in v1.
- Caps: `"guards"` (the host answers `guard`; a manifest whose routes
  name guards from a host without it fails `ready`) and `"layouts"` (the
  engine knows the manifest's layouts and chains; it takes them whatever
  the caps, and the cap in its reply tells the host so). The Python SDK
  declares each only when the app uses it, so an app with neither sends
  the manifest an older engine knows.
- Compiler-side: `cat` carries no `esc` — it appears only in attribute
  values and is attribute-escaped by position. Class lists compile to a
  plain `cat` (no Tailwind-aware utility merging in host builds, v0). An
  attribute with a dynamic value is always written (v0 cannot omit an
  attribute at runtime); literal true/false/nil resolve at compile time. A
  bare `onSubmit={Save}` on a form is a `submit`; with arguments it is a
  `send`. A loop's `key={it}` is the empty path (the item itself); `over`
  resolves in the enclosing scope, so an inner `as` may shadow an outer.

### Template components

A host build's stateless template components are the templates under its
`components` directory, compiled with its pages. Each compiles to a
**component declaration**:

```json
{"name": "components.Card", "params": [{"name": "title", "kind": "any"}], "children": true, "ir": <tree>}
```

`name` is the template's directory and its file's type name, as a Go build
names a component by package and type (`components/order-row.vuka.html` is
`components.OrderRow`); two templates of one name are E0369. Its params
are inferred, as no declaration is needed for them: every name the
template reads that no loop around the read binds, sorted by name, each
with a kind from how it is read — `list` when ranged over, `object` when a
member of it is read, else `any`. `children` is true when the template
holds `{children}`, which compiles to the node `{"t":"children"}`: the
place the caller's content renders. In a component's template `children`
is that place only — a read of it as a value, or a loop item so named, is
E0367.

A component tag compiles to a **call**, a dynamic in text:

| node | shape | meaning |
|---|---|---|
| call | `{"t":"call", "component":"components.Card", "args":{"title":<value-or-literal>…}, "children":<tree-or-null>}` | renders the component's tree against `args`, each read in the caller's scope; `children` is the content between the tags, a tree in the caller's scope |
| children | `{"t":"children"}` | in a component's tree only: where its call's `children` renders; nothing when the call has none |

A tag names a component by `<pkg.Name/>`, or by `<Name/>` from a template
of the same package; anything else is E0365, with the nearest name. A tag
passes every param by name — an attribute's string or `{literal}` is a
literal, a bare attribute `true`, `{path}` a path; `nil` passes none — and
nothing else: a missing, unknown or repeated argument, or a non-null
literal for a `list` or `object` param, is E0366. Content for a component
without `{children}`, or `children={…}` on its tag, is E0367. A
component's own `send`/`submit` nodes bind events of the live component
whose page renders it. Not in this IR: named slots, events passed to a
component, attribute sets, type arguments (E0317); stateful/embedded
children and islands are later milestones.

Scoping: a component's tree sees its args alone — never its caller's
state or loops — and its loops shadow a param of the same name inside the
loop, as loops do in a page. A call's args and its `children` resolve in
the caller's scope at the call, its loops included, wherever the
component renders them; `{children}` inside a call's own `children`
forwards the enclosing component's content. A `key` on a component tag
that a loop's body renders is the item's key, as on an element.

Recursion is allowed when it can stop: a cycle of calls none of which is
inside an `if`, a `for` or another call's `children` is E0368. The engine
caps call depth (64 nested calls), failing the render with an error that
names the component.

Engine-side, a call renders as a tree of its own whose statics are the
component's: one fingerprint per component, so a page showing a component
fifty times sends its statics once, and a children tree fingerprints by
the caller's statics as any branch does. The manifest carries the
declarations in `templates` (below); the engine checks every call against
them at startup — the component exists, the args are exactly its params,
`children` only for one with `{children}`, literals fit kinds — and checks
that a template's `send`/`submit` events, through the templates it calls,
are among the `events` of every live component rendering it.

### Islands

A host build's islands are the browser components of its `islands`
directory — `.ts`/`.js` modules exporting `mount(el, props, ctx)`, React
`.tsx`/`.jsx`, Vue `.vue`, Svelte `.svelte` — each named by its file's
name without the extension, wherever it sits in the directory
(`islands/Counter.ts` and `islands/charts/Sales.vue` are `Counter` and
`Sales`; two of one name are E0381). The vuka CLI builds them as it
builds a Go app's (`vuka islands`, below); a tag naming one places it,
written as a Go page writes an imported component's tag, and compiles to
an **island** node, a dynamic in text:

| node | shape | meaning |
|---|---|---|
| island | `{"t":"island", "name":"Counter", "client":"load", "arg":"…", "props":{"count":<value-or-literal>…}, "events":{"onPick":"Pick"}, "once":false, "fallback":<tree-or-null>, "children":<tree-or-null>}` | renders the host element the browser runtime mounts the island in |

- `client` is the hydration strategy — `load`, `idle`, `visible` (the
  default the compiler writes), `media` or `only` — and `arg` the
  visible strategy's root margin or the media strategy's query (required
  for `media`, refused for the others); `client:visible={"200px"}`,
  `client:media={"(max-width: 600px)"}` on the tag.
- `props` are the island's props by name, each a path the engine reads
  at render (in the scope the tag stands in: the state, an enclosing
  loop's item, a template's params) or a literal. `events` are its
  function props by name, each an event of the live component rendering
  it (in a template, of every component rendering the template, as a
  `send` is): a call of the function in the browser sends the event with
  the call's first argument as the event's one argument (the runtime
  carries it as the event's `data`; the engine passes it as the host's
  `args`). A prop and an event of one name is a manifest error.
- `once` keeps the first render's props. `fallback` shows until the
  component mounts; `children` is the component's own content (its
  slot). Both are trees in the tag's scope.

The engine renders the node as `ui.MountIsland` renders a Go page's
island of the same props, attribute for attribute: `<vk-island
data-vk-s data-vk-island data-vk-client [data-vk-media |
data-vk-rootmargin] data-vk-props [data-vk-once] [data-vk-on-<prop>]…>`,
the fallback, then the content in `<template data-vk-slot>`.
`data-vk-s` is the placement, `host:<owner>#i<n>` — the component or
template owning the tree and the island's place among its islands, the
same on every render (a loop's items share it, as a Go template hole's
do). `data-vk-props` is the props as JSON, each function prop as
`{"$vk":"fn","e":"<prop>"}` (`<prop>` lower-cased, letters and digits)
beside its `data-vk-on-<prop>` handler, the live component's event. The
host element's statics are the node's, fingerprinted once, so a
re-render changing the props patches the props alone: the runtime hands
the mounted component its new props (`update`) and never remounts it, as
for a Go page.

The tag: `<Counter count={count} label="Clicks" onPick={Pick} client:load
once>…</Counter>`, or `<ui.Island><ui.Template fallback>…</ui.Template><Chart …/></ui.Island>`
for a fallback. An undotted tag naming an island is the island, before
any template component of the name. Its attributes are checked against
the props the component declares, read from its own types as a Go page's
imported component's are (Vue `defineProps`/`defineEmits`, React's props
type, Svelte `$props()`, a vanilla `mount`'s props parameter; a component
whose types can't be read isn't checked): a prop it doesn't declare, a
literal of the wrong type, a function prop given anything but an event's
name is E0380, with the nearest name; a tag naming no island (and any
tag with `client:*` or `once` in a build without islands), a strategy
that isn't one, a second strategy, a wrapper holding anything but
`<ui.Template fallback>` and one island is E0379. Not in this IR: server
rendering (`server:defer`, E0317), state props (`vuka.State` given to an
island, which waits for browser signals), an island in a layout (E0317:
layouts are stateless).

`vuka ir -islands dir` places the islands of `dir` (default: the nearest
`islands` directory up from the file). `vuka islands [-o dir] [-dev |
-watch] [-frontend dir] [islands-dir]` builds them as `vuka build` and
`vuka run` build a Go app's — the CLI's own esbuild for `.ts`/`.js` and
`.tsx`/`.jsx` (React's packages from the frontend directory's
`node_modules`), Node or the project's Vite for `.vue` and `.svelte` — no
toolchain of the host's: into `.vuka/islands` (git-ignored) by default,
`manifest.json` and the chunks under `i/` (with `.br`/`.gz` encodings
outside `-dev`), a Go app's built islands' layout, and prints the build
as JSON — each island's name, chunk, adapter, framework, file and props.
`-dev` builds unminified with source maps; `-watch` keeps the directory
built as `vuka run` does a Go app's, islands added or removed found
again, until stdin closes.

## The component manifest

The host declares its app to the engine once, at startup:

```json
{
  "v": 0,
  "name": "app",
  "routes": [{"path": "/", "component": "Index"}],
  "components": [{
    "name": "Index",
    "ir": <tree>,
    "state": {"count": {"kind": "int"}, "category": {"kind": "string", "url": "category"}},
    "events": ["Add", "Save"],
    "key": {"const": ""}            // or {"path": ["room"]}, or absent: never shared
  }],
  "layouts": [{"name": "site", "ir": <tree with one slot>}],  // optional
  "templates": [<component declaration>…],  // optional: the build's template components
  "css": "/srv/app/.vuka/css/app.css",      // optional: the app's stylesheet
  "islands": {"dir": "/srv/app/.vuka/islands"}  // optional: the app's built islands
}
```

A route may also name its layout chain and its guards:
`{"path": "/admin", "component": "Admin", "layouts": ["site"], "guards":
["signed_in"]}` (see the layouts and guards clarifications above).

`state` declares the fields and their kinds (`string`, `int`, `float`,
`bool`, `any`); a field with `url` binds from the page URL (path or query
parameter) before `mount`, with kind conversion, and joins the page's URL
state. `key` maps onto the engine's `BroadcastKeyer`: `const` is a fixed key
(`""` = shared by URL and props, as in Go), `path` reads the key from state
after each batch's updates.

`css`, when present, is the path of the app's stylesheet: a file the host
keeps built, absolute or relative to the engine's working directory (an
empty string is an error; no key, no stylesheet). Every page links it as a
Go app's pages link the stylesheet `vuka run` and `vuka build` give them,
under the same rules. Outside development the engine reads it once, at
`ready` (a missing file fails `ready`), and pages link
`/_vuka/app.css?v=<content tag>`, served immutable by that tag and
revalidated by its ETag without it. In development (`--dev`) the engine
re-reads the file when it changes: pages inline it and open pages swap a
new one in without a reload, so a host rebuilding it sends no new
manifest and restarts nothing. The host builds the file with the vuka
CLI's `vuka css` (below), the Tailwind build `vuka run` and `vuka build`
do for a Go app, made callable on its own; the engine never compiles CSS.
Files the stylesheet references with `url()` aren't served by the engine
in v0: that is the static assets clarification's ground (vuka-lang/web#166),
which a later `css` can lean on without changing this key.

`islands`, when present, names the directory the host keeps its islands
built in (`vuka islands`), absolute or relative to the engine's working
directory; `dir` is its one member, and an empty one is an error. Trees
placing islands without it are a manifest error. The engine serves the
directory as a Go app's built islands, under `/_vuka/i/`, and pages
placing islands load the component loader that mounts them. Outside
development it reads `manifest.json` once, at `ready` — a missing one,
or one without an island a tree places, fails `ready` — and serves the
chunks immutable by their content's name, their encodings taken. In
development (`--dev`) it follows the directory as `vuka run`'s: a
rebuilt manifest is re-read and open pages told over the development
socket (the next mount loads the new chunk), chunks are revalidated, and
an island not built yet says so on the page. A host rebuilding its
islands sends no new manifest and restarts nothing.

## Host protocol v0

Transport: a unix domain socket the host SDK owns. The SDK spawns the engine
with `--host-sock <path> --manifest <path>` (plus `--addr`); the engine
connects, and both sides exchange **frames**: a 4-byte big-endian length
followed by one JSON object. Every request carries `"id"` (uint64, unique per
sender); the reply repeats it with `"r"` (result) or `"err"`
(`{"code","message"}`). Requests from both sides may interleave; neither side
assumes ordering between distinct ids. The host may answer out of order.

Engine → host:

| method | params | result |
|---|---|---|
| `mount` | `{"component", "session", "url", "state"}` — state pre-filled from URL bindings | `{"state", "subscribe": ["topic", …]}` |
| `event` | `{"component", "session", "state", "event", "args": […]}` | `{"state"}` |
| `info` | `{"component", "session", "state", "topic", "data"}` | `{"state"}` |
| `update` | `{"component", "session", "state", "url", "params"}` — only with the `update` cap | `{"state"}` |
| `unmount` | `{"component", "session"}` | `{}` |
| `guard` | `{"guard", "component", "route", "url", "params", "state"}` — before a guarded route's page mounts (cap `"guards"`) | `{"ok": true}` \| `{"redirect": url}` \| `{"error": {"code", "message"}}` |

Host → engine:

| method | params | result |
|---|---|---|
| `ready` | `{"manifest": <manifest>, "caps": [...]}` — first frame after connecting; `caps` optional | `{"addr", "caps": [...]}` — where the engine is serving, and the caps it uses |
| `publish` | `{"topic", "data"}` | `{}` |
| `stop` | `{}` — graceful shutdown | `{}` |

State is a JSON object. The engine stores it per session and passes the
current copy with every call; the host returns the full new state (deltas are
a later optimization behind the same method names). The host holds nothing
between calls — host workers are stateless, which is what makes the PHP
lifecycle a non-issue later and lets Python scale workers freely.

An `event` whose handler raises maps to the engine's error reply for that
event (the session keeps its previous state); a failed `mount` is the page's
error response. The engine logs `err` frames with the host's message under
development verbosity.

### Caps: update and resubscribe

`ready`'s params may list `"caps"`, the optional parts of the protocol the
host takes. The engine ignores names it doesn't know and replies with the
ones it uses; an engine that predates caps replies without any. A host
that lists none gets exactly the v0 behaviour above, so older SDKs keep
working unchanged.

- **`update`** — a navigation to another URL of the route an instance is
  on (a patch: other path parameters, another query) keeps the instance.
  The engine binds the manifest's `url` fields from the new URL into the
  instance's current state, the same way it does before `mount`: a
  parameter the new URL no longer has removes its field. It then calls
  `update` with that state, the new `url`, and `params`, the route's path
  parameters. The host adjusts the state, and the page re-renders and
  patches. State survives navigation within a route, as it does for Go
  pages with an `Update`. A parameter that doesn't convert fails the
  navigation before the host is called. That failure, or an `err` reply,
  leaves nothing mounted, and the browser loads the URL and gets the
  route's own 404 or 422. Navigating to a different route always mounts
  the new route's component. **Without the cap** (remount fallback), the
  instance is unmounted and mounted afresh, its `mount` seeing the new URL.
- **`resubscribe`** — the results of `event`, `info` and `update` may carry
  `"subscribe": ["topic", …]`, which replaces the instance's topics: the
  engine subscribes it to the new ones and unsubscribes it from the ones
  it no longer lists. An empty list unsubscribes it from everything; if
  `subscribe` is absent, the topics stay as they are. `mount`'s
  `subscribe` is unchanged. An SDK re-expands its `subscribe="room:{room}"`
  templates after each call and sends the list when it changed. For
  `update` it sends the list whenever there are templates, because the
  engine rebound the URL fields before the call and so knows topics the
  sent state can't show. **Without the cap** the engine ignores
  `subscribe` in these results, and the topics stay the ones `mount`
  listed.

```json
→ {"id": 1, "method": "ready", "params": {"manifest": {…}, "caps": ["update", "resubscribe"]}}
← {"id": 1, "r": {"addr": "127.0.0.1:8000", "caps": ["update", "resubscribe"]}}
← {"id": 9, "method": "update", "params": {"component": "Room", "session": "9f2c…",
   "state": {"room": "b", "items": [{"id": 1}]}, "url": "/rooms/b?tab=all", "params": {"room": "b"}}}
→ {"id": 9, "r": {"state": {"room": "b", "items": []}, "subscribe": ["room:b"]}}
```

(→ host to engine, ← engine to host; ids are per sender.)

Lifecycle: the SDK spawns the engine, sends `ready`, and supervises it
(restart on crash, `stop` + wait on exit). The engine exits when its socket
peer closes. `--dev` enables the engine's development behaviours (errors in
responses, verbose logs).

## Endpoints

A host app serves plain request/response routes beside its live pages —
a JSON API, a file export, a webhook — under the `endpoints` capability
in `ready`'s `caps`. Nothing renders and nothing is kept between calls.

The manifest declares them: `"endpoints": [{"method", "path", "params"}]`.
`method` is GET, POST, PUT, PATCH or DELETE (a GET answers HEAD too, its
body dropped); `path` has a route's segments; `params` gives path
parameters a kind (`string`, `int`, `float`, `bool`; `string` when not
listed), converted as a page's URL bindings are.

Engine → host, one call per hit:

| method | params | result |
|---|---|---|
| `request` | `{"endpoint", "method", "url", "params", "query", "headers", "body"}` | `{"status", "headers", "body"}` |

`endpoint` and `method` are the declared path and method; `url` the path
and query as sent; `params` the converted path parameters; `query` each
query parameter's values (`{"q": ["a", "b"]}`); `headers` the allowlisted
request headers by lower-case name, several values joined by `", "`. A
body, request's or response's, is `{"kind": "json", "data": <value>}`,
`{"kind": "text", "data": "<string>"}` or `{"kind": "base64", "data":
"<standard base64>"}`, absent when there is none.

Clarifications resolved with the first implementation (engines and SDKs
must match):
- Request headers: Accept, Accept-Language, Content-Type, If-Match,
  If-Modified-Since, If-None-Match, If-Unmodified-Since, Referer,
  User-Agent, X-Requested-With — nothing else. Cookie, Authorization and
  proxy headers stay with the engine (identity is a later capability).
- Request body kind: `json` for application/json and `*/*+json` (a body
  that isn't JSON is a 400, no call); `text` for text/*,
  application/x-www-form-urlencoded, application/xml and
  application/javascript when the bytes are UTF-8; else `base64`.
- Response: `status` 200–599 (absent: 200); `headers` only
  Cache-Control, Content-Disposition, Content-Language, Content-Type,
  ETag, Expires, Last-Modified, Location (with 201 or 3xx), Retry-After
  and Vary; no body with 204 or 304. Content-Type defaults by the body's
  kind: application/json, text/plain; charset=utf-8,
  application/octet-stream. A response breaking these is refused: a 500,
  logged.
- Bodies are capped at 1 MiB (decoded bytes) each way: a larger request
  is a 413 without a call (a Content-Length over the cap is refused
  before reading); a larger response is refused. No streaming in this
  version.
- A path parameter that doesn't convert is a 404 without a call. An
  `err` reply maps by code: `bad_request` 400, `unauthenticated` 401,
  `forbidden` 403, `not_found` 404, `conflict` 409, `invalid` 422 (the
  message is the response's), `unknown_method` 501; any other code is a
  500 whose message shows only in development — as event errors.
- A host that didn't declare `endpoints` still has its endpoints routed;
  the engine answers them 501 and never calls it.
- A GET endpoint may not take a page route's paths, nor two endpoints of
  one method each other's (paths compared with parameter names ignored):
  manifest errors.
- Endpoints are app routes: the engine's cross-origin protection refuses
  a browser's cross-site POST, PUT, PATCH or DELETE; requests that carry
  no Origin (scripts, servers) pass.
- Python: `@vuka.get(path)` (`post`, `put`, `patch`, `delete`) on module
  functions, collected at load. Arguments bind by parameter: a path
  parameter by name (its annotation its kind), `vuka.Request` the
  request, `body` (or a dataclass annotation) the body, anything else a
  query parameter; a value that doesn't convert is `invalid`. The return
  value is the response: `vuka.Response(status, body, headers)`, `None`
  (204), `bytes`, `str` or a JSON value.

## Engine-side shape (vuka-lang/ui, vuka-lang/web)

The ui module gains **host components**: a component implementation whose
state is a JSON object, whose `Render` executes IR into the native tree, and
whose mount/update/event/info delegate to a `HostBridge` interface (the
protocol client lives in web; ui stays transport-free, and tests drive the
bridge in-memory). The session machinery treats a host component as it does
any component: it participates in diffing, URL state, broadcasts, and —
via the manifest's `key` — shared broadcast renders. The engine serving
binary lives in vuka-lang/web and is what the Python wheel bundles.

## Python SDK v0 (vuka-lang/python, phase 2)

A page is one `.vuka.html` file — the component above its markup, as in Go.
In a host language the component lives in a `<script lang="…">` block, the
file's first element, at most one: the closing tag is a hard delimiter (no
header-end heuristics in an indentation-significant language), the `lang`
attribute makes the file self-describing, and the shape is Vue SFC's, so
editor grammars and LSP virtual-document patterns already exist for it. A
`<script>` without a host `lang` stays a browser script; Go pages keep the
bare header unchanged. The markup grammar is identical in every language:
same parser, same IR.

```html
<!-- pages/index.vuka.html -->
<script lang="python">
import vuka

@vuka.live("/", key="", subscribe="counts")
class Index(vuka.Live):
    count: int = 0
    category: vuka.Url[str] = "all"

    def add(self, n: int):
        self.count += n
</script>

<div>
  <p>{count}</p>
  <button onClick={add(1)}>Add</button>
</div>
```

The surface is three nouns. `@vuka.live(path, key=…, subscribe=…)` on a
`vuka.Live` class is the Python spelling of vuka's decorator idiom — the
same visual grammar as Go's `@ui.` page decorators — validated when the
decorator runs. The path may be omitted to take the folder route
(`pages/index.vuka.html` → `/`).

Fields carry Go's role vocabulary by marker, since Python has no
exported/unexported distinction: a plain annotated field is server state
(the unmarked default — in the state object, mutated by handlers);
`vuka.Url[T]` is server state bound from the URL, joining the page's URL
state; `vuka.State[T]` is a browser signal (`ui.State[T]`) — rendered once
as its initial value, then browser-owned with no round trip, excluded from
the host state object, and a handler reading it is a startup error, as in
Go. Signals for host components land in milestone 2 (manifest state kind
"signal", an IR declaration for the initial value); `vuka.Prop[T]` is
reserved for the embedding milestone. `vuka.Url[str]` marks a URL-bound field, named by
the attribute, default on the right (`Annotated[str, vuka.url]` underneath).
`subscribe` declares the page's topics: a literal, a tuple, or a template
over the page's own fields (`subscribe="room:{room}"`), checked at startup
and re-evaluated when the fields change, so a URL patch resubscribes;
`self.subscribe(...)` in `mount` stays as the escape hatch for computed
topics (the SDK expands both into `mount`'s result, and into the results
of `event`, `info` and `update` under the `resubscribe` cap). An optional
`update(self)` hook runs on a same-route URL patch (the `update` cap),
the `Url` fields already rebound; without it the state passes through. A computed broadcast key is a
`key(self)` method — the same ladder as Go, with decorator-key-plus-method a
startup error, mirroring E0316. `Subscribe` is likewise a candidate word for the Go
embed literal's reserved vocabulary, keeping one vocabulary across hosts.
Public methods are the events, resolved from the markup's `send` holes with
startup did-you-mean; `vuka.publish(topic, data)` broadcasts from anywhere.
The header is loaded as a real module with line offsets preserved, so
tracebacks and editors point into the `.vuka.html`.

The SDK derives the manifest from the classes and the compiled IR, spawns
the bundled engine, and serves events from a worker loop; handlers mutate
`self` and the SDK serializes the fields back as the new state. Startup is
the compile step: building the manifest compiles the templates with the
bundled vuka binary and cross-checks them against the classes — an event
with no method, a non-string `key`, an unbindable `Url` kind are boot
errors with the template's file:line and did-you-mean. `python app.py` is
the whole developer story.

Styles follow the Go convention: `app.css` beside the script, else
`styles/app.css`. The SDK builds it with the bundled CLI —
`vuka css -o .vuka/css/app.css [-minify] -source <pages>/**/*.vuka.html
-source <layouts>/**/*.vuka.html -source '**/*.py' -not <hidden folders and
virtualenvs> app.css` in the app's folder — once at startup (minified
outside development; a failure is a startup error), and the dev loop
again whenever the stylesheet, a `.css` beside it, a page, a layout or a
module changes; the manifest's `css` names the output. `vuka css` compiles
with the Tailwind CLI when the stylesheet imports `tailwindcss` — found
where `vuka run` finds it for a Go app (`tailwindcss` on PATH, the
standalone binary under its release name, or the project's
`node_modules/.bin`), never downloaded or bundled — and copies a stylesheet
without that import as it is, needing no Tailwind at all.

Islands follow the Go convention, in the folder beside `pages/`:
`islands/Counter.ts` is `<Counter/>`. The SDK builds them with the
bundled CLI — `vuka islands -o .vuka/islands [-dev] islands` in the
app's folder — once at startup (minified outside development; a failure
is a startup error), compiles the pages with `vuka ir -islands islands`,
and names the output in the manifest's `islands`. The dev loop watches
every file of `islands/`: a change builds them again and recompiles
every page against them (a tag may name a prop the island no longer
has), the engine following the built folder without a restart; a failed
build prints and keeps the last good one. A function prop names a method
of the page, which gets the call's first argument.

## Milestones

1. **M1 — walking skeleton**: IR emit (vuka) + host components (ui) + an
   in-memory Go test host proving mount → render → event → patch end to end,
   engine-side, with the engine's existing live tests' rigor.
2. **M2 — the serving binary + Python SDK**: `cmd` in web speaking the
   protocol over the socket; the Python package; a counter and a broadcast
   feed as the example app; an end-to-end test driving the real socket.
3. **M3 — distribution and proof**: wheels bundling the engine per platform;
   the three-language fixture benchmark (engine columns identical, handler
   column honest).

## Conformance

The protocol and IR documents above are the spec. Every behaviour stated here
gets a fixture test engine-side (M1) that a host SDK must pass against the
real socket (M2); the suite grows with the spec and is what keeps future
hosts — and a future engine implementation — honest.
