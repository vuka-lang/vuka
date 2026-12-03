// A host page's markup names its class's members: {count} in a hole reads
// a field, add in onClick={add(1)} sends to a method. This reads, apart
// from VS Code so node can test it, the members the block declares (with
// where they are) and the identifier a markup position is on, when it is
// in a hole or an event value; embedded.js answers definition, hover,
// signature help and completion from them.
const { markupStart } = require('./shape');
const { readTag } = require('./jsx');

// lifecycle are the methods the SDK calls itself: never sent from markup.
const lifecycle = new Set(['mount', 'key', 'subscribe', 'update', 'info', 'unmount']);

// scanners read a host's members from its shadow text (host.shadow: the
// block's lines, dedented, at the page's line numbers), one per host lang.
// Each returns { name, members: [{ name, kind, line, character, detail,
// params }] } in shadow positions, or null when the block declares no
// class. Another host is one entry: php: scanPHP.
const scanners = {
  python: scanPython,
};

const indentOf = (l) => /^[ \t]*/.exec(l)[0].length;
const blank = (l) => /^[ \t]*(?:#.*)?\r?$/.test(l);

// scanPython reads the page's class: the vuka.Live subclass (else the first
// class) at the block's top level. Its fields are the annotated names at
// the body's indentation (name: annotation [= default]), its methods the
// def name(self, …) there; triple-quoted strings are skipped.
function scanPython(text) {
  const lines = text.split('\n');
  const classes = [];
  for (let i = 0; i < lines.length; i++) {
    const m = /^class\s+([A-Za-z_]\w*)\s*(\([^)]*\))?\s*:/.exec(lines[i]);
    if (m) classes.push({ name: m[1], line: i, live: /\bLive\b/.test(m[2] || '') });
  }
  const cls = classes.find((c) => c.live) || classes[0];
  if (!cls) return null;
  const members = [];
  let body = -1;
  let quote = null;
  for (let i = cls.line + 1; i < lines.length; i++) {
    const l = lines[i].replace(/\r$/, '');
    if (quote) {
      if (l.includes(quote)) quote = null;
      continue;
    }
    if (blank(l)) continue;
    const indent = indentOf(l);
    if (body < 0) {
      if (indent === 0) break;
      body = indent;
    }
    if (indent < body) break;
    const code = l.slice(indent);
    const q = /^(?:[rRbBuUfF]{0,2})("""|''')/.exec(code);
    if (q && code.indexOf(q[1], q[0].length) < 0) {
      quote = q[1];
      continue;
    }
    if (indent !== body) continue;
    const head = /^(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(/.exec(code);
    // A signature may run over lines: up to the line its ( closes on.
    let sigText = head ? code.slice(head[0].length) : '';
    for (let k = i + 1; head && k < Math.min(lines.length, i + 20) && !closes(sigText); k++) sigText += ' ' + lines[k].trim();
    const self = head && /^\s*self\b\s*,?\s*([\s\S]*)$/.exec(sigText);
    if (self) {
      const name = head[1];
      const sig = signature(self[1]);
      members.push({
        name,
        kind: 'method',
        line: i,
        character: indent + code.indexOf(name, code.indexOf('def') + 3),
        detail: `(${sig.params.join(', ')})${sig.returns ? ' -> ' + sig.returns : ''}`,
        params: sig.params,
      });
      continue;
    }
    const field = /^([A-Za-z_]\w*)\s*:\s*([^=#]*?)\s*(?:=.*)?$/.exec(code);
    if (field && field[2]) members.push({ name: field[1], kind: 'field', line: i, character: indent, detail: field[2] });
  }
  return { name: cls.name, line: cls.line, members };
}

// closes is whether the parameter list rest starts in ends in it.
function closes(rest) {
  let depth = 0;
  for (const c of rest) {
    if ('([{'.includes(c)) depth++;
    else if (')]}'.includes(c) && --depth < 0) return true;
  }
  return false;
}

// signature reads a def's parameters after self, as written on its line:
// split at top-level commas, up to the ), and the -> annotation after it.
function signature(rest) {
  const params = [];
  let depth = 0;
  let cur = '';
  let i = 0;
  for (; i < rest.length; i++) {
    const c = rest[i];
    if ('([{'.includes(c)) depth++;
    else if (')]}'.includes(c)) {
      if (depth === 0) break;
      depth--;
    } else if (c === ',' && depth === 0) {
      if (cur.trim()) params.push(cur.trim());
      cur = '';
      continue;
    }
    cur += c;
  }
  if (cur.trim()) params.push(cur.trim());
  const ret = /^\)\s*->\s*([^:]+?)\s*:/.exec(rest.slice(i));
  return { params, returns: ret ? ret[1] : '' };
}

// memberIndex is a host page's class and its members, each with its
// position in the shadow (line, character) and on the page (page: line,
// character), or null. sh is host.shadow's reading of the page.
function memberIndex(block, sh) {
  const scan = scanners[block.lang];
  const cls = scan && scan(sh.text);
  if (!cls) return null;
  for (const m of cls.members) m.page = { line: m.line, character: m.character + (sh.shift.get(m.line) || 0) };
  return cls;
}

// public is whether markup may name a member: no leading underscore, not
// one the SDK calls itself.
function isPublic(m) {
  return !m.name.startsWith('_') && !(m.kind === 'method' && lifecycle.has(m.name));
}

// offered is the members completion offers in a markup spot: the public
// fields and methods.
function offered(index) {
  return index ? index.members.filter(isPublic) : [];
}

const statementRe = /^[ \t]*(?:\}\s*)?(?:(?:if|for|switch|else|case|default|match)\b|[A-Za-z_][\w., \t]*:?=[^=])/;

// markupSpot is the hole or event value offset is in on a host page's
// markup: { kind: 'hole' | 'event', open (the {), close (its }, or where
// the line ends while none closes it) }, or null — in the block, text, a
// tag's name or attribute names, a quoted value, a comment, a statement
// line, a script or style body.
function markupSpot(text, offset) {
  const from = markupStart(text);
  if (from < 0 || offset < from) return null;
  const inBraces = (open, kind) => {
    const close = braceEnd(text, open);
    const end = close < 0 ? lineEnd(text, open) : close;
    return offset > open && offset <= end && !inString(text, open + 1, offset) ? { kind, open, close: end } : null;
  };
  for (let i = from; i < text.length && i <= offset; i++) {
    if (i === from || text[i - 1] === '\n') {
      if (statementRe.test(text.slice(i, lineEnd(text, i)))) {
        i = lineEnd(text, i);
        continue;
      }
    }
    if (text.startsWith('<!--', i)) {
      const end = text.indexOf('-->', i + 4);
      if (end < 0) return null;
      i = end + 2;
    } else if (text[i] === '{' && text[i + 1] === '{') {
      i++;
    } else if (text[i] === '{') {
      const spot = inBraces(i, 'hole');
      if (spot) return spot;
      const close = braceEnd(text, i);
      if (close < 0) return null;
      i = close;
    } else if (text[i] === '<' && /[A-Za-z_]/.test(text[i + 1] || '')) {
      const tag = attributes(text, i);
      for (const a of tag.values) {
        if (offset <= a.start || offset > a.end) continue;
        return a.brace ? inBraces(a.start, /^on[A-Z]/.test(a.name) ? 'event' : 'hole') : null;
      }
      if (tag.end < 0 || offset < tag.end) return null;
      i = tag.end - 1;
      const name = readTag(text, tag.start);
      if (name && !name.self && /^(script|style)$/i.test(name.name)) {
        const end = text.toLowerCase().indexOf(`</${name.name.toLowerCase()}`, tag.end);
        if (end < 0) return null;
        i = end - 1;
      }
    }
  }
  return null;
}

// attributes walks the tag at the < at i: where it ends (-1 while it
// doesn't) and each value — a {…} spread, name={…} or name="…" — with
// start (its { or quote) and end (its } or quote, or the line's end while
// it is unfinished).
function attributes(text, i) {
  const values = [];
  let j = i + 1;
  while (j < text.length && /[\w.:-]/.test(text[j])) j++;
  for (;;) {
    while (j < text.length && /\s/.test(text[j])) j++;
    if (j >= text.length) return { start: i, end: -1, values };
    const c = text[j];
    if (c === '>') return { start: i, end: j + 1, values };
    if (c === '/' && text[j + 1] === '>') return { start: i, end: j + 2, values };
    let name = '';
    if (c !== '{') {
      const a = /^[A-Za-z_@:][\w.:@-]*/.exec(text.slice(j, j + 200));
      if (!a) return { start: i, end: -1, values };
      name = a[0];
      j += name.length;
      let k = j;
      while (k < text.length && /[ \t]/.test(text[k])) k++;
      if (text[k] !== '=') continue;
      k++;
      while (k < text.length && /[ \t]/.test(text[k])) k++;
      j = k;
    }
    const q = text[j];
    if (q === '{') {
      const close = braceEnd(text, j);
      values.push({ name, start: j, end: close < 0 ? lineEnd(text, j) : close, brace: true });
      if (close < 0) return { start: i, end: -1, values };
      j = close + 1;
    } else if (q === '"' || q === "'") {
      const close = text.indexOf(q, j + 1);
      values.push({ name, start: j, end: close < 0 ? lineEnd(text, j) : close, brace: false });
      if (close < 0) return { start: i, end: -1, values };
      j = close + 1;
    } else {
      return { start: i, end: -1, values };
    }
  }
}

function lineEnd(text, i) {
  const nl = text.indexOf('\n', i);
  return nl < 0 ? text.length : nl;
}

// braceEnd is the offset of the } closing the { at i, skipping strings;
// -1 when none does.
function braceEnd(text, i) {
  let depth = 0;
  for (let j = i; j < text.length; j++) {
    const c = text[j];
    if (c === '{') depth++;
    else if (c === '}' && --depth === 0) return j;
    else if (c === '"' || c === "'" || c === '`') {
      const end = stringEnd(text, j);
      if (end < 0) return -1;
      j = end;
    }
  }
  return -1;
}

function stringEnd(text, i) {
  const q = text[i];
  for (let j = i + 1; j < text.length; j++) {
    if (text[j] === '\\' && q !== '`') j++;
    else if (text[j] === q) return j;
    else if (text[j] === '\n' && q !== '`') return -1;
  }
  return -1;
}

// inString is whether offset is inside a string literal that starts at or
// after from.
function inString(text, from, offset) {
  for (let j = from; j < offset; j++) {
    const c = text[j];
    if (c !== '"' && c !== "'" && c !== '`') continue;
    const end = stringEnd(text, j);
    if (end < 0 || end >= offset) return true;
    j = end;
  }
  return false;
}

// markupWord is the identifier offset is on (or just after) in a hole or
// an event value: { kind, start, end, name } — name '' where none is, for
// completion. Null outside a spot, in a string, or after a dot (a field of
// something else, not the page's; a spread's ... is no such dot).
function markupWord(text, offset) {
  const spot = markupSpot(text, offset);
  if (!spot) return null;
  let start = offset;
  while (start > spot.open + 1 && /\w/.test(text[start - 1])) start--;
  let end = offset;
  while (end < spot.close && /\w/.test(text[end])) end++;
  let before = start - 1;
  while (before > spot.open && /\s/.test(text[before])) before--;
  const spread = text.slice(before - 2, before + 1) === '...';
  if ((text[before] === '.' && !spread) || /^\d/.test(text.slice(start, end))) return null;
  return { kind: spot.kind, start, end, name: text.slice(start, end) };
}

// calleeAt is the call offset is in the arguments of inside a hole or an
// event value: { name, start (of the name), active (the argument index) },
// or null.
function calleeAt(text, offset) {
  const spot = markupSpot(text, offset);
  if (!spot) return null;
  let depth = 0;
  let active = 0;
  for (let j = offset - 1; j > spot.open; j--) {
    const c = text[j];
    if (')]}'.includes(c)) depth++;
    else if ('[{'.includes(c)) depth--;
    else if (c === ',' && depth === 0) active++;
    else if (c === '(') {
      if (depth > 0) {
        depth--;
        continue;
      }
      let end = j;
      while (end > spot.open && /\s/.test(text[end - 1])) end--;
      let start = end;
      while (start > spot.open + 1 && /\w/.test(text[start - 1])) start--;
      if (start === end || text[start - 1] === '.') return null;
      return { name: text.slice(start, end), start, active };
    }
    if (depth < 0) return null;
  }
  return null;
}

// builtins are the engine's template built-in ctx (docs/design/host-
// engine.md, "Context processors"): the signed-in visitor, readable in any
// host page's markup with no declaration — offered beside the class's
// members, and its own members after ctx.
const builtins = {
  ctx: {
    detail: 'the signed-in visitor (built-in)',
    doc: 'The engine\'s built-in: `ctx.user` is the signed-in user\'s record, null for an anonymous visitor (`if ctx.user { … }`); `ctx.can("perm")` tests a perm as the gates match it (`orders.*`, `*`). Filled by the engine, no host call; a page reading it is the visitor\'s own.',
    members: [
      { name: 'user', kind: 'field', detail: 'the user\'s record, or null', doc: 'The signed-in user\'s record — what the app\'s user loader returned — or null for an anonymous visitor: `{ctx.user.name}`, `if ctx.user { … }`.' },
      { name: 'can', kind: 'method', detail: '(perm: str) -> bool', snippet: 'can("$1")', doc: 'Whether the signed-in user has the perm, matched as a gate matches it: `orders.*` grants everything under orders, `*` everything; false for an anonymous visitor. `if ctx.can("orders.read") { … }`' },
    ],
  },
};

// scanProcessors reads the context processors a Python module declares
// (docs/design/host-engine.md, "Context processors"): each function under
// @vuka.context_processor (or a context_processor imported from vuka),
// named after it or the decorator's name ("cart", name="cart"), with the
// fields its return annotation gives when the module declares that type —
// a dataclass's or a TypedDict's annotated names — and null when they
// aren't known (a dict, no annotation, a type from elsewhere). Returns
// [{ name, fields, line, returns }].
function scanProcessors(text) {
  if (!text.includes('context_processor')) return [];
  const lines = text.split('\n').map((l) => l.replace(/\r$/, ''));
  const out = [];
  for (let i = 0; i < lines.length; i++) {
    const d = /^\s*@(?:vuka\.)?context_processor\b\s*(?:\((.*)\))?\s*(?:#.*)?$/.exec(lines[i]);
    if (!d) continue;
    let k = i + 1;
    while (k < lines.length && /^\s*@/.test(lines[k])) k++;
    const def = k < lines.length && /^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(/.exec(lines[k]);
    if (!def) continue;
    let sig = lines[k].slice(def[0].length);
    for (let j = k + 1; j < Math.min(lines.length, k + 20) && !/\)\s*(?:->[^:]*)?:\s*(?:#.*)?$/.test(sig); j++) sig += ' ' + lines[j].trim();
    const args = d[1] || '';
    const named = /^\s*(?:name\s*=\s*)?(["'])([A-Za-z_]\w*)\1/.exec(args) || /\bname\s*=\s*(["'])([A-Za-z_]\w*)\1/.exec(args);
    const ret = /\)\s*->\s*([^:]+?)\s*:\s*(?:#.*)?$/.exec(sig);
    const returns = ret ? ret[1].replace(/^["']|["']$/g, '') : '';
    out.push({ name: named ? named[2] : def[1], fields: returns ? typeFields(lines, returns) : null, line: k, returns });
  }
  return out;
}

// typeFields is the annotated names of the class the module declares as
// type, when it is a dataclass or a TypedDict; null otherwise.
function typeFields(lines, type) {
  if (!/^[A-Za-z_]\w*$/.test(type)) return null;
  const at = lines.findIndex((l) => new RegExp(`^class\\s+${type}\\b\\s*(\\([^)]*\\))?\\s*:`).test(l));
  if (at < 0) return null;
  let d = at - 1;
  let dataclass = false;
  for (; d >= 0 && /^\s*@/.test(lines[d]); d--) dataclass = dataclass || /^@(?:dataclasses\.)?dataclass\b/.test(lines[d].trim());
  const bases = /\(([^)]*)\)/.exec(lines[at]);
  if (!dataclass && !(bases && /\bTypedDict\b/.test(bases[1]))) return null;
  const fields = [];
  let body = -1;
  for (let i = at + 1; i < lines.length; i++) {
    const l = lines[i];
    if (blank(l)) continue;
    const indent = indentOf(l);
    if (body < 0) body = indent;
    if (indent < body || indent === 0) break;
    if (indent !== body) continue;
    const f = /^([A-Za-z_]\w*)\s*:/.exec(l.slice(indent));
    if (f && !/^ClassVar\b|^typing\.ClassVar\b/.test(l.slice(indent + f[0].length).trim())) fields.push(f[1]);
  }
  return fields;
}

// processorVars is a list of scanProcessors' as builtinWord and
// builtinsOffered take them: by name, the first declaration of each.
function processorVars(list) {
  const out = {};
  for (const p of list) {
    if (!Object.prototype.hasOwnProperty.call(out, p.name) && !Object.prototype.hasOwnProperty.call(builtins, p.name)) out[p.name] = p;
  }
  return out;
}

// builtinWord is the identifier offset is on (or just after) where markup
// computes — a hole, an event value, or an if/for statement's head — when
// the identifier may name a built-in or a context processor (vars,
// processorVars'): { start, end, name, of } with of the built-in or the
// processor (its fields known) a member follows (ctx. user, site. title),
// '' for a name of its own; null elsewhere or after another dot.
function builtinWord(text, offset, vars = {}) {
  const from = markupStart(text);
  if (from < 0 || offset < from) return null;
  let spot = markupSpot(text, offset);
  if (!spot) {
    const ls = text.lastIndexOf('\n', offset - 1) + 1;
    const head = /^[ \t]*(?:\}\s*)?(?:else\s+)?(?:if|for)\b/.exec(text.slice(ls, lineEnd(text, ls)));
    if (!head || offset < ls + head[0].length || inString(text, ls + head[0].length, offset)) return null;
    spot = { open: ls + head[0].length - 1, close: lineEnd(text, ls) };
  }
  let start = offset;
  while (start > spot.open + 1 && /\w/.test(text[start - 1])) start--;
  let end = offset;
  while (end < spot.close && /\w/.test(text[end])) end++;
  if (/^\d/.test(text.slice(start, end))) return null;
  let of = '';
  if (text[start - 1] === '.' && text[start - 2] !== '.') {
    let b = start - 1;
    while (b > spot.open + 1 && /\w/.test(text[b - 1])) b--;
    of = text.slice(b, start - 1);
    const known = Object.prototype.hasOwnProperty.call(builtins, of) || (Object.prototype.hasOwnProperty.call(vars, of) && Array.isArray(vars[of].fields));
    if (!known || text[b - 1] === '.') return null;
  }
  return { start, end, name: text.slice(start, end), of };
}

// builtinsOffered is what completion offers for a builtinWord: the
// built-ins and the context processors (vars, processorVars'), or the
// members of the one it follows — a processor's fields.
function builtinsOffered(word, vars = {}) {
  if (!word) return [];
  if (word.of && Object.prototype.hasOwnProperty.call(builtins, word.of)) return builtins[word.of].members;
  if (word.of) {
    const p = vars[word.of];
    return p.fields.map((f) => ({ name: f, kind: 'field', detail: `${p.returns}.${f}`, doc: `A field of the template variable \`${p.name}\`, which its context processor returns (\`${p.returns}\`).` }));
  }
  const own = Object.entries(builtins).map(([name, b]) => ({ name, kind: 'variable', detail: b.detail, doc: b.doc }));
  return own.concat(Object.values(vars).map((p) => ({
    name: p.name,
    kind: 'variable',
    detail: 'template variable (context processor)' + (p.returns ? ` -> ${p.returns}` : ''),
    doc: `The app's template variable \`${p.name}\`, computed by its context processor: read by its own name, \`{${p.name}${p.fields && p.fields.length ? '.' + p.fields[0] : ''}}\`` +
      (p.fields ? (p.fields.length ? `; its fields: ${p.fields.map((f) => '`' + f + '`').join(', ')}.` : '; a value with no fields.') : '; its members aren\'t known.') +
      ' `ctx` is the signed-in visitor alone.',
  })));
}

module.exports = { scanners, lifecycle, memberIndex, isPublic, offered, markupSpot, markupWord, calleeAt, builtins, builtinWord, builtinsOffered, scanProcessors, processorVars };
