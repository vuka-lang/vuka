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
components, islands, uploads, forms machinery beyond field collection,
SSR, memo for host components, the compiled host dialect. (Streams and
presence have since joined it as caps: see Caps: streams and presence;
JS command chains and browser signals too: see "Chains and signals"
below; and the forms machinery: see "Forms".) The engine's existing resume works unchanged (state is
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
| value | `{"t":"v", "p":["user","name"], "esc":"text"}` | state value by path; `esc` is `text` (HTML-escape), `attr` (attribute-escape) or `html` (written as is: a field of kind `html` only, see "Expressions and attributes") |
| expr | `{"t":"expr", "x":<expr>, "esc":"text"}` | an expression's value where it stands; `esc` is `text` or `attr`, as a value's |
| concat | `{"t":"cat", "parts":[<value-or-literal>…], "classes":true}` | string concatenation (class/style merges compile to this); with `classes`, a class list with toggles; with `"merge":"tailwind"`, a class list `class={a, "b"}` merged as `ui.MergeClasses` (see "Class lists" below) |
| attr | `{"t":"attr", "name":"disabled", "x":<expr>, "omit":true}` | an attribute whose value decides whether it is written, between a start tag's attributes |
| style | `{"t":"style", "style":<expr-or-null>, "props":[{"name":"--w", "x":<expr>}]}` | an element's style attribute with `style:prop={v}` properties set over it |
| if | `{"t":"if", "c":<cond>, "then":<tree>, "else":<tree-or-null>}` | branch, each arm a tree |
| for | `{"t":"for", "over":["items"], "as":"it", "index":"i", "key":["id"], "tree":<tree>}` | list; renders the engine's tree-list with per-item keys (`key` null → index keys); `index` (optional) names the item's position, 0 first, which paths starting with it read; `as` is `"_"` for `for i := range items`. **Loop over a count** (Go's range over an integer): `{"t":"for", "count":<operand>, "as":"i", "tree":…}` has `count`, a path, a literal or an expression, in place of `over`: the tree renders for 0 up to the count, `as` (when not `"_"`) the number, keyed as a list's items by `key` (`[]` for the number). A zero or negative count renders nothing; a count that is no whole number fails the render, as does one beyond 1,000,000 iterations. A loop that names only its index over a path whose Go type the compiler knows (a list, or a whole number) is written as a `count` (the list's `len`, or the number), so `key={i}` keys by the number as a Go shape's does; of unknown type it stays an `over` path. A loop with `as` `"_"` over an `over` path that holds a number counts too (the compiler can't tell an integer field from a list by its path); with an item named it is "not a list". The compiler writes `for range 4`, `for i := range n * 2`, `for range len(xs)` with `count`, and a range over a path as `over` |
| let | `{"t":"let", "name":"n", "x":<expr>, "set":true}` | a statement binding a name where it stands (`n := x`), for the rest of its tree and the trees inside it; with `set` it changes the nearest `n` already bound (`n = x`, `n++`), in whichever tree binds it; renders nothing. A tree's lets end with it, as a block's names do. The value is computed where the node stands |
| send | `{"t":"send", "event":"Add", "on":"click", "args":[<value-or-literal>…]}` | an event binding: the engine renders its native call attribute for this session/instance; `on` names the DOM event (default `click`; the compiler derives it from the attribute, `onInput` → `input`); args are resolved at render time |
| submit | `{"t":"submit", "event":"Save", "on":"submit"}` | a form-submit binding: the engine collects the form's fields and delivers them as the event's single object argument |
| slot | `{"t":"slot"}` | a layout's alone: where the page it wraps (or the next layout of the route's chain) renders — see the layouts clarification below |
| upload | `{"t":"upload", "field":"avatar", "class":"photo"}` | an upload field's control, between tags: the engine renders the file input a Go form's `ui.File` field renders — see "Uploads" below; `class` optional |
| stream | `{"t":"stream", "p":["messages"]}` | a stream's container attributes, last among its start tag's: the batch of the stream's queued operations (see Caps: streams and presence) |
| rows | `{"t":"rows", "over":["messages"], "as":"m", "key":["id"], "tree":<tree>}` | a stream's rows, its container's only content right after the stream node: `tree` once per row the batch inserts, one element rendering the row's key in `data-vk-row` |
| js | `{"t":"js", "on":"click", "ops":[[<name>, {<args>}]…]}` | a JS command chain, between a start tag's attributes: the browser runtime's op list, rendered as its `data-vk-js-<on>` attribute — see "Chains and signals" |
| bind | `{"t":"bind", "x":<expr>}` | a binding of the page's signals between tags: the runtime's `<vk-t data-vk-b>`, kept up to date in the browser |
| battr | `{"t":"battr", "name":"hidden", "x":<expr>}` | an attribute binding the page's signals, between a start tag's attributes: its value at render, then `data-vk-b-<name>` |
| show | `{"t":"show", "x":<expr>, "as":"attr"\|"el"}` | the visibility of an element, between its start tag's attributes: the `show=` attribute (`hidden`, `data-vk-v`) or `<ui.Show>`'s `<vk-show>` (`data-vk-show`, `display: contents`) — see "Showing, laziness and forgetting" |
| bclass | `{"t":"bclass", "parts":[<value-or-literal>…], "on":{"selected":<expr>}}` | a class attribute whose `class:name` toggles read signals: the classes that hold at render and the runtime's `data-vk-b-class` |
| temporary | `{"t":"temporary", "of":<value-or-literal>, "tree":<tree>}` | content the browser keeps and the server forgets (`ui.Temporary`) |
| lazy | `{"t":"lazy", "when":<expr>, "tree":<tree>, "loading":<tree-or-null>, "each":true, "seen":true, "bare":true}` | a region rendered when the browser first shows it (`ui.Lazy`) |
| bindvalue | `{"t":"bindvalue", "field":"q", "pace":null}` | `bind:value={q}`: the field's value as the element's and the binding writing it back — see "Element reads and bound fields" below |

An expression (an `expr` node's `x`, an `attr`'s, an operand) may also be
a **url**, a link to a route by name: `{"url": "orders.order", "args":
[<expr>…], "query": {"tab": <expr>}, "path": true}` — Go's `route(…)` and
`routePath(…)`; see "Named routes" below.

A **value-or-literal** is `{"p":[…]}` (a path), `{"lit": <json>}` or an
expression's operation `{"op":…, "args":[…]}`; a `send`'s args may also
hold an element read, `{"el": …}` (below). A **cond** is a path (JSON
truthiness: `false`, `null`, `0`, `""`, `[]`, `{}` are false),
`{"op":"eq"|"ne", "l":<value-or-literal>, "r":<value-or-literal>}`, or an
expression's operation, true by the same truthiness. See "Expressions and
attributes" below.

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
  decorator's constant covers the common case); `vuka.State[T]` fields are
  the manifest's "signal" kind (see "Chains and signals"). `subscribe` field templates are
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
  sees no request headers or cookies in v1. With the `session` cap it
  sees the visitor, read-only (see "Sessions and the visitor").
- Caps: `"guards"` (the host answers `guard`; a manifest whose routes
  name guards from a host without it fails `ready`) and `"layouts"` (the
  engine knows the manifest's layouts and chains; it takes them whatever
  the caps, and the cap in its reply tells the host so). The Python SDK
  declares each only when the app uses it, so an app with neither sends
  the manifest an older engine knows.
- Error pages (vuka-lang/web#168): the manifest's top-level `"errors":
  [{"status": 404, "ir": <tree>}, {"ir": <tree>}]` are the app's HTML
  error pages, what a Go app's `web.ErrorPages` gives. One with a
  `status` (400–599, once each) answers that status; the one without
  (at most one) answers every other. The engine renders a page's for any
  HTML error of the app — a path no route serves (a `GET` asking for
  HTML), a guard's refusal, a URL parameter that doesn't convert, a
  failed `mount` — in its document, with the error's status; without
  one for the status, its built-in page, and JSON stays JSON. The tree
  is compiled like a page's (`vuka ir`, no `-layout`) and reads only
  `status` (a number), `statusText` (the status's text) and `message`
  (what the visitor may read: a refusal's or a `web.Error`'s message; an
  internal failure's own text only under `--dev`, else the status text);
  it binds no events, may call the manifest's templates, and renders in
  no layout (layouts read a page's state, which an error doesn't have).
- Errors and old input at mount: the result of `mount` may carry `errors`
  (a submit's field errors, by control name, `""` for the form's own) and
  `old` (the input a form was sent, by control name: strings, numbers,
  booleans, lists, objects), what a redirect from a form's handler left
  for the page it lands on (cap `"form_errors"`; dropped without it). The
  engine shows them on the page's forms as after a failed submit, in the
  forms having a control they name (else the first form), and fills the
  controls carrying no value of their own: a text-like input, a checkbox
  or radio (`checked` when its value was sent), an empty textarea. A
  submit replaces them; a page showing them is never a shared render.
- Flash messages (vuka-lang/web#168): the results of `mount`, `event`,
  `info`, `update`, `guard` and `request` may carry `"flash": [{"level",
  "text"}, …]`, messages for the visitor that the engine adds as a Go
  handler's `web.Flash(ctx, level, text)` adds them — so they live
  where Go's do: over HTTP (a guard's redirect, an endpoint's 303) in the
  engine's signed `vk_messages` cookie, read and cleared by the next page
  rendering them; on a live connection in its messages, which survive a
  live navigation and are cleared by the first event after a render
  showed them. A message with an empty `level` or `text` fails the call.
  Every tree reads them as the engine's template variable `messages` —
  what a Go template reads from `web.MessagesContext` — a list of
  `{"level", "text"}` by a bare path whose first segment no state field,
  template param or loop variable names (a component declaring a field
  `messages` reads its own). Layouts read it without the pages they wrap
  declaring it; error pages can't. A flash in an `event` shows in that
  event's render; one a page that doesn't read `messages` received shows
  on the next page that does.
- Caps: `"errors"` and `"flash"` (the engine knows the manifest's error
  pages / results' flash; it takes them whatever the caps, and the cap in
  its reply tells the host so). The Python SDK declares `errors` only for
  an app with error pages, and `flash` always.
- Compiler-side: `cat` carries no `esc` — it appears only in attribute
  values and is attribute-escaped by position. A class list compiles to
  a `cat` with `"merge":"tailwind"` (see "Class lists"). An
  attribute with a dynamic value is always written (v0 cannot omit an
  attribute at runtime); literal true/false/nil resolve at compile time. A
  bare `onSubmit={Save}` on a form is a `submit`; with arguments it is a
  `send`. A loop's `key={it}` is the empty path (the item itself); `over`
  resolves in the enclosing scope, so an inner `as` may shadow an outer.

Clarifications resolved for scalar keys and located reads (the engine
implements these; emitters and SDKs must match):
- A `for`'s `"key": []` (present and empty) keys each item by its own
  value — the item IS the identity, a list of strings or numbers. A key —
  at any path, the empty one included — is matched by value: a string,
  number or boolean by that value, any other JSON value by its canonical
  JSON, and a null key makes the whole list pair by position (as an item
  lacking its key member always has). `"key": null` (or absent) still
  pairs by position. A stream's rows are unchanged: their key names the
  stream field's key member and is never empty.
- A `v`, `cat` or `for` node may carry `"at": "file:line"` — the template
  position the compiler read it from. The engine names it in its
  render-error messages; it has no other meaning, and an emitter may omit
  it.
- Rendering a `v` or `cat` is strict about member reads: a path segment
  that reads a member of a string, number or boolean, or a member an
  object does not have, fails the render as a render error naming the
  path, the position (`at`, when the node carries one) and the value's
  type — never a silent empty spot. Reading a member of null (and a null
  value itself) still renders as nothing: null is the host's explicit
  "no value", absence is a mistake. Conditions, loop sources, keys and
  event arguments keep their null semantics.
- In development the engine fails a render whose template variable's
  context call failed, surfacing the host's (located) message as a render
  error; in production the variable stays empty, as before
  (vuka-lang/web#218).

### Chains and signals

An on… attribute holding a chain of `ui.JS` commands — or statements
writing the page's signals and calling its events — compiles to a **js**
node: `{"t":"js", "on":"click", "ops":[…]}`. Each op is `[name, {args}]`,
the command exactly as the Go backend encodes the same chain (ui's
`EncodeJS`; the args in its order), which the engine renders as the
browser runtime's `data-vk-js-<on>` attribute — the runtime is unchanged.
The engine resolves only what a render knows:

- `["push", {"event":"Save", "args":[<arg>…], "before"|"on_ok"|"on_error"|"after":[<op>…], "timeout":ms, "keep":true}]`
  becomes `{"h":"<instance>:Save", "args":[…], …}`, the event checked
  against the component's `events` (a template's pushes, through every
  page rendering it; a layout pushes none). Outside a live session a push
  renders as a Go chain's does there, `["push",{}]`.
- An **arg** (a push's or a `call`'s, a `set_value`'s value, a
  `set_text`'s text) is a value-or-literal resolved at render, or an
  element read `{"$read":<cond>}` the browser makes when the event fires.
- `patch`/`navigate` hrefs and `set_attr`/`toggle_attr` values of URL
  attributes are sanitized as Go's commands sanitize them; a command
  naming an `on…` attribute or `srcdoc` is a manifest error.
- Every other op passes through as written; an op name outside the
  runtime's is a manifest error.

Targets, texts and durations are literals at compile time; `ui.Ref("x")`
needs an element with `ref="x"` in the same template, which renders as
`data-vk-ref`. A step needing a Go value — `Into`, `Options`,
`Optimistic`, a component's `Call` — is E0376.

A **signal** is a component state field of kind `"signal"`,
`{"kind":"signal", "initial":<json>}` (null when absent; no `url`, never a
`key` path). The engine keeps it out of the host state object — mount,
event, info and update never carry it, and a host returning one is an
error. Its key is `<instance>:<field>:1`, as a Go component's state keys
are. Markup reads a signal through an **expr**: `{"lit":…}`, `{"p":[…]}` (a
state path, its value at render), `{"sig":["draft","title"]}` (a signal,
then a path in its value) or `{"op":…, "args":[…]}` with the runtime's
`!`, `neg`, `&&`, `||`, `==`, `!=`, `<`, `<=`, `>`, `>=`, `+`, `-`, `len`.
A **bind** node renders `<vk-t data-vk-b="<expr>">value</vk-t>`; a **battr**
node renders the attribute with its value at render (a bool its presence,
an `aria-*` attribute's `"true"`/`"false"`) and `data-vk-b-<name>`. Every
other node reading a signal's path (`v`, `cat`, `if`, `for`, `send`, `call`
args, a layout) is a manifest error: the server never sees a signal.

Writes are the chain's **state ops**, resolved to the runtime's own:

- `["state_set", {"sig":[…], "v":<value-or-literal>}]` → `{"s", "i"[, "p"], "v"}`
- `["state_toggle", {"sig":[…]}]` → `{"s", "i"[, "p"]}` (a bool signal)
- `["state_inc", {"sig":[…], "by":n}]` → `{"s", "i"[, "p"], "by"}` (a number signal)

The compiler learns the page's signals from its host (`vuka ir -signals
open,tab`). A signal read where the server renders — an `if`, a loop, a
key, a class, an event's or a component's argument — is E0377; a write
that isn't a signal's, or sets one to a value reading another, is E0378.
A server patch renders a signal's initial value again; the runtime puts
the browser's value back, so the browser's value wins.

### Synced, kept, shared, derived and notified signals

A signal declares more than its initial value, as `ui.State` does
(docs/ui/state.md); every key is optional:

```json
"tab":   {"kind":"signal", "initial":"all", "sync":true, "keep":"tab", "shared":true,
          "notify":{"event":"OnTab", "debounce":300}},
"theme": {"kind":"signal", "initial":"light", "scope":"page"},
"total": {"kind":"signal", "from":{"op":"*","args":[{"sig":["count"]},{"sig":["price"]}]}}
```

- **`sync`**: the host reads and writes the signal. It is **one state with
  two replicas**, the browser's and the engine's, every write versioned.
  The browser's dirty writes ride each event (`ui.Event.States`: the
  runtime sends the keys of the signals written since the last reply);
  the engine applies them to its replica of the instance before it calls
  the host. A browser-only write sends nothing. A signal that isn't
  `sync` is the browser's alone and the host never hears of it.
- **`keep`**: the browser stores the value in `localStorage` under
  `vuka:<key>` and starts with the stored value, which wins over the
  rendered one. **`shared`**: its writes reach the page's other tabs
  (`BroadcastChannel`), which apply them as their own. Each `keep` key
  names one field.
- **`scope: "page"`**: one value every component of the page shares by the
  field's name (key `g:<name>`), the browser's alone: it is never `sync`
  and takes no `notify`, as a Go package-level `ui.State` is.
- **`notify`**: the browser calls the declared event with each value it
  writes, on the event path a click takes, paced by `debounce` or
  `throttle` (milliseconds, one of them). The event takes the value as its
  one argument. A write the host makes calls nothing. The event is
  declared in `events` like any.
- **`from`**: a derived signal, an expression of other signals (literals,
  `sig` reads and `!`, `neg`, `&&`, `||`, comparisons, `+`, `-`, `*`,
  `len`) the browser computes and keeps, again when a signal it reads
  changes; the server renders it from the signals' values at render. It
  takes no `initial`, `sync`, `keep`, `shared`, `scope` or `notify`, is
  never written (a state op naming one is a manifest error) and may read
  other derived signals; a cycle is a manifest error naming the path.

**The `signals` cap** (ready's `caps`). With it:

- the requests of `event`, `info`, `update`, `change` and `load` carry
  `"signals": {"tab": "env"}`: the values of the instance's `sync` signals
  that were written, by field; a signal absent holds its manifest
  `initial`. The host reads them as a Go method reads a `ui.State`, as of
  the event that called it. A `mount` carries those of the signals its
  parent handed the instance (a live component's signal props, below)
  that were written: every other signal starts at its initial value.
- the results of `mount`, `event`, `info`, `update`, `change` (not `load`)
  may carry `"signals": {"open": false}`: the host's writes. The engine
  checks each (a signal of the component, `sync`, not derived, of the
  type of its `initial`) before taking the result, as it checks the state.
  A write is versioned and rides the next render's references, which the
  browser adopts as a Go method's write of a `ui.State` is, whatever the
  browser wrote since; the next call carries it as the signal's value.
  A host writing a value the browser already holds still bumps the version.

Without the cap the host sees none of them and its results' `signals` are
dropped; the browser's writes still sync into the engine's replica. A
component with a broadcast `key` shares one `info` call among the viewers
of a group, as it shares the state: the call carries the first viewer's
signals, and a signal its result writes is every viewer's, so a keyed
component's `info` neither reads nor writes signals.

A signal's **reference** in a binding or state op is the runtime's own:
`{"s": key, "i": value, "p"?: path, "sy"?: 1, "ver"?, "sw"?|"bn"?, "k"?, "sh"?,
"w"?, "x"?, "n"?}` — `sy` synced, `ver` the replica's version (`sw` when the
host wrote it, else `bn`, the browser's write number it covers), `k` the
`keep` key, `sh` the shared channel name, `w` the notify push (the pace,
then `["push", {"h": "<instance>:<event>", "args": [null]}]`, the runtime
filling the argument), `x` a derived signal's expression, `n` the field's
name in development. The `optimistic` op passes through, as `ui.JS.Optimistic()`
with no effects: the signal writes before a push in its chain are its
predictions, put back when the push's reply is an error.

**State props** pass a signal to a component (below, "Passing signals").

### Passing signals

A call's argument may be the caller's signal, `{"sig": ["open"]}` (an
operand form beside `p`, `lit` and `op`), to

- a template component's param of kind `"signal"`
  (`{"name": "Show", "kind": "signal"}` in its `params`), whose tree then
  reads and writes `Show` as a signal of its own: a `bind`, a `battr`, a
  `show`, a state op. The call must give each signal param, and a signal
  param takes only a signal handed on whole (a path into its value, `open.panel`, is
  fine); no other param takes one: the server renders its arguments and never
  sees a signal;
- a live component's prop of kind `"signal"` (`"Show": {"kind":"signal",
  "prop": true, "initial": false, "sync": true}`), which may be left out: the
  component then keeps a signal of its own;
- an island's prop, `{"sig": [...]}`, or an expression of signals
  (`{"op": "+", …}`), rendered as the runtime's `{"$vk": "state", …}`
  prop: the island reads the value, follows writes made elsewhere and
  writes back; an expression is read only.

The child's field **is** the caller's signal, not a copy of its value: its
references carry the caller's key (`c1:open:1`), so the runtime keeps one
value and every write, the page's, the child's and the host's, reaches
every element reading it. A param or prop also takes an **expression** over
the caller's signals (`{"op": "!", "args": [{"sig": ["open"]}]}`,
`show={open && size > 1}`): the child reads it as a signal of its own and
sees it follow its operands, but it is read only, so a state op on it, or the
host writing a prop that holds one, is a render error. For a live child the engine answers its host
calls from the caller's replica: the child's requests carry the caller's
written value under the child's prop name, a result of the child writing
the prop is a write of the caller's signal (checked against the caller's
field), and the child's `mount` carries the value too.

**Keyed components.** A component with a broadcast `key` shares one render
and one `info` call across its viewers, so an `info` request carries no
`signals`, and an `info` result that writes one fails the render: signals
are each viewer's own, and a broadcast reads or writes only state.

### Component scripts

A template component may carry a `<script lang="ts">` below its markup, the
script of docs/ui/scripts.md: `component((el, props, ctx) => …)` with
`state('show').watch(fn)`. The compiler writes a **scope** node between its
root element's tag name and attributes,

    {"t": "scope", "name": "ui.dialog", "states": ["Show"]}

which renders ` data-vk-s="ui.dialog" data-vk-st="{…}"`: the component's id
(`transpile.HostScopeID`: its name, lower-case) and its signals by name
(the first letter lower-cased: `Show` is `state('show')`), each the
signal's reference as an island's state prop is (`{"$vk":"state",…}`), so a
script reads, writes and watches the caller's signal under the caller's key.
The names are the component's signal params (and a page's or live
component's own signals); a name that is none is a manifest error. The
markup must start with an element (E0317 otherwise): the script's `el`.

The scripts are built by `vuka islands -templates <dir>` (repeatable) into
the islands directory the manifest's `islands.dir` names: each script's
module under `c/<id>.<hash>.js` and a `scopes` entry of manifest.json, laid
out as a Go app's built component scripts are. The loader the engine serves
imports a module when an element carrying the id renders. A write the
script watches never reaches the host: the watch runs in the browser.

### Showing, laziness and forgetting

- **show** renders between a start tag's attributes. `"as":"attr"` (the
  default) is the `show=` attribute: ` hidden` while the expression doesn't
  hold, and ` data-vk-v="<expr>"` when it reads signals, which the runtime
  follows. `"as":"el"` is `<ui.Show>`'s `<vk-show` start tag: ` data-vk-show`
  and ` style="display: contents"`, or ` hidden`. An expression reading no
  signal is the server's, with no binding; one that isn't a bool at render
  fails the render. `transition=` is a static `data-vk-transition` the
  compiler writes (the JSON of `ui.Fade`, `Scale`, `Slide`, `Animate` with
  constant durations).
- **bclass** is the element's class attribute: the classes of `parts` (a
  `cat` with classes; its toggles of the server's), then each name of `on`
  whose expression holds, and ` data-vk-b-class="[\"class\", {name: <expr>}]"`,
  which toggles the names in the browser and leaves the other classes be.
- **temporary** renders `tree` as a region the browser keeps: it is sent
  whole the first time and whenever the value of `of` is another, which the
  engine compares by content (the host returns its state afresh each call,
  so identity says nothing), and the session drops it from the render it
  keeps. The region sits inside an element of the component.
- **lazy** is `ui.Lazy` rendered by the Go component: the first render has
  an empty region, `aria-busy`, showing `loading` (an empty "Loading…"
  placeholder by default); the browser's init event, sent when `when`
  first holds (and, with `seen`, the region is near the viewport), renders
  `tree`, which stays unless `each`; `bare` leaves showing to the element
  around it. A layout holds none.

`ui.Teleport` and `ui.ShowOnce` need no node: the compiler writes the
`<vk-teleport data-vk-teleport="body" style="display: contents">` element,
and for `ShowOnce` a `<div id="vk-once-<id>" data-vk-once="<key>">` whose
content is an `if` on the key.

### Expressions and attributes

(vuka-lang/vuka#637, #638.) An **expr** is the form signal bindings take
(vuka-lang/vuka#632): `{"lit":<json>}`, `{"p":[…]}` (a state path),
`{"sig":[…]}` (a signal, where signals are allowed) or `{"op":…,
"args":[<expr>…]}` with the runtime's operations `!`, `neg`, `len`, `&&`,
`||`, `==`, `!=`, `<`, `<=`, `>`, `>=`, `+`, `-` — and, server-side only
(a signal's expression, which the browser evaluates, takes none), `can`
(`ctx.can("perm")`, see Context processors), `*`, `/`, `%`, `index`, `list`
and `object`. The compiler writes a
plain path as it always has (a `v` node, a path cond, a path operand) and
anything computed as an expr; the engine evaluates it where it renders:

- Truthiness is the cond's: `false`, `null`, `0`, `""`, `[]`, `{}` are false.
  `&&` and `||` return the operand that decides, as JavaScript's do.
- `len` counts a string's bytes (as Go's), a list's items, an object's
  members; `null` is 0. `==` and `!=` compare JSON values.
- `+` adds two numbers, or joins strings and numbers as text; `-` and `neg`
  take numbers; ordering compares two numbers or two strings. Any other mix
  fails the render with an error naming the operation.
- `*`, `/` and `%` take numbers. JSON has one number type, so two whole
  numbers divide as Go ints do (truncating toward zero, `-7 / 2` is `-3`,
  `%` takes the dividend's sign) and anything with a fraction divides as
  floats; a float field holding a whole number therefore divides as an int.
  A zero divisor, where Go panics, and `%` of a fraction fail the render.
- `index` is `a[i]`: a list's item or a string's byte (a number) at a whole
  number in range, `index out of range [5] with length 3` otherwise (Go's
  panic, as a render error); an object's member by a string (a number is its
  text), `null` when absent, as a map's zero value; `null[k]` with a string
  is `null`. A member read of an index, `rows[1].name`, is `index` of the
  member's name.
- `list` and `object` build a value from their operands (an object's are a
  string key and its value in turn): `[]string{"a", n}`, `map[string]int{"a": 1}`
  and `Row{Name: "x"}` (a struct literal's keys are its field names as
  written). A literal of constants is one `{"lit": …}`.

Where expressions stand:

- **Holes** between tags or in an attribute's value: an `expr` node.
- **Conditions** of an `if`: the operation as the cond.
- **Event arguments** (`send` args) and the parts of a concatenated
  value: an operation as the operand.
- **`name={v}`** on an element: an `attr` node, written as a Go
  component writes an attribute set to a value — `null` or `false` leaves
  it out, `true` writes the name alone, a string or number is its value (a
  URL attribute's sanitized as Go sanitizes it). With `"omit":true`
  (written `name?={v}`) it is also left out when the value is `""` or `0`.
  `aria-*` attributes follow the same rule as Go today, so a true one is
  written bare and a false one left out (vuka-lang/vuka#481 changes both
  at once).
- **`class:name={c}`**: the element's class list is a `cat` with
  `"classes":true`; a toggle is the part `{"lit":"name", "if":<expr>}`.
  Parts without `if` add their words, parts with one set their words on or
  off, in order (so a toggle can switch off a base class), and the words
  on are written once each, sorted — as Go's class map writes them.
- **`style:--name={v}`**: a `style` node, the element's `style` value
  (`null` without one) with each property set over it, sorted by property,
  each value checked as a style value — as Go's `ui.CSSVars` writes it.
- **`innerHTML={field}`**: a `v` node with `"esc":"html"`, its content
  written as is. Only a page's top-level state field of kind `html` (the
  host's mark of markup it trusts: Python's `vuka.Html`) may be; anything
  else is E0385. A plain `{field}` hole on such a field writes it raw too,
  as Go writes a `ui.RawHTML`.

An operator outside the list (bitwise operators, shifts, unary `+` and `^`)
is E0384; a call other than `len` stays E0318.

**Statements** (docs/ui/templates.md, "Go Statements in Markup"): `n := x`
and `n = x` (also `+=`, `-=`, `*=`, `/=`, `%=`, `++`, `--`, on a name a
statement or a loop bound) compile to `let` nodes; a `switch` compiles to
nested `if` nodes, each case's condition the tag `==` each of its values
joined by `||` (a tagless switch's, the case itself), `default` the last
`else` wherever it is written; a `match` whose patterns are literals or `_`
(with `if` guards) compiles the same way. A name a `let` binds is read as a
loop's item is, and a binding is computed where its statement stands, not
where it is first read: a host build takes no lazy bindings, so a call
bound and read in no branch still runs. A statement writing the state
(`n = x` for no bound `n`), several names (`a, b := …`), a switch with an
init statement and a binding of a markup func stay E0317. Engines render attributes and styles
through the Go renderer's own code (`ui.AttrHTML`), so the bytes match a
Go page's.

### Typed markup

(W2 item 7.) A Go host gives each template its struct's type
(`transpile.HostTemplate.Type`, a `transpile.HostType`: a struct's fields
with their Go names, their **wire** names — the JSON names the state holds —
and their types; lists, maps, basic values, and `any` for a type the
compiler doesn't look into). The compiler types every read: a path's first
name from the struct's field or from the loop or statement that bound it
(a loop's item is its list's element, its index an `int` or a map's key a
`string`; a statement's name is its expression's type), each member after
it by the Go field it names. It **writes the wire name** into the IR: markup
says `t.Label`, the IR says `["t","label"]`, so the state, the protocol and
the bytes on the wire are what they were, and a host without types (Python)
compiles names as written, unchecked. A member read by its wire spelling,
in another case or misspelt is E0380 with the Go name suggested (and an
edit, the editor's quick fix and `vuka fix embed-names`); so is a field
that doesn't reach the state (unexported, `json:"-"`) and a member of a
basic value. A member read after an index (`Rows[0].Name`) is the index
operation's key, written the same way. Steps over a computed method's
result run in Go, on the method's Go value, so they stay Go names; they
are checked against the result's type. The embed package builds the type
by reflection when the app builds; the editor and `vuka fix` build the
same from the source (`toolchain/embedimports.HostType`).

### Calls of the host's functions

An expression may be a **call**, a function of the host's code run where
the template renders: `{"call": "app/money.New", "args": [<expr>…],
"then": [{"method": "Format", "args": [{"lit": "TZS"}]}, {"field": "Text"}]}`.
The name is the host's (a Go host's is an import path and a member's name;
a constant or a variable is a call of no args); `then` steps into the value
the function returned, calling a method or reading a field, so the final
value is the expression's. The expression stands wherever an operation does
(a hole, a condition, an attribute, an operand), is the server's alone,
and its arguments are expressions. The engine asks the host with the
**`call`** call (cap `"call"`): `{"name", "args", "then"?, "visitor"?}` →
`{"value"}`, the value as data (JSON), once per call in a render, and a
render calling is personal: a cached page isn't shared. A host that didn't
declare the cap fails the render naming the function. The Go embed package
declares it and runs the call in process, through the registry of the
packages a page's `<script lang="go">` imports. The Python SDK declares it
too: a host not written in Go names the modules a page's markup may call
(`vuka ir -imports`, `HostTemplate.Imports`) and the computed methods of its
page (`-methods`), and the call's name is a module's dotted path and the
member.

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
passes params by name — an attribute's string or `{literal}` is a
literal, a bare attribute `true`, `{path}` a path; `nil` passes none — and
nothing else: an unknown or repeated argument, or a non-null literal for
a `list` or `object` param, is E0366. A param the tag leaves out is
passed `{"lit": null}` by the compiler, as a Go component's field left
out is its zero value, so a call node still carries every param and the
engine's check (the args are exactly the params) is unchanged. A param
named like a Go keyword is read as `name_` in the template (`type_`,
`for_`, which a template couldn't read otherwise); the tag names it as
written, `type="submit"`, and the call's `args` key is the param's,
`type_`. Content for a component
without `{children}`, or `children={…}` on its tag, is E0367. A
component's own `send`/`submit` nodes bind events of the live component
whose page renders it. Not in this IR: named slots, type arguments (E0317); stateful/embedded
children and islands are later milestones.

Scoping: a component's tree sees its args alone — never its caller's
state or loops — and its loops shadow a param of the same name inside the
loop, as loops do in a page. A call's args and its `children` resolve in
the caller's scope at the call, its loops included, wherever the
component renders them; `{children}` inside a call's own `children`
forwards the enclosing component's content. A `key` on a component tag
that a loop's body renders is the item's key, as on an element.

**Declared params.** A host that knows a component's props (a Go struct's
exported fields) passes them to the compiler with their types: `string`,
`int`, `float`, `bool`, `list`, `object` or `any`. The params are then
exactly those — the template reads them by their names and a read of another
name is E0380 — a tag's attribute names one in any case, a literal that
doesn't fit the type is E0366, and a param the tag leaves out is passed the
type's zero value (`false`, `""`, `0`) rather than `null`. The IR a build
emits is the same: `params` carry a name and a kind.

### Markup props

A prop of full vuka's `ui.RawHTML` is a template param of kind `"html"` (a live
component's state field of kind `html` with `"prop": true`). The template
writes it as markup: a hole or `{"t":"v","esc":"html"}` reading it, as it
does a page's field of kind `html`. The call's argument is the caller's trust,
checked when the manifest is decoded: a state field of kind `html` read
whole, one of the caller's own params of that kind, a string literal, or
null, or an expression of those: `+` over trusted operands, and a call of the
component's own method (`{"call":…,"self":true}`, no steps) that the manifest
lists in the component's (or template's) `"html_methods"`, the methods whose Go
result is `vuka.HTML`; anything else (a plain string field, a loop's item, an
operation other than `+`, a method not listed) is an error naming the argument.
The compiler checks the same shape and writes `"html_methods"` on a template
from the template struct's methods.

An `any` param holds an action as it holds any value: a call's argument
`{"slot":{"tree":…,"act":true}}` (see Actions) and the component's `act` node
forward it; the compiler writes the argument for an `any` prop when the tag gives
it an event, a `ui.JS…` chain or statements, and `onClick={ui.On(Prop)}` on an
element as the `act` node.

### Keyed items

A `for` node with a `key` may carry `"keyat": [i, off]`: where the item's key
attribute goes among its root element's attributes, the `off`-th byte of the
item tree's `i`-th static, as a Go page writes `data-vk-key` where `key=` is
written (`<li class="row" key={o.ID} id={o.Ref}>` is `class`, `data-vk-key`,
`id`). Without it the key follows the root tag's name.

### Slots

A component's field that a caller fills with markup is a **slot**
(`vuka.Node`; a func returning one, a scoped slot; a slice of structs holding
slots, a repeated one). The component declares each as a param of kind
`"slot"` (a repeated one is a `"list"`), and the call passes the markup as
the param's argument, an expression:

```json
{"slot": {"tree": <tree>, "let": ["t", "i"]}}
```

The tree is the caller's markup, compiled in the caller's scope with the
`let` names bound like a loop's item; the engine keeps that scope with it,
so its paths, loops, events and signals stay the caller's wherever the
component renders it. A call that leaves a slot out passes `null`; text on
the tag that sets a `Node` field is a slot of that text, escaped. A repeated
slot is `list` of `object`s (the operations of the expressions), each holding
the element's props and its slots:

```json
{"op": "list", "args": [{"op": "object", "args": [{"lit": "Header"}, {"slot": {…}}, {"lit": "Cell"}, {"slot": {"tree": …, "let": ["o", "n"]}}]}]}
```

The component renders a slot with the node

```json
{"t": "cslot", "p": ["Row"], "args": [{"p": ["r"]}, {"p": ["i"]}], "fallback": null}
```

its path the slot (`["c", "Cell"]` for a field of an element a loop ranges
over), `args` the values the caller's `let` names take, in order, and
`fallback` a tree rendered where the slot is `null`. The operation `has`
(one operand, a path) is true when the slot was filled. A cslot renders in
text, as `children` does; a slot's tree must close what it opens, as a
branch's does. White space alone is not content: the compiler leaves such a
slot out of the call.

A live component declares `"slots": ["Actions", …]` beside `"children"`; its
call's arguments for them are slots, which the instance keeps (the latest the
parent rendered) and renders with its own state. They are no state and no
props: the host's `mount`, `event` and `update` calls never carry them, and new
slots alone don't call `update`. The param kind `"slot"` and the member
`slots` are the Python SDK's to declare from its component's fields.

A host whose code isn't Go declares a live component's slots to the compiler
in its `vuka ir -live` entry: a param `{"name": "Actions", "type": "slot"}`
is a slot of markup, `"args": 2` makes it scoped (the number of values its
markup func passes). The entry's `"signals"` are the component's own browser
state, as a page's `-signals`. A computed method returning markup the page
trusts is written `-methods lead:html`; the build's template lists it in
`html_methods`.

### Props

A component's declared param (HostParam) may carry more than a type:
`Default` (a value, read as the prop's type by the host's compiler, which a tag
leaving the prop out passes as a literal), `Optional` (a tag leaving it out
passes null), `AutoID`, and `Enum`. A prop with `AutoID` a tag leaves out is
passed the expression

```json
{"op": "autoid", "args": [{"lit": "<the tag's place>"}]}
```

which the engine evaluates, where the call renders, to an id (`vk-…`) named by
the place, the instance rendering it and the loop items around it: the same in
every render, unique on the page. The operation `suffix` (`{"op":"suffix",
"args":[<id>, <part>]}`) is `ID.Suffix(part)`: the id, a dash and the part, empty
for an empty id; an attribute node set to an AutoID or a suffix omits itself when
the value is empty. `Enum` (a type's name and its constants by name and value,
and whether it is open) makes the compiler refuse a quoted value or whole
number that is none of them: E0196, with the closest value.

### Modals

`<ui.ModalOf>` compiles to nodes the engine has: a teleport around a root
shown while the state isn't nil (`show` with a fade), a backdrop and a dialog
whose chains write nil to the state, pop the focus, debounce and reload the
dialog's region or push the `onClose` event, and a `lazy` region, `each` and
`bare`, holding the content. Four additions carry it:

- `{"sigval": ["s"]}`, an expression, is the server's read of a synced signal's
  replica: the value the state holds as the host would be given it. A `let` of
  it names the value for the content, which the lazy region renders when the
  browser asks, after the browser's write (an event's states) reached the
  replica.
- A `lazy` node's `"init"`, a tree of one binding, is attributes written last in
  its region's start tag (the modal's focus chain).
- A `reload` step's `"sel"` may be an expression (`"#"` and the modal's id)
  where it was a string.
- A `state_set`'s `"v"` may be an operation: a struct built where the chain
  renders (`&Repo{ID: r.ID}` is `{"op":"object",…}`).

An `icon` node, `{"t":"icon","name":"x","class":"…"}`, between tags, is
`ui.Icon(name, class)`: the close button's icon is the kit's.

The modal's id, one value for the whole tag, is a `let` of the `autoid`
operation at the tag's place, or the tag's `id`.

### Actions

A component prop that takes what an event does (full vuka's `ui.Action` and
`ui.JSChain`) is a param of kind `slot`. A caller's value is the slot
expression of an event binding with `"act": true`:

```json
{"slot": {"tree": {"s": ["", ""], "d": [{"t": "send", "event": "Pick", "args": [{"p": ["id"]}]}]}, "act": true}}
```

The tree is one `send` or `js` node (a server event, a chain of browser
commands or signal statements), rendered in the caller's scope: its event ids,
arguments and signals are the caller's. The component forwards the prop to an
element with an `act` node between the start tag's attributes, naming the DOM
event the element listens to:

```json
{"t": "act", "p": ["OnClick"], "on": "click"}
```

The engine renders the binding as the attribute of that event (`data-vk-on-click`
or `data-vk-js-click`, whatever the binding's own `on` says). A prop the caller
left out (`null`) writes nothing. A prop passes on to another component's
action prop by its path. The compiler reads a tag's attribute as an action when
the component declares the prop (HostParam type `"action"`), under the prop's
name in any case (`func=`, `onClick=` for `OnClick`), and checks the value as an
event as an element's own would be. A live component takes no action prop yet.

### Fallthrough field and AutoID on live components

A component declaring `Fallthrough` of kind `attrs` takes everything its tag
passes on, as one declaring `Attrs` does. Its markup writes it with a `spread`
node, whose optional `"mode"` is `"attrs"` (`ui.Fallthrough.Attrs()`) or
`"all"` (`.All()`), and with the server operations `ftclass`, `ftmerge` (the
element's own class pieces after the param), `fthas` and `ftor`, whose first
argument is the param's path, as `ui.Fallthrough`'s methods.

A state field of an embedded component with `"autoid": true` is a string
prop: a tag that leaves it out gets the instance's own id (a hash of the
component and the instance's id), the same for its life; the tag's value wins.

### Markup funcs and generic instantiations

A markup func is a `let` whose value is a slot expression. A `let` with
`"set": true` that rebinds a name to a slot makes the slot see that name bound
to itself, so a func declared with `var tree func(…) ui.Node` (a `let` of
`null`) and assigned later calls itself, `{"t":"cslot","p":["tree"],…}`; the
funcs bound so far also see the name as it is assigned, so funcs declared
together call each other. A slot nests at most `MaxCallDepth` (64) calls: beyond
it the render fails, naming the markup func.

A generic component registered for several instantiations is one template per
instantiation, named after the file's component and the instantiation's type
arguments without their packages, `components.Grid_Task`; the compiler picks the
name from the type arguments a tag writes (`<components.Grid[Task]>`). The engine
sees ordinary templates (or live components) of those names.

### Fallthrough and asChild

What a tag writes that no param takes goes on to the component's **forward
element**, its template's one top-level element or the one marked with a
bare `forward`, as a Go build passes it (docs/ui/components.md, "Fallthrough"
and "asChild"). The bytes are a Go component's: the engine writes the
element with ui's own functions (`ui.Fallthrough`, `ui.MergeClasses`,
`ui.AttrHTML`).

A call carries the attributes its tag passes on, in the order written, and
the child its `asChild` gives, both read in the caller's scope:

```json
{"t":"call", "component":"components.Card", "args":{}, "children":<tree>,
 "fwd":[<attr>…], "fwdtag":"div",
 "aschild":{"tag":"a", "void":false, "attrs":[<attr>…], "kids":<tree-or-null>}}
```

An `<attr>` is a name as HTML writes it and one of three values:

| member | meaning |
|---|---|
| `"x": <operand>` | a value, written as a Go component writes an attribute set to it: null and false leave it out, true writes the name alone; `"omit": true` (`name?={v}`) also leaves it out when zero |
| `"parts": [<operand>…]` | the text of a value with holes, `title="a {b}"`, its parts joined as text |
| `"tree": <tree>` | the attribute text the markup writes: an event, `bind:value`, `ref`; on an element, any attribute |

`fwdtag` is the forward element's tag, which a tree's html context needs
(a `bindvalue` binds a control). The component's tree writes its forward
element as a node, once a tag passes something on or gives it a child (a
component no tag passes anything to compiles as it always did):

```json
{"t":"fwdel", "tag":"div", "void":false, "all":false,
 "attrs":[{"name":"class","class":true,"tree":<tree>}, {"name":"role","or":true,"tree":<tree>}],
 "kids":<tree-or-null>}
```

The engine writes `<tag`, then the caller's attributes (the call's `fwd`, a
later one of a name replacing an earlier), then the element's own `attrs`,
then `>`, `kids` and `</tag>`. An own attribute with `or` is one the element
writes as text or bare, which a caller's of that name replaces; one with
`class` is the element's class, which the caller's classes merge into with
`ui.MergeClasses`, the caller's utilities replacing those of the same group
(`all` says the element has no class: the caller's is written with its
attributes). Everything else the element writes is its own: a caller passing
it is E0139.

When the call has `aschild`, the child is the forward element: its tag, its
attributes first, then the forward element's that the child doesn't set; the
class merged with the child's winning; two handlers of one event composed
into one `data-vk-js-<event>` chain, the child's first; its content is the
child's, the forward element's own dropped.

A component that declares a param of kind `attrs` (`Attrs`) takes
everything its tag passes on in that param, and spreads it where its markup
writes `{Attrs...}`:

```json
{"t":"spread", "p":["Attrs"], "tag":"input"}
```

The call passes `"Attrs": {"lit": null}` and the engine fills it.

The compiler checks a tag as a Go build does: a name that is a prop is the
prop; one a letter or two off a prop is E0106 with the prop it meant; then an
HTML, ARIA or `data-` attribute, or an event, falls through and anything else
is E0106; `attr:name` skips the checks and passes the name as written. A
component with no forward element (several roots and none marked, a root
that is `{children}` or a component's tag) takes none: E0138. `bind:value`
needs a control as the forward element and an own `value` or handler can't
be replaced (E0139); two `forward` markers, one in a loop or with a value is
E0137; `asChild` takes one element child (E0171) and a component with a
forward element (E0138); a live component takes its props alone (E0138). A
prop tagged `vuka:"class"` is the caller's class, merged where the markup's
class attribute uses it (`class={"inline-flex " + Class}`), and E0123 when
none does.

### Embedded live components

A manifest component with `"embedded": true` is not routed (a route naming it
is an error); a call node places it. Its `state` fields may carry
`"prop": true`: a plain string, int, float, bool or any field the parent sets.
`prop` on a field of a component that is not embedded is an error. The call
node `{"t":"call","component":"<name>","args":{…},"children":null,"key":<operand>}`
gains an optional `key`, a path or literal (not an expression) that evaluates
to a string or whole number; without it the instance is identified by its
position. The engine resolves `component` first among embedded components,
then templates, and a name may not be both. The compiler writes the call for
a component it was told is live, with `key` where the tag has one; `key` on a
call of a template that no loop's body keys is E0366.

For an embedded target, `args` must be a subset of its props. An unknown arg
or a field that is not a prop is an error with a did-you-mean. A non-null
literal must fit the prop's kind. `children` is an error unless the component
declares `"children": true` (embedded components only): its tree may then hold
`{"t":"children"}`, which renders the call's content tree, rendered by the
parent in the parent's scope at each of its renders. The instance keeps the
latest content between them; new content re-renders the instance and is no
prop, so the host's `update` isn't called for it. Omitted props are
not passed. An embedded component declares none of the following; each is an
error at manifest check: broadcast `key`, `deferred`, `title`, `crumbs`,
`reads`, `mount`, `writes`, and url, upload, presence or form fields.

Each placement is an instance identified by (parent instance, call site, key
or occurrence). A new instance gets a fresh session: `mount` carries
`Component=<name>` and a state equal to the evaluated props, and the host
returns the full state. When the parent renders again the instance keeps its
state; if any prop changed since the last render, the new values are written
over its state and `update` runs once (`Component`, `Session`, `State`, empty
`Params`, the page URL); a host without update just takes the props. Events,
`info` and subscribe/topics run on that instance's session and patch only its
part. A duplicate key among siblings is the error `live: two <name> in one
place share the key k`. A removed placement unmounts, and `unmount` is called.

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

### Shared components

A manifest component with `"shared": true` (and `"embedded": true`) is the
host form of a Go component embedding `ui.SharedLive`: one instance per
engine, rendered once for every page that shows it, whose frame goes to every
viewer as one slice. A host declaring the cap `"shared"` in `ready` may
declare them; without it a manifest with one fails `ready`.

What a shared component may not have is what a viewer would change, each an
error at manifest check naming the cause: events, props, slots or content
(its call node passes no `args`, `children` or `key`), url, bind, stream,
presence, upload, form or signal fields, `on_change`, a read of any built-in
or personal template variable (`ctx`, `csrfToken`, `messages`, `page`,
`request`, the host's `personal` ones), a js chain that pushes, and a call of
another shared component (they don't nest). A host's `context` variable that
is not `personal` may be read.

The engine mounts the instance once per engine, when the first page shows it
or the first broadcast reaches it, with no visitor in the call (`mount` has
no `visitor`) and an empty URL state. It holds the state as for any
instance. A change for everyone is a broadcast to the component:

- Host to engine, `publish` with `"shared": "<Component>"` and `"data"` (no
  `topic`; naming both is `bad_params`, a name that is not a shared component
  of the manifest is `unknown_component`).
- Engine to host, one `info` call per delivery to the single instance:
  `{"component": "<Component>", "session": <the instance's>, "topic":
  "<Component>", "data": <data>, "state": <held state>}`; the result is a
  state result as for any `info`. A batch of deliveries is one render and one
  frame, however many pages are attached.
- Across engines the broadcast travels the relay as any publish does, and
  each engine makes its own `info` call.

Engine side, the fragment is a `live.Shared` as `ui.SharedLive`'s is: a page's
tag is a reference to the instance, late joiners get a snapshot, and a page
holding a shared component stays awake under `hibernate_after`.

### Class lists

(vuka-lang/vuka#636.) `class={a, "b", c}` — a class attribute whose hole
lists values — compiles to `{"t":"cat", "merge":"tailwind", "parts":[…]}`,
a part per value (a path, a literal or an expression). The engine renders
`ui.MergeClasses` of the values' texts: the function the Go backend calls
for the same attribute (and the kit for its `class`), so a later Tailwind
utility wins over an earlier one it conflicts with and the HTML is a Go
page's by construction. A value that is `null` or `false` adds nothing;
any other is its text. So a value is chosen by a condition, the spelling
host templates use for a component's variants:

```html
<button class={"inline-flex px-4", (!variant || variant == "default") && "bg-primary",
               variant == "outline" && "border bg-background", class}>
```

A class list stands alone: beside another class attribute or a
`class:name` toggle it is E0317 (Go merges the list and joins the rest to
it; one list says it). Engine checks: `merge` is `"tailwind"`; a merging
cat has no `classes` and no part with `if`. vuka ui add writes a host
project's vendored components with these lists (docs/ui/vendored.md, "In
a Host Project"), converted from the registry's Go components: `cn(…)`
and a `ui.Variants`' `Class(…)` become class lists.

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
name is E0389, with the nearest name; a tag naming no island (and any
tag with `client:*` or `once` in a build without islands), a strategy
that isn't one, a second strategy, a wrapper holding anything but
`<ui.Template fallback>` and one island is E0388. Not in this IR: server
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

### The ui kit

A `<ui.X …>` tag in a host template renders a component of the ui kit
(`<ui.Button>`, `<ui.Card>`, `<ui.Modal>`, `<ui.DataTable>`, …,
docs/ui/components.md#kit) — unless the build declares a template
component of that name (a project's own `components/ui/button.vuka.html`
is `<ui.Button>`, as a Go project's own `ui` package is the one its import
names). It compiles to a **kit node**, a dynamic in text, which the engine
renders with the kit's own Go component, the code a Go page's tag runs:

| node | shape | meaning |
|---|---|---|
| kit | `{"t":"kit", "component":"ui.Button", "props":{<name>:<prop value>…}, "attrs":[{"name","value"}…]?, "children":<tree-or-null>}` | the component, its props by name, the attributes it forwards, the content between its tags (a tree in the caller's scope) |

A **prop value** is one of:

| value | meaning |
|---|---|
| `{"p":[…]}`, `{"lit":…}` | a value-or-literal, read in the scope the node renders in |
| `{"event":"close", "args":[<value-or-literal>…]?}` | an event of the page's: `onClose={close}`, `on={remove(row.id)}` |
| `{"tree":<tree>, "let":"row"?}` | markup: a `<slot:footer>`; `let` names the value a slot taking one is given (`<slot:actions let={row}>`) |
| `{"items":[{"props":{…}, "tree":<tree>?, "let":"row"?}…]}` | a repeated slot: one `<slot:column>` per element, its attributes the element's props, its content the element's content prop |

`attrs` are the attributes a component forwarding what it has no prop for
(a Go page's fallthrough) takes: `data-*`, `aria-*` and the global HTML
attributes, in the order written.

**The schema.** What each component takes is the kit's schema,
`live/host/kitschema.json` in vuka-lang/ui, generated (`go generate`) from
the kit's Go prop structs and the constants of their named types:
`{"v":1, "components":[{"name", "children", "fallthrough", "props":[{"name",
"field", "kind", …}]}], "unavailable":{tag: why}}`. A prop's `kind` comes
from its field's Go type: `string`, `bool`, `int`, `float`, `enum` (a named
string type; `values` its constants' values, `consts` their names), `node`
(text, or markup by a slot), `event` (an `any` field named `On…`; `args`,
how many values the component passes its handler: a pager's page number, a
search box's text), `slot` (a `func(T) Node`), `slots` (a slice of structs
with one markup field, or an event: `slot` the element's tag, `content` that
field or empty, `props` the element's; a `slots` prop with no `content`, `ui.Tabs`'
`tab`, also takes a JSON list as a value), `any`, `list`, `object` (JSON decoded into the
field), and `go` (a func, `[]ui.Attr`, a Go struct: a Go page's alone).
Generated from the types, not written by hand, the schema follows the kit;
the vuka CLI links it from the ui module it is built with (`vuka ir -kit`
prints it) and the engine built from the same module checks and renders
by it, so compiler and engine agree on every prop. Generic components are
their instantiation over `any`: a host's rows are JSON values.

**Compile-time checks.** The compiler checks a tag as a Go page's is
checked against the structs: a tag naming no kit component, an attribute
naming no prop, a `<slot:x>` naming no slot (each with the nearest name)
is E0393, as is a component that doesn't render on a host page
(`<ui.ModalOf>`, which follows a Go state); a literal its prop's kind
doesn't take — a string for a bool, a variant no constant has the value
of (`variant="primay"`, did you mean `"primary"`), `{ui.Primay}` — a prop
set twice or a required prop left out is E0382; a `go` prop, an event
prop given no event, a slot's prop written as an attribute, content for a
component that takes none is E0383. `variant={ui.Primary}` compiles to the
constant's value, and type arguments on the tag (`<ui.DataTable[row]>`)
are dropped: the same markup compiles for a Go page and a host page.

**Rendering.** The engine fills a value of the component's Go type from
the props — a value converted to the field's kind (a `node` literal is
`ui.Text`, `list`/`object` decoded from JSON, a `ui.Page` without its
counts completed as `ui.NewPage` does), markup as a node rendering its
tree in the caller's scope (`let` bound as a loop's item), a repeated slot
as the slice — and renders it with the engine's tree builder in the host
component's render context. The kit's frames keep their own fingerprinted
statics, so a page's kit markup is sent once like any other statics, and a
handler the component renders registers with the host component's
instance exactly as a Go page's does: the HTML is the Go page's byte for
byte (vuka-lang/ui `live/host/hosttest/kitpage` is the fixture holding
both to it).

**Events.** An `event` prop is a Go handler the engine makes: the
component calls it as it calls any (a click, a pager's push), and it runs
the page's event — an `event` call to the host, its args the values the
component passes (a pager's `"2"`) or, for `on={remove(row.id)}`, the
bound arguments. One callback is one host call. What a kit component does
on its own — the browser-only commands (opening and closing a modal by
`ref`, dismissing a toast), a table paging, sorting or searching its own
`rows` from the URL (a patch the engine renders, as for a Go page: the
table keeps its parameters in the address) — never reaches the host. A
kit component that is stateful (one embedding `ui.Live`) is an instance of
its own under the host component's, its events handled by its Go code;
its callback props still reach the host's events.

**Stylesheet.** A manifest any of whose trees renders a kit node links the
kit's stylesheet (`ui.Styles`, what a Go app's layout places with
`ui.StyleTag`) from every page, before the app's own `css` (so the app's
tokens override the kit's, as docs/ui/theming.md asks), served at
`/_vuka/ui.css?v=<content tag>` immutable and revalidated by its ETag.

**Caps.** `"kit"`: the host's templates may render kit nodes. The engine
takes them whatever the caps; the cap in its reply tells the host the
engine knows them (an engine without it refuses a kit node as an unknown
node type at `ready`). The Python SDK declares it when a page or layout
renders the kit.

The engine checks every kit node at `ready` against the same schema —
the component, each prop and its literal's kind, an event among the
component's `events`, content and attributes only where taken — so a
manifest from any host is held to what the compiler checks. A kit
component inside a host loop with a `key` gets handler ids named by the
item's key, as a Go page's keyed ids are (`c1:7:0`: the key a whole number is
an int, a string a string, the item's handlers counted from 0 under it).
Not in this version: the components that follow browser state (`ui.ModalOf`,
`ui.Show`, `ui.Lazy`, `ui.Teleport`, `ui.Temporary`, `ui.ShowOnce`) or
forms (`ui.Choices`, `ui.Error`, `ui.Summary`, `ui.Fieldset`, `ui.FormFor`),
the presentations a `ui.JS.Call` opens (`ui.ConfirmBox`, `ui.Notice`), and
props of Go values.

## The component manifest

The host declares its app to the engine once, at startup:

```json
{
  "v": 0,
  "name": "app",
  "routes": [{"path": "/", "component": "Index"}],   // a route's "name": see Named routes
  "components": [{
    "name": "Index",
    "ir": <tree>,
    "state": {"count": {"kind": "int"}, "category": {"kind": "string", "url": "category"}},
    "events": ["Add", "Save"],
    "key": {"const": ""}            // or {"path": ["room"]}, or absent: never shared
  }],
  "layouts": [{"name": "site", "ir": <tree with one slot>}],  // optional
  "errors": [{"status": 404, "ir": <tree>}, {"ir": <tree>}],  // optional: error pages
  "templates": [<component declaration>…],  // optional: the build's template components
  "css": "/srv/app/.vuka/css/app.css",      // optional: the app's stylesheet
  "assets": "/srv/app/public",              // optional: the app's static files
  "config": [{"section": "pay", "fields": {"retries": "int", "timeout": "duration"},
              "defaults": {"retries": 3, "timeout": "30s"}, "from": "app.py:12"}],  // optional
  "config_file": "/srv/app/vuka.toml",      // optional: the project's settings file
  "context": [{"name": "site", "fields": ["title", "year"]}],  // optional: template variables
  "islands": {"dir": "/srv/app/.vuka/islands"},  // optional: the app's built islands
  "head": <tree without dynamics>,          // optional: every page's <head> markup
  "lang": "sw",                             // optional: <html lang>
  "crons": [{"name": "sweep", "spec": "*/10 * * * *", "where": "jobs.sweep at jobs.py:4"}],  // optional: see Crons
  "jobs": [{"name": "send", "queue": "mail", "retries": 2, "timeout": 120, "unique": 60, "where": "mailer.send at mailer.py:12"}]  // optional: see Jobs
}
```

A component may also carry `"title"` and `"crumbs"` (see "Titles and the
document head" below).

A route may also name its layout chain and its guards:
`{"path": "/admin", "component": "Admin", "layouts": ["site"], "guards":
["signed_in"]}` (see the layouts and guards clarifications above), and its
page's title: `"title": "Admin"`, the document's `<title>` and the
template variable `page.title` (absent: the manifest's `name`).

`state` declares the fields and their kinds (`string`, `int`, `float`,
`bool`, `any`, `html` (a string of markup the host trusts, which
`innerHTML` and plain holes write as is), the engine-held `stream` and
`presence`, under Caps: streams and presence, and `form`, a form the
engine keeps, under Forms); a field with `url` binds from the page URL (path or query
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
Files the stylesheet references with `url()` are the static assets'
(below): `url(/fonts/inter.woff2)` names `<assets>/fonts/inter.woff2`.

`assets`, when present, is a directory of the app's static files —
images, fonts, icons, `robots.txt`, what the stylesheet references —
absolute or relative to the engine's working directory (an empty string
is an error; a path that isn't a directory fails `ready`; no key, no
files). The engine serves them as a Go app's `app.Static` mount serves its
directory — the same handler, so the same rules:
- URL layout: at the root, `<assets>/img/logo.svg` at `/img/logo.svg`; a
  directory is its `index.html`, never a listing.
- Caching: each file's ETag is a hash of its content (a conditional
  request gets a 304); a name carrying a content hash (`logo.3f9a1c2b.png`,
  `index-BkL2x9aQ.js`) is `Cache-Control: public, max-age=31536000,
  immutable`, any other `public, max-age=0, must-revalidate`. A `.br` or
  `.gz` beside a file goes to a browser taking that encoding. The engine
  renames nothing: a host wanting immutable links names its files with
  their hash.
- 404: a path no file is at, a directory without `index.html`, a dotfile
  or anything under a dot directory but `.well-known`. No path or symlink
  leads out of the directory.
- Precedence: page routes, endpoints and the engine's own paths
  (`/_vuka/…`) win over a file at the same path. A GET to a path only
  another method takes (a `POST` endpoint) is the mount's: a 404 when no
  file is there, not a 405, as in a Go app with a static mount at the root.
- Sessions: a file's response sets no session cookie (`vk_visitor`), so it
  stays cacheable; pages and endpoints at a file's path still set one.
- Freshness: every request opens the file, so a file the host changes or
  adds is served as it now is, in development or not; the host restarts
  and rebuilds nothing for it and sends no new manifest.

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

### The app's configuration

Clarification (vuka-lang/python#34). A host app reads `vuka.toml` and the
environment exactly as a Go app does (`web/config`, docs/web/configuration.md),
and the precedence rules exist once: in the engine. The host declares what
it reads; the engine resolves it and hands back values.

- **`config`** declares the app's tables: a Go app's `config.Section`, its
  struct spelled as `fields` (name → kind) with `defaults`. Kinds mirror
  what web/config converts to: `string`, `int`, `float`, `bool`,
  `duration`, `any`, a list of one (`[]int`) or a table of one
  (`map[string]int`); a dotted field (`smtp.host`) is a sub-table's key.
  Defaults are written as a file writes them (a duration as `"30s"`);
  `from` is the declaration's place, which errors and the dump name. The
  Python SDK declares its own `[server]` (`addr`, `workers`) beside the
  app's tables.
- **`config_file`** is the project's `vuka.toml` (beside the script): the
  base layer, the one a Go module's file is under `vuka run` (the dump
  calls it `embedded`). Nothing is read beside the engine's binary — it
  is the engine's, not the app's.
- **Resolution** happens at `ready`, before serving, when the manifest has
  either key or the host declares the `config` cap: each key from its
  environment variable (`pay.retries` is `PAY_RETRIES`), the env files a
  top-level `dotenv` names, the `--config` file (`VUKA_CONFIG`; the host
  passes its own `--config` to the engine), the project file, then the
  default. A key of a declared table no field takes, a value or default
  that doesn't convert, fail `ready` (`ready_failed`) with web/config's
  messages, file:line and did-you-mean included. `[db]` in a host app's
  files fails `ready` — it is the Go build's (the orm's dialects and
  migrations) — unless the manifest declares a `db` section of its own
  (vuka-lang/web#207): the table is then the host's database, which its
  SDK opens with its own drivers and the engine's reads open with the
  engine's (see Engine-run reads).
- **Values**: with the `config` cap, `ready`'s reply carries
  `"config": {section: {field: value}}` (a sub-table nested, a duration in
  seconds), and the host may call `config` (`{"key", "kind"}` →
  `{"value", "layer", "from"}`, `{}` when unset, `err` `bad_value` when it
  doesn't convert) for keys no section declares.
- **`--config-dump`** given to the engine prints web/config's dump at
  `ready` and exits (status 1 with the errors when they don't resolve):
  the host's own `--config-dump` drives it, and a dev loop can use it to
  check settings before swapping engines.
- `server.addr`, when set, is where the engine listens without `--addr`
  (`$PORT` wins over a file's value, not over `SERVER_ADDR`).
- **Production settings** (vuka-lang/web#193). `[server]`'s
  `trusted_proxies` (a list of CIDRs or addresses), `compression` (1–11, or
  `"off"`), `max_body` (bytes, negative for none) and `[server.headers]`
  (`enabled`, `content_type_options`, `referrer_policy`, `frame_options`,
  `csp`, `hsts`, `hsts_subdomains`) are the engine's: the SDK declares them
  in `[server]` without defaults and the engine reads them at `ready` (as
  the engine's flags `--trusted-proxies`, `--compression`, `--max-body`,
  `--no-security-headers`, which win over the table), each the Go app's
  option of the same meaning — `web.TrustedProxies`, `web.Compression`,
  `web.MaxRequestBody`, `web.Headers` / `web.NoSecurityHeaders` — so the
  defaults and the behaviour are a Go app's. A field resolving only to its
  zero default is unset. The client address a trusted proxy reports is what
  the login throttle and the live socket's per-address cap count by;
  `X-Forwarded-For` from any other peer is ignored. `max_body` bounds forms,
  pushes and endpoints (413 before the host is called); an endpoint stays
  within `host.MaxEndpointBody` too, and upload fields keep their own
  limits. A value it can't serve fails `ready` naming the key and where it
  was set. An SDK whose deployment may set only `SERVER_*` variables
  declares `[server]` when one of these is set.
- **The CLI**: a `vuka.toml` with no `go.mod` in its directory or above is
  a host project's. `vuka fmt` and the editor read `[fmt]` from it, as from
  a Go module's; the tables vuka doesn't declare (the app's, `[server]`)
  and top-level keys (`dotenv`) are skipped instead of refused. `[compile]`
  and `[vet]` tune the Go compiler and have nothing to act on in IR v0;
  `[ui]` belongs to `vuka ui`, which vendors Go components into a Go
  module.
- A development switch stays the real environment's (`--dev`,
  `VUKA_DEV`), never a file's, as for Go (`VUKA_*` never come from env
  files): a deployed `vuka.toml` can't turn development on.

## Titles and the document head

What a Go page's `Title()` and `Crumbs()` give, and what a Go app's root
layout puts in `<html>` and `<head>`, a host app declares in the manifest
(vuka-lang/web#183).

- **Texts.** A component's `"title"` is a **text**: `{"lit":…}`, `{"p":[…]}`
  or `{"cat":[<value-or-literal>…]}`, their concatenation — what a host
  spells as a template, `"Room {room}"`, compiled by `vuka ir -text
  'Room {room}'` (repeatable; it prints a list, one text per template;
  `{{` and `}}` are a brace; a hole that is no state path is E0318). A
  literal is a string, a number or a boolean. Texts take the expression
  operand of vuka#637 once it lands; until then a title is literals and
  paths.
- **Crumbs.** `"crumbs": [{"label": <text>, "href": <text>}]`, `href`
  absent for the page itself (`""`, as `ui.Crumb`'s).
- **Read from the URL.** Both read the component's URL fields alone: a Go
  live page's `Title` and `Crumbs` run once its fields are bound and
  before its mount hook, and these are evaluated against the fields the
  URL binds, never against what `mount` or an event set. A path whose
  first segment isn't a declared field with `url`, or reads a member of
  one, is a manifest error. A value renders as values do (null as
  nothing).
- **The document's title.** The engine writes the page's title as the
  document's `<title>` on its load, and each navigation's reply carries
  the title of the page it moved to — a patch's, from its new URL — which
  the runtime sets as `document.title`, as for a Go page. An event doesn't
  retitle the page (a Go handler doesn't either). A component without a
  title, or whose title is empty, is titled with the app's `name`.
- **Layouts read them** as a Go layout does: `ui.PageTitle(ctx)` and
  `ui.PageCrumbs(ctx)` compile to the paths `["$page","title"]` and
  `["$page","crumbs"]`, each crumb `{"Label", "Href"}` as `ui.Crumb` has
  them (`for _, c := range ui.PageCrumbs(ctx) { <a href={c.Href}>{c.Label}</a> }`).
  `$page` is reserved: a page and a layout may read it, a template
  component may not (E0318 in the compiler; a manifest error in the
  engine), and a layout's `$page` reads aren't fields its pages must
  declare. They follow the page across patches, as a Go layout's header
  does.
- **The head.** `"head"` is a tree with no dynamics, markup every page's
  `<head>` holds after the engine's `<meta charset>`, `<meta viewport>`
  and `<title>`; no `<title>`, `<html>`, `<head>` or `<body>` in it (manifest
  errors). `"lang"` is the `<html>`'s `lang`, a language tag. The compiler
  makes both with `vuka ir -head <file>`, printing `{"head", "lang"}`: a
  head file (`layouts/head.vuka.html` in an SDK's layout) is markup that
  goes in `<head>` whole; a **root layout** — `<html lang="…"><head>…</head>
  <body>…{children}…</body></html>` — gives its `<head>`'s content and its
  `lang`, and `vuka ir -layout` of it compiles its `<body>`'s content as the
  layout, the engine writing the document around it. A value, a
  `<title>`, or any attribute of `<html>` (but a literal `lang`), `<head>`
  or `<body>` is E0317. One head per app in v1 (a Go app's several root
  layouts with several heads come later).
- Python: `@vuka.live(title="Room {room}", crumbs=[("Rooms", "/rooms"),
  "{room}"])`, holes naming `vuka.Url` fields (checked at startup); or a
  `title(self)` method the SDK lowers at startup — `return "Rooms"`, `return
  f"Room {self.room}"`, `return self.room` — anything else a startup error
  pointing at `title=`. A field named `title` stays state. The SDK takes
  the head from `layouts/head.vuka.html` or a root layout, and an app with
  two different heads is a startup error.

## Pushes from handlers

What a Go handler does with `PushNavigate`, `PushPatch`, `PushJS`,
`PushEvent` or a redirect, and the value a Go push's Success gets, a
host's result says (vuka-lang/web#184). Under the **`push`** cap, the
results of `event`, `info` and `update` may carry, all optional:

| field | shape | what the engine does |
|---|---|---|
| `navigate` | `{"url", "replace"?}` | moves the page to another page, as `PushNavigate` (the runtime's `navigate` op; `replace` takes the current history entry's place) |
| `patch` | `{"url"}` | moves the page to another URL of its route, as `PushPatch`: an instance whose host takes `update` stays |
| `js` | `[[name, {args}]…]` | runs the commands, This the instance's root, as `PushJS`: the browser runtime's op list in the encoding of a host build's js node (vuka#632) |
| `events` | `[{"name", "detail"}]` | fires each on the instance's root: Go's `PushEvent` (`vk:event`, not bubbling, `{name, payload}`) for the page's scripts, then a `CustomEvent` of `name`, bubbling, its detail `detail`, which the document's and the window's listeners hear |
| `result` | `<json>` | an event's alone: what its handler returned, which a push's Success gets (`ui.Result`), as a Go handler's value — an object as `{"fields"}`, any other value as `{"value": <its text>}`, null none |

The engine runs them once the reply is applied, as Go's pushed commands
run, in this order: `js`, `events`, then the move. A `navigate` or
`patch` URL — or a `js` `navigate`/`patch` href — that a script mustn't
load (anything but a path or an `http`/`https` URL: `javascript:`,
`data:`, …) is dropped and the call goes on, as a Go handler's redirect to
one is dropped (the engine logs it under `--dev`). The rest are checked
before the result's state is taken; one the engine refuses fails the call
as an error reply and the instance keeps its state: a URL attribute's
`set_attr`/`toggle_attr` value a script mustn't load; both `navigate` and
`patch`; an op the
runtime hasn't; a `set_attr`, `remove_attr` or `toggle_attr` naming an
`on…` attribute or `srcdoc`; a `push`, `open` or state op in `js` (they
need what only a render knows; a pushed chain takes them once vuka#632's
resolution covers pushes); an event named `vk:…`, empty, or with spaces;
a `result` on an `info` or `update`. **Without the cap** the engine drops
these fields, so a host predating it works as before. Pushes on `mount`
are not in this version (a page that mustn't be seen is a guard's).

Python: `self.navigate(url, replace=False)`, `self.patch(url)` and
`self.push_event(name, detail=None)` in an event, `info` or `update`
(once per call for a move; called in `mount` it raises, naming
guards), and an event handler's return value is its `result`. The names
`navigate`, `patch` and `push_event` are `vuka.Live`'s: an event method so
named is a startup error. The SDK's test client follows a reply's moves
and records its events (`LivePage.path`, `.title`, `.pushed`).

## Named routes

Clarification (vuka-lang/web#189). A host app links by route name as a Go
app does (docs/web/folder-routes.md, "Linking by Name"): one table of
names, the same spelling in markup, the same URLs. The names and the
checks are the engine's; a host SDK adds only its reverse in handlers.

**Names.** Every route and endpoint has one. A route may declare it,
`{"path": "/", "component": "Home", "name": "home"}`, and an endpoint
`"name"` likewise; without one its name is its path's, by the rule Go's
folder routes name paths by — the segments with dots, parameters left
out (`/orders/{order}/edit` is `orders.edit`), or, when two paths of the
manifest have the same name that way (`/orders` and `/orders/{order}`),
or none (`/{slug}`), with their parameters' names among them
(`orders.order`, `slug`); `/` is `index`. The default is computed over
all the manifest's paths, routes' and endpoints' together, whatever they
declare. An endpoint at a page's path takes the page's name. A name is
one path's: two paths named alike — both declared, or one declared as
another's default — fail `ready`, naming both; a declared name holding
spaces, `/`, `?`, `#` or braces does too. Hosts send the names they
resolved (an SDK computes the defaults by the same rule, so its reverse
and the engine agree); the engine's are authoritative.

**External routes.** A host that answers routes the engine doesn't serve (a
sign-in page, a form's action, an Inertia page) lists them as
`"external": [{"name": "login", "path": "/login"}, {"name": "users.show",
"path": "/users/{user}"}]`. A link names one as it names a route's, with
the path's parameters as arguments, and `ready` checks it the same way
(an unknown name, a wrong number of arguments). The engine serves nothing
at an external path, and a name a route or endpoint has can't be one.

**In markup**, Go's builtins compile to a **url** expression:
`route("orders.order", order.id, query{"tab": tab})` is

```json
{"url": "orders.order", "args": [{"p": ["order", "id"]}], "query": {"tab": {"p": ["tab"]}}}
```

and `routePath(…)` the same with `"path": true`. `args` are the path's
parameters in its order and `query` the page's URL parameters, each an
expression; the name is a string literal and the query's keys string
literals (else E0318, as any call outside the IR). A url expression
stands where an expression does — a hole, an attribute's value (`href`,
`action`), a `cat` part, an operand, a binding's expression (the server
writes it before the browser sees it) — and only the server evaluates it:
its arguments read no signal. A JS command's URL stays a literal in this
version: `ui.JS.Navigate(route(…))` is E0376 in a host build (navigate
from the handler by name instead). `ready` checks every link of every tree
(pages, layouts, templates, error pages): a name no route has fails,
with the closest name (Go's E0725); a number of arguments other than the
path's parameters fails, naming them in order (E0726); a query key the
route's page binds no URL field from fails, naming those it binds
(E0727). Arguments' types are not checked; a value that can't be written
renders `#` and is logged, as a Go link that fails at render does.

**Rendering** is `web.Route`'s: a path parameter is a string (escaped as
`url.PathEscape` does) or a whole number (written as an integer, `7`, not
`7.0`); any other value is `#`. The query is written sorted by key, a
value left out at its zero value (`""`, `0`, `false`, null, an empty
list), a number as the Go field holding it writes it, a bool `true`, a
list as repeated parameters, as `url.Values` encodes them. `route` carries
the request's mount prefix — `X-Forwarded-Prefix` from a trusted proxy,
else what `http.StripPrefix` removed — and `routePath` doesn't: a host
page under `/gateway` links `/gateway/orders/7`, as a Go page does.

**In handlers**, a link is the SDK's reverse over the same table, with
Go's `web.Route` behavior: `route(name, args…)` with the path's
parameters (by name or in order) and any other arguments as the query.
An unknown name or a missing parameter raises, naming the closest route,
in development and in tests; in production it is logged and the link is
`#`. The engine sends the call's mount prefix as `"base"` (absent at the
root) in `mount`, `event`, `info`, `update`, `guard` and `request`, so a
link a handler writes carries it as `web.Route`'s does in a Go handler;
outside a call (a cron) it is the path alone. A move a handler pushes
(`navigate`, `patch`) gets the prefix from the engine when it lacks it,
so a path without it moves within the mount too.

Python: `vuka.url("orders.order", order=7, tab="x")` (positional
arguments fill the path's parameters in order; `vuka.url_path` leaves
the prefix out); `@vuka.live(path, name=…)` and `@vuka.get(…, name=…)`
declare a name; `self.navigate` and `self.patch` take a route's name and
its arguments where they take a URL (`self.navigate("orders.order",
order=7)`).

## Host protocol v0

Transport: a unix domain socket the host SDK owns. The SDK spawns the engine
with `--host-sock <path> --manifest <path>` (plus `--addr`); the engine
connects, and both sides exchange **frames**: a 4-byte big-endian length
followed by one JSON object. Every request carries `"id"` (uint64, unique per
sender); the reply repeats it with `"r"` (result) or `"err"`
(`{"code","message"}`). Requests from both sides may interleave; neither side
assumes ordering between distinct ids. The host may answer out of order.

**Loopback TCP, for a host without unix sockets (Windows).** Where the
host's runtime offers no unix socket (CPython exposes `socket.AF_UNIX` on
Windows in no released version), the host listens on `127.0.0.1:0` instead
and spawns the engine with `--host-tcp <addr>` in place of `--host-sock`,
plus a fresh 256-bit token for the run in the engine's environment
(`$VUKA_HOST_TOKEN` — never on the command line). The token stands in for
the socket file's permissions: on **every** connection it dials, the
engine's first frame is the request `hello` (id 0 — protocol ids start at
1, so it can't collide) with params `{"token"}`, and it proceeds only on
the empty reply; the host verifies the token with a constant-time compare
*before* sending `ready`, so the manifest and the app's calls never reach
an unauthenticated peer, and a connection that opens with anything else is
closed while the host keeps accepting. The transport is the host's choice
at spawn, not a cap: the framing and every method are identical on both,
and hosts that keep `--host-sock` see no change. Several host processes
stay on the unix socket (they need `fork` and fd passing), so a TCP host
serves from one process.

**In process, for a Go program embedding the engine as a library**
(vuka-lang/vuka#701). A Go host links the engine (`web/v2/engine`) instead
of spawning it: there is no socket and no spawn/supervise lifecycle — the
engine is constructed from the manifest and a `host.HostBridge`, serves
through an `http.Handler` the program mounts, and stops with the program.
The default transport is **direct interface calls** at the engine's
host-caller seam: `mount`/`event`/`info`/`update`/`unmount` dispatch as
typed Go calls with no frames and no serialization, every other method
takes the framed handler's path with its params marshalled once, so a
direct host answers exactly what a framed one does. What framing gives for
free, a direct host promises instead: a call's request is read-only, and a
result's values pass to the engine. A frames mode runs the same host over
protocol-v0 frames on an in-memory pipe — `ready` handshake, ids, the lot —
and is what the conformance suite runs the corpus over, beside the direct
mode; this in-process transport is parity-relevant, so both modes run the
full corpus. One seam the frameless path needs: a reply's after-write hook
(the ordering a streamed response rides) fires when the result passes to
its taker, where a connection fires it at the frame's write.

Engine → host:

| method | params | result |
|---|---|---|
| `mount` | `{"component", "session", "url", "state"}` — state pre-filled from URL bindings | `{"state", "subscribe": ["topic", …]}` |
| `event` | `{"component", "session", "state", "event", "args": […], "uploads"?, "signals"?}` — `uploads` only for a component with upload fields holding files (see "Uploads") | `{"state"}` (with the `push` cap: `navigate`, `patch`, `js`, `events`, `result`; with the `signals` cap: `signals`) |
| `info` | `{"component", "session", "state", "topic", "data", "signals"?}` | `{"state"}` (with the `push` cap: as event's, no `result`) |
| `update` | `{"component", "session", "state", "url", "params", "signals"?}` — only with the `update` cap | `{"state"}` |
| `unmount` | `{"component", "session"}` | `{}` |
| `guard` | `{"guard", "component", "route", "url", "params", "state"}` — before a guarded route's page mounts (cap `"guards"`) | `{"ok": true}` \| `{"redirect": url}` \| `{"error": {"code", "message"}}` |
| `change` | `{"component", "session", "state", "changed": ["field", …]}` — after a bound field's write, for a component declaring `on_change` (cap `"bind"`) | `{"state"}` |
| `choices` | `{"component", "session", "state", "form", "field", "values"}` — a form field's choices the host gives (`choices_call`, cap `"forms"`, see Forms) | `{"choices": [{"value", "label", "group"?}, …]}` |
| `load` | `{"component", "session", "state", "group"}` — a deferred group's loader (cap `"deferred"`, see Deferred loading) | `{"state"}` |
| `cron` | `{"name", "tick", "manual"?}` — a run of one of the manifest's crons (cap `"crons"`, see Crons) | `{}` |
| `load_user` | `{"id"}` — a signed-in visitor's user (cap `"identity"`, see Identity) | `{"user", "perms"?, "roles"?}`, `{"user": null}` for none |
| `request_raw` | `{"req", "prefix", "method", "url", "path", "query", "headers", "remote", "body"?, …}` — a request under a raw prefix (cap `"raw"`, see Streamed bodies and raw requests) | `{"status", "headers", "body"?, "stream"?}` |
| `stream_cancel` | `{"req"}` — a stream's client went away (cap `"stream"`); its reply is ignored | `{}` |
| `job` | `{"id", "name", "queue", "args"?, "attempt", "enqueued", "user"?}` — one attempt of an enqueued job (cap `"jobs"`, see Jobs) | `{}`; the err codes `job_permanent` and `job_cancelled` steer the retry |
| `ping` | `{}` — the health endpoint's readiness check, answered at once (see Health, metrics and error reports); no cap: `unknown_method` counts as an answer | `{}` |

Every result of `mount`, `event`, `info`, `update`, `guard` and
`request` may also carry `"flash": [{"level", "text"}, …]` (cap
`"flash"`; see the flash clarification above).

Host → engine:

| method | params | result |
|---|---|---|
| `ready` | `{"manifest": <manifest>, "caps": [...]}` — first frame after connecting; `caps` optional | `{"addr", "caps": [...]}` — where the engine is serving, and the caps it uses |
| `publish` | `{"topic", "data"}`, or `{"shared": "<Component>", "data"}` for a shared component (cap `"shared"`, see Shared components) | `{}` |
| `read_upload` | `{"ref", "offset", "max"?}` — during the event that was given `ref` (cap `"uploads"`) | `{"data": "<standard base64>", "eof"}` |
| `config` | `{"key", "kind"}` — after `ready`, with the `config` cap | `{"value", "layer", "from"}`, `{}` when unset |
| `run_cron` | `{"name"}` — after `ready`: run one of the manifest's crons now (see Crons) | `{}` once the run is done |
| `refresh_user` | `{"id"}` — forget the engine's copy of a user (cap `"identity"`) | `{}` |
| `login_wait` | `{"call", "login", "user"?}` — during the call the visitor's `call` names (cap `"identity"`) | `{"retry_after", "message"?}` |
| `cache_purge` | `{"tags"}` — drop both caches' entries tagged with any (none: all) (cap `"cache"`, see The page cache) | `{"purged"}` |
| `cache_get` | `{"key", "fill"?}` — a shared-cache value (cap `"cache"`, see The shared cache) | `{"hit", "value"?, "fill"?}` |
| `cache_set` | `{"key", "value", "ttl"?, "tags"?}` (cap `"cache"`) | `{}` |
| `cache_delete` | `{"key"}` (cap `"cache"`) | `{"deleted"}` |
| `cache_release` | `{"key", "fill"}` — give up a fill's lease (cap `"cache"`) | `{"released"}` |
| `processes` | `{"count", "concurrency"?}` — after `ready`: serve from `count` connections (see Several host processes) | `{"count"}` |
| `body_chunk` | `{"req", "seq", "data"?, "end"?, "error"?, "trailers"?}` — a streamed response's next chunk (cap `"stream"`, window 4) | `{}` once written to the client |
| `read_body` | `{"req", "max"?}` — a raw request's next bytes (cap `"raw"`) | `{"data", "eof"}` |
| `job_enqueue` | `{"name", "args"?, "delay"?, "at"?, "user"?}` — put a job on its queue (cap `"jobs"`, see Jobs); `delay` seconds, `at` RFC 3339, one of them | `{"id", "existing"?}` |
| `job_get` | `{"id"}` (cap `"jobs"`) | `{"found", "job"?}` |
| `job_cancel` | `{"id"}` — end a pending job, tell a running one to stop (cap `"jobs"`) | `{"cancelled"}` |
| `job_list` | `{"queue"?, "limit"?}` (cap `"jobs"`) | `{"jobs": [...]}` — pending due first, then the last finished, newest first |
| `job_progress` | `{"id", "done"?, "total"?, "message"?}` — during a run (cap `"jobs"`) | `{"stop"}` — whether the run should stop |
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

### Kept state: deps, revisions and deltas

What a Go component gets from tracked state (docs/ui/stateful.md, "Change
Tracking"), a host component gets from three additions, each optional and
none changing what a host that ignores them sees.

**Deps.** The compiler writes `"deps": ["rows", "title"]` on the nodes the
engine may keep: `if`, `for` and `call`. They are the top segments of the state
paths the node reads, its children's included, minus the names a loop inside it
binds; `[]` is a node that reads no state. A node that reads more (a template
variable, a signal, a function of the host's code, an ability, a stream, a
form) carries none and renders every time, as does a node naming a field of
another kind than string, int, float, bool, any or html. A `for` also carries
`"bdeps"`, what its body reads besides its item: with it, and a body of values,
class lists, branches, loops and event bindings, the engine keeps the frame
of each item whose value is the one it rendered from, by key. The engine keeps
a version for each top-level field, new when its value is not equal to the old
one, and a kept node is the one its fields' versions rendered
(`VUKA_LIVE_VERIFY` renders it again and compares). A keyed `for`'s item has its
key written on its root element, `data-vk-key`, as a Go page's does, unless the
markup writes it.

**Revisions.** A result may carry `"rev"`, a number the host gives the state it
returns. The engine sends it back as `"rev"` in the next `event`, `info` and
`update`, and only while it holds exactly that state, with `"wrote"`, the fields
the engine wrote itself since (a bound input, a URL's field), so a host that
kept the instance reads those fields alone. A call without `rev` is one whose
host reads the whole state, as before. A revision is the host's to make unique:
a state passed on to another instance (a shared broadcast's) is never taken
for the one the host kept.

**Deltas.** A host answering a call that carried a `rev` may answer
`"changed": [names]` with `state` holding those fields alone; a field named and
absent is null. The engine lays it over the state it holds. Any other result is
the whole state, as before. An in-process host may mark its values owned
(`Owned`, not on the wire): canonical JSON types, held by nothing else, which
the engine keeps without copying.

**Event targets.** A send with arguments the markup writes whole renders its
arguments after the event's name, `data-vk-on-click="c1:Bump:5"`, where the
browser would hold a Push step carrying them; the session resolves such a name
by asking the component that answers events by name. An argument the browser
reads as the event fires (`this.value`) keeps its Push step.

**Equal state is held once.** A field's value of 24 nodes or more is held in a
table by content, once per process, and an instance holds a pointer to it
(`host.StateStats`). A page put to sleep lets its values go and tells a bridge
that has `Sleep(UnmountRequest)` (`host.SleepBridge`), so a host drops what it
kept for it; a woken page holds its values again and sends no revision.

**The kept instance rides on the page's record.** A result's `Kept` (never on the
wire) is stored on the instance and sent back in the next call's `Revision`;
`Session.Trim`, sleep and a failed call drop it. An in-process host therefore
keeps no table of instances of its own.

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

### Caps: form_errors — field errors from handlers

Declared rules can't know that an email is already registered; the
handler can. Under the `"form_errors"` cap, the result of an `event` that
submitted a form (a `submit` node's) may carry `"errors"`:

```json
→ {"id": 7, "r": {"state": {…the state as sent…},
   "errors": {"email": ["That email address is already registered"], "": ["Please fix the form"]}}}
```

- Keys are the submitted fields' names — a control's `name` in the form —
  and `""`, the form's own; each value a non-empty list of non-empty
  messages. A key starting `_vk` (the runtime's fields), an empty list or
  message, errors in the result of an event that wasn't a submit, or in an
  `info` or `update` result, fail the call. An absent or empty `errors`
  means the submit succeeded.
- The engine shows them as a Go struct form shows a submit handler's
  `SetError` and `Fail` (forms guide, "Errors and Messages"), with the same
  markup (ui's `FieldErrorNode` and `FormSummaryNode`): a field's first
  message in a `p.vk-field__error` right before its control (the first
  control of that name), every control of the name `aria-invalid` and
  `aria-describedby` its error; the error summary
  (`div.vk-summary#<form>-summary`, "There is a problem") right after the
  form's start tag, listing the form's own messages, then those of fields
  with no control in the form (unlinked, by name), then each field's
  message in control order, linking to the control's id. A control
  without an id gets `<form>-<name>`. Messages resolve through the app's
  message catalogue as `forms.Errorf` keys do.
- While it shows errors the form carries `data-vk-form="<form>"`, its
  identity: the component's and the submit's event names in kebab case
  (`Register` + `save` → `register-save`). The runtime then treats it as a
  struct form: what was typed stays after the reply, focus moves to the
  summary and the title starts "Error: ", a second submit waits for the
  first. Without errors a host form renders exactly as its IR does.
- They last until the form's next submit, whose result replaces them —
  none clearing them — through every render between (events, infos,
  updates); a reset button clears them without calling the host. They are
  the instance's own: an instance showing errors shares no broadcast
  render or info call with others of its key.
- The result's `state` is taken as in any result; an SDK sends the state
  it was given, so a handler that fails leaves the page as it was.
- Host markup needs nothing: the engine finds the form by its submit
  binding and the controls by their written `name`s. Limits: a control
  whose `name` is dynamic isn't found (its errors show in the summary
  only); forms a loop renders that submit one event share their errors,
  shown in the first; the summary's place is the top of the form.
- **Without the cap** the engine drops `errors` from results. The Python
  SDK then answers `vuka.Invalid` with an `err` frame of code `invalid`
  and the summary's (or first) message.

Python: `raise vuka.Invalid(email="already taken", _="Please fix the
form")` in the submit handler (or `return` it; a mapping for names that
aren't identifiers). The reply is `{"state": <the state the engine sent>,
"errors": …}`: the handler's changes to `self` are discarded.

Lifecycle: the SDK spawns the engine, sends `ready`, and supervises it
(restart on crash, `stop` + wait on exit). The engine exits when its socket
peer closes. `--dev` enables the engine's development behaviours (errors in
responses, verbose logs).

### Forms

(vuka-lang/ui#165.) What a Go page's form field is — a struct the page
renders with `<ui.Form for={Form}>`, bound, checked, shown and submitted
by vuka (docs/ui/forms.md) — for a host's page, with the engine doing all
of it. The host declares the form; the engine makes it a Go form and runs
a Go form's code on it, so a host form behaves as a Go form does by
construction: the same markup byte for byte, the same messages, the same
merge rules in the browser, the same summary, dirty tracking and plain
POST. Nothing of it is reimplemented per language.

**The declaration.** A state field of kind `"form"` declares the form,
field by field, with what a Go form's field says by its type and tags:

```json
"signup": {"kind": "form", "form": {"type": "Signup", "fields": [
  {"name": "name", "kind": "string", "label": "Full name", "validate": "max=80"},
  {"name": "email", "kind": "string", "widget": "email", "validate": "email"},
  {"name": "plan", "kind": "string", "widget": "radio",
   "choices": [{"value": "free", "label": "Free"}, {"value": "pro", "label": "Pro"}]},
  {"name": "city", "kind": "string", "choices_call": true, "depends": ["country"]},
  {"name": "nickname", "kind": "string", "optional": true, "help": "What we call you"},
  {"name": "agree", "kind": "bool", "label": "I accept the terms", "validate": "required",
   "msg": {"required": "Accept the terms to continue"}}]}}
```

- `type` is the form's name as the host declares it: its identity, kebab
  cased (`Signup` → `signup`: the `<form>`'s id, its controls' ids'
  first part), as a Go form's type name is. Two forms of a component have
  two types.
- A field's `kind` is its value's: `string`, `int`, `float`, `bool` or
  `list` (strings: a checkbox per choice, or a multiple select). What is
  required follows the kind, as a Go `ui.FormFor` of a plain struct's
  fields: a plain `string`, `int` or `float` must be filled; `optional`
  lets one stay empty (its value `null`, a Go `Option`); a `bool` is a
  checkbox, unticked `false` (`validate: "required"`: it must be ticked);
  a `list` may hold none.
- `label`, `help`, `placeholder`, `widget` (the `input:` tag:
  `textarea`, `radio`, `password`, `email`, `numeric`, …),
  `autocomplete`, `validate` (the `validate:` tag's rules: `required`,
  `min=n`, `max=n`, `len=n`, `oneof=a b`, `email`) and `msg` (a rule's
  own message) are the Go tags of those names, taken as written: a rule
  or widget a Go form refuses is a manifest error, naming the field.
- `choices` lists the values a field takes (`label` defaults to the
  value; `group` puts it under an `<optgroup>`): a select's options, or
  radios with `widget: "radio"`. `choices_call` has the host give them
  instead, from the form's values (the `choices` call below), as a Go
  form's `<Field>Choices` method; `depends` names the fields they follow,
  for a browser without script (Go's `depends:`).

The engine builds the declaration into a Go form type (ui's
`HostFormType`: a struct type made at run time, laid out as a `FormFor`'s,
its fields carrying the tags above), checked at `ready` as the Go
compiler checks a form's tags.

**The state.** The form is the engine's, as a Go form's `FormState` is.
The field's value in the state the host gets — and the templates read —
is the form's values and how it stands:

```json
{"values": {"name": "Ann", "email": "", "plan": "free", "nickname": null, "agree": false},
 "dirty": true, "changed": ["name"], "touched": ["name"], "errors": {"email": "Enter an email address in the correct format, like name@example.com"},
 "valid": false, "submitted": false, "saved": false}
```

`dirty`, `changed` (`Changed` of each field), `touched`, `errors` (the
messages the form shows, by field, `""` the form's own), `valid`,
`submitted` and `saved` (the last submit succeeded, in the last 2
seconds) are what a Go form's `FormState` methods report, read-only: a
result sending them back unchanged changes nothing. A result changes the
form through `values` — written into its fields as a Go handler assigns a
form's fields (the browser's controls take a value that changed, under
the runtime's rules) — and `op`: `"load"` is `FormFor.Load` (the values
the record the form edits: a field `values` leaves out is emptied, the
values are the ones `dirty` compares with and a reset goes back to, the
errors and the used fields start afresh, and every control takes its
value, the focused one too, by the form's `data-vk-gen`); `"reset"` is
`Reset`. A value that doesn't fit its field's kind, or a member the form
hasn't, fails the call. Values set in `mount`'s result are the form's
starting values (not a change), as a Go page's Mount's are.

**The markup.** `<ui.Form for={signup} onSubmit={save}>` renders it: a kit
node (see "The ui kit") of `ui.Form`, whose `for` prop is of kind `form`
— a path naming a form field of the state — so the compiler needs
nothing of its own: the schema says it. Childless, it renders every field
and a submit button (`submitLabel`); with content, the content is the
form's, where `<ui.Field for={signup.email}/>` (and `ui.Input`,
`ui.Select`, `ui.Textarea`, `ui.Checkbox`, `ui.Password`, whose `for` is
of the same kind) is one whole field: label, hint, error and control. Its
other props are a Go page's: `validate`, `submit`, `keep`,
`confirmLeave`, `noSummary`, `error`, `key`, `class`, `id`. The engine
checks every `for` at `ready`: a form field of the component's state, the
form itself on `ui.Form` and one of its fields on the others (a name the
form hasn't is refused with the nearest), never in a layout, a template
or a loop's item; a `ui.Form` without `for` is refused (a plain form is a
`<form onSubmit={…}>`, see Caps: form_errors). `ui.FormFor` stays E0393.

**The events.** The form's `onSubmit`, `onChange` and `onReset` are the
page's events, the form's values (`values`) their first argument and a
bound event's arguments after it. The engine runs them as a Go form runs
its handlers:

- a change (the visitor typing, leaving a field, picking a choice) binds
  what the browser sent — only the fields it sent, an unrendered field
  keeping its value — and runs every rule with the field's used state
  deciding what shows, as the forms guide's timing table has it; the
  host is called only for an `onChange`, after the checks;
- a submit binds the values (an unticked checkbox reads as false, the
  form having rendered it), runs every rule, and calls the host's
  `onSubmit` only once all pass, with the checked values. Its result's
  `errors` (under `form_errors`, as in Caps: form_errors) are the
  handler's `SetError` and `Fail`: a field's first message at the field,
  a name the form hasn't and `""` in the summary. A `navigate` in its
  result is the submit's redirect (a Go handler's `web.Redirect`). On
  success the errors go and the form empties, as a `FormFor` of a plain
  struct does — unless `keep`, or the handler loaded or reset the form;
- a submit's idempotency key, the busy state, a second submit waiting
  for the first, focus moving to the summary and the title starting
  "Error: " are a Go form's, unchanged.

**The clean call.** A form field with `"clean": true`, or a form with
`"clean": true` of its own, is checked by the host as a Go form's
`Clean<Field>` and `Clean` methods check it. The engine asks with `clean`
(engine → host): the instance's `state`, the `form` field's name, the `field`
to check (`""` for the form's own check), the form's current `values`, and
`live`, true while the visitor is still typing (a Go form's `forms.Live`: a
check that is slow or reaches outside answers no errors then, and its error
shows on submit, staying until the field changes).

```json
← {"id": 22, "method": "clean", "params": {"component": "Join", "session": "9f2c…", "state": {…},
   "form": "signup", "field": "email", "values": {"email": "taken@example.com", …}, "live": false}}
→ {"id": 22, "r": {"errors": {"email": ["That email address is already registered"]}}}
```

The result's `errors` are messages by field, `""` the form's own (its summary);
none, or `{}`, is a form that passes. A field's check runs once its rules
passed, as a Go form's does, and the form's own after every field's; the
answers of a field's check land at the field (`""` there means the field), and
the form's check may answer any field of the form, or the summary. An error
for a field the form hasn't, or an empty message, fails the call. As a Go form
does, the engine keeps a field's error until that field changes and the form's
until any does. A host that answers the clean call lists the `"forms"` cap, as
for choices; a manifest declaring `clean` from a host without it fails
`ready`.

**Dates.** A field of kind `date` holds a time as text: `"2026-12-08"`, or
`"2026-12-08T14:30"` when it has a time of day (an RFC 3339 time and
`"15:04"` are read too). `optional` lets it stay empty (`null`); `widget`
chooses the control: `date` (the default), `datetime-local` or `time`.

**The form's own markup.** The form's tags are kit components too: the
`<form for>` element is `ui.FormElement` (the same props as `ui.Form`, its
`class` and the element's own attributes the page's, no `vk-form`), and in it
`ui.FormLabel` (a field's label, or its content), `ui.FormControl` (`for`, `tag`
`input|textarea|select`, `type`, `value`, `lazy`, `raw`, `number`: the control
with the name, id, value, type, `autocomplete` and ARIA links the field's tags
give), `ui.Error`, `ui.Choices`, `ui.Summary` (without `for`: the enclosing
form's), `ui.Fieldset` and `ui.Field`; their `for` names a field as
`ui.Field`'s does, `{"p": ["signup", "email"]}`. The compilers write them from
`<form for={signup}>`, `<label for={signup.email}/>` and `<input
model={signup.email}/>`.

**The choices call.** A field with `choices_call` asks the host for its
choices whenever the form needs them — once per change or render, as a
Go form calls its `<Field>Choices` — with `choices` (engine → host): the
instance's `state`, the `form` field's name, the `field` and the form's
current `values`. The result's `choices` are the field's options, each
`{"value", "label"?, "group"?}`; a value twice fails the call. A value
no longer among them is cleared as the visitor changes the field it
depends on, and a submitted value that isn't one is an error ("Select
city from the list"), as for a Go form.

```json
← {"id": 21, "method": "choices", "params": {"component": "Join", "session": "9f2c…", "state": {…},
   "form": "signup", "field": "city", "values": {"country": "tz", "city": "", …}}}
→ {"id": 21, "r": {"choices": [{"value": "dar", "label": "Dar es Salaam"}, {"value": "arusha", "label": "Arusha"}]}}
```

**Without script.** The form posts to its page (the page's form twin, as
a Go page's): the page renders, the form's submit runs as over the
socket — the host's `onSubmit` called the same way — and the answer is
422 with the page showing the errors and the summary (the title starting
"Error: "), or 303 to the submit's redirect or back to the page. A form
checked over HTTP (`Vk-Form`) answers its report, as a Go form's.

**Messages and the app's forms config.** Every message is a Go form's —
"Enter full name", "Name must be 80 characters or less", "There is a
problem" — resolved through the app's catalogue in the visitor's
language. The manifest's top-level `"forms"` is the app's forms config,
what a Go app sets with `ui.Configure`:

```json
"forms": {"mark_required": true, "required_attr": false, "browser_checks": false,
          "messages": {"sw": {"validate.required": "Weka {label}", "form.problem": "Kuna tatizo", "Full name": "Jina kamili"}}}
```

`messages` is the catalogue by language (`forms.Translations`): message
keys, the form's own words and labels' texts, chosen by the request's
`Accept-Language` as for a Go app. The switches are `ui.Config`'s; the
browser constraint attributes (`min`/`max` on a number, `minlength` and
`maxlength` on digits, `required` with `required_attr`) and the browser's
checks (`browser_checks`) are written where a Go form writes them.

**Sharing.** An instance with a form shares no broadcast render: what its
visitor typed is its own.

**Caps.** `"forms"`: the host answers the `choices` and `clean` calls. A manifest
with a `choices_call` or `clean` declaration from a host without it fails `ready`; form
fields without one need no cap (the cap in the engine's reply tells the
host the engine knows forms: an engine without them refuses kind `form`
at `ready`). The Python SDK declares it when a page has a form.

**Python.** A form is a dataclass of `vuka.field(label=…, widget=…,
validate=…, msg=…, choices=…, depends=…)`s, its types saying what is
required (`T | None` optional); a page holds it as `signup:
vuka.Form[Signup]`. In a handler `self.signup` is the form: `values` (a
`Signup`, its fields also read and written as `self.signup.email`),
`dirty`, `changed`, `touched`, `errors`, `valid`, `submitted`, `saved`,
`load(record)` and `reset()`; the submit handler takes the checked
`Signup`, and `vuka.Invalid` answers its errors. A `<field>_choices(self)`
method on the dataclass answers the `choices` call. `vuka.configure_forms`
sets the manifest's `"forms"`.

A form's `Init` is the host's: the values its mount result sets are the form's
starting values.

**File fields.** A field of kind `file` is a Go form's `ui.File`, its tags
`accept` (the HTML attribute's list) and `max_size` (bytes; 10 MiB when
absent), `validate: "required"` when it must be filled. The browser sends the
file as it does a Go form's, ahead, with its ticket and a progress bar, or
posted as multipart without script, and the form keeps a signed reference, so a
submit failing elsewhere keeps the file. The field's value in the state is
`{"name", "size", "type"}`, or `null` for none: a host never sets one, and
returns it as it was given it or clears it with `null`. The submit's
event is given the same object with a `"ref"` as its argument, which
`read_upload` (or, in process, `Uploads.Open`) reads while that event runs; the
form consumes the file as a Go form does, when the submit succeeds.

Not in this version: formsets (`ui.Rows`).

**Forms in stream rows.** A stream's rows are forgotten once sent, and so is a
form in one (docs/ui/forms.md, "Forms in Stream Rows"). For a host: a component
declares the form's *type* without a state field, `"row_forms": {"rename":
{"type": "Rename", "fields": […]}}` (the same field declarations as a form's),
and a row's markup places it from the row's record: `<ui.RowForm form="rename"
values={t} key={t.id} onSubmit={rename(t.id)} submitLabel="Save"/>`. The engine
builds the form from `values` at each render (a transient host form; the key is
its identity's, `rename-form-<key>`), and the row's submit is a push of an event
of the component the engine names by itself (`vkrow~<form>~<event>`), not by a
method. On a submit it binds the fields into the form's type, runs the form's
checks (rules, `clean`) and, when they pass, calls the host's event with the
bound arguments and the checked values last. Failing checks, and the field
errors the host answers (`form_errors`), come back as the row's report, put in
place without rendering the row; a row's form checks only as it is submitted
(no `on_change`). Bound arguments are strings, numbers or booleans.

The Python SDK declares a row form as it does a form; the Go embed declares it
as the trailing struct of an event no `vuka.Form[F]` field holds, named by the
event: `func (p *Tasks) Rename(ctx, id int, f RenameForm) error`, placed by
`<ui.RowForm form="Rename" …/>`.

## Context processors

A host app's template variables (vuka-lang/web#181) are Go's context
processors (`web.ContextProcessors`, docs/web/context-processors.md) for
templates whose values a host computes: names every page, layout and
template component reads with no declaration, `{site.title}`, the value
never part of a page's state.

**Manifest.** `"context": [{"name", "fields", "personal"}]` declares the
host's variables. `name` is an identifier, given once, never a built-in's;
`fields` are the members a read may name after it (`site.title`) — absent
when the host doesn't know them (any member reads), `[]` for none;
`personal` says the value is one visitor's own.

**Built-ins.** The engine gives, with no host call and no cap: `request`
(`path`; `query`, each parameter's first value; `params`, the route's path
parameters), `csrfToken` (personal: the visitor's browser's token),
`messages` (personal: the visitor's flash messages, a list of `{level,
text}`, its members unchecked; see Flash), `page` (`title`,
`component`, `route`) and `ctx` (personal: the signed-in visitor; see
below). The table grows with the engine.

**`ctx`** (vuka-lang/web#217) is the identity the engine already holds,
read in markup with no host call — the name a host handler reads it by
(Python's `ctx.user`), one mental model across markup and code:

```html
if ctx.user {
  <span>{ctx.user.name}</span>
  if ctx.can("orders.read") {
    <a href="/orders">Orders</a>
  }
} else {
  <a href="/login">Sign in</a>
}
```

- `ctx.user` is the signed-in user's record (`load_user`'s `user`, its
  `id` added when it has none), `null` for an anonymous visitor or an
  app without the `identity` cap — so `if ctx.user` tests a sign-in —
  and `ctx.user.<member>` a member of it, unchecked.
- `ctx.can(p)` is the IR's operation `{"op": "can", "args": [<p>]}`:
  whether the user has the perm, matched as gates match (`orders.*`,
  `*`); `false` for an anonymous visitor. Its argument is any expression
  that is a string (a literal, a state path); another value fails the
  render. It is the server's alone: a signal binding's expression takes
  none (the browser holds no identity).
- `ctx.can(a, record)` is `{"op": "can", "args": [<a>, <record>]}`: the
  host decides whether the visitor may do the ability `a` to the record
  (a policy of the host's framework), with the **`can`** call
  (cap `"can"`): `{"ability", "record", "visitor"?}` → `{"allowed"}`. The
  record is the value the template reads, JSON; an absent record (null) is
  `false` with no call. The engine asks once per ability and record in a
  render, and a render asking is personal. A host that didn't declare the
  cap fails the render with what to add.
- `ctx.shared.<member>` reads the app's shared page data: the manifest's
  `context` variable named `shared` (personal, its `fields` typing the
  reads when it lists them, its value the host's context call), readable
  only as `ctx.shared`: a bare `shared.x` is E0379 in the compiler and an
  error of the manifest, and `ctx.shared` without a declared `shared` is E0379.
- `ctx` is read by its members, never whole (`{ctx}` is E0379, as is a
  member other than `user` and `can`, with the nearest — or, when the
  member is a template variable, `{ctx.site.title}`, with its bare read,
  `site.title`; a page's bare `user` or `can` that is no field and no
  variable is E0380 with the read under `ctx`, vuka-lang/vuka#684). The name is
  reserved in every host build, told the variables or not: a state field,
  a loop's item or a template variable named `ctx` is E0394 (the engine
  refuses such a manifest too).
- The engine fills it from the visitor's user as the call it renders for
  resolved it (see Identity): once per HTTP request, and on a live page the
  user its join resolved, so a sign-in or sign-out — which closes the
  session's live pages (4001) — shows on the reload. A render reading it
  is personal (it shares no broadcast render), and a cached page whose
  tree reads it is kept per visitor (see The page cache).

Apps keep context processors for app-derived data (a tenant, a cart's
count); `ctx` is the engine-known identity alone.

**IR.** A read is a path like a state read; no node of its own. Its root
resolves innermost first: an enclosing loop's `as`, then a field of the
component's state (a template component's param), then a variable — a
layout, which has no state of its own, reads a variable before the state
of the page it wraps. A path rooted at none of them is a manifest error
naming the nearest; a read naming a member a variable doesn't give
(`site.titel`, `csrfToken.x`) is one too. The compiler resolves the same
way when told the variables (`vuka ir -context <json> [-state a,b]`): a
member a variable doesn't give is E0379, a page's name that is no field
and no variable E0380 (with `-state`, the page's fields, which win a read
named like a variable), and a template component reading a variable
doesn't take it as a param. Without `-context` the compiler reads no
variables, as before.

**Protocol.** Engine → host, with the `"context"` cap (a manifest
declaring variables from a host without it fails `ready`):

| method | params | result |
|---|---|---|
| `context` | `{"name", "visitor", "url", "params"}` — the variable, who the render is for (the `session` cap's visitor; absent without it), the page's URL and its route's path parameters | `{"values": {…}}` — an object; with `fields` declared, only those members (a missing one is null) |

The results of `event`, `info` and `update` may carry `"refresh":
["cart", …]`: the processors of those variables run again on their next
read, which is the render after the call, so the spots showing them
change in that call's reply (Go's `web.RefreshVars`). A name the manifest
doesn't declare fails the call.

**Semantics** (Go's): a processor runs only when a render reads its
variable, at most once per request or live event, every later read of the
render sharing the value. A host's value records the page's URL as its
input: on a live page it holds across events while the page stays on its
URL, and runs again after a navigation to another URL or a `refresh`; a
personal one records the visitor too, so a session's cycle runs it again. The
values are never sent to `mount`, `event`, `info` or `update`. A render
reading a personal variable makes its page's instance the session's own
(`ui.ReadPersonal`): it never shares a broadcast render, nor takes another
session's — excluded from the group, not hashed into its key.

**Engine-side.** The engine lists one `web.VarFunc` per variable in its
app's `web.ContextProcessors` — the built-ins' its own, each host
variable's the `context` call — so web's store keeps them per request and
per live connection; ui's host renderer reads them through the render's
variable source (`ui.VarSourceOf(ctx)`) and records personal reads.

**Python.** `@vuka.context_processor` (or `("name")`, `(personal=True)`)
on a function returning a dataclass or `TypedDict` (fields declared and
checked at startup) or a `dict` (fields absent); the variable is named
after the function. It takes provided services and `vuka.Context`
(`call == "context"`, no `session`) like a handler, and may be an `async
def`. The SDK marks a processor personal when it takes `vuka.Context` and
reads `visitor` or `user`. `vuka.refresh("name")` in an event, `info` or
`update` handler is the result's `refresh` (a no-op in `mount`). Startup
errors carry the template's file:line and the nearest name: a variable or
field no processor gives, two processors of one name, a processor named
like a built-in, a processor's parameter nothing provides. The SDK passes
`-context` and `-state` to `vuka ir` when the app has processors, and
declares the `context` cap then.

### Caps: streams and presence

Two caps name result fields and manifest kinds an engine takes; the
engine lists them in `ready`'s reply when it knows them, so a host can
tell an engine that predates them (which would ignore the fields) and
fail its start instead of dropping a page's rows.

- **`streams`** (vuka-lang/ui#151) — a state field of kind `"stream"` is a
  list the engine sends once and forgets, as a Go page's `ui.Stream`
  field is: its rows are never in the state, and the browser keeps them.
  The manifest gives the path of a row's key and, optionally, the limit
  the stream starts with at each mount and the end it trims:

  ```json
  "messages": {"kind": "stream", "key": ["id"], "limit": 200, "trim": "end"}
  ```

  A result of `mount`, `event`, `info` or `update` carries operations on
  it, in the order they apply — `ui.Stream`'s methods, one each:

  ```json
  "streams": {"messages": [
    {"op": "insert", "rows": [{"id": 7, "text": "hi"}]},
    {"op": "prepend", "rows": […]},
    {"op": "insert_at", "at": 2, "rows": […]},
    {"op": "delete", "keys": [3]},
    {"op": "reset", "rows": […]},
    {"op": "limit", "limit": 50, "trim": "start"}
  ]}
  ```

  The next reply carries them as the stream's batch — the rows inserted
  and the keys deleted, never the list — and the engine drops them once
  it is written. An insert of a key the browser holds morphs that row in
  place; a reset replaces every row; a limit trims as `ui.Stream.Limit`
  does. A row without a key at the manifest's path, an unknown op, or a
  stream field in `state` fails the call, the instance keeping its state
  and its rows. Each mount starts the stream afresh (its first batch
  resets the browser's rows).

  The template's container is the stream form of the IR (see the Template
  IR section): the `stream` node last among the container's attributes,
  the `rows` node its only content, a row one element rendering its key
  in `data-vk-row`. A loop over `messages.Rows()` that is its element's
  only content compiles to it; the Go backend's E0353, E0354 and E0355
  hold. A row's `send` names the page's event, as a Go row's `ui.JS.Push`
  names the owner's method, so a row rendered long ago still works.

- **`presence`** (vuka-lang/ui#152) — a result tracks the instance on a
  topic under a key, with any JSON meta, or stops:

  ```json
  "track":   [{"topic": "room:lobby", "key": "ada", "meta": {"name": "Ada"}}],
  "untrack": ["room:lobby"]
  ```

  One membership per instance and topic (tracking again replaces it);
  unmount ends them all. A state field of kind `"presence"` holds a
  topic's members — `[{"key", "metas": […]}…]`, by key, a meta per
  instance — which the engine puts in the state it renders, never in the
  state it sends the host:

  ```json
  "online": {"kind": "presence", "topic": {"path": ["room"]}}   // or {"const": "lobby"}
  ```

  Each change is a diff, `{"joins": {key: {"metas": […]}}, "leaves": {…}}`,
  which the engine publishes as a broadcast (and so through its relay):
  an instance showing the topic's list, or tracking on it, renders again;
  one whose topics include the topic also gets it as an `info` call
  carrying `"presence": <diff>` and `"data": null`. Across replicas a
  list holds every engine's members, and a change on one engine is a
  diff on each (see Replicas).

New IR nodes (the stream form):

```text
stream  {"t":"stream", "p":["messages"]}                      between the container's attributes, last
rows    {"t":"rows", "over":["messages"], "as":"m", "key":["id"], "tree":<tree>}   the container's only content
```

### Element reads and bound fields

What a Go page's `this.value` event arguments and `@ui.Bind` fields are
(vuka-lang/vuka#639), with the engine doing the work.

**Element reads.** A `send`'s arg may be `{"el": "value"}`, `{"el":
"checked"}` or `{"el": {"attr": "data-id"}}` — the template's
`this.value`, `this.checked` and `this.<attr>` (a dashed name written in
camelCase, `this.dataId`), allowed only as an event call's arguments
(E0386 elsewhere). The engine renders each as the browser runtime's read
marker, so the browser reads the element when the event fires, and the
host gets what it read among `event`'s `args`: a value's text, a
checkbox's `true`/`false`, an attribute's text or null. No new call.

**Bound fields.** A state field the page's inputs write is declared
`"bind": {"debounce": ms}` in the manifest's `state` (`ms` ≥ 0, the
browser's wait after the last keystroke). The template's `bind:value={q}`
on an `<input>`, `<select>` or `<textarea>` compiles to `{"t":
"bindvalue", "field": "q", "pace": null}`; `bind:value.debounce.500ms`
and `.throttle.1s` give `"pace": {"kind": "debounce" | "throttle", "ms":
n}` in place of the field's debounce. The field is a bound state field
named bare (E0387 otherwise; a manifest error in the engine), never in a
layout or a template. The engine renders the field's value as the
element's `value` and the binding Go's `ui.BindValue` renders: the pace,
then a push of the field's write, the element's value as the event's.

A write is the engine's to apply: it converts the value to the field's
kind (a string as typed; an int, a float or a bool parsed, an empty one
null; `any` a JSON value when the text is one, else the text — one that
doesn't convert fails the write), and a value equal to the field's calls
nothing. Then:

- a component without `"on_change": true` makes **no host call**: the
  state changes in the engine, the page re-renders, and a URL-bound field
  writes the address, as an event changing it does (the browser's patch
  to that address is the page's own move, answered without `update`);
- a component declaring `"on_change": true` makes **one `change` call per
  write**, the state with the write applied and `changed` naming the
  fields it changed; the result is `event`'s (`{"state"}`, and
  `subscribe` under `resubscribe`). An `err` reply fails the write and
  the instance keeps the state it had before it.

`"bind"` is the cap of a host answering `change`: a manifest declaring
`on_change` from a host without it fails `ready`. Bound fields without
`on_change` need no cap. Python: `q: vuka.Bind[str] = vuka.Bind(debounce=300)`
(`vuka.Bind[vuka.Url[str]]` for URL state too) and an optional
`on_change(self, changed)` hook, injected and possibly `async` as any
handler.

```json
← {"id": 12, "method": "change", "params": {"component": "Search", "session": "9f2c…",
   "state": {"q": "ap", "shown": ["apple", "apricot", "banana"]}, "changed": ["q"]}}
→ {"id": 12, "r": {"state": {"q": "ap", "shown": ["apple", "apricot"]}}}
```

## Endpoints

A host app serves plain request/response routes beside its live pages —
a JSON API, a file export, a webhook — under the `endpoints` capability
in `ready`'s `caps`. Nothing renders and nothing is kept between calls.

The manifest declares them: `"endpoints": [{"method", "path", "params",
"limit"?}]` (`limit`: see Rate limits).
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
  proxy headers stay with the engine — but under a token-only API prefix
  Authorization joins them (see APIs: tokens and CORS).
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
  before reading); a larger response is refused — unless it is
  streamed (cap `stream`: see Streamed bodies and raw requests).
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

## Uploads

A page takes files through **upload fields**, under the `uploads`
capability in `ready`'s `caps`. The engine owns the upload endpoint and
the files, exactly as it does for a Go form's `ui.File` field; the host
declares the field and reads finished files in its events. The host
never sees a refused file, never holds one between calls, and may run on
another machine than the engine.

The manifest declares a field of kind `upload` in a component's `state`:

```json
"state": {
  "avatar": {"kind": "upload", "accept": "image/*", "max_size": 2097152},
  "docs":   {"kind": "upload", "max_entries": 3}
}
```

`accept` is the HTML attribute's list (`image/*`, `.pdf`,
`application/pdf`), matched against the file's name, its declared type
and the type its first 512 bytes sniff as — the `ui.File` rule; `max_size`
is bytes (default 10 MiB, `ui.DefaultFileMax`); `max_entries` how many
files the field holds at once (default 1: a new file replaces the one
held once it is stored). An upload field has no `url`; the other kinds
take none of the three keys.

**The control.** The template writes `<input type="file"
upload={avatar}/>` (a static `class` allowed, nothing else); the compiler
emits `{"t":"upload","field":"avatar"}` between tags, outside any `for`,
in a page's or a live (embedded) component's tree (not a layout's or a stateless template component's); each instance of a live component has uploads of its own. The
engine renders the markup of a `ui.File` field's control — the field's
hidden reference, ticket and refusal inputs, the file input
(`name="_vk_file.<field>"`, `accept`) and a `<progress>` bar — so the
browser runtime sends a chosen file as it sends a Go form's: at once,
over HTTP, to the app's upload route (`POST /_vuka/upload`), the body
the file, `Vk-Upload` the field's ticket, `Vk-Upload-Name` its name. The
route also takes `multipart/form-data`: a part `_vk_upload.<field>` (the
ticket) before a part `_vk_file.<field>` (the file). The ticket is an
HMAC of the instance's session, the field and an expiry (24 hours),
under a key the engine makes at start. The answer is the runtime's:
`200 {"ref","name","size"}`, or `{"error": rule}` with 413 `max`, 415
`accept`, 409 `entries`, 400/410/500 `failed`.

**Limits, engine-side.** A `Content-Length` over `max_size` is refused
before a byte is read; otherwise the file is read through a limit of
`max_size + 1` and refused when it passes it. A type the field doesn't
accept is refused after the first 512 bytes. A field holding
`max_entries` files refuses another (`entries`). A refused file is never
stored and the host hears nothing of it.

**What the page reads.** The field's value, the engine's alone, is
merged over the host's state at each render: `{"entries": [{"name",
"size", "type", "progress", "done"}…], "error", "busy"}` — every file,
those going up included with their `progress` (0–100, by the request's
length; 0 when unknown); the rule of the last refusal (`""` once a file
is taken); whether a file is going up. The control's `<progress>` shows
the engine's progress while one is. The engine tells the instance its
uploads changed — a file started, each tenth of it (each MiB without a
length), stored, refused — and it renders again; no host call is made.
A host's state never carries an upload field: a returned state holding
one is refused, as an undeclared field is. A component with upload fields
shares no broadcast render (its controls carry its own tickets).

**Handoff: engine-held files and a read call.** An `event` call carries
`"uploads": {"<field>": [{"ref", "name", "size", "type"}…]}`, the
field's stored files (absent when there are none); `type` is the sniffed
type, else the declared one. The host reads a file with `read_upload
{"ref", "offset", "max"}`, which answers `{"data", "eof"}` — at most `max`
bytes, and never more than **1 MiB** per call (a 1 MiB chunk is a frame
of about 1.4 MB, well under the 64 MiB frame cap), standard base64.
A read is valid only while the event that was given `ref` runs: outside
it the answer is the err code `not_in_event`; for a file consumed, of an
instance gone or never given, `gone`; an offset outside the file,
`bad_params`. Chosen over an inline handoff (the bytes in the `event`
params) because a file may be as large as `max_size`, which a frame
shouldn't carry whole; an event that doesn't touch its files moves none
of their bytes; and a host on another machine reads them over the same
socket with no shared filesystem.

**In process.** A host in the engine's own process (the embedded host) opens
a file without the call: `Uploads.Open(ref)` (ui) and `engine.Engine.OpenUpload`
(web) answer with a reader on the file kept, under `read_upload`'s rules
(`gone`, `not_in_event`) and with the same consumption.

**Cleanup, mirroring `ui.File`.** A file is consumed once: when an event
that read it (any `read_upload` of its `ref`) succeeds, its file is
removed and it leaves the field. An event that fails keeps every file —
as a Go form failing on another field keeps its file — and one that
reads nothing keeps them too. Files an instance never consumed are
removed when it unmounts; the store (a directory of the machine, as for
`ui.File`) removes any left behind after `ui.FileTTL` (24 hours).

A manifest with an upload field from a host that didn't declare the
`uploads` cap fails `ready`, as guards without their cap do.

- Python: `avatar: vuka.Upload` (any file, one at a time) or `avatar:
  vuka.Upload = vuka.Upload(accept="image/*", max_size="2MB",
  max_entries=1)`; in an event, `ctx.uploads("avatar")` is the field's
  files, each `name`, `size`, `type`, `read()`, `open()` (a binary stream)
  and `chunks()`, reading over `read_upload` 1 MiB at a time; the field is
  left out of the state. `vuka.testing`'s `LivePage.upload(field, data)`
  sends a file as multipart.

## Streamed bodies and raw requests

(vuka-lang/web#192.) Two protocol parts that make whatever the engine
doesn't model yet buildable host-side — a download of any size, a CSV
export, server-sent events, a webhook, a proxy — without another engine
change: **streamed responses** (cap `stream`), an endpoint's or a raw
handler's body sent as it is produced, and **raw prefixes** (cap `raw`),
path prefixes whose every request reaches the host as it came, its body
read as it arrives. Both mirror what a Go handler does with its
`http.ResponseWriter` and `*http.Request`: write and flush as you go, read
the body as a stream, the client going away ending the work.

### Streamed responses (cap `stream`)

With `stream` in ready's caps, the engine's `request` and `request_raw`
calls carry **`req`**, a string naming the HTTP request among the engine's
requests in flight (opaque, engine-issued; frame ids can't serve, as they
are per connection and the host may serve from several). A result may
then **begin a stream** in place of a body:

```json
← {"id": 4, "r": {"status": 200, "headers": {"Content-Type": "text/csv"}, "stream": true}}
```

`stream: true` excludes `body`; `heartbeat` (seconds, 1–3600) is allowed
with a `text/event-stream` content type only. The engine writes the
status and headers at once and flushes them; the body follows as the host
sends it, with `body_chunk` requests (host → engine) on the connection
that answered the call:

| method | params | result |
|---|---|---|
| `body_chunk` | `{"req", "seq", "data"?, "end"?, "error"?, "trailers"?}` | `{}` once the chunk is written to the client and flushed |
| `stream_cancel` (engine → host, its reply ignored) | `{"req"}` | `{}` |

- `seq` numbers a stream's chunks from 0, the last (`end`) included. The
  engine runs a host's requests side by side, so it applies a stream's
  chunks in `seq` order whatever order they arrive in.
- `data` is standard base64 of at most **1 MiB** (decoded); absent or
  `""` for none. `end: true` ends the body (it may carry data too).
- **Flow control — a window of 4.** A chunk's reply is its credit: it
  comes once the engine has written the chunk to the client and flushed
  it. A host has at most **4** chunks of one stream unanswered (`seq` at
  most the last answered + 4); a chunk past the window is the err
  `window`, and the stream is aborted. So the engine holds at most 4 MiB
  of a stream's body, whatever its size, and a client reading slowly
  slows the host: a producer whose window is full is suspended until a
  credit comes back. (A host may keep a smaller window: 1 is
  write-and-wait.)
- `error` (`{"code", "message"}`, with `end`) is the host failing after
  the headers went out: the status can't change, so the engine **aborts**
  the response — the client sees it cut short (HTTP/1.1: no final chunk;
  HTTP/2: a reset stream), never a clean end — and logs the error.
- `trailers` (with `end`) are HTTP trailers by name; framing and
  hop-by-hop names are refused (`bad_params`), as are trailers on a
  response with a Content-Length.
- A chunk for a stream that has ended — its client gone, cancelled,
  aborted, unknown — is the err `gone`: the host stops producing.
- **Cancel.** When the client goes away (its connection closes, or one
  chunk's write stalls past **60 s**), the stream is aborted and the
  engine sends `stream_cancel {"req"}` on the stream's connection — the
  host stops its producer even while it waits on something of its own
  (an SSE source between events). The engine stopping cancels its streams
  as the shutdown closes their requests. The stream's connection closing
  (a process gone) aborts the stream.
- **Heartbeat.** For an event stream with `heartbeat`, the engine writes
  a comment line (`:\n\n`) whenever that many seconds pass with no chunk,
  keeping proxies and the browser's EventSource from timing the stream
  out. The host's chunks must then end on an event's boundary (an SDK's
  `sse` helper sends one event per chunk). An event stream also gets
  `Cache-Control: no-cache` (unless the host set one) and
  `X-Accel-Buffering: no`, and is never compressed — what a Go app's
  event stream gets.
- **Headers.** An endpoint's streamed response takes the endpoint
  allowlist plus `Content-Length` (a download's progress); a stream
  ending short of a declared length, or passing it, is aborted. HEAD
  writes the headers and cancels the stream. A stream with 204 or 304 is
  refused (500), as a body is.
- **Never cached.** The page cache keeps no streamed response, whatever
  the endpoint's `cache` says, and the shared cache never sees one.
- A response not streamed keeps the 1 MiB cap; an endpoint's request
  body keeps it too (a larger one belongs to a raw prefix or an upload
  field).

### Raw prefixes (cap `raw`)

The manifest declares path prefixes the host answers whole:
`"raw": [{"prefix": "/hooks/"}]`. A prefix covers its path and every path
under it (`"/hooks/"`: `/hooks`, `/hooks/…`; `"/"`: everything), each
prefix once; the longest prefix covering a path takes it. A manifest with
raw prefixes from a host that didn't declare `raw` fails `ready`, as
upload fields without `uploads` do; `raw` needs `stream` (its bodies are
read through `req`).

**Routing: the engine's routes win.** At ready the engine registers its
own routes, the pages and the endpoints; a request under a raw prefix
reaches the host only when none of them takes its path and method. A
page at `/hooks/status` keeps the methods a page answers there (GET, HEAD,
and POST for its forms); a PUT there reaches the raw handler. `/_vuka/…` (the live socket, uploads, scripts), the static
assets and the toolbar are never the host's.

**Everything before routing applies**, as it does to a Go app's handler:
a CORS prefix's preflights and allowed origins, a token-only prefix's
cookies taken off and its Set-Cookie dropped, a bearer credential
signing the request in (or a 401 for one that doesn't verify), the
cross-origin check (a browser's cross-site write is refused outside a
CORS or token-only prefix; a server's request carries no Origin and
passes), the security headers and compression.

Engine → host, one call per request:

| method | params | result |
|---|---|---|
| `request_raw` | `{"req", "prefix", "method", "url", "path", "query", "headers", "remote", "body"?, "visitor"?, "base"?}` | `{"status", "headers", "body"?, "stream"?, "heartbeat"?}` |

- `method` is the request's (any token: GET, PROPFIND, …); `url` the path
  and query as sent; `path` the decoded path; `query` the query's values
  by name; `remote` the client's address as the engine reads it (the
  app's trusted proxies honored).
- `headers`: **every** request header by lower-case name, several values
  joined by `", "` — Authorization included — except Cookie (the
  engine's: the visitor is `visitor`, with the `session` cap) and the
  hop-by-hop ones (Connection, Keep-Alive, Proxy-Connection, TE,
  Trailer, Transfer-Encoding, Upgrade).
- `body`: `{"length": n}` when the request has a body (its
  Content-Length, -1 when it is sent chunked); absent for none. The
  host reads it with `read_body` — upload-style chunking, pulled:

| method | params | result |
|---|---|---|
| `read_body` (host → engine) | `{"req", "max"?}` | `{"data": "<standard base64>", "eof"}` |

  Reads are sequential (no offset: the body is read once, as it
  arrives): at most `max` bytes, never more than 1 MiB (the default),
  at least one unless `eof`. A read waits for the client's next bytes,
  so a host reading slowly slows the client — the engine buffers
  nothing. The body is capped by the app's `server.max_body` (32 MiB by
  default, negative for none): a Content-Length over it is a 413 without
  a call, and a read passing it the err `too_large`, which the call's
  err (any `too_large`) answers 413. A read is valid while the call runs
  or its stream is open; after, `gone`. A body the host doesn't read is
  discarded.
- The result: `status` 200–599 (absent: 200); `headers` by name, each a
  string or a list of strings (Set-Cookie several times), any name but
  the hop-by-hop ones and, without a stream, Content-Length (the
  engine's); a value with a control character refused. `body` as an
  endpoint's (`json`, `text`, `base64`; 1 MiB at most), or `stream: true`
  (with the `stream` cap), never both. A refused result is a 500, logged.
- Errors map as an endpoint's (`bad_request` 400 … `unknown_method` 501),
  plus `too_large` 413.
- Raw responses are never cached, carry no flash and write no session
  (a session write belongs to an endpoint or a page).

```json
→ {"id": 9, "method": "request_raw", "params": {"req": "r7", "prefix": "/hooks/", "method": "POST", "url": "/hooks/git?x=1", "path": "/hooks/git", "query": {"x": ["1"]}, "headers": {"content-type": "application/json", "x-signature": "…"}, "remote": "203.0.113.9", "body": {"length": 5321}}}
← {"id": 3, "method": "read_body", "params": {"req": "r7"}}
→ {"id": 3, "r": {"data": "eyJyZWYi…", "eof": true}}
← {"id": 9, "r": {"status": 202, "headers": {"Content-Type": "text/plain"}, "body": {"kind": "text", "data": "queued"}}}
```

### The connection decision

Streams share the host's connections; none is claimed. A stream's frames
are requests like any (`body_chunk` up, `read_body` down) interleaved
with the other calls on the connection that answered its call — the
process holding the producer — and the begin is that call's reply, so:

- the `request`/`request_raw` call ends at the begin: the pool counts it
  in flight (and against the process's `concurrency`) only until then,
  so a long download or an event stream occupies no call slot and holds
  no session's order (endpoints and raw requests name no session);
- a session's live events and other sessions' calls keep flowing on the
  same connection while a stream runs: a chunk is at most ~1.4 MB on the
  wire, so it delays a call behind it by one chunk's write, and the
  window keeps a stream from queueing more than 4 of them;
- the host runs the producer outside its call workers (an SDK: a thread
  or a task per stream), so its worker pool stays free for calls.

Claiming a connection per stream (or a dedicated socket) was the
alternative: it isolates a stream's bytes but turns every open event
stream into a process taken from the pool, which a host with N processes
and N+1 subscribers can't serve, and it adds a dial per stream.

### Python

`vuka.stream(source, content_type=…, headers=…, status=200)` returned from
an endpoint or a raw handler: `source` an iterable or async iterable of
`bytes` (or `str`, UTF-8) — a generator, an async generator. The SDK
advances it only while the window has room (backpressure suspends it),
splits a yield over 1 MiB, and on a cancel closes it: a sync generator
gets `GeneratorExit` at its next `yield`, an async one `CancelledError` at
its current `await`. `vuka.sse(source, heartbeat=15, headers=…)` frames
`str` (data), JSON values and `vuka.Event(data, event=, id=, retry=)` as
server-sent events. `@vuka.raw("/hooks/")` on a function taking a
`vuka.RawRequest` (`method`, `url`, `path`, `query`, `headers`, `remote`,
`visitor`; `body()`, `text()`, `json()`, `chunks()`, async `achunks()`)
and returning a `vuka.Response` (any headers, status, a body or a
stream), `bytes`, `str`, `None` (204) or a stream.

## Sessions and the visitor

(vuka-lang/web#167.) The engine owns the visitor's cookie and the
server-side session it names, as a Go app's auth module owns its sign-in
session. A host reads the session in the call's context and writes it
through a declared result; it never sees a cookie, and no result sets one
(an endpoint's response headers exclude `Set-Cookie` already).

- **Cap `session`.** A host listing it gets the visitor on its calls and
  may write the session; without it the engine sets no session cookie and
  the frames are as before.
- **The cookie.** `vk_visitor`: 32 random bytes (base64url), `HttpOnly`,
  `SameSite=Lax`, `Path=/`, `Max-Age` 14 days (auth's session TTL),
  `Secure` on HTTPS (`X-Forwarded-Proto: https` counts) or with the
  engine's `--secure-cookie` (auth's `SecureCookie`). The engine sets it
  on the first HTTP response a browser without a live one gets — a
  page's first render, an endpoint's answer, never a static file's (see
  `assets`) — because a live page's
  socket has no response to set it on: the socket carries the cookie its
  page's response set, so events write the session server-side. The CSRF
  protection counts it as a session cookie, as auth's.
- **`"visitor"` param.** `mount`, `event`, `info`, `update`, `guard` and
  `request` carry `"visitor": {"id", "values", "user"}`. `id` is the
  session's id: the SHA-256 (hex) of the cookie's value — never the value,
  so a host's logs hold no working cookie — stable across the visitor's
  pages, tabs and requests until the session is cycled or ends, and
  distinct from the per-instance `session`. `values` is the session's
  values object (`{}` for none), read at each call, so two tabs see each
  other's writes on their next call. `user` is the signed-in identity
  under the `identity` cap (see Identity), else `null`. Two
  browsers are two visitors; a parked page is adopted only by its own
  visitor's join.
- **`"session"` result.** The results of `mount`, `event`, `update` and
  `request` may carry `"session": {"set": {…}, "delete": […], "cycle":
  true}`, applied once the call returns: `set` values (JSON) replaced,
  `delete` names removed, `cycle` a new id and cookie with the values
  kept — the sign-in rotation, so an id planted before it is worth
  nothing after — and the old session's live pages closed (4001: they
  reload under the new one). A cycle sets a cookie, so it needs an HTTP
  response: a `request`'s or a first-render `mount`'s; from an `event`,
  an `update` or a live join's `mount` it is that call's error
  (`session_cycle_live`), as a Go app's `auth.SignIn` from a live event
  is, and nothing of the write applies. `info` results write no session
  (an error: a topic's message may reach many visitors, and a shared
  broadcast group's one answer stands for all of them); `guard` results
  have no `session` (a guard changes nothing).
- **The store.** The engine's store (see The store): by default its
  memory, as auth's default `MemorySessions` — ended with the engine, not
  shared between engines; with `[server] store = "redis"` or `"db"` kept
  across restarts and shared by every engine of the app. A session's
  entry is made by its first write and lasts 14 days. A session that
  ended gets a new cookie on the visitor's next HTTP request.
- **Identity.** A host without the `identity` cap keeps its signed-in
  user's id among the session's values, cycling the session when it signs
  one in; with it, the engine signs visitors in (next section).

```json
← {"id": 10, "method": "event", "params": {"component": "Cart", "session": "4c…", "state": {"count": 0},
   "event": "Add", "args": [], "visitor": {"id": "e3b0…", "values": {}, "user": null}}}
→ {"id": 10, "r": {"state": {"count": 1}, "session": {"set": {"count": 1}}}}
← {"id": 11, "method": "request", "params": {"endpoint": "/signin", "method": "POST", …,
   "visitor": {"id": "e3b0…", "values": {"count": 1}, "user": null}}}
→ {"id": 11, "r": {"status": 303, "headers": {"Location": "/"}, "session": {"set": {"user_id": 7}, "cycle": true}}}
```

The Python SDK: `ctx.visitor` (handlers and guards) and `req.visitor`
(endpoints) are a mapping of the values with `id` and `user`;
assignments and deletions are the result's `session`, `visitor.cycle()`
its `cycle`; `ctx.user` is `ctx.visitor.user`.

## Identity

(vuka-lang/web#180, vuka-lang/python#38.) Under the `identity` cap,
which needs `session` (ready fails without it), the engine signs a host
app's visitors in as a Go app's auth module signs its users in, the host
standing for the app's `Users`: it answers `load_user` (Go's
`Users.Load`) and checks passwords itself (Go's `FindLogin` and hash
check). A manifest with `identity` or a gate from a host without the cap
fails `ready`.

**Manifest.** `"identity": {"login", "user_cache", "live_recheck",
"roles", "throttle", "failed_login_time"}`, every key optional, durations
Go duration strings — `auth.Config`'s `LoginPath` (`"/login"`),
`UserCache` (`"0s"`: once per HTTP request), `LiveRecheck` (`"60s"`, a
negative duration for never), `Roles` (`{"clerk": ["orders.*"]}`),
`Throttle` (`{"per_login": 5, "per_ip": 50, "window": "15m"}`) and
`FailedLoginTime` (`"300ms"`, negative for none). A route or an endpoint
may carry `"auth"`, one of `{"require": "user"}`, `{"requires": [perms…]}`,
`{"requires_any": [perms…]}` — Go's `@auth.Required`, `@auth.Requires`,
`@auth.RequiresAny`; perms match as Go's (`orders.*`, `*`). Without one a
route or endpoint is open to everyone, as with `auth.Config.PublicByDefault`
(the Go default, deny unless marked public, isn't in this version).

**`load_user {"id"}`** answers `{"user": <object>, "perms"?: […],
"roles"?: […]}` or `{"user": null}` when there is no such user. The
engine expands roles through `identity.roles`. Calls then carry
`visitor.user` as `{"id", "perms", "roles", "record"}` (`record` is
`load_user`'s `user`), or `null`.

**Sign-in and sign-out** are session writes:
`"session": {"sign_in": {"user": "7"}}` and `"session": {"sign_out":
true}`, beside `set`/`delete`, in the results that may write.
- `sign_in` loads the user afresh (`load_user`, the cache bypassed; none
  found is the error `no_user`), applies `set`/`delete`, gives the
  session a new id and cookie with its values kept, and closes the old
  session's live pages (4001) — `auth.SignIn`.
- `sign_out` ends the session, values and sign-in together, begins a new
  one (a new cookie) holding the write's `set`, drops the user's cached
  copy and moves its permission version, and closes the old session's
  pages — `auth.SignOut`. Signing out a visitor who isn't signed in
  changes nothing, even over a socket.
- Both set a cookie, so like `cycle` they need an HTTP response: from an
  `event`, an `update` or a live join's `mount` they are that call's
  `session_cycle_live` error and nothing of the write applies. Both in
  one write is `bad_result`, as are `sign_in` without a user and a failed
  `login` with a `sign_in`.

**Which user a call sees.** An HTTP request resolves its visitor's user
once: from the cache when `user_cache` keeps it, else `load_user`. A
user `load_user` no longer finds signs the session out and closes its
pages. A live page keeps the user its join resolved: its events, infos
and updates call nothing, until the user's permission version moves
(`refresh_user`, a sign-out), when the next call loads it again (Go's
`current`). Every `live_recheck` the page's live check (web's
`LiveCheck`, every `LiveCheckEvery`) loads the user afresh and closes the
page when it is gone or its perms or roles changed; a page whose session
was signed out or into another user closes at its next check.

**`refresh_user {"id"}`** (host → engine) drops the cached user and moves
its version — `auth.Refresh`: call it after changing a user's perms,
roles or record. It reaches this engine only.

**Gates** decide before the host hears of the request, ahead of a route's
guards. An anonymous visitor's page visit gets a redirect to
`identity.login` with `?next=<the page>` (a 302 over HTTP, a redirect
reply to a live navigation or join), as does an endpoint a browser asks
for (`Accept: text/html`; 303 for methods other than GET and HEAD); any
other anonymous request is a 401, and a visitor without the perms gets a
403. An event of a gated page is refused once its user can no longer
pass the gate (Go's `guardEvent`). Code guards still run, and read
`visitor.user` for what a declaration can't say (an owner check).

**Login throttle.** A result's `"session": {"login": {"login", "user"?,
"ok"}}` reports a password check: what the visitor typed, the account it
found, whether the password was right. The engine counts it in web's own
throttle (`auth.Throttle`): per login (case- and accent-folded), per
account and per client address (`web.ClientIP`). A failure is counted
and its answer padded to `failed_login_time` from the call's start; a
success while the login or account is locked refuses the whole result —
429 with `Retry-After` (seconds + 1) and Go's message ("too many failed
logins; try again in 15 minutes") for a request or a first render, the
same error for another call — else it clears their failures. Before
checking a password a host may ask: `login_wait {"call", "login",
"user"?}`, where `call` is the `visitor.call` the engine put on the
`request`, `event` or `mount` being served (valid while it runs; else the
err code `not_in_call`), answers `{"retry_after": 0}` or the seconds to
wait and the message.

```json
← {"id": 4, "method": "request", "params": {"endpoint": "/login", "method": "POST", …,
   "visitor": {"id": "e3b0…", "values": {}, "user": null, "call": "9a1f…"}}}
→ {"id": 7, "method": "login_wait", "params": {"call": "9a1f…", "login": "ann@example.com", "user": "7"}}
← {"id": 7, "r": {"retry_after": 0}}
→ {"id": 4, "r": {"status": 303, "headers": {"Location": "/"},
   "session": {"sign_in": {"user": "7"}, "login": {"login": "ann@example.com", "user": "7", "ok": true}}}}
← {"id": 5, "method": "load_user", "params": {"id": "7"}}
→ {"id": 5, "r": {"user": {"id": "7", "name": "Ann"}, "roles": ["clerk"]}}
```

Python: `@vuka.users` on `def load(id: str, …services) -> User | None`
(async allowed; its keyword arguments are the manifest's `identity`);
`ctx.user` is the loader's dataclass rebuilt from `record` (else the
dict), `ctx.visitor.user_id`, `.perms`, `.roles`, `.can(perm)`;
`vuka.sign_in(id, login=…)`, `vuka.sign_out()`, `vuka.login_failed(login,
user)` write the result's session; `vuka.login_wait(login, user)` returns
`vuka.Throttled(retry_after, message)` or `None`; `vuka.refresh_user(id)`;
gates `vuka.require_user`, `vuka.requires(…)`, `vuka.requires_any(…)` in a
page's `guards=` or an endpoint's `auth=`. A gate, or a sign-in call in
the app's code, without a loader is a startup error. `vuka.testing`'s
`app.as_user(id)` and `app.sign_out()` sign its client in and out.

## APIs: tokens and CORS

(vuka-lang/web#188.) Clients that aren't the app's pages — a mobile app,
a CLI, a partner's server, a script on another origin — call a host app's
endpoints under prefixes the manifest declares an API, as a Go app
declares them with `web.TokenOnly` and `web.CORS`, and sign in with a
bearer credential, as a Go app's auth module reads `Authorization:
Bearer`. Sessions stay the browser's path; tokens are the API's.

**Manifest.** `"api": [{"prefix", "token_only", "cors": {"origins",
"methods", "headers", "expose_headers", "credentials", "max_age"}}]`.
`prefix` covers its path and every path under it (`"/api/"`: `/api`,
`/api/…`); each prefix once; an entry says `token_only` or `cors` or
both. `cors` is `web.CORSConfig` with its defaults: `origins` exact
(`["*"]` alone for any), `methods` GET, HEAD and POST, `headers`
Content-Type (and Authorization under a token-only prefix; `"*"` echoes
what a preflight asks), `max_age` a Go duration (`"5m"`; negative:
never), `credentials` never with `"*"` nor under `token_only`. A page
route, or `identity.login`, under a token-only prefix is a manifest
error: a page needs the visitor's cookie. What `web.CORS` refuses (an
origin with a path, a wildcard, `"null"`) fails `ready` with web's codes
(E0430, E0431).

**What the engine does, before routing.** A CORS preflight (OPTIONS with
`Access-Control-Request-Method`) under a CORS prefix is answered 204 with
the allowed methods, headers and max age — no route, middleware, gate or
host call — and every answer under the prefix carries
`Access-Control-Allow-Origin` (and `Expose-Headers`) for an allowed
origin, `Vary: Origin` always; another origin gets none of them, which
its browser enforces. Under a token-only prefix the request's cookies
are taken off before anything reads them and its answer's `Set-Cookie`
dropped, so a browser's session never signs it in and the cross-origin
check is lifted there (no cookie rides along to abuse). Such a request
has no visitor session: no cookie is minted, `visitor.id` is `""` and
`values` `{}`, and a session write is the `no_session` error — except a
write holding only `login`, which the throttle counts as anywhere. Its
endpoint's `headers` carry `authorization`: a host may verify a scheme of
its own there, or name the token to `revoke_token`.

**Bearer credentials** (the `identity` cap). An `Authorization: Bearer`
signs its request in — on any route, as auth reads it — before routes
and gates:
- An **opaque token** the engine issued: `issue_token {"user", "name"?,
  "ttl"?}` (host → engine; auth's `Issue`) answers `{"token", "expires"
  (RFC 3339), "expires_in" (seconds)}`. The token is `vka_` and 32
  random bytes, base64url, returned this once; the engine keeps its
  SHA-256 (hex) with the user, name and expiry — `ttl` (a Go duration, at
  most ten years), else `identity.token_ttl`, else 30 days
  (auth's `TokenTTL`). `revoke_token {"token"}` deletes it and closes the
  live pages it signed in (a value that isn't one of the engine's tokens
  is `bad_params`; an unknown token, nothing).
- A **JWT** another service issued, when the manifest's config declares
  the `[jwt]` table — `auth.JWT`'s fields: `key` (HS256's secret, at
  least 32 bytes) or `public_key` (RS256's, a PEM block or a PEM file's
  path), one of them, which pins the algorithm a token must name
  (`none`, another algorithm or the other key's is refused — no
  algorithm confusion); `issuer` and `audience` a token must carry when
  set (`aud` a string or a list); `leeway` on `exp` and `nbf` (a minute
  when zero). `sub` is the user id, `exp` required, a `crit` header
  refused. Declared with neither key set, JWTs are refused; a key that
  can't verify fails `ready`. One implementation of these rules serves Go
  apps and host apps (web's `internal/jwtverify`). JWKS is not in Go's
  auth, so not here.
- The credential's user is loaded as a session's (`load_user`, the user
  cache) and is `visitor.user` for every call the request makes; gates
  read it. A credential that doesn't verify — malformed, unknown,
  expired, revoked, a JWT without `[jwt]`, a user `load_user` doesn't
  find — is a 401 "invalid or expired token" before any route runs
  (auth's `errBadCredentials`: a client that sent one wants to know,
  rather than be served as anonymous). As in Go, these failures aren't
  throttled: the throttle counts password checks — a token endpoint
  reports its `login` as any endpoint does.
- Gates answer API clients as auth's do: an anonymous request that
  doesn't ask for HTML (`Accept` without `text/html`) gets 401 JSON with
  `WWW-Authenticate: Bearer`, a missing perm 403 JSON; a browser's page
  visit still goes to `identity.login`.
- `revoke_user {"id"}` (auth's `RevokeUser`) deletes the user's tokens,
  ends the sessions signed in as it, refuses its JWTs issued (`iat`)
  before now — every one without `iat` — drops its cached copy and moves
  its permission version, and closes its live pages.
- A live page joined with a bearer credential (an app's own client) is
  checked as a session's: closed once its token is revoked or expires,
  its JWT expires or is revoked, and every `live_recheck` when its user's
  perms changed.

**The token store** is the engine's store (see The store): by default its
memory, as auth's `MemoryTokens` — an engine restart ends every opaque
token (clients sign in again) and engines don't share them; on a shared
store (`redis`, `db`) tokens survive restarts and every engine takes
them. The store keeps a token's SHA-256, never the token. JWTs keep no
state and survive a restart; `revoke_user`'s epoch lives in the store
with the rest, so on a shared store it refuses them on every engine.

```json
→ {"id": 9, "method": "issue_token", "params": {"user": "7", "name": "mobile"}}
← {"id": 9, "r": {"token": "vka_…", "expires": "2027-01-02T10:00:00Z", "expires_in": 2592000}}
```

Python: `vuka.api(prefix, cors=vuka.CORS(origins=[…], …), token_only=True)`;
`vuka.tokens.issue(user_id, name="", ttl=None)` → `Token(token, expires,
expires_in)`, `vuka.tokens.revoke(token)` (a `"Bearer …"` header value
accepted), `vuka.tokens.revoke_user(id)`; `@vuka.users(token_ttl=…,
jwt=True)` (`jwt` declares `[jwt]`); a token-only endpoint reads
`req.headers["authorization"]`, `req.visitor.user` as anywhere.

Impersonation (auth's `Impersonate`) stays deferred: the issue doesn't
scope it.

## Deferred loading

A slow mount blocks first paint, so a host page defers its slow fields as
a Go live page does (`@ui.Defer("group")` fields, `@ui.Loads("group")`
loaders, `<ui.Await>` and `<ui.Suspense>` in the markup —
docs/ui/stateful.md#deferred-fields, docs/web/parts.md#suspense-live).
Under the `deferred` capability in `ready`'s `caps`
(vuka-lang/web#185):

The manifest declares a component's groups:

```json
"deferred": {"orders": {"fields": ["orders", "total"], "when": "mount"},
             "comments": {"fields": ["comments"], "when": "visible"}}
```

A group's `fields` are declared state fields (kinds as usual), none
URL-bound, none in two groups; group names are identifiers that differ by
more than their first letter's case. `when` is `mount` (the default: the
group loads once the page's live socket has joined) or `visible` (once its
fallback comes within 200px of the viewport, as Go's
`@ui.Defer("g").WhenSeen()`). A manifest deferring groups from a host
without the cap fails `ready`. Until its group has loaded a deferred
field holds what `mount` returned (the host's default).

The markup shows groups with one IR node, in text:

| node | shape | meaning |
|---|---|---|
| await | `{"t":"await", "groups":["orders"], "then":<tree>, "fallback":<tree-or-null>, "error":<tree-or-null>, "let":"err", "wait":200, "delay":150, "minShow":400}` | `fallback` while any of its groups loads, `error` once a loader failed, `then` once all have loaded |

- `<ui.Await key="orders">` compiles to `groups: ["orders"]`, its
  `<slot:pending>` to `fallback`, its `<slot:error let={err}>` to `error`
  with `let`, the rest of its content to `then`. `<ui.Suspense for={tiles,
  tabs}>` compiles to `fields` (deferred fields; the engine waits for
  their groups), its `<slot:fallback>` and `<slot:error>` likewise;
  without `for` it has neither, and the engine waits for the groups of the
  deferred fields `then` reads — none: `then` renders at once, as a Go
  boundary reading no deferred field does (W0352). An await names `groups`
  or `fields`, not both, and only those of its component (manifest
  errors, with the nearest name); it belongs to a page's tree — a template
  component's or a layout's is E0370 (`<ui.Await>`) or E0317
  (`<ui.Suspense>`) in the compiler, a manifest error in the engine.
- Inside `error`, the path `[let]` is the error's message: `{err}` and
  `{err.Error()}` compile to it. Without an `error` tree the section
  shows Go's default, `<span role="alert">This part couldn't load.</span>`;
  without a `fallback`, an empty `<span aria-busy="true">`.
- `wait`, `delay` and `minShow` are a boundary's timings in milliseconds,
  written in markup as duration strings on either tag (`delay="0s"`, else
  E0364). Absent, the engine's defaults apply (`delay` 150ms); `delay` 0
  shows the fallback at once. They behave as Go's: `wait` holds the first
  render (the HTTP response and the join) for the groups, up to the
  longest `wait` of the page, so a load finishing in time ships its
  content and the fallback is never sent; `delay` keeps a fallback
  invisible, its space reserved; `minShow` keeps a visible one up before
  the content replaces it.
- A group loading when seen needs its fallback in view: the engine marks
  the fallback's root element `data-vk-seen="<group>"` when the fallback
  is one element (or its default span); a fallback of several elements
  marks itself by writing the attribute. (Go asks the author to mark it,
  `<ui.Skeleton for="g">`; the IR knows the group, so the engine does.)

The engine renders an await as Go's `ui.Await` of the instance, so the
section patches, holds and hides exactly as a Go page's does. Once the
page has joined, the engine starts each `mount` group not started yet —
each its own `load` call, all of them at once — and a `visible` group when
the browser reports its fallback seen, once per page. A `load` carries a
copy of the state taken when the load started, and the host returns the
full state: the engine takes **only the group's fields** from it and
drops the rest, as a Go loader's copy gives its page only its group's
fields. Results apply in order with the instance's events, under its
session's lock, so an event running while a group loads is neither lost
nor overwritten. An `err` frame is the group's error (`LoadErr`), its
message the visitor's as an event's is; the rest of the page goes on
loading and taking events. A page rendered without a socket to send loads
over later (a form posted without script) loads every group before it
renders. A patch keeping the instance (`update`) keeps its loads; a
remount starts them again.

A host runs a session's `load` calls concurrently with each other and
with its `event`/`info`/`update` calls (which stay in order among
themselves): a loader works on the copy it was given.

## Crons

A function a host app runs on a schedule is a cron as a Go app's
`app.Cron` declares one — docs/web/crons.md — scheduled by the engine,
not reimplemented by each host (vuka-lang/web#187). Under the `crons`
capability in `ready`'s `caps`:

The manifest declares them:

```json
"crons": [{"name": "sweep", "spec": "*/10 * * * *", "where": "jobs.sweep at jobs.py:4"},
          {"name": "morning", "spec": "CRON_TZ=Africa/Dar_es_Salaam 0 7 * * 1-5"}]
```

- `name` names the cron in the `cron` call, the logs, the toolbar and
  `run_cron`: a letter or `_`, then letters, digits and `_ . - : /`.
  Crons are their own namespace: two crons can't share a name, and a
  cron's name may be a component's, an event's or a guard's.
- `spec` is exactly what a Go cron takes — five fields, the descriptors
  (`@hourly`, `@daily`, `@every 30s`…) and a `CRON_TZ=` prefix — and is
  parsed at `ready` by the engine's Go parser (package `cron`): a spec it
  refuses fails `ready` with its message, naming the cron. The manifest
  itself checks only that it isn't empty.
- `where`, optional, is the function and where the host declared it,
  `Func at file:line`, shown beside the cron as a Go cron's is (toolbar,
  errors); absent, the app's name.

A manifest declaring crons from a host without the cap fails `ready`.
Each cron is a Go cron of the engine's app, so it behaves exactly as
one: its runs never overlap (a tick finding the previous run still going
is skipped and logged), a missed tick isn't run late, `@every` ticks are
aligned to a fixed origin, and `--dev`'s toolbar lists it in its Crons
panel — next run, last run, its record — whose *Run now* runs it. At
each tick the engine makes one `cron` call: `tick` is the tick's time,
RFC 3339 to the microsecond in the zone the spec reads its fields in
(`2026-12-03T10:10:00Z`); a run by hand (the toolbar, `run_cron`) sends
the time it started, with `"manual": true`. The host runs the cron and
answers `{}`; an `err` frame is the run's failure, logged as a Go cron's
failure (and shown in the toolbar) — the schedule goes on.

A `cron` call carries no session: a host runs it beside every session's
calls, ordered behind none, so a slow cron never holds a page.

`run_cron`, from the host, runs a cron now through the engine's
`RunCron` — the `cron` call made and waited for — and answers once the
run is done: a host's test runner runs crons deterministically with it,
as a Go test does with `crontest.Run`. Its errors: `unknown_cron` (a name
the manifest doesn't declare), `cron_running` (its previous run hasn't
finished), `cron_failed` (the run's `err` frame, its message).

Which process runs a tick is the CronLock's to decide, as for a Go app.
An engine alone uses the single-process lock, claiming every tick;
replicas claim each tick on their relay, so one of them runs it (see
Replicas); engines on a shared store without a relay claim it there (see
The store).

## The page cache

A page most visitors see the same way — a catalogue, an article — needs no
host call per load. A route, or a GET endpoint, may declare a cache in the
manifest (vuka-lang/web#202):

```json
"routes":    [{"path": "/products", "component": "Products", "cache": {"ttl": 60, "tags": ["products"]}}],
"endpoints": [{"method": "GET", "path": "/api/products", "cache": {"ttl": 300, "tags": ["products"], "personal": false}}]
```

`ttl` is seconds (0.001 to 86400), `tags` optional non-empty strings, each
once, `personal` optional; a cache on any other endpoint method is a
manifest error. Nothing the manifest doesn't declare is cached. The
engine keeps what the host answered in its memory and answers later hits
from it with **no host call**, until the ttl passes or a purge names one of
the entry's tags.

- **What a page keeps: its mount's result**, keyed by the route and the
  state its URL bound (its URL-bound fields; a query parameter the page
  binds no field from doesn't vary the key). Every load still renders per
  request, so the live token, `csrfToken` and the visitor's `messages`
  are never cached into a page; a flash shows once, to its visitor.
- **A live join on a cached page makes no host call.** The kept mount
  seeds the instance; a host holds nothing between calls, so the first
  call it hears of the instance is its first `event` (`info`, `update`,
  `load`, `change`), carrying the state the engine holds. The engine never
  sends the `unmount` of an instance it mounted from the cache. (The
  weaker choice — the join mounting again — would put one host call per
  session back on every cached page, and buys no correctness: the state a
  mount returns is all the host contributes.)
- **The page's other calls are kept by their own inputs**, with the
  route's ttl and tags: a `context` call by the variable's name and the
  page's URL (and the visitor for a personal variable) — a result's
  `"refresh"` drops the kept values of the variables it names —, a
  deferred `load` by its group and the state it loads from (a load carries
  no visitor). `guard` calls are never kept: a guarded route asks its
  guards on every load, and a route or endpoint with `auth` checks its
  gate (see Identity) before the cache answers.
- **Personal pages are kept per visitor**: the cache says
  `"personal": true` (a mount reading the visitor: the host's SDK works
  this out, as it does a personal context processor), or the route's page
  — its component's tree, its layouts', the templates they call — reads a
  `personal` variable of the host's, or the engine's `ctx` (the signed-in
  visitor). The visitor's part of the key is a
  digest of its id, session values and user, so a session write is a new
  entry. The engine's own `csrfToken` and `messages`, read per request
  with no host call, never make a page personal.
- **An endpoint keeps its response**, keyed by the path and the query
  (and the visitor when `personal`). A cached endpoint's 200 is written
  as a static file is: its `ETag` (the host's, else a hash of the body),
  `Cache-Control: no-cache` unless the host set one, a 304 for a matching
  `If-None-Match`.
- **Never kept**: a result carrying anything beyond the state (and a
  mount's topics and stream operations) — flash, a session write,
  presence, a push, field errors —, or an endpoint response other than a
  plain 200: another status, `Vary`, `Cache-Control` with `no-store` or
  `private`. The next hit calls the host.
- **Purges**: the host's `cache_purge` request, `{"tags": [...]}` →
  `{"purged": n}` (no tags: every entry), under the `cache` capability in
  `ready`'s `caps`; and a `publish` on a topic drops the entries tagged
  with that topic before its broadcast is delivered — a tag that is also
  a topic stays fresh with no purge of its own.
- **Memory**: in the engine's process alone, at most 10,000 entries (the
  oldest go first); a restart drops them and engines don't share them
  (replicas share their purges, not their entries: see Replicas). Development (`--dev`)
  keeps none, as a Go app's development serves its frontend's files
  uncached.

## The shared cache

A host runs as several worker threads, and may run as several processes:
a module-level dictionary is one process's, so a value it computes is
computed again in every process, and dropped when a process restarts. The
**shared cache** keeps the host's own values in the engine's memory —
outside the host's heap, one cache for every thread and process of the app
(vuka-lang/web#204). It is the app's data, apart from the page cache; the
two share only their tags. Its calls are host → engine requests under the
same `cache` capability as `cache_purge`: one capability for both caches,
so a host either knows the engine's caches or doesn't. An engine without
the capability answers them `unknown_method`.

- **`cache_get {"key", "fill"?}` → `{"hit": true, "value"}`** or
  `{"hit": false}`. A key is a non-empty string of at most 1024 bytes.
- **`cache_set {"key", "value", "ttl"?, "tags"?}` → `{}`.** The value is
  any JSON value (`null` among them: a kept `null` is a hit), at most
  4 MiB of JSON (`too_large` past it); `ttl` is seconds (0.001 to a year;
  absent or 0: none — the value lives until deleted, purged or evicted);
  `tags` are non-empty strings (at most 32). A set replaces the key's
  value.
- **`cache_delete {"key"}` → `{"deleted": bool}`.**
- **Fills — one computation while the others wait.** A get with `"fill":
  s` (seconds, at most 600) asks to compute a missing value: the first
  such caller missing the key is answered `{"hit": false, "fill":
  token}` — a lease to compute and set it within `s` — and later callers
  missing the same key wait, their requests unanswered, until a set of the
  key answers them with its value as a hit. When the holder gives up —
  `cache_release {"key", "fill": token}` → `{"released": bool}`, sent
  when its computation failed — or its `s` pass, the next waiter is handed
  a lease of its own. The engine never calls the host for a value, so a
  waiting request deadlocks nothing; a caller computing a key must not ask
  for the same key from its own computation (an SDK refuses that).
- **Values are copies.** The engine keeps a value as the JSON it was sent
  and answers a get with that JSON: no two callers share an object, and a
  host's SDK hands back what its JSON decoder makes of it (a tuple sent is
  a list read).
- **Tags are the page cache's.** `cache_purge {"tags"}` drops the shared
  cache's entries tagged with any of them as well as the page cache's (its
  `purged` counts both), `cache_purge` with no tags drops every entry of
  both, and a `publish` on a topic drops the entries tagged with it.
- **Bounds**: at most 100,000 entries and 64 MiB of keys and values (with
  a small per-entry overhead); past either, the expired entries go (swept
  at most once a second), else the least recently used — a get refreshes
  an entry. An expired entry is never answered.
- **Memory**: in the engine's process alone, kept in development as in
  production, whatever `[server] store` says (see The store: a fill's
  lease is the store seam's, on its memory backend). An engine's restart
  drops it; two engines don't share it —
  each app's engine has its own cache, so two apps never see each other's
  keys. Replicas of one app keep their own values and share their
  invalidations (see Replicas).

A host SDK's surface, Python's: `vuka.cache.get(key, default=None)`,
`set(key, value, ttl=None, tags=())`, `delete(key)`, `remember(key, fn,
ttl=None)` (a fill), the decorator `@vuka.cache.memo(ttl=None, tags=())`
keying a function's result on its JSON arguments, and their awaitable
forms `aget`, `aset`, `adelete`, `aremember` for `async def` code; and the
page cache's `vuka.cache.purge(*tags)`.

## Several host processes

A host whose language runs one thread of code at a time (CPython with its
GIL) uses more than one core by serving its app from several processes.
Their scheduling is the engine's, as Go's scheduler runs goroutines — the
host forks the processes and hands each a connection; it never balances
calls itself (vuka-lang/python#52).

- After `ready`, the host sends `processes` with `count`, the connections
  it serves (1–1024, the first included), and optionally `concurrency`,
  the calls one connection may have in flight (0 or absent: no limit; a
  host sends its per-process thread count). An engine predating it answers
  `unknown_method`: the host serves from its one connection.
- The engine dials the host socket until it holds `count` connections.
  Each new connection begins with the host's own `ready` — the same
  manifest (or none, under `--manifest`) and the same caps; anything else
  is refused with `ready_failed` — whose reply is the first `ready`'s
  (`addr`, `caps`, `config`). The engine calls nothing on a connection
  before that reply is written. Every host → engine request is answered
  on whichever connection sends it; `stop` on any stops the engine, which
  drains and closes them all.
- Calls are scheduled over the connections that joined: one ready queue,
  a call taking the connection with the fewest calls in flight among
  those under `concurrency`, waiting in arrival order when all are full.
  Calls naming a session keep the ordering a page has on one connection,
  enforced by the engine now: a session's next call (`mount`, `event`,
  `info`, `update`, `change`, `unmount`) is sent only once its previous
  one was answered (`unmount` once written), whichever process answered
  it; `load`, as on one connection, is ordered behind nothing. Among the
  connections tied for fewest calls, the one that answered the session's
  last call takes the next — a preference only: the host holds nothing
  between calls, so any process answers any session.
- Broadcasts, crons and endpoints are calls like any: a broadcast's
  `info` calls spread over the processes, a cron tick is one `cron` call
  on one of them.
- A connection after the first closing is a process gone: its calls in
  flight fail as on a closed connection (the page keeps its state), the
  engine dials again, and the host hands the new connection to its
  replacement process. The first connection closing is the host gone, as
  with one connection. A host may ask for a different `count` later; the
  engine dials up to it and closes none.

What a host must document with this: module-level state, singleton
services, connection pools and threads exist once per process; state
shared across them belongs in the engine (the visitor's session, the
cache, `publish`).

### The call timeout and stuck processes

(vuka-lang/web#241.) Every call the engine makes except `job` — a job's
own `timeout` bounds it the same way, a deadline on the call — runs under
`[server] call_timeout` (`SERVER_CALL_TIMEOUT`, the engine's
`--call-timeout` over the table; an SDK declares it among the production
settings): 60 seconds unset, 0 for none. A call past it fails with an
error naming the handler — `the event save of TodoPage passed the call
timeout (1m0s)` — through the normal error table: an endpoint answers
504, an event is an error reply and the page keeps its state, a call the
pool never placed says it waited for a process instead. The host may
still be running the handler; the engine never retries the call.

Past a deadline the engine tells a wedged *process* from a slow *call* on
a process still answering: it sends `ping` on the connection the call
went over. A host answers `ping` on the connection's reader, never a
worker thread (an SDK must keep this), so any reply within 5 seconds — a
host predating `ping` answers `unknown_method`, which proves the reader
alive too — means the process reads frames: busy, not stuck. No reply
means it can't read at all (native code holding the interpreter, a frozen
or deadlocked process). A stuck connection after the first is closed,
exactly the crash path above: its calls in flight fail, never retried (a
handler might not be idempotent), the engine dials again, and the host
hands the new connection to a replacement process. The first connection
is the host's main process — closing it would be the host gone — so the
engine only reports it, and the health endpoint's host ping shows the
host unhealthy. The engine holds only the socket: a worker's
operating-system process is the host's to reap, and one that merely ran a
long handler rejoins when it finishes.

## Replicas

(vuka-lang/web#186.) Several engines, each with its host, may serve one
app behind a load balancer. They share what a Go app's replicas share,
through the same seams — `web.WithRelay` for broadcasts, `web.LiveKey`
for join tokens, a `web.CronLock` for crons — on one backend compiled
into the engine. The host is untouched: its publishes and purges already
go through the engine, which carries them; nothing in the protocol
changes.

**Settings**: the app's `[server]` table (see The app's configuration),
which the host declares beside `addr` and the engine alone reads:

| key | environment | |
|---|---|---|
| `relay` | `SERVER_RELAY` | `redis://[user:password@]host[:port][/db]`, `rediss://` over TLS; the same on every replica |
| `live_key` | `SERVER_LIVE_KEY` | the key signing join tokens, at least 32 bytes, the same on every replica |
| `replicas` | `SERVER_REPLICAS` | how many engines serve the app (default 1) |

`ready` fails (`ready_failed`) on `replicas` above 1 without a `relay`, a
`relay` without a `live_key` (each engine would sign its pages' tokens
with a key of its own, and a page reconnecting to another couldn't join),
a `live_key` under 32 bytes, a URL of another scheme, and a relay that
doesn't answer. A `live_key` alone is fine: one engine's tokens then
outlive its restart. A host SDK makes the engine resolve `[server]` when
any of the three variables is set, so a deployment can set only them.

**What travels**, on the Redis channel `vuka:<app>` (messages are JSON
envelopes naming the engine that sent them; an engine ignores its own):

- **Broadcasts.** A `publish` is delivered to the publishing engine's
  pages at once, as with one engine, and sent to the others, which drop
  their caches' entries tagged with the topic — as the publishing engine
  did — then deliver it. A message is JSON across engines, so a host
  reads the same value on every engine. The engine's own topics (a
  session's uploads) stay on it.
- **Invalidations.** `cache_purge` drops the tagged entries of every
  engine's page cache and shared cache, and the shared cache's
  `cache_delete` its key on every engine. Values are never copied: each
  engine keeps the entries it filled, so `cache_set` and a fill stay on
  their engine. (Copying values would make every fill a network write
  and leave a lease's waiters on another engine waiting; a shared value
  store is a separate decision.) `cache_purge`'s `purged` counts the
  calling engine's entries.
- **Presence.** An engine sends its own members of a topic when they
  change — the changes of a burst in one message — and all of its
  members every 10 seconds, and answers a starting engine's hello with
  them. Each list holds every engine's members, this engine's first; a
  change on another engine reaches this engine's instances as a diff
  (the re-render, the `info` call), as a change of its own does. An
  engine that stops says so and its members leave at once; one not heard
  from for 30 seconds leaves with its members.
- **Crons.** Each tick is claimed with `SET vuka:<app>:cron:<name>:<tick>
  <holder> NX PX 3600000` — a lease of the store seam's (see The store) on
  the relay's Redis: every engine schedules the same ticks (`@every`
  aligned to a fixed origin, the tick in UTC), so the one whose `SET`
  succeeds runs it and the others skip it. A claim that fails (the relay
  down) skips the tick on that engine and is logged, as a Go app's failing
  lock. `run_cron` runs without asking, as `RunCron` does.

**What stays an engine's own**: its live pages and their sockets — a
connection is served by the engine that accepted it, which a load
balancer does for a WebSocket by nature; the event-stream fallback's
requests need affinity —, parked pages awaiting their rejoin (a page
whose socket lands on another engine joins there and mounts afresh),
uploads, both caches' values, and the host's workers and processes; and
on the default memory store the visitors' sessions and sign-ins, tokens
and the login throttle (a deployment then routes a visitor to one engine
by cookie or address, or the visitor signs in again elsewhere — a shared
store, next section, lifts that). A replica's host is a whole app: each
runs its own handlers, crons claimed or not.

## The store

(vuka-lang/web#226.) What the engine keeps for an app beyond one request
— the visitors' sessions and sign-ins, users' permission versions and
revocations, opaque tokens, the login throttle's counts, cron tick claims
— lives behind one engine-internal seam, the **store**, with three
backends. The host is untouched: nothing in the protocol changes, a host
SDK only declares the setting.

**Setting**: `[server] store` (`SERVER_STORE`; the engine's `--store`
wins), declared by the host beside `relay`:

| `store` | where | an engine's restart | engines of the app |
|---|---|---|---|
| `memory` (default) | the engine's memory | signs every visitor out, ends every opaque token | each keeps its own |
| `redis` | the relay's Redis (`[server] relay`), keys `vuka:<app>:…` | kept | shared |
| `db` | the table `vuka_store` of the app's `[db]` database — SQLite, PostgreSQL or MySQL — made when missing | kept | shared |

`ready` fails (`ready_failed`) on `redis` without a `relay` — and so
without a `live_key`, which a relay needs — on `db` when the app's `[db]`
sets no `url`, on any other value, and on a store that doesn't answer.
The `db` backend rides the pool the engine opens for its reads on
PostgreSQL and MySQL; on SQLite, whose reads pool is query-only, it opens
one writing connection of its own (a busy timeout waits out another
engine's writes).

**The seam — a stability contract.** Every backend keeps these rules, and
everything the engine keeps beyond a request is built on them alone;
later consumers (background jobs, web#230; rate limits, web#229) build on
the same operations without a change to the seam:

- **Keys and values.** A key is 1 to 250 bytes (a consumer hashes a
  longer one: prefix, `#`, SHA-256); a value is bytes the store never
  interprets. One namespace per app: a lease is a key whose value is its
  holder.
- **Get / Set / Delete**, single-key and atomic. A ttl of 0 keeps a value
  until it is deleted; a positive ttl ends it once it passes (to the
  millisecond), and an ended value reads as absent on every engine at
  once.
- **CompareAndSwap(key, old, new, ttl)**: writes only when the key still
  holds `old` (none: holds nothing), reporting whether it did. It is the
  one read-modify-write: a consumer reads, computes, swaps, and on a lost
  swap reads again (with a short jittered backoff) — writers on any number
  of engines lose no update.
- **Leases: Acquire(key, holder, ttl)** takes a key unless another holder
  has it (the holder's own acquire renews it); **Renew** extends it,
  **Release** ends it — both only for its holder.
- **Watch** (optional; the memory backend): a key's next set, delete,
  release or expiry wakes a waiter. Shared backends don't offer it; a
  consumer needing it there polls or rides the relay.
- **Errors** are the backend's; each consumer decides what one means
  (below).

The backends use only portable operations: on Redis `GET`, `SET` (`NX`,
`PX`), `DEL` and `WATCH`/`MULTI`/`EXEC` for swaps — no scripts, so any
Redis-compatible server works; on SQL one table `(k, v, x, n)` — key,
value, end in Unix ms (0 never), write counter — with an `UPDATE … WHERE
v = old` (or an insert that does nothing on a conflict) per swap, its
affected-row count the answer, and ended rows swept now and then.

**What rides it**:

- **Sessions** (`s:<id>`, the cookie secret's SHA-256): the values, who
  the session is signed in as and that user's sign-in epoch at sign-in,
  when it ends. Writes are swaps, so two tabs (or engines) writing one
  session lose nothing.
- **Users** (`u:<id>`): the permission version (`refresh_user`, a
  sign-out, `revoke_user` move it: a request or live page holding the
  user at another version loads it again — on every engine), the sign-in
  epoch (`revoke_user` moves it: sessions and tokens of an earlier epoch
  sign nobody in, found by no scan; a session of an old epoch ends at
  its next read, as auth's `DeleteUser`), and the revocation time that
  refuses JWTs issued before it.
- **Tokens** (`t:<hash>`): user, name, times and the user's epoch at
  issue, kept until the token expires.
- **The login throttle** (`l:<…>`, on a shared store): each login's,
  account's and address's failures within the window — so failures on
  every engine count together. On memory the process's throttler stays,
  bounded as Go's.
- **Cron claims**: with a relay, on the relay's Redis as before; on a
  shared store without one, a lease `cron:<name>:<tick>` there.
- **Jobs** (`jb:`, see Jobs): each job's record (`jb:j:<id>`), a queue's
  index (`jb:q:<queue>`), a unique window (`jb:u:<name+args>`) and the
  lease under a running job (`jb:l:<id>`).
- **The shared cache's fills**: their leases are the memory backend's
  (its Watch wakes the waiters). The shared cache's values and the page
  cache stay each engine's memory: a cache is rebuilt from the app's data,
  and a network round trip per get would undo it — invalidations already
  travel through the relay.

**Failures.** A store that can't be reached answers a request that needs
the visitor's session with 503 (never serving a visitor as anonymous or
as another); a live page's periodic check skips (the next one reads
again); a version read keeps the last value read; the throttle lets the
attempt through, logged; a cron claim fails and the tick is skipped on
that engine, logged, as a Go app's failing lock. Durability is the
backend's: a Redis without persistence (RDB/AOF) loses the sign-ins when
it restarts.

**Replicas and the store:**

| | `memory` | `redis` / `db` |
|---|---|---|
| a session's values, a sign-in | the engine's; lost on restart | every engine's; kept |
| sign-out, cycle | that engine | every engine's next call |
| `refresh_user` | that engine's calls reload | every engine's next call reloads |
| `revoke_user` | that engine's sessions, tokens, JWTs | every engine's: the next call refused, a joined page refused at its next event and closed at its next check |
| opaque tokens | the engine's; lost on restart | every engine's; kept until they expire |
| the login throttle | per engine | counted across engines |
| visitor affinity | needed | not needed |
| socket affinity (a live page's connection, the event-stream fallback) | needed | needed |
| parked pages, uploads, both caches' values, presence | per engine (presence travels by the relay) | the same |

**Security.** The store holds hashes, never a cookie or a token; a
session's values are the app's data, kept as JSON — protect the store as
the database it is. Records are the engine's layout (JSON per key),
versioned with the engine: engines of one release share a store.

## Rate limits

(vuka-lang/web#229.) A host app limits how many requests of one client it
admits, as a Go app does with its rate-limit middleware, and the engine
enforces it: a request beyond the limit is refused with **429** and
**Retry-After** before the host hears of it — zero host calls for a
refused request is the point, as with a gate. The host only declares the
limits; nothing in the protocol changes.

**The counter primitive.** A limit is one atomic counter per client and
window on the store (The store, above): `Incr` adds one and returns the
count, counting from 1 for a key holding nothing and keeping the window's
ttl from then. So on a shared store (`redis`, `db`) every engine of the
app counts against one budget, and on `memory` each engine keeps its own
(a deployment then multiplies the limit by the engines — note it, as the
login throttle does). The window is fixed: the key carries its scope, the
client and the window's index (`now / per`), so a window that passed is
never read again. Redis uses `INCR` and `PEXPIRE`, SQL one upserting
`INSERT … ON CONFLICT`, both portable — no script.

**Who a counter counts** (`key`): the signed-in user — the request's
bearer credential, else who the visitor's session is signed in as, one
store read memoized per request, never a host call — and the client
address (`ClientIP`, X-Forwarded-For from a trusted proxy only) when
nobody is; `"ip"` counts the address always. The default (`"user"`, or
absent) means a signed-in user has their own budget and anonymous
visitors share by address.

**Where a limit lives.** Most specific wins:

- a **route** (a page): `"limit"` beside its `"auth"` and `"cache"`;
- an **endpoint**: `"limit"`, else its covering API prefix's, else the
  app's;
- an **API prefix** (`api[]`) and a **raw prefix** (`raw[]`): `"limit"`,
  one budget shared by the requests under it (a declared endpoint or raw
  limit overriding it);
- the **app**: `[server.ratelimit]` (`rate`, `burst`, `per`) in
  `vuka.toml`, or the engine's `--ratelimit` flag
  (`rate[+burst][/window]`, or `off`), the default under everything with
  no nearer limit.

**The manifest.** A `"limit"` anywhere is
`{"rate", "per"?, "burst"?, "key"?, "events"?}`:

| key | what |
|---|---|
| `rate` | requests a window admits, at least 1 |
| `per` | the window, a Go duration from `1s` to `1h`; `1m` when absent |
| `burst` | extra requests a single window admits above `rate`; 0 when absent |
| `key` | `"user"` (the default) or `"ip"` |
| `events` | a route's limit only: count the page's live events against the same budget as its renders |

A window admits `rate + burst` requests and refuses the rest; a client
pacing at `rate` per `per` is never refused. `events` is a route's alone
(a manifest error elsewhere), and `[server.ratelimit]` without a `rate`,
or with a `burst`/`per` and no `rate`, fails `ready`.

**What is counted.** The app's own routes — a page's HTTP render (not its
live join or navigation, which re-run the handler over the socket and
whose events are counted on their own), an endpoint, a raw request. The
engine's own routes (`/_vuka/…`), static assets, uploads, the health
endpoint and the metrics are never counted. A route's limit with
`events` counts each live event before the host hears of it; a refused
event is an error reply (`too many requests; try again in Ns`), the page
keeping its state, as a refused HTTP request is a 429.

**Failures.** A store that can't be reached lets the request through,
logged — availability over enforcement, as the login throttle does.

**Python.** `vuka.Limit(rate, per=, burst=, key=, events=)` on
`@vuka.live`, `@vuka.get`/`post`/`…`, `vuka.api` and `@vuka.raw`
(`limit=`), or `[server.ratelimit]` in `vuka.toml`.

## Jobs

(vuka-lang/web#230.) Hosts have crons but no queue: work a handler hands
off — a mail, an export, a slow API call — with retries, progress and
cancellation. The engine owns the queue, as Go's `extension/jobs` owns
its (docs/web/jobs.md): the host only declares its jobs, enqueues, and
runs one attempt when asked. Under the `jobs` capability in `ready`'s
`caps`:

The manifest declares them:

```json
"jobs": [{"name": "send", "queue": "mail", "retries": 2, "timeout": 120,
          "unique": 60, "where": "mailer.send at mailer.py:12"}, …]
```

- `name` names the job in `job_enqueue` and the `job` call; names are the
  jobs' own namespace, unique among them (a cron's name rule).
- `queue` (default `"default"`) is the queue it waits in. Each queue is
  worked on its own — an engine runs up to 4 jobs of one queue at a time —
  so one queue's backlog doesn't delay another's.
- `retries` is how many more attempts a failed run gets (0: none), each
  after a backoff: 500ms doubling per attempt, capped at 5 minutes.
- `timeout` bounds one attempt, in seconds (default 600).
- `unique`, in seconds, coalesces enqueues: while a job of this name and
  the same args was enqueued within the window, `job_enqueue` answers
  that job's id with `"existing": true`.

A manifest with jobs from a host that didn't declare the cap fails
`ready`, as crons do.

**The queue rides the store** (see The store), under `jb:` keys: a job's
record (`jb:j:<id>`, the whole truth of its state — `pending`, `running`,
`done`, `failed`, `cancelled`), a queue's index (`jb:q:<queue>`: the
pending ids with their due times, and the last 100 finished), the unique
windows (`jb:u:`) and a lease per running job (`jb:l:<id>`, 30s, renewed
at a third). Nothing else is added to the store seam: claims are the
seam's leases, writes its compare-and-swaps. On `memory` the queue is one
engine's and dies with it, like its sessions; on `redis` or `db` enqueued
jobs survive a restart and **any replica may claim a job** — each engine
polls its queues (1s) beside a local nudge on its own enqueues.

**A run.** The engine claims a due job (lease, then the record swapped
`pending`→`running` with `attempt`+1) and makes one `job` call:
`{"id", "name", "queue", "args", "attempt", "enqueued", "user"?}` — args
the JSON array the enqueue carried, bound by the host as an event's;
`user` the enqueuer's signed-in user id when the enqueue carried one. The
reply `{}` is `done`. An err frame is a failed attempt: retried while
retries are left, else `failed` — except `job_permanent`, which fails it
at once, and `job_cancelled`, which settles it as its state says
(cancelled, or requeued unspent on a shutdown). An attempt past its
timeout fails it (code `timeout`). Delivery is **at least once**: a
worker that dies mid-run loses its lease, and the next engine to look
spends that attempt and retries or fails the job ("worker_lost").

**Progress and cancellation.** A long run calls `job_progress` now and
then: the engine records the numbers on the record and answers
`{"stop": true}` once the job was cancelled (`job_cancel`, on any
engine — the running engine also checks at each lease renewal and cancels
the call) or the engine is shutting down. The host then raises its
cancelled error and answers `job_cancelled`. A graceful shutdown stops
claiming at once, gives the runs in flight the shutdown window, and puts
what is left back to `pending` with the attempt unspent.

**Scheduled jobs ride the crons.** An SDK's `schedule=` registers an
ordinary manifest cron of the job's name whose tick enqueues it — the
cron scheduler already runs one tick across replicas (CronLock), the
toolbar's *Run now* works, and a slow run never blocks the schedule.
There is no second scheduler.

**Finished records** stay readable (`job_get`) for an hour, then expire
with the store's ttl. `job_list` reads the queues' indexes: pending due
first, then the last finished, newest first (limit 50, at most 200). The
enqueuer's identity travels as the user id alone; loading the user record
inside a run is the SDK's (`load_user` is the host's own loader).

## Health, metrics and error reports

(vuka-lang/web#227.) A deployed host app needs a load balancer's probe, a
Prometheus scrape and its handlers' exceptions in an error tracker. The
first two are the engine's — it is the server, and it already sees every
request and every call — so they cost the host nothing and count a host
of several processes once. The third is the host's: only the host holds
the exception, with its traceback, at the moment it answers a call with
`internal`.

**Settings**: the app's `[server]` table, which the host declares beside
`addr` (`health` and `metrics`, kind `any`) and the engine alone reads; the
engine's `--health` and `--metrics` flags win over it.

| key | environment | |
|---|---|---|
| `health` | `SERVER_HEALTH` | the health endpoint's path; default `/healthz`; `false` (or `"off"`) for none |
| `metrics` | `SERVER_METRICS` | a path of the app's port (`"/metrics"`, or `true` for it), an address of their own (`":9100"`, served at `/metrics`), or `false`; default off |

A path must be clean, of its own and outside `/_vuka/`; `metrics` may not
take the health endpoint's paths; an address must be `host:port`. A value
breaking these fails `ready` (`ready_failed`), naming the key and where it
was set. A manifest route or endpoint at the health or metrics path keeps
it: the engine doesn't serve its own there, and logs so.

**Health.** Go's convention, `GET /healthz` answering JSON with a status
word and 503 when down (the ORM's `ormweb` health route), extended with
liveness:

- `GET <health>` is readiness: the engine serving and its host answering.
  The engine sends `ping` (`{}` → `{}`) over every connection to the host
  at once — not through the calls' scheduling, so a host whose processes
  are all busy is busy, not down — and counts the connections answering
  within 750ms. `{"status": "ok", "host": {"processes": N, "answering":
  N}}` with 200; `"degraded"` (200) when some connections didn't answer;
  `"down"` (503) when none did, or the engine is stopping. Probes within a
  second of a ping take its answer, so several balancers make one ping.
- `GET <health>/live` is liveness: `{"status": "ok"}` while the engine
  serves, with no host call — a host not answering is a reason to stop
  routing to the engine, not to restart it (its pages' state lives there).
- Both are answered before the app: no session cookie, no compression,
  `Cache-Control: no-store`, no request log, not counted in the metrics.
  GET and HEAD only.

A host answers `ping` at once, off the work of its calls (the Python SDK
answers it on its connection's reader thread, as it does `unmount`): it
proves the process is reading its socket. A host predating `ping` answers
`unknown_method`, which counts as an answer.

**Metrics**, in the Prometheus text format (0.0.4). Off, nothing is
recorded — no wrapper on the requests, on the calls to the host or on the
caches. On, the engine counts, from its own state:

- requests by route, method and status, and their latency by route and
  method (`vuka_http_requests_total`, `vuka_http_request_duration_seconds`;
  a live socket or event stream is counted, never timed), and those in
  flight;
- calls to the host by method, their latency from the call to the reply
  (waiting for a process included) and their errors by code
  (`vuka_host_calls_total`, `vuka_host_call_duration_seconds`,
  `vuka_host_call_errors_total`);
- the host's processes: connected, asked for, each one's calls in flight,
  its concurrency, the calls waiting for a process and those waiting
  behind their session's call (`vuka_host_process_calls_in_flight{process}`,
  `vuka_host_calls_waiting`, `vuka_host_calls_queued`, …);
- the page cache's and the shared cache's hits and misses, and entries
  (`vuka_cache_requests_total{cache, result}`, `vuka_cache_entries`);
- live connections by transport, joined and parked;
- broadcasts delivered to the engine's pages and their fan-out, the
  connections each was handed to (`vuka_broadcasts_total`,
  `vuka_broadcast_deliveries_total`);
- cron runs by cron and outcome (`vuka_cron_runs_total`).

Every label is bounded and carries nothing a request brought: `route` is
a manifest route's or endpoint's path as declared (`/items/{id}`),
`/_vuka/live`, `/_vuka/` or `other`, never the request's path or query;
`method` a standard method or `other`; an error `code` outside the
protocol's `other`; `cron` a manifest cron's name. With several replicas
each engine serves its own; a scrape sums them.

**Error reports** are the host's, and need no protocol: the host answers
a call whose handler raised with `{"code": "internal"}` — the visitor
gets the page's error, the event's error, the endpoint's 500, as before —
and, once that reply is written, hands the exception to the app's hooks
off the call's path. An SDK's hook gets the exception itself and the
call's context, read from the call's params: the kind (`mount`, `event`,
`endpoint` for `request`, `cron`, and the other calls by name), the
component, the route or endpoint pattern, the URL, the event or cron
name, the visitor's id (the engine's digest, never the cookie) and the
call's id. Exceptions that are a call's answer — a field error, a guard's
redirect or refusal, an error the SDK raised about the app's code (one
the app is told about on one line) — aren't reported. A hook never delays
or changes a reply; a hook that fails is logged and dropped, and what it
raised is never reported. Python: `@vuka.on_error`.

## Engine-run reads

A list or a detail page whose state is a query's rows needs no host call
per load: the engine can run the query itself. A component may declare
reads, and the manifest the database they read (vuka-lang/web#203):

```json
"db": {"dir": "/srv/app"},
"config": [{"section": "db", "fields": {"url": "string", "pool_size": "int", "busy_timeout": "duration"},
            "defaults": {"url": "sqlite:///app.db"}}],
"components": [{
  "name": "Orders",
  "state": {"status": {"kind": "string", "url": "status"}, "orders": {"kind": "any"}},
  "reads": [{"name": "orders",
             "sql": "select id, total from orders where status = :status order by id limit :n",
             "params": {"status": {"field": "status", "default": "open"}, "n": {"config": "shop.page_size"}},
             "into": "orders", "where": "pages/orders.vuka.html:5"}],
  "mount": {"state": {"status": "open", "orders": []}, "subscribe": ["orders"]}
}, {
  "name": "Order",
  "state": {"id": {"kind": "int", "url": "id"}, "total": {"kind": "float"}, "status": {"kind": "string"}},
  "reads": [{"name": "load", "sql": "select id, total, status from orders where id = :id",
             "params": {"id": {"field": "id"}}, "one": true}],
  "mount": {"state": {"total": 0, "status": ""}}
}]
```

- **The database** is the config's `db` section — its `url`
  (`sqlite:///app.db` relative to `db.dir`, `sqlite:////abs/app.db`,
  `postgres(ql)://user:pw@host/name?…`, `mysql://` or `mariadb://`; a
  `+driver` suffix ignored), `pool_size`, `busy_timeout` — resolved
  through the same layers as every setting (`DB_URL` over `--config` over
  `vuka.toml` over the declared default), so the host's own drivers and
  the engine open the one database. `"db"` is required for reads (a
  component reading without it refuses the manifest), and requires the
  `db` section with a string `url`. An in-memory SQLite URL fails `ready`:
  only the host's process sees it. The engine opens its own pool with its
  own pure-Go drivers (SQLite, PostgreSQL, MySQL).
- **A read** is one `SELECT` (or `WITH … SELECT`; anything else is a
  manifest error) whose parameters are `:name` placeholders — quoted
  text, quoted names, comments, dollar quotes and `::` casts aside; `?`
  and `$1` are manifest errors. The SQL is the app's own, as trusted as a
  Go app's code; its parameters are **always bound, never written into
  it**, and come from three sources only: a URL-bound `field` of the
  component (its `default` when the URL leaves it out), the `visitor`
  (`id`, `user.id` — null signed out —, `values.<key>`; needs the
  `session` cap) or a `config` key (resolved at `ready`; one no layer sets
  fails it). Every placeholder has a param and every param a placeholder.
- **Where the rows go**: `into` names a field of kind `any` (not
  URL-bound, not deferred, one read per field) — the rows as a list of
  objects by column, or with `one` the first row's object or null.
  Without `into` (`one` required) the one row's columns fill the fields
  they name, converted to the fields' kinds (SQLite's and MySQL's 0/1 to a
  bool, numeric text to a number); a column naming a URL-bound field
  leaves the URL's value; a column naming no field fails the read. **No
  row is the page's 404.** Values: numbers, text (bytes as UTF-8, else
  base64), times RFC 3339; at most 10,000 rows a read.
- **At `ready`** the engine opens the pool and has the database compile
  every read without running it (PostgreSQL's and MySQL's prepare;
  SQLite's `EXPLAIN`): a wrong table or column fails `ready` with the
  driver's message and the read's `where` (`the read Order.load
  (pages/order.vuka.html:4): no such column: totl`).
- **When reads run**: a component's reads run together in one read-only
  transaction (a SQLite connection is also `query_only`), when an
  instance mounts — before the host's `mount`, whose state carries their
  rows, as URL-bound fields are bound before it — and when a patch moves
  it to another URL of its route, before the host's `update`. A result of
  `event`, `info`, `update` or `change` naming reads in `"reread":
  ["orders"]` has them run over its state before the render after the
  call: the event that wrote what they read shows the new rows in its
  reply. A reread a component doesn't declare is a `bad_result`.
- **An engine mount**: a component declaring `"mount"` is mounted by the
  engine alone — `state` (the host's defaults, checked against the
  declared fields), its URL-bound fields over it, then its reads — with
  `subscribe` as its topics; a patch rebinds the URL and reruns the reads
  with no `update` call. The engine never sends the host the `unmount` of
  such an instance: the host first hears of it at its first `event`
  (`info`, `load`, `change`), with the state the engine holds, as for a
  page from the cache. A host declares `"mount"` only for a component
  whose mount and update do nothing beyond what the manifest says (the
  Python SDK: no `mount`, no `update`, topics reading no field).
- **With the page cache**: a cached page keeps its mount, reads included,
  keyed as usual by its URL-bound fields — the reads' field parameters —
  so a hit runs no query either. A component whose reads bind the
  visitor is personal (kept per visitor). A write that should reach
  cached pages publishes on their tag (or calls `cache_purge`), as for
  any cached mount.
- No cap: a manifest declaring `db`, `reads` or `mount` is refused by an
  engine predating them, its strict decoding naming the field. Simple
  declared mutations are engine-run writes (below); writes with app
  logic stay the host's (python#37's `vuka.Db`).

## Engine-run writes

The write-side sibling of engine-run reads (vuka-lang/web#251): the
"archive this row", "increment this counter", "insert this form" class of
event needs no host call either. A component may declare writes —
mutations the engine runs against the same `db` when their events fire:

```json
"components": [{
  "name": "Orders", …,
  "writes": [{"name": "archive",
              "sql": "update orders set status = 'done' where id = :id and owner = :me",
              "params": {"id": {"arg": 0}, "me": {"visitor": "user.id"}},
              "reread": ["orders"], "where": "pages/orders.vuka.html:9"}]
}]
```

- **A write's name is the event it takes.** The IR binds it like any
  event (`onClick={archive(o.id)}`); when the event arrives, the engine
  runs the statement in the host's place — the host never hears it, and a
  host event of the same name is a manifest error. The route's `auth`
  gate and its `limit` (with `events`) run before the write, exactly
  where they run for a host's events. Writes require the manifest's `db`,
  as reads do.
- **A write** is one `INSERT`, `UPDATE` or `DELETE` (anything else — a
  `SELECT`, a `WITH`, DDL, a second statement, a `RETURNING` clause — is
  a manifest error) whose parameters are `:name` placeholders, as a
  read's: **always bound, never written into the SQL**. Beside a read's
  three sources, a write's parameters bind the event: `{"arg": N}`, the
  event's argument at that position; `{"form": f}`, the named field of a
  submit's one form object. A `field` parameter must be URL-bound, with
  its `default`; `visitor` and `config` are as a read's. A signed-out
  visitor's `user.id` binds NULL, so an ownership test in the WHERE
  clause (`owner = :me`) matches nothing: ownership stays declared and
  enforced. An `arg` the event didn't send is the event's error
  (`bad_args`); a `form` parameter without a form object likewise.
- **`reread` chains the refresh**: it names reads of the component
  (checked at manifest time; an unknown name refuses the manifest, unlike
  the dynamic `reread` of a host's result, which stays `bad_result`). The
  statement and the named reads run in **one read-write transaction**,
  committed only when all succeed — a lone statement is the database's
  own atomicity — so the event's reply renders the rows the write made.
  The reads' pool stays read-only (SQLite's `query_only` untouched):
  writes run on a writable pool — SQLite's one writer with the busy
  timeout, the store's pattern; the shared pool on PostgreSQL and MySQL.
- **At `ready`** every write is compiled without running, as a read is,
  and a wrong table or column fails `ready` with the driver's message and
  the write's `where`. The engine executes only statements prepared from
  the manifest at `ready`: runtime carries the event's arguments, never
  SQL text, and with `--manifest` pinned (production) the manifest itself
  is fixed.
- **Honest limits**: a write returns no rows (`RETURNING` refused; the
  reread shows the new ones) and runs no host code. Anything with app
  logic — branching, derived values, several statements, side effects —
  stays an event handler on the host (`vuka.Db`). Writes bind events
  only; endpoints keep their host handlers (their params are another
  binding surface — a follow-up if wanted).
- No cap, as for reads: strict decoding makes an older engine refuse the
  `writes` key, naming it.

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
the host state object; a handler reading or writing it raises (the SDK
can't read a handler's body at startup, so the check is the field's
descriptor, at the call). The manifest declares it as kind "signal" with
its initial value, and the SDK compiles the page with `vuka ir -signals`
(see "Chains and signals"); `vuka.Prop[T]` is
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

Static files follow the same folder convention: a `public/` folder beside
`pages/` is the manifest's `assets`, declared by its absolute path when it
exists. The dev loop doesn't watch it: the engine reads each file as it is
asked for.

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

Engine-run reads are field defaults and a decorator argument:
`orders: list[dict] = vuka.query("select … where status = :status")` reads
the rows into the field; `@vuka.live("/orders/{id}",
load=vuka.query("select id, total, status from orders where id = :id"))`
fills the fields its columns name (no row: 404). A `:name` binds the
page's `vuka.Url` field of that name unless `params=` names
`vuka.From.url(…)`, `vuka.From.visitor(…)` or `vuka.From.config(…)`;
`self.reread(*names)` in a handler that wrote is the result's `reread`.
A page with queries and no `mount`, no `update` and topics reading no
field is declared `"mount"`: the engine serves it with no call. The SDK
declares the database when a page has queries or writes, the manifest's
`db.dir` is the app's folder, and `vuka.db.use(url)` is the `url`'s
declared default, so the engine resolves the URL the app's `vuka.Db`
opens. A write is a class attribute, `archive =
vuka.exec("update orders set status = 'done' where id = :id and owner = :me",
params={"id": vuka.From.arg(0), "me": vuka.From.visitor("user.id")},
reread="orders")`, taking the event of its name; `vuka.From.arg(i)` and
`vuka.From.form(field)` bind the event's arguments and a submit's form
(a query refuses them), and an unnamed `:name` binds the `vuka.Url`
field of its name, as a query's.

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
