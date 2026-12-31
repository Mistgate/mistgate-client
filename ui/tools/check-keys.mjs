// What this checks: Ctrl+K (Command+K on a Mac) takes the cursor to the search in every layout, by the letter or by the key's place, and nothing
// else does. The real press on Home is in check-hide.mjs. Run: node --experimental-strip-types tools/check-keys.mjs
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

// both builds, one after the other
registerHooks({ resolve: (name, from, next) => next(name === './platform' ? `./platform.ts?${globalThis.__MAC__}` : name, from) });
for (globalThis.__MAC__ of [false, true]) {
  const { withCtrl } = await import(`../src/keys.ts?${globalThis.__MAC__}`), OWN = __MAC__ ? 'metaKey' : 'ctrlKey', OTHER = __MAC__ ? 'ctrlKey' : 'metaKey';
  const press = (key, code, more = {}) => withCtrl({ key, code, shiftKey: false, altKey: false, [OWN]: true, [OTHER]: false, isComposing: false, getModifierState: (x) => x === more.types, ...more }, 'k');
  for (const [layout, key, code] of [
    ['English', 'k', 'KeyK'], ['English, Caps Lock', 'K', 'KeyK'], ['Russian', 'л', 'KeyK'], ['Farsi', 'ن', 'KeyK'], ['Turkish', 'k', 'KeyK'],
    ['Dvorak', 'k', 'KeyV'],
  ]) assert.ok(press(key, code), layout);
  for (const [what, key, code, more] of [
    ['Dvorak: T stands in the place of K', 't', 'KeyK'], ['a Turkish letter on another key', 'ş', 'Semicolon'], ['a letter with a mark in the place of K', 'ł', 'KeyK'], ['a Russian letter on another key', 'м', 'KeyV'],
    ['the letter alone', 'k', 'KeyK', { [OWN]: false }], ['the key of the other system', 'k', 'KeyK', { [OWN]: false, [OTHER]: true }], ['Shift', 'K', 'KeyK', { shiftKey: true }], ['Alt', 'л', 'KeyK', { altKey: true }], ['AltGr, which types', 'л', 'KeyK', { types: 'AltGraph' }], ['a word being typed', 'Process', 'KeyK'], ['the same, with the letter', 'k', 'KeyK', { isComposing: true }], ['both', 'k', 'KeyK', { [OTHER]: true }],
  ]) assert.ok(!press(key, code, more), what);
}
console.log('Ctrl+K, on a Mac Command+K: by the letter, or by the place where the layout has no such letter');
