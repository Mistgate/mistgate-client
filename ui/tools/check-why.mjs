// What this checks: a failure is shown with its own reason (the service's code -> the card on Home, the title in the
// tray), and the card's buttons do what they say: "Fix it" through each of its ends, "Update subscription" and then a
// connect. It runs the app's own code (ui/src/live*.ts over the design's logic) against a stand-in of the service.
// Run: node --experimental-strip-types tools/check-why.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { mock } from 'node:test';

const SERVER = { en: 'Server', ru: 'Сервер', zh: '服务器', fa: 'سرور', tr: 'Sunucu' }; // on the path while no server is known by name

// what Vite does for the app's sources: imports without an extension, JSON, styles, and the flags it collects (nothing
// is drawn here: dc.tsx, which draws, gives only the names)
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? 'export const FLAG = {};' : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
const none = () => {};
globalThis.document = { documentElement: { lang: 'en' }, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [] };
const kept = {};
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = value; } };
// the service and the app's own commands: `answer` says what each gives, `calls` keeps what was asked, `events` who listens
let answer = {}, calls = [];
const events = {}, handlers = [];
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
    calls.push(name === 'connect' ? `connect ${a.params.server}` : name === 'show_main' ? `show_main ${a.screen ?? ''}` : name);
    return typeof give === 'function' ? give() : give ?? (name === 'take_link' ? '' : { hosts: {}, subs: [sub], mode: 'vpn', effective: '' });
  },
} };
const tell = (event, payload) => events[event].forEach((f) => f({ event, payload }));
mock.timers.enable({ apis: ['setTimeout'] });
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); };
const wait = async (ms) => { await settle(); mock.timers.tick(ms); await settle(); };

const { liveHome } = await import('../src/live.ts');
const { liveTray } = await import('../src/live-tray.ts');
const { START_WAIT } = await import('../src/fix-service.ts');
const { words } = await import('../src/live-i18n.ts');
const { DOWNLOAD } = await import('../src/links.ts');

const now = Math.floor(Date.now() / 1000);
const sub = { id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0,
  servers: [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }, { id: 's2', name: 'Utopia', protocol: 'hysteria2' }] };
const withWl = { ...sub, servers: [...sub.servers, { id: 'w1', name: 'dns-1', node_label: 'Erewhon', protocol: 'dnstunnel', purpose: 'whitelist' }] };
const status = (state, error, more) => ({ state, step: '', since_unix: now, server: 'auto', protocol: 'auto', error, ...more });

// state and code -> the card, and where the path breaks: this PC, the way to the server, the server, the way on
const CARDS = [
  ['error', 'no_server_answers', 'error', 'l1'], ['error', 'auth_rejected', 'key', 'sv'], ['error', 'server_not_found', 'addr', 'sv'], ['error', 'verify_failed', 'nodata', 'l2'],
  ['error', 'tunnel_failed', 'start', 'pc'], ['error', 'unsupported_os', 'start', 'pc'], ['error', 'cert_rejected', 'cert', 'sv'], ['error', 'no_ipv6', 'ipv6', 'l1'],
  ['error', 'a_code_of_tomorrow', 'error', 'l1'], ['error', '', 'error', 'l1'],
  ['blocked', 'auth_rejected', 'kskey', 'sv l2'], ['blocked', 'no_server_answers', 'ks', 'l1'], ['blocked', 'kill_switch', 'ks', 'l1'], ['blocked', 'a_code_of_tomorrow', 'ks', 'l1'],
];
const BUTTONS = { error: 'check help', rfsame: 'check help', wlerr: 'check help', key: 'refresh help', addr: 'again check', nodata: 'other check', start: 'again help', cert: 'other help', ipv6: 'other',
  ks: 'connect unblock', kskey: 'refresh unblock', svc: 'fix', svcask: 'ask', svcdeny: 'retry', svcfail: 'get' };

let Home;
const home = (list = [sub], sel = 'auto') => { const h = Object.assign(new Home(), { pingNodes: none }); Object.assign(h.state, { liveSub: 'u1', sel }); h.applySubs(list); return h; };
for (const lang of ['en', 'ru', 'tr', 'zh', 'fa']) {
  document.documentElement.lang = lang;
  const read = (file) => readFileSync(new URL(`../src/screens/${lang}/${file}`, import.meta.url), 'utf8');
  const drawing = async (name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(name + '.logic.js')
    .replace(/^import .*$/m, 'class DCLogic { props = {}; state = {}; setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }').replace('this.mxBoot();', '')))).default;
  const Main = await drawing('Main'), TrayBox = await drawing('Tray'), Tray = liveTray(TrayBox);
  Home = liveHome(Main);
  const drawn = (conn) => Object.assign(new Main(), { props: { conn } }).renderVals();
  const card = (h) => { const v = h.renderVals(); return [h.cs, v]; };

  for (const [state, code, want, broken] of CARDS) {
    const h = home(), s = status(state, code), where = `${lang}, ${state} ${code || 'without a code'}`;
    h.apply(s);
    const [cs, v] = card(h);
    assert.equal(cs, want, `${where}: another card`);
    assert.deepEqual([v.csT, v.csS], [drawn(want).csT, drawn(want).csS], `${where}: the words are not the design's`);
    assert.deepEqual([v.fl.on, v.fl.off, v.showBar, v.fl.bar], [true, false, false, true], `${where}: the path, or the bar`);
    assert.equal(['pc', 'l1', 'sv', 'l2'].filter((k) => /bad|cut/.test(v.fl[k])).join(' '), broken, `${where}: the path breaks elsewhere`);
    assert.equal(v.fl.alt, v.csT, `${where}: what a screen reader says of the path`);
    const box = Object.assign(new Tray(), { live: s, subs: [sub], state: { ts: state === 'blocked' ? 'ks' : 'error' } }).renderVals();
    assert.equal(box.H.t, v.csT, `${where}: the tray names another reason`);
    assert.ok(want === 'ks' || box.tipTxt.endsWith(v.csT), `${where}: the hint at the tray's icon`);
  }
  // a link was added and nothing answered: only the subscription's own silence is said to be its server's
  {
    const silent = Object.assign(new Main(), { state: { ...new Main().state, add: 'offline' } }).renderVals().ad.et, w = words();
    for (const [code, title] of [['fetch_failed', silent], ['timeout', w.addTitle.service_down], ['offline', w.addTitle.offline], ['server_error', w.addTitle.server_error], ['service_down', w.addTitle.service_down]]) {
      const h = home(); h.addFailed({ code: code === 'offline' ? 'service_down' : 'offline' }); h.addFailed({ code }); // the second try says its own
      const { ad } = h.renderVals();
      assert.deepEqual([ad.isErr, ad.et], [true, title], `${lang}, a link and ${code}: another title`);
      assert.ok(ad.ep && !ad.ep.startsWith(ad.et), `${lang}, a link and ${code}: the line under the title is empty or repeats it: ${ad.ep}`);
      assert.ok(code === 'fetch_failed' || w.addErr[code] === ad.ep, `${lang}, a link and ${code}: another line`);
    }
    if (lang === 'ru') assert.deepEqual(w.addTitle, { offline: 'Нет интернета', server_error: 'Сервер подписки ответил ошибкой', service_down: 'Служба Mistgate не отвечает' });
    // the subscription that is kept says it too, before the time of the copy
    for (const [code, said] of [['server_error', w.addTitle.server_error], ['fetch_failed', w.keep.fetch_failed]]) assert.ok(JSON.stringify(home([{ ...sub, error: code, updated_unix: 1 }]).renderVals()).includes(`"${said} · `), `${lang}, ${code}: the line of the subscription`);
    { const h = home(); h.addFailed({ code: 'offline' }); h.setState({ add: 'badlink' }); assert.equal(h.renderVals().ad.et, Object.assign(new Main(), { state: { ...new Main().state, add: 'badlink' } }).renderVals().ad.et, `${lang}: a bad link has the title of no answer`); }
    assert.equal(new Set([silent, ...Object.values(w.addTitle)]).size, 4, `${lang}: titles of a failed link are the same`);
    assert.ok(!/\s\s|undefined/.test(w.tgAdd('') + w.tgAdd('X')) && w.tgAdd('X').includes('X') && w.tgAdd('') !== w.tgAdd('X'), `${lang}: the label of a Telegram proxy's button: ${w.tgAdd('')}`);
  }
  // the service is not there: the tray says so, and its big button opens Home instead of a connect that cannot be
  {
    answer = { status: () => { throw { code: 'service_down' }; }, 'subs.list': { subs: [sub] } }; calls = [];
    const t = new Tray(); t.sync(); await settle();
    const box = t.renderVals(); box.toggle();
    assert.deepEqual([box.H.t, box.tipTxt.endsWith(drawn('svc').csT), calls.includes('show_main Main'), calls.some((c) => c.startsWith('connect'))], [drawn('svc').csT, true, true, false], `${lang}: the tray without the service`);
    assert.ok(box.H.s && box.H.s !== new TrayBox().renderVals().H.s && box.orbLabel === words().trayMenu[0], `${lang}: what to do without the service, or the button's name: ${box.H.s}, ${box.orbLabel}`);
    calls = []; t.onClick({ target: { closest: (s) => s === '.fy-f button' } });
    assert.deepEqual(calls, ['show_main Main'], `${lang}: "Open Mistgate" without the service opens the screen that was left, not Home`);
    // a server or Auto in the list: chosen for the next connect, as with VPN off, and seen at once
    calls = []; const chosen = () => t.renderVals().rows.findIndex((row) => row.c === 'on');
    box.rows[1].go(); assert.deepEqual([kept.server, chosen(), calls], ['s1', 1, []], `${lang}: a server chosen in the tray without the service`);
    box.rows[0].go(); assert.deepEqual([kept.server, chosen(), calls], ['auto', 0, []], `${lang}: Auto chosen in the tray without the service`);
    t.apply(status('off', '')); t.renderVals().toggle(); await wait(5000);
    assert.ok(t.renderVals().H.t !== box.H.t && calls.some((c) => c.startsWith('connect')), `${lang}: the service is back, the tray does not connect`);
  }
  for (const [cs, keys] of Object.entries(BUTTONS)) {
    const { csB } = drawn(cs);
    assert.equal([csB.a, csB.a2].filter(Boolean).join(' '), keys, `${lang}, ${cs}: the buttons`);
    assert.ok(csB.t && [csB.diag, csB.get, csB.btn].filter(Boolean).length === 1 && !!csB.t2 === !!csB.a2, `${lang}, ${cs}: a button without words, or two in one place`);
  }
  // the subscription was asked for again: only silence is about it
  for (const [code, resync, want] of [['no_server_answers', 'running', 'rf'], ['no_server_answers', 'same', 'rfsame'], ['no_server_answers', 'failed', 'error'], ['auth_rejected', 'same', 'key']]) {
    const h = home(); h.apply(status('error', code, { resync }));
    assert.equal(card(h)[0], want, `${lang}: ${code}, asked again: ${resync}`);
  }
  // the channel for allowlists: its own card for silence, the reason when there is one
  for (const [code, want] of [['no_server_answers', 'wlerr'], ['auth_rejected', 'key']]) {
    const h = home([withWl], 'w1'); h.apply(status('error', code, { server: 'w1' }));
    const [cs, v] = card(h);
    assert.deepEqual([cs, v.fl.svT], [want, 'Erewhon'], `${lang}: the channel, ${code}`);
  }
  // under the server's tile: the one that failed, also after another was chosen. No list yet: "Server"
  const h = home(); h.apply(status('error', 'auth_rejected', { server: 's2' })); h.state.sel = 's1';
  assert.equal(card(h)[1].fl.svT, 'Utopia', `${lang}: the path names a server that did not fail`);
  const empty = Object.assign(new Home(), { live: status('error', 'auth_rejected', { server: 's2' }), state: { phase: 'off', cs: 'key' } }).renderVals();
  assert.deepEqual([empty.fl.svT, empty.fl.flag, empty.fl.bar], [SERVER[lang], '', false], `${lang}: a sample server on the path`);
  const only = home([{ ...withWl, servers: withWl.servers.slice(2) }]); only.apply(status('error', 'tunnel_failed'));
  assert.deepEqual([card(only)[1].fl.svT, card(only)[1].fl.bar], [SERVER[lang], false], `${lang}: only a channel for allowlists, a sample server on the path`);
  assert.ok(read('Main.html').includes(`<a class="cta" href="${DOWNLOAD}"`), `${lang}: "Download" leads elsewhere`);
  if (lang !== 'en') assert.doesNotMatch(read('Main.html'), /aria-label="(Server|Protocol) \{\{/, `${lang}: an English label for a screen reader`);
}

// ---- "Fix it"
document.documentElement.lang = 'en';
Home = liveHome((await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(readFileSync(new URL('../src/screens/en/Main.logic.js', import.meta.url), 'utf8')
  .replace(/^import .*$/m, 'class DCLogic { props = {}; state = {}; setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }').replace('this.mxBoot();', '')))).default);
const down = () => { throw { code: 'service_down' }; }, gone = { status: down, 'subs.list': down, 'routes.get': down, 'settings.get': down };
globalThis.setInterval = () => 0;
const h = Object.assign(new Home(), { pingNodes: none });
answer = gone;
h.componentDidMount(); await settle();
h.applySubs([sub]);
const see = () => { h.renderVals(); return h.cs; }, press = () => { h.renderVals().csB.go(); }, fixes = () => calls.filter((c) => c === 'fix_service').length;
const fresh = async (fix) => { answer = { status: status('off', '') }; tell('mg://service', { up: true }); await settle(); assert.equal(see(), '', 'the service is back, the card stays'); answer = { ...gone, fix_service: fix }; tell('mg://service', { up: false }); await settle(); calls = []; assert.equal(see(), 'svc'); };
assert.equal(see(), 'svc', 'the service is not there, Home says otherwise');

await fresh('denied');
const { go } = h.renderVals().csB; go(); go(); // a double click: both before the card is drawn again
assert.equal(see(), 'svcask', 'Windows asks, the button does not say so'); assert.equal(h.renderVals().csB.busy, 'busy');
press(); assert.equal(fixes(), 1, 'a press on the busy button asked Windows again');
await settle(); assert.equal(see(), 'svcdeny', 'refused in Windows');
press(); assert.deepEqual([see(), fixes()], ['svcask', 2], '"Try again" after a refusal'); await settle();

for (const failed of ['failed', 'a word of tomorrow', () => { throw 'no such command'; }]) { await fresh(failed); press(); await settle(); assert.equal(see(), 'svcfail', `the fix gave ${failed}`); }

assert.equal(START_WAIT, 15_000);
await fresh('started');
press(); await wait(START_WAIT - 1); assert.equal(see(), 'svcask', 'started: given up too early');
press(); await settle(); assert.equal(fixes(), 1, 'two presses while the service starts');
await wait(1); assert.equal(see(), 'svcfail', 'started, but nothing came');

await fresh('started');
press(); await wait(5000); answer = { status: status('off', '') }; tell('mg://service', { up: true }); await settle();
assert.equal(see(), '', 'the service came up, the card stays');
answer = gone; tell('mg://service', { up: false }); await wait(START_WAIT); assert.equal(see(), 'svc', 'the wait of an earlier fix ended the next one');

await fresh('started');
press(); await settle(); tell('mg://service', { up: true }); await wait(START_WAIT); // up, but too busy to say its state
assert.equal(see(), 'svc', 'the event alone does not end the wait');

let windows; await fresh(() => new Promise((done) => { windows = done; }));
press(); await settle(); answer = { status: status('off', '') }; tell('mg://service', { up: true }); await settle(); answer = gone; tell('mg://service', { up: false }); windows('denied'); await settle();
assert.equal(see(), 'svc', 'the service had come up before Windows answered: that answer is old');

// ---- "Update subscription" after a refused key: the panel, then the connect; a refusal connects nothing
for (const state of ['error', 'blocked']) for (const [gave, want] of [[{ ...sub }, ['subs.refresh', 'connect s2']], [{ ...sub, error: 'inactive' }, ['subs.refresh']], [() => { throw { code: 'fetch_failed' }; }, ['subs.refresh']]]) {
  answer = { 'subs.refresh': gave, connect: status('connecting', '') };
  h.applySubs([sub]); h.state.sel = 's2'; h.apply(status(state, 'auth_rejected', { server: 's2' })); calls = [];
  press(); assert.equal(h.renderVals().csB.busy, 'busy', 'the button does not turn'); press();
  await wait(799); assert.ok(!calls.some((c) => c.startsWith('connect')), 'connected before the panel has answered');
  await wait(1);
  assert.deepEqual(calls.filter((c) => /refresh|connect/.test(c)), want, `${state}, the panel gave ${JSON.stringify(gave) ?? 'nothing'}`);
}
// … and not when something else happened meanwhile: unblocked, or the service connects by itself
for (const s of [status('off', ''), status('reconnecting', 'auth_rejected')]) {
  answer = { 'subs.refresh': sub }; h.apply(status('blocked', 'auth_rejected')); calls = []; press(); h.apply(s); await wait(800);
  assert.ok(!calls.some((c) => /connect/.test(c)), `${s.state} while it was updating: ${calls}`);
}
// … nor the other subscription, chosen meanwhile
answer = { 'subs.refresh': sub, connect: status('connecting', '') }; h.applySubs([sub, { ...sub, id: 'u2' }]); h.apply(status('error', 'auth_rejected')); calls = []; press();
h.setState({ liveSub: 'u2' }); await wait(800);
assert.deepEqual(calls.filter((c) => /refresh|connect/.test(c)), ['subs.refresh'], 'another subscription was chosen while it was updating, and that one is connected');
h.setState({ liveSub: 'u1' }); h.applySubs([sub]);

// ---- the rest: again, another server
answer = { connect: status('connecting', '') }; h.state.sel = 's1'; h.apply(status('error', 'tunnel_failed')); calls = []; press(); await wait(3000);
assert.deepEqual(calls.filter((c) => c.startsWith('connect')), ['connect s1'], '"Try again" connects once, with the choice as it is');
h.apply(status('error', 'cert_rejected')); h.state.tab = 'telegram'; press();
assert.deepEqual([h.state.tab, h.renderVals().svHi], ['vpn', 'hi'], '"Choose another server" does not show the list'); await wait(1400); assert.equal(h.renderVals().svHi, '');
window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener: none };
// ---- another screen is opened before the answer: Home that is left connects nothing and asks nothing
answer = { 'subs.refresh': sub, connect: status('connecting', '') }; h.apply(status('blocked', 'auth_rejected')); calls = []; press();
h.componentWillUnmount(); await wait(800);
assert.deepEqual(calls.filter((c) => /refresh|connect/.test(c)), ['subs.refresh'], 'Home was left while the subscription was updating, and it connected all the same');
const left = Object.assign(new Home(), { pingNodes: none }); answer = { ...gone, fix_service: 'denied' };
left.componentDidMount(); await settle(); left.applySubs([sub]); left.setState({ cs: 'svc' }); left.renderVals().csB.go(); left.componentWillUnmount(); calls = []; await settle();
assert.ok(!calls.includes('subs.list'), `Home was left while Windows asked, and it read the list again: ${calls}`);
console.log('why: every code has its card in 5 languages, "Fix it" ends as it should, a new key is tried at once');
