// What this checks: a network that asks to sign in (docs/ipc.md): every state the service can give has its card, an open
// network is shown over everything else (over the form for a subscription as the strip, and the form works), "Not now"
// lasts until the next finding, the count ends at zero, and every button, found in the screen's markup by its words, does
// what they say; a network that does not close without a sign-in (`cannot_close`) is told on every screen and in the tray,
// with "Unblock internet" beside it only where it may be closed all the same (`perhaps_closed`); the browser opens only after
// the network, once for two quick presses, and again by itself when it did not come. It runs the app's own code
// (ui/src/live*.ts over the design's logic) against a stand-in of the service.
// The scheme on Routes draws "goes direct, without VPN" only where the service says that the network is open.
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
const events = {}, handlers = [];
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, setInterval: none, clearInterval: none, clearTimeout, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
    calls.push(name + (a?.params?.kill_switch ? ' ' + a.params.kill_switch : ''));
    return typeof give === 'function' ? give(a) : give ?? { subs: [sub], mode: 'vpn' };
  },
} };
const lost = []; // what was thrown and nobody took
process.on('unhandledRejection', (err) => lost.push(err));
mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 1_766_620_000_000 });
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise(setImmediate); };

const { portalCard, secondsLeft, ticker, openNet, openPage, putAway } = await import('../src/live-portal.ts');
const { liveHome } = await import('../src/live.ts');
const { liveTray, startTrayIcon } = await import('../src/live-tray.ts');
const { liveRoutes } = await import('../src/live-routes.ts');
const { liveDiag } = await import('../src/live-diag.ts');
const { liveSettings } = await import('../src/live-settings.ts');
const { liveBypass, liveRoutesBypass } = await import('../src/live-bypass.ts');

const now = Date.now() / 1000;
const sub = { id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0,
  servers: [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }] };
const status = (state, portal, more) => ({ state, step: '', since_unix: now, server: 'auto', protocol: 'auto', error: '', ...(portal ? { portal: { held: true, found_unix: now, ...portal } } : {}), ...more });
const OPEN = (left = 272) => status('sign_in', { state: 'open', until_unix: Date.now() / 1000 + left });
const refuse = (code) => () => { throw { code }; };

// ---- every state of the contract, as its table has them -> the card: held by the kill switch, and not held
const CARDS = { found: ['cpa', 'cpe'], open: ['cpb', 'cpb'], closed: ['cpd', 'cpe'], passed: ['cpc', 'cpc'] }, FAILED = ['reconnecting', 'blocked', 'error'];
const part = readFileSync(new URL('../../docs/ipc.md', import.meta.url), 'utf8').split('\n## ').find((x) => x.startsWith('A network that asks to sign in'));
const states = [...part.split('|---|\n')[1].matchAll(/^\| `(\w+)` \| ([^|]*) \|/gm)].map(([, state, of]) => [state, of.match(/\w+/g)]);
assert.deepEqual(Object.fromEntries(states), { found: FAILED, open: ['sign_in'], closed: FAILED, passed: ['reconnecting'] }, 'docs/ipc.md has other states than this check');
const ALL = states.flatMap(([state, of]) => of.flatMap((s) => [true, false].map((held, i) => [status(s, { state, held, until_unix: now + 272 }), CARDS[state][i]])));
ALL.push([status('sign_in', { state: 'open', until_unix: now + 272 }, { error: 'cannot_close' }), 'cpf']);
// the service drops `portal` when an attempt fails for a reason of its own: while it is there it is what there is to say
for (const error of ['offline', 'auth_rejected']) for (const state of ['found', 'closed']) for (const of of FAILED) ALL.push([status(of, { state }, { error }), CARDS[state][0]]);
for (const [s, want] of ALL) assert.equal(portalCard(s), want, `${s.portal.state} in ${s.state}, held: ${s.portal.held}`);
for (const s of [null, status('reconnecting'), status('sign_in'), status('connected', { state: 'found' }), status('off', { state: 'found' }), status('blocked', { state: 'passed' }), status('error', { state: 'passed' }), status('reconnecting', { state: 'a_state_of_tomorrow' }), status('reconnecting', { state: 'found' }, { route: 'bypass' })])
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

// the kill switch wants the network closed and it does not close, and no sign-in is about it: every state the service may say it in
const STUCK = [['off', ''], ['error', 'no_server_answers'], ['error', 'auth_rejected'], ['error', 'no_subscription'], ['connecting', ''], ['reconnecting', 'no_server_answers'], ['reconnecting', 'offline']];
// the network is open; or the service does not know whether it is closed
const OPEN_YET = { cannot_close: true }, PERHAPS = { cannot_close: true, perhaps_closed: true };
// "Unblock internet" in the latter, in a window that has heard `s`: the blocking is lifted as unblock.ts does it ("always"
// alone has no session to end) and never with portal.close, which is for a sign-in; then what the service says is read,
// refused or not. The second half of a double click is no press
const lift = async (press, s, where, ...more) => {
  const asks = [...(s.state === 'off' || s.error === 'no_subscription' ? [] : ['disconnect']), 'settings.set while'];
  answer = {}; calls = []; await press({ detail: 2 }); assert.deepEqual(calls, [], `${where}: a double click on "Unblock internet"`);
  answer = { [asks[0].split(' ')[0]]: refuse('failed'), status: s }; await press(click); assert.deepEqual(calls, [asks[0], 'status', ...more], `${where}: "Unblock internet", refused`);
  answer = { disconnect: status('off', null, PERHAPS), status: status('off') }; calls = []; await press(click); assert.deepEqual(calls, [...asks, 'status', ...more], `${where}: "Unblock internet"`);
};

// ---- the windows: Home, the tray's panel and the strip of the other screens
const BUTTONS = { cpa: 'signin skip', cpb: 'done shut', cpf: 'done shut', cpc: '', cpd: 'more skip', cpe: 'signin skip' };
const SAY = { // the words a person looks for
  en: { signin: 'Open sign-in page', skip: 'Not now', done: 'I’ve signed in', shut: 'Close now', more: 'Open for 5 more minutes', unblock: 'Unblock internet' },
  ru: { signin: 'Открыть страницу входа', skip: 'Не сейчас', done: 'Я вошёл', shut: 'Закрыть сейчас', more: 'Открыть ещё на 5 минут', unblock: 'Снять блокировку' },
  tr: { signin: 'Oturum açma sayfasını aç', skip: 'Şimdi değil', done: 'Oturum açtım', shut: 'Şimdi kapat', more: '5 dakika daha aç', unblock: 'İnternet engelini kaldır' },
  zh: { signin: '打开登录页面', skip: '暂不', done: '我已登录', shut: '立即关闭', more: '再开放 5 分钟', unblock: '解除阻断' },
  fa: { signin: 'باز کردن صفحهٔ ورود', skip: 'الان نه', done: 'وارد شدم', shut: 'اکنون بسته شود', more: '۵ دقیقهٔ دیگر باز شود', unblock: 'رفع مسدودی اینترنت' },
};
const at = (v, path) => path.split('.').reduce((x, key) => x?.[key], v);
// what a person sees of a template: the parts whose condition holds, the holes filled; and its buttons, by their words
const seen = (html, v) => {
  for (let was; was !== html;) {
    was = html;
    html = html.replace(/<sc-if value="\{\{([^}]*)\}\}"[^>]*>((?:(?!<\/?sc-if)[\s\S])*)<\/sc-if>/g, (_, path, inside) => (at(v, path) ? inside : ''));
  }
  const hide = (part, path) => (at(v, path) === 'hide' ? '' : part);
  return html.replace(/<div class="acts \{\{([^}]*)\}\}">[\s\S]*?<\/div>/g, hide).replace(/<div class="fy-strip \{\{([^}]*)\}\}">[\s\S]*?<\/div><\/div>/g, hide);
};
const fill = (html, v) => html.replace(/<[^>]*>/g, '').replace(/\{\{([^}]*)\}\}/g, (_, path) => at(v, path) ?? '').trim();
const buttons = (html, v) => [...seen(html, v).matchAll(/<button([^>]*)>([\s\S]*?)<\/button>/g)].map(([, a, inside]) => [fill(inside, v), at(v, a.match(/ onClick="\{\{([^}]*)\}\}"/)?.[1] ?? '')]);
const click = { detail: 1 };
// the strip in the title bar, as a screen's markup has it
const cut = (html) => html.match(/<sc-if value="\{\{nb\.on\}\}"[\s\S]*?<\/div>\s*<\/sc-if>/)[0];
const read = (lang, file) => readFileSync(new URL(`../src/screens/${lang}/${file}`, import.meta.url), 'utf8');
const drawing = async (lang, name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(lang, name + '.logic.js')
  .replace(/^import .*$/m, 'class DCLogic { state = {}; constructor(props = {}) { this.props = props; } setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }').replace('this.mxBoot();', '')))).default;
for (const css of ['app', 'app.fa', 'app.zh'].map((f) => readFileSync(new URL(`../src/design/${f}.css`, import.meta.url), 'utf8')))
  assert.match(css, /\.sch\.idle \.bypl\{display:block[\s\S]*\n\.sch\.idle\.shut \.byp,\.sch\.idle\.shut \.pkd,\.sch\.idle\.shut \.bypl\{display:none\}\r?\n\.sch\.idle\.shut \.fan\{display:inline\}/, 'the line past the VPN is drawn with the network closed');
for (const lang of ['en', 'ru', 'tr', 'zh', 'fa']) {
  document.documentElement.lang = lang;
  const say = SAY[lang], Main = await drawing(lang, 'Main'), Home = liveHome(Main), Tray = liveTray(await drawing(lang, 'Tray')), MAIN = read(lang, 'Main.html'), TRAY = read(lang, 'Tray.html');
  const home = (s, list = [sub]) => { const h = Object.assign(new Home(), { pingNodes: none }); Object.assign(h.state, { liveSub: 'u1', sel: 'auto' }); h.applySubs(list); h.apply(s); return h; };
  const see = (h) => { const v = h.renderVals(); return [h.cs, v]; };
  // the one button that says so on what is drawn now, pressed as a person does
  const press = async (x, html, word, how = click) => {
    const all = buttons(html, x.renderVals()).filter(([text]) => text === say[word]);
    assert.equal(all.length, 1, `${lang}: "${say[word]}" is there ${all.length} times`);
    assert.equal(typeof all[0][1], 'function', `${lang}: "${say[word]}" does nothing`);
    all[0][1](how); await settle();
  };
  const has = (h, word) => buttons(MAIN, h.renderVals()).some(([text]) => text === say[word]);
  const digits = (x) => (lang === 'fa' ? x.replace(/\d/g, (d) => '۰۱۲۳۴۵۶۷۸۹'[d]) : x);
  delete kept['portal.away'];

  for (const [s, want] of ALL) {
    const h = home(s), [cs, v] = see(h), like = Object.assign(new Main(), { props: { conn: want } }).renderVals(), where = `${lang}, ${s.portal.state} in ${s.state} ${s.error}, held: ${s.portal.held}`;
    const net = s.portal.state === 'open', path = !net && want !== 'cpc'; // signed in: it only connects, no path is drawn
    assert.deepEqual([cs, v.csT, v.csS], [want, like.csT, like.csS], `${where}: another card, or its words are not the design's`);
    assert.equal([v.csB.a, v.csB.a2].filter(Boolean).join(' '), BUTTONS[want], `${where}: the buttons`);
    assert.deepEqual([v.cpDial.on, v.cpPage.on, !!v.fl.map, v.fl.bar, v.nb.on], [net, net, path, path, false], `${where}: the count and the page once more are for the open network, the path and the bar for the others`);
    // the big button does what its name says
    answer = { connect: status('connecting', null, { step: 'resolve' }), disconnect: status('off') }; calls = [];
    assert.equal(v.pwLabel === Object.assign(new Main(), { props: { state: 'ing' } }).renderVals().pwLabel, want === 'cpc', `${where}: the name of the big button`);
    h.toggle(); await settle();
    assert.deepEqual(calls.filter((c) => /connect/.test(c)), [want === 'cpc' ? 'disconnect' : 'connect'], `${where}: the big button`);
    h.count(false);
  }
  // no attempt runs after the sign-in, or the service has dropped the finding: the reason itself is shown
  for (const [s, want] of [[status('blocked', { state: 'passed' }, { error: 'auth_rejected' }), 'kskey'], [status('error', { state: 'passed' }, { error: 'no_server_answers' }), 'error'],
    [status('reconnecting', null, { error: 'offline' }), 'offline'], [status('error', null, { error: 'auth_rejected' }), 'key']]) assert.equal(see(home(s))[0], want, `${lang}, ${s.state} ${s.error}: the reason is hidden`);

  // ended or without servers: the open network is shown all the same, and can be closed
  const ended = [{ ...sub, expire_unix: now - 60 }], LISTS = { ended, 'no servers': [{ ...sub, servers: [] }], none: [] }, ERRORS = ['', 'cannot_close'];
  // what stands on Home: the card with the count, or the form with the strip over it
  const CARD = { form: false, card: true, dial: true, strip: false, unblock: false }, FORM = { form: true, card: false, dial: false, strip: true, unblock: false };
  const stands = (h, v = h.renderVals()) => ({ form: v.isNone, card: v.fl.on, dial: v.cpDial.on, strip: v.nb.on, unblock: has(h, 'unblock') });
  for (const what of ['ended', 'no servers']) for (const error of ERRORS) {
    const h = home({ ...OPEN(), error }, LISTS[what]), [cs, v] = see(h);
    assert.deepEqual([cs, stands(h), v.blk, v.offOk], [error ? 'cpf' : 'cpb', CARD, false, false], `${lang}, ${what}: the open network is not shown`);
    answer = { 'portal.close': status('blocked', { state: 'closed' }) }; calls = []; await press(h, MAIN, 'shut'); assert.deepEqual(calls, ['portal.close'], `${lang}, ${what}: "Close now"`);
    h.count(false);
  }
  // (a removed subscription is a screen the design has and the app does not yet)
  for (const conn of ['cpb', 'cpf']) for (const [props, want] of [[{ subst: 'removed' }, CARD], [{ sub: 'expired' }, CARD], [{ sub: 'none' }, FORM]])
    assert.deepEqual(stands(Object.assign(new Main(), { props: { conn, ...props } })), want, `${lang}, the design's ${JSON.stringify(props)} with ${conn}`);

  // no subscription, or the person adds one more: these minutes may be the only ones in which it can be fetched, so the
  // form stays and works, and the count and "Close now" are the other screens' strip over it
  const BAR = cut(MAIN), ONB = MAIN.match(/<sc-if value="\{\{isNone\}\}"[^>]*>[\s\S]*?<\/sc-if>\s*<\/div>\s*<\/sc-if>/)[0], URL2 = 'https://two.test/s/2', URL3 = 'https://three.test/s/3', two = { ...sub, id: 'u2', name: 'Two' };
  const R = new (liveRoutes(await drawing(lang, 'Routes')))(), ROUTES = cut(read(lang, 'Routes.html')), words = (html, x, v = x.renderVals()) => [v.nb.l, fill(seen(html, v), v)];
  assert.equal(BAR, ROUTES.replace(/<a (class="nb-m") [^>]*>([\s\S]*?)<\/a>/, '<div $1>$2</div>'), `${lang}: Home's strip is another one than on Routes, or a link to the screen it is on`);
  for (const [what, list, more] of [['none', [], false], ['one more', [sub], true], ['one more, ended', ended, true]]) for (const error of ERRORS) {
    const where = `${lang}, ${what} ${error}`, s = (left) => ({ ...OPEN(left), error }), h = home(s(), list);
    // the page around the form: the field, the row where "back" is put, and what the app makes itself
    const field = { value: '', placeholder: '', focused: 0, focus() { this.focused++; } }, row = [], made = [];
    const alt = { querySelector: (c) => row.find((x) => '.' + x.className === c) ?? null, append: (...x) => row.push(...x) };
    document.querySelector = (q) => (h.renderVals().isNone && { '.onb-in input': field, '.onb .onb-alt': alt }[q]) || null;
    document.createElement = (tag) => { const x = { tag, clicks: 0, click() { x.clicks++; }, remove: () => row.splice(row.indexOf(x), 1) }; made.push(x); return x; };
    // the form as it is drawn: all of its markup with the holes filled, what the field has, and how often it took the focus
    const drawn = (v = h.renderVals()) => { h.componentDidUpdate(); return [seen(ONB, v).replace(/\{\{([^}]*)\}\}/g, (hole, path) => (typeof at(v, path) === 'function' ? hole : at(v, path))), field.value, field.focused]; };
    const add = () => { if (more) h.addMode(true); };
    if (more) assert.deepEqual(stands(h), CARD, `${where}: before the form is opened`);
    add(); assert.deepEqual(stands(h), FORM, `${where}: the form over an open network`);
    R.status(s()); R.count(false); assert.deepEqual(words(BAR, h), words(ROUTES, R), `${where}: the strip has words of its own`);
    // a second later: the time has gone on, and what was typed and the focus are as the person left them
    field.value = URL2; const was = drawn(); mock.timers.tick(1000);
    assert.deepEqual([h.renderVals().nb.t, drawn()], [error ? '' : '4:31', was], `${where}: a second later`);
    // "back" is there when there is something to go back to
    const back = row.find((x) => x.className === 'mg-back'); assert.equal(!!back, more, `${where}: "back"`);
    if (more) { back.onclick(); assert.deepEqual(stands(h), CARD, `${where}: "back" does not lead to the count`); add(); }
    // "Close now", and the half of a double click that is no press
    answer = { 'portal.close': status('reconnecting', { state: 'closed' }) }; calls = [];
    await press(h, MAIN, 'shut', { detail: 2 }); assert.deepEqual(calls, [], `${where}: a double click on the strip`);
    await press(h, MAIN, 'shut'); assert.deepEqual([calls, stands(h), drawn()], [['portal.close'], { ...FORM, strip: false }, was], `${where}: "Close now" over the form`);
    h.apply(s()); assert.deepEqual([stands(h), drawn()], [FORM, was], `${where}: the network was opened while the form is there`);
    answer = { 'portal.close': refuse('no_portal'), status: s(60) }; calls = [];
    await press(h, MAIN, 'shut'); assert.deepEqual([calls, h.renderVals().nb.t, drawn()], [['portal.close', 'status'], error ? '' : '1:00', was], `${where}: "Close now", refused`);
    // the field and the file, through the sheet, to the subscription: then it is the card again
    for (const from of ['addSub', 'addFile']) {
      h.setState({ liveSub: 'u1' }); h.applySubs(list); add(); h.apply(s());
      answer = { 'subs.preview': two, 'subs.add': two, 'subs.list': { subs: [...list, two] }, 'servers.hosts': { hosts: {} } }; calls = [];
      assert.ok(drawn()[0].includes(`onClick="{{${from}}}"`), `${where}: no button for ${from}`); h.renderVals()[from](); await settle();
      if (from === 'addFile') { const input = made.findLast((x) => x.tag === 'input'); assert.equal(input.clicks, 1, `${where}: no file is asked for`); input.files = [{ size: 9, text: async () => URL2 }]; input.onchange(); await settle(); }
      const { ad } = h.renderVals(); assert.deepEqual([calls, ad.open, ad.isConfirm, ad.name, stands(h)], [['subs.preview'], true, true, 'Two', FORM], `${where}, ${from}: the sheet over the form`);
      ad.go(); await settle(); assert.deepEqual([calls.filter((c) => c !== 'servers.hosts'), h.sub().id, stands(h)], [['subs.preview', 'subs.add', 'subs.list'], 'u2', CARD], `${where}, ${from}: added, and the count is not back`);
    }
    // a mistgate:// link opens the form and goes into the field once: what is typed over it stays
    h.applySubs(list); field.focused = 0; answer = { take_link: URL3, 'subs.link': { url: 'https://my.test/s/1' } }; h.takeLink(); await settle();
    assert.deepEqual([stands(h), drawn().slice(1)], [FORM, [URL3, 1]], `${where}: the link from outside`);
    field.value = URL2; mock.timers.tick(1000); assert.deepEqual(drawn().slice(1), [URL2, 1], `${where}: the count puts the link back over what was typed, or takes the focus`);
    h.count(false);
  }
  document.querySelector = () => null; delete document.createElement;

  // `cannot_close` without a sign-in: the strip says what it says when the sign-in's network does not close, and under it Home is as it is
  // without the field. Nothing to press where the network is open; where it may be closed, "Unblock internet" as Home has it
  assert.ok(MAIN.includes(`onClick="{{csUnblock}}">${say.unblock}</button>`), `${lang}: Home words "Unblock internet" in another way`);
  R.status({ ...OPEN(), error: 'cannot_close' }); R.count(false); const bad = [R.renderVals().nb.l, fill(cut(ROUTES).replace(/<button[\s\S]*/, ''), R.renderVals())], MAYBE = [bad[0], bad[1] + say.unblock];
  const under = (h, v = h.renderVals()) => [h.cs, seen(MAIN.replace(BAR, ''), v).replace(/\{\{([^}]*)\}\}/g, (hole, path) => (typeof at(v, path) === 'function' ? hole : at(v, path)))];
  for (const [of, error] of STUCK) for (const portal of of === 'reconnecting' || of === 'error' ? [null, { state: 'found' }] : [null]) for (const [what, list] of [['mine', [sub]], ...Object.entries(LISTS)]) {
    const where = `${lang}, cannot_close in ${of} ${error}, ${portal?.state ?? 'no sign-in'}, ${what}`, s = status(of, portal, { error }), h = home({ ...s, ...OPEN_YET }, list);
    assert.deepEqual([h.renderVals().nb.on, words(BAR, h), has(h, 'shut'), has(h, 'unblock')], [true, bad, false, false], `${where}: the strip on Home`);
    const was = under(h); h.apply(s); assert.deepEqual([h.renderVals().nb.on, under(h)], [false, was], `${where}: closed again, and the strip stays, or the state under it was another one`);
    h.apply({ ...s, ...PERHAPS }); assert.deepEqual([h.renderVals().nb.on, words(BAR, h), has(h, 'shut'), under(h)], [true, MAYBE, false, was], `${where}, perhaps closed: the strip on Home`);
    h.apply({ ...s, ...OPEN_YET }); assert.equal(has(h, 'unblock'), false, `${where}: open after all, and the button stays`);
    h.apply({ ...s, ...PERHAPS }); await lift((how) => press(h, MAIN, 'unblock', how), { ...s, ...PERHAPS }, where);
    assert.deepEqual([h.renderVals().nb.on, under(h)], [false, under(home(status('off'), list))], `${where}: the network is let go, and Home does not show it`);
  }
  // the service is gone: nothing is known of the network
  for (const field of [OPEN_YET, PERHAPS]) { const h = home({ ...status('off'), ...field }); answer = { connect: refuse('service_down') }; h.connect(); await settle(); assert.deepEqual([h.renderVals().nb.on, h.cs.slice(0, 3)], [false, 'svc'], `${lang}: the service is gone, and the strip stays`); }
  for (const conn of ['none', 'rec', 'error']) {
    const [o, d] = ['stuck', 'maybe'].map((net) => Object.assign(new Main(), { props: { state: 'off', conn, net } }));
    assert.deepEqual([o, d].map((x) => [x.renderVals().nb.on, words(BAR, x)]), [[true, bad], [true, MAYBE]], `${lang}, the design's strip over ${conn}`);
    await press(d, BAR, 'unblock'); assert.equal(d.renderVals().nb.on, false, `${lang}, the design's strip over ${conn}: pressed`);
  }

  // … any other state of the sign-in leaves that screen as it was, with "Unblock internet" while the network is closed
  for (const [what, list] of Object.entries(LISTS)) for (const state of ['found', 'closed']) for (const [of, error] of [['blocked', 'no_server_answers'], ['blocked', 'auth_rejected'], ['reconnecting', 'no_server_answers']]) {
    const h = home(status(of, { state }, { error }), list), [, v] = see(h), shut = of === 'blocked';
    assert.deepEqual([v.fl.on, v.cpDial.on, v.nb.on, v.blk, v.isNone, v.blkKs, v.blkOk], [false, false, false, true, what === 'none', shut, !shut], `${lang}, ${what}, ${state} in ${of}: the subscription's screen`);
    assert.equal(has(h, 'unblock'), shut, `${lang}, ${what}, ${state} in ${of}: "Unblock internet"`);
    if (shut) { answer = {}; calls = []; await press(h, MAIN, 'unblock'); assert.ok(calls.includes('disconnect'), `${lang}, ${what}: "Unblock internet" does nothing`); }
  }

  // "Not now": the ordinary state, with its own way out, until the network is found to ask again
  for (const [state, held] of [['found', true], ['found', false], ['closed', true]]) for (const [of, under, out] of [['reconnecting', 'rec', 'disconnect'], ['blocked', 'ks', 'connect'], ['error', 'error', 'connect']]) {
    const s = (more) => status(of, { state, held, ...more }, { error: 'no_server_answers' }), h = home(s()), where = `${lang}, ${state} in ${of}, held: ${held}`;
    assert.equal(see(h)[0], CARDS[state][held ? 0 : 1], where);
    calls = []; await press(h, MAIN, 'skip'); assert.equal(has(h, 'unblock'), of === 'blocked', `${where}: the way to the ordinary internet after "Not now"`);
    assert.deepEqual([see(h)[0], calls], [under, []], `${where}: "Not now" leaves the card, or asks the service`);
    h.apply(s()); assert.equal(see(h)[0], under, `${where}: put aside, and back at the next status`);
    h.apply(s({ state: 'closed', held: true })); assert.equal(see(h)[0], under, `${where}: put aside, and back when it is closed`);
    const t = Object.assign(new Tray(), { subs: [sub] }); t.apply(s()); const { S } = t.renderVals();
    assert.deepEqual([S.cpa, S.cpb], ['hide', 'hide'], `${where}: put aside on Home, and the tray asks for it`);
    answer = { disconnect: status('off'), connect: status('connecting', null, { step: 'resolve' }) }; calls = []; h.toggle(); await settle();
    assert.ok(calls.includes(out), `${where}: the big button after "Not now": ${calls}`);
    // the same network opened by the person once more, and closed again: that is told
    answer = { 'portal.open': OPEN() }; await openNet(); await settle();
    h.apply(s({ state: 'closed', held: true })); assert.equal(see(h)[0], 'cpd', `${where}: opened again and closed, and nothing tells of it`);
    await press(h, MAIN, 'skip'); h.apply(s({ found_unix: now + 60 })); assert.equal(see(h)[0], CARDS[state][held ? 0 : 1], `${where}: a new finding is not shown`);
    putAway(null);
  }
  // "Open sign-in page", and the browser does not come: the count stays, and the page is asked for again by itself
  answer = { 'portal.open': OPEN(), open_sign_in: refuse('no_browser') }; calls = [];
  const h = home(status('reconnecting', { state: 'found' }));
  const { go } = see(h)[1].csB; go(click); await press(h, MAIN, 'signin');
  assert.deepEqual([calls, see(h)[0], see(h)[1].cpDial.t], [['portal.open', 'open_sign_in'], 'cpb', '4:32'], `${lang}: the sign-in page from Home`);
  await press(h, MAIN, 'done', { detail: 2 }); assert.equal(calls.length, 2, `${lang}: the second half of a double click pressed the button that took the place`);
  calls = [];
  if (MAIN.includes('{{cpPage.on}}')) await press(h, MAIN, 'signin'); else { see(h)[1].cpPage.go(click); await settle(); } // the design may go without this button
  assert.deepEqual([calls, see(h)[0], see(h)[1].cpDial.t, lost], [['open_sign_in'], 'cpb', '4:32', []], `${lang}: the page once more`);
  // the count, to its end; another screen is opened, and it stops
  mock.timers.tick(1000); assert.deepEqual([see(h)[1].cpDial.t, see(h)[1].cpDial.a.includes(digits('4:31'))], ['4:31', true], `${lang}: a second later`);
  mock.timers.tick(271_000); mock.timers.tick(3000); assert.equal(see(h)[1].cpDial.t, '0:00', `${lang}: the count does not end at zero`);
  h.apply(OPEN()); h.componentWillUnmount(); mock.timers.tick(5000); assert.equal(h.state.cpLeft, 272, `${lang}: Home was left, and it counts on`);
  // refused: the browser stays closed and the status is read again
  const no = home(status('reconnecting', { state: 'found' })); answer = { 'portal.open': refuse('no_portal'), status: status('connected') }; calls = [];
  await press(no, MAIN, 'signin'); assert.deepEqual([calls, see(no)[0]], [['portal.open', 'status'], ''], `${lang}: portal.open was refused`);
  // not held: the browser reaches the page, the network is not touched. Open: "I've signed in" connects, "Close now" closes
  const CANNOT = { ...OPEN(), error: 'cannot_close' };
  for (const [s, word, want] of [[status('error', { state: 'found', held: false }), 'signin', ['open_sign_in']], [OPEN(), 'done', ['connect']], [OPEN(), 'shut', ['portal.close']], [CANNOT, 'done', ['connect']], [CANNOT, 'shut', ['portal.close']],
    [status('reconnecting', { state: 'closed' }), 'more', ['portal.open', 'open_sign_in']]]) {
    answer = { connect: status('connecting', null, { step: 'resolve' }), 'portal.open': OPEN(), 'portal.close': status('reconnecting', { state: 'closed' }) }; calls = [];
    const x = home(s); await press(x, MAIN, word); x.count(false);
    assert.deepEqual(calls.filter((c) => c !== 'settings.get'), want, `${lang}, ${s.portal.state}: "${say[word]}"`);
  }

  // the tray: the same, in its own words
  const t = Object.assign(new Tray(), { subs: [sub] });
  answer = { 'portal.open': OPEN(), connect: refuse('no_subscription'), status: status('blocked', null, { error: 'auth_rejected' }) }; calls = [];
  t.apply(status('blocked', { state: 'found' })); const asks = t.renderVals(); await press(t, TRAY, 'signin');
  assert.deepEqual([asks.S.cpa, asks.S.ks, calls, t.renderVals().H.t], ['', 'hide', ['portal.open', 'open_sign_in'], '4:32'], `${lang}: the tray opens the page`);
  mock.timers.tick(1000); assert.equal(t.renderVals().H.t, '4:31', `${lang}: the tray's count`);
  calls = []; await press(t, TRAY, 'done', { detail: 2 }); assert.deepEqual(calls, [], `${lang}: a double click on "Open sign-in page" in the tray says "I've signed in" too`);
  // the connect is refused: what is true is read and shown, not the count of a moment ago
  await press(t, TRAY, 'done');
  assert.deepEqual([calls.includes('connect'), calls.includes('status'), t.mine, t.renderVals().S.cpb, t.renderVals().S.ks], [true, true, false, 'hide', ''], `${lang}: "I've signed in" in the tray, refused`);
  t.apply(status('error', { state: 'found', held: false })); calls = []; await press(t, TRAY, 'signin'); assert.deepEqual(calls, ['open_sign_in'], `${lang}: the tray, not held`);

  // `cannot_close` without a sign-in: the line and the hint it has when the sign-in's network does not close, in the state's
  // own look; where it may be closed, "Unblock internet" in a row of its own under the state's buttons (not `pri`: in `error`
  // that one opens Diagnostics)
  assert.ok(TRAY.includes(`<div class="fy-strip {{S.nb}}"><div class="acts"><button onClick="{{unblock}}">${say.unblock}</button></div></div>`), `${lang}: the tray's row`);
  t.apply({ ...OPEN(), error: 'cannot_close' }); t.count(false); const line = t.renderVals().H.s;
  let tip = ''; events['mg://status'] = []; answer = { status: status('off'), tray_state: (a) => { tip = a.tooltip; } };
  Object.assign(globalThis, { matchMedia: () => ({ matches: false }), Image: class { async decode() {} } });
  document.createElement = () => ({ getContext: () => ({ drawImage: none, getImageData: () => ({ data: [] }) }) });
  startTrayIcon(await drawing(lang, 'Tray')); await settle();
  const hint = async (s) => { events['mg://status'].forEach((f) => f({ payload: s })); await settle(); return tip; };
  const badHint = await hint({ ...OPEN(), error: 'cannot_close' });
  assert.ok(bad[0] === line && badHint.endsWith(line), `${lang}: the tray has words of its own: ${line}, ${badHint}`);
  for (const [of, error] of STUCK) for (const portal of of === 'reconnecting' || of === 'error' ? [null, { state: 'found' }] : [null]) {
    const where = `${lang}, the tray, cannot_close in ${of} ${error}, ${portal?.state ?? 'no sign-in'}`, s = status(of, portal, { error }), pressed = () => buttons(TRAY, t.renderVals()).map(([text]) => text);
    t.apply(s); const { H: a, S: x, tsR: like } = t.renderVals(), before = await hint(s), own = pressed();
    assert.deepEqual([x.nb, own.includes(say.unblock)], ['hide', false], `${where}: the button without the field`); assert.notEqual(a.s, line, `${where}: said without the field`);
    for (const [field, nb] of [[PERHAPS, ''], [OPEN_YET, 'hide'], [PERHAPS, '']]) {
      t.apply({ ...s, ...field }); const { H: b, S: y, tsR } = t.renderVals();
      assert.deepEqual([b.s, b.k, b.t, y, tsR], [line, a.k, a.t, { ...x, nb }, like], `${where}: the panel, ${JSON.stringify(field)}`);
      assert.deepEqual([pressed().includes(say.unblock), pressed().filter((text) => text !== say.unblock)], [!nb, own], `${where}: the buttons, ${JSON.stringify(field)}`);
      assert.deepEqual([await hint({ ...s, ...field }), await hint(s), before === badHint], [badHint, before, false], `${where}: the hint, ${JSON.stringify(field)}`);
    }
    const icon = answer; await lift((how) => press(t, TRAY, 'unblock', how), { ...s, ...PERHAPS }, where, 'subs.list', 'settings.get', 'routes.get'); answer = icon;
    assert.deepEqual([t.renderVals().S.nb, t.renderVals().S.off], ['hide', ''], `${where}: the network is let go, and the panel does not show it`);
  }
  delete document.createElement;
  // held (`blocked`): the state's own button, as before
  t.apply(status('blocked', null, { error: 'kill_switch' })); answer = { status: status('off') }; calls = []; await press(t, TRAY, 'unblock'); assert.equal(calls[0], 'settings.set while', `${lang}: "Unblock internet" in the tray, held`);
  // the design's panel: open, only the state that has the button of its own shows it; perhaps closed, every state has one
  for (const state of ['off', 'ing', 'on', 'error', 'ks', 'cpa']) {
    const [o, d] = await Promise.all(['stuck', 'maybe'].map(async (net) => Object.assign(new (await drawing(lang, 'Tray'))(), { props: { state, net } })));
    assert.equal(buttons(TRAY, o.renderVals()).some(([text]) => text === say.unblock), state === 'ks', `${lang}, the design's panel in ${state}, open`);
    await press(d, TRAY, 'unblock'); assert.equal(d.renderVals().S.nb, 'hide', `${lang}, the design's panel in ${state}: pressed`);
  }

  // the scheme on Routes: its line past the VPN is there where the service says that traffic goes beside it, and only there
  {
    const r = new (liveRoutes(await drawing(lang, 'Routes')))(), cls = () => r.renderVals().schCls, GONE = { state: 'off', server: '', gone: true };
    const why = ['', 'no_server_answers', 'auth_rejected', 'offline'];
    // the firewall refuses: without an attempt (off, error), or during one
    const stuck = (field, idle) => STUCK.filter(([of]) => ['off', 'error'].includes(of) === idle).map(([of, error]) => status(of, null, { error, ...field }));
    const line = [status('off'), ...why.map((error) => status('error', null, { error })), OPEN(), CANNOT, status('connected', null, { route: 'bypass' }), status('error', { state: 'found', held: false }, { error: 'no_server_answers' }),
      ...stuck(OPEN_YET, true)];
    const shut = [GONE, ...['kill_switch', 'no_subscription', ...why].map((error) => status('blocked', null, { error })), ...why.flatMap((error) => ['connecting', 'reconnecting'].map((of) => status(of, null, { error }))),
      status('blocked', { state: 'found' }), status('reconnecting', { state: 'passed' }), status('connecting', null, { route: 'bypass' }), status('a_state_of_later'),
      ...stuck(OPEN_YET, false), ...stuck(PERHAPS, true), ...stuck(PERHAPS, false)];
    for (const [list, want] of [[line, 'idle'], [shut, 'idle shut'], [[status('connected')], '']]) for (const s of list) { r.status(s); assert.equal(cls(), want, `${lang}, the scheme on Routes: ${JSON.stringify(s)}`); }
    // the service does not answer when the screen opens, and goes away later
    r.mounted = none; answer = { status: refuse('service_down') }; r.componentDidMount(); await settle(); assert.equal(cls(), 'idle shut', `${lang}, the scheme on Routes: no service`);
    r.status(status('off')); for (const f of events['mg://service'].slice(-1)) f({ payload: { up: false } }); assert.equal(cls(), 'idle shut', `${lang}, the scheme on Routes: the service went away`);
    r.componentWillUnmount(); answer = {};
  }

  // the strip on the other screens: all of it is its name; the link's own name has no time, or a reader says it every second
  for (const [name, live] of Object.entries({ Routes: liveRoutes, Diag: liveDiag, Settings: liveSettings, Bypass: liveBypass, RoutesBypass: liveRoutesBypass })) {
    const r = new (live(await drawing(lang, name)))(), html = read(lang, name + '.html'), nb = () => r.renderVals().nb, where = `${lang}, the strip on ${name}`;
    const strip = cut(html);
    assert.equal(nb().on, false, `${where}: it is there with the network closed`); assert.equal(seen(strip, r.renderVals()).trim(), '', `${where}: drawn with the network closed`);
    r.status(OPEN()); const one = nb();
    assert.deepEqual([one.on, one.l, one.t, fill(seen(strip, r.renderVals()).replace(/<button[\s\S]*/, ''), r.renderVals())], [true, digits(one.a + '4:32' + one.z), '4:32', (one.a + '4:32' + one.z).trim()], where);
    mock.timers.tick(1000); assert.deepEqual([nb().t, nb().w, /[\d۰-۹]/.test(one.w), one.a.startsWith(one.w)], ['4:31', one.w, false, true], `${where}: a second later, and the name of its link`);
    r.status(CANNOT); const no = nb(), press1 = () => buttons(strip, r.renderVals()).length;
    assert.deepEqual([no.on, no.t, no.l, no.w === one.w, press1()], [true, '', no.w, false, 1], `${where}: the network does not close, and it counts on`);
    // without a sign-in: the same words, a press on them leads to Home as before; Home's "Unblock internet" only where
    // the network may be closed
    for (const [of, error] of STUCK) {
      const s = status(of, null, { error, ...PERHAPS });
      for (const [field, word] of [[PERHAPS, say.unblock], [OPEN_YET, '']]) {
        r.status(status(of, null, { error, ...field })); const html = seen(strip, r.renderVals());
        assert.deepEqual([nb().on, nb().l, nb().w, fill(html, r.renderVals()), press1(), html.includes('<a class="nb-m" href="Main.dc.html"')], [true, no.l, no.w, no.l + word, word ? 1 : 0, true], `${where}: ${JSON.stringify(field)} in ${of} ${error}`);
      }
      r.status(status(of, null, { error })); assert.equal(nb().on, false, `${where}: ${of} ${error}, closed again`);
      r.status(s); await lift((how) => press(r, strip, 'unblock', how), s, `${where}, ${of} ${error}`); assert.equal(nb().on, false, `${where}: ${of} ${error}, the network is let go, and the strip stays`);
    }
    r.status(CANNOT);
    answer = { 'portal.close': status('reconnecting', { state: 'closed' }) }; calls = [];
    await press(r, strip, 'shut'); assert.deepEqual([calls, nb().on], [['portal.close'], false], `${where}: "Close now"`);
    r.status(OPEN()); answer = { 'portal.close': refuse('timeout'), status: OPEN(60) }; calls = [];
    await press(r, strip, 'shut'); assert.deepEqual([calls, nb().t], [['portal.close', 'status'], '1:00'], `${where}: "Close now", refused`);
    r.status(OPEN()); r.componentWillUnmount(); mock.timers.tick(3000); assert.equal(r.state.netLeft, 272, `${where}: the screen was left, and it counts on`);
    r.status(OPEN()); mock.timers.tick(3000); assert.equal(r.state.netLeft, 272, `${where}: the screen was left, and a late answer starts the count again`);
    assert.match(strip, /<div class="nb" role="group" aria-label="\{\{nb\.l\}\}"><a class="nb-m" href="Main\.dc\.html" aria-label="\{\{nb\.w\}\}">/, `${where}: the names, or where a press on it leads`);
    assert.ok(!strip.includes('title='), `${where}: a hint nobody agreed on`);
  }
}
// the bypass screens hear of it from their own store
{
  document.documentElement.lang = 'en';
  answer = { status: status('off'), 'bypass.get': refuse('unsupported'), 'routes.get': {} };
  const Bypass = liveBypass(await drawing('en', 'Bypass'));
  const b = new Bypass(); b.componentDidMount(); await settle();
  const tell = (event, payload) => events[event].forEach((f) => f({ event, payload })), on = () => b.renderVals().nb.on;
  assert.equal(on(), false); tell('mg://status', OPEN()); assert.equal(on(), true, 'the bypass screen does not hear that the network is open');
  const later = new Bypass(); later.componentDidMount(); assert.equal(later.renderVals().nb.on, true, 'the bypass screen opened later does not know that the network is open'); later.componentWillUnmount();
  for (const [field, x] of [[OPEN_YET, ''], [PERHAPS, SAY.en.unblock]]) { tell('mg://status', { ...status('off'), ...field }); assert.deepEqual([on(), b.renderVals().nb.x], [true, x], 'the bypass screen does not hear that the network does not close'); }
  tell('mg://service', { up: false }); assert.equal(on(), false, 'the service is gone, the strip counts on'); b.componentWillUnmount();
}
assert.deepEqual(lost, [], 'a failure nobody took');
console.log('portal: every state has its card and every button its action in 5 languages, an open network is shown over everything and leaves the form for a subscription working, the browser opens after it and once more by itself; a network that does not close is told everywhere, with "Unblock internet" only where it may be closed');
