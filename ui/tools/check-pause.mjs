// What this checks: the pause (docs/ipc.md, "Pause") as a person sees it, in every language: the button only while the VPN is
// on and only with a service that knows it; the list with its end times; the question with "always"; the pause's card, its
// count and ring, the line that the internet is open only when the service says so; what each button asks of the service; the
// words after the end; the strip of the other screens and its words at midnight; the tray with its icon and hint; one
// notification for one pause; the keyboard. It runs the app's own code (ui/src/live*.ts over the design's logic) against a
// stand-in of the service. Run: node --experimental-strip-types tools/check-pause.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

process.env.TZ = 'Europe/Berlin';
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
let on = {}; // what listens to the page
globalThis.document = { documentElement: { lang: 'en' }, hidden: true, addEventListener: (type, f) => { (on[type] ??= []).push(f); }, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [] };
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); } };
let answer = {}, calls = [];
const events = {}, handlers = [];
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, setInterval: none, setTimeout: (f, ms) => globalThis.setTimeout(f, ms), clearInterval: none, clearTimeout: (t) => clearTimeout(t), __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
    calls.push([name, a?.params ?? a]);
    return typeof give === 'function' ? give(a?.params ?? a) : give ?? { subs: [sub], mode: 'vpn' };
  },
} };
// The clock. node:test has one, but there a timer that has fired and is cleared afterwards takes another one with it.
const RealDate = Date, DAY = '2026-12-27T15:25:28';
let now = 0, waiting = [];
globalThis.Date = class extends RealDate { constructor(...a) { super(...(a.length ? a : [now])); } static now() { return now; } };
globalThis.setTimeout = (f, ms = 0) => { const t = { f, at: now + ms }; waiting.push(t); return t; };
globalThis.clearTimeout = (t) => { waiting = waiting.filter((x) => x !== t); };
const tick = (ms) => { for (const end = now + ms; ;) { const t = waiting.reduce((a, x) => (x.at <= end && !(a?.at <= x.at) ? x : a), undefined); if (!t) { now = end; return; } clearTimeout(t); now = Math.max(now, t.at); t.f(); } };
const clockAt = (at) => { waiting = []; now = new RealDate(at).getTime(); }; // what still waited for its time goes with the old one
clockAt(DAY);
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise(setImmediate); };
const refuse = (code) => () => { throw { code }; };

const { liveHome } = await import('../src/live.ts');
const { liveTray, startTrayIcon } = await import('../src/live-tray.ts');
const { liveRoutes } = await import('../src/live-routes.ts');
const { liveDiag } = await import('../src/live-diag.ts');
const { liveSettings } = await import('../src/live-settings.ts');
const { liveBypass, liveRoutesBypass } = await import('../src/live-bypass.ts');
const { terms } = await import('../src/live-pause.ts');
const { startNotify } = await import('../src/live-notify.ts');

const sec = () => Math.floor(Date.now() / 1000), unix = (at) => new Date(at).getTime() / 1000;
const sub = { id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: sec(), expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0,
  servers: [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }, { id: 's2', name: 'Oz', protocol: 'awg' }] };
const status = (state, more) => ({ state, step: '', since_unix: sec(), server: 'Narnia', server_id: 's1', protocol: 'hysteria2', error: '', ...more });
const PAUSED = (until, open = true) => ({ state: 'paused', since_unix: sec(), server: 'Narnia', protocol: 'hysteria2', pause: { state: 'on', until_unix: until, open } });
const ENDED = (state, open, failed, error = '') => status(state, { error, pause: { state: 'ended', until_unix: unix('2026-12-27T15:20:00'), open, ...(failed ? { failed } : {}) } });

// ---- the words a person looks for; %s is a time
const SAY = {
  ru: { pause: 'Пауза', list: ['15 минут до 15:40', '1 час до 16:25', 'До завтра до 6:00'], busy: 'Ставим на паузу…', title: 'VPN на паузе', at: 'Включится в %s', atd: 'Включится завтра в %s', net: 'Интернет сейчас без VPN', always: 'Если VPN не подключится, интернет закроется', now: 'Включить сейчас', keep: 'Не включать',
    q: 'Поставить VPN на паузу?', until: ['До 15:40', 'До завтра, 6:00'], yes: 'Поставить на паузу', no: 'Отмена', fail: 'Не удалось поставить на паузу. VPN работает', failT: 'Не удалось поставить на паузу', gone: 'VPN уже отключился, пауза не нужна', open: 'Пауза закончилась в 15:20. Интернет сейчас без VPN', shut: 'Пауза закончилась в 15:20. Интернет закрыт, пока VPN не подключится',
    s: 'VPN на паузе, включится в %s', sd: 'VPN на паузе до завтра, %s', sn: 'VPN на паузе до %s', tip: 'Mistgate · Пауза до %s', tipd: 'Mistgate · Пауза до завтра, %s', lost: 'Пауза закончилась, VPN не подключился', long: ['ч', 'мин'], note: ['Пауза закончилась, но VPN не подключился', 'Интернет сейчас без VPN. Откройте Mistgate, чтобы узнать причину', 'Интернет закрыт. Откройте Mistgate, чтобы узнать причину'] },
  en: { pause: 'Pause', list: ['15 minutes until 15:40', '1 hour until 16:25', 'Until tomorrow until 6:00'], busy: 'Pausing…', title: 'VPN is paused', at: 'Turns on at %s', atd: 'Turns on tomorrow at %s', net: 'You’re online without the VPN', always: 'If VPN can’t connect, the internet will be blocked', now: 'Turn on now', keep: 'Keep it off',
    q: 'Pause VPN?', until: ['Until 15:40', 'Until tomorrow, 6:00'], yes: 'Pause', no: 'Cancel', fail: 'Couldn’t pause. VPN is still on', failT: 'Couldn’t pause', gone: 'VPN is already off, no need to pause', open: 'The pause ended at 15:20. You’re online without the VPN', shut: 'The pause ended at 15:20. The internet is blocked until VPN connects',
    s: 'VPN is paused, turns on at %s', sd: 'VPN is paused until tomorrow, %s', sn: 'VPN is paused until %s', tip: 'Mistgate · Paused until %s', tipd: 'Mistgate · Paused until tomorrow, %s', lost: 'The pause ended, VPN didn’t connect', long: ['h', 'min'], note: ['The pause ended, but VPN didn’t connect', 'You’re online without the VPN. Open Mistgate to see why', 'The internet is blocked. Open Mistgate to see why'] },
  zh: { pause: '暂停', list: ['15 分钟 至 15:40', '1 小时 至 16:25', '到明天 至 6:00'], busy: '正在暂停…', title: 'VPN 已暂停', at: '将于 %s 开启', atd: '将于明天 %s 开启', net: '当前互联网未经过 VPN', always: '如果 VPN 无法连接，网络将被阻断', now: '立即开启', keep: '不再开启',
    q: '暂停 VPN？', until: ['在 15:40 之前', '在明天 6:00 之前'], yes: '暂停', no: '取消', fail: '未能暂停，VPN 仍在运行', failT: '未能暂停', gone: 'VPN 已断开，无需暂停', open: '暂停已于 15:20 结束。当前互联网未经过 VPN', shut: '暂停已于 15:20 结束。VPN 连接前网络已阻断',
    s: 'VPN 已暂停，将于 %s 开启', sd: 'VPN 已暂停至明天 %s', sn: 'VPN 已暂停至 %s', tip: 'Mistgate · 已暂停至 %s', tipd: 'Mistgate · 已暂停至明天 %s', lost: '暂停已结束，VPN 未能连接', long: ['小时', '分钟'], note: ['暂停已结束，但 VPN 未能连接', '当前互联网未经过 VPN。打开 Mistgate 查看原因', '网络已阻断。打开 Mistgate 查看原因'] },
  fa: { pause: 'مکث', list: ['15 دقیقه تا 15:40', '1 ساعت تا 16:25', 'تا فردا تا 6:00'], busy: 'در حال مکث…', title: 'VPN در حالت مکث است', at: 'ساعت %s روشن می‌شود', atd: 'فردا ساعت %s روشن می‌شود', net: 'اینترنت اکنون بدون VPN است', always: 'اگر VPN وصل نشود، اینترنت مسدود می‌شود', now: 'اکنون روشن شود', keep: 'روشن نشود',
    q: 'VPN مکث شود؟', until: ['تا ساعت 15:40', 'تا فردا ساعت 6:00'], yes: 'مکث شود', no: 'لغو', fail: 'مکث انجام نشد. VPN همچنان روشن است', failT: 'مکث انجام نشد', gone: 'VPN پیش‌تر قطع شده و نیازی به مکث نیست', open: 'مکث ساعت 15:20 تمام شد. اینترنت اکنون بدون VPN است', shut: 'مکث ساعت 15:20 تمام شد. اینترنت تا وصل‌شدن VPN مسدود است',
    s: 'VPN در حالت مکث است، ساعت %s روشن می‌شود', sd: 'VPN تا فردا ساعت %s در حالت مکث است', sn: 'VPN تا ساعت %s در حالت مکث است', tip: 'Mistgate · مکث تا ساعت %s', tipd: 'Mistgate · مکث تا فردا ساعت %s', lost: 'مکث تمام شد، VPN وصل نشد', long: ['ساعت', 'دقیقه'], note: ['مکث تمام شد، اما VPN وصل نشد', 'اینترنت اکنون بدون VPN است. برای دیدن دلیل، Mistgate را باز کنید', 'اینترنت مسدود است. برای دیدن دلیل، Mistgate را باز کنید'] },
  tr: { pause: 'Duraklat', list: ['15 dakika bitiş 15:40', '1 saat bitiş 16:25', 'Yarına kadar bitiş 6:00'], busy: 'Duraklatılıyor…', title: 'VPN duraklatıldı', at: '%s saatinde açılır', atd: 'Yarın %s saatinde açılır', net: 'İnternet şu anda VPN’siz', always: 'VPN bağlanamazsa internet engellenir', now: 'Şimdi aç', keep: 'Kapalı kalsın',
    q: 'VPN duraklatılsın mı?', until: ['Bu bilgisayar 15:40', 'Bu bilgisayar yarın 6:00'], yes: 'Duraklat', no: 'İptal', fail: 'Duraklatılamadı. VPN hâlâ açık', failT: 'Duraklatılamadı', gone: 'VPN zaten kapandı, duraklatmaya gerek yok', open: 'Duraklatma 15:20 saatinde bitti. İnternet şu anda VPN’siz', shut: 'Duraklatma 15:20 saatinde bitti. VPN bağlanana kadar internet engelli',
    s: 'VPN duraklatıldı, %s saatinde açılır', sd: 'VPN yarın %s saatine kadar duraklatıldı', sn: 'VPN %s saatine kadar duraklatıldı', tip: 'Mistgate · %s saatine kadar duraklatıldı', tipd: 'Mistgate · yarın %s saatine kadar duraklatıldı', lost: 'Duraklatma bitti, VPN bağlanamadı', long: ['sa', 'dk'], note: ['Duraklatma bitti ama VPN bağlanamadı', 'İnternet şu anda VPN’siz. Nedenini görmek için Mistgate’i açın', 'İnternet engelli. Nedenini görmek için Mistgate’i açın'] },
};

// ---- a screen as a person sees it: its template with the parts that hold and the holes filled
const at = (v, path) => path.trim().split('.').reduce((x, key) => x?.[key], v);
const seen = (html, v) => {
  html = html.replace(/<sc-for list="\{\{pz\.list\}\}" as="z"[^>]*>([\s\S]*?)<\/sc-for>/g, (_, one) => v.pz.list.map((x, i) => one.replace(/\{\{z\./g, `{{pz.list.${i}.`)).join(''));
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
const asks = () => calls.filter(([c]) => ['pause', 'pause.end', 'connect', 'disconnect'].includes(c)).map(([c, p]) => (c === 'pause' ? `pause ${p.for} ${p.confirmed}` : c === 'connect' ? `connect ${p.server}` : c));

// ---- "until tomorrow": the next 6:00, or the one after it when that is an hour away or less (as the service counts it: an hour off in the two nights the clocks change)
for (const [from, want] of [['2026-12-27T15:25', '2026-12-28T06:00'], ['2026-12-28T00:30', '2026-12-28T06:00'], ['2026-12-28T04:59', '2026-12-28T06:00'], ['2026-12-28T05:00', '2026-12-29T06:00'], ['2026-12-28T06:00', '2026-12-29T06:00'], ['2027-03-27T20:00', '2027-03-28T07:00'], ['2027-10-30T20:00', '2027-10-31T05:00']])
  assert.equal(terms(new Date(from).getTime())[2], unix(want), `"until tomorrow" pressed at ${from}`);

for (const lang of Object.keys(SAY)) {
  document.documentElement.lang = lang; clockAt(DAY); delete kept['pause.of'];
  const say = SAY[lang], w = (form, time) => form.replace('%s', time), MAIN = read(lang, 'Main.html'), TRAY = read(lang, 'Tray.html');
  const Home = liveHome(await drawing(lang, 'Main')), Tray = liveTray(await drawing(lang, 'Tray'));
  const knows = { pause: refuse('bad_params'), 'settings.get': { kill_switch: 'while', mode: 'vpn' } };
  const make = async (Kind, s, ks = 'while') => {
    const x = Kind === Home ? Object.assign(new Home(), { pingNodes: none }) : Object.assign(new Tray(), { subs: [sub] });
    if (Kind === Home) { Object.assign(x.state, { liveSub: 'u1', sel: 'auto' }); x.applySubs([sub]); }
    x.apply(s); answer = { ...knows, 'settings.get': { kill_switch: ks, mode: 'vpn' } }; await x.pzLook(); x.apply(s); calls = [];
    return x;
  };
  const html = (x) => (x instanceof Home ? MAIN : TRAY), shows = (x) => { const v = x.renderVals(); return text(seen(html(x), v), v); }, has = (x, words) => shows(x).includes(words);
  const named = (x, word) => buttons(html(x), x.renderVals()).filter(([t]) => t === word);
  const press = async (x, word, how = { detail: 1 }, last = false) => {
    const all = named(x, word); assert.ok(all.length === 1 || last && all.length, `${lang}: "${word}" is there ${all.length} times`);
    assert.equal(typeof all.at(-1)[1], 'function', `${lang}: "${word}" does nothing`); all.at(-1)[1](how); await settle();
  };

  // ---- the button, the list and the question: Home and the tray's panel are one
  for (const [where, Kind] of [['Home', Home], ['the tray', Tray]]) {
    const on = lang + ', ' + where, count = (x) => named(x, say.pause).length;
    let x = await make(Kind, status('connected'));
    assert.equal(count(x), 1, `${on}: no button while the VPN is on`);
    for (const s of [status('off'), status('connecting'), status('reconnecting'), status('blocked', { error: 'kill_switch' }), status('error', { error: 'no_server_answers' }), PAUSED(sec() + 900), status('connected', { route: 'bypass' })]) { x.apply(s); assert.equal(count(x), 0, `${on}: the button in ${s.state} ${s.route ?? ''}`); }
    // a service from before the pause: asked without a length, so that a newer one does nothing
    x.apply(status('connected')); answer = { ...knows, pause: refuse('unknown_method') }; await x.pzLook();
    assert.equal(count(x), 0, `${on}: the button with a service that has no pause`); assert.deepEqual(calls.find(([c]) => c === 'pause')[1], {}, `${on}: the question whether there is a pause asked for one`);
    answer = knows; await x.pzLook(); assert.equal(count(x), 1, `${on}: the service was updated, and there is no button`);

    // the list, a double click, one press: at once, with its busy words
    calls = []; await press(x, say.pause);
    const rows = () => buttons(html(x), x.renderVals()).map(([t]) => t).filter((t) => /[:]\d\d$/.test(t)).map((t) => t.replace(/^(15|1) (?=\1 |\D)/, ''));
    if (Kind === Tray) assert.equal(seen(TRAY, x.renderVals()).includes('class="spd3'), false, `${on}: the speeds are between the list and the servers`);
    assert.deepEqual(rows(), say.list, `${on}: the list`);
    const pick = async (i, how = { detail: 1 }) => { x.renderVals().pz.list[i].go(how); await settle(); };
    await pick(0, { detail: 2 }); assert.deepEqual(asks(), [], `${on}: the second half of a double click on "Pause" chose a length`);
    let done; answer = { ...knows, pause: () => new Promise((r) => { done = r; }) };
    await pick(1); assert.ok(has(x, say.busy), `${on}: nothing says that it is being done`); await pick(0);
    assert.deepEqual(asks(), ['pause 1h false'], `${on}: what was asked of the service`);
    done(PAUSED(sec() + 3600)); await settle(); assert.ok(has(x, say.title), `${on}: the service has paused, and it is not shown`);

    // refused: "VPN is still on" only when the service says that it is
    for (const [code, then, want] of [['pause_not_saved', status('connected'), 'fail'], ['not_on', status('off'), 'gone'], ['not_on', status('connected'), 'fail'], ['pause_not_saved', status('reconnecting', { error: 'offline' }), ''], ['pause_not_saved', refuse('service_down'), '']]) {
      x = await make(Kind, status('connected')); answer = { ...knows, pause: refuse(code), status: then }; await press(x, say.pause); await pick(0);
      const all = shows(x), fail = Kind === Home ? say.fail : say.failT, it = `${on}, refused with ${code}, then ${then.state ?? 'no answer'}`;
      assert.equal(all.includes(fail), want === 'fail', `${it}: "${fail}"`); if (Kind === Home) assert.equal(all.includes(say.gone), want === 'gone', `${it}: "${say.gone}"`);
      if (want === 'fail') { await press(x, say.pause); assert.ok(!has(x, fail), `${it}: the line stays when the list is opened again`); }
    }

    // "always": the question first; "Cancel" pauses nothing; the service has the last word on whether to ask
    x = await make(Kind, status('connected'), 'always'); await press(x, say.pause); await pick(0);
    assert.deepEqual([asks(), has(x, say.q), has(x, say.until[0])], [[], true, true], `${on}, always: the question`);
    await press(x, say.no); assert.deepEqual([asks(), has(x, say.q)], [[], false], `${on}, always: "Cancel"`);
    await press(x, say.pause); await pick(2); assert.ok(has(x, say.until[1]), `${on}, always: the question until tomorrow`);
    answer = { ...knows, pause: PAUSED(sec() + 900) }; await press(x, say.yes, { detail: 2 }, true); assert.deepEqual(asks(), [], `${on}, always: a double click answered the question`);
    await press(x, say.yes, { detail: 1 }, true); assert.deepEqual([asks(), has(x, say.title)], [['pause tomorrow true'], true], `${on}, always: the answer`);
    x = await make(Kind, status('connected')); answer = { ...knows, pause: (p) => (p.confirmed ? PAUSED(sec() + 900) : refuse('needs_confirm')()) };
    await press(x, say.pause); await pick(0); assert.deepEqual([asks(), has(x, say.q)], [['pause 15m false'], true], `${on}: the service wants to be asked twice, and there is no question`);
    await press(x, say.yes, { detail: 1 }, true); assert.deepEqual(asks(), ['pause 15m false', 'pause 15m true'], `${on}: the answer to the service's question`);

    // the keyboard: arrows go round the list (the other way in Farsi), Esc closes it; the question keeps Tab and Esc is "Cancel"
    x = await make(Kind, status('connected'), 'always'); answer = knows;
    const key = (k, more) => { let held = false; x.pzKey({ key: k, preventDefault: () => { held = true; }, stopImmediatePropagation: none, ...more }); return held; };
    const items = (n, of) => { const all = [...Array(n)].map((_, i) => ({ i, focus() { document.activeElement = this; } })); document.activeElement = all[0]; document.querySelectorAll = (q) => (q.split(', ').includes(of) ? all : []); };
    const rtl = lang === 'fa'; document.querySelector = (q) => (q.includes('rtl') && rtl ? {} : null);
    assert.equal(key('Escape'), false, `${on}: Esc is taken while nothing is open`);
    await press(x, say.pause); items(3, '.pz-op');
    for (const [k, want] of [[rtl ? 'ArrowLeft' : 'ArrowRight', 1], ['End', 2], [rtl ? 'ArrowLeft' : 'ArrowRight', 0], [rtl ? 'ArrowRight' : 'ArrowLeft', 2], ['Home', 0], ['ArrowDown', 1], ['ArrowUp', 0]]) { key(k); assert.equal(document.activeElement.i, want, `${on}: ${k} in the list`); }
    document.activeElement = {}; key('ArrowUp'); assert.equal(document.activeElement.i, 0, `${on}: an arrow with the focus elsewhere`);
    assert.equal(key('Escape'), true); assert.equal(x.pzUi(), 'none', `${on}: Esc leaves the list open`);
    await press(x, say.pause); await pick(0); items(2, on.includes('tray') ? '.fy-pzq button' : '.pz-ask .cf-a button'); key('Tab'); assert.equal(document.activeElement.i, 1); key('Tab'); assert.equal(document.activeElement.i, 0, `${on}: Tab leaves the question`);
    key('Escape'); assert.deepEqual([x.pzUi(), asks()], ['none', []], `${on}: Esc in the question`);
    document.querySelector = () => null; document.querySelectorAll = () => [];

    // Enter held down is one press, whatever has the focus and whatever is shown
    for (const s of [status('connected'), PAUSED(sec() + 900), status('connecting')]) { x.apply(s); assert.deepEqual([key('Enter', { repeat: true }), key('Enter'), key('a', { repeat: true })], [true, false, false], `${on}, ${s.state}: Enter held down`); }
    // a click beside the list closes it, one on it does not
    x.apply(status('connected')); await press(x, say.pause); const click = (hit) => x.pzAway({ target: { closest: () => (hit ? {} : null) } }); click(true); assert.equal(x.pzUi(), 'open', `${on}: a click on the list`); click(false); assert.equal(x.pzUi(), 'none', `${on}: a click beside the list`);
    if (Kind === Tray) { await press(x, say.pause); x.shown(); assert.equal(x.pzUi(), 'none', `${on}: shown again with the list of last time`); await settle(); x.apply(status('connected')); }
    // the answer comes after the pause was ended in the other window
    x = await make(Kind, status('connected')); let give; const late = PAUSED(sec() + 900), now2 = status('connecting', { step: 'resolve' }); answer = { ...knows, status: now2, pause: () => new Promise((yes) => { give = yes; }) };
    await press(x, say.pause); await pick(0); x.apply(late); x.apply(now2); give(late); await settle(); assert.deepEqual([x.live.state, x.pzUi()], ['connecting', 'none'], `${on}: a late answer brings the pause back`); x.count(false);
    x = await make(Kind, status('connected')); answer = { ...knows, pause: () => new Promise((yes) => { give = yes; }) }; await press(x, say.pause); await pick(0); x.apply(late); x.apply(now2); x.apply(PAUSED(sec() + 3600)); give(late); await settle(); assert.equal(x.live.pause.until_unix, sec() + 3600, `${on}: a late answer brings the pause before back`); x.count(false);
    if (Kind === Tray) for (const [how, end] of [['answer', (yes) => yes(late)], ['refusal', (_, no) => no({ code: 'service_down' })]]) {
      x = await make(Kind, late); let done; answer = { ...knows, status: () => new Promise((yes, no) => { done = () => end(yes, no); }) }; x.sync(); await settle(); x.apply(now2); done(); await settle(); assert.equal(x.live.state, 'connecting', `${on}: a late ${how} brings the pause back`); x.count(false);
    }
    // refused, and the question what is true is overtaken by a pause made in the other window
    x = await make(Kind, status('connected')); let was; answer = { ...knows, pause: refuse('internal'), status: () => new Promise((yes) => { was = yes; }) }; await press(x, say.pause); await pick(0); x.apply(late); was(status('connected')); await settle(); assert.deepEqual([x.live.state, x.pzUi()], ['paused', 'none'], `${on}: "still on" in a pause`); x.count(false);
    // "Turn on now", and a new pause of the other window before its answer
    x = await make(Kind, late); answer = { ...knows, 'pause.end': () => new Promise((yes) => { was = yes; }) }; await press(x, say.now); x.apply(now2); x.apply(PAUSED(sec() + 3600)); was(now2); await settle(); assert.ok(x.live.state === 'paused' && has(x, say.title), `${on}: the answer to "${say.now}" hides the next pause`); x.count(false);
    // two questions: the last one counts, though the first is refused only now
    x = await make(Kind, status('connected')); const both = []; answer = { ...knows, status: () => new Promise((yes, no) => both.push([yes, no])) }; x.sync(); x.sync(); await settle(); both[0][1]({ code: 'timeout' }); await settle(); both[1][0](late); await settle(); assert.ok(x.live.state === 'paused' && has(x, say.title), `${on}: the service answered, and is said to be silent`); both.length = 0; x.sync(); x.sync(); await settle(); both[1][0](late); await settle(); both[0][1]({ code: 'timeout' }); await settle(); assert.ok(has(x, say.title), `${on}: an old silence hides the answer`); x.count(false);
    // the settings and another version of the service are heard
    x = await make(Kind, status('connected')); events['mg://settings'] = []; events['mg://service'] = []; x.componentDidMount(); await settle(); const say2 = (name, payload) => { for (const f of events[name]) f({ payload }); };
    say2('mg://settings', { kill_switch: 'always' }); assert.equal(x.pz().always, true, `${on}: "always" was set meanwhile`);
    answer = { ...knows, status: status('connected'), pause: refuse('unknown_method') }; say2('mg://service', { up: true }); await settle(); assert.equal(x.pz().can, false, `${on}: an older service came, and the button stays`); x.componentWillUnmount(); x.count(false);
    x = await make(Kind, status('connected'));
    x = await make(Kind, status('connected')); answer = { ...knows, status: late, pause: () => new Promise((yes) => { give = yes; }) }; await press(x, say.pause); await pick(0); tick(0); x.apply(late); let to = ''; document.querySelector = (q) => (q.startsWith('.pz-on') ? { focus: () => { to = q; } } : null); give(late); await settle(); tick(0); assert.ok(to, `${on}: the event came before the answer, and the focus is nowhere`); document.querySelector = () => null; x.count(false);
    x = await make(Kind, status('connected')); answer = { ...knows, status: now2, pause: () => new Promise((_, no) => { give = no; }) };
    await press(x, say.pause); await pick(0); x.apply(now2); give({ code: 'needs_confirm' }); await settle(); x.apply(status('connected')); assert.equal(x.pzUi(), 'none', `${on}: the question of a connection that is gone`);
    // the refusal is said for a while
    x = await make(Kind, status('connected')); answer = { ...knows, status: status('connected'), pause: refuse('internal') }; const said = Kind === Home ? say.fail : say.failT;
    await press(x, say.pause); await pick(0); tick(14_000); assert.ok(has(x, said), `${on}: "${said}"`); tick(2_000); assert.equal(has(x, said), false, `${on}: "${said}" stays`); clockAt(DAY);

    // it goes with the connection it is about
    await press(x, say.pause); x.apply(status('reconnecting')); x.apply(status('connected')); assert.equal(x.pzUi(), 'none', `${on}: the list is back after the connection was lost`);
  }

  // the count is drawn once a second, and not after the pause
  for (const Kind of [Home, Tray]) {
    const x = await make(Kind, PAUSED(sec() + 900)), set = x.setState; let drawn = 0; x.setState = (...a) => { drawn++; set.apply(x, a); };
    document.hidden = false; tick(3000); const three = drawn; x.apply(status('off')); drawn = 0; tick(3000); document.hidden = true;
    assert.deepEqual([three, drawn], [3, 0], `${lang}: how many times ${Kind === Home ? 'Home' : 'the tray'} drew the count in 3 seconds, in a pause and after it`); clockAt(DAY);
  }

  // ---- the pause on Home
  let h = await make(Home, PAUSED(sec() + 900));
  const pz = () => h.renderVals().pz;
  for (const words of [say.title, w(say.at, '15:40'), say.net]) assert.ok(has(h, words), `${lang}: the pause does not say "${words}"`);
  assert.equal(has(h, say.always), false, `${lang}: the line of "always" without it`);
  const first = pz(); tick(1000);
  assert.deepEqual([first.a, pz().a, pz().l], ['15:00', '14:59', first.l], `${lang}: the count, and a name for the reader that does not change with it`);
  assert.match(first.l, new RegExp(lang === 'fa' ? '۱۵:۴۰' : '15:40'), `${lang}: the big button does not say when it ends`);
  clockAt('2026-12-27T15:32:58'); assert.deepEqual([first.p, pz().p], ['100.00', '50.00'], `${lang}: the ring at the start and half-way`);
  const again = await make(Home, PAUSED(unix('2026-12-27T15:40:28'))); assert.equal(again.renderVals().pz.p, '50.00', `${lang}: the ring is full again when Home is opened again`); again.count(false); h.count(false); clockAt(DAY);
  h.apply(PAUSED(sec() + 900, false)); assert.equal(has(h, say.net), false, `${lang}: "${say.net}" when the service does not say so`);
  h.apply(PAUSED(sec() + 5 * 3600 + 12 * 60)); assert.ok(has(h, `5 ${say.long[0]} 12 ${say.long[1]}`), `${lang}: more than an hour: ${shows(h)}`);
  h.apply(PAUSED(sec() + 5 * 60 + 7)); assert.equal(pz().a, '05:07', `${lang}: the count jumps when its minutes are few`);
  h.apply(PAUSED(unix('2026-12-28T06:00'))); assert.ok(has(h, w(say.atd, '6:00')), `${lang}: until tomorrow`);
  clockAt('2026-12-28T00:00:02'); assert.ok(has(h, w(say.at, '6:00')) && !has(h, w(say.atd, '6:00')), `${lang}: after midnight`); clockAt(DAY);
  // its buttons
  for (const [word, want] of [[say.now, 'pause.end'], [say.keep, 'disconnect']]) {
    h = await make(Home, PAUSED(sec() + 900)); answer = { ...knows, 'pause.end': status('connecting', { step: 'resolve' }), disconnect: status('off') };
    await press(h, word, { detail: 2 }); assert.deepEqual(asks(), [], `${lang}: a double click pressed "${word}"`); await press(h, word); assert.deepEqual(asks(), [want], `${lang}: "${word}"`); h.count(false);
  }
  h = await make(Home, PAUSED(sec() + 900)); answer = { ...knows, 'pause.end': status('connecting', { step: 'resolve' }) }; h.renderVals().toggle({ detail: 1 }); await settle(); assert.deepEqual(asks(), ['pause.end'], `${lang}: the big button`);
  h = await make(Home, PAUSED(sec() + 900)); answer = { ...knows, connect: status('connecting', { step: 'resolve' }) }; h.choose('s2', true); await settle(); assert.deepEqual(asks(), ['connect s2'], `${lang}: a server chosen in a pause`); h.count(false); delete kept.server;
  // the card's place is taken by the subscription's: the strip is on Home as well, and its button works
  for (const [what, more] of [['ended', { si: 4 }], ['removed', { si: 5 }]]) {
    h = await make(Home, PAUSED(sec() + 900)); h.count(false); answer = { ...knows, 'pause.end': status('connecting', { step: 'resolve' }) }; Object.assign(h.state, more);
    assert.ok(h.renderVals().nb.pz, `${lang}: no strip, the subscription ${what}`); h.renderVals().nb.close({ detail: 1 }); await settle(); assert.deepEqual([asks(), h.mine], [['pause.end'], true], `${lang}: "${say.now}" in the strip, the subscription ${what}`);
  }
  // the button pressed goes with the card: the focus goes to the power button, and from anywhere else it is not taken
  for (const [Kind, power, held] of [[Home, '.pw', '.fw-b'], [Home, '.pw', '.pz-orb'], [Tray, '.fy-orb', '.acts']]) for (const [go, left] of [[(x) => x.renderVals().toggle({ detail: 1 }), true], [(x) => x.apply(status('off')), true], [(x) => x.apply(PAUSED(sec() + 60)), false]]) for (const on of [true, false]) {
    h = await make(Kind, PAUSED(sec() + 900)); answer = { ...knows, 'pause.end': status('connecting', { step: 'resolve' }) }; let to = '';
    document.activeElement = { closest: (q) => (on && q.includes(held) ? {} : null) }; document.querySelector = (q) => (q.includes(power) ? { focus: () => { to = power; } } : null);
    go(h); await settle(); tick(0); assert.equal(to, on && left ? power : '', `${lang}: the focus after the pause, ${power} from ${on ? held : 'elsewhere'}`); h.count(false); clockAt(DAY);
  }
  document.activeElement = undefined; document.querySelector = () => null;
  h = await make(Home, PAUSED(sec() + 900), 'always'); assert.deepEqual([has(h, say.always), named(h, say.keep).length, named(h, say.now).length], [true, 0, 1], `${lang}: a pause with "always"`); h.count(false);

  // ---- after the end: an attempt for as long as the service gives it, then the failure with its reason; the line goes by `open`
  const like = async (s) => { const x = await make(Home, s), v = x.renderVals(); x.count(false); return v.csT; };
  const REC = await like(status('reconnecting')), DOWN = await like(status('error', { error: 'no_server_answers' })), OFFLINE = await like(status('reconnecting', { error: 'offline' }));
  for (const [s, title, line] of [[ENDED('connecting', true), REC, say.open], [ENDED('reconnecting', true, false, 'no_server_answers'), REC, say.open], [ENDED('reconnecting', true, true, 'no_server_answers'), DOWN, say.open],
    [ENDED('reconnecting', false), REC, say.shut], [ENDED('reconnecting', false, true, 'no_server_answers'), REC, say.shut], [ENDED('reconnecting', true, true, 'offline'), OFFLINE, ''], [ENDED('error', true, true, 'no_server_answers'), DOWN, say.open]]) {
    const x = await make(Home, s), it = `${lang}, ended: ${s.state} ${s.error}, ${JSON.stringify(s.pause)}`;
    assert.equal(x.renderVals().csT, title, `${it}: the card`);
    assert.deepEqual([has(x, say.open), has(x, say.shut)], [line === say.open, line === say.shut], `${it}: the line`);
  }
  // "No internet" waits: its button cancels, as it says. When the service does not say it any more, it is an attempt again
  h = await make(Home, ENDED('reconnecting', true, true, 'offline')); answer = { ...knows, disconnect: status('off') }; h.renderVals().toggle({ detail: 1 }); await settle(); assert.deepEqual(asks(), ['disconnect'], `${lang}: the big button without internet after a pause`);
  h = await make(Home, ENDED('reconnecting', true, true, 'offline')); h.apply(ENDED('connecting', true, true)); assert.equal(h.renderVals().csT, REC, `${lang}: "No internet" when nobody says so`);
  answer = { ...knows, disconnect: status('off') }; calls = []; h.renderVals().toggle({ detail: 1 }); await settle(); assert.deepEqual(asks(), ['disconnect'], `${lang}: the big button of an attempt after "No internet"`);
  h = await make(Home, { ...ENDED('connecting', true, true), pause: { state: 'ended', until_unix: 5, open: true, failed: true } }); assert.equal(h.renderVals().csT, REC, `${lang}: a reason the service has not named`); h.count(false);
  // it could not be closed, and may be closed all the same: neither is said
  h = await make(Home, { ...ENDED('reconnecting', true, true, 'no_server_answers'), cannot_close: true, perhaps_closed: true }); assert.deepEqual([has(h, say.open), has(h, say.shut)], [false, false], `${lang}: perhaps closed after a pause`);
  // a new attempt has no code yet: the card with its reason stays, and its big button connects, it does not switch off
  const START = await like(status('error', { error: 'tunnel_failed' })); assert.notEqual(START, DOWN, `${lang}: this check needs two reasons`);
  h = await make(Home, ENDED('reconnecting', true, true, 'tunnel_failed')); h.apply(ENDED('connecting', true, true)); assert.equal(h.renderVals().csT, START, `${lang}: the reason goes with each new attempt`);
  answer = { ...knows, connect: status('connecting', { step: 'resolve' }) }; h.renderVals().toggle({ detail: 1 }); await settle(); assert.deepEqual(asks(), ['connect auto'], `${lang}: the big button after a pause that did not end well`);
  h = await make(Home, { ...ENDED('blocked', false, true, 'auth_rejected') }); assert.ok(has(h, say.shut), `${lang}: held closed after a pause, and the line is not there`);
  h = await make(Home, { ...ENDED('reconnecting', false, true), portal: { state: 'found', held: true, found_unix: sec() } }); h.renderVals(); assert.equal(h.cs, 'cpa', `${lang}: the sign-in the network asks for is hidden by the end of a pause`);

  // ---- the strip of the other screens
  for (const [name, live] of Object.entries({ Routes: liveRoutes, Diag: liveDiag, Settings: liveSettings, Bypass: liveBypass, RoutesBypass: liveRoutesBypass })) {
    clockAt(DAY); answer = {};
    const r = new (live(await drawing(lang, name)))(), it = `${lang}, the strip on ${name}`, own = read(lang, name + '.html').match(/<sc-if value="\{\{nb\.pz\}\}"[\s\S]*?<\/div>\s*<\/sc-if>/)[0];
    const says = () => { const v = r.renderVals(); return text(seen(own, v), v); };
    r.status(status('connected')); assert.equal(says(), '', `${it}: without a pause`);
    r.status(PAUSED(unix('2026-12-27T15:40'))); assert.equal(says(), `${w(say.s, '15:40')} ${say.now}`, it);
    assert.equal(r.renderVals().nb.on, false, `${it}: another strip beside it`); assert.match(own, /<a class="nb-m" href="Main\.dc\.html"/, `${it}: it does not lead to Home`);
    r.status(PAUSED(unix('2026-12-28T06:00'))); assert.equal(says(), `${w(say.sd, '6:00')} ${say.now}`, `${it}, until tomorrow`);
    clockAt('2026-12-27T23:59:50'); r.status(PAUSED(unix('2026-12-28T06:00'))); tick(11_000); assert.equal(says(), `${w(say.sn, '6:00')} ${say.now}`, `${it}: it still says "tomorrow" after midnight`);
    answer = { 'pause.end': status('connecting') }; calls = []; r.renderVals().nb.close({ detail: 1 }); await settle(); assert.deepEqual(asks(), ['pause.end'], `${it}: "${say.now}"`); assert.equal(says(), '', `${it}: it stays after the pause`);
    let was; answer = { 'pause.end': () => new Promise((yes) => { was = yes; }) }; r.status(PAUSED(unix('2026-12-27T15:40'))); r.renderVals().nb.close({ detail: 1 }); r.status(status('connecting')); r.status(PAUSED(unix('2026-12-27T16:40'))); was(status('connecting')); await settle(); assert.ok(says(), `${it}: a late answer hides the next pause`);
  }
  { const r = new (liveRoutes(await drawing(lang, 'Routes')))(); r.status(PAUSED(sec() + 900)); assert.equal(r.renderVals().schCls, 'idle', `${lang}: the scheme on Routes does not show that sites go past the VPN`); r.status(ENDED('reconnecting', false)); assert.equal(r.renderVals().schCls, 'idle shut', `${lang}: the scheme on Routes, closed after a pause`);
    r.status(status('off')); const off = r.renderVals().tunSub; r.status(PAUSED(sec() + 900)); assert.notEqual(r.renderVals().tunSub, off, `${lang}: Routes calls a pause "off"`); }
  clockAt(DAY);

  // ---- the tray: the card, its button, after the end; the icon and its hint
  let t = await make(Tray, PAUSED(sec() + 872));
  for (const words of [say.title, '14:32', w(say.at, '15:40'), say.now]) assert.ok(has(t, words), `${lang}: the tray does not say "${words}"`);
  tick(1000); assert.ok(has(t, '14:31'), `${lang}: the tray does not count`); t.count(false); clockAt(DAY);
  for (const go of [(x) => press(x, say.now), async (x) => { x.renderVals().toggle({ detail: 1 }); await settle(); }]) { t = await make(Tray, PAUSED(sec() + 872)); answer = { ...knows, 'pause.end': status('connecting') }; await go(t); assert.deepEqual(asks(), ['pause.end'], `${lang}: the tray turns the VPN on`); t.count(false); }
  t = await make(Tray, PAUSED(sec() + 872)); answer = { ...knows, connect: status('connecting') }; t.pick('s2'); await settle(); assert.deepEqual(asks(), ['connect s2'], `${lang}: a server chosen in the tray in a pause`); t.count(false); delete kept.server;
  for (const [s, k, line] of [[ENDED('reconnecting', true), 'ing', say.net], [ENDED('reconnecting', true, true, 'no_server_answers'), 'error', say.net], [ENDED('reconnecting', false, true, 'no_server_answers'), 'error', say.shut.split(/[.。] ?/).at(-1)]]) {
    t = await make(Tray, s); const v = t.renderVals(), it = `${lang}, the tray, ended: ${JSON.stringify(s.pause)}`;
    assert.deepEqual([v.tsR, v.H.k.replace('\u200f', ''), v.H.s.replace('\u200f', '')], [k, say.lost.split(/[,،，] ?/)[0], line], it);
  }
  let shown = {}; events['mg://status'] = [];
  Object.assign(globalThis, { matchMedia: () => ({ matches: false }), Image: class { set src(x) { this.svg = decodeURIComponent(x); } async decode() {} } });
  document.createElement = () => { let svg; return { getContext: () => ({ drawImage: (img) => { svg = img.svg; }, getImageData: () => ({ data: [svg] }) }) }; };
  answer = { status: status('off'), tray_state: (a) => { shown = { tip: a.tooltip.replace(/^\u200f/, ''), svg: String(a.rgba[0]) }; } };
  startTrayIcon(await drawing(lang, 'Tray')); await settle(); const plain = shown;
  const icon = async (s) => { events['mg://status'].forEach((f) => f({ payload: s })); await settle(); return shown; };
  const paused = await icon(PAUSED(unix('2026-12-27T15:40')));
  assert.equal(paused.tip, w(say.tip, '15:40'), `${lang}: the hint in a pause`); assert.notEqual(paused.svg, plain.svg, `${lang}: the icon of a pause is that of "off"`);
  assert.equal((await icon(PAUSED(unix('2026-12-28T06:00')))).tip, w(say.tipd, '6:00'), `${lang}: the hint until tomorrow`);
  clockAt('2026-12-27T23:59:50'); await icon(status('off')); await icon(PAUSED(unix('2026-12-28T06:00'))); tick(11_000); await settle(); assert.equal(shown.tip, w(say.tip, '6:00'), `${lang}: the hint after midnight`);
  // an answer that an event has overtaken is old
  await icon(status('off')); clockAt(DAY); let tell; answer.status = () => new Promise((yes) => { tell = yes; }); events['mg://service'].at(-1)({ payload: { up: true } }); await settle(); await icon(status('off')); const newest = shown.tip; tell(PAUSED(unix('2026-12-27T15:40'))); await settle(); assert.equal(shown.tip, newest, `${lang}: the icon goes back to the pause`); answer.status = status('off');
  const red = await icon(status('error', { error: 'no_server_answers' })), lost = await icon(ENDED('reconnecting', true, true, 'no_server_answers'));
  assert.deepEqual([lost.tip, lost.svg], ['Mistgate · ' + say.lost, red.svg], `${lang}: the icon and the hint after a pause that did not end well`);
  delete document.createElement;
}

// ---- the notification: once for a pause, also after a restart of the window, by what is open now; and nothing of the pause's own
for (const [lang, { note: [title, open, shut] }] of Object.entries(SAY)) {
  document.documentElement.lang = lang; clockAt(DAY); delete kept['ntf.pause']; events['mg://status'] = []; answer = { status: status('connected'), 'subs.list': { subs: [] } };
  const told = () => calls.filter(([c]) => c === 'notify').map(([, a]) => [a.title.replace(/^\u200f/, ''), a.body.replace(/^\u200f/, '')]), hear = async (s) => { events['mg://status'].forEach((f) => f({ payload: s })); await settle(); };
  startNotify(); await settle(); calls = [];
  await hear(status('connected')); await hear(PAUSED(unix('2026-12-27T15:20'))); await hear(ENDED('connecting', true)); await hear(ENDED('reconnecting', true)); tick(97_000); await settle();
  assert.deepEqual(told(), [], `${lang}: a notification while it still connects`);
  await hear(ENDED('reconnecting', true, true)); await hear(ENDED('connecting', true, true)); assert.deepEqual(told(), [[title, open]], `${lang}: the VPN did not come back`);
  events['mg://status'] = []; answer.status = ENDED('reconnecting', true, true); startNotify(); await settle(); assert.equal(told().length, 1, `${lang}: told again after a restart of the window`);
  events['mg://status'] = []; calls = []; delete kept['ntf.pause']; startNotify(); await settle(); assert.deepEqual(told(), [[title, open]], `${lang}: the window was opened later`);
  let was; const failed = answer.status; events['mg://status'] = []; calls = []; delete kept['ntf.pause']; answer.status = () => new Promise((yes) => { was = yes; }); startNotify(); await hear(status('connected')); was(failed); await settle(); assert.deepEqual(told(), [], `${lang}: the VPN is on already, and a failure is told`); answer.status = failed;
  events['mg://status'] = []; delete kept['ntf.pause']; startNotify(); await settle(); calls = calls.filter(([c]) => c === 'notify');
  const perhaps = { ...ENDED('reconnecting', true, true), perhaps_closed: true }; perhaps.pause.until_unix += 30; await hear(perhaps); const body = told()[1]?.[1]; assert.ok(body && open.endsWith(body) && shut.endsWith(body) && body.length < shut.length, `${lang}: perhaps closed: ${body}`); calls.pop();
  const next = ENDED('blocked', false, true, 'auth_rejected'); next.pause.until_unix += 60; await hear(next); assert.deepEqual(told().slice(1), [[title, shut]], `${lang}: the next pause, held closed`);
  calls = []; await hear(status('connected')); await hear(PAUSED(sec())); await hear(status('connecting')); await hear(status('connected', { server: 'Oz', server_id: 's2', protocol: 'awg' })); assert.deepEqual(told(), [], `${lang}: another server after a pause is not a move`);
  kept.n0 = '0'; const off = ENDED('reconnecting', true, true); off.pause.until_unix += 120; await hear(off); assert.deepEqual(told(), [], `${lang}: "Connection lost" is switched off, and it is told`); delete kept.n0;
}
console.log('pause: the button, the list and the question, the card and its count, the end, the strip, the tray and the notification, in 5 languages');
process.exit(0);
