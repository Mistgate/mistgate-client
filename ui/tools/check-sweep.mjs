// What this checks: the checks in a browser take away the profiles that checks cut off have left, those older than a day, and nothing else
// of the folder for temporary files. No browser is needed: node tools/check-sweep.mjs
import assert from 'node:assert/strict';
import { lutimesSync, mkdirSync, mkdtempSync, readdirSync, rmSync, symlinkSync, utimesSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { sweep } from './browser.mjs';

const dir = mkdtempSync(join(tmpdir(), 'mg-sweep-'));
try {
  const age = (name, hours) => { const t = Date.now() / 1000 - hours * 3600; utimesSync(join(dir, name), t, t); };
  const folder = (name, hours) => { mkdirSync(join(dir, name, 'Default'), { recursive: true }); writeFileSync(join(dir, name, 'Default', 'x'), 'x'); age(name, hours); };
  folder('mg-check-OldOne', 25); // has to go
  folder('mg-check-NewOne', 23);
  folder('mg-check-notes', 999); // mkdtemp adds six letters or digits
  folder('mg-check-results', 999);
  folder('mg-check-my-own', 999);
  folder('my-mg-check-OldOne', 999);
  folder('other', 999);
  writeFileSync(join(dir, 'mg-check-AFile1'), 'x'); age('mg-check-AFile1', 999);
  folder('aim', 999);
  symlinkSync(join(dir, 'aim'), join(dir, 'mg-check-ALink1'), 'junction');
  lutimesSync(join(dir, 'mg-check-ALink1'), 1, 1);
  const before = readdirSync(dir);
  sweep(dir);
  assert.deepEqual(readdirSync(dir), before.filter((name) => name !== 'mg-check-OldOne'));
  assert.deepEqual(readdirSync(join(dir, 'aim', 'Default')), ['x'], 'what a link leads to is not touched');
} finally { rmSync(dir, { recursive: true, force: true }); }
console.log('old profiles of the checks are taken away, and nothing else');
