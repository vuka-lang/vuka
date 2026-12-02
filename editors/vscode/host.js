// Host-language pages (docs/design/host-engine.md): a .vuka.html whose first
// element is <script lang="python">…</script>, the page's component in the
// host language, then vuka markup. The editor hands the block to that
// language's own tooling through a shadow file: the block's code on the
// same lines, dedented as the SDK compiles it, everything else blank.
const path = require('path');

// hosts are the host languages by their lang attribute: the shadow file's
// extension (which gives it its language) and, for a language whose
// tooling reads a file from an opener on, that opener, put on the opening
// tag's line when the code starts on the next one. Another host is one
// entry: php: { extension: '.php', opener: '<?php' }.
const hosts = {
  python: { extension: '.py' },
};

// The SDK's reading of a page (vuka-lang/python, _pages.split): the first
// thing in the file is <script …>, its lang names a host, and the first
// </script> after it ends it.
const openRe = /^\s*<script\b([^>]*)>/i;
const langRe = /\blang\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))/i;
const closeRe = /<\/script\s*>/gi;

// hostBlock is a host page's block: its lang, host, the offsets its code
// starts and ends at, where the </script> ends and whether there is one
// (while there isn't, the block runs to the text's end); null for any
// other file.
function hostBlock(text, table = hosts) {
  const open = openRe.exec(text);
  if (!open) return null;
  const lang = langRe.exec(open[1]);
  const name = lang ? (lang[1] ?? lang[2] ?? lang[3]).toLowerCase() : '';
  const host = Object.prototype.hasOwnProperty.call(table, name) ? table[name] : null;
  if (!host) return null;
  const start = open.index + open[0].length;
  closeRe.lastIndex = start;
  const close = closeRe.exec(text);
  return {
    lang: name,
    host,
    start,
    end: close ? close.index : text.length,
    close: close ? close.index + close[0].length : text.length,
    closed: Boolean(close),
  };
}

// position is the {line, character} of offset in text.
function position(text, offset) {
  let line = 0;
  let lineStart = 0;
  for (let i = text.indexOf('\n'); i >= 0 && i < offset; i = text.indexOf('\n', i + 1)) {
    line++;
    lineStart = i + 1;
  }
  return { line, character: offset - lineStart };
}

// shadow is a block's shadow file and the map between it and the page: the
// block's lines dedented as textwrap.dedent does (the SDK compiles them so),
// at the page's line numbers; every other line empty. shift[line] is the
// page column of the shadow's column 0 on a line of the block.
function shadow(text, block) {
  const body = text.slice(block.start, block.end);
  const lines = body.split('\n');
  let prefix = null;
  for (const l of lines) {
    if (/^[ \t]*\r?$/.test(l)) continue;
    const ws = /^[ \t]*/.exec(l)[0];
    if (prefix === null) prefix = ws;
    else {
      let n = 0;
      while (n < prefix.length && n < ws.length && prefix[n] === ws[n]) n++;
      prefix = prefix.slice(0, n);
    }
  }
  prefix = prefix || '';
  const first = position(text, block.start);
  const out = [];
  for (let i = 0; i < first.line; i++) out.push('');
  const shift = new Map();
  lines.forEach((l, i) => {
    const blank = /^[ \t]*\r?$/.test(l);
    const cut = blank ? l.replace(/\r$/, '').length : prefix.length;
    shift.set(first.line + i, (i === 0 ? first.character : 0) + cut);
    out.push(blank ? (l.endsWith('\r') ? '\r' : '') : l.slice(cut));
  });
  const opener = block.host.opener;
  if (opener && out[first.line] === '') out[first.line] = opener;
  const total = text.split('\n').length;
  while (out.length < total) out.push('');
  return {
    text: out.join('\n'),
    prefix,
    firstLine: first.line,
    lastLine: first.line + lines.length - 1,
    // The opening tag's line when the code starts on the line after it.
    emptyFirst: /^[ \t]*\r?$/.test(lines[0]),
    shift,
  };
}

// toShadow is a page position's in the shadow file, or null when it isn't
// in the block's code.
function toShadow(text, block, sh, pos) {
  const offset = offsetAt(text, pos);
  if (offset === null || offset < block.start || offset > block.end) return null;
  const shift = sh.shift.get(pos.line);
  if (shift === undefined) return null;
  return { line: pos.line, character: Math.max(0, pos.character - shift) };
}

// toPage is a shadow position's in the page, kept to the block's lines (a
// character past the line's end is the caller's to clamp); a position on
// an empty opening line is the start of the line after it, so an import
// added at the file's top lands in the block.
function toPage(sh, pos) {
  if (pos.line > sh.lastLine) return { line: sh.lastLine, character: Number.MAX_SAFE_INTEGER };
  let { line, character } = pos;
  if (line < sh.firstLine) {
    line = sh.firstLine;
    character = 0;
  }
  if (line === sh.firstLine && sh.emptyFirst && sh.lastLine > line) {
    return { line: line + 1, character: sh.shift.get(line + 1) };
  }
  return { line, character: character + sh.shift.get(line) };
}

// toPageText is text inserted in the shadow as the page needs it: each new
// line indented by the block's common indentation.
function toPageText(sh, text) {
  return sh.prefix ? text.replace(/\n/g, '\n' + sh.prefix) : text;
}

function offsetAt(text, pos) {
  let offset = 0;
  for (let l = 0; l < pos.line; l++) {
    const nl = text.indexOf('\n', offset);
    if (nl < 0) return null;
    offset = nl + 1;
  }
  const nl = text.indexOf('\n', offset);
  const lineEnd = nl < 0 ? text.length : nl;
  return Math.min(offset + pos.character, lineEnd);
}

// shadowPath is the page's shadow file: under root's .vuka/<lang>/, at the
// page's path there (a page outside root gets one beside it), so the
// language's tooling resolves imports from the project.
function shadowPath(root, page, block) {
  const rel = root ? path.relative(root, page) : '';
  const base = !rel || rel.startsWith('..') || path.isAbsolute(rel) ? path.dirname(page) : root;
  return path.join(base, '.vuka', block.lang, path.relative(base, page) + block.host.extension);
}

module.exports = { hosts, hostBlock, shadow, toShadow, toPage, toPageText, shadowPath, position };
