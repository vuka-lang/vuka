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
   compile through `vuka ir` (the bundled CLI) — never reimplemented. A Go
   host links the same compiler (`transpile`) and the engine as libraries
   instead of the CLI and the binary: the reference host is the precedent
   (its IR is compiled in process, as `vuka ir` compiles it), and the
   embedded host (`vuka/embed`, vuka-lang/vuka#701) follows it.
4. Pages: split `<script lang="…">` from markup (first element, hard
   delimiter), run the header as native code with the file's own lines.
5. Supervision: own the socket, spawn the engine, restart it, forward stop.
6. The conformance suite (below) passing over a real socket — or, for a
   host that links the engine in process, over the in-process transports
   (direct calls and the framed in-memory pipe, both).

Everything else — diffing, fan-out, shared renders, resume, URL state,
broadcast keys — is the engine's and arrives free.

## The matrix

Status: ✅ shipped · 🔧 open issue · — not applicable. In the Go embed column (`vuka/embed`, described in the [embedding guide](/guide/embedding)) 🔧 names the v2.29.0 workstream that closes the row, and — is what the host framework owns. The PHP column is the
test of the rule: every 🔧 planned language-neutral fills both columns at
once.

| Capability | Engine/protocol | Python | PHP (planned) | Go embed |
|---|---|---|---|---|
| Live pages, events, state, patches | ✅ | ✅ | via protocol | ✅ |
| URL state, typed bindings | ✅ | ✅ | via manifest | ✅ |
| Broadcasts, subscribe templates | ✅ | ✅ | via manifest | ✅ |
| Shared broadcast renders (`key`) | ✅ | ✅ `key=""` | via manifest | ✅ `` `key:""` ``, `` `key:"Field"` `` on the embed |
| One info per broadcast group | ✅ ui#150/web#163 | ✅ (engine-side) | free | ✅ (engine-side) |
| Shared components (`ui.SharedLive`: one instance per engine, one render and one frame per broadcast) | ✅ ui#226/web#288 (manifest `shared`, cap `shared`, `publish` with `shared`) | via WP | manifest + cap | ✅ `vuka.SharedLive`, `vuka.Broadcast[*T]` |
| `update` on URL patches, resubscribe | ✅ | ✅ | caps | ✅ |
| Resume, reconnect | ✅ | ✅ (engine-side) | free | ✅ |
| Dev loop (watch, swap, old build serves) | — | ✅ #10 | SDK mirror | ✅ |
| Dev progress/banner | — | 🔧 #17 | SDK mirror | — |
| Worker concurrency, per-session order | — | 🔧 PR #14 | SDK mirror | — |
| Dependency injection, Context, override | — | 🔧 PR #16 | SDK mirror | ✅ `vuka.Provide`, `vuka.Resolve` |
| Async handlers/providers | — | 🔧 #15 | SDK mirror | — |
| Distribution (wheels / composer) | — | ✅ #4 | 🔧 vuka#606 | ✅ `go get` |
| Editor: header IntelliSense, markup nav | ✅ 0.14.0 | ✅ | one lang entry | ✅ `vuka lsp` |
| Element reads, bound fields (`Bind[T]`, `on_change`) | 🔧 vuka#639 | 🔧 vuka#639 | IR + manifest + one call | ✅ `vuka.Bind[T]`, `OnChange`; 🔧 W1 (element reads) |
| Browser signals (`State[T]`): browser-only writes, mixed handlers, server reads and writes (`signals` cap), `notify` with debounce and throttle, `keep`, `shared`, page scope, `Derived`, `optimistic` | ✅ | ✅ `vuka.State(sync=True, keep=, shared=, scope=, notify=)` (no derived yet) | manifest kind, `signals` cap | ✅ `vuka.State[T]`, `vuka.Derived[T]` |
| `show=`, `transition=`, `<ui.Show>`, `<ui.Lazy>`, `<ui.Teleport>`, `<ui.Temporary>`, `<ui.ShowOnce>`; `class:x` toggles reading signals | ✅ | — | IR (free) | ✅ |
| Event modifiers (`.prevent .stop .once .optimistic .debounce .throttle`, keys) | ✅ | — | IR (free) | ✅ |
| Embedded live components, `Prop[T]` | 🔧 ui#147 | ✅ `@vuka.component`, signals of their own | manifest/IR | ✅ unexported fields (`vuka fix embed-state`) |
| Engine-side declared validation | ✅ ui#165 (form fields: Go's rules and messages) | ✅ `vuka.field(validate=…)` | manifest | ✅ `validate:` tags of `vuka.Form[F]` |
| Forms: a Go form's machinery (`<ui.Form for>`, widgets, merge rules, dirty, load/reset, choices, no-script POST, catalogue) | ✅ ui#165 (kind `form`, `choices` call, cap `forms`) | ✅ `vuka.Form[T]`, `vuka.field` | manifest + one call | 🔧 W3: `vuka.Form[F]` with `<ui.Form for>`, tags, choices, `Init`, load/reset/status, config ✅; `<form for>` element, own markup, `Clean`, formsets, dates, files 🔧 |
| Field errors from handlers | 🔧 ui#164 (`form_errors`) | 🔧 `vuka.Invalid` | cap | ✅ `vuka.Invalid` |
| Computed broadcast keys (templates) | 🔧 web#158 | — | manifest | 🔧 W4 |
| Layouts and guards | 🔧 web#164 | 🔧 web#164 | manifest/IR + one call | ✅ stateless layouts, guards; 🔧 W6 (live and kept layouts) |
| Page titles, crumbs, document head and lang | 🔧 web#183 | 🔧 web#183 | manifest (texts) + `vuka ir -text/-head` | 🔧 W6 |
| Navigation and pushes from handlers, push results | 🔧 web#184 | 🔧 web#184 | result fields (`push` cap) | ✅ `PushNavigate`, `PushPatch`; 🔧 W1 (push results, `PushJS`, replace) |
| Named routes: names, links in markup (`route`, `routePath`), reverse in handlers | 🔧 web#189 | 🔧 web#189 (`vuka.url`) | manifest + IR (`url`) + `base` | ✅ `vuka.RouteName`, `route()` |
| Plain endpoints | 🔧 web#165 | 🔧 web#165 | one call | — the host's |
| Rate limits (routes, endpoints, API/raw prefixes, app-wide; 429 + Retry-After, engine-enforced) | 🔧 web#229 (manifest `limit`, `[server.ratelimit]`, store `Incr`) | 🔧 web#229 (`vuka.Limit`) | manifest (free) | — the host's |
| Engine-run reads (declared queries, engine mount, `reread`) | ✅ web#203 (manifest `db`, `reads`, `mount`) | ✅ web#203 (`vuka.query`, `vuka.From`, `self.reread`) | manifest (free) | — the host's |
| Engine-run writes (declared mutations take their events; `arg`/`form` sources, chained reread, one transaction) | 🔧 web#251 (manifest `writes`, corpus group `writes`) | 🔧 web#251 (`vuka.exec`, `vuka.From.arg/form`) | manifest (free) | — the host's |
| Deferred fields, Suspense, load when seen | 🔧 web#185 | 🔧 web#185 | manifest/IR + one call | ✅ `defer:` fields; 🔧 W4 (streamed in the first response) |
| Crons (Go's scheduler, toolbar, `run_cron`) | 🔧 web#187 | 🔧 web#187 | manifest + one call | — the host's |
| Background jobs (engine-held queue over the store: enqueue, retries, unique, progress, cancel; schedules ride the crons) | 🔧 web#230 (cap `jobs`) | 🔧 web#230 (`@vuka.job`, `vuka.jobs`) | manifest + six calls | — the host's |
| Static assets | 🔧 web#166 | — | manifest | — the host's |
| Configuration (`vuka.toml`, the six layers, `--config-dump`) | 🔧 python#34 | 🔧 python#34 | manifest + one call | — the host's |
| Sessions, cookies, identity (`ctx.user`) | 🔧 web#167 | reserved | protocol context | ✅ identity bridge, `SessionStore` |
| Identity in markup (`{ctx.user.name}`, `ctx.can("perm")`) | 🔧 web#217 (built-in variable, op `can`, E0394) | ✅ nothing SDK-specific (markup) | free | ✅ |
| APIs: token-only prefixes, CORS, bearer tokens and JWTs | 🔧 web#188 | 🔧 web#188 | manifest + three calls | — the host's |
| Streamed responses (downloads, SSE) and raw prefixes (any method, streamed bodies both ways) | 🔧 web#192 (caps `stream`, `raw`) | 🔧 web#192 (`vuka.stream`, `vuka.sse`, `@vuka.raw`) | manifest + four calls | — the host's |
| Flash, error pages | 🔧 web#168 | 🔧 web#168 | manifest + result field | ✅ `Component.Flash`, `errors/` |
| Uploads | ✅ web#169; in process: `Uploads.Open` (ui#211), `Engine.OpenUpload` | — | protocol | ✅ `vuka.Upload`: `accept`/`max`/`entries`, `Entries`, `Open`, consume-once, in pages and live components |
| Stateless components, slots | 🔧 vuka#616 | ✅ slots on live components (`vuka.Slot`, `vuka.Slot[T, …]`), `{children}` | IR (free) | ✅ stateless components; 🔧 W2 (slots, content, props) |
| ui kit (`<ui.Button>`, `<ui.Modal>`, `<ui.DataTable>`, …): the engine renders the Go components; props, slots and callbacks in the IR | ✅ vuka#636 (kit node, schema, E0382, E0383, E0393) | ✅ nothing kit-specific (cap `kit`, generic IR walk) | IR + cap (free) | 🔧 W2 (24 components of the kit) |
| Vendored ui components (`vuka ui add` for hosts) | 🔧 vuka#636 part 2 | — | IR (free) | 🔧 W1, W2 |
| JS command chains | 🔧 vuka#617 | — | IR (free) | ✅ most chains; 🔧 W1 (steps needing a Go value) |
| Islands | ✅ vuka#618 | ✅ | IR + manifest (free) | ✅; 🔧 W2 (state props, SSR) |
| Streams | 🔧 ui#151 | 🔧 ui#151 | manifest/result ops | ✅ `vuka.Stream[T]` |
| Presence | 🔧 ui#152 (embedded components too, ui#251) | 🔧 ui#152 | manifest/result ops | ✅ `vuka.Presence[M]`, `Track`/`Untrack`, `msg.Presence` |
| Page test harness | — | 🔧 #18 | SDK mirror | 🔧 W6 (`vukatest` is the Laravel package's) |
| CSS/Tailwind pipeline | — | 🔧 #19 | SDK mirror | — the host's |
| State deltas | 🔧 web#157 | — | caps | 🔧 W5 |
| Windows transport (TCP loopback) | 🔧 web#162 | — | shared | — |
| In-process engine (c-shared) | 🔧 python#7 | — | optional | ✅ it is in-process |
| Replicas (relay, live key, cron lock) | 🔧 web#186 | 🔧 web#186 (`[server]` keys) | config (free) | — the host's |

Rows marked "SDK mirror" are the only genuinely per-language work, and each
is deliberately thin: a watcher, a pool, a decorator surface, a test client.

## The conformance suite

The fixtures any host must pass, played through the real engine against a
host serving them over its real socket (vuka-lang/ui#153). Three parts:

- **The corpus** — vuka-lang/ui `live/host/conformance/corpus/*.json`, its
  format in `FORMAT.md` beside it. Each file is a group: an app described
  language-neutrally (pages with their fields, handlers as a few
  operations — set a field, publish, flash, write the session, sign in,
  navigate, … — layouts, guards, endpoints, processors, crons, jobs, users) and
  the cases a client plays against it: HTTP requests, live joins, events
  with arguments, navigations, uploads, bursts, each with the answer it
  must get (statuses, headers, JSON bodies, markup a reply must or mustn't
  hold, errors, redirects, results). The markup is the same in every
  language; only the declarations and the operations are spelled per
  language. Each group names its matrix row and lists, as `todo`, what of
  its capability it doesn't cover yet.
- **The runner** — vuka-lang/web `cmd/vuka-conformance`. Per case it writes
  the group's app to a directory as `app.json`, runs the host's command on
  it with `VUKA_ADDR` (and `VUKA_DEV=1` for a development group), waits for
  the engine to serve, plays the case as a browser does, and stops the host
  with an interrupt. It reports each case's pass or failure — the step, what
  was expected beside what came, the host's output — and the counts by
  capability; `-json` for a machine.
- **A host hook** — a generator turning `app.json` into an app of the
  language, and a command serving it the way an app is served. The Python
  SDK's is `tests/conformance/` (generate.py, host.py), run by
  `tests/test_conformance.py`.

The corpus is checked against a **reference host**: `vuka-conformance
-ref` (and `go test ./internal/conformance` in web) serves each app with a
stub SDK in Go — its manifest built from the app with the IR compiled in
process, as `vuka ir` compiles it, the engine on its unix socket, the
operations interpreted over raw frames. A case failing there is a corpus
bug, a reference bug or an engine regression; one failing only for an SDK
is the SDK's.

### Running it

```sh
# the runner, the engine and the compiler (or go build each in a checkout)
go install github.com/vuka-lang/web/v2/cmd/vuka-conformance@latest
go install github.com/vuka-lang/web/v2/cmd/vuka-engine@latest
go install github.com/vuka-lang/vuka/cmd/vuka/v2@latest

vuka-conformance -ref                                  # the corpus against the reference host
vuka-conformance -- python tests/conformance/host.py {app}   # against an SDK: its host command
vuka-conformance -run identity -- …                    # a capability, or group/case names holding the text
vuka-conformance list                                  # the groups and cases, counted by capability
vuka-conformance corpus ./out                          # the corpus files and FORMAT.md, for an SDK's own tests
```

In the Python repo, `VUKA_CONFORMANCE_BIN=$(which vuka-conformance)
VUKA_ENGINE_BIN=… VUKA_BIN=… pytest tests/test_conformance.py` plays the
whole corpus through `vuka.run()`; without the binaries it skips, as the
other end-to-end tests do.

### What a new SDK (PHP, vuka#606) does to pass it

1. Write the generator: `app.json` to an app of the language — a page file
   per page (the corpus's markup under the language's `<script lang="…">`
   header), the layouts, components, error pages and head files as they
   are, the guards, endpoints, processors, crons and jobs as the language
   declares them, each operation as one statement of the SDK's API
   (FORMAT.md, "Operations"), each expression as an expression
   ("Expressions"). A runtime helper module holds the store and the
   `concat` formatting rules.
2. Write the host command: build the app into a directory, then serve it
   as `php app.php` (or the SDK's equivalent) would — the SDK spawning its
   engine on `VUKA_ADDR`, development on `VUKA_DEV=1`, stopping on SIGINT.
3. Run `vuka-conformance -- <command> {app}` in the SDK's CI beside its own
   tests, skipping without the binaries. A capability the SDK doesn't have
   yet fails its groups: `-run` the ones it has, and grow the list as the
   matrix's PHP column fills.

A new capability's row lands with its group in the corpus, passing on the
reference host — the reference interprets the operations, so a new
operation is one case in its interpreter and one in each SDK's generator.
What a client can't see stays the SDKs' own tests: ready's caps and the v0
fallbacks as frames, unmount, the frame-level strictness of results
(undeclared fields, bad kinds), the startup errors an SDK raises for a
wrong declaration. Islands need a JavaScript build at test time and aren't
in the corpus yet; state deltas (web#157), computed broadcast keys
(web#158), engine-side declared validation (ui#148), embedded live
components (ui#147) and static assets (web#166) join it as they land.
