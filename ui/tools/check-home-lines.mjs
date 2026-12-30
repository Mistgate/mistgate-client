// What this checks: two lines of Home, in every language. The server's card says "Auto" when Auto is chosen, and "Picked
// by you" only for a server the person chose. "No servers yet" says when the list was last taken: the time is the
// service's (ui/src/live.ts), the screen has no time of its own. And a subscription that has been stopped says so in both
// of its empty lists, servers and Telegram proxies: that the owner is updating it, or has yet to add them, is only for one that is on.
// Run: node tools/check-home-lines.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const AUTO = { en: 'Auto', ru: 'Авто', tr: 'Otomatik', zh: '自动', fa: 'خودکار' };
for (const [lang, auto] of Object.entries(AUTO)) {
  const read = (ext) => readFileSync(new URL(`../src/screens/${lang}/Main.${ext}`, import.meta.url), 'utf8');
  const { default: Screen } = await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read('logic.js').replace(/^import .*$/m, 'class DCLogic { props = {}; setState() {} }')));
  // `sel` as the app keeps it: 'auto', or the id of a server (which the drawing does not know)
  const card = (sel) => Object.assign(new Screen(), { state: { sel } }).renderVals().cur.srvSub.split(' · ')[0];
  assert.equal(card('auto'), auto, `${lang}: Auto is chosen, the card says otherwise`);
  assert.notEqual(card('s1'), auto, `${lang}: a server is chosen, the card says Auto`);

  const lists = (state) => { const v = Object.assign(new Screen(), { state: { svN: 0, ...state } }).renderVals(); return [v.seS, v.tgeS, v.refTxt]; };
  const on = lists({}), said = ['off', 'over', 'noapp'].map((subst) => lists({ si: 0, subst })), ended = lists({ si: 4, subst: 'ended' });
  for (const i of [0, 1]) assert.equal(new Set([on, ...said, ended].map((x) => x[i])).size, 5, `${lang}: ${i ? 'the proxies' : 'the servers'} do not say why there are none`);
  for (const [servers, proxies] of [...said, ended]) assert.equal(proxies, lang === 'zh' ? servers.replace('服务器', '代理') : servers, `${lang}: the two lists say different things`);
  if (lang === 'zh') for (const x of [...said, ended]) assert.doesNotMatch(x[1], /服务器/, 'zh: the proxies are called servers');
  for (const x of said) assert.notEqual(x[2], on[2], `${lang}: the button updates a subscription that is stopped`);
  assert.equal(lists({ si: 4, subst: 'ok' })[1], on[1], `${lang}: a date that has passed promises proxies`);

  const html = read('html'), from = html.indexOf('<sc-if value="{{isNoSrv}}"');
  const words = html.slice(from, html.indexOf('<sc-if value="{{showBar}}"', from)).replace(/<[^>]*>/g, '');
  assert.ok(from > 0 && words.includes('{{updT}}') && !/\d/.test(words), `${lang}: "No servers yet" has a time of its own: ${words.trim()}`);
}
// without the time from the service the line is the drawing's sample
assert.match(readFileSync(new URL('../src/live.ts', import.meta.url), 'utf8'), /v\.updT = sub\?\.updated_unix \? w\.synced\(w\.time\(sub\.updated_unix\)\) : ''/, 'live.ts: the time is not put in');
console.log('home lines: "Auto" for Auto and the real time of the last update, in', Object.keys(AUTO).length, 'languages');
