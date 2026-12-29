// What this checks: the row "the service was started again after a crash" on Diagnostics (`crashes` of diag.get). When it is
// there and where (one place: over the empty state until there is a result, then in the network), its words with the real number and time in five languages, today and yesterday by the calendar, that no event takes it
// away, the button (none where nobody takes the diagnostics), and the summary: often is not "All good", a real reason stays
// the main one, and what is copied says what the screen says. Also that support's window names the crashes, and that the number of
// problems over the network's list has the right form of its word, there and in what is copied. It runs the app's own code against a stand-in of the service.
// Run: node --experimental-strip-types tools/check-crashes.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { mock } from 'node:test';

process.env.TZ = 'Europe/Berlin'; // a place with summer time
// as in check-why.mjs: what Vite does for the app's sources
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? 'export const FLAG = {};' : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
const none = () => {};
let lists = []; // the groups of rows on the screen
globalThis.document = { hidden: false, documentElement: { lang: 'en' }, body: {}, activeElement: null, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: (what) => (what === '.dres .dlist' ? lists : []) };
const store = () => { const kept = {}; return { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); }, removeItem: (key) => { delete kept[key]; } }; };
globalThis.localStorage = store(); globalThis.sessionStorage = store(); globalThis.matchMedia = () => ({ matches: true });
let copied = '';
Object.defineProperty(globalThis, 'navigator', { value: { clipboard: { writeText: async (text) => { copied = text; } } } });
let answer = {};
const events = {}, handlers = [];
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, setInterval: none, clearInterval: none, clearTimeout, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: (name, id) => { delete events[name]?.[id]; } }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => (cmd === 'plugin:event|listen' ? (events[a.event] ??= []).push(handlers[a.handler]) - 1 : cmd.startsWith('plugin:') ? null : structuredClone(await answer[cmd === 'rpc' ? a.method : cmd] ?? {})),
} };
const lost = []; // what was thrown and nobody took
process.on('unhandledRejection', (err) => lost.push(err));
const unix = (...a) => new Date(...a).getTime() / 1000;
mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'], now: new Date(2026, 11, 26, 15, 0) });
const settle = async () => { for (let i = 0; i < 40; i++) await Promise.resolve(); await new Promise(setImmediate); };
const emit = async (name, payload) => { for (const f of events[name] ?? []) f?.({ event: name, id: 0, payload }); await settle(); };

const { liveDiag } = await import('../src/live-diag.ts');
const { words } = await import('../src/live-i18n.ts');
const { work } = await import('../src/live-what.ts');
const now = Date.now() / 1000, T = (h, m = 0, d = 26) => unix(2026, 11, d, h, m), LANGS = ['en', 'ru', 'tr', 'zh', 'fa'];

// ---- the service: everything is fine unless a scene says otherwise
const SERVERS = [{ id: 's1', name: 'Frankfurt', protocol: 'hysteria2' }, { id: 's2', name: 'Oslo', protocol: 'vless' }];
const row = (id, reason = '') => ({ id, name: id, protocol: 'hysteria2', verdict: reason ? 'down' : 'ok', reason, rtt_ms: reason ? 0 : 40 });
const result = (more) => ({ at_unix: now - 120, sub: 'u1', network: { kind: 'wifi' }, servers: [row('s1'), row('s2')], route: { verdict: 'ok', hop: 0, total: 9 }, udp: { verdict: 'ok' }, nat: { verdict: 'open' }, dns: { verdict: 'ok', checked: 11, replaced: 0 }, foreign: { verdict: 'ok', total: 10, open: 10 }, freeze: { verdict: 'ok', targets: [] }, neighbours: [], ...more });
const diag = (crashes, more) => ({ state: 'done', step: 4, pct: 100, error: '', result: result(more), ...(crashes && { crashes }) });
const TAKES = { intake: true, unasked: true }, ASKS = { intake: true, request: { id: 'q1', level: 'basic', expires_unix: now + 6000 } }; // a panel that takes diagnostics; one that has asked for them
const st = (state, error = '') => ({ state, step: '', since_unix: now - 60, server: 'auto', protocol: 'auto', error });
const read = (lang, file) => readFileSync(new URL(`../src/screens/${lang}/${file}`, import.meta.url), 'utf8');
const drawing = async (lang) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(lang, 'Diag.logic.js')
  .replace(/^import .*$/m, 'class DCLogic { state = {}; constructor(props = {}) { this.props = props; } setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }').replace('this.mxBoot();', '')))).default;
let Screen, lang;
const speak = async (to) => { document.documentElement.lang = lang = to; Screen = liveDiag(await drawing(to)); };
const open = async (d, { status = st('off'), debug = TAKES } = {}) => {
  const sub = { id: 'u1', kind: 'url', name: 'Example VPN', host: 'vpn.example.com', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', notice: '', unsupported: 0, servers: SERVERS, debug };
  answer = { status, 'subs.list': { subs: [sub] }, 'diag.get': d, 'settings.get': { mode: 'vpn' }, 'log.get': { entries: [] } };
  const r = new Screen(); r.context = none; r.componentDidMount(); await settle();
  return r;
};
// the row as the screen draws it, its holes filled, null when it is not there: the first thing in the network's list, or, with no result, right over the empty state
const flat = (x) => x.replace(/\u00a0/g, ' ');
const seen = (r) => {
  const v = r.renderVals(), page = read(lang, 'Diag.html');
  assert.equal(v.hasRes, !v.noRes, 'one place for the row'); assert.equal(page.split('ex-cr').length, 3);
  const html = page.match(v.hasRes ? /class="n \{\{netCls\}\}">[\s\S]*?<div class="dlist">\s*(<sc-if value="\{\{cr\.on\}\}"[\s\S]*?)<sc-for/
    : /<sc-if value="\{\{noRes\}\}"[^>]*>\s*(<sc-if value="\{\{cr\.on\}\}"[^>]*><div class="dlist">[\s\S]*?)\s*<div class="empty">/)[1].replace('<div class="dlist">', '');
  if (!v.cr.on) return null;
  const [button] = html.match(/<sc-if value="\{\{cr\.help\}\}"[\s\S]*?<\/sc-if>/), text = (x) => flat(x.replace(/<[^>]*>/g, '').replace(/\{\{cr\.(\w+)\}\}/g, (_, key) => v.cr[key])).trim();
  assert.match(html, /^<sc-if[^>]*><div class="dr nod ex-cr"><div class="dr-b"><span class="mono sand"><span class="gl g-restart"/);
  assert.match(button, /onClick="\{\{cr\.go\}\}"/);
  return [text(html.match(/<b>.*?<\/b>/)[0]), text(html.match(/<\/b><span>(.*?)<\/span>/)[1]), v.cr.help ? text(button) : ''];
};
const sum = (r) => { const v = r.renderVals(), x = v.W.on ? v.W : { ...v.R, t: v.R.title, s: v.R.sub }; return [x.t, x.s, x.tone]; };
const copy = async (r) => { copied = ''; r.renderVals().copySum(); await settle(); return copied.split('\n').map(flat); };
const shut = (r) => { r.componentWillUnmount(); };

// ---- the words, as the boards have them (but "the VPN owner", see check-owner-words.mjs), and the days the boards do not show
const BOARD = {
  en: ['Mistgate service restarted after a crash', 'Once in 7 days, today at 14:20', '3 times in 7 days, last today at 14:20', 'The service keeps stopping', 'Ask the VPN owner for help', 'Ask for help', 'Needs attention', 'The Mistgate service keeps stopping'],
  ru: ['Служба Mistgate перезапускалась после сбоя', '1 раз за 7 дней, сегодня в 14:20', '3 раза за 7 дней, последний сегодня в 14:20', 'Служба часто останавливается', 'Попросите помощи у владельца VPN', 'Попросить помощи', 'Есть замечание', 'Служба Mistgate часто останавливается'],
  tr: ['Mistgate hizmeti çöktükten sonra yeniden başladı', '7 günde 1 kez, bugün 14:20', '7 günde 3 kez, sonuncusu bugün 14:20', 'Hizmet sık sık duruyor', 'VPN sahibinden yardım isteyin', 'Yardım iste', 'Dikkat gereken bir şey var', 'Mistgate hizmeti sık sık duruyor'],
  zh: ['Mistgate 服务崩溃后已重启', '7 天内 1 次，今天 14:20', '7 天内 3 次，最近一次今天 14:20', '服务频繁停止', '请向 VPN 所有者求助', '请求帮助', '有一项需要注意', 'Mistgate 服务频繁停止'],
  fa: ['سرویس Mistgate پس از خرابی دوباره راه‌اندازی شد', '1 بار در 7 روز، امروز 14:20', '3 بار در 7 روز، آخرین بار امروز 14:20', 'سرویس مرتب متوقف می‌شود', 'از صاحب VPN کمک بخواهید', 'درخواست کمک', 'یک مورد نیاز به توجه دارد', 'سرویس Mistgate مرتب متوقف می‌شود'],
};
const OLDER = { // yesterday and the day before it, once and three times
  en: ['Once in 7 days, yesterday at 14:20', '3 times in 7 days, last yesterday at 14:20', 'Once in 7 days, on Dec 24 at 14:20', '3 times in 7 days, last on Dec 24 at 14:20'],
  ru: ['1 раз за 7 дней, вчера в 14:20', '3 раза за 7 дней, последний вчера в 14:20', '1 раз за 7 дней, 24 декабря в 14:20', '3 раза за 7 дней, последний 24 декабря в 14:20'],
  tr: ['7 günde 1 kez, dün 14:20', '7 günde 3 kez, sonuncusu dün 14:20', '7 günde 1 kez, 24 Aralık 14:20', '7 günde 3 kez, sonuncusu 24 Aralık 14:20'],
  zh: ['7 天内 1 次，昨天 14:20', '7 天内 3 次，最近一次昨天 14:20', '7 天内 1 次，12月24日 14:20', '7 天内 3 次，最近一次12月24日 14:20'],
  fa: ['1 بار در 7 روز، دیروز ساعت 14:20', '3 بار در 7 روز، آخرین بار دیروز ساعت 14:20', '1 بار در 7 روز، 24 دسامبر ساعت 14:20', '3 بار در 7 روز، آخرین بار 24 دسامبر ساعت 14:20'],
};
const three = (at) => ({ unix: [at, at - 86400, at - 90000] }), often = { unix: [T(14, 20), T(14, 18), T(14, 15), T(14, 12)], often: true };
for (const to of LANGS) {
  await speak(to);
  const [title, once, many, keeps, help, button, note, noteS] = BOARD[to];
  let r = await open(diag());
  assert.equal(seen(r), null, `${to}: no crashes, no row`);
  const [good, goodS] = sum(r), netSum = r.renderVals().R.netSum; assert.equal(sum(r)[2], 'ok'); assert.notEqual(r.renderVals().netCls, 'hide'); assert.ok((await copy(r)).includes(flat(netSum)));
  shut(r);
  for (const [crashes, line] of [[{ unix: [T(14, 20)] }, once], [three(T(14, 20)), many], [{ unix: [T(14, 20, 25)] }, OLDER[to][0]], [three(T(14, 20, 25)), OLDER[to][1]], [{ unix: [T(14, 20, 24)] }, OLDER[to][2]], [three(T(14, 20, 24)), OLDER[to][3]]]) {
    r = await open(diag(crashes));
    assert.deepEqual(seen(r), [title, line, ''], to);
    assert.deepEqual(sum(r), [good, goodS, 'ok'], `${to}: a crash or a few do not change the summary`);
    assert.equal(r.renderVals().netCls, 'hide', `${to}: "${netSum}" over the row`);
    const text = await copy(r); assert.ok(!text.slice(1).includes(flat(netSum)), `${to}: "${netSum}" is copied`); // in Chinese the title has the same words
    assert.deepEqual(text.slice(-2), [title, line], `${to}: the row is copied`);
    shut(r);
  }
  r = await open(diag(often));
  assert.deepEqual(seen(r), [keeps, help, button], to);
  assert.deepEqual(sum(r), [note, noteS, 'warn'], `${to}: the summary`); assert.equal(r.renderVals().W.i, 'warning-circle');
  const text = await copy(r); assert.deepEqual([text[0], text[1], text.length], [note, noteS, 3], `${to}: the summary that is copied`); assert.ok(!text.includes(flat(netSum)));
  shut(r);
}

// ---- how many problems the network has: the word goes with its number
const COUNT = { // 1, 2, 5, 21
  en: ['1 problem', '2 problems', '5 problems', '21 problems'], ru: ['1 проблема', '2 проблемы', '5 проблем', '21 проблема'],
  tr: ['1 sorun', '2 sorun', '5 sorun', '21 sorun'], zh: ['1 个问题', '2 个问题', '5 个问题', '21 个问题'], fa: ['1 مشکل', '2 مشکل', '5 مشکل', '21 مشکل'],
};
const BAD = { foreign: { verdict: 'cut', total: 10, open: 3 }, dns: { verdict: 'replaced', checked: 11, replaced: 4 }, udp: { verdict: 'blocked' }, nat: { verdict: 'limited' }, route: { verdict: 'blocked', hop: 3, total: 9 } };
for (const to of LANGS) {
  await speak(to);
  assert.deepEqual([1, 2, 5, 21].map((n) => words().found(n)), COUNT[to], to);
  for (const [i, n] of [1, 2, 5].entries()) {
    const r = await open(diag(undefined, Object.fromEntries(Object.entries(BAD).slice(0, n))));
    assert.equal(r.renderVals().R.netSum, COUNT[to][i], `${to}: over the list`);
    assert.ok((await copy(r)).includes(COUNT[to][i]), `${to}: ${COUNT[to][i]} is not in the summary that is copied`);
    shut(r);
  }
}

// ---- no result yet: before the first check, while it runs and after one that failed. The same row, and the rest of the screen as without it
const blank = (state, error = '', crashes) => ({ state, step: 0, pct: 0, error, result: null, ...(crashes && { crashes }) });
const rest = (r) => { const v = r.renderVals(); return [v.emT, v.emS, v.isIdle, v.isRun, v.W.on && [v.W.t, v.W.s, v.W.tone, v.W.b]]; }; // the empty state and the card on the left
for (const to of LANGS) {
  await speak(to);
  const [title, once, many, keeps, help, button] = BOARD[to];
  for (const [state, error] of [['idle'], ['running'], ['failed', 'offline'], ['failed', 'no_subscription'], ['failed', 'cancelled'], ['failed', 'internal']]) {
    let r = await open(blank(state, error)); const was = rest(r); assert.equal(seen(r), null, `${to}: ${state} ${error}, no crashes`); shut(r);
    assert.notEqual(was[4]?.[2], 'ok', 'nothing is checked, so nothing is good');
    for (const [crashes, line] of [[{ unix: [T(14, 20)] }, [title, once, '']], [three(T(14, 20)), [title, many, '']], [often, [keeps, help, button]]]) {
      r = await open(blank(state, error, crashes)); assert.deepEqual(seen(r), line, `${to}: ${state} ${error}`); assert.deepEqual(rest(r), was, `${to}: ${state} ${error}, the rest`); shut(r);
    }
    r = await open(blank(state, error, often), { debug: null }); assert.deepEqual(seen(r), [keeps, help, ''], 'nobody takes the diagnostics'); shut(r);
  }
  // the whole first check: no event takes the row away, and the result has it in its own place
  const r = await open(blank('idle', '', often)); answer['diag.get'] = new Promise(none);
  for (const [state, error] of [['running'], ['failed', 'cancelled'], ['running'], ['failed', 'offline'], ['running']]) { await emit('mg://diag', blank(state, error)); assert.deepEqual([seen(r), r.renderVals().noRes], [[keeps, help, button], true], `${to}: ${state} ${error}`); }
  await emit('mg://diag', diag()); assert.deepEqual([seen(r), r.renderVals().noRes], [[keeps, help, button], false], `${to}: the result`); shut(r);
}
await speak('ru');
{ // the button leads where it does with a result
  let r = await open(blank('idle', '', often)); r.renderVals().cr.go(); assert.deepEqual([r.state.rep, r.state.askFor], ['open', undefined]); shut(r);
  r = await open(blank('idle', '', often), { debug: ASKS }); r.renderVals().cr.go(); assert.equal(r.state.askFor?.q.id, 'q1'); shut(r);
  // opened during a check: its event comes before the first answer, which is then old in everything but the crashes
  let say; const late = new Promise((yes) => { say = yes; });
  r = await open(late); await emit('mg://diag', { ...blank('running'), step: 2, pct: 40 }); assert.equal(seen(r), null);
  say(blank('idle', '', often)); await settle(); assert.ok(seen(r), 'the late answer'); assert.deepEqual([r.renderVals().isRun, r.renderVals().runPct], [true, '40%'], 'the check goes on'); shut(r);
  // the service fell in the middle of the first check: once it is back the row is there, and the check is over
  r = await open(blank('running')); answer['diag.get'] = blank('idle', '', { unix: [T(14, 59)] });
  await emit('mg://service', { up: false }); assert.equal(seen(r), null); await emit('mg://service', { up: true });
  assert.match(seen(r)[1], /14:59$/); assert.deepEqual([r.renderVals().isIdle, r.renderVals().isRun], [true, false]); shut(r);
}

// ---- support's window says that the crashes go along, in the word the row has; the sheet "Ask for help" has the words that were agreed to
for (const [to, line, word] of [['en', 'App, service and Windows versions, settings, service crashes', 'crash'], ['ru', 'Версии приложения, службы и Windows, настройки, сбои службы', 'сбо'], ['tr', 'Uygulama, hizmet ve Windows sürümleri, ayarlar, hizmet çökmeleri', 'çök'],
  ['zh', '应用、服务和 Windows 版本，设置，服务崩溃', '崩溃'], ['fa', 'نسخه‌های برنامه، سرویس و ویندوز، تنظیمات، خرابی‌های سرویس', 'خراب']]) {
  await speak(to); assert.equal(words().ask.parts[0][1], line); assert.ok(line.includes(word) && BOARD[to][0].includes(word), `${to}: two words for a crash`);
  const r = await open(diag(often)), { sub } = r.renderVals().parts[0]; assert.ok(line.startsWith(sub) && sub.length < line.length, `${to}: the sheet`); shut(r);
}

await speak('ru');
for (const [n, word] of [[1, '1 раз'], [2, '2 раза'], [5, '5 раз'], [11, '11 раз'], [21, '21 раз'], [22, '22 раза'], [100, '100 раз']]) {
  const r = await open(diag({ unix: Array.from({ length: n }, (_, i) => T(14, 20) - i * 3600) }));
  assert.equal(seen(r)[1], `${word} за 7 дней, ${n > 1 ? 'последний ' : ''}сегодня в 14:20`); shut(r);
}
assert.equal(words().crash.line(3, words().when(T(14, 20), words().crash.today)), '3 раза за 7 дней, последний сегодня в\u00a014:20', 'the time stays with its word');

// ---- the day is over while the screen is open; a day of 23 hours, a new year
{
  mock.timers.setTime(T(23, 59) * 1000);
  let r = await open(diag({ unix: [T(14, 20)] })); assert.match(seen(r)[1], /сегодня в 14:20$/);
  mock.timers.setTime(T(0, 0, 27) * 1000); await emit('mg://status', st('off')); assert.match(seen(r)[1], /вчера в 14:20$/, 'midnight'); shut(r);
  for (const [at, crash, line] of [[unix(2026, 2, 30, 0, 30), unix(2026, 2, 29, 0, 10), /, вчера в 00:10$/], [unix(2027, 0, 1, 0, 5), unix(2026, 11, 31, 23, 50), /, вчера в 23:50$/], [unix(2027, 0, 1, 0, 5), unix(2026, 11, 30, 23, 50), /, 30 декабря в 23:50$/]]) {
    mock.timers.setTime(at * 1000); r = await open(diag({ unix: [crash] })); assert.match(seen(r)[1], line); shut(r);
  }
  mock.timers.setTime(now * 1000);
}

// ---- only diag.get tells of crashes: an event has nothing to say of them, the next answer has
{
  const r = await open(diag(often));
  await emit('mg://diag', { ...diag(), state: 'running', step: 1, pct: 20 }); assert.ok(seen(r), 'a check has begun');
  answer['diag.get'] = new Promise(none); // the answer is still on its way
  await emit('mg://diag', diag()); assert.ok(seen(r), 'a check is over'); assert.equal(sum(r)[2], 'warn');
  shut(r);
  const x = await open(diag(often)); answer['diag.get'] = diag(); await emit('mg://status', st('off')); assert.equal(seen(x), null, 'the week is over'); assert.equal(sum(x)[2], 'ok');
  answer['diag.get'] = diag({ unix: [T(14, 50)] }); await emit('mg://status', st('off')); assert.match(seen(x)[1], /^1 раз .* 14:50$/, 'a new one'); shut(x);
}

// ---- the button: the window for help, or support's own request; no button where nobody takes the diagnostics
{
  let r = await open(diag(often)); r.renderVals().cr.go(); assert.deepEqual([r.state.rep, r.state.askFor], ['open', undefined]); shut(r);
  r = await open(diag(often), { debug: ASKS }); assert.ok(seen(r)[2]); r.renderVals().cr.go(); assert.deepEqual([r.state.rep, r.state.askFor?.q.id], ['closed', 'q1'], 'support has asked'); shut(r);
  for (const debug of [null, { intake: false, unasked: true }, { intake: true }, { intake: true, request: { ...ASKS.request, expires_unix: now - 1 } }]) {
    r = await open(diag(often), { debug }); assert.deepEqual(seen(r), [...BOARD.ru.slice(3, 5), ''], `a button that leads nowhere: ${JSON.stringify(debug)}`); shut(r);
  }
}

// ---- often, and the check has found something: that is the main thing, the row stays
{
  const W = words().wd, FOUND = { nat: { verdict: 'limited' } };
  for (const [title, more, opt] of [[W.offline, {}, { status: st('error', 'offline') }], [W.start, {}, { status: st('error', 'tunnel_failed') }], [W.nothing, {}, { status: st('error', 'no_answer') }], [/^NAT|^Режим|: /, FOUND, {}]]) {
    const r = await open(diag(often, more), opt), [t, s] = sum(r);
    if (typeof title === 'string') assert.equal(t, title); else assert.match(t, title);
    assert.notEqual(s, BOARD.ru[7]); assert.equal(seen(r)[0], BOARD.ru[3]);
    if (more.nat) assert.equal(r.renderVals().netCls, 'warn', 'the number of findings goes with its row');
    const text = await copy(r); assert.equal(text[0], flat(t)); assert.deepEqual(text.slice(-2), BOARD.ru.slice(3, 5), 'the reason and the row are both copied');
    shut(r);
  }
  { // connected, after a server that the person had chosen did not answer: a red row, and no reason for the card
    const r = await open(diag(often), { status: st('connected') }); work.tried = ['s2']; assert.deepEqual([r.renderVals().W.on, ...sum(r)], [true, ...BOARD.ru.slice(6), 'warn']); work.tried = []; shut(r);
  }
  // the bypass has no card, only the check's own summary: no green one over a service that keeps stopping
  let r = await open(diag(often), { status: { ...st('connected'), route: 'bypass' } }); assert.deepEqual([r.renderVals().W.on, ...sum(r)], [false, ...BOARD.ru.slice(6), 'warn']); shut(r);
  r = await open(diag(), { status: { ...st('connected'), route: 'bypass' } }); assert.deepEqual([r.renderVals().W.on, sum(r)[2]], [false, 'ok']); shut(r);
  // "Also found" leads to its own row: the one about crashes is no button, and does not count
  r = await open(diag(often, FOUND), { status: st('error', 'tunnel_failed') });
  const { more, moreGo } = r.renderVals().W, at = r.renderVals().netRows.findIndex((x) => x.term === 'NAT'); assert.ok(more);
  let went = -1; const buttons = r.renderVals().netRows.map((_, i) => ({ scrollIntoView: () => { went = i; }, focus: none })), fell = { scrollIntoView: () => { went = 'the row about crashes'; }, focus: none };
  lists = [{}, { querySelectorAll: (what) => (what.includes('button') ? buttons : [fell, ...buttons]) }];
  mock.timers.reset(); moreGo(); await new Promise((yes) => setTimeout(yes, 5)); assert.equal(went, at); shut(r);
}
await settle(); assert.deepEqual(lost, [], 'nobody took an error');
console.log('crashes of the service: the row, its place, its days and its button, the summary, the window of support and what is copied passed in 5 languages');
process.exit(0); // the screens' clocks
