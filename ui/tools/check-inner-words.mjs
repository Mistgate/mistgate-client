// What this checks: a translation changes what a person reads and nothing else. A code of the app ('auto'), a key of a
// table ("ms", the Microsoft tile) or a class of the styles ('now') that was translated with the text breaks its place
// without a word. So every single lower-case word in quotes in the English screen's logic must be in the other
// languages as many times, and their templates must have the same classes and holes in the same order.
// Run: node tools/check-inner-words.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// English words of this look that a person does read, and how many times: translated on purpose
const READ = {
  Main: { h: 1, min: 1, slow: 2, unavailable: 2, via: 2, direct: 1, devices: 1, servers: 2, protocols: 1 },
  Routes: { updating: 1, entries: 1, duplicates: 1, 'en-US': 1 },
  Tray: { h: 1, min: 1 },
  Settings: { and: 1, address: 1, addresses: 1, en: 1 },
};
const count = (logic) => {
  const n = {};
  for (const [, a, b] of logic.matchAll(/'((?:[^'\\\n]|\\.)*)'|"((?:[^"\\\n]|\\.)*)"/g)) {
    const w = (a ?? b).trim();
    if (/^[a-z][\w-]*$/.test(w)) n[w] = (n[w] ?? 0) + 1;
  }
  return n;
};
const marks = (html) => html.match(/class="[^"]*"|\{\{[^}]*\}\}/g).map((x) => x.replace(/\s+/g, ' '));

const wrong = [];
for (const [screen, read] of Object.entries(READ)) {
  const file = (lang, ext) => readFileSync(new URL(`../src/screens/${lang}/${screen}.${ext}`, import.meta.url), 'utf8');
  const en = count(file('en', 'logic.js')), enMarks = marks(file('en', 'html'));
  for (const lang of ['ru', 'tr', 'zh', 'fa']) {
    const n = count(file(lang, 'logic.js'));
    for (const [w, k] of Object.entries(en)) if ((n[w] ?? 0) < k - (read[w] ?? 0)) wrong.push(`${lang}/${screen}.logic.js: '${w}' is there ${n[w] ?? 0} times, not ${k - (read[w] ?? 0)}`);
    const m = marks(file(lang, 'html')), i = enMarks.findIndex((x, j) => x !== m[j]);
    if (i >= 0 || m.length !== enMarks.length) wrong.push(`${lang}/${screen}.html: ${m[i] ?? 'more or fewer marks'} in place of ${enMarks[i]}`);
  }
}
assert.deepEqual(wrong, [], 'an inner word was translated (or a new word that a person reads is not in READ)');
console.log('inner words: the same in every language on', Object.keys(READ).join(', '));
