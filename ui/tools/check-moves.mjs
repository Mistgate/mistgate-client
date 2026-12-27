// What this checks: "Server changes" on Diagnostics and the line about the last move on Home. moves.ts: what a move was,
// the days of the calendar (summer time too), the order by the service's number, which moves are folded into one line.
// live-moves.ts: the names, the words in five languages, when the tab is there and what it reads, late answers, a run that
// stays open, "now", the empty and the failed list; Home's line, and what the notification says. It runs the app's own
// code against a stand-in of the service. Run: node --experimental-strip-types tools/check-moves.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { mock } from 'node:test';

process.env.TZ = 'Europe/Berlin'; // a place with summer time
// as in check-why.mjs: what Vite does for the app's sources
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? "export const FLAG = { de: 'flag-de', nl: 'flag-nl', fi: 'flag-fi' };" : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
const none = () => {};
let focused = 0, list = null; // the open tab got the focus; the list on the screen
globalThis.document = { hidden: false, documentElement: { lang: 'en' }, body: {}, activeElement: null, addEventListener: none, removeEventListener: none,
  querySelector: (what) => (what === '.mvs' ? list : what.includes('aria-selected=true') ? { focus: () => { focused++; } } : null), querySelectorAll: () => [] };
document.activeElement = document.body; document.body.closest = () => null;
const store = () => { const kept = {}; return [kept, { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); }, removeItem: (key) => { delete kept[key]; } }]; };
const [kept, local] = store(), [session, perWindow] = store();
globalThis.localStorage = local; globalThis.sessionStorage = perWindow;
let answer = {}, calls = []; // what the service says to each call, and what was asked
const events = {}, handlers = [];
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, setTimeout: (...a) => setTimeout(...a), clearTimeout: (x) => clearTimeout(x), setInterval: (...a) => setInterval(...a), clearInterval: (x) => clearInterval(x),
  __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: (name, id) => { delete events[name]?.[id]; } }, __TAURI_INTERNALS__: {
    transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') return (events[a.event] ??= []).push(handlers[a.handler]) - 1;
      if (cmd.startsWith('plugin:')) return null;
      const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
      calls.push(name === 'notify' ? a : name);
      return structuredClone(await (typeof give === 'function' ? give(a) : give ?? {}));
    },
  } };
const lost = [];
process.on('unhandledRejection', (err) => lost.push(err));
const unix = (...a) => new Date(...a).getTime() / 1000;
mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'], now: new Date(2026, 11, 26, 15, 0) });
const settle = async () => { for (let i = 0; i < 40; i++) await Promise.resolve(); await new Promise(setImmediate); };
const emit = async (name, payload) => { for (const f of events[name] ?? []) f?.({ event: name, id: 0, payload }); await settle(); };

const { daysOf, quietFor, stepOf } = await import('../src/moves.ts');
const { liveDiag } = await import('../src/live-diag.ts');
const { liveHome } = await import('../src/live.ts');
const { liveMoves, placesOf } = await import('../src/live-moves.ts');
const { startNotify } = await import('../src/live-notify.ts');
const { words } = await import('../src/live-i18n.ts');
const now = Date.now() / 1000, D = 86400, LANGS = ['en', 'ru', 'tr', 'zh', 'fa'];

// ---- the servers: Frankfurt has three paths, two servers are in Berlin, one is known by its name only, one is the channel for allowlists
const S = (id, node, country, city, protocol, more) => ({ id, name: `${country} ${protocol}`, protocol, node, node_label: '', country, city, via: 'direct', ...more });
const SERVERS = [S('f1', 'nf', 'DE', 'Frankfurt', 'hysteria2'), S('f2', 'nf', 'DE', 'Frankfurt', 'vless'), S('f3', 'nf', 'DE', 'Frankfurt', 'vless', { via: 'warp' }), S('a1', 'na', 'NL', 'Amsterdam', 'vless'),
  S('b1', 'nb', 'DE', 'Berlin', 'awg'), S('b2', 'nc', 'DE', 'Berlin', 'awg'), { id: 'o1', name: '\u{1F1EB}\u{1F1EE} Oulu · HY2', protocol: 'hysteria2' }, S('w1', 'nw', 'NL', 'Amsterdam', 'vless', { purpose: 'whitelist' })];
const sub = (more) => ({ id: 'u1', kind: 'url', name: 'Example VPN', host: 'vpn.example.com', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', notice: '', unsupported: 0, servers: SERVERS, ...more });
const P = (id) => { const s = SERVERS.find((x) => x.id === id); return s ? { id, name: s.name, protocol: s.protocol, sub: 'u1' } : { id, name: '\u{1F1F8}\u{1F1EA} Lund · HY2', protocol: 'hysteria2', sub: 'u1' }; };
let last = 1000;
const M = (from, to, unix = now - 60, more) => ({ n: last--, unix, reason: 'no_server_answers', by: 'service', auto: true, from: P(from), to: P(to), ...more });

// ---- what a move was
const E = (key, name, proto, was = name) => ({ key, name, was, flag: '', proto }), F = E('nf', 'Frankfurt', 'Hysteria2'), FV = E('nf', 'Frankfurt', 'VLESS'), A = E('na', 'Amsterdam', 'VLESS');
const step = (from, to, reason = 'session_lost', by = 'service', auto = by === 'service') => { const s = stepOf({ reason, by, auto }, from, to); return [s.kind, s.name, s.about, s.same, s.proto]; };
assert.deepEqual(step(F, A), ['to', 'Amsterdam', 'Frankfurt', false, false]);
assert.deepEqual(step(F, FV), ['proto', 'VLESS', 'Hysteria2', true, true]);
assert.deepEqual(step(FV, FV), ['path', 'Frankfurt', 'Frankfurt', true, false]);
assert.deepEqual(step(F, A, 'return'), ['back', 'Amsterdam', '', false, false]);
assert.deepEqual(step(F, A, 'upgrade'), ['to', 'Amsterdam', '', false, false]);
assert.deepEqual(step(F, A, ''), ['to', 'Amsterdam', '', false, false]);
assert.deepEqual(step(F, A, '', 'person'), ['pick', 'Amsterdam', '', false, false]);
assert.deepEqual(step(F, A, 'session_lost', 'person'), ['pick', 'Amsterdam', '', false, false], 'a choice has no reason');
assert.deepEqual(step(F, FV, '', 'person'), ['pick', 'Frankfurt · VLESS', '', true, true]);
assert.deepEqual(step(F, A, 'session_lost', 'person', true), ['to', 'Amsterdam', 'Frankfurt', false, false], 'Connect with Auto is no choice of a server');
assert.equal(step(E('', 'Lund', 'Hysteria2'), E('', 'Lund', 'VLESS'))[0], 'proto', 'both are gone: one place by its name');
assert.equal(step(E('', 'Germany', 'Hysteria2'), E('nf', 'Frankfurt', 'VLESS', 'Germany'))[0], 'proto', 'one is gone: by the names of that time');
assert.equal(step(E('nb', 'Berlin 1', 'AmneziaWG', 'Germany'), E('nc', 'Berlin 2', 'AmneziaWG', 'Germany'))[0], 'to', 'two servers of one name');

assert.equal(step({ ...F, sub: 'u1' }, { ...F, sub: 'u2' }, '', 'person', true)[0], 'to', 'two subscriptions have a server of one name');
assert.equal(step({ ...F, sub: 'u1' }, { ...FV, sub: 'u1' })[0], 'proto');

// ---- the days, the order, the runs
const end = (p) => E(p.id, p.id, 'VLESS'), days = (moves, at = now, used = '') => daysOf(moves, end, at, used);
const shape = (moves, at) => days(moves, at).map((d) => [d.when, d.rows.map((run) => run.map((r) => r.n))]);
const at = (n, t, by = 'service') => ({ n, unix: t, reason: 'x', by, auto: by === 'service', from: P('a' + n), to: P('b' + n) }), T = (h, m = 0, d = 26) => unix(2026, 11, d, h, m);
assert.deepEqual(shape([at(1, T(9)), at(3, T(8)), at(2, T(10))]), [['today', [[3], [2], [1]]]], 'by n: the clock was put back');
assert.deepEqual(shape([at(4, T(1)), at(3, T(23, 50, 25)), at(2, T(0, 1, 25)), at(1, T(23, 59, 24))]), [['today', [[4]]], ['yesterday', [[3], [2]]], ['', [[1]]]]);
assert.deepEqual(days([at(1, T(9, 0, 24))])[0].unix, T(9, 0, 24));
// summer time: the day before has 23 hours, or today has 25
assert.deepEqual(shape([at(1, unix(2026, 2, 29, 12))], unix(2026, 2, 30, 0, 30))[0][0], 'yesterday', 'a day of 23 hours');
assert.deepEqual(shape([at(1, unix(2026, 9, 24, 12))], unix(2026, 9, 25, 23, 30))[0][0], 'yesterday', 'a day of 25 hours');
assert.deepEqual(shape([at(1, unix(2025, 11, 31, 12))], unix(2026, 0, 1, 12))[0][0], 'yesterday', 'a new year');
const run = (...gaps) => { let t = T(8), n = 1; return [at(n++, t), ...gaps.map((g) => at(n++, (t += g * 60)))]; };
assert.deepEqual(shape(run(30, 30)), [['today', [[3, 2, 1]]]], 'three, half an hour apart');
assert.deepEqual(shape(run(30, 30.1)), [['today', [[3], [2], [1]]]], 'a longer pause');
assert.deepEqual(shape(run(10)), [['today', [[2], [1]]]], 'two are not many');
assert.deepEqual(shape(run(10, 10, 40, 10)), [['today', [[5], [4], [3, 2, 1]]]]);
assert.deepEqual(shape(run(10, 10, -40, 5, 5)), [['today', [[6, 5, 4], [3, 2, 1]]]], 'the clock was put back in the middle');
assert.deepEqual(shape(run(10, -5, 10)), [['today', [[4, 3, 2, 1]]]], 'and only a little');
assert.deepEqual(shape(run(5, 5, 5, 5).map((m) => (m.n === 3 ? { ...m, by: 'person' } : m))), [['today', [[5], [4], [3], [2], [1]]]], 'a choice ends a run');
assert.deepEqual(shape(run(5, 5, 5).map((m) => (m.n === 4 ? { ...m, by: 'person', auto: true } : m))), [['today', [[4], [3, 2, 1]]]], 'and Connect does');
assert.deepEqual(shape([at(4, T(0, 10)), at(3, T(0, 1)), at(2, T(23, 55, 25)), at(1, T(23, 50, 25))]), [['today', [[4], [3]]], ['yesterday', [[2], [1]]]], 'midnight ends a run');
const nows = (used, moves) => days(moves, now, used).flatMap((d) => d.rows.flat()).filter((r) => r.now).map((r) => r.n);
assert.deepEqual([nows('b2', [at(1, T(8)), at(2, T(9))]), nows('b1', [at(1, T(8)), at(2, T(9))]), nows('', [{ ...at(2, T(9)), to: { ...P('x'), id: '' } }])], [[2], [], []], 'now: the newest only, and only while it is in use');
assert.deepEqual([quietFor(now - 7 * D, now), quietFor(now - 7 * D + 30, now), quietFor(now - 6 * D, now), quietFor(T(0), now), quietFor(T(23, 59, 25), now)], ['week', 'week', 'day', 'today', 'day']);

// ---- the names
const setLang = (lang) => { document.documentElement.lang = lang; };
const names = () => Object.fromEntries([...placesOf(SERVERS)].map(([id, p]) => [id, p.name]));
setLang('en');
assert.deepEqual(names(), { f1: 'Frankfurt', f2: 'Frankfurt', f3: 'Frankfurt', a1: 'Amsterdam', b1: 'Germany · Berlin', b2: 'Germany · Berlin 2', o1: 'Oulu', w1: `Netherlands · ${words().wl[0].charAt(0).toLowerCase() + words().wl[0].slice(1)}` });
setLang('ru'); assert.equal(names().b2, 'Германия · Berlin 2', 'the names follow the language'); setLang('en');

// ---- the screens
const read = (lang, file) => readFileSync(new URL(`../src/screens/${lang}/${file}`, import.meta.url), 'utf8');
let drawn = 0; // how often the screen was asked to draw itself
globalThis.drawn = () => { drawn++; };
const drawing = async (lang, name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(lang, name + '.logic.js')
  .replace(/^import .*$/m, 'class DCLogic { state = {}; constructor(props = {}) { this.props = props; } setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); drawn(); then?.(); } forceUpdate(then) { drawn(); then?.(); } }').replace('this.mxBoot();', '')))).default;
const hist = (moves, more) => ({ kept: 'disk', since_unix: now - 7 * D, moves, ...more });
const st = (state, more) => ({ state, step: '', since_unix: now - 60, server: 'auto', protocol: 'auto', error: '', ...more });
const ON = (id = 'a1', more) => st('connected', { server: P(id).name, server_id: id, protocol: P(id).protocol, ...more });
let Screen = liveMoves(liveDiag(await drawing('en', 'Diag')));
const open = async (moves, { tab = 'mv', status = ON(), ...more } = {}) => {
  answer = { status, 'subs.list': { subs: [sub()] }, 'history.get': Array.isArray(moves) ? hist(moves) : moves, 'diag.get': { state: 'idle', step: 0, pct: 0, error: '', result: null }, 'diag.run': { state: 'running', step: 0, pct: 0, error: '', result: null }, 'log.get': { entries: [] }, ...more };
  calls = [];
  const r = new Screen(); r.context = (name) => calls.push('to ' + name);
  r.componentDidMount(); await settle();
  if (tab !== 'res') { r.renderVals().tPick[tab](); await settle(); }
  return r;
};
const shut = async (r) => { r.componentWillUnmount(); await settle(); };
const line = (m) => [m.at, m.t, m.wC === 'hide' ? '' : m.w, m.f || m.nC, m.nowC === 'hide' ? '' : 'now'];
const rows = (r) => r.renderVals().mv.days.flatMap((d) => d.rows), asked = () => calls.filter((x) => x === 'history.get').length;
const refuse = (code) => () => { throw { code }; }, later = () => { let give; const wait = new Promise((yes) => { give = yes; }); return [() => wait, give]; };

// before anything is known there is no tab; nor with a service that has no such method, and Home's line then leads to the results
{
  const [slow, give] = later();
  let r = await open(slow, { tab: 'res' });
  assert.equal(r.renderVals().mv.has, false, 'the tab before the service has answered');
  mock.timers.tick(400); assert.equal(r.renderVals().mv.has, true, 'a slow service: the tab is there');
  give(hist([])); await settle(); assert.equal(r.renderVals().mv.has, true); await shut(r);
  session['mg.tab'] = 'mv';
  r = await open(refuse('unknown_method'), { tab: 'res' });
  assert.deepEqual([r.renderVals().mv.has, r.renderVals().mv.on, r.state.tab, session['mg.tab']], [false, false, 'res', undefined], 'an older service'); await shut(r);
  r = await open([], { tab: 'res' }); assert.deepEqual([r.renderVals().mv.has, r.renderVals().mv.on], [true, false], 'the service was updated'); await shut(r);
  session['mg.tab'] = 'mv';
  r = await open([], { tab: 'res' }); assert.deepEqual([r.renderVals().mv.on, session['mg.tab']], [true, undefined], "Home's line leads to the tab, once"); await shut(r);
}
// the rows
{
  const moves = [M('f1', 'a1', T(14, 32)), M('f1', 'f2', T(12), { reason: 'session_lost' }), M('f2', 'f3', T(11), { reason: 'degraded' }), M('b1', 'b2', T(10), { reason: 'tunnel_failed' }), M('gone', 'o1', T(9), { reason: 'server_not_found' }),
    M('o1', 'gone', T(8), { reason: 'something_new' }), M('a1', 'f1', T(7), { reason: 'upgrade' }), M('w1', 'f1', T(6), { reason: 'return' }), M('f1', 'a1', T(5), { reason: '', by: 'person', auto: false }), M('a1', 'f2', T(4), { reason: '' }), M('f1', 'f2', T(3), { reason: '', by: 'person', auto: false })];
  const r = await open(moves.toReversed());
  assert.deepEqual(rows(r).map(line), [
    ['14:32', 'Switched to Amsterdam', 'Frankfurt didn’t answer', 'flag-nl', 'now'], ['12:00', 'Changed protocol to VLESS', 'The Hysteria2 connection dropped', 'flag-de', ''], ['11:00', 'New path to Frankfurt', 'Frankfurt worked poorly', 'flag-de', ''],
    ['10:00', 'Switched to Germany · Berlin 2', 'Couldn’t connect to Germany · Berlin', 'flag-de', ''], ['09:00', 'Switched to Oulu', 'The address of Lund wasn’t found', 'flag-fi', ''], ['08:00', 'Switched to Lund', 'Oulu didn’t work', 'gb', ''],
    ['07:00', 'Switched to Frankfurt', 'This path is faster', 'flag-de', ''], ['06:00', 'Back on Frankfurt', 'It’s available on this network again', 'flag-de', ''], ['05:00', 'You picked Amsterdam', '', 'flag-nl', ''], ['04:00', 'Switched to Frankfurt', '', 'flag-de', ''], ['03:00', 'You picked Frankfurt · VLESS', '', 'flag-de', ''],
  ]);
  assert.deepEqual(rows(r).filter((m) => m.wC).map((m) => m.at), ['05:00', '04:00', '03:00'], 'no reason: no second line');
  assert.deepEqual(rows(r).map((m) => m.nC), ['', 'pr', '', '', '', 'gb', '', '', '', '', '']);
  for (const m of rows(r)) { assert.equal(m.t0 + m.tn + m.t1, m.t); assert.equal(m.w0 + m.wn + m.w1, m.w); }
  assert.deepEqual([rows(r)[0].tn, rows(r)[0].wn], ['Amsterdam', 'Frankfurt'], 'the names stand apart: only they are cut');
  assert.equal(r.renderVals().mv.days[0].t, 'Today');
  await emit('mg://status', st('off')); assert.equal(line(rows(r)[0])[4], '', 'VPN is off: no "now"');
  await emit('mg://status', ON('a1', { route: 'bypass' })); assert.equal(line(rows(r)[0])[4], '', 'the bypass is no server');
  await emit('mg://status', ON('f1')); assert.equal(line(rows(r)[0])[4], '', 'another server is in use');
  await shut(r);
}
// two subscriptions: each path is named by its own list, though both lists have a path of that id's name
{
  const other = sub({ id: 'u2', servers: [{ ...SERVERS[0], id: 'z1', node: 'nz', city: 'Munich' }] }), z = { ...P('f1'), id: 'z1', sub: 'u2' };
  const r = await open([{ ...M('a1', 'f1', T(9), { reason: '', by: 'person' }), to: z }, { ...M('z', 'z', T(8), { reason: 'degraded' }), from: { ...P('f1'), sub: 'u1' }, to: { ...P('f1'), id: 'gone', sub: 'u2' } }], { status: st('off') });
  answer['subs.list'] = { subs: [sub(), other] }; await emit('mg://subs', { subs: [sub(), other] });
  assert.equal(rows(r)[0].t, 'Switched to Munich', 'the list of another subscription'); assert.match(rows(r)[1].t, /^Switched to /, 'one name in two subscriptions is not one server'); await shut(r);
}
// what is read, and when; a late answer and a failure change nothing that is on the screen
{
  const r = await open([M('f1', 'a1')]);
  let was = asked(); r.renderVals().tPick.mv(); await settle(); assert.equal(asked(), ++was, 'read when the tab opens');
  await emit('mg://status', ON()); assert.equal(asked(), was, 'the same connection');
  await emit('mg://status', st('reconnecting')); assert.equal(asked(), was);
  answer['history.get'] = hist([M('a1', 'f1'), M('f1', 'a1')]);
  await emit('mg://status', ON('f1', { since_unix: now })); assert.equal(asked(), ++was, 'a new connection'); assert.equal(rows(r).length, 2);
  await emit('mg://status', st('reconnecting')); await emit('mg://status', ON('f1', { since_unix: now })); assert.equal(asked(), ++was, 'the same server again: a move may be between');
  await emit('mg://subs', { subs: [sub()] }); assert.equal(asked(), ++was, 'a subscription went, and its moves with it');
  await emit('mg://service', { up: false }); assert.equal(asked(), was); answer.status = st('off'); await emit('mg://service', { up: true }); assert.equal(asked(), ++was, 'the service is back');
  await emit('mg://status', ON('f1', { since_unix: now })); was = asked(); await emit('mg://status', ON('f1', { since_unix: now })); assert.equal(asked(), was, 'again the same connection'); await emit('mg://status', ON('a1', { since_unix: now })); assert.equal(asked(), ++was, 'another one, and no word between');
  const [first, give] = later();
  answer['history.get'] = first; await emit('mg://subs', { subs: [sub()] });
  answer['history.get'] = hist([M('f1', 'a1')]); await emit('mg://subs', { subs: [sub()] }); assert.equal(rows(r).length, 1);
  give(hist([])); await settle(); assert.equal(rows(r).length, 1, 'a late answer');
  { let fail; answer['history.get'] = () => new Promise((_, no) => { fail = no; }); await emit('mg://subs', { subs: [sub()] }); answer['history.get'] = hist([M('f1', 'a1')]); await emit('mg://subs', { subs: [sub()] });
    fail({ code: 'unknown_method' }); await settle(); assert.deepEqual([r.renderVals().mv.has, r.state.tab], [true, 'mv'], 'a late refusal'); }
  answer['history.get'] = refuse('timeout'); await emit('mg://subs', { subs: [sub()] });
  mock.timers.tick(1000);
  let v = r.renderVals().mv; assert.deepEqual([v.list, v.err, v.load, rows(r).length], [true, false, false, 1], 'a failure leaves the list');
  const [slow, end] = later(); answer['history.get'] = slow; r.read(); await shut(r); was = drawn; end(hist([])); await settle(); assert.equal(drawn, was, 'an answer to a screen that is gone');
}
// waiting, a failure, trying again
{
  const [slow, give] = later(), what = (r) => { const v = r.renderVals().mv; return ['load', 'err', 'empty', 'list'].filter((k) => v[k]).join(); };
  let r = await open(slow);
  mock.timers.tick(320); assert.equal(what(r), '', 'a short wait shows nothing'); const n = drawn; mock.timers.tick(20); assert.ok(drawn > n, 'the sketch is drawn');
  assert.equal(what(r), 'load'); give(hist([])); await settle(); assert.equal(what(r), 'empty'); await shut(r);
  r = await open(refuse('timeout')); assert.deepEqual([what(r), r.renderVals().mv.has], ['err', true]);
  answer['history.get'] = hist([M('f1', 'a1')]); focused = 0; r.renderVals().mv.retry(); await settle(); assert.deepEqual([what(r), focused], ['list', 1], 'the pressed button is gone: the focus is on the tab');
  await emit('mg://subs', { subs: [sub()] }); assert.equal(focused, 1, 'the focus is taken by a press only'); await shut(r);
  r = await open(refuse('timeout')); answer['history.get'] = later()[0]; r.renderVals().mv.retry(); await shut(r); focused = 0; r = await open([M('f1', 'a1')]); assert.equal(focused, 0, 'a press on a screen that was left'); await shut(r);
}
// nothing has moved
for (const [since, text] of [[now - 7 * D, 'The server hasn’t changed in 7 days'], [T(9, 0, 24), 'The server hasn’t changed since Dec 24'], [T(11, 40), 'The server hasn’t changed since 11:40']]) {
  const r = await open(hist([], { since_unix: since })); assert.equal(r.renderVals().mv.emptyT.replace(/\u00a0/g, ' '), text); await shut(r);
}
for (const [keep, is] of [['disk', true], ['memory', false]]) { const r = await open(hist([M('f1', 'a1')], { kept: keep })); assert.equal(r.renderVals().mv.disk, is, `kept: ${keep}`); await shut(r); }
// a run of moves: open, it grows and stays open; the check of the network
{
  const three = [M('f1', 'a1', T(9, 20)), M('a1', 'f1', T(9, 10)), M('f1', 'a1', T(9))].map((m, i) => ({ ...m, n: 53 - i }));
  const r = await open(three);
  let [m] = rows(r); assert.deepEqual([m.many, m.k, m.t, m.x, m.open, m.sub.length], [true, 3, 'The server changed 3 times between 09:00 and 09:20', 'false', false, 0]);
  m.tog(); [m] = rows(r); assert.equal(new Set([m.n, ...m.sub.map((q) => q.n)].map(String)).size, 4, 'a run and its rows have numbers of their own'); assert.deepEqual([m.x, m.c, m.sub.map((q) => q.at)], ['true', 'open', ['09:20', '09:10', '09:00']]); assert.deepEqual(m.sub.map((q) => q.nowC), ['', 'hide', 'hide']);
  answer['history.get'] = hist([{ ...M('a1', 'f1', T(9, 25)), n: 54 }, ...three.slice(0, 2)]); await emit('mg://subs', { subs: [sub()] });
  [m] = rows(r); assert.deepEqual([m.open, m.sub.length, m.sub[0].n], [true, 3, 54], 'a run that grew, and lost its oldest');
  m.tog(); assert.equal(rows(r)[0].open, false); await emit('mg://subs', { subs: [sub()] }); assert.equal(rows(r)[0].open, false, 'closed for good');
  { const x = await open(three), had = rows(x)[0].n; answer['history.get'] = hist([{ ...M('a1', 'f1', T(9, 25)), n: 54 }, ...three]); await emit('mg://subs', { subs: [sub()] }); assert.deepEqual([rows(x)[0].k, rows(x)[0].n], [4, had], 'a run that grew keeps its number, and the focus with it');
    answer['history.get'] = hist([{ ...M('a1', 'f1', T(9, 25)), n: 54 }, ...three.slice(0, 2)]); await emit('mg://subs', { subs: [sub()] }); assert.deepEqual([rows(x)[0].k, rows(x)[0].n], [3, had], 'and so does one whose oldest move is over a week old'); await shut(x); }
  for (const [reasons, whyC] of [[['upgrade', 'return', ''], 'hide'], [['upgrade', 'degraded', 'return'], ''], [['new_code', '', ''], '']]) { const x = await open(three.map((m, i) => ({ ...m, reason: reasons[i] }))); assert.equal(rows(x)[0].whyC, whyC, `an unstable connection, by the reasons ${reasons}`); await shut(x); }
  for (const [to, text] of [['f2', 'The path changed 3 times at 09:00'], ['a1', 'The server changed 3 times at 09:00']]) { const x = await open([1, 2, 3].map(() => M('f1', to, T(9)))); assert.equal(rows(x)[0].t, text); await shut(x); }
  answer['history.get'] = hist(three);
  // the place in the list is kept
  const row = (n, top) => ({ dataset: { n: String(n) }, getBoundingClientRect: () => ({ top, bottom: top + 50 }) });
  let on = [row(53, -80), row(52, -20), row(51, 40)];
  list = { scrollTop: 100, getBoundingClientRect: () => ({ top: 0 }), querySelectorAll: () => on };
  const draw = r.forceUpdate; r.forceUpdate = (then) => { on = [row(54, -80), row(53, -20), row(52, 40), row(51, 100)]; draw.call(r, then); };
  await emit('mg://subs', { subs: [sub()] }); assert.equal(list.scrollTop, 160, 'a new row above moves the list, not what is read');
  // reading inside an open run: its rows are inside its own row, which stays where it is
  on = [row(99, -300), row(53, -80), row(52, -20), row(51, 40)]; on[0].getBoundingClientRect = () => ({ top: -300, bottom: 400 }); list.scrollTop = 100;
  r.forceUpdate = (then) => { const run = on[0]; on = [run, row(54, -80), row(53, -20), row(52, 40), row(51, 100)]; draw.call(r, then); };
  await emit('mg://subs', { subs: [sub()] }); assert.equal(list.scrollTop, 160, 'a new row inside the run that is read');
  // no row begins in view: the innermost that is seen; one does: that one, whatever becomes of the ones above and below
  for (const [tops, then, want] of [[[-300, -80, -20], [-300, -20, 40], 160], [[-300, -10, 40, 90], [-300, 0, 90, 200], 150]]) {
    const at = ([g, ...its]) => [row('g51', g), ...its.map((y, i) => row(53 - i, y))].map((x, i) => (i ? x : { ...x, getBoundingClientRect: () => ({ top: g, bottom: 400 }) }));
    on = at(tops); list.scrollTop = 100; r.forceUpdate = (go) => { on = at(then); draw.call(r, go); };
    await emit('mg://subs', { subs: [sub()] }); assert.equal(list.scrollTop, want, `the place in a run: ${tops}`);
  }
  on = [row(53, 0), row(52, 60)]; list.scrollTop = 0; r.forceUpdate = (then) => { on = [row(54, 0), row(53, 60), row(52, 120)]; draw.call(r, then); }; await emit('mg://subs', { subs: [sub()] }); assert.equal(list.scrollTop, 0, 'at the top it shows the new row'); r.forceUpdate = draw;
  // and the focus: the button of that run, wherever the run is now
  let got = ''; const group = { ...row(51, 0), querySelector: (what) => ({ focus: () => { got = what; } }) }, button = { classList: ['mv-gb'], closest: (what) => (what === '.mv-gr' ? group : button) };
  document.activeElement = button; on = [row(54, 0), group]; await emit('mg://subs', { subs: [sub()] }); assert.equal(got, 'button.mv-gb'); 
  // two of its moves are left: they have rows of their own and no button, and the focus is not lost
  got = ''; focused = 0; r.forceUpdate = (then) => { on = [row(54, 0), row(53, 60)]; draw.call(r, then); }; await emit('mg://subs', { subs: [sub()] }); r.forceUpdate = draw; assert.deepEqual([got, focused], ['', 1], 'the button of a run that is a run no more had the focus');
  document.activeElement = document.body; list = null;
  // the numbers begin anew, as in a service that keeps the history in memory only: the run is another one
  if (!rows(r)[0].open) rows(r)[0].tog(); assert.equal(rows(r)[0].open, true);
  answer['history.get'] = hist([]); await emit('mg://subs', { subs: [sub()] }); answer['history.get'] = hist([{ ...three[0], n: 60 }, ...three]); await emit('mg://subs', { subs: [sub()] });
  assert.equal(rows(r)[0].open, false, 'moves that are gone are remembered as open');
  focused = 0; calls = []; r.renderVals().mv.check(); await settle();
  assert.deepEqual([r.state.tab, calls.includes('diag.run'), focused], ['res', true, 1], '"Check network"');
  r.setState({ tab: 'mv', ck: 'run' }); calls = []; r.renderVals().mv.check(); await settle(); assert.deepEqual([r.state.tab, calls.includes('diag.run')], ['res', false], 'one check at a time');
  await shut(r);
}
// a move is a week old at three in the afternoon, not at midnight
{ const r = await open([{ ...M('f1', 'a1'), unix: now - 7 * D + 90 }]), was = asked(); mock.timers.tick(60_000); await settle(); assert.equal(asked(), was, 'asked for before the week was over');
  answer['history.get'] = hist([]); mock.timers.tick(60_000); await settle(); assert.deepEqual([asked(), r.renderVals().mv.list], [was + 1, false], 'a move of more than a week ago stays until midnight'); mock.timers.tick(120_000); await settle(); assert.equal(asked(), was + 1); await shut(r); mock.timers.setTime(now * 1000); }
// and so is a week without a move
{ const r = await open(hist([], { since_unix: now - 7 * D + 150 })), was = asked(), said = () => r.renderVals().mv.emptyT.includes('in 7 days'); assert.equal(said(), false); mock.timers.tick(60_000); await settle(); assert.equal(asked(), was, 'asked for before the week was over');
  mock.timers.tick(60_000); await settle(); assert.deepEqual([asked(), said()], [was + 1, true], 'the empty list says "since" until midnight'); mock.timers.tick(180_000); await settle(); assert.equal(asked(), was + 1); await shut(r); mock.timers.setTime(now * 1000); }
// midnight, with the tab open
{ const r = await open([M('f1', 'a1')]); r.renderVals(); const n = drawn; mock.timers.tick(61_000); assert.equal(drawn, n); mock.timers.setTime(unix(2026, 11, 27, 0, 0, 30) * 1000); mock.timers.tick(61_000); await settle(); assert.ok(drawn > n); assert.equal(r.renderVals().mv.days[0].t, 'Yesterday');
  // the service has left out what is over 7 days old by the next one; nothing is asked between two midnights
  const was = asked(); mock.timers.tick(300_000); await settle(); assert.equal(asked(), was, 'asked without need'); answer['history.get'] = hist([]);
  mock.timers.setTime(unix(2026, 11, 28, 0, 0, 30) * 1000); mock.timers.tick(61_000); await settle(); assert.deepEqual([asked(), r.renderVals().mv.list, r.renderVals().mv.empty], [was + 1, false, true], 'the week is over, and the move stays');
  // something else draws the screen right after midnight: the new day is asked for all the same
  mock.timers.setTime(unix(2026, 11, 29, 0, 0, 10) * 1000); r.renderVals(); mock.timers.tick(61_000); await settle(); assert.equal(asked(), was + 2, 'a drawing took the place of a reading'); await shut(r); mock.timers.setTime(now * 1000); }
// asked before midnight, answered after it: the answer is of the day before, so the new day asks again
{ const r = await open([M('f1', 'a1')]); let give; mock.timers.setTime(unix(2026, 11, 26, 23, 59, 59) * 1000); answer['history.get'] = () => new Promise((yes) => { give = yes; }); void emit('mg://subs', { subs: [sub()] }); await settle();
  mock.timers.setTime(unix(2026, 11, 27, 0, 0, 1) * 1000); give(hist([M('f1', 'a1')])); await settle(); const was = asked(); answer['history.get'] = hist([]); mock.timers.tick(61_000); await settle(); assert.equal(asked(), was + 1, 'the answer of yesterday is taken for that of today'); await shut(r); mock.timers.setTime(now * 1000); }
// a protocol with the name of something every object has
for (const odd of ['constructor', '__proto__', 'toString']) { const m = M('f1', 'a1'); m.from = { ...m.from, id: 'gone', protocol: odd }; const r = await open([m]); assert.equal(r.renderVals().mv.days[0].rows.length, 1, odd); await shut(r); }
// a reading that failed with a list on the screen is tried again each minute until one succeeds, and only with the tab open
{ const r = await open([M('f1', 'a1')]); answer['history.get'] = refuse('timeout'); await emit('mg://subs', { subs: [sub()] }); const was = asked();
  mock.timers.tick(60_000); await settle(); mock.timers.tick(60_000); await settle(); assert.equal(asked(), was + 2, 'an old list, and nobody asks again');
  r.setState({ tab: 'res' }); mock.timers.tick(60_000); await settle(); assert.equal(asked(), was + 2, 'asked for a tab that is not open'); r.setState({ tab: 'mv' });
  answer['history.get'] = hist([]); mock.timers.tick(60_000); await settle(); assert.deepEqual([asked(), r.renderVals().mv.empty], [was + 3, true]); mock.timers.tick(120_000); await settle(); assert.equal(asked(), was + 3); await shut(r);
  // the error with its "Try again" stays as it is
  const e = await open(refuse('timeout')), had = asked(); mock.timers.tick(120_000); await settle(); assert.equal(asked(), had, 'the error card asks by itself'); await shut(e); mock.timers.setTime(now * 1000); }

// ---- Home's line
const Sw = (from, more) => ({ from_protocol: P(from).protocol, from_server: P(from).name, reason: 'no_server_answers', unix: T(14, 32), ...more });
const flat = (text) => text.replace(/\u00a0/g, ' ');
let Home = liveHome(await drawing('en', 'Main'));
const home = (status, more) => { const r = new Home(); r.context = (name) => calls.push('to ' + name); return Object.assign(r, { subsList: [sub()], live: status, ...more }).renderVals().det; };
const said = (from, to, more) => flat(home(ON(to, { switched: Sw(from, more) })).t);
const LINES = [['f1', 'a1'], ['f1', 'f2'], ['f1', 'a1', { unix: T(23, 10, 25), reason: 'verify_failed' }], ['f1', 'a1', { unix: T(23, 10, 24), reason: 'tunnel_failed' }], ['f1', 'a1', { reason: 'something_new' }]];
assert.deepEqual(LINES.map((x) => said(...x)), ['Switched to Amsterdam at 14:32: Frankfurt didn’t answer', 'Changed protocol at 14:32: Hysteria2 didn’t answer', 'Switched to Amsterdam yesterday at 23:10: Frankfurt passed no traffic', 'Switched to Amsterdam on Dec 24 at 23:10: couldn’t connect to Frankfurt', 'Switched to Amsterdam at 14:32: Frankfurt didn’t work']);
for (const reason of ['constructor', 'toString', '__proto__']) { const x = await open([M('f1', 'a1', T(9), { reason })]); assert.deepEqual([rows(x)[0].w, flat(home(ON('a1', { switched: Sw('f1', { reason }) })).t)], ['Frankfurt didn’t work', 'Switched to Amsterdam at 14:32: Frankfurt didn’t work'], `a code that is not known: ${reason}`); await shut(x); }
assert.equal(said('b1', 'a1'), 'Switched to Amsterdam at 14:32: DE awg didn’t answer', 'two servers have that name: no city is guessed');
assert.equal(said('b1', 'b2'), 'Switched to Germany · Berlin 2 at 14:32: Germany · Berlin didn’t answer', 'the server in use is not the one that failed');
assert.equal(flat(home(ON('a1', { switched: { ...Sw('f1'), from_server: 'Same', from_protocol: 'awg' } }), { subsList: [sub({ servers: [SERVERS[3], { ...SERVERS[1], id: 'x', name: 'Same' }, { ...SERVERS[4], id: 'y', name: 'Same' }] })] }).t), 'Switched to Amsterdam at 14:32: Berlin didn’t answer', 'by its name and its protocol');
assert.equal(said('f2', 'f3'), 'Changed path at 14:32: Frankfurt didn’t answer', 'the path in use is not the one that failed');
assert.equal(said('gone', 'a1'), 'Switched to Amsterdam at 14:32: Lund didn’t answer');
assert.equal(said('a1', 'f1', { reason: 'return' }), 'Switched to Frankfurt at 14:32: it’s available on this network again');
{
  calls = []; const d = home(ON('a1', { switched: Sw('f1') })); assert.deepEqual([d.on, d.mv], [false, true]); d.go(); assert.deepEqual([calls, session['mg.tab']], [['to Diag'], 'mv']); delete session['mg.tab'];
  const back = home(ON('a1', { switched: Sw('f1'), renewed_unix: now - 10 })); assert.deepEqual([back.on, !!back.mv, back.t], [true, false, words().renewed[0]], 'the newer of the two');
  assert.equal(home(ON('a1', { switched: Sw('f1', { unix: now - 5 }), renewed_unix: now - 10 })).mv, true);
  // a channel for allowlists was chosen by hand: nothing moved it. The list of another subscription is not the one in use
  assert.ok(!home(ON('w1', { switched: Sw('f1') }), { state: { ...new Home().state, sel: 'w1' } }).mv, 'the channel for allowlists');
  assert.match(flat(home(ON('a1', { switched: Sw('f1') }), { subsList: [sub({ id: 'u0', servers: [{ ...SERVERS[0], id: 'q', city: 'Munich' }] }), sub()] }).t), /Amsterdam at 14:32: Frankfurt/, 'by the subscription in use');
  for (const s of [ON(), st('off', { switched: Sw('f1') })]) { const x = home(s); assert.ok(!x.on && !x.mv, 'no line'); }
}

// ---- the styles: Persian and Chinese have files of their own, and the tab looks the same in them
{
  const rules = (file) => readFileSync(new URL('../src/design/' + file, import.meta.url), 'utf8').split(/\r?\n/).filter((l) => /^\.mv[a-z]*[-\s.>{:,]/.test(l));
  const base = rules('app.css'); assert.ok(base.length > 30 && base.includes('.mv-gh>.lsb{grid-column:2}'));
  for (const file of ['app.fa.css', 'app.zh.css']) assert.deepEqual(rules(file), base, `${file}: the tab's rules`);
}

// ---- the notification
// the window started before the service: the list of servers comes with it, and a move on the same server is told as one
{
  const own = ['mg://status', 'mg://subs', 'mg://service'], kept = own.map((name) => events[name]), told = async (status) => { calls = []; await emit('mg://status', status); return calls.filter((x) => x.body).map((x) => x.body); };
  const renamed = sub({ servers: SERVERS.map((s) => ({ ...s, city: s.city && 'New ' + s.city })) }), move = async () => { await told(ON('f2')); return told(ON('f3')); };
  for (const name of own) events[name] = [];
  answer = { status: refuse('service_down'), 'subs.list': refuse('service_down') }; startNotify(); await settle();
  await emit('mg://service', { up: false }); assert.equal(calls.filter((x) => x === 'subs.list').length, 1, 'asked of a service that is not there');
  const [slow, give] = later(); answer['subs.list'] = slow; await emit('mg://service', { up: true });
  await emit('mg://subs', { subs: [renamed] }); give({ subs: [sub()] }); await settle(); assert.deepEqual(await move(), ['New path to New Frankfurt.'], 'a late answer replaced a newer list');
  calls = []; await emit('mg://service', { up: true }); assert.ok(!calls.includes('subs.list'), 'asked with a list at hand');
  for (const name of own) events[name] = [];
  answer = { status: refuse('service_down'), 'subs.list': refuse('service_down') }; startNotify(); await settle(); answer['subs.list'] = { subs: [{ ...renamed, expire_unix: now + 1.5 * D }] }; calls = []; await emit('mg://service', { up: true }); assert.deepEqual(calls.filter((x) => x.body), [], 'the list was asked for its names only'); assert.deepEqual(await move(), ['New path to New Frankfurt.'], 'no list after the service came up');
  own.forEach((name, i) => { events[name] = kept[i]; });
}
{
  answer = { status: ON('f1'), 'subs.list': { subs: [sub()] } }; startNotify(); await settle();
  const told = async (status) => { calls = []; await emit('mg://status', status); return calls.filter((x) => x.body).map((x) => x.body); };
  const fresh = { switched: Sw('f1', { unix: now - 5 }) };
  assert.deepEqual(await told(ON('a1', fresh)), ['Mistgate moved you to Amsterdam. Frankfurt didn’t answer.']); assert.deepEqual(await told(ON('a1', fresh)), []);
  await told(ON('f1'));
  assert.deepEqual(await told(ON('f2', { switched: Sw('f1', { unix: now - 5, reason: 'session_lost' }) })), ['Mistgate moved you to VLESS. The Hysteria2 connection dropped.'], 'only the protocol has changed');
  assert.deepEqual(await told(ON('f3', { switched: Sw('f2', { unix: now - 5 }) })), ['New path to Frankfurt. Frankfurt didn’t answer.'], 'the server stayed');
  assert.deepEqual(await told(ON('f2', { switched: Sw('f2', { unix: now - 500 }) })), ['New path to Frankfurt.'], 'and no reason is known');
  await told(ON('f1')); await told(ON('a1', fresh)); assert.deepEqual(await told(ON('f2', fresh)), ['Mistgate moved you to Frankfurt.'], 'a minute has not gone, and the note is of the move before');
  for (const other of [{ from_server: 'Elsewhere' }, { from_protocol: 'trojan' }]) { await told(ON('f1')); assert.deepEqual(await told(ON('a1', { switched: { ...fresh.switched, ...other } })), ['Mistgate moved you to Amsterdam.'], `not the way it was on: ${JSON.stringify(other)}`); }
  await told(ON('f2'));
  assert.deepEqual(await told(ON('a1', { switched: Sw('f1', { unix: now - 500 }) })), ['Mistgate moved you to Amsterdam.'], 'the reason is of an earlier move');
  for (const reason of ['upgrade', 'return']) { await told(ON('a1')); assert.deepEqual(await told(ON('f1', { reason })), ['Mistgate moved you to Frankfurt.'], `${reason}: a move by choice, and nothing is said of the last way`); }
}

// ---- five languages: every word is there, and the counts
const skeleton = (html) => html.replace(/<div (lang="en" )?class="dev[ "][\s\S]*/, '').match(/<sc-if value="\{\{mv\.on[\s\S]*?(?=<sc-if value="\{\{isLog)/)[0].replace(/>[^<>{}]+</g, '><').replace(/(aria-label)="[^"]*"/g, '$1');
for (const lang of LANGS) {
  setLang(lang);
  const W = words().mv, html = read(lang, 'Diag.html'), en = read('en', 'Diag.html');
  assert.equal(skeleton(html), skeleton(en), `${lang}: the tab is built as in English`);
  assert.match(html, /<sc-if value="\{\{mv\.has\}\}"[^>]*><button class="\{\{tCls\.mv\}\}" role="tab" aria-selected="\{\{tOn\.mv\}\}" onClick="\{\{tPick\.mv\}\}">.*[^\s<>]<\/button><\/sc-if>/, `${lang}: the tab`);
  assert.match(html, /<button class="mv-gb" onClick="\{\{m\.tog\}\}" aria-expanded="\{\{m\.x\}\}">/); assert.match(html, /<button class="lsb sm" onClick="\{\{mv\.check\}\}"[^>]*>[^<]+</); assert.match(html, /<sc-if value="\{\{mv\.disk\}\}"[^>]*><p class="mv-ft">[^<]+</);
  assert.match(read(lang, 'Main.html'), /<button class="mvl[^"]*" onClick="\{\{det\.go\}\}" title="\{\{det\.t\}\}">/);
  assert.deepEqual(Object.keys(W.why).sort(), ['degraded', 'no_server_answers', 'other', 'server_not_found', 'session_lost', 'tunnel_failed', 'verify_failed']);
  const holes = (text, want, where) => assert.deepEqual((text.match(/\{\w\}/g) ?? []).sort().join(''), want, `${lang}, ${where}: "${text}"`);
  for (const [code, both] of Object.entries(W.why)) for (const x of both) holes(x, '{n}', code);
  { const x = W.pathNote('Q', 'Why'); assert.ok(x.startsWith(W.path.replace('{n}', 'Q')) && x.includes('Why') && !/undefined|\.\./.test(x + W.pathNote('Q', '')), `${lang}: ${x}`); }
  for (const k of ['to', 'back', 'proto', 'path', 'pick']) holes(W[k], '{n}', k);
  holes(W.home.to, '{n}{w}{y}', 'home'); holes(W.home.proto, '{w}{y}', 'home'); holes(W.home.path, '{w}{y}', 'home'); holes(W.when[0], '{t}', 'when'); holes(W.when[1], '{t}', 'when'); holes(W.when[2], '{d}{t}', 'when'); holes(W.sinceTime, '{t}', 'since');
  for (const n of [2, 3, 21]) for (const server of [true, false]) { const x = W.many(n, '09:00', '09:20', server), y = W.many(n, '09:00', '09:00', server); assert.ok(x.includes(String(n)) && x.includes('09:00') && x.includes('09:20')); assert.equal(y.split('09:00').length, 2, `${lang}: "${y}"`); assert.notEqual(x, W.many(n, '09:00', '09:20', !server)); }
  Screen = liveMoves(liveDiag(await drawing(lang, 'Diag'))); Home = liveHome(await drawing(lang, 'Main'));
  const r = await open([M('f1', 'a1', T(14)), M('f1', 'f2', T(12), { reason: 'tunnel_failed' }), M('f1', 'a1', T(9, 0, 25), { reason: 'return' }), M('f1', 'a1', T(9, 0, 22), { reason: 'upgrade' })]);
  const text = JSON.stringify([r.renderVals().mv, ...LINES.map((x) => said(...x)), names()]); assert.doesNotMatch(text, /undefined|\{\w\}|NaN/, lang);
  for (const m of rows(r)) assert.equal(m.w.charAt(0), m.w.charAt(0).toLocaleUpperCase(words().locale), `${lang}: "${m.w}" begins a line`);
  assert.equal(new Set(r.renderVals().mv.days.map((d) => d.t)).size, 3); await shut(r);
}
setLang('ru');
{
  const W = words().mv, many = (n) => W.many(n, '19:00', '21:00', true);
  assert.deepEqual([3, 5, 21, 22, 11, 12, 100].map((n) => many(n).split(' менялся ')[1]), ['3 раза', '5 раз', '21 раз', '22 раза', '11 раз', '12 раз', '100 раз']);
  assert.equal(many(6), 'С 19:00 до 21:00 сервер менялся 6 раз'); assert.equal(W.many(3, '19:00', '19:00', true), 'В 19:00 сервер менялся 3 раза'); assert.equal(W.many(3, '19:00', '21:00', false), 'С 19:00 до 21:00 путь менялся 3 раза');
  Home = liveHome(await drawing('ru', 'Main'));
  assert.deepEqual(LINES.map((x) => said(...x)), ['Перешли на Amsterdam в 14:32: Frankfurt не ответил', 'Сменили протокол в 14:32: Hysteria2 не ответил', 'Перешли на Amsterdam вчера в 23:10: Frankfurt не пропускал трафик', 'Перешли на Amsterdam 24 декабря в 23:10: не удалось подключиться к серверу Frankfurt', 'Перешли на Amsterdam в 14:32: Frankfurt не работал']);
  Screen = liveMoves(liveDiag(await drawing('ru', 'Diag')));
  const empty = async (since) => { const r = await open(hist([], { since_unix: since })), t = r.renderVals().mv.emptyT; await shut(r); return flat(t); };
  assert.deepEqual([await empty(now - 7 * D), await empty(T(9, 0, 24)), await empty(T(9, 0, 22))], ['За 7 дней сервер не менялся', 'Сервер не менялся с 24 декабря', 'Сервер не менялся с 22 декабря']);
  assert.deepEqual([W.since('2 января'), W.since('2\u00a0января'), W.since('21 января')].map(flat), ['Сервер не менялся со 2 января', 'Сервер не менялся со 2 января', 'Сервер не менялся с 21 января']);
}
await settle(); assert.deepEqual(lost, [], 'nobody took an error');
console.log('server changes: the days, the rows, the names, the tab, the line on Home and the notification passed in 5 languages');
process.exit(0); // the screens' clocks
