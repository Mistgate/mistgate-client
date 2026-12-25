// What this checks: a network that asks to sign in (docs/ipc.md): every state the service can give has its card, "Not now"
// lasts until the next finding, the count ends at zero, and the buttons open what they say: the browser only after the
// network is open, once for two quick presses, and again by itself when it did not come. It runs the app's own code
// (ui/src/live*.ts over the design's logic) against a stand-in of the service.
// Run: node --experimental-strip-types tools/check-portal.mjs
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
globalThis.document = { documentElement: { lang: 'en' }, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [] };
const kept = {};
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = value; } };
// the service and the app's own commands: `answer` says what each gives, `calls` keeps what was asked
let answer = {}, calls = [];
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, __TAURI_INTERNALS__: {
  transformCallback: () => 0,
  invoke: async (cmd, a) => {
    const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
    calls.push(name);
    return typeof give === 'function' ? give() : give ?? { subs: [sub], mode: 'vpn' };
  },
} };
const lost = []; // what was thrown and nobody took
process.on('unhandledRejection', (err) => lost.push(err));
mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 1_766_620_000_000 });
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise(setImmediate); };

const { portalCard, secondsLeft, ticker, openNet, openPage, putAway } = await import('../src/live-portal.ts');
const { liveHome } = await import('../src/live.ts');
const { liveTray } = await import('../src/live-tray.ts');
const { liveRoutes } = await import('../src/live-routes.ts');

const now = Date.now() / 1000;
const sub = { id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0,
  servers: [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }] };
const status = (state, portal, more) => ({ state, step: '', since_unix: now, server: 'auto', protocol: 'auto', error: '', ...(portal ? { portal: { held: true, found_unix: now, ...portal } } : {}), ...more });
const OPEN = (left = 272) => status('sign_in', { state: 'open', until_unix: Date.now() / 1000 + left });
const refuse = (code) => () => { throw { code }; };

// ---- every state of the contract, as its table has them -> the card: held by the kill switch, and not held
const CARDS = { found: ['cpa', 'cpe'], open: ['cpb', 'cpb'], closed: ['cpd', 'cpe'], passed: ['cpc', 'cpc'] };
const part = readFileSync(new URL('../../docs/ipc.md', import.meta.url), 'utf8').split('\n## ').find((x) => x.startsWith('A network that asks to sign in'));
const states = [...part.split('|---|\n')[1].matchAll(/^\| `(\w+)` \| ([^|]*) \|/gm)].map(([, state, of]) => [state, of.includes('as before') ? ['reconnecting', 'blocked', 'error'] : of.match(/\w+/g)]);
assert.deepEqual(states.map(([state]) => state).sort(), Object.keys(CARDS).sort(), 'docs/ipc.md has other states than this check');
const ALL = states.flatMap(([state, of]) => of.flatMap((s) => [true, false].map((held, i) => [status(s, { state, held, until_unix: now + 272 }), CARDS[state][i]])));
ALL.push([status('sign_in', { state: 'open', until_unix: now + 272 }, { error: 'cannot_close' }), 'cpf']);
for (const [s, want] of ALL) assert.equal(portalCard(s), want, `${s.portal.state} in ${s.state}, held: ${s.portal.held}`);
for (const s of [null, status('reconnecting'), status('sign_in'), status('connected', { state: 'found' }), status('off', { state: 'found' }), status('reconnecting', { state: 'a_state_of_tomorrow' }), status('reconnecting', { state: 'found' }, { route: 'bypass' })])
  assert.equal(portalCard(s), '', `a card where nothing asks for a sign-in: ${JSON.stringify(s)}`);
assert.deepEqual(['found', 'closed'].map((state) => portalCard(status('reconnecting', { state }), true)), ['', ''], 'the card hides the connect the person has just pressed');

// ---- the time left: whole seconds, never below zero; drawn once a second, and not after it was switched off
assert.deepEqual([272, 0.5, 0, -90].map((left) => secondsLeft(OPEN(left))), [272, 1, 0, 0], 'the time left');
assert.deepEqual([secondsLeft(null), secondsLeft(status('reconnecting', { state: 'found' }))], [0, 0], 'no end is told, and time is left');
let drawn = 0;
const count = ticker(() => { drawn++; });
count(true); count(true); for (let i = 0; i < 3; i++) mock.timers.tick(1000);
assert.equal(drawn, 3, 'the count is not drawn once a second');
count(false); mock.timers.tick(5000); assert.equal(drawn, 3, 'the count goes on after its card is gone');

// ---- the network first, then the browser
answer = { 'portal.open': refuse('no_portal') }; calls = [];
await assert.rejects(openNet(), { code: 'no_portal' }); await settle();
assert.deepEqual(calls, ['portal.open'], 'the network stays closed, and the browser was opened');
const open = OPEN();
answer = { 'portal.open': open, open_sign_in: refuse('no_browser') }; calls = [];
assert.equal(await openNet(), open, 'the browser did not open, and the window does not hear that the network is open'); await settle();
assert.deepEqual([calls, lost], [['portal.open', 'open_sign_in'], []], 'the browser did not open: what was asked, and what was thrown out');
calls = []; openPage(); await settle();
assert.deepEqual([calls, lost], [['open_sign_in'], []], 'the page once more: only the browser is asked');
answer = { 'portal.open': open }; calls = [];
await Promise.all([openNet(), openNet()]); await settle();
assert.deepEqual(calls, ['portal.open', 'open_sign_in'], 'two quick presses');
calls = []; await openNet(); assert.equal(calls[0], 'portal.open', 'a later press does nothing');

// ---- the windows: Home, the tray's panel and the strip of the other screens
const BUTTONS = { cpa: 'signin skip', cpb: 'done shut', cpf: 'done shut', cpc: '', cpd: 'more', cpe: 'signin skip' };
const click = { detail: 1 };
for (const lang of ['en', 'ru', 'tr', 'zh', 'fa']) {
  document.documentElement.lang = lang;
  const drawing = async (name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(readFileSync(new URL(`../src/screens/${lang}/${name}.logic.js`, import.meta.url), 'utf8')
    .replace(/^import .*$/m, 'class DCLogic { props = {}; state = {}; setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }').replace('this.mxBoot();', '')))).default;
  const Main = await drawing('Main'), Home = liveHome(Main), Tray = liveTray(await drawing('Tray')), Routes = liveRoutes(await drawing('Routes'));
  const home = (s) => { const h = Object.assign(new Home(), { pingNodes: none }); Object.assign(h.state, { liveSub: 'u1', sel: 'auto' }); h.applySubs([sub]); h.apply(s); return h; };
  const see = (h) => { const v = h.renderVals(); return [h.cs, v]; };
  const digits = (x) => (lang === 'fa' ? x.replace(/\d/g, (d) => '۰۱۲۳۴۵۶۷۸۹'[d]) : x);
  delete kept['portal.away'];

  for (const [s, want] of ALL) {
    const h = home(s), [cs, v] = see(h), like = Object.assign(new Main(), { props: { conn: want } }).renderVals(), where = `${lang}, ${s.portal.state} in ${s.state}, held: ${s.portal.held}`, net = s.portal.state === 'open', path = !net && want !== 'cpc'; // signed in: it only connects, no path is drawn
    assert.deepEqual([cs, v.csT, v.csS], [want, like.csT, like.csS], `${where}: another card, or its words are not the design's`);
    assert.equal([v.csB.a, v.csB.a2].filter(Boolean).join(' '), BUTTONS[want], `${where}: the buttons`);
    assert.deepEqual([v.cpDial.on, v.cpPage.on, !!v.fl.map, v.fl.bar], [net, net, path, path], `${where}: the count and the page once more are for the open network, the path and the bar for the others`);
    // the big button does what its name says
    answer = { connect: status('connecting', null, { step: 'resolve' }), disconnect: status('off') }; calls = [];
    assert.equal(v.pwLabel === Object.assign(new Main(), { props: { state: 'ing' } }).renderVals().pwLabel, want === 'cpc', `${where}: the name of the big button`);
    h.toggle(); await settle();
    assert.deepEqual(calls.filter((c) => /connect/.test(c)), [want === 'cpc' ? 'disconnect' : 'connect'], `${where}: the big button`);
    h.count(false);
  }

  // "Not now": the ordinary state, until the network is found to ask again. A sign-in that was not finished is told all the same
  for (const held of [true, false]) {
    const found = (more) => status('reconnecting', { state: 'found', held, ...more }), h = home(found());
    see(h)[1].csB.go2(click);
    assert.equal(see(h)[0], 'rec', `${lang}, held: ${held}: "Not now" leaves the card`);
    h.apply(found()); assert.equal(see(h)[0], 'rec', `${lang}, held: ${held}: put aside, and back at the next status`);
    h.apply(found({ state: 'closed', held: true })); assert.equal(see(h)[0], 'cpd', `${lang}: closed again after "Not now"`);
    h.apply(found({ found_unix: now + 60 })); assert.equal(see(h)[0], held ? 'cpa' : 'cpe', `${lang}, held: ${held}: a new finding is not shown`);
    putAway(null);
  }

  // "Open sign-in page", and the browser does not come: the count stays, and the page is asked for again by itself
  answer = { 'portal.open': OPEN(), open_sign_in: refuse('no_browser') }; calls = [];
  const h = home(status('reconnecting', { state: 'found' }));
  const { go } = see(h)[1].csB; go(click); go(click); await settle();
  assert.deepEqual([calls, see(h)[0], see(h)[1].cpDial.t], [['portal.open', 'open_sign_in'], 'cpb', '4:32'], `${lang}: the sign-in page from Home`);
  see(h)[1].csB.go({ detail: 2 }); await settle(); assert.equal(calls.length, 2, `${lang}: the second half of a double click pressed the button that took the place`);
  calls = []; see(h)[1].cpPage.go(click); await settle();
  assert.deepEqual([calls, see(h)[0], see(h)[1].cpDial.t, lost], [['open_sign_in'], 'cpb', '4:32', []], `${lang}: the page once more`);
  // the count, to its end; another screen is opened, and it stops
  mock.timers.tick(1000); assert.deepEqual([see(h)[1].cpDial.t, see(h)[1].cpDial.a.includes(digits('4:31'))], ['4:31', true], `${lang}: a second later`);
  mock.timers.tick(271_000); mock.timers.tick(3000); assert.equal(see(h)[1].cpDial.t, '0:00', `${lang}: the count does not end at zero`);
  h.apply(OPEN()); h.componentWillUnmount(); mock.timers.tick(5000); assert.equal(h.state.cpLeft, 272, `${lang}: Home was left, and it counts on`);
  // refused: the browser stays closed and the status is read again
  const no = home(status('reconnecting', { state: 'found' })); answer = { 'portal.open': refuse('no_portal'), status: status('connected') }; calls = [];
  see(no)[1].csB.go(click); await settle(); assert.deepEqual([calls, see(no)[0]], [['portal.open', 'status'], ''], `${lang}: portal.open was refused`);
  // not held: the browser reaches the page, the network is not touched. Open: "I've signed in" connects, "Close now" closes
  for (const [s, button, want] of [[status('error', { state: 'found', held: false }), 'go', ['open_sign_in']], [OPEN(), 'go', ['connect']], [OPEN(), 'go2', ['portal.close']], [status('reconnecting', { state: 'closed' }), 'go', ['portal.open', 'open_sign_in']]]) {
    answer = { connect: status('connecting', null, { step: 'resolve' }), 'portal.open': OPEN(), 'portal.close': status('reconnecting', { state: 'closed' }) }; calls = [];
    const x = home(s); see(x)[1].csB[button](click); await settle(); x.count(false);
    assert.deepEqual(calls.filter((c) => c !== 'settings.get'), want, `${lang}, ${s.portal.state}: the button ${button}`);
  }

  // the tray: the same, in its own words
  const t = Object.assign(new Tray(), { subs: [sub] });
  answer = { 'portal.open': OPEN(), connect: status('connecting') }; calls = [];
  t.apply(status('blocked', { state: 'found' })); const asks = t.renderVals(); asks.cpOpen(click); await settle();
  assert.deepEqual([asks.S.cpa, asks.S.ks, calls, t.renderVals().H.t], ['', 'hide', ['portal.open', 'open_sign_in'], '4:32'], `${lang}: the tray opens the page`);
  mock.timers.tick(1000); assert.equal(t.renderVals().H.t, '4:31', `${lang}: the tray's count`);
  const { cpDone } = t.renderVals(); calls = []; cpDone({ detail: 2 }); await settle(); assert.deepEqual(calls, [], `${lang}: a double click on "Open sign-in page" in the tray says "I've signed in" too`);
  cpDone(click); await settle(); assert.ok(calls.includes('connect'), `${lang}: "I've signed in" in the tray`);
  t.count(false);

  // the strip: all of it is the name of the strip; the link's own name has no time, or a reader says it every second
  const r = new Routes(), nb = () => r.renderVals().nb;
  assert.equal(nb().on, false, `${lang}: the strip is there with the network closed`);
  r.status(OPEN()); const at = nb();
  assert.deepEqual([at.on, at.l, at.t], [true, digits(at.a + '4:32' + at.z), '4:32'], `${lang}: the strip`);
  mock.timers.tick(1000); assert.deepEqual([nb().t, nb().w, /[\d۰-۹]/.test(at.w), at.a.startsWith(at.w)], ['4:31', at.w, false, true], `${lang}: the strip a second later, and the name of its link`);
  r.status({ ...OPEN(), error: 'cannot_close' }); assert.deepEqual([nb().on, nb().t, nb().l, nb().w === at.w], [true, '', nb().w, false], `${lang}: the network does not close, the strip counts on`);
  answer = { 'portal.close': status('reconnecting', { state: 'closed' }) }; calls = [];
  nb().close(click); await settle(); assert.deepEqual([calls, nb().on], [['portal.close'], false], `${lang}: "Close now" on the strip`);
  const html = readFileSync(new URL(`../src/screens/${lang}/Routes.html`, import.meta.url), 'utf8').match(/<div class="nb"[^>]*><a class="nb-m"[^>]*>/)?.[0] ?? '';
  assert.ok(html.includes('aria-label="{{nb.l}}"') && html.includes('aria-label="{{nb.w}}"') && !html.includes('title='), `${lang}: the names of the strip and of its link: ${html}`);
}
assert.deepEqual(lost, [], 'a failure nobody took');
console.log('portal: every state has its card in 5 languages, the browser opens after the network and once more by itself, the count ends at zero');
