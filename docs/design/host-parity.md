# Host parity: what Go has, every host gets

Companion to the host-engine RFC (host-engine.md). It enforces one rule and
tracks one matrix.

## The rule

A capability lands for hosts only when it lands **language-neutral**: its
mechanism in the engine, its declaration in the manifest, its markup in the
IR, its calls in the host protocol. A host SDK contributes nothing but the
idiomatic spelling. Anything an SDK does that another language could not
mirror in a thin layer is a design bug, and review treats it as one. This is
what makes the next language an adjustment, not a port.

## What a new host SDK implements — all of it

1. The socket: frames (4-byte BE length + JSON), ids per sender, requests
   `{"id","method","params"}`, replies `{"id","r"|"err"}`, out-of-order
   replies, half-close reads.
2. The calls: answer `mount`/`event`/`info`/`update`/`unmount` (and the
   capabilities it advertises in `ready.caps`); send `ready`/`publish`/`stop`.
3. The manifest: derive it from the language's page declarations; templates
   compile through `vuka ir` (the bundled CLI) — never reimplemented.
4. Pages: split `<script lang="…">` from markup (first element, hard
   delimiter), run the header as native code with the file's own lines.
5. Supervision: own the socket, spawn the engine, restart it, forward stop.
6. The conformance suite (below) passing over a real socket.

Everything else — diffing, fan-out, shared renders, resume, URL state,
broadcast keys — is the engine's and arrives free.

## The matrix

Status: ✅ shipped · 🔧 open issue · — not applicable. The PHP column is the
test of the rule: every 🔧 planned language-neutral fills both columns at
once.

| Capability | Engine/protocol | Python | PHP (planned) |
|---|---|---|---|
| Live pages, events, state, patches | ✅ | ✅ | via protocol |
| URL state, typed bindings | ✅ | ✅ | via manifest |
| Broadcasts, subscribe templates | ✅ | ✅ | via manifest |
| Shared broadcast renders (`key`) | ✅ | ✅ `key=""` | via manifest |
| One info per broadcast group | ✅ ui#150/web#163 | ✅ (engine-side) | free |
| `update` on URL patches, resubscribe | ✅ | ✅ | caps |
| Resume, reconnect | ✅ | ✅ (engine-side) | free |
| Dev loop (watch, swap, old build serves) | — | ✅ #10 | SDK mirror |
| Dev progress/banner | — | 🔧 #17 | SDK mirror |
| Worker concurrency, per-session order | — | 🔧 PR #14 | SDK mirror |
| Dependency injection, Context, override | — | 🔧 PR #16 | SDK mirror |
| Async handlers/providers | — | 🔧 #15 | SDK mirror |
| Distribution (wheels / composer) | — | ✅ #4 | 🔧 vuka#606 |
| Editor: header IntelliSense, markup nav | ✅ 0.14.0 | ✅ | one lang entry |
| Element reads, bound fields (`Bind[T]`, `on_change`) | 🔧 vuka#639 | 🔧 vuka#639 | IR + manifest + one call |
| Browser signals (`State[T]`) | 🔧 ui#146 | reserved | manifest kind |
| Embedded live components, `Prop[T]` | 🔧 ui#147 | — | manifest/IR |
| Engine-side declared validation | ✅ ui#165 (form fields: Go's rules and messages) | ✅ `vuka.field(validate=…)` | manifest |
| Forms: a Go form's machinery (`<ui.Form for>`, widgets, merge rules, dirty, load/reset, choices, no-script POST, catalogue) | ✅ ui#165 (kind `form`, `choices` call, cap `forms`) | ✅ `vuka.Form[T]`, `vuka.field` | manifest + one call |
| Field errors from handlers | 🔧 ui#164 (`form_errors`) | 🔧 `vuka.Invalid` | cap |
| Computed broadcast keys (templates) | 🔧 web#158 | — | manifest |
| Layouts and guards | 🔧 web#164 | 🔧 web#164 | manifest/IR + one call |
| Page titles, crumbs, document head and lang | 🔧 web#183 | 🔧 web#183 | manifest (texts) + `vuka ir -text/-head` |
| Navigation and pushes from handlers, push results | 🔧 web#184 | 🔧 web#184 | result fields (`push` cap) |
| Plain endpoints | 🔧 web#165 | 🔧 web#165 | one call |
| Deferred fields, Suspense, load when seen | 🔧 web#185 | 🔧 web#185 | manifest/IR + one call |
| Crons (Go's scheduler, toolbar, `run_cron`) | 🔧 web#187 | 🔧 web#187 | manifest + one call |
| Static assets | 🔧 web#166 | — | manifest |
| Configuration (`vuka.toml`, the six layers, `--config-dump`) | 🔧 python#34 | 🔧 python#34 | manifest + one call |
| Sessions, cookies, identity (`ctx.user`) | 🔧 web#167 | reserved | protocol context |
| Flash, error pages | 🔧 web#168 | — | manifest/state |
| Uploads | 🔧 web#169 | — | protocol |
| Stateless components, slots | 🔧 vuka#616 | 🔧 vuka#616 | IR (free) |
| ui kit (`<ui.Button>`, `<ui.Modal>`, `<ui.DataTable>`, …): the engine renders the Go components; props, slots and callbacks in the IR | ✅ vuka#636 (kit node, schema, E0382, E0383, E0393) | ✅ nothing kit-specific (cap `kit`, generic IR walk) | IR + cap (free) |
| Vendored ui components (`vuka ui add` for hosts) | 🔧 vuka#636 part 2 | — | IR (free) |
| JS command chains | 🔧 vuka#617 | — | IR (free) |
| Islands | ✅ vuka#618 | ✅ | IR + manifest (free) |
| Streams | 🔧 ui#151 | 🔧 ui#151 | manifest/result ops |
| Presence | 🔧 ui#152 | 🔧 ui#152 | manifest/result ops |
| Page test harness | — | 🔧 #18 | SDK mirror |
| CSS/Tailwind pipeline | — | 🔧 #19 | SDK mirror |
| State deltas | 🔧 web#157 | — | caps |
| Windows transport (TCP loopback) | 🔧 web#162 | — | shared |
| In-process engine (c-shared) | 🔧 python#7 | — | optional |

Rows marked "SDK mirror" are the only genuinely per-language work, and each
is deliberately thin: a watcher, a pool, a decorator surface, a test client.

## The conformance suite

The fixtures any host must pass, driven over a real socket against the real
engine: the counter/feed behaviors, every protocol method, the strictness
rules (declared events/fields/kinds), error mapping, caps negotiation and
the v0 fallbacks, ordering under concurrency. It grows with every matrix
row. It starts as the engine-side host tests plus the Python e2e; extracting
it into a runnable suite a non-Python SDK consumes is tracked in its own
issue, and the PHP SDK (vuka#606) must begin by passing it.
