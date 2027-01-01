// What this checks: "What to do" on Diagnostics. what.ts: every reason, their order (the first that fits is the one shown),
// an old check, an error that a later check has disproved, a server to go over to only where one was chosen by hand, and
// a program that only filters traffic is no other VPN. live-what.ts: what the button asks of the service, how it ends
// (helped, another reason, no reason, no answer), "Cancel", late answers, a double click, a visit to another screen and the
// time limit. And the card in five languages: no word is missing. It runs the app's own code against a stand-in of the service.
// Run: node --experimental-strip-types tools/check-what.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { mock } from 'node:test';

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
const keys = new Set(); // who hears the keyboard
globalThis.document = { hidden: false, documentElement: { lang: 'en' }, body: {}, activeElement: null, addEventListener: (name, f) => { if (name === 'keydown') keys.add(f); }, removeEventListener: (name, f) => keys.delete(f), querySelector: () => null, querySelectorAll: () => [] };
const store = () => { const kept = {}; return [kept, { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); }, removeItem: (key) => { delete kept[key]; } }]; };
const [kept, local] = store(), [session, perWindow] = store();
globalThis.localStorage = local; globalThis.sessionStorage = perWindow;
// the service: `answer` says what each call gives, `calls` keeps what was asked
let answer = {}, calls = [];
const events = {}, handlers = [];
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, setInterval: none, clearInterval: none, clearTimeout, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: (name, id) => { delete events[name]?.[id]; } }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') return (events[a.event] ??= []).push(handlers[a.handler]) - 1;
    if (cmd.startsWith('plugin:')) return null;
    const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
    if (!['status', 'diag.get', 'subs.list', 'settings.get', 'log.get'].includes(name)) calls.push(name === 'connect' ? `connect ${a.params.server}` : name);
    const got = await (typeof give === 'function' ? give(a) : give ?? {});
    if (name === 'connect' && got.state) answer.status = got; // from now on the service says that of itself
    return got;
  },
} };
const lost = []; // what was thrown and nobody took
process.on('unhandledRejection', (err) => lost.push(err));
mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'], now: 1_766_620_000_000 });
const settle = async () => { for (let i = 0; i < 40; i++) await Promise.resolve(); await new Promise(setImmediate); };

const { what, isCause, whyStopped, whyBlocked, subCause } = await import('../src/what.ts');
const { liveDiag } = await import('../src/live-diag.ts');
const { work, drop, cancel, onResult } = await import('../src/live-what.ts');
const { connectVPN } = await import('../src/live-settings.ts'), { disconnectVPN, noteAsk } = await import('../src/asks.ts'), { unblock } = await import('../src/unblock.ts');
const { words } = await import('../src/live-i18n.ts');

// ---- the parts: four servers on four nodes, the chosen one is s1
const now = Date.now() / 1000, DAY = 86400, at = now - 120;
const S = (id, city, more) => ({ id, name: `${city} ${id}`, protocol: 'hysteria2', node: 'n-' + city, node_label: '', country: 'DE', city, via: 'direct', ...more });
const SERVERS = [S('s1', 'Frankfurt'), S('s2', 'Amsterdam'), S('s3', 'Bucharest'), S('s4', 'Helsinki')];
const sub = (more) => ({ id: 'u1', kind: 'url', name: 'Example VPN', host: 'vpn.example.com', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', notice: '', unsupported: 0, servers: SERVERS, ...more });
const row = (id, reason = '', rtt = 40) => ({ id, name: id, protocol: 'hysteria2', verdict: reason ? (reason === 'auth_rejected' ? 'config' : 'down') : 'ok', reason, rtt_ms: reason ? 0 : rtt });
const all = (reason) => SERVERS.map((x) => row(x.id, reason)), UP = [row('s1'), row('s2', '', 50), row('s3', '', 30), row('s4', '', 60)], ONE = [row('s1', 'no_answer'), ...UP.slice(1)];
const result = (more) => ({ at_unix: at, sub: 'u1', network: { kind: 'wifi' }, servers: UP, route: { verdict: 'ok', hop: 0, total: 9 }, udp: { verdict: 'ok' }, nat: { verdict: 'open' }, dns: { verdict: 'ok', checked: 11, replaced: 0 }, foreign: { verdict: 'ok', total: 10, open: 10 }, freeze: { verdict: 'ok', targets: [] }, neighbours: [], ...more });
const diag = (more, state) => ({ state: 'done', step: 4, pct: 100, error: '', result: result(more), ...state });
const failed = (error, r = null) => ({ state: 'failed', step: 0, pct: 0, error, result: r }), IDLE = { state: 'idle', step: 0, pct: 0, error: '', result: null };
const st = (state, error = '', more) => ({ state, step: '', since_unix: at + 60, server: 'auto', protocol: 'auto', error, ...more });
const err = (error, more) => st('error', error, more), OFF = st('off'), ON = (id = 's2') => st('connected', '', { server: 'Example', server_id: id });
const NO_NET = { servers: all('no_answer'), foreign: { verdict: 'unknown', total: 10, open: 0 }, route: { verdict: 'unknown' }, nat: { verdict: 'unknown' }, freeze: { verdict: 'unknown', targets: [] } };
const VPN = { neighbours: [{ kind: 'process', name: 'Example Secure', up: true }] }, FOUND = { nat: { verdict: 'limited' } };

// ---- the reason
const see = (status, u, d, prefs = {}) => what(status, u, d, now, { server: 'auto', portal: '', clean: true, ...prefs });
const is = (want, title, ...x) => assert.equal(see(...x).id, want, title);
const HAND = { server: 's1' }, MINE = { server: 's1' }; // the choice in the window, and the session's own server
const CAUSES = { // each by itself, and everything that is needed to have it: a later one never hides an earlier one
  expired: { sub: { expire_unix: now - 3 * DAY } }, traffic: { sub: { used_bytes: 5, total_bytes: 5 } }, removed: { sub: { error: 'device_removed' } }, portal: { prefs: { portal: 'cpa' } },
  ks: { status: st('blocked', 'kill_switch') }, offline: { status: err('offline') }, clock: { result: { clock_off_s: -2 * DAY } }, other: { result: VPN }, key: { status: err('auth_rejected') },
  server: { result: { servers: ONE }, prefs: HAND }, start: { status: err('tunnel_failed') }, noflow: { status: err('verify_failed') }, cert: { status: err('cert_rejected') }, ipv6: { status: err('no_ipv6') },
};
const mix = (...parts) => [Object.assign(err('no_server_answers'), ...parts.map((p) => p.status), parts.some((p) => p.prefs?.server) ? MINE : {}), sub(Object.assign({}, ...parts.map((p) => p.sub))), diag(Object.assign({}, ...parts.map((p) => p.result))), Object.assign({}, ...parts.map((p) => p.prefs))];
const order = Object.keys(CAUSES);
for (const [i, id] of order.entries()) {
  assert.ok(isCause(id)); is(id, `${id} by itself`, ...mix(CAUSES[id]));
  for (const later of order.slice(i + 1)) is(id === 'server' && later === 'ipv6' ? later : id, // there the silence has that very reason
    `${id} and ${later}: the first is the reason`, ...mix(CAUSES[later], CAUSES[id]));
}
for (const id of ['silent', 'nothing', 'ok', 'old', '']) assert.ok(!isCause(id));
is('expired', 'ended, and no date is told', err('auth_rejected'), sub({ error: 'inactive', notice: 'expired' }), diag()); assert.equal(see(err('auth_rejected'), sub({ error: 'inactive', notice: 'expired' }), diag()).unix, 0);
is('traffic', 'the panel says it is used up', err('auth_rejected'), sub({ error: 'inactive', notice: 'limited' }), diag());
// the owner's announcement does not hide why the subscription has stopped, and is not in the subscription's own line
is('expired', 'ended, with an announcement', err('auth_rejected'), sub({ error: 'inactive', stopped: 'expired', notice: 'Pay by Friday' }), diag());
is('traffic', 'used up, with an announcement', err('auth_rejected'), sub({ error: 'inactive', stopped: 'limited', notice: 'Pay by Friday' }), diag());
{
  const says = { limited: 'The traffic is used up', device_blocked: 'This device is blocked', user_inactive: 'It is not active' };
  const why = (more) => whyStopped({ error: 'inactive', ...more }, says);
  assert.equal(why({ stopped: 'limited', notice: 'Pay by Friday' }), 'The traffic is used up');
  assert.equal(why({ notice: 'limited' }), 'The traffic is used up', 'an older service');
  assert.equal(why({ notice: 'Pay by Friday' }), says.user_inactive, 'an older service with an announcement');
  for (const stopped of ['paused', 'device_blocked', 'constructor']) assert.equal(why({ stopped, notice: 'Pay by Friday' }), says.user_inactive, 'a status without words');
  // brief: without what to do about it, in five languages
  const all = readFileSync(new URL('../src/live-i18n.ts', import.meta.url), 'utf8').match(/subErr: \{.*?\}(?=,\r?\n)/g).map((x) => JSON.parse(x.slice(8)));
  assert.equal(all.length, 5);
  for (const words of all) for (const stopped of ['disabled', 'expired', 'limited', 'app_disabled', 'paused']) {
    const [full, brief] = [false, true].map((x) => whyStopped({ error: 'inactive', stopped }, words, x));
    assert.equal(full, words[stopped] ?? words.user_inactive); assert.ok(brief && !/[·•‧]/.test(brief) && (['app_disabled', 'paused'].includes(stopped) ? full.startsWith(brief + ' · ') : full === brief), `${full}: brief is ${brief}`);
  }
  // Home without servers: whose move it is, and nothing about an update when the owner has stopped it
  const home = (more) => whyBlocked({ error: 'inactive', servers: [], ...more });
  assert.deepEqual([home({ stopped: 'disabled', notice: 'Pay by Friday' }), home({ notice: 'disabled' }), home({ stopped: 'limited' }), home({ error: 'app_disabled' }), home({ stopped: 'expired' })], ['off', 'off', 'over', 'noapp', 'ended']);
  assert.deepEqual([home({ stopped: 'paused' }), home({ error: '' }), home({ error: 'app_disabled', servers: SERVERS }), whyBlocked(null)], ['', '', '', '']);
  const cause = (stopped, expire_unix, error = 'inactive') => subCause({ ...sub({ error, stopped, expire_unix }), servers: [] }, now);
  assert.deepEqual([cause('limited', now - 60), cause('limited', 0, 'offline'), cause('expired', now + 60, 'offline'), cause('', now - 60, '')], ['traffic', 'traffic', 'expired', 'expired']);
  assert.deepEqual([cause('disabled', now - 60), cause('app_disabled', now - 60, 'app_disabled'), cause('disabled', now - 60, 'offline')], ['', '', ''], 'Diagnostics gives the date for the panel’s reason');
  // a link that is not managed keeps its servers with this code: its date and traffic still tell why there is no VPN
  is('expired', 'app_disabled with servers, and the date has passed', OFF, sub({ error: 'app_disabled', expire_unix: now - 5 }), diag());
  is('traffic', 'app_disabled with servers, and no traffic', OFF, sub({ error: 'app_disabled', used_bytes: 5, total_bytes: 5 }), diag());
  // a clean check of the time before the stop does not say that everything works
  is('ok', 'a clean check', OFF, sub(), diag());
  for (const stopped of ['disabled', 'app_disabled']) for (const expire_unix of [0, now - 5]) for (const s of [OFF, err('no_subscription')]) is('old', `${stopped}, after a clean check`, s, sub({ error: 'offline', stopped, expire_unix, servers: [] }), diag());
  for (const file of ['live.ts', 'live-settings.ts']) assert.match(readFileSync(new URL(`../src/${file}`, import.meta.url), 'utf8'), /whyStopped\(/, `${file}: says it by the same words`);
}
is('start', 'the system is not supported', err('unsupported_os'), sub(), diag());
is('expired', 'the check did not start for it', OFF, sub({ expire_unix: now - 5, servers: [] }), failed('no_subscription'));
is('offline', 'the check did not start with no internet', OFF, sub(), failed('offline'));
is('offline', 'nothing answers the check', OFF, sub(), diag(NO_NET));
is('silent', 'no server answers, and no address was asked', OFF, sub(), diag({ ...NO_NET, foreign: { total: 0, open: 0 } }));
is('clock', 'with a wrong clock nothing answers, but the time came from the internet', OFF, sub(), diag({ ...NO_NET, clock_off_s: 7200 }));
is('', 'not checked, and there is no subscription', OFF, null, failed('no_subscription')); is('', 'not checked yet', err('auth_rejected'), sub(), IDLE);
// connected, or no trouble at all
for (const id of order.filter((x) => x !== 'portal')) assert.ok(!isCause(see(ON(), sub(CAUSES[id].sub), diag(CAUSES[id].result), CAUSES[id].prefs).id), `${id}: a reason with VPN on`);
is('ok', 'on, all is well', ON(), sub(), diag()); is('ok', 'off, all is well', OFF, sub(), diag()); is('', 'findings and no trouble: the screen as it was', OFF, sub(), diag(FOUND), { clean: false });
is('nothing', 'trouble, and a clean check', err('no_answer'), sub(), diag()); is('', 'trouble, and findings', err('no_answer'), sub(), diag(FOUND), { clean: false });
is('silent', 'no server answers', err('no_server_answers'), sub(), diag({ servers: all('udp_no_answer') }));
is('', 'the bypass is no VPN: its error is not ours, nor does "everything works" fit it', err('tunnel_failed'), sub(), diag(), { bypass: true });
is('', 'the bypass runs, and the chosen server is silent: no button turns it into VPN', ON(''), sub(), diag({ servers: ONE }), { ...HAND, bypass: true, clean: false });
// no foreign site opens and no server answers: with any other sign of life there is internet
for (const more of [{ freeze: { verdict: 'blocked' } }, { route: { verdict: 'ok' } }, { nat: { verdict: 'open' } }]) is('silent', JSON.stringify(more), OFF, sub(), diag({ ...NO_NET, ...more }));
is('', 'there was no network, and now there is', OFF, sub(), { ...failed('offline'), other_network: true }); is('key', 'and the error of now is seen', err('auth_rejected'), sub(), { ...failed('offline', result()), other_network: true });
// by a clock that is ahead the subscription has ended
is('clock', 'the clock is a month ahead', err('cert_rejected'), sub({ expire_unix: now - 20 * DAY }), diag({ clock_off_s: 30 * DAY })); is('expired', 'it is ahead, and the subscription has ended too', err('auth_rejected'), sub({ expire_unix: now - 40 * DAY }), diag({ clock_off_s: 30 * DAY }));
is('old', 'the check is of the future: the clock was put back', OFF, sub(), diag({ at_unix: now + 2 * DAY, clock_off_s: 2 * DAY }));
// not blocked for certain: nothing is promised
for (const field of ['cannot_close', 'perhaps_closed']) assert.notEqual(see(st('blocked', 'kill_switch', { [field]: true }), sub(), diag()).id, 'ks', `${field}: "the internet is blocked"`);
// another VPN: only one whose tunnel is up; a driver is not its name
is('ok', 'a traffic filter is no VPN', OFF, sub(), diag({ neighbours: [{ kind: 'process', name: 'zapret' }, { kind: 'process', name: 'WinDivert' }] }));
is('nothing', 'a traffic filter is no VPN, in trouble', err('no_answer'), sub(), diag({ neighbours: [{ kind: 'process', name: 'zapret' }, { kind: 'process', name: 'WinDivert' }, { kind: 'adapter', name: 'Wintun', up: false }] }));
for (const name of ['Wintun', 'TAP-Windows', 'VPN adapter', 'Example']) assert.equal(see(err('tunnel_failed'), sub(), diag({ neighbours: [{ kind: 'adapter', name, up: true }] })).name, name === 'Example' ? name : '', name);
// the key: of the chosen server; with Auto, of all
is('key', 'the check: the chosen server refused', OFF, sub(), diag({ servers: [row('s1', 'auth_rejected'), ...UP.slice(1)] }), HAND);
is('ok', 'Auto: another server lets in', OFF, sub(), diag({ servers: [row('s1', 'auth_rejected'), ...UP.slice(1)] })); is('key', 'Auto: all refused', OFF, sub(), diag({ servers: all('auth_rejected') }));
// going over to another server: chosen by hand, the fastest one, on another node if there is one, never the allowlist channel
const to = (servers, list = SERVERS, prefs = {}) => { const c = see(err('no_server_answers', MINE), sub({ servers: list }), diag({ servers }), { ...HAND, node: (id) => list.find((x) => x.id === id).node, ...prefs }); return [c.id, c.from, c.to, !!c.sameNode]; };
assert.deepEqual(to(ONE), ['server', 's1', 's3', false]);
assert.deepEqual(to(ONE, SERVERS.map((x) => (x.id === 's3' ? { ...x, node: 'n-Frankfurt' } : x))), ['server', 's1', 's2', false], 'the fastest one is on the same node');
assert.deepEqual(to([ONE[0], UP[2]], [SERVERS[0], S('s3', 'Frankfurt')]), ['server', 's1', 's3', true], 'only another way to the same node');
assert.deepEqual(to(ONE, SERVERS.map((x) => (x.id === 's3' ? { ...x, purpose: 'whitelist' } : x)))[2], 's2', 'the allowlist channel');
assert.deepEqual(to(ONE, SERVERS, { tried: ['s3'] })[2], 's2', 'one that has just been tried');
assert.equal(to(all('no_answer'))[0], 'silent'); for (const reason of ['no_answer', 'udp_no_answer', 'not_found']) assert.equal(to([row('s1', reason), ...UP.slice(1)])[0], 'server', reason);
assert.equal(see(OFF, sub(), diag({ servers: ONE }), HAND).to, 's3', 'off, and the chosen server is silent');
is('ok', 'Auto: one is silent, no server is offered', OFF, sub(), diag({ servers: ONE })); assert.equal(see(err('no_server_answers'), sub(), diag({ servers: ONE })).to, undefined, 'Auto: a server is offered');
is('', 'the service does not answer: nobody knows that all is well', { state: 'off', server: '', gone: true }, sub(), diag());
is('ok', 'the chosen server is gone from the subscription: it is Auto', OFF, sub(), diag({ servers: ONE }), { server: 'gone' });
// an error before the check: a server's gives way to it, the last four stay; and an error of another server is not about this one
const before = { since_unix: at - 60 };
for (const error of ['auth_rejected', 'no_server_answers', 'offline']) is('nothing', `${error}, and a later check in which the servers answer`, err(error, before), sub(), diag());
for (const [error, id] of [['tunnel_failed', 'start'], ['verify_failed', 'noflow'], ['cert_rejected', 'cert'], ['no_ipv6', 'ipv6']]) is(id, `${error}: no check can disprove it`, err(error, before), sub(), diag());
for (const [error, id] of [['offline', 'offline'], ['auth_rejected', 'key']]) is(id, `${error} while it reconnects is of now, whatever since_unix says`, st('reconnecting', error, before), sub(), diag());
is('key', 'an error that the window saw come', err('auth_rejected', before), sub(), diag(), { failed: at + 5 });
for (const error of ['cert_rejected', 'tunnel_failed']) is('nothing', `${error}, and what hindered is gone since`, err(error, before), sub(), diag(), { gone: true });
is('ok', 'the error of a server of another subscription', err('auth_rejected', { server: 'u2s1' }), sub(), diag(), { others: ['u2s1'] });
is('ok', 'the error of the server chosen before', err('auth_rejected', { server: 's2' }), sub(), diag(), HAND);
is('nothing', 'the attempt of the server chosen before goes on', st('reconnecting', 'auth_rejected', { server: 's2' }), sub(), diag(), HAND);
// the sign-in: over when a later check gets through a network that was opened for it
const signed = (portal, found, d) => see(st('reconnecting', '', { portal: { found_unix: found } }), sub(), d, { portal }).id;
for (const card of ['cpa', 'cpb', 'cpd', 'cpe', 'cpf']) { assert.equal(signed(card, at + 5, diag()), 'portal', card); assert.equal(signed(card, at - 5, diag(NO_NET)), 'portal', card); }
assert.deepEqual(['cpa', 'cpb', 'cpc'].map((card) => signed(card, at - 5, diag())), ['portal', 'nothing', 'nothing']);
// it reconnects, and the servers answer in the check made since: no "check again" round and round
is('nothing', 'reconnecting for want of an answer, and they answer', st('reconnecting', 'no_server_answers', before), sub(), diag()); is('old', 'it began after the check', st('reconnecting', 'no_server_answers', { since_unix: at + 5 }), sub(), diag());
is('nothing', 'the error is of the future: the clock was put back', err('cert_rejected', { since_unix: now + DAY }), sub(), diag(), { gone: true });
is('key', 'every server refuses the key: that is an answer', OFF, sub(), diag({ ...NO_NET, servers: all('auth_rejected') }));
is('expired', 'it has ended, though the servers still answer', OFF, sub({ expire_unix: now - DAY }), diag());
// an old check: another day, network or subscription. It takes away only what came from it
const OLD = { 'a day ago': diag({ at_unix: now - DAY - 1 }), 'another network': { ...diag(), other_network: true }, 'another subscription': diag({ sub: 'u2' }) };
for (const [title, d] of Object.entries(OLD)) {
  is('old', title, OFF, sub(), d); is('old', title, err('no_answer'), sub(), d);
  for (const more of [{ clock_off_s: 7200 }, VPN, { servers: ONE }, { servers: all('no_answer') }, NO_NET]) is('old', `${title}: a reason out of it`, OFF, sub(), { ...d, result: { ...d.result, ...more } }, HAND);
  for (const id of ['expired', 'traffic', 'removed', 'portal', 'ks', 'offline', 'key', 'start', 'noflow', 'cert', 'ipv6']) { const c = see({ ...err('no_answer'), ...CAUSES[id].status }, sub(CAUSES[id].sub), d, CAUSES[id].prefs); assert.deepEqual([c.id, c.old, c.answers], [id, true, false], `${title}: ${id} is known without it`); }
}
is('ok', 'almost a day', OFF, sub(), diag({ at_unix: now - DAY + 60 }));

// ---- the card on the screen
const of = (v, path) => path.split('.').reduce((x, key) => x?.[key], v);
// what a person sees of a template: the parts whose condition holds, the holes filled; and its buttons, by their words
const seen = (html, v) => {
  for (let was; was !== html;) {
    was = html;
    html = html.replace(/<sc-if value="\{\{([^}]*)\}\}"[^>]*>((?:(?!<\/?sc-if)[\s\S])*)<\/sc-if>/g, (_, path, inside) => (of(v, path) ? inside : ''));
  }
  return html;
};
const fill = (html, v) => html.replace(/<[^>]*>/g, '').replace(/\{\{([^}]*)\}\}/g, (_, path) => of(v, path) ?? '').trim();
const buttons = (html, v) => [...seen(html, v).matchAll(/<button([^>]*)>([\s\S]*?)<\/button>/g)].map(([, a, inside]) => [fill(inside, v), of(v, a.match(/ onClick="\{\{([^}]*)\}\}"/)?.[1] ?? '')]);
const click = { detail: 1 }, CARD = readFileSync(new URL('../src/screens/index.ts', import.meta.url), 'utf8').match(/const WHAT = `([\s\S]*?)`/)[1];
const read = (lang, file) => readFileSync(new URL(`../src/screens/${lang}/${file}`, import.meta.url), 'utf8');
const drawing = async (lang, name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(lang, name + '.logic.js')
  .replace(/^import .*$/m, 'class DCLogic { state = {}; constructor(props = {}) { this.props = props; } setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }').replace('this.mxBoot();', '')))).default;
const says = (r) => { const v = r.renderVals(), html = seen(CARD, v), one = (cls) => { const m = html.match(new RegExp(`<(\\w+) class="[^"]*\\b${cls}\\b[\\s\\S]*?</\\1>`)); return m ? fill(m[0], v) : ''; }; return { on: v.W.on, t: v.W.t, s: v.W.s, b: one('wd-go'), note: one('wd-n'), tip: one('wd-tip'), more: one('wd-m'), v }; };
const press = async (r, how = click) => { const v = r.renderVals(); buttons(CARD, v).find(([text]) => text === v.W.b)[1](how); await settle(); };
const emit = async (name, payload) => { if (name === 'mg://diag') answer['diag.get'] = payload; if (name === 'mg://status') answer.status = payload; for (const f of events[name] ?? []) f?.({ event: name, id: 0, payload }); await settle(); };
let Screen;
// the screen as the window opens it, over what the service says; the last visit is over
const open = async ({ status = OFF, subs = sub(), d = diag(), pick = 'auto', ...more } = {}) => {
  kept.server = pick; kept.sub = 'u1'; calls = [];
  answer = { status, 'subs.list': { subs: [subs] }, 'diag.get': d, 'diag.run': { ...d, state: 'running', error: '' }, connect: status.state === 'reconnecting' ? status : { ...status, state: 'connecting', error: '', step: 'resolve' }, 'settings.get': { mode: 'vpn' }, 'log.get': { entries: [] }, 'subs.link': { url: 'https://vpn.example.com/x' }, ...more };
  const r = new Screen(); r.context = (name) => calls.push('to ' + name);
  r.componentDidMount(); await settle(); calls = [];
  return r;
};
const close = (r) => { r.componentWillUnmount(); drop(); onResult(result({ at_unix: 1 })); Object.assign(work, { tried: [], failed: 0, at: 0, gone: false, undone: null }); };
const refuse = (code) => () => { throw { code }; }, later = () => { let give; const wait = new Promise((yes) => { give = yes; }); return [() => wait, give]; };
const isOf = (r, want, title) => { const c = says(r); assert.deepEqual(Object.keys(want).map((k) => c[k]), Object.values(want), title); };
const silentOne = { status: err('no_server_answers', MINE), d: diag({ servers: ONE }), pick: 's1' }, GOING = st('connecting', '', { step: 'resolve', server: 's3' });

const T = (lang) => { document.documentElement.lang = lang; return words().wd; };
const STATES = { // everything the screen can say, for the words
  ...Object.fromEntries(order.map((id) => { const [status, subs, d, prefs] = mix(CAUSES[id]); return [id, { status: id === 'portal' ? st('reconnecting', '', { portal: { state: 'found', held: true, found_unix: at } }) : status, subs, d, pick: prefs.server }]; })),
  silent: { status: err('no_server_answers'), d: diag({ servers: all('no_answer') }) }, nothing: { status: err('no_answer') }, ok: {}, old: { d: { ...diag(), other_network: true } }, 'no name': { status: err('tunnel_failed'), d: diag({ neighbours: [{ kind: 'adapter', name: 'Wintun', up: true }] }) },
  'not run': { d: failed('offline') }, 'no date': { status: err('auth_rejected'), subs: sub({ error: 'inactive', notice: 'expired' }) }, 'a finding more': { status: err('tunnel_failed'), d: diag(FOUND) }, 'ahead': { status: err('cert_rejected'), d: diag({ clock_off_s: 3 * 3600 }) },
};
for (const lang of ['en', 'ru', 'tr', 'zh', 'fa']) {
  const W = T(lang), whole = (text, where) => { assert.ok(typeof text === 'string' && text.trim(), `${lang}, ${where}: an empty word`); assert.doesNotMatch(text, /\{\w+\}|undefined|NaN|null/, `${lang}, ${where}: "${text}"`); };
  for (const [key, text] of Object.entries(W)) for (const x of key === 'rows' ? Object.values(text).flat() : [text]) assert.ok(x.trim(), `${lang}: "${key}" has no words`);
  const marks = (x) => Object.fromEntries(Object.entries(x).filter(([key]) => key !== 'rows').map(([key, text]) => [key, (text.match(/\{\w\}/g) ?? []).sort().join('')]));
  assert.deepEqual(marks(W), marks(T('en')), `${lang}: a word has other holes than in English`); T(lang);
  Screen = liveDiag(await drawing(lang, 'Diag'));
  for (const [id, scene] of Object.entries(STATES)) {
    const r = await open(scene), c = says(r), where = `${lang}, ${id}`;
    assert.ok(c.on, `${where}: no card`); whole(c.t, `${where}: the title`); if (id !== 'ipv6') whole(c.s, `${where}: the line`); else assert.equal(c.s, '', `${where}: which server needs it, with Auto`);
    assert.equal(!c.b, id === 'ok', `${where}: its button`);
    for (const f of c.v.facts) { whole(f.k, `${where}: a fact`); whole(f.v, `${where}: ${f.k}`); }
    for (const x of c.v.hasRes ? [...c.v.srvRows, ...c.v.netRows] : []) { whole(x.name, `${where}: a row`); whole(x.vt, `${where}: ${x.name}`); }
    assert.deepEqual([c.v.isIdle, c.v.isRun, c.v.isDone], [false, false, false], `${where}: the screen's other card is there too`);
    if (scene === STATES.silent) whole(c.tip, 'the tip'); else assert.equal(c.tip, '', `${where}: the tip`);
    assert.equal(!!c.more, ['a finding more'].includes(id), `${where}: "Also found"`);
    close(r);
  }
}

// ---- after the press
{
  const W = T('en'); Screen = liveDiag(await drawing('en', 'Diag'));
  // the clock was set right, and then the server is refused in earnest: a check does not take that away. Nothing was pressed in this window yet
  { const r = await open({ status: err('cert_rejected', { since_unix: at - 60 }), d: diag({ clock_off_s: -2 * DAY }) }); await emit('mg://diag', diag({ at_unix: now })); isOf(r, { t: W.nothing }); await emit('mg://status', GOING); await emit('mg://status', err('cert_rejected', { since_unix: at + 31 })); isOf(r, { t: W.cert });
  await emit('mg://diag', diag({ at_unix: at + 60 })); isOf(r, { t: W.cert }, 'after one more check'); close(r); }
  // the screen reads the check again by itself, for no event tells of another network; not while it is hidden or left
  for (const stopped of ['disabled', 'app_disabled']) for (const status of [OFF, err('no_subscription')]) { // the whole screen, not only the card
    const r = await open({ status, subs: sub({ error: 'offline', stopped, servers: [] }) }), c = says(r);
    assert.deepEqual([c.on, c.v.isDone, c.t, c.s, c.v.R.title], [true, false, W.old.replace('{t}', c.t?.match(W.old.replace('{t}', '(.*)'))?.[1]), W.oldS, c.t], `${stopped}, ${status.state}: the screen says that everything works`); close(r);
  }
  { const r = await open({}); let read = 0; answer['diag.get'] = () => { read++; return { ...diag(), other_network: true }; }; mock.timers.tick(15_000); await settle(); assert.equal(read, 1); assert.equal(says(r).v.W.b, W.again); document.hidden = true; mock.timers.tick(15_000); await settle(); assert.equal(read, 1); document.hidden = false; close(r); mock.timers.tick(30_000); await settle(); assert.equal(read, 1); }
  // over to another server, and it answers. The second half of a double click is no press, nor is a press while it works
  let r = await open(silentOne);
  isOf(r, { t: 'Frankfurt doesn’t answer', b: 'Switch to Bucharest' });
  await press(r, { detail: 2 }); assert.deepEqual(calls, []);
  const { go } = r.renderVals().W; go(click); go(click); await settle();
  assert.deepEqual([calls, kept.server], [['connect s3'], 's3'], 'two presses'); isOf(r, { t: W.checking, b: W.cancel, more: '' });
  await emit('mg://status', GOING); isOf(r, { t: W.checking });
  await emit('mg://status', ON('s3')); isOf(r, { t: W.helped, s: 'Bucharest answers, VPN is on', b: W.done, note: '' });
  await press(r); assert.notEqual(says(r).t, W.helped, '"Done"'); close(r);
  // it is silent as well: the next one; then an error of another kind; then no reason at all
  r = await open(silentOne); await press(r); await emit('mg://status', GOING);
  await emit('mg://status', err('no_server_answers', { server: 's3', since_unix: now }));
  isOf(r, { note: 'That didn’t help: Bucharest doesn’t answer either', t: 'Bucharest doesn’t answer', b: 'Switch to Amsterdam' });
  assert.deepEqual(r.renderVals().srvRows.map((x) => x.vt === W.silentOne), [true, false, true, false], 'the row of the server that has just been silent'); assert.match(r.renderVals().facts[1].v, /2 .*4/);
  await press(r); assert.deepEqual(calls, ['connect s3', 'connect s2']); await emit('mg://status', { ...GOING, server: 's2' });
  await emit('mg://status', err('tunnel_failed', { server: 's2' })); isOf(r, { note: W.no, t: W.start, b: W.retry });
  assert.deepEqual(r.renderVals().srvRows.map((x) => x.vt === W.silentOne), [true, false, true, false], 'the reason is another one now, the server is silent still');
  await press(r); assert.equal(calls.at(-1), 'connect s2'); await emit('mg://status', { ...GOING, server: 's2' }); await emit('mg://status', err('no_answer', { server: 's2' }));
  isOf(r, { note: W.nomore, t: 'Germany · Frankfurt: No answer', b: W.again }, 'no reason: what the check has found'); close(r);
  // "Cancel": the choice and the network are as before; what comes later changes nothing. Esc is the same
  for (const how of ['button', 'Esc']) {
    r = await open(silentOne); await press(r); await emit('mg://status', GOING); calls = [];
    if (how === 'Esc') { for (const f of keys) f({ key: 'Escape' }); await settle(); } else await press(r);
    assert.deepEqual([calls, kept.server, work.job], [['disconnect'], 's1', null], how); await emit('mg://status', OFF); await emit('mg://status', ON('s3'));
    assert.notEqual(says(r).t, W.helped, `${how}: a late answer`); close(r);
  }
  // cancelled before the service has answered: the attempt is stopped once there is one, and its answer is not shown
  let [wait, give] = later(); r = await open({ ...silentOne, connect: wait }); await press(r); await press(r); assert.deepEqual(calls, ['connect s3']);
  isOf(r, { t: 'Frankfurt doesn’t answer', note: '' }); give(GOING); await settle(); assert.deepEqual([calls, kept.server, work.job], [['connect s3', 'disconnect'], 's1', null]); close(r);
  // the error of before, told once more while the answer is awaited, is not the end
  [wait, give] = later(); r = await open({ ...silentOne, connect: wait }); await press(r); await emit('mg://status', silentOne.status); isOf(r, { t: W.checking }); give(GOING); await settle(); isOf(r, { t: W.checking }); close(r);
  // an attempt that ran before the press is not ended by our "Cancel"; gone over to another server, it goes back to its own
  r = await open({ status: st('reconnecting', 'tunnel_failed') }); await press(r); await emit('mg://status', st('reconnecting', '', { step: 'resolve' })); calls = []; await press(r); assert.deepEqual(calls, []); close(r);
  r = await open({ ...silentOne, status: st('reconnecting', 'no_server_answers', MINE) }); await press(r); await emit('mg://status', { ...GOING, state: 'reconnecting' }); calls = []; await press(r); assert.deepEqual([calls, kept.server], [['connect s1'], 's1']); close(r);
  // in "reconnecting" the error of before is not the end of ours; an error with no step after it is
  r = await open({ status: st('reconnecting', 'tunnel_failed'), connect: st('reconnecting', 'tunnel_failed') }); await press(r); isOf(r, { t: W.checking });
  await emit('mg://status', st('reconnecting', '', { step: 'resolve' })); isOf(r, { t: W.checking }); await emit('mg://status', st('reconnecting', 'tunnel_failed')); isOf(r, { note: W.no, t: W.start }); close(r);
  // the kill switch; the key: the subscription first, and with no answer from it nothing is connected
  r = await open({ status: st('blocked', 'kill_switch') }); await press(r); assert.deepEqual(calls, ['connect auto']); close(r);
  r = await open({ status: err('auth_rejected') }); await press(r); assert.deepEqual(calls, ['subs.refresh', 'connect auto']); close(r);
  for (const code of ['server_error', 'fetch_failed']) { r = await open({ status: err('auth_rejected'), 'subs.refresh': refuse(code) }); await press(r); assert.deepEqual(calls, ['subs.refresh'], code); isOf(r, { t: W.fail, b: W.retry }); if (code === 'server_error') close(r); }
  await press(r); assert.deepEqual(calls, ['subs.refresh', 'subs.refresh'], '"Try again"'); close(r);
  r = await open({ status: err('auth_rejected'), 'subs.refresh': refuse('device_removed') }); await press(r); assert.deepEqual(calls, ['subs.refresh', 'connect auto'], 'a refusal is an answer'); close(r);
  // the check: helped, not helped, cancelled (the result of before is back), not made. VPN is not switched on by it
  const quiet = { status: OFF, d: diag({ servers: all('no_answer') }) }, NEW = { at_unix: now };
  r = await open(quiet); isOf(r, { t: W.silent, tip: W.tip }); await press(r); assert.deepEqual(calls, ['diag.run']); isOf(r, { t: W.checking, tip: '' });
  await emit('mg://diag', diag(NEW)); isOf(r, { t: W.helped, b: W.done }); assert.match(says(r).s, /4 .*4/); assert.deepEqual(calls, ['diag.run']); close(r);
  r = await open(quiet); await press(r); await emit('mg://diag', diag({ ...NEW, servers: all('no_answer') })); isOf(r, { t: W.silent, note: W.nomore, tip: W.tip }); close(r);
  r = await open(quiet); await press(r); await emit('mg://diag', failed('offline', quiet.d.result)); isOf(r, { t: W.offline, note: W.no }); close(r);
  r = await open({ d: failed('offline') }); await press(r); calls = []; await press(r); assert.deepEqual(calls, ['diag.cancel']); await emit('mg://diag', failed('cancelled')); isOf(r, { t: W.offline, note: '' }); close(r);
  r = await open(quiet); await press(r); await press(r); await emit('mg://diag', diag(NEW)); assert.notEqual(says(r).t, W.helped, 'a cancelled check is told to have helped'); close(r);
  r = await open({ ...quiet, 'diag.run': refuse('service_error') }); await press(r); isOf(r, { t: W.fail, b: W.retry }); close(r);
  // what a person does outside the window: the page of the subscription, the sign-in, the clock. Then it is looked into, no earlier
  const ended = { status: err('auth_rejected'), subs: sub({ expire_unix: now - 3 * DAY }) };
  r = await open(ended); isOf(r, { t: 'The subscription ended 3\u00a0days ago' }); await press(r); assert.deepEqual(calls, ['subs.link', 'open_url']); isOf(r, { t: W.renewed, b: W.renewedB });
  await press(r); assert.deepEqual(calls.slice(2), ['subs.refresh']); isOf(r, { note: W.no, b: W.page });
  // the panel has the renewal: the list comes by the event, before or after the answer
  await press(r); answer['subs.list'] = { subs: [sub()] }; await press(r); await emit('mg://subs', { subs: [sub()] }); isOf(r, { t: W.helped, s: W.subOk }); close(r);
  r = await open({ ...ended, 'subs.refresh': refuse('offline') }); await press(r); await press(r); isOf(r, { t: W.fail, b: W.retry }, 'no answer about the subscription'); close(r);
  r = await open({ ...ended, subs: sub({ expire_unix: now - 9, kind: 'text' }) }); isOf(r, { b: '' }, 'pasted servers have no page'); close(r);
  const PORTAL = st('reconnecting', '', { portal: { state: 'found', held: true, found_unix: at } });
  r = await open({ status: PORTAL, d: diag(NO_NET), 'portal.open': st('sign_in', '', { portal: { state: 'open', held: true, found_unix: at, until_unix: now + 300 } }) }); await press(r); assert.deepEqual(calls, ['portal.open', 'open_sign_in']); isOf(r, { t: W.signed, b: W.check });
  await press(r); assert.equal(calls.at(-1), 'diag.run'); await emit('mg://diag', diag(NEW)); isOf(r, { t: W.helped }); close(r);
  r = await open({ status: PORTAL, d: diag(NO_NET), 'portal.open': refuse('no_portal') }); await press(r); assert.deepEqual(calls, ['portal.open'], 'the network stays closed, and the page was opened'); isOf(r, { t: W.portal }); close(r);
  r = await open({ status: err('cert_rejected'), d: diag({ clock_off_s: -2 * DAY }) }); isOf(r, { t: 'The PC clock is 2\u00a0days behind' }); await press(r); assert.deepEqual(calls, ['open_time_settings']); isOf(r, { t: W.fixed, b: W.check }); close(r);
  // the facts and the rows beside a reason: what the silence of every server hides is not told, and the reason has its own row
  const rows = (r) => { const v = r.renderVals(); return [v.facts.map((f) => f.v), v.netRows.map((x) => x.name), v.srvRows[0].vt]; };
  const beside = async (scene, change) => { const r = await open(scene), got = rows(r); close(r); change(got); };
  let usual; await beside({}, ([facts, net]) => { assert.equal(facts.length, 4); usual = net; });
  await beside(quiet, ([facts, net, one]) => { assert.equal(facts[2], W.cant); assert.deepEqual(net, usual.filter((_, i) => i !== 1), 'the fast protocols are told to work'); assert.equal(one, W.silentOne); });
  for (const id of ['portal', 'ks', 'offline', 'clock', 'other']) await beside({ ...STATES[id], d: id === 'portal' || id === 'offline' ? diag(NO_NET) : STATES[id].d }, ([facts, net]) => {
    assert.equal(net.filter((x) => x === (W.rows[id]?.[0] ?? (id === 'clock' ? W.pc : words().neighbours[0]))).length, 1, `${id}: its row`);
    assert.equal(facts[0].includes(W.noNet), id === 'offline', id); assert.equal(facts[0].includes(W.waits), id === 'portal', id);
  });
  for (const [id, text] of [['cert', W.badCert], ['ipv6', W.silentOne]]) await beside({ status: { ...STATES[id].status, ...MINE }, pick: 's1', d: diag({ servers: id === 'ipv6' ? ONE : UP }) }, ([, , one]) => assert.equal(one, text, id));
  // the session's own error, newer than the check: its server is silent; the one VPN is on now is not
  await beside({ status: err('no_server_answers', MINE), pick: 's1' }, ([, , one]) => assert.equal(one, W.silentOne));
  work.tried = ['s1']; work.at = at; await beside({ status: ON('s1') }, ([, , one]) => assert.notEqual(one, W.silentOne));
  // "Cancel" must not open a network that is held closed, may be, or is open for a sign-in only: nothing is disconnected
  for (const status of [st('blocked', 'auth_rejected'), st('blocked', 'tunnel_failed'), st('connecting', 'tunnel_failed'), err('tunnel_failed', { cannot_close: true }), err('tunnel_failed', { perhaps_closed: true })]) {
    r = await open({ status }); const v = r.renderVals(); v.W.b ? await press(r) : void (await (await import('../src/live-what.ts')).start({ how: 'connect', from: '', card: { id: '' }, at }, status, diag())); await settle(); calls = [];
    cancel(); await settle(); assert.deepEqual(calls, [], `${status.state}, ${status.error}: "Cancel" has opened the network`); close(r);
  }
  r = await open({ ...silentOne, status: st('sign_in', '', MINE) }); await press(r); calls = []; cancel(); await settle(); assert.deepEqual([calls, kept.server], [['connect s1'], 's1'], 'open for a sign-in'); close(r);
  r = await open({ ...silentOne, status: st('paused', '', MINE) }); await press(r); calls = []; cancel(); await settle(); assert.deepEqual([calls, kept.server], [['connect s1'], 's1'], 'in a pause: the VPN was to come back'); close(r);
  // cancelled, and pressed again before the first answer: the late one does not end the second
  { const [w1, g1] = later(); r = await open({ ...silentOne, connect: w1 }); await press(r); await press(r); answer.connect = GOING; await press(r); calls = []; g1(GOING); await settle(); assert.deepEqual(calls, []); isOf(r, { t: W.checking }); close(r); }
  // the same, and the second is on by then. Cancelled, and a check of the network instead, which runs, is cancelled too or is over: VPN is stopped
  { const [w1, g1] = later(); r = await open({ ...silentOne, connect: w1 }); await press(r); await press(r); answer.connect = GOING; await press(r); await emit('mg://status', ON('s3')); isOf(r, { t: W.helped }); calls = []; g1(GOING); await settle(); assert.deepEqual(calls, [], 'a late answer has switched off the VPN that is on'); close(r); }
  for (const then of ['runs', 'cancelled', 'over']) {
    const [w1, g1] = later(), { start } = await import('../src/live-what.ts');
    r = await open({ ...silentOne, connect: w1 }); await press(r); await press(r);
    void start({ how: 'check', from: 'server', card: r.card }, answer.status, answer['diag.get']); await settle();
    if (then === 'cancelled') cancel(); else if (then === 'over') await emit('mg://diag', diag(NEW));
    assert.equal(work.job?.phase, { runs: 'checking', over: 'done' }[then], then); calls = []; g1(GOING); await settle();
    assert.deepEqual([calls, kept.server, work.job?.phase], [['disconnect'], 's1', { runs: 'checking', over: 'done' }[then]], `a check ${then}: the connect that was given up goes on`); close(r);
  }
  // cancelled, and VPN is switched on elsewhere before the late answer: on Home, in the tray (another window, the same storage), or the bypass
  for (const where of ['Home', 'tray', 'bypass']) {
    const [w1, g1] = later(); r = await open({ ...silentOne, connect: w1 }); await press(r); await press(r); answer.connect = GOING;
    if (where === 'Home') await connectVPN({ server: 'auto', sub: 'u1' }); else if (where === 'tray') kept.asks = String(+kept.asks + 1); else noteAsk();
    calls = []; g1(GOING); await settle(); assert.deepEqual(calls, [], `${where}: a late answer has switched it off`); close(r);
  }
  // the same after the answer: "Cancel" in a window that has not heard of it
  r = await open(silentOne); await press(r); kept.asks = String(+kept.asks + 1); calls = []; await press(r); assert.deepEqual(calls, [], 'what the tray has asked for is stopped'); close(r);
  // two are cancelled, and the first is answered last
  { const [w1, g1] = later(); r = await open({ ...silentOne, connect: w1 }); await press(r); await press(r); answer.connect = GOING; await press(r); await press(r); calls = []; g1(GOING); await settle(); assert.deepEqual(calls, ['disconnect'], 'the first goes on'); close(r); }
  // cancelled before the connect is sent: it never is, and the bypass stays
  for (const slow of ['subs.list', 'settings.get']) { r = await open(silentOne); const [w1, g1] = later(), had = answer[slow]; answer[slow] = w1; await press(r); await press(r); calls = []; g1(slow === 'settings.get' ? { mode: 'bypass' } : had); await settle(); assert.deepEqual(calls, [], `${slow}: sent after "Cancel"`); assert.equal(kept.server, 's1'); close(r); }
  { r = await open(silentOne); const [w1, g1] = later(); answer['settings.get'] = { mode: 'bypass' }; answer['settings.set'] = w1; await press(r); await press(r); calls = []; g1({}); await settle(); assert.deepEqual([calls, kept.server], [[], 's1'], 'cancelled while the mode is put back'); close(r); }
  // an attempt to s1 was running before the press. "Cancel" goes back to it, but only while nobody has asked for anything else: the service takes
  // one call after another, and the way back has two before its connect
  for (const [then, want, choice] of [['nothing', ['connect s1'], 's1'], ['again', ['connect s3'], 's3'], ['Home', ['connect s2'], 's2'], ['off', ['disconnect'], 's1']]) {
    await emit('mg://status', OFF); // whatever ran in the cases above is over
    const [w1, g1] = later(), [w2, g2] = later(); r = await open({ ...silentOne, status: st('reconnecting', 'no_server_answers', MINE), connect: w1 }); await press(r); await press(r); assert.equal(kept.server, 's1');
    const list = answer['subs.list']; calls = []; answer.connect = st('reconnecting', '', MINE); answer['subs.list'] = w2;
    if (then === 'again') void press(r); else if (then === 'Home') { kept.server = 's2'; void connectVPN({ server: 's2', sub: 'u1' }); } else if (then === 'off') void disconnectVPN();
    await settle(); g1(GOING); await settle(); g2(list); await settle(); assert.deepEqual([calls, kept.server], [want, choice], `cancelled, then ${then}`); close(r);
  }
  // two attempts, both cancelled before an answer. The first is answered, the second never, or it is refused: the first is stopped all the same
  for (const second of ['nothing', 'refused']) {
    const [w1, g1] = later(), [w2, g2] = later(); r = await open({ ...silentOne, connect: w1 }); await press(r); await press(r); answer.connect = () => w2().then(refuse('tunnel_failed')); await press(r); await press(r);
    calls = []; g1(GOING); await settle(); assert.deepEqual(calls, ['disconnect'], `the first of two, the second: ${second}`); if (second === 'refused') { g2(); await settle(); assert.deepEqual(calls, ['disconnect']); } close(r);
  }
  // the second is not cancelled and has come up; a check after it is: the late answer to the first stops nothing
  { const [w1, g1] = later(); r = await open({ ...silentOne, connect: w1 }); await press(r); await press(r); answer.connect = GOING; answer.status = GOING; await press(r); await emit('mg://status', st('connected', '', { server: 's3' }));
    assert.notEqual(work.job?.phase, 'checking'); answer['diag.run'] = later()[0]; void (await import('../src/live-what.ts')).start({ how: 'check', from: '', card: { id: '' }, at }, silentOne.status, silentOne.d); await settle(); cancel(); await settle();
    calls = []; g1(GOING); await settle(); assert.deepEqual(calls, [], 'a wanted connection is stopped'); close(r); await emit('mg://status', OFF); }
  // over to another server after a refresh, and meanwhile the person has gone over to a third: the choice is theirs
  { const [w1, g1] = later(); r = await open({ ...silentOne, 'subs.refresh': w1 }); calls = []; void (await import('../src/live-what.ts')).start({ how: 'connect', from: 'server', card: { id: 'server' }, to: 's3', refresh: true, at }, silentOne.status, silentOne.d); await settle(); assert.deepEqual(calls, ['subs.refresh']);
    kept.server = 's2'; await connectVPN({ server: 's2', sub: 'u1' }); g1({}); await settle(); assert.deepEqual([calls, kept.server], [['subs.refresh', 'connect s2'], 's2'], 'the choice made meanwhile'); kept.server = 's1'; close(r); }
  // the panel is slow to answer "Refresh", and the person opens the network, switches VPN off, or on, on Home: that stands
  for (const [how, want] of [['unblock', ['disconnect']], ['off', ['disconnect']], ['on', ['connect s2']]]) {
    const [w1, g1] = later(); r = await open({ status: st('blocked', 'auth_rejected') }); answer['subs.refresh'] = w1; await press(r); assert.deepEqual(calls, ['subs.refresh']); calls = [];
    if (how === 'unblock') await unblock({ state: 'blocked', error: 'auth_rejected' }); else if (how === 'off') await disconnectVPN(); else await connectVPN({ server: 's2', sub: 'u1' });
    g1({}); await settle(); assert.deepEqual([calls, work.job], [want, null], `${how}, while the subscription is asked for`); close(r);
  }
  // the tray has gone over to another server, or to the same: "Cancel" here leaves its choice
  for (const to of ['s2', 's3']) { r = await open(silentOne); await press(r); kept.server = to; kept.asks = String(+kept.asks + 1); calls = []; await press(r); assert.deepEqual([calls, kept.server], [[], to], `the choice of the tray, ${to}`); close(r); }
  // it has only chosen there, and VPN is as it was
  r = await open(silentOne); await press(r); kept.server = 's2'; calls = []; await press(r); assert.deepEqual([calls, kept.server], [['disconnect'], 's2'], 'a choice made meanwhile'); close(r);
  // Home has switched VPN on and off since the last press here, and this one is cancelled before it is sent
  { r = await open(silentOne); noteAsk(); noteAsk(); answer['subs.list'] = later()[0]; await press(r); assert.equal(kept.server, 's3'); await press(r); assert.equal(kept.server, 's1', 'the choice of before'); close(r); }
  // nothing can be kept: "Cancel" still stops our own
  { const { setItem } = local, had = kept.asks; delete kept.asks; r = await open(silentOne); local.setItem = (key, value) => { if (key === 'asks') throw new Error('full'); setItem(key, value); }; calls = []; await press(r); await press(r); assert.deepEqual(calls, ['connect s3', 'disconnect'], 'no storage'); local.setItem = setItem; kept.asks = had; close(r); }
  // every other way to switch VPN on or off is counted
  assert.match(readFileSync(new URL('../src/live.ts', import.meta.url), 'utf8'), /method === 'disconnect' \? disconnectVPN<Status>\(\) : rpc\(method, params\)/, 'Home, switched off past the count');
  for (const file of ['live.ts', 'live-tray.ts', 'live-settings.ts', 'live-bypass.ts', 'unblock.ts', 'live-portal.ts', 'live-routes.ts', 'live-diag.ts']) assert.doesNotMatch(readFileSync(new URL('../src/' + file, import.meta.url), 'utf8').replace(/^  noteAsk\(\);\n  return rpc\('connect', params\);$|^.*'exit'.*$/gm, ''), /rpc(<\w+>)?\('(dis)?connect'/, `${file}: switched past the count`);
  assert.match(readFileSync(new URL('../src/start-bypass.ts', import.meta.url), 'utf8'), /noteAsk\(\);[^\n]*\n  const n = going = asks\(\);/, 'the bypass is asked for too');
  // what the attempt before the press says of its own server is not about ours
  r = await open({ ...silentOne, status: st('reconnecting', 'no_server_answers', MINE), connect: later()[0] }); await press(r);
  await emit('mg://status', st('reconnecting', '', { ...MINE, step: 'resolve' })); await emit('mg://status', st('reconnecting', 'no_server_answers', MINE)); isOf(r, { t: W.checking }); assert.deepEqual(work.tried, []); close(r);
  // no answer, "Try again", "Cancel": the choice is the one before the first press
  r = await open(silentOne); await press(r); await emit('mg://service', { up: false }); isOf(r, { t: W.fail }); await press(r); assert.equal(kept.server, 's3'); await press(r); assert.equal(kept.server, 's1'); close(r);
  // the clock is right again: VPN is tried, for nobody has since; and only then it is told whether it helped. Not when the person had not asked for VPN
  const LATE = { status: err('cert_rejected', { since_unix: at - 60 }), d: diag({ clock_off_s: -2 * DAY }) }, HINDER = { status: err('tunnel_failed', { since_unix: at - 60 }), d: diag(VPN) };
  for (const [scene, presses] of [[LATE, 2], [HINDER, 1]]) {
    r = await open(scene); for (let i = 0; i < presses; i++) await press(r); assert.equal(calls.at(-1), 'diag.run'); await emit('mg://diag', { ...diag(NEW), state: 'running' }); await emit('mg://diag', diag(NEW));
    assert.equal(calls.at(-1), 'connect auto'); isOf(r, { t: W.checking }); await emit('mg://status', { ...GOING, server: 'auto' }); await emit('mg://status', ON()); isOf(r, { t: W.helped, s: 'Amsterdam answers, VPN is on' }); close(r);
    r = await open(scene); for (let i = 0; i < presses; i++) await press(r); await emit('mg://diag', diag({ ...scene.d.result, ...NEW })); assert.equal(calls.at(-1), 'diag.run', 'it is as it was'); isOf(r, { note: W.no }); close(r);
    r = await open(scene); for (let i = 0; i < presses; i++) await press(r); await emit('mg://status', err('tunnel_failed', { route: 'bypass', since_unix: now })); await emit('mg://diag', diag(NEW)); assert.equal(calls.at(-1), 'diag.run', 'the bypass was asked for since, and it failed: VPN is switched on'); close(r);
    r = await open({ status: OFF, d: diag({ ...scene.d.result, servers: all('no_answer') }) }); for (let i = 0; i < presses; i++) await press(r); assert.equal(calls.at(-1), 'diag.run'); await emit('mg://diag', diag(NEW)); assert.equal(calls.at(-1), 'diag.run', 'VPN was off, and it was switched on'); isOf(r, { t: W.helped }); close(r);
  }
  // no server had answered, and now they do, but VPN has not come on by the button: nothing above "Everything works" says that it did not help
  r = await open(silentOne); await press(r); await emit('mg://status', GOING); await emit('mg://status', err('no_server_answers', { server: 's3', since_unix: now })); isOf(r, { note: 'That didn’t help: Bucharest doesn’t answer either' }); kept.server = 'auto'; answer['diag.get'] = diag(); r.applyDiag(diag()); work.tried = []; await emit('mg://status', st('connecting', '', { step: 'resolve' })); if (says(r).t === W.ok) isOf(r, { note: '' }); else assert.fail(says(r).t); close(r);
  // the subscription: only what the panel says of it. Not another card, not VPN switched off
  r = await open(ended); await press(r); await press(r); isOf(r, { note: W.no }); await emit('mg://status', st('connecting', '', { step: 'resolve' })); assert.notEqual(says(r).t, W.helped); await emit('mg://status', OFF); assert.notEqual(says(r).t, W.helped);
  close(r); r = await open(ended); await press(r); await press(r); const used = sub({ used_bytes: 5, total_bytes: 5 }); answer['subs.list'] = { subs: [used] }; await emit('mg://subs', { subs: [used] }); isOf(r, { t: W.traffic }, 'renewed, and used up'); close(r);
  // it did not help, and VPN was switched on some other way: not the button's doing
  r = await open(silentOne); await press(r); await emit('mg://status', GOING); await emit('mg://status', err('no_server_answers', { server: 's3', since_unix: now })); isOf(r, { note: 'That didn’t help: Bucharest doesn’t answer either' }); await emit('mg://status', ON('s4')); isOf(r, { note: '' }); assert.equal(work.job, null); assert.notEqual(says(r).t, W.helped); close(r);
  r = await open(quiet); await press(r); await emit('mg://diag', diag({ ...NEW, servers: all('no_answer') })); isOf(r, { note: W.nomore }); await emit('mg://status', ON('s4')); assert.notEqual(says(r).t, W.helped, 'the same after a check'); close(r);
  // a server that has answered since is silent no more
  r = await open(silentOne); await press(r); await emit('mg://status', GOING); await emit('mg://status', err('no_server_answers', { server: 's3', since_unix: now })); assert.deepEqual(work.tried, ['s3']); await emit('mg://status', ON('s3')); assert.deepEqual(work.tried, []); close(r);
  // the same findings, and VPN in the same trouble: nothing has helped
  r = await open({ status: err('no_answer'), d: diag(FOUND) }); await (await import('../src/live-what.ts')).start({ how: 'check', from: '', card: { id: '' }, at }, err('no_answer'), diag(FOUND)); await emit('mg://diag', diag({ ...NEW, ...FOUND })); assert.notEqual(says(r).t, W.helped); close(r);
  // a new check, made by its own button: the server that was silent is asked anew, and the error of the clock that was wrong is not told
  r = await open(silentOne); await press(r); await emit('mg://status', GOING); await emit('mg://status', err('no_server_answers', { server: 's3', since_unix: at - 9 })); await emit('mg://diag', diag({ ...NEW, servers: ONE })); assert.deepEqual(work.tried, []); close(r);
  r = await open(LATE); await emit('mg://diag', diag(NEW)); isOf(r, { t: W.nothing }); close(r);
  r = await open({ status: err('tunnel_failed'), 'settings.get': { mode: 'bypass' } }); assert.notEqual(says(r).t, W.start, 'the error of the bypass'); close(r);
  // the bypass is on: the screen as it was, and no button that turns it into VPN
  r = await open({ ...silentOne, status: ON(''), 'settings.get': { mode: 'bypass' } }); assert.equal(says(r).on, false, 'a card in the bypass'); close(r);
  // an error that comes while the screen is open is newer than the check, though the attempt began before it
  r = await open({ status: st('connecting', '', { since_unix: at - 60 }) }); await emit('mg://status', err('auth_rejected', { since_unix: at - 60 })); isOf(r, { t: W.key }); close(r);
  // the time limits, and the end of what is left on the screen
  r = await open(quiet); await press(r); mock.timers.tick(179_000); await settle(); isOf(r, { t: W.checking }); mock.timers.tick(2_000); await settle(); isOf(r, { t: W.fail }); mock.timers.tick(31 * 60_000); assert.notEqual(says(r).t, W.fail); mock.timers.reset(); mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'], now: now * 1000 }); close(r);
  // switched off elsewhere while it works: nothing is told
  r = await open(silentOne); await press(r); await emit('mg://status', GOING); await emit('mg://status', OFF); assert.equal(work.job, null); isOf(r, { note: '' }); close(r);
  // Esc closes the window over the screen first
  r = await open(silentOne); await press(r); document.querySelector = (q) => (q === '.sheet' ? {} : null); for (const f of keys) f({ key: 'Escape' }); assert.equal(work.job?.phase, 'checking'); document.querySelector = () => null; close(r);
  // the network has changed: with the status, and after a check during which it did; an answer older than an event is dropped
  r = await open({}); answer['diag.get'] = { ...diag(), other_network: true }; for (const f of events['mg://status']) f?.({ payload: OFF }); await settle(); isOf(r, { t: 'Checked 2\u00a0minutes ago' }); close(r);
  r = await open({}); answer['diag.get'] = { ...diag(NEW), other_network: true }; for (const f of events['mg://diag']) f?.({ payload: diag(NEW) }); await settle(); assert.equal(says(r).v.W.b, W.again, 'the check has ended in another network'); close(r);
  { r = await open({}); const [w1, g1] = later(); answer['diag.get'] = w1; r.look(); await settle(); for (const f of events['mg://diag']) f?.({ payload: { ...diag(NEW), state: 'running' } }); g1(failed('offline')); await settle(); assert.equal(r.diag.state, 'running'); close(r); }
  // over to another server while it reconnects: the status goes on naming the one of before, so only the order tells whose it is
  const AGAIN = (more) => st('reconnecting', '', { ...MINE, ...more });
  { const [w1, g1] = later(); r = await open({ ...silentOne, status: AGAIN({ error: 'no_server_answers' }), connect: w1 }); await press(r);
    await emit('mg://status', AGAIN({ step: 'resolve' })); await emit('mg://status', AGAIN({ error: 'no_server_answers' })); isOf(r, { t: W.checking }, 'the attempt before the press has failed'); assert.deepEqual(work.tried, []);
    g1(AGAIN({ error: 'no_server_answers' })); await settle(); isOf(r, { t: W.checking }, 'the answer has the error of before');
    await emit('mg://status', AGAIN({ step: 'resolve' })); await emit('mg://status', AGAIN({ error: 'no_server_answers' })); assert.deepEqual(work.tried, ['s3']); isOf(r, { b: 'Switch to Amsterdam', note: 'That didn’t help: Bucharest doesn’t answer either' }); close(r); }
  // it has connected, or failed, before the answer came
  for (const [end, want] of [[ON('s3'), { t: W.helped }], [err('auth_rejected', { server: 's3', since_unix: now }), { t: W.key }]]) { const [w1, g1] = later(); r = await open({ ...silentOne, connect: w1 }); await press(r); await emit('mg://status', end); isOf(r, { t: W.checking }); answer.status = end; const was = answer.status; g1({ ...GOING }); await Promise.resolve(); answer.status = was; Object.defineProperty(answer, 'status', { value: was, writable: false, configurable: true }); await settle(); isOf(r, want); answer = {}; close(r); }
  // the network is held closed: after the clock or the other VPN VPN is tried too, and a check alone is no help there
  for (const [scene, presses] of [[LATE, 2], [HINDER, 1]]) for (const state of ['blocked', 'reconnecting']) {
    const status = { ...scene.status, state }; r = await open({ ...scene, status }); for (let i = 0; i < presses; i++) await press(r); await emit('mg://diag', diag(NEW)); assert.equal(calls.at(-1), 'connect auto', `${state}, ${status.error}`); isOf(r, { t: W.checking }); close(r);
  }
  r = await open({ status: st('blocked', 'kill_switch', { cannot_close: true }), d: diag(VPN) }); await press(r); await emit('mg://diag', diag(NEW)); assert.equal(calls.at(-1), 'diag.run', 'VPN was off, and it was switched on'); assert.notEqual(says(r).t, W.helped, 'the internet is closed'); close(r);
  for (const d of [diag(NO_NET), diag()]) { r = await open({ status: st('blocked', 'offline', before), d }); await press(r); if (d.result.foreign.open === 0) await emit('mg://diag', diag(NEW)); assert.equal(calls.at(-1), 'connect auto', 'there is internet again, and it is held closed'); isOf(r, { t: W.checking }); close(r); }
  // still no internet, or no check at all: VPN is not tried, and that it did not help is said
  r = await open({ status: st('blocked', 'offline'), d: diag(NO_NET) }); await press(r); await emit('mg://diag', diag({ ...NO_NET, ...NEW })); assert.equal(calls.at(-1), 'diag.run'); assert.ok(says(r).note, 'nothing is said of the press'); close(r);
  r = await open({ status: st('blocked', 'offline'), d: diag(NO_NET), 'diag.run': () => { throw { code: 'internal' }; } }); await press(r); isOf(r, { t: W.fail }); close(r);
  // the time limit, and the attempt still runs: nor is that
  r = await open({ status: err('tunnel_failed'), connect: () => GOING }); await press(r); r.status({ ...GOING }); mock.timers.tick(151_000); await settle(); isOf(r, { t: W.fail }); close(r);
  // what hindered is gone, and one more check says the same
  r = await open({ status: err('cert_rejected', { since_unix: at - 60 }), d: diag({ clock_off_s: -2 * DAY }) }); for (const t of [now, now + 9]) { await emit('mg://diag', diag({ at_unix: t })); isOf(r, { t: W.nothing }); } close(r);
  // the service falls while VPN is started: that is not "Everything works"
  r = await open({ status: err('tunnel_failed'), connect: () => { throw { code: 'service_down' }; } }); await press(r); r.status({ state: 'off', server: '', gone: true }); isOf(r, { t: W.fail }); close(r);
  // our own attempt of before is not somebody else's: "Cancel" stops it
  r = await open(silentOne); await press(r); await press(r); calls = []; r.status({ ...GOING }); await press(r); await press(r); assert.deepEqual(calls, ['connect s3', 'disconnect'], 'pressed, cancelled, and both again'); close(r);
  r = await open({ ...silentOne, connect: () => GOING }); await press(r); mock.timers.tick(151_000); await settle(); isOf(r, { t: W.fail }); r.status({ ...GOING }); calls = []; await press(r); await press(r); assert.deepEqual(calls, ['connect s3', 'disconnect'], 'the time limit, and again'); close(r);
  mock.timers.reset(); mock.timers.enable({ apis: ['setTimeout', 'setInterval', 'Date'], now: now * 1000 });
  await emit('mg://status', OFF); r = await open({ ...silentOne, status: GOING }); r.status({ ...GOING }); await (await import('../src/live-what.ts')).start({ how: 'connect', from: 'server', card: { id: 'server' }, to: 's3', at }, GOING, diag()); await settle(); calls = []; cancel(); await settle(); assert.ok(!calls.includes('disconnect'), 'an attempt begun elsewhere'); close(r); await emit('mg://status', OFF);
  // the mode is changed while the screen is open
  r = await open({ ...silentOne, status: err('tunnel_failed') }); assert.equal(says(r).on, true); answer['settings.get'] = { mode: 'bypass' }; await emit('mg://settings', {}); assert.equal(says(r).on, false); close(r);
  // there was no network, and now there is: the check is offered as if it had not been tried
  r = await open({ d: { ...failed('offline'), other_network: true } }); { const v = says(r).v; assert.ok(!v.W.on); assert.notEqual(v.emT, words().diagFail.offline[0]); } close(r);
  // the focus goes with the button that was pressed by the keyboard, and stays where the person has put it since
  { r = await open(silentOne); const asked = [], button = { focus: () => asked.push('card') }; document.querySelector = (q) => (q.startsWith('.wd') ? button : null); r.held = true; document.activeElement = document.body; r.keepFocus(); assert.deepEqual(asked, ['card']); document.activeElement = { closest: () => null }; r.keepFocus(); document.activeElement = document.body; r.keepFocus(); assert.deepEqual(asked, ['card']); document.querySelector = () => null; document.activeElement = null; close(r); }
  // to other screens
  for (const [scene, want] of [[STATES.cert, 'to Main'], [STATES.removed, 'to Main'], [STATES.nothing, 'to Routes']]) { r = await open(scene); await press(r); assert.deepEqual(calls, [want]); close(r); }
  assert.equal(session['mg.add'], '1', '"Add a subscription" does not open its form');
  // away and back: it goes on, and its end is seen; and it does not go on for ever
  r = await open(silentOne); await press(r); r.componentWillUnmount(); await emit('mg://status', GOING);
  const again = async (status) => { Object.assign(answer, { status }); const x = new Screen(); x.context = none; x.componentDidMount(); await settle(); return x; };
  r = await again(GOING); isOf(r, { t: W.checking }); r.componentWillUnmount(); await emit('mg://status', ON('s3')); r = await again(ON('s3')); isOf(r, { t: W.helped }); close(r);
  r = await open(silentOne); await press(r); mock.timers.tick(150_000); await settle(); isOf(r, { t: W.fail, b: W.retry }); await emit('mg://status', GOING); isOf(r, { t: W.fail }); close(r);
  // the end is known to the button before the screen has the status: it is drawn in between
  r = await open(silentOne); await press(r); r.componentWillUnmount(); r = await again(GOING); await emit('mg://status', GOING);
  for (const f of events['mg://status']) { f?.({ payload: ON('s3') }); says(r); } isOf(r, { t: W.helped }); close(r);
  // the service is gone while it checks
  r = await open(silentOne); await press(r); await emit('mg://service', { up: false }); isOf(r, { t: W.fail }); close(r);
  cancel(); assert.equal(work.job, null);
}
assert.deepEqual(lost, [], 'something was thrown, and nobody took it');
console.log('what to do: ok');
process.exit(0);
