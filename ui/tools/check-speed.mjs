// What this checks: the speed card of Diagnostics, in five languages: every state in the board's words and with whole numbers from the
// service, the scale that grows, and what one measurement may use, before the press. A measurement begins at a press and at
// nothing else, and not before the service has told what it may use; leaving the screen or its results, minimizing or hiding the window ends it; a stopped one gives no number and leaves what was there. The
// one without VPN is asked about once, and is not offered when the kill switch is "Always" or the service refuses it. The check of the
// network and the measurement are never made at one time. A screen reader is not told the number twice a second, the focus is
// not lost, and no answer of the service, however broken, breaks the screen.
// In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-speed.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

const WORDS = { // the boards', and what a measurement may use
  en: { name: 'Speed', idle: 'Press to measure', idleS: 'Not measured yet', run: 'Measuring…', runS: 'Internet will slow down during the test', ok: 'Down through VPN, VLESS · TCP', even: 'The speed is steady', drop: 'It started at 90 Mbps, then dropped to 12: this happens when the internet provider limits speed', err: 'The test server did not respond', errS: 'This does not affect VPN', off: 'VPN is not running now', connect: 'Connect', ask: 'The test without VPN goes direct', askS: 'The test server will see your IP', cmp: 'Down: with and without VPN', via: 'Through VPN', wo: 'Without VPN', down: 'Down', up: 'Up', go: 'Measure speed', stop: 'Stop', cancel: 'Cancel', direct: 'Measure without VPN', compare: 'Compare without VPN', at: 'Mbps, server: {s}', beside: 'Mbps direct', mb: 'The test will use up to {n} MB of traffic', net: 'No internet' },
  ru: { name: 'Скорость', idle: 'Нажмите, чтобы замерить', idleS: 'Ещё не мерили', run: 'Меряем…', runS: 'На время замера интернет замедлится', ok: 'Вниз через VPN, VLESS · TCP', even: 'Скорость ровная', drop: 'Начиналось с 90 Мбит/с, потом упало до 12: так бывает, когда скорость режет интернет-провайдер', err: 'Сервер замера не ответил', errS: 'На VPN это не влияет', off: 'Сейчас VPN не работает', connect: 'Подключить', ask: 'Замер без VPN пойдёт напрямую', askS: 'Сервер замера увидит ваш IP', cmp: 'Вниз: через VPN и без него', via: 'Через VPN', wo: 'Без VPN', down: 'Вниз', up: 'Вверх', go: 'Замерить скорость', stop: 'Остановить', cancel: 'Отмена', direct: 'Замерить без VPN', compare: 'Сравнить без VPN', at: 'Мбит/с, сервер: {s}', beside: 'Мбит/с напрямую', mb: 'Замер потратит до {n} МБ трафика', net: 'Нет интернета' },
  zh: { name: '速度', idle: '点击开始测速', idleS: '尚未测速', run: '正在测速…', runS: '测速期间网络会变慢', ok: '经 VPN 下载，VLESS · TCP', even: '速度平稳', drop: '开始为 90 Mbps，随后降至 12：运营商限速时会这样', err: '测速服务器未响应', errS: '这不影响 VPN', off: 'VPN 当前未运行', connect: '连接', ask: '不用 VPN 的测速将直连', askS: '测速服务器会看到您的 IP', cmp: '下载：用与不用 VPN', via: '经过 VPN', wo: '不用 VPN', down: '下载', up: '上传', go: '测速', stop: '停止', cancel: '取消', direct: '不用 VPN 测速', compare: '与不用 VPN 时比较', at: 'Mbps，服务器：{s}', beside: 'Mbps 直连', mb: '测速最多消耗 {n} MB 流量', net: '无网络连接' },
  fa: { name: 'سرعت', idle: 'برای اندازه‌گیری بزنید', idleS: 'هنوز اندازه‌گیری نشده', run: 'در حال اندازه‌گیری…', runS: 'هنگام اندازه‌گیری اینترنت کند می‌شود', ok: 'دریافت از VPN، VLESS · TCP', even: 'سرعت یکنواخت است', drop: 'از 90 مگابیت/ثانیه شروع شد و به 12 افت کرد: وقتی اپراتور سرعت را محدود می‌کند چنین می‌شود', err: 'سرور اندازه‌گیری پاسخ نداد', errS: 'این روی VPN اثری ندارد', off: 'اکنون VPN کار نمی‌کند', connect: 'اتصال', ask: 'اندازه‌گیری بدون VPN مستقیم انجام می‌شود', askS: 'سرور اندازه‌گیری IP شما را می‌بیند', cmp: 'دریافت: با VPN و بدون آن', via: 'از VPN', wo: 'بدون VPN', down: 'دریافت', up: 'ارسال', go: 'اندازه‌گیری سرعت', stop: 'توقف', cancel: 'لغو', direct: 'اندازه‌گیری بدون VPN', compare: 'مقایسه بدون VPN', at: 'مگابیت/ثانیه، سرور: {s}', beside: 'مگابیت/ثانیه مستقیم', mb: 'اندازه‌گیری تا {n} مگابایت ترافیک مصرف می‌کند', net: 'اینترنت در دسترس نیست' },
  tr: { name: 'Hız', idle: 'Ölçmek için basın', idleS: 'Henüz ölçülmedi', run: 'Ölçülüyor…', runS: 'Ölçüm sırasında internet yavaşlar', ok: 'VPN ile indirme, VLESS · TCP', even: 'Hız düzgün', drop: '90 Mbps ile başladı, sonra 12’ye düştü: internet sağlayıcısı hızı kısınca böyle olur', err: 'Ölçüm sunucusu yanıt vermedi', errS: 'Bu VPN’i etkilemez', off: 'VPN şu an çalışmıyor', connect: 'Bağlan', ask: 'VPN’siz ölçüm doğrudan yapılır', askS: 'Ölçüm sunucusu IP’nizi görür', cmp: 'İndirme: VPN ile ve VPN’siz', via: 'VPN ile', wo: 'VPN’siz', down: 'İndirme', up: 'Yükleme', go: 'Hızı ölç', stop: 'Durdur', cancel: 'İptal', direct: 'VPN’siz ölç', compare: 'VPN’siz karşılaştır', at: 'Mbps, sunucu: {s}', beside: 'Mbps, doğrudan', mb: 'Ölçüm en fazla {n} MB trafik harcar', net: 'İnternet yok' },
};
const SERVERS = [
  { id: 'g1', name: 'inner-1', node: 'n1', country: 'de', protocol: 'vless' }, { id: 'g2', name: 'inner-1', node: 'n1', country: 'de', protocol: 'hysteria2' }, { id: 'n1', name: 'inner-2', node: 'n2', country: 'nl', protocol: 'awg' },
  { id: 'long', name: 'A server with a name that somebody made much longer than any place for it could ever be', protocol: 'hysteria2' },
];
const GERMANY = { en: 'Germany', ru: 'Германия', zh: '德国', fa: 'آلمان', tr: 'Almanya' };
const on = (id = 'g1') => { const s = SERVERS.find((x) => x.id === id); return { state: 'connected', server: s.name, server_id: id, protocol: s.protocol, error: '', step: '', since_unix: 1 }; };
const OFF = { state: 'off', server: 'auto', server_id: '', protocol: 'auto', error: '', step: '', since_unix: 1 };
const EVEN = { verdict: 'ok', down_mbps: 86.4, up_mbps: 41.2, first_mbps: 87, last_mbps: 86, server: 'inner-1' };
const FELL = { verdict: 'throttled', down_mbps: 47.7, up_mbps: 38, first_mbps: 90.2, last_mbps: 12.3, server: 'inner-1' };
const BESIDE = { ...EVEN, down_mbps: 93.9, up_mbps: 45 };
const done = (via, more) => ({ state: 'done', via, ...more });

const service = () => {
  if (location.protocol !== 'http:') return;
  const handlers = [], heard = {}, kept = JSON.parse(sessionStorage.getItem('mock') ?? '{}');
  // every: what the screen does each 15 s, to do it by hand; hold: speed.run is answered by answer(); refuse: method -> code
  Object.assign(window, { calls: [], said: [], late: [], hold: false, refuse: {}, now: kept.status ?? { state: 'off', server: 'auto', server_id: '', protocol: 'auto', error: '', step: '', since_unix: 1 }, settings: { kill_switch: 'while', lan: true, protocol: 'auto', game: false, autoconnect: false, ...kept.settings },
    speed: { state: 'idle', error: '', direct: false, stage: '', now_mbps: 0, via: null, direct_result: null, limit_mb: 260, ...kept.speed }, diag: { state: 'idle', step: 0, pct: 0, error: '', result: null, ...kept.diag }, ...kept.window });
  const timer = window.setInterval; window.every = [];
  window.setInterval = (f, ms, ...a) => { if (ms === 15000) window.every.push(f); return timer(f, ms, ...a); };
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  // the service's own change: what it has now, and the event about it
  window.push = (more) => { window.speed = { ...window.speed, error: '', ...more }; window.tell('mg://speed', window.speed); };
  window.vpn = (status) => { window.now = status; window.tell('mg://status', status); };
  for (const k of ['warn', 'error']) console[k] = (...a) => window.said.push(a.map((x) => x?.stack ?? String(x)).join(' '));
  addEventListener('error', (e) => window.said.push('thrown ' + e.message));
  addEventListener('unhandledrejection', (e) => window.said.push('unhandled ' + JSON.stringify(e.reason)));
  const rpc = {
    'settings.get': () => window.settings, status: () => window.now, 'log.get': () => ({ entries: [] }), 'history.get': () => ({ moves: [], since_unix: 1, kept: 'disk' }),
    'subs.list': () => ({ subs: [{ id: 'u1', kind: 'url', managed: false, name: 'Example VPN', host: 'vpn.example.com', updated_unix: 1700000000, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers: kept.servers ?? [] }] }),
    'diag.get': () => window.diag, 'diag.run': () => { window.diag = { ...window.diag, state: 'running', error: '' }; window.tell('mg://diag', window.diag); return window.diag; }, 'diag.cancel': () => window.diag,
    disconnect: () => window.now, connect: () => { window.vpn({ ...window.now, state: 'connecting', step: 'resolve' }); return window.now; },
    'speed.get': () => window.speed,
    'speed.run': ({ direct }) => { window.push({ state: 'running', direct, stage: 'down', now_mbps: 0 }); return window.speed; },
    'speed.cancel': () => { if (window.speed.state === 'running' && !window.slow) window.push({ state: 'failed', error: 'cancelled', now_mbps: 0 }); return window.speed; },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      // the shell tells of the window's own events to those who listen to this window, not to all
      if (cmd === 'plugin:event|listen') { if (!a.event.startsWith('tauri://') || a.target?.kind === 'Window' && a.target.label === 'main') (heard[a.event] ??= []).push(a.handler); return 0; }
      if (cmd !== 'rpc') return null;
      const { method, params } = a;
      if (/^(speed\.(run|cancel)|diag\.run|connect|disconnect)$/.test(method)) window.calls.push(method === 'speed.run' ? `${method} ${params.direct}` : method);
      if (window.refuse[method]) throw { code: window.refuse[method] };
      if (!rpc[method]) throw { code: 'unknown_method' };
      if (method === 'speed.run' && window.hold) await new Promise((yes) => window.late.push(yes));
      return structuredClone(rpc[method](params));
    },
  };
};
// in the page
const tools = () => {
  const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)], rest = (ms = 60) => new Promise((r) => setTimeout(r, ms));
  const text = (e) => e?.textContent.trim().replace(/[۰-۹]/g, (d) => '۰۱۲۳۴۵۶۷۸۹'.indexOf(d)).replace(/٫/g, '.') ?? null, off = (b) => b.getAttribute('aria-disabled') === 'true';
  const buttons = () => $$('.ex-b button');
  window.t = {
    rest,
    ready: async () => { for (let i = 0; i < 100 && !$('.lcard.dg-r'); i++) await rest(30); await rest(150); for (const a of document.getAnimations()) if (a.effect.getComputedTiming().endTime < Infinity) a.finish(); },
    card: () => {
      const box = $('.ex-sp'); if (!box) return null;
      const lines = $$('.ex-g line'), lit = (k) => lines.filter((l) => l.getAttribute('class') === k).length;
      return { is: box.className.replace('ex-sp s-', ''), big: text($('.ex-v b')), unit: text($('.ex-g p')), t: text($('.ex-h b')), s: text($('.ex-h span')), duo: $$('.ex-d > div').map((d) => [text(d.children[0]), text(d.children[1].firstChild)]), now: $$('.ex-d > div').findIndex((d) => d.className === 'ex-now'),
        buttons: buttons().map(text), dead: buttons().filter(off).map(text), traffic: text($('.ex-tf')), lit: [lit('v'), lit('d'), lit('g'), lines.length], scale: $$('.ex-g text').map(text) };
    },
    focus: () => { const a = document.activeElement; return a?.closest('.ex-b') ? text(a) : a?.tagName; },
    said: () => text($('.ex-st')), // what a screen reader is told of by itself
    press: async (word) => { const b = buttons().find((x) => text(x) === word); if (!b) throw new Error('no button: ' + word); b.focus(); b.click(); await rest(); },
    // nothing is cut, laid over another or out of the card; the scale is not mirrored
    layout: async () => {
      $('.ex-sp').getBoundingClientRect(); await document.fonts.ready; // asked for by the text that is there now
      const bad = [], c = $('.ex-sp').getBoundingClientRect(), r = (s) => $(s).getBoundingClientRect(), g = r('.ex-g'), s = r('.ex-s');
      for (const e of $$('.ex-sp :is(b,p,span,button)')) { const q = e.getBoundingClientRect(); if (q.width && (q.left < c.left + 8 || q.right > c.right - 8 || q.top < c.top + 8 || q.bottom > c.bottom - 8)) bad.push('out: ' + text(e)); if (e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== 'inline') bad.push('cut: ' + text(e)); }
      if (g.right > s.left && s.right > g.left) bad.push('over'); if ($('.dg-r').scrollWidth > $('.dg-r').clientWidth) bad.push('wide');
      if (new Set($$('.ex-d > div').map((d) => d.offsetHeight + getComputedStyle(d).display)).size > 1) bad.push('the tiles differ');
      const n = $$('.ex-g text').map((x) => x.getBoundingClientRect().left); if (n[0] >= n.at(-1)) bad.push('mirrored');
      const v = r('.ex-v b'); for (const x of $$('.ex-g text')) { const q = x.getBoundingClientRect(); if (q.left < v.right - 4 && q.right > v.left + 4 && q.top < v.bottom - 12 && q.bottom > v.top + 12) bad.push('the number is over ' + text(x)); }
      return bad;
    },
    lines: () => new Set(buttons().map((b) => b.offsetTop)).size,
    // the buttons that begin the check of the network
    checks: () => $$('.ck .cta, .ck .wd-f button[aria-disabled], .mv-gh button[aria-disabled]').filter((b) => !b.classList.contains('hide')).map((b) => [text(b) || b.getAttribute('aria-label'), off(b)]),
    checkNow: async () => { const b = $('.ck .cta'); b.focus(); b.click(); await rest(); },
    go: async (screen) => { dispatchEvent(new CustomEvent('mg-nav', { detail: screen })); await rest(150); },
    tab: async (i) => { $$('[role=tab]').at(i).click(); await rest(); },
    still: () => { const l = $('.ex-g line'); return getComputedStyle(l).transitionDuration; },
  };
};

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate, send }) => {
  const page = (call) => evaluate(`window.t.${call}`), press = (word) => page(`press(${JSON.stringify(word)})`), card = () => page('card()');
  const start = async (mock = {}, lang = 'en') => {
    await evaluate(`sessionStorage.setItem('mock', ${JSON.stringify(JSON.stringify({ status: on(), servers: SERVERS, ...mock }))}); localStorage.clear(); localStorage.setItem('sub', 'u1')`);
    await open(`?screen=Diag&lang=${lang}`); await page('ready()');
  };
  const push = (more) => evaluate(`(window.push(${JSON.stringify(more)}), window.t.rest())`), vpn = (s) => evaluate(`(window.vpn(${JSON.stringify(s)}), window.t.rest())`);
  const calls = () => evaluate('window.calls.splice(0)'), set = (what) => evaluate(`void Object.assign(window, ${JSON.stringify(what)})`);
  const quiet = async (when) => assert.deepEqual(await evaluate('window.said.filter((x) => /thrown|unhandled|Warning|Error|React/.test(x))'), [], `${when}: said to the console`);
  // the machine may have its animations switched off: then the browser asks for less motion by itself
  const motion = (value) => send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-motion', value }] });
  await motion('no-preference'); await open('');

  // ---- every state, in five languages
  for (const [lang, w] of Object.entries(WORDS)) {
    const at = w.at.replace('{s}', GERMANY[lang]), dot = ['ru', 'tr'].includes(lang) ? ',' : '.', mb = (n) => w.mb.replace('{n}', n);
    const see = async (what, more) => { const c = await card(); for (const [k, x] of Object.entries(more)) assert.deepEqual(c[k], x, `${lang}, ${what}: ${k}`); assert.deepEqual(await page('layout()'), [], `${lang}, ${what}`); };
    const ok = { is: 'ok', t: w.ok, s: w.even, unit: at, big: '86', duo: [[w.down, '86'], [w.up, '41']], buttons: [w.go, w.compare], dead: [], traffic: mb(260) };
    await start({}, lang);
    assert.equal(await evaluate(`document.querySelector('.ex-sp').getAttribute('aria-label')`), w.name);
    await see('not yet', { is: 'idle', t: w.idle, s: w.idleS, unit: at, big: '–', duo: [], buttons: [w.go], dead: [], traffic: mb(260), lit: [0, 0, 0, 73], scale: ['0', '25', '50', '75', '100'] });
    assert.deepEqual(await calls(), [], `${lang}: begun without a press`);
    await press(w.go); assert.deepEqual(await calls(), ['speed.run false'], lang);
    await push({ now_mbps: 64.4 });
    const run = { is: 'run', t: w.run, s: w.runS, unit: at, duo: [[w.down, '…'], [w.up, '…']], buttons: [w.stop], traffic: mb(260) };
    await see('it runs', { ...run, big: '64', now: 0, lit: [47, 0, 0, 73] });
    await push({ stage: 'up', now_mbps: 9.44 }); await see('up', { ...run, big: `9${dot}4`, now: 1 });
    await push(done(EVEN)); await see('steady', { ...ok, lit: [63, 0, 0, 73] });
    await push(done({ ...EVEN, down_mbps: 9.96, up_mbps: 3 })); await see('slow', { ...ok, big: '10', duo: [[w.down, '10'], [w.up, `3${dot}0`]] });
    await push(done(FELL)); await see('dropped', { ...ok, is: 'drop', s: w.drop, big: '12', duo: [[w.down, '12'], [w.up, '38']], lit: [9, 0, 56, 73] });
    await push(done(EVEN)); await press(w.compare);
    await see('the question', { ...ok, is: 'ask', t: w.ask, s: w.askS, duo: [], buttons: [w.cancel, w.direct], traffic: mb(260) });
    assert.deepEqual([await calls(), await page('focus()')], [[], w.cancel], `${lang}: the question`);
    await press(w.direct); assert.deepEqual(await calls(), ['speed.run true'], lang); await push({ now_mbps: 50 });
    await see('without VPN', { ...run, unit: w.beside, big: '50', lit: [0, 37, 0, 73] });
    await push(done(EVEN, { direct_result: BESIDE })); await see('compared', { ...ok, is: 'cmp', t: w.cmp, s: '', duo: [[w.via, '86'], [w.wo, '94']], buttons: [w.go], lit: [63, 5, 0, 73] });
    await push(done({ ...EVEN, verdict: 'short', down_mbps: 640 }, { direct_result: null })); await see('a fast line, measured for a short time', { ...ok, s: '', big: '640', duo: [[w.down, '640'], [w.up, '41']] });
    const tiny = `0${dot}1`;
    await push(done({ ...EVEN, verdict: 'short', down_mbps: 0.1, up_mbps: 0.1 })); await see('hardly anything', { ...ok, s: '', big: tiny, duo: [[w.down, tiny], [w.up, tiny]], lit: [1, 0, 0, 73] });
    await push(done({ ...EVEN, verdict: 'short', down_mbps: 0.1 }, { direct_result: { ...BESIDE, verdict: 'short', down_mbps: 0.1 } })); await see('hardly anything either way', { is: 'cmp', big: tiny, duo: [[w.via, tiny], [w.wo, tiny]] });
    await push(done({ ...FELL, last_mbps: 0.1 }, { direct_result: null })); await see('dropped to hardly anything', { is: 'drop', big: tiny, s: w.drop.replace('12', tiny), duo: [[w.down, tiny], [w.up, '38']] });
    await push({ state: 'running', direct: false, stage: 'down', now_mbps: 0.1 }); await see('it runs, hardly', { is: 'run', big: tiny, lit: [1, 0, 0, 73] });
    await push(done({ ...EVEN, up_mbps: 0 })); await see('nothing went up', { ...ok, duo: [[w.down, '86'], [w.up, '–']] });
    await push(done({ ...FELL, last_mbps: 0 })); await see('dropped to nothing', { ...ok, is: 'drop', s: w.drop.replace('12', '0'), big: '0', duo: [[w.down, '0'], [w.up, '38']], lit: [0, 0, 65, 73] });
    await push({ state: 'failed', error: 'no_answer', direct: false, via: null, direct_result: null }); await see('no answer', { is: 'err', t: w.err, s: w.errS, unit: at, big: '–', duo: [], buttons: [w.go], traffic: mb(260) });
    await push({ state: 'failed', error: 'offline', direct: false }); await see('no internet', { is: 'err', t: w.net, s: '', buttons: [w.go] });
    await push({ state: 'idle' }); await vpn(OFF); await see('VPN is off', { is: 'off', t: w.off, s: '', unit: w.at.split(/[,，،]/)[0], big: '–', duo: [], buttons: [w.connect], dead: [], traffic: null });
    await press(w.connect); assert.deepEqual([await calls(), (await card()).dead], [['connect'], [w.connect]], `${lang}: connect`);
    await press(w.connect); assert.deepEqual(await calls(), [], `${lang}: pressed again while it connects`);
    await quiet(lang);
  }
  const w = WORDS.en;

  // ---- what it may use is not known yet: no line and no measurement, and the card does not move when it comes. Asked for until it is known
  const places = () => evaluate(`[...document.querySelectorAll('.ex-sp, .ex-g, .ex-h, .ex-b button')].map((e) => { const r = e.getBoundingClientRect(); return [r.x, r.y, r.width, r.height].join(); })`);
  const again = { 'the service is back': `window.tell('mg://service', { up: true })`, 'a status': `window.tell('mg://status', window.now)`, '15 s later': 'window.every.forEach((f) => f())' };
  for (const [why, act] of Object.entries(again)) {
    await start({ window: { refuse: { 'speed.get': 'timeout' } } }); const before = await places();
    assert.deepEqual([(await card()).is, (await card()).traffic, (await card()).dead], ['idle', '', [w.go]], 'the limit is not known'); await press(w.go); assert.deepEqual([await calls(), (await card()).is], [[], 'idle']);
    await evaluate(`(${act}, window.t.rest())`); assert.deepEqual((await card()).dead, [w.go], `${why}: no answer again`);
    await set({ refuse: {} }); await evaluate(`(${act}, window.t.rest())`); assert.deepEqual([(await card()).traffic, (await card()).dead], [w.mb.replace('{n}', '260'), []], why); assert.deepEqual(await places(), before, `${why}: the card moved`);
    await press(w.go); assert.deepEqual(await calls(), ['speed.run false'], why);
  }
  await start({ speed: done(EVEN, { limit_mb: 0 }) }); assert.deepEqual((await card()).dead, [w.go, w.compare]); await press(w.compare); await press(w.go); assert.deepEqual([await calls(), (await card()).is], [[], 'ok'], 'nor without VPN');
  await push({ limit_mb: 260 }); await press(w.compare); await push({ limit_mb: 0 }); assert.deepEqual([(await card()).is, (await card()).dead], ['ask', [w.direct]]); await press(w.direct); assert.deepEqual(await calls(), [], 'nor from the question');

  // ---- the scale grows by itself, and does not shrink while it runs; above the last the arc is full and the number is the real one
  await start({ speed: { state: 'running', stage: 'down' } });
  for (const [n, top, said] of [[100, 100, '100'], [100.4, 250, '100'], [251, 500, '251'], [412, 500, '412'], [20, 500, '20'], [501, 1000, '501'], [2345.6, 1000, '2346']]) {
    await push({ now_mbps: n }); const c = await card(); assert.deepEqual([c.scale.at(-1), c.big], [String(top), said], `${n} Mbps`); assert.deepEqual(await page('layout()'), [], `${n} Mbps`);
    if (n > 1000) assert.equal(c.lit[0], c.lit[3], 'the arc is full');
  }
  await push({ state: 'failed', error: 'cancelled' }); await push({ state: 'running', now_mbps: 5 }); assert.equal((await card()).scale.at(-1), '100', 'the next run has a scale of its own');
  await push(done({ ...EVEN, down_mbps: 412, up_mbps: 376 })); assert.deepEqual((await card()).scale, ['0', '100', '200', '300', '400', '500']);

  // ---- stopped: no number, and what was there before it
  for (const [before, is, big] of [[{}, 'idle', '–'], [done(EVEN), 'ok', '86'], [done(FELL), 'drop', '12'], [done(EVEN, { direct_result: BESIDE }), 'cmp', '86']]) {
    await start({ speed: before }); await press(w.go); await push({ now_mbps: 33 }); assert.equal((await card()).big, '33'); await calls();
    await press(w.stop); assert.deepEqual([await calls(), (await card()).is, (await card()).big, await page('focus()')], [['speed.cancel'], is, big, w.go], `stopped, ${is} before it`);
  }
  await start({ speed: done(EVEN) }); await press(w.go);
  await evaluate(`(window.vpn(${JSON.stringify(OFF)}), window.push({ state: 'failed', error: 'vpn_down', via: null }), window.t.rest())`); assert.deepEqual([(await card()).is, await page('focus()')], ['off', w.connect], 'VPN went off');
  await set({ speed: { state: 'failed', error: 'vpn_down', direct: false, via: EVEN, limit_mb: 260 } }); await vpn(on()); assert.deepEqual([(await card()).is, (await card()).big], ['ok', '86'], 'VPN is back on that server: asked for anew');
  // the result is of one way to a place, also when another has the same name: the old one is not there even before the service answers
  await set({ refuse: { 'speed.get': 'timeout' } }); await vpn(on('g2')); assert.deepEqual([(await card()).is, (await card()).t], ['idle', w.idle], 'another way to the same place');
  await set({ refuse: {} }); await vpn(on('g2')); assert.deepEqual([(await card()).is, (await card()).t], ['ok', 'Down through VPN, Hysteria2'], 'its own result');
  await set({ speed: { state: 'failed', error: 'vpn_down', direct: false, via: null, limit_mb: 260 } }); await vpn(on('n1')); assert.deepEqual([(await card()).is, (await card()).unit], ['idle', 'Mbps, server: Netherlands'], 'another server: its own result, none');

  // ---- it ends when nobody looks at it: minimized, hidden in the tray, another tab, another screen; also when the press is not answered yet
  const AWAY = { minimized: `window.tell('tauri://resize', { width: 0, height: 0 })`, 'hidden in the tray': `window.tell('tauri://close-requested', null)`, 'the log': 'window.t.tab(1)', 'the moves': 'window.t.tab(2)', 'another screen': `window.t.go('Main')` };
  const away = (act) => evaluate(`Promise.resolve(${act}).then(() => window.t.rest())`), back = async () => { if (!(await card())) await evaluate(`document.querySelector('.dg-r') ? window.t.tab(0) : window.t.go('Diag')`); };
  for (const [why, act] of Object.entries(AWAY)) {
    await start({ speed: done(EVEN) }); await away(act); assert.deepEqual(await calls(), [], `${why}: nothing runs, nothing to end`); await back();
    await press(w.go); await push({ now_mbps: 20 }); await calls(); await away(act); assert.deepEqual([await calls(), await evaluate('window.speed.state')], [['speed.cancel'], 'failed'], why);
    await back(); assert.deepEqual([(await card()).is, (await card()).big, await calls()], ['ok', '86', []], `${why}: it does not begin again by itself`);
    await set({ hold: true }); await press(w.go); assert.deepEqual(await calls(), ['speed.run false']); await away(act); await evaluate(`(window.late.splice(0).forEach((f) => f()), window.t.rest())`);
    assert.deepEqual([(await calls()).at(-1), await evaluate('window.speed.state')], ['speed.cancel', 'failed'], `${why}, before the answer`);
    await set({ hold: false }); await back(); await press(w.go); assert.deepEqual([await calls(), (await card()).is], [['speed.run false'], 'run'], `${why}: the next one runs`);
  }
  await start({ window: { slow: true } }); await press(w.go); await calls(); await page('tab(1)'); await push({ now_mbps: 5 }); await push({ now_mbps: 6 }); assert.deepEqual(await calls(), ['speed.cancel'], 'the service stops it a little later: asked once');
  await start({ speed: done(EVEN) }); await set({ hold: true }); await press(w.go); await calls(); await press(w.go); assert.deepEqual([await calls(), (await card()).dead], [[], [w.go, w.compare]], 'a second press before the answer');

  // ---- without VPN: asked about once, not offered where it cannot be
  await start({ speed: done(EVEN) }); await press(w.compare); await press(w.cancel); assert.deepEqual([(await card()).is, await calls(), await page('focus()')], ['ok', [], w.go]);
  await press(w.compare); assert.equal((await card()).is, 'ask', 'cancelled: it is asked again'); await press(w.direct); await push(done(EVEN)); await calls();
  await press(w.compare); assert.deepEqual([(await card()).is, await calls()], ['run', ['speed.run true']], 'once');
  // the protection closes the internet: no link at once, and the result; the link is back with the internet
  const CLOSED = { ...on(), perhaps_closed: true };
  await vpn(CLOSED); await push({ state: 'failed', error: 'blocked' }); let c = await card(); assert.deepEqual([c.is, c.big, c.buttons], ['ok', '86', [w.go]], 'the service refused');
  await vpn(on()); assert.deepEqual((await card()).buttons, [w.go, w.compare], 'the internet is open again');
  await vpn(CLOSED); assert.deepEqual((await card()).buttons, [w.go], 'closed, with no measurement'); await vpn(on());
  await set({ refuse: { 'speed.run': 'no_vpn_result' }, speed: { state: 'idle', via: null, limit_mb: 260 } }); await push(done(EVEN)); await evaluate('void (window.speed = { state: "idle", via: null, direct_result: null, limit_mb: 260 })'); await press(w.compare); c = await card(); assert.deepEqual([c.is, c.buttons, c.dead], ['idle', [w.go], []], 'no result to compare with any more'); await set({ refuse: {} });
  await push(done(EVEN)); await push({ state: 'failed', direct: true, error: 'no_answer' }); assert.deepEqual([(await card()).is, (await card()).buttons], ['err', [w.go, w.compare]], 'no answer without VPN: the result is there still, so is the link');
  await start({ speed: done(EVEN), settings: { kill_switch: 'always' } }); assert.deepEqual((await card()).buttons, [w.go], '"Always"');
  await start({ speed: done(EVEN) }); await press(w.compare); await evaluate(`(window.settings.kill_switch = 'always', window.tell('mg://settings', window.settings), window.t.rest())`); c = await card(); assert.deepEqual([c.is, c.buttons], ['ok', [w.go]], '"Always" is chosen while it is asked');
  await start({ speed: done(EVEN) }); await vpn({ ...OFF, state: 'blocked', error: 'kill_switch' }); assert.deepEqual((await card()).buttons, [w.connect], 'the internet is closed');
  await start({ speed: done(EVEN) }); await press(w.compare); await press(w.direct); await vpn(OFF); assert.deepEqual([(await card()).is, (await card()).buttons], ['off', [w.connect]], 'the VPN went off'); await push({ state: 'failed', error: 'vpn_down' }); await vpn(on()); assert.deepEqual([(await card()).is, (await card()).big], ['ok', '86'], 'and is back');

  for (const s of [done(EVEN), done(FELL), { state: 'failed', error: 'no_answer', direct: true, via: EVEN }]) { await start({ speed: s }, 'ru'); assert.deepEqual([(await card()).buttons.length, await page('lines()')], [2, 1], 'the link beside the button'); }

  // ---- the check of the network and the measurement wait for each other
  const RESULT = { at_unix: 1700000000, sub: 'u1', network: { kind: 'wifi' }, servers: SERVERS.map((s) => ({ id: s.id, name: s.name, protocol: s.protocol, verdict: 'ok', reason: '', rtt_ms: 30 })), route: { verdict: 'ok', hop: 0, total: 9 }, udp: { verdict: 'ok' }, nat: { verdict: 'open' }, dns: { verdict: 'ok', checked: 11, replaced: 0 }, foreign: { verdict: 'ok', total: 10, open: 10 } };
  for (const diag of [{}, { state: 'done', result: RESULT }]) {
    await start({ speed: done(EVEN), diag }); const free = await page('checks()'); assert.ok(free.length && free.every(([, off]) => !off), JSON.stringify(free));
    await press(w.go); const held = await page('checks()'); assert.ok(held.length === free.length && held.every(([, off]) => off), JSON.stringify(held)); await calls();
    await page('checkNow()'); assert.deepEqual(await calls(), [], 'the check during a measurement');
    await push(done(EVEN)); await page('checkNow()'); assert.deepEqual(await calls(), ['diag.run']);
    assert.deepEqual((await card()).dead, [w.go, w.compare]); await press(w.go); await press(w.compare); assert.deepEqual([await calls(), (await card()).is], [[], 'ok'], 'a measurement during the check');
    await evaluate(`(window.diag = { ...window.diag, state: 'done', result: ${JSON.stringify(RESULT)} }, window.tell('mg://diag', window.diag), window.t.rest())`); assert.deepEqual((await card()).dead, [], 'the check is over');
  }

  // one answer is enough for the check to begin: of an older service that knows no measurement, and has not told of the last check
  await start({ window: { refuse: { 'speed.get': 'unknown_method', 'diag.get': 'internal' } } }); assert.deepEqual((await page('checks()')).map(([, off]) => off), [false], 'the service answers, and no check can be begun');

  // ---- a screen reader: the running number is not told; the result is told once, as a whole, with its numbers and their unit
  await start(); await press(w.go); const told = await page('said()');
  await evaluate(`(window.heard = 0, new MutationObserver(() => { window.heard++; }).observe(document.querySelector('.ex-st'), { subtree: true, childList: true, characterData: true }))`);
  assert.deepEqual(await evaluate(`(() => { const s = document.querySelector('.ex-st'); return [s.getAttribute('role'), s.getAttribute('aria-atomic'), !!document.querySelector('.ex-g').closest('[role=status],[aria-live]')]; })()`), ['status', 'true', false]);
  for (const n of [10, 20.5, 40, 80]) await push({ now_mbps: n }); await push({ stage: 'up', now_mbps: 7 }); assert.deepEqual([await page('said()'), await evaluate('window.heard')], [told, 0], 'told twice a second');
  await push(done(EVEN)); await push(done(EVEN)); await vpn(on()); assert.deepEqual([await page('said()'), await evaluate('window.heard')], [`${w.ok}${w.even}Down86 MbpsUp41 Mbps`, 1], 'the result, once');
  // the keyboard: real keys, and a focus that is somewhere else is left there
  await start(); await evaluate(`document.querySelector('.ex-b button').focus()`); await calls();
  const key = async () => { for (const type of ['keyDown', 'keyUp']) await send('Input.dispatchKeyEvent', { type, key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, ...(type === 'keyDown' ? { text: '\r' } : {}) }); await page('rest()'); };
  await key(); assert.deepEqual([await calls(), await page('focus()')], [['speed.run false'], w.stop], 'Enter'); await key(); assert.deepEqual([await calls(), await page('focus()')], [['speed.cancel'], w.go], 'Enter again');
  await press(w.go); await evaluate('document.activeElement.blur()'); await push({ now_mbps: 5 }); await push(done(EVEN)); assert.equal(await page('focus()'), 'BODY', 'the focus was put elsewhere by the person');
  // a double click is one press, also where the next button comes to its place
  await start({ speed: done(EVEN) }); const [x, y] = await evaluate(`(() => { const r = document.querySelector('.ex-b button').getBoundingClientRect(); return [r.left + 12, r.top + 12]; })()`);
  for (const clickCount of [1, 2]) { for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount }); await page('rest(40)'); } assert.deepEqual([await calls(), (await card()).is], [['speed.run false'], 'run'], 'a double click');
  assert.notEqual(await page('still()'), '0s'); await motion('reduce'); assert.equal(await page('still()'), '0s', 'less motion'); await motion('no-preference');

  // ---- broken answers, and a service that is not there
  for (const bad of [-5, 'NaN', null, 1e12, 'x', {}]) {
    await start({ speed: { state: 'running', stage: 'down', now_mbps: bad } }); assert.equal((await card())?.big, '–', `now: ${bad}`);
    await push(done({ ...EVEN, down_mbps: bad })); assert.deepEqual([(await card()).is, (await card()).big, (await card()).s, (await card()).duo[1][1]], ['ok', '–', '', '41'], `down: ${bad}`);
    await push(done({ ...EVEN, up_mbps: bad })); assert.equal((await card()).duo[1][1], '–', `up: ${bad}`);
    await push(done({ ...FELL, first_mbps: bad })); assert.deepEqual([(await card()).is, (await card()).s, (await card()).big], ['ok', '', '48'], `first: ${bad}: neither steady nor a drop with no number`);
    await push({ ...done(EVEN), limit_mb: bad }); assert.deepEqual([(await card()).traffic, (await card()).dead], ['', [w.go, w.compare]], `limit: ${bad}`);
    await quiet(`${bad}`);
  }
  await push({ ...done({ ...FELL, last_mbps: 0.3 }), limit_mb: 260 }); assert.match((await card()).s, /at 90 Mbps, then dropped to 0\.3:/);
  for (const s of [{ state: 'later' }, { state: 'failed', error: 'new_code' }, { via: 'x' }]) { await push({ ...s, via: s.via ?? null }); assert.equal((await card()).is, 'idle', JSON.stringify(s)); }
  await evaluate(`(window.tell('mg://speed', null), window.t.rest())`); assert.ok(await card()); await quiet('broken');
  await start({ window: { refuse: { 'speed.get': 'service_down', status: 'service_down' } } }); assert.deepEqual([(await card()).is, (await card()).traffic], ['off', null], 'no service');
  // the name is the list's, in the way Home shows it, and a long one stays in its place
  await start({ status: on('long') }); c = await card(); assert.ok(c.unit.endsWith(SERVERS[3].name)); assert.deepEqual(await page('layout()'), []); assert.ok(await evaluate(`document.querySelector('.ex-g p').clientHeight <= 32`));
  await start({ speed: done(EVEN) }); assert.ok(!(await evaluate(`document.querySelector('.ex-sp').textContent`)).includes('inner'));
  await quiet('the end');
}, `(${service})(); (${tools})();`);
console.log('speed: every state in 5 languages, begun by a press only, ended when nobody looks, with no number after a stop');
