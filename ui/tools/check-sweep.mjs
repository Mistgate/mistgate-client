// What this checks: the checks in a browser take away the profiles that checks cut off have left, those older than a day, and nothing else
// of the folder for temporary files. No browser is needed: node tools/check-sweep.mjs
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { lutimesSync, mkdirSync, mkdtempSync, readdirSync, rmSync, symlinkSync, utimesSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { newProfile } from './browser.mjs';

const dir = mkdtempSync(join(tmpdir(), 'mg-sweep-'));
try {
  const age = (name, hours) => { const t = Date.now() / 1000 - hours * 3600; utimesSync(join(dir, name), t, t); };
  const folder = (name, hours) => { mkdirSync(join(dir, name, 'Default'), { recursive: true }); writeFileSync(join(dir, name, 'Default', 'x'), 'x'); age(name, hours); };
  const old = newProfile(dir).slice(dir.length + 1), young = newProfile(dir).slice(dir.length + 1), name = old.slice(0, -6);
  folder(old, 25); // has to go
  folder(young, 23);
  for (const other of ['mg-check-backup', 'mg-check-browser', 'my-' + old, 'other']) folder(other, 999);
  writeFileSync(join(dir, name + 'AFile1'), 'x'); age(name + 'AFile1', 999);
  folder('aim', 999);
  symlinkSync(join(dir, 'aim'), join(dir, name + 'ALink1'), 'junction');
  lutimesSync(join(dir, name + 'ALink1'), 1, 1);
  const before = readdirSync(dir), made = newProfile(dir).slice(dir.length + 1);
  assert.deepEqual(readdirSync(dir).filter((x) => x !== made), before.filter((x) => x !== old));
  assert.deepEqual(readdirSync(join(dir, 'aim', 'Default')), ['x'], 'what a link leads to is not touched');
  // one that cannot be removed: the check goes on. On Windows a folder that a program works in is such a one
  if (process.platform === 'win32') {
    folder(old, 25);
    const busy = spawn(process.execPath, ['-e', 'console.log(1); setInterval(() => {}, 1000)'], { cwd: join(dir, old), stdio: ['ignore', 'pipe', 'ignore'] }), gone = once(busy, 'exit');
    try { await once(busy.stdout, 'data'); age(old, 25); newProfile(dir); assert.ok(readdirSync(dir).includes(old), 'it could be removed: this proves nothing'); }
    finally { busy.kill(); await gone; }
  }
} finally { rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 }); }
console.log('old profiles of the checks are taken away, and nothing else');
