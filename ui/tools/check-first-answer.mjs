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
  Object.assign(window, { sent: [], held: [], gone: sessionStorage.getItem('gone'), hush: sessionStorage.getItem('hush') }); // gone: the code of every call; hush: the one call with no answer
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
      if (cmd === 'pick_exe') window.sent.push(cmd);
      if (cmd !== 'rpc') return cmd === 'plugin:window|is_visible' ? true : null;
      window.sent.push(a.method);
      if (window.hold === a.method) { await new Promise((yes) => window.held.push(yes)); return structuredClone(answers[a.method]); } // its answers come when they are let go
      if (window.hush === a.method) await new Promise(() => {});
      if (window.gone) throw { code: window.gone };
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
  // a browser has four minutes: one for each language, and for the last part
  for (const lang of ['en', 'ru', 'fa', 'zh', 'tr', '']) await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
    await open('');
    const ever = new Set();
    if (lang) {
      const walk = async (mode) => {
        await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('lang', '${lang}'); sessionStorage.setItem('mode', '${mode}')`);
        if (mode === 'never') await evaluate(`localStorage.setItem('n1', '0')`); // the person has switched one notification off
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
          if (screen === 'Settings' && mode === 'never') assert.equal(await evaluate(`document.querySelectorAll('.sx-pg .sw[aria-checked=true]').length`), 0, `${system}, ${lang}: a switch of the service is on before the service has said it`);
          if (screen === 'Settings' && mode === 'never') assert.equal(await evaluate(`document.querySelector('.pr-sel').selectedOptions[0].text`), '', `${system}, ${lang}: a protocol is chosen before the service has said which`);
          if (screen === 'Routes' && mode === 'never') assert.equal(await evaluate(`document.querySelectorAll('.rt-l [aria-checked=true], .lcard [aria-pressed=true]').length`), 0, `${system}, ${lang}: a mode or a rule is chosen before the service has said which`);
          for (let i = 0; i < await evaluate(`document.querySelectorAll('${TABS[screen]}').length`); i++) {
            await evaluate(`at = '${screen}, tab ${i + 1}'; document.querySelectorAll('${TABS[screen]}')[${i}]?.click()`); await rest(30); await look(`${screen}, tab ${i + 1}`);
            // the window's own switches are not the service's to say: as the person left them
            if (screen === 'Settings' && i === 4 && mode === 'never') assert.equal(await evaluate(`[...document.querySelectorAll('.sx-pg .sw')].map((b) => b.getAttribute('aria-checked')).join()`), 'true,true,false,true,true,true', `${system}, ${lang}: the switches of the notifications`);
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
      assert.deepEqual(Object.keys(TOLD).filter((at) => !ever.has(at)), [], `${system}: never seen, so its check above says nothing`);
      return;
    }
    // A screen that was opened without the service asks anew when it is back: after it was gone, and after a hang, of which no event tells
    const until = async (what, expression) => { for (let i = 0; i < 300; i++) { if (await evaluate(expression)) return; await rest(50); } assert.fail(`${system}: ${what}`); };
    const nav = (screen) => evaluate(`dispatchEvent(new CustomEvent('mg-nav', { detail: '${screen}' }))`);
    const begin = async (more) => { await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('lang', 'en'); Object.assign(sessionStorage, ${JSON.stringify({ mode: 'on', ...more })})`); await open(''); };
    const chosen = `[...document.querySelectorAll('.mr-b')].findIndex((b) => b.getAttribute('aria-checked') === 'true')`, saved = `sent.includes('routes.set')`;
    for (const [how, back] of [['service_down', `gone = ''; tell('mg://service', { up: true })`], ['timeout', `gone = ''`]]) {
      const returns = async (screen, what, before, after) => {
        await begin({ gone: how, mode: screen === 'Diag' ? 'one' : 'on' }); await nav(screen); await rest(300);
        assert.ok(await evaluate(before), `${system}, ${how}: ${what}, before`);
        if (screen === 'Routes') {
          await evaluate(`sent = []; document.querySelector('.lcard .tile').click()`); await rest(50);
          await evaluate(`document.querySelectorAll('.lcard [role=tab]')[${mac ? 1 : 2}].click()`); await rest(50);
          await evaluate(`document.querySelector('.lcard .addrow input').value = 'kept.example'; document.querySelector('.lcard .addrow .addb').click()`); await rest(50);
          assert.equal(await evaluate(`document.querySelector('.lcard .addrow input').value`), 'kept.example', `${system}, ${how}: a site that cannot be saved is taken from the field`);
          if (!mac) {
            await evaluate(`document.querySelectorAll('.lcard [role=tab]')[1].click()`); await rest(50);
            await evaluate(`document.querySelector('.lc-row .lsb, .e-act .addb').click()`); await rest(50);
            assert.ok(!await evaluate(`sent.includes('pick_exe')`), `${how}: a program is asked for, and could not be saved`);
          }
          assert.ok(!await evaluate(saved), `${system}, ${how}: a press without the service is saved`);
        }
        await evaluate(`sent = []; ${back}`); await until(`${how}: the service is back, and ${what} not`, after);
      };
      await returns('Settings', 'the settings are', `document.querySelector('.pr-sel').value === ''`, `document.querySelector('.pr-sel').value === 'auto' && ${mac} === !document.querySelector('.pick .on') && !document.querySelectorAll('.sx-nav button')[1].classList.contains('soon')`);
      await returns('Diag', 'its check is', `!document.querySelector('.ck-last').checkVisibility({ visibilityProperty: true })`, `document.querySelector('.ck-last').checkVisibility({ visibilityProperty: true }) && ['diag.get', 'subs.list', 'log.get', 'history.get'].every((x) => sent.includes(x))`);
      await returns('Routes', 'the rules are', `${chosen} === -1`, `${chosen} === 1`);
      // the rules change while they are asked for anew: the older answer does not take the place of the news
      await evaluate(`hold = 'routes.get'; tell('mg://service', { up: true })`); await rest(100); assert.ok(await evaluate('held.length') > 0, `${system}, ${how}: the rules are not asked for`);
      await evaluate(`tell('mg://routes', { mode: 'all', region: 'none', effective: 'none', available: false, entries: 0, updated_unix: 0 })`); await until('the news is not shown', `${chosen} === 2`);
      await evaluate(`hold = ''; held.splice(0).forEach((give) => give())`); await rest(100);
      assert.equal(await evaluate(chosen), 2, `${system}, ${how}: an older answer has replaced newer rules`);
      await evaluate(`tell('mg://service', { up: true })`); await until('the rules are not back', `${chosen} === 1`);
      await evaluate(`document.querySelectorAll('.lcard [role=tab]')[${mac ? 1 : 2}].click()`); await rest(50);
      await evaluate(`document.querySelector('.lcard .addrow input').value = 'kept.example'`);
      await evaluate(`sent = []; document.querySelector('.lcard .addrow .addb').click()`);
      await until(`${how}: the service is back, and a site is not saved`, saved);
    }
    if (!mac) { // the bypass is on, and its own answer does not come
      await begin({ hush: 'bypass.get' }); await nav('Bypass'); await evaluate(`tell('mg://status', { state: 'connected', route: 'bypass', server: '', protocol: '', since_unix: 1 })`); await rest(200);
      assert.deepEqual(await evaluate(`[...document.querySelectorAll('.tx > span')].filter((n) => /Nov 9|just now|ago/.test(n.textContent)).map((n) => n.textContent)`), [], 'the bypass tells of its last search, or of its set, before the service does');
      assert.ok((await evaluate('texts()')).includes('Method set'), 'the bar of the bypass is not there');
      const at = `[...document.querySelectorAll('.tx > b')].map((b) => b.getBoundingClientRect().y).join()`, was = await evaluate(at);
      await evaluate(`tell('mg://bypass', { active: true, set: { seq: 1, date_unix: 86400 * 40 }, network: { kind: 'ethernet', known: true, changed_unix: 0 }, allowlist: false, check: { running: false, first: false, done: 0, total: 0, last_unix: 0 }, services: [], sites: [] })`);
      await until('the date of the set is not shown', `texts().some((x) => x.includes('Feb'))`);
      assert.equal(await evaluate(at), was, 'the answer moves the words of the bar');
    }
  }, `(${service})();`.replaceAll('NOW', String(Math.floor(Date.now() / 1000))), pages); // one time for all the walks: it is on the screens
  console.log(`before the first answer, ${system}: ok`);
}
await Promise.all([check('Windows', process.argv[2] ?? '../dist'), check('Mac', process.argv[3] ?? '../../dist-mac')]);
