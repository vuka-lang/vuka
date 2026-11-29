# RFC: client components — a `.vuka.html` component the browser renders

Status: accepted 2026-11-29. Implementation lands in five steps (§7).

## 1. Problem

vuka has three tiers. Components render on the server. Live components keep
server state (`uigen.Assign`) and re-render over the socket. States
(`ui.State`) live in the browser: the compiler already lowers a template
expression over states — `!open && tab == "env"` — to a derived-state tree
(`ui/derive.go`) that `web/live.js` re-evaluates locally when a state it
reads changes. A state flips an attribute with no round trip.

But anything **structural** still goes to the server: a `for` over rows, a
branch choosing markup, a list filtered as the user types. Each keystroke is
a socket round trip and a patch — fast (p99 7ms), but the network's latency
on every click, and nothing at all when the connection drops. The escape
hatch is an island, which buys real client rendering at the price of a
Node/Vite project and a second language, even for something as small as
"filter this list in the browser".

The compiled frontends all converged on one shape — static markup, a table
of holes bound to expressions, runtime frames for loops and branches — and
the server-driven frameworks all converged on the same ladder vuka already
has (loading attributes → scoped JS commands → full client components),
then stopped short of rendering data optimistically. This RFC takes the
shape the compilers proved and the step the server frameworks left open.

## 2. The tier

`@ui.Client` on a component declares it client-rendered. Its template may
read only its **props, states and registered helpers**; its events may only
write states, run JS command chains, or `Push` to a server event. The
transpiler lowers the template twice:

- **the Go render, unchanged** — first paint still comes from the server, so
  SEO, no-JS fallback and the live first-render path are untouched;
- **a client template program** — the statics the render tree already
  splits out, plus a dynamics table where each dynamic is an expression
  tree over props and states: the `derive.go` grammar extended with field
  access into props, indexing, `range` over a slice prop or state (a keyed
  per-item frame), branch frames, nested client-component calls, helper
  calls, and a small closed set of built-ins (`len`, string concat, number
  formatting).

**The program is data, not code.** Because the grammar is closed, the
client program ships as a compact encoding a shared runtime interprets —
never generated JavaScript. That is the design's thesis, not a detail: a
data program is strict-CSP safe (no eval), cacheable by its hash, smaller
than generated code for the same template, and small enough to travel over
the live socket when a patch introduces a component the page hasn't seen.
The JavaScript frameworks generate code because their expressions are open
JavaScript; vuka's aren't, and everything above follows from that.

The browser mounts the server's markup, binds the program to it (the
statics/dynamics ids line up with what the server rendered), and from then
on re-renders the affected spots locally when a state or prop changes. Props
pushed by a live parent's patch flow in the way island props do today — the
socket updates the inputs; the rendering is the browser's.

## 3. The grammar, and its pressure valve

The grammar is closed. A call to any ordinary Go function, a method on a
server value, a read of anything that is neither a prop, a state nor a
helper, is a compile error that names the tier and the ladder:

```
orders.vuka.html:14: a client component reads only its props, states and helpers;
Totals() runs on the server — register a helper, move it behind a prop or a Push, or drop @ui.Client
```

**Helpers are the valve that keeps it closed.** A helper is a pure function
registered once — `ui.RegisterHelper(FormatMoney, formatMoneyJS)` — with a
Go body for the server render and a JS twin for the browser, held coherent
by the same goja tests the JS command twins use. The restricted template
grammars that lasted (a decade in Angular's and Vue's case) all pair a
closed expression language with registered helpers; the one that shipped
without them had to retrofit expressions under pressure. vuka ships the
valve in v1 so "just one more built-in" never becomes the argument.

v1's built-ins stay small: field access, index, `range`, arithmetic,
comparison, boolean ops, `len`, string concat, number formatting. Every
extension needs a use case written here first. The existing ladder stands:
server event → JS command → behavior → client component → island.

## 4. The server boundary, and optimism

State writes and JS command chains already run in the browser. `Push`
remains the one way client code reaches the server, and it already carries
typed args.

**Optimistic data (step 4).** The server-driven frameworks stop at
attribute-level optimism — a loading class, a hidden row — and their users'
chief complaint is the latency of everything else. The formula the
client-side world settled on is simple and composable: the view renders
**confirmed state plus a queue of pending operations**, recomputed when
either changes; a failed operation is dropped from the queue and the view
recomputed — never a snapshot rolled back. vuka owns both halves already:
confirmed state is the server's props, and this tier gives the browser a
renderer. So a `Push` may declare its local effect:

```
onClick={ui.JS.Optimistic(rowDone(r.ID)).Push(p.Complete, ui.Value(r.ID))}
```

The runtime applies the declared effect to a pending layer over the props,
re-renders locally, and pops the layer when the server's ack or patch
arrives; a refused event drops the layer and re-renders, and the server's
answer always wins. The click feels instant on any connection, queues
across a reconnect, and degrades to exactly today's behavior when the
declaration is absent.

A later step adds `@vuka:server` on a function — the transpiler keeps the
body on the server and gives the client a typed stub callable from event
handlers (never from render, which stays pure). The stub's inputs encode as
form data so a plain `<form>` can carry them before any script runs —
progressive enhancement first, the lesson of the frameworks that did this
well.

## 5. Mechanics

- **Compiler.** The template already parses into the render tree with
  statics and dynamics split; the client lowering is a second backend over
  the same tree. The expression compiler extends `derive.go`'s operand set;
  the program ships as a hashed asset served like the runtime's other
  files, referenced from the component's mount attribute.
- **Branch frames never change shape in place.** A branch whose arms
  render different markup compiles to two sub-templates behind a frame
  that swaps them whole; an expression hole never changes the shape of the
  markup around it. The block-DOM compilers document exactly this as their
  failure mode when violated.
- **Normalized markup or a refusal.** The program binds positionally, so
  the Go render and the browser's DOM must agree on the tree. Browsers
  rewrite what the HTML parser dislikes — a `<tbody>` appears, a stray tag
  closes early — so the transpiler normalizes the template as the parser
  would and refuses markup it would rewrite, at compile time, with the
  line. The positional-hydration frameworks that skipped this check paid
  for it in production.
- **Keyed lists: the server ships its moves.** When a live parent patches
  a list prop, the server knows both orders, so the patch carries explicit
  keyed move/insert/remove steps and the client applies them without
  diffing. The client-side reconciliation (the key-map → LIS →
  backward-insert algorithm the fast frameworks share) runs only for
  client-local reordering, where no one knows both orders but the browser.
- **Runtime.** `live.js`'s derived-state evaluator grows two frame kinds
  (branch, keyed range), the pending layer of §4, and a DOM apply that
  reuses the existing morph paths. No new wire protocol: these spots simply
  stop involving the socket.
- **Coherence.** The client program must render byte-identically to the Go
  render for the same props and states. The test runs the program in goja
  against the Go render across generated cases — the same pattern the JS
  command twins already use. Helper twins are tested the same way.
- **Verification.** In dev and tests (`VUKA_LIVE_VERIFY` style), after a
  client re-render the runtime can ask the server to render the same
  inputs and diff, so a drift between the two lowerings is caught where it
  happens, not in production.
- **Identity across resume.** The hard cases the resumable compilers spent
  their first year fixing are known in advance and become tests before the
  frames land: a branch keeps its identity across reconnect and resume, a
  keyed loop keeps each item's, and effects attached late run in order.

## 6. What it is not

No general Go in the browser: no goroutines, no data access, no reflection,
no third-party packages. Not a SPA framework — routing, auth, forms and
navigation stay exactly as they are. No WASM: the measured payloads
(hundreds of KB before an app does anything) buy nothing the data program
doesn't. No resumability-style serialization of closures and subscriptions
into the page: the server-first render plus the join id already avoid the
double work it exists to avoid. Islands remain the answer for rich client
logic, third-party widgets and framework ecosystems; this tier exists so
the simple cases stop paying an island's toolchain.

## 7. Steps

1. **Expressions and helpers.** Grammar + lowering for text and attribute
   spots reading props (states already work); `ui.RegisterHelper` with goja
   coherence for the twins; the refusal diagnostics.
2. **Structure.** Branch and keyed-range frames under the shape invariant;
   the normalization check; the DOM apply in `live.js`; the identity tests
   of §5; the dev verifier.
3. **Composition.** Nested client components; props flowing from a live
   parent's patches, list props as keyed move steps.
4. **Optimism.** The pending layer: `Optimistic(...)` on `Push`, queueing
   across reconnect, the server's answer winning.
5. **`@vuka:server`.** The typed stub, form-encoded, gated on its own
   addition to this RFC.

Each step lands behind nothing: a component without `@ui.Client` compiles
exactly as today.

## 8. Risks

- **Two lowerings of one template drift apart.** The goja coherence tests
  and the dev verifier exist for exactly this; a diff is a bug in the
  compiler, never something an app works around.
- **Payload creep.** Each program's size is measured in the build output;
  the statics are already in the HTML, so the program is expressions only.
- **Grammar creep.** The closed set plus registered helpers is the design.
  The refusal message pointing down the ladder is what keeps "just one
  more built-in" honest.
- **Optimism shows a lie.** A declared effect the server then refuses
  flashes a state the data never had. The declaration is opt-in per event,
  the refusal re-render is immediate, and the server always wins — the
  same contract the sync-engine products run in production.
- **A second home for client state.** There isn't one: states remain the
  only browser-owned values, and the pending layer is derived, dropped the
  moment the server answers.

## 9. The encoding, as step 1 built it

A program is JSON, versioned (`ui.ClientVersion`):

```json
{"v": 1,
 "p": ["Total", "Lines"], "st": ["open"], "h": ["example.com/app/money.Format"],
 "s": [["x", ["*", ["p", "Total"], 2]],
       ["x", ["call", "example.com/app/money.Format", [".", ["idx", ["p", "Lines"], ["st", "at"], null], "cents", 0]]]]}
```

- `p` and `st` are the inputs: the props by their JSON names, the states by
  name, in the order the mount gives them. The mount, `data-vk-c` on the
  component's one root element, carries the program's hash (`c`), the
  helpers' tag (`h`) when it calls any, the props' values (`p`) and the
  states' references (`st`). The browser keeps the props as one state of
  the mount's own, so a prop change reaches exactly the spots reading it.
- `s` are the slots, each tagged with its kind. Step 1 ships `"x"`, an
  expression spot; step 2's frames take kinds of their own (`["if", …]`,
  `["for", …]`) in the same list. A spot's binding names its slot,
  `{"c": i}`, in the same attributes state bindings use (`data-vk-b`,
  `data-vk-b-<name>`), so a spot is bound by its marker, not by its position.
- An expression is derive.go's — literals, `{"v": value}`, operators — plus
  `["p", key]`, `["st", name, field…]`, `[".", x, key, zero]`,
  `["idx", x, i, zero]` (the zero is what Go reads where JSON has nothing),
  `["call", helper, args…]`, and Go's numbers: `idiv`, `%`, `int`, `itoa`,
  `ftoa` (fmt's `%v` of a float64), `fixed` (`strconv.FormatFloat(x, 'f',
  n, 64)`, rounded half to even).
- Helpers' twins are a script, `/_vuka/h/<tag>.js`, each line
  `vuka.helper(name, twin)`; programs are served at `/_vuka/p/<hash>.json`.
  Both are cached for good.

## 10. Frames, as step 2 built them

An `if … else` or a `for … range` whose header reads the program's inputs
is a frame: a slot of its own kind in `s`, which the browser renders
whole.

```json
["if", [[["p", "Open"], T0], [["==", ["len", ["p", "Rows"]], 0], T1], [null, T2]]]
["for", ["p", "Rows"], "i#1", "r#1", T3]
```

- An `if`'s arms are tried in order, `null` the `else`; a `for` ranges over
  a slice or an array, its key and value named for `["l", name]`, the
  operand reading a loop's local (`null` for `_`). A `switch`, a `match`,
  a `for` of another form or over a map is E0373.
- `T` is the arm's or the item's markup. The compiler writes it as
  `{"tpl": i, "h": [value…]}`: the source of the `ui.HTML` call the Go
  render makes for that markup, handed to `uigen.ClientProgram` after the
  program, and what each of its values is — `["h", x]` an expression,
  `["f", slot]` a nested frame, `["k", m]` a value the server renders into
  the mount (a handler, a constant, markup reading no local). ui compiles it
  against the template's plan, so the program the browser loads holds the
  statics the server's renderer writes around each dynamic:
  `{"s": [static…], "d": [["t", x] | ["a", name, x] | ["u", name, x, media]
  | ["k", m] | ["f", slot] | null…]}` — text, an attribute written whole
  (`false` and `nil` omit it, `true` writes it bare, a `ui.Class` its
  names sorted), a URL attribute sanitized as templ does, the mount's
  value, a frame, nothing (the `key` attribute).
- The mount's `k` holds the server's values, rendered where their template
  puts them; ui's ClientMount takes them after the props and states.
- The Go render marks each frame with `<!--vk-c:slot-->` and `<!--/vk-c-->`
  (`uigen.ClientFrame`). Each arm's elements carry `data-vk-br="c<slot>.<arm>"`
  and each item, one element with a `key`, a `data-vk-key` beside it, so
  the morph replaces one arm by another whole and keeps an item's element
  however the list moves. A hole inside a frame is
  `uigen.ClientHole(id, x)` in the Go: x, which the compiler reads back as
  the template's value.
- The browser renders a component's outermost frames again when an input
  they read changes, and morphs each whose markup changed into place; what
  the new markup holds is bound, and `vk:patched` fires, after it is in the
  page.
- The program's `View` (`uigen.Program.View`) makes the component from a
  mount's values; a development app answers a POST of `{"p": props, "st":
  states}` to the program's URL with that render, which live.js compares
  with its own under `window.__vkVerify` and reports as a compiler bug.
- The markup is checked as the HTML parser reads it (E0374): a `<tbody>`
  the parser would add, what it would move out of a table, a `<p>` it
  would close early.

## 11. Composition and list moves, as step 3 built it

- **Nested client components.** A client component's tag inside another's
  markup whose props read the outer's props, states or helpers is one
  slot of the outer's program, `["comp", {key: expression…}]`, an
  expression per such prop by the inner's JSON keys; the other props are
  the server's. The tag renders in `uigen.ClientChild(slot, …)`, which
  writes the slot into the inner's mount, `"o": slot`. The browser binds
  the inner's root to the outer's slot: when an expression's inputs
  change it writes those props into the inner's, and the inner's spots
  follow. A state passed as a state needs no slot. The instance is the
  inner's root element: its place in the outer's markup. A component
  inside a frame is still refused (E0373): a new row or arm would need
  the browser to make the inner's instance itself — its root markup as a
  template, spots and mount included, and states and handlers no server
  render numbered — which is a step of its own.
- **Props from a live parent's patches.** The mount is a dynamic of the
  live render tree. When a live parent re-renders a client component, the
  patch is not the mount's text again but what changed,
  `{"cp": {key: change}}`, each change `{"v": value}` or, for a keyed list
  prop, `{"k": steps}`; a mount of another program, other states or
  helpers, or a patch no shorter than the text, is sent whole (never as a
  token patch: the browser holds the mount as its own JSON). Props are
  written with their objects' keys sorted, so a client applying a patch
  writes back the server's text.
- **Keyed list props.** A program's `lk` names its keyed list props, each
  with the path of the field keying its items, `"lk": {"Tasks": ["id"]}`:
  the compiler writes it for a keyed range over a prop keyed by a field of
  its item (step 2's ranges).
  Their steps are the live tree's for loops, over values: `n > 0` the next
  n old items, `-n` the next n skipped, `{"m": i}` old item i moved here
  (with `"u"` its new value when it changed), `{"u": v}` the next old item
  now v, `{"n": v}` a new item. The items kept in place are a longest run
  already in order, so the fewest move. The browser applies the steps to
  the prop and keeps them for the range over it, which moves its rows as
  told — no diff.
- **The rows of a for frame** are, in the live render tree, a keyed list
  between the frame's marks (ui's clientRows), so the same patch moves
  them with the tree's own steps — the browser's `arrange`, no diff — and
  the props state then renders the frame to what it already shows.
- **Client-local reorders** (a sort by a state) have no server to ship
  steps: the range maps old keys to rows, takes a longest increasing run
  of the new order's old indices as the rows that stay, and inserts the
  others backwards, each before the row after it.
