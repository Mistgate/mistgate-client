// What this checks: the notification that Auto has moved the VPN says why only when the service has said why of this very
// move; else it names the new one and claims nothing of the old. It runs ui/src/live-notify.ts against a stand-in of
// the app's events. Run: node --experimental-strip-types tools/check-notify.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

// as in check-why.mjs: what Vite does for the app's sources
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? 'export const FLAG = {};' : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
const none = () => {}, kept = {}, handlers = [], events = {}, told = [];
globalThis.document = { documentElement: { lang: 'en' }, hidden: true, addEventListener: none, querySelector: () => null };
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); } };
globalThis.window = { addEventListener: none, dispatchEvent: none, setTimeout: () => 1, clearTimeout: none, setInterval: none, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    if (cmd === 'notify') told.push([a.title, a.body]);
    return cmd === 'rpc' && a.method === 'subs.list' ? { subs: [] } : {};
  },
} };
const settle = () => new Promise(setImmediate);
const { startNotify } = await import('../src/live-notify.ts');
startNotify(); await settle();
const own = async (state) => { events['mg://status'].forEach((f) => f({ payload: { state } })); await settle(); };
const say = async (s) => { events['mg://status'].forEach((f) => f({ payload: { state: 'connected', ...s } })); await settle(); };
const now = Math.floor(Date.now() / 1000), A = { server: 'Germany', server_id: 'a', protocol: 'hysteria2' }, B = { server: 'Finland', server_id: 'b', protocol: 'awg' };
const note = (unix) => ({ switched: { from_protocol: 'hysteria2', from_server: 'Germany', reason: 'no_server_answers', unix } });

// title and text without a reason; title with one, and what the text with one has in it
const WORDS = {
  en: ['Switched to another path', 'Mistgate moved you to Finland.', 'Switched to a backup way', 'didn’t answer'],
  ru: ['Перешли на другой путь', 'Mistgate перевёл вас на Finland.', 'Перешли на резервный путь', 'не ответил'],
  zh: ['已切换到其他线路', 'Mistgate 已将您切换到 Finland。', '已切换到备用线路', '无响应'],
  fa: ['به مسیر دیگری جابه‌جا شد', 'Mistgate شما را به Finland منتقل کرد.', 'به مسیر پشتیبان جابه‌جا شد', 'پاسخ نداد'],
  tr: ['Başka bir yola geçildi', 'Mistgate sizi Finland yoluna geçirdi.', 'Yedek yola geçildi', 'yanıt vermedi'],
};
for (const [lang, [title, text, backup, why]] of Object.entries(WORDS)) {
  document.documentElement.lang = lang;
  for (const [what, extra] of [['no note', {}], ['the note of an earlier move', note(now - 3600)], ['a new note of another way', { switched: { ...note(now).switched, from_server: 'Norway' } }], ['by choice', { reason: 'upgrade' }]]) {
    await say(A); told.length = 0; await say({ ...B, ...extra });
    assert.deepEqual(told, [[title, text]], `${lang}, ${what}`);
    await say({ ...B, ...extra }); assert.equal(told.length, 1, `${lang}, ${what}: said again for the same path`);
  }
  await say(A); told.length = 0; await say({ ...B, ...note(now) });
  assert.equal(told.length, 1); assert.equal(told[0][0], backup, `${lang}: the title with a reason`);
  assert.ok(told[0][1].includes('Finland') && told[0][1].includes('Germany') && told[0][1].includes(why), `${lang}: the text with a reason: ${told[0][1]}`);
}
document.documentElement.lang = 'en';
for (const state of ['off', 'connecting']) { await say(A); await own(state); told.length = 0; await say(B); assert.deepEqual(told, [], `the person's own connect, after ${state}`); }
await say(A); await own('reconnecting'); told.length = 0; await say(B); assert.equal(told.length, 1, 'a session that was lost for a moment is the same one');
await say(A); told.length = 0; await say({ ...A, server: 'Norway', server_id: 'c' }); assert.deepEqual(told, [['Switched to another path', 'Mistgate moved you to Norway.']], 'another server by the same protocol');
await say(A); told.length = 0; await say({ ...A, server_id: 'd' }); assert.deepEqual(told, [['Switched to another path', 'New path to Germany.']], 'another path to the same server');
await say(A); told.length = 0; await say({ ...A, protocol: 'awg', server_id: 'd', ...note(now) }); assert.equal(told[0][0], 'Switched to a backup way'); assert.match(told[0][1], /^Mistgate moved you to AmneziaWG\. .*Hysteria2/, 'another protocol of the same server');
kept.n1 = '0'; await say(A); told.length = 0; await say(B); assert.deepEqual(told, [], 'its switch in Settings is off');
// at start the service sends a list before it answers the question for one: the answer is the older of the two
{ const sub = (days) => ({ id: 's', name: 'Work', servers: [], expire_unix: now + days * 86400 - 60 }), T = window.__TAURI_INTERNALS__, invoke = T.invoke; let give;
  T.invoke = (cmd, a) => (cmd === 'rpc' && a.method === 'subs.list' ? new Promise((yes) => { give = yes; }) : invoke(cmd, a));
  for (const early of [false, true]) {
    for (const name in events) delete events[name];
    delete kept['ntf.end.s']; told.length = 0; startNotify(); await settle();
    if (early) events['mg://subs'].forEach((f) => f({ payload: { subs: [sub(30)] } }));
    give({ subs: [sub(2)] }); await settle(); assert.equal(told.length, early ? 0 : 1, `an answer ${early ? 'after' : 'without'} a newer list`);
  }
  T.invoke = invoke; }
console.log('the notification of a move: a reason only when there is one of this move, in 5 languages');
