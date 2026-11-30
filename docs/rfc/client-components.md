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
by the same coherence tests the JS command twins use. **The twin is
derived when the body allows it:** `ui.RegisterHelper(Plural)`, without
one, has the compiler check that `Plural`'s Go body keeps to the client
grammar — its parameters, literals and constants, the operators, `len`,
string concatenation, number formatting, `[]rune(s)` and `string(…)` of
runes, slices of lists, `if`/`else` and returns, locals given their value
once, calls of other helpers — and derive the twin from it, as data: an
expression of the program's over the parameters, each `if` a branch
(`["?", cond, then, else]`) of the statements after it, so Go's integer
division, `ftoa` and half-to-even `fixed` hold exactly as in the spots.
It travels in the programs calling it (`"hd"`, §9). A body that doesn't fit
— a loop, a `switch`, a parameter or local assigned again, recursion, a
string sliced by its bytes, a call of a non-helper — is E0375 at the
construct, naming it and the fix, the twin by hand, which always wins
when given. Discovery rides the same analysis: the editor hints a
component whose markup qualifies (a state in one spot, a prop or a helper
in another, every spot one the program takes), with the fix adding
`@ui.Client`, and `vuka explain client file.vuka.html` compiles a
component as if it had the attribute and lists every refusal at once. The
restricted template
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

A later step adds server functions (§4.1): the transpiler keeps a
function's body on the server and gives the client a typed stub callable
from event handlers (never from render, which stays pure). The stub's
inputs encode as form data so a plain `<form>` can carry them before any
script runs — progressive enhancement first, the lesson of the frameworks
that did this well.

### 4.1 Server functions (step 5)

**Spelling.** `@ui.Server` on a package-level function, the sibling of
`@ui.Client`: a typed attribute the compiler finds by its package, so no
new grammar (the `@vuka:server` sketched above would have been one). It is
a declaration because it is a trust boundary: the function becomes
callable from the browser, as `ui.State` declares a value writable from it.

```
@ui.Server
func Rename(ctx context.Context, id int, name string, s *Store) error { … }

<input value={o.Name} onChange={Rename(ctx, o.ID, this.value)} />
<form method="post" action={Rename}>
  <input type="hidden" name="id" value={o.ID} /><input name="name" />
</form>
```

**The stub is the call as written.** In an `on…` attribute a call of a
server function is type-checked by Go against its own signature and lowered
to a push sent when the event fires — `ui.JS.Push(Rename, o.ID,
ui.This.Value())` — exactly as a call of the page's own method already is;
`this.value`, `this.checked` and `this.<attr>` are element reads, a leading
`ctx` is the event's. `action={Rename}` on a `<form>` lowers to
`ui.ServerAction(Rename)`. A call anywhere else in the markup would run
while rendering: E0391, as is a form posting to one without
`method="post"`. Plain Go calls it as any function. The sugar covers the
package's own server functions; another package's is pushed by name,
`ui.JS.Push(orders.Rename, …)`, which needs no compiler knowledge of it.

**Shape (E0390).** A `context.Context` first if any; inputs a form
carries — numbers, strings, bools, `time.Time`, `UnmarshalText` types, one
struct whose fields come by their `form:` names (a list or a map lives in
it); dependencies as pointers or interfaces, injected; results as a push
handler's. Parameters must be named: the names are the wire. Generics,
variadics, methods, unnamed parameters and inputs a form can't carry are
refused at compile time with the parameter named.

**The route is the page's.** The compiler writes `ui.RegisterServer(Rename,
"id", "name")`. A call goes to the URL of the page that rendered it, its
reference signed for that page's route with the app's form key — the push
machinery's — so the app's middleware, the CSRF check and the page's guards
run before the body, and a page can call only what its own markup names.
Two ways in, one request shape:

- the runtime's: `POST <page>` with `Vk-Push: <ref>` and the inputs as
  `application/x-www-form-urlencoded` fields by parameter name (a struct
  argument's fields by theirs; the enclosing form's when the struct is left
  to it), answered with the push reply's JSON;
- a plain form's, before any script: `POST <page>?_vk_server=<ref>` with the
  same fields, answered `303` back to the page (its address without
  `_vk_server`), or the error's page. With the runtime loaded, the same
  form posts by fetch and the page loads again in place.

A GET is refused (405): a server function changes things, so it is never a
read. No streaming, no generics, no return of arbitrary JSON beyond a push
result's kinds — minimal on purpose; each extension needs a use case here.

### 4.2 Effects are assignments (step 6)

**Spelling.** In a client component's `on…` statements, a write of a prop
is the next push's optimistic effect; the compiler derives its path, so
the human writes the change, not its address:

```
for _, l := range Lines {
  <li key={l.ID}>
    <button onClick={l.Done = true; Complete(ctx, l.ID)}>done</button>
    <button onClick={l.Qty++; Bump(ctx, l.ID, 1)}>+</button>
    <button onClick={ui.Drop(l); Remove(ctx, l.ID)}>x</button>
  </li>
}
<button onClick={Count += 1; Like(ctx)}>♥</button>
```

lowers to `uigen.Effects(ui.JS, "orders.vuka.html:31",
ui.Prop("Lines", ui.Item("id", uigen.Fire(…)), "done").Set(true)).Push(Complete,
uigen.Fire(…))` — ui.Prop chains, the key and the fields named as the
program names them (JSON names, the `lk` key path; `ui.ItemAt` for a
nested key, `key={t.Meta.ID}`), so the effect on the wire is §12's,
`["set", ["Lines", {"k": "id", "v": 7}, "done"], true]`. The left side's
type decides: a `ui.State` is written in the browser as today; an
exported field of the `@ui.Client` receiver, or a field of a keyed `for`
frame's value over one (nested frames compose, one item step each), is an
effect; a write through a `for` over a state, and anything else, is E0150
as today. `func() { … }` keeps its meaning: server code. A push in the
statements is a server function's call or an `ActionOf` prop's,
`OnComplete(l.ID)`.

**Forms.** `x = v` is `set`; `x = !x` `toggle`; `x++`, `x--`, `x += n`,
`x -= n` `add`; `L = append(L, v)` `append`; `L = append([]T{v}, L...)`
`prepend`; `ui.Drop(r)` and `delete(M, "k")` `remove` (`ui.Drop` is a
no-op generic marker; `slices.DeleteFunc` is refused, pointing at it —
matching it would be fragile, and the lowering would leave its import
unused). Relative syntax lowers to relative ops, so a pending effect
replays over the server's newer props; a value reading the place it
writes otherwise is refused. A value is a constant, an element read
(`this.value`), a struct literal (the object its JSON is, unset fields at
their zero, `omitempty` ones left out), or a program expression, resolved
when the event fires and frozen.

**The fire-time operand.** A handler inside a frame is the mount's,
`["k", m]`, rendered once — a row the browser renders, or appends, has no
server render of its own. So what it reads of a row is
`uigen.Fire(expr)`, `{"$x": expr}` in the chain, which live.js evaluates
when the event fires in the scope of the item the element is in: each
`for` frame around it, outermost first, its row found by `data-vk-key` in
the list as the pending layer shows it (what the visitor clicked on). The
same operand is a push's argument (`Complete(ctx, l.ID)`), an item step's
value and an effect's value; a push argument reading props is read so too,
so the push sends what the effects were computed from. A hand-written
chain in a frame takes it where it passes a loop value as an argument of
type `any` — `Push`'s arguments, `ui.Item`'s value, `Set` — and is E0373
where it reads one otherwise (a closure). An operand with nothing to read
(the program not loaded yet, the row gone) refuses the push. This lifts
§10's refusal of handlers reading the loop's values.

**Sequencing.** Statements run in order; effects attach to the next push,
in a step that leaves the chain's state writes as they are
(`["optimistic", {"fx": […], "states": false}]`, not `Optimistic()`), so
`open = false; l.Done = true; Complete(ctx, l.ID)` closes `open` for good
and predicts `done`. `.optimistic` keeps its meaning for state writes.

**E0392** refuses what can't be sound: an effect with no push after it (a
prop is the server's, a prediction needs an answer; make it a `ui.State`
to change it in the browser alone), an item reached by its index (key the
range), a computed key, a write of the key or of the item whole, a value
reading the place it writes, an operator other than `= ++ -- += -=`, an
append without its key (below), and a `ui.Prop` path naming nothing.

**Appends into a keyed range.** An optimistically appended row needs its
key before the server gives one: two pending rows with key 0 collide in
the range, and a click on either would push id 0. Of the three ways out —
client-made temporary keys, pending rows inert until confirmed, refusing
the append — temporary keys are unsound unless the server takes the
client's key (a temporary id the server never heard of, sent by the
row's own handlers, names nothing), and inert rows can't be mapped to the
row the server confirms, whose key differs, so a click queued on one goes
nowhere. What is sound is the case where the browser already knows the
key the server will use: so an append into a list a keyed range shows must
set the item's key field, and the push after it must send the same
expression (`Tags = append(Tags, Tag{Name: this.value}); AddTag(ctx,
this.value)`) — a natural key the server keeps. Anything else is E0392,
pointing at the server's answer; an append into a list no keyed range
shows is free.

**`ui.Prop` stays** the spelling for explicit chains and for
`ui.JS.On(ui.Ref(…)).Optimistic(…)` on another client component. Its
constant paths are checked against the props of the component it changes
— the one around the element, or the client component tag the ref names —
by JSON names with a did-you-mean (`"ID"` for `json:"id"` is a compile
error, no longer a silent no-op), and its op against the value reached.

**Verification.** In development (`data-vk-dev`) and under the dev
verifier, on an acked socket push the runtime compares, on each path its
effects wrote, what they made of the confirmed props before the patch with
the props the patch brought, and warns once per difference with the
attribute's place, which the effect step carries in development only:
`the effect at orders.vuka.html:31 predicted Lines[id=7].done = true; the
server rendered false` — the handler doesn't do what the effect claims.
HTTP pushes bring no props and aren't checked. The server never treats
effects as authority.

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
5. **Server functions.** `@ui.Server`: the typed stub, form-encoded, as
   §4.1 specifies.
6. **Effects are assignments.** §4.2: the fire-time operand, assignment
   lowering, E0392, the `ui.Prop` path check, key paths, the dev check.
7. **Components inside frames.** A client component in an arm or a keyed
   row, made by the browser from its own markup and a prototype (§11).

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
- Helpers' twins by hand are a script, `/_vuka/h/<tag>.js`, each line
  `vuka.helper(name, twin)`; programs are served at `/_vuka/p/<hash>.json`.
  Both are cached for good. A derived twin (§3) is in the program instead:
  `"hd": {name: [[param…], body]}`, for each helper it calls without a twin
  by hand and each they call, the parameters `["l", "0"]`… in the body,
  which adds `["?", c, a, b]`, `["runes", s]`, `["rstr", rs]`, `["chr",
  r]` and `["slice", xs, lo, hi]` (all but the first in spots too); the
  runtime registers them as it loads the program, never over a hand twin.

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
  inner's root element: its place in the outer's markup. Inside a frame
  the browser makes the instance itself (below).
- **Client components inside frames (step 7).** A client component's tag
  in an arm or a keyed row of another's frame is a slot `["comp", {key:
  expression…}, [rowKey…]]`: the props reading the outer's inputs or the
  loop's locals are expressions, the rest are the server's, and the keys
  of the rows around it, outermost first, name its place. The Go render
  writes it in `uigen.ClientIn(scope, slot, tag, keys…)` and the row's
  template takes it as `["c", slot]`. To make one where a row or an arm is
  new, the browser needs three things no server render of it gave:
  - *Its markup.* Every client component the browser can make carries its
    own root template, `"r"` (`{"tpl": i, "h": […]}` compiled like an
    arm's, its values `["m"]` the mount, `["x", slot]` a spot — `["s",
    slot]` text or `["b", name, slot, url, media]` an attribute with its
    binding — `["f", slot]` a frame, `["k", m]` a value the server
    renders). One that can't be made says why in `"rx"`: a handler of its
    markup reading its props on the server, a client component of its own
    in its markup or its frames, a root that switches class names by its
    inputs.
  - *A prototype.* The outer's mount carries, per such slot, `"z": {slot:
    {"m": mount, "r": [value…]}}`: the tag rendered once with the props
    the browser computes left out (`uigen.ClientProto`, its zero props and
    the tag's constants), so the inner's mount, its states' references and
    the values its markup takes from the server are the server's own. A
    template whose attribute sets render empty renders a variant without
    them; the prototype then carries the variant it renders (`"t"`).
  - *State ids.* An instance's states are named by its place: the outer's
    scope (its mount's `"i"`, named as a state is), the slot and the row
    keys, `scope/slot/key…:site:n`, each part percent-escaped to
    `[A-Za-z0-9._~-]`. The server names an instance's states the same way
    (ClientIn renders it under that place), and the prototype's under
    `~vkp~`, which the browser replaces with the instance's place. A row
    the browser makes, one the server renders, and the same row made again
    after it left are one instance with the same states, wherever the list
    moves it, across a resume.

  The browser makes an instance as it renders the row: the prototype's
  mount with the instance's place and the slot's props in place (`"o"`
  the slot, `"i"` the place), the inner's template filled from it — its
  spots evaluated over those props and the states it names, its frames
  rendered by the inner's program, the server's values the prototype's.
  The handlers in it are the prototype's, their states renamed, so they
  bind as a server render's do. The instance's props are its mount's:
  the outer's frame writes them with the row, so the inner takes them as
  confirmed props (`mountOf`, then the relayer), never through `feed`; an
  instance already shown renders with its pending effects folded over
  them. **The server wins**: when a live parent renders a row the browser
  made, the row keeps its element by its key and its mount becomes the
  server's — its props confirmed, its states the same states (same
  names), a synced state's server write winning as anywhere — so nothing
  is duplicated. A component that can't be made inside a frame is refused
  where its prototype renders, naming why; a non-client component in a
  frame stays E0373, and so does a client component that is the whole of
  an arm (an arm's elements carry its mark: wrap it in an element). The
  instances a frame makes nest one level: a component whose frames hold
  client components of their own can't be made inside another's.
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

## 12. The pending layer, as step 4 built it

An effect is data in the same closed spirit as the program: one of six
operations on a path into a client component's props, encoded as a JSON
array that `live.js` and `ui.ApplyEffects` apply alike (a coherence test
runs both over the same cases):

```json
["set", ["Rows", {"k": "ID", "v": 7}, "Done"], true]
["add", ["Count"], 1]
["toggle", ["Open"]]
["append", ["Rows"], {"ID": 9}]
["prepend", ["Rows"], {"ID": 0}]
["remove", ["Rows", 0]]
```

A path step is a string (an object's key: a prop's or a field's JSON
name), a number (a list's index) or `{"k": key, "v": value}` (the first
item of a list whose key is value, compared as JSON; the key a field's JSON
name, or a list of them — the `lk` key path, `ui.ItemAt`). A path reaching
nothing, or a value of another kind than the op takes, changes nothing; a
missing leaf reads its zero (`add` from 0, `toggle` from false, `append`
to an empty list). Arbitrary code was the alternative and was refused: a
declarative set can be validated and replayed on the server, travels over
the socket, and keeps the strict-CSP property of the program. Go spells
them `ui.Prop("Rows", ui.Item("id", r.ID), "done").Set(true)`, `.Add(n)`,
`.Toggle()`, `.Append(x)`, `.Prepend(x)`, `.Remove()`; the compiler writes
them from assignments (§4.2), and checks a hand-written one's path.

`ui.JS.Optimistic(effects…)` is the existing `Optimistic()` step (state
writes as predictions) given effects: the chain step
`["optimistic", {"fx": [...], "to"?: target}]` hands them to the next push.
They change the client component around the element, or the one at or
around `ui.JS.On(target)`'s target.

Semantics, per mount: the confirmed props (the mount's `p`, or
`vuka.client.props`) and a queue of pending effects, each owned by its
push; the props state is the effects folded over the confirmed props,
recomputed when either changes.

- **Socket push, acked.** The reply's patch brings the server's props; the
  push's effects leave the queue *before* the patch applies, so the server
  agreeing writes nothing more (no double application, no flicker) and the
  server disagreeing shows its props. An ack whose patch leaves the
  component alone shows the confirmed props: the server rendered no change.
- **HTTP push succeeding** (a non-live page, a server function). Its reply
  brings no props, so its effects fold into the confirmed props.
- **Refusal** (an error reply, a timeout): its effects leave the queue, the
  confirmed props show, `data-vk-failed` and `vk:error` say why. Never a
  snapshot rollback: later effects stay applied over the confirmed props.
- **Disconnected.** An optimistic push made while the page isn't joined
  waits, its effects shown, and is sent once the next join has rendered
  (`waiting`); one sent but unanswered when the connection closed keeps its
  effects until that join's render, then settles failed ("the connection
  closed before its reply") — the render is the server's answer, and the
  push is never sent twice. A push without effects keeps today's behavior:
  it fails at once while disconnected.
