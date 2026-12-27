// What this checks: Settings, Connection, the protocol list. Each choice goes to the service as the protocol it stands
// for, and is the one on the list when the screen is opened again (in every language) and after a new start. The list offers what the
// subscription has, and all while its servers are not known; a saved choice stays. Home's card about such a choice leads to the list. In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-protocol.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

const WIRE = { auto: 'auto', h2: 'hysteria2', awg: 'awg', vless: 'vless', tt: 'trusttunnel', mist: 'mist' };

// the service: it keeps its settings and subscriptions over a reload of the page
const service = () => {
  if (location.protocol !== 'http:') return;
  const kept = () => JSON.parse(localStorage.getItem('service') ?? '{"kill_switch":"off","lan":true,"protocol":"auto","game":false,"autoconnect":false}');
  const subs = () => { const s = JSON.parse(localStorage.getItem('subs')); if (!s) throw { code: 'service_error' }; return { subs: s }; };
  window.sent = []; window.late = []; // late: answers that are held back, while localStorage says so
  const handlers = [], heard = {};
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  const rpc = {
    'settings.get': kept, 'subs.list': () => (localStorage.getItem('late') ? new Promise((yes) => window.late.push(yes)) : subs()), status: () => JSON.parse(localStorage.getItem('status')) ?? { state: 'off', server: 'auto' },
    'settings.set': (patch) => { window.sent.push(patch); const now = { ...kept(), ...patch }; localStorage.setItem('service', JSON.stringify(now)); return now; },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return 0; }
      if (cmd !== 'rpc') return null;
      if (!rpc[a.method]) throw { code: 'unknown_method' };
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
  // the answer about the subscriptions comes after an event that has told of newer ones
  await start('en', [], 'a', 'auto');
  await evaluate("localStorage.setItem('late', '1')");
  await open('?screen=Settings&lang=en');
  await page(`options('${ALL}')`);
  await evaluate(`window.tell('mg://subs', ${JSON.stringify({ subs: [sub('a', ['awg'])] })}); window.late.forEach((yes) => yes(${JSON.stringify({ subs: [sub('a', ['hysteria2'])] })}))`);
  await page('told()');
  assert.equal(await page("options('auto awg')"), 'auto awg', 'a late answer has put the old subscriptions back');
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
console.log('the protocol list: every choice reaches the service and is there again, and only what the subscription has is offered, in 5 languages');
process.exit(0); // the page's socket is still open
