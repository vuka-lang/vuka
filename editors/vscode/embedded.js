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
    vscode.languages.onDidChangeDiagnostics(showDiagnostics),
    vscode.workspace.onDidOpenTextDocument(schedule),
    vscode.workspace.onDidChangeTextDocument((e) => schedule(e.document)),
    vscode.workspace.onDidCloseTextDocument((d) => remove(d.uri.toString())),
    vscode.window.tabGroups.onDidChangeTabs(closeHidden),
  );
  vscode.workspace.textDocuments.forEach(schedule);
}

module.exports = { register, inHost, outsideHost };
