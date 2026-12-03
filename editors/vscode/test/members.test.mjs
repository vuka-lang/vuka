// A host page's markup naming its class's members: the members the block
// declares, where they are, and the identifier a markup position is on in
// a hole or an event value.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
const require = createRequire(import.meta.url);
const { hostBlock, shadow, position } = require('../host');
const { memberIndex, isPublic, offered, markupSpot, markupWord, calleeAt, builtinWord, builtinsOffered, scanProcessors, processorVars } = require('../members');

const page = readFileSync(new URL('./fixtures-html/python.vuka.html', import.meta.url), 'utf8');
const read = (text) => {
  const block = hostBlock(text);
  return memberIndex(block, shadow(text, block));
};

// The index: fields and methods at the class body's indentation, at their
// declarations' positions.
const index = read(page);
assert.equal(index.name, 'Counter');
const byName = Object.fromEntries(index.members.map((m) => [m.name, m]));
assert.deepEqual(Object.keys(byName), ['count', 'step', 'add', 'reset']);
assert.equal(byName.count.kind, 'field');
assert.equal(byName.count.detail, 'int');
assert.equal(byName.step.detail, 'vuka.Url[int]');
assert.equal(byName.add.kind, 'method');
assert.equal(byName.add.detail, '(n: int) -> None');
assert.deepEqual(byName.add.params, ['n: int']);
assert.equal(byName.reset.detail, '()');
for (const [name, needle] of [['count', 'count: int'], ['step', 'step: vuka'], ['add', 'add(self'], ['reset', 'reset(self']]) {
  assert.deepEqual(byName[name].page, position(page, page.indexOf(needle)), name);
  assert.deepEqual({ line: byName[name].line, character: byName[name].character }, byName[name].page, name);
}

// Lifecycle methods and underscored names are the class's own, never
// named from markup; nested, docstring and non-self names aren't members.
const full = `<script lang="python">
    import vuka

    class Helper:
        other: int = 1

    @vuka.live("/rooms/{room}", subscribe="room:{room}")
    class Room(vuka.Live):
        '''
        title: str
        def fake(self): ...
        '''
        room: vuka.Url[str] = "lobby"
        messages: list[str] = []
        _draft: str = ""
        limit = 50

        def mount(self):
            self.messages = []

        def key(self): return self.room
        def subscribe(self): ...
        def update(self): ...
        def info(self, msg): ...
        def unmount(self): ...

        def _trim(self):
            inner: int = 0

        async def post(self, text: str, *, pin: bool = False) -> None:
            self.messages.append(text)

        def react(
            self, emoji: str,
        ):
            pass

        @staticmethod
        def helper(x): ...
</script>
<ul>{messages}</ul>
`;
const room = read(full);
assert.equal(room.name, 'Room');
const names = room.members.map((m) => m.name);
assert.deepEqual(names, ['room', 'messages', '_draft', 'mount', 'key', 'subscribe', 'update', 'info', 'unmount', '_trim', 'post', 'react']);
assert.deepEqual(offered(room).map((m) => m.name), ['room', 'messages', 'post', 'react']);
assert.equal(isPublic(room.members.find((m) => m.name === '_draft')), false);
assert.equal(isPublic(room.members.find((m) => m.name === 'mount')), false);
const post = room.members.find((m) => m.name === 'post');
assert.deepEqual(post.params, ['text: str', '*', 'pin: bool = False']);
assert.equal(post.detail, '(text: str, *, pin: bool = False) -> None');
// The block is indented on the page: page columns are shifted back.
assert.deepEqual(post.page, position(full, full.indexOf('post(self')));
assert.equal(post.character, post.page.character - 4);
assert.deepEqual(room.members.find((m) => m.name === 'room').page, position(full, full.indexOf('room: vuka')));
// No class, no index; another file isn't a host page.
assert.equal(read('<script lang="python">\nimport vuka\n</script>\n<p/>'), null);
assert.equal(offered(null).length, 0);

// Markup positions: an identifier in a hole or an event value.
const markup = page.indexOf('<main');
const word = (needle, delta) => {
  const w = markupWord(page, page.indexOf(needle, markup) + delta);
  return w && `${w.kind}:${w.name}`;
};
assert.equal(word('{count}', 1), 'hole:count');
assert.equal(word('{count}', 3), 'hole:count');
assert.equal(word('{count}', 6), 'hole:count');
assert.equal(word('add(1)', 0), 'event:add');
assert.equal(word('add(1)', 2), 'event:add');
assert.equal(word('add(step)', 6), 'event:step');
assert.equal(word('{reset}', 3), 'event:reset');
assert.equal(word('+{step}', 3), 'hole:step');
const w = markupWord(page, page.indexOf('{count}', markup) + 2);
assert.equal(page.slice(w.start, w.end), 'count');
// Not in the block (the docstring's {count}), plain text, tag or attribute
// names, quoted values, nor the braces' outside.
assert.equal(markupWord(page, page.indexOf('{count}') + 2), null);
assert.equal(word('reset</button>', 1), null);
assert.equal(word('button onClick', 2), null);
assert.equal(word('onClick', 2), null);
assert.equal(word('class="counter"', 8), null);
assert.equal(word('class="count"', 8), null);
assert.equal(word('{count}', 0), null);
assert.equal(word('{count}</p>', 8), null);
assert.equal(word('+1', 1), null);
const more = `<script lang="python">
class Feed(vuka.Live):
    items: list[str] = []
</script>
<section>
  <!-- {items} -->
  <p title="{items}" data-x='a {items}'>{"items"} {item.items} {len(items)}</p>
  <Card label={items} {...items} onSelect={pick(items, 2)} />
  <style>.items { color: red }</style>
  if items {
    <p>{ items }</p>
  }
  <input value={ite
</section>
`;
const spot = (needle, delta = 2) => {
  const w = markupWord(more, more.indexOf(needle) + delta);
  return w && `${w.kind}:${w.name}`;
};
assert.equal(spot('{items} -->'), null);
assert.equal(spot('{items}"'), null);
assert.equal(spot('{items}\'>'), null);
assert.equal(spot('{"items"}', 3), null);
assert.equal(spot('items} {len'), null);
assert.equal(spot('len(items)', 6), 'hole:items');
assert.equal(spot('label={items}', 8), 'hole:items');
assert.equal(spot('{...items}', 6), 'hole:items');
assert.equal(spot('pick(items', 6), 'event:items');
assert.equal(spot('pick(items', 1), 'event:pick');
assert.equal(spot('.items {', 2), null);
assert.equal(spot('if items', 4), null);
assert.equal(spot('{ items }', 3), 'hole:items');
// Unfinished while it is being typed: the hole runs to the line's end.
assert.equal(spot('value={ite', 9), 'hole:ite');
assert.equal(markupWord(more, more.indexOf('{ items }') + 1).name, '');
assert.equal(markupSpot(more, more.indexOf('<section>')), null);

// The call an argument is in: its name and the argument's index.
const call = (needle, delta) => calleeAt(page, page.indexOf(needle, markup) + delta);
assert.deepEqual(call('add(1)', 4), { name: 'add', start: page.indexOf('add(1)'), active: 0 });
assert.deepEqual(calleeAt(more, more.indexOf('pick(items, 2)') + 12), { name: 'pick', start: more.indexOf('pick('), active: 1 });
assert.deepEqual(calleeAt(more, more.indexOf('pick(items, 2)') + 6), { name: 'pick', start: more.indexOf('pick('), active: 0 });
assert.equal(calleeAt(more, more.indexOf('len(items)') + 5).name, 'len');
assert.equal(call('reset}', 2), null);
assert.equal(call('{count}', 2), null);

// The engine's built-in ctx: offered where markup computes — holes, event
// values, if and for heads — and its members after ctx.
const ctxPage = `<script lang="python">
class Nav(vuka.Live):
    n: int = 0
</script>
<nav>
  if ctx.us {
    <span>{ctx.user.name} {ct}</span>
  } else if ctx. {
    <a href="/login">ctx.user</a>
  }
  <button disabled={!ctx.can("x")} onClick={go(ctx.)}>go</button>
  <p>{user.ctx.}</p>
</nav>
`;
const bw = (needle, delta) => {
  const w = builtinWord(ctxPage, ctxPage.indexOf(needle) + delta);
  return w && `${w.of}|${w.name}`;
};
assert.equal(bw('ctx.us {', 6), 'ctx|us');
assert.equal(bw('ctx.us {', 2), '|ctx');
assert.equal(bw('{ctx.user.name}', 7), 'ctx|user');
assert.equal(bw('{ctx.user.name}', 12), null); // a member of the record: the host's to know
assert.equal(bw('{ct}', 3), '|ct');
assert.equal(bw('if ctx. {', 7), 'ctx|');
assert.equal(bw('ctx.can("x")', 6), 'ctx|can');
assert.equal(bw('go(ctx.)', 7), 'ctx|');
assert.equal(bw('user.ctx.}', 9), null);
assert.equal(bw('>ctx.user</a>', 5), null); // text
assert.equal(bw('class Nav', 2), null); // the block
assert.deepEqual(builtinsOffered(builtinWord(ctxPage, ctxPage.indexOf('{ct}') + 3)).map((b) => b.name), ['ctx']);
const ms = builtinsOffered(builtinWord(ctxPage, ctxPage.indexOf('if ctx. {') + 7));
assert.deepEqual(ms.map((b) => b.name), ['user', 'can']);
assert.equal(ms[1].snippet, 'can("$1")');
assert.ok(ms.every((m) => m.doc && m.detail));
assert.deepEqual(builtinsOffered(null), []);

// The app's context processors: read from its Python modules, offered
// beside ctx, and after a processor's name its fields when its return type
// says them.
const procs = scanProcessors(`import dataclasses
from typing import TypedDict
import vuka
from vuka import context_processor

@dataclasses.dataclass
class Site:
    title: str
    year: int = 2026

class Cart(TypedDict, total=False):
    count: int
    total: float

@vuka.context_processor
def site() -> Site:
    return Site(title="Shop")

@vuka.context_processor("cart")
async def cart_count(ctx: vuka.Context,
                     carts: "Carts") -> Cart:
    return {"count": 0}

@context_processor(name="prefs", personal=False)
def preferences() -> dict:
    return {}

@vuka.context_processor
def year():
    return 2026

@vuka.context_processor
def other() -> Elsewhere:
    ...

def helper():
    pass
`);
assert.deepEqual(procs.map((p) => [p.name, p.fields]), [
  ['site', ['title', 'year']],
  ['cart', ['count', 'total']],
  ['prefs', null],
  ['year', null],
  ['other', null],
]);
assert.deepEqual(scanProcessors('def site():\n    pass\n'), []);
const vars = processorVars(procs.concat([{ name: 'site', fields: [] }, { name: 'ctx', fields: ['x'] }]));
assert.deepEqual(Object.keys(vars), ['site', 'cart', 'prefs', 'year', 'other']);
assert.deepEqual(vars.site.fields, ['title', 'year']); // the first declaration
const procPage = `<script lang="python">
class Shop(vuka.Live):
    n: int = 0
</script>
<main>
  <h1>{site.ti} {sit}</h1>
  if cart. {
    <b>{prefs.x}</b>
  }
  <p>{ctx.us}</p>
</main>
`;
const pw = (needle, delta) => {
  const w = builtinWord(procPage, procPage.indexOf(needle) + delta, vars);
  return w && `${w.of}|${w.name}`;
};
assert.equal(pw('{site.ti}', 8), 'site|ti');
assert.equal(pw('{sit}', 4), '|sit');
assert.equal(pw('if cart. {', 8), 'cart|');
assert.equal(pw('{prefs.x}', 8), null); // fields not known: nothing to offer
assert.equal(pw('{ctx.us}', 7), 'ctx|us');
assert.equal(builtinWord(procPage, procPage.indexOf('{site.ti}') + 8), null); // no processors told
const offeredNames = builtinsOffered(builtinWord(procPage, procPage.indexOf('{sit}') + 4, vars), vars);
assert.deepEqual(offeredNames.map((b) => b.name), ['ctx', 'site', 'cart', 'prefs', 'year', 'other']);
assert.ok(offeredNames.every((b) => b.kind === 'variable' && b.detail && b.doc));
assert.match(offeredNames[1].doc, /`title`, `year`/);
assert.match(offeredNames[3].doc, /aren't known/);
const fields = builtinsOffered(builtinWord(procPage, procPage.indexOf('if cart. {') + 8, vars), vars);
assert.deepEqual(fields.map((f) => [f.name, f.kind, f.detail]), [['count', 'field', 'Cart.count'], ['total', 'field', 'Cart.total']]);
assert.deepEqual(builtinsOffered(builtinWord(procPage, procPage.indexOf('{ctx.us}') + 7, vars), vars).map((m) => m.name), ['user', 'can']);

console.log('members: ok');
