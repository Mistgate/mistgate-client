// What this checks: "Hide personal info". While it is on, no name, address, link, term or traffic of the person's is on any screen, sheet,
// menu or hint, in the quick panel, in the hint of the tray icon or in a notification, in five languages: not as a text, not in an
// attribute a screen reader or a tooltip reads, not as the value of a field, and not for a moment while something opens or the
// service answers. A text of the service that no screen knows yet is hidden by itself. With the mode off the same walk sees every one of them.
// Dots never go to the service. The person's own field keeps what they type, "Copy" gives the real value but for the summary of the check
// and the password of the local proxy. That one and the QR code are first to be opened in their own places, each by itself, and stay open only
// there and until the person leaves. There is no renaming, and the mode outlives a reload of the page, not a restart.
// The words that send to "Show" at the top stand only where that button can be pressed: in no window that dims the rest.
// In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-hide.mjs
// While the mode is on "Subscription page" and a proxy of Telegram open nothing.
import assert from 'node:assert/strict';
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { inBrowser } from './browser.mjs';

const LANGS = ['en', 'ru', 'zh', 'fa', 'tr'];
const SAID = { en: 'Personal info hidden', ru: 'Персональная информация скрыта', zh: '个人信息已隐藏', fa: 'اطلاعات شخصی پنهان است', tr: 'Kişisel bilgiler gizli' };
const FIRST = { en: 'Personal info is hidden. Press “Show” at the top', ru: 'Персональная информация скрыта. Нажмите «Показать» вверху', zh: '个人信息已隐藏。请点击顶部的“显示”', fa: 'اطلاعات شخصی پنهان است. «نمایش» را در بالا بزنید', tr: 'Kişisel bilgiler gizli. Üstteki “Göster” düğmesine basın' };
const DOTS = '•'.repeat(8), EYE = 'password in span.mo'; // the one place where the password may be, once its eye was pressed

// ---- what is personal: a value for every such field of the service. "long": they look like real ones, and each has its mark.
// "short": one rare letter each. The net of live-hide.ts remembers no text that short, so here each screen has to cover them itself
const FIELDS = ('sub sub2 host host2 notice note server server2 server3 server4 server5 city city2 node label allow tgcity tgcity2 from movefrom moveto entry entry2 ip '
  + 'site site2 site3 suggest suggest2 list app app2 flow flow2 checked neighbour domain domain2 source message kvalue psource pmessage kpreview password lanip bypass bypass2 newsub newhost refusal').split(' ');
const people = (short) => Object.fromEntries(FIELDS.map((f, i) => [f, short ? String.fromCodePoint(0x13a0 + i) : `Zq${f} & Co`]));
// One subscription ends in so many days, another ended as many days ago: a number that is nowhere else on the screens
const DAYS = 633, GB = 2 ** 30, NOW = Math.floor(Date.now() / 1000), EXPIRES = NOW + DAYS * 86400 - 1800, ENDED = NOW - DAYS * 86400 - 1800;
const LOCALES = { en: 'en-US', ru: 'ru-RU', zh: 'zh-CN', fa: 'fa-IR-u-ca-gregory-nu-latn', tr: 'tr-TR' };
const day = (lang, unix) => new Intl.DateTimeFormat(LOCALES[lang], { day: 'numeric', month: lang === 'en' ? 'short' : 'long' }).format(unix * 1000);
const terms = (lang) => [day(lang, EXPIRES), day(lang, ENDED), String(DAYS), '888', '198.51.100.77', 'Hiddify'];
// the last days, the number of days, the traffic, the DNS of a file, the VPN that runs beside ours
const TERM = [...new Set(LANGS.flatMap(terms)), '810.5', '810,5', '77.5', '77,5'];

const service = (P, FIELDS, TERM, EXPIRES, ENDED, GB) => {
  if (location.protocol !== 'http:') return;
  const now = Math.floor(Date.now() / 1000), handlers = [], heard = {}, said = [], short = P.sub.length === 1;
  const site = (x) => (short ? x : x.split(' ')[0].toLowerCase() + '.example'), url = (x, path) => `https://${short ? x : site(x)}/${path}`;
  const paths = { app: `c:\\x\\${P.app}.exe`, app2: `c:\\x\\${P.app2}.exe`, flow: `c:\\x\\${P.flow}.exe`, flow2: `c:\\x\\${P.flow2}.exe` };
  const servers = [
    { id: 's1', name: P.server, protocol: 'hysteria2', node: P.node, node_label: P.node, country: 'DE', city: P.city, label: P.label, via: 'direct', ipv6: true, load: 'low', version: '1' },
    { id: 's2', name: P.server2, protocol: 'vless', node: 'n2', country: 'DE', city: P.city2, via: 'relay', via_country: 'RU' },
    { id: 's3', name: P.server3, protocol: 'awg' },
    // a kind of server that this window does not know is drawn as it is called, and the service has a new field of the same words
    { id: 's4', name: P.server4, protocol: short ? 'mist' : 'Zqunknown-net', country: 'NL', ...(short ? {} : { zone_hint: 'Zqunknown-net' }) },
    { id: 's5', name: '\u{1F1EB}\u{1F1EE} ' + P.server5, protocol: 'trusttunnel' },
    { id: 'w1', name: P.allow, protocol: 'vless', purpose: 'whitelist' }];
  const telegram = [{ node: 'x', country: 'FI', city: P.tgcity, via: 'direct', link: `tg://proxy?server=x` }, { node: 'x', country: '', city: P.tgcity2, via: 'relay', via_country: 'RU', link: `tg://proxy?server=x2` }];
  const subs = [
    { id: 'u1', kind: 'url', managed: true, name: P.sub, host: site(P.host), updated_unix: now - 600, expire_unix: EXPIRES, used_bytes: 77.5 * GB, total_bytes: 888 * GB, error: '', notice: P.notice, unsupported: 0, servers, telegram, devices_used: 2, devices_limit: 5,
      debug: { intake: true, unasked: true, request: { id: 'dbr_ask', level: 'info', note: P.note, expires_unix: now + 86400 } }, probe: { intake: true, v: 1 }, report: true, report_last: { at_unix: now, accepted: 1, error: '' } },
    { id: 'u2', kind: 'url', name: P.sub2, host: site(P.host2), updated_unix: now - 600, expire_unix: ENDED, used_bytes: 77.5 * GB, total_bytes: 0, error: '', unsupported: 0, servers: [] }];
  const result = { at_unix: now - 60, sub: 'u1', network: { kind: 'wifi' }, vpn: true,
    servers: servers.map((x, i) => ({ id: x.id, name: x.name, protocol: x.protocol, verdict: i === 2 || i === 3 ? 'down' : 'ok', reason: i === 2 || i === 3 ? 'no_answer' : '', rtt_ms: 40 + i })).concat({ id: 'gone', name: P.server5, protocol: 'awg', verdict: 'ok', reason: '', rtt_ms: 9 }),
    route: { verdict: 'ok', hop: 0, total: 9 }, udp: { verdict: 'ok' }, nat: { verdict: 'open' }, foreign: { verdict: 'ok', total: 10, open: 10 }, path_mtu: { verdict: 'ok', mtu: 1492, need: 1340, reason: '' },
    dns: { verdict: 'ok', checked: 11, replaced: 0, spoofed: true, spoofed_domains: [{ name: site(P.domain), signs: ['aa'] }, { name: site(P.domain2), signs: ['aa'] }] },
    freeze: { verdict: 'ok', targets: [{ name: 'cloudflare', bytes: 131072, verdict: 'ok' }] }, neighbours: [{ kind: 'process', name: P.neighbour }],
    speed: { verdict: 'ok', down_mbps: 42.5, up_mbps: 18.3, first_mbps: 44.1, last_mbps: 41, server: P.server } };
  const lists = ['geosite:steam', 'list:' + url(P.list, 'a.lst')];
  const end = (id, name, protocol = 'vless') => ({ id, name, protocol, sub: 'u1' });
  const kinds = (short) => ({ id: 'youtube', on: true, parts: [{ id: 'site', outcome: short }, { id: 'quic', outcome: 'quic_off' }] });
  Object.assign(window, {
    P, ENDED, diag: { state: 'done', step: 0, pct: 0, error: '', result }, calls: [], shell: [], said, copied: [], flashes: [], armed: false, hold: null, late: [], refuse: {}, step: '', subs,
    st: { state: 'connected', server: P.server, server_id: 's1', protocol: 'hysteria2', error: '', step: '', since_unix: now - 100, other_vpn: { engine: 'hiddify', state: 'adapter' }, switched: { from_protocol: 'vless', from_server: P.from, reason: 'session_lost', unix: now - 60 } },
    moves: [{ n: 3, unix: now - 60, reason: 'session_lost', by: 'service', auto: true, from: end('g1', P.movefrom), to: end('s1', P.server, 'hysteria2') }, { n: 2, unix: now - 4000, reason: '', by: 'person', auto: false, from: end('s2', P.server2), to: end('g2', P.moveto) },
      { n: 1, unix: now - 9000, reason: 'verify_failed', by: 'service', auto: true, from: end('w1', P.allow), to: end('s2', P.server2) }],
  });
  const rules = { direct: { collections: lists, sites: [site(P.site), site(P.site2)], apps: [paths.app] }, vpn: { collections: [lists[1]], sites: [site(P.site3)], apps: [paths.flow] }, block: { collections: [], sites: [] }, bypass: { collections: ['service:youtube'], sites: [site(P.bypass), site(P.bypass2)] } };
  const suggest = { direct: [{ site: site(P.suggest), count: 7 }], vpn: [{ site: site(P.suggest2), count: 7 }] };
  const routes = () => ({ mode: window.mode ?? 'smart', region: 'none', effective: 'none', available: false, entries: 0, updated_unix: now, rules: window.rules ?? rules, suggest, ...window.where });
  const asks = localStorage.getItem('check.pause') === '1'; // the VPN can be paused, and that is asked first: without it the internet is closed
  const settings = { kill_switch: asks ? 'always' : 'off', lan: true, protocol: 'auto', game: false, autoconnect: false, mode: 'vpn' };
  const proxy = { on: true, lan: true, local_login: true, host: short ? P.lanip : P.lanip.split(' ')[0] + '.10', socks_port: 1080, http_port: 8080, user: 'mistgate', password: P.password, socks_error: '', http_error: '', clients: 3 };
  const bypass = { active: false, set: { seq: 3, date_unix: now }, network: { kind: 'wifi', known: true, changed_unix: 0 }, allowlist: false, check: { running: false, first: false, done: 1, total: 1, last_unix: now }, services: [kinds('bypass')],
    sites: [{ site: site(P.bypass), outcome: 'self', strategy: 1, at_unix: now }, { site: site(P.bypass2), outcome: 'stalls', strategy: 1, at_unix: now }], catalog: { categories: ['popular'], services: [{ id: 'youtube', name: 'YouTube', icon: 'media-video', categories: ['popular'], ways: true }] } };
  const entry = (level) => ({ t_unix_ms: Date.now(), level, src: P.source, msg: P.message });
  const speed = { state: 'done', error: '', direct: false, stage: '', now_mbps: 0, limit_mb: 260, via: { verdict: 'ok', down_mbps: 312.4, up_mbps: 41.8, first_mbps: 305, last_mbps: 318.2, server: P.server }, direct_result: null };
  const rpc = {
    'settings.get': () => settings, 'settings.set': (p) => ({ ...settings, ...p }), 'subs.list': () => ({ subs: window.subs }), status: () => window.st, connect: () => window.st, disconnect: () => window.st,
    'subs.link': ({ id }) => ({ url: url(id === 'u1' ? P.host : P.host2, 's/one') }), 'subs.refresh': ({ id }) => window.subs.find((u) => u.id === id), 'subs.remove': () => ({}), 'subs.rename': ({ id }) => window.subs.find((u) => u.id === id),
    'subs.preview': ({ text }) => { if (text.includes('bad')) throw { code: 'refused', message: P.refusal }; return { ...subs[0], id: '', name: P.newsub, host: site(P.newhost), servers: [{ id: 'n1', name: 'x', protocol: 'vless' }] }; },
    'servers.ping': () => ({ rtt: Object.fromEntries(servers.map((x, i) => [x.id, 30 + i])) }), 'servers.hosts': () => ({ hosts: Object.fromEntries(servers.map((x, i) => [x.id, { host: site(i % 2 ? P.entry2 : P.entry), ips: [P.ip, 'x'] }])) }),
    'routes.get': routes, 'routes.set': (p) => { if (window.rules) window.rules = { ...window.rules, ...p }; return routes(); }, // once window.rules is there, it keeps them
    'routes.lists': () => ({ lists: [...lists, ...(window.where ? ['geosite:category-ru', 'region:ru'] : [])].map((id) => ({ id, entries: 10, updated_unix: now, error: '' })), unique: 10, duplicates: 0 }), 'routes.check': () => window.verdict ?? { route: 'direct', by: 'site', rule: site(P.site) },
    'apps.list': () => ({ apps: [{ path: paths.app, name: P.app, running: true }, { path: paths.app2, name: P.app2, running: false }] }), 'flows.now': () => ({ source: 'tunnel', apps: [{ path: paths.flow, name: P.flow, vpn: 1, direct: 0, bypass: 0 }, { path: paths.flow2, name: '', vpn: 1, direct: 2, bypass: 0 }] }),
    'diag.get': () => window.diag, 'diag.run': () => ({ state: 'running', step: 1, pct: 10, error: '', result }), 'log.get': () => ({ entries: ['info', 'warn', 'error'].map(entry) }), 'history.get': () => ({ kept: 'disk', since_unix: now - 90000, moves: window.moves }),
    'speed.get': () => speed, 'speed.cancel': () => speed, 'damaged.get': () => ({ settings: false, routes: '', subs: false }), 'proxy.get': () => ({ ...proxy, ...window.px }), 'proxy.password': () => ({ ...proxy, ...(window.px = { ...window.px, password: P.password + ' two' }) }), 'bypass.get': () => window.bp ?? bypass,
    'debug.preview': () => ({ id: 'snap', count: 2, bytes: 2048, lines: Array(window.many ?? 1).fill([{ ts: Date.now(), lvl: 'info', src: P.psource, msg: P.pmessage, kv: { [P.kvalue]: P.kpreview } }, { ts: Date.now(), lvl: 'error', src: P.psource, msg: P.pmessage }]).flat() }), 'debug.send': () => ({ ok: true, id: 'dbr_sent', lines: 2 }),
    'report.set': () => window.subs[0], ...(asks ? { pause: (p) => { if (!p) throw { code: 'bad_params' }; return window.st; } } : {}),
  };
  window.rulesNow = () => ({ rules, suggest });
  const icon = () => { const b = new Uint8Array(4 + 4 * 4 * 4).fill(255); b.set([4, 0, 4, 0]); return b.buffer; };
  const file = JSON.stringify({ mistgate: 'settings', version: 1, dns: '198.51.100.77', apps: { direct: [], vpn: ['c:\\x\\y.exe'] } });
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  window.now = (st) => { window.st = st; window.tell('mg://status', st); };
  window.list = (list) => { window.subs = list; window.tell('mg://subs', { subs: list }); };
  for (const k of ['log', 'info', 'warn', 'error', 'debug']) console[k] = (...a) => said.push(a.map((x) => x?.stack ?? (typeof x === 'object' ? JSON.stringify(x) : String(x))).join(' '));
  addEventListener('unhandledrejection', (e) => said.push('unhandled ' + JSON.stringify(e.reason)));
  Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (t) => { window.copied.push(t); } } });
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener: (event, id) => { heard[event] = (heard[event] ?? []).filter((x) => x !== id); } };
  const label = location.search.includes('screen=Tray') ? 'tray' : 'main';
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label }, currentWebview: { label } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return a.handler; }
      if (cmd === 'plugin:window|is_visible') return true;
      if (cmd === 'plugin:window|is_minimized') return false;
      if (cmd === 'app_icon') return icon();
      if (cmd === 'open_settings_file') return window.file ?? file;
      if (cmd === 'clipboard_text') return url(P.newhost, 'clip');
      if (cmd !== 'rpc') { window.shell.push([cmd, a]); return null; }
      const { method, params } = a, answer = () => { if (window.refuse[method]) throw { code: window.refuse[method] }; return structuredClone(rpc[method](params)); };
      window.calls.push([method, params]);
      if (!rpc[method]) throw { code: 'unknown_method' };
      return window.hold === method ? new Promise((yes) => window.late.push(() => yes(answer()))) : answer();
    },
  };

  // ---- the look for what is personal: in every text, attribute and field of the page, whatever is drawn
  const MARK = short ? new RegExp(`[\\u13a0-\\u13${(0xa0 + FIELDS.length - 1).toString(16)}]`, 'g') : new RegExp(`zq(${[...FIELDS, 'unknown'].join('|')})\\b`, 'gi');
  const of = (m) => (short ? FIELDS[m.charCodeAt(0) - 0x13a0] : m.slice(2).toLowerCase());
  const latin = (s) => s.replace(/٫/g, '.').replace(/[۰-۹]/g, (d) => '۰۱۲۳۴۵۶۷۸۹'.indexOf(d));
  const term = (s) => { const x = latin(s); return TERM.filter((t) => new RegExp(`(?<![\\d.,])${t.replace('.', '\\.')}(?!\\d)`).test(x)).map((t) => `“${t}”`); };
  const within = (s) => [...(s.match(MARK) ?? []).map(of), ...term(s)];
  const mine = 'data-own'; // a field the person is in
  const place = (e) => { for (let x = e; x; x = x.parentElement) { const c = x.getAttribute?.('class'); if (c) return `${x.localName}.${c.trim().split(/\s+/).join('.')}`; } return e?.localName ?? '?'; };
  const inElement = (e, found) => {
    if (e.localName === 'script' || e.localName === 'style') return;
    for (const a of e.attributes) if (!['class', 'd', 'style'].includes(a.name)) {
      for (const f of within(a.value)) found.push(`${f} in ${a.name} of ${place(e)}`);
      if (a.value.includes('••')) found.push(`dots, not words, in ${a.name} of ${place(e)}`);
    }
    if (e.matches('.mg-appic')) found.push(`picture in ${place(e.parentElement)}`); // a program's own
    if ('value' in e && typeof e.value === 'string' && !e.hasAttribute(mine)) for (const f of within(e.value)) found.push(`${f} in the field ${place(e)}`);
    const p = /--p:\s*(\d+)%|^width:\s*(\d+)%/.exec(e.getAttribute('style') ?? '');
    if (p && e.closest('.plan, .sx-pg, .sheet, .stage') && !['0', '40'].includes(p[1] ?? p[2])) found.push(`a bar at ${p[1] ?? p[2]}% in ${place(e)}`); // 40: the devices
  };
  const look = (node, found = []) => {
    if (node.nodeType === 3) { if (!['SCRIPT', 'STYLE'].includes(node.parentNode?.nodeName)) {
      for (const f of within(node.data)) found.push(`${f} in ${place(node.parentNode)}`);
      if (isOn() && node.data.includes('••') && !node.parentNode?.closest('mg-dots, option')) found.push(`dots that are read as dots in ${place(node.parentNode)}`);
    }
    return found; }
    if (node.nodeType !== 1 && node.nodeType !== 9) return found;
    if (node.nodeType === 1) inElement(node, found);
    const all = document.createTreeWalker(node, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT);
    while (all.nextNode()) { const x = all.currentNode; if (x.nodeType === 1) inElement(x, found); else look(x, found); }
    return found;
  };
  // the first server of a country is the country alone: "Germany", "Germany 2". A name and its number may be two texts
  window.firsts = () => {
    const names = new Intl.DisplayNames([document.documentElement.lang], { type: 'region' }), one = new RegExp(`(${['DE', 'NL', 'FI', 'RU'].map((cc) => names.of(cc)).join('|')}) 1(?!\\d)`);
    const told = [document.body.textContent, document.title, ...[...document.querySelectorAll('[aria-label], [title], [alt]')].flatMap((e) => ['aria-label', 'title', 'alt'].map((a) => e.getAttribute(a) ?? '')), ...window.shell.map(([, a]) => JSON.stringify({ ...a, rgba: 0 }))];
    return told.flatMap((s) => { const m = one.exec(latin(s)); return m ? [m[0]] : []; });
  };
  Object.assign(window, { within, latin });
  // a field for a text of which nobody said whether it is closed
  window.unlisted = (root) => [...root.querySelectorAll('input, textarea, [contenteditable]')].filter((e) => !NO_TEXT.includes(e.type) && !e.matches(LISTED)).map((e) => 'a field nobody named: ' + e.outerHTML.slice(0, 160));
  window.look = () => [...new Set([...look(document), ...window.unlisted(document), ...(isOn() && document.querySelector('.ex-q') ? ['a QR code'] : []), ...within(document.title), ...window.shell.flatMap(([cmd, a]) => within(JSON.stringify({ ...a, rgba: 0 })).map((f) => `${f} to Windows by ${cmd}`))])];
  // what was on the page only for a moment
  const isOn = () => (label === 'tray' ? localStorage.getItem('hide') : sessionStorage.getItem('mg.hide')) === '1';
  window.isOn = isOn;
  window.armed = isOn();
  new MutationObserver((list) => {
    if (!window.armed) return;
    const found = [];
    for (const m of list) if (m.type === 'attributes') { if (m.target.isConnected) inElement(m.target, found); } else if (m.type === 'characterData') look(m.target, found); else m.addedNodes.forEach((n) => look(n, found));
    for (const f of new Set(found)) window.flashes.push(`${window.step}: ${f}`);
  }).observe(document, { subtree: true, childList: true, characterData: true, attributes: true });
};

// ---- the walk: every screen, sheet, menu and hint that shows something of the person's
const tools = () => {
  const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)], rest = (ms = 20) => new Promise((r) => setTimeout(r, ms));
  const until = async (what, found) => { for (let i = 0; i < 120; i++) { const x = found(); if (x) return x; await rest(25); } throw new Error(`${window.step}: not on the screen: ${what}`); };
  const press = async (s, i = 0) => { const e = await until(`${s} ${i}`, () => $$(s).filter((x) => !x.closest('.dev'))[i]); e.focus?.(); e.click(); await rest(); return e; };
  const over = async (e) => { e.dispatchEvent(new MouseEvent('mouseover', { bubbles: true })); await rest(); };
  const type = async (s, text) => { const f = await until(s, () => $(s)); f.focus(); Object.getOwnPropertyDescriptor(Object.getPrototypeOf(f), 'value').set.call(f, text); f.dispatchEvent(new Event('input', { bubbles: true })); await rest(); return f; };
  const go = async (screen, mark) => { window.dispatchEvent(new CustomEvent('mg-nav', { detail: screen })); await until(mark, () => $(mark)); await rest(30); };
  const esc = async () => { (document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })); await rest(); };
  const subs = async () => { if (!$('.subpop')) await press('.subsel'); await until('the subscriptions', () => $('.subpop .so-more')); };
  const menu = async (i) => { await subs(); if (!$('.somenu')) await press('.subpop .so-more', i); await until('the menu', () => $('.somenu')); };
  const field = '.onb-in input', LINK = 'https://new.example.com/s/one';
  const wasSubs = window.subs, wasDiag = window.diag, diag = (more) => { window.diag = { ...wasDiag, result: { ...wasDiag.result, ...more } }; window.tell('mg://diag', window.diag); }, wasSt = window.st;
  const STEPS = {
    Main: {
      home: async () => { window.st = wasSt; await go('Main', '.subsel'); await until('the servers', () => $$('.list .r').length > 5); await until('the pings and the addresses', () => window.calls.some(([m]) => m === 'servers.hosts') && $$('.list .sig .v').some((x) => /[0-9۰-۹]/.test(x.textContent))); await rest(50); },
      hints: async () => { for (const r of $$('.list .r')) { if (r.matches('button')) continue; await over(r); window.also(); r.dispatchEvent(new MouseEvent('mouseout', { bubbles: true, relatedTarget: document.body })); await rest(); } },
      protocols: () => press('.cb-pr').then(() => until('the protocols', () => $('.pop .po'))),
      subs, menu: () => menu(0),
      remove: () => press('.somenu .danger').then(() => until('the question', () => $('.sheet'))),
      kept: () => press('.sheet .lsb'),
      telegram: () => press('.servers .seg [role=tab]', 1).then(() => until('the proxies', () => $('.tgo'))),
      other: () => press('.servers .seg [role=tab]', 0),
      second: async () => { await subs(); await press('.subpop .so-b', 1); await rest(40); }, // a subscription that has ended
      first: async () => { await subs(); await press('.subpop .so-b', 0); await until('the servers', () => $$('.list .r').length > 5); },
      moving: () => { window.now({ ...wasSt, state: 'reconnecting', step: 'connect', server: window.P.server2, server_id: 's2', error: 'session_lost' }); return rest(40); },
      failed: () => { window.now({ ...wasSt, state: 'error', error: 'no_server_answers' }); return rest(40); },
      channel: () => { window.now({ ...wasSt, server: window.P.allow, server_id: 'w1', protocol: 'vless', purpose: 'whitelist' }); return rest(40); },
      noflag: () => { window.now({ ...wasSt, server: window.P.server3, server_id: 's3', protocol: 'awg' }); return rest(40); },
      ended: () => { window.now(wasSt); window.list(wasSubs.map((u) => ({ ...u, error: 'inactive', expire_unix: window.ENDED }))); return rest(40); },
      away: () => { window.list(wasSubs.map((u) => ({ ...u, removed: true, error: 'device_removed' }))); return rest(40); },
      back: () => { window.list(wasSubs); return rest(40); },
      add: async () => { await subs(); await press('.subpop .so.add'); await until('the field', () => $(field)); await type(field, LINK); $(field).setAttribute('data-own', ''); },
      looked: async () => { $(field).removeAttribute('data-own'); window.hold = 'subs.preview'; await press('.onb-go'); await until('the look', () => $('.sheet')); },
      found: async () => { window.hold = null; window.late.splice(0).forEach((f) => f()); await rest(40); await until('what was found', () => $$('.sheet .addb').length); },
      again: async () => { await press('.sheet .lsb'); await until('the field', () => $(field)); $(field).blur(); await rest(); },
      refused: async () => { await type(field, 'https://bad.example.com/s/two'); await press('.onb-go'); await until('why not', () => $('.sheet.conf, .sheet .cf-ic')); await rest(40); },
      ending: async () => { // Windows tells of it
        await esc();
        window.list(wasSubs.map((u) => (u.id === 'u1' ? { ...u, expire_unix: Math.floor(Date.now() / 1000) + 2 * 86400 } : u)));
        await rest();
        const told = window.shell.filter(([cmd]) => cmd === 'notify').map(([, a]) => a);
        if (told.length < 2) throw new Error('Windows was not told: ' + JSON.stringify(told));
        window.list(wasSubs);
      },
      fresh: async () => { await go('Settings', '.sx-nav'); await go('Main', '.subsel'); },
    },
    Routes: {
      sets: async () => { await go('Routes', '.lcard .tile'); await rest(50); },
      programs: () => press('.lcard [role=tablist] [role=tab]', 1).then(() => until('the programs', () => $('.lcard .tile .mono'))),
      sites: () => press('.lcard [role=tablist] [role=tab]', 2).then(() => until('the sites', () => $('.slist .site, .site'))),
      check: async () => { const f = $('.chk-in input'); f.setAttribute('data-own', ''); await type('.chk-in input', window.P.checked.split(' ')[0].toLowerCase() + '.example'); f.blur(); f.removeAttribute('data-own'); await until('where it goes', () => $('.cres:not(.hide)')); },
      lists: () => press('.lcard .lsb', 1).then(() => until('the lists', () => $('.lcard .add-in .g-link'))),
      flows: async () => { await press('.lcard .back'); await press('.ex-lb'); await until('the programs that are online', () => $$('.ex-ap').length === 2); },
      flow: () => press('.ex-ap .ex-r', 0),
      flow2: () => press('.ex-ap .ex-r', 1),
      shut: () => press('.sheet.ex-lv .back'),
      only: async () => { window.mode = 'selected'; window.tell('mg://routes', { mode: 'selected', region: 'none', effective: 'none', available: false, entries: 0, updated_unix: 0, ...window.rulesNow() }); await rest(40); await press('.lcard [role=tablist] [role=tab]', 2); },
      smart: () => { window.mode = 'smart'; return rest(); },
    },
    Diag: {
      results: async () => { await go('Diag', '.dres, .ck'); await until('the results', () => $$('.dres .dr-b').length > 5); },
      rows: async () => { for (const b of $$('.dres .dr-b')) if (b.getAttribute('aria-expanded') !== 'true') b.click(); await rest(40); },
      why: () => press('.dx-wb'),
      moves: () => press('.dg-r [role=tab]', 2).then(() => until('the moves', () => $('.mv-r'))),
      log: () => press('.dg-r [role=tab]', 1).then(() => until('the log', () => $$('.lgl').length === 3)),
      line: () => { window.tell('mg://log', { t_unix_ms: Date.now(), level: 'info', src: window.P.source, msg: window.P.message }); return rest(40); },
      asked: () => press('.ak-m .addb').then(() => until('the window for support', () => $('.sheet.aw'))),
      inside: () => press('.aw-in').then(() => until('the lines', () => $('.aw-ln')?.textContent)),
      later: () => press('.sheet.aw .aw-a .lsb'),
      help: async () => { window.list(wasSubs.map((u) => (u.debug ? { ...u, debug: { intake: true, unasked: true } } : u))); await rest(30); await press('.dg-l .help .lsb'); await until('the report', () => $('.sheet .part')); },
      contents: () => press('.sheet .lnk2').then(() => until('the lines', () => $('.mg-lines')?.textContent)),
      closed: async () => { await press('.sheet .back'); window.list(wasSubs); await rest(30); },
      // "What to do" names another VPN, two servers and the time since a subscription ended
      other: () => { window.now({ ...wasSt, state: 'error', error: 'no_server_answers', server: 'auto', server_id: '' }); diag({ neighbours: [{ kind: 'adapter', name: window.P.neighbour, up: true }] }); return rest(40); },
      silent: async () => { localStorage.setItem('server', 's4'); window.now({ ...wasSt, state: 'error', error: 'no_server_answers', server: 's4', server_id: '' }); diag({ servers: wasDiag.result.servers.filter((x) => x.id !== 'gone') }); await until('the advice', () => $('.wd .wd-go bdi')?.textContent); },
      tried: async () => { await press('.wd .wd-go'); await until('the attempt', () => window.calls.some(([m]) => m === 'connect')); window.now({ ...wasSt, state: 'error', error: 'no_server_answers', server: localStorage.getItem('server'), server_id: '' }); await rest(60); },
      over: () => { window.now({ ...wasSt, state: 'off' }); window.list(wasSubs.map((u) => ({ ...u, error: 'inactive', expire_unix: window.ENDED }))); return rest(40); },
      on: () => { localStorage.setItem('server', 'auto'); window.list(wasSubs); window.now(wasSt); diag({}); return rest(40); },
    },
    Settings: {
      settings: () => go('Settings', '.sx-nav'),
      ...Object.fromEntries([0, 1, 2, 3, 4, 5, 6, 7].map((i) => ['section ' + (i + 1), () => press('.sx-nav .sx-ni', i).then(() => rest(30))])),
      password: async () => { await press('.sx-nav .sx-ni', 6); await press('.sx-row.ad .lsb.ico'); },
      code: async () => { await press('.sx-nav .sx-ni', 1); const b = $$('.sx-pg .lsb').find((x) => x.closest('.sx-row')?.querySelector('rect')); if (!b) throw new Error('no row of the QR code'); b.click(); await until('the sheet', () => $('.sheet.ex-qr')); await rest(30); },
      shut: () => press('.ex-qr .back'),
      file: async () => { await press('.sx-nav .sx-ni', $$('.sx-nav .sx-ni').length - 1); await press('#mv-load'); await until('what the file has', () => $('.sheet.ex-mv')); },
      drop: () => esc(),
    },
    Bypass: {
      bypass: () => go('Bypass', '.bp-st'),
      sites: () => press('.servers [role=tablist] [role=tab]', 1).then(() => rest(30)),
      rules: () => go('RoutesBypass', '.bp-card'),
      opened: () => press('.bp-card [role=tablist] [role=tab]', 1).then(() => rest(30)),
      except: () => press('.bp-card [role=tablist] [role=tab]', 2).then(() => rest(30)),
    },
    Tray: { // another window: opened by itself
      panel: () => until('the servers', () => $$('.fy-r').length > 4).then(() => rest(40)),
      moving: () => { window.now({ ...wasSt, state: 'reconnecting', step: 'connect', server: window.P.server2, server_id: 's2', error: 'session_lost' }); return rest(30); },
      channel: () => { window.now({ ...wasSt, server: window.P.allow, server_id: 'w1', protocol: 'vless', purpose: 'whitelist' }); return rest(30); },
      noflag: () => { window.now({ ...wasSt, server: window.P.server3, server_id: 's3', protocol: 'awg' }); return rest(30); },
    },
  };
  // the motions are over, so that what is seen is what stays
  const still = () => document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime < 5000).forEach((a) => { try { a.finish(); } catch { /* endless */ } });
  // on or off as the person does it, and as the panel hears of it: all of it is to be over by the time the event is
  const flip = () => {
    if (location.search.includes('screen=Tray')) { localStorage.setItem('hide', window.isOn() ? '' : '1'); dispatchEvent(new StorageEvent('storage', { key: 'hide' })); }
    else (document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyH', key: 'Р', ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true }));
  };
  // the texts on the screen that have nothing of the person's: they stay as they are. Not the terms, which have a number, the link of this walk, the words under a QR code, the line under the Telegram proxies, which says another thing then, and what is chosen: the collections, the lists in use, the services of Bypass and their parts
  const plain = () => {
    const all = new Set(), at = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (at.nextNode()) {
      const { data, parentElement: e } = at.currentNode, x = data.trim();
      if (/\p{L}{2}/u.test(x) && !/\d|example/.test(window.latin(x)) && !e.closest('script, style, .ex-qp, .tg-foot, .grid:not(.apps) > .tile.on, .src:has(.sw[aria-checked=true]) .rn, .bp-list > .bp-s .nm > :is(b, .bp-mini), .bp-list .bp-pn') && e.checkVisibility({ visibilityProperty: true }) && !window.within(x).length) all.add(x);
    }
    return all;
  };
  // "Press "Show" at the top" is said only where it can be done: that very button is what lies under the pointer there. A window that dims the rest does not say it in any way.
  // Whatever lies under such a window says nothing, for nobody can read it there. "told": how many times it is said
  const under = (e) => { const r = e.getBoundingClientRect(); return document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2); };
  const honest = () => {
    if (!window.isOn()) return { wrong: [], told: 0 };
    const has = (x) => !!x?.includes(window.LONG[document.documentElement.lang]), button = $('.ex-hb button'), free = !!button && button.contains(under(button));
    const named = (e) => ['aria-describedby', 'aria-labelledby', 'aria-details'].some((a) => (e.getAttribute(a) ?? '').split(/\s+/).some((id) => id && has(document.getElementById(id)?.textContent)));
    const says = $$('body *').filter((e) => e.localName !== 'script' && ([...e.childNodes].some((n) => n.nodeType === 3 && has(n.data)) || [...e.attributes].some((a) => has(a.value)) || named(e)));
    const below = (e) => { const lid = under(e); return lid ? !e.contains(lid) && !lid.contains(e) && !!lid.closest('.scrim, .scrim + *') : !!$('.scrim'); };
    const said = says.filter((e) => e.checkVisibility({ visibilityProperty: true }) && !below(e)), at = (e) => `${e.localName}.${e.getAttribute('class') ?? ''}#${e.id}`;
    return { wrong: [...says.filter((e) => e.closest('.scrim + *')).map((e) => `a window over the screen says it: ${at(e)}`), ...(free ? [] : said.map((e) => `the button is out of reach for ${at(e)}`))], told: said.length };
  };
  let stops = [];
  // What is seen now. In the walk with the mode off it is put on here, and off again: whatever is open at that moment
  window.also = () => {
    still();
    const bar = () => $('.ex-hb')?.textContent ?? '', at = { seen: window.look(), bar: bar(), first: $$('.somenu [aria-disabled=true] small, .ex-qh b, .sx-row.ad small').map((x) => x.textContent), line: !$('.ex-hd') || getComputedStyle($('.ex-hd')).boxShadow !== 'none' };
    if (window.isOn()) Object.assign(at, { firsts: window.firsts(), honest: honest() });
    else {
      const told = window.shell.splice(0), words = plain();
      flip();
      Object.assign(at, { on: window.isOn(), onBar: bar(), firsts: window.firsts(), honest: honest() });
      at.left = window.look();
      const left = plain();
      at.gone = [...words].filter((x) => !left.has(x));
      flip();
      window.shell.unshift(...told);
      const back = window.look().map((x) => x.split(' ')[0]);
      at.lost = at.seen.filter((x) => !back.includes(x.split(' ')[0]));
    }
    stops.push(at);
  };
  window.t = {
    $, $$, subs, rest, until, press, type, esc, menu, field, flip, go, still, honest,
    at: (s, i = 0) => { const r = $$(s)[i].getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; },
    walk: async (screen, only) => {
      const all = {};
      for (const name of only ?? Object.keys(STEPS[screen])) { window.step = `${screen}, ${name}`; stops = []; await STEPS[screen][name](); window.also(); all[name] = stops; }
      return { all, flashes: window.flashes.splice(0), dotted: window.calls.filter(([, p]) => JSON.stringify(p ?? '').includes('••')).map(([m]) => m), told: window.shell.filter(([cmd]) => cmd === 'notify').map(([, a]) => a), said: window.said.filter((x) => /unhandled/.test(x)) };
    },
  };
};

const SCREENS = ['Main', 'Routes', 'Diag', 'Settings', 'Bypass'];
const script = (short) => `(${service})(${JSON.stringify(people(short))}, ${JSON.stringify(FIELDS)}, ${JSON.stringify(TERM)}, ${EXPIRES}, ${ENDED}, ${GB}); (${tools})();`;
// Every field for a text is either closed (SECRET of live-hide.ts) or here, with the reason. A new one has to be put in one of the two
const SECRET = readFileSync(new URL('../src/live-hide.ts', import.meta.url), 'utf8').match(/^const SECRET = '([^']+)';$/m)[1];
const OPEN = {
  '.so-ren .sx-in input': 'the name of a subscription: there is no renaming while the mode is on',
  '.hex input': 'the code of a colour',
  '#px-s, #px-h': 'a port of the local proxy: a number',
};
const NO_TEXT = ['checkbox', 'radio', 'range', 'color', 'file', 'button', 'submit', 'hidden'];
const start = `window.LONG = ${JSON.stringify(FIRST)}; window.LISTED = ${JSON.stringify([SECRET, ...Object.keys(OPEN)].join())}; window.NO_TEXT = ${JSON.stringify(NO_TEXT)}; if (location.search.includes('few')) { ${script(true)} } else { ${script(false)} }`;

// ---- the check itself
const wrong = [], is = (so, what) => { if (!so) wrong.push(what); };
const none = (found, what) => { if (found.length) wrong.push(`${what}: ${[...new Set(found)].slice(0, 5).join('; ')}`); };

// What a new module or screen could go around: the window's own way to the service, which remembers its texts, and a field that is filled by a hole
const src = new URL('../src/', import.meta.url), text = (path) => readFileSync(new URL(path, src), 'utf8');
const DIRECT = ['live-away.ts', 'live-hide.ts', 'live-setup.ts']; // the window's own events, which bring no texts; the way itself; the setup program, where there is no mode
// a personal link is opened by live-hide.ts, which looks at the mode; beside it, "Download" and the rows of "About" open the project's own pages
const PAGES = [`void invoke('open_url', { url: DOWNLOAD })`, `          void invoke('open_url', { url }).catch(() => {});`];
none(readdirSync(src).filter((f) => /\.tsx?$/.test(f) && f !== 'live-hide.ts').flatMap((f) => text(f).split(/\r?\n/).filter((x) => x.includes('open_url') && !(f === 'live-settings.ts' && PAGES.some((p) => x.includes(p)))).map((x) => f + x)), 'an address is opened past the mode');
none(readdirSync(src).filter((f) => /\.tsx?$/.test(f) && !DIRECT.includes(f) && /import(?! type)[^;]*\b(invoke|listen)\b[^;]*from '@tauri-apps\/api\/(core|event)'|import\('@tauri-apps\/api\/(core|event)'\)/.test(text(f))), 'the service is not to be asked but through live-hide.ts');
const FILLED = ['ren.t', 'chk', 'hexTxt', 'pp.s.v', 'pp.h.v', 'prVal']; // the person's own typing, a colour, the ports
none(LANGS.flatMap((l) => readdirSync(new URL(`screens/${l}/`, src)).filter((f) => f.endsWith('.html')).flatMap((f) => [...text(`screens/${l}/${f}`).matchAll(/<(?:input|textarea|select)[^>]*\svalue="\{\{([^}]*)\}\}"/g)].map((m) => m[1].trim()).filter((x) => !FILLED.includes(x)).map((x) => `${l}/${f} ${x}`))), 'a field with a value that nothing covers');

// every link to the page of the subscription says that it is closed, and which words tell why; "Where do I get a link?" leads elsewhere, and so does the help of the setup program
none(LANGS.flatMap((l) => readdirSync(new URL(`screens/${l}/`, src)).filter((f) => f.endsWith('.html') && f !== 'Setup.html').flatMap((f) => [...text(`screens/${l}/${f}`).replace(/<p class="onb-alt.*/g, '').matchAll(/<a [^>]*href="https:\/\/vpn\.example\.com"[^>]*>/g)].map((m) => m[0])
  .filter((x) => !x.includes('aria-disabled="{{hd.a}}"') || !x.includes('class="rb sub"') && !x.includes('aria-describedby="')).map((x) => `${l}/${f} ${x}`))), 'a link to the page of the subscription that is not closed');

// one name for the mode everywhere: the setting, what its switch says, the bar on every screen that has one, and no word of an older name
const NAMED = { en: 'Hide personal info', ru: 'Скрыть персональную информацию', zh: '隐藏个人信息', fa: 'پنهان کردن اطلاعات شخصی', tr: 'Kişisel bilgileri gizle' };
none(LANGS.flatMap((l) => {
  const row = text(`screens/${l}/Settings.html`).match(/<div class="sx-row ex-hd">.*?<b>([^<]*)<.*?aria-label="([^"]*)"/) ?? [];
  const bars = ['Main', 'Routes', 'RoutesBypass', 'Diag', 'Settings', 'Bypass'].filter((f) => !text(`screens/${l}/${f}.html`).includes(`<span>${SAID[l]}</span><i aria-hidden="true">·</i>`));
  return [...row[1] !== NAMED[l] || row[2] !== NAMED[l] ? [`${l}: the setting is ${row.slice(1)}`] : [], ...bars.map((f) => `${l}: the bar of ${f}`)];
}), 'the name of the mode');
none(LANGS.flatMap((l) => readdirSync(new URL(`screens/${l}/`, src)).map((f) => `screens/${l}/${f}`)).concat(readdirSync(src).filter((f) => /\.tsx?$/.test(f))).filter((f) => /[Лл]ичное|موارد شخصی/.test(text(f))), 'an older name of the mode');

const began = Date.now();
const CODES = { KeyH: 72, KeyK: 75, KeyP: 80, Tab: 9, Enter: 13, ArrowLeft: 37, End: 35, KeyA: 65, KeyC: 67, KeyV: 86, KeyX: 88, KeyZ: 90, Insert: 45, Delete: 46 }, HIDE = ['KeyH', 'Р', 10]; // 10: Ctrl and Shift; the letter is the one of a Russian layout
const Q = JSON.stringify;
const OVER = `list(subs.map((u) => ({ ...u, error: 'inactive', expire_unix: ENDED }))), now({ ...st, state: 'off', server: '', server_id: '' })`; // the subscription has ended
const ASK = `t.until('the request', () => t.$('.ak-m .addb')).then(() => t.press('.ak-m .addb')).then(() => t.until('its window', () => t.$('.sheet.aw')))`; // support asks for diagnostics
const HELP = `t.until('the results', () => t.$$('.dres .dr-b').length > 5).then(() => list(subs.map((u) => (u.debug ? { ...u, debug: { intake: true, unasked: true } } : u)))).then(() => t.until('the help', () => t.$('.dg-l .help .lsb'))).then(() => t.press('.dg-l .help .lsb')).then(() => t.until('its window', () => t.$('.sheet .lnk2')))`; // the person asks for help
const hint = `shell.filter(([cmd]) => cmd === 'tray_state').at(-1)?.[1].tooltip`; // of the tray icon
const main = '?screen=Main&lang=ru', settings = '?screen=Settings&lang=ru';
// Each part has a browser of its own, and that has three minutes
const part = async (name, work) => {
  const from = Date.now();
  await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate, send }) => {
    await send('Emulation.setFocusEmulationEnabled', { enabled: true });
    await open('');
    const load = async (query, on, more = '') => { await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('sub', 'u1'); ${on ? "sessionStorage.setItem('mg.hide', '1'); localStorage.setItem('hide', '1');" : ''} ${more}`); await open(query); };
    const key = async (code, name = code, modifiers = 0, more = {}) => { for (const type of [more.text ? 'keyDown' : 'rawKeyDown', 'keyUp']) await send('Input.dispatchKeyEvent', { type, code, key: name, modifiers, windowsVirtualKeyCode: CODES[code], ...more }); };
    const click = async (x, y) => { for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 }); };
    const write = (t) => send('Input.insertText', { text: t });
    const isOn = () => evaluate(`!!t.$('.ex-hb') && isOn()`), asked = (method) => evaluate(`calls.filter(([m]) => m === ${Q(method)}).map(([, p]) => p)`);
    const act = (what) => evaluate(`Promise.resolve(${what}).then(() => {})`); // the elements stay there
    const until = async (what, expression) => { for (let i = 0; i < 100; i++) { if (await evaluate(expression)) return true; await new Promise((f) => setTimeout(f, 30)); } wrong.push(`never came: ${what}`); return false; };
    await work({ open, evaluate, send, load, key, click, write, isOn, asked, act, until });
  }, start).catch((e) => wrong.push(`${name}: ${e?.message ?? e}`)); // with what was found before it
  console.log(`${name}: ${Math.round((Date.now() - from) / 1000)} s`);
};

await part('the screens', async ({ evaluate, load }) => {
  // ---- every field there is in the markup of the design and of the live part, drawn or not
  const made = [...LANGS.flatMap((l) => readdirSync(new URL(`screens/${l}/`, src)).filter((f) => f.endsWith('.html')).map((f) => `screens/${l}/${f}`)), ...readdirSync(src).filter((f) => /\.tsx?$/.test(f))];
  let fieldsN = 0;
  for (const f of made) {
    const page = text(f), tags = page.match(/<(input|textarea)\s|\scontenteditable/gi)?.length ?? 0;
    if (tags) {
      const { found, n } = await evaluate(`(() => { const d = new DOMParser().parseFromString(${JSON.stringify(page)}, 'text/html'); return { found: unlisted(d), n: d.querySelectorAll('input, textarea, [contenteditable]').length }; })()`);
      none(found, f);
      is(n === tags, `${f}: ${tags} fields, ${n} of them looked at`);
      fieldsN += n;
    }
    none([...page.matchAll(/createElement(?:NS)?\([^)]*['"](?:input|textarea)['"].*/g)].map((m) => m[0]).filter((x) => !NO_TEXT.some((t) => x.includes(`type: '${t}'`))), `${f}: a field nobody named`);
  }
  is(fieldsN > 80, `only ${fieldsN} fields were found in the markup`);

  // ---- every screen, in five languages: off (and put on for a moment at each stop), on, and on with texts that only the screens can cover
  for (const lang of LANGS) {
    const seen = new Set();
    let how = 0; // how many times it was said what opens the rest
    for (const [mode, on, few] of [['off', false, ''], ['on', true, ''], ['on, few', true, '&few']]) for (const screen of [...SCREENS, 'Tray']) {
      const at = `${lang}, ${mode}`;
      await load(`?screen=${screen}&lang=${lang}${few}`, on);
      const { all, flashes, dotted, told, said } = await evaluate(`t.walk('${screen}')`);
      for (const [name, stops] of Object.entries(all)) for (const s of stops) {
        is(s.line, `${at}: ${screen}, ${name}: no line above "Hide personal info"`);
        none(s.firsts, `${at}: ${screen}, ${name}: the first server of a country has a number`);
        none(s.honest.wrong, `${at}: ${screen}, ${name}: “Show” cannot be pressed`);
        how += s.honest.told;
        if (on) {
          none(s.seen.filter((x) => name !== 'password' || x !== EYE), `${at}: ${screen}, ${name} shows`);
          is(screen === 'Tray' || s.bar.startsWith(SAID[lang]), `${at}: ${screen}, ${name} has no bar`);
          if (['menu', 'code', 'section 7', 'password'].includes(name)) is(s.first.join() === (name === 'menu' ? FIRST[lang] : name === 'password' ? '' : SAID[lang]), `${at}: ${screen}, ${name} says ${s.first}`);
          continue;
        }
        for (const x of s.seen) seen.add(x.replace(/ (in|to|not) .*/, ''));
        is(s.on, `${at}: ${screen}, ${name}: the key did nothing`);
        is(screen === 'Tray' || !s.bar && s.onBar.startsWith(SAID[lang]), `${at}: ${screen}, ${name}: the bar is ${s.bar || s.onBar || 'not there'}`);
        none(s.left, `${at}: ${screen}, ${name} still shows once it is put on`);
        none(s.gone, `${at}: ${screen}, ${name} hides what is no secret`);
        if (name !== 'password') none(s.lost, `${at}: ${screen}, ${name} does not show again`); // that one waits for its own button
      }
      none(flashes.filter((x) => x !== 'Settings, password: ' + EYE), `${at}: shown for a moment`);
      none(dotted, `${at}: ${screen}: dots went to the service in`);
      none(said, `${at}: ${screen}: an error`);
      if (screen === 'Main' && on) is(told.every((x) => !/[02-9۰۲-۹]/.test(x.title + x.body)), `${at}: Windows was told a term: ${JSON.stringify(told)}`);
    }
    is(how > 100, `${lang}: what opens the rest is said ${how} times`);
    none([...FIELDS, 'unknown', 'picture'].filter((f) => !seen.has(f)), `${lang}: with the mode off nobody sees`);
    none(terms(lang).filter((t) => !seen.has(`“${t}”`)), `${lang}: with the mode off nobody sees`);
  }

});

await part('the key and the header', async ({ open, evaluate, send, load, key, isOn, act, until }) => {
  // ---- one thing at a time, in Russian

  // the key, by its place on the keyboard
  await load(main, false);
  await key(...HIDE);
  is(await isOn(), 'Ctrl+Shift+H in a Russian layout does not put it on');
  await key(...HIDE);
  is(!await isOn(), 'the same key does not put it off');
  for (const [what, ...k] of [['held down', ...HIDE, { autoRepeat: true }], ['with Alt', 'KeyH', 'Р', 11], ['without Shift', 'KeyH', 'р', 2], ['another key with that letter', 'KeyP', 'H', 10]]) { await key(...k); is(!await isOn(), `the key works also ${what}`); }
  // the search has a key of its own on this screen (check-keys.mjs has the layouts)
  const searching = () => evaluate(`document.activeElement === document.querySelector('.servers input[type=search]')`);
  await until('the search', `!!document.querySelector('.servers input[type=search]')`);
  is(!await searching(), 'the cursor is in the search before the key');
  await key('KeyK', 'л', 2);
  is(await searching(), 'Ctrl+K in a Russian layout does not take the cursor to the search');
  // the row that waits for a hotkey does not take them and says why; the mode stays as it was
  for (const on of [false, true]) {
    await load(settings, on);
    await act(`t.press('.ex-hk button')`);
    await key(...HIDE);
    await act('t.rest(60)');
    is(await isOn() === on && !await evaluate(`shell.some(([cmd, a]) => cmd === 'set_hotkey' && a.keys)`) && await evaluate(`t.$('.ex-hk .ex-wn')?.textContent`) === 'Это сочетание скрывает персональную информацию',
      `the row that waits for a hotkey, the mode ${on ? 'on' : 'off'}: it is ${await isOn()} then, Windows is asked for ${await evaluate(`JSON.stringify(shell.filter(([cmd]) => cmd === 'set_hotkey').map(([, a]) => a.keys))`)}, the row says ${await evaluate(`t.$('.ex-hk .ex-wn')?.textContent`)}`);
  }
  await load(settings, false);
  // the row and the bar
  await act(`t.press('.sx-nav .sx-ni', 3).then(() => t.press('.ex-hd .sw'))`);
  is(await isOn() && await evaluate(`t.$('.ex-hd .sw').getAttribute('aria-checked') === 'true'`), 'the switch in Settings does not put it on');

  // it outlives a reload of the page and a change of the language, not a restart; the panel's copy goes with it
  const reload = async (go) => { const old = await evaluate('performance.timeOrigin'); await go(); await until('the page once more', `performance.timeOrigin !== ${old} && !!document.querySelector('.rail')`); };
  await reload(() => send('Page.reload'));
  is(await isOn(), 'a reload of the page puts it off');
  await act(`t.press('.sx-nav .sx-ni', 3).then(() => t.press('.sx-sel > button'))`);
  await reload(() => evaluate(`void setTimeout(() => document.querySelector('.sx-pop [role=option]').click())`));
  is(await isOn(), 'a change of the language puts it off');
  // a file of settings neither has it nor changes it
  await act(`t.press('.sx-nav .sx-ni', 7).then(() => t.press('.ex-mb .lsb', 0))`);
  if (await until('the file to save', `shell.some(([cmd]) => cmd === 'save_settings_file')`)) is(await evaluate(`shell.filter(([cmd]) => cmd === 'save_settings_file').every(([, a]) => !/hide/i.test(a.text) && a.text.includes('zqsite'))`), 'the file of settings is not as it was');
  await act(`t.press('#mv-load').then(() => t.until('the file', () => t.$('.sheet.ex-mv'))).then(() => t.press('.ex-mv .cf-a .addb'))`);
  await until('the settings of the file', `calls.some(([m]) => m === 'settings.set')`);
  is(await isOn(), 'a file of settings puts it off');
  await evaluate('sessionStorage.clear()');
  await open(settings);
  is(!await isOn() && await evaluate(`!localStorage.getItem('hide')`), 'it is still on after a restart');

  // the panel, which is another window, the hint of the tray icon and what is open in the main one: at once
  await load(main, false);
  await act(`t.until('the servers', () => t.$$('.list .r').length > 5)`);
  await evaluate(`(async () => { const f = window.f = document.createElement('iframe'); f.src = '?screen=Tray&lang=ru'; document.body.append(f); await new Promise((r) => { f.onload = r; }); f.contentWindow.location.reload(); await t.until('the panel', () => f.contentWindow.look && f.contentDocument.querySelectorAll('.fy-r').length > 4); })()`); // the stand-in is there from the second page on
  await until('the server in the hint of the tray icon', `within(${hint} ?? '').length > 0`);
  is(await evaluate(`f.contentWindow.look().length > 0`), 'the panel shows nothing');
  const follows = (shows) => evaluate(`(async () => { for (let i = 0; i < 6; i++) { if (f.contentWindow.look().length > 0 === ${shows}) return true; await new Promise((r) => requestAnimationFrame(r)); } return false; })()`); // another window hears of it some frames later
  await evaluate('shell.length = 0');
  await key(...HIDE);
  is(await follows(false), 'the panel still shows it');
  if (await until('another hint of the tray icon', `!!${hint}`)) is(await evaluate(`within(${hint}).length === 0`), 'the hint of the tray icon still shows it');
  await key(...HIDE);
  await until('the hint of the tray icon as it was', `within(${hint} ?? '').length > 0`);
  is(await follows(true), 'the panel does not show it again');

  // ---- the windows that dim the rest: as they are drawn, in five languages, and each opened by itself, all that there are in the markup
  const pages = LANGS.flatMap((l) => readdirSync(new URL(`screens/${l}/`, src)).filter((f) => f.endsWith('.html')).map((f) => [l, `screens/${l}/${f}`]));
  const drawn = new Set(readdirSync(src).filter((f) => /\.tsx?$/.test(f)).flatMap((f) => [...text(f).matchAll(/class="scrim"[^>]*><\/div>\s*<div class="sheet (\w+)/g)].map((m) => `.sheet.${m[1]}`)));
  is([...drawn].join() === '.sheet.aw' && !readdirSync(src).some((f) => /\.tsx?$/.test(f) && /className\s*[=:]\s*['"`][^'"`]*\bscrim\b/.test(text(f))), `the windows of the live part are ${[...drawn]}`);
  for (const [l, f] of pages) {
    const found = await evaluate(`(() => { const d = new DOMParser().parseFromString(${Q(text(f))}, 'text/html'), all = [...d.querySelectorAll('.scrim')].map((e) => e.nextElementSibling);
      return all.map((e) => { const by = ['aria-labelledby', 'aria-describedby'].map((a) => d.getElementById(e.getAttribute(a))?.textContent ?? ''); return { name: e.getAttribute('aria-label') ?? by[0], long: (e.outerHTML + by).includes(LONG.${l}) }; }); })()`);
    none(found.filter((x) => !x.name || x.long).map((x) => x.name), `${f}: a window with no name, or one that sends the person to “Show”`);
    if (l === 'ru') for (const x of found) drawn.add(x.name);
  }
  const about = `t.until('the settings', () => t.$('.sx-nav')).then(() => t.press('.sx-nav .sx-ni', 7)).then(() => t.until('the row', () => t.$('#mv-load')))`, load1 = `t.press('#mv-load')`, home1 = `t.until('Home', () => t.$('.subsel'))`;
  const apply = `${load1}.then(() => t.until('the file', () => t.$('.sheet.ex-mv'))).then(() => t.press('.ex-mv .cf-a .addb'))`;
  const windows = new Map();
  for (const [what, query, reach, before = ''] of [
    ['a subscription is removed', main, `${home1}.then(() => t.menu(0)).then(() => t.press('.somenu .danger'))`],
    ['a pause', main, `${home1}.then(() => t.press('.pz-b')).then(() => t.press('.pz-op'))`, `localStorage.setItem('check.pause', '1');`],
    ['a subscription is added', main, `t.type(t.field, 'https://new.example.com/s/one').then(() => t.press('.onb-go')).then(() => t.until('what was found', () => t.$$('.sheet .addb').length))`, `sessionStorage.setItem('mg.add', '1');`],
    ['a subscription is refused', main, `t.type(t.field, 'https://bad.example.com/s/two').then(() => t.press('.onb-go')).then(() => t.until('why not', () => t.$('.sheet .cf-ic')))`, `sessionStorage.setItem('mg.add', '1');`],
    ['the QR code', main, `${home1}.then(() => t.menu(0)).then(() => t.press('.somenu [role=menuitem]', 3))`],
    ['the QR code in Settings', settings, `t.press('.sx-nav .sx-ni', 1).then(() => t.until('the row', () => t.$('.sx-pg .sx-row rect'))).then((e) => e.closest('.sx-row').querySelector('.lsb').click())`],
    ['"Active now"', '?screen=Routes&lang=ru', `t.until('the sets', () => t.$('.lcard .tile')).then(() => t.press('.ex-lb')).then(() => t.until('the programs', () => t.$$('.ex-ap').length === 2))`],
    ['about Bypass', main, `${home1}.then(() => t.go('Bypass', '.bp-det')).then(() => t.press('.bp-det'))`],
    ['support asks', '?screen=Diag&lang=ru', `${ASK}.then(() => t.press('.aw-in')).then(() => t.until('the lines', () => t.$('.aw-ln')?.textContent))`],
    ['the person asks for help', '?screen=Diag&lang=ru', `${HELP}.then(() => t.press('.sheet .lnk2')).then(() => t.until('the lines', () => t.$('.mg-lines')?.textContent))`],
    ['the internet is closed without the VPN', settings, `t.until('the settings', () => t.$('.sx-nav')).then(() => t.$$('.sx-pg button').find((e) => e.textContent === 'Всегда').click())`],
    ['a file: what changes', settings, `${about}.then(() => ${load1})`],
    ['a file: not one of ours', settings, `(window.file = 'x', ${about}.then(() => ${load1}))`],
    ['a file: a newer one', settings, `(window.file = '{"mistgate":"settings","version":99}', ${about}.then(() => ${load1}))`],
    ['a file: nothing to change', settings, `(window.file = '{"mistgate":"settings","version":1,"dns":"auto"}', ${about}.then(() => ${load1}))`],
    ['a file: refused', settings, `(Object.assign(refuse, { 'settings.set': 'x', 'routes.set': 'x' }), ${about}.then(() => ${apply}))`],
    ['a file: a part is refused', settings, `(Object.assign(refuse, { 'routes.set': 'x' }), ${about}.then(() => ${apply}))`],
  ]) {
    await load(query, true, before);
    await act(reach);
    await act(`t.until(${Q('the window: ' + what)}, () => t.$('.scrim + .sheet')).then(() => t.rest(100)).then(() => t.still())`);
    const x = await evaluate(`(() => { const e = t.$('.scrim + .sheet'), b = t.$('.ex-hb button').getBoundingClientRect(), top = document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2);
      return { names: [e.getAttribute('aria-label') ?? document.getElementById(e.getAttribute('aria-labelledby'))?.textContent, ...[...e.classList].map((c) => '.sheet.' + c)], short: e.textContent.includes(${Q(SAID.ru)}), out: !!top?.closest('.scrim, .scrim + *'), wrong: t.honest().wrong, look: look() }; })()`);
    is(x.out, `${what}: “Show” is not under the window: the words there may be the long ones`);
    none([...x.wrong, ...x.look], `the window: ${what}`);
    for (const name of x.names) drawn.delete(name);
    windows.set(what, x);
  }
  none([...drawn], 'windows that are not opened here');
  none([...windows].filter(([what, x]) => x.short !== /QR|support|help/.test(what)).map(([what]) => what), 'windows that say that something is hidden where nothing is closed, or do not say it');

  // ---- the header in the smallest window (it has one size), in five languages and in every state there is, beside each of 50 countries, as a
  // first server and as a second one. "VPN / Bypass" and the buttons of the window stand where they do with the mode off and the VPN off, the
  // power button is in its pill, the bar is whole, nothing lies on anything. Where there is no room for all, "Connected" goes, then the
  // country is cut; its number never, nor a word of any other state
  const LANDS = 'DO ZA BA US GB KR AE DE NL FI SE FR PL TR KZ LV LT EE CZ AT CH ES IT HK SG JP IN CA RO BG MD GE AM RS HU NO DK BE PT IE IL CY GR UA BY RU MK NZ AR BR'.split(' '); // the long names first
  const SOON = Math.floor(Date.now() / 1000) + 599, portal = (state) => ({ state, held: true, found_unix: 1, until_unix: SOON }), pause = (until_unix) => ({ state: 'paused', pause: { state: 'on', until_unix, open: true } });
  const STATES = { connecting: { state: 'connecting' }, reconnecting: { state: 'reconnecting', error: 'session_lost' }, 'a server failed': { state: 'error', error: 'no_server_answers' }, 'no internet': { state: 'error', error: 'offline' }, blocked: { state: 'blocked', error: 'no_server_answers' },
    'signed in': { state: 'reconnecting', portal: portal('passed') }, off: { state: 'off' }, 'another VPN': { state: 'off', other_vpn: { engine: 'hiddify', state: 'default_route' } },
    'strip: open': { state: 'error', portal: portal('open') }, 'strip: open, and it does not close': { state: 'error', error: 'cannot_close', portal: portal('open') }, 'strip: not closed': { state: 'error', cannot_close: true }, 'strip: perhaps not closed': { state: 'error', cannot_close: true, perhaps_closed: true },
    'strip: a pause': pause(SOON), 'strip: a pause until tomorrow': pause(SOON + 86400) };
  const HEADER = `const wrong = [], lang = document.documentElement.lang, $ = (s) => t.$('.tb ' + s), rtl = getComputedStyle($('.cap')).direction === 'rtl', near = (a, b, by = .6) => Math.abs(a - b) < by, off1 = { ...st, state: 'off', server: '', server_id: '', other_vpn: undefined, switched: undefined };
    const flat = (b) => (rtl ? { left: innerWidth - b.right, right: innerWidth - b.left, top: b.top, bottom: b.bottom, width: b.width } : b), r = (e) => flat(e.getBoundingClientRect()); // from right to left all of it is mirrored
    const ink = (e) => { const out = [], x = document.createRange(), at = document.createTreeWalker(e, NodeFilter.SHOW_TEXT); while (at.nextNode()) if (at.currentNode.data.trim()) { x.selectNodeContents(at.currentNode); out.push(...[...x.getClientRects()].map(flat)); } return out; };
    // the text is all seen: no line of it is cut off, by the box it is in or by its own
    const seen = (e, box) => { const b = r(box); return ink(e).length > 0 && ink(e).every((x) => x.left >= b.left - .5 && x.right <= b.right + .5 && x.top >= b.top - 2 && x.bottom <= b.bottom + 2) && e.scrollWidth <= e.clientWidth + 1; };
    const ends = () => { const m = $('.bp-mode'), cap = r($('.cap')); return [m ? r(m).left : 0, m ? r(m).right : 0, cap.left, cap.right]; };
    const inPlace = (at) => {
      ends().forEach((x, i) => { if (!near(x, was[i])) wrong.push(at + ': ' + ['VPN / Bypass begins', 'VPN / Bypass ends', 'the buttons of the window begin', 'they end'][i] + ' at ' + x + ', not ' + was[i]); });
      const all = [...t.$('.tb').children].filter((e) => r(e).width).map((e) => [e.className, r(e)]).sort((a, b) => a[1].left - b[1].left), hb = $('.ex-hb'), p = $('.tbs-p');
      all.forEach(([name, b], i) => { if (i && b.left < all[i - 1][1].right - .5) wrong.push(at + ': ' + name + ' lies on ' + all[i - 1][0]); });
      if (![...hb.children].every((x) => (x.matches('.gl') ? r(x).width === 15 : seen(x, hb)))) wrong.push(at + ': the bar is cut');
      if (p?.checkVisibility() && !(near(r(p).width, 32) && r(p).left >= r($('.tbs-s')).right - .5 && r(p).right <= r($('.tbs')).right + .5)) wrong.push(at + ': the power button is not in its pill');
    };`;
  for (const lang of LANGS) {
    for (const screen of ['Routes', 'Diag', 'Settings', 'Main', 'RoutesBypass']) {
      await load(`?screen=${screen === 'RoutesBypass' ? 'Main' : screen}&lang=${lang}`, false);
      await act(screen === 'RoutesBypass' ? `t.until('Home', () => t.$('.subsel')).then(() => t.go('Bypass', '.bp-st')).then(() => t.go('RoutesBypass', '.bp-card'))` : `t.until('the header', () => t.$('.tb .cap'))`);
      none(await evaluate(`(async () => {
        ${HEADER}
        now(off1);
        await t.rest(60).then(() => document.fonts.ready).then(() => t.rest(60));
        const was = ends(), home = $('.tbs-s')?.title;
        if (!!was[1] === ${['Diag', 'Settings'].includes(screen)} || !near(was[3], innerWidth)) wrong.push('the header is another: ' + was);
        const on = async () => { t.flip(); await t.until('the bar', () => $('.ex-hb')); };
        ${screen === 'Main' ? 'await on();' : screen === 'RoutesBypass' ? `
        await on();
        const cat = { active: true, set: { seq: 3, date_unix: 1 }, network: { kind: 'wifi', known: true, changed_unix: 0 }, allowlist: false, check: { running: false, first: false, done: 9, total: 9, last_unix: 1 }, sites: [],
          services: [...Array(48)].map((_, i) => ({ id: 's' + i, on: true, parts: [{ id: 'service', outcome: 'bypass', strategy: 4 }] })), catalog: { categories: ['popular'], services: [...Array(48)].map((_, i) => ({ id: 's' + i, name: 'S' + i, icon: 'media-video', categories: ['popular'], ways: true })) } };
        window.rules = { ...rulesNow().rules, bypass: { collections: cat.services.map((x) => 'service:' + x.id), sites: [] } };
        const up = { ...off1, state: 'connected', route: 'bypass' };
        for (const [at, x, b] of [['off', off1], ['starting', { ...up, state: 'connecting' }], ['on', up], ['checking', up, { check: { running: true, first: true, done: 0, total: 9, last_unix: 1 } }], ['only what is allowed', up, { allowlist: true }]]) {
          window.bp = { ...cat, ...b };
          now(x);
          tell('mg://routes', { ...rulesNow(), rules: window.rules });
          await t.rest(60);
          inPlace(at);
          const s = $('.tbs-s'), word = $('.tbs-s > span'), count = $('.tbs-m'), n = !count.classList.contains('hide');
          if (!seen(word, s) || n && !seen(count, s) && r(count).top < r(s).bottom) wrong.push(at + ': "' + s.textContent + '" is cut');
          if (n !== (at === 'on') || latin(s.title) !== (n ? word.textContent + ' · ' + latin(count.textContent) + '\\n' : '') + home) wrong.push(at + ': it says ' + s.textContent + ', and the hint is ' + s.title);
        }` : `
        // what the pill is like with the mode off, by its text
        const names = new Intl.DisplayNames([lang], { type: 'region', fallback: 'none' }), num = (n) => (n > 1 ? ' ' + n.toLocaleString(lang) : ''), every = [], lands = ${Q(LANDS.slice(0, screen === 'Routes' ? 50 : 8))}, stands = {};
        for (let i = 0; i < 676; i++) { const cc = String.fromCharCode(65 + Math.floor(i / 26), 65 + i % 26); if (names.of(cc)) every.push(cc); }
        const far = every.sort((a, b) => names.of(b).length - names.of(a).length).slice(0, 4), all = [...lands, ...far].flatMap((cc) => [1, 2].map((n) => [cc, n, names.of(cc) + num(n)]));
        list([{ ...subs[0], servers: all.map(([cc, n, name]) => ({ id: cc + n, name, protocol: 'vless', node: cc + n, node_label: name, country: cc })) }]);
        const show = async ([cc, n, server]) => { now({ ...off1, state: 'connected', server, server_id: cc + n }); for (let i = 0; i < 50 && $('.tbs-m')?.textContent !== server; i++) await t.rest(0); };
        const shape = () => { const b = r($('.tbs')); return [b.width, r($('.tbs-d')).left - b.left, ...[$('.tbs-s > span'), $('.tbs-m')].flatMap((e) => { const x = ink(e); return [Math.min(...x.map((y) => y.left)) - b.left, Math.max(...x.map((y) => y.right)) - b.left, x[0].top - b.top, x[0].bottom - b.top]; }), r($('.tbs-p')).left - b.left]; };
        await show(all[0]);
        await t.rest(60).then(() => document.fonts.ready).then(() => t.rest(60));
        for (const x of all) { await show(x); stands[x[2]] = shape(); }
        await on();
        const word = $('.tbs-s > span').textContent, powers = new Set(), cut = [], gone = [];
        for (const x of all) {
          await show(x);
          const [cc, n, at] = x, pill = $('.tbs'), s = $('.tbs-s'), [name, no] = $('.tbs-m').children;
          if (s.textContent !== word + at || s.title !== word + ' · ' + at + '\\n' + home) wrong.push(at + ': it says ' + s.textContent + ', and the hint is ' + s.title);
          inPlace(at);
          const begins = r(pill).left;
          pill.style.flex = 'none'; // is there room for all of it? As if the pill could not shrink
          const fits = near(r(pill).left, begins, .1) && ends().every((y, i) => near(y, was[i], .1)) && r($('.ex-hb')).right <= r($('.cap')).left + .1;
          pill.style.flex = '';
          const there = r($('.tbs-s > span')).top < r(s).bottom - 1, short = name.scrollWidth > name.clientWidth + 1;
          if (there !== fits) wrong.push(at + ': there is ' + (fits ? '' : 'no ') + 'room, and "' + word + '" is ' + (there ? '' : 'not ') + 'there');
          if (fits && shape().some((y, i) => !near(y, stands[at][i], 1.01))) wrong.push(at + ': there is room, and the pill is another: ' + shape() + ', not ' + stands[at]);
          if (n > 1 && !(no.textContent === num(2) && seen(no, s))) wrong.push(at + ': its number is not seen');
          else if (n > 1) { // it stands by itself: the space is between it and the name, in any direction of the text
            const d = document.createRange(), x = document.createTreeWalker(no, NodeFilter.SHOW_TEXT).nextNode();
            d.setStart(x, 1);
            d.setEnd(x, x.length);
            const gap = flat(d.getBoundingClientRect()).left - r(name).right;
            if (gap < 2 || gap > 5) wrong.push(at + ': between the name and its number there are ' + gap + ' px');
          }
          if (short ? fits || r(name).width < 60 || getComputedStyle(name).textOverflow !== 'ellipsis' : !seen(name, s)) wrong.push(at + ': the country is cut at ' + r(name).width);
          if (!fits) powers.add(Math.round(r($('.tbs-p')).left));
          if (lands.includes(cc)) { if (short) cut.push(at); if (!there) gone.push(at); }
        }
        if (powers.size > 1) wrong.push('without "' + word + '" the power button is at ' + [...powers]);
        if (${screen !== 'Routes'} && gone.length + cut.length) wrong.push('of the 50 cut: ' + cut + '; without "' + word + '": ' + gone);`}
        for (const [at, x] of ${screen === 'RoutesBypass' ? '[]' : `Object.entries(${Q(STATES)})`}) {
          now({ ...off1, server: 'x', server_id: 'AE2', ...x });
          await t.rest(30);
          inPlace(at);
          const nb = $('.nb'), bn = $('.bn'), pill = $('.tbs');
          if (${screen !== 'Main'} && (!!nb !== at.startsWith('strip') || pill.checkVisibility() === !!nb)) wrong.push(at + ': it is not in the header');
          for (const [e, box] of nb ? [...nb.querySelectorAll('.nb-m > span:not(.gl), .nb-x')].map((e) => [e, nb]) : pill ? [[$('.tbs-s > span'), $('.tbs-s')]] : bn ? [[$('.bn-m b'), bn]] : []) if (!seen(e, box)) wrong.push(at + ': "' + e.textContent + '" is cut');
          const more = bn && !nb && $('.bn-s:not(.hide)');
          if (more) { // what is said after the title is there from 90 px on, and is not there at all with less
            const there = r(more).top < r($('.bn-m')).bottom, room = there ? r(more).width : r($('.bn-m')).right - 12 - r($('.bn-m b')).right - 8;
            if (there !== room >= 90) wrong.push(at + ': "' + more.textContent + '" is ' + (there ? '' : 'not ') + 'there with ' + room + ' px for it');
          }
          if (!nb && pill && (!$('.tbs-m').classList.contains('hide') || $('.tbs-s').title !== home)) wrong.push(at + ': it says ' + $('.tbs-s').textContent + ', ' + $('.tbs-s').title);
        }
        return wrong;
      })()`), `${lang}, ${screen}: the header`);
    }
  }

  for (const lang of LANGS) {
    // every hint can be read to its end: each line of it is inside of its menu, its place or its row, and is what is seen where it stands
    const whole = async (what, s, words = FIRST) => {
      is(await evaluate(`(async () => {
      for (let i = 0; i < 25; i++) { // a menu and a sheet open with a movement
        await t.rest(100);
        const e = t.$('${s}'), r = document.createRange();
        if (!e) continue;
        e.scrollIntoView({ block: 'nearest' });
        e.style.pointerEvents = 'auto'; // a label of the side menu lets the pointer through
        r.selectNodeContents(e);
        const at = e.closest('.somenu, .ex-qh, .sx-row, .rbl, .tg-foot, .sb-top, .mg-tg-help, .plan, .blk-b, .wd, .sheet').getBoundingClientRect();
        if (e.textContent === ${Q(words[lang])} && [...r.getClientRects()].every((b) => b.left >= at.left && b.right <= at.right && [b.left + 1, b.right - 1].every((x) => e.contains(document.elementFromPoint(x, b.top + b.height / 2))))) return true;
      }
      return false;
    })()`), `${lang}: the hint is not seen whole ${what}`);
      none(await evaluate('t.honest().wrong'), `${lang}: ${what}: “Show” cannot be pressed`);
    };
    await load(`?screen=Settings&lang=${lang}`, true, `sessionStorage.setItem('mg.sec', 'sub');`);
    await act(`t.until('the subscription', () => t.$('.sb-act a'))`);
    await whole('by the page of the subscription', '.sb-top small');
    await evaluate(`t.$('.rb.sub').focus()`);
    await key('Tab', 'Tab', 8);
    await key('Tab'); // as the keyboard comes there: the label is out
    await whole('by the page of the subscription in the side menu', '.rb.sub small');
    await load(`?screen=Main&lang=${lang}`, true);
    await act(`t.until('Home', () => t.$('.subsel')).then(() => t.press('.servers .seg [role=tab]', 1)).then(() => t.until('the proxies', () => t.$('.tgo')))`);
    await whole('under the proxies of Telegram', '#tg-hf');
    is(await evaluate(`t.$$('.tg-foot').filter((x) => x.checkVisibility()).length`) === 1, `${lang}: it is said that Telegram opens, and it does not`);
    await evaluate(`list(subs.map((u) => ({ ...u, telegram: [], debug: undefined })))`);
    await whole('by the page of the subscription, with no proxies', '.mg-tg-help small');
    await load(`?screen=Main&lang=${lang}`, true);
    await act(`t.until('Home', () => t.$('.subsel')).then(() => t.menu(0))`);
    await whole('in the menu', '.somenu small');
    await act(`t.esc()`);
    await whole('under the cards of the plan', '#pl-hf');
    // why the subscription's page does not open is said once: at "Renew subscription" where it is, else under the cards. Each that is closed names the words that are there
    const once = async (what, id, links) => {
      await act('t.rest(60)');
      const x = await evaluate(`(() => {
        const here = (e) => e.checkVisibility({ visibilityProperty: true }) && !e.closest('.rail');
        return { hints: [...document.querySelectorAll('small, p')].filter((e) => e.textContent === ${Q(FIRST[lang])} && here(e)).map((e) => e.id), by: [...document.querySelectorAll('.plan .pl, a.cta')].filter(here).map((e) => e.getAttribute('aria-disabled') + ' ' + e.getAttribute('aria-describedby')) };
      })()`);
      is(Q(x) === Q({ hints: [id], by: Array(links).fill('true ' + id) }), `${lang}: ${what}: ${Q(x)}`);
    };
    const ENDED1 = `list(subs.map((u) => ({ ...u, error: 'inactive', expire_unix: ENDED })))`;
    await once('Home', 'pl-hf', 3);
    await act(OVER);
    await once('the subscription has ended', 'rn-hf', 4);
    await whole('under "Renew subscription"', '#rn-hf');
    await act(`${ENDED1}, now({ ...st, state: 'blocked', reason: 'error', error: 'auth_rejected', server: '', server_id: '' })`);
    await act(`t.until('"Unblock"', () => t.$('.cta-row a.cta'))`);
    await once('it has ended, and the internet is closed', 'rn-hf', 4);
    // the network is open for a sign-in: this is what Home is about then, and there is no "Renew subscription"
    await act(`now({ ...st, state: 'sign_in', error: '', portal: { state: 'open', found_unix: 7, until_unix: 9999999999 } })`);
    await act(`t.until('the open network', () => !t.$('.blk-b a.cta'))`);
    await once('it has ended, and the network is open for a sign-in', 'pl-hf', 3);
    await whole('under the cards of the plan of a subscription that has ended', '#pl-hf');
    await load(`?screen=Diag&lang=${lang}`, true);
    await act(`t.until('the results', () => t.$$('.dres .dr-b').length > 5).then(() => (${OVER}))`);
    await whole('under the button of Diagnostics', '#wd-hf');
    // what goes out to support, opened: dots, and that they are dots. In both windows; with the mode off, and with the lines shut, nothing is said
    for (const [what, reach, flips, lines, id] of [
      ['the window that support asks for', ASK, `t.press('.aw-in')`, '.aw-ln', 'aw-hf'],
      ['the window for help', HELP, `t.press('.sheet .lnk2')`, '.mg-lines', 'ln-hf'],
    ]) {
      const says = (when, want) => evaluate(`t.rest(60).then(() => [t.$$('.sheet small').map((e) => e.textContent).filter((x) => x === ${Q(SAID[lang])}).length, t.$(${Q(lines)})?.getAttribute('aria-describedby') ?? '', t.$(${Q(lines)})?.textContent.includes(${Q(DOTS)}) ?? null])`)
        .then((x) => is(Q(x) === Q(want), `${lang}: ${what}, ${when}: ${Q(x)}, not ${Q(want)}`));
      // the window stays inside the app with a journal of any length, and nothing in it goes over another
      const fits = (when) => evaluate(`(() => { const s = t.$('.sheet').getBoundingClientRect(), all = [...t.$(${Q(lines)}).parentElement.children].map((e) => e.getBoundingClientRect()).filter((b) => b.height); return [s.top >= 0 && s.bottom <= innerHeight, all.every((b, i) => !i || b.top >= all[i - 1].bottom - 1 || b.left >= all[i - 1].right - 1 || b.right <= all[i - 1].left + 1), t.$(${Q(lines)}).clientHeight >= 60]; })()`)
        .then((x) => is(x.every(Boolean), `${lang}: ${what}, ${when}, a long journal: inside the app, apart, tall enough: ${x}`));
      await load(`?screen=Diag&lang=${lang}`, true);
      await evaluate('window.many = 30');
      await act(reach);
      await says('the lines are shut', [0, '', null]);
      await act(`${flips}.then(() => t.until('the lines', () => t.$(${Q(lines)})?.textContent))`);
      await says('opened', [1, id, true]);
      await whole(`under the lines of ${what}`, '#' + id, SAID);
      await fits('opened');
      await key(...HIDE);
      await says('the mode is put off', [0, '', false]);
      await key(...HIDE);
      await says('and on again', [1, id, true]);
      await act(flips);
      await says('the lines are shut again', [0, '', null]);
      if (id === 'aw-hf') continue;
      // "Send" with the lines shut shows them first
      await act(`t.press('.sheet .addb').then(() => t.until('the lines', () => t.$(${Q(lines)})?.textContent))`);
      await says('shown by "Send"', [1, id, true]);
      await fits('shown by "Send"');
    }
    await load(`?screen=Main&lang=${lang}`, true);
    await act(`t.until('Home', () => t.$('.subsel')).then(() => t.menu(0))`);
    await act(`t.press('.somenu [role=menuitem]', 3).then(() => t.until('the sheet', () => t.$('.sheet.ex-qr')))`);
    await whole('in the place of the QR code', '.ex-qh b', SAID);
    is(await evaluate(`t.$('.ex-qh button').textContent === t.$('.ex-hb button').textContent`), `${lang}: the button in the place of the QR code has another word than the bar`);
    // the pale dots leave the middle to the words and the button
    is(await evaluate(`(() => {
      const svg = t.$('.ex-qe').getBoundingClientRect(), k = svg.width / 41, dot = [...t.$('.ex-qe path').getAttribute('d').matchAll(/M(\\d+) (\\d+)(\\.5a|h7)/g)].map(([, x, y, s]) => [svg.left + (+x + 4) * k, svg.top + (+y + 4) * k, s === 'h7' ? 7 * k : k]);
      const r = document.createRange();
      r.selectNodeContents(t.$('.ex-qh b'));
      return dot.length > 200 && dot.filter(([, , side]) => side > k).length === 3 && t.$('.ex-qe').getAttribute('aria-hidden') === 'true'
        && [t.$('.ex-qh .gl').getBoundingClientRect(), t.$('.ex-qh button').getBoundingClientRect(), ...r.getClientRects()].every((b) => !dot.some(([x, y, side]) => x < b.right + 3 && x + side > b.left - 3 && y < b.bottom + 3 && y + side > b.top - 3));
    })()`), `${lang}: the likeness of a code lies on the words or on the button`);
    await load(`?screen=Settings&lang=${lang}`, true, `sessionStorage.setItem('mg.sec', 'proxy');`);
    await act(`t.until('the proxy', () => t.$('.sx-row.ad .g-key'))`);
    await whole('under the password', '.sx-row.ad small', SAID);
  }

});

await part('names, links and codes', async ({ evaluate, send, load, key, click, write, isOn, asked, act, until }) => {
  // a screen reader hears of it: from a place that is there all the time, on every screen
  await load(main, false);
  await act(`t.until('Home', () => t.$('.subsel')).then(() => { window.said1 = [...document.querySelectorAll('[role=status]')].filter((x) => !x.textContent); })`);
  await key(...HIDE);
  is(await evaluate(`said1.filter((x) => x.isConnected && x.textContent === ${Q(SAID.ru)}).length === 1 && !t.$('.ex-hb[role], .ex-hb [role=status]')`), 'nothing tells a screen reader that the mode is on');
  await act(`t.go('Routes', '.lcard .tile')`);
  is(await evaluate(`said1.some((x) => x.isConnected && x.textContent === ${Q(SAID.ru)})`), 'the place that tells a screen reader is not the same on another screen');
  await key(...HIDE);
  is(await evaluate(`said1.some((x) => x.isConnected && !x.textContent) && !document.body.textContent.includes(${Q(SAID.ru)})`), 'it is still told that the mode is on');

  // servers whose own names are a country and a number: each has its number among those of the country, and is not hidden once more
  await load(main, true);
  await evaluate(`list([{ ...subs[0], servers: ['Германия 3', 'Германия 1', 'Zq & Co', 'Германия'].map((name, i) => ({ id: 'd' + i, name, protocol: 'vless', node: 'd' + i, node_label: name, country: i === 2 ? 'NL' : 'DE' })) }])`);
  const names = await evaluate(`t.rest(60).then(() => t.$$('.list .r .nmt').map((x) => x.textContent.trim()))`);
  is(names.join() === 'Германия,Германия 2,Нидерланды,Германия 3', `the servers are called ${names}`);
  // the search knows them by these names, and by their own as before
  for (const [q, want] of [['германия', 'Германия,Германия 2,Германия 3'], ['Германия 2', 'Германия 2'], ['zq & co', 'Нидерланды']]) {
    const found = await evaluate(`t.type('.search input', ${Q(q)}).then((f) => t.rest(60).then(() => t.$$('.list .r .nmt').map((x) => x.textContent.trim()))).finally(() => t.type('.search input', ''))`);
    is(q === 'Германия 2' ? found.includes(want) && found.length < 4 : found.join() === want, `the search for ${q} finds ${found}`);
  }
  const card = `[t.$('.cb-srv .tx b').textContent.trim(), t.$('.cb-srv').getAttribute('aria-label')].join()`;
  await evaluate(`(shell.length = 0, now({ ...st, state: 'connected', server: 'Германия 3', server_id: 'd0' }))`);
  await until('the hint of the tray icon for the first server', `!!${hint}`);
  is(/Германия(?! \d)/.test(await evaluate(hint)), `the hint of the tray icon calls the first server ${await evaluate(hint)}`);
  is(await evaluate(card) === 'Германия,Сервер Германия. Выбрать другой в списке', `the card of the first server: ${await evaluate(card)}`);
  await evaluate(`(shell.length = 0, now({ ...st, state: 'connected', server: 'Германия', server_id: 'd3' }))`);
  await until('the hint of the tray icon for a server of that name', `!!${hint}`);
  is((await evaluate(hint)).includes('Германия 3'), `the hint of the tray icon: ${await evaluate(hint)}`);
  await act(`t.go('Settings', '.sx-nav')`); // there both are one text
  is(await evaluate(`t.$('.tbs-m').textContent.trim()`) === 'Германия 3', `the bar of Settings calls the server ${await evaluate(`t.$('.tbs-m').textContent`)}`);
  // Windows is told of a move by the same names, and so are the measurement of the speed, the moves and the results of the check
  await evaluate(`(shell.length = 0, now({ ...st, state: 'connected', server: 'Германия 3', server_id: 'd0', switched: { from_protocol: 'vless', from_server: 'Германия', reason: 'session_lost', unix: Math.floor(Date.now() / 1000) } }))`);
  if (await until('the notice of the move', `shell.some(([cmd]) => cmd === 'notify')`)) { const x = await evaluate(`shell.find(([cmd]) => cmd === 'notify')[1]`); is(/Германия(?! \d)/.test(x.body), `Windows is told ${Q(x)}`); }
  await evaluate(`(moves = moves.map((m, i) => (i ? m : { ...m, from: { ...m.from, id: 'd3', name: 'Германия' }, to: { ...m.to, id: 'd0', name: 'Германия 3' } })), diag = { ...diag, result: { ...diag.result, server: 'Германия 3', servers: ['d0', 'd1', 'd3'].map((id, i) => ({ ...diag.result.servers[0], id, name: ['Германия 3', 'Германия 1', 'Германия'][i] })) } })`);
  await act(`t.go('Diag', '.dres, .ck').then(() => tell('mg://diag', diag)).then(() => t.rest(80))`);
  const drawn = async (what, s, want) => { const x = await evaluate(`t.$$(${Q(s)}).map((e) => e.textContent).join(' | ')`); is(want.test(x), `${what}: ${x.slice(0, 300)}`); };
  await drawn('the results of the check', '.dres', /Германия(?! \d).*Германия 2.*Германия 3/s);
  await drawn('the speed', '.ex-sp', /Германия(?! \d)/);
  await act(`t.press('.dg-r [role=tab]', 2).then(() => t.until('the moves', () => t.$('.mv-r')))`);
  await drawn('the moves', '.mv-r', /Перешли на Германия(?! \d).*сервером Германия 3/s);
  is(!(await evaluate('firsts()')).length, `a first server has a number: ${await evaluate('firsts()')}`);
  // the proxies of Telegram and the channels for allowlists are counted by themselves
  await load(main, true);
  await evaluate(`list([{ ...subs[0], telegram: ['DE', 'DE', 'FI'].map((country, i) => ({ ...subs[0].telegram[0], country, link: 'tg://proxy?server=x' + i })), servers: [...subs[0].servers.filter((x) => !x.purpose), ...['w1', 'w2'].map((id) => ({ id, name: 'Zq ' + id, protocol: 'vless', purpose: 'whitelist', country: 'DE' }))] }])`);
  await act(`t.press('.servers .seg [role=tab]', 1).then(() => t.until('the proxies', () => t.$$('.tgo').length >= 3))`);
  const proxies = await evaluate(`t.$$('[data-tg]').map((r) => r.querySelector('.nm b').textContent.trim())`);
  is(proxies.join() === 'Германия,Германия 2,Финляндия', `the proxies of Telegram are called ${proxies}`);
  await load('?screen=Tray&lang=ru', true);
  await evaluate(`(list([{ ...subs[0], servers: ['Германия 3', 'Германия 1'].map((name, i) => ({ id: 'd' + i, name, protocol: 'vless', node: 'd' + i, node_label: name, country: 'DE' })) }]), now({ ...st, state: 'connected', server: 'Германия 3', server_id: 'd0' }))`);
  await act(`t.until('the servers', () => t.$$('.fy-r').length > 1).then(() => t.rest(60))`);
  await drawn('the panel', '.fy-r', /Германия(?! \d).*Германия 2/s);
  is(!(await evaluate('firsts()')).length, `the panel gives a first server a number: ${await evaluate('firsts()')}`);

  // the collections a person has chosen: dots and one icon for all, and how they go; those not chosen are the catalogue
  const tiles = `t.$$('.lcard .grid:not(.apps) .tile').map((e) => ({ on: e.getAttribute('aria-pressed') === 'true', name: e.querySelector('.tx b').textContent, html: e.outerHTML, way: e.querySelector('.way').textContent, icon: e.querySelector('.mono').className + ' ' + e.querySelector('.mono .gl').className, more: [...e.querySelectorAll('.tm > span')].filter((x) => x.checkVisibility()).map((x) => x.textContent).join(), said: e.querySelector('.tx b mg-dots')?.getAttribute('aria-label') }))`;
  for (const lang of LANGS) {
    await load(`?screen=Routes&lang=${lang}`, false);
    await act(`t.until('the sets', () => t.$('.lcard .tile')).then(() => t.rest(60))`);
    const was = await evaluate(tiles);
    await evaluate('t.flip()');
    const at = `${lang}: the collections`, list = await evaluate(`t.rest(40).then(() => ${tiles})`), own1 = was.filter((x) => x.on);
    is(own1.length > 1 && was.some((x) => !x.on) && list.length === was.length, `${at}: ${own1.length} of ${was.length} are chosen, then ${list.length}`);
    list.forEach((x, i) => {
      const { name, way, html, on } = was[i];
      if (!on) return is(x.html === html, `${at}: ${name}, which is not chosen, is another`);
      is(x.on && x.name === DOTS && x.said === SAID[lang], `${at}: ${name} is called ${x.name}, a screen reader hears ${x.said}`);
      is(way && x.way === way && !x.more, `${at}: ${name} says ${x.way} ${x.more}, not ${way}`);
      is(x.icon === list.find((y) => y.on).icon && x.icon.includes('g-app-window') && x.icon.includes('neu'), `${at}: ${name} has the icon ${x.icon}`);
      is(!x.html.includes(name) && !/g-b-|title=/.test(x.html), `${at}: ${name} is in ${x.html}`);
    });
  }
  // such a tile is let go and taken again as ever, and the field over the tiles does not find it by its name
  await load('?screen=Routes&lang=ru', true);
  await act(`t.until('the sets', () => t.$('.lcard .tile')).then(() => t.rest(60))`);
  const all1 = await evaluate(tiles), steam = `t.$$('.lcard .grid:not(.apps) .tile')[${await evaluate(`(t.flip(), t.rest(40).then(() => { const i = t.$$('.lcard .grid:not(.apps) .tile').findIndex((e) => e.textContent.includes('Steam')); t.flip(); return i; }))`)}]`;
  const named1 = `t.rest(60).then(() => [${steam}.getAttribute('aria-pressed'), ${steam}.querySelector('b').textContent].join())`;
  is(await evaluate(named1) === `true,${DOTS}`, `Steam is ${await evaluate(named1)}`);
  await act(`t.type('.lcard .search input', 'steam')`);
  is(Q((await evaluate(`t.rest(60).then(() => ${tiles})`)).map((x) => x.html)) === Q(all1.map((x) => x.html)), 'the field over the collections changes them for the name of a chosen one');
  await evaluate(`(window.rules = rulesNow().rules, calls.length = 0, ${steam}.click())`);
  is(await evaluate(named1) === 'false,Steam', `Steam that was let go is ${await evaluate(named1)}`);
  await until('the rules without it', `calls.some(([m]) => m === 'routes.set')`);
  is(!Q(await asked('routes.set')).includes('geosite:steam'), `the rules still have it: ${Q(await asked('routes.set'))}`);
  await evaluate(`(calls.length = 0, ${steam}.click())`);
  is(await evaluate(named1) === `true,${DOTS}`, `Steam that was taken again is ${await evaluate(named1)}`);
  await until('the rules with it', `calls.some(([m]) => m === 'routes.set')`);
  is(Q(await asked('routes.set')).includes('geosite:steam'), `the rules do not have it: ${Q(await asked('routes.set'))}`);

  // the same collections in the window of the lists, and in what is said of a site that one of them decides for. What is only offered there
  // is the catalogue; the addresses of a region go with the region, which is on the same screen
  const srcs = `t.$$('.lcard .src').map((e) => ({ name: e.querySelector('.rn').textContent, said: e.querySelector('.rn mg-dots')?.getAttribute('aria-label'), on: e.querySelector('.sw').getAttribute('aria-checked') === 'true', use: e.querySelector('.sw').getAttribute('aria-label'), more: [...e.querySelectorAll('.tx > span')].map((x) => x.textContent).join(), html: e.outerHTML }))`;
  for (const lang of LANGS) {
    await load(`?screen=Routes&lang=${lang}`, false);
    await act(`t.until('the sets', () => t.$('.lcard .tile')).then(() => { window.where = { region: 'auto', effective: 'ru', available: true }; const { rules } = rulesNow(); window.rules = { ...rules, direct: { ...rules.direct, collections: [...rules.direct.collections, 'geosite:category-ru'] } }; tell('mg://routes', { mode: 'smart', entries: 0, updated_unix: 1, rules: window.rules, ...window.where }); return t.rest(60); })`);
    for (const [route, by, rule] of [['direct', 'collection', 'geosite:steam'], ['vpn', 'collection', 'geosite:netflix'], ['block', 'collection', 'geosite:category-ads-all'], ['direct', 'region', '']]) {
      const why = `t.rest(320).then(() => [t.$('.cwhy').textContent, t.$('.cres').title])`, word = rule.slice(8);
      await evaluate(`window.verdict = ${Q({ route, by, rule })}`);
      await act(`t.type('.chk-in input', '${route}.example')`);
      const [was, title] = await evaluate(why);
      is(was === title && was.includes(word || 'RU'), `${lang}: of ${by} ${rule} it says "${was}", ${title}`);
      await evaluate('t.flip()');
      const [now, title2] = await evaluate(why);
      is(word ? now === was.replace(word, DOTS) && !title2.includes(word) : now === was, `${lang}: of ${by} ${rule} it says "${now}", ${title2}`);
      await evaluate('t.flip()');
    }
    await act(`t.press('.lcard .lsb', 1).then(() => t.until('the lists', () => t.$('.lcard .add-in .g-link'))).then(() => t.rest(60))`);
    const was = await evaluate(srcs), at = `${lang}: the lists`;
    await evaluate('t.flip()');
    const now = await evaluate(`t.rest(40).then(() => ${srcs})`);
    is(now.length === was.length && was.filter((x) => x.on).length === 4 && was.filter((x) => !x.on).length === 4, `${at}: ${was.map((x) => x.name + ' ' + x.on)}`);
    now.forEach((x, i) => {
      const { name, on, html, more } = was[i];
      if (!on || /\bRU\b/.test(name)) return is(x.html === html, `${at}: ${name}, which is offered to all, is another`);
      is(x.on && x.name === DOTS && x.said === SAID[lang] && x.more === more, `${at}: ${name} is called ${x.name}, a screen reader hears ${x.said}, it says ${x.more}`);
      is(!x.html.includes(name) && x.use && !x.use.includes('•'), `${at}: ${name} is in ${x.html}`);
    });
    if (lang !== 'ru') continue;
    // switched off and on there; one that is offered to all has its name while it is off, any other was the person's and still says nothing
    const flips = async (id, i, off) => {
      const press = async (on, name) => {
        await evaluate('calls.length = shell.length = 0');
        await act(`t.press('.lcard .src .sw', ${i})`);
        await until(`the rules, ${id} is ${on}`, `calls.some(([m]) => m === 'routes.set')`);
        const list = await evaluate(`t.rest(40).then(() => ${srcs})`), sent = (await asked('routes.set')).at(-1).direct.collections;
        is(sent.includes(id) === on && sent.length === (on ? 3 : 2), `${id} is ${on}: the service has ${sent}`);
        is(list.some((x) => x.on === on && x.name === name), `${id} is ${on}: ${list.map((x) => x.name + ' ' + x.on)}`);
        none(await evaluate('look()'), `${id} is ${on}: the screen shows`);
        is(on || name !== DOTS || !list.some((x) => x.html.includes(id.slice(8))), `${id} is off, and named`);
      };
      await press(false, off);
      i = await evaluate(`${srcs}.findIndex((x) => !x.on && x.name === ${Q(off)})`);
      await press(true, DOTS);
    };
    const at2 = (name) => was.findIndex((x) => x.name === name);
    await flips('geosite:steam', at2('steam'), DOTS);
    await flips('geosite:category-ru', await evaluate(`(t.flip(), t.rest(40).then(() => { const i = ${srcs}.findIndex((x) => x.name === 'category-ru'); t.flip(); return t.rest(40).then(() => i); }))`), 'category-ru');
    await evaluate('t.flip()');
    is((await evaluate(`t.rest(40).then(() => ${srcs})`)).map((x) => x.name).sort().join() === was.map((x) => x.name).sort().join(), `${at}: the names do not come back`);
  }

  // the services of "Bypass", on both its screens: dots, the one icon and the state. Each says by itself which one it is: by its parts, by
  // what is said of one of them ("video goes over TCP"), by its note, and by what is being checked now
  const WAYS = [['yt', 'YouTube', ['site', 'bypass'], ['video', 'self'], ['quic', 'quic_off']], ['dc', 'Discord', ['chat', 'self'], ['voice', 'unchecked']], ['tg', 'Telegram', ['messages', 'bypass'], ['calls', 'self']], ['wa', 'WhatsApp', ['service', 'address_closed']], ['zz', 'Zz Music', ['service', 'stalls']], ['ig', 'Instagram']];
  const ways = (check) => `(window.rules ??= { ...rulesNow().rules, bypass: { collections: ${Q(WAYS.slice(0, 5).map(([id]) => 'service:' + id))}, sites: [] } }, window.bp = { active: true, set: { seq: 3, date_unix: 1 }, network: { kind: 'wifi', known: true, changed_unix: 0 }, allowlist: false, check: ${Q({ running: false, first: false, done: 1, total: 9, last_unix: 1, ...check })}, sites: [],
    services: ${Q(WAYS.slice(0, 5).map(([id, , ...parts]) => ({ id, on: true, parts: parts.map(([id2, outcome], i) => ({ id: id2, outcome, strategy: 4, checking: !!check.running && (id === 'dc' || (id === 'yt' && i > 0)) })) })))}, catalog: { categories: ['popular'], services: ${Q(WAYS.map(([id, name]) => ({ id, name, icon: 'media-video', categories: ['popular'], ways: true })))} } },
    now({ ...st, state: 'connected', route: 'bypass', server: '', server_id: '' }), tell('mg://routes', { ...rulesNow(), rules }), t.rest(80))`;
  const partsNow = (box) => `[...${box}.querySelectorAll('.bp-p')].map((p) => [p.className, p.querySelector('.bp-pn').textContent, p.querySelector('.bp-po').textContent, p.querySelector('.bp-pm').textContent])`;
  const rows = `t.$$('.bp-list > .bp-s').map((e) => ({ name: e.querySelector('.bp-sh .nm b').textContent, said: e.querySelector('.bp-sh .nm b mg-dots')?.getAttribute('aria-label'), icon: e.querySelector('.mono').className + ' ' + e.querySelector('.mono .gl').className, chip: e.querySelector('.vchip')?.textContent, under: e.querySelector('.bp-one, .bp-mini')?.textContent, parts: ${partsNow('e')}, html: e.outerHTML }))`;
  const cards = `t.$$('.bp-card .grid > .tile').map((e) => ({ on: e.getAttribute('aria-pressed') === 'true', name: e.querySelector('.tx b').textContent, said: e.querySelector('.tx b mg-dots')?.getAttribute('aria-label'), icon: e.querySelector('.mono').className + ' ' + e.querySelector('.mono .gl').className, state: e.className, way: e.querySelector('.tm').textContent, html: e.outerHTML }))`;
  const inside = `[t.$('.bp-dt')].map((e) => ({ name: e.querySelector('.nm b').textContent, said: e.getAttribute('aria-label'), icon: e.querySelector('.mono').className + ' ' + e.querySelector('.mono .gl').className, chip: e.querySelector('.vchip')?.textContent, parts: ${partsNow('e')}, html: e.outerHTML }))[0]`;
  const NEU = 'g-app-window';
  const QUIC_OFF = { en: 'disabled', ru: 'отключён', zh: '已禁用', fa: 'غیرفعال', tr: 'kapalı' }; // the one state that says more, of a video; every other is whole
  for (const lang of LANGS) {
    const names = [...WAYS.map((x) => x[1]), 'YT', 'QUIC', 'TCP'];
    // the texts that would name it: of the parts, but not those of a service that is one whole ("Service")
    const tells = (html, was) => [...names, ...was.parts.length > 1 ? was.parts.map((p) => p[1]) : []].filter((x) => html.includes(x));
    const same = (at, x, was) => {
      is(x.name === DOTS && x.said === SAID[lang], `${at} is called ${x.name}, a screen reader hears ${x.said}`);
      is(x.icon.includes(NEU) && x.icon.includes('neu'), `${at} has the icon ${x.icon}`);
      none(tells(x.html, was), `${at} is told by`);
      is(was.chip && x.chip === was.chip, `${at} says ${x.chip}, not ${was.chip}`);
      is(Q(x.parts.map(([c, , o, m]) => [c, o, m])) === Q(was.parts.map(([c, , o, m]) => [c, o.includes('TCP') ? QUIC_OFF[lang] : o, m])) && x.parts.every((p) => p[1] === DOTS), `${at} has the parts ${Q(x.parts)}, not ${Q(was.parts)}`);
    };
    for (const [phase, check] of [['on', {}], ['being checked', { running: true }], ['checked for the first time', { running: true, first: true }]].slice(0, lang === 'ru' ? 3 : 1)) {
      await load(`?screen=Main&lang=${lang}`, false);
      await act(`t.until('Home', () => t.$('.subsel')).then(() => t.go('Bypass', '.bp-st')).then(() => ${ways(check)}).then(async () => { for (let x; x = t.$('.bp-sh[aria-expanded=false]');) { x.click(); await t.rest(20); } await t.rest(60); })`);
      const at = `${lang}: "Bypass", ${phase}`, was = await evaluate(rows), step = `t.$('.cstep .shim')?.textContent ?? ''`, stepWas = await evaluate(step);
      is(was.length === 5 && was.every((x, i) => x.name === WAYS[i][1] && x.parts.length === WAYS[i].length - 2), `${at}: ${was.map((x) => x.name + ' ' + x.parts.length)}`);
      is((phase !== 'checked for the first time') || names.some((n) => stepWas.startsWith(n)), `${at}: it checks "${stepWas}"`);
      const mixed = was.map((x) => x.under);
      await evaluate('t.flip()');
      const now = await evaluate(`t.rest(40).then(() => ${rows})`);
      is(now.length === was.length, `${at}: ${now.length} services`);
      now.forEach((x, i) => {
        same(`${at}: ${was[i].name}`, x, was[i]);
        is(x.under && !x.under.includes('•') && (was[i].parts.length > 1 || x.under === mixed[i]), `${at}: under ${was[i].name} there is "${x.under}", not "${mixed[i]}"`);
      });
      const stepNow = await evaluate(step);
      is(names.some((n) => stepWas.startsWith(n)) ? stepNow === DOTS : stepNow === stepWas, `${at}: now it checks "${stepNow}", not "${stepWas}"`);
      await evaluate('t.flip()');
      is(Q((await evaluate(`t.rest(40).then(() => ${rows})`)).map((x) => x.name + x.under)) === Q(was.map((x) => x.name + x.under)), `${at}: the names do not come back`);

      const rs = `${lang}: the catalogue of "Bypass", ${phase}`;
      await act(`t.go('RoutesBypass', '.bp-card').then(() => t.rest(60))`);
      const tw = await evaluate(cards);
      is(tw.length === 6 && tw.filter((x) => x.on).length === 5 && !tw[5].on, `${rs}: ${tw.map((x) => x.name + x.on)}`);
      await evaluate('t.flip()');
      const tn = await evaluate(`t.rest(40).then(() => ${cards})`);
      is(tn.length === tw.length, `${rs}: ${tn.length} services`);
      tn.forEach((x, i) => {
        const a = `${rs}: ${tw[i].name}`;
        if (!tw[i].on) return is(x.html === tw[i].html, `${a}, which is not chosen, is another`);
        is(x.on && x.name === DOTS && x.said === SAID[lang], `${a} is called ${x.name}, a screen reader hears ${x.said}`);
        is(x.icon.includes(NEU) && x.icon.includes('neu'), `${a} has the icon ${x.icon}`);
        is(x.way && x.way === tw[i].way && x.state === tw[i].state, `${a} says ${x.way}, not ${tw[i].way}`);
        none(names.filter((n) => x.html.includes(n)), `${a} is told by`);
      });
      for (let i = 0; i < 5; i++) {
        await act(`t.press('.bp-card .grid > .tile', ${i}).then(() => t.until('what is known of it', () => t.$('.bp-dt')))`);
        const hid = await evaluate(inside);
        await evaluate('t.flip()');
        const open1 = await evaluate(`t.rest(40).then(() => ${inside})`);
        is(open1.name === tw[i].name && open1.said === tw[i].name, `${rs}: ${tw[i].name}, opened with the mode off, is ${open1.name}, ${open1.said}`);
        same(`${rs}: ${tw[i].name}, opened,`, hid, open1);
        await evaluate('t.flip()');
        same(`${rs}: ${tw[i].name}, opened as the mode goes on,`, await evaluate(`t.rest(40).then(() => ${inside})`), open1);
        await act(`t.press('.bp-dt .icb').then(() => t.rest(30))`);
      }
    }
  }
  // it is let go and taken again as ever: the service hears of the real one
  const way = `t.rest(60).then(() => [t.$$('.bp-card .grid > .tile')].map((x) => [x.filter((e) => e.getAttribute('aria-pressed') === 'true').length, ...x.map((e) => e.querySelector('.tx b').textContent).filter((n) => n !== '${DOTS}')].join())[0])`;
  const chosen = async () => (await asked('routes.set')).at(-1)?.bypass.collections.join();
  is(await evaluate(way) === '5,Instagram', `the catalogue of "Bypass" shows ${await evaluate(way)}`);
  await evaluate('calls.length = 0');
  await act(`t.press('.bp-card .grid > .tile', 0).then(() => t.until('what is known of it', () => t.$('.bp-dt'))).then(() => t.press('.bp-dt .bp-a.ghost'))`);
  await until('the services without it', `calls.some(([m]) => m === 'routes.set')`);
  is(await evaluate(way) === '4,YouTube,Instagram' && await chosen() === 'service:dc,service:tg,service:wa,service:zz', `YouTube was let go: ${await evaluate(way)}, ${await chosen()}`);
  await evaluate('calls.length = 0');
  await act(`t.$$('.bp-card .grid > .tile').find((e) => e.textContent.includes('YouTube')).click()`);
  await until('the services with it', `calls.some(([m]) => m === 'routes.set')`);
  is(await evaluate(way) === '5,Instagram' && await chosen() === 'service:dc,service:tg,service:wa,service:yt,service:zz', `YouTube was taken again: ${await evaluate(way)}, ${await chosen()}`);

  // QUIC is all that is left of YouTube, the rest is not for this service: its state is also what stands under the name
  await load(main, false);
  await act(`t.until('Home', () => t.$('.subsel')).then(() => t.go('Bypass', '.bp-st')).then(() => ${ways({})}).then(() => {
    window.bp = { ...window.bp, services: [{ id: 'yt', on: true, parts: [{ id: 'site', outcome: 'unsupported' }, { id: 'video', outcome: 'unsupported' }, { id: 'quic', outcome: 'quic_off' }] }] };
    tell('mg://routes', rulesNow());
    return t.until('YouTube alone', () => t.$$('.bp-list > .bp-s').length === 1);
  })`);
  const quic = `t.rest(60).then(() => t.$('.bp-one').textContent)`, quicWas = await evaluate(quic);
  await evaluate('t.flip()');
  is(quicWas.includes('TCP') && await evaluate(quic) === QUIC_OFF.ru, `under YouTube with nothing but QUIC there is "${await evaluate(quic)}" in place of "${quicWas}"`);

  // no renaming, and none that goes on; no QR code, and none that stays
  await load(main, true);
  const item = (i) => act(`t.menu(0).then(() => t.press('.somenu [role=menuitem]', ${i}))`);
  await item(1);
  is(await evaluate(`!t.$('.so-ren')`), 'a subscription can be renamed');
  await key(...HIDE);
  await item(1);
  is(await evaluate(`t.$('.so-ren input').value === P.sub`), 'a subscription cannot be renamed with the mode off');
  await key(...HIDE);
  is(await evaluate(`!t.$('.so-ren')`), 'the renaming goes on');
  is((await asked('subs.rename')).length === 0, 'a name went to the service');
  // the QR code comes in its place once "Show" there is pressed, and nothing else does. It goes with its window, and is not on the page before
  const sheet = () => item(3).then(() => act(`t.until('the sheet', () => t.$('.ex-qr')).then(() => t.rest(60))`)), code = `t.$('.ex-q path')?.getAttribute('d') ?? ''`;
  const place = `(() => { const r = (s) => { const { x, y, width, height } = t.$(s).getBoundingClientRect(); return [x, y, width, height].map(Math.round).join(); }; return [r('.sheet.ex-qr'), r('.ex-qr :is(.ex-q, .ex-qh)'), getComputedStyle(t.$('.ex-qr :is(.ex-q, .ex-qh)')).borderRadius, r('.ex-qp'), r('.ex-qr .addb')].join(' '); })()`;
  const hides1 = async (how) => is(await evaluate(`!t.$('.ex-q') && !!t.$('.ex-qh')`), `the QR code is there ${how}`), settled = () => new Promise((f) => setTimeout(f, 500));
  const opened = async (how) => {
    if (!await until(`the QR code, ${how}`, `!!(${code})`)) return;
    is(await isOn(), `the mode is off once the QR code was opened ${how}`);
    await evaluate(`(list(structuredClone(subs)), now({ ...st }), t.rest(60))`); // all is drawn anew over it
    none((await evaluate('look()')).filter((x) => x !== 'a QR code'), `with the QR code opened ${how} the screen shows`);
    is(await evaluate(`document.activeElement === t.$('.ex-q') && document.activeElement.getAttribute('aria-label') === 'QR-код' && !!document.getElementById(document.activeElement.getAttribute('aria-describedby'))?.textContent`), `the focus is not on the QR code opened ${how}, but on ${await evaluate('document.activeElement.className || document.activeElement.localName')}`);
  };
  await sheet();
  await hides1('before anybody asked');
  is(await evaluate(`t.$('.ex-qh b').id === t.$('.ex-qh button').getAttribute('aria-describedby')`), 'the button does not say what it shows');
  await settled();
  const before = await evaluate(place), page0 = await evaluate('document.documentElement.outerHTML');
  await evaluate('shell.length = 0'); // what Windows was told while the mode was off
  await click(...await evaluate(`t.at('.ex-qh button')`));
  await opened('by a press');
  const drawn1 = await evaluate(code);
  is(drawn1.length > 500 && !page0.includes(drawn1.slice(0, 200)), 'the QR code was on the page before it was asked for');
  is(await evaluate(place) === before, `something moved when the QR code came: ${before} | ${await evaluate(place)}`);
  // each way out of the window, and then it is asked for again
  for (const [how, out] of [['its button', `t.press('.ex-qr .back')`], ['Escape', `t.esc()`], ['a press beside it', `t.press('.scrim')`], ['the window being minimized', `Promise.resolve(tell('tauri://resize')).then(() => t.rest())`],
    ['the window being hidden', `Promise.resolve(tell('tauri://close-requested')).then(() => t.rest())`], ['another screen', `t.go('Settings', '.sx-nav').then(() => t.go('Main', '.subsel'))`],
    ['another subscription and the first one again', `t.press('.ex-qr .back').then(() => t.subs()).then(() => t.press('.subpop .so-b', 1)).then(() => t.subs()).then(() => t.press('.subpop .so-b', 0))`],
    ['the other theme', `t.go('Settings', '.sx-nav').then(() => t.press('.sx-nav .sx-ni', 3)).then(() => t.press('.pick [role=radio]', 1)).then(() => t.go('Main', '.subsel'))`]]) {
    await act(out);
    is(await evaluate(`!t.$('.ex-qr') && !document.documentElement.outerHTML.includes(${Q(drawn1.slice(0, 200))})`), `the QR code is on the page after ${how}`);
    await sheet();
    await hides1(`in the window opened anew after ${how}`);
    await evaluate(`t.$('.ex-qr').focus()`);
    await key('Tab', 'Tab');
    await key('Tab', 'Tab');
    is(await evaluate(`document.activeElement === t.$('.ex-qh button')`), `Tab goes past "Show", to ${await evaluate('document.activeElement.className')}`);
    await key('Enter', 'Enter', 0, { text: '\r' });
    await opened(`by a key, after ${how}`);
  }
  // what stands in the place of the code is not of the link: it is the same for another one
  const like = `t.$('.ex-qe path').getAttribute('d')`, likes = [];
  await act(`t.press('.ex-qr .back')`);
  for (const i of [1, 0]) {
    await act(`t.menu(${i}).then(() => t.$$('.somenu [role=menuitem]').find((x) => x.textContent.includes('QR')).click()).then(() => t.until('the sheet', () => t.$('.ex-qr')))`);
    likes.push(await evaluate(like));
    await settled();
    await click(...await evaluate(`t.at('.ex-qh button')`));
    await until(`the QR code ${i}`, `!!(${code})`);
    likes.push(await evaluate(code));
    if (i) await act(`t.press('.ex-qr .back')`);
  }
  is(likes[0].length > 5000 && likes[0] === likes[2] && likes[1] !== likes[3], 'the likeness of a code is another one for another link');
  await evaluate(`t.$('.ex-q').focus()`);
  await key('Tab');
  is(await evaluate(`document.activeElement === t.$('.ex-qr .addb')`), 'Tab does not go on from the QR code to the button below it');
  // the mode is put off and on over the code: it is hidden again, and the focus stays in the window
  await evaluate(`t.$('.ex-q').focus()`);
  await key(...HIDE);
  is(await evaluate(code) === drawn1, 'there is no QR code with the mode off');
  await key(...HIDE);
  await hides1('once the mode is put on over it');
  is(await evaluate(`document.activeElement === t.$('.ex-qr')`), `the focus went out of the window with the code, to ${await evaluate('document.activeElement.className || document.activeElement.localName')}`);

  // what would open a personal link: the page of the subscription and a proxy in Telegram. Closed while the mode is on, by any press
  const shutLink = async (what, s, i = 0) => {
    await evaluate('(calls.length = 0, shell.length = 0)');
    const spot = await evaluate(`(t.$$(${Q(s)})[${i}].scrollIntoView({ block: 'nearest' }), t.at(${Q(s)}, ${i}))`);
    await click(...spot);
    for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x: spot[0], y: spot[1], button: 'middle', clickCount: 1 });
    await evaluate(`t.$$(${Q(s)})[${i}].focus()`);
    await key('Enter', 'Enter', 0, { text: '\r' });
    is(await evaluate(`t.rest(60).then(() => !shell.some(([cmd]) => cmd === 'open_url') && !calls.some(([m]) => m === 'subs.link'))`), `${what} opens a personal link while the mode is on: ${Q(await evaluate(`shell.filter(([cmd]) => cmd === 'open_url')`))}`);
    is(await evaluate(`t.$$(${Q(s)})[${i}].getAttribute('aria-disabled') === 'true'`), `${what} does not say that it is closed`);
  };
  const openLink = async (what, s, url, i = 0) => {
    await evaluate('shell.length = 0');
    await click(...await evaluate(`(t.$$(${Q(s)})[${i}].scrollIntoView({ block: 'nearest' }), t.at(${Q(s)}, ${i}))`));
    if (await until(`${what}: the link with the mode off`, `shell.some(([cmd]) => cmd === 'open_url')`)) is(await evaluate(`shell.find(([cmd]) => cmd === 'open_url')[1].url`) === url, `${what} opens ${Q(await evaluate(`shell.filter(([cmd]) => cmd === 'open_url')`))}`);
    is(await evaluate(`t.$$(${Q(s)})[${i}].getAttribute('aria-disabled') !== 'true'`), `${what} says that it is closed with the mode off`);
  };
  const PAGE1 = 'https://zqhost.example/s/one';
  for (const [name, reach] of [['Main', `t.until('Home', () => t.$('.subsel'))`], ['Routes', `t.until('the sets', () => t.$('.lcard .tile'))`], ['Diag', `t.until('the results', () => t.$('.dres, .ck'))`], ['Settings', `t.until('the sections', () => t.$('.sx-nav'))`],
    ['Bypass', `t.until('Home', () => t.$('.subsel')).then(() => t.go('Bypass', '.bp-st'))`], ['RoutesBypass', `t.until('Home', () => t.$('.subsel')).then(() => t.go('Bypass', '.bp-st')).then(() => t.go('RoutesBypass', '.bp-card'))`]]) {
    await load(`?screen=${name.endsWith('Bypass') ? 'Main' : name}&lang=ru`, true);
    await act(reach);
    await shutLink(`the side menu of ${name}`, '.rb.sub');
    await evaluate('t.flip()');
    await openLink(`the side menu of ${name}`, '.rb.sub', PAGE1);
  }
  await load(settings, true, `sessionStorage.setItem('mg.sec', 'sub');`);
  await act(`t.until('the subscription', () => t.$('.sb-act a'))`);
  await shutLink('Settings', '.sb-act a:last-child');
  await evaluate('t.flip()');
  await openLink('Settings', '.sb-act a:last-child', PAGE1);
  await load(main, false); // four proxies in the three rows of the design: one row is a copy, made with the mode off
  await evaluate(`list(subs.map((u) => ({ ...u, telegram: [1, 2, 3, 4].map((i) => ({ node: 'x', country: 'FI', via: 'direct', link: 'tg://proxy?server=x' + i })) })))`);
  await act(`t.until('Home', () => t.$('.subsel')).then(() => t.press('.servers .seg [role=tab]', 1)).then(() => t.until('the proxies', () => t.$$('.tgo').length === 4))`);
  await evaluate('t.flip()');
  for (const i of [0, 3]) await shutLink(`the proxy ${i + 1} of Telegram`, '.tgo', i);
  await evaluate('t.flip()');
  for (const i of [0, 3]) await openLink(`the proxy ${i + 1} of Telegram`, '.tgo', 'https://t.me/proxy?server=x' + (i + 1), i);
  await evaluate(`list(subs.map((u) => ({ ...u, telegram: [], debug: undefined })))`);
  await act(`t.until('the help', () => t.$('.mg-tg-help .lsb'))`);
  await openLink('the help about proxies', '.mg-tg-help .lsb', PAGE1);
  // stopped by the panel, and the panel cannot be asked again: the reason and the button, with no guide; and the guide is back with the subscription
  const tab = `[...t.$('.mg-tg-help').closest('.empty').querySelectorAll('b, p, ol, button')].filter((x) => x.checkVisibility()).map((x) => x.localName + ':' + x.textContent)`, guide = await evaluate(tab), was = await evaluate('subs');
  is(guide.length === 5 && guide.some((x) => x.startsWith('ol:')), `the proxies tab of a subscription that is on: ${guide}`);
  await evaluate(`list(subs.map((u) => ({ ...u, error: 'offline', stopped: 'disabled', servers: [] })))`);
  await act(`t.until('the reason', () => t.$('.mg-tg-help.stop'))`);
  is(JSON.stringify(await evaluate(tab)) === JSON.stringify(['b:Подписка отключена владельцем VPN', guide.at(-1)]), `the proxies tab of a stopped subscription: ${await evaluate(tab)}`);
  await openLink('the page of a stopped subscription', '.mg-tg-help .lsb', PAGE1);
  await evaluate(`list(${JSON.stringify(was)})`);
  await act(`t.until('the guide', () => t.$('.mg-tg-help:not(.stop)'))`);
  is(JSON.stringify(await evaluate(tab)) === JSON.stringify(guide), 'the guide is not back with the subscription');
  await evaluate(`(list(subs.slice(1).map((u) => ({ ...u, managed: true, telegram: [], debug: undefined }))), t.rest(200))`); // the tab stays open while another subscription is chosen
  await openLink('the page of the other subscription', '.mg-tg-help .lsb', PAGE1.replace('zqhost.', 'zqhost2.'));
  await evaluate(`(list(${JSON.stringify(was.slice(0, 1))}), t.rest(200))`);
  await evaluate('t.flip()');
  await shutLink('the help about proxies', '.mg-tg-help .lsb');
  // the cards of the plan, "Renew subscription" alone and beside "Unblock", and the button of Diagnostics, which goes on saying what is wrong
  for (const [what, query, reach, s, n] of [
    ['a card of the plan', main, `t.until('Home', () => t.$('.subsel'))`, '.plan .pl', 3],
    ['"Renew subscription"', main, `t.until('Home', () => t.$('.subsel')).then(() => (${OVER})).then(() => t.until('the button', () => t.$('.blk-b a.cta')))`, '.blk-b a.cta', 1],
    ['"Renew subscription" beside "Unblock"', main, `t.until('Home', () => t.$('.subsel')).then(() => (${OVER}, now({ ...st, state: 'blocked', reason: 'error', error: 'auth_rejected', server: '', server_id: '' }))).then(() => t.until('the buttons', () => t.$('.cta-row a.cta')))`, '.cta-row a.cta', 1],
    ['Diagnostics', '?screen=Diag&lang=ru', `t.until('the results', () => t.$$('.dres .dr-b').length > 5).then(() => (${OVER})).then(() => t.until('the button', () => t.$('.wd .wd-go')))`, '.wd .wd-go', 1],
  ]) {
    await load(query, true);
    await act(reach);
    await act('t.rest(60)');
    is(await evaluate(`t.$$(${Q(s)}).length`) === n, `${what}: ${await evaluate(`t.$$(${Q(s)}).length`)} of them`);
    for (let i = 0; i < n; i++) {
      await shutLink(`${what} ${i + 1}`, s, i);
      is(await evaluate(`document.getElementById(t.$$(${Q(s)})[${i}].getAttribute('aria-describedby'))?.textContent`) === FIRST.ru, `${what} ${i + 1} does not say how to open it`);
    }
    if (s === '.wd .wd-go') is(await evaluate(`t.$('.wd .wd-h b').textContent`) === 'Подписка закончилась', `Diagnostics says ${await evaluate(`t.$('.wd .wd-h b').textContent`)} once its closed button is pressed`);
    await evaluate('t.flip()');
    await act('t.rest(60)');
    is(await evaluate(`![...document.querySelectorAll('small, p')].some((x) => x.textContent === ${Q(FIRST.ru)})`), `${what}: with the mode off it still says that personal info is hidden`);
    await openLink(what, s, PAGE1);
  }
  // pressed with the mode off, and it is put on before the service has told the address: nothing opens, and Diagnostics does not ask whether
  // the subscription was renewed. With the mode off the same late answer opens the page
  const home = `t.until('Home', () => t.$('.subsel'))`, results = `t.until('the results', () => t.$$('.dres .dr-b').length > 5)`;
  for (const [what, query, before, reach, s, asks] of [
    ['the side menu', main, '', home, '.rb.sub'],
    ['a card of the plan', main, '', home, '.plan .pl'],
    ['"Renew subscription"', main, '', `${home}.then(() => (${OVER})).then(() => t.until('the button', () => t.$('.blk-b a.cta')))`, '.blk-b a.cta'],
    ['Settings', settings, `sessionStorage.setItem('mg.sec', 'sub');`, `t.until('the subscription', () => t.$('.sb-act a'))`, '.sb-act a:last-child'],
    ['the help about proxies', main, '', `${home}.then(() => { list(subs.map((u) => ({ ...u, telegram: [], debug: undefined }))); return t.press('.servers .seg [role=tab]', 1); }).then(() => t.until('the help', () => t.$('.mg-tg-help .lsb')))`, '.mg-tg-help .lsb'],
    ['Diagnostics', '?screen=Diag&lang=ru', '', `${results}.then(() => (${OVER})).then(() => t.until('the button', () => t.$('.wd .wd-go')))`, '.wd .wd-go', true],
  ]) for (const hides of [true, false]) {
    await load(query, false, before);
    await act(reach);
    await act('t.rest(60)');
    const title = () => evaluate(`t.$('.wd .wd-h b')?.textContent ?? ''`), said = await title();
    await evaluate(`(calls.length = 0, shell.length = 0, window.hold = 'subs.link')`);
    await click(...await evaluate(`(t.$(${Q(s)}).scrollIntoView({ block: 'nearest' }), t.at(${Q(s)}))`));
    await until(`${what}: the address is asked for`, 'late.length > 0');
    if (hides) await key(...HIDE);
    is(await isOn() === hides, `${what}: the mode is not as this step needs it`);
    await evaluate(`(window.hold = null, late.splice(0).forEach((tell) => tell()))`);
    const opened = await evaluate(`t.rest(120).then(() => shell.filter(([cmd]) => cmd === 'open_url').map(([, a]) => a.url))`);
    is(Q(opened) === Q(hides ? [] : [PAGE1]), `${what}: ${hides ? 'the mode is on by the time of the answer' : 'the mode is off'}, and it opens ${Q(opened)}`);
    if (asks) is(/продлили/i.test(await title()) === !hides, `${what}: "${said}" is now "${await title()}", ${hides ? 'though nothing was opened' : 'and it does not ask whether it was renewed'}`);
  }
  await load(main, true);

  // "Copy": as it is, but for a password that is not shown and the summary
  const copied = () => evaluate('copied.at(-1)');
  await act(`t.until('Home', () => t.$('.subsel'))`);
  await sheet();
  await act(`t.press('.ex-qr .addb').then(() => t.until('a copy', () => copied.length))`);
  is(await copied() === 'https://zqhost.example/s/one', `the QR sheet copies ${await copied()}`);
  await act(`t.press('.ex-qr .back').then(() => { copied.length = 0; })`);
  await item(2);
  await until('a copy', 'copied.length > 0');
  is(await copied() === 'https://zqhost.example/s/one', `the menu copies ${await copied()}`);
  await load(settings, true, `sessionStorage.setItem('mg.sec', 'proxy');`);
  await act(`t.until('the proxy', () => t.$('.sx-row.ad .g-key'))`);
  const copy = (glyph) => evaluate(`(copied.length = 0, t.$('.sx-row.ad .${glyph}').closest('.sx-row').querySelector('.g-copy').closest('button').click(), t.rest().then(() => copied[0] ?? ''))`);
  is(await copy('g-server-connection') === 'Zqlanip.10:1080', 'the address of the proxy is not copied as it is');

  // The password of the local proxy. While the mode is on its eye opens it in its own place, and nowhere else; "Copy" and "New" wait for
  // that. It is hidden again once the mode goes on or off, at once: by the time the key's event is over (flip), not with some later drawing
  const row = `t.$('.sx-row.ad .g-key').closest('.sx-row')`, pwd = `${row}.querySelector('.mo').textContent`, eye = '.sx-row.ad .lsb.ico', word = await evaluate('P.password');
  const at = (glyph) => `${row}.querySelector('.${glyph}').closest('button')`;
  const by = { mouse: async (glyph) => click(...await evaluate(`(() => { const b = ${at(glyph)}; b.scrollIntoView({ block: 'nearest' }); const r = b.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })()`)),
    key: async (glyph) => { await evaluate(`${at(glyph)}.focus()`); await key('Enter', 'Enter', 0, { text: '\r' }); } };
  const shut = async (what, at = pwd) => { const x = await evaluate(at); is(/^•+$/.test(x), `the password, ${what}: ${x}`); };
  const closed = async (what) => {
    await shut(what);
    none(await evaluate('look()'), `the password, ${what}: the screen shows`);
    for (const [how, press] of Object.entries(by)) for (const glyph of ['g-copy', 'g-refresh']) {
      await evaluate('(copied.length = 0, calls.length = 0)');
      await press(glyph);
      is(await evaluate(`t.rest(30).then(() => !copied.length && !calls.some(([m]) => m === 'proxy.password'))`), `${glyph} works by ${how} while the password is hidden, ${what}`);
    }
    is(await evaluate(`['g-copy', 'g-refresh'].every((g) => { const b = ${row}.querySelector('.' + g).closest('button'); return b.getAttribute('aria-disabled') === 'true' && document.getElementById(b.getAttribute('aria-describedby'))?.textContent === ${Q(SAID.ru)}; })`), `the buttons of a hidden password do not say why they do nothing, ${what}`);
  };
  const opened1 = async (what, value = word) => {
    is(await evaluate(`t.rest(30).then(() => ${pwd})`) === value, `the password is not opened, ${what}: ${await evaluate(pwd)}`);
    is(await isOn(), `the mode is off once the password was opened, ${what}`);
    none((await evaluate('look()')).filter((x) => x !== EYE), `with the password opened, ${what}, the screen shows`);
    is(await evaluate(`!t.$('.sx-row.ad small') && ${at('g-eye')}.getAttribute('aria-pressed') === 'true' && ['g-copy', 'g-refresh'].every((g) => ${row}.querySelector('.' + g).closest('button').getAttribute('aria-disabled') === 'false')`), `the row says that the password is hidden while it is open, ${what}`);
    is(await copy('g-key') === value, `an open password is not copied, ${what}`);
  };
  await evaluate('shell.length = 0');
  await closed('the mode is on');
  const eyeTop = `${at('g-eye')}.getBoundingClientRect().top`, top = await evaluate(eyeTop);
  await by.mouse('g-eye');
  is(Math.abs(await evaluate(eyeTop) - top) < 1, `the eye moves from under the pointer by ${await evaluate(eyeTop) - top}`);
  await opened1('by a press');
  await by.mouse('g-eye');
  await closed('after a second press');
  await by.key('g-eye');
  await opened1('by a key');
  // the same value in another place, which only the net covers: here in the place of a port
  await evaluate(`(window.px = { socks_port: P.password }, tell('mg://service', { up: true }), t.rest(80))`);
  const port = `t.$('.sx-row.ad .g-server-connection').closest('.sx-row').querySelector('.mo').textContent`;
  is(await evaluate(port) === `${DOTS}:${DOTS}` && await evaluate(pwd) === word, `the open password is in another place too: ${await evaluate(port)}`);
  await evaluate(`(window.px = {}, tell('mg://service', { up: true }), t.rest(80))`);
  await by.mouse('g-refresh');
  await until('the new password', `${pwd} === ${Q(word + ' two')}`);
  await opened1('after "New"', word + ' two');
  await evaluate(`(window.px = {}, tell('mg://service', { up: true }), t.rest(80))`);
  // the QR code and the password: one does not open the other
  const section = (i) => `t.press('.sx-nav .sx-ni', ${i})`, back = `${section(6)}.then(() => t.until('the proxy', () => t.$('.sx-row.ad .g-key')))`;
  const toCode = `${section(1)}.then(() => t.until('the row', () => t.$('.sx-pg .sx-row rect'))).then((e) => e.closest('.sx-row').querySelector('.lsb').click()).then(() => t.until('the sheet', () => t.$('.sheet.ex-qr')))`;
  await act(toCode);
  await hides1('after the password was opened');
  await settled();
  await click(...await evaluate(`t.at('.ex-qh button')`));
  await opened('in Settings');
  await act(`t.press('.ex-qr .back').then(() => ${back})`);
  await closed('after the QR code was opened');
  is(!Q(await evaluate(`[shell.map(([c, a]) => [c, { ...a, rgba: 0 }]), calls, said]`)).includes(word), 'the password went to Windows, to the service or to the console');
  await by.mouse('g-eye');
  await shut('the mode is put off over an open one', `(t.flip(), ${pwd})`);
  for (const [order, query] of [['Settings came first', settings], ['another screen came first', main]]) {
    await load(query, false, `sessionStorage.setItem('mg.sec', 'proxy');`);
    if (query === main) await act(`t.until('Home', () => t.$('.subsel')).then(() => t.go('Settings', '.sx-nav'))`);
    await act(`t.until('the proxy', () => t.$('.sx-row.ad .g-key'))`);
    await shut(`${order}, the mode is off and nobody asked`);
    is(await copy('g-key') === word, `${order}: with the mode off a password that is not shown is not copied`);
    await act(`t.press('${eye}')`);
    is(await evaluate(pwd) === word && await copy('g-key') === word, `${order}: with the mode off the password is not shown, or not copied`);
    await shut(`${order}, the mode is put on`, `(shell.length = 0, t.flip(), ${pwd})`);
    await closed(`${order}, the mode is on over an open password`);
    await by.mouse('g-eye');
    await opened1(`${order}, by its own eye`);
    await shut(`${order}, the mode is put off`, `(t.flip(), ${pwd})`);
    await shut(`${order}, the mode is off again`, `t.rest(60).then(() => ${pwd})`);
    await shut(`${order}, the mode is put on anew`, `(t.flip(), ${pwd})`);
    await shut(`${order}, the mode is off for the third time`, `(t.flip(), t.rest(60).then(() => ${pwd}))`);
    is(await evaluate(`!t.$('.sx-row.ad small') && !t.$('.sx-row.ad [aria-disabled=true]')`), `${order}: the row still says that it is hidden`);
    await act(`t.press('${eye}')`);
    is(await evaluate(pwd) === word && await copy('g-key') === word, `${order}: the password is not shown again, or not copied`);
    await shut(`${order}, the mode is put on and off at once`, `(t.flip(), t.flip(), ${pwd})`);
    // the mode is put on and off while the person is in another section
    await act(`t.press('${eye}')`);
    is(await evaluate(pwd) === word, `${order}: the password is not shown before the person goes to another section`);
    await act(`${section(3)}.then(() => { shell.length = 0; t.flip(); }).then(() => ${back})`);
    await closed(`${order}, the mode was put on in another section`);
    await by.mouse('g-eye');
    await act(`${section(3)}.then(() => t.flip()).then(() => ${back})`);
    await shut(`${order}, the mode was put off in another section`);
  }

  // Every way of leaving a secret that is open, and of coming back to where it was: it is hidden, with nobody pressing anything
  const toMain = `t.go('Main', '.subsel')`, toSettings = `t.go('Settings', '.sx-nav')`, choose = (i) => `t.subs().then(() => t.press('.subpop .so-b', ${i}))`, light = `${section(3)}.then(() => t.press('.pick [role=radio]', 1))`;
  const elsewhere = (i) => `(localStorage.setItem('sub', '${i}'), dispatchEvent(new StorageEvent('storage', { key: 'sub' })), t.rest(40))`; // chosen in another window
  const gone = (event) => `Promise.resolve(tell('tauri://${event}')).then(() => t.rest(40)).then(() => { dispatchEvent(new Event('focus')); document.dispatchEvent(new Event('visibilitychange')); return t.rest(40); })`;
  const SECRETS = {
    password: { own: 6, back, open: () => by.mouse('g-eye'), seen: `(${pwd}) === P.password`, hidden: `/^•+$/.test(${pwd})` },
    'QR code': { own: 1, back: toCode, open: async () => { await settled(); await click(...await evaluate(`t.at('.ex-qh button')`)); }, seen: `!!(${code})`, hidden: `!t.$('.ex-q') && !!t.$('.ex-qh')`, away: `!t.$('.ex-qr') && !document.documentElement.outerHTML.includes(window.drawn)` },
  };
  for (const [name, s] of Object.entries(SECRETS)) {
    const show = async (how) => { await s.open(); if (await until(`the ${name}, ${how}`, s.seen)) await evaluate(`window.drawn = (${code}).slice(0, 200)`); };
    const again = async (how) => {
      if (s.away) is(await evaluate(s.away), `the ${name} is on the page after ${how}`);
      await act(s.back);
      is(await evaluate(s.hidden) && await isOn(), `the ${name} is open, with nobody asking for it, after ${how}`);
      none(await evaluate('look()'), `the ${name} was open, then came ${how}: the screen shows`);
    };
    await load(settings, true);
    await act(`t.until('Settings', () => t.$('.sx-nav')).then(() => ${s.back})`);
    for (const [how, out] of [...Array.from({ length: 8 }, (_, i) => [`the section ${i + 1} of Settings`, section(i)]).filter((_, i) => i !== s.own), ['another screen', `${toMain}.then(() => ${toSettings})`],
      ['another subscription and the first one again', `${toMain}.then(() => ${choose(1)}).then(() => ${choose(0)}).then(() => ${toSettings})`], ['another subscription and the first one again, in the quick panel', `${elsewhere('u2')}.then(() => ${elsewhere('u1')})`],
      ['the other theme', light], ['the window being minimized and shown', gone('resize')], ['the window being hidden and shown', gone('close-requested')], ...(s.own === 1 ? [['its window being closed', `t.press('.ex-qr .back')`]] : [])]) {
      await show(`before ${how}`);
      await act(out);
      await again(how);
    }
    // the proxy is switched off with its password open: the rows stay on the page, out of sight, and come back with the proxy
    if (s.own === 6) {
      const turn = (on) => `(window.px = { on: ${on} }, t.$('.sw[aria-label="Локальный прокси"]').click(), t.until('the proxy, ${on}', () => t.$('.sx-uses').classList.contains('hide') === ${on}).then(() => t.rest(40)))`;
      await show('before the proxy is switched off');
      await act(turn(false));
      is(await evaluate(s.hidden), 'the password is open while the proxy is off');
      none(await evaluate('look()'), 'the password was open, then the proxy was switched off: the page has');
      await act(turn(true));
      await again('the proxy being switched off and on');
    }
    // another language: the page is loaded anew
    await load('?screen=Settings', true, `localStorage.setItem('lang', 'ru');`);
    await act(`t.until('Settings', () => t.$('.sx-nav')).then(() => ${s.back})`);
    await show('before another language');
    await act(`${section(3)}.then(() => t.press('.sx-row.lng .lsb')).then(() => t.until('the languages', () => t.$('.sx-pop [role=option]')))`);
    await evaluate(`(window.before = 1, setTimeout(() => t.$('.sx-pop [role=option]').click(), 30), 0)`);
    for (let i = 0; i < 100 && !await evaluate(`!window.before && !!window.t?.$('.sx-nav')`).catch(() => false); i++) await new Promise((f) => setTimeout(f, 50));
    is(await evaluate(`!window.before && document.documentElement.lang === 'en'`), 'the language is not another one');
    await evaluate(`window.drawn = '?'.repeat(9)`);
    await again('another language');
  }

  const summary = async (on) => { await load('?screen=Diag&lang=ru', on); await act(`t.until('the results', () => t.$$('.dres .dr-b').length > 5).then(() => t.press('.dg-l .g-copy').catch(() => {}))`); await evaluate(`t.$('.dg-l .g-copy')?.closest('button').click()`); await until('the summary', 'copied.length > 0'); return evaluate(`({ text: copied.at(-1), shows: within(copied.at(-1)) })`); };
  const real = await summary(false), dotted = await summary(true);
  // the summary after both secrets were opened, in the same life of the page
  await load(settings, true, `sessionStorage.setItem('mg.sec', 'proxy');`);
  await act(`t.until('the proxy', () => t.$('.sx-row.ad .g-key'))`);
  await by.mouse('g-eye');
  await opened1('before the summary');
  await act(`t.go('Diag', '.dres, .ck').then(() => t.until('the results', () => t.$$('.dres .dr-b').length > 5))`);
  await evaluate(`(copied.length = 0, t.$('.dg-l .g-copy').closest('button').click())`);
  await until('the summary after the password', 'copied.length > 0');
  none(await evaluate(`within(copied.at(-1))`), 'the summary after the password was opened has');
  is(real.shows.length > 0, 'the summary has nothing of the person with the mode off');
  none(dotted.shows, 'the summary has');
  is(dotted.text.includes(DOTS), 'the summary has no dots');
  if (process.env.MG_SUMMARY) writeFileSync(process.env.MG_SUMMARY, dotted.text); // to look at

  // the fields for a link, the one that says where a site goes and the notes to support: a text is seen while the person is in the field, and what is sent is the text
  const diag = '?screen=Diag&lang=ru', ask = ASK;
  const fields = [[main, `sessionStorage.setItem('mg.add', '1');`, '.onb-in input', async () => {}, `t.press('.onb-go')`, 'subs.preview', (p) => p.text],
    ['?screen=Routes&lang=ru', '', '.lcard .add-in input', () => act(`t.until('the sets', () => t.$('.lcard .tile')).then(() => t.press('.lcard .lsb', 1)).then(() => t.until('the lists', () => t.$('.lcard .add-in .g-link')))`), `t.press('.lcard .add-in + .addb')`, 'routes.set', (p) => Q(p)],
    // it asks by itself, a little after the last letter: the person may have left the field by then
    ['?screen=Routes&lang=ru', '', '.chk-in input', () => act(`t.until('the sets', () => t.$('.lcard .tile'))`), `(f => { f.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true })); f.dispatchEvent(new Event('input', { bubbles: true })); f.blur(); })(t.$('.chk-in input'))`, 'routes.check', (p) => p.site],
    // the lines are made anew once a part is ticked off: the note is one of them
    [diag, '', '.sheet.aw .ta textarea', () => act(ask), `t.press('.aw-in').then(() => t.until('the parts', () => t.$('.aw-p button'))).then(() => t.press('.aw-p button'))`, 'debug.preview', (p) => p.note],
    // "Add a site": on Routes, on "Bypass" and among its exceptions. The name of the site goes out, as the service takes it
    ['?screen=Routes&lang=ru', '', '.lcard .add-in input', () => act(`t.until('the sets', () => t.$('.lcard .tile')).then(() => t.press('.lcard [role=tab]', 2)).then(() => t.until('the sites', () => t.$('.lcard .add-in .g-internet')))`), `t.press('.lcard .add-in + .addb')`, 'routes.set', (p) => Q(p), 'typed.example.com'],
    ...[['g-internet', 1], ['g-search', 2]].map(([g, tab]) => [main, '', '.bp-card .add-in input', () => act(`t.until('Home', () => t.$('.subsel')).then(() => t.go('Bypass', '.bp-st')).then(() => t.go('RoutesBypass', '.bp-card')).then(() => t.press('.bp-card [role=tablist] [role=tab]', ${tab})).then(() => t.until('the field', () => t.$('.bp-card .add-in .${g}')))`), `t.press('.bp-card .add-in + .addb')`, 'routes.set', (p) => Q(p), 'typed.example.com']),
    [diag, '', '.sheet .ta textarea', () => act(`t.until('the results', () => t.$$('.dres .dr-b').length > 5).then(() => list(subs.map((u) => (u.debug ? { ...u, debug: { intake: true, unasked: true } } : u)))).then(() => t.until('the help', () => t.$('.dg-l .help .lsb'))).then(() => t.press('.dg-l .help .lsb'))`),
      `t.press('.sheet .part')`, 'debug.preview', (p) => p.note]];
  for (const [query, before, field, reach, go, method, sent, goes] of fields) {
    const LINK = 'https://typed.example.com/zqtyped.lst', at = `the field ${field}`;
    const value = () => evaluate(`t.$(${Q(field)}).value`), says = async (what, want) => { const v = await value(); is(v === want, `${at}, ${what}: ${v}`); };
    await load(query, true, before);
    await reach();
    await act(`t.until('the field', () => t.$(${Q(field)}))`);
    await click(...await evaluate(`t.at(${Q(field)})`));
    await write(LINK);
    await says('typed', LINK);
    await key('Tab');
    await says('left', DOTS);
    is(await evaluate(`t.$(${Q(field)}).getAttribute('aria-description') === ${Q(SAID.ru)}`), `${at} does not say that it is hidden`);
    await key('Tab', 'Tab', 8);
    await says('entered by Tab', LINK);
    await key(...HIDE);
    await key(...HIDE);
    await says('the mode is put on', DOTS);
    await key('ArrowLeft');
    await says('the cursor is moved', LINK);
    await evaluate(`document.activeElement.blur()`);
    await act(`t.$(${Q(field)}).focus()`);
    await says('the window puts the cursor there', DOTS);
    await click(...await evaluate(`t.at(${Q(field)})`));
    await says('pressed', LINK);
    await evaluate(`(document.activeElement.blur(), t.$(${Q(field)}).focus(), calls.length = 0)`);
    await act(go);
    await until(`${at}: the request`, `calls.some(([m]) => m === ${Q(method)})`);
    is((await asked(method)).some((p) => sent(p).includes(goes ?? LINK)), `${at} sends ${Q(await asked(method))}`);
    is(!Q(await evaluate('calls')).includes('••'), `${at}: dots went to the service`);
    // a site that was taken leaves an empty field, of which nothing is said
    if (goes) is(await evaluate(`(f => f.value + (f.getAttribute('aria-description') ?? ''))(t.$(${Q(field)}))`) === '', `${at} is not empty once the site is taken`);
  }
  // The mode is put on while the person is in the field: what they copy or cut then is the text, never the dots, and none of it is lost. All of
  // it is marked, a part of the dots (which is a part of nothing), or none. By the keys, by the older ones, and as the menu of the mouse does it. The
  // clipboard is this browser's own, not the one of Windows
  const aside = async (has, ...press) => { // a field of the check's own
    await evaluate(`(() => { const e = document.createElement('textarea'); e.id = 'own'; e.value = ${Q(has)}; (t.$('.sheet') ?? document.body).append(e); e.focus(); e.select(); })()`);
    await key(...press);
    return evaluate(`(() => { const e = document.getElementById('own'), x = e.value; e.remove(); return x; })()`);
  };
  const menu2 = (what) => () => key('Unidentified', 'Unidentified', 0, { windowsVirtualKeyCode: 0, commands: [what] });
  for (const [query, before, field, reach] of [fields[0], fields[3]]) for (const [how, takes, cuts] of [
    ['Ctrl+C', () => key('KeyC', 'c', 2), false], ['Ctrl+Insert', () => key('Insert', 'Insert', 2), false], ['"Copy" of the menu', menu2('copy'), false],
    ['Ctrl+X', () => key('KeyX', 'x', 2), true], ['Shift+Delete', () => key('Delete', 'Delete', 8), true], ['"Cut" of the menu', menu2('cut'), true],
  ]) for (const marked of ['all', 'a part', 'none']) {
    if (query !== main && marked !== 'all') continue; // the note is a field of the same kind
    const TEXT = 'https://typed.example.com/zqtyped', at = `the field ${field}, ${how}, ${marked} of it marked`, value = () => evaluate(`t.$(${Q(field)}).value`);
    await load(query, true, before);
    await reach();
    await act(`t.until('the field', () => t.$(${Q(field)}))`);
    await aside('before', 'KeyC', 'c', 2);
    await click(...await evaluate(`t.at(${Q(field)})`));
    await write(TEXT);
    await key(...HIDE);
    await key(...HIDE);
    is(await value() === DOTS, `${at}: it has ${await value()} before that`);
    if (marked === 'all') await key('KeyA', 'a', 2); else await evaluate(`t.$(${Q(field)}).setSelectionRange(2, ${marked === 'none' ? 2 : 5})`);
    await takes();
    const now = await value(), gone = cuts && marked === 'all', clip = await aside('', 'KeyV', 'v', 2);
    is(now === (gone ? '' : DOTS), `${at}: the field has "${now}"`);
    is(clip === (marked === 'all' ? TEXT : 'before'), `${at}: the clipboard has "${clip}"`);
    await evaluate(`t.$(${Q(field)}).focus()`);
    if (gone) { await key('KeyZ', 'z', 2); is(await value() === TEXT, `${at}: taken back, it is "${await value()}"`); }
    else { await key('End'); is(await value() === TEXT, `${at}: then it is "${await value()}"`); }
  }
  // the mode is put on and off while a note to support is written, by the same hands: the window stays, the cursor and what is ticked too, and all of
  // the note goes out. Also when the mode was on before the window was opened, and the note is finished and sent with it on
  const typeIt = async (s) => { for (const c of s) await key('Unidentified', c, 0, { text: c, windowsVirtualKeyCode: 0 }); };
  for (const [what, reach, box, parts, go] of [
    ['the window that support asks for', `${ASK}.then(() => t.press('.aw-in')).then(() => t.until('the parts', () => t.$('.aw-p button')))`, '.sheet.aw textarea', '.aw-p button', '.aw-a .addb'],
    ['the window for help', HELP, '.sheet .ta textarea', '.sheet .part', '.sh-f .addb']]) for (const before of [false, true]) {
    const at = `${what}, the mode was ${before ? 'on' : 'off'}`, FIRST1 = 'Не грузит zqtyped, ', MORE = 'и всё тут';
    const state = async (when, want) => {
      const x = await evaluate(`t.rest(60).then(() => ({ text: t.$(${Q(box)})?.value, here: document.activeElement === t.$(${Q(box)}), ticked: t.$$(${Q(parts)}).map((e) => e.getAttribute('aria-checked')).join() }))`);
      is(Q(x) === Q({ text: want, here: true, ticked: 'true,false,true' }), `${at}: ${when}: ${Q(x)}, not ${want}`);
    };
    await load(diag, before);
    await act(reach);
    await click(...await evaluate(`t.at(${Q(parts)}, 1)`));
    await click(...await evaluate(`t.at(${Q(box)})`));
    await typeIt(FIRST1);
    await state('written', FIRST1);
    for (const on of before ? [false, true] : [true, false]) { await key(...HIDE); await state(on ? 'the mode is put on' : 'the mode is put off', on ? DOTS : FIRST1); }
    await typeIt(MORE);
    await state('written on', FIRST1 + MORE);
    // "Send" shows the lines first where they have not been seen
    for (let i = 0; i < 2 && !(await asked('debug.send')).length; i++) { await click(...await evaluate(`t.at(${Q(go)})`)); await act('t.rest(150)'); }
    const last = (await asked('debug.preview')).at(-1);
    is((await asked('debug.send')).length === 1 && last?.note === FIRST1 + MORE && last.parts.length === 2 && !last.parts.includes('checks'), `${at}: it was sent ${(await asked('debug.send')).length} times, and what went out is ${Q(last)}`);
  }
  // the searches: once the person has left there are dots, and the list stays as the text has it, not as the dots would. "rows": what it narrows
  const searches = [['the servers', main, `t.until('the servers', () => t.$$('.list .r').length > 5)`, '.srow .search input', '.list div.r', 'zqserver4'],
    ['the programs', '?screen=Routes&lang=ru', `t.until('the sets', () => t.$('.lcard .tile')).then(() => t.press('.lcard [role=tab]', 1)).then(() => t.until('the programs', () => t.$('.grid.apps > .tile')))`, '.lc-s input', '.grid.apps > .tile', 'zqapp2'],
    ['the catalogue of "Bypass"', main, `t.until('Home', () => t.$('.subsel')).then(() => t.go('Bypass', '.bp-st')).then(() => t.go('RoutesBypass', '.bp-card'))`, '.lc-s input', '.bp-card .grid > .tile', 'youtub'],
    ['the collections', '?screen=Routes&lang=ru', `t.until('the sets', () => t.$('.lcard .tile'))`, '.lc-s input', '', 'zqtyped'],
    ['the log', diag, `t.until('the results', () => t.$$('.dres .dr-b').length > 5).then(() => t.press('.dg-r [role=tab]', 1)).then(() => t.until('the log', () => t.$$('.lgl').length === 3))`, '.lgs input', '', 'zqtyped']];
  for (const [what, query, reach, field, rows, typed] of searches) {
    await load(query, true);
    await act(reach);
    await act(`t.until('the field of ${what}', () => t.$(${Q(field)}))`);
    let one = ''; // the row that is left: the same one all along, but for its response time, which may come in between
    const is2 = async (when, value, n) => {
      const [v, r] = await evaluate(`[t.$(${Q(field)}).value, ${rows ? `t.$$(${Q(rows)}).map((x) => { const row = x.cloneNode(true); row.querySelector('.sig')?.remove(); return row.textContent; })` : '[]'}]`);
      one ||= r[0];
      is(v === value && (!rows || (n ? r.length === 1 && r[0] === one : !r.length)), `the search of ${what}, ${when}: ${v}, ${r.length} rows: ${r[0]}`);
    };
    const all = rows ? await evaluate(`t.$$(${Q(rows)}).length`) : 0;
    await click(...await evaluate(`t.at(${Q(field)})`));
    await write(typed);
    await is2('typed', typed, 1);
    await key('Tab');
    await act('t.rest(60)');
    await is2('left', DOTS, 1);
    await evaluate(`void t.$(${Q(field)}).dispatchEvent(new Event('input', { bubbles: true }))`);
    await is2('left, and it is told of a change that is none', DOTS, 1);
    none(await evaluate('look()'), `the search of ${what}, left`);
    await click(...await evaluate(`t.at(${Q(field)})`));
    await key('End');
    await write('qq');
    await is2('typed on', typed + 'qq', 0);
    await key('Tab');
    await is2('left again', DOTS, 0);
    await act(`t.type(${Q(field)}, '')`);
    if (rows) is(await evaluate(`t.$$(${Q(rows)}).length`) === all, `the search of ${what}: emptied, it does not show all ${all}`);
  }
  // the note is a draft: it is there when the window for support is opened again, and hidden there too
  await load(diag, true);
  await act(ask);
  await act(`t.type('.sheet.aw textarea', 'Zqdraft wrote this').then(() => { document.activeElement.blur(); document.querySelector('.sheet.aw').focus(); }).then(() => t.esc()).then(() => t.until('it is shut', () => !t.$('.sheet.aw')))`);
  await act(ask);
  is(await evaluate(`t.$('.sheet.aw textarea').value`) === DOTS, 'the draft of the note shows in the window that is opened again');
  await key(...HIDE);
  is(await evaluate(`t.$('.sheet.aw textarea').value`) === 'Zqdraft wrote this', 'the draft of the note is lost');
  // the link that waits in the clipboard is put there by the window
  await load(main, true, `sessionStorage.setItem('mg.add', '1');`);
  await evaluate(`window.hold = 'subs.preview'`);
  await act(`t.press('.clip')`);
  await until('the request for the link of the clipboard', `calls.some(([m]) => m === 'subs.preview')`);
  is((await asked('subs.preview'))[0]?.text === 'https://zqnewhost.example/clip', 'the link of the clipboard is not the one that is sent');
  none(await evaluate('look()'), 'the link of the clipboard shows');
  await key(...HIDE);
  is(await evaluate(`within(t.$('.sheet').textContent).length > 0`), 'the link of the clipboard does not show with the mode off');
  // whatever is typed, dots do not go out
  await load(main, true, `sessionStorage.setItem('mg.add', '1');`);
  await act(`t.type(t.field, 'https://' + ${Q(DOTS)} + '.example.com/').then(() => t.press('.onb-go')).then(() => t.rest(100))`);
  is((await asked('subs.preview')).length === 0, 'dots went to the service as a link');
});
assert.deepEqual(wrong, []);
console.log(`ok (${Math.round((Date.now() - began) / 1000)} s)`);
