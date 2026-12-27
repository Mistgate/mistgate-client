// What this checks: "Show QR code", in a subscription's menu on Home and in Settings > Subscription. qr.ts: a whole code, all sizes, and the
// longest text that has one. The item and the row are there for a subscription added by a link, and for no other; a press asks the service for
// the link of that very subscription, and nothing asks before it; the code on the screen is of that link, and under the title is the
// name of that subscription, in five languages. It goes with the window (×, beside it, Escape), when the app is minimized or hidden,
// with the screen, with the subscription; an answer that comes after that opens nothing, nor does a refusal. The link is in no other
// place: page, title, storage, console.
// In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`:
// node --experimental-strip-types tools/check-qr.mjs
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { inBrowser } from './browser.mjs';
import { qr } from '../src/qr.ts';

// ---- the code itself: OpenCV read it when it was written down here, and it must stay the same
const SHORT = 'https://panel.example.com/s/personal-a';
const rows = (text) => qr(text)?.map((row) => row.map((dark) => (dark ? '#' : '.')).join('')) ?? null;
assert.deepEqual(rows(SHORT), [
  '#######.#......#.########.#######',
  '#.....#.#.#.#.....######..#.....#',
  '#.###.#.#..#...#.##.......#.###.#',
  '#.###.#.##.##....####.#...#.###.#',
  '#.###.#.###.#.##.##.#####.#.###.#',
  '#.....#..#.###.##.###.##..#.....#',
  '#######.#.#.#.#.#.#.#.#.#.#######',
  '........##.#..####.#.#.##........',
  '.##.#.##.#......##..##.##.#.#####',
  '##..#..#...#.###.#..##..####...##',
  '.#.####.#.###.##..#.#.#...##..#.#',
  '..##...#.#.#.#.#.##########.#....',
  '##...###.#..##....###.#.####.#.#.',
  '.#.#.#...#..#.....####..#.#...#.#',
  '..#...###..##..##..##....#.###.##',
  '#.####.#.##.##.###..####..#....#.',
  '..#..###.####..#.#.###..###..#...',
  '##...#.##.###.#####.#.#.#.##...##',
  '....#.##...#...#.#..##..#.#...###',
  '.#.....#...##..##.##....#.###...#',
  '#.######.#.###..##.....####..#.#.',
  '....##..#....#...#.#....###..#.##',
  '#..#.###...##.##.#....#.#.#.##.##',
  '.####..#.##..#....##.#..##.#.#.##',
  '#.#.#.#......#.##.#..#.######..##',
  '........#####.##..#.##.##...##.##',
  '#######.#...##.###....###.#.#.###',
  '#.....#..#..###.##.####.#...#...#',
  '#.###.#.####....#..##.#.######..#',
  '#.###.#...###.#########.....#.###',
  '#.###.#.###.#...#..##.#.#...##..#',
  '#.....#.#.##..#.#.#.#####.#.#..#.',
  '#######..#.#.#.###.###.###..##.##',
], 'the code of a short link');
// all 15 sizes, each with the longest link it holds
const sizes = [11, 20, 32, 46, 60, 74, 86, 108, 130, 151, 177, 203, 241, 258, 292].map((n) => qr(('https://panel.example.com/sub/' + 'aZ09-_xYq7'.repeat(30)).slice(0, n)));
assert.deepEqual(sizes.map((m) => m?.length), sizes.map((_, i) => i * 4 + 21), 'every size is used up');
assert.equal(createHash('sha256').update(sizes.map((m) => m.map((row) => row.map(Number).join('')).join('\n')).join('\n\n')).digest('hex'), '21920507f93138f089522cd39518cb28b11de4340fa27f888cec2c68c2e28200', 'the codes of all sizes');
assert.equal(qr('x'.repeat(293)), null, 'one byte more');
assert.equal(qr('я'.repeat(146))?.length, 77, 'bytes are counted, not letters');
assert.equal(qr('я'.repeat(146) + 'x'), null);

// ---- the screens
const LONG = 'https://panel.example.com/s/personal-long?' + 'k'.repeat(260);
const LINKS = { a: SHORT, b: 'https://panel.example.com/s/personal-b?name=second&device=phone', long: LONG };
const WORDS = { // the board's
  en: { item: 'Show QR code', t: 'Subscription on another device', s: 'This code is personal: anyone who has it can use your subscription', p: 'Point your phone camera at it or scan it in a VPN app', l: 'The link is too long for a QR code', l2: 'Copy it instead', row: 'To connect a phone or another computer', copy: 'Copy link', copied: 'Copied', x: 'Close' },
  ru: { item: 'Показать QR-код', t: 'Подписка на другом устройстве', s: 'Код личный: по нему подключаются к вашей подписке', p: 'Наведите камеру телефона или отсканируйте код в приложении VPN', l: 'Ссылка слишком длинная для QR-кода', l2: 'Скопируйте её', row: 'Чтобы подключить телефон или другой компьютер', copy: 'Скопировать ссылку', copied: 'Скопировано', x: 'Закрыть' },
  zh: { item: '显示二维码', t: '在其他设备上使用订阅', s: '此码仅供您本人使用：扫描后即可连接到您的订阅', p: '用手机相机对准，或在 VPN 应用中扫描', l: '链接太长，无法生成二维码', l2: '请复制链接', row: '用于连接手机或其他电脑', copy: '复制链接', copied: '已复制', x: '关闭' },
  fa: { item: 'نمایش کد QR', t: 'اشتراک در دستگاه دیگر', s: 'این کد شخصی است: با آن می‌توان به اشتراک شما وصل شد', p: 'دوربین گوشی را روی آن بگیرید یا کد را در برنامه VPN اسکن کنید', l: 'لینک برای کد QR بیش از حد طولانی است', l2: 'آن را کپی کنید', row: 'برای وصل کردن گوشی یا رایانه دیگر', copy: 'کپی لینک', copied: 'کپی شد', x: 'بستن' },
  tr: { item: 'QR kodunu göster', t: 'Aboneliği başka cihazda kullan', s: 'Kod size özeldir: onunla aboneliğinize bağlanılır', p: 'Telefon kamerasını tutun ya da kodu VPN uygulamasında tarayın', l: 'Bağlantı QR kodu için çok uzun', l2: 'Bunun yerine kopyalayın', row: 'Telefonu ya da başka bir bilgisayarı bağlamak için', copy: 'Bağlantıyı kopyala', copied: 'Kopyalandı', x: 'Kapat' },
};
const sub = (id, kind = 'url') => ({ id, kind, managed: false, name: `Example ${id}`, host: 'panel.example.com', updated_unix: 1, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers: [{ id: `${id}-1`, name: 'Germany', protocol: 'hysteria2' }] });
const ALL = [sub('a'), sub('b'), sub('long'), sub('pasted', 'links'), sub('config', 'awg')];

const service = (links, all) => {
  if (location.protocol !== 'http:') return;
  const handlers = [], heard = {}, said = [];
  Object.assign(window, { calls: [], copied: [], late: [], hold: false, refuse: null, said, subs: all, away: false, noClipboard: false });
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  for (const k of ['log', 'info', 'warn', 'error', 'debug']) console[k] = (...a) => said.push(a.map((x) => x?.stack ?? (typeof x === 'object' ? JSON.stringify(x) : String(x))).join(' '));
  addEventListener('unhandledrejection', (e) => said.push('unhandled ' + JSON.stringify(e.reason)));
  Object.defineProperty(document, 'hidden', { get: () => window.away });
  Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (t) => { if (window.noClipboard) throw new Error('no'); window.copied.push(t); } } });
  const rpc = {
    'settings.get': () => ({ kill_switch: 'off', lan: true, protocol: 'auto', game: false, autoconnect: false }), 'subs.list': () => ({ subs: window.subs }), status: () => ({ state: 'off', server: 'auto', protocol: 'auto', error: '', step: '', since_unix: 1 }),
    'subs.link': ({ id }) => { if (window.refuse) throw window.refuse; return { url: links[id] }; },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      // the shell tells of the window's own events to those who listen to this window, not to all
      if (cmd === 'plugin:event|listen') { if (!a.event.startsWith('tauri://') || a.target?.kind === 'Window' && a.target.label === 'main') (heard[a.event] ??= []).push(a.handler); return 0; }
      if (cmd !== 'rpc') return null;
      if (a.method === 'subs.link') window.calls.push(a.params.id);
      if (!rpc[a.method]) throw { code: 'unknown_method' };
      if (a.method === 'subs.link' && window.hold) return new Promise((yes, no) => window.late.push(() => { try { yes(rpc[a.method](a.params)); } catch (e) { no(e); } }));
      return rpc[a.method](a.params);
    },
  };
};
// in the page
const tools = () => {
  const until = async (what, found) => { for (let i = 0; i < 100; i++) { const x = found(); if (x) return x; await new Promise((r) => setTimeout(r, 30)); } throw new Error('not on the screen: ' + what); };
  const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)], rest = () => new Promise((r) => setTimeout(r, 60));
  const press = (b) => { b.focus(); b.click(); };
  const text = (s) => $(s)?.textContent.trim() ?? '';
  const QR = 'M14 14h2v2h-2z'; // the item and the row by their symbol: the words are what is checked
  const by = (s) => $$(s).find((x) => x.innerHTML.includes(QR));
  window.t = {
    go: async (screen) => { dispatchEvent(new CustomEvent('mg-nav', { detail: screen })); await rest(); },
    // the menu of the subscription with this number, open
    menu: async (i) => {
      if (!$('.subpop')) press(await until('the name of the subscription', () => ($('.subsel')?.textContent.includes('Example') ? $('.subsel') : null)));
      const more = await until('the subscriptions', () => $$('.subpop .so-more')[i]);
      if (more.getAttribute('aria-expanded') !== 'true') press(more);
      await until('the menu', () => $('.somenu')); await rest();
      const item = by('.somenu button');
      return item ? { word: item.textContent.trim(), role: item.getAttribute('role'), after: item.previousElementSibling?.textContent.trim() } : null;
    },
    section: async () => {
      const nav = await until('the sections', () => { const b = $$('.sx-ni')[1]; return b && !b.matches('.soon') ? b : null; }); // closed until the list has come
      press(nav);
      await until('the section', () => $('.sx-sub')); await rest();
      const row = by('.sx-row');
      return row ? ['b', '.tx > span', 'button'].map((s) => row.querySelector(s).textContent.trim()) : null;
    },
    button: () => by('.somenu button') ?? by('.sx-row').querySelector('button'),
    press: async () => { press(window.t.button()); await rest(); return window.t.now(); },
    // what the window shows
    now: () => {
      const w = $('.sheet.ex-qr');
      if (!w) return null;
      const svg = w.querySelector('.ex-q svg'), n = w.querySelector('.ex-qn'), box = (e) => e.getBoundingClientRect(), side = getComputedStyle(w).direction === 'rtl' ? 'right' : 'left';
      return { sub: n && { text: n.textContent, title: n.title, spoken: document.getElementById(w.getAttribute('aria-describedby')) === n, inside: n.children.length, height: n.offsetHeight, cut: n.scrollWidth > n.clientWidth && getComputedStyle(n).textOverflow === 'ellipsis',
          reads: getComputedStyle(n).direction, starts: Math.abs(box(n)[side] - box(w.querySelector('.tx'))[side]) < 1 }, size: [w.offsetWidth, w.offsetHeight],
        name: w.getAttribute('aria-label'), modal: w.getAttribute('aria-modal'), role: w.getAttribute('role'), t: text('.ex-qr .sh-h b'), s: text('.ex-qr .tx > span:last-child'), x: w.querySelector('.back').getAttribute('aria-label'), copy: text('.ex-qr .ex-w'),
        p: text('.ex-qp'), l: text('.ex-ql b'), l2: text('.ex-ql > span:last-child'), paths: svg?.querySelectorAll('*').length ?? 0, box: svg?.getAttribute('viewBox') ?? '', d: svg?.querySelector('path').getAttribute('d') ?? '',
        focus: w.contains(document.activeElement), behind: [...w.parentElement.children].filter((x) => x !== w && !x.matches('.scrim')).every((x) => x.inert), whole: w.getBoundingClientRect().top >= 0 && w.getBoundingClientRect().bottom <= innerHeight };
    },
    // after it is closed: nothing is held, and where the keyboard is
    left: async () => { await rest(); return { open: !!$('.sheet.ex-qr, .ex-q'), inert: $$('[inert]').length, focus: document.activeElement === $('.subsel') ? 'name' : document.activeElement === by('.sx-row')?.querySelector('button') ? 'row' : document.activeElement?.tagName }; },
    key: async (key) => { document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })); await rest(); },
    copy: async () => { press($('.ex-qr .ex-w')); await rest(); return text('.ex-qr .ex-w'); },
    click: async (s) => { $(s).click(); await rest(); },
    answer: async () => { window.hold = false; window.late.splice(0).forEach((f) => f()); await rest(); },
    // every place a link could be left in
    places: () => ({ page: document.documentElement.outerHTML, title: document.title, address: location.href, kept: JSON.stringify([{ ...localStorage }, { ...sessionStorage }]), console: window.said.join('\n') }),
  };
};

// the modules a drawing has: its dots, and the three eyes as they are drawn
const EYE = ['#######', '#.....#', '#.###.#', '#.###.#', '#.###.#', '#.....#', '#######'];
const modules = ({ box, d }) => {
  const n = Number(box.split(' ')[2]) - 8, m = Array.from({ length: n }, () => Array(n).fill('.'));
  assert.equal(box, `-4 -4 ${n + 8} ${n + 8}`, 'the empty border of 4 modules');
  const eyes = d.replace(/M(\d+) (\d+)\.5a\.5 \.5 0 1 1 1 0a\.5 \.5 0 1 1-1 0/g, (_, x, y) => { m[y][x] = '#'; return ''; }).match(/M[^M]*/g);
  assert.equal(eyes.length, 3);
  for (const eye of eyes) {
    const [, x, y] = eye.match(/^M(\d+) (\d+)h7v7h-7zm/) ?? assert.fail('an eye is square outside, or a reader does not find the corners of the code: ' + eye);
    EYE.forEach((row, dy) => [...row].forEach((c, dx) => { assert.equal(m[+y + dy][+x + dx], '.', 'an eye is drawn once'); m[+y + dy][+x + dx] = c; }));
  }
  return m.map((row) => row.join(''));
};

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
  const page = (call) => evaluate(`window.t.${call}`);
  const start = async (screen, lang = 'en', chosen = 'a') => {
    await evaluate(`localStorage.clear(); localStorage.setItem('sub', ${JSON.stringify(chosen)})`);
    await open(`?screen=${screen}&lang=${lang}`);
    return screen === 'Main' ? page('menu(0)') : page('section()');
  };
  const nowhere = async (when) => { for (const [place, held] of Object.entries(await page('places()'))) assert.ok(!held.includes('personal-'), `${when}: the link is left in: ${place}`); };
  const shows = (w, link, why) => { assert.ok(w, `${why}: no window`); assert.deepEqual(modules(w), rows(link), `${why}: the code is not of its link`); };
  const gone = async (why, focus) => { const { open: still, inert, focus: at } = await page('left()'); assert.deepEqual([still, inert], [false, 0], why); if (focus) assert.equal(at, focus, `${why}: the focus`); await nowhere(why); };
  const calls = () => evaluate('window.calls.splice(0)');
  await open('');

  // ---- five languages: the words, the code, the window by its name
  for (const [lang, w] of Object.entries(WORDS)) {
    for (const screen of ['Main', 'Settings']) {
      const at = `${lang}, ${screen}`, way = await start(screen, lang);
      if (screen === 'Main') assert.deepEqual(way, { word: w.item, role: 'menuitem', after: w.copy }, at); else assert.deepEqual(way, [w.t, w.row, w.item], at);
      assert.deepEqual(await calls(), [], `${at}: the link is asked for before the press`);
      let now = await page('press()');
      assert.deepEqual(await calls(), ['a'], at);
      shows(now, LINKS.a, at);
      assert.deepEqual([now.name, now.role, now.modal, now.t, now.s, now.p, now.copy, now.x, now.l, now.paths], [w.t, 'dialog', 'true', w.t, w.s, w.p, w.copy, w.x, '', 1], at);
      const named = (id) => ({ text: `Example ${id}`, title: `Example ${id}`, spoken: true, inside: 0, height: 18, cut: false, reads: 'ltr', starts: true });
      assert.deepEqual(now.sub, named('a'), `${at}: whose link it is`);
      assert.deepEqual([now.focus, now.behind, now.whole], [true, true, true], `${at}: the focus is in it, the rest waits, all of it is seen`);
      await nowhere(at);
      assert.equal(await page('copy()'), w.copied, at);
      assert.deepEqual(await evaluate('window.copied'), [LINKS.a], at);
      await nowhere(`${at}, copied`);
      await page(`key('Escape')`); await gone(`${at}: Escape`, screen === 'Main' ? 'name' : 'row');
      // a long link has no code; it can be copied
      if (screen === 'Main') await page('menu(2)'); else await start(screen, lang, 'long');
      now = await page('press()');
      assert.deepEqual([now.t, now.s, now.l, now.l2, now.p, now.d, now.copy, now.whole], [w.t, w.s, w.l, w.l2, '', '', w.copy, true], `${at}: a long link`);
      assert.deepEqual(now.sub, named('long'), `${at}: whose long link it is`);
      await page('copy()'); assert.equal(await evaluate('window.copied.at(-1)'), LONG, at);
      await nowhere(`${at}: a long link`);
    }
  }

  // ---- whose link it is, and who has none
  await start('Main');
  shows((await page('menu(1)'), await page('press()')), LINKS.b, 'the menu of another subscription than the one in use');
  assert.deepEqual(await calls(), ['b']);
  await page(`click('.ex-qr .back')`); await gone('the cross', 'name');
  for (const i of [3, 4]) assert.equal(await page(`menu(${i})`), null, `an item for "${ALL[i].kind}"`);
  for (const id of ['pasted', 'config']) assert.equal(await start('Settings', 'en', id), null, `a row for "${id}"`);
  await start('Settings', 'en', 'b'); shows(await page('press()'), LINKS.b, 'the row is of the subscription in use');
  await page(`click('.scrim')`); await gone('a press beside the window', 'row');
  assert.deepEqual(await calls(), ['b']);

  // ---- the name of that subscription: as it is now, as text, in one line
  const call = (names) => evaluate(`window.tell('mg://subs', ${JSON.stringify({ subs: ALL.map((u) => ({ ...u, name: names[u.id] ?? u.name })) })})`);
  const FAR = 'A subscription with a name <b>longer</b> than any window would like to show in one line', FARSI = 'اشتراک خانه';
  for (const [screen, lang] of [['Main', 'en'], ['Settings', 'en'], ['Main', 'fa'], ['Settings', 'fa']]) {
    const at = `${screen}, ${lang}`, seen = async (names) => { await call(names); await page('left()'); return page('now()'); };
    await start(screen, lang); await call({ a: 'Home', b: 'Work' });
    const { sub: first, size } = await page('press()');
    assert.equal(first.text, 'Home', `${at}: renamed before the press`);
    assert.equal((await seen({ a: 'Home', b: 'Other' })).sub.text, 'Home', `${at}: another one is renamed`);
    const far = await seen({ a: FAR });
    assert.deepEqual(far.sub, { text: FAR, title: FAR, spoken: true, inside: 0, height: 18, cut: true, reads: 'ltr', starts: true }, `${at}: a long name, renamed while the window is open`);
    assert.deepEqual(far.size, size, `${at}: a long name stretches the window`);
    assert.deepEqual((await seen({ a: FARSI })).sub, { text: FARSI, title: FARSI, spoken: true, inside: 0, height: 18, cut: false, reads: 'rtl', starts: true }, `${at}: a name in Farsi`);
    for (const none of ['', '  ']) { const bare = await seen({ a: none }); assert.deepEqual([bare.sub, bare.size], [null, [size[0], size[1] - 21]], `${at}: no name, and no room for it`); shows(bare, LINKS.a, at); }
  }
  // not the one in use, but the one of the menu; and after it the next one
  await start('Main'); await page('menu(1)'); assert.equal((await page('press()')).sub.text, 'Example b', 'the name of the menu it was pressed in');
  await page(`key('Escape')`); await page('menu(0)'); assert.equal((await page('press()')).sub.text, 'Example a', 'the name after another one');
  await start('Settings', 'en', 'b'); assert.equal((await page('press()')).sub.text, 'Example b', 'the name of the subscription in use');

  // ---- what takes the window away, and what then comes too late to open it
  const others = JSON.stringify({ subs: ALL.slice(1) }), pasted = JSON.stringify({ subs: [sub('a', 'links'), ...ALL.slice(1)] });
  const ENDS = {
    'the page is hidden': `(window.away = true, document.dispatchEvent(new Event('visibilitychange')))`,
    'the window is minimized': `window.tell('tauri://resize', { width: 0, height: 0 })`,
    'the window is closed to the tray': `window.tell('tauri://close-requested', null)`,
    'another screen': `window.t.go('Routes')`,
    'the subscription is removed': `window.tell('mg://subs', ${others})`,
    'it is no subscription by a link any more': `window.tell('mg://subs', ${pasted})`,
  };
  for (const screen of ['Main', 'Settings']) {
    const more = screen === 'Main' ? { 'the menu is closed': [`window.t.key('Escape')`], 'the menu of another one': ['window.t.menu(1)'], 'a press beside the menu': [`window.t.click('.tb')`] }
      : { 'another one is in use': [`(localStorage.setItem('sub', 'b'), dispatchEvent(new StorageEvent('storage', { key: 'sub' })))`, true], 'another section': [`document.querySelector('.sx-ni').click()`] };
    for (const [why, [act, both]] of [...Object.entries(ENDS).map(([k, a]) => [k, [a, true]]), ...Object.entries(more)]) {
      if (both) {
        await start(screen); shows(await page('press()'), LINKS.a, why);
        await evaluate(act); await gone(`${screen}, ${why}`);
      }
      await start(screen); await evaluate('window.hold = true'); assert.equal(await page('press()'), null, 'a window before the answer');
      await evaluate(act); await page('answer()'); await gone(`${screen}, ${why}, and then the answer`);
    }
    // it opens again by a new press, with a new question
    await start(screen); await page('press()'); await evaluate(ENDS['the window is minimized']); await gone(screen);
    if (screen === 'Main') await page('menu(0)');
    await calls(); shows(await page('press()'), LINKS.a, 'opened again'); assert.deepEqual(await calls(), ['a']);
    // a list with the same subscription in it, and a page that is shown, change nothing
    await evaluate(`(window.tell('mg://subs', ${JSON.stringify({ subs: ALL })}), document.dispatchEvent(new Event('visibilitychange')))`); shows(await page('now()'), LINKS.a, `${screen}: the same list`);

    // ---- a refusal, no answer, an empty one: no window; what was pressed is there for another try
    for (const code of ['service_error', 'no_link', 'timeout']) {
      await start(screen); await evaluate(`window.refuse = { code: '${code}' }`);
      assert.equal(await page('press()'), null, `${screen}: a window after ${code}`); await gone(`${screen}: ${code}`);
      assert.deepEqual(await evaluate("window.said.filter((x) => x.startsWith('unhandled'))"), [], `${screen}: ${code} is left to the page`);
      await evaluate('window.refuse = null'); shows(await page('press()'), LINKS.a, `${screen}: once more after ${code}`);
    }
    // a second press when the answer has come and the window is not drawn yet: it asks nothing, and the window can be closed
    for (const second of ['null', `{ code: 'service_error' }`]) {
      await start(screen); await calls(); await evaluate('window.hold = true'); await page('press()');
      await evaluate(`(async () => { const b = window.t.button(); window.hold = false; window.late.splice(0).forEach((f) => f()); for (let i = 0; i < 50; i++) await null; window.refuse = ${second}; window.early = !document.querySelector('.ex-qr'); b.click(); })()`);
      assert.equal(await evaluate('window.early'), true, 'the second press is before the window');
      shows((await page('left()'), await page('now()')), LINKS.a, `${screen}: a second press`); assert.deepEqual(await calls(), ['a'], `${screen}: a second press asks again`);
      await page(`key('Escape')`); await gone(`${screen}: a second press, closed`, screen === 'Main' ? 'name' : 'row');
    }
    await start(screen); await evaluate(`window.__TAURI_INTERNALS__.invoke = ((was) => async (c, a) => (a?.method === 'subs.link' ? { url: '' } : was(c, a)))(window.__TAURI_INTERNALS__.invoke)`);
    assert.equal(await page('press()'), null, `${screen}: a window without a link`);
  }
  // two questions: the answer to the first one is not of the subscription that was pressed last
  await start('Main'); await evaluate('window.hold = true'); await page('press()'); await page('menu(1)'); await page('press()');
  assert.deepEqual(await calls(), ['a', 'b']); await page('answer()'); shows(await page('now()'), LINKS.b, 'two presses');
  // the clipboard refuses: "Copied" is not said
  await start('Main'); await page('press()'); await evaluate('window.noClipboard = true'); assert.equal(await page('copy()'), WORDS.en.copy);
  // "Copied" is of this window, not of the next one
  await evaluate('window.noClipboard = false'); await page('copy()'); await page(`key('Escape')`); await page('menu(1)'); assert.equal((await page('press()')).copy, WORDS.en.copy);
  // a subscription link was opened while the code is there: the form for it comes in its place
  await evaluate(`window.__TAURI_INTERNALS__.invoke = ((was) => async (c, a) => (c === 'take_link' ? 'https://panel.example.com/s/new' : was(c, a)))(window.__TAURI_INTERNALS__.invoke)`);
  await evaluate(`window.tell('mg://add', null)`); await gone('a link from outside');
}, `(${service})(${JSON.stringify(LINKS)}, ${JSON.stringify(ALL)}); (${tools})();`);
console.log('the QR code of a subscription: ok');
