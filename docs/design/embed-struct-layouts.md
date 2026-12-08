# Struct layouts for host apps (W6 item 1)

A host app's layout today is a stateless template: it reads the state of the
page it wraps, has no events, no `Load`, no islands, and renders again with
every render of the page (host-engine.md, "Layouts"). Full vuka's layouts have
a struct (`_layout.vuka.html`), a `Load`, state, events and signals, and stay
across navigations between pages that share them (docs/web/folder-routes.md,
"Layouts That Stay"). This is the design that gives a host app the same.

## What the app writes

```go
//vuka:layout admin             // on a page, as today
type Counter struct{ vuka.Component }

// layouts/admin.vuka.html is the markup; the struct sits beside it, found as
// pages and components are (found.go), or listed: vuka.Layouts(&Admin{})
type Admin struct {
    vuka.Component
    user    *models.User          // injected, as a page's
    Menu    []Item
    sidebar bool                  // its own state
}

func (a *Admin) Mount(ctx context.Context) error { a.Menu = load(ctx); return nil }
func (a *Admin) Toggle(ctx context.Context) error { a.sidebar = !a.sidebar; return nil }
```

```html
<!-- layouts/admin.vuka.html -->
<nav class={sidebar ? "open" : ""}><button onClick={Toggle()}>menu</button>
  for _, m := range Menu { <a href={m.Href}>{m.Label}</a> }</nav>
<main>{children}</main>
```

`vuka.Layouts("admin")` and `//vuka:layout admin` name the layout as before; a
layout with no struct stays the stateless layout it is. A layout's fields and
methods follow a live component's rules (embedding.md, "Live components"):
exported fields are props, unexported are its own state, `Mount`/`Update`/
`Info` and event methods are its calls. `Load` is `Mount` (full vuka's `Load`
runs once per instance, not per page). It reads the page through
`ui.PageTitle(ctx)` and `ui.PageCrumbs(ctx)` (item 3), never the page's fields:
a stateful layout owns its state, so the stateless layout's "reads the page's
fields" rule applies to stateless layouts only.

## Manifest

```json
"layouts": [{"name": "admin", "ir": <tree with one slot>, "component": "layouts.Admin"}]
"components": [{"name": "layouts.Admin", "layout": true, "state": {...}, "events": [...], "ir": ...}]
```

- A layout with `component` is live: its IR is its component's, rendered
  against the component's instance state, not the page's. The checker applies
  the live component's rules (no URL fields, no broadcast key, no routed-only
  features) plus: exactly one slot, as for any layout.
- Events and island placements are allowed in it (E0317 no longer applies to a
  layout with a component); a signal field is the browser's, as W1 defines.
- Props: none. A layout is placed by the engine, not by a tag, so it takes the
  injected services and URL-independent state only. `ui.PageParam` and the
  request's parameters come through `ctx`, as a layout's `Load` reads them in
  full vuka.

## Engine

1. **Instances.** A live join creates one instance per live layout of the
   route's chain, keyed by the layout's name (the place) and held by the
   connection. Instance ids are the embedded components' (`c<n>`), so events
   (`c3:Toggle`) reach the layout the way a placed component's do, and the
   page's re-render does not re-run the layout's Mount.
2. **Rendering.** The page instance renders the chain as nested trees today; a
   live layout renders from its own instance. A patch carries the layout's
   changed dynamics when its state changed and the page's when the page's did;
   statics fingerprinted once per connection as now.
3. **Navigation.** A navigation to a route whose chain shares a prefix with
   the current one keeps the shared layouts' instances (their state, their
   islands, their focus) and replaces only the page below the first layout that
   differs. A layout leaving the chain unmounts; one entering mounts. A
   navigation between routes with no shared live layout is a fresh mount of the
   chain, as for pages. A layout's `Mount` does not run again on a kept layout,
   so a check of who may see a folder belongs in a guard, never in a layout's
   `Mount` alone (guards run on every navigation, before anything renders).
4. **Resume and reconnect.** Layout instances ride the page's parked state
   (the resume grace), under the same identity check.
5. **Broadcast renders.** A page's shared broadcast render (W5) skips the
   layouts' dynamics: a layout instance is per connection.

## The embed side

- `vuka.Layouts(&Admin{})`/`vuka.Components`-style registration, and a found
  struct beside `layouts/admin.vuka.html` (the generator's pairing, role
  "layout"; `RegisterLayout(root, file, proto)`).
- A layout struct is a live component schema (`liveReason`), registered as
  `layouts.Admin` and named in the manifest's layout entry.
- Events reach it through the bridge as a placed component's do (the schema is
  already per name).

## Order and dependencies

1. ui `live/host`: the manifest's layout `component`, its check, the layout
   instance in the page handle (`layouts []*Layout` becomes definitions plus
   instances), event routing by instance id. Needs **live components' `{children}`**
   (W2): the layout's slot is the content between the instance's tags, and
   today a live call "takes no content" (embedded.go, `checkLiveCall`).
2. web `internal/hostengine`: instance lifetime across a navigation (the
   shared-prefix rule), resume, the engine's navigation reply carrying the
   layouts' ids that stay.
3. vuka: manifest emission, `RegisterLayout`, the generator's layout role,
   `vuka:check` errors (E0715: a layout struct with no markup).
4. Signals in a layout (sidebar open as browser state) wait for **W1's
   "browser state landed"**; the server-state part (Mount, events, state) does
   not.

Each step is its own PR (ui, then web, then vuka at the merged commits), each
with tests against full vuka's behaviour: a layout's `Mount` runs once across
five navigations, an event on a kept layout patches only the layout, a
`PageTitle` follows the page, the instance dies when the chain leaves it.

## Parity bar

Same as W5's: within ±10% of full vuka on the `embed/parity_bench_test.go`
cases, and the same additions: a kept layout's render cost on a page patch is
one slot patch (no layout re-render when only the page changed).

## Known gaps this design leaves

- A layout's `Mount` reading the page's URL parameters: as in full vuka it
  sees the first page's; later navigations don't re-run it.
- Layouts in a domain tree (`TreeLayouts`) take the same structs; their names
  are tree-qualified (`users/admin`) as stateless layouts' are.
