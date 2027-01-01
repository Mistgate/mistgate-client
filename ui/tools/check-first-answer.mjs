// What this checks: until the service has answered for the first time, no screen has a word or a number of the design's sample data. What
// is on a screen then, and in every frame until the answers are in, is only what is there as well when a service has answered that has
// nothing to tell: with no subscription, or with one; the sample's own words are in neither. Every screen and its tabs, for Windows and
// for a Mac, in five languages. In a browser, on the built pages (dist, and dist-mac built with MISTGATE_MAC=1): node tools/check-first-answer.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

// ---- the shell and the service. "mode" of sessionStorage: how the service answers. never; late: each answer takes a moment; empty, one, on (one, and VPN is on): at once
const service = () => {
  if (location.protocol !== 'http:') return;
  const now = NOW, handlers = [], heard = {}, mode = sessionStorage.getItem('mode');
  window.sent = [];
  const servers = [{ id: 's1', name: 'Xx', protocol: 'hysteria2', country: 'XX' }];
  const subs = mode === 'empty' ? [] : [{ id: 'u1', kind: 'url', managed: true, name: 'Zz', host: 'zz.example', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers }];
  const none = { collections: [], sites: [], apps: [] };
  const answers = {
    status: { state: mode === 'on' ? 'connected' : 'off', server: '', server_id: '', protocol: '', error: '', step: '', since_unix: 0 }, 'subs.list': { subs }, 'servers.ping': { rtt: {} },
    'settings.get': { kill_switch: 'off', protocol: 'auto', lan: false, game: false, autoconnect: false, mode: 'vpn' },
    'routes.get': { mode: mode === 'on' ? 'selected' : 'smart', region: 'none', effective: 'none', available: false, entries: 0, updated_unix: 0, rules: { direct: none, vpn: none, block: none, bypass: none } },
    'routes.lists': { lists: [], unique: 0, duplicates: 0 }, 'apps.list': { apps: [] }, 'flows.now': { source: 'none', apps: [] },
    'diag.get': { state: 'idle', step: 0, pct: 0, error: '', result: null }, 'speed.get': { state: 'idle', limit_mb: 260 }, 'log.get': { entries: [] }, 'history.get': { kept: 'disk', since_unix: now, moves: [] },
    'bypass.get': { active: false, set: { seq: 1, date_unix: 86400 * 40 }, network: { kind: 'ethernet', known: true, changed_unix: 0 }, allowlist: false, check: { running: false, first: false, done: 0, total: 0, last_unix: 0 }, services: [], sites: [], catalog: { categories: [], services: [] } },
  };
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return a.handler; }
      if (cmd !== 'rpc') return cmd === 'plugin:window|is_visible' ? true : null;
      window.sent.push(a.method);
      if (mode === 'never' || window.mute) await new Promise(() => {});
      if (mode === 'late') await new Promise((yes) => setTimeout(yes, 120));
      if (!answers[a.method]) throw { code: 'unknown_method' };
      return structuredClone(answers[a.method]);
    },
  };
  // the texts that are seen, each by itself
  window.texts = () => {
    const out = new Set(), root = document.getElementById('root');
    if (root) for (let n, w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT); (n = w.nextNode());) if (n.data.trim() && n.parentElement.checkVisibility({ visibilityProperty: true })) out.add(n.data.replace(/\s+/g, ' ').trim());
    return [...out];
  };
  window.frames2 = new Map();
  const look = () => { for (const t of window.texts()) if (!window.frames2.has(t)) window.frames2.set(t, window.at ?? 'the start'); requestAnimationFrame(look); };
  if (mode === 'late') requestAnimationFrame(look);
};
const rest = (ms) => new Promise((r) => setTimeout(r, ms));
// Home draws a dash for what it does not know, and so does the network of the bypass
const UNKNOWN = ['—'];
// the words that only the service can know, though they are no sample: whether VPN is on, whether the network was checked and the speed
// measured, whose the servers are. Not seen before the answer; each is seen in one of the walks after it
const TOLD = { '.tbs': 'the pill', '.ck-last': '"not checked yet"', '.ex-h span': 'the line of the speed card', '.sx-foot.c': 'whose the servers are' };
const TABS = { Settings: '.sx-nav button', Diag: '.tabs [role=tab]', Routes: '.lcard [role=tab]', Bypass: '.servers [role=tab]', RoutesBypass: '.bp-card [role=tab]', Main: '.servers [role=tab]' };
async function check(system, pages) {
  const mac = system === 'Mac';
  await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
    await open('');
    const ever = new Set();
    for (const lang of ['en', 'ru', 'fa', 'zh', 'tr']) {
      const walk = async (mode) => {
        await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('lang', '${lang}'); sessionStorage.setItem('mode', '${mode}')`);
        await open('');
        const seen = new Map(), told = new Set(), pause = mode === 'late' ? 350 : 60;
        const look = async (where) => { for (const t of await evaluate('texts()')) if (!seen.has(t)) seen.set(t, where);
          for (const at of await evaluate(`${JSON.stringify(Object.keys(TOLD))}.filter((at) => [...document.querySelectorAll(at)].some((n) => n.innerText.trim() && n.checkVisibility({ visibilityProperty: true })))`)) {
            if (mode === 'never') assert.fail(`${system}, ${lang}, ${where}: ${TOLD[at]} is seen before the service has said it`);
            told.add(at);
          }
        };
        for (const screen of ['Main', 'Routes', ...(mac ? [] : ['Bypass', 'RoutesBypass']), 'Diag', 'Settings']) {
          await evaluate(`at = '${screen}'; dispatchEvent(new CustomEvent('mg-nav', { detail: '${screen}' }))`); await rest(pause); await look(screen);
          if (screen === 'Settings' && !mac && mode === 'never') assert.equal(await evaluate(`[...document.querySelectorAll('.pick')].filter((p) => p.querySelector('.on') || getComputedStyle(p, '::before').visibility !== 'hidden').length`), 0, `${system}, ${lang}: a kill switch is chosen before the service has said which`);
          if (screen === 'Settings' && mode === 'never') assert.equal(await evaluate(`document.querySelector('.pr-sel').selectedOptions[0].text`), '', `${system}, ${lang}: a protocol is chosen before the service has said which`);
          if (screen === 'Routes' && mode === 'never') assert.equal(await evaluate(`document.querySelectorAll('.rt-l [aria-checked=true], .lcard [aria-pressed=true]').length`), 0, `${system}, ${lang}: a mode or a rule is chosen before the service has said which`);
          for (let i = 0; i < await evaluate(`document.querySelectorAll('${TABS[screen]}').length`); i++) {
            await evaluate(`at = '${screen}, tab ${i + 1}'; document.querySelectorAll('${TABS[screen]}')[${i}]?.click()`); await rest(30); await look(`${screen}, tab ${i + 1}`);
          }
        }
        for (const at of told) ever.add(at);
        return mode === 'late' ? new Map(await evaluate('[...frames2]')) : seen;
      };
      const known = new Set([...UNKNOWN, ...(await walk('empty')).keys(), ...(await walk('one')).keys(), ...(await walk('on')).keys()]);
      // The last walk was with "Only selected". Another visit, and the service is slow: what it said last is shown, and a press is not saved over what it may have by now
      await evaluate(`mute = true; dispatchEvent(new CustomEvent('mg-nav', { detail: 'Routes' }))`); await rest(100);
      assert.equal(await evaluate(`[...document.querySelectorAll('.mr-b')].findIndex((b) => b.getAttribute('aria-checked') === 'true')`), 1, `${system}, ${lang}: the mode of the last answer is not shown on the next visit`);
      await evaluate(`sent = []; document.querySelector('.lcard .tile').click()`); await rest(50);
      assert.ok(!(await evaluate('sent')).includes('routes.set'), `${system}, ${lang}: a press before the answer is saved`);
      // "All": its scheme has a line of the kill switch, which is another answer of the service
      await evaluate(`tell('mg://routes', { mode: 'all', region: 'none', effective: 'none', available: false, entries: 0, updated_unix: 0 })`);
      for (const screen of ['Main', 'Routes']) { await evaluate(`dispatchEvent(new CustomEvent('mg-nav', { detail: '${screen}' }))`); await rest(100); }
      if (!mac) assert.equal(await evaluate(`document.querySelector('.st3:has(.g-lock) .tx > span').textContent.trim()`), '', `${system}, ${lang}: the scheme tells of the kill switch before the service does`);
      for (const mode of ['never', 'late']) {
        const odd = [...await walk(mode)].filter(([t]) => !known.has(t));
        assert.deepEqual(odd, [], `${system}, ${lang}, ${mode}: what no service has said`);
      }
    }
    assert.deepEqual(Object.keys(TOLD).filter((at) => !ever.has(at)), [], `${system}: never seen, so its check above says nothing`);
  }, `(${service})();`.replaceAll('NOW', String(Math.floor(Date.now() / 1000))), pages); // one time for all the walks: it is on the screens
  console.log(`before the first answer, ${system}: ok`);
}
await Promise.all([check('Windows', process.argv[2] ?? '../dist'), check('Mac', process.argv[3] ?? '../../dist-mac')]);
