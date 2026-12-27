// What this checks: Settings, Connection, the protocol list. Each choice goes to the service as the protocol it stands
// for, and is the one on the list when the screen is opened again (in every language) and after a new start. In a browser,
// on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-protocol.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

const WIRE = { auto: 'auto', h2: 'hysteria2', awg: 'awg', vless: 'vless', tt: 'trusttunnel', mist: 'mist' };

// the service: it keeps the settings over a reload of the page, and its subscription has Mist, so the list offers it
const service = () => {
  if (location.protocol !== 'http:') return;
  const kept = () => JSON.parse(localStorage.getItem('service') ?? '{"kill_switch":"off","lan":true,"protocol":"auto","game":false,"autoconnect":false}');
  const subs = [{ id: 's', name: 'S', managed: true, expire_unix: 0, updated_unix: 1, upload: 0, download: 0, total: 0, servers: [{ id: 'm', name: 'M', protocol: 'mist' }] }];
  window.sent = [];
  const rpc = {
    'settings.get': kept, 'subs.list': () => ({ subs }), status: () => ({ state: 'off', server: 'auto' }),
    'settings.set': (patch) => { window.sent.push(patch); const now = { ...kept(), ...patch }; localStorage.setItem('service', JSON.stringify(now)); return now; },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: () => 0,
    invoke: async (cmd, a) => {
      if (cmd !== 'rpc') return cmd === 'plugin:event|listen' ? 0 : null;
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
    withMist: async () => !!(await until('Mist', () => [...(list()?.options ?? [])].some((o) => o.value === 'mist' && !o.hidden))),
    options: async () => [...(await until('the list', list)).options].filter((o) => !o.hidden).map((o) => o.value),
    pick: async (key) => {
      const s = await until('the list', list);
      window.sent.length = 0;
      s.value = key; s.dispatchEvent(new Event('change', { bubbles: true }));
      const shown = await window.t.shown(key);
      return { sent: window.sent, shown };
    },
    again: async (key) => { go('Main'); await until('Home', () => !list()); go('Settings'); return window.t.shown(key); },
    // the choice on the list: key as soon as it is there, or what is there instead after 5 s
    shown: async (key) => { await until('the list', list); await until(key, () => list()?.value === key).catch(() => {}); return list()?.value; },
  };
};

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
  const page = (call) => evaluate(`window.t.${call}`);
  for (const lang of ['en', 'ru', 'tr', 'zh', 'fa']) {
    await open(`?screen=Settings&lang=${lang}`);
    await page("shown('auto')");
    await page('withMist()'); // the subscription's answer is in
    assert.deepEqual((await page('options()')).sort(), Object.keys(WIRE).sort(), `${lang}: what the list offers`);
    for (const key of ['h2', 'awg', 'vless', 'tt', 'mist', 'auto']) { // from "auto", and back to it
      assert.deepEqual(await page(`pick('${key}')`), { sent: [{ protocol: WIRE[key] }], shown: key }, `${lang}: "${key}" is chosen`);
      assert.equal(await page(`again('${key}')`), key, `${lang}: "${key}", the screen is opened again`);
      if (lang !== 'en') continue; // the start is the same code in every language
      await open(`?screen=Settings&lang=${lang}`);
      assert.equal(await page(`shown('${key}')`), key, `"${key}", after a new start`);
    }
  }
}, `(${service})();(${tools})();`);
console.log('the protocol list: every choice reaches the service and is there again, in 5 languages');
process.exit(0); // the page's socket is still open
