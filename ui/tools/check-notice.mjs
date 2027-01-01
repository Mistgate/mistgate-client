// What this checks: what the VPN's owner announces, on Home and in Settings, in five languages. Home has it in the title bar for the
// subscription in use, after the line about another VPN; a press opens Settings on the whole text. Put away, it is gone until the text is
// another one, over a restart too, and what is kept is neither the text nor of a subscription that is gone; with no storage the window works
// all the same. The same for a subscription that has stopped: its own lines have only our reason, brief in the list and in Settings, and the text is once on a screen. The
// status an older service has there is no announcement. Settings fold it to three lines, by what is drawn, and a button opens it.
// The text is another server's: letters and nothing else, of a limited length, in a direction of its own, under dots while personal info is
// hidden, and in no console, address or call to the service. The longest one leaves everything within reach.
// In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-notice.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { inBrowser } from './browser.mjs';

const read = (file) => readFileSync(new URL('../' + file, import.meta.url), 'utf8');
const [win] = JSON.parse(read('src-tauri/tauri.conf.json')).app.windows;
assert.equal(win.resizable, false, 'the window can be resized now: check its smallest size as well');
const LANGS = ['en', 'ru', 'tr', 'zh', 'fa'], TEXT = 'Works on 14 January, 02:00–04:00', DOTS = '•'.repeat(8);
// longer than the limit, and what is left of it: the cut comes after a space
const LONG = 'Works on the servers. '.repeat(50), whole = LONG.slice(0, 998) + '…';
const MORE = Object.fromEntries([...read('src/live-i18n.ts').matchAll(/^    newsMore: \['(.+?)', '(.+?)'\],/gm)].map(([, more, less], i) => [LANGS[i], [more, less]]));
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
    // the lines that are seen of it, and its button
    fold: () => { const s = $('.sx-ban .tx > span'), b = $('.sx-ban .lnk2'); return [Math.round(s.clientHeight / parseFloat(getComputedStyle(s).lineHeight)), b?.textContent, b?.getAttribute('aria-expanded'), document.activeElement === b]; },
    // how far from the top of its card a thing stands, and its middle from the middle of the text beside it
    stands: (card, s) => { const c = $(card).getBoundingClientRect(), e = $(card + ' ' + s).getBoundingClientRect(), x = $(card + ' > .tx').getBoundingClientRect(); return [e.top - c.top, Math.abs(e.top + e.height / 2 - x.top - x.height / 2)]; },
    times: (x) => document.body.textContent.split(x).length - 1,
    // the bar is one line between the tabs and the window's buttons, all of the block is in the window's width, and nothing scrolls
    fits: () => {
      const box = (s) => $(s).getBoundingClientRect(), page = document.documentElement, bar = $('.bn'), [l, r] = document.querySelector('[dir=rtl]') ? ['.cap', '.bp-mode'] : ['.bp-mode', '.cap'];
      return page.scrollHeight <= innerHeight && page.scrollWidth <= innerWidth && $('.body').getBoundingClientRect().bottom <= innerHeight
        && (!bar || box('.bn').height === 30 && box('.bn').left >= box(l).right && box('.bn').right <= box(r).left && bar.scrollWidth <= bar.clientWidth && box('.bn-x').width === 30);
    },
    wraps: () => { const s = $('.sx-ban .tx span'), r = $('.sx-r') ?? $('.body'); return s.scrollWidth <= s.clientWidth && r.scrollWidth <= r.clientWidth; },
    letters: (s) => letters($(s)),
    // a press in the middle of it is a press on it, and it is in the window whole
    reach: (s) => { const e = $(s), r = e?.getBoundingClientRect(); return !!r && r.top >= 0 && r.bottom <= innerHeight && r.left >= 0 && r.right <= innerWidth && e.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)); },
    end: () => { $('.sx-r').scrollTop = 1e6; return getComputedStyle($('.sx-r')).overflowY === 'auto' && window.t.reach('.sx-r .sx-row .lsb'); },
    at: (s) => { const r = $(s).getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; },
    focus: () => { const e = document.activeElement; return ['bn-m', 'bn-x', 'subsel', 'lnk2', 'sx-ni'].find((c) => e.classList.contains(c)) ?? e.localName; },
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
  const hideKey = async () => { for (const type of ['keyDown', 'keyUp']) await send('Input.dispatchKeyEvent', { type, modifiers: 10, key: 'H', code: 'KeyH', windowsVirtualKeyCode: 72 }); await page('rest()'); };
  const quiet = async (when) => {
    const said = await evaluate('window.said'), calls = await evaluate('window.calls'), left = [await page('kept()').catch(() => ''), await evaluate('location.href + document.title')];
    assert.deepEqual(said.filter((x) => /unhandled|Warning|Error/.test(x)), [], `${when}: the console`);
    for (const x of [...said, ...calls, ...left]) for (const t of ['14 January', 'Only for b', 'Works on the servers']) assert.ok(!x.includes(t), `${when}: the text is left in ${x}`);
  };
  await send('Emulation.setFocusEmulationEnabled', { enabled: true }); // a window without the focus stops its motions
  await open('');

  // ---- five languages: the words, the place, the press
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
    const [more, less] = MORE[lang];
    assert.deepEqual(await page('fold()'), [3, more, 'false', false], `${lang}: folded`);
    assert.ok(await page('wraps()') && await evaluate(`document.querySelector('.sx-sub').getBoundingClientRect().bottom < innerHeight - 28`), `${lang}: the block is too wide, or the card is not in sight`);
    await click('.sx-ban .lnk2'); const [lines, ...button] = await page('fold()');
    assert.ok(lines > 8, `${lang}: ${lines} lines are open`); assert.deepEqual(button, [less, 'true', true], `${lang}: open`);
    assert.ok(await page('wraps()') && await page('end()'), `${lang}: open, the block is too wide, or Settings do not go on to their end`);
    await key('Enter', 13, '\r'); assert.deepEqual(await page('fold()'), [3, more, 'false', true], `${lang}: folded again, by Enter`);
    await quiet(lang);
    await tell('list', ALL); assert.equal((await page('block()')).text, TEXT, `${lang}: Settings, a text with digits`);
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
  await tell('list', ALL); assert.equal(await text(), TEXT, 'the first text again, after another one');
  for (const [name, between, again] of [['none', sub('a', ''), TEXT], ['a stop', sub('a', 'expired', { error: 'inactive', stopped: 'expired' }), TEXT], ['the app was off', sub('a', '', { error: 'app_disabled' }), TEXT], ['a device that was blocked', sub('a', TEXT, { error: 'device_blocked' }), null], ['no answer', sub('a', '', { error: 'offline' }), null]]) {
    await start(); await click('.bn-x'); await tell('list', [between, ALL[1]]); await tell('list', ALL); assert.equal(await text(), again, `the same text after ${name}`);
  }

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

  // ---- stopped: the same strip and block, and only our reason in the subscription's own lines, a status we have no words for too. What to do about it is
  // only under the name on Home; an error that has not stopped it says it everywhere
  const W = JSON.parse(read('src/live-i18n.ts').match(/^    subErr: (\{.*?\}),/m)[1]), lined = (s) => evaluate(`document.querySelector('${s}').textContent`), brief = (why) => why.replace(/ · ask .*/, '');
  for (const [name, more, why] of [['stopped', { error: 'inactive', stopped: 'limited' }, W.limited], ['and no answer', { error: 'offline', stopped: 'disabled' }, 'No internet · ' + W.disabled], ['the app is off, and no answer', { error: 'offline', stopped: 'app_disabled' }, 'No internet · ' + W.app_disabled],
    ['the app is off', { error: 'app_disabled' }, W.app_disabled], ['a status without words', { error: 'inactive', stopped: 'on_hold' }, W.user_inactive], ['an older service', { error: 'inactive' }, W.user_inactive]]) {
    await start(); await tell('list', [sub('a', TEXT, { ...more, servers: [] })]); await click('.subsel');
    assert.deepEqual([await text(), await page(`times('January')`)], [TEXT, 1], `${name}: Home has the text, once`);
    assert.deepEqual([await lined('.subsel .tx > span'), await lined('.so .sl')], [why, brief(why)], `${name}: the lines of Home`);
    assert.equal((await settings()).text, TEXT, `${name}: Settings`);
    assert.deepEqual([await page(`times('January')`), await lined('.sb-top .tx > span')], [1, `${brief(why).split('No internet · ').at(-1)} · panel.example.com`], `${name}: Settings have the text once, and the reason`);
    await load(); await tell('list', [sub('a', TEXT, { ...more, servers: [] })]); await click('.bn-x'); assert.equal(await text(), null, `${name}: the cross`);
  }
  for (const error of ['device_limit', 'link_changed', 'device_removed']) {
    await start(); await tell('list', [sub('a', TEXT, { error })]); await click('.subsel'); assert.deepEqual([await lined('.subsel .tx > span'), await lined('.so .sl')], [W[error], W[error]], `${error}: what to do`);
    await settings(); assert.equal(await lined('.sb-top .tx > span'), `${W[error]} · panel.example.com`, `${error}: what to do, in Settings`);
  }
  // a link of another panel that works, or was not asked again: what its owner announces does not stop it
  for (const error of ['', 'offline']) {
    await start(); await tell('list', [sub('a', TEXT, { managed: false, error })]); await click('.subsel');
    assert.deepEqual([await text(), await page(`times('isn’t active')`)], [TEXT, 0], `another panel, "${error}": Home`); assert.deepEqual([(await settings()).text, await page(`times('isn’t active')`)], [TEXT, 0], `another panel, "${error}": Settings`);
  }
  // no announcement: the statuses an older service has in its place, and a device that is blocked
  for (const [name, u] of [['an older service', sub('a', 'expired', { error: 'inactive' })], ...['expired', 'limited', 'disabled', 'app_disabled'].map((code) => [`the code ${code}`, sub('a', code, { error: 'offline' })]),
    ['a blocked device', sub('a', TEXT, { error: 'device_blocked', servers: [] })], ['nothing', sub('a', ' \n\n \n')], ['nothing to see', sub('a', '\u200B\u2060\n\u200E\u3164\uFE0F\u2800\u0080')], ['a status without words', sub('a', 'on_hold', { error: 'inactive', stopped: 'on_hold' })], ['the same, and no answer', sub('a', 'on_hold', { error: 'offline', stopped: 'on_hold' })], ['no field', sub('a', undefined)]]) {
    await start(); await tell('list', [u]); await click('.subsel'); assert.deepEqual([await text(), await page(`times('January')`)], [null, 0], `${name}: Home`);
    assert.deepEqual([await settings(), await page(`times('January')`)], [null, 0], `${name}: Settings`);
  }

  for (const error of ['offline', 'link_changed']) { await start(); await tell('list', [sub('a', TEXT, { error })]); assert.equal(await text(), TEXT, `${error}: the servers work`); assert.equal((await settings()).text, TEXT); }

  // stopped, with the longest one: Home, both of its lists and the switcher, whose rows have all of our reason, and Settings to their end
  for (const lang of ['ru', 'fa']) {
    const dead = { error: 'fetch_failed', stopped: 'app_disabled', servers: [] };
    await start(`lang=${lang}`); await tell('list', [sub('a', whole, dead), sub('b', 'W'.repeat(1000), dead), sub('c', whole, dead)]);
    assert.ok(await page('fits()') && await page(`reach('.subsel')`) && await evaluate(`document.querySelector('.subsel .tx').getBoundingClientRect().height < 44`), `${lang}: stopped, Home`);
    await click('.servers [role=tab]:nth-child(2)'); assert.ok(await page(`reach('.mg-tg-help .lsb')`), `${lang}: stopped, the proxies`);
    await click('.subsel'); await page('rest(400)'); assert.ok(await page(`reach('.so.add')`) && await evaluate(`[...document.querySelectorAll('.so .sl.say')].every((e) => e.scrollWidth <= e.clientWidth && e.scrollHeight <= e.clientHeight)`), `${lang}: stopped, the list of subscriptions`);
    await settings(); await click('.sx-ban .lnk2'); assert.ok(await page('end()'), `${lang}: stopped, Settings do not go on to their end`); await quiet(`${lang}: stopped`);
  }

  // ---- three lines, by what is drawn: the empty ones count, and the width of the letters
  const folded = async (notice) => { await tell('list', [sub('a', notice)]); return page('fold()'); }, OPEN = [MORE.en[0], 'false', false], NONE = [null, null, false], THREE = 'Works on the servers. '.repeat(12);
  await start(); await tell('list', [sub('a', 'a\nb\nc')]); await settings();
  for (const [notice, want] of [['a\nb\nc', [3, ...NONE]], ['a\nb\nc\nd', [3, ...OPEN]], ['a\n\nb', [3, ...NONE]], ['a\n\nb\nc', [3, ...OPEN]], ['a\nb\n\nc', [2, ...OPEN]], // not an empty line with the "…"
    ['i '.repeat(150), [2, ...NONE]], ['W '.repeat(150), [3, ...OPEN]]]) assert.deepEqual(await folded(notice), want, `the fold of ${JSON.stringify(notice.slice(0, 12))}`);
  // of another direction than the window: the "…" is in sight, and a short one is under the title
  for (const [lang, line, side] of [['fa', 'Works on the servers. ', 'right'], ['en', 'تعمیرات سرورها. ', 'left']]) {
    const off = async (notice) => { await tell('list', [sub('a', notice)]); return evaluate(`(() => { const s = document.querySelector('.sx-ban .tx > span'), g = document.createRange(); g.selectNodeContents(s); return [s.scrollWidth - s.clientWidth, Math.round(g.getBoundingClientRect().${side} - document.querySelector('.sx-ban .tx b').getBoundingClientRect().${side})]; })()`); };
    await start(`lang=${lang}`); await settings(); assert.deepEqual([(await off(line.repeat(50)))[0], await off(line.trim())], [0, [0, 0]], `${lang}: a text of another direction`);
  }
  await start(); await tell('list', [sub('a', 'W '.repeat(150))]); await settings();
  // another text is folded again, and so is the first one when it is back
  await click('.sx-ban .lnk2'); assert.equal((await page('fold()'))[2], 'true');
  assert.deepEqual(await folded(LONG), [3, MORE.en[0], 'false', true], 'another text is open'); assert.deepEqual(await folded('W '.repeat(150)), [3, MORE.en[0], 'false', true], 'the first text is open again');
  // one that needs no button, or none at all, comes to the open one: the focus goes to the section
  for (const next of ['a', ' \n ']) {
    await tell('list', [sub('a', LONG)]); await click('.sx-ban .lnk2'); assert.equal((await page('fold()'))[2], 'true');
    await tell('list', [sub('a', next)]); assert.deepEqual([(await page('block()'))?.text, await page('focus()'), await evaluate(`document.activeElement.getAttribute('aria-current')`)], [next.trim() || undefined, 'sx-ni', 'page'], 'the button is gone, and the focus with it');
  }
  // the block is narrower and wide again, or its letters are larger: the button comes and goes, and nothing stays open without it
  await tell('list', [sub('a', THREE)]);
  for (const [name, on, off] of [['the width', `maxWidth = '500px'`, `maxWidth = ''`], ['the scale', `zoom = 1.2`, `zoom = ''`]]) {
    const set = async (x) => { await evaluate(`document.querySelector('.sx-pg').style.${x}`); await page('rest(150)'); return page('fold()'); };
    assert.deepEqual(await page('fold()'), [3, ...NONE], `${name}: before`); assert.deepEqual(await set(on), [3, ...OPEN], `${name}: no button`);
    await click('.sx-ban .lnk2'); assert.deepEqual((await page('fold()')).slice(1), [MORE.en[1], 'true', true], `${name}: open`);
    assert.deepEqual([await set(off), await page('focus()')], [[3, ...NONE], 'sx-ni'], `${name}: the button stays, or the focus is lost`); assert.deepEqual(await set(on), [3, ...OPEN], `${name}: it is open still`); await set(off);
  }
  // folding itself changes the size here (two lines, and not the empty third one): that is counted once more, and it ends
  await tell('list', [sub('a', THREE.slice(0, 83) + '\n\nb')]); assert.deepEqual(await page('fold()'), [3, ...NONE]);
  const redrawn = await evaluate(`(async () => { let n = 0; const o = new MutationObserver((m) => { n += m.length; }); document.querySelector('.sx-pg').style.maxWidth = '500px'; await t.rest(150); o.observe(document.querySelector('.sx-ban'), { subtree: true, childList: true, characterData: true, attributes: true }); await t.rest(300); return n; })()`);
  assert.deepEqual([redrawn, await page('fold()')], [0, [2, ...OPEN]], 'the empty line after a narrower second one'); await evaluate(`document.querySelector('.sx-pg').style.maxWidth = ''`);
  await tell('list', [sub('a', THREE)]);
  // the window has one size, whatever its place and the scale of the screen are
  for (const [width, deviceScaleFactor] of [[1300, 1], [800, 1.25], [500, 2], [win.width, 1]]) { await send('Emulation.setDeviceMetricsOverride', { width, height: win.height, deviceScaleFactor, mobile: false }); await page('rest(150)'); assert.deepEqual(await page('fold()'), [3, ...NONE], `${width} × ${deviceScaleFactor}`); }
  await quiet('the lines are counted again');
  // the letters of a language are its own
  for (const [lang, more] of [['en', MORE.en[0]], ['fa', null], ['en', MORE.en[0]]]) { await start(`lang=${lang}`); await tell('list', [sub('a', 'تعمیرات سرورها '.repeat(19))]); await settings(); assert.equal((await page('fold()'))[1], more, `${lang}: the lines of its letters`); }
  // the font came later: the folded text has the same size
  await tell('list', [sub('a', THREE)]); assert.equal((await page('fold()'))[1], null, 'no button for three lines');
  await evaluate(`document.querySelector('.sx-ban .tx > span').style.wordSpacing = '20px'; document.fonts.dispatchEvent(new Event('loadingdone'))`); await page('rest()'); assert.equal((await page('fold()'))[1], MORE.en[0], 'other letters: the lines are not counted again');
  // on Home the paragraphs are one line
  const PARAGRAPHS = 'First of it.\n\nSecond\nand third.'; await start(); await tell('list', [sub('a', ` ${PARAGRAPHS}\n`)]);
  assert.equal(await text(), 'First of it. Second and third.', 'paragraphs on Home'); assert.ok(await page('fits()')); assert.equal((await settings()).text, PARAGRAPHS, 'paragraphs in Settings');

  // ---- the megaphone is at the title, the icon and the button of the card at the name, however long is what is under them
  const places = async (notice, host, more) => { await start('lang=ru'); await tell('list', [sub('a', notice, { host, ...more })]); await settings(); await page('rest(700)'); return Promise.all([['.sx-ban', '.mono'], ['.sb-top', '.sb-ini'], ['.sb-top', '.sb-act']].map(([card, s]) => page(`stands('${card}', '${s}')`))); };
  const one = await places('a', 'panel.example.com'), many = await places(LONG, 'panel.'.repeat(40) + 'example.com', { error: 'inactive', stopped: 'app_disabled' });
  for (const [i, name] of ['the megaphone', 'the icon', 'the button'].entries()) { assert.ok(one[i][1] <= 2, `${name} is not in the middle of two lines: ${one[i]}`); assert.ok(Math.abs(one[i][0] - many[i][0]) <= 1 && many[i][1] > 10, `${name} is not at the top: ${many[i]}, ${one[i]}`); }

  // ---- letters only, a limited length, a direction of its own
  const tags = '<img src=x onerror="calls.push(1)"><b>Hi</b> <a href="https://pay.example.com">pay</a> {{ad}}';
  await start(); await tell('list', [sub('a', tags)]); assert.equal(await text(), tags, 'markup on Home');
  const bare = (s) => evaluate(`document.querySelector('${s}').childElementCount`); assert.equal(await bare('.bn-s'), 0);
  assert.equal((await settings()).text, tags, 'markup in Settings'); assert.equal(await bare('.sx-ban .tx span'), 0);
  for (const [n, left] of [[1000, '\u{1F600}'.repeat(1000)], [1001, '\u{1F600}'.repeat(999) + '…']]) {
    await start(); await tell('list', [sub('a', '\u{1F600}'.repeat(n))]);
    assert.equal(await text(), left, `${n} letters on Home`); assert.equal((await settings()).text, left, `${n} letters in Settings`);
  }
  // one word of the longest length; hundreds of marks over one letter leave the title as it was; the tails of ordinary letters are not cut. Folded and open
  const seen = async (s) => { const [x, y, width, height] = await evaluate(`(() => { const r = document.querySelector('${s}').getBoundingClientRect(); return [r.x, r.y, r.width, r.height]; })()`); return (await send('Page.captureScreenshot', { format: 'png', clip: { x, y, width, height, scale: 1 } })).data; };
  // the browser smooths edges a little differently each time, by 2 of 255: the slightest cut of a letter makes 16
  const same = async (a, b, what) => {
    const far = await evaluate(`(async () => {
      const [a, b] = await Promise.all(${JSON.stringify([a, b])}.map(async (s) => {
        const i = new Image(); i.src = 'data:image/png;base64,' + s; await i.decode();
        const c = new OffscreenCanvas(i.width, i.height).getContext('2d'); c.drawImage(i, 0, 0); return c.getImageData(0, 0, i.width, i.height);
      }));
      return a.width !== b.width || a.height !== b.height ? 'another size' : a.data.reduce((most, x, i) => Math.max(most, Math.abs(x - b.data[i])), 0);
    })()`);
    assert.ok(far <= 4, `${what}: the pictures differ by ${far}`);
  };
  const rows = '\na\nb\nc\nd', line = 'چگونه پیچیده‌ترین گروه‌های ژرف. ';
  for (const open of [false, true]) {
    const put = async (notice, lang = 'en') => { await start(`lang=${lang}`); await tell('list', [sub('a', notice)]); await settings(); if (open) await click('.sx-ban .lnk2'); await page('rest(700)'); }, at = open ? 'open' : 'folded';
    await put('W'.repeat(1000)); assert.ok(await page('wraps()'), `${at}: one word of 1000 letters`);
    await put('e' + rows); const plain = await seen('.sx-ban .tx b'); await put('e' + '\u0301'.repeat(900) + rows); await same(await seen('.sx-ban .tx b'), plain, `${at}: the marks of the text are over the title`);
    await put(line.repeat(open ? 20 : 8), 'fa'); const tails = await seen('.sx-pg'); await evaluate(`Object.assign(document.querySelector('.sx-ban .tx > span').style, { overflow: 'clip', overflowClipMargin: '20px' })`); await same(await seen('.sx-pg'), tails, `${at}: letters are cut`);
  }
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
  // on and off while the text is on the screen. One word looks like a code of the service, which the net of live-hide.ts lets through
  await start(); await tell('list', [sub('a', 'Maintenance')]);
  for (const [where, now] of [['Home', text], ['Settings', async () => (await page('block()')).text]]) {
    if (where === 'Settings') await settings();
    for (const want of [DOTS, 'Maintenance']) { await hideKey(); assert.equal(await now(), want, `${where}: the mode goes on and off`); }
  }

  // open, and hidden then: no button, and the text is not in the page
  await tell('list', [sub('a', LONG)]); await click('.sx-ban .lnk2'); await hideKey();
  assert.deepEqual([(await page('block()')).text, ...await page('fold()'), await page(`times('Works on the servers')`)], [DOTS, 1, ...NONE, 0], 'hidden: a long one'); await hideKey(); assert.deepEqual((await page('fold()')).slice(1), OPEN, 'shown again: folded');

  // ---- the keyboard, and what a screen reader hears: once
  await start(); assert.equal(await page('changes()'), 0, 'the line is told again with each state');
  await evaluate(`document.querySelector('.bp-mode a:last-child').focus()`);
  await key('Tab', 9); assert.equal(await page('focus()'), 'bn-m'); await key('Tab', 9); assert.equal(await page('focus()'), 'bn-x');
  await key('Enter', 13, '\r'); assert.deepEqual([await text(), await page('focus()')], [null, 'subsel'], 'the cross by Enter');
  await start(); await evaluate(`document.querySelector('.bn-m').focus()`); await key('Enter', 13, '\r'); await page('rest(200)'); assert.equal((await page('block()'))?.text, TEXT, 'Settings by Enter');
}, `(${service})(${JSON.stringify(ALL)}); (${tools})();`);
console.log('the owner’s announcement: on Home and in Settings, in', LANGS.length, 'languages');
