import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
const require = createRequire(import.meta.url);
const { createResolver, isNative, readBytes } = require('../resolve');

// A fake exec: the login shell finds vuka in /opt/bin, `vuka version` says
// v2.12.0; every run is counted.
function fake() {
  const runs = [];
  const exec = async (file, args) => {
    runs.push([file, ...args].join(' '));
    await new Promise((r) => setTimeout(r, 5));
    if (file === '/bin/zsh') {
      if (args[3] === 'vuka') return '/opt/bin/vuka\n';
      throw new Error('not found');
    }
    if (args[0] === 'version') {
      if (file === '/opt/bin/vuka') return 'vuka v2.12.0\n';
      throw new Error('no such file');
    }
    throw new Error('unexpected ' + file);
  };
  const tools = createResolver({ exec, exists: () => false, env: { SHELL: '/bin/zsh' }, platform: 'darwin', homedir: '/home/u' });
  return { tools, runs };
}

{
  // Activation asks for the path from several places at once and for the
  // version twice (the server's flags, the status item): one shell, one
  // `vuka version`.
  const { tools, runs } = fake();
  const paths = await Promise.all([tools.command(undefined, 'vuka'), tools.command('', 'vuka'), tools.command('vuka', 'vuka')]);
  assert.deepEqual(paths, ['/opt/bin/vuka', '/opt/bin/vuka', '/opt/bin/vuka']);
  const versions = await Promise.all([tools.version(paths[0]), tools.version(paths[1])]);
  assert.deepEqual(versions, ['vuka v2.12.0\n', 'vuka v2.12.0\n']);
  assert.deepEqual(runs, ['/bin/zsh -lc command -v -- "$1" sh vuka', '/opt/bin/vuka version']);

  // An absolute vuka.path is used as it is, its version read once.
  assert.equal(await tools.command('/usr/local/bin/vuka', 'vuka'), '/usr/local/bin/vuka');
  assert.equal(await tools.version('/usr/local/bin/vuka'), '');
  assert.equal(await tools.version('/usr/local/bin/vuka'), '');
  assert.equal(runs.length, 3);

  // A tool nowhere is undefined, and the setting's name is the command.
  assert.equal(await tools.findTool('templ'), undefined);
  assert.equal(await tools.command('vuka-dev', 'vuka'), 'vuka-dev');

  // Reset (vuka.path changed, or a restart): looked up again.
  runs.length = 0;
  tools.reset();
  assert.equal(await tools.command(undefined, 'vuka'), '/opt/bin/vuka');
  assert.equal(await tools.version('/opt/bin/vuka'), 'vuka v2.12.0\n');
  assert.equal(runs.length, 2);
}

{
  // Off the shell's PATH: $GOBIN, $GOPATH/bin, ~/go/bin.
  const tools = createResolver({
    exec: async () => {
      throw new Error('no shell');
    },
    exists: (p) => p === '/home/u/go/bin/vuka',
    env: {},
    platform: 'linux',
    homedir: '/home/u',
  });
  assert.equal(await tools.command(undefined, 'vuka'), '/home/u/go/bin/vuka');
}

// File contents for the gopls link's target: binaries by their magic, the
// vuka Python package's command (a #! script, or pip's Windows launcher).
const bin = (hex) => ({ head: Buffer.from(hex + '00'.repeat(60), 'hex'), tail: Buffer.alloc(0) });
const script = (text) => ({ head: Buffer.from(text), tail: Buffer.alloc(0) });
const elf = bin('7f454c46');
const macho = bin('cffaedfe');
const pipScript = script('#!/Library/Frameworks/Python.framework/Versions/3.15/bin/python3.15\nimport sys\nfrom vuka._cli import main\nsys.exit(main())\n');

{
  assert.ok(isNative(elf));
  assert.ok(isNative(macho));
  assert.ok(isNative(bin('cafebabe'))); // universal
  assert.ok(isNative(bin('4d5a9000'))); // PE
  assert.ok(!isNative(pipScript));
  assert.ok(!isNative(script('#!/bin/sh\nexec vuka "$@"\n')));
  assert.ok(!isNative({ head: Buffer.from('MZ' + '\0'.repeat(100)), tail: Buffer.from('PK...from vuka._cli import main') }));
  assert.ok(!isNative(undefined));
  assert.ok(!isNative(bin('')));
}

// native: a fake machine whose login shell has the pip command's directory
// before ~/go/bin (the vuka Python package installed system-wide).
function machine(files, { pythonSays } = {}) {
  const runs = [];
  const exec = async (file, args) => {
    runs.push([file, ...args].join(' '));
    if (file === '/bin/zsh' && args[1] === 'printf "%s" "$PATH"') {
      return '/Library/Frameworks/Python.framework/Versions/3.15/bin:/usr/bin:/home/u/go/bin';
    }
    if (args[0] === '-c' && pythonSays) {
      return pythonSays + '\n';
    }
    throw new Error('unexpected ' + file);
  };
  const tools = createResolver({
    exec,
    exists: (f) => f in files,
    read: (f) => files[f],
    env: { SHELL: '/bin/zsh' },
    platform: 'darwin',
    homedir: '/home/u',
  });
  return { tools, runs };
}

const pipVuka = '/Library/Frameworks/Python.framework/Versions/3.15/bin/vuka';

{
  // The pip command comes first on PATH: skipped, the Go-built vuka after it wins.
  const { tools } = machine({ [pipVuka]: pipScript, '/home/u/go/bin/vuka': macho });
  assert.equal(await tools.native(undefined, 'vuka'), '/home/u/go/bin/vuka');
  // vuka.path naming the script is skipped too; naming a binary, it is used.
  assert.equal(await tools.native(pipVuka, 'vuka'), '/home/u/go/bin/vuka');
  const own = machine({ '/opt/vuka/vuka': elf, '/home/u/go/bin/vuka': macho });
  assert.equal(await own.tools.native('/opt/vuka/vuka', 'vuka'), '/opt/vuka/vuka');
}

{
  // Only the pip command: its Python names the binary its wheel bundles.
  const bundled = '/Library/Frameworks/Python.framework/Versions/3.15/lib/python3.15/site-packages/vuka/_bin/vuka';
  const { tools, runs } = machine({ [pipVuka]: pipScript, [bundled]: macho }, { pythonSays: bundled });
  assert.equal(await tools.native(undefined, 'vuka'), bundled);
  assert.ok(runs.some((r) => r.startsWith('/Library/Frameworks/Python.framework/Versions/3.15/bin/python3.15 -c ')));
  // Asked once; a reset asks again.
  await tools.native(undefined, 'vuka');
  assert.equal(runs.length, 2);
  tools.reset();
  await tools.native(undefined, 'vuka');
  assert.equal(runs.length, 4);
}

{
  // pip's /bin/sh form for long interpreter paths names its Python on the exec line.
  const long = script("#!/bin/sh\n'''exec' \"/very/long/venv/bin/python3\" \"$0\" \"$@\"\n' '''\nfrom vuka._cli import main\n");
  const bundled = '/very/long/venv/lib/python3.12/site-packages/vuka/_bin/vuka';
  const { tools, runs } = machine({ [pipVuka]: long, [bundled]: elf }, { pythonSays: bundled });
  assert.equal(await tools.native(undefined, 'vuka'), bundled);
  assert.ok(runs.some((r) => r.startsWith('/very/long/venv/bin/python3 -c ')));
}

{
  // No binary anywhere, and a Python that names only a script: no link target.
  const { tools } = machine({ [pipVuka]: pipScript }, { pythonSays: pipVuka });
  assert.equal(await tools.native(undefined, 'vuka'), undefined);
}

{
  // readBytes reads a real file's head and tail.
  const fs = await import('node:fs');
  const os = await import('node:os');
  const path = await import('node:path');
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'vuka-resolve-'));
  const sh = path.join(dir, 'vuka');
  fs.writeFileSync(sh, '#!/bin/sh\n');
  assert.ok(!isNative(readBytes(sh)));
  assert.ok(isNative(readBytes(process.execPath)), 'node itself is a native binary');
  assert.equal(readBytes(path.join(dir, 'missing')), undefined);
  fs.rmSync(dir, { recursive: true });
}

// The extension runs nothing synchronously.
const src = (await import('node:fs')).readFileSync(new URL('../extension.js', import.meta.url), 'utf8');
assert.ok(!/execFileSync|spawnSync/.test(src), 'extension.js runs a command synchronously');
console.log('resolve tests passed');
