const vscode = require('vscode');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFile } = require('child_process');
const { LanguageClient, RevealOutputChannelOn } = require('vscode-languageclient/node');
const { markupBefore, tagToClose, closingFor } = require('./shape');
const toolchain = require('./toolchain');
const typescript = require('./typescript');
const { formatRoute, moduleRoot } = require('./routes');
const { extractCommand, nameProblem, extractArguments } = require('./refactor');
const { organizeMiddleware } = require('./organize');
const { createResolver, isNative, readBytes } = require('./resolve');
const { emmetCompletions, triggerCharacters: emmetTriggers } = require('./emmet');
const embedded = require('./embedded');

let client;
let versionItem;
const warnedServers = new Set();

const tools = createResolver();

// vukaPath is the vuka binary, as an absolute path when it can be found:
// VS Code started from the Dock has a short PATH, without ~/go/bin.
function vukaPath() {
  return tools.command(vscode.workspace.getConfiguration('vuka').get('path'), 'vuka');
}

let extensionPath;

// typescriptLauncher is the TypeScript server for script blocks: the
// bundled one with VS Code's Node and TypeScript, or vuka.typescript.server.
function typescriptLauncher(config) {
  const builtin = vscode.extensions.getExtension('vscode.typescript-language-features');
  return typescript.launcher({
    setting: config.get('typescript.server'),
    extensionPath,
    execPath: process.execPath,
    appRoot: vscode.env.appRoot,
    builtinExtensionPath: builtin && builtin.extensionPath,
  });
}

async function start() {
  const config = vscode.workspace.getConfiguration('vuka');
  const args = ['lsp'];
  const gopls = config.get('goplsPath');
  if (gopls) {
    args.push('-gopls', gopls);
  }
  if (!config.get('sharedGopls')) {
    args.push('-shared=false');
  }
  const command = await vukaPath();
  const ts = typescriptLauncher(config);
  if (ts && toolchain.supportsTSFlags(await tools.version(command))) {
    args.push(...typescript.lspArgs(ts));
  }
  client = new LanguageClient(
    'vuka',
    'Vuka',
    { command, args, options: { env: { ...process.env, ...typescript.lspEnv(ts) } } },
    {
      documentSelector: [{ scheme: 'file', language: 'vuka' }, { scheme: 'file', language: 'vuka-html' }],
      initializationOptions: { vuka: { implicitContextHints: config.get('inlayHints.implicitContext', true) } },
      // Like the Go extension: the log is there when wanted, never in the way.
      revealOutputChannelOn: RevealOutputChannelOn.Never,
      synchronize: {
        fileEvents: vscode.workspace.createFileSystemWatcher('**/*.{vuka,vuka.html,go,mod}'),
      },
      // A host page's <script lang="python"> is its language's, and so are
      // the members its markup names (embedded.js).
      middleware: {
        provideCompletionItem: (document, position, context, token, next) =>
          typedCloser(document, position) || embedded.inHost(document, position) || embedded.inMarkupSpot(document, position)
            ? [] : next(document, position, context, token),
        provideHover: (document, position, token, next) =>
          embedded.inHost(document, position) || embedded.markupMember(document, position) ? null : next(document, position, token),
        provideDefinition: (document, position, token, next) =>
          embedded.inHost(document, position) || embedded.markupMember(document, position) ? null : next(document, position, token),
        provideSignatureHelp: (document, position, context, token, next) =>
          embedded.inHost(document, position) || embedded.markupCallee(document, position) ? null : next(document, position, context, token),
        handleDiagnostics: (uri, diagnostics, next) => next(uri, embedded.outsideHost(uri, diagnostics)),
        // A host page's block is formatted by its language's formatter, the
        // markup by the server, in one set of edits.
        provideDocumentFormattingEdits: async (document, options, token, next) =>
          (await embedded.formatHostPage(document, options, () => next(document, options, token))) ?? next(document, options, token),
        provideDocumentRangeFormattingEdits: async (document, range, options, token, next) =>
          (await embedded.formatHostRange(document, range, options)) ?? next(document, range, options, token),
        provideCodeActions: organizeMiddleware(() =>
          vscode.workspace.getConfiguration('vuka').get('organizeImportsOnSave', true),
        ),
      },
    },
  );
  return client.start().catch((err) => {
    vscode.window.showErrorMessage(
      `Vuka: couldn't start "${command} lsp" (${err.message}). ` +
        'Install it with: go install github.com/vuka-lang/vuka/cmd/vuka/v2@latest',
    );
  });
}

// goplsLink is a link named gopls to vuka, which run under that name is a
// drop-in gopls that also knows .vuka files. Windows gets a hard link (or a
// copy) named gopls.exe, refreshed while no gopls runs from it. The link
// names the vuka binary itself, never a script that runs it (the vuka
// Python package's command): a script's interpreter, not vuka, would see
// the name gopls.
async function goplsLink(context) {
  const dir = binDir(context);
  const target = await tools.native(vscode.workspace.getConfiguration('vuka').get('path'), 'vuka');
  if (!target) {
    return undefined;
  }
  fs.mkdirSync(dir, { recursive: true });
  if (process.platform === 'win32') {
    const exe = path.join(dir, 'gopls.exe');
    try {
      fs.rmSync(exe, { force: true });
      try {
        fs.linkSync(target, exe);
      } catch (_) {
        fs.copyFileSync(target, exe);
      }
    } catch (_) {}
    return fs.existsSync(exe) ? exe : undefined;
  }
  const link = path.join(dir, 'gopls');
  try {
    if (fs.readlinkSync(link) === target) {
      return link;
    }
    fs.unlinkSync(link);
  } catch (_) {}
  fs.symlinkSync(target, link);
  return link;
}

// repairGoplsLink makes the gopls link again when it names a script or a
// file that is gone, as links made before the extension told scripts from
// binaries could.
async function repairGoplsLink(context) {
  const file = path.join(binDir(context), process.platform === 'win32' ? 'gopls.exe' : 'gopls');
  try {
    fs.lstatSync(file);
  } catch (_) {
    return; // never made: nothing to repair
  }
  if (isNative(readBytes(file)) || !(await goplsLink(context))) {
    return;
  }
  const reload = await vscode.window.showInformationMessage(
    'Vuka remade its gopls link, which named a script instead of the vuka binary. Reload the window for Go files to use it.',
    'Reload',
  );
  if (reload === 'Reload') {
    await vscode.commands.executeCommand('workbench.action.reloadWindow');
  }
}

async function enableGoDropIn(context, ask) {
  if (process.platform === 'win32' || !vscode.extensions.getExtension('golang.go')) {
    return;
  }
  const link = await goplsLink(context);
  if (!link) {
    return;
  }
  const goConfig = vscode.workspace.getConfiguration('go');
  const tools = goConfig.get('alternateTools') || {};
  if (tools.gopls === link) {
    return;
  }
  if (tools.gopls && ask) {
    return; // the user chose another gopls; leave it
  }
  if (ask) {
    if (context.globalState.get('vuka.goDropInDeclined')) {
      return;
    }
    const choice = await vscode.window.showInformationMessage(
      'Vuka can serve your Go files too: the Go extension then sees code from .vuka files, and one shared gopls does the work.',
      'Enable',
      'Not now',
      "Don't ask again",
    );
    if (choice === "Don't ask again") {
      await context.globalState.update('vuka.goDropInDeclined', true);
    }
    if (choice !== 'Enable') {
      return;
    }
  }
  await goConfig.update('alternateTools', { ...tools, gopls: link }, vscode.ConfigurationTarget.Global);
  const reload = await vscode.window.showInformationMessage('Vuka now serves Go files. Reload the window to switch.', 'Reload');
  if (reload === 'Reload') {
    await vscode.commands.executeCommand('workbench.action.reloadWindow');
  }
}

async function disableGoDropIn(context) {
  const goConfig = vscode.workspace.getConfiguration('go');
  const tools = { ...(goConfig.get('alternateTools') || {}) };
  if (tools.gopls && tools.gopls.startsWith(context.globalStorageUri.fsPath)) {
    delete tools.gopls;
    await goConfig.update('alternateTools', tools, vscode.ConfigurationTarget.Global);
    vscode.window.showInformationMessage('Go files are served by plain gopls again after a reload.');
  }
}

function binDir(context) {
  return path.join(context.globalStorageUri.fsPath, 'bin');
}

// templWrapper is the templ the templ extension runs, once Vuka serves .templ
// files' Go: a script beside the gopls link that puts the link first on PATH
// and runs the real templ, whose language server then uses Vuka as its gopls.
function templWrapper(context) {
  return path.join(binDir(context), process.platform === 'win32' ? 'templ.cmd' : 'templ');
}

function writeTemplWrapper(context, templ) {
  const file = templWrapper(context);
  const dir = path.dirname(file);
  if (process.platform === 'win32') {
    fs.writeFileSync(file, `@echo off\r\nset "PATH=${dir};%PATH%"\r\n"${templ}" %*\r\n`);
  } else {
    const q = (s) => `'${s.replace(/'/g, `'\\''`)}'`;
    fs.writeFileSync(file, `#!/bin/sh\nPATH=${q(dir)}:"$PATH"\nexport PATH\nexec ${q(templ)} "$@"\n`, { mode: 0o755 });
    fs.chmodSync(file, 0o755);
  }
  return file;
}

async function hasFiles(glob) {
  return (await vscode.workspace.findFiles(glob, '**/node_modules/**', 1)).length > 0;
}

async function restartTempl(message) {
  const choice = await vscode.window.showInformationMessage(message, 'Restart templ language server');
  if (choice) {
    const commands = await vscode.commands.getCommands(true);
    await vscode.commands.executeCommand(commands.includes('templ.restartServer') ? 'templ.restartServer' : 'workbench.action.reloadWindow');
  }
}

async function enableTemplDropIn(context, ask) {
  if (!vscode.extensions.getExtension('a-h.templ')) {
    if (!ask) {
      vscode.window.showInformationMessage('Install the templ extension (a-h.templ) first.');
    }
    return;
  }
  if (ask && (context.globalState.get('vuka.templDropInDeclined') || !(await hasFiles('**/*.templ')) || !(await hasFiles('**/*.vuka')))) {
    return;
  }
  const templConfig = vscode.workspace.getConfiguration('templ');
  const current = templConfig.get('executablePath');
  const wrapper = templWrapper(context);
  if (current && current !== wrapper) {
    if (!ask) {
      vscode.window.showInformationMessage(
        `templ.executablePath is set to ${current}; Vuka leaves it alone. Run templ with ${binDir(context)} first on PATH for its gopls to be Vuka.`,
      );
    }
    return;
  }
  const templ = await tools.findTool('templ');
  const link = await goplsLink(context);
  if (!templ || !link) {
    if (!ask) {
      vscode.window.showErrorMessage(templ ? 'Vuka: vuka not found (vuka.path).' : 'Vuka: templ not found; install it with: go install github.com/a-h/templ/cmd/templ@latest');
    }
    return;
  }
  if (current === wrapper && ask) {
    writeTemplWrapper(context, templ); // kept pointing at templ as it is now
    return;
  }
  if (ask) {
    const choice = await vscode.window.showInformationMessage(
      'templ files can see your Vuka code: let templ use Vuka as its gopls?',
      'Enable',
      'Not now',
      "Don't ask again",
    );
    if (choice === "Don't ask again") {
      await context.globalState.update('vuka.templDropInDeclined', true);
    }
    if (choice !== 'Enable') {
      return;
    }
  }
  await templConfig.update('executablePath', writeTemplWrapper(context, templ), vscode.ConfigurationTarget.Global);
  await restartTempl('templ now uses Vuka as its gopls: .templ files see code from .vuka files.');
}

async function disableTemplDropIn(context) {
  const templConfig = vscode.workspace.getConfiguration('templ');
  const wrapper = templWrapper(context);
  if (templConfig.get('executablePath') !== wrapper) {
    return;
  }
  await templConfig.update('executablePath', undefined, vscode.ConfigurationTarget.Global);
  fs.rmSync(wrapper, { force: true });
  await restartTempl('templ uses plain gopls again.');
}

// showVersion puts `vuka version` in the language status of .vuka files;
// clicking it restarts the server.
function showVersion() {
  if (!versionItem) {
    versionItem = vscode.languages.createLanguageStatusItem('vuka.version', [{ language: 'vuka' }, { language: 'vuka-html' }]);
    versionItem.name = 'Vuka';
    versionItem.command = { title: 'Restart', command: 'vuka.restartServer' };
  }
  versionItem.text = 'vuka';
  versionItem.detail = '';
  return vukaPath().then(async (command) => {
    const stdout = await tools.version(command);
    if (!stdout) {
      versionItem.text = 'vuka not found';
      versionItem.detail = `${command}: install with go install github.com/vuka-lang/vuka/cmd/vuka/v2@latest`;
      versionItem.severity = vscode.LanguageStatusSeverity.Error;
      return;
    }
    versionItem.text = stdout.trim();
    const supported = toolchain.supportsShapes(stdout);
    versionItem.detail = supported === false
      ? `${command}: Vuka 2.0 files require the language server ${toolchain.minimumServerVersion} or newer. ${toolchain.updateCommand}`
      : command;
    versionItem.severity = supported === false ? vscode.LanguageStatusSeverity.Warning : vscode.LanguageStatusSeverity.Information;
    if (supported === false) {
      const key = `${command}:${toolchain.serverVersion(stdout).text}`;
      if (!warnedServers.has(key)) {
        warnedServers.add(key);
        vscode.window.showWarningMessage(
          `Vuka's language server is ${toolchain.serverVersion(stdout).text}. .vuka.html shapes and pages/ routes require ${toolchain.minimumServerVersion} or newer. Update the server, then run Vuka: Restart Language Server.`,
          'Copy Update Command',
        ).then((choice) => {
          if (choice === 'Copy Update Command') vscode.env.clipboard.writeText(toolchain.updateCommand);
        });
      }
    }
  });
}

// textBefore is the document's text up to pos.
function textBefore(document, pos) {
  return document.getText(new vscode.Range(new vscode.Position(0, 0), pos));
}

// closeTag finishes shape markup tags as they are typed: an opening tag's > adds its
// closing tag after the cursor, and </ the name of the element it closes.
function closeTag(e) {
  const editor = vscode.window.activeTextEditor;
  if (e.document.languageId !== 'vuka-html' || !editor || editor.document !== e.document || e.reason || e.contentChanges.length !== 1) {
    return;
  }
  const change = e.contentChanges[0];
  if ((change.text !== '>' && change.text !== '/') || !vscode.workspace.getConfiguration('vuka', e.document).get('autoCloseTags')) {
    return;
  }
  const end = change.range.start.translate(0, 1);
  const before = markupBefore(e.document, textBefore(e.document, end));
  if (before === null) return;
  const after = e.document.lineAt(end.line).text.slice(end.character);
  let text;
  if (change.text === '/') {
    text = closingFor(before, after);
  } else {
    const name = tagToClose(before);
    text = name !== null && !after.trimStart().startsWith(`</${name}>`) ? `$0</${name}>` : null;
  }
  if (text) {
    editor.insertSnippet(new vscode.SnippetString(text), end, { undoStopBefore: false, undoStopAfter: false });
  }
}

// typedCloser reports whether a completion is asked right after a </ the
// extension completes itself, where the server's closing-tag item would
// only repeat it.
function typedCloser(document, position) {
  if (document.languageId !== 'vuka-html' || !vscode.workspace.getConfiguration('vuka', document).get('autoCloseTags')) {
    return false;
  }
  const after = document.lineAt(position.line).text.slice(position.character);
  const before = markupBefore(document, textBefore(document, position));
  return before !== null && closingFor(before, after) !== null;
}

// provideEmmet offers the Emmet abbreviation before the cursor in shape
// markup, as built-in Emmet does in HTML, with its emmet.* settings. A user
// who maps vuka-html in emmet.includeLanguages has built-in Emmet instead.
function provideEmmet(document, position) {
  const emmet = vscode.workspace.getConfiguration('emmet', document);
  if ((emmet.get('includeLanguages') || {})['vuka-html'] || embedded.inHost(document, position)) {
    return undefined;
  }
  const config = {
    showExpandedAbbreviation: emmet.get('showExpandedAbbreviation'),
    showAbbreviationSuggestions: emmet.get('showAbbreviationSuggestions'),
    syntaxProfiles: emmet.get('syntaxProfiles'),
    variables: emmet.get('variables'),
    preferences: emmet.get('preferences'),
    excludeLanguages: emmet.get('excludeLanguages'),
    showSuggestionsAsSnippets: emmet.get('showSuggestionsAsSnippets'),
  };
  const list = emmetCompletions(document.languageId, document.getText(), document.offsetAt(position), config);
  if (!list) {
    return undefined;
  }
  const items = list.items.map((item) => {
    const c = new vscode.CompletionItem(item.label);
    const r = item.textEdit.range;
    c.range = new vscode.Range(r.start.line, r.start.character, r.end.line, r.end.character);
    c.insertText = new vscode.SnippetString(item.textEdit.newText);
    c.documentation = item.documentation;
    c.detail = item.detail;
    c.filterText = item.filterText;
    c.sortText = item.sortText;
    if (config.showSuggestionsAsSnippets) {
      c.kind = vscode.CompletionItemKind.Snippet;
    }
    return c;
  });
  return new vscode.CompletionList(items, true);
}

let routesChannel;

// showRoute shows a code lens's routes, then the module's whole table from
// vuka routes, in the Vuka Routes output.
function showRoute(...entries) {
  routesChannel = routesChannel || vscode.window.createOutputChannel('Vuka Routes');
  routesChannel.clear();
  for (const e of entries) {
    routesChannel.appendLine(formatRoute(e));
    routesChannel.appendLine('');
  }
  const editor = vscode.window.activeTextEditor;
  const folder = vscode.workspace.workspaceFolders && vscode.workspace.workspaceFolders[0];
  const from = editor ? path.dirname(editor.document.uri.fsPath) : folder && folder.uri.fsPath;
  const root = from && moduleRoot(from, fs.existsSync);
  routesChannel.show(true);
  if (!root) {
    return;
  }
  vukaPath().then((command) =>
    execFile(command, ['routes'], { cwd: root }, (err, stdout, stderr) => {
      routesChannel.appendLine(`vuka routes (${root})`);
      routesChannel.appendLine(stdout || '');
      if (stderr) routesChannel.appendLine(stderr);
      if (err && !stdout) routesChannel.appendLine(err.message);
    }),
  );
}

// extractComponent runs the language server's Extract component… code
// action: it asks the new component's name, then the server extracts it
// and has the editor apply the edit.
async function extractComponent(arg) {
  if (!client || !arg) {
    return;
  }
  const name = await vscode.window.showInputBox({
    title: 'Extract component',
    prompt: "The new component's name",
    value: 'Part',
    validateInput: nameProblem,
  });
  if (!name) {
    return;
  }
  try {
    await client.sendRequest('workspace/executeCommand', { command: extractCommand, arguments: extractArguments(arg, name) });
  } catch (err) {
    vscode.window.showErrorMessage(`Vuka: ${err.message}`);
  }
}

function activate(context) {
  extensionPath = context.extensionPath;
  context.subscriptions.push(
    vscode.commands.registerCommand('vuka.restartServer', async () => {
      if (client) {
        // A client whose server failed to start can't be stopped cleanly.
        await client.stop().catch(() => {});
        client = undefined;
      }
      tools.reset(); // vuka may have been installed or updated
      showVersion();
      await start();
    }),
    vscode.workspace.onDidChangeTextDocument(closeTag),
    vscode.languages.registerCompletionItemProvider({ language: 'vuka-html' }, { provideCompletionItems: provideEmmet }, ...emmetTriggers),
    vscode.commands.registerCommand('vuka.serveGoFiles', () => enableGoDropIn(context, false)),
    vscode.commands.registerCommand('vuka.stopServingGoFiles', () => disableGoDropIn(context)),
    vscode.commands.registerCommand('vuka.serveTemplFiles', () => enableTemplDropIn(context, false)),
    vscode.commands.registerCommand('vuka.stopServingTemplFiles', () => disableTemplDropIn(context)),
    vscode.commands.registerCommand('vuka.showRoute', showRoute),
    vscode.commands.registerCommand(extractCommand, extractComponent),
  );
  embedded.register(context);
  const config = vscode.workspace.getConfiguration('vuka');
  repairGoplsLink(context).catch(() => {});
  if (config.get('offerGoDropIn')) {
    enableGoDropIn(context, true).catch(() => {});
  }
  if (config.get('offerTemplDropIn')) {
    enableTemplDropIn(context, true).catch(() => {});
  }
  context.subscriptions.push(
    vscode.workspace.onDidChangeConfiguration((e) => {
      if (e.affectsConfiguration('vuka.path')) {
        tools.reset();
      }
    }),
  );
  showVersion();
  context.subscriptions.push(versionItem);
  return start();
}

function deactivate() {
  return client ? client.stop() : undefined;
}

module.exports = { activate, deactivate };
