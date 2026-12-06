// Finding the tools the extension runs, without holding up the editor: a
// login shell finds a command on the PATH the user's shell has (VS Code
// started from the Dock has a short one, without ~/go/bin), and that takes
// a while. Each answer is kept: a command's path until the setting naming
// it changes, the output of `vuka version` until the path does.

const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFile } = require('child_process');

// run is execFile as a promise of its stdout; it rejects on an error.
function run(file, args, options) {
  return new Promise((resolve, reject) => {
    execFile(file, args, { encoding: 'utf8', ...options }, (err, stdout) => (err ? reject(err) : resolve(stdout)));
  });
}

// readBytes is a file's first and last n bytes, undefined when it can't
// be read.
function readBytes(file, n = 4096) {
  let fd;
  try {
    fd = fs.openSync(file, 'r');
    const size = fs.fstatSync(fd).size;
    const head = Buffer.alloc(Math.min(n, size));
    fs.readSync(fd, head, 0, head.length, 0);
    const tail = Buffer.alloc(Math.min(n, Math.max(size - n, 0)));
    fs.readSync(fd, tail, 0, tail.length, size - tail.length);
    return { head, tail };
  } catch (_) {
    return undefined;
  } finally {
    if (fd !== undefined) fs.closeSync(fd);
  }
}

// isNative reports whether bytes ({head, tail}) are a Mach-O, ELF or PE
// executable rather than a script, and not the vuka Python package's
// command (pip's Windows launcher is an .exe carrying its script at the end).
function isNative(bytes) {
  if (!bytes || bytes.head.length < 4) {
    return false;
  }
  const h = bytes.head;
  const magic = h.readUInt32BE(0);
  const native =
    magic === 0x7f454c46 || // ELF
    [0xfeedface, 0xfeedfacf, 0xcefaedfe, 0xcffaedfe, 0xcafebabe].includes(magic) || // Mach-O, universal
    (h[0] === 0x4d && h[1] === 0x5a); // PE
  return native && !h.includes('vuka._cli') && !bytes.tail.includes('vuka._cli');
}

// pythonOf is the interpreter a pip-written script runs: its #! line, or
// the exec line of the /bin/sh form pip writes for long paths.
function pythonOf(bytes) {
  const text = bytes ? bytes.head.toString('latin1', 0, Math.min(bytes.head.length, 1024)) : '';
  const m = /^#!(\S*python[\w.]*)\s*$/m.exec(text) || /^'''exec' "([^"]+)"/m.exec(text);
  return m ? m[1] : undefined;
}

// createResolver makes a resolver; the options replace what it runs and
// reads, for tests.
function createResolver({
  exec = run,
  exists = fs.existsSync,
  read = readBytes,
  env = process.env,
  platform = process.platform,
  homedir = os.homedir(),
} = {}) {
  const p = platform === 'win32' ? path.win32 : path.posix;
  const tools = new Map(); // name → Promise<absolute path | undefined>
  const natives = new Map(); // setting + name → Promise<absolute path | undefined>
  const versions = new Map(); // command → Promise<`vuka version`'s output, '' when it fails>

  // lookup is a command's absolute path: on the login shell's PATH, else
  // in $GOBIN, $GOPATH/bin or ~/go/bin; undefined when it's nowhere.
  async function lookup(name) {
    const win = platform === 'win32';
    try {
      const out = win
        ? (await exec('where', [name], {})).split(/\r?\n/)[0].trim()
        : (await exec(env.SHELL || '/bin/sh', ['-lc', 'command -v -- "$1"', 'sh', name], {})).trim();
      if (out && p.isAbsolute(out)) {
        return out;
      }
    } catch (_) {}
    const exe = win ? name + '.exe' : name;
    const candidates = [env.GOBIN, p.join(env.GOPATH || p.join(homedir, 'go'), 'bin'), p.join(homedir, 'go', 'bin')];
    for (const dir of candidates) {
      if (dir && exists(p.join(dir, exe))) {
        return p.join(dir, exe);
      }
    }
    return undefined;
  }

  // findTool is lookup's answer for name, looked up once.
  function findTool(name) {
    if (!tools.has(name)) {
      tools.set(name, lookup(name));
    }
    return tools.get(name);
  }

  // pathDirs is the login shell's PATH (the process's on Windows).
  async function pathDirs() {
    let list = env.PATH || env.Path || '';
    if (platform !== 'win32') {
      try {
        list = (await exec(env.SHELL || '/bin/sh', ['-lc', 'printf "%s" "$PATH"'], {})) || list;
      } catch (_) {}
    }
    return list.split(platform === 'win32' ? ';' : ':').filter((d) => d && p.isAbsolute(d));
  }

  // lookupNative is the executable a link can point at: the setting's path
  // when it is a binary, else the first binary named name on PATH, else in
  // $GOBIN, $GOPATH/bin or ~/go/bin — never a script, such as the command
  // the vuka Python package puts on PATH. With only that command, the binary
  // its Python install bundles.
  async function lookupNative(configured, name) {
    const exe = platform === 'win32' ? name + '.exe' : name;
    const candidates = configured && p.isAbsolute(configured) ? [configured] : [];
    const goBins = [env.GOBIN, p.join(env.GOPATH || p.join(homedir, 'go'), 'bin'), p.join(homedir, 'go', 'bin')];
    for (const dir of [...(await pathDirs()), ...goBins.filter(Boolean)]) {
      candidates.push(p.join(dir, exe));
    }
    const pythons = [];
    for (const c of candidates) {
      if (!exists(c)) {
        continue;
      }
      const bytes = read(c);
      if (isNative(bytes)) {
        return c;
      }
      const python = pythonOf(bytes);
      if (python && !pythons.includes(python)) {
        pythons.push(python);
      }
    }
    for (const python of pythons) {
      try {
        const out = (await exec(python, ['-c', bundledVuka], { timeout: 5000 })).trim();
        if (p.isAbsolute(out) && isNative(read(out))) {
          return out;
        }
      } catch (_) {}
    }
    return undefined;
  }

  // native is lookupNative's answer, looked up once per setting.
  function native(configured, name) {
    const key = `${configured || ''}\0${name}`;
    if (!natives.has(key)) {
      natives.set(key, lookupNative(configured, name));
    }
    return natives.get(key);
  }

  // command is the binary the setting names (configured, default name):
  // an absolute path as it is, else where findTool finds it, else the name.
  async function command(configured, name) {
    const want = configured || name;
    if (p.isAbsolute(want)) {
      return want;
    }
    return (await findTool(want)) || want;
  }

  // version is `<command> version`'s output, '' when it can't be run.
  function version(cmd) {
    if (!versions.has(cmd)) {
      versions.set(cmd, exec(cmd, ['version'], { timeout: 5000 }).catch(() => ''));
    }
    return versions.get(cmd);
  }

  // reset forgets every answer: the tools may have been installed or
  // updated since.
  function reset() {
    tools.clear();
    natives.clear();
    versions.clear();
  }

  return { findTool, command, native, version, reset };
}

// bundledVuka asks a Python with the vuka package installed for the binary
// its command runs (the platform wheel's own, else what its lookup finds).
const bundledVuka = 'import vuka._run as r; print(r._binary(r.VUKA_ENV, None, "vuka"))';

module.exports = { createResolver, isNative, readBytes };
