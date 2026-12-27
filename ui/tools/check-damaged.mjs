// What this checks: what a damaged file cost (docs/ipc.md, "Damaged files"), said on Home in every language. The words; the
// order, one message at a time and support's request last; where each button leads and what it tells the service; the
// message about the subscriptions, which is there only while the list is empty; a service that does not know the question,
// one that could not note the answer, one that started again; a late answer; the focus; and the cards of the clock, the
// pause and the sign-in, which stay as they were. It runs the app's own code (ui/src/live*.ts over the design's logic)
// against a stand-in of the service. Run: node --experimental-strip-types tools/check-damaged.mjs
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
const none = () => {};
let kept = {}, answer = {}, calls = [], events = {}, went = [], focused = [], drawn = {};
const handlers = [], store = () => ({ getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = String(value); }, removeItem: (key) => { delete kept[key]; } });
// `drawn`: what of the page is there, by its selector
globalThis.document = { documentElement: { lang: 'en' }, hidden: true, activeElement: null, addEventListener: none, removeEventListener: none, querySelector: (q) => drawn[q] ?? null, querySelectorAll: () => [] };
globalThis.localStorage = store(); globalThis.sessionStorage = store();
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, setInterval: none, setTimeout: (f, ms) => globalThis.setTimeout(f, ms), clearInterval: none, clearTimeout: (t) => clearTimeout(t), __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    const name = cmd === 'rpc' ? a.method : cmd, give = answer[name];
    calls.push([name, a?.params ?? a]);
    if (give === undefined && cmd === 'rpc') throw { code: 'unknown_method' };
    return typeof give === 'function' ? give(a?.params ?? a) : give;
  },
} };
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise(setImmediate); };
const refuse = (code) => () => { throw { code }; };
const later = () => { const waits = []; return [() => new Promise((yes, no) => { waits.push({ yes, no }); }), waits]; };

const { liveHome } = await import('../src/live.ts');

const sec = () => Math.floor(Date.now() / 1000);
const sub = { id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: sec(), expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0,
  servers: [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }, { id: 's2', name: 'Oz', protocol: 'awg' }] };
const asking = { ...sub, debug: { intake: true, request: { id: 'q1', level: 'info', expires_unix: sec() + 9999 } } }; // support waits for diagnostics
const status = (state, more) => ({ state, step: '', since_unix: sec() - 1000, server: 'Narnia', server_id: 's1', protocol: 'hysteria2', error: '', ...more });
const lost = (more) => ({ settings: false, routes: '', subs: false, ...more });

// ---- the words: ru as approved, en as in the draft the owner has read, zh, fa and tr written for the owner to see
const SAY = {
  ru: { settings: ['Часть настроек сбросилась', 'Файл настроек был повреждён. Проверьте Kill switch и автоподключение', 'Открыть настройки'],
    part: ['Часть правил маршрутов пропала', 'Файл правил был повреждён. Проверьте, какие сайты и программы идут через VPN', 'Открыть маршруты'], all: 'Правила маршрутов сбросились',
    subs: ['Подписки пропали с этого компьютера', 'Файл с ними не удалось прочитать. Добавьте подписку заново по той же ссылке', 'Добавить подписку'], later: 'Не сейчас', ask: 'Владелец VPN просит диагностику' },
  en: { settings: ['Some settings were reset', 'The settings file was damaged. Check the kill switch and auto-connect', 'Open Settings'],
    part: ['Some routing rules are gone', 'The rules file was damaged. Check which sites and apps use the VPN', 'Open Routes'], all: 'Routing rules were reset',
    subs: ['Subscriptions are gone from this PC', 'Their file couldn’t be read. Add the subscription again with the same link', 'Add subscription'], later: 'Not now', ask: 'The VPN owner asks for diagnostics' },
  zh: { settings: ['部分设置已重置', '设置文件曾损坏。请检查 Kill Switch 和“启动时连接”', '打开设置'],
    part: ['部分路由规则丢失', '规则文件曾损坏。请检查哪些网站和应用走 VPN', '打开路由'], all: '路由规则已重置',
    subs: ['这台电脑上的订阅不见了', '订阅文件无法读取。请用原来的链接重新添加订阅', '添加订阅'], later: '暂不', ask: 'VPN 所有者请求诊断信息' },
  fa: { settings: ['بخشی از تنظیمات بازنشانی شد', 'فایل تنظیمات خراب شده بود. «کلید قطع اضطراری» و «اتصال هنگام شروع» را بررسی کنید', 'باز کردن تنظیمات'],
    part: ['بخشی از قوانین مسیر از بین رفت', 'فایل قوانین خراب شده بود. بررسی کنید کدام سایت‌ها و برنامه‌ها از VPN می‌گذرند', 'باز کردن مسیرها'], all: 'قوانین مسیر بازنشانی شد',
    subs: ['اشتراک‌ها دیگر در این رایانه نیستند', 'فایل آن‌ها خوانده نشد. اشتراک را با همان لینک دوباره اضافه کنید', 'افزودن اشتراک'], later: 'الان نه', ask: 'صاحب VPN درخواست عیب‌یابی کرده است' },
  tr: { settings: ['Bazı ayarlar sıfırlandı', 'Ayarlar dosyası bozulmuştu. Kill switch ve “Başlangıçta bağlan” ayarlarını denetleyin', 'Ayarları aç'],
    part: ['Bazı rota kuralları kayboldu', 'Kurallar dosyası bozulmuştu. Hangi sitelerin ve uygulamaların VPN’den geçtiğini denetleyin', 'Rotaları aç'], all: 'Rota kuralları sıfırlandı',
    subs: ['Abonelikler artık bu bilgisayarda yok', 'Dosyaları okunamadı. Aboneliği aynı bağlantıyla yeniden ekleyin', 'Abonelik ekle'], later: 'Şimdi değil', ask: 'VPN sahibi tanılama istiyor' },
};

// ---- the screen as a person sees it: the design's template with the message put in as the app does it
const file = (path) => readFileSync(new URL(path, import.meta.url), 'utf8');
const INDEX = file('../src/screens/index.ts'), MSG = INDEX.match(/^const ASK = `(.*)`;$/m)?.[1];
const PLACE = INDEX.match(/if \(name === 'Main'\) markup = before\(markup, '([^']*)', ASK\);/)?.[1];
assert.ok(MSG && PLACE, 'screens/index.ts: the message is not put on Home');
const at = (v, path) => path.trim().split('.').reduce((x, key) => x?.[key], v);
const seen = (html, v) => {
  for (let was; was !== html;) {
    was = html;
    html = html.replace(/<sc-if value="\{\{([^}]*)\}\}"[^>]*>((?:(?!<\/?sc-if)[\s\S])*)<\/sc-if>/g, (_, path, inside) => (at(v, path) ? inside : ''));
  }
  return html;
};
const text = (html, v) => html.replace(/<[^>]*>/g, ' ').replace(/\{\{([^}]*)\}\}/g, (_, path) => at(v, path) ?? '').replace(/[\s\u200f]+/g, ' ').trim();
const read = (lang, name) => file(`../src/screens/${lang}/${name}`);
const drawing = async (lang, name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(lang, name + '.logic.js')
  .replace(/^import .*$/m, 'class DCLogic { state = {}; constructor(props = {}) { this.props = props; } setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() { DREW.n++; } }').replace('this.mxBoot();', '')))).default;
globalThis.DREW = { n: 0 };

// the words are shown whole, and nothing points at the subscription: it is not the one that speaks
const CSS = file('../src/ask.css');
assert.match(CSS, /\.ak-m\.lost \.tx span\{display:block[;}]/, 'ask.css: the text is cut to two lines'); assert.match(CSS, /\.ak-m\.lost::before\{display:none\}/, 'ask.css: the tail is there');

for (const lang of Object.keys(SAY)) {
  document.documentElement.lang = lang;
  const say = SAY[lang], MAIN = read(lang, 'Main.html'), Home = liveHome(await drawing(lang, 'Main'));
  assert.equal(MAIN.split(PLACE).length, 2, `${lang}: no place for the message`);
  let open;
  // Home as it is opened. list: null, the service has not said
  const home = async (damaged, list = [sub], more = {}) => {
    open?.componentWillUnmount(); open?.count(false);
    kept = {}; events = {}; went = []; answer = { status: more.status ?? status('off'), 'settings.get': { mode: 'vpn', kill_switch: 'while' }, 'subs.list': list ? { subs: list } : () => new Promise(none), 'routes.get': { mode: 'all', effective: 'all' },
      'servers.hosts': { hosts: {} }, take_link: '', 'damaged.get': damaged, 'damaged.seen': ({ file: f }) => (answer['damaged.get'] = { ...answer['damaged.get'], [f]: f === 'routes' ? '' : false }), ...more.answer };
    calls = []; const h = open = Object.assign(new Home(), { pingNodes: none, context: (to) => went.push(to) });
    h.componentDidMount(); await settle(); await settle(); return h;
  };
  const shown = (h) => { const v = h.renderVals(), html = seen(MSG, v); return html && { v: v.ask, text: text(html, v), cls: text(html.match(/<section class="([^"]*)"/)[1], v), buttons: [...html.matchAll(/<button[^>]*onClick="\{\{([^}]*)\}\}"[^>]*>([\s\S]*?)<\/button>/g)].map(([, path, inside]) => [text(inside, v), at(v, path)]) }; };
  const title = (h) => shown(h)?.v?.title ?? '';
  const press = async (h, word, how = { detail: 1 }) => { const hit = shown(h).buttons.filter(([t]) => t === word); assert.equal(hit.length, 1, `${lang}: "${word}" is there ${hit.length} times`); hit[0][1](how); await settle(); };
  const told = () => calls.filter(([c]) => c === 'damaged.seen').map(([, p]) => p.file), asked = () => calls.filter(([c]) => c === 'damaged.get').length;

  // ---- each message: its words whole, its buttons, where the first one leads and what is sent
  for (const [it, damaged, [head, why, go], to, list] of [
    ['settings', lost({ settings: true }), say.settings, 'Settings', [sub]], ['routes, part', lost({ routes: 'part' }), say.part, 'Routes', [sub]],
    ['routes, all', lost({ routes: 'all' }), [say.all, ...say.part.slice(1)], 'Routes', [sub]], ['subs', lost({ subs: true }), say.subs, '', []]]) {
    let h = await home(damaged, list), m = shown(h); assert.ok(m, `${lang}, ${it}: nothing is said`);
    assert.equal(m.text, [head, why, go, say.later].join(' '), `${lang}, ${it}: the words`); assert.equal(m.cls, 'ak-m lost', `${lang}, ${it}: the look`);
    assert.deepEqual([asked(), told()], [1, []], `${lang}, ${it}: what is sent before a press`);
    await press(h, go, { detail: 2 }); await press(h, say.later, { detail: 2 }); assert.deepEqual([went, told()], [[], []], `${lang}, ${it}: the second half of a double click`);
    let field = 0; drawn = { '.onb-in input': { focus: () => { field++; } } }; await press(h, go); drawn = {};
    if (to) { assert.deepEqual([went, told(), field], [[to], [it.split(',')[0]], 0], `${lang}, ${it}: "${go}"`); assert.equal(title(h), '', `${lang}, ${it}: told, and still there`); }
    else assert.deepEqual([went, told(), field, title(h)], [[], [], 1, head], `${lang}, ${it}: "${go}"`);
    h = await home(damaged, list); await press(h, say.later); assert.deepEqual([went, told(), title(h)], [[], [it.split(',')[0]], ''], `${lang}, ${it}: "${say.later}"`);
    h = await home(answer['damaged.get'], list); assert.equal(title(h), '', `${lang}, ${it}: told twice`);
  }

  // ---- one at a time: the subscriptions, the settings, the rules, then support
  const every = lost({ settings: true, routes: 'all', subs: true });
  { const h = await home(every, []); assert.equal(title(h), say.subs[0], `${lang}: the first of three`); await press(h, say.later); assert.equal(title(h), say.settings[0], `${lang}: the second of three`);
    await press(h, say.later); assert.equal(title(h), say.all, `${lang}: the third of three`); await press(h, say.later); assert.equal(title(h), ''); assert.deepEqual(told(), ['subs', 'settings', 'routes'], `${lang}: what the service was told`); }
  { const h = await home(lost({ settings: true, routes: 'part' }), [asking]); assert.equal(title(h), say.settings[0], `${lang}: support goes before the settings`); await press(h, say.later); assert.equal(title(h), say.part[0], `${lang}: support goes before the rules`);
    await press(h, say.later); let m = shown(h); assert.equal(m.v.title, say.ask, `${lang}: support's request does not come after`); assert.equal(m.cls, 'ak-m', `${lang}: the look of support's request`); assert.equal(kept['ask.hid'], undefined);
    await press(h, say.later, { detail: 2 }); m.v.open({ detail: 2 }); assert.deepEqual([title(h), went], [say.ask, []], `${lang}: a double click puts support's request off too, or opens it`);
    await press(h, say.later); assert.deepEqual([title(h), kept['ask.hid'], told()], ['', 'q1', ['settings', 'routes']], `${lang}: support's request is put off as before`); }

  // ---- the subscriptions: only while the list is known and empty; the service ends the note itself once one is added
  assert.equal(title(await home(every, [sub])), say.settings[0], `${lang}: "${say.subs[0]}" beside a subscription`);
  assert.equal(title(await home(every, null)), '', `${lang}: something is said before the list is known`);
  { const h = await home(lost({ subs: true }), []); answer['damaged.get'] = lost(); const n = asked(); events['mg://subs'].forEach((f) => f({ payload: { subs: [sub] } })); assert.equal(title(h), '', `${lang}: a subscription came, and the message stays`); await settle();
    assert.equal(asked(), n + 1, `${lang}: the list changed, and the service is not asked`); events['mg://subs'].forEach((f) => f({ payload: { subs: [] } })); await settle(); assert.equal(title(h), '', `${lang}: the subscription was removed by the person, and is called lost`);
    assert.equal(asked(), n + 1, `${lang}: asked with nothing to learn`); assert.deepEqual(told(), []); }
  { const h = await home(lost({ subs: true }), []), n = asked(); events['mg://subs'].forEach((f) => f({ payload: { subs: [] } })); await settle(); assert.deepEqual([asked(), title(h)], [n, say.subs[0]], `${lang}: asked again for a list that is still empty`); }
  { // the subscription came before the answer to an older question: that answer is asked for once more, and only once
    const [getCall, waits] = later(), h = await home(getCall, []); events['mg://subs'].forEach((f) => f({ payload: { subs: [sub] } })); waits[0].yes(lost({ subs: true })); await settle(); assert.equal(waits.length, 2, `${lang}: an answer of before the subscription is believed`);
    waits[1].yes(lost()); await settle(); events['mg://subs'].forEach((f) => f({ payload: { subs: [] } })); await settle(); assert.deepEqual([title(h), waits.length], ['', 2], `${lang}: a subscription that the person removed is called lost`);
    const [again, more] = later(), g = await home(again, [sub]); for (let i = 0; i < 3; i++) { more[i]?.yes(lost({ subs: true })); await settle(); } assert.equal(more.length, 2, `${lang}: it asks without end`); assert.equal(title(g), ''); }
  { // Enter held down on a button does not press what the focus was moved to: the next message, or the field, which takes the clipboard's link
    const h = await home(every, []); let field = 0; h.onEnter = () => { field++; };
    const key = (name, repeat) => { let stopped = 0; h.onKeyDown({ key: name, repeat, target: { closest: () => null }, preventDefault: () => { stopped++; } }); return [stopped, field]; };
    assert.deepEqual([key('Enter', true), key('Enter', false), key('Tab', true)], [[1, 0], [0, 1], [0, 2]], `${lang}: a key held down`); }

  // ---- an old service, no service, one that starts again
  for (const code of ['unknown_method', 'service_down']) { const h = await home(refuse(code), [asking]); assert.equal(title(h), say.ask, `${lang}: ${code}`); assert.equal(title(await home(refuse(code), [])), '', `${lang}: ${code}, an empty list`); }
  { const h = await home(lost()); assert.equal(title(h), ''); answer['damaged.get'] = lost({ routes: 'part' }); events['mg://service'].forEach((f) => f({ payload: { up: false } })); await settle(); assert.equal(asked(), 1);
    events['mg://service'].forEach((f) => f({ payload: { up: true } })); await settle(); assert.deepEqual([asked(), title(h)], [2, say.part[0]], `${lang}: the service is back, and is not asked`);
    // told, and the file damaged once more: that is news
    await press(h, say.later); assert.equal(title(h), ''); answer['damaged.get'] = lost({ routes: 'all' }); events['mg://service'].forEach((f) => f({ payload: { up: true } })); await settle(); assert.equal(title(h), say.all, `${lang}: a later damage is not told`); }

  // ---- the service could not note it: away until Home is opened again
  { const no = { answer: { 'damaged.seen': refuse('service_error') } }, h = await home(lost({ settings: true, routes: 'all' }), [sub], no); await press(h, say.later); assert.equal(title(h), say.all, `${lang}: refused, and still there`);
    events['mg://service'].forEach((f) => f({ payload: { up: true } })); await settle(); assert.equal(title(h), say.all, `${lang}: refused, and back at once`); assert.equal(title(await home(lost({ settings: true }), [sub], no)), say.settings[0], `${lang}: refused, and never said again`); }

  // ---- pressed twice before the answer; answers that come late or in another order
  { const [seenCall, waits] = later(), h = await home(lost({ settings: true, routes: 'all' }), [sub], { answer: { 'damaged.seen': seenCall } }), { v } = shown(h);
    v.hide({ detail: 1 }); v.hide({ detail: 1 }); v.open({ detail: 1 }); await settle(); assert.deepEqual(told(), ['settings'], `${lang}: a second press sends more`); assert.equal(title(h), say.all, `${lang}: the message waits for the answer`);
    await press(h, say.later); assert.equal(title(h), '');
    waits[0].yes(lost({ routes: 'all' })); await settle(); assert.equal(title(h), '', `${lang}: the answer about one file brings back the other`);
    waits[1].yes(lost()); await settle(); assert.equal(title(h), ''); }
  { const [getCall, waits] = later(), h = await home(getCall); waits[0].yes(lost({ settings: true })); await settle(); assert.equal(title(h), say.settings[0]);
    events['mg://service'].forEach((f) => f({ payload: { up: true } })); await settle(); assert.equal(waits.length, 2); await press(h, say.later); assert.equal(title(h), ''); // noted already, and the question was asked before
    waits[1].yes(lost({ settings: true })); await settle(); assert.equal(title(h), '', `${lang}: a late answer brings back what was put away`); }
  { // asked again while the note is made: the answer to the older one still ends its message
    const [getCall, gets] = later(), [seenCall, seens] = later(), h = await home(getCall, [sub], { answer: { 'damaged.seen': seenCall } }); gets[0].yes(lost({ settings: true })); await settle(); await press(h, say.later);
    events['mg://service'].forEach((f) => f({ payload: { up: true } })); await settle(); gets[1].yes(lost({ settings: true, routes: 'part' })); await settle(); assert.equal(title(h), say.part[0]); seens[0].yes(lost()); await settle(); assert.equal(title(h), say.part[0], `${lang}: an older answer goes over a newer`); }
  { const [getCall, waits] = later(), h = await home(getCall); h.componentWillUnmount(); const n = DREW.n; waits[0].yes(lost({ settings: true })); await settle(); assert.equal(DREW.n, n, `${lang}: drawn after another screen was opened`); }

  // ---- the focus: with the last message gone it goes to the subscription's name; the next message, and others, keep theirs
  for (const [on, left, to] of [[true, false, 1], [true, true, 0], [false, false, 0]]) {
    const h = await home(lost()); let n = 0; document.activeElement = { closest: (q) => (on && q === '.ak-m' ? {} : null) }; const was = h.getSnapshotBeforeUpdate(); document.activeElement = null;
    drawn = { '.subsel': { focus: () => { n++; } }, ...(left ? { '.ak-m': {} } : {}) }; h.componentDidUpdate({}, {}, was); drawn = {}; assert.equal(n, to, `${lang}: the focus, on the message: ${on}, another came: ${left}`);
  }

  // ---- the card on the left is as it was, and both are there: the clock, the pause, the sign-in, the failure, the VPN on
  for (const [it, s] of Object.entries({ clock: status('error', { error: 'cert_rejected', clock_off_s: -10800 }), pause: status('paused', { pause: { state: 'on', until_unix: sec() + 900, open: true } }),
    'sign-in': status('reconnecting', { portal: { state: 'found', held: true, found_unix: 5 } }), 'network open': status('reconnecting', { portal: { state: 'open', held: true, found_unix: 5, until_unix: sec() + 900 } }), failure: status('error', { error: 'tunnel_failed' }), on: status('connected') })) {
    const left = async (damaged) => { const h = await home(damaged, [sub], { status: s }), v = h.renderVals(); h.count(false); return [title(h), text(seen(MAIN, v), v).replace(/\d+(:\d\d)+/g, 'T'), v.csCls, v.pwLabel, v.rdDiag, v.nb?.c]; };
    const [no, ...was] = await left(refuse('unknown_method')), [yes, ...now] = await left(lost({ settings: true })); assert.deepEqual([no, yes], ['', say.settings[0]], `${lang}: beside the ${it}`); assert.deepEqual(now, was, `${lang}: the ${it} is not as it was`);
  }
  open.componentWillUnmount(); open.count(false); open = undefined;
}
console.log('damaged files: the words, the order, the buttons, an old service, a refusal, late answers, the focus and the cards beside them, in', Object.keys(SAY).length, 'languages');
