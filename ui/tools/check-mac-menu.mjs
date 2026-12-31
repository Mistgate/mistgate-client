// What this checks: the words of the Mac's menu go to the shell as a bare list, and each lands on the item of its number.
// So every language has a word for each item, no longer than the shell takes, the English list is the shell's own, and the shell
// has its items in the order of their names.
// And the Mac's windows are those of tauri.conf.json, but for the system's own frame around the main one: Tauri takes the list whole.
// Run: node --experimental-strip-types tools/check-mac-menu.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const read = (file) => readFileSync(new URL(file, import.meta.url), 'utf8');
const rust = read('../src-tauri/src/mac.rs'), shell = JSON.parse(`[${rust.match(/const WORDS: \[&str; \d+\] = \[([\s\S]*?)\];/)[1].trim().replace(/,$/, '')}]`);
const table = read('../src/mac-menu.ts').match(/const WORDS[^=]*= (\{[\s\S]*?\n\});/)[1];
const { default: words } = await import('data:text/javascript;charset=utf-8,' + encodeURIComponent('export default ' + table));
assert.deepEqual(Object.keys(words).sort(), ['en', 'fa', 'ru', 'tr', 'zh']);
assert.deepEqual(words.en, shell, 'the window and the shell do not have the same items in the same order');
const named = rust.match(/let \[([^\]]*)\] = WORDS;/)[1].split(/,\s*/), items = [...rust.match(/AppMenu\(vec!\[([\s\S]*?)\]\)/)[1].matchAll(/\((\w+)\)/g)].map((m) => m[1]);
assert.deepEqual(items, named, 'a word would land on another item');
for (const [lang, list] of Object.entries(words)) {
  assert.equal(list.length, shell.length, lang + ': not a word for each item');
  for (const w of list) assert.ok(w && [...w].length <= 48, `${lang}: "${w}" does not fit`);
  assert.equal(new Set(list).size, list.length, lang + ': two items have the same word');
}
const windows = (file) => JSON.parse(read(`../src-tauri/${file}`)).app.windows;
const [main, ...others] = windows('tauri.conf.json');
assert.deepEqual(windows('tauri.macos.conf.json'), [{ ...main, decorations: true, transparent: false, shadow: true, backgroundColor: '#0d0d10', titleBarStyle: 'Overlay', hiddenTitle: true, trafficLightPosition: { x: 10, y: 20 } }, ...others], 'the windows of a Mac');
console.log('the menu of a Mac:', shell.length, 'items in', Object.keys(words).length, 'languages');
