// What this checks: the notification that Auto has moved the VPN says why only when the service has said why of this very
// move; else it names the new one and claims nothing of the old. And that of a damaged file: once for each loss, only with
// the window out of sight, with the words of Home. It runs ui/src/live-notify.ts against a stand-in of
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
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); }, removeItem: (key) => { delete kept[key]; } };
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
// a damaged file: the words are those of Home (check-damaged.mjs has them)
{ const T = window.__TAURI_INTERNALS__, invoke = T.invoke, { words } = await import('../src/live-i18n.ts'), { damage } = await import('../src/live-damaged.ts');
  let lost = {}, answer = () => ({ settings: false, routes: '', subs: false, ...lost }), asked = 0;
  T.invoke = async (cmd, a) => { if (cmd !== 'rpc' || !a.method.startsWith('damaged.')) return invoke(cmd, a); asked++; if (a.method === 'damaged.seen') lost = { ...lost, [a.params.file]: undefined }; return answer(); };
  const up = async (yes = true) => { events['mg://service'].forEach((f) => f({ payload: { up: yes } })); await settle(); };
  const start = async (l, hidden = true) => { for (const name in events) delete events[name]; lost = l; document.hidden = hidden; told.length = 0; startNotify(); await settle(); };
  const fresh = () => { for (const key in kept) if (key.startsWith('ntf.lost')) delete kept[key]; };
  for (const lang of Object.keys(WORDS)) {
    document.documentElement.lang = lang;
    for (const [l, it] of [[{ settings: true }, 'settings'], [{ routes: 'part' }, 'part'], [{ routes: 'all' }, 'all'], [{ subs: true }, 'subs'], [{ settings: true, routes: 'all', subs: true }, 'subs'], [{ settings: true, routes: 'all' }, 'settings']]) {
      fresh(); await start(l); assert.deepEqual(told, [words().lost[it].slice(0, 2)], `${lang}, ${JSON.stringify(l)}`);
      await up(); assert.equal(told.length, 1, `${lang}, ${it}: told again when the service is back`); await start(l); assert.deepEqual(told, [], `${lang}, ${it}: told again after a restart`);
    }
  }
  document.documentElement.lang = 'en'; const SETTINGS = [words().lost.settings.slice(0, 2)], ROUTES = [words().lost.all.slice(0, 2)];
  fresh(); await start({}); assert.deepEqual(told, [], 'nothing is lost');
  lost = { settings: true }; const n = asked; await up(false); assert.equal(asked, n, 'asked with no service'); await up(); assert.deepEqual(told, SETTINGS, 'the service came after the window');
  lost = { settings: true, routes: 'all' }; told.length = 0; await up(); assert.deepEqual(told, ROUTES, 'another loss while the first is not seen');
  fresh(); await start({ routes: 'part' }); lost = { routes: 'all' }; told.length = 0; await up(); assert.deepEqual(told, ROUTES, 'some rules were gone, and now all are');
  { fresh(); const notify = T.invoke; T.invoke = async (cmd, a) => { if (cmd === 'notify') throw 'refused'; return notify(cmd, a); }; await start({ settings: true }); T.invoke = notify; await up(); assert.deepEqual(told, SETTINGS, 'Windows did not take it, and it is never told'); }
  { fresh(); const before = T.invoke, order = []; T.invoke = async (cmd, a) => { if (cmd === 'plugin:event|listen' && a.event === 'mg://service') { await settle(); order.push('heard'); } if (cmd === 'rpc' && a.method === 'damaged.get') order.push('asked'); return before(cmd, a); };
    await start({ settings: true }); await settle(); T.invoke = before; assert.deepEqual(told, SETTINGS); assert.equal(order[0], 'heard', 'asked before the start of the service can be heard'); }
  // on the screen Home says it; not seen there, it is told at the next start in the tray
  fresh(); await start({ settings: true }, false); assert.deepEqual(told, [], 'told over the window'); await start({ settings: true }); assert.deepEqual(told, SETTINGS, 'the window was open, and nobody saw it');
  await start({}, false); await start({ settings: true }); assert.deepEqual(told, SETTINGS, 'a later damage, after a start on the screen without one');
  // over: said by the service at a start, or put away on Home. The next damage is news
  await start({}); await start({ settings: true }); assert.deepEqual(told, SETTINGS, 'a later damage, after a start without one');
  { const h = damage(none); h.read(); await settle(); h.say(1, none, none).hide({ detail: 1 }); await settle(); await start({ settings: true }); assert.deepEqual(told, SETTINGS, 'a later damage, after the message was put away'); }
  { fresh(); await start({ settings: true, routes: 'all' }); const h = damage(none); h.read(); await settle(); h.say(1, none, none).hide({ detail: 1 }); await settle(); told.length = 0; await up(); assert.deepEqual(told, [], 'the settings were put away, and the rules are told again'); }
  { const h = damage(none); lost = {}; h.read(); await settle(); await start({ settings: true }); assert.deepEqual(told, SETTINGS, 'a later damage, after Home heard that all is well'); }
  fresh(); kept.nt = '0'; await start({ settings: true }); assert.deepEqual(told, [], 'the main switch is off'); delete kept.nt;
  fresh(); answer = () => { throw { code: 'unknown_method' }; }; await start({ settings: true }); assert.deepEqual(told, [], 'an old service');
  // two questions at once: one notification, by the later answer
  { fresh(); const waits = []; answer = () => new Promise((yes) => { waits.push(yes); }); await start({}); await up(); waits[1]({ settings: false, routes: '', subs: false }); await settle(); waits[0]({ settings: true, routes: '', subs: false }); await settle(); assert.deepEqual(told, [], 'an older answer is believed'); }
  T.invoke = invoke; }
console.log('the notifications: of a move, a reason only when there is one of this move; of a damaged file, once and with the window out of sight; in 5 languages');
