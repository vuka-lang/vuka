# RFC: module UI — pages, static files and styles owned by any package

Status: draft. Step 1 (§10) is prototyped: first-party `_mount.vuka` roots,
area composition, collisions (E0728) and bad markers (E0729). The placement
table (§4, §5.2), static (§6) and styles (§7) follow it.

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

A page root is a folder named `pages/` holding a `_mount.vuka`:

```go
//vuka:mount /admin/orders area=admin
package orders
```

- The folder is named `pages/` because the toolchain already treats a
  `pages` path element as the start of a route tree: private folders
  (`_components/` → `private_components`) and the lsp's page detection key
  on it. A `_mount.vuka` anywhere else is not looked for.
- The marker declares placement, and only placement: the subtree serves
  under the mount path, and everything inside keeps today's position
  semantics — `view/index.vuka.html` is `<mount>/view`, folder `guard.vuka`
  files protect their subtrees, `_components/` stays page-local,
  `_layout.vuka.html` nests as it does now. The marker is a file of the
  root's package (it holds its package clause and nothing else).
- `area=<name>` names the enclosing area whose layout and guard chain wrap
  the subtree — the fact that sitting under `pages/<area>/` used to state by
  position. An area is a folder at the top of the app's `pages/`: `admin`
  for `pages/admin/`, whose path the mount's must be below (`/admin/…`), or
  `shop` for the route group `pages/(shop)/`, which adds nothing to the
  path. The chain composes exactly as if the subtree sat at the area: the
  layouts and guards of `pages/` and the area folder, then the subtree's
  own by folder. Folders of `pages/` the mount path passes between the area
  and the root never wrap it; omitted, the subtree mounts at the root chain
  (`pages/`'s alone) wherever its path points. Placement is the path, the
  chain is the area.
- Named routes and `pageUrl` derive from the mount path, so a tree moved
  from `pages/admin/orders/` into a package with this marker produces a
  byte-identical generated route file — which is the acceptance test. The
  moved packages keep their names (`package orders`, not `package pages`):
  the route file qualifies guards and layouts by package name, so only the
  import paths change.
- The underscore follows `_layout` and `_components`: a file that configures
  a folder, never a page. The route walker already skips `_` entries, so the
  marker cannot become a route. A `_mount.vuka` inside the app's `pages/`,
  or inside another page root, is an error (E0729): a folder there is
  placed by its position.
- A root joins the route tree of the package main it sits below, else the
  module's `pages/` (which vuka creates for `route.go` when the app has
  none). Below the marker the tree's checks see the subtree at its place:
  a mounted folder's diagnostics name that place (`pages/admin/orders/…`)
  and point at the file on disk.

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
# "<own module>/modules/orders" = "-"               # unmount without deleting
```

Declaration belongs to the library, placement to the app — `include()` in
Django's shape. Only packages that require vuka are scanned, and only
first-party packages are scanned by default; a dependency's roots load when
the app names it under `[mounts]` or passes `mounts = "all"` — screens from
a library are a choice, never a surprise of the import graph.

## 5. Precedence: error by default, override by declaration

1. Two roots claiming one route path is a **compile error naming both
   `_mount.vuka` files** (or the root tree's folder) — E0728, one method on
   one path served from two roots, reported at one route with the other,
   and each marker, as related spans:

   ```text
   error[E0728]: GET /admin/orders is served by two page roots: pages/ (pages/admin/orders/index.vuka.html:4) and modules/orders/pages/ (mounted by modules/orders/pages/_mount.vuka:1)
   ```

   Route space is flat; nothing about it should be search order. A marker
   that places its root nowhere — no `//vuka:mount` line, `/` or a relative
   path, an option other than `area=`, an area `pages/` doesn't have, a path
   outside its area — is E0729 at the marker.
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
helper (`ui.Asset("orders", "chart.js")`) so they survive moves and get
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
rides the module walk the route scan already performs to find the package
mains beside a `pages/`: it adds one stat per `pages/` directory met, and a
marked one is skipped by that walk and read as a root. A root's folders are
read as the tree's own are, each given its place in the tree (the area's
folder and the mount path below it) and its own import path, then the
tree's folders are put back in the order one walk of `pages/` gives —
parents first, siblings by name — which is what keeps the generated files
byte-identical. The lsp fronts the same compiler, so mount collisions, a
bad `area=`, and override mismatches surface as diagnostics at the marker's
file:line while typing; renaming a mounted route from the lsp is refused
until step 2 (it means editing the marker).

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
   identical route file. Done: `TestMountedRootIdentity`
   (cmd/vuka/folderroutes_mounts_test.go) compares `pages/route.go`,
   `pages/urls/urls_gen.go`, each page package's `vuka_route_gen.go` and
   the route table before and after the move, import blocks aside.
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
