// Host-language pages: the block the SDK reads as the page's component,
// its shadow file (the block's lines, dedented, everything else empty) and
// the positions between the two.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
const require = createRequire(import.meta.url);
const { hostBlock, shadow, toShadow, toPage, toPageText, shadowPath, position, formattedBody, formattedPage, pageEdits, applyEdits } = require('../host');
const { markupStart, markupBefore, tagToClose, closingFor } = require('../shape');

const page = readFileSync(new URL('./fixtures-html/python.vuka.html', import.meta.url), 'utf8');
const pageLines = page.split('\n');

// The block: the file's first element, its lang a host's, to the first </script>.
const block = hostBlock(page);
assert.equal(block.lang, 'python');
assert.equal(block.host.extension, '.py');
assert.equal(block.start, '<script lang="python">'.length);
assert.equal(page.slice(block.end, block.close), '</script>');
assert.ok(block.closed);
for (const head of ['<script lang=python>', "  \n<script type=\"x\" lang='PYTHON'>", '<SCRIPT lang="python" >']) {
  assert.equal(hostBlock(head + '\nx = 1\n</script>\n<p/>').lang, 'python', head);
}
for (const text of [
  '<script lang="go">\npackage p\n</script>',
  '<script lang="ts">const x = 1</script>',
  '<script>x()</script>',
  '<!-- page -->\n<script lang="python">\nx = 1\n</script>',
  '<main><script lang="python">x = 1</script></main>',
  'package p\n<main/>',
  '<script lang="pythonic">\n</script>',
  '<script lang="constructor">\n</script>',
]) assert.equal(hostBlock(text), null, text);
// Unclosed while it is being written: the block runs to the end.
const open = hostBlock('<script lang="python">\nimport vu');
assert.equal(open.closed, false);
assert.equal(open.end, '<script lang="python">\nimport vu'.length);
// Another host is one table entry.
const php = hostBlock('<script lang="php">\necho 1;\n</script>', { php: { extension: '.php', opener: '<?php' } });
assert.equal(php.lang, 'php');
assert.equal(shadow('<script lang="php">\necho 1;\n</script>', php).text, '<?php\necho 1;\n');

// The shadow: the block's lines at the page's line numbers, nothing else.
const sh = shadow(page, block);
const shLines = sh.text.split('\n');
assert.equal(shLines.length, pageLines.length);
assert.equal(shLines[0], '');
assert.equal(shLines[1], 'import vuka');
assert.equal(shLines[5], 'class Counter(vuka.Live):');
const closeLine = pageLines.indexOf('</script>');
for (let l = 1; l < closeLine; l++) assert.equal(shLines[l], pageLines[l], `line ${l + 1}`);
for (let l = closeLine; l < shLines.length; l++) assert.equal(shLines[l], '', `line ${l + 1}`);
assert.ok(!sh.text.includes('<main class'));
assert.ok(!sh.text.includes('<script'));

// Positions map one to one inside the block, not at all outside it.
const at = (needle, delta = 0) => position(page, page.indexOf(needle) + delta);
const p = at('Live):', 0);
assert.deepEqual(toShadow(page, block, sh, p), p);
assert.deepEqual(toPage(sh, p), p);
assert.equal(toShadow(page, block, sh, at('<main class')), null);
assert.equal(toShadow(page, block, sh, at('add(1)')), null);
assert.equal(toShadow(page, block, sh, at('lang=')), null);
// An edit at the shadow's top (an added import) lands on the block's first line.
assert.deepEqual(toPage(sh, { line: 0, character: 0 }), { line: 1, character: 0 });
// Past the block: the end of its last line, which the editor clamps.
assert.equal(toPage(sh, { line: closeLine + 3, character: 2 }).line, closeLine);

// An indented block is dedented as the SDK compiles it; columns shift back.
const indented = '<script lang="python">\n    import vuka\n\n    class A:\n        x = 1\n</script>\n<p>{x}</p>\n';
const ib = hostBlock(indented);
const ish = shadow(indented, ib);
assert.equal(ish.text, '\nimport vuka\n\nclass A:\n    x = 1\n\n\n');
const x = position(indented, indented.indexOf('x = 1'));
assert.deepEqual(toShadow(indented, ib, ish, x), { line: 4, character: 4 });
assert.deepEqual(toPage(ish, { line: 4, character: 4 }), x);
assert.deepEqual(toShadow(indented, ib, ish, { line: 4, character: 2 }), { line: 4, character: 0 });
assert.equal(toPageText(ish, 'import os\n'), 'import os\n    ');
assert.equal(toPageText(sh, 'import os\n'), 'import os\n');
// Code on the opening tag's line starts the shadow's line, as the SDK reads it.
const inline = '<script lang="python">import vuka\nx = 1\n</script>\n';
const inb = hostBlock(inline);
const insh = shadow(inline, inb);
assert.equal(insh.text.split('\n')[0], 'import vuka');
assert.deepEqual(toPage(insh, { line: 0, character: 7 }), { line: 0, character: 29 });
assert.deepEqual(toShadow(inline, inb, insh, { line: 0, character: 29 }), { line: 0, character: 7 });
// CRLF pages keep their line ends.
const crlf = '<script lang="python">\r\nimport vuka\r\n</script>\r\n<p/>\r\n';
assert.equal(shadow(crlf, hostBlock(crlf)).text, '\r\nimport vuka\r\n\n\n');

// The shadow file: under the root's .vuka/<lang>/, at the page's path.
const root = path.join(path.sep, 'w', 'app');
assert.equal(shadowPath(root, path.join(root, 'pages', 'index.vuka.html'), block), path.join(root, '.vuka', 'python', 'pages', 'index.vuka.html.py'));
assert.equal(shadowPath(undefined, path.join(root, 'pages', 'index.vuka.html'), block), path.join(root, 'pages', '.vuka', 'python', 'index.vuka.html.py'));
assert.equal(shadowPath(path.join(path.sep, 'other'), path.join(root, 'index.vuka.html'), block), path.join(root, '.vuka', 'python', 'index.vuka.html.py'));

// Editing features: the markup starts past the block, which never closes tags.
assert.equal(markupStart(page), page.indexOf('<main class'));
assert.equal(markupStart('<script lang="python">\nclass A:\n    pass\n'), -1);
const doc = { languageId: 'vuka-html' };
for (const before of ['<script lang="python">\ndef f() ->', '<script lang="python">\nif a < b and c >', '<script lang="python">\ns = "<div>', page.slice(0, page.indexOf('<b>not') + 3)]) {
  assert.equal(markupBefore(doc, before), null, before);
}
const markup = page.slice(markupStart(page));
assert.equal(tagToClose(markup.slice(0, markup.indexOf('<p class') + '<p class="count">'.length)), 'p');
assert.equal(closingFor(markup.slice(0, markup.indexOf('</main>') + 2), ''), 'main>');

// Formatting: the block by the language's formatter through the shadow, the
// markup by the server. fakeFormatter stands in for a Python formatter
// answering for the shadow: it drops the empty lines around the code (as
// Black and Ruff do), spaces '=' and writes the whole file as one edit.
const fakeFormatter = (shadowText) => {
  const code = shadowText.replace(/\r\n/g, '\n').split('\n')
    .map((l) => l.replace(/^(\s*\w+)\s*=\s*(\S)/, '$1 = $2').replace(/\s+$/, ''))
    .join('\n').replace(/^\n+/, '').replace(/\n+$/, '') + '\n';
  return [{ start: 0, end: shadowText.length, newText: code }];
};
// fakeServer formats the markup as the Vuka server does (here: <p/> is
// <p />) and leaves the block as written.
const fakeServer = (text) => {
  const b = hostBlock(text);
  return text.slice(0, b.close) + text.slice(b.close).replace(/<p\/>/g, '<p />');
};
const formatPage = (text, { formatter = fakeFormatter, server = fakeServer } = {}) => {
  const b = hostBlock(text);
  const s = shadow(text, b);
  const edits = formatter(s.text);
  const body = edits && edits.length ? formattedBody(text, b, s, applyEdits(s.text, edits)) : null;
  return applyEdits(text, pageEdits(text, b, formattedPage(text, b, body, server(text))));
};
const messy = '<script lang="python">\n\n\nimport vuka\nclass A(vuka.Live):\n    x=1   \n\n\n</script>\n\n<p/>\n';
const tidy = '<script lang="python">\nimport vuka\nclass A(vuka.Live):\n    x = 1\n</script>\n\n<p />\n';
assert.equal(formatPage(messy), tidy);
assert.equal(formatPage(tidy), tidy, 'formatting a formatted page changes nothing');
assert.deepEqual(pageEdits(tidy, hostBlock(tidy), tidy), []);
// No formatter for the language: the block stays, the markup is formatted.
assert.equal(formatPage(messy, { formatter: () => [] }), messy.replace('<p/>', '<p />'));
assert.equal(formatPage(messy, { formatter: () => undefined, server: (t) => t }), messy);
// An indented block is indented again by its common indentation; </script>
// keeps its own; blank lines carry no indentation.
const ind = '<script lang="python">\n    import vuka\n\n    class A:\n        y=2\n  </script>\n<p/>\n';
assert.equal(formatPage(ind), '<script lang="python">\n    import vuka\n\n    class A:\n        y = 2\n  </script>\n<p />\n');
// Code on the opening tag's line moves to the next one.
assert.equal(formatPage('<script lang="python">x=1\n</script>\n<p/>\n'), '<script lang="python">\nx = 1\n</script>\n<p />\n');
// CRLF pages keep CRLF.
assert.equal(formatPage('<script lang="python">\r\nx=1\r\n</script>\r\n<p/>\r\n'), '<script lang="python">\r\nx = 1\r\n</script>\r\n<p />\r\n');
// An unclosed block, or a formatter that leaves no code, keeps the block.
const unclosed = hostBlock('<script lang="python">\nx=1\n');
assert.equal(formattedBody('<script lang="python">\nx=1\n', unclosed, shadow('<script lang="python">\nx=1\n', unclosed), 'x = 1\n'), null);
assert.equal(formattedBody(tidy, hostBlock(tidy), shadow(tidy, hostBlock(tidy)), '\n\n'), null);
// A host whose shadow starts with an opener gets it back off.
const phpTable = { php: { extension: '.php', opener: '<?php' } };
const phpPage = '<script lang="php">\necho  1;\n</script>\n';
const pb = hostBlock(phpPage, phpTable);
assert.equal(formattedBody(phpPage, pb, shadow(phpPage, pb), '<?php\n\necho 1;\n'), '\necho 1;\n');
// The edits: one in the block, one in the markup, each only the change.
const edits = pageEdits(messy, hostBlock(messy), formattedPage(messy, hostBlock(messy), null, fakeServer(messy)));
assert.deepEqual(edits, [{ start: messy.indexOf('<p/>') + 2, end: messy.indexOf('<p/>') + 2, newText: ' ' }]);
const both = pageEdits(messy, hostBlock(messy), tidy);
assert.equal(both.length, 2);
assert.ok(both[0].end <= hostBlock(messy).close && both[1].start >= hostBlock(messy).close);
// A server answer that is no longer a host page keeps the page's markup.
assert.equal(formattedPage(tidy, hostBlock(tidy), null, '<main/>'), tidy);
// Edits apply from the end, so offsets are the original text's.
assert.equal(applyEdits('abcdef', [{ start: 0, end: 1, newText: 'X' }, { start: 4, end: 6, newText: '' }]), 'Xbcd');

console.log('host: ok');
