// What this checks: "Update now", "Rename" and "Copy link" in a subscription's menu on Home, in five languages. Each asks the service
// for the subscription whose menu it is, not for the one in use, also when two have one name, the list comes anew or the answer is late.
// An update is seen while it runs and says how it ended; a second press during it asks nothing. The link goes to the clipboard and is in
// no other place; "Copied" is said only when it is there. A subscription without a link has neither, nor the QR code. The name
// is a field in the row's place: Enter saves, Escape leaves it and nothing else, a refusal keeps what was typed, the focus goes back.
// In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`: node tools/check-sub-menu.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

const WORDS = { // the boards'
  en: { field: 'Subscription name', items: ['Update now', 'Rename', 'Copy link', 'Show QR code', 'Remove'], copied: 'Copied', on: 'Updating…', no: 'Cancel', go: 'Save', bad: 'Couldn’t save. Try again', stale: 'The subscription server didn’t answer · using the copy from ', late: 'Couldn’t update · using the copy from ' },
  ru: { field: 'Имя подписки', items: ['Обновить сейчас', 'Переименовать', 'Скопировать ссылку', 'Показать QR-код', 'Удалить'], copied: 'Скопировано', on: 'Обновляем…', no: 'Отмена', go: 'Сохранить', bad: 'Не удалось сохранить. Попробуйте ещё раз', stale: 'Сервер подписки не ответил · используется копия от ', late: 'Не удалось обновить · используется копия от ' },
  zh: { field: '订阅名称', items: ['立即更新', '重命名', '复制链接', '显示二维码', '移除'], copied: '已复制', on: '正在更新…', no: '取消', go: '保存', bad: '保存失败，请重试', stale: '订阅服务器没有响应 · 正在使用 ', late: '更新失败 · 正在使用 ' },
  fa: { field: 'نام اشتراک', items: ['به‌روزرسانی اکنون', 'تغییر نام', 'کپی لینک', 'نمایش کد QR', 'حذف'], copied: 'کپی شد', on: 'در حال به‌روزرسانی…', no: 'لغو', go: 'ذخیره', bad: 'ذخیره نشد. دوباره امتحان کنید', stale: 'سرور اشتراک پاسخ نداد · نسخهٔ ', late: 'به‌روزرسانی نشد · نسخهٔ ' },
  tr: { field: 'Abonelik adı', items: ['Şimdi güncelle', 'Yeniden adlandır', 'Bağlantıyı kopyala', 'QR kodunu göster', 'Kaldır'], copied: 'Kopyalandı', on: 'Güncelleniyor…', no: 'İptal', go: 'Kaydet', bad: 'Kaydedilemedi. Tekrar deneyin', stale: 'Abonelik sunucusu yanıt vermedi · ', late: 'Güncellenemedi · ' },
};
const LONG = 'A subscription with a name that is longer than the sixty-four letters a person may give it';
const sub = (id, name, kind = 'url', more = {}) => ({ id, kind, managed: false, name, host: 'panel.example.com', updated_unix: 1700000000, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers: [{ id: `${id}-1`, name: 'Germany', protocol: 'hysteria2' }], ...more });
const ALL = [sub('a', 'Home'), sub('b', 'Twin'), sub('c', 'Twin'), sub('pasted', '<b>Pasted</b>', 'links'), sub('config', LONG, 'awg')];
const A = 0, B = 1, C = 2, PASTED = 3, CONFIG = 4;
const linkOf = (id) => `https://panel.example.com/s/personal-${id}`;

const service = (all) => {
  if (location.protocol !== 'http:') return;
  const handlers = [], heard = {}, said = [];
  // hold: the methods whose answers wait for answer(), early: though the service has done it; refuse: method -> code
  Object.assign(window, { calls: [], copied: [], late: [], hold: [], early: false, refuse: {}, said, subs: all, noClipboard: false });
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  window.list = (change) => { window.subs = change(window.subs); window.tell('mg://subs', { subs: window.subs }); };
  for (const k of ['log', 'info', 'warn', 'error', 'debug']) console[k] = (...a) => said.push(a.map((x) => x?.stack ?? (typeof x === 'object' ? JSON.stringify(x) : String(x))).join(' '));
  addEventListener('unhandledrejection', (e) => said.push('unhandled ' + JSON.stringify(e.reason)));
  Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (t) => { if (window.noClipboard) throw new Error('no'); window.copied.push(t); } } });
  const one = (id, change) => { window.list((l) => l.map((u) => (u.id === id ? { ...u, ...change } : u))); return window.subs.find((u) => u.id === id); };
  const rpc = {
    'settings.get': () => ({ kill_switch: 'off', lan: true, protocol: 'auto', game: false, autoconnect: false }), 'subs.list': () => ({ subs: window.subs }), status: () => ({ state: 'off', server: 'auto', protocol: 'auto', error: '', step: '', since_unix: 1 }),
    'subs.link': ({ id }) => ({ url: `https://panel.example.com/s/personal-${id}` }),
    'subs.refresh': ({ id }) => one(id, { error: window.answers ?? '' }),
    'subs.rename': ({ id, name }) => one(id, { name: name.slice(0, 64) || 'The owner’s name' }),
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return 0; }
      if (cmd !== 'rpc') return null;
      const { method, params } = a, answer = () => { if (window.refuse[method]) throw { code: window.refuse[method] }; return rpc[method](params); };
      if (['subs.link', 'subs.refresh', 'subs.rename'].includes(method)) window.calls.push([method, params]);
      if (!rpc[method]) throw { code: 'unknown_method' };
      if (window.early) { const done = answer(); return new Promise((yes) => window.late.push(() => yes(done))); }
      return window.hold.includes(method) ? new Promise((yes, no) => window.late.push(() => { try { yes(answer()); } catch (e) { no(e); } })) : answer();
    },
  };
};
// in the page
const tools = () => {
  const until = async (what, found) => { for (let i = 0; i < 100; i++) { const x = found(); if (x) return x; await new Promise((r) => setTimeout(r, 30)); } throw new Error('not on the screen: ' + what); };
  const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)], rest = (ms = 60) => new Promise((r) => setTimeout(r, ms));
  // the lists and menus come with a motion, and are pressed when it is over
  const still = () => document.getAnimations().filter((a) => a.effect.getComputedTiming().endTime < 5000).forEach((a) => a.finish());
  const text = (e) => e?.textContent.trim().replace(/[۰-۹]/g, (d) => '۰۱۲۳۴۵۶۷۸۹'.indexOf(d)) ?? null, rows = () => $$('.subpop > .so:not(.add), .subpop > .so-ren');
  window.t = {
    rest,
    list: async () => { if (!$('.subpop')) { (await until('the name of the subscription', () => (window.subs.length && $('.subsel')?.textContent.includes(window.subs[0].name.slice(0, 5)) ? $('.subsel') : null))).click(); await until('the list', () => rows().length); await rest(); still(); } },
    menu: async (i) => { await window.t.list(); const more = $$('.subpop .so-more')[i]; if (more.getAttribute('aria-expanded') !== 'true') { more.focus(); more.click(); } await until('the menu', () => $('.somenu')); await rest(); still(); return $$('.somenu [role=menuitem]').map(text); },
    press: async (n) => { const b = $$('.somenu [role=menuitem]')[n]; b.focus(); b.click(); await rest(); },
    // where an element is, for a click of the mouse
    at: (s, i = 0) => { const r = $$(s)[i].getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; },
    row: (i) => { const r = rows()[i], l = r?.querySelector('.sl'); return { name: text(r?.querySelector('.snm')), says: text(l), bad: l?.classList.contains('bad') }; },
    item: (n) => { const b = $$('.somenu [role=menuitem]')[n], cs = b && getComputedStyle(b.querySelector('svg')); return b ? { word: text(b), turns: cs.animationName === 'mg-rot', off: b.getAttribute('aria-disabled') } : null; },
    head: () => ({ turns: !!$('.icb.sync.busy'), when: $('.icb.sync')?.title ?? '', name: text($('.subsel .snm')) }),
    field: () => {
      const f = $('.so-ren input'), box = $('.so-ren'); if (!f) return null;
      const r = box.getBoundingClientRect(), p = $('.subpop').getBoundingClientRect(), s = getComputedStyle(f);
      return { row: rows().indexOf(box), value: f.value, picked: f.value.slice(f.selectionStart, f.selectionEnd), focus: document.activeElement === f, max: f.maxLength, label: f.getAttribute('aria-label'), whose: box.getAttribute('aria-label'), buttons: [...box.querySelectorAll('button')].map(text), bad: text(box.querySelector('[role=alert]')), invalid: f.getAttribute('aria-invalid'),
        reads: s.direction, side: s.textAlign, inside: r.left >= p.left && r.right <= p.right && box.scrollWidth <= box.clientWidth, whole: r.bottom <= innerHeight };
    },
    type: async (value) => { const f = $('.so-ren input'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(f, value); f.dispatchEvent(new Event('input', { bubbles: true })); await rest(); },
    key: async (key, more) => { document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...more })); await rest(); },
    now: () => ({ list: !!$('.subpop'), menu: $$('.so-more').findIndex((x) => x.getAttribute('aria-expanded') === 'true'), field: !!$('.so-ren'), focus: document.activeElement === $('.subsel') ? 'name' : $$('.so-more').includes(document.activeElement) ? $$('.so-more').indexOf(document.activeElement) : document.activeElement?.tagName }),
    answer: async () => { window.hold = []; window.early = false; window.late.splice(0).forEach((f) => f()); await rest(); },
    places: () => ({ page: document.documentElement.outerHTML, title: document.title, address: location.href, kept: JSON.stringify([{ ...localStorage }, { ...sessionStorage }]), console: window.said.join('\n'), ...(() => { // what the screen itself keeps
      const root = document.getElementById('root'), seen = new Set(), held = [], look = (x, deep) => { if (typeof x === 'string') held.push(x); else if (x && typeof x === 'object' && deep < 6 && !seen.has(x) && !(x instanceof Node)) { seen.add(x); for (const k of Object.keys(x)) look(x[k], deep + 1); } };
      for (let f = root[Object.keys(root).find((k) => k.startsWith('__reactContainer'))], all = [f]; all.length;) { f = all.pop(); if (!f) continue; if (f.stateNode?.setState) { look(f.stateNode.state, 0); for (const k of Object.keys(f.stateNode)) if (!k.startsWith('_') && !['context', 'props', 'refs', 'updater'].includes(k)) look(f.stateNode[k], 0); } all.push(f.child, f.sibling); }
      return { state: held.join('\n') };
    })() }),
  };
};

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate, send }) => {
  const page = (call) => evaluate(`window.t.${call}`);
  const start = async (lang = 'en') => { await evaluate(`localStorage.clear(); localStorage.setItem('sub', 'a')`); await open(`?screen=Main&lang=${lang}`); await page('list()'); };
  const calls = () => evaluate('window.calls.splice(0)');
  const set = (what) => evaluate(`void Object.assign(window, ${JSON.stringify(what)})`);
  const nowhere = async (when) => { for (const [place, held] of Object.entries(await page('places()'))) assert.ok(!held.includes('personal-'), `${when}: the link is left in: ${place}`); };
  const quiet = async (when) => assert.deepEqual(await evaluate('window.said.filter((x) => /unhandled|Warning|Error/.test(x))'), [], `${when}: said to the console`);
  // real ones: the page is drawn anew between the handlers of one click, and a key goes on to what has the focus by then
  const click = async (s, i = 0, times = 1) => { const [x, y] = await page(`at('${s}', ${i})`); for (let n = 1; n <= times; n++) for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: n }); await page('rest()'); };
  const CODES = { Enter: [13, '\r'], Escape: [27], ArrowDown: [40], ArrowUp: [38], Tab: [9] };
  const key = async (name, repeat = 0) => { const [code, text] = CODES[name], k = { key: name, code: name, windowsVirtualKeyCode: code, text }; for (let i = 0; i <= repeat; i++) await send('Input.dispatchKeyEvent', { type: 'keyDown', autoRepeat: i > 0, ...k }); await send('Input.dispatchKeyEvent', { type: 'keyUp', ...k, text: undefined }); await page('rest()'); };
  const rename = async (i) => { await page(`menu(${i})`); await page('press((document.querySelectorAll(".somenu [role=menuitem]").length === 5 ? 1 : 0))'); return page('field()'); };
  await send('Emulation.setFocusEmulationEnabled', { enabled: true }); // a window without the focus stops its motions
  await open('');

  // ---- five languages
  for (const [lang, w] of Object.entries(WORDS)) {
    await start(lang);
    assert.deepEqual(await page(`menu(${B})`), w.items, lang);
    for (const i of [PASTED, CONFIG]) assert.deepEqual(await page(`menu(${i})`), [w.items[1], w.items[4]], `${lang}: the menu of "${ALL[i].kind}"`);
    assert.deepEqual(await calls(), [], `${lang}: asked before a press`);

    // the update: of the menu's subscription, once, seen while it runs and after
    await page(`menu(${B})`); await set({ hold: ['subs.refresh'] }); await click('.somenu [role=menuitem]');
    assert.deepEqual([await page(`row(${B})`), await page('item(0)')], [{ name: 'Twin', says: w.on, bad: false }, { word: w.items[0], turns: true, off: 'true' }], `${lang}: it runs`);
    assert.equal((await page('head()')).turns, false, `${lang}: the one in use is not the one that is updated`);
    for (const i of [A, C]) assert.notEqual((await page(`row(${i})`)).says, w.on, `${lang}: another one`);
    await click('.somenu [role=menuitem]'); assert.deepEqual(await calls(), [['subs.refresh', { id: 'b' }]], `${lang}: a second press while it runs`);
    await page('rest(800)'); await page('answer()');
    const { when } = await page('head()');
    assert.match(when, /\d/); assert.deepEqual([await page(`row(${B})`), await page('item(0)')], [{ name: 'Twin', says: when, bad: false }, { word: w.items[0], turns: false, off: 'false' }], `${lang}: updated`);
    await set({ answers: 'fetch_failed' }); await page('press(0)'); await page('rest(850)');
    let row = await page(`row(${B})`); assert.ok(row.says.startsWith(w.stale) && row.bad, `${lang}: ${row.says}`);
    await set({ answers: '', refuse: { 'subs.refresh': 'timeout' } }); await evaluate(`window.list((l) => l.map((u) => ({ ...u, error: '' })))`); await page('press(0)'); await page('rest(850)');
    row = await page(`row(${B})`); assert.ok(row.says.startsWith(w.late) && row.bad, `${lang}: ${row.says}`);
    await set({ refuse: {} }); await calls();

    // the link
    await click('.somenu [role=menuitem]', 2);
    assert.deepEqual([await calls(), await evaluate('window.copied'), (await page('item(2)')).word], [[['subs.link', { id: 'b' }]], [linkOf('b')], w.copied], `${lang}: copied`);
    await nowhere(lang);
    if (lang === 'en') { await page('rest(2100)'); assert.equal((await page('item(2)')).word, w.items[2], 'the word goes'); }

    // the name
    await click('.somenu [role=menuitem]', 1);
    const f = await page('field()'), side = lang === 'fa' ? 'right' : 'left';
    assert.deepEqual(f, { row: B, value: 'Twin', picked: 'Twin', focus: true, max: 64, label: w.field, whose: 'Twin', buttons: [w.no, w.go], bad: null, invalid: 'false', reads: 'ltr', side, inside: true, whole: true }, `${lang}: the field`);
    await page('type("خانه VPN")'); assert.deepEqual([(await page('field()')).reads, (await page('field()')).side], ['rtl', side], `${lang}: a name in Farsi`);
    await page('type("VPN خانه")'); assert.equal((await page('field()')).reads, 'ltr', lang);
    await set({ refuse: { 'subs.rename': 'service_error' } }); await key('Enter');
    const { value, bad, invalid, focus } = await page('field()'); assert.deepEqual([value, bad, invalid, focus], ['VPN خانه', w.bad, 'true', true], `${lang}: refused`);
    await set({ refuse: {} }); await click('.so-ren button', 1);
    assert.deepEqual(await calls(), [0, 0].map(() => ['subs.rename', { id: 'b', name: 'VPN خانه' }]), lang);
    assert.deepEqual([await page(`row(${B})`).then((r) => r.name), await page(`row(${C})`).then((r) => r.name), await page('now()')], ['VPN خانه', 'Twin', { list: true, menu: -1, field: false, focus: B }], `${lang}: saved`);
    await quiet(lang);
  }

  // ---- the update
  await start(); await page(`menu(${A})`); await set({ hold: ['subs.refresh'] }); await page('press(0)');
  assert.equal((await page('head()')).turns, true, 'of the one in use: its own button turns too'); await click('.icb.sync'); await page(`menu(${B})`); await page('press(0)');
  assert.deepEqual(await calls(), [['subs.refresh', { id: 'a' }], ['subs.refresh', { id: 'b' }]], 'two at a time, each once');
  // the list comes in another order, and without one of them; the answers find their own
  await evaluate('window.list((l) => [l[2], l[1], l[3]])');
  assert.deepEqual((await Promise.all([0, 1, 2].map((i) => page(`row(${i})`)))).map((r) => r.says === WORDS.en.on), [false, true, false], 'the list in another order');
  assert.equal((await page('now()')).menu, 1, 'the menu stays with its subscription');
  await page('rest(800)'); await page('answer()'); assert.ok((await page('row(1)')).says.startsWith('Updated ')); assert.ok(!(await page('row(0)')).says.startsWith('Updated '));
  await page('key("Escape")'); await page('key("Escape")'); await page('list()'); assert.ok(!(await page('row(1)')).says.startsWith('Updated '), 'how it ended goes with the list');
  // closed while it runs: how it ended is not kept for the next time; open again by then, it is said
  for (const refuse of [{}, { 'subs.refresh': 'timeout' }]) {
    await start(); await page(`menu(${B})`); const { says } = await page(`row(${B})`); await set({ hold: ['subs.refresh'], refuse }); await page('press(0)'); await page('key("Escape")'); await page('key("Escape")'); await page('rest(800)'); await page('answer()');
    await page('list()'); assert.deepEqual(await page(`row(${B})`), { name: 'Twin', says, bad: false }, `it ended with the list closed: ${JSON.stringify(refuse)}`);
  }
  await start(); await page(`menu(${B})`); await set({ hold: ['subs.refresh'] }); await page('press(0)'); await page('key("Escape")'); await page('key("Escape")'); await page('list()'); await page('rest(800)'); await page('answer()');
  assert.ok((await page(`row(${B})`)).says.startsWith('Updated '), 'the list is open again when it ends');
  // refused, and then the service has got a newer copy by itself
  await start(); await page(`menu(${B})`); await set({ refuse: { 'subs.refresh': 'timeout' } }); await page('press(0)'); await page('rest(850)'); assert.equal((await page(`row(${B})`)).bad, true);
  await evaluate(`window.list((l) => l.map((u) => (u.id === 'b' ? { ...u, updated_unix: u.updated_unix + 3600 } : u)))`); await page('rest()'); const newer = await page(`row(${B})`); assert.ok(newer.says.startsWith('Updated ') && !newer.bad, `a newer copy after a refusal: ${newer.says}`);
  // one that runs outlives the screen: no second question from the new one
  await start(); await page(`menu(${A})`); await set({ hold: ['subs.refresh'] }); await page('press(0)');
  await evaluate(`(dispatchEvent(new CustomEvent('mg-nav', { detail: 'Routes' })), window.t.rest().then(() => dispatchEvent(new CustomEvent('mg-nav', { detail: 'Main' }))))`);
  await page(`menu(${A})`); assert.equal((await page('item(0)')).turns, true); await page('press(0)'); assert.deepEqual(await calls(), [['subs.refresh', { id: 'a' }]], 'after another screen');
  await page('rest(800)'); await set({ refuse: { 'subs.refresh': 'timeout' } }); await page('answer()'); assert.equal((await page('item(0)')).turns, false, 'it ends on the new screen, with no event about the list'); await quiet('the update');

  // ---- the link
  await start(); await page(`menu(${A})`);
  for (const no of [{ refuse: { 'subs.link': 'no_link' } }, { refuse: {}, noClipboard: true }]) { await set(no); await page('press(2)'); assert.equal((await page('item(2)')).word, 'Copy link', JSON.stringify(no)); }
  await set({ noClipboard: false }); assert.deepEqual(await evaluate('window.copied'), []); await quiet('no link');
  // said once, and then refused: it is not said again
  await page('press(2)'); await set({ noClipboard: true }); await page('press(2)'); assert.equal((await page('item(2)')).word, 'Copy link', 'refused after "Copied"'); await set({ noClipboard: false });
  // two presses: the later one is in the clipboard; the menu is closed: what comes then touches nothing
  await set({ copied: [], hold: ['subs.link'] }); await page('press(2)'); await page(`menu(${C})`); await page('press(2)'); await page('answer()');
  assert.deepEqual([await evaluate('window.copied'), (await page('item(2)')).word], [[linkOf('c')], 'Copied'], 'two presses'); await page(`menu(${B})`); assert.equal((await page('item(2)')).word, 'Copy link', '"Copied" is of its own menu');
  for (const [why, act] of Object.entries({ 'the menu is closed': 'window.t.key("Escape")', 'the menu is closed and opened again': `window.t.key("Escape").then(() => window.t.menu(${B}))`, 'the subscription is removed': 'window.list((l) => l.filter((u) => u.id !== "b"))', 'another screen': `(dispatchEvent(new CustomEvent('mg-nav', { detail: 'Routes' })), window.t.rest())` })) {
    await start(); await page(`menu(${B})`); await set({ hold: ['subs.link'] }); await page('press(2)'); await evaluate(act); await page('answer()'); assert.deepEqual(await evaluate('window.copied'), [], why); await nowhere(why);
  }

  // ---- the name
  await start();
  for (const [why, i, act] of [['Enter', B, () => key('Enter')], ['the button', B, () => click('.so-ren button', 1)], ['spaces around it', B, async () => { await page('type("  Twin ")'); await key('Enter'); }], ['a long name of the owner', CONFIG, () => key('Enter')], ['Cancel', B, async () => { await page('type("Other")'); await click('.so-ren button'); }], ['Escape', B, async () => { await page('type("Other")'); await key('Escape'); }]]) {
    assert.equal((await rename(i)).value, ALL[i].name, why); await act();
    assert.deepEqual([await calls(), (await page(`row(${i})`)).name, await page('now()')], [[], ALL[i].name, { list: true, menu: -1, field: false, focus: i }], `${why}: nothing is asked, and only the field goes`);
  }
  assert.equal((await rename(PASTED)).value, '<b>Pasted</b>', 'a name is text'); assert.equal(await evaluate(`document.querySelectorAll('.subpop b b').length`), 0);
  // the keyboard alone: down to the item, Enter held a moment too long, Enter
  await key('Escape'); await page(`menu(${B})`); await key('ArrowUp'); await key('ArrowDown'); await key('ArrowDown'); await key('Enter', 3);
  assert.deepEqual(await page('field()').then((f) => [f?.value, f?.focus]), ['Twin', true], 'Enter held down on the item');
  await send('Input.insertText', { text: 'Дача' }); await key('Enter');
  assert.deepEqual([await calls(), await page('row(1)').then((r) => r.name), await page('row(2)').then((r) => r.name), await page('now()')], [[['subs.rename', { id: 'b', name: 'Дача' }]], 'Дача', 'Twin', { list: true, menu: -1, field: false, focus: B }]);
  // an input method's own Enter and Escape are not the field's
  await rename(B); await page('type("拼音")'); for (const k of ['Enter', 'Escape']) for (const more of [{ isComposing: true }, { keyCode: 229 }]) await page(`key('${k}', ${JSON.stringify(more)})`);
  assert.deepEqual([await calls(), (await page('field()'))?.value], [[], '拼音'], 'an input method');
  // empty: the owner's name comes back. The one in use: its name over the list too
  await page('type("")'); await key('Enter'); assert.deepEqual([await calls(), (await page('row(1)')).name], [[['subs.rename', { id: 'b', name: '' }]], 'The owner’s name']);
  await rename(A); await page('type("Work")'); await key('Enter'); assert.equal((await page('head()')).name, 'Work'); await calls();
  // a slow answer: no second question, no typing over it; left meanwhile, it opens and closes nothing
  await rename(C); await page('type("Slow")'); await set({ hold: ['subs.rename'] }); await key('Enter'); await key('Enter'); await click('.so-ren button', 1);
  assert.equal(await evaluate(`document.querySelector('.so-ren input').readOnly`), true); assert.deepEqual(await calls(), [['subs.rename', { id: 'c', name: 'Slow' }]], 'asked once');
  await key('Escape'); assert.equal((await rename(A)).value, 'Work'); await page('type("Mine")'); await page('answer()');
  assert.deepEqual([await page('field()').then((f) => [f.row, f.value, f.focus]), (await page(`row(${C})`)).name], [[A, 'Mine', true], 'Slow'], 'a late answer');
  // the list comes anew: in another order, with that name changed elsewhere, without it
  await evaluate(`(document.querySelector('.so-ren input').setSelectionRange(2, 2), window.kept = document.querySelector('.so-ren input'), window.list((l) => [l[3], ...l.filter((u) => u.id !== 'pasted' && u.id !== 'b')]))`); await page('rest()');
  assert.deepEqual([await page('field()').then((f) => [f.row, f.value, f.focus]), await evaluate(`window.kept === document.querySelector('.so-ren input') && window.kept.selectionStart`)], [[1, 'Mine', true], 2], 'the list in another order');
  await evaluate(`window.list((l) => l.map((u) => (u.id === 'a' ? { ...u, name: 'Elsewhere' } : u)))`); await page('rest()'); assert.equal((await page('field()')).value, 'Mine', 'renamed elsewhere');
  await evaluate(`window.list((l) => l.filter((u) => u.id !== 'a'))`); await page('rest()'); assert.deepEqual(await page('now()'), { list: true, menu: -1, field: false, focus: 'name' }, 'removed'); await calls();
  // renamed elsewhere while the answer is on its way: the later name stays
  await start(); await rename(B); await page('type("Mine")'); await set({ early: true }); await key('Enter'); await evaluate(`window.list((l) => l.map((u) => (u.id === 'b' ? { ...u, name: 'Elsewhere' } : u)))`); await page('answer()');
  assert.deepEqual([(await page(`row(${B})`)).name, (await page('now()')).field], ['Elsewhere', false], 'an answer older than the list');
  // removed while its answer is awaited
  await start(); await rename(B); await page('type("Gone")'); await set({ hold: ['subs.rename'], refuse: { 'subs.rename': 'unknown_subscription' } }); await key('Enter'); await evaluate(`window.list((l) => l.filter((u) => u.id !== 'b'))`); await page('answer()');
  assert.deepEqual([(await page('now()')).field, (await page('row(1)')).name], [false, 'Twin']); await quiet('the name');

  // ---- the menu, the list and what is beside them
  await start(); await page(`menu(${B})`);
  await key('Escape'); assert.deepEqual(await page('now()'), { list: true, menu: -1, field: false, focus: B }, 'Escape: the menu');
  await key('Escape'); assert.deepEqual(await page('now()'), { list: false, menu: -1, field: false, focus: 'name' }, 'Escape: the list');
  await page(`menu(${B})`); await evaluate(`window.list((l) => l.filter((u) => u.id !== 'b'))`); await page('rest()'); assert.deepEqual(await page('now()'), { list: true, menu: -1, field: false, focus: 'name' }, 'the menu of a removed one is not another one’s');
  await start(); await rename(B); await page(`menu(${A})`); assert.equal((await page('now()')).field, false, 'the menu of another one');
  await key('Escape'); await rename(B); await page('type("Other")'); await click('.tb'); assert.deepEqual([(await page('now()')).list, await calls()], [false, []], 'a click beside it'); await page('list()'); assert.equal(await page('field()'), null, 'and it is not there again');
  // a double click: its second half falls on what has come under the pointer
  for (const [s, n] of [['.so-ren button', 0], ['.so-ren button', 1]]) { await rename(A); await click(s, n, 2); assert.deepEqual([(await page('now()')).list, await evaluate(`localStorage.getItem('sub')`)], [true, 'a'], `a double click on button ${n}`); }
  await page(`menu(${A})`); await click('.somenu [role=menuitem]', 1, 2); assert.equal((await page('now()')).field, true, 'a double click on "Rename"');
  await evaluate(`document.querySelectorAll('.so-ren button').forEach((b) => b.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 2 })))`); await page('rest()'); assert.equal((await page('now()')).field, true, 'and when it falls on a button of the field');
  await quiet('the menu');
}, `(${service})(${JSON.stringify(ALL)}); (${tools})();`);
console.log('the menu of a subscription: ok');
