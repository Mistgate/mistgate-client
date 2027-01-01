// What this checks: this PC's clock is wrong (docs/ipc.md, `clock_off_s`), in every language. Home's card in place of the
// reason, by the sign and the size; what goes before it (no internet, a sign-in, the blocked network, an ended subscription);
// its two buttons; the clock set in Windows, seen when the window has the focus back: one connect after "Set the time", plain "off"
// without it; the focus; the tray with its hint; the row on Diagnostics and "What to do"; the certificate, which is named
// nowhere. And whose answer counts when an event has overtaken it. It runs the app's own code (ui/src/live*.ts over the
// design's logic) against a stand-in of the service. Run: node --experimental-strip-types tools/check-clock.mjs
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
const none = () => {}, kept = {};
const page = {}; // what listens to the window
globalThis.document = { documentElement: { lang: 'en' }, hidden: true, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [] };
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); } };
let answer = {}, calls = [];
const events = {}, handlers = [];
globalThis.window = { addEventListener: (type, f) => { (page[type] ??= []).push(f); }, removeEventListener: (type, f) => { page[type] = (page[type] ?? []).filter((x) => x !== f); }, dispatchEvent: none, setInterval: none, setTimeout: (f, ms) => globalThis.setTimeout(f, ms), clearInterval: none, clearTimeout: (t) => clearTimeout(t), __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
    calls.push([name, a?.params ?? a]);
    return typeof give === 'function' ? give(a?.params ?? a) : give ?? { subs: [sub], mode: 'vpn' };
  },
} };
const tick = () => new Promise((r) => setTimeout(r, 60));
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise(setImmediate); };
const refuse = (code) => () => { throw { code }; };

const { diagDot, liveHome } = await import('../src/live.ts');
const { liveTray, startTrayIcon } = await import('../src/live-tray.ts');
const { liveDiag } = await import('../src/live-diag.ts');
const { liveSettings } = await import('../src/live-settings.ts');
const { liveBypass } = await import('../src/live-bypass.ts');
const { startNotify } = await import('../src/live-notify.ts');
const { words } = await import('../src/live-i18n.ts');
const { what } = await import('../src/what.ts');
const { clockSet, hearClock } = await import('../src/live-clock.ts');

const sec = () => Math.floor(Date.now() / 1000), H = 3600, DAY = 24 * H;
const sub = { id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: sec(), expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0,
  servers: [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }, { id: 's2', name: 'Oz', protocol: 'awg' }] };
let since = sec() - 1000; // each session has its own beginning
const status = (state, more) => ({ state, step: '', since_unix: ++since, server: 'Narnia', server_id: 's1', protocol: 'hysteria2', error: '', ...more });
const CERT = 'cert_rejected', OFF = -3 * H;
const wrong = (state = 'error', more) => status(state, { error: CERT, clock_off_s: OFF, ...more });
const right = ({ clock_off_s, ...s }, more) => ({ ...s, ...more }); // the same failure, and the clock is set
const ended = (open = true, failed = true) => ({ pause: { state: 'ended', until_unix: sec() - 60, open, ...(failed ? { failed } : {}) } });

// ---- the words, as approved (ru, en) or written for the owner to see (zh, fa, tr). The Farsi digits are put in when it is drawn
const SAY = {
  ru: { behind: 'Похоже, часы компьютера отстают', ahead: 'Похоже, часы компьютера спешат', line: 'Разница {t}. Из-за этого VPN может не подключаться', t: ['3 часа', '2 дня'], time: 'Настроить время', again: 'Повторить', tray: 'Проверьте часы компьютера', row: ['Часы компьютера', 'Идут верно', 'Отстают на {t}', 'Спешат на {t}', 'Не удалось проверить'] },
  en: { behind: 'Your PC’s clock seems to be behind', ahead: 'Your PC’s clock seems to be ahead', line: 'It’s off by {t}. That can keep the VPN from connecting', t: ['3 hours', '2 days'], time: 'Set the time', again: 'Try again', tray: 'Check your PC’s clock', row: ['PC clock', 'Correct', '{t} behind', '{t} ahead', 'Couldn’t check'] },
  zh: { behind: '电脑时钟似乎慢了', ahead: '电脑时钟似乎快了', line: '相差{t}。VPN 可能因此无法连接', t: ['3小时', '2天'], time: '设置时间', again: '重试', tray: '请检查电脑时钟', row: ['电脑时钟', '准确', '慢了{t}', '快了{t}', '无法检查'] },
  fa: { behind: 'به نظر می‌رسد ساعت رایانه عقب است', ahead: 'به نظر می‌رسد ساعت رایانه جلو است', line: 'اختلاف {t} است. ممکن است VPN به همین دلیل وصل نشود', t: ['3 ساعت', '2 روز'], time: 'تنظیم زمان', again: 'تلاش دوباره', tray: 'ساعت رایانه را بررسی کنید', row: ['ساعت رایانه', 'درست است', '{t} عقب است', '{t} جلو است', 'بررسی نشد'] },
  tr: { behind: 'Bilgisayarın saati geri kalmış görünüyor', ahead: 'Bilgisayarın saati ileri gitmiş görünüyor', line: 'Fark {t}. VPN bu yüzden bağlanamayabilir', t: ['3 saat', '2 gün'], time: 'Saati ayarla', again: 'Tekrar dene', tray: 'Bilgisayarın saatini denetleyin', row: ['Bilgisayarın saati', 'Doğru', '{t} geri', '{t} ileri', 'Denetlenemedi'] },
};

// ---- a screen as a person sees it (as in check-pause.mjs): its template with the parts that hold and the holes filled
const at = (v, path) => path.trim().split('.').reduce((x, key) => x?.[key], v);
const seen = (html, v) => {
  for (let was; was !== html;) {
    was = html;
    html = html.replace(/<sc-if value="\{\{([^}]*)\}\}"[^>]*>((?:(?!<\/?sc-if)[\s\S])*)<\/sc-if>/g, (_, path, inside) => (at(v, path) ? inside : ''));
  }
  const hide = (part, path) => (at(v, path) === 'hide' ? '' : part);
  return html.replace(/<div class="acts \{\{([^}]*)\}\}">[\s\S]*?<\/div>/g, hide).replace(/<div class="fy-strip \{\{([^}]*)\}\}">[\s\S]*?<\/div><\/div>/g, hide)
    .replace(/<div class="fy-hint[^"]*\{\{([^}]*)\}\}"[^>]*>[\s\S]*?<\/div>/g, hide).replace(/<button class="[^"]*\{\{([^}]*)\}\}"[^>]*>[\s\S]*?<\/button>/g, hide).replace(/<small class="\{\{([^}]*)\}\}">[\s\S]*?<\/small>/g, hide);
};
const text = (html, v) => html.replace(/<[^>]*>/g, ' ').replace(/\{\{([^}]*)\}\}/g, (_, path) => at(v, path) ?? '').replace(/[\s\u200f]+/g, ' ').trim();
const buttons = (html, v) => [...seen(html, v).matchAll(/<button([^>]*)>([\s\S]*?)<\/button>/g)].map(([, a, inside]) => [text(inside, v), at(v, a.match(/ onClick="\{\{([^}]*)\}\}"/)?.[1] ?? 'none')]);
const read = (lang, file) => readFileSync(new URL(`../src/screens/${lang}/${file}`, import.meta.url), 'utf8');
const drawing = async (lang, name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(lang, name + '.logic.js')
  .replace(/^import .*$/m, 'class DCLogic { state = {}; constructor(props = {}) { this.props = props; } setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }').replace('this.mxBoot();', '')))).default;
const asks = () => calls.filter(([c]) => ['connect', 'disconnect', 'open_time_settings', 'status'].includes(c)).map(([c, p]) => (c === 'connect' ? `connect ${p.server}` : c));
const did = () => asks().filter((c) => c !== 'status');
const plain = (x) => String(x).replace(/[\s\u200f]+/g, ' ').trim();

for (const lang of Object.keys(SAY)) {
  document.documentElement.lang = lang;
  const say = SAY[lang], MAIN = read(lang, 'Main.html'), TRAY = read(lang, 'Tray.html');
  const Home = liveHome(await drawing(lang, 'Main')), Tray = liveTray(await drawing(lang, 'Tray'));
  const knows = { pause: refuse('bad_params'), 'settings.get': { kill_switch: 'while', mode: 'vpn' }, 'subs.list': { subs: [sub] } };
  const make = async (Kind, s, list = [sub]) => {
    const x = Kind === Home ? Object.assign(new Home(), { pingNodes: none }) : Object.assign(new Tray(), { subs: list });
    if (Kind === Home) { Object.assign(x.state, { liveSub: 'u1', sel: 'auto' }); x.applySubs(list); }
    x.apply(status('off')); answer = { ...knows }; await settle(); if (s) x.apply(s); calls = [];
    return x;
  };
  const html = (x) => (x instanceof Home ? MAIN : TRAY), shows = (x) => { const v = x.renderVals(); return text(seen(html(x), v), v); }, has = (x, w) => shows(x).includes(plain(w));
  const press = async (x, word, how = { detail: 1 }) => {
    const all = buttons(html(x), x.renderVals()).filter(([t]) => t === word); assert.equal(all.length, 1, `${lang}: "${word}" is there ${all.length} times`);
    assert.equal(typeof all[0][1], 'function', `${lang}: "${word}" does nothing`); all[0][1](how); await settle();
  };
  const line = (n) => say.line.replace('{t}', say.t[n]), title = (s) => make(Home, s).then((x) => { x.count(false); return x.renderVals().csT; });
  const CERTT = await title(status('error', { error: CERT })), REC = await title(status('reconnecting')), LABEL = async (s) => (await make(Home, s)).renderVals().pwLabel;
  const STOP = await LABEL(status('connecting', { step: 'resolve' })), GO = await LABEL(status('error', { error: 'tunnel_failed' }));

  // ---- Home: the card by the sign and the size, whatever the reason, and the certificate is not named
  for (const [off, head, n] of [[OFF, say.behind, 0], [3 * H, say.ahead, 0], [-2 * DAY, say.behind, 1], [2 * DAY, say.ahead, 1]]) for (const state of ['error', 'reconnecting']) {
    const h = await make(Home, wrong(state, { clock_off_s: off })), v = h.renderVals(), it = `${lang}, ${state}, ${off} s`;
    assert.deepEqual([v.csT, plain(v.csS), v.csTone, v.fl.pc, v.fl.pcI], [head, line(n), 'warn', 'bad', 'clock'], `${it}: the card`);
    assert.ok(has(h, head) && has(h, line(n)) && has(h, say.time) && has(h, say.again), `${it}: it is not drawn`);
    assert.equal(v.pwLabel, state === 'error' ? GO : STOP, `${it}: the name of the big button`);
    assert.equal(v.rdDiag, 'hide', `${it}: the dot at Diagnostics`);
  }
  for (const error of ['no_server_answers', 'server_not_found', 'verify_failed', 'tunnel_failed', 'no_ipv6', 'another_code']) {
    const s = wrong('error', { error }), h = await make(Home, s); assert.equal(h.renderVals().csT, say.behind, `${lang}: the clock with ${error}`); assert.equal(diagDot(null, s), 'hide', `${lang}: the dot at Diagnostics with ${error}`);
  }
  for (const resync of ['running', 'changed', 'same']) assert.equal(await title(wrong('reconnecting', { resync })), say.behind, `${lang}: the clock, the subscription ${resync}`);
  assert.equal(await title(wrong('error', { resync: 'running', error: 'no_server_answers' })), say.behind);
  { const h = await make(Home, wrong('error', { whitelist_hint: true })), wl = { ...sub, servers: [...sub.servers, { id: 'w1', name: 'Emergency', protocol: 'dnstt', purpose: 'whitelist' }] }; h.applySubs([wl]);
    assert.equal(h.renderVals().wl.hint, false, `${lang}: "servers don't answer" beside the clock`); h.apply(status('error', { error: 'no_server_answers', whitelist_hint: true })); assert.equal(h.renderVals().wl.hint, true, `${lang}: the hint of the channel is gone for good`); }
  // what goes before it
  for (const s of [status('error', { error: 'offline' }), status('reconnecting', { error: 'offline' }), status('blocked', { error: 'kill_switch' }), status('error', { error: 'no_subscription' }), status('connecting', { step: 'resolve' }), status('connected'), status('off')]) {
    const h = await make(Home, s), was = h.renderVals().csT; h.apply({ ...s, clock_off_s: OFF }); assert.equal(h.renderVals().csT, was, `${lang}: the clock hides ${s.state} ${s.error}`); assert.equal(has(h, say.behind), false); h.count(false);
  }
  for (const [state, held, cs] of [['found', true, 'cpa'], ['found', false, 'cpe'], ['closed', true, 'cpd'], ['open', true, 'cpb'], ['passed', true, 'cpc']]) {
    const h = await make(Home, wrong('reconnecting', { portal: { state, held, found_unix: sec(), until_unix: sec() + 200 } })); h.renderVals(); assert.equal(h.cs, cs, `${lang}: the clock hides the sign-in (${state})`); h.count(false);
  }
  assert.equal((await make(Home, wrong('error', { route: 'bypass' }))).renderVals().csT, '', `${lang}: the clock in the bypass`);
  // after a pause: its line stays under the card, and the code of before does not come up with the next attempt
  for (const open of [true, false]) {
    const h = await make(Home, status('reconnecting', { error: CERT, ...ended(open) })); h.apply(wrong('reconnecting', ended(open)));
    let v = h.renderVals(); assert.deepEqual([v.csT, !!v.fl.note, v.pwLabel], [say.behind, true, open ? GO : STOP], `${lang}: the clock after a pause, open: ${open}`);
    answer = { ...knows, connect: status('connecting', { step: 'resolve' }), disconnect: status('off') }; calls = []; v.toggle({ detail: 1 }); await settle(); assert.deepEqual(did(), [open ? 'connect auto' : 'disconnect'], `${lang}: the big button after a pause, open: ${open}`);
    h.apply(wrong('reconnecting', ended(open))); h.apply(status('connecting', { step: 'resolve', ...ended(open) })); assert.equal(h.renderVals().csT, REC, `${lang}: an attempt after the clock's card names a reason`);
    const s = wrong('reconnecting', ended(open)); h.apply(s); h.apply(right(s)); assert.equal(h.renderVals().csT, REC, `${lang}: the clock is set after a pause, and the certificate comes up`);
    h.apply(right(s, { step: 'verify' })); assert.equal(h.renderVals().csT, REC); h.apply(right(s)); assert.equal(h.renderVals().csT, open ? CERTT : REC, `${lang}: with the right clock the reason is hidden`);
  }

  // ---- its buttons: "Try again" connects in both states; the big one does what it does without the card
  for (const state of ['error', 'reconnecting']) {
    let h = await make(Home, wrong(state)), it = `${lang}, ${state}`; h.setState({ sel: 's2' });
    let give; answer = { ...knows, connect: () => new Promise((yes) => { give = yes; }) };
    await press(h, say.again, { detail: 1 }); assert.deepEqual(did(), ['connect s2'], `${it}: "${say.again}"`); assert.equal(has(h, say.behind), false, `${it}: the card stays after "${say.again}"`);
    // in `reconnecting` the state stays, and the clock with it: the person's own attempt is shown
    const s = wrong('reconnecting'); give(s); await settle(); assert.equal(has(h, say.behind), false, `${it}: the answer brings the card back`);
    for (const step of ['resolve', 'handshake']) { h.apply({ ...s, step }); assert.deepEqual([has(h, say.behind), h.renderVals().csT], [false, REC], `${it}: the card over an attempt of ours`); }
    h.apply(s); assert.ok(has(h, say.behind), `${it}: our attempt has failed, and the card is not back`);
    h.apply({ ...s, step: 'resolve' }); assert.ok(has(h, say.behind), `${it}: the card goes with each attempt of the service`);
    h = await make(Home, wrong(state)); answer = { ...knows, connect: status('connecting', { step: 'resolve' }), disconnect: status('off') };
    h.renderVals().toggle({ detail: 1 }); await settle(); assert.deepEqual(did(), [state === 'error' ? 'connect auto' : 'disconnect'], `${it}: the big button`);
    h = await make(Home, wrong(state)); await press(h, say.time, { detail: 2 }); assert.deepEqual(did(), [], `${it}: the second half of a double click`);
    await press(h, say.time); assert.deepEqual(did(), ['open_time_settings'], `${it}: "${say.time}"`); assert.ok(has(h, say.behind), `${it}: the card goes with "${say.time}"`);
  }
  { // held closed after a refusal: the service says `reconnecting` before the first step, and that is our attempt
    const h = await make(Home, status('blocked', { error: CERT, clock_off_s: OFF })); let give; answer = { ...knows, connect: () => new Promise((yes) => { give = yes; }) }; h.renderVals().toggle({ detail: 1 }); await settle();
    const s = wrong('reconnecting', { error: '' }); h.apply(s); assert.equal(has(h, say.behind), false, `${lang}: the card over an attempt that begins`); h.apply({ ...s, step: 'resolve' }); give(s); await settle(); assert.equal(has(h, say.behind), false, `${lang}: the card, and our attempt runs`);
  }

  // ---- the clock is set: seen when the window has the focus back, and asked for only while the card is on the screen
  const home = async (s) => { const h = await make(Home, s); answer = { ...knows, take_link: () => '', status: s, connect: status('connecting', { step: 'resolve' }) }; page.focus = []; h.componentDidMount(); await settle(); calls = []; return h; };
  const focus = async () => { (page.focus ?? []).forEach((f) => f()); await settle(); };
  for (const state of ['error', 'reconnecting']) for (const pressed of [true, false]) {
    const s = wrong(state), h = await home(s), it = `${lang}, ${state}, "${say.time}" ${pressed ? '' : 'not '}pressed`;
    if (pressed) await press(h, say.time);
    calls = []; await focus(); assert.deepEqual(asks(), ['status'], `${it}: the window has the focus back`); assert.ok(has(h, say.behind), `${it}: the clock is still wrong`);
    answer.status = right(s); calls = []; await focus();
    if (state === 'reconnecting') assert.deepEqual([did(), h.renderVals().csT], [[], REC], `${it}: the service goes on by itself`);
    else if (pressed) { assert.deepEqual(did(), ['connect auto'], `${it}: it connects once`); assert.equal(h.live.state, 'connecting'); }
    else { const v = h.renderVals(); assert.deepEqual([did(), v.csT, v.offOk, v.rdDiag], [[], '', true, 'hide'], `${it}: plain "off"`); assert.equal(diagDot(null, right(s, { error: 'no_server_answers' })), '', `${it}: another failure has no dot`); }
    calls = []; await focus(); assert.deepEqual(asks(), [], `${it}: asked again without the card`);
    // the next failure has the reason of its own, and connects nobody
    if (state === 'error') { h.apply(status('connecting', { step: 'resolve' })); h.apply(status('error', { error: CERT })); assert.deepEqual([did(), h.renderVals().csT], [[], CERTT], `${it}: the next failure`); }
    h.apply(wrong(state)); calls = []; h.componentWillUnmount(); await focus(); assert.deepEqual(asks(), [], `${it}: another screen is open`); h.count(false);
  }
  { // pressed, and VPN was switched off or came up since: nobody is waiting any more
    for (const then of ['off', 'connected']) { const s = wrong(), h = await home(s); await press(h, say.time); h.apply(status(then)); const s2 = wrong(); h.apply(s2); h.apply(right(s2)); await settle(); assert.deepEqual(did().slice(1), [], `${lang}: a connect of its own after ${then}`); h.componentWillUnmount(); h.count(false); }
    // Windows did not open its settings
    const s = wrong(), h = await home(s); answer.open_time_settings = refuse('failed'); await press(h, say.time); h.apply(right(s)); await settle(); assert.deepEqual(did().slice(1), [], `${lang}: a connect though no settings were opened`); h.componentWillUnmount(); h.count(false);
    // Windows is slow to open them: the clock is right before it has answered, and its late answer asks for nothing more
    { let opened; const s1 = wrong(), x = await home(s1); answer.open_time_settings = () => new Promise((yes) => { opened = yes; }); await press(x, say.time); x.apply(right(s1)); await settle(); assert.deepEqual(did().slice(1), ['connect auto'], `${lang}: no connect, the settings are slow to open`);
      opened(); await settle(); x.apply(status('error', { error: 'tunnel_failed' })); const s2 = wrong('error', { since_unix: sec() + 9 }); x.apply(s2); calls = []; x.apply(right(s2)); await settle(); assert.deepEqual(did(), [], `${lang}: a connect of its own after the late answer`); x.componentWillUnmount(); x.count(false); }
    // the next attempt failed for a reason of its own, and the clock is as wrong as it was: the reason is shown, and nobody is connected
    for (const state of ['error', 'reconnecting', 'blocked']) for (const error of ['auth_rejected', 'no_subscription']) for (const pressed of [true, false]) {
      const s1 = wrong('reconnecting'), x = await home(s1), it = `${lang}, ${state} ${error}, "${say.time}" ${pressed ? '' : 'not '}pressed`; if (pressed) await press(x, say.time);
      x.apply({ ...s1, step: 'resolve' }); const s2 = status(state, { error }); x.apply(s2); await settle(); const v = x.renderVals();
      const y = await make(Home, null); y.apply(s2); assert.deepEqual([did().filter((c) => c !== 'open_time_settings'), v.csT, v.pwLabel], [[], y.renderVals().csT, y.renderVals().pwLabel], `${it}: shown as any such failure`);
      if (error === 'auth_rejected') assert.ok(v.csT, `${it}: the reason is there`); assert.equal(clockSet(s2), false, `${it}: the clock is not set`);
      x.componentWillUnmount(); x.count(false); y.count(false);
    }
    // pressed, then a failure of another kind: a clock that is found wrong and set later connects nobody for that press
    { const s1 = wrong(), x = await home(s1); await press(x, say.time); x.apply(status('error', { error: 'auth_rejected' })); const s3 = wrong('error', { since_unix: sec() + 9 }); x.apply(s3); x.apply(right(s3)); await settle(); assert.deepEqual(did().slice(1), [], `${lang}: a connect for a press of before another failure`); x.componentWillUnmount(); x.count(false); }
    // the dot does not come up with the reason of before
    { const e = wrong('error', { error: 'no_server_answers' }), x = await make(Home, e); x.apply(right(e)); assert.equal(x.renderVals().rdDiag, 'hide', `${lang}: the dot at Diagnostics, the clock is set`); }
    // a sign-in goes first, also then
    const p = wrong(), g = await home(p); await press(g, say.time); g.apply(right(p, { portal: { state: 'found', held: true, found_unix: sec() } })); await settle(); g.renderVals(); assert.deepEqual([did().slice(1), g.cs], [[], 'cpa'], `${lang}: a connect over the sign-in`); g.componentWillUnmount(); g.count(false);
    // Home is opened again: what was pressed on the one before still counts
    const q = wrong(), a = await home(q); await press(a, say.time); a.componentWillUnmount(); const b = Object.assign(new Home(), { pingNodes: none }); b.applySubs([sub]); b.apply(q); await settle(); calls = []; answer.connect = status('connecting', { step: 'resolve' }); b.apply(right(q)); await settle(); assert.deepEqual(did(), ['connect auto'], `${lang}: Home was opened again`); b.count(false); a.count(false);
  }
  // the focus: it stays on "Set the time"; with the card gone it goes to the power button, and from elsewhere it is not taken
  for (const [name, go, left] of [['the clock is set', (h, s) => h.apply(right(s)), true], ['"Try again"', (h) => press(h, say.again), true], ['it is still wrong', (h, s) => h.apply({ ...s }), false], ['"Set the time"', (h) => press(h, say.time), false]]) for (const on of [true, false]) {
    const s = wrong(), h = await make(Home, s); answer = { ...knows, connect: status('connecting', { step: 'resolve' }) }; let to = '';
    document.activeElement = { closest: (q) => (on && q.includes('.fw-b') && !q.includes('.pz-on') ? {} : null) }; document.querySelector = (q) => (q === '.pw' ? { focus: () => { to = 'power'; } } : null);
    await go(h, s); await tick(); assert.equal(to, on && left ? 'power' : '', `${lang}: the focus, ${name}, from ${on ? 'the card' : 'elsewhere'}`); document.activeElement = undefined; document.querySelector = () => null;
  }
  // a clock far ahead ends every subscription: the time as it is decides, and the card is seen
  { const paid = [{ ...sub, expire_unix: sec() + 20 * DAY - 400 * DAY }], h = await make(Home, status('off'), paid); assert.equal(h.renderVals().isExpired, true); h.apply(wrong('error', { clock_off_s: 400 * DAY }));
    assert.deepEqual([h.renderVals().isExpired, h.renderVals().csT], [false, say.ahead], `${lang}: a clock 400 days ahead has ended the subscription`); assert.ok(plain(h.renderVals().sub.tV).includes('20'), `${lang}: its days`);
    h.apply(status('connecting', { step: 'resolve' })); assert.equal(h.renderVals().isExpired, false, `${lang}: it ends with each attempt`); h.apply(status('connected')); assert.equal(h.renderVals().isExpired, true); h.count(false); }

  // ---- the tray: the reason, the big button as it was, the way to Diagnostics; after a pause; the clock is set
  for (const state of ['error', 'reconnecting']) {
    const s = wrong(state), t = await make(Tray, s), v = t.renderVals(), it = `${lang}, the tray, ${state}`, tries = (await make(Tray, right(s, { error: '', since_unix: 1 }))).renderVals();
    t.apply(s); assert.deepEqual([v.tsR, v.H.t, v.H.s], ['error', say.tray, ''], `${it}: the card`); assert.ok(has(t, say.tray));
    if (state === 'reconnecting') assert.equal(v.orbLabel, tries.orbLabel, `${it}: the name of the big button`); else assert.equal(plain(v.orbLabel), say.again, `${it}: the name of the big button`);
    answer = { ...knows, connect: status('connecting') }; calls = []; v.toggle({ detail: 1 }); await settle(); assert.deepEqual(did(), [state === 'error' ? 'connect auto' : 'disconnect'], `${it}: the big button`);
    t.apply(s); calls = []; t.onClick({ target: { closest: (q) => (q.includes('.pri') ? {} : null) } }); await settle(); assert.deepEqual(calls.filter(([c]) => c === 'show_main').map(([, a]) => a.screen), ['Diag'], `${it}: "Check network"`);
    t.apply(right(s)); assert.deepEqual([t.renderVals().tsR, has(t, say.tray), has(t, CERTT)], [state === 'error' ? 'off' : 'ing', false, false], `${it}: the clock is set`);
  }
  { const t = await make(Tray, wrong('reconnecting', ended())), v = t.renderVals(), p = (await make(Tray, status('reconnecting', { error: CERT, ...ended() }))).renderVals(); assert.deepEqual([v.tsR, v.H.t, v.H.k, v.H.s, v.orbLabel], ['error', say.tray, p.H.k, p.H.s, p.orbLabel], `${lang}: the tray after a pause`); }
  { const t = await make(Tray, wrong('error')); answer = { ...knows, connect: () => new Promise(none) }; t.renderVals().toggle({ detail: 1 }); await settle(); const s = wrong('reconnecting', { error: '' }); t.apply(s); t.apply({ ...s, step: 'resolve' }); assert.equal(t.renderVals().tsR, 'ing', `${lang}: the tray's own attempt under the clock's words`); t.apply(wrong('reconnecting')); assert.equal(t.renderVals().tsR, 'error'); }
  { const t = await make(Tray, wrong('error', { route: 'bypass' })); assert.equal(has(t, say.tray), false, `${lang}: the tray in the bypass`); }
  let shown = {}; events['mg://status'] = []; events['mg://service'] = [];
  Object.assign(globalThis, { matchMedia: () => ({ matches: false }), Image: class { set src(x) { this.svg = decodeURIComponent(x); } async decode() {} } });
  document.createElement = () => { let svg; return { getContext: () => ({ drawImage: (img) => { svg = img.svg; }, getImageData: () => ({ data: [svg] }) }) }; };
  answer = { status: status('off'), tray_state: (a) => { shown = { tip: plain(a.tooltip), svg: String(a.rgba[0]) }; } };
  startTrayIcon(await drawing(lang, 'Tray')); await settle(); const idle = shown;
  const icon = async (s) => { events['mg://status'].forEach((f) => f({ payload: s })); await settle(); return shown; };
  const red = await icon(status('error', { error: CERT }));
  for (const s of [wrong('error'), wrong('reconnecting'), wrong('reconnecting', ended())]) assert.deepEqual(await icon(s), { tip: 'Mistgate · ' + say.tray, svg: red.svg }, `${lang}: the icon and its hint, ${s.state}`);
  { const s = wrong(); await icon(s); assert.deepEqual(await icon(right(s)), idle, `${lang}: the icon with the clock set`); assert.equal((await icon(status('blocked', { error: CERT, clock_off_s: OFF }))).tip.includes(say.tray), false); }
  // the service goes away while an answer is on its way: the answer is of before
  { let tell; answer.status = () => new Promise((yes) => { tell = yes; }); events['mg://service'].at(-1)({ payload: { up: true } }); await settle(); events['mg://service'].at(-1)({ payload: { up: false } }); await settle(); const down = shown.tip; tell(status('connected')); await settle(); assert.equal(shown.tip, down, `${lang}: the icon says "connected", and the service is gone`); answer.status = status('off'); }
  delete document.createElement;

  // ---- Diagnostics: the row, and "What to do" says what Home does
  document.querySelectorAll = () => [];
  const D = new (liveDiag(await drawing(lang, 'Diag')))();
  D.renderVals(); // (the samples are read when it is opened)
  answer = { ...knows, status: status('off'), 'diag.get': { state: 'idle', step: 0, result: null }, 'log.get': { lines: [], entries: [] } }; globalThis.requestAnimationFrame = none; globalThis.Node = { TEXT_NODE: 3 };
  const every = globalThis.setInterval; globalThis.setInterval = () => 0; D.mounted(); globalThis.setInterval = every; await settle();
  const result = (more) => ({ at_unix: sec() - 60, sub: 'u1', network: { kind: 'wifi' }, servers: sub.servers.map((x) => ({ ...x, verdict: 'ok', reason: '', rtt_ms: 20 })), route: { verdict: 'ok', hop: 0, total: 9 }, udp: { verdict: 'ok' }, nat: { verdict: 'open' }, dns: { verdict: 'ok', checked: 5, replaced: 0 }, foreign: { verdict: 'ok', total: 8, open: 8 }, ...more });
  const row = (more) => { const all = D.findings(result(more)).filter((x) => x.kind === 'net'); return all.find((x) => x.is === 'clock') && [all[0].name, all[0].v, plain(all[0].alt), all[0].meta, all[0].g]; };
  const fill = (i, n) => say.row[i].replace('{t}', say.t[n]);
  assert.deepEqual(row({ clock: 'ok' }), [say.row[0], 'ok', say.row[1], '', 'clock'], `${lang}: the row, right`);
  assert.deepEqual(row({ clock: 'unknown' }), [say.row[0], 'skip', say.row[4], '', 'clock'], `${lang}: the row, not known`);
  for (const clock of ['off', undefined]) { assert.deepEqual(row({ clock, clock_off_s: OFF }), [say.row[0], 'hit', fill(2, 0), '', 'clock'], `${lang}: the row, behind`); assert.deepEqual(row({ clock, clock_off_s: 2 * DAY }), [say.row[0], 'hit', fill(3, 1), '', 'clock'], `${lang}: the row, ahead`); }
  assert.equal(row({}), undefined, `${lang}: the row with a service that says nothing`);
  const T = words().wd, card = () => { const { W } = D.renderVals(); return plain([W.t, W.s, W.b].join(' ')); }, put = (s) => { D.raw = s; D.status(s); };
  D.subs = [sub]; D.known = { diag: true, subs: true };
  const say3 = (off) => plain((off < 0 ? T.behind : T.ahead).replace('{t}', words().long(Math.abs(off))));
  for (const [name, r, s, want] of [['both', { clock: 'off', clock_off_s: OFF }, wrong(), say3(OFF)], ['the status only', { clock: 'ok' }, wrong('error', { clock_off_s: 2 * DAY }), say3(2 * DAY)], ['an older service', {}, wrong('reconnecting'), say3(OFF)]]) {
    D.applyDiag({ state: 'done', step: 5, pct: 100, error: '', result: result(r) }); put(s); assert.ok(card().includes(want), `${lang}: "What to do", ${name}: ${card()}`); assert.equal(card().includes(plain(T.cert)), false, `${lang}: "What to do" names the certificate, ${name}`);
  }
  { const s = wrong(), h = await make(Home, s); D.applyDiag({ state: 'done', step: 5, pct: 100, error: '', result: result({ clock: 'off', clock_off_s: OFF }) }); put(s); h.apply(right(s)); put(right(s)); assert.ok(!card().includes(say3(OFF)) && !card().includes(plain(T.cert)) && card().includes(plain(T.again)), `${lang}: "What to do" after the clock was set`); }
}

// ---- the VPN came up with the clock wrong, and the service takes its word back in a second event: the clock was not set
{
  const s = wrong('connected', { error: '' }); for (const x of [wrong('reconnecting'), s, right(s)]) hearClock(x);
  assert.equal(clockSet(right(s)), false, 'connected with a wrong clock');
}

// ---- what.ts: the session's word on the clock, and the clock set since
{
  const now = sec(), r = { at_unix: now - 60, sub: 'u1', servers: [{ id: 's1', verdict: 'ok', reason: '', rtt_ms: 9 }], foreign: { total: 4, open: 4 } }, bad = { ...r, clock_off_s: OFF }, prefs = { server: 'auto', portal: '', clean: true };
  const is = (s, res, more, u = sub) => { const c = what(s, u, { state: 'done', error: '', result: res }, now, { ...prefs, ...more }); return c.off ? `${c.id} ${c.off}` : c.id; };
  for (const state of ['error', 'reconnecting', 'blocked']) assert.equal(is(wrong(state), r), `clock ${OFF}`, state);
  assert.equal(is(wrong('error', { clock_off_s: 9 * H }), bad), `clock ${9 * H}`, 'the status is of now, the check of before');
  assert.equal(is(wrong(), { ...r, at_unix: now - 3 * DAY }), `clock ${OFF}`, 'with an old check');
  assert.equal(is(wrong('error', { server: 's1' }), r, { server: 's2' }), `clock ${OFF}`, 'the clock is of this PC, whatever server failed');
  assert.equal(is(wrong('error', { clock_off_s: 400 * DAY }), r, {}, { ...sub, expire_unix: now - 300 * DAY }), `clock ${400 * DAY}`, 'a clock ahead ends no subscription');
  assert.equal(is(wrong('error'), { ...r, servers: [{ id: 's1', verdict: 'down', reason: 'no_answer', rtt_ms: 0 }], foreign: { total: 4, open: 0 } }), `clock ${OFF}`, 'the time came from the internet');
  assert.equal(is(status('error', { error: CERT }), bad), `clock ${OFF}`, 'the check alone knows it');
  assert.equal(is(wrong('connected', { error: '' }), r), 'ok');
  assert.equal(is(right(wrong()), bad, { clockSet: true, clean: false }), 'old', 'the clock was set after the check');
  assert.equal(is(right(wrong()), r, { clockSet: true }), 'nothing', 'the certificate of before the clock was set');
  assert.equal(is(right(wrong()), r), 'cert', 'a certificate that is wrong');
}

// ---- whose answer counts, when an event or a later question has overtaken it
{
  document.documentElement.lang = 'en'; answer = {};
  const Home = liveHome(await drawing('en', 'Main')), h = Object.assign(new Home(), { pingNodes: none }); h.applySubs([sub]); await settle();
  // our connect was answered after an event: it is still our attempt, and a sign-in card does not cover it
  const portal = { state: 'found', held: true, found_unix: sec() }; let give; h.apply(status('blocked', { error: 'kill_switch', portal })); answer = { ...answer, connect: () => new Promise((yes) => { give = yes; }), 'settings.get': { mode: 'vpn' } };
  h.connect(); await settle(); const run = status('connecting', { step: 'resolve', portal }); h.mine = false; h.apply({ ...run, state: 'reconnecting' }); h.renderVals(); assert.equal(h.cs, 'cpa'); give(run); await settle(); h.renderVals(); assert.deepEqual([h.mine, h.cs], [true, 'rec'], 'the answer to our connect came after an event');
  // after another question only: the status of before is not drawn over the attempt
  const old = status('error', { error: 'tunnel_failed' }); h.apply(old); let ends; answer.status = () => new Promise((yes) => { ends = yes; }); h.toggle(); await settle(); h.ask('status'); await settle(); give(run); await settle(); assert.deepEqual([h.renderVals().phase, h.renderVals().csT], ['ing', ''], 'the failure of before is drawn over the attempt'); ends(run); await settle(); assert.equal(h.live, run);
  // Settings: the service's silence is said, but not over an event that came meanwhile
  const Set = liveSettings(await drawing('en', 'Settings')), s = new Set(); let no; events['mg://status'] = []; events['mg://service'] = []; answer = { ...answer, status: () => new Promise((_, n) => { no = n; }) }; s.mounted = none; s.componentDidMount(); await settle();
  events['mg://status'].at(-1)({ payload: run }); no({ code: 'timeout' }); await settle(); assert.equal(s.last.state, 'connecting', 'Settings: a late refusal goes over an event');
  events['mg://service'].at(-1)({ payload: { up: true } }); await settle(); no({ code: 'service_down' }); await settle(); assert.equal(s.last.gone, true, 'Settings: the last refusal is not heard');
  // the bypass
  const B = new (liveBypass(await drawing('en', 'Bypass')))(); const asked = []; events['mg://status'] = []; events['mg://service'] = []; answer = { status: () => new Promise((y, n) => asked.push([y, n])), 'bypass.get': { active: true, set: {}, network: {}, check: { running: false }, services: [], sites: [] }, 'settings.get': { mode: 'bypass' }, 'routes.get': {}, 'subs.list': { subs: [] } };
  B.componentDidMount?.(); await settle(); const on = () => B.renderVals(); const up = status('connected', { route: 'bypass' }); events['mg://status'].at(-1)({ payload: up }); const was = JSON.stringify(on()); asked.at(-1)[1]({ code: 'service_down' }); await settle(); assert.equal(JSON.stringify(on()), was, 'the bypass: a late refusal says that the service is gone');
  events['mg://service'].at(-1)({ payload: { up: true } }); await settle(); asked.at(-1)[1]({ code: 'service_down' }); await settle(); assert.notEqual(JSON.stringify(on()), was, 'the bypass: the last refusal is not heard');
  // it answers again, by an event or to our question alone: that is what is drawn, not the silence of before
  let drawn; B.forceUpdate = () => { drawn = JSON.stringify(on()); }; events['mg://status'].at(-1)({ payload: up }); assert.equal(drawn, was, 'the bypass: an event, and the silence is drawn');
  events['mg://service'].at(-1)({ payload: { up: true } }); await settle(); asked.at(-1)[1]({ code: 'service_down' }); await settle(); assert.notEqual(drawn, was);
  events['mg://service'].at(-1)({ payload: { up: true } }); await settle(); asked.at(-1)[0](up); await settle(); assert.equal(drawn, was, 'the bypass: an answer, and the silence is drawn');
  events['mg://service'].at(-1)({ payload: { up: true } }); await settle(); events['mg://service'].at(-1)({ payload: { up: false } }); asked.at(-1)[0](up); await settle(); assert.notEqual(drawn, was, 'the bypass: an answer from before the service stopped is drawn');
}

// ---- the notifications name no reason
{
  events['mg://status'] = []; answer = { status: status('connected'), 'subs.list': { subs: [sub] } }; calls = []; startNotify(); await settle();
  for (const s of [status('connected'), wrong('reconnecting', ended()), wrong('error')]) { events['mg://status'].forEach((f) => f({ payload: s })); await settle(); }
  for (const [, a] of calls.filter(([c]) => c === 'notify')) assert.doesNotMatch(a.title + a.body, /certificate|verify|clock/i, 'a notification names a reason');
}

console.log('clock: the card and what goes before it, its buttons, the clock set in Windows, the focus, the tray, Diagnostics and "What to do", in 5 languages; a late answer changes nothing');
process.exit(0);
