// What this checks: the window on a Mac does not speak of Windows. The texts of the Mac's variant (mac/words.ts) have no PC, Windows,
// Ctrl or tray on Home, Settings, Routes, Diagnostics, in the quick panel and in the live words, in five languages, but for the list
// below. A line of that list that is no longer in the text is an error too. And words.ts changes words only: what without.ts has left
// keeps its holes and classes in their order. What it cuts out is whole: every tag that is opened is still closed.
// Run: node --experimental-strip-types tools/check-mac-words.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { macVariant } from '../mac/variant.ts';
import { CUTS, cutOut, cutsOf } from '../mac/without.ts';
import { SWAPS } from '../mac/words.ts';

const LANGS = ['en', 'ru', 'zh', 'fa', 'tr'], SCREENS = ['Main', 'Settings', 'Routes', 'Diag', 'Tray'];
const WINDOWS = /(?<!\p{L})ПК(?!\p{L})|\bPCs?\b|Windows|Ctrl|ویندوز|(?<!\p{L})тре[йея]|(to|in) (the )?tray|[Tt]epsi|托盘|سینی/u;
const all = (...x) => Object.fromEntries(LANGS.map((lang) => [lang, x]));

// What stays, by the file of a screen: why, and the texts in each language
const LEFT = [
  ['Settings.html', 'notifications: their page on a Mac waits for its board', {
    en: ['aria-label="Windows notifications"', '<b>Windows notifications</b>'],
    ru: ['aria-label="Уведомления Windows"', '<b>Уведомления Windows</b>'],
    zh: ['aria-label="Windows 通知"', '<b>Windows 通知</b>'],
    fa: ['aria-label="اعلان‌های ویندوز"', '<b>اعلان‌های ویندوز</b>'],
    tr: ['aria-label="Windows bildirimleri"', '<b>Windows bildirimleri</b>'],
  }],
  ['Settings.html', 'the design\'s sample of a system, hidden in the app (shell.css)', all('Windows 11 24H2')],
  ['Settings.logic.js', 'the design\'s sample of somebody\'s devices', {
    en: ['Windows 11 · online now', 'Living room PC', 'Windows 10 · 5 days ago'],
    ru: ['Windows 11 · сейчас в сети', 'ПК в гостиной', 'Windows 10 · 5 дней назад'],
    zh: ['Windows 11 · 当前在线', 'Windows 10 · 5 天前'],
    fa: ['Windows 11 · اکنون آنلاین', 'Windows 10 · 5 روز پیش'],
    tr: ['Windows 11 · şu anda çevrimiçi', 'Oturma odası PC’si', 'Windows 10 · 5 gün önce'],
  }],
  ['Settings.logic.js', 'a port that Windows keeps: the service on a Mac never says so', {
    en: ['is reserved by Windows'], ru: ['зарезервирован Windows'], zh: ['已被 Windows 保留'], fa: ['را Windows رزرو کرده است'], tr: ['portu Windows tarafından ayrılmış'],
  }],
  ['Settings.logic.js', 'the global hotkey: a Mac does not show its row', {
    en: ['Add Ctrl, Alt or Shift'], ru: ['Добавьте Ctrl, Alt или Shift'], zh: ['请加上 Ctrl、Alt 或 Shift'], fa: ['Ctrl، Alt یا Shift را اضافه کنید'], tr: ['Ctrl, Alt ya da Shift ekleyin'],
  }],
  ['Settings.logic.js', 'the same row: the samples of its keys', all('[\'Ctrl\', \'C\']', '[\'Ctrl\', \'Shift\', \'H\']', '[\'Ctrl\', \'Alt\', \'M\']')],
  ['Diag.logic.js', 'advice about replaced addresses, which are not looked for on a Mac', {
    en: ['Turn on VPN or DoH in Windows'], ru: ['Включите VPN или DoH в Windows'], zh: ['开启 VPN 或 Windows 中的 DoH'], fa: ['را در ویندوز روشن کنید'], tr: ['VPN’i veya Windows’ta DoH’u açın'],
  }],
  ...['Main', 'Settings', 'Routes', 'Diag'].map((s) => [s + '.html', 'the buttons of the frame, read aloud: a Mac has its own, their board is awaited', {
    en: ['Minimize to tray'], ru: ['Свернуть в трей'], zh: ['最小化到托盘'], fa: ['کوچک کردن به سینی سیستم'], tr: ['Tepsiye küçült'],
  }]),
];

const read = (file) => readFileSync(new URL('../src/' + file, import.meta.url), 'utf8');
const spoken = (file, text) => (file.endsWith('.html') ? text : text.replace(/(^|\s)\/\/ .*$/gm, '')); // a comment is not read by a person
const marks = (text) => text.match(/class="[^"]*"|\{\{[^}]*\}\}|\$\{[^}]*\}|\{\w+\}|%s/g) ?? [];
// the first tag that is not closed, or closes nothing
const open = (text) => {
  const stack = [];
  for (const [tag, end, name, alone] of text.matchAll(/<(\/?)([a-z][\w-]*)(?:"[^"]*"|[^">])*?(\/?)>/g)) {
    if (alone || ['img', 'input', 'br'].includes(name)) continue;
    if (!end) stack.push(name); else if (stack.pop() !== name) return tag;
  }
  return stack.pop();
};
const wrong = [];

for (const file of Object.keys(SWAPS)) {
  const text = read(file), was = marks(cutOut(file, text)), now = marks(macVariant(file, text)), i = was.findIndex((x, j) => x !== now[j]);
  if (i >= 0 || was.length !== now.length) wrong.push(`${file}: ${now[i] ?? 'more or fewer marks'} in place of ${was[i]}`);
}
for (const lang of LANGS) for (const name of Object.keys(CUTS)) {
  const file = `screens/${lang}/${name}`, tag = open(cutOut(file, read(file)));
  assert.ok(cutsOf(file).length, file);
  if (tag) wrong.push(`${file}: mac/without.ts leaves ${tag} without its pair`);
}
for (const file of ['live-i18n.ts', ...LANGS.flatMap((lang) => SCREENS.flatMap((s) => [`screens/${lang}/${s}.html`, `screens/${lang}/${s}.logic.js`]))]) {
  const [, lang, name] = file.split('/');
  let text = spoken(file, macVariant(file, read(file)));
  for (const [where, why, texts] of LEFT) {
    if (where !== name) continue;
    for (const x of texts[lang] ?? []) {
      if (!text.includes(x)) wrong.push(`${file}: "${x}" is not there any more, take it off the list (${why})`);
      text = text.replace(x, ''); // once: a second one is a new place
    }
  }
  for (const line of text.split('\n')) for (const { index } of line.matchAll(new RegExp(WINDOWS, 'gu'))) wrong.push(`${file}: …${line.slice(Math.max(0, index - 40), index + 40).trim()}…`);
}
assert.deepEqual(wrong, [], 'the Mac\'s window has words of Windows: a line for mac/words.ts, or for the list here with the reason');
console.log(`the Mac's words: ${Object.values(SWAPS).flat().length} changes, ${Object.values(CUTS).flat().length} pieces cut out, ${LEFT.length} reasons to leave a text as it is`);
