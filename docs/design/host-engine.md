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
  another URL of the same route remounts (v0 has no update call).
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
  decorator's constant covers the common case); `subscribe` field templates
  are expanded once at mount (no resubscribe-on-change until the event reply
  carries topics); `vuka.State[T]` signals await the manifest's "signal"
  kind.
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
  "templates": [<component declaration>…]   // optional: the build's template components
}
```

`state` declares the fields and their kinds (`string`, `int`, `float`,
`bool`, `any`); a field with `url` binds from the page URL (path or query
parameter) before `mount`, with kind conversion, and joins the page's URL
state. `key` maps onto the engine's `BroadcastKeyer`: `const` is a fixed key
(`""` = shared by URL and props, as in Go), `path` reads the key from state
after each batch's updates.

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
| `unmount` | `{"component", "session"}` | `{}` |

Host → engine:

| method | params | result |
|---|---|---|
| `ready` | `{"manifest": <manifest>}` — first frame after connecting | `{"addr"}` — where the engine is serving |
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

Lifecycle: the SDK spawns the engine, sends `ready`, and supervises it
(restart on crash, `stop` + wait on exit). The engine exits when its socket
peer closes. `--dev` enables the engine's development behaviours (errors in
responses, verbose logs).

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
topics (the SDK expands both into the mount/event responses the protocol
already carries — no protocol change). A computed broadcast key is a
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
