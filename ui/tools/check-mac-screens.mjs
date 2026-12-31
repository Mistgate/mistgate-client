// What this checks: the window for a Mac has nothing that Mistgate for Mac does not do. In five languages, on Home, Routes, Diagnostics,
// all of Settings and the quick panel: no bypass, no programs and no "Active now", no kill switch to press, no start with the system, no
// move to the channel for allowlists, no updater. Not hidden: it is not in the page. The words looked for are read from the screens for
// Windows. The row of the kill switch and the page of the new versions say what is so, and the button there opens the download page.
// Nobody asks the service or the shell about any of it, on a timer neither. With the bypass left in the settings, or named as the screen
// to open, it is Home, and its button switches the VPN on. The title bar has neither tabs nor buttons and drags the window; the place of the system's buttons at its left is free. A
// file of settings with the kill switch at "Always" leaves no question that nobody can see.
// In a browser, on the Mac's pages (../dist-mac) over a stand-in of the service. Run after `pnpm exec vite build --outDir ../dist-mac
// --emptyOutDir` with MISTGATE_MAC=1: node tools/check-mac-screens.mjs
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { inBrowser } from './browser.mjs';

const LANGS = ['en', 'ru', 'zh', 'fa', 'tr'], PAGE = 'https://github.com/Mistgate/mistgate-client/releases/latest';
// what a file of Windows has and a Mac does not take
const LEFT = {
  en: ['Blocking internet without VPN won’t be moved: Mistgate for Mac doesn’t have it yet', 'Program rules won’t be moved: they are for Windows'],
  ru: ['Блокировка интернета без VPN не перенесётся: в Mistgate для Mac её пока нет', 'Правила программ не перенесутся: они для Windows'],
  zh: ['“无 VPN 时阻断网络”不会迁移：Mac 版 Mistgate 暂无此功能', '程序规则不会迁移：它们只适用于 Windows'],
  fa: ['قطع اینترنت بدون VPN منتقل نمی‌شود: هنوز در Mistgate برای Mac نیست', 'قاعده‌های برنامه منتقل نمی‌شوند: آن‌ها برای Windows هستند'],
  tr: ['VPN yokken interneti engelleme aktarılmaz: Mac için Mistgate’te henüz yok', 'Program kuralları aktarılmaz: bunlar Windows içindir'],
};
const read = (lang, file) => readFileSync(new URL(`../src/screens/${lang}/${file}`, import.meta.url), 'utf8');
// what the screens for Windows call it: where that is, and the words
const GONE = {
  'the bypass': ['Main.html', /href="Bypass\.dc\.html">.*?<\/svg>([^<]+)<\/a>/],
  'the Programs tab': ['Routes.html', /vPick\.apps\}\}">.*?<\/span>([^<]+)</], 'Add .exe': ['Routes.html', /g-folder-plus" aria-hidden="true"><\/span><span>([^<]+)</],
  'Active now': ['Routes.html', /fl\.go\}\}".*?<b>([^<]+)<\/b><span>([^<]+)</],
  'the kill switch': ['Settings.html', /ksSet\.off\}\}">[^<]+<.*?ksSet\.while\}\}">([^<]+)<.*?ksSet\.always\}\}">([^<]+)</], 'what it lets through': ['Settings.html', /openExc\}\}">.*?<b>([^<]+)</],
  'the start with the system': ['Settings.html', /g-computer" aria-hidden="true"><\/span><\/span><span class="tx"><b>([^<]+)</], 'the window at that start': ['Settings.html', /aria-label="([^"]+)"><\/button><\/div><div class="sx-row "><span class="mono neu"><span class="gl g-xmark"/],
  'the channel for allowlists': ['Settings.html', /mono wl">.*?<b>([^<]+)</], 'updates by themselves': ['Settings.html', /g-cloud-download" aria-hidden="true"><\/span><\/span><span class="tx"><b>([^<]+)</],
  'the latest version': ['Settings.logic.js', /latest: \{ c: 'latest', t: '([^']+)', .*? b: '([^']+)'/],
};
const gone = Object.fromEntries(LANGS.map((lang) => [lang, Object.entries(GONE).flatMap(([what, [file, where]]) => {
  const found = where.exec(read(lang, file));
  assert.ok(found, `${lang}/${file}: ${what} is not found any more, and this check looks for its words`);
  return found.slice(1).map((word) => [word.trim(), what]);
})]));
// the words, en and ru as the owner took them: the row of the kill switch, the line of Updates, its card and button
const SAID = {
  en: ['Not in Mistgate for Mac yet. If VPN drops, apps go online without it', 'New versions come out on Mistgate’s GitHub page', 'On Mac, update by hand: Mistgate doesn’t check for new versions itself', 'Open the download page'],
  ru: ['В Mistgate для Mac этого пока нет. Если VPN оборвётся, приложения выйдут в сеть без него', 'Новые версии выходят на странице Mistgate в GitHub', 'На Mac обновляйте вручную: Mistgate сам не проверяет новые версии', 'Открыть страницу загрузки'],
  zh: ['Mac 版 Mistgate 暂无此功能。如果 VPN 断开，应用会不经 VPN 联网', '新版本发布在 Mistgate 的 GitHub 页面', '在 Mac 上请手动更新：Mistgate 不会自行检查新版本', '打开下载页面'],
  fa: ['هنوز در Mistgate برای Mac نیست. اگر VPN قطع شود، برنامه‌ها بدون آن آنلاین می‌شوند', 'نسخه‌های جدید در صفحه Mistgate در GitHub منتشر می‌شوند', 'در Mac دستی به‌روزرسانی کنید: Mistgate خودش نسخه‌های جدید را بررسی نمی‌کند', 'باز کردن صفحه دانلود'],
  tr: ['Mac için Mistgate’te henüz yok. VPN koparsa uygulamalar VPN’siz çevrimiçi olur', 'Yeni sürümler Mistgate’in GitHub sayfasında yayımlanır', 'Mac’te elle güncelleyin: Mistgate yeni sürümleri kendisi denetlemez', 'İndirme sayfasını aç'],
};
const OFF = { en: 'off', ru: 'выключен', zh: '已关闭', fa: 'خاموش', tr: 'kapalı' };

// what draws "Active now" is not in the build either: with no button it would ask for nothing, and nobody would see that it is there
const built = new URL('../../dist-mac/assets/', import.meta.url);
for (const lost of ['flows.now', 'wlh-auto']) assert.deepEqual(readdirSync(built).filter((file) => file.endsWith('.js') && readFileSync(new URL(file, built), 'utf8').includes(lost)), [], `${lost}: "Active now", or the channel for allowlists by itself, is in the build`);

// ---- the service of a Mac, and the shell. sessionStorage "was": the settings and the status it starts with
const service = () => {
  if (location.protocol !== 'http:') return;
  const was = JSON.parse(sessionStorage.getItem('was') ?? '{}'), now = Math.floor(Date.now() / 1000), handlers = [], heard = {};
  const settings = { kill_switch: 'off', lan: true, protocol: 'auto', game: false, autoconnect: false, mode: 'vpn', route_mode: 'smart', route_region: 'none', dns: 'auto', ...was.settings };
  const status = { state: 'connected', server: 'Germany', server_id: 's1', protocol: 'hysteria2', error: '', step: '', since_unix: now - 754, ...was.status };
  const servers = [{ id: 's1', name: 'Germany', protocol: 'hysteria2', country: 'DE' }, { id: 's2', name: 'Finland', protocol: 'awg', country: 'FI' }, { id: 'w1', name: 'Finland', protocol: 'vless', purpose: 'whitelist', country: 'FI' }];
  const subs = [{ id: 'u1', kind: 'url', managed: true, name: 'Plan', host: 'panel.example.com', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers }];
  const list = () => ({ collections: [], sites: [], apps: [] }), rules = { direct: list(), vpn: list(), block: list() }, routes = () => ({ mode: settings.route_mode, region: 'none', effective: 'none', available: false, entries: 0, updated_unix: now, rules, suggest: { direct: [], vpn: [] } });
  const result = { at_unix: now, sub: 'u1', network: { kind: 'wifi' }, vpn: true, servers: servers.map((x) => ({ id: x.id, name: x.name, protocol: x.protocol, verdict: 'ok', reason: '', rtt_ms: 40 })), route: { verdict: 'unknown' }, udp: { verdict: 'ok' }, nat: { verdict: 'open' }, foreign: { verdict: 'ok', total: 10, open: 10 }, dns: { verdict: 'unknown', checked: 0, replaced: 0 }, freeze: { verdict: 'ok', targets: [] } };
  const rpc = {
    status: () => status, 'settings.get': () => { if (was.deaf) throw { code: 'timeout' }; return settings; }, 'subs.list': () => ({ subs }), 'routes.get': routes, 'routes.set': routes, 'routes.lists': () => ({ lists: [], unique: 0, duplicates: 0 }),
    'settings.set': (p) => { if ((p.kill_switch ?? 'off') !== 'off') throw { code: 'bad_params' }; return Object.assign(settings, p); }, // as on a Mac
    connect: () => status, 'servers.ping': () => ({ rtt: { s1: 38, s2: 52 } }), 'diag.get': () => ({ state: 'done', step: 0, pct: 0, error: '', result }), 'log.get': () => ({ entries: [] }), 'history.get': () => ({ kept: 'disk', since_unix: now, moves: [] }),
    'proxy.get': () => ({ on: true, lan: false, local_login: false, host: '192.0.2.10', socks_port: 1080, http_port: 8080, user: 'mistgate', password: 'sample', socks_error: '', http_error: '', clients: 0 }),
  };
  Object.assign(window, { calls: [], shell: [], said: [], every: [], tell: (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload })) });
  const often = window.setInterval.bind(window);
  window.setInterval = (f, ms, ...a) => { window.every.push(ms); return often(f, ms, ...a); };
  for (const k of ['warn', 'error']) console[k] = (...a) => window.said.push(a.map((x) => x?.stack ?? String(x)).join(' '));
  addEventListener('error', (e) => window.said.push('Error ' + e.message));
  addEventListener('unhandledrejection', (e) => window.said.push('unhandled ' + JSON.stringify(e.reason)));
  const label = location.search.includes('screen=Tray') ? 'tray' : 'main';
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener: (event, id) => { heard[event] = (heard[event] ?? []).filter((x) => x !== id); } };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label }, currentWebview: { label } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return a.handler; }
      if (cmd !== 'rpc') { window.shell.push([cmd, a]); return cmd === 'open_settings_file' ? was.file ?? null : cmd === 'plugin:window|is_visible' ? true : null; }
      window.calls.push([a.method, a.params]);
      if (!rpc[a.method]) throw { code: 'unknown_method' };
      return structuredClone(rpc[a.method](a.params));
    },
  };
};
// ---- in the page
const tools = () => {
  const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)].filter((e) => !e.closest('.dev')), rest = (ms = 40) => new Promise((r) => setTimeout(r, ms));
  const until = async (what, f) => { for (let i = 0; i < 200; i++) { const x = f(); if (x) return x; await rest(25); } throw new Error(`not on the screen: ${what}`); };
  const press = async (s, i = 0) => { (await until(s, () => $$(s).at(i))).click(); await rest(); };
  const go = async (screen, mark) => { window.tell('mg://nav', screen); await until(`${screen}: ${mark}`, () => $(mark)); await rest(80); };
  // every text of the page and every word of its attributes, also of what is not drawn
  const texts = () => $$('body, body *').flatMap((e) => [...['aria-label', 'title', 'alt', 'placeholder'].map((a) => e.getAttribute(a)), ...[...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.data)]).filter(Boolean).map((s) => s.trim());
  const MARKS = '.bp-mode, .bp-seg, .ex-lb, .ex-lv, .up-new, .up-bar, .mono.wl, a[href*="Bypass"], .sx-ni .bd.new';
  window.t = {
    rest, until, go, press,
    // what is there of the words that must not be, and of their marks
    look: (words) => { const all = new Set(texts()); return [...words.filter(([word]) => all.has(word)).map(([word, what]) => `${what}: “${word}”`), ...$$(MARKS).map((e) => `<${e.localName} class="${e.className.baseVal ?? e.className}">`)]; },
    home: () => until('Home', () => $('.subsel') && $$('.list .r').length > 1),
    main: { home: () => go('Main', '.subsel'), subscriptions: () => press('.subsel'), protocols: () => go('Settings', '.sx-nav').then(() => go('Main', '.subsel')).then(() => press('.cb-pr')) },
    routes: { routes: () => go('Routes', '.lcard .grid'), sites: () => press('.utabs button', -1), lists: () => press('.rh-a .lsb', -1), all: async () => { await go('Main', '.subsel'); await go('Routes', '.lcard'); await press('.mr-b', 2); await until('the scheme', () => $('.sch')); }, selected: async () => { await press('.mr-b', 1); await until('the collections', () => $('.lcard .grid')); } },
    diag: { diagnostics: () => go('Diag', '.ck'), log: () => press('.utabs button', 1) },
    settings: Object.fromEntries(['conn', 'sub', 'priv', 'look', 'notif', 'upd', 'proxy', 'about'].map((sec, i) => [sec, async () => { if (!i) await go('Settings', '.sx-ni'); await press('.sx-ni', i); await until(sec, () => $$('.sx-ni')[i].getAttribute('aria-current') === 'page' && $('.sx-pg')); }])),
    tabs: () => $$('.utabs button').length,
    tile: () => { const lock = $('.stats3 .g-lock'); return [lock.closest('.st3').querySelector('.tx > span').textContent, lock.parentElement.className]; },
    // the row of the kill switch: its line, and whatever of its group may be pressed
    ks: () => { const card = $('.sx-pg .g-lock').closest('.sx-card'); return { rows: card.children.length, line: card.querySelector('.tx > span').textContent, controls: card.querySelectorAll('button, a, input, select, [role]').length }; },
    upd: () => { const pg = $('.sx-pg'), b = pg.querySelectorAll('button, a, input, select'); return { line: pg.querySelector('.sx-h p').textContent, title: pg.querySelector('.up-top b').textContent, text: pg.querySelector('.up-top .tx > span').textContent, button: b[0].textContent, controls: b.length, cards: pg.children.length }; },
    box: (s) => { const r = $(s).getBoundingClientRect(); return [r.left, r.top, r.width, r.height].map(Math.round); },
    all: (s) => $$(s),
    under: (x, y, w, h) => $$('button, a, img, input, .ex-hb, .nb, .tbs').filter((e) => { const r = e.getBoundingClientRect(); return r.width && r.left < x + w && r.right > x && r.top < y + h && r.bottom > y; }).map((e) => e.outerHTML.slice(0, 80)),
    kept: () => ({ inert: $$('[inert]').length, sheet: !!$('.sheet'), scrim: !!$('.scrim') }),
    always: async () => { await window.t.settings.conn(); await window.t.settings.about(); await press('#mv-load'); await until('the groups', () => $('.sheet')); await press('.sheet .addb'); await until('the end', () => window.calls.some(([m]) => m === 'settings.set')); await rest(400); },
  };
};

const FORBIDDEN = /^(bypass|flows|apps)\.|^(autostart|autostart_on|autostart_blocked|open_startup_settings|pick_exe|missing_programs|plugin:updater\|.*)$/;
await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate, send }) => {
  // as the engine of a Mac names itself: some of the code goes by that
  await send('Emulation.setUserAgentOverride', { userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko)', platform: 'MacIntel' });
  await send('Emulation.setFocusEmulationEnabled', { enabled: true });
  let lang = 'en';
  const wrong = [], at = (x) => `t.${x}`;
  const quiet = async (where) => {
    const { calls, shell, every, said } = await evaluate('({ calls, shell, every, said })');
    for (const [name, params] of [...calls, ...shell]) if (FORBIDDEN.test(name) || name === 'settings.set' && 'whitelist_auto' in params) wrong.push(`${lang}, ${where}: asks for ${name}`);
    if (every.some((ms) => ms > 3_600_000)) wrong.push(`${lang}, ${where}: a timer of ${every.find((ms) => ms > 3_600_000) / 3_600_000} hours, the updater's`);
    const words = new Set(gone[lang].map(([word]) => word));
    for (const [name, a] of shell) if (name === 'tray_state') for (const word of words) if (a.tooltip.includes(word)) wrong.push(`${lang}, ${where}: “${word}” in the hint of the icon`);
    assert.deepEqual(said, [], `${lang}, ${where}: the console`);
  };
  const look = async (where) => { for (const x of await evaluate(`t.look(${JSON.stringify(gone[lang])})`)) wrong.push(`${lang}, ${where}: ${x}`); };
  const start = async (query = '', { was = {}, screen } = {}) => {
    await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('lang', '${lang}'); sessionStorage.setItem('was', ${JSON.stringify(JSON.stringify(was))}); ${screen ? `sessionStorage.setItem('mg.screen', '${screen}')` : ''}`);
    await open(query);
  };
  await open('');
  for (lang of LANGS) {
    await start();
    await evaluate(at('home()'));
    for (const part of ['main', 'routes', 'diag', 'settings']) for (const step of await evaluate(`Object.keys(t.${part})`)) {
      await evaluate(at(`${part}.${step}()`));
      await look(step);
      if (step === 'routes') assert.equal(await evaluate(at('tabs()')), 2, `${lang}: Routes has two tabs`);
      if (step === 'conn') {
        const { line, ...ks } = await evaluate(at('ks()'));
        if (ks.controls || ks.rows !== 1) wrong.push(`${lang}: the kill switch has ${ks.rows} rows and ${ks.controls} controls`);
        assert.equal(line, SAID[lang][0]);
      }
      if (step === 'upd') {
        const { line, title, text, button, ...upd } = await evaluate(at('upd()'));
        assert.deepEqual(upd, { controls: 1, cards: 2 }, `${lang}: Updates has its line, one card and one button`);
        assert.match(title, /^Mistgate \d+\.\d+\.\d+$/);
        assert.deepEqual([line, text, button], SAID[lang].slice(1));
        const [x, y, w, h] = await evaluate(at(`box('.up-act a')`));
        for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x: x + w / 2, y: y + h / 2, button: 'left', clickCount: 1 });
        await evaluate(at('rest(100)'));
        assert.deepEqual(await evaluate(`shell.filter(([cmd]) => cmd === 'open_url')`), [['open_url', { url: PAGE }]], `${lang}: the button opens the download page`);
      }
    }
    await quiet('the window');

    await start('?screen=Tray');
    await evaluate(at(`until('the panel', () => document.querySelectorAll('.fy-r').length > 2)`));
    await look('the panel');
    await quiet('the panel');

    // the mode was left at "bypass", and the screen to come back to is the bypass's
    const was = { settings: { mode: 'bypass' }, status: { state: 'connected', route: 'bypass', server: '', server_id: '', protocol: '' } };
    for (const [query, screen] of [['', 'Bypass'], ['?screen=RoutesBypass', undefined]]) {
      await start(query, { was, screen });
      await evaluate(at('home()'));
      await look('Home with the bypass kept');
      await evaluate(at(`go('Settings', '.sx-nav')`));
      await evaluate(at(`go('Bypass', '.subsel')`)); // named by an event, too
      await look('the bypass by its name');
    }
    await evaluate(at(`press('.orb .pw')`)); // and it is the VPN that is switched on
    await evaluate(at(`until('the call to connect', () => calls.some(([m]) => m === 'connect'))`));
    assert.deepEqual(await evaluate(`calls.filter(([m]) => m === 'settings.set' || m === 'connect').map(([m, p]) => m + ' ' + (p.mode ?? ''))`), ['settings.set vpn', 'connect '], lang);
    await quiet('the bypass kept');
    await start('?screen=Tray', { was });
    await evaluate(at(`until('the panel', () => document.querySelectorAll('.fy-r').length > 2)`));
    await look('the panel with the bypass kept');
    await quiet('the panel with the bypass kept');
  }

  // ---- the service did not tell its settings: the scheme of "Everything" does not say that a kill switch is on
  for (lang of LANGS) {
    await start('', { was: { deaf: true, settings: { route_mode: 'all' } } });
    await evaluate(at('home()'));
    await evaluate(at(`go('Routes', '.sch')`));
    assert.deepEqual(await evaluate(at('tile()')), [OFF[lang], 'mono neu'], `${lang}: the kill switch on Routes`);
  }

  // ---- the title bar: no tabs and no buttons, for a Mac draws its own at the left. What is there stands clear of them, also with
  // "Personal info hidden" on, and all the rest of it drags the window. In Farsi the rail is at the right, in the others under them
  const LIGHTS = [0, 0, 72, 40];
  for (lang of LANGS) {
    const fa = lang === 'fa';
    await start();
    await evaluate(`sessionStorage.setItem('mg.hide', '1')`);
    await open('');
    await evaluate(at('home()'));
    for (const [screen, mark] of [['Main', '.subsel'], ['Routes', '.lcard'], ['Diag', '.ck'], ['Settings', '.sx-ni']]) {
      await evaluate(at(`go('${screen}', '${mark}')`));
      const [left, top, width, height] = await evaluate(at(`box('.tb')`)), [x, , w] = await evaluate(at(`box('.tb .ex-hb')`));
      assert.deepEqual([top, height, await evaluate(at(`all('.tb .cap').length`))], [0, 48, 0], `${lang}, ${screen}: the title bar`);
      assert.equal(fa ? x : left + width - x - w, fa ? 80 : 16, `${lang}, ${screen}: the notice at the side`);
      assert.equal((await evaluate(at(`box('.rlogo')`)))[1], fa ? 16 : 44, `${lang}, ${screen}: the logo`);
      assert.deepEqual(await evaluate(at(`under(${LIGHTS})`)), [], `${lang}, ${screen}: under the system's buttons`);
    }
    const [left] = await evaluate(at(`box('.tb')`));
    await send('Input.dispatchMouseEvent', { type: 'mousePressed', x: left + 420, y: 24, button: 'left', clickCount: 1 });
    await evaluate(at('rest(60)'));
    assert.equal(await evaluate(`shell.filter(([cmd]) => cmd === 'plugin:window|start_dragging').length`), 1, `${lang}: the title bar drags the window`);
    await send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: left + 60, y: 24, button: 'left', clickCount: 1 });
  }

  // ---- the quick panel hangs from the top of its window, which begins under the menu bar
  await start('?screen=Tray');
  await evaluate(at(`until('the panel', () => document.querySelector('.ty-fly')?.offsetHeight > 200)`));
  const [panelLeft, panelTop, panelWidth] = await evaluate(at(`box('.ty-fly')`));
  assert.deepEqual([panelTop, panelLeft, await evaluate('innerWidth') - panelLeft - panelWidth], [4, 8, 8], 'the place of the quick panel');

  // ---- the menu bar icon: one colour, for macOS paints it, and a shape for each state; the first one is in the shell itself
  await start();
  await evaluate(at('home()'));
  const icon = (more) => evaluate(`(async () => {
    shell.length = 0;
    tell('mg://status', ${JSON.stringify({ server: '', server_id: '', protocol: '', error: '', step: '', since_unix: 1, ...more })});
    const a = await t.until('the icon', () => shell.filter(([cmd]) => cmd === 'tray_state').at(-1)?.[1]);
    return [a.size, a.rgba];
  })()`);
  const pause = { state: 'on', until_unix: Math.floor(Date.now() / 1000) + 900, open: true }, icons = {};
  for (const [name, more] of Object.entries({ on: { state: 'connected' }, off: { state: 'off' }, ing: { state: 'connecting' }, error: { state: 'error', error: 'no_server_answers' }, pz: { state: 'paused', pause }, ks: { state: 'blocked', error: 'kill_switch' } })) {
    const [size, rgba] = await icon(more);
    assert.deepEqual([size, rgba.length, rgba.some((v, i) => i % 4 < 3 && v)], [36, 36 * 36 * 4, false], `the icon “${name}” is of one colour`);
    icons[name] = rgba.join();
  }
  assert.equal(new Set(Object.values(icons)).size, 6, 'each state has a shape of its own');
  // the shell's first icon is a picture of the same shape. A browser without a video card smooths the edges otherwise, by up to 69
  // of 255: so much is let through at an edge, and nothing where all around is empty or all of it is filled
  const alpha = (bytes) => [...bytes].filter((v, i) => i % 4 === 3), near = [-37, -36, -35, -1, 0, 1, 35, 36, 37];
  const first = alpha(readFileSync(new URL('../src-tauri/icons/menu-bar-off.rgba', import.meta.url))), off = alpha(icons.off.split(',').map(Number));
  const even = (a, i) => near.every((d) => !a[i + d]) || near.every((d) => a[i + d] === 255);
  assert.deepEqual([first.length, off.filter((v, i) => Math.abs(v - first[i]) > (even(first, i) || even(off, i) ? 4 : 90)).length], [off.length, 0], 'the icon the shell starts with');

  // ---- a subscription without servers: what a Mac works with. One that is over, or none at all, says its own words as before
  const NONE = {
    en: 'No servers for Mac in this subscription', ru: 'В подписке нет серверов для Mac', zh: '此订阅中没有适用于 Mac 的服务器',
    fa: 'در این اشتراک سروری برای Mac نیست', tr: 'Bu abonelikte Mac için sunucu yok',
  };
  for (lang of LANGS) {
    await start();
    await evaluate(at('home()'));
    const show = (more) => evaluate(`(async () => {
      const { subs } = await __TAURI_INTERNALS__.invoke('rpc', { method: 'subs.list' });
      tell('mg://status', { state: 'off', server: '', server_id: '', protocol: '', error: '', step: '' });
      tell('mg://subs', { subs: subs.map((s) => ({ ...s, servers: [], ...${JSON.stringify(more)} })) });
      await t.rest(400);
      return [document.querySelector('.stage .ttl').textContent, [...document.querySelectorAll('.mc-pr > span')].map((e) => e.textContent), document.querySelectorAll('.srv-e').length];
    })()`);
    assert.deepEqual(await show({}), [NONE[lang], ['Hysteria2', 'AmneziaWG', 'VLESS', 'TrustTunnel'], 0], `${lang}: no servers`);
    // without servers for a reason of its own, which the card beside it names
    for (const why of [{ expire_unix: 1 }, { removed: true, error: 'device_removed' }, { removed: true, error: 'offline' }, { error: 'device_blocked' }, ...['disabled', 'limited', 'expired', 'app_disabled'].map((stopped) => ({ stopped }))]) {
      const [title, works, empty] = await show(why);
      assert.deepEqual([title === NONE[lang], works, empty], [false, [], 1], `${lang}: ${JSON.stringify(why)}`);
    }
  }

  // ---- a file of a PC: what is not moved is said, each by its line, also when nothing else in the file differs from what is here
  const here = { route_mode: 'smart', route_region: 'none' }, program = { direct: ['C:\\Games\\a.exe'], vpn: [] };
  for (lang of LANGS) {
    const [ks, apps] = LEFT[lang];
    for (const [name, file, lines, groups] of [
      ['both and a new mode', { mode: { route_mode: 'all', route_region: 'none', kill_switch: 'while' }, apps: program }, [ks, apps], 1],
      ['the kill switch alone', { mode: { ...here, kill_switch: 'always' } }, [ks], 0],
      ['a kill switch, and a mark that is not a yes', { mode: { ...here, kill_switch: 'while', no_kill_switch: 'false' } }, [ks], 0],
      ['programs alone', { mode: { ...here, kill_switch: 'off' }, apps: program }, [apps], 0],
      ['nothing', { mode: { ...here, kill_switch: 'off' }, apps: { direct: [], vpn: [] } }, null, 0],
    ]) {
      await start('', { was: { file: JSON.stringify({ mistgate: 'settings', version: 1, ...file }) } });
      await evaluate(at('home()'));
      await evaluate(at('settings.conn()'));
      await evaluate(at('settings.about()'));
      await evaluate(at(`press('#mv-load')`));
      const sheet = await evaluate(at(`until('the sheet', () => document.querySelector('.sheet')).then(() => { const s = document.querySelector('.sheet.ex-mv'); return s && [[...s.querySelectorAll('.ex-n')].map((e) => e.textContent), s.querySelectorAll('.ex-r').length, s.querySelector('.addb').disabled]; })`));
      assert.deepEqual(sheet, lines && [lines, groups, !groups], `${lang}, the file has ${name}`);
    }
  }

  // ---- macOS is told the theme of the window at the start and when it is changed: its buttons are drawn by it
  lang = 'en';
  await start();
  await evaluate(at('home()'));
  await evaluate(at('settings.conn()'));
  await evaluate(at('settings.look()'));
  const themes = `shell.filter(([cmd]) => cmd === 'app_look').map(([, a]) => a.light)`;
  assert.deepEqual(await evaluate(themes), [false], 'the theme at the start');
  for (const word of ['Light', 'Dark']) { await evaluate(`[...document.querySelectorAll('.sx-pg [role=radio]')].find((e) => e.textContent === '${word}').click()`); await evaluate(at('rest(80)')); }
  assert.deepEqual(await evaluate(themes), [false, true, false], 'the theme after its buttons');

  // ---- a file of a PC whose kill switch is "Always": it is not asked for and not asked about, the rest is in place
  lang = 'en';
  await start('', { was: { file: JSON.stringify({ mistgate: 'settings', version: 1, mode: { route_mode: 'all', route_region: 'none', kill_switch: 'always' } }) } });
  await evaluate(at('home()'));
  await evaluate(at('always()'));
  assert.deepEqual(await evaluate(`calls.filter(([m]) => m === 'settings.set')`), [['settings.set', { route_mode: 'all', route_region: 'none' }]]);
  const { inert, ...kept } = await evaluate(at('kept()'));
  assert.deepEqual([kept, inert > 0], [{ sheet: false, scrim: false }, false], 'no window is left, seen or not');
  await quiet('the file of settings');
  assert.deepEqual([...new Set(wrong)], [], 'what Mistgate for Mac does not have');
}, `(${service})(); (${tools})();`, '../../dist-mac');
console.log('the screens of the Mac: ok');
process.exit(0); // the page's socket is still open
