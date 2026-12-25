// Rust writes the full paths of the sources into the program (they are in the texts of its panics), and those name the
// Windows account of whoever built it. rustEnv() is the environment for cargo that leaves them out; run as a program, this
// looks into what was built: nothing that people get may name this home folder or this copy of the repository.
import { existsSync, readFileSync, realpathSync } from 'node:fs';
import { homedir } from 'node:os';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const ui = join(dirname(fileURLToPath(import.meta.url)), '..');
// cargo and rustup may live outside the home folder; the last one that fits a path renames it
const hidden = [[homedir(), '~'], [process.env.CARGO_HOME, 'cargo'], [process.env.RUSTUP_HOME, 'rustup'], [resolve(ui, '..'), 'mistgate']]
  .filter(([path]) => path).map(([path, name]) => [resolve(path), name]);

export function rustEnv() {
  // the encoded form takes paths with spaces; cargo reads it instead of RUSTFLAGS, so what is set there goes along;
  // the rustflags of a cargo config.toml do not, the repository has none
  const own = process.env.CARGO_ENCODED_RUSTFLAGS?.split('\x1f') ?? process.env.RUSTFLAGS?.split(/\s+/) ?? [];
  const flags = [...own.filter(Boolean), ...hidden.map(([path, name]) => `--remap-path-prefix=${path}=${name}`)];
  return { ...process.env, CARGO_ENCODED_RUSTFLAGS: flags.join('\x1f') };
}

// The first hidden path in a file, whatever its slashes and the case of its Latin letters, one byte or two to a letter.
// The drive is left off, but for a folder right on it: "/mistgate-client" alone is in the address of the updates as well.
const lower = (text) => text.replace(/[A-Z]+/g, (letters) => letters.toLowerCase());
export function homePath(bytes) {
  const text = lower(bytes.toString('latin1'));
  const forms = { utf8: text.replace(/\\+/g, '/'), utf16le: text.replace(/(?:\\\0)+/g, '/\0') };
  for (const [path] of hidden) {
    const slashed = path.replaceAll('\\', '/');
    const plain = slashed.split('/').length > 2 ? slashed.replace(/^[a-z]:/i, '') : slashed;
    for (const [form, where] of Object.entries(forms)) {
      const needle = lower(Buffer.from(plain, form).toString('latin1'));
      for (let at = where.indexOf(needle); at >= 0; at = where.indexOf(needle, at + 1)) {
        if (!/[a-z0-9_-]/.test(where[at + needle.length] ?? '')) return path; // not a longer name that begins the same
      }
    }
  }
  return '';
}

const run = process.argv[1]; // not always a file: node -e
if (run && existsSync(run) && realpathSync(run) === realpathSync(fileURLToPath(import.meta.url))) { // it may be run through a link
  for (const form of ['utf8', 'utf16le']) {
    if (!homePath(Buffer.from(`x${homedir()}/.cargo/registry`, form))) throw new Error('the check does not see a path it is given');
  }
  // the installer is packed: the programs that went into it are looked at
  const tauri = join(ui, 'src-tauri');
  const built = process.platform === 'win32'
    ? ['target/release/mistgate.exe', 'target/setup/release/mistgate.exe', 'bin/mistgate-clientd.exe']
    : ['target/release/mistgate', 'bin/mistgate-clientd'];
  const bad = built.map((file) => [file, homePath(readFileSync(join(tauri, file)))]).filter(([, path]) => path);
  for (const [file, path] of bad) console.error(`${file} names a folder of this machine: ${path}`);
  if (bad.length) process.exit(1);
  console.log('no path of this machine in', built.map((file) => basename(file)).join(', '));
}
