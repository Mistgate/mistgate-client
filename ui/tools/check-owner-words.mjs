// What this checks: the one who gives the VPN is "the VPN owner" and the one who brings the internet is "the internet
// provider" everywhere a person reads or hears it, in five languages: "can't reach the provider" read as "my internet is
// down". And no label or tooltip of a translation is left in English.
// Run: node tools/check-owner-words.mjs
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';

const read = (file) => readFileSync(new URL('../src/' + file, import.meta.url), 'utf8');
const SCREENS = ['Main', 'Bypass', 'Routes', 'RoutesBypass', 'Diag', 'Settings', 'Tray', 'Setup'];
// the old words; an administrator is only the one of Windows and its rights
const OLD = {
  en: /(?<!internet )provider|\badmin(?!istrator rights)/i, ru: /(?<!интернет-)провайдер|(?<!права? )админ/i,
  zh: /服务商|管理者|管理员(?!权限)/, fa: /ارائه‌دهنده|(?<!مجوز |دسترسی )مدیر(?!یت)/, tr: /(?<!internet )sağlayıcı|yönetici(?! izni)/i,
};
const FINE = [/mobile internet of your provider/, />Admin asks</]; // whose network it is, is said; a label of the design's own switcher
// the design's switchers of its states are not in the app; names are names
const DESIGN = /^(Prototype|Report|Subscription|Other|Tray) (states|context)$|^Installer steps$|^Theme$|^Notification and theme$|^[Mm]istgate$|^Video$|^Kill switch$|^[^A-Za-z]*(\{\{[^}]*\}\}[^A-Za-z]*)*$/;
// English that once stood in the translations, or that the English screens no longer say: a new import would bring it back
const LEFT = /'updating'|Flag of |Suggested from your traffic|Test (ping|speed) of all servers|Help find blocks: share|Add proxy /;
const labels = (html) => [...html.matchAll(/ (?:aria-label|title|placeholder|alt)="([^"]*)"/g)].map((m) => m[1]);
// texts of the logic: two words or more, with a small letter in them (not a class list: those have no capital)
const phrases = (code) => [...code.matchAll(/'((?:[^'\\\n]|\\.)*)'|"((?:[^"\\\n]|\\.)*)"/g)].map((m) => m[1] ?? m[2]).filter((t) => /^[A-Z][a-z’]+ [a-z’]+/.test(t));
const lower = (s) => s.toLocaleLowerCase('tr').replaceAll('ı̇', 'i');

const wrong = [], i18n = read('live-i18n.ts'), blocks = i18n.split(/^  (?=(?:en|ru|tr|zh|fa): \{)/m).slice(1);
assert.equal(blocks.length, 5, 'live-i18n.ts has changed its shape');
for (const lang of Object.keys(OLD)) {
  const texts = [['live-i18n.ts', blocks.find((b) => b.startsWith(lang)).replace(/\/\/.*$/gm, '')]];
  for (const s of SCREENS) for (const ext of ['html', 'logic.js']) texts.push([`${lang}/${s}.${ext}`, read(`screens/${lang}/${s}.${ext}`)]);
  for (const [name, whole] of texts) {
    const text = FINE.reduce((t, x) => t.replace(x, ''), lang === 'tr' ? lower(whole) : whole);
    const at = text.search(OLD[lang]);
    if (at >= 0) wrong.push(`${name}: …${text.slice(Math.max(0, at - 40), at + 40)}…`);
    if (lang !== 'en' && LEFT.test(whole)) wrong.push(`${name}: "${whole.match(LEFT)[0]}" is in English`);
  }
  if (lang !== 'en') for (const s of SCREENS) {
    const said = new Set(phrases(read(`screens/en/${s}.logic.js`)));
    for (const p of phrases(read(`screens/${lang}/${s}.logic.js`))) if (said.has(p) && !DESIGN.test(p)) wrong.push(`${lang}/${s}.logic.js: "${p}" is in English`);
    const en = new Set(labels(read(`screens/en/${s}.html`)));
    for (const l of labels(read(`screens/${lang}/${s}.html`))) if (en.has(l) && !DESIGN.test(l)) wrong.push(`${lang}/${s}.html: "${l}" is in English`);
  }
}
// the texts that the code has itself, all languages in one file
for (const file of readdirSync(new URL('../src/', import.meta.url)).filter((f) => /\.ts$/.test(f) && f !== 'live-i18n.ts')) {
  const code = read(file).replace(/\/\*.*?\*\//gs, '').replace(/(^|\s)\/\/.*$/gm, '');
  for (const lang of Object.keys(OLD)) {
    const text = lang === 'tr' ? lower(code) : code, at = text.search(OLD[lang]);
    if (at >= 0) wrong.push(`${file}: …${text.slice(Math.max(0, at - 40), at + 40)}…`);
  }
}
{ const text = readFileSync(new URL('../../PRIVACY.md', import.meta.url), 'utf8'), at = text.search(OLD.en); if (at >= 0) wrong.push(`PRIVACY.md: …${text.slice(Math.max(0, at - 40), at + 40)}…`); }
assert.match(read('live.ts'), /tgAdd\(title === 'Telegram' \? '' : title\)/, 'live.ts: a proxy with no place is "proxy Telegram"');
assert.deepEqual(wrong, []);
console.log('owner and internet provider: ok');
