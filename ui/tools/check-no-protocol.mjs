// What this checks: the protocol saved in Settings is one that the subscription has not, so Auto finds nothing to connect
// to. Home's card, the tray's panel, its menu and the hint at its icon say that, in 5 languages, when that is the reason and
// never otherwise; the button leads to the list of protocols; a late answer of the service neither shows nor hides it, and it
// goes by itself. It runs the app's own code (ui/src/live*.ts over the design's logic) against a stand-in of the service.
// Run: node --experimental-strip-types tools/check-no-protocol.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

// what Vite does for the app's sources, as in check-why.mjs
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? 'export const FLAG = {};' : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
const none = () => {};
const canvas = () => ({ getContext: () => ({ drawImage: none, getImageData: () => ({ data: [] }) }) });
globalThis.document = { documentElement: { lang: 'en' }, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [], createElement: canvas };
Object.assign(globalThis, { matchMedia: () => ({ matches: false }), Image: class { async decode() {} } });
const store = (kept) => ({ kept, getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = value; }, removeItem: (key) => { delete kept[key]; } });
globalThis.setInterval = () => 0;
globalThis.localStorage = store({}); globalThis.sessionStorage = store({});
const kept = localStorage.kept;
// the service: `answer` says what each question gets; `tip` is the hint at the tray's icon; `heard` the window's own events
let answer = {}, tip = '';
const events = {}, handlers = [], heard = {};
globalThis.window = { addEventListener: (name, f) => { (heard[name] ??= []).push(f); }, removeEventListener: none, setInterval: () => 0, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    if (cmd === 'tray_state') { tip = a.tooltip; return null; }
    const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
    if (give !== undefined) return typeof give === 'function' ? give() : give;
    if (cmd === 'rpc' && name !== 'servers.hosts' && name !== 'servers.ping') throw { code: 'not_now' };
    return name === 'take_link' ? '' : { hosts: {}, rtt: {} };
  },
} };
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); };
const tell = async (event, payload) => { (events[event] ?? []).forEach((f) => f({ event, payload })); await settle(); };

const { liveHome } = await import('../src/live.ts');
const { liveTray, startTrayIcon } = await import('../src/live-tray.ts');
const { words } = await import('../src/live-i18n.ts');

const WORDS = {
  en: ['Your subscription doesn’t have the chosen protocol', 'Choose Auto or another protocol in Settings', 'Open Settings'],
  ru: ['В подписке нет выбранного протокола', 'Выберите «Авто» или другой протокол в Настройках', 'Открыть настройки'],
  tr: ['Aboneliğinizde seçilen protokol yok', 'Ayarlar’da “Otomatik” seçeneğini veya başka bir protokolü seçin', 'Ayarları aç'],
  zh: ['订阅中没有所选协议', '请在设置中选择“自动”或其他协议', '打开设置'],
  fa: ['پروتکل انتخاب‌شده در اشتراک شما نیست', 'در تنظیمات «خودکار» یا پروتکل دیگری را انتخاب کنید', 'باز کردن تنظیمات'],
};
const now = Math.floor(Date.now() / 1000);
const sub = (id, protocols, more) => ({ id, kind: 'url', name: id, host: 'my.test', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers: protocols.map((protocol) => ({ id: `${id}-${protocol}`, name: protocol, protocol })), ...more });
const CHANNEL = { id: 'w', name: 'W', node_label: 'Erewhon', protocol: 'awg', purpose: 'whitelist' };
const status = (more) => ({ state: 'error', step: '', since_unix: now, server: 'auto', server_id: '', protocol: 'auto', error: 'no_subscription', ...more });
const HY = [sub('u1', ['hysteria2', 'vless'])], AWG = [sub('u1', ['hysteria2', 'awg'])];
const plus = (list) => [{ ...list[0], servers: [...list[0].servers, CHANNEL] }];
const FOUND = { portal: { state: 'found', held: false, found_unix: now } };

// what is so; the status, the subscriptions, the saved protocol, what is chosen on Home, whether that is the reason
const CASES = [
  ['the subscription has it not', status(), HY, 'awg', {}, true],
  ['Mist, which it has not', status(), HY, 'mist', {}, true],
  ['only the path for allowlists has it', status(), plus(HY), 'awg', {}, true],
  ['the other subscription has it', status(), [...HY, sub('u2', ['awg'])], 'awg', {}, true],
  ['a path of Auto that was up is gone', status({ server: 'awg', server_id: 'u1-awg', protocol: 'awg' }), HY, 'awg', {}, true],
  ['the hold of "always" was let go: no server is named', status({ server: '', protocol: '' }), HY, 'awg', {}, true],
  ['the subscription has it', status(), AWG, 'awg', {}, false],
  ['Auto is saved', status(), HY, 'auto', {}, false],
  ['the service has not said what is saved', status(), HY, undefined, {}, false],
  ['a chosen server that is gone', status({ server: 'u1-tt' }), HY, 'awg', {}, false],
  ['a chosen server is gone in a session', status({ server: 'tt', server_id: 'u1-tt', protocol: 'trusttunnel' }), HY, 'awg', {}, false],
  ['a session that ended, and a server is chosen', status({ server: 'awg', server_id: 'u1-awg', protocol: 'awg' }), HY, 'awg', { server: 'u1-vless' }, 'tray'],
  ['the subscription has no servers', status(), [sub('u1', [])], 'awg', {}, false],
  ['it has the path for allowlists only', status(), plus([sub('u1', [])]), 'awg', {}, false],
  ['no subscription', status(), [], 'awg', {}, false],
  ['the chosen subscription has it, the first has not', status(), [...HY, sub('u2', ['awg'])], 'awg', { sub: 'u2' }, false],
  ['another failure', status({ error: 'no_server_answers' }), HY, 'awg', {}, false],
  ['a refused key', status({ error: 'auth_rejected' }), HY, 'awg', {}, false],
  ['held closed by "always"', status({ state: 'blocked' }), HY, 'awg', {}, false],
  ['it connects', status({ state: 'connecting', error: '' }), HY, 'awg', {}, false],
  ['VPN is off', status({ state: 'off', error: '', server: '' }), HY, 'awg', {}, false],
  ['the bypass', status({ route: 'bypass' }), HY, 'awg', {}, false],
  ['a server was chosen after Auto had failed', status(), HY, 'awg', { server: 'u1-vless' }, 'tray'], // Home's advice is about Auto; why VPN is off is as it was
  ['the network asks to sign in', status(FOUND), HY, 'awg', {}, false],
];

// the icon lives as long as the window: one for all the languages, in the words of the one at hand
let TrayBox; startTrayIcon(class { constructor(props) { return new TrayBox(props); } });
const lasting = Object.fromEntries(Object.entries(events).map(([of, list]) => [of, [...list]]));
for (const lang of Object.keys(WORDS)) {
  document.documentElement.lang = lang;
  const [title, what, button] = WORDS[lang];
  const drawing = async (name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(readFileSync(new URL(`../src/screens/${lang}/${name}.logic.js`, import.meta.url), 'utf8')
    .replace(/^import .*$/m, 'class DCLogic { constructor(props) { this.props = props ?? {}; } state = {}; setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }').replace('this.mxBoot();', '')))).default;
  TrayBox = await drawing('Tray');
  const Main = await drawing('Main'), Home = liveHome(Main), Tray = liveTray(TrayBox);
  assert.equal(button, words().lost.settings[2], `${lang}: the button's words are not those of the message about the settings`);

  // the design's own boards: the panel, the menu and the hint
  const { H } = Object.assign(new TrayBox(), { props: { state: 'error', why: 'proto' } }).renderVals();
  assert.deepEqual([H.t, H.s, H.menuT, H.menuS, H.tip.endsWith(title)], [title, '', title, '', true], `${lang}: the tray's boards`);

  // a window of its own for each case: Home, the panel, the icon. saved: what the service says of the protocol
  for (const of in events) events[of] = [...(lasting[of] ?? [])];
  answer = {};
  const open = async (Kind) => { const x = Object.assign(new Kind(), { pingNodes: none, paint: none, paintSpeed: none, paintRoute: none, paintWl: none, fit: none, drawn: 0 }); x.forceUpdate = () => { x.drawn++; }; x.componentDidMount(); await settle(); return x; };
  const home = await open(Home), tray = await open(Tray);
  const put = async (s, subs, saved, { sub: id = 'u1', server = 'auto' } = {}) => {
    Object.assign(kept, { sub: id, server }); Object.assign(home.state, { liveSub: id, sel: server });
    await tell('mg://settings', { protocol: saved }); await tell('mg://subs', { subs }); await tell('mg://status', s);
  };
  const card = () => { const v = home.renderVals(); return [home.cs, v]; };
  // what each of the three says: is it this reason
  const all = () => { const [cs, v] = card(), box = tray.renderVals(); return [cs === 'proto' && v.csT === title, box.H.t === title, tip === 'Mistgate · ' + title || tip === '\u200fMistgate · ' + title]; };

  for (const [name, s, subs, saved, chosen, want] of CASES) {
    await put(s, subs, saved, chosen);
    const where = `${lang}, ${name}`;
    if (want === 'tray') { assert.deepEqual(all(), [false, true, true], where); assert.equal(card()[0], '', where); continue; }
    assert.deepEqual(all(), [want, want, want], `${where}: the card, the panel, the hint`);
    const [cs, v] = card(), box = tray.renderVals();
    if (!want) {
      if (s.error === 'no_subscription' && s.state === 'error' && !s.portal && !s.route) assert.deepEqual([cs, box.H.t], ['', new TrayBox().renderVals.call(Object.assign(new TrayBox(), { props: { state: 'error' } })).H.t], `${where}: it is not as it was`);
      continue;
    }
    assert.deepEqual([v.csT, v.csS, v.csTone, v.csB.t, v.csB.t2, v.csB.a2, v.csB.btn, v.csB.c], [title, what, 'warn', button, '', '', true, 'one'], `${where}: the words and the one button`);
    // nothing reached a server, and the fault is on this PC
    assert.deepEqual([v.fl.on, v.fl.pc, v.fl.pcI, v.fl.l1, v.fl.sv.split(' ')[0], v.fl.l2, v.fl.web, v.fl.alt], [true, 'bad', 'settings', 'dim', 'dim', 'dim', 'dim', title], `${where}: the path`);
    assert.deepEqual([v.fl.svT, v.fl.named, v.fl.bar, v.showBar], [Object.assign(new Main(), { props: { conn: 'error' } }).renderVals().fl.svT, false, true, false], `${where}: a server is named, or no bar`);
    assert.deepEqual([!!v.wl.hint, v.rdDiag, v.isOff && !v.offOk], [false, 'hide', true], `${where}: the channel's card, the dot at Diagnostics, or "VPN is off"`);
    assert.deepEqual([box.H.s, box.S.err, box.tsR], ['', '', 'error'], `${where}: the panel explains it`);
  }

  // the button: Settings, Connection, the list of protocols. A double click is one press
  await put(status(), HY, 'awg');
  let to = []; home.context = (screen) => to.push(screen);
  card()[1].csB.go({ detail: 2 }); assert.deepEqual([to, sessionStorage.kept['mg.sec']], [[], undefined], `${lang}: the second half of a double click opens Settings`);
  card()[1].csB.go({ detail: 1 }); assert.deepEqual([to, sessionStorage.kept['mg.sec']], [['Settings'], 'conn protocol'], `${lang}: "${button}" leads elsewhere`);
  delete sessionStorage.kept['mg.sec'];

  // it goes by itself, and each of the three is drawn again: another protocol, the subscription has it now, another subscription
  const gone = async (how, act, drew = true) => {
    await put(status(), HY, 'awg'); assert.deepEqual(all(), [true, true, true]);
    home.drawn = tray.drawn = 0; await act();
    assert.deepEqual(all(), [false, false, false], `${lang}: ${how}, and it stays`);
    if (drew) assert.ok(home.drawn && tray.drawn, `${lang}: ${how}, and Home or the panel is not drawn again: ${home.drawn}, ${tray.drawn}`);
  };
  await gone('Auto was chosen', () => tell('mg://settings', { protocol: 'auto' }));
  await gone('a protocol that there is was chosen', () => tell('mg://settings', { protocol: 'vless' }));
  await gone('the subscription has the protocol now', () => tell('mg://subs', { subs: AWG }), false); // Home sets its state
  await gone('VPN connects', () => tell('mg://status', status({ state: 'connecting', error: '', step: 'resolve' })), false);
  await put(status(), [...HY, sub('u2', ['awg'])], 'awg'); assert.deepEqual(all(), [true, true, true]);
  home.setState({ liveSub: 'u2' }); home.applySubs(home.subsList); await settle();
  assert.deepEqual(all(), [false, false, false], `${lang}: another subscription was chosen on Home`);
  // … and it is there again when the protocol goes from the subscription
  await put(status(), AWG, 'awg'); await tell('mg://subs', { subs: HY }); assert.deepEqual(all(), [true, true, true], `${lang}: the protocol went from the subscription`);
  // a press on the power button: at once an attempt, not this card
  answer = { connect: () => new Promise(none) }; home.toggle(); assert.equal(card()[0], '', `${lang}: the card stays under an attempt`); await tell('mg://status', status());
  assert.equal(card()[0], 'proto', `${lang}: the attempt failed for the same reason`);

  // a late answer to settings.get is of before the event: it shows nothing and hides nothing
  for (const [before, after, want] of [['awg', 'vless', false], ['vless', 'awg', true]]) {
    await put(status(), HY, before);
    const late = []; answer = { status: status(), 'subs.list': { subs: HY }, 'settings.get': () => new Promise((yes) => late.push(yes)) };
    tray.sync(); await settle(); assert.equal(late.length, 1, `${lang}: the panel is shown again and does not ask what is saved`);
    await tell('mg://settings', { protocol: after }); late[0]({ protocol: before }); await settle();
    assert.deepEqual(all(), [want, want, want], `${lang}: ${after} is saved, and a late answer says ${before}`);
    // two questions: the last one counts
    tray.sync(); tray.sync(); await settle(); late[2]({ protocol: after }); await settle(); late[1]({ protocol: before }); await settle();
    assert.deepEqual(all(), [want, want, want], `${lang}: the answer to the first of two questions, ${before}, came last`);
    // an answer that nothing has overtaken counts
    tray.sync(); await settle(); late[3]({ protocol: before }); await settle(); assert.deepEqual(all(), [!want, !want, !want], `${lang}: the answer is not taken`);
  }
  // the service comes back: the protocol and the subscriptions are asked for anew, for the icon too
  await put(status(), AWG, 'vless');
  answer = { 'settings.get': { protocol: 'awg' }, 'subs.list': { subs: HY }, status: status() };
  await tell('mg://service', { up: true }); assert.deepEqual(all(), [true, true, true], `${lang}: the service is back`);
  // a server is chosen on Home: its card goes. The panel and the icon keep the reason, which "no server answers" is not
  for (const s of [status(), status({ server: 'awg', server_id: 'u1-awg', protocol: 'awg' }), status({ server: '', protocol: '' })]) {
    delete kept.server; await put(s, HY, 'awg'); assert.deepEqual(all(), [true, true, true]);
    home.choose('u1-vless'); await settle(); assert.deepEqual(all(), [false, true, true], `${lang}: a server was chosen on Home, ${s.server}`);
  }
  // a late list of the subscriptions is of before the event, on Home, in the panel and for the icon
  for (const [before, after, want] of [[HY, AWG, false], [AWG, HY, true]]) {
    await put(status(), before, 'awg');
    const late = []; answer = { status: status(), 'settings.get': { protocol: 'awg' }, 'subs.list': () => new Promise((yes) => late.push(yes)) };
    await tell('mg://service', { up: true }); home.sync(); await settle(); assert.ok(late.length >= 3, `${lang}: who asks for the subscriptions: ${late.length}`);
    await tell('mg://subs', { subs: after }); late.forEach((yes) => yes({ subs: before })); await settle();
    assert.deepEqual(all(), [want, want, want], `${lang}: a late list of the subscriptions`);
  }
  answer = {};
  // an answer that comes to a Home that was left chooses nothing: the tray goes by what the one open now has chosen
  { let come; answer = { 'subs.list': () => new Promise((yes) => { come = yes; }) }; home.sync(); await settle(); home.gone = true; kept.sub = 'u2';
    come({ subs: [...HY, sub('u2', ['awg'])] }); await settle(); assert.equal(kept.sub, 'u2', `${lang}: a Home that was left has chosen a subscription`); answer = {}; home.gone = false; }
  // Home that is left draws nothing more
  home.componentWillUnmount(); await settle(); home.drawn = 0; await tell('mg://settings', { protocol: 'mist' }); assert.equal(home.drawn, 0, `${lang}: Home was left, and it is drawn`);
  tray.componentWillUnmount(); await settle();
  // the icon alone, with no panel to ask for it
  for (const of in events) events[of] = [...(lasting[of] ?? [])];
  await tell('mg://settings', { protocol: 'hysteria2' }); await tell('mg://subs', { subs: AWG }); await tell('mg://status', status()); assert.ok(!tip.endsWith(title));
  Object.assign(kept, { server: 'auto' }); answer = { 'settings.get': { protocol: 'awg' }, 'subs.list': { subs: HY }, status: status() };
  await tell('mg://service', { up: true }); assert.ok(tip.endsWith(title), `${lang}: the service is back, and the icon does not ask`);
  await tell('mg://status', status({ state: 'off', error: '' })); // the next language draws it anew
}
console.log('no such protocol: Home, the panel, the menu and the hint say it in 5 languages, only when that is why, and stop by themselves');
process.exit(0);
