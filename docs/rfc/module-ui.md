# RFC: module UI — pages, static files and styles owned by any package

Status: draft. The mounts half (§3–§5) is being prototyped; static (§6) and
styles (§7) follow it.

## 1. Problem

A vuka app's screens live in one tree: `pages/` at the root, routes derived
from folder positions. The layout is legible, but it forces every feature to
live in two places — its logic in its own package, its screens in the shared
tree. A feature is deleted from two places, discovered in two places, and a
library cannot ship screens at all: nothing but the root tree contributes
routes, and nothing but the root's folders can carry static files or styles.

Django solved the same problem a decade ago and its answer has held: any app
carrying a `templates/` folder contributes templates (discovery by
convention, no registration), project dirs are searched first (deterministic
precedence), and apps namespace their own files (`app/templates/app/…`, so
collisions can't happen by accident). Its one documented regret is silent
shadowing — which template wins is an artifact of search order, found by
debugging, not by reading. This RFC takes the three principles and drops the
silence.

## 2. The rule

Discovery keys on **markers, not blessed directory names**. Any package in
the build — in the app's module, or a dependency that requires vuka —
contributes UI by containing marked folders:

```
<any package>/
  pages/_mount.vuka    # a page root, mounted where the marker says (§3)
  static/              # assets, served namespaced (§6)
  styles/              # tailwind sources joined into the build (§7)
```

Components and layouts need nothing: they are Go packages already, and an
import is their discovery. The app's own top-level `pages/` tree needs no
marker and keeps working unchanged — it becomes one contributor among
several, the global folder, not a privileged one.

## 3. `pages/_mount.vuka`

A page root is a folder holding a `_mount.vuka`:

```go
//vuka:mount /ajira/permits area=ajira
package pages
```

- The marker declares placement, and only placement: the subtree serves
  under the mount path, and everything inside keeps today's position
  semantics — `view/index.vuka.html` is `<mount>/view`, folder `guard.vuka`
  files protect their subtrees, `_components/` stays page-local,
  `_layout.vuka.html` nests as it does now.
- `area=<name>` names the enclosing area whose layout and guard chain wrap
  the subtree — the fact that sitting under `pages/<area>/` used to state by
  position. The chain composes exactly as if the subtree sat there: area
  layout, area guard, then the subtree's own guards by folder. Omitted, the
  subtree mounts at the root chain.
- Named routes and `pageUrl` derive from the mount path, so a tree moved
  from `pages/ajira/permits/` into a package with this marker produces a
  byte-identical generated route file — which is the acceptance test.
- The underscore follows `_layout` and `_components`: a file that configures
  a folder, never a page. The route walker already skips `_` entries, so the
  marker cannot become a route.

## 4. Libraries and relocation

A dependency ships screens by carrying a marked page root with a default
mount:

```go
//vuka:mount /admin
```

The app places it, or moves it, in vuka.toml:

```toml
[mounts]
"github.com/example/adminkit" = "/internal/admin"   # relocate a library
# "<own module>/modules/permits" = "-"              # unmount without deleting
```

Declaration belongs to the library, placement to the app — `include()` in
Django's shape. Only packages that require vuka are scanned, and only
first-party packages are scanned by default; a dependency's roots load when
the app names it under `[mounts]` or passes `mounts = "all"` — screens from
a library are a choice, never a surprise of the import graph.

## 5. Precedence: error by default, override by declaration

1. Two roots claiming one route path is a **compile error naming both
   `_mount.vuka` files** (or the root tree's folder). Route space is flat;
   nothing about it should be search order.
2. Deliberate shadowing — the app overriding one page of a library's mount —
   is declared, not discovered: `[mounts.overrides]` maps a route path to
   the winning root. One greppable table answers "which page am I actually
   getting", the question Django's loader makes people debug.
3. Static files never need precedence: they are namespaced (§6).

## 6. `static/` — namespaced assets

A package's `static/` is embedded and served at `/static/<package>/…`,
where `<package>` is the package path relative to its module (the app
may rename under `[static]`). Namespacing by construction is Django's
`app/static/app/` without the double-folder ritual. References go through a
helper (`ui.Asset("permits", "chart.js")`) so they survive moves and get
content-hashed URLs; in dev, files serve from disk, in production from the
embed, matching how the root static tree behaves today.

## 7. `styles/` — joined tailwind sources

The tailwind pipeline already writes the generated sources list for the
project; discovery extends it: each contributing package's `styles/` and
templates join as `@source` entries automatically, so a module's or a
library's utility classes appear without configuration — the automatic form
of declaring a dependency's stylesheet by hand.

## 8. Mechanics

Everything lands in the route and asset codegen, behind nothing: no markers
and no `[mounts]` table means today's behavior, byte for byte. The scan
rides the package walks the toolchain already performs (instrumentation and
tailwind discovery walk the same set). The lsp fronts the same compiler, so
mount collisions, a bad `area=`, and override mismatches surface as
diagnostics at the marker's file:line while typing.

## 9. What this is not

Migrations stay in the app's `migrations/` — schema history is app-global.
Areas (their layouts and guards) stay owned by whoever owns them today; a
mounted subtree plugs into an area, it does not define one. And nothing
about discovery changes Go's own rules: a package's components were always
importable; this RFC only lets its screens, assets and styles travel with
it.

## 10. Steps

1. **Mounts.** `_mount.vuka` (path + `area=`), the codegen scanning
   first-party marked roots, collision errors, named routes/`pageUrl`
   parity; acceptance: a subtree moved from the root tree generates an
   identical route file.
2. **Placement table.** `[mounts]` (relocate, unmount, opt in a
   dependency), `[mounts.overrides]`, the lsp diagnostics.
3. **Static.** Namespaced embed + serving + `ui.Asset`, dev/prod parity.
4. **Styles.** The `@source` join.

## 11. Risks

- **Two trees, one URL space.** Collisions are compile errors with both
  sources named; there is no silent order.
- **Mystery screens from the import graph.** Dependencies' roots are
  opt-in (§4); first-party roots are the app's own code.
- **A moved tree behaving differently.** The byte-identical acceptance test
  in §10 step 1 is the contract; any divergence is a codegen bug.
- **Marker sprawl.** One marker per page root, carrying one fact each —
  the same budget as `_layout`.
