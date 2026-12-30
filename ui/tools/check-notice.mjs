// What this checks: what the VPN's owner announces, on Home and in Settings, in five languages. Home has it in the title bar for the
// subscription in use, after the line about another VPN; a press opens Settings on the whole text. Put away, it is gone until the text is
// another one, over a restart too, and what is kept is neither the text nor of a subscription that is gone; with no storage the window works
// all the same. A subscription that has stopped says it in its reason, and the status an older service has there is no announcement.
// The text is another server's: letters and nothing else, of a limited length, in a direction of its own, under dots while personal info is
// hidden, and in no console, address or call to the service.
// In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-notice.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { inBrowser } from './browser.mjs';

const read = (file) => readFileSync(new URL('../' + file, import.meta.url), 'utf8');
const [win] = JSON.parse(read('src-tauri/tauri.conf.json')).app.windows;
assert.equal(win.resizable, false, 'the window can be resized now: check its smallest size as well');
const LANGS = ['en', 'ru', 'tr', 'zh', 'fa'], TEXT = 'Works on 14 January, 02:00–04:00', DOTS = '•'.repeat(8);
// the design's words for the title and for the cross
const wordsOf = (lang) => [read(`src/screens/${lang}/Main.logic.js`).match(/news: \['megaphone', '([^']+)'/)[1], read(`src/screens/${lang}/Main.html`).match(/bn\.close\}\}" aria-label="([^"]+)"/)[1]];
const sub = (id, notice, more) => ({ id, kind: 'url', managed: true, name: 'Plan ' + id, host: 'panel.example.com', updated_unix: 1700000000, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', notice, unsupported: 0, servers: [{ id: `${id}-1`, name: 'Germany', protocol: 'hysteria2' }], ...more });
const ALL = [sub('a', TEXT), sub('b', 'Only for b')], OTHER = { engine: 'happ', state: 'default_route' };

const service = (all) => {
  if (location.protocol !== 'http:') return;
  if (location.search.includes('nostore')) Object.defineProperty(window, 'localStorage', { get() { throw new Error('no storage'); } });
  const handlers = [], heard = {};
  Object.assign(window, { calls: [], said: [], subs: all, now: { state: 'off', server: 'auto', protocol: 'auto', error: '', step: '', since_unix: 1 } });
  for (const k of ['log', 'info', 'warn', 'error', 'debug']) console[k] = (...a) => window.said.push(a.map((x) => x?.stack ?? (typeof x === 'object' ? JSON.stringify(x) : String(x))).join(' '));
  addEventListener('error', (e) => window.said.push('Error ' + e.message));
  addEventListener('unhandledrejection', (e) => window.said.push('unhandled ' + JSON.stringify(e.reason)));
  const tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  window.list = (subs) => { window.subs = subs; tell('mg://subs', { subs }); };
  window.vpn = (more) => { Object.assign(window.now, more); tell('mg://status', { ...window.now }); };
  const rpc = { 'settings.get': () => ({ kill_switch: 'off', lan: true, protocol: 'auto', game: false, autoconnect: false }), 'subs.list': () => ({ subs: window.subs }), status: () => ({ ...window.now }) };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return 0; }
      window.calls.push(JSON.stringify([cmd, a]));
      if (cmd !== 'rpc') return null;
      if (!rpc[a.method]) throw { code: 'unknown_method' };
      return rpc[a.method]();
    },
  };
};
// in the page
const tools = () => {
  const $ = (s) => document.querySelector(s), rest = (ms = 60) => new Promise((r) => setTimeout(r, ms));
  // where the first and the last letter of a text stand, and its lines
  const letters = (e) => { const n = e.lastChild, at = (i) => { const g = document.createRange(); g.setStart(n, i); g.setEnd(n, i + 1); return g.getBoundingClientRect(); }; return [at(0).left, at(n.length - 1).left]; };
  window.t = {
    rest,
    ready: async () => { for (let i = 0; !/Plan|•/.test($('.subsel')?.textContent); i++) { if (i > 200) throw new Error('no subscription on Home'); await rest(30); } await document.fonts.ready; await rest(400); },
    bar: () => { const b = $('.tb .bn'), s = b?.querySelector('.bn-s'); return b && { title: b.querySelector('b').textContent, text: s.textContent, cross: b.querySelector('.bn-x').getAttribute('aria-label') }; },
    block: () => { const b = $('.sx-ban:not(.hide)'); return b && { title: b.querySelector('.tx b').textContent, text: b.querySelector('.tx span').textContent }; },
    // the bar is one line between the tabs and the window's buttons, all of the block is in the window's width, and nothing scrolls
    fits: () => {
      const box = (s) => $(s).getBoundingClientRect(), page = document.documentElement, bar = $('.bn'), [l, r] = document.querySelector('[dir=rtl]') ? ['.cap', '.bp-mode'] : ['.bp-mode', '.cap'];
      return page.scrollHeight <= innerHeight && page.scrollWidth <= innerWidth && $('.body').getBoundingClientRect().bottom <= innerHeight
        && (!bar || box('.bn').height === 30 && box('.bn').left >= box(l).right && box('.bn').right <= box(r).left && bar.scrollWidth <= bar.clientWidth && box('.bn-x').width === 30);
    },
    wraps: () => { const s = $('.sx-ban .tx span'), r = $('.sx-r') ?? $('.body'); return s.scrollWidth <= s.clientWidth && r.scrollWidth <= r.clientWidth; },
    letters: (s) => letters($(s)),
    at: (s) => { const r = $(s).getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; },
    focus: () => { const e = document.activeElement; return ['bn-m', 'bn-x', 'subsel'].find((c) => e.classList.contains(c)) ?? e.localName; },
    // how often the line changes while the state comes again and again
    changes: async () => { let n = 0; const o = new MutationObserver((m) => { n += m.length; }); o.observe($('.tb'), { subtree: true, childList: true, characterData: true, attributes: true }); for (let i = 0; i < 5; i++) { window.vpn({ since_unix: 10 + i }); window.list(window.subs.map((u) => ({ ...u, updated_unix: 1700000100 + i }))); await rest(30); } o.disconnect(); return n; },
    kept: () => JSON.stringify([{ ...localStorage }, { ...sessionStorage }]),
  };
};

await inBrowser(win, async ({ open, evaluate, send }) => {
  const page = (call) => evaluate(`window.t.${call}`);
  const load = async (query = 'lang=en') => { await open(`?screen=Main&${query}`); await page('ready()'); };
  const start = async (query) => { if (await evaluate(`location.search.includes('nostore')`)) await open(''); await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('sub', 'a')`); await load(query); };
  const tell = async (what, x) => { await evaluate(`window.${what}(${JSON.stringify(x)})`); await page('rest()'); };
  // a real one: the page is drawn anew between the two halves of a double click
  const click = async (s, times = 1) => { const [x, y] = await page(`at('${s}')`); for (let n = 1; n <= times; n++) for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: n }); await page('rest()'); };
  const key = async (name, code, text) => { for (const type of ['keyDown', 'keyUp']) await send('Input.dispatchKeyEvent', { type, key: name, code: name, windowsVirtualKeyCode: code, text: type === 'keyDown' ? text : undefined }); await page('rest()'); };
  const text = async () => (await page('bar()'))?.text ?? null;
  const settings = async () => { await evaluate(`sessionStorage.setItem('mg.sec', 'sub'); window.dispatchEvent(new CustomEvent('mg-nav', { detail: 'Settings' }))`); await page('rest(200)'); assert.ok(await evaluate(`!!document.querySelector('.sx-sub')`), 'Settings did not open on the subscription'); return page('block()'); };
  const quiet = async (when) => {
    const said = await evaluate('window.said'), calls = await evaluate('window.calls'), left = [await page('kept()').catch(() => ''), await evaluate('location.href + document.title')];
    assert.deepEqual(said.filter((x) => /unhandled|Warning|Error/.test(x)), [], `${when}: the console`);
    for (const x of [...said, ...calls, ...left]) for (const t of ['14 January', 'Only for b']) assert.ok(!x.includes(t), `${when}: the text is left in ${x}`);
  };
  await send('Emulation.setFocusEmulationEnabled', { enabled: true }); // a window without the focus stops its motions
  await open('');

  // ---- five languages: the words, the place, the press
  const LONG = 'Works on the servers. '.repeat(30), whole = LONG.slice(0, 500);
  for (const lang of LANGS) {
    const [title, cross] = wordsOf(lang);
    await start(`lang=${lang}`);
    assert.deepEqual(await page('bar()'), { title, text: TEXT, cross }, `${lang}: Home`);
    assert.ok(await page('fits()'), `${lang}: the line does not fit`);
    await tell('list', [sub('a', LONG), ALL[1]]);
    assert.ok(await page('fits()'), `${lang}: a long line does not fit`);
    await click('.bn-m');
    await page('rest(300)');
    assert.deepEqual(await page('block()'), { title, text: whole }, `${lang}: Settings`);
    assert.ok(await page('wraps()'), `${lang}: the block is too wide`);
    await quiet(lang);
  }

  // ---- put away, a restart, another text
  await start();
  await click('.bn-x');
  assert.deepEqual([await page('bar()'), await page('focus()')], [null, 'subsel'], 'the cross');
  await tell('list', ALL); assert.equal(await text(), null, 'the same text came again');
  await quiet('put away');
  await load(); assert.equal(await text(), null, 'after a restart');
  assert.equal((await settings())?.text, TEXT, 'Settings has it all the same');
  await load(); await tell('list', [sub('a', TEXT + '!'), ALL[1]]); assert.equal(await text(), TEXT + '!', 'another text');

  // ---- two subscriptions: each has its own, and the mark goes with the one that is gone
  await start(); await click('.bn-x');
  await evaluate(`localStorage.setItem('sub', 'b')`); await load();
  assert.equal(await text(), 'Only for b', 'the subscription in use'); assert.equal((await settings()).text, 'Only for b', 'Settings: the subscription in use');
  await load(); await click('.bn-x'); await evaluate(`localStorage.setItem('sub', 'a')`); await load(); assert.equal(await text(), null, 'the first one stays put away');
  assert.equal(await evaluate(`Object.keys(JSON.parse(localStorage.getItem('news.hid'))).join()`), 'a,b');
  await tell('list', [sub('c', 'Third')]); await click('.bn-x');
  assert.equal(await evaluate(`Object.keys(JSON.parse(localStorage.getItem('news.hid'))).join()`), 'c', 'the marks of the subscriptions that are gone');

  // ---- a storage with something else in it, or none
  for (const bad of ['{', 'null', '7', '[]', '{"a":{}}']) { await start(); await evaluate(`localStorage.setItem('news.hid', ${JSON.stringify(bad)})`); await load(); assert.equal(await text(), TEXT, `kept: ${bad}`); await click('.bn-x'); assert.equal(await text(), null, `kept: ${bad}, the cross`); }
  await load('lang=en&nostore'); assert.equal(await text(), TEXT, 'no storage'); await click('.bn-x'); await tell('list', ALL); assert.equal(await text(), null, 'no storage: the cross');

  // ---- another VPN goes first; the second half of a double click on its cross does not put away what comes after it
  await start(); await tell('vpn', { other_vpn: OTHER });
  assert.match(await text(), /^Happ /, 'another VPN');
  await click('.bn-x'); assert.deepEqual([await text(), await page('focus()')], [TEXT, 'bn-x'], 'after the line about another VPN: the text, and the focus on its cross');
  await load(); await tell('list', [sub('a', LONG)]); await tell('vpn', { other_vpn: OTHER }); const cross = await page(`at('.bn-x')`); await click('.bn-x', 2);
  assert.equal(await text(), whole, 'a double click on the first cross'); assert.deepEqual(await page(`at('.bn-x')`), cross, 'the second cross is in another place: this check is of no use');

  // ---- stopped, and the statuses an older service has in the place of the text
  for (const [name, u, why] of [['stopped', sub('a', TEXT, { error: 'inactive', stopped: 'limited' }), true], ['an older service', sub('a', 'expired', { error: 'inactive' })],
    ...['expired', 'limited', 'disabled'].map((code) => [`the code ${code}`, sub('a', code, { error: 'offline' })]), ['nothing', sub('a', '  ')], ['no field', sub('a', undefined)]]) {
    await start(); await tell('list', [u]); assert.equal(await text(), null, `${name}: Home`);
    assert.equal(await settings(), null, `${name}: Settings`);
    if (why) assert.equal((await evaluate('document.querySelector(".sx-sub").textContent')).split(TEXT).length, 2, 'the reason has the text, once');
  }

  // ---- letters only, a limited length, a direction of its own
  const tags = '<img src=x onerror="calls.push(1)"><b>Hi</b> <a href="https://pay.example.com">pay</a> {{ad}}';
  await start(); await tell('list', [sub('a', tags)]); assert.equal(await text(), tags, 'markup on Home');
  const bare = (s) => evaluate(`document.querySelector('${s}').childElementCount`); assert.equal(await bare('.bn-s'), 0);
  assert.equal((await settings()).text, tags, 'markup in Settings'); assert.equal(await bare('.sx-ban .tx span'), 0);
  const faces = 'x' + '\u{1F600}'.repeat(600); await start(); await tell('list', [sub('a', faces)]);
  assert.equal(await text(), 'x' + '\u{1F600}'.repeat(499), 'the limit on Home'); assert.equal((await settings()).text, 'x' + '\u{1F600}'.repeat(499), 'the limit in Settings');
  await start(); await tell('list', [sub('a', 'W'.repeat(500))]); await settings(); assert.ok(await page('wraps()'), 'one word of 500 letters');
  for (const [lang, notice, rtl] of [['en', 'تعمیرات سرورها.', true], ['fa', 'Works at night.', false], ['en', '\u202Eabc def', true]]) {
    await start(`lang=${lang}`); await tell('list', [sub('a', notice)]);
    const goes = async (s) => { const [first, last] = await page(`letters('${s}')`); return first > last; };
    assert.equal(await goes('.bn-s'), rtl, `${lang}: ${JSON.stringify(notice)} on Home`); assert.ok(await page('fits()'));
    const order = await evaluate(`['.bn b', '.bn-s', '.bn-x'].map((s) => document.querySelector(s).getBoundingClientRect().left)`);
    assert.deepEqual(order, [...order].sort((a, b) => (lang === 'fa' ? b - a : a - b)), `${lang}: the title, the text, the cross`);
    await settings(); assert.equal(await goes('.sx-ban .tx span'), rtl, `${lang}: ${JSON.stringify(notice)} in Settings`);
  }

  // ---- personal info hidden: dots in both places, and the cross remembers the text
  await start(); await evaluate(`sessionStorage.setItem('mg.hide', '1')`); await load();
  assert.deepEqual(await page('bar()'), { title: 'From the VPN owner', text: DOTS, cross: 'Hide' }, 'hidden on Home');
  assert.ok(await page('fits()') && await evaluate(`document.querySelector('.bn-s').getBoundingClientRect().top < document.querySelector('.bn').getBoundingClientRect().bottom`), 'hidden: there is room, and no dots after the title');
  assert.ok(!(await evaluate('document.documentElement.outerHTML')).includes('January'), 'hidden: the text is on Home');
  assert.equal((await settings()).text, DOTS, 'hidden in Settings'); assert.ok(!(await evaluate('document.documentElement.outerHTML')).includes('January'), 'hidden: the text is in Settings');
  await load(); await click('.bn-x'); assert.equal(await text(), null, 'hidden: the cross');
  await evaluate(`sessionStorage.removeItem('mg.hide')`); await load(); assert.equal(await text(), null, 'the cross took the dots for the text');
  // one word looks like a code of the service, which the net of live-hide.ts lets through
  await start(); await evaluate(`sessionStorage.setItem('mg.hide', '1')`); await load(); await tell('list', [sub('a', 'Maintenance')]);
  assert.equal(await text(), DOTS, 'hidden: one word on Home'); assert.equal((await settings()).text, DOTS, 'hidden: one word in Settings');

  // ---- the keyboard, and what a screen reader hears: once
  await start(); assert.equal(await page('changes()'), 0, 'the line is told again with each state');
  await evaluate(`document.querySelector('.bp-mode a:last-child').focus()`);
  await key('Tab', 9); assert.equal(await page('focus()'), 'bn-m'); await key('Tab', 9); assert.equal(await page('focus()'), 'bn-x');
  await key('Enter', 13, '\r'); assert.deepEqual([await text(), await page('focus()')], [null, 'subsel'], 'the cross by Enter');
  await start(); await evaluate(`document.querySelector('.bn-m').focus()`); await key('Enter', 13, '\r'); await page('rest(200)'); assert.equal((await page('block()'))?.text, TEXT, 'Settings by Enter');
}, `(${service})(${JSON.stringify(ALL)}); (${tools})();`);
console.log('the owner’s announcement: on Home and in Settings, in', LANGS.length, 'languages');
