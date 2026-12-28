// What this checks: "Active now" on Routes, in five languages: the programs that are online and the way each goes, as the service
// counts them (flows.now). It is asked when the sheet opens and every 2 s while it is open and the window is seen, and never else; an
// answer that comes after is dropped. A row keeps its place, stays open and keeps the focus while others come and go. A rule goes to
// the list that the service reads in this mode, by the code of the Programs tab, and changes no number by itself. In "Everything", and
// for a program that is not known, there is no rule and it is said why. Without the VPN and in the bypass it says what is so.
// In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-flows.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

const WORDS = { // the boards', and the numbers in the forms of the language
  en: { title: 'Active now', sub: 'Programs online and their way', V: 'Through VPN', D: 'Direct', B: 'Bypass', M: 'Mixed', badge: 'Rule', isV: 'Rule: always through VPN', isD: 'Rule: always direct', drop: 'Remove rule', unknown: 'The program is not identified, so it can’t have a rule', all: 'Program rules don’t apply in “Everything” mode: all traffic goes through VPN', foot: 'The list lives while this window is open. It is not saved or sent anywhere', none: 'Nothing is online now', off: 'VPN is off, everything goes direct', toV: 'Always through VPN', toD: 'Always direct', sys: 'System service', close: 'Close',
    n: ['1 connection through VPN', '2 connections direct', '5 connections through bypass', '5 connections through VPN, 2 direct', '21 connections through VPN, 1 direct, 3 through bypass', '1 connection direct, 1 through bypass'] },
  ru: { title: 'Что идёт сейчас', sub: 'Программы в сети и их путь', V: 'Через VPN', D: 'Напрямую', B: 'Обход', M: 'По-разному', badge: 'Правило', isV: 'Правило: всегда через VPN', isD: 'Правило: всегда напрямую', drop: 'Убрать правило', unknown: 'Программа не определена, правило для неё не задать', all: 'В режиме «Всё» правила программ не действуют: всё идёт через VPN', foot: 'Список живёт, пока открыто это окно. Никуда не записывается и не отправляется', none: 'Сейчас ничего не идёт', off: 'VPN выключен, всё идёт напрямую', toV: 'Всегда через VPN', toD: 'Всегда напрямую', sys: 'Системная служба', close: 'Закрыть',
    n: ['1 соединение через VPN', '2 соединения напрямую', '5 соединений через обход', '5 соединений через VPN, 2 напрямую', '21 соединение через VPN, 1 напрямую, 3 через обход', '1 соединение напрямую, 1 через обход'] },
  zh: { title: '当前联网程序', sub: '正在联网的程序及其路径', V: '经过 VPN', D: '直连', B: '绕过', M: '混合', badge: '规则', isV: '规则：始终经过 VPN', isD: '规则：始终直连', drop: '移除规则', unknown: '无法识别具体程序，因此不能设置规则', all: '“全部”模式下程序规则不生效：所有流量都经过 VPN', foot: '此列表仅在窗口打开时存在，不会保存或发送到任何地方', none: '当前没有程序联网', off: 'VPN 已关闭，所有流量直连', toV: '始终经过 VPN', toD: '始终直连', sys: '系统服务', close: '关闭',
    n: ['1 个连接经过 VPN', '2 个连接直连', '5 个连接走绕过', '5 个连接经过 VPN，2 个直连', '21 个连接经过 VPN，1 个直连，3 个走绕过', '1 个连接直连，1 个走绕过'] },
  fa: { title: 'اکنون چه در جریان است', sub: 'برنامه‌های آنلاین و مسیرشان', V: 'از VPN', D: 'مستقیم', B: 'دور زدن', M: 'متفاوت', badge: 'قاعده', isV: 'قاعده: همیشه از VPN', isD: 'قاعده: همیشه مستقیم', drop: 'حذف قاعده', unknown: 'برنامه مشخص نیست، پس نمی‌شود برایش قاعده گذاشت', all: 'در حالت «همه‌چیز» قاعده‌های برنامه اثر ندارند: همه از VPN می‌گذرد', foot: 'این فهرست فقط تا باز بودن این پنجره هست. جایی ذخیره یا ارسال نمی‌شود', none: 'اکنون چیزی در جریان نیست', off: 'VPN خاموش است، همه‌چیز مستقیم می‌رود', toV: 'همیشه از VPN', toD: 'همیشه مستقیم', sys: 'سرویس سیستم', close: 'بستن',
    n: ['1 اتصال از VPN', '2 اتصال مستقیم', '5 اتصال از مسیر دور زدن', '5 اتصال از VPN، 2 اتصال مستقیم', '21 اتصال از VPN، 1 اتصال مستقیم، 3 اتصال از مسیر دور زدن', '1 اتصال مستقیم، 1 اتصال از مسیر دور زدن'] },
  tr: { title: 'Şu an ne çalışıyor', sub: 'Çevrim içi programlar ve yolları', V: 'VPN ile', D: 'Doğrudan', B: 'Atlatma', M: 'Karışık', badge: 'Kural', isV: 'Kural: her zaman VPN ile', isD: 'Kural: her zaman doğrudan', drop: 'Kuralı kaldır', unknown: 'Program belirlenemedi, bu yüzden kural eklenemez', all: '“Her şey” modunda program kuralları geçerli değil: her şey VPN üzerinden gider', foot: 'Liste bu pencere açıkken yaşar. Hiçbir yere kaydedilmez ya da gönderilmez', none: 'Şu an bir şey çalışmıyor', off: 'VPN kapalı, her şey doğrudan gidiyor', toV: 'Her zaman VPN ile', toD: 'Her zaman doğrudan', sys: 'Sistem hizmeti', close: 'Kapat',
    n: ['1 bağlantı VPN ile', '2 bağlantı doğrudan', '5 bağlantı atlatma ile', '5 bağlantı VPN ile, 2 doğrudan', '21 bağlantı VPN ile, 1 doğrudan, 3 atlatma ile', '1 bağlantı doğrudan, 1 atlatma ile'] },
};
const exe = (name) => `c:\\apps\\${name.toLowerCase()}.exe`;
const app = (name, vpn, direct = 0, bypass = 0, path = name && exe(name)) => ({ path, name, vpn, direct, bypass });
const MANY = [app('Vee', 1), app('Dee', 0, 2), app('Bee', 0, 0, 5), app('Chrome', 5, 2), app('Three', 21, 1, 3), app('Two', 0, 1, 1), app('', 0, 2)];

const service = () => {
  if (location.protocol !== 'http:') return;
  const handlers = [], heard = {}, said = [], real = window.setTimeout.bind(window);
  // every: what the 2 s of the sheet take here. hold: the answers wait for answer(). late: they are ready then
  Object.assign(window, { calls: [], sets: [], icons: [], late: [], hold: false, holdSet: false, refuse: {}, said, every: 120, waits: [], gone: false,
    flows: { source: 'tunnel', apps: [] }, mode: 'smart', route: undefined, state: 'connected', rules: { direct: [], vpn: [] } });
  window.setTimeout = (f, ms, ...a) => { if (ms === 2000) window.waits.push(ms); return real(f, ms === 2000 ? window.every : ms, ...a); };
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  for (const k of ['log', 'info', 'warn', 'error', 'debug']) console[k] = (...a) => said.push(a.map((x) => x?.stack ?? String(x)).join(' '));
  addEventListener('unhandledrejection', (e) => said.push('unhandled ' + JSON.stringify(e.reason)));
  const sel = (apps = []) => ({ collections: [], sites: [], apps });
  const routes = () => ({ mode: window.mode, region: 'none', effective: 'none', available: false, entries: 0, updated_unix: 0, rules: { direct: sel(window.rules.direct), vpn: sel(window.rules.vpn), block: sel() } });
  const status = () => ({ state: window.state, server: 'Germany', protocol: 'vless', error: '', step: '', since_unix: 1, route: window.route });
  const rpc = {
    'settings.get': () => ({ kill_switch: 'off' }), 'subs.list': () => ({ subs: [] }), status, 'routes.get': routes, 'routes.lists': () => ({ lists: [], unique: 0, duplicates: 0 }),
    'apps.list': () => ({ apps: [{ path: 'c:\\apps\\vee.exe', name: 'Vee', running: true }, { path: 'c:\\apps\\app-1.0.1\\moved.exe', file: 'c:\\apps\\app-2.0.0\\moved.exe', name: 'Moved', running: true }] }),
    'routes.set': (p) => { window.sets.push({ direct: p.direct.apps, vpn: p.vpn.apps }); window.rules = { direct: p.direct.apps, vpn: p.vpn.apps }; return routes(); },
    'settings.set': (p) => { if (p.route_mode) window.mode = p.route_mode; return {}; },
    'flows.now': () => structuredClone(window.flows),
  };
  const icon = () => { const b = new Uint8Array(4 + 4 * 4 * 4).fill(255); b.set([4, 0, 4, 0]); return b.buffer; };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener: (event, id) => { heard[event] = (heard[event] ?? []).filter((x) => x !== id); } };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return a.handler; }
      if (cmd === 'plugin:window|is_visible') return !window.gone;
      if (cmd === 'plugin:window|is_minimized') return window.gone;
      if (cmd === 'app_icon') { window.icons.push(a.path); if (a.path.includes('dee')) throw new Error('none'); return icon(); }
      if (cmd !== 'rpc') return null;
      const { method, params } = a;
      if (method === 'flows.now') window.calls.push(performance.now());
      if (window.refuse[method]) throw { code: window.refuse[method] };
      if (!rpc[method]) throw { code: 'unknown_method' };
      if (method === 'flows.now' && window.hold || method === 'routes.set' && window.holdSet) { const x = rpc[method](params); return new Promise((yes) => window.late.push(() => yes(x))); }
      return rpc[method](params);
    },
  };
};
// in the page
const tools = () => {
  const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)], rest = (ms = 60) => new Promise((r) => setTimeout(r, ms));
  const until = async (what, found) => { for (let i = 0; i < 100; i++) { const x = found(); if (x) return x; await rest(30); } throw new Error('not on the screen: ' + what); };
  // Farsi draws its own digits; the marks of the direction are not read
  const text = (e) => e?.textContent.trim().replace(/[۰-۹]/g, (d) => '۰۱۲۳۴۵۶۷۸۹'.indexOf(d)).replace(/\u200f/g, '').replace(/\u00a0/g, ' ') ?? null, shown = (e) => (e && getComputedStyle(e).display !== 'none' ? text(e) : null);
  const row = (name) => $$('.ex-ap').find((r) => text(r.querySelector('.tx b')) === name);
  const read = (r) => ({ name: text(r.querySelector('.tx b')), way: text(r.querySelector('.ex-wy')), dot: r.querySelector('.ex-wy').className.slice(-1), badge: shown(r.querySelector('.ex-rl')), open: r.querySelector('.ex-r').getAttribute('aria-expanded'),
    says: text(r.querySelector('.ex-ad > span')?.firstChild ?? null), note: shown(r.querySelector('.ex-ad em')), buttons: [...r.querySelectorAll('.ex-ad button')].map(text) });
  window.t = {
    rest, until,
    // the screen has the service's rules by then
    ready: () => until('the button', () => $('.ex-lb')).then(() => rest(80)),
    open: async () => { $('.ex-lb').focus(); $('.ex-lb').click(); await rest(); document.getAnimations().filter((a) => a.effect.getComputedTiming().endTime < 5000).forEach((a) => a.finish()); },
    sheet: () => { const s = $('.sheet.ex-lv'); if (!s) return null; const r = s.getBoundingClientRect(); return { title: text(s.querySelector('.sh-h b')), label: s.getAttribute('aria-label'), modal: s.getAttribute('aria-modal'), busy: s.getAttribute('aria-busy'), close: s.querySelector('.back').getAttribute('aria-label'), tops: $$('.ex-of').map(text), none: $('.ex-em') && $$('.ex-em').map(text).join(), rows: $$('.ex-ap').map(read), foot: text($('.sheet .ex-n')), whole: r.top >= 24 && r.bottom <= innerHeight - 24, wide: s.scrollWidth <= s.clientWidth }; },
    row: (name) => (row(name) ? read(row(name)) : null),
    toggle: async (name) => { const b = row(name).querySelector('.ex-r'); b.focus(); b.click(); await rest(); return read(row(name)); },
    press: async (name) => { const b = row(name).querySelector('.ex-ad button'); b.focus(); b.click(); await rest(80); return read(row(name)); },
    names: () => $$('.ex-ap .tx b').map(text),
    y: (name) => row(name).getBoundingClientRect().top,
    at: (s) => { const r = $(s).getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; },
    focus: () => { const a = document.activeElement; return a.matches('.ex-lb') ? 'button' : a.matches('.sheet.ex-lv') ? 'sheet' : a.closest('.ex-ap') ? text(a.closest('.ex-ap').querySelector('.tx b')) + (a.matches('.ex-r') ? '' : ': ' + text(a)) : a.tagName; },
    inert: () => [$('.content').inert, $('.rail').inert],
    icons: () => $$('.ex-ap').map((r) => [!!r.querySelector('img.mg-appic'), getComputedStyle(r.querySelector('.mono .gl')).display !== 'none']),
    // the numbers come anew by the next question
    next: async (apps, source = window.flows.source) => { window.flows = { source, apps }; const n = window.calls.length; await until('the next question', () => window.calls.length > n); await rest(30); },
    answer: async () => { window.hold = window.holdSet = false; window.late.splice(0).forEach((f) => f()); await rest(30); },
    asks: async (ms = 500) => { const n = window.calls.length; await rest(ms); return window.calls.length - n; },
  };
};

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate, send }) => {
  const page = (call) => evaluate(`window.t.${call}`), set = (what) => evaluate(`void Object.assign(window, ${JSON.stringify(what)})`);
  const next = (apps, source) => page(`next(${JSON.stringify(apps)}${source ? `, '${source}'` : ''})`);
  const w = WORDS.en;
  // before: what the service has when the page opens
  const start = async (before = {}, lang = 'en', opened = true) => {
    await evaluate(`localStorage.clear(); sessionStorage.setItem('before', ${JSON.stringify(JSON.stringify(before))})`);
    await open(`?screen=Routes&lang=${lang}`); await page('ready()');
    if (opened) await page('open()');
  };
  const tun = (apps, more) => ({ flows: { source: 'tunnel', apps }, ...more }), sys = (apps, more) => ({ flows: { source: 'system', apps }, state: 'off', ...more });
  const click = async (s, times = 1) => { const [x, y] = await page(`at('${s}')`); for (let n = 1; n <= times; n++) for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: n }); await page('rest()'); };
  const key = async (name, code, text) => { const k = { key: name, code: name, windowsVirtualKeyCode: code }; await send('Input.dispatchKeyEvent', { type: 'keyDown', text, ...k }); await send('Input.dispatchKeyEvent', { type: 'keyUp', ...k }); await page('rest()'); };
  const quiet = async (when) => assert.deepEqual(await evaluate('window.said.filter((x) => /unhandled|Warning|Error/.test(x))'), [], `${when}: said to the console`);
  await send('Emulation.setFocusEmulationEnabled', { enabled: true }); // a window without the focus stops its motions
  await open('');

  // ---- five languages
  for (const [lang, w] of Object.entries(WORDS)) {
    await start(tun(MANY), lang, false);
    assert.deepEqual(await evaluate(`[...document.querySelectorAll('.ex-lb .tx > *')].map((e) => e.textContent)`), [w.title, w.sub], lang);
    assert.equal(await page('asks(300)'), 0, `${lang}: asked before the sheet is open`);
    await page('open()');
    const got = await page('sheet()');
    const shape = { title: w.title, label: w.title, modal: 'true', busy: 'false', close: w.close, tops: [], none: null, foot: w.foot, whole: true, wide: true };
    assert.deepEqual({ ...got, rows: 0 }, { ...shape, rows: 0 }, lang);
    assert.deepEqual(got.rows.map((r) => [r.name, r.way, r.dot, r.badge, r.open]), [['Vee', w.V, 'V'], ['Dee', w.D, 'D'], ['Bee', w.B, 'B'], ['Chrome', w.M, 'M'], ['Three', w.M, 'M'], ['Two', w.M, 'M'], [w.sys, w.D, 'D']].map((r) => [...r, null, 'false']), `${lang}: the rows`);
    // one row is open at a time; what is always direct already has no such button
    for (const [i, name] of ['Vee', 'Dee', 'Bee', 'Chrome', 'Three', 'Two'].entries()) {
      const r = await page(`toggle('${name}')`);
      assert.deepEqual([r.open, r.says, r.note, r.buttons], ['true', w.n[i], null, name === 'Dee' ? [] : [w.toD]], `${lang}: ${name}`);
    }
    assert.equal((await page('sheet()')).rows.filter((r) => r.open === 'true').length, 1, `${lang}: one is open`);
    const u = await page(`toggle('${w.sys}')`); assert.deepEqual([u.says, u.note, u.buttons], [w.n[1], w.unknown, []], `${lang}: a program that is not known`);
    await page(`toggle('Vee')`); let r = await page(`press('Vee')`); assert.deepEqual([r.badge, r.note, r.buttons, r.says, r.way], [w.badge, w.isD, [w.drop], w.n[0], w.V], `${lang}: a rule`);
    r = await page(`press('Vee')`); assert.deepEqual([r.badge, r.note, r.buttons], [null, null, [w.toD]], `${lang}: and none`);
    if (lang === 'fa') { // after the Latin letters the next number would stand before them
      await page(`toggle('Chrome')`);
      const [vpn, two] = await evaluate(`(() => { const n = document.querySelector('.ex-ad > span').firstChild, x = (at) => { const g = document.createRange(); g.setStart(n, at); g.setEnd(n, at + 1); return g.getBoundingClientRect().left; }; return [x(n.data.indexOf('VPN')), x(n.data.search(/[2۲]/))]; })()`);
      assert.ok(vpn > two, 'fa: the numbers stand in the order they are read');
    }
    await start(tun(MANY, { mode: 'selected' }), lang); r = await page(`toggle('Dee')`); assert.deepEqual(r.buttons, [w.toV], `${lang}: selected`);
    assert.deepEqual((await page(`toggle('${w.sys}')`)).buttons, [], `${lang}: selected, not known`); await page(`toggle('Dee')`);
    r = await page(`press('Dee')`); assert.deepEqual([r.badge, r.note, r.buttons, r.way], [w.badge, w.isV, [w.drop], w.D], `${lang}: selected, a rule`);
    await start(tun(MANY.slice(0, 1), { mode: 'all' }), lang); assert.deepEqual((await page('sheet()')).tops, [w.all], `${lang}: everything`);
    await start(sys([app('Dee', 0, 2)]), lang); assert.deepEqual((await page('sheet()')).tops, [w.off], `${lang}: no VPN`); assert.deepEqual((await page(`toggle('Dee')`)).buttons, [w.toD], `${lang}: no VPN, a rule for later`);
    await next([], 'none'); const e = await page('sheet()'); assert.deepEqual([e.tops, e.none, e.rows], [[], w.none, []], `${lang}: nothing`);
    await quiet(lang);
  }

  // ---- when it is asked
  await start(tun(MANY)); await page('rest(500)');
  assert.ok(await page('asks()') >= 2, 'again and again while it is open'); assert.deepEqual(await evaluate('[...new Set(window.waits)]'), [2000], 'every 2 s');
  const never = async (why) => { assert.equal(await page('asks()'), 0, why); };
  await key('Escape', 27); await never('closed'); await page('open()'); assert.ok(await page('asks()') >= 2, 'opened again');
  await page('rest(10)'); await set({ gone: true }); await evaluate(`window.tell('tauri://resize')`); await never('minimized');
  await set({ gone: false }); assert.ok(await page('asks(600)') >= 1, 'and back');
  await set({ gone: true }); await evaluate(`window.tell('tauri://close-requested')`); await never('hidden to the tray'); assert.ok(await page('sheet()'), 'the sheet stays'); await set({ gone: false }); assert.ok(await page('asks(600)') >= 1, 'and back from there');
  await evaluate(`(Object.defineProperty(document, 'hidden', { value: true, configurable: true }), document.dispatchEvent(new Event('visibilitychange')))`); await never('the page is hidden');
  await evaluate(`void delete document.hidden`); assert.ok(await page('asks(600)') >= 1, 'and seen');
  await evaluate(`void dispatchEvent(new CustomEvent('mg-nav', { detail: 'Diag' }))`); await page('rest()'); await never('another screen'); await quiet('when it is asked');
  // one question at a time; an answer that comes after the sheet was closed, or the window went away, is of no use
  await start(tun([app('Old', 1)], { hold: true })); assert.deepEqual([await page('asks()'), (await page('sheet()')).busy, (await page('sheet()')).none, (await page('sheet()')).rows], [0, 'true', '', []], 'no answer yet: nothing is claimed');
  await key('Escape', 27); await set({ flows: { source: 'tunnel', apps: [app('New', 1)] } }); await evaluate('window.kept = window.late.splice(0)'); await page('open()');
  await evaluate('window.kept.forEach((f) => f())'); await page('rest()'); assert.deepEqual([(await page('sheet()')).rows, (await page('sheet()')).busy], [[], 'true'], 'an answer to the sheet before'); await page('answer()'); assert.deepEqual(await page('names()'), ['New']);
  await set({ hold: true }); await page('rest(200)'); await set({ gone: true, flows: { source: 'tunnel', apps: [app('Later', 1)] } }); await evaluate(`window.tell('tauri://resize')`); await page('answer()'); assert.deepEqual(await page('names()'), ['New'], 'an answer to a window that is away');
  // no answer: as the rest of Routes, what is there stays, and it goes on asking
  await start(tun([], { refuse: { 'flows.now': 'unknown_method' } })); assert.deepEqual([(await page('sheet()')).busy, (await page('sheet()')).none, (await page('sheet()')).tops], ['true', '', []], 'a service that does not answer');
  await set({ refuse: {} }); await next([app('Vee', 1)]); assert.deepEqual(await page('names()'), ['Vee']); await set({ refuse: { 'flows.now': 'timeout' } }); assert.ok(await page('asks()') >= 2); assert.deepEqual(await page('names()'), ['Vee'], 'one refusal'); await quiet('no answer');

  // ---- a row keeps its place
  const list = ['A', 'B', 'C', 'D'].map((n, i) => app(n, 4 - i));
  await start(tun(list)); await page(`toggle('C')`);
  const y = () => page(`y('C')`), was = await y();
  await next([app('X', 9), list[3], app('C', 7), app('Y', 8), list[1], list[0]]);
  assert.deepEqual([await page('names()'), await y()], [['A', 'B', 'C', 'D', 'X', 'Y'], was], 'the new ones go to the end, and nothing moves');
  assert.deepEqual([(await page(`row('C')`)).says, (await page(`row('C')`)).open, await page('focus()')], ['7 connections through VPN', 'true', 'C'], 'the numbers are new, the row is the same');
  await page(`toggle('C')`); assert.equal(await y(), was, 'closing it moves nothing'); await page(`toggle('C')`);
  await next([list[2], list[3]]); assert.deepEqual([await page('names()'), await page('focus()'), (await page(`row('C')`)).open], [['C', 'D'], 'C', 'true'], 'those that went are gone');
  await next([list[3]]); assert.deepEqual([await page('names()'), await page('focus()')], [['D'], 'sheet'], 'the row with the focus went: the focus is not lost');
  await next([list[3], ...Array.from({ length: 20 }, (_, i) => app('P' + i, 1))]); const big = await page('sheet()'); assert.deepEqual([big.rows.length, big.whole], [21, true], 'many');
  await start(tun(list, { mode: 'all' })); await next([...list, ...Array.from({ length: 20 }, (_, i) => app('P' + i, 1))]); assert.equal((await page('sheet()')).whole, true, 'many, with a line over them');
  // the same name twice: the open one is told by its path
  await next([app('Twin', 1, 0, 0, 'c:\\a\\twin.exe'), app('Twin', 0, 3, 0, 'c:\\b\\twin.exe')]); await page(`toggle('Twin')`); assert.deepEqual((await page('sheet()')).rows.map((r) => r.open), ['true', 'false']); await quiet('the rows');

  // ---- the rule
  const sets = () => evaluate('window.sets.splice(0)');
  await start(tun([app('Vee', 5), app('Dee', 0, 1)], { rules: { direct: [exe('Kept')], vpn: [exe('Other')] } })); await page(`toggle('Vee')`); await set({ holdSet: true });
  let r = await page(`press('Vee')`); assert.deepEqual([r.badge, r.buttons], [null, [w.toD]], 'nothing is said before the service has it');
  assert.deepEqual([await page('answer()').then(() => sets()), (await page(`row('Vee')`)).badge], [[{ direct: [exe('Kept'), exe('Vee')], vpn: [exe('Other')] }], w.badge], 'always direct');
  await page('rest(300)'); r = await page(`row('Vee')`); assert.deepEqual([r.way, r.says], [w.V, '5 connections through VPN'], 'the open connections go as they went');
  assert.equal(await page('focus()'), 'Vee', 'the button is gone, the focus is not');
  await next([app('Vee', 4, 1), app('Dee', 0, 1)]); assert.equal((await page(`row('Vee')`)).says, '4 connections through VPN, 1 direct', 'by the service’s count');
  await page(`press('Vee')`); assert.deepEqual(await sets(), [{ direct: [exe('Kept')], vpn: [exe('Other')] }], 'removed');
  await set({ refuse: { 'routes.set': 'bad_params' } }); r = await page(`press('Vee')`); assert.deepEqual([r.badge, r.buttons], [null, [w.toD]], 'refused'); await quiet('refused');
  // the Programs tab has the same rule
  await set({ refuse: {} }); await page(`press('Vee')`); await key('Escape', 27); await evaluate(`document.querySelectorAll('.utabs button')[1].click()`); await page('rest(100)'); assert.equal(await evaluate(`document.querySelector('.grid.apps .tile').getAttribute('aria-pressed')`), 'true', 'the Programs tab');
  await start(tun([app('Dee', 0, 5), app('Vee', 3)], { mode: 'selected', rules: { direct: [exe('Dee')], vpn: [exe('Vee')] } })); assert.deepEqual((await page('sheet()')).rows.map((r) => r.badge), [null, w.badge], 'the rules of the other mode are not these');
  await page(`toggle('Dee')`); await page(`press('Dee')`); assert.deepEqual(await sets(), [{ direct: [exe('Dee')], vpn: [exe('Dee'), exe('Vee')] }], 'always through the VPN');
  // a rule outlives an update of the program: it is shown, and removed, by the path that it was given
  const OLD = ['c:\\apps\\app-1.0.1\\moved.exe', 'c:\\program files\\windowsapps\\a.b_1.2_x64__q\\s.exe'], NOW = ['c:\\apps\\app-2.0.0\\moved.exe', 'c:\\program files\\windowsapps\\a.b_1.3_x64__q\\s.exe'];
  await start(tun([app('Moved', 1, 0, 0, NOW[0]), app('Store', 1, 0, 0, NOW[1]), app('Named', 1, 0, 0, 'c:\\apps\\app-2\\moved.exe')], { rules: { direct: OLD, vpn: [] } })); assert.deepEqual((await page('sheet()')).rows.map((r) => r.badge), [w.badge, w.badge, null], 'another version');
  await page(`toggle('Moved')`); await page(`press('Moved')`); assert.deepEqual(await sets(), [{ direct: [OLD[1]], vpn: [] }], 'the rule of another version is removed');
  // "Everything": why, and no rule
  await start(tun([app('Vee', 1)], { mode: 'all', rules: { direct: [exe('Vee')], vpn: [exe('Vee')] } })); r = await page(`toggle('Vee')`); assert.deepEqual([r.badge, r.note, r.buttons, (await page('sheet()')).tops], [null, null, [], [w.all]], 'everything');
  for (const state of ['connecting', 'reconnecting']) { await start(sys([app('Vee', 0, 1)], { state })); r = await page('sheet()'); assert.deepEqual([r.tops, r.rows.length], [[], 1], `${state}: the internet is open, and it is not said that the VPN is off`); }
  await start(sys([app('Vee', 0, 1)], { mode: 'all' })); r = await page(`toggle('Vee')`); assert.deepEqual([r.buttons, (await page('sheet()')).tops], [[], [w.off]], 'everything, and the VPN is off');
  // the VPN comes up: asked at once, and the rows of the moment before do not say that it is off
  await start(sys([app('Vee', 0, 1)], { every: 60000 })); await set({ hold: true, state: 'connected', flows: { source: 'tunnel', apps: [app('Vee', 1)] } });
  await evaluate(`window.tell('mg://status', { state: 'connected', server: 'Germany', protocol: 'vless', error: '', step: '', since_unix: 1 })`); await page('rest()'); assert.deepEqual((await page('sheet()')).tops, [], 'connected, no answer yet');
  await page('answer()'); assert.equal((await page(`row('Vee')`)).way, w.V, 'connected');
  // a rule is offered only for what the service takes one for
  await start(tun([app('Setup', 1, 0, 0, 'c:\\temp\\setup.tmp'), app('Share', 1, 0, 0, '\\\\nas\\share.exe')])); for (const n of ['Setup', 'Share']) assert.deepEqual((await page(`toggle('${n}')`)).buttons, [], `${n}: no rule can be set`);
  // the bypass reads the programs that go direct, whatever mode the VPN is set to, and nothing in it goes through the VPN
  for (const mode of ['smart', 'selected', 'all']) {
    await start(tun([app('Bee', 0, 1, 2), app('Dee', 0, 1), app('Cee', 0, 0, 1)], { mode, route: 'bypass', rules: { direct: [exe('Cee')], vpn: [exe('Bee')] } }));
    const s = await page('sheet()'); assert.deepEqual([s.tops, s.rows.map((r) => [r.way, r.badge])], [[], [[w.M, null], [w.D, null], [w.B, w.badge]]], `the bypass, ${mode}`);
    r = await page(`toggle('Bee')`); assert.deepEqual([r.says, r.buttons], ['1 connection direct, 2 through bypass', [w.toD]], `the bypass, ${mode}`); await page(`press('Bee')`); assert.deepEqual(await sets(), [{ direct: [exe('Bee'), exe('Cee')], vpn: [exe('Bee')] }], `the bypass, ${mode}`);
  }
  await quiet('the rule');

  // ---- the icons, by the file that is there now
  await start(tun([app('Vee', 1), app('Dee', 1), app('Moved', 1, 0, 0, OLD[0]), app('', 1)])); await page('rest(150)'); await next([app('Dee', 1), app('Vee', 1), app('Moved', 1, 0, 0, OLD[0]), app('', 1)]);
  assert.deepEqual([await page('icons()'), await evaluate('window.icons')], [[[true, false], [false, true], [true, false], [false, true]], [exe('Vee'), exe('Dee'), NOW[0]]], 'the icons: each asked once');

  // ---- the sheet
  await start(tun(MANY), 'en', false); await evaluate(`document.querySelector('.ex-lb').focus()`); await key('Enter', 13, '\r');
  assert.deepEqual([await page('focus()'), await page('inert()')], ['sheet', [true, true]], 'the keyboard goes in'); await key('Tab', 9); await key('Tab', 9); assert.equal(await page('focus()'), 'Vee'); await key('Enter', 13, '\r'); assert.equal((await page(`row('Vee')`)).open, 'true'); await key('Tab', 9); assert.equal(await page('focus()'), 'Vee: ' + w.toD);
  await key('Escape', 27); assert.deepEqual([await page('sheet()'), await page('focus()'), await page('inert()')], [null, 'button', [false, false]], 'Escape');
  await click('.ex-lb', 2); assert.ok(await page('sheet()'), 'a double click opens it and does not close it'); await click('.sheet.ex-lv .back'); assert.deepEqual([await page('sheet()'), await page('focus()')], [null, 'button'], 'the cross');
  await click('.ex-lb'); const [x, y2] = [4, 300]; for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x, y: y2, button: 'left', clickCount: 1 }); await page('rest()'); assert.equal(await page('sheet()'), null, 'a click beside it');
  await page('open()'); assert.deepEqual((await page('sheet()')).rows.map((r) => r.open), MANY.map(() => 'false'), 'opened anew: nothing is kept'); await quiet('the sheet');
}, `(${service})(); if (location.protocol === 'http:') Object.assign(window, JSON.parse(sessionStorage.getItem('before') ?? '{}')); (${tools})();`);
console.log('active now: ok');
process.exit(0); // the page's socket is still open
