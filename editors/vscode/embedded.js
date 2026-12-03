// The host block of a host-language page (host.js) served by that
// language's own extension: completion, hover, definition and signature
// help asked inside the block go to a shadow file of the language's
// (.vuka/python/pages/index.vuka.html.py), whose lines are the block's, and
// its answers and diagnostics come back onto the page. The shadow is a
// real file because Pylance and Pyright serve file and untitled documents
// only; under .vuka/ (git-ignored, and a dot directory they leave out of
// the workspace's own files) it resolves imports with the workspace's
// interpreter as the page's code does.
const vscode = require('vscode');
const fs = require('fs');
const path = require('path');
const host = require('./host');
const members = require('./members');

// shadows are the open pages' shadow files, by page URI.
const shadows = new Map();
let collection;

// reading is a host page's text, block and shadow as they are now; null for
// any other document.
function reading(document) {
  if (document.languageId !== 'vuka-html' || document.uri.scheme !== 'file') return null;
  const text = document.getText();
  const block = host.hostBlock(text);
  return block && { text, block, sh: host.shadow(text, block) };
}

// inHost reports whether position is in a host page's block, its tags
// included: there the page is the host language's, not vuka's.
function inHost(document, position) {
  if (document.languageId !== 'vuka-html') return false;
  const block = host.hostBlock(document.getText());
  return Boolean(block) && document.offsetAt(position) < block.close;
}

// outsideHost is diagnostics with those in uri's host block left out.
function outsideHost(uri, diagnostics) {
  const document = vscode.workspace.textDocuments.find((d) => d.uri.toString() === uri.toString());
  if (!document || document.languageId !== 'vuka-html') return diagnostics;
  const block = host.hostBlock(document.getText());
  return block ? diagnostics.filter((d) => document.offsetAt(d.range.start) >= block.close) : diagnostics;
}

function write(file, text) {
  const parts = file.split(path.sep);
  const dotVuka = parts.slice(0, parts.lastIndexOf('.vuka') + 1).join(path.sep);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  const ignore = path.join(dotVuka, '.gitignore');
  if (!fs.existsSync(ignore)) fs.writeFileSync(ignore, '*\n');
  fs.writeFileSync(file, text);
}

function remove(key) {
  const s = shadows.get(key);
  if (!s) return;
  shadows.delete(key);
  clearTimeout(s.timer);
  fs.rmSync(s.file, { force: true });
  collection.delete(vscode.Uri.parse(key));
  indexes.delete(key);
}

// settled waits, a while at most, for the editor's copy of a shadow file
// to read text: the file was written, and the editor reloads it.
function settled(doc, text) {
  if (doc.getText() === text) return Promise.resolve(doc);
  return new Promise((resolve) => {
    const done = () => {
      sub.dispose();
      clearTimeout(timer);
      resolve(doc);
    };
    const sub = vscode.workspace.onDidChangeTextDocument((e) => {
      if (e.document === doc && doc.getText() === text) done();
    });
    const timer = setTimeout(done, 1500);
  });
}

// sync writes the page's shadow file as the page is now and returns the
// editor's copy of it with the page's reading; null for a page with no
// host block (any shadow it had is removed).
async function sync(document) {
  const key = document.uri.toString();
  const r = reading(document);
  if (!r) {
    remove(key);
    return null;
  }
  const folder = vscode.workspace.getWorkspaceFolder(document.uri);
  const file = host.shadowPath(folder && folder.uri.fsPath, document.uri.fsPath, r.block);
  let s = shadows.get(key);
  if (s && s.file !== file) {
    remove(key);
    s = undefined;
  }
  if (!s) {
    s = { file, uri: vscode.Uri.file(file), written: null, reading: r };
    shadows.set(key, s);
  }
  s.reading = r;
  if (s.written !== r.sh.text) {
    write(file, r.sh.text);
    s.written = r.sh.text;
  }
  const doc = await settled(await vscode.workspace.openTextDocument(s.uri), r.sh.text);
  // A shadow written again as it was gets no new diagnostics: map the ones it has.
  if (shadows.get(key) === s) pageDiagnostics(key, s);
  return { doc, s, r };
}

const toPos = (p) => new vscode.Position(p.line, p.character);

function pageRange(document, sh, range) {
  return document.validateRange(new vscode.Range(toPos(host.toPage(sh, range.start)), toPos(host.toPage(sh, range.end))));
}

// forward runs a provider command on the shadow at the page position's
// place there, undefined outside the block.
async function forward(document, position, run) {
  const r = reading(document);
  const at = r && host.toShadow(r.text, r.block, r.sh, position);
  if (!at) return undefined;
  const synced = await sync(document);
  if (!synced) return undefined;
  return run(synced.doc.uri, toPos(at), synced);
}

function mapEdit(document, sh, edit) {
  return new vscode.TextEdit(pageRange(document, sh, edit.range), host.toPageText(sh, edit.newText));
}

function provideCompletionItems(document, position, _token, context) {
  return forward(document, position, async (uri, pos, { r }) => {
    const list = await vscode.commands.executeCommand('vscode.executeCompletionItemProvider', uri, pos, context.triggerCharacter);
    if (!list) return undefined;
    for (const item of list.items) {
      if (item.range instanceof vscode.Range) item.range = pageRange(document, r.sh, item.range);
      else if (item.range) {
        item.range = { inserting: pageRange(document, r.sh, item.range.inserting), replacing: pageRange(document, r.sh, item.range.replacing) };
      }
      if (item.textEdit) item.textEdit = mapEdit(document, r.sh, item.textEdit);
      if (item.additionalTextEdits) item.additionalTextEdits = item.additionalTextEdits.map((e) => mapEdit(document, r.sh, e));
    }
    return new vscode.CompletionList(list.items, list.isIncomplete);
  });
}

function provideHover(document, position) {
  return forward(document, position, async (uri, pos, { r }) => {
    const hovers = await vscode.commands.executeCommand('vscode.executeHoverProvider', uri, pos);
    if (!hovers || !hovers.length) return undefined;
    const range = hovers.find((h) => h.range);
    return new vscode.Hover(hovers.flatMap((h) => h.contents), range && pageRange(document, r.sh, range.range));
  });
}

function provideDefinition(document, position) {
  return forward(document, position, async (uri, pos, { r }) => {
    const found = await vscode.commands.executeCommand('vscode.executeDefinitionProvider', uri, pos);
    if (!found) return undefined;
    const own = (u) => u.toString() === uri.toString();
    return found.map((d) => {
      if (d.targetUri) {
        const mine = own(d.targetUri);
        return {
          originSelectionRange: d.originSelectionRange && pageRange(document, r.sh, d.originSelectionRange),
          targetUri: mine ? document.uri : d.targetUri,
          targetRange: mine ? pageRange(document, r.sh, d.targetRange) : d.targetRange,
          targetSelectionRange: d.targetSelectionRange && (mine ? pageRange(document, r.sh, d.targetSelectionRange) : d.targetSelectionRange),
        };
      }
      return own(d.uri) ? new vscode.Location(document.uri, pageRange(document, r.sh, d.range)) : d;
    });
  });
}

function provideSignatureHelp(document, position, _token, context) {
  return forward(document, position, (uri, pos) =>
    vscode.commands.executeCommand('vscode.executeSignatureHelpProvider', uri, pos, context.triggerCharacter),
  );
}

// Markup on a host page: an identifier in a {…} hole or an on…={…} value
// that names a public member of the page's class (members.js) goes to its
// declaration in the block; hover and signature help come from the
// language's tooling at that declaration in the shadow; completion there
// offers the class's public fields and methods, and nothing else.

// indexes are the open host pages' member indexes, by page URI, kept for
// the version they were read from: an edit reads the block again when
// the next request asks.
const indexes = new Map();

function memberIndex(document, r) {
  const key = document.uri.toString();
  const cached = indexes.get(key);
  if (cached && cached.version === document.version) return cached.index;
  const index = members.memberIndex(r.block, r.sh);
  indexes.set(key, { version: document.version, index });
  return index;
}

// markupMember is the public member the markup identifier at position
// names, with the page's reading and the identifier's range; null
// anywhere else.
function markupMember(document, position) {
  const r = reading(document);
  const word = r && members.markupWord(r.text, document.offsetAt(position));
  if (!word || !word.name) return null;
  const index = memberIndex(document, r);
  const member = index && index.members.find((m) => m.name === word.name && members.isPublic(m));
  return member ? { r, member, word, range: new vscode.Range(document.positionAt(word.start), document.positionAt(word.end)) } : null;
}

// inMarkupSpot reports whether position is in a hole or an event value of
// a host page's markup.
function inMarkupSpot(document, position) {
  const r = reading(document);
  return Boolean(r && members.markupSpot(r.text, document.offsetAt(position)));
}

// markupCallee is the public method whose call's arguments position is in.
function markupCallee(document, position) {
  const r = reading(document);
  const call = r && members.calleeAt(r.text, document.offsetAt(position));
  if (!call) return null;
  const index = memberIndex(document, r);
  const member = index && index.members.find((m) => m.name === call.name && m.kind === 'method' && members.isPublic(m));
  return member ? { r, member, call } : null;
}

function memberRange(m) {
  return new vscode.Range(m.page.line, m.page.character, m.page.line, m.page.character + m.name.length);
}

function declaration(m) {
  return m.kind === 'method' ? `def ${m.name}${m.detail}` : `${m.name}: ${m.detail}`;
}

// memberHover is the language's hover at a member's declaration in the
// shadow, else its declaration line.
async function memberHover(document, m) {
  const synced = await sync(document);
  const hovers = synced && await vscode.commands.executeCommand('vscode.executeHoverProvider', synced.doc.uri, new vscode.Position(m.line, m.character));
  if (hovers && hovers.length) return hovers.flatMap((h) => h.contents);
  return [new vscode.MarkdownString().appendCodeblock(declaration(m), 'python')];
}

function provideMarkupDefinition(document, position) {
  const found = markupMember(document, position);
  if (!found) return undefined;
  const target = memberRange(found.member);
  return [{
    originSelectionRange: found.range,
    targetUri: document.uri,
    targetRange: document.lineAt(target.start.line).range,
    targetSelectionRange: target,
  }];
}

async function provideMarkupHover(document, position) {
  const found = markupMember(document, position);
  if (!found) return undefined;
  return new vscode.Hover(await memberHover(document, found.member), found.range);
}

async function provideMarkupSignatureHelp(document, position) {
  const found = markupCallee(document, position);
  if (!found) return undefined;
  const m = found.member;
  const info = new vscode.SignatureInformation(`${m.name}${m.detail}`);
  let at = m.name.length + 1;
  for (const p of m.params) {
    info.parameters.push(new vscode.ParameterInformation([at, at + p.length]));
    at += p.length + 2;
  }
  const docs = await memberHover(document, m);
  info.documentation = docs.find((d) => d instanceof vscode.MarkdownString) || docs[0];
  const help = new vscode.SignatureHelp();
  help.signatures = [info];
  help.activeSignature = 0;
  help.activeParameter = Math.min(found.call.active, Math.max(0, m.params.length - 1));
  return help;
}

// The workspace's context processors (members.scanProcessors), read from
// its Python modules on the first completion that asks and again as a
// module changes; the shadows under .vuka/ and installed packages left out.
const pyExclude = '{**/.vuka/**,**/node_modules/**,**/.venv/**,**/venv/**,**/site-packages/**,**/__pycache__/**,**/.git/**}';
const processorFiles = new Map();
let processorScan = null;

async function readProcessors(uri) {
  if (uri.fsPath.split(path.sep).includes('.vuka')) return;
  try {
    const list = members.scanProcessors(await fs.promises.readFile(uri.fsPath, 'utf8'));
    if (list.length) processorFiles.set(uri.fsPath, list);
    else processorFiles.delete(uri.fsPath);
  } catch {
    processorFiles.delete(uri.fsPath);
  }
}

// workspaceProcessors is the processors' variables (members.processorVars)
// less the page's fields: a field named like a variable wins the read.
async function workspaceProcessors(index) {
  if (!processorScan) {
    processorScan = vscode.workspace.findFiles('**/*.py', pyExclude, 5000).then((files) => Promise.all(files.map(readProcessors)));
  }
  await processorScan;
  const files = [...processorFiles.keys()].sort();
  const vars = members.processorVars(files.flatMap((f) => processorFiles.get(f)));
  for (const m of (index && index.members) || []) if (m.kind === 'field') delete vars[m.name];
  return vars;
}

async function provideMarkupCompletionItems(document, position) {
  const r = reading(document);
  const offset = document.offsetAt(position);
  const vars = r ? await workspaceProcessors(memberIndex(document, r)) : {};
  const bw = r && members.builtinWord(r.text, offset, vars);
  const builtins = members.builtinsOffered(bw, vars).map((b) => {
    const kind = { field: vscode.CompletionItemKind.Field, method: vscode.CompletionItemKind.Method }[b.kind] || vscode.CompletionItemKind.Variable;
    const item = new vscode.CompletionItem(b.name, kind);
    item.detail = b.detail;
    item.documentation = new vscode.MarkdownString(b.doc);
    item.range = new vscode.Range(document.positionAt(bw.start), document.positionAt(bw.end));
    if (b.snippet) item.insertText = new vscode.SnippetString(b.snippet);
    item.sortText = '2' + b.name;
    return item;
  });
  if (bw && bw.of) return builtins;
  const word = r && members.markupWord(r.text, offset);
  if (!word) return builtins.length ? builtins : undefined;
  const range = new vscode.Range(document.positionAt(word.start), document.positionAt(word.end));
  // Fields lead in a hole, methods in an event value; the built-ins follow.
  const first = word.kind === 'event' ? 'method' : 'field';
  return members.offered(memberIndex(document, r)).map((m) => {
    const item = new vscode.CompletionItem(m.name, m.kind === 'method' ? vscode.CompletionItemKind.Method : vscode.CompletionItemKind.Field);
    item.detail = declaration(m);
    item.range = range;
    item.sortText = (m.kind === first ? '0' : '1') + m.name;
    return item;
  }).concat(builtins);
}

// Formatting a host page: the block by the language's formatter, whichever
// the user installed (formatting the shadow), the markup by the Vuka
// server (next), as one set of edits. No formatter for the language, or
// one that fails, leaves the block as it is; the markup is formatted
// either way.

const toOffsets = (doc, edits) =>
  (edits || []).map((e) => ({ start: doc.offsetAt(e.range.start), end: doc.offsetAt(e.range.end), newText: e.newText }));

// blockFormatted is the block's body formatted, null when no formatter
// answers.
async function blockFormatted(document, r, options) {
  try {
    const synced = await sync(document);
    if (!synced) return null;
    const edits = await vscode.commands.executeCommand('vscode.executeFormatDocumentProvider', synced.doc.uri, options);
    if (!edits || !edits.length) return null;
    const code = host.applyEdits(synced.doc.getText(), toOffsets(synced.doc, edits));
    return host.formattedBody(r.text, r.block, r.sh, code);
  } catch (_) {
    return null;
  }
}

// formatHostPage answers whole-document formatting for a host page, given
// next, the Vuka server's; undefined for any other document, which next
// alone answers.
async function formatHostPage(document, options, next) {
  const r = reading(document);
  if (!r) return undefined;
  const [body, markup] = await Promise.all([
    blockFormatted(document, r, options),
    Promise.resolve(next()).catch(() => null),
  ]);
  if (document.getText() !== r.text) return [];
  const formatted = host.formattedPage(r.text, r.block, body, host.applyEdits(r.text, toOffsets(document, markup)));
  return host.pageEdits(r.text, r.block, formatted).map((e) =>
    new vscode.TextEdit(new vscode.Range(document.positionAt(e.start), document.positionAt(e.end)), e.newText));
}

// formatHostRange answers range formatting that starts in a host page's
// block with the language's range formatter on the shadow; undefined
// anywhere else.
async function formatHostRange(document, range, options) {
  const r = reading(document);
  const start = r && host.toShadow(r.text, r.block, r.sh, range.start);
  if (!start || !r.block.closed) return undefined;
  const endOffset = Math.min(document.offsetAt(range.end), r.block.end);
  const end = host.toShadow(r.text, r.block, r.sh, document.positionAt(endOffset)) || start;
  try {
    const synced = await sync(document);
    if (!synced) return [];
    const edits = await vscode.commands.executeCommand('vscode.executeFormatRangeProvider', synced.doc.uri, new vscode.Range(toPos(start), toPos(end)), options);
    if (!edits || document.getText() !== r.text) return [];
    return edits
      .filter((e) => e.range.start.line >= r.sh.firstLine && e.range.end.line <= r.sh.lastLine)
      .map((e) => mapEdit(document, r.sh, e));
  } catch (_) {
    return [];
  }
}

// pageDiagnostics puts a shadow file's diagnostics on its page, when the
// shadow is the page as it is now.
function pageDiagnostics(key, s) {
  const document = vscode.workspace.textDocuments.find((d) => d.uri.toString() === key);
  if (!document || s.written !== s.reading.sh.text || document.getText() !== s.reading.text) return;
  const sh = s.reading.sh;
  const own = (u) => u.toString() === s.uri.toString();
  collection.set(document.uri, vscode.languages.getDiagnostics(s.uri).map((d) => {
    const m = new vscode.Diagnostic(pageRange(document, sh, d.range), d.message, d.severity);
    m.source = d.source;
    m.code = d.code;
    m.tags = d.tags;
    m.relatedInformation = d.relatedInformation && d.relatedInformation.map((i) =>
      own(i.location.uri)
        ? new vscode.DiagnosticRelatedInformation(new vscode.Location(document.uri, pageRange(document, sh, i.location.range)), i.message)
        : i);
    return m;
  }));
}

function showDiagnostics(e) {
  const changed = new Set(e.uris.map((u) => u.toString()));
  for (const [key, s] of shadows) if (changed.has(s.uri.toString())) pageDiagnostics(key, s);
}

// schedule syncs a page's shadow shortly after it changes, so its
// diagnostics follow the page.
function schedule(document) {
  const s = shadows.get(document.uri.toString());
  if (!s && !reading(document)) return;
  if (s) clearTimeout(s.timer);
  const run = () => sync(document).catch(() => {});
  if (s) s.timer = setTimeout(run, 300);
  else run();
}

// closeHidden removes the shadows of pages no tab shows: the editor closes
// a page's document only minutes after its last tab.
function closeHidden() {
  const shown = new Set(vscode.window.tabGroups.all.flatMap((g) => g.tabs)
    .map((t) => t.input && t.input.uri && t.input.uri.toString()).filter(Boolean));
  for (const key of [...shadows.keys()]) if (!shown.has(key)) remove(key);
}

function register(context) {
  collection = vscode.languages.createDiagnosticCollection('vuka-host');
  const selector = { scheme: 'file', language: 'vuka-html' };
  context.subscriptions.push(
    { dispose: () => [...shadows.keys()].forEach(remove) },
    collection,
    vscode.languages.registerCompletionItemProvider(selector, { provideCompletionItems }, '.', '[', '"', "'"),
    vscode.languages.registerHoverProvider(selector, { provideHover }),
    vscode.languages.registerDefinitionProvider(selector, { provideDefinition }),
    vscode.languages.registerSignatureHelpProvider(selector, { provideSignatureHelp }, '(', ','),
    vscode.languages.registerCompletionItemProvider(selector, { provideCompletionItems: provideMarkupCompletionItems }, '{', '.'),
    vscode.languages.registerHoverProvider(selector, { provideHover: provideMarkupHover }),
    vscode.languages.registerDefinitionProvider(selector, { provideDefinition: provideMarkupDefinition }),
    vscode.languages.registerSignatureHelpProvider(selector, { provideSignatureHelp: provideMarkupSignatureHelp }, '(', ','),
    vscode.languages.onDidChangeDiagnostics(showDiagnostics),
    vscode.workspace.onDidOpenTextDocument(schedule),
    vscode.workspace.onDidChangeTextDocument((e) => schedule(e.document)),
    vscode.workspace.onDidCloseTextDocument((d) => remove(d.uri.toString())),
    vscode.window.tabGroups.onDidChangeTabs(closeHidden),
  );
  const py = vscode.workspace.createFileSystemWatcher('**/*.py');
  const reread = (uri) => processorScan && readProcessors(uri);
  context.subscriptions.push(py, py.onDidChange(reread), py.onDidCreate(reread), py.onDidDelete((uri) => processorFiles.delete(uri.fsPath)));
  vscode.workspace.textDocuments.forEach(schedule);
}

module.exports = { register, inHost, outsideHost, inMarkupSpot, markupMember, markupCallee, formatHostPage, formatHostRange };
