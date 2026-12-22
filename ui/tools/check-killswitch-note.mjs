// What this checks: under Settings > Kill switch, "Off" says that programs opened before the VPN may go past it, and
// the other two choices, where that is not so, do not. In every language, by the screen's own logic.
// Run: node tools/check-killswitch-note.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const NOTE = {
  en: 'Apps opened before VPN was turned on may bypass it. Restart them',
  ru: 'Программы, открытые до включения VPN, могут идти мимо него. Перезапустите их',
  tr: 'VPN açılmadan önce açılan uygulamalar VPN’i atlayabilir. Onları yeniden başlatın',
  zh: '在开启 VPN 之前打开的应用可能会绕过 VPN。请重启这些应用',
  fa: 'برنامه‌هایی که پیش از روشن‌شدن VPN باز شده‌اند ممکن است آن را دور بزنند. آن‌ها را دوباره اجرا کنید',
};
for (const [lang, note] of Object.entries(NOTE)) {
  const read = (ext) => readFileSync(new URL(`../src/screens/${lang}/Settings.${ext}`, import.meta.url), 'utf8');
  const code = read('logic.js').replace(/^import .*$/m, 'class DCLogic { props = {}; setState() {} }');
  const { default: Screen } = await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(code));
  const shown = (ks) => Object.assign(new Screen(), { state: { ks } }).renderVals().ksNote;
  assert.ok(read('html').includes('<span>{{ksNote}}</span>'), lang + ': the note is not on the screen');
  assert.ok(shown('off').endsWith(note), lang + ': "off" does not say it: ' + shown('off'));
  for (const ks of ['while', 'always']) assert.ok(shown(ks) && !shown(ks).includes(note), `${lang}: "${ks}" says it: ` + shown(ks));
}
console.log('kill switch note: with "off" only, in', Object.keys(NOTE).length, 'languages');
