// What this checks: the window on a Mac does not speak of Windows. The texts of the Mac's variant (mac/words.ts) have no PC, Windows,
// Ctrl or tray on Home, Settings, Routes, Diagnostics, in the quick panel and in the live words, in five languages, but for the list
// below. A line of that list that is no longer in the text is an error too. And a variant changes words only: it has the same
// holes and classes in the same order as the text for Windows.
// Run: node --experimental-strip-types tools/check-mac-words.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { macVariant } from '../mac/variant.ts';
import { SWAPS } from '../mac/words.ts';

const LANGS = ['en', 'ru', 'zh', 'fa', 'tr'], SCREENS = ['Main', 'Settings', 'Routes', 'Diag', 'Tray'];
const WINDOWS = /(?<!\p{L})ПК(?!\p{L})|\bPCs?\b|Windows|Ctrl|ویندوز|(?<!\p{L})тре[йея]|(to|in) (the )?tray|[Tt]epsi|托盘|سینی/u;
const all = (...x) => Object.fromEntries(LANGS.map((lang) => [lang, x]));

// What stays, by the file of a screen: why, and the texts in each language
const LEFT = [
  ['Settings.html', 'the start of the window with the system: a Mac gets a row of its own', {
    en: ['aria-label="Start with Windows"', '<b>Start with Windows</b>', 'Startup is turned off for Mistgate in Windows', 'Open Windows settings'],
    ru: ['aria-label="Запускать вместе с Windows"', '<b>Запускать вместе с Windows</b>', 'Автозапуск Mistgate отключён в Windows', 'Открыть настройки Windows'],
    zh: ['aria-label="随 Windows 启动"', '<b>随 Windows 启动</b>', '已在 Windows 中关闭 Mistgate 的自动启动', '打开 Windows 设置'],
    fa: ['aria-label="اجرا همراه با ویندوز"', '<b>اجرا همراه با ویندوز</b>', 'اجرای خودکار Mistgate در ویندوز خاموش است', 'باز کردن تنظیمات ویندوز'],
    tr: ['aria-label="Windows ile başlat"', '<b>Windows ile başlat</b>', 'otomatik başlatılması Windows’ta kapalı', 'Windows ayarlarını aç'],
  }],
  ['Settings.html', 'notifications: their page on a Mac waits for its board', {
    en: ['aria-label="Windows notifications"', '<b>Windows notifications</b>'],
    ru: ['aria-label="Уведомления Windows"', '<b>Уведомления Windows</b>'],
    zh: ['aria-label="Windows 通知"', '<b>Windows 通知</b>'],
    fa: ['aria-label="اعلان‌های ویندوز"', '<b>اعلان‌های ویندوز</b>'],
    tr: ['aria-label="Windows bildirimleri"', '<b>Windows bildirimleri</b>'],
  }],
  ['Settings.html', 'what is new in an update: the design\'s sample, and a Mac has no updater', {
    en: ['Kill switch keeps working after Windows updates'],
    ru: ['Kill switch продолжает работать после обновлений Windows'],
    zh: ['Windows 更新后 Kill Switch 继续生效'],
    fa: ['پس از به‌روزرسانی ویندوز هم کار می‌کند'],
    tr: ['Kill switch, Windows güncellemelerinden sonra da çalışır'],
  }],
  ['Settings.html', 'the question of the kill switch, which a Mac does not have', {
    en: ['While Windows is starting'], ru: ['Пока Windows загружается'], zh: ['Windows 启动期间'], fa: ['هنگام شروع ویندوز'], tr: ['Windows açılırken'],
  }],
  ['Settings.html', 'the design\'s sample of a system, hidden in the app (shell.css)', all('Windows 11 24H2')],
  ['Settings.html', 'other computers at home: there are no words for a Mac yet', { en: ['Other PCs at home'] }],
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
const wrong = [];

for (const file of Object.keys(SWAPS)) {
  const text = read(file), was = marks(text), now = marks(macVariant(file, text)), i = was.findIndex((x, j) => x !== now[j]);
  if (i >= 0 || was.length !== now.length) wrong.push(`${file}: ${now[i] ?? 'more or fewer marks'} in place of ${was[i]}`);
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
console.log(`the Mac's words: ${Object.values(SWAPS).flat().length} changes, ${LEFT.length} reasons to leave a text as it is`);
