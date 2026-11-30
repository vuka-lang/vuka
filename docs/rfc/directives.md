# RFC: directives — `vuka:if`, and the rule that keeps the namespace honest

## 1. Problem

A single-element conditional costs a block today:

```html
if admin {
  <button onClick={Remove(row.ID)}>remove</button>
}
```

One element, three lines, one indent level. The block form is right for chains
and groups, but for the one-element case it breaks the markup out of its HTML
shape: tools that read HTML stop at the brace, copy-paste from a prototype
needs rewrapping, and a conditional attribute's worth of intent takes a
conditional block's worth of ceremony.

The obvious answer is an attribute — `<button vuka:if={admin}>` — and the
obvious danger is what attribute systems become. Every framework that opened a
directive namespace watched it grow: a conditional first, then a loop, then a
class binder, then a model binder, then inline statements, until the attributes
were a second programming language living in strings, next to the real one.
vuka's whole bet is the opposite: markup holds typed Go the compiler checks,
and there is one way to write each thing.

This RFC adds one directive and, more importantly, the rule that decides every
directive after it.

## 2. The rule: a directive is a lowering, or it is refused

A `vuka:` directive is accepted only when all of this holds:

1. **It lowers to an existing construct.** The parser rewrites it, before any
   other stage runs, into a spelling the language already has. No new tree
   node, no new frame kind, no new runtime behavior, no new diff path.
2. **The lowering is byte-identical.** The generated Go for the directive
   spelling and the block spelling is the same bytes. A golden test holds the
   pair; any divergence is a failed build of the compiler, not a subtle
   behavior difference shipped to apps.
3. **It is a function of one element.** The rewrite reads the element it is
   written on — its attribute, its children — and nothing else. A directive
   whose meaning depends on a sibling is refused (see `vuka:else`, §5).
4. **It hides nothing load-bearing.** If the construct it lowers to has a part
   the machinery depends on (a loop's key), the directive spelling may not
   make that part look optional.
5. **It duplicates nothing.** If the intent already has an attribute-position
   spelling, a directive for it is refused — one concept, one spelling.

A proposal that fails any clause is refused with an error that names the
existing spelling — the same way the expression grammar refuses with the
ladder. The namespace is a door; this rule is who gets through it.

Why byte-identity and not "equivalence": everything proven about the block
form — the client tier's branch frames, change-tracking's skipped spots, morph
behavior under live patches, form-state preservation inside arms — transfers
to the directive for free, because the backend cannot tell which was written.
And it stays transferred: the day a change makes the two paths produce
different output, the golden pair fails. The acceptance contract is the same
one the module-ui RFC uses for mounted route tables, and the same philosophy
as the client tier's coherence tests: two spellings, one artifact.

## 3. `vuka:if`

```html
<button vuka:if={admin} onClick={Remove(row.ID)}>remove</button>
```

lowers to exactly

```html
if admin {
  <button onClick={Remove(row.ID)}>remove</button>
}
```

- The value is braces holding ordinary typed Go — the same expression position
  as every other attribute, with the same type checking, completion and
  go-to-definition through the LSP's sourcemaps. There is no string form.
- The rewrite runs in the parser, first. Frames, instrumentation, the client
  program encoder, the morph and the dev verifier all see a block conditional.
- The attribute may appear once per element, on any element or component tag.
- Inside a client component it becomes a branch frame like any block `if`
  (client-components.md §10); outside one it is a server conditional like any
  block `if`. Nothing new to either runtime.

### Refusals on the element

- `vuka:if` together with a loop on the same element is an error: the nesting
  order is invisible in attribute form, and both orders are reasonable
  readings. The help text shows the two block spellings.
- `vuka:if` on a `<slot:…>` tag or a layout's mount point is an error; those
  positions are structure, not content.
- A second `vuka:` attribute that this RFC doesn't define is an error naming
  this file (the catalog is closed — §5).

### The documented rule of thumb

Attribute for one element, block for everything else. Docs and `vuka fmt`
examples use `vuka:if` where the body is a single element with no `else`, and
blocks otherwise. `vuka fmt -rewrite` may later fold the trivial block form
into the attribute form; it never unfolds, and it never touches chains.

## 4. No `vuka:else`, by design

Attribute-form `else` lives on the *next sibling*, which makes the directive a
function of two elements coupled invisibly. Both of these are legal programs:

```html
<p vuka:if={ok}>saved</p>
<p vuka:else>failed</p>
```

```html
<p vuka:if={ok}>saved</p>
<p>always shown</p>
<p vuka:else>failed</p>   &lt;!-- now pairs with nothing, or with the wrong if --&gt;
```

and the difference between them is an insertion no compiler error can fully
fence, because nothing is locally wrong. Block `if/else` cannot express the
broken state: the chain is one syntactic unit. So chains stay blocks — not as
a v1 deferral but as the line between "a directive rewrites one element" and
"directives are a second grammar with cross-element rules". `vuka:else` and
`vuka:else-if` are named here so the refusal can point at this section.

## 5. The refusal catalog

Decided now, so each future request is an application of the rule rather than
a fresh debate:

- **`vuka:else` / `vuka:else-if`** — fails clause 3 (not a function of one
  element). Chains are blocks.
- **`vuka:for`** — may pass byte-identity, but fails clause 4: the loop's
  `key` is load-bearing (keyed morphs, keyed client frames, the pending
  layer's row walks all hang off it), and an attribute spelling makes it look
  like one more optional attribute. Loops stay blocks, where the key sits in
  the one place the machinery reads it.
- **`vuka:click`** (and the event family) — fails clause 5. Event attributes
  already hold typed Go; the ergonomic gap they have is the render-time call
  trap, and the fix for that is making the existing braces event-scoped
  (bare calls to event methods lower to pushes; other render-time calls in an
  event attribute become an error), not a second spelling. That work is its
  own change, referenced from here so the refusal has somewhere to point.
- **`vuka:show`** — fails clause 1: keep-in-DOM-toggle-display is a behavior
  no existing construct has declaratively. If it deserves to exist it arrives
  as its own designed feature with its own RFC; the namespace does not get to
  smuggle semantics.
- **`vuka:model`, `vuka:text`, `vuka:class`, `vuka:init`** — fail clause 1 or
  5: forms binding, text interpolation and class switching all have spellings
  already (`bind:value`, `{expr}`, `class={ui.Class{…}}`), and each of these
  directives elsewhere grew modifiers, string mini-languages and scoping
  rules — the exact accretion this RFC exists to prevent.

## 6. Errors

- `vuka:if` with a non-bool expression, or an empty value: the expression
  errors the attribute position already gives, at the same spans.
- `vuka:if` repeated on one element; `vuka:if` plus a loop on one element;
  `vuka:if` on a structural tag: one new code (E07xx, assigned at
  implementation) whose help shows the block spelling.
- Any undefined `vuka:` attribute: the same code, help naming this RFC and the
  nearest existing spelling (did-you-mean over the refusal catalog, so
  `vuka:show` answers "toggle display from an event with ui.JS.Show, or
  render conditionally with vuka:if").

## 7. Steps

1. **The lowering.** Parser rewrite + the golden byte-identity pair + the
   element refusals. Small; no runtime work in ui or web.
2. **Tooling.** LSP spans through the rewrite (hover, completion and renames
   inside the braces land in the source attribute); `vuka explain` shows the
   block form a directive lowered to; `vuka fmt` leaves both spellings alone.
3. **Docs.** The folder-routes and live-pages guides use `vuka:if` for their
   single-element conditionals; the reference states the rule of thumb and
   links the refusal catalog.

Each step lands behind nothing: a template without `vuka:` compiles exactly as
today.

## 8. Risks

- **The namespace grows anyway.** The mitigation is this document: clause-by-
  clause refusals with a closed catalog, a did-you-mean that teaches the
  existing spelling, and the requirement that any new directive amend this RFC
  — in review, "is it a lowering?" is a yes/no question, not a taste call.
- **Two spellings of one conditional.** Real, and bounded: the byte-identity
  test makes them one construct to every stage after the parser, and the rule
  of thumb plus fmt's fold-only rewrite keep codebases converging on one form
  per shape rather than mixing freely.
- **Drift between the spellings.** Impossible while the golden pair holds;
  the pair is the contract, not the documentation.
