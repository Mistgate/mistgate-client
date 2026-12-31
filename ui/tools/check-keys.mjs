// What this checks: Ctrl+K takes the cursor to the search in every layout, by the letter or by the key's place, and nothing
// else does. The real press on Home is in check-hide.mjs. Run: node --experimental-strip-types tools/check-keys.mjs
import assert from 'node:assert/strict';
import { withCtrl } from '../src/keys.ts';

const press = (key, code, more = {}) => withCtrl({ key, code, ctrlKey: true, shiftKey: false, altKey: false, metaKey: false, isComposing: false, getModifierState: (x) => x === more.types, ...more }, 'k');
for (const [layout, key, code] of [
  ['English', 'k', 'KeyK'], ['English, Caps Lock', 'K', 'KeyK'], ['Russian', 'л', 'KeyK'], ['Farsi', 'ن', 'KeyK'], ['Turkish', 'k', 'KeyK'],
  ['Dvorak', 'k', 'KeyV'],
]) assert.ok(press(key, code), layout);
for (const [what, key, code, more] of [
  ['Dvorak: T stands in the place of K', 't', 'KeyK'], ['a Turkish letter on another key', 'ş', 'Semicolon'], ['a letter with a mark in the place of K', 'ł', 'KeyK'], ['a Russian letter on another key', 'м', 'KeyV'],
  ['no Ctrl', 'k', 'KeyK', { ctrlKey: false }], ['Shift', 'K', 'KeyK', { shiftKey: true }], ['Alt', 'л', 'KeyK', { altKey: true }], ['AltGr, which types', 'л', 'KeyK', { types: 'AltGraph' }], ['a word being typed', 'Process', 'KeyK'], ['the same, with the letter', 'k', 'KeyK', { isComposing: true }], ['Win', 'k', 'KeyK', { metaKey: true }],
]) assert.ok(!press(key, code, more), what);
console.log('Ctrl+K: by the letter, or by the place where the layout has no such letter');
