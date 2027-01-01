// What this checks: a press that starts the bypass, whatever happens before the service has answered it: on its page, in the tray's
// panel and by the hotkey, for every state it is pressed at, every step it may wait at, and every event meanwhile, with an answer and
// with a refusal. The rules (EVENTS) are two: the last press holds, and nothing is started over a VPN that has come on by itself; and
// a refusal is told only while nothing newer has happened. It runs the app's own code against a stand-in of the service.
// Run: node --experimental-strip-types tools/check-bypass-start.mjs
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
const none = () => {}, kept = { hotkey: 'Ctrl+Alt+M' }, handlers = [], events = {};
globalThis.document = { documentElement: { lang: 'en' }, hidden: false, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [],
  createElement: () => ({ getContext: () => ({ drawImage: none, getImageData: () => ({ data: [] }) }) }) };
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); } };
Object.assign(globalThis, { requestAnimationFrame: () => 0, matchMedia: () => ({ matches: false }), Image: class { async decode() {} } });

// ---- the service, as docs/ipc.md has it: one state, and the mode
const OFF = { state: 'off', step: '', since_unix: 0, server: '', server_id: '', protocol: '', route: '', error: '' };
let st = OFF, mode = 'vpn', rules = ['service:yt'], sent = [], opened = [], said = [], clock = 100;
let hold = '', pass = 0, refuse = '', go = null; // the step whose answer waits, how many of its kind go by before, the code if it is a refusal, and what lets it go
let heard = 0; // how many times the service has told its state, or that it is there
const tell = (event, payload) => { if (event !== 'mg://settings') heard++; (events[event] ?? []).forEach((f) => f({ payload })); };
const become = (more) => { st = { ...OFF, since_unix: ++clock, ...more }; tell('mg://status', st); };
const service = {
  status: () => st, 'settings.get': () => ({ mode, kill_switch: 'off', protocol: 'auto' }), 'subs.list': () => ({ subs: [] }), 'routes.get': () => ({ mode: 'all', rules: { bypass: { collections: rules } } }),
  'bypass.get': () => ({ active: false, set: { seq: 1, date_unix: 1 }, allowlist: false, check: { running: false, first: false, done: 0, total: 0, last_unix: 1 }, services: [], sites: [], network: { kind: 'wifi', known: true, changed_unix: 0 }, catalog: { categories: [], services: [{ id: 'yt', name: 'YouTube', ways: true }] } }),
  'routes.set': (x) => { rules = x.bypass.collections; return {}; },
  'settings.set': (x) => { mode = x.mode; tell('mg://settings', { mode }); if (['connected', 'connecting', 'reconnecting', 'sign_in'].includes(st.state)) become({ state: 'reconnecting' }); else if (st.state === 'blocked') become(st.error === 'kill_switch' ? {} : { state: 'error', error: st.error }); return { mode }; },
  connect: () => { become({ state: 'connecting', step: 'tunnel' }); return st; },
};
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, setInterval: none, clearInterval: none, clearTimeout, setTimeout: () => 0, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    if (cmd === 'notify') said.push(a.title);
    if (cmd === 'show_main') opened.push(a.screen);
    if (cmd === 'plugin:window|is_visible') return false;
    if (cmd !== 'rpc') return null;
    if (['connect', 'disconnect', 'pause.end', 'settings.set', 'routes.set'].includes(a.method)) sent.push(a.method);
    // the service does it at once, or refuses; what comes late is its answer, and that tells of the moment it was given
    const waits = hold === a.method && !(pass && pass--), no = waits ? refuse : '', answer = no ? null : structuredClone(service[a.method]?.(a.params) ?? {});
    if (waits) { hold = ''; await new Promise((yes) => { go = yes; }); }
    if (no) throw { code: no };
    return answer;
  },
} };
const settle = async () => { for (let i = 0; i < 6; i++) await new Promise(setImmediate); };

const { liveBypass } = await import('../src/live-bypass.ts');
const { liveTray, startTrayIcon } = await import('../src/live-tray.ts');
const { startNotify } = await import('../src/live-notify.ts');
const { state } = await import('../src/start-bypass.ts');
const { noteAsk } = await import('../src/asks.ts');
const { connectVPN } = await import('../src/live-settings.ts');
const { words } = await import('../src/live-i18n.ts');
class DCLogic { constructor(props = {}) { this.props = props; this.state = {}; } setState(s) { Object.assign(this.state, typeof s === 'function' ? s(this.state) : s); } forceUpdate() {} }
const design = (file) => {
  const code = readFileSync(new URL(`../src/screens/en/${file}.logic.js`, import.meta.url), 'utf8').replace(/^\s*import .*$/gm, '').replace(/export default /, '');
  return new Function('DCLogic', `${code}\nreturn ${code.match(/class (\w+)/)[1]};`)(DCLogic);
};
const page = new (liveBypass(design('Bypass')))({}), tray = new (liveTray(design('Tray')))({}), W = words().bypassOff;
page.componentDidMount(); startTrayIcon(design('Tray')); startNotify(); await settle();
(events['mg://status'] ??= []).push((e) => tray.apply(e.payload)); // the panel hears the service as the page does

// ---- what it is pressed at. runs: the press takes a VPN down; itself: after the change of mode the service goes on with the bypass by itself
const FAILED = { state: 'error', route: 'bypass', error: 'offline' }, VPN = { state: 'connected', server: 'Narnia', server_id: 's1', protocol: 'hysteria2' };
const AT = {
  off: { st: {} }, 'a VPN that did not connect': { st: { state: 'error', error: 'offline' } }, 'a network held by the kill switch': { st: { state: 'blocked', error: 'kill_switch' } },
  'a network held after a VPN that did not connect': { st: { state: 'blocked', error: 'no_server_answers' } },
  'a pause': { st: { state: 'paused', pause: { state: 'on', until_unix: 2e9, open: true } } }, 'a network open to sign in': { st: { state: 'sign_in', portal: { state: 'open', found_unix: 1, until_unix: 2e9 } }, itself: true },
  'a VPN that connects': { st: { state: 'connecting', step: 'tunnel' }, runs: true },
  'a VPN that is on': { st: VPN, runs: true }, 'a VPN that reconnects': { st: { ...VPN, state: 'reconnecting', error: 'timeout' }, runs: true },
  'a bypass that did not start': { st: FAILED, everywhere: true },
};
// ---- what happens while it waits. over: the press sends nothing more. newer: a refusal is not told after it. same: but the state is that of the press again, and the hotkey opens the page that tells of it
const EVENTS = {
  nothing: { does: none }, 'the same press again': { does: (press) => press() },
  'something else is asked for': { does: noteAsk, over: true, newer: true },
  'a VPN comes on': { does: () => become(VPN), over: true, newer: true },
  'the bypass fails': { does: () => become({ ...FAILED, error: 'tunnel_failed' }), newer: true },
  'it is off anew': { does: () => become({}), newer: true },
  'a pause begins': { does: () => become(AT['a pause'].st), newer: true },
  'the network closes, and all is as before': { does: () => { const was = st; become({ state: 'blocked', error: 'kill_switch' }); tell('mg://status', st = was); }, newer: true, same: true },
  'the service is gone and is back': { does: () => { tell('mg://service', { up: false }); tell('mg://service', { up: true }); }, newer: true, same: true },
};
const PRESS = { 'the page': () => page.toggle(), 'the panel': () => tray.renderVals().toggle(), 'the hotkey': () => tell('mg://hotkey', null) };
// ---- what waits for its answer: the request, which of its kind, and what has been sent by then. The hotkey has a question of its own about the state, before all else
const STEPS = { 'its own question': ['status', -1, []], 'routes.get': ['routes.get', 0, []], 'the state': ['status', 0, []], 'routes.set': ['routes.set', 0, ['routes.set']], 'settings.set': ['settings.set', 0, ['settings.set']],
  'the state after that': ['status', 1, ['settings.set']], connect: ['connect', 0, ['settings.set', 'connect']] };

let n = 0;
for (const [where, press] of Object.entries(PRESS)) for (const [at, { st: seen, runs, itself, everywhere }] of Object.entries(AT)) for (const from of runs ? ['vpn'] : ['vpn', 'bypass']) {
  if (where !== 'the page' && !everywhere) continue; // there the large button is the VPN's
  for (const [step, [method, nth, before]] of Object.entries(STEPS)) for (const [event, { does, over, newer, same }] of Object.entries(EVENTS)) for (const refused of ['', 'engine_failure', 'timeout', 'service_down']) {
    if (from === 'bypass' && ['settings.set', 'the state after that'].includes(step) || itself && from === 'vpn' && step === 'connect') continue; // it is not sent
    if (runs && (step === 'connect' || event === 'the same press again')) continue; // it sends none; and the same button switches off what runs by then
    if (nth < 0 && (where !== 'the hotkey' || refused)) continue; // refused: nothing is known of the bypass then, and Home opens (check-hotkey.mjs)
    const starts = (runs || itself) && step === 'the state after that'; // the service has begun by itself by then
    if ((starts || (step === 'connect' || itself && step === 'settings.set') && !refused) && event === 'the same press again') continue; // it is starting by then, and the same button stops it
    const what = `${where}, ${at}, the mode is ${from}; at ${step} ${event}${refused ? ', and it is refused' : ''}`;
    mode = from; rules = step === 'routes.set' ? [] : ['service:yt']; delete kept['bp.seeded']; noteAsk(); tell('mg://settings', { mode }); become(seen); await settle();
    sent = []; opened = []; go = null; hold = method; pass = nth + (method === 'status' && where === 'the hotkey' ? 1 : 0); refuse = refused;
    const told0 = heard; press(); await settle(); assert.ok(go, `${what}: the step is not reached`);
    does(press); await settle(); const then = st, quiet = heard === told0; go(); await settle();

    const begun = step === 'connect'; // it had begun before the event
    const ends = refused || over && !(runs && event === 'a VPN comes on'); // a VPN was on at the press: that it is on is nothing new
    const all = [...(step === 'routes.set' ? ['routes.set'] : []), ...(from === 'vpn' ? ['settings.set'] : []), ...((runs || itself && from === 'vpn') && !['the bypass fails', 'it is off anew', 'a pause begins'].includes(event) ? [] : ['connect'])];
    assert.deepEqual(sent, ends ? before.filter((x) => from === 'vpn' || x !== 'settings.set') : all, `${what}: what is sent`);
    const silent = ['timeout', 'service_down'].includes(refused) && where === 'the page' && quiet; // and the service has told nothing since the press
    const told = refused && !starts && !newer && !silent, v = page.renderVals(), failure = st.state === 'error' && st.route === 'bypass';
    if (silent) { assert.equal(v.down.t, words().silent[0], `${what}: the page does not say that the service is silent`); tell('mg://service', { up: true }); await settle(); assert.equal(page.renderVals().isErr, failure, `${what}: the refusal is told once the service is back`); }
    else assert.equal(!!v.isErr, told || failure, `${what}: the page says ${v.isErr ? 'that it did not start' : 'nothing'}`);
    if (v.isErr && !silent) assert.equal(v.down.s.trim(), failure ? W[{ offline: 'offline', tunnel_failed: 'start' }[st.error]] : '', `${what}: the reason`);
    assert.equal(tray.live.state, st.state, `${what}: the panel shows a state that is over`);
    assert.deepEqual(opened, where === 'the hotkey' && (refused ? !newer || same : begun && ['the bypass fails', 'the network closes, and all is as before'].includes(event)) ? ['Bypass'] : [], `${what}: the window`);
    if (ends) assert.deepEqual(st, then, `${what}: the service was made to change its state`);
    if (step === 'routes.set') assert.equal(kept['bp.seeded'], refused ? undefined : '1', `${what}: the services are chosen for the person once, if the service took them`);
    // whatever came of it, the next press counts
    if (!runs && !['connected', 'connecting', 'reconnecting'].includes(st.state) && where === 'the page') { sent = []; press(); await settle(); assert.ok(['connect', 'settings.set'].includes(sent.at(-1)), `${what}: the next press does nothing`); }
    n++;
  }
}
// a refusal of an older press, told after that of a newer one
mode = 'vpn'; rules = ['service:yt']; noteAsk(); tell('mg://settings', { mode }); become({}); await settle();
hold = 'settings.set'; refuse = 'engine_failure'; PRESS['the page'](); await settle(); const older = go;
noteAsk(); hold = 'settings.set'; PRESS['the page'](); await settle(); go(); await settle(); assert.ok(page.renderVals().isErr, 'the newer refusal is not told');
older(); await settle(); assert.ok(page.renderVals().isErr, 'an older refusal hides the newer one');
noteAsk(); assert.ok(!page.renderVals().isErr, 'something was asked for after a refusal, and it is still told');
// two questions at once: each has its answer, and no event of before is taken for one
become(FAILED); await settle(); st = { ...OFF, ...VPN }; hold = 'status'; pass = 0; refuse = '';
const one = state(), two = state(); await settle(); assert.equal((await two).state, 'connected'); go(); assert.equal((await one).state, 'connected', 'another question makes the answer old');
// the answer to the hotkey's question tells of the VPN's failure; the bypass has failed since, and it is the bypass that is tried again
mode = 'bypass'; noteAsk(); tell('mg://settings', { mode }); become({ state: 'error', error: 'offline' }); await settle(); sent = []; hold = 'status'; pass = 0; refuse = '';
PRESS['the hotkey'](); await settle(); become(FAILED); await settle(); go(); await settle(); assert.deepEqual([sent, mode], [['connect'], 'bypass'], 'the hotkey goes by a state that is over');
// two presses almost at once, one for the VPN and one for the bypass: the last one holds, wherever the first one waits
const forVPN = { 'Home': () => void connectVPN({ server: 's1', sub: 'u1' }), 'the panel': () => tray.connect(), 'the hotkey': PRESS['the hotkey'] };
for (const [where, press] of Object.entries(forVPN)) for (const from of ['vpn', 'bypass']) {
  const clean = async () => { mode = from; rules = ['service:yt']; noteAsk(); tell('mg://settings', { mode }); become({}); await settle(); sent = []; go = null; refuse = ''; };
  for (const [step, [method, nth]] of Object.entries(STEPS)) if (nth >= 0 && step !== 'routes.set' && (from === 'vpn' || !['settings.set', 'the state after that', 'connect'].includes(step))) {
    if (step === 'connect' && where === 'the hotkey') continue; // the bypass is starting by then, and the hotkey stops what runs
    const what = `the bypass, then the VPN by ${where}, the mode was ${from}; at ${step}`;
    await clean(); hold = method; pass = nth; PRESS['the page'](); await settle(); assert.ok(go, `${what}: the step is not reached`); const before = sent.length;
    press(); await settle(); go(); await settle();
    assert.deepEqual([mode, st.state, sent.slice(before)], ['vpn', 'connecting', [...(from === 'bypass' || before ? ['settings.set'] : []), 'connect']], what);
  }
  for (const [method, nth] of [...(where === 'the panel' ? [] : [['subs.list', 0]]), ['settings.get', 0], ...(from === 'bypass' ? [['settings.set', 0]] : [])]) {
    const what = `the VPN by ${where}, then the bypass, the mode was ${from}; at ${method}`;
    await clean(); hold = method; pass = nth; press(); await settle(); assert.ok(go, `${what}: the step is not reached`); const before = sent.length;
    PRESS['the page'](); await settle(); go(); await settle();
    assert.deepEqual([mode, st.state, sent.slice(before)], ['bypass', 'connecting', [...(from === 'vpn' || before ? ['settings.set'] : []), 'connect']], what);
    assert.ok(!tray.mine, `${what}: the panel takes the attempt for that of the VPN`);
  }
}
// both wait, and the first one goes on before the second: it sends nothing more, or the mode that the second has read would be of before
for (const [where, press] of Object.entries(forVPN)) {
  mode = 'vpn'; rules = ['service:yt']; noteAsk(); tell('mg://settings', { mode }); become({}); await settle(); sent = []; refuse = '';
  hold = 'status'; pass = 0; PRESS['the page'](); await settle(); const first = go;
  hold = 'settings.get'; press(); await settle(); assert.notEqual(go, first, `${where}: the second press does not wait`); const second = go;
  first(); await settle(); second(); await settle(); assert.deepEqual([mode, st.state, sent], ['vpn', 'connecting', ['connect']], `the bypass, then the VPN by ${where}, and both wait`);
}
// of two presses for the VPN, each for a server of its own, the last one holds too
mode = 'vpn'; noteAsk(); tell('mg://settings', { mode }); become({}); await settle(); sent = []; hold = 'settings.get'; pass = 0; refuse = '';
const earlier = connectVPN({ server: 'auto', sub: 'u1' }); await settle(); const late = go; await connectVPN({ server: 'auto', sub: 'u2' }); late(); assert.deepEqual([await earlier, sent], [null, ['connect']], 'the earlier press for the VPN is sent over the later one');
// the hotkey pressed at another state than a failure of the bypass: it goes by the answer to its question, or by what was told while it asked
for (const [at, seen] of [['off', {}], ['a VPN that is on', VPN]]) for (const [event, does, all] of [
  ['nothing', none, at === 'off' ? ['settings.set', 'connect'] : ['disconnect']], ['something else is asked for', noteAsk, []], ['the bypass fails', () => become(FAILED), ['connect']], ['it is off anew', () => become({}), ['settings.set', 'connect']],
  ['a pause begins', () => become(AT['a pause'].st), ['pause.end']],
]) {
  mode = 'bypass'; rules = ['service:yt']; noteAsk(); tell('mg://settings', { mode }); become(seen); await settle(); sent = []; go = null; hold = 'status'; pass = 0; refuse = '';
  PRESS['the hotkey'](); await settle(); does(); await settle(); go(); await settle(); assert.deepEqual(sent, all, `the hotkey, ${at}; at its own question ${event}`);
}
// the hotkey: once the bypass is on its press is answered, and what fails later opens nothing; a press for the VPN is not answered by the bypass
become(FAILED); await settle(); PRESS['the hotkey'](); await settle(); become({ state: 'connected', route: 'bypass' }); await settle(); opened = []; become(FAILED); await settle();
assert.deepEqual(opened, [], 'a failure after the bypass was on is taken for that of the press');
become({}); await settle(); PRESS['the hotkey'](); await settle(); said = []; become({ state: 'connected', route: 'bypass' }); await settle(); assert.deepEqual(said, [], 'the bypass is said to be the VPN');
become(VPN); await settle(); assert.deepEqual(said, [words().notify.hotkey.on], 'the bypass has answered a press for the VPN');
console.log(`a press that starts the bypass: ok, ${n} cases`);
process.exit(0);
