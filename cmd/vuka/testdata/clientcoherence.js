// The coherence of client components' two lowerings: each case's markup,
// as the Go render wrote it, is mounted with the first case's and brought
// to the case's props and states in the browser — live.js over web's
// small DOM — and must then be the case's markup:
// node clientcoherence.js live.js dom.js cases.json
"use strict";
const fs = require("fs");
const [liveJS, domJS, casesFile] = process.argv.slice(2);
const { page } = require(domJS);
const { helpers, comps } = JSON.parse(fs.readFileSync(casesFile, "utf8"));
const settle = () => new Promise((r) => setImmediate(r));

// canon is markup as the comparison reads it: attributes sorted, class
// names too, a mount's data-vk-c and the states' keys and initial values
// left out (each render numbers its states, and a command carries the
// value its state had then).
function canon(el) {
  const walk = (n) => {
    if (n.nodeType !== 1) return;
    for (const a of [...n.attributes]) {
      if (a.name === "data-vk-c") n.removeAttribute(a.name);
      else if (a.name === "class") { const v = a.value.split(/\s+/).filter(Boolean).sort().join(" "); v ? n.setAttribute("class", v) : n.removeAttribute("class"); }
      else n.setAttribute(a.name, a.value.replace(/"s":"[^"]*"/g, '"s":"K"').replace(/"i":("(?:[^"\\]|\\.)*"|[^,}\]]*)/g, '"i":I'));
    }
    const attrs = [...n.attributes].sort((a, b) => a.name < b.name ? -1 : 1);
    for (const a of attrs) { n.removeAttribute(a.name); n.setAttribute(a.name, a.value); }
    n.childNodes.forEach(walk);
  };
  walk(el);
  return el.outerHTML;
}
// goFrames are the outermost frames of a Go render's markup, as written:
// what is between each <!--vk-c:slot--> and its <!--/vk-c-->.
function goFrames(html) {
  const out = [], re = /<!--(vk-c:(\d+)|\/vk-c)-->/g;
  let d = 0, from = 0, slot = 0, m;
  while ((m = re.exec(html))) {
    if (m[2] !== undefined) { if (d++ === 0) { from = re.lastIndex; slot = +m[2]; } }
    else if (--d === 0) out.push({ slot, html: html.slice(from, m.index) });
  }
  return out;
}
const mountOf = (html) => JSON.parse(/data-vk-c="([^"]*)"/.exec(html)[1].replace(/&#34;/g, '"').replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&#39;/g, "'").replace(/&amp;/g, "&"));

(async () => {
  let failed = 0, n = 0;
  for (const c of comps) {
    const a = c.cases[0];
    for (const [i, b] of c.cases.entries()) {
      n++;
      const p = page(liveJS, `<main>${a}</main>`, { scripts: [helpers] });
      const f = p.fetches.find((f) => f.url.includes("/_vuka/p/"));
      if (!f) { failed++; console.log(`FAIL ${c.name} case ${i}: the page asked for no program`); continue; }
      p.reply(f, { body: c.program, headers: { "content-type": "application/json" } });
      await settle();
      const root = p.$("main").firstElementChild, ma = mountOf(a), mb = mountOf(b);
      for (const k in mb.st || {}) p.window.vuka.states.write(ma.st[k], mb.st[k].i);
      p.window.vuka.client.props(root, mb.p || {});
      const frames = p.window.vuka.client.frames(root), gf = goFrames(b);
      if (gf.length || frames) {
        // a handler's state ids and initial values are its render's
        const ids = (fs) => JSON.stringify(fs).replace(/&#34;s&#34;:&#34;[^&]*&#34;/g, "S").replace(/&#34;i&#34;:(&#34;.*?&#34;|[^,}\]]*)/g, "I");
        const fj = ids(frames), gj = ids(gf);
        if (fj !== gj) { failed++; console.log(`FAIL ${c.name} case ${i}: the program's frames aren't the Go render's bytes\n   got  ${fj}\n   want ${gj}`); continue; }
      }
      const got = canon(root);
      const want = canon(page(liveJS, `<main>${b}</main>`).$("main").firstElementChild);
      const warns = p.logs.filter((l) => l.startsWith("warn") || l.startsWith("error"));
      if (got !== want || warns.length) {
        failed++;
        console.log(`FAIL ${c.name} case ${i}${warns.length ? "\n   logged " + warns.join("; ") : ""}\n   got  ${got}\n   want ${want}`);
      }
    }
  }
  console.log(`${n} cases, ${failed} failed`);
  process.exit(failed ? 1 : 0);
})();
