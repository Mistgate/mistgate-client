// What this checks: the bypass did not start (docs/ipc.md: `error` with `route` `bypass`), or the service refused the press. Its page and
// the tray's panel say so in words of their own, with the reason where there is one, and nothing beside them moves on the page; "Try again", the large
// button, the button of the panel and the hotkey start the bypass once more and never the VPN. The icon's hint says it too, and Home says only
// that the VPN is off. After a failure of the VPN the panel is as it was. In five languages.
// In a browser, on the built pages (dist): node tools/check-bypass-failed.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

const WORDS = { // t: the title; offline, start: the reasons; again; net: the panel's second button; vpn: Home
  en: { t: 'Bypass did not start', offline: 'No internet', start: 'Another VPN or an antivirus may have got in the way', again: 'Try again', net: 'Check network', vpn: 'VPN is off' },
  ru: { t: 'Обход не запустился', offline: 'Нет интернета', start: 'Мог помешать другой VPN или антивирус', again: 'Повторить', net: 'Проверить сеть', vpn: 'VPN выключен' },
  tr: { t: 'Atlatma başlamadı', offline: 'İnternet yok', start: 'Başka bir VPN veya antivirüs engellemiş olabilir', again: 'Tekrar dene', net: 'Ağı denetle', vpn: 'VPN kapalı' },
  zh: { t: '绕过未能启动', offline: '无网络', start: '可能受到其他 VPN 或杀毒软件的影响', again: '重试', net: '检查网络', vpn: 'VPN 已关闭' },
  fa: { t: 'دور زدن راه نیفتاد', offline: 'اینترنت نیست', start: 'شاید VPN دیگر یا آنتی‌ویروس مانع شده باشد', again: 'تلاش دوباره', net: 'بررسی شبکه', vpn: '‏VPN خاموش است' },
};
const plain = (s) => String(s ?? '').replace(/[\u200e\u200f]/g, '').trim(); // without the marks of direction

const service = () => {
  if (location.protocol !== 'http:') return;
  const handlers = [], heard = {}, label = location.search.includes('Tray') ? 'tray' : 'main', none = { collections: [], sites: [], apps: [] };
  const bp = { active: false, set: { seq: 1, date_unix: 1 }, network: { kind: 'wifi', known: true, changed_unix: 0 }, allowlist: false, check: { running: false, first: false, done: 0, total: 1, last_unix: 1 }, sites: [],
    services: [{ id: 'yt', on: true, parts: [{ id: 'site', outcome: 'unchecked' }] }], catalog: { categories: ['popular'], services: [{ id: 'yt', name: 'YouTube', icon: 'media-video', categories: ['popular'], ways: true }] } };
  const off = { state: 'off', step: '', since_unix: 0, server: '', server_id: '', protocol: '', route: '', error: '' };
  const S = (window.S = { sent: [], tip: '', mode: 'vpn', refuse: '', wait: '', late: null, st: { ...off, ...JSON.parse(localStorage.getItem('first') ?? '{}') } });
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  window.now = (st) => { S.st = { ...off, ...st }; window.tell('mg://status', S.st); };
  const servers = [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }];
  const rpc = {
    status: () => S.st, 'settings.get': () => ({ mode: S.mode, kill_switch: 'off', protocol: 'auto' }), 'routes.get': () => ({ mode: 'all', effective: 'none', rules: { direct: none, vpn: none, block: none, bypass: { ...none, collections: localStorage.getItem('bare') ? [] : ['service:yt'] } } }),
    'bypass.get': () => bp, 'subs.list': () => ({ subs: [{ id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: 1, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers }] }),
    'routes.set': () => ({}),
    'settings.set': (x) => { Object.assign(S, x); window.tell('mg://settings', { mode: S.mode }); return { mode: S.mode }; },
    connect: () => { window.now({ state: 'connecting', step: 'tunnel' }); return S.st; },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label }, currentWebview: { label } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return a.handler; }
      if (cmd === 'tray_state') S.tip = a.tooltip;
      if (cmd === 'set_hotkey') return 'set';
      if (cmd === 'show_main') S.sent.push('open ' + (a.screen ?? ''));
      if (cmd !== 'rpc') return cmd === 'plugin:window|is_visible' ? true : null;
      if (['connect', 'disconnect', 'settings.set', 'routes.set'].includes(a.method)) S.sent.push(a.method + ' ' + JSON.stringify(a.params));
      if (S.wait === a.method) { S.wait = ''; await new Promise((yes) => { S.late = yes; }); }
      if (S.refuse === a.method) throw { code: 'engine_failure' };
      if (!rpc[a.method]) throw { code: 'unknown_method' };
      return structuredClone(rpc[a.method](a.params));
    },
  };
};

const rest = (ms) => new Promise((r) => setTimeout(r, ms));
const calmed = `document.getAnimations().every((x) => x.playState !== 'running' || x.effect.getComputedTiming().endTime === Infinity)`;
const failed = (error) => ({ state: 'error', route: 'bypass', error, since_unix: 1 });
const AGAIN = ['settings.set {"mode":"bypass"}', 'connect {}'];
const CASES = [['offline', 'offline'], ['tunnel_failed', 'start'], ['engine_failure', ''], ['', '']]; // '': "offline" was taken off

const browser = (work) => inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
  const until = async (what, expression) => { for (let i = 0; i < 200; i++) { const x = await evaluate(expression); if (x) return x; await rest(50); } assert.fail(what); };
  const start = async (lang, query = '', first = {}, more = {}) => {
    await evaluate(`localStorage.clear(); sessionStorage.clear(); for (const [k, x] of Object.entries(${JSON.stringify({ lang, first: JSON.stringify(first), ...more })})) localStorage.setItem(k, x)`);
    await open(query);
  };
  const go = async (screen, there) => { await evaluate(`dispatchEvent(new CustomEvent('mg-nav', { detail: '${screen}' }))`); await until(`${screen} does not open`, `!!document.querySelector('${there}')`); };
  const still = async (what) => { await rest(150); await until(`${what}: no rest`, calmed); };
  const now = async (st, what) => { await evaluate(`now(${JSON.stringify(st)})`); await still(what); };
  const sent = async (what, n) => { await until(`${what}: not sent`, `S.sent.length >= ${n}`); await rest(100); return evaluate('S.sent.splice(0)'); };
  await open('');
  await work({ evaluate, until, start, go, still, now, sent });
}, `(${service})();`);

// ---- its page, the hint of the icon, Home
const page = () => browser(async ({ evaluate, until, start, go, still, now, sent }) => {
  const look = `(() => { const q = (x) => document.querySelector('.stage ' + x), b = (x) => { const r = document.querySelector(x)?.getBoundingClientRect(); return r && [r.x, r.y, r.width, r.height].join(); }, c = q('.blk-b .cta'), t = q('p.ttl'), s = q('p.sub-t');
    return { t: t.textContent, bad: t.classList.contains('bad'), s: s ? s.textContent.trim() : null, b: c ? c.textContent : null, under: !!q('.blk-b .cta-sub')?.checkVisibility({ visibilityProperty: true }), pw: [q('.pw').getAttribute('aria-label'), q('.pw').getAttribute('aria-pressed')].join(),
      cut: [t, s, c].some((e) => e && e.scrollWidth > e.clientWidth + 1), side: document.querySelector('.stage').nextElementSibling?.innerText ?? '', at: [b('.stage .orb'), b('.stage')].join(' ') }; })()`;
  for (const [lang, w] of Object.entries(WORDS)) {
    await start(lang); await go('Bypass', '.stage .pw'); await now({}, lang);
    const off = await evaluate(look);
    assert.ok(off.b === null && !off.bad, `${lang}: off`);
    const is = (x, why, what) => assert.deepEqual(x, { ...off, t: w.t, bad: true, s: why ? w[why] : '', b: w.again }, what);
    for (const [code, why] of CASES) {
      const what = `the page, ${lang}, ${code || 'no reason'}`;
      await now(failed(code), what); is(await evaluate(look), why, what);
      assert.equal(plain(await until(`${what}: the hint`, `S.tip.includes(${JSON.stringify(w.t)}) && S.tip`)), `Mistgate · ${w.t}`, what);
    }
    // the service tries by itself: that is no failure
    await now({ state: 'reconnecting', error: 'offline' }, lang); await evaluate(`S.mode = 'bypass'; tell('mg://settings', { mode: 'bypass' })`); await still(lang);
    assert.notEqual((await evaluate(look)).t, w.t, `${lang}: the service goes on trying, and the page says that it did not start`);
    for (const button of lang === 'en' ? ['.blk-b .cta', '.pw'] : ['.blk-b .cta']) {
      await evaluate(`S.mode = 'vpn'; tell('mg://settings', { mode: 'vpn' })`); await now(failed('offline'), lang); await evaluate('S.sent = []');
      await evaluate(`document.querySelector('.stage ${button}').click()`);
      assert.deepEqual(await sent(`${lang}, ${button}`, 2), AGAIN, `${lang}, ${button}`);
    }
    // refused before it began: no status tells of it
    for (const method of lang === 'en' ? ['connect', 'settings.set'] : ['connect']) {
      await evaluate(`S.mode = 'vpn'; tell('mg://settings', { mode: 'vpn' })`); await now({}, lang); assert.deepEqual(await evaluate(look), off, `${lang}: off again`);
      await evaluate(`S.refuse = '${method}'; document.querySelector('.stage .pw').click()`);
      await until(`${lang}: ${method} is refused, and the page says nothing`, `!!document.querySelector('.stage .blk-b .cta')`); await still(lang);
      is(await evaluate(look), '', `${lang}: ${method} is refused`);
      await evaluate(`S.refuse = ''; S.sent = []; document.querySelector('.stage .blk-b .cta').click()`); assert.equal((await sent(lang, 1)).at(-1), 'connect {}', `${lang}: again after a refusal`);
    }
    await now({}, lang); assert.deepEqual(await evaluate(look), off, `${lang}: switched off, and the failure of before is still told`);
    await now(failed('tunnel_failed'), lang); await go('Main', '.servers'); await still(lang);
    assert.equal(plain(await evaluate(`document.querySelector('.stage .ttl').textContent`)), plain(w.vpn), `${lang}: Home`);
    assert.ok(!(await evaluate(`document.querySelector('.stage').innerText`)).includes(w.start), `${lang}: Home names the reason of the bypass`);
  }
  // a press whose answer comes late: what was asked for, or has happened, since then holds
  await start('en'); await go('Bypass', '.stage .pw'); await now({}, 'late'); const off = await evaluate(look);
  const press1 = async (method) => { await evaluate(`S.mode = 'vpn'; tell('mg://settings', { mode: 'vpn' }); S.sent = []; S.late = null; S.wait = '${method}'; document.querySelector('.stage .pw').click()`); await until(`${method} is not sent`, '!!S.late'); };
  await press1('settings.set'); await evaluate(`localStorage.setItem('asks', Number(localStorage.getItem('asks')) + 1); S.late()`); await still('late');
  assert.deepEqual(await evaluate('S.sent.splice(0)'), AGAIN.slice(0, 1), 'something else was asked for meanwhile, and the bypass is started all the same');
  await press1('connect'); await now(failed('offline'), 'late'); await evaluate(`S.refuse = 'connect'; S.late()`); await still('late');
  assert.equal((await evaluate(look)).s, WORDS.en.offline, 'a late refusal hides the reason that the service has told since');
  await evaluate(`document.querySelector('.stage .pw').click()`); await still('late'); assert.equal((await evaluate(look)).s, WORDS.en.offline, 'a refusal after a failure hides the reason, which the service tells still');
  await evaluate(`S.refuse = ''`); await now({}, 'late'); await press1('connect'); await evaluate(`document.querySelector('.stage .pw').click()`); await still('late'); await evaluate('S.late()'); await still('late');
  assert.deepEqual(await evaluate('S.sent'), AGAIN, 'two presses on the page start it twice');
  await now({ state: 'blocked', error: 'kill_switch', since_unix: 3 }, 'late'); await press1('connect'); await now({}, 'late'); await evaluate(`S.refuse = 'connect'; S.late()`); await until('the mode has opened the network, and the refusal after that is not told', `!!document.querySelector('.stage .blk-b .cta')`);
  await now({ since_unix: 4 }, 'late'); await evaluate(`document.querySelector('.stage .pw').click()`); await until('a refusal is not told', `!!document.querySelector('.stage .blk-b .cta')`);
  await now({ since_unix: 5 }, 'late'); assert.deepEqual(await evaluate(look), off, 'switched off elsewhere after a refusal, and the page tells of the refusal still');
  // the hotkey: the bypass again; it fails once more, or is refused, and its page opens. After a failure of the VPN, the VPN
  const press = async (first) => { await start('en', '', first, { hotkey: 'Ctrl+Alt+M' }); await until('no hint', 'S.tip'); await evaluate(`S.sent = []; tell('mg://hotkey', null)`); };
  await press(failed('offline')); assert.deepEqual(await sent('the hotkey', 2), AGAIN);
  await now(failed('offline'), 'the hotkey'); assert.deepEqual(await sent('the hotkey, it fails again', 1), ['open Bypass']);
  await press(failed('offline')); await sent('the hotkey', 2); await now({ state: 'connected', route: 'bypass', since_unix: 2 }, 'the hotkey'); await now({ state: 'reconnecting' }, 'the hotkey'); await now(failed('offline'), 'the hotkey');
  assert.deepEqual(await evaluate('S.sent'), [], 'the bypass came on by the hotkey, and a failure long after it opens the window');
  await start('en', '', failed('offline'), { hotkey: 'Ctrl+Alt+M' }); await until('no hint', 'S.tip'); await evaluate(`S.refuse = 'connect'; S.sent = []; tell('mg://hotkey', null)`);
  assert.deepEqual(await sent('the hotkey, refused', 3), [...AGAIN, 'open Bypass']);
  await press({ state: 'error', error: 'no_server_answers' }); assert.deepEqual(await sent('the hotkey, the VPN', 1), ['connect {"server":"auto","sub":"u1"}']);
  await now({ state: 'error', error: 'no_server_answers' }, 'the hotkey'); assert.deepEqual(await sent('the hotkey, the VPN fails', 1), ['open Main']);
});

// ---- the panel of the tray
const tray = () => browser(async ({ evaluate, until, start, still, now, sent }) => {
  const look = `(() => { const q = (x) => document.querySelector(x), seen = (e) => !!e?.checkVisibility({ visibilityProperty: true }), t = q('.fy-st b'), s = q('.fy-st .s'), a = [...document.querySelectorAll('.fy-strip .acts button')].filter(seen);
    return { k: seen(q('.fy-st .k')), t: t.textContent, s: s.textContent.trim(), b: a.map((x) => x.textContent), pri: a.map((x) => x.classList.contains('pri')), orb: q('.fy-orb').getAttribute('aria-label'), cut: [t, s, ...a].some((e) => e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 2) }; })()`;
  const click = (n) => evaluate(`S.sent = []; [...document.querySelectorAll('.fy-strip .acts button')].filter((e) => e.checkVisibility())[${n}].click()`);
  for (const [lang, w] of Object.entries(WORDS)) {
    await start(lang, '?screen=Tray'); await until(`${lang}: no panel`, `!!document.querySelector('.fy-st b')`);
    await now({ state: 'error', error: 'tunnel_failed' }, lang); const vpn = await evaluate(look);
    assert.ok(vpn.k && vpn.t !== w.t && vpn.b.length === 2 && vpn.b[0] === w.net && vpn.b[1] !== w.again, `${lang}: the VPN did not connect: ${JSON.stringify(vpn)}`);
    for (const [code, why] of CASES) {
      await now(failed(code), lang);
      assert.deepEqual(await evaluate(look), { k: false, t: w.t, s: why ? w[why] : '', b: [w.again, w.net], pri: [true, false], orb: w.again, cut: false }, `the panel, ${lang}, ${code || 'no reason'}`);
    }
    await click(0); assert.deepEqual(await sent(`${lang}: again`, 2), AGAIN, `${lang}: again, and nothing else opens`);
    await evaluate(`S.mode = 'vpn'`); await now(failed('offline'), lang); await evaluate(`S.sent = []; document.querySelector('.fy-orb').click()`); assert.deepEqual(await sent(`${lang}: the large button`, 2), AGAIN, lang);
    await now(failed('offline'), lang); await click(1); assert.deepEqual(await sent(`${lang}: the network`, 1), ['open Diag'], lang);
    await now({ state: 'error', error: 'tunnel_failed' }, lang); assert.deepEqual(await evaluate(look), vpn, `${lang}: the VPN did not connect, after the bypass`);
    await evaluate(`S.mode = 'vpn'; S.sent = []; document.querySelector('.fy-orb').click()`); assert.deepEqual(await sent(`${lang}: the VPN`, 1), ['connect {"server":"auto","sub":"u1"}'], lang);
    // refused: it stays as it is
    await evaluate(`S.refuse = 'connect'`); await now(failed('offline'), lang); await click(0); await sent(lang, 1); await still(lang); assert.equal((await evaluate(look)).t, w.t, `${lang}: refused`);
  }
  // two presses while the first has no answer are one; a press that something else came after changes nothing, the sites that are opened neither
  const open1 = async (more) => { await start('en', '?screen=Tray', failed('offline'), more); await until('no panel', `document.querySelector('.fy-st b')?.textContent === ${JSON.stringify(WORDS.en.t)}`); await still('late'); };
  await open1(); await evaluate(`S.wait = 'connect'`); await click(0); await until('connect is not sent', '!!S.late');
  await evaluate(`document.querySelector('.fy-orb').click()`); await still('late'); await evaluate('S.late()'); await still('late');
  assert.deepEqual(await evaluate('S.sent'), AGAIN, 'a second press before the answer starts it once more');
  await open1({ bare: '1' }); await evaluate(`S.wait = 'bypass.get'`); await click(0); await until('the services are not asked for', '!!S.late');
  await evaluate(`localStorage.setItem('asks', Number(localStorage.getItem('asks')) + 1); S.late()`); await still('late');
  assert.deepEqual(await evaluate('S.sent'), [], 'something else was asked for meanwhile, and the press still changes what is opened');
  await open1(); await evaluate(`S.wait = 'bypass.get'`); await click(0); await until('the services are not asked for', '!!S.late');
  await now({ state: 'connected', server: 'Narnia', server_id: 's1', protocol: 'hysteria2', since_unix: 9 }, 'late'); await evaluate('S.late()'); await still('late');
  assert.deepEqual(await evaluate('S.sent'), [], 'the VPN has come on meanwhile, and the press of before takes it down');
});

await Promise.all([page(), tray()]);
console.log('the bypass did not start: ok');
