// What this checks: Settings, Connection, the protocol list. Each choice goes to the service as the protocol it stands
// for, and is the one on the list when the screen is opened again (in every language) and after a new start. The list offers what the
// subscription has, and all while its servers are not known; a saved choice stays. Home's card about such a choice leads to the list. While the
// VPN is on over another protocol, a line under the list's description says when the new one takes effect, and only when that is true. In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-protocol.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

const WIRE = { auto: 'auto', h2: 'hysteria2', awg: 'awg', vless: 'vless', tt: 'trusttunnel', mist: 'mist' };

// the service: it keeps its settings and subscriptions over a reload of the page
const service = () => {
  if (location.protocol !== 'http:') return;
  const kept = () => JSON.parse(localStorage.getItem('service') ?? '{"kill_switch":"off","lan":true,"protocol":"auto","game":false,"autoconnect":false}');
  const subs = () => { const s = JSON.parse(localStorage.getItem('subs')); if (!s) throw { code: 'service_error' }; return { subs: s }; };
  window.sent = []; window.late = []; // late: answers that are held back, of the methods that localStorage names
  const handlers = [], heard = {};
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  const rpc = {
    'settings.get': kept, 'subs.list': subs, status: () => JSON.parse(localStorage.getItem('status')) ?? { state: 'off', server: 'auto' },
    'settings.set': (patch) => { window.sent.push(patch); const now = { ...kept(), ...patch }; localStorage.setItem('service', JSON.stringify(now)); return now; },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return 0; }
      if (cmd !== 'rpc') return null;
      if (!rpc[a.method]) throw { code: 'unknown_method' };
      if (localStorage.getItem('late')?.split(' ').includes(a.method)) return new Promise((yes) => window.late.push((x) => yes(x ?? rpc[a.method](a.params))));
      return rpc[a.method](a.params);
    },
  };
};
// in the page
const tools = () => {
  const until = async (what, found) => { for (let i = 0; i < 100; i++) { const x = found(); if (x) return x; await new Promise((r) => setTimeout(r, 50)); } throw new Error('not on the screen: ' + what); };
  const list = () => document.querySelector('select.pr-sel');
  const go = (screen) => window.dispatchEvent(new CustomEvent('mg-nav', { detail: screen }));
  window.t = {
    // what is on the list: want as soon as it is that, or what is there instead after 5 s
    options: async (want) => {
      const now = () => [...(list()?.options ?? [])].filter((o) => !o.hidden).map((o) => o.value).join(' ');
      await until('the list', list); await until(want, () => now() === want).catch(() => {}); return now();
    },
    // the button of Home's card is pressed: whether the list is seen whole then, and has the focus
    card: async () => {
      (await until('the card', () => document.querySelector('.fw-b button.cta'))).click();
      const at = (await until('the list', list)).getBoundingClientRect(), under = document.elementFromPoint(at.x + at.width / 2, at.bottom - 4);
      return { seen: at.top >= 0 && at.bottom <= innerHeight && under === list(), focus: document.activeElement === list() };
    },
    // the line about the new protocol, as it is seen: want as soon as it is that, or what is there instead after 5 s
    hint: async (want) => {
      const now = () => { const line = document.querySelector('.sx-rt .pr-n'); return line?.checkVisibility() && line.closest('[role=status]') ? line.textContent : ''; };
      await until('the list', list); if (want) await until(want, () => now() === want).catch(() => {}); return now();
    },
    // of the subscriptions, the answer has come and is on the screen
    told: async () => { await window.t.shown(); await new Promise((r) => setTimeout(r, 300)); },
    pick: async (key) => {
      const s = await until('the list', list);
      window.sent.length = 0;
      s.value = key; s.dispatchEvent(new Event('change', { bubbles: true }));
      const shown = await window.t.shown(key);
      return { sent: window.sent, shown };
    },
    again: async (key) => { go('Main'); await until('Home', () => !list()); go('Settings'); return window.t.shown(key); },
    // the choice on the list: key as soon as it is there, or what is there instead after 5 s
    shown: async (key) => { await until('the list', list); if (key) await until(key, () => list()?.value === key).catch(() => {}); return list()?.value; },
  };
};

// a subscription with one path of each protocol
const sub = (id, protocols, more = {}) => ({ id, name: id, managed: true, expire_unix: 0, updated_unix: 1, upload: 0, download: 0, total: 0, servers: protocols.map((protocol) => ({ id: `${id}-${protocol}`, name: protocol, protocol })), ...more });
const whitelist = { id: 'w', name: 'W', protocol: 'vless', purpose: 'whitelist' };
const ALL = 'auto h2 awg vless tt';
const OFFERED = [
  // what is so, the subscriptions, the one chosen on Home, the saved protocol, what the list offers
  ['a subscription with two protocols', [sub('a', ['hysteria2', 'vless'])], 'a', 'auto', 'auto h2 vless'],
  ['a saved protocol that the subscription has no more', [sub('a', ['hysteria2'])], 'a', 'awg', 'auto h2 awg'],
  ['a saved Mist that the subscription has no more', [sub('a', ['hysteria2'])], 'a', 'mist', 'auto h2 mist'],
  ['the path for allowlists', [sub('a', [], { servers: [...sub('a', ['awg']).servers, whitelist] })], 'a', 'auto', 'auto awg'],
  ['the other subscription has more', [sub('a', ['hysteria2', 'awg', 'mist']), sub('b', ['trusttunnel'])], 'b', 'auto', 'auto tt'],
  ['a subscription without servers', [sub('a', [])], 'a', 'auto', ALL],
  ['no subscription', [], '', 'auto', ALL],
  ['the subscriptions are not read', null, '', 'auto', ALL],
];
// the line about the new protocol. Shown: the VPN is on over Hysteria2, AmneziaWG is saved and in the subscription, Auto chooses the server
const HINT = { en: 'The new protocol takes effect the next time you connect', ru: 'Новый протокол заработает при следующем подключении', tr: 'Yeni protokol bir sonraki bağlantıda devreye girer', zh: '新协议将在下次连接时生效', fa: 'پروتکل تازه از اتصال بعدی به کار می‌افتد' };
const on = (more = {}) => ({ state: 'connected', server: 'a', server_id: 'a-hysteria2', protocol: 'hysteria2', route: 'vpn', error: '', step: '', since_unix: 1, ...more });
const settings = (protocol) => ({ kill_switch: 'off', lan: true, protocol, game: false, autoconnect: false });
const both = [sub('a', ['hysteria2', 'awg'])];
const tell = (event, payload) => `window.tell(${JSON.stringify(event)}, ${JSON.stringify(payload)})`;
const choose = (id) => `localStorage.setItem('server', ${JSON.stringify(id)}); window.dispatchEvent(new StorageEvent('storage', { key: 'server' }))`; // as the tray's panel does
const TURNS = [
  // what changes while the line is there and takes it away, and what brings it back
  ['the VPN is off', tell('mg://status', on({ state: 'off', server: '', protocol: '' })), tell('mg://status', on())],
  ['connecting', tell('mg://status', on({ state: 'connecting' })), tell('mg://status', on())],
  ['reconnecting', tell('mg://status', on({ state: 'reconnecting' })), tell('mg://status', on())],
  ['the bypass', tell('mg://status', on({ route: 'bypass' })), tell('mg://status', on())],
  ['connected over it', tell('mg://status', on({ protocol: 'awg' })), tell('mg://status', on())],
  ['a status without a protocol', tell('mg://status', on({ protocol: '' })), tell('mg://status', on())],
  ['the path for allowlists', tell('mg://status', on({ purpose: 'whitelist' })), tell('mg://status', on())],
  ['the service is gone', tell('mg://service', { up: false }), tell('mg://status', on())],
  ['Auto is saved', tell('mg://settings', settings('auto')), tell('mg://settings', settings('awg'))],
  ['the protocol in use is saved', tell('mg://settings', settings('hysteria2')), tell('mg://settings', settings('awg'))],
  ['a server is chosen', choose('a-hysteria2'), choose('auto')],
  ['the subscription has it no more', tell('mg://subs', { subs: [sub('a', ['hysteria2'])] }), tell('mg://subs', { subs: both })],
  ['only the path for allowlists has it', tell('mg://subs', { subs: [sub('a', [], { servers: [...sub('a', ['hysteria2']).servers, { ...whitelist, protocol: 'awg' }] })] }), tell('mg://subs', { subs: both })],
];

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
  const page = (call) => evaluate(`window.t.${call}`);
  const start = async (lang, subs, chosen, protocol) => {
    await evaluate(`localStorage.clear(); localStorage.setItem('subs', ${JSON.stringify(JSON.stringify(subs))}); localStorage.setItem('sub', ${JSON.stringify(chosen)}); localStorage.setItem('service', ${JSON.stringify(JSON.stringify({ kill_switch: 'off', lan: true, protocol, game: false, autoconnect: false }))})`);
    await open(`?screen=Settings&lang=${lang}`);
  };
  await open('');
  for (const lang of ['en', 'ru', 'tr', 'zh', 'fa']) {
    await start(lang, [sub('a', Object.values(WIRE).slice(1))], 'a', 'auto');
    assert.equal(await page(`options('${ALL} mist')`), ALL + ' mist', `${lang}: what the list offers`);
    for (const key of ['h2', 'awg', 'vless', 'tt', 'mist', 'auto']) { // from "auto", and back to it
      assert.deepEqual(await page(`pick('${key}')`), { sent: [{ protocol: WIRE[key] }], shown: key }, `${lang}: "${key}" is chosen`);
      assert.equal(await page(`again('${key}')`), key, `${lang}: "${key}", the screen is opened again`);
      if (lang !== 'en') continue; // the start is the same code in every language
      await open(`?screen=Settings&lang=${lang}`);
      assert.equal(await page(`shown('${key}')`), key, `"${key}", after a new start`);
    }
    for (const [name, subs, chosen, protocol, offered] of lang === 'en' ? OFFERED : OFFERED.slice(0, 2)) { // the rest is the same code in every language
      await start(lang, subs, chosen, protocol);
      if (offered === ALL) await page('told()'); // it is so before the answer too
      assert.equal(await page(`options('${offered}')`), offered, `${lang}: ${name}`);
      const saved = Object.keys(WIRE).find((k) => WIRE[k] === protocol);
      assert.equal(await page(`shown('${saved}')`), saved, `${lang}: ${name}, the saved choice`);
    }
  }
  // ---- the line about the new protocol
  const connected = async (lang, late = '') => {
    await start(lang, both, 'a', 'awg');
    await evaluate(`localStorage.setItem('status', ${JSON.stringify(JSON.stringify(on()))}); localStorage.setItem('late', ${JSON.stringify(late)})`);
    await open(`?screen=Settings&lang=${lang}`);
  };
  for (const [lang, line] of Object.entries(HINT)) {
    await connected(lang);
    assert.equal(await page(`hint(${JSON.stringify(line)})`), line, `${lang}: the VPN is on over another protocol`);
  }
  await connected('en');
  await page(`hint(${JSON.stringify(HINT.en)})`);
  for (const [name, away, back] of TURNS) {
    await evaluate(away);
    await page('told()');
    assert.equal(await page('hint()'), '', `the line about the new protocol, ${name}`);
    await evaluate(back);
    assert.equal(await page(`hint(${JSON.stringify(HINT.en)})`), HINT.en, `after "${name}" the line is not back`);
  }
  await page("pick('h2')");
  assert.equal(await page('hint()'), '', 'the protocol in use is chosen again, and the line stays');
  await page("pick('awg')");
  assert.equal(await page(`hint(${JSON.stringify(HINT.en)})`), HINT.en, 'another protocol is chosen, and nothing is said');
  for (const method of ['status', 'settings.get', 'subs.list']) { // nothing before the service has answered
    await connected('en', method);
    await page('told()');
    assert.equal(await page('hint()'), '', `the line is there before the answer to ${method}`);
    await evaluate('window.late.forEach((yes) => yes())');
    assert.equal(await page(`hint(${JSON.stringify(HINT.en)})`), HINT.en, `no line after the answer to ${method}`);
  }
  // the answer about the subscriptions comes after an event that has told of newer ones
  await start('en', [], 'a', 'auto');
  await evaluate("localStorage.setItem('late', 'subs.list')");
  await open('?screen=Settings&lang=en');
  await page(`options('${ALL}')`);
  await evaluate(`window.tell('mg://subs', ${JSON.stringify({ subs: [sub('a', ['awg'])] })}); window.late.forEach((yes) => yes(${JSON.stringify({ subs: [sub('a', ['hysteria2'])] })}))`);
  await page('told()');
  assert.equal(await page("options('auto awg')"), 'auto awg', 'a late answer has put the old subscriptions back');
  // Settings was opened while the service was away: the subscriptions are asked for once it is back
  await start('en', null, 'a', 'auto');
  assert.equal(await page(`options('${ALL}')`), ALL);
  await page('told()');
  await evaluate(`localStorage.setItem('subs', ${JSON.stringify(JSON.stringify([sub('a', ['hysteria2'])]))}); window.tell('mg://service', { up: true })`);
  assert.equal(await page("options('auto h2')"), 'auto h2', 'the service is back, and the list is not asked for');
  // Home's card: the button leads to the list, which is below the edge of the window otherwise
  await start('en', [sub('a', ['hysteria2'])], 'a', 'awg');
  await evaluate(`localStorage.setItem('status', ${JSON.stringify(JSON.stringify({ state: 'error', error: 'no_subscription', server: 'auto', protocol: 'auto', step: '', since_unix: 1 }))})`);
  await open('?screen=Main&lang=en');
  assert.deepEqual(await page('card()'), { seen: true, focus: true }, 'the button of the card does not lead to the list');
  // a choice that the subscription has no more is gone from the list once another is made
  await start('en', [sub('a', ['hysteria2'])], 'a', 'awg');
  assert.equal(await page("options('auto h2 awg')"), 'auto h2 awg');
  await page("pick('auto')");
  assert.equal(await page("options('auto h2')"), 'auto h2', 'the old choice is still offered');
}, `(${service})();(${tools})();`);
console.log('the protocol list: every choice reaches the service and is there again, only what the subscription has is offered, and a line says when a new one takes effect, in 5 languages');
process.exit(0); // the page's socket is still open
