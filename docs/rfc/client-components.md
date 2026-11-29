# RFC: client components — a `.vuka.html` component the browser renders

Status: draft.

## 1. Problem

vuka has three tiers. Components render on the server. Live components keep
server state (`uigen.Assign`) and re-render over the socket. States
(`ui.State`) live in the browser: the compiler already lowers a template
expression over states — `!open && tab == "env"` — to a derived-state tree
(`ui/derive.go`) that `web/live.js` re-evaluates locally when a state it
reads changes. A state flips an attribute with no round trip.

But anything **structural** still goes to the server: a `for` over rows, a
branch choosing markup, a list filtered as the user types. Each keystroke is
a socket round trip and a patch — fast (p99 7ms), but a network hop all the
same, and nothing when the connection drops. The escape hatch is an island,
which buys real client rendering at the price of a Node/Vite project and a
second language, even for something as small as "filter this list in the
browser".

Rust's compiled frontends (Leptos, Dioxus) show the shape worth taking: the
template compiles for the browser, and server code stays behind an explicit
boundary. vuka can have that for a well-chosen subset without shipping Go's
2–5MB WASM runtime, because the compiler already owns both ends of the seam:
it parses every template expression, and the runtime already evaluates
expression trees over states.

## 2. The tier

`@ui.Client` on a component declares it client-rendered. Its template may
read only its **props and states**; its events may only write states, run JS
command chains, or `Push` to a server event. The transpiler lowers the
template twice:

- **the Go render, unchanged** — first paint still comes from the server, so
  SEO, no-JS fallback and the live first-render path are untouched;
- **a client template program** — the statics the render tree already
  splits out, plus a dynamics table where each dynamic is an expression
  tree over props and states: the `derive.go` grammar extended with field
  access into props, indexing, `range` over a slice prop or state (a keyed
  per-item frame), branch frames, nested client-component calls, and a
  small closed set of pure helpers (`len`, string concat, number
  formatting).

The browser mounts the server's markup, binds the program to it (the
statics/dynamics ids line up with what the server rendered), and from then
on re-renders the affected spots locally when a state or prop changes. Props
pushed by a live parent's patch flow in the way island props do today — the
socket updates the inputs; the rendering is the browser's.

## 3. What the compiler refuses

The grammar is closed. A call to any Go function, a method on a server
value, a read of anything that is neither a prop nor a state, is a compile
error that names the tier and the ladder:

```
orders.vuka.html:14: a client component reads only its props and states;
Totals() runs on the server — move it behind a prop, a Push, or drop @ui.Client
```

v1 keeps the set small: field access, index, `range`, arithmetic,
comparison, boolean ops, `len`, string concat. Every extension needs a use
case written here first. The existing ladder stands: server event → JS
command → behavior → island; this tier slots between behaviors and islands.

## 4. The server boundary

State writes and JS command chains already run in the browser. `Push`
remains the one way client code reaches the server, and it already carries
typed args. A later step can add `@vuka:server` on a function — the
transpiler keeps the body on the server and gives the client a typed fetch
stub callable from event handlers (never from render, which must stay
pure) — Leptos's server functions, grown from `Push` rather than bolted on.

## 5. Mechanics

- **Compiler.** The template already parses into the render tree with
  statics and dynamics split; the client lowering is a second backend over
  the same tree. The expression compiler extends `derive.go`'s operand set;
  the program ships as a hashed asset served like the runtime's other
  files, referenced from the component's mount attribute.
- **Runtime.** `live.js`'s derived-state evaluator grows two frame kinds
  (branch, keyed range) and a DOM apply that reuses the existing morph
  paths. No new wire protocol: these spots simply stop involving the
  socket.
- **Coherence.** The client program must render byte-identically to the Go
  render for the same props and states. The test runs the program in goja
  against the Go render across generated cases — the same pattern the JS
  command twins already use.
- **Verification.** In dev and tests (`VUKA_LIVE_VERIFY` style), after a
  client re-render the runtime can ask the server to render the same
  inputs and diff, so a drift between the two lowerings is caught where it
  happens, not in production.

## 6. What it is not

No general Go in the browser: no goroutines, no data access, no reflection,
no third-party packages. Not a SPA framework — routing, auth, forms and
navigation stay exactly as they are. Islands remain the answer for rich
client logic, third-party widgets and framework ecosystems; this tier
exists so the simple cases stop paying an island's toolchain.

## 7. Steps

1. **Expressions over props.** Grammar + lowering for text and attribute
   spots reading props (states already work); goja coherence tests; the
   refusal diagnostics.
2. **Structure.** Branch and keyed-range frames; the DOM apply in
   `live.js`; the dev verifier.
3. **Composition.** Nested client components; props flowing from a live
   parent's patches.
4. **`@vuka:server`.** The RPC stub, gated on its own addition to this RFC.

Each step lands behind nothing: a component without `@ui.Client` compiles
exactly as today.

## 8. Risks

- **Two lowerings of one template drift apart.** The goja coherence tests
  and the dev verifier exist for exactly this; a diff is a bug in the
  compiler, never something an app works around.
- **Payload creep.** Each program's size is measured in the build output;
  the statics are already in the HTML, so the program is expressions only.
- **Grammar creep.** The closed set is the design. The refusal message
  pointing down the ladder is what keeps "just one more helper" honest.
- **A second home for client state.** There isn't one: states remain the
  only browser-owned values, exactly as in the signal tier today.
