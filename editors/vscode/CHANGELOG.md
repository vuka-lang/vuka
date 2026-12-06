# Changelog

## 0.14.1

- The gopls link behind **Vuka: Serve Go Files Too** (and the one templ uses) names the Go-built `vuka` binary, never a script that runs it. With the vuka Python package's `vuka` command first on PATH, the link named that script, and the Go extension's gopls printed vuka's usage and exited with code 2: a script's interpreter, not vuka, sees the name `gopls`. The extension now takes the first `vuka` on PATH that is a Mach-O, ELF or PE binary, then `$GOBIN`, `$GOPATH/bin` and `~/go/bin`, and with only the Python package's command, the binary its install bundles. A link made earlier that names a script or a missing file is made again when the extension starts, with a prompt to reload the window.
- Python pages: completion in the markup offers the app's context processors beside `ctx` — each `@vuka.context_processor` in the workspace's Python modules, by its variable's name (the function's, or the decorator's `"name"`) — and after a processor's name its fields, when its return type is a dataclass or a `TypedDict` the module declares. A page's field named like a processor wins the read and the processor isn't offered. The modules are read on the first completion and again as they change.
- Python pages: completion in the markup offers `ctx`, the signed-in visitor the engine gives every host page, beside the class's members, and after `ctx.` its members, `user` (the user's record, or null) and `can("…")` (whether the user has a perm), each with its documentation — in `{…}` holes, `on…={…}` values and `if`/`for` heads.
- Python pages are formatted whole: **Format Document** and format on save format the `<script lang="python">` block with the Python formatter installed in VS Code (the Black, Ruff or autopep8 extension, whichever answers for Python files), through the block's file under `.vuka/python/`, and the markup after it with `vuka fmt` as before, in one set of edits. The block keeps its indentation, its code starts on the line after the opening tag and `</script>` stays on its own line. With no Python formatter installed the block stays as written and the markup is still formatted. **Format Selection** inside the block goes to the Python formatter's range formatting when it has one. Other pages are formatted as before.

## 0.14.0

- Python pages: the markup names the class's members. In a `{…}` hole or an `on…={…}` value, `{count}` or `add` in `onClick={add(1)}` goes to the field or method in the `<script lang="python">` block, hovers with the Python extension's answer at its declaration (its declaration line when there is none), and shows a method's signature, with the active argument, inside its call. Completion there offers the class's fields and public methods (fields first in a hole, methods first in an event value), not the lifecycle methods (`mount`, `key`, `subscribe`, `update`, `info`, `unmount`) or names starting with `_`. Text, tag and attribute names, quoted values, comments and statement lines are untouched, as are pages without a host block. The members are read from the block again after each edit.

## 0.13.0

- Python pages: a `.vuka.html` whose first element is `<script lang="python">` highlights the block with VS Code's Python grammar (comments, brackets and indentation are Python's there) and the markup after it as usual. Completion, hover, signature help, go to definition and diagnostics inside the block come from the Python extension (Pylance or Pyright) with the workspace's interpreter: the extension keeps the block's code, on the page's lines and dedented as the SDK compiles it, in a git-ignored file under `.vuka/python/`, passes requests there and maps the answers, edits (an added import lands in the block) and diagnostics back onto the page. Positions outside the block are served as before; inside it the Vuka server, Emmet and tag closing stay out.
- Emmet abbreviations expand in `.vuka.html` markup only, through the extension's own completion provider (`@vscode/emmet-helper`, as VS Code's Emmet uses): in a text node, after indentation, inside elements and after a tag or `{…}` hole on the line, in both the Go-header and `<script lang="go">` forms. Nothing is offered in the Go header, a hole, a tag's attributes, a comment, a `<script>`/`<style>` body or a statement line, and a component name such as `ui.DataTable` isn't read as a tag and a class. The `emmet.includeLanguages` default is gone: built-in Emmet read the Go header as HTML too. The `emmet.*` settings apply.

## 0.12.0

- A call in `.vuka.html` markup that gets the render's `ctx` without writing it shows an inlay hint, `ctx`, where it goes, and its hover says the page supplies it. `vuka.inlayHints.implicitContext` turns the hint off. Needs the Vuka v2.10.0 language server.
- Starting is quicker and never holds up the editor: the extension finds `vuka` with one login shell and reads `vuka version` once, in the background, where it ran the shell two or three times and `vuka version` twice, once while the editor waited. Both are kept until `vuka.path` changes or **Vuka: Restart Language Server** runs.

## 0.11.0

- Organize a `.vuka` or `.vuka.html` file's imports when it is saved, before it is formatted: the imports nothing in the file uses go, a package the file uses without an import comes in when only one package can be meant, and the imports are grouped as goimports groups them (`editor.codeActionsOnSave` with `source.organizeImports`, contributed for both languages). `vuka.organizeImportsOnSave` turns it off; **Organize Imports** (Shift+Alt+O) works either way. A save waits at most 1.5 seconds for it, then saves without it. Needs the Vuka v2.9.0 language server.

## 0.10.0

- `.vuka.html` files show an HTML icon in the explorer and on tabs; `.vuka` files keep the Vuka icon.
- TypeScript in `<script lang="ts">` blocks works out of the box: the extension bundles `typescript-language-server`, runs it with VS Code's own Node and gives it the TypeScript that ships with VS Code (the module's own `typescript` wins when it has one). Completion, hover, signature help, go to definition and errors in a shape's script need nothing installed, on macOS, Linux and Windows. `vuka.typescript.server` names another server. Needs the Vuka v2.6.0 language server for its flags; an older one gets the server through `VUKA_TSLS`.
- Snippets for a shape's script: **Page script** and **Component script** (`component<T>` with `update` and `destroy`) and **Event listener with cleanup**. With the Vuka v2.6.0 language server, inside a script `listen` completes the same listener, and an import's specifier completes `vuka:component` and the packages the module's `package.json` depends on.

## 0.9.2

- Find the `vuka` binary without building a shell command from the `vuka.path` setting: a workspace setting could run shell code when the extension started.
- `vuka.path` and `vuka.goplsPath` can be set only in user or remote settings when a workspace isn't trusted (restricted in untrusted workspaces).

## 0.9.1

- Declare the `vukaContextVar` semantic token type, a context processor's variable read by name (`user`, `request`), and the TextMate scopes it falls back to (Vuka v2.4.0).

## 0.8.0

- Highlight the `<script lang="go">` shape form (Vuka v2.3.0): the script's content as Go, its end the `</script>` outside a Go string or comment, the markup after it; the shape snippets write that form, and closing-tag completion starts after the script. With a Vuka v2.3.0 language server the script folds as one, the whole file formats (`vuka fmt`), and a shape in the Go-header form offers **Write the Go in &lt;script lang="go"&gt;**.
- Make Tailwind CSS IntelliSense work in shapes: `.vuka.html` and `.vuka` read as HTML, and classes found in `class="…"`, the strings of `class={…}` (concatenations too) and Go helpers named `…Class`/`…Classes`, their calls and bodies.
- Turn Emmet on in `.vuka.html` files (`emmet.includeLanguages`); `.vuka` files stay without it.
- With a Vuka v2.3.0 language server: the shape's struct holds its markup in the outline, so sticky scroll keeps it pinned over the markup; the Go header folds as one; Format Selection formats only the selected lines; ARIA attributes, roles and their values, per-element event handlers, `ref` and `ui.Ref("…")` names complete; a loop's first element completes with its `key`.
- Cover the configuration defaults, the class regexes and the header's Go scopes in tests.
- Declare the Vuka semantic token types of `.vuka.html` markup (`vukaProp`, `vukaState`, `vukaBrowserState`, `vukaEvent`, `vukaComponent`, `vukaLocal`) and the TextMate scopes they fall back to, so themes colour props, server state, browser state, events, components and template locals apart.
- Run **Vuka: Show Routes** from a page's code lens: the route's entry and the module's `vuka routes` table in the Vuka Routes output.
- With a Vuka v2.3.0 language server: **Extract component…** on a selection of a shape's markup asks the new component's name (`vuka.extractComponent`, kept out of the command palette); moving a shape's methods to its `.vuka` file and the quick fixes are the server's code actions.
- With a Vuka v2.3.0 language server: hover on holes and `on…` attributes, component attributes with required ones marked, code lenses above pages, `urls` chains and `href`s as links, and page renames under `pages/` updating `urls` chains (`workspace/willRenameFiles`).

## 0.7.0

- Require a Vuka v2.0.0 language server and offer `go install github.com/vuka-lang/vuka/cmd/vuka/v2@latest` when an older one is found.

- Highlight Vuka 2.0 `.vuka.html` shapes: Go headers, decorator hooks and field attributes, followed by markup with Go statements and browser-state assignments.
- Keep method bodies, channel receives, comments and raw strings in the Go header until the top-level markup boundary.
- Offer live/static shape, folder layout, island page and Mount hook snippets in Vuka HTML; API method-function snippets remain in Vuka logic files.
- Complete closing tags only in `.vuka.html` markup and stop advertising retired JSX and page decorators.
- Cover bracket route filenames, Go/markup boundaries, embedded TypeScript/CSS and the new snippets in regression tests.

## 0.6.0

- Show the language server version and path in `.vuka.html` as well as `.vuka` files.
- Warn when the server predates Vuka v1.4.0 and cannot resolve implicit template `ctx`.
- Offer a copyable server update command and explain how to restart the server.

## 0.5.0

- Go, Vuka and template language support through the Vuka language server.
