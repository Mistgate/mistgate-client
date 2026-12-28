// What this checks: the hotkey that turns the VPN on and off. Its row in Settings > Connection: not set, waiting for the keys, without
// Ctrl, Alt or Shift, keys that other programs need, keys that another program has, set; the board's words in five languages, nothing cut
// or over its neighbour, real keys and the focus, Escape, the cross, another layout. The combination before stays until a new one is
// taken, and does nothing while the row waits. At the start it is asked for again, and one that is not free is said in the row only.
// A press, with any screen open: what the button of the tray's panel does, one thing for each answer of the service, and the one
// notification that it ends with. In a browser, on the built pages (dist) over a stand-in of the service and of the shell; what Windows
// is asked for is hotkey.rs, with tests of its own. Run after `pnpm build`: node tools/check-hotkey.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

const WORDS = { // t, s: the row; none, set; wait; x, cancel: the cross; mod, need, busy: what it says of the keys; said: on, off, closed
  en: { t: 'Hotkey', s: 'Turns VPN on and off even when the window is closed', none: 'Not set', set: 'Set', wait: 'Press the keys…', x: 'Remove hotkey', cancel: 'Cancel', mod: 'Add Ctrl, Alt or Shift', need: 'Other programs need this hotkey', busy: 'Another program already uses this hotkey', said: ['VPN is on', 'VPN is off', 'VPN is off, the internet is blocked'] },
  ru: { t: 'Горячая клавиша', s: 'Включает и выключает VPN, даже когда окно закрыто', none: 'Не задана', set: 'Задать', wait: 'Нажмите сочетание…', x: 'Убрать сочетание', cancel: 'Отмена', mod: 'Добавьте Ctrl, Alt или Shift', need: 'Такое сочетание нужно другим программам', busy: 'Сочетание занято другой программой', said: ['VPN включён', 'VPN выключен', 'VPN выключен, интернет закрыт'] },
  zh: { t: '快捷键', s: '即使窗口已关闭，也能开关 VPN', none: '未设置', set: '设置', wait: '请按下组合键…', x: '移除快捷键', cancel: '取消', mod: '请加上 Ctrl、Alt 或 Shift', need: '其他程序需要此组合键', busy: '该组合键已被其他程序占用', said: ['VPN 已开启', 'VPN 已关闭', 'VPN 已关闭，网络已阻断'] },
  fa: { t: 'کلید میان‌بر', s: '‏VPN را روشن و خاموش می‌کند، حتی وقتی پنجره بسته است', none: 'تنظیم نشده', set: 'تنظیم', wait: 'کلیدها را بزنید…', x: 'حذف کلید', cancel: 'لغو', mod: '‏Ctrl، Alt یا Shift را اضافه کنید', need: 'برنامه‌های دیگر به این کلیدها نیاز دارند', busy: 'برنامه دیگری از این کلیدها استفاده می‌کند', said: ['‏VPN روشن شد', '‏VPN خاموش شد', '‏VPN خاموش شد، اینترنت مسدود است'] },
  tr: { t: 'Kısayol tuşu', s: 'Pencere kapalıyken bile VPN’i açıp kapatır', none: 'Ayarlanmadı', set: 'Ayarla', wait: 'Tuşlara basın…', x: 'Kısayolu kaldır', cancel: 'İptal', mod: 'Ctrl, Alt ya da Shift ekleyin', need: 'Bu kısayol başka programlara gerekli', busy: 'Bu kısayolu başka program kullanıyor', said: ['VPN açıldı', 'VPN kapatıldı', 'VPN kapatıldı, internet engelli'] },
};

// ---- the service and the shell. In localStorage, over a reload: the hotkey that is kept, `taken`: what another program has, `first`: the status
const service = () => {
  if (location.protocol !== 'http:') return;
  const handlers = [], heard = {}, said = [];
  const S = (window.S = { said, sent: [], notes: [], held: '', late: [], hold: '', refuse: '', always: false, status: JSON.parse(localStorage.getItem('first') ?? '{"state":"off"}') });
  const full = () => ({ step: '', since_unix: 1, server: 'auto', protocol: 'auto', error: '', ...S.status });
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  S.now = (status) => { S.status = status; window.tell('mg://status', full()); };
  addEventListener('unhandledrejection', (e) => said.push('unhandled ' + JSON.stringify(e.reason)));
  addEventListener('error', (e) => said.push('error ' + e.message));
  const goes = () => { if (!S.quiet) S.now({ state: 'connecting', step: 'resolve' }); return full(); };
  const rpc = {
    status: full, 'settings.get': () => ({ kill_switch: S.always ? 'always' : 'while', mode: 'vpn', lan: true, protocol: 'auto', game: false, autoconnect: false }),
    'subs.list': () => ({ subs: [{ id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: 1, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers: [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }, { id: 's2', name: 'Oz', protocol: 'awg' }] }] }),
    connect: goes, 'pause.end': goes, disconnect: () => { S.now(S.always ? { state: 'blocked', error: 'kill_switch' } : { state: 'off' }); return full(); },
  };
  const shell = {
    // as hotkey.rs answers
    set_hotkey: ({ keys }) => {
      S.sent.push('hold ' + keys);
      if (/^(Ctrl|Shift)\+.$|^Alt\+F4$/.test(keys)) return 'need';
      if (JSON.parse(localStorage.getItem('taken') ?? '[]').includes(keys)) return 'busy';
      S.held = keys;
      return 'set';
    },
    notify: ({ title, body }) => { S.notes.push([title, body]); }, show_main: ({ screen }) => { S.sent.push('open ' + screen); },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return 0; }
      const key = cmd === 'rpc' ? a.method : cmd, does = cmd === 'rpc' ? rpc[a.method] : shell[cmd], x = cmd === 'rpc' ? a.params : a;
      if (['connect', 'disconnect', 'pause.end'].includes(key)) S.sent.push(key === 'connect' ? `connect ${x.server} ${x.sub}` : key);
      if (S.refuse === key) throw { code: S.code };
      if (!does) { if (cmd === 'rpc') throw { code: 'unknown_method' }; return null; }
      return S.hold === key ? new Promise((yes) => S.late.push(() => yes(does(x)))) : does(x);
    },
  };
};
// in the page. rest() waits for the turns that an answer and a drawing take, not for a time
const tools = () => {
  const $ = (s) => document.querySelector(s), seen = (e) => !!e && e.checkVisibility() && e.offsetWidth > 0;
  const rest = async () => { for (let i = 0; i < 12; i++) await new Promise((r) => { const c = new MessageChannel(); c.port1.onmessage = () => { c.port1.close(); r(); }; c.port2.postMessage(0); }); };
  const box = (e) => { const at = document.createRange(); at.selectNodeContents(e); return at.getBoundingClientRect(); };
  window.t = {
    rest,
    go: async (screen) => { dispatchEvent(new CustomEvent('mg-nav', { detail: screen })); await rest(); },
    section: async (i) => { document.querySelectorAll('.sx-ni')[i].click(); await rest(); },
    at: (s) => { const e = $(s); e.scrollIntoView({ block: 'center' }); const b = e.getBoundingClientRect(); return [b.left + b.width / 2, b.top + b.height / 2]; },
    altgr: async (code, key) => { document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { code, key, modifierAltGraph: true, bubbles: true, cancelable: true })); await rest(); },
    press: async (n = 1) => { for (let i = 0; i < n; i++) window.tell('mg://hotkey', null); await rest(); },
    answer: async () => { S.hold = ''; S.late.splice(0).forEach((f) => f()); await rest(); },
    now: async (status) => { S.now(status); await rest(); },
    take: () => ({ sent: S.sent.splice(0), notes: S.notes.splice(0) }),
    row: () => {
      const r = $('.ex-hk');
      if (!r) return null;
      const words = [...r.querySelectorAll('.tx b, .tx > span:not([role]), .ex-wn')].filter(seen), kids = [...r.children].filter(seen), f = r.querySelector('.ex-f'), er = r.querySelector('.ex-wn'), b = [...r.querySelectorAll('button')];
      const rects = kids.map((x) => x.getBoundingClientRect()).sort((x, y) => x.left - y.left), own = r.getBoundingClientRect();
      return {
        t: words[0].textContent, s: words[1].textContent, field: f.querySelector('kbd') ? [...f.querySelectorAll('kbd')].map((k) => k.textContent).join('+') : f.textContent, signs: [...f.querySelectorAll('i')].filter(seen).length,
        er: er ? er.textContent : '', told: er?.closest('[role=status]') === r.querySelector('.tx > [role=status]') && seen(er.querySelector('.gl')), amber: f.classList.contains('bad'),
        buttons: b.map((x) => x.getAttribute('aria-label') ?? (x.querySelector('kbd') ? 'keys' : x.textContent)), title: b[0].title, of: document.getElementById(b[0].getAttribute('aria-describedby').split(' ')[0])?.textContent,
        focus: b.indexOf(document.activeElement), after: r.previousElementSibling.querySelector('.sw')?.getAttribute('aria-checked') !== undefined && !!r.previousElementSibling.querySelector('.g-shield-check'),
        whole: rects.every((x, i) => !i || x.left >= rects[i - 1].right - 1) && rects[0].left >= own.left - 1 && rects.at(-1).right <= own.right + 1 && [...words, ...kids, ...r.querySelectorAll('kbd')].every((x) => x.scrollWidth <= x.clientWidth + 1)
          && words.every((x, i) => !i || box(x).top >= box(words[i - 1]).bottom - 2) && box(words.at(-1)).bottom <= own.bottom && words.every((x) => { const a = box(x), c = r.querySelector('.tx').getBoundingClientRect(); return a.left >= c.left - 1 && a.right <= c.right + 1; }),
      };
    },
  };
};

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate, send }) => {
  const page = (call) => evaluate(`window.t.${call}`), row = () => page('row()'), take = () => page('take()'), held = () => evaluate('S.held'), kept = () => evaluate(`localStorage.getItem('hotkey')`);
  const set = (x) => evaluate(`Object.assign(S, ${JSON.stringify(x)})`);
  const MODS = { Alt: 1, Ctrl: 2, Win: 4, Shift: 8 }, NAMES = { Alt: 'AltLeft', Ctrl: 'ControlLeft', Win: 'MetaLeft', Shift: 'ShiftLeft' };
  // real keys: the modifiers go down first, as under a hand. key: what the layout types there
  const type = async (code, mods = [], { key = code, times = 1, text } = {}) => {
    let m = 0;
    for (const x of mods) { m |= MODS[x]; await send('Input.dispatchKeyEvent', { type: 'rawKeyDown', code: NAMES[x], key: { Ctrl: 'Control', Win: 'Meta' }[x] ?? x, modifiers: m }); }
    for (let i = 0; i < times; i++) await send('Input.dispatchKeyEvent', { type: text ? 'keyDown' : 'rawKeyDown', code, key, modifiers: m, autoRepeat: i > 0, windowsVirtualKeyCode: { Enter: 13, Escape: 27, Tab: 9, Space: 32 }[code] ?? 0, text });
    await send('Input.dispatchKeyEvent', { type: 'keyUp', code, key, modifiers: m });
    for (const x of mods) await send('Input.dispatchKeyEvent', { type: 'keyUp', code: NAMES[x], key: x });
    await page('rest()');
  };
  const enter = (times) => type('Enter', [], { text: '\r', times }), space = () => type('Space', [], { key: ' ', text: ' ' });
  const click = async (s) => { const [x, y] = await page(`at(${JSON.stringify(s)})`); for (const type of ['mousePressed', 'mouseReleased']) await send('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 }); await page('rest()'); };
  const silent = async (at) => assert.deepEqual(await evaluate('window.S?.said ?? []'), [], at);
  // the window starts anew
  const start = async (lang, { hotkey, taken = [], first = { state: 'off' }, more = {} } = {}, screen = 'Settings') => {
    await silent('before the next start');
    const all = { lang, ...(hotkey ? { hotkey } : {}), taken: JSON.stringify(taken), first: JSON.stringify(first), ...more };
    await evaluate(`sessionStorage.clear(); localStorage.clear(); for (const [k, x] of Object.entries(${JSON.stringify(all)})) localStorage.setItem(k, x)`);
    await open(''); await page('rest()');
    if (screen) await page(`go('${screen}')`);
  };
  await send('Emulation.setFocusEmulationEnabled', { enabled: true });
  await open('');

  // ---- every state, in five languages
  for (const [lang, w] of Object.entries(WORDS)) {
    const is = async (at, { field, er = '', buttons, focus }) => {
      const x = await row(), keys = field.includes('+');
      assert.deepEqual([x.t, x.s, x.field, x.er, x.buttons, x.focus], [w.t, w.s, field, er, buttons, focus], `${lang}: ${at}`);
      assert.deepEqual([x.amber, x.told, x.whole, x.of, x.after, x.signs, x.title], [!!er, !!er, true, buttons[0] === w.cancel ? w.wait : w.t, true, keys ? field.split('+').length - 1 : 0, keys ? w.set : ''], `${lang}: ${at}: how it looks and what it is told by`);
    };
    await start(lang, { taken: ['Ctrl+Alt+Shift+F12'] });
    await is('not set', { field: w.none, buttons: [w.set], focus: -1 });
    await click('.ex-hk .lsb');
    await is('waiting', { field: w.wait, buttons: [w.cancel], focus: 0 });
    await type('KeyM');
    await is('no Ctrl, Alt or Shift', { field: w.wait, er: w.mod, buttons: [w.cancel], focus: 0 });
    await type('KeyC', ['Ctrl']);
    await is('needed by programs', { field: 'Ctrl+C', er: w.need, buttons: ['keys', w.cancel], focus: 1 });
    await type('F12', ['Ctrl', 'Alt', 'Shift']);
    await is('another program has it', { field: 'Ctrl+Alt+Shift+F12', er: w.busy, buttons: ['keys', w.cancel], focus: 1 });
    await type('KeyM', ['Ctrl', 'Alt'], { key: 'ь' }); // the Russian layout
    await is('set', { field: 'Ctrl+Alt+M', buttons: ['keys', w.x], focus: 0 });
    assert.deepEqual([await held(), await kept()], ['Ctrl+Alt+M', 'Ctrl+Alt+M'], lang);
    // what a press says
    await take();
    await page('press()');
    assert.deepEqual(await take(), { sent: ['connect auto u1'], notes: [] }, `${lang}: not on yet`);
    await page(`now({ state: 'connected', server: 'Narnia', server_id: 's1', protocol: 'hysteria2' })`);
    assert.deepEqual(await take(), { sent: [], notes: [[w.said[0], '']] }, `${lang}: on`);
    await page('press()');
    assert.deepEqual(await take(), { sent: ['disconnect'], notes: [[w.said[1], '']] }, `${lang}: off`);
    await set({ always: true, status: { state: 'connected', server: 'Narnia', server_id: 's1', protocol: 'hysteria2' } });
    await page('press()');
    assert.deepEqual(await take(), { sent: ['disconnect'], notes: [[w.said[2], '']] }, `${lang}: off, and the internet is closed`);
    // not free at the start
    await start(lang, { hotkey: 'Ctrl+Alt+M', taken: ['Ctrl+Alt+M'] });
    await is('not free at the start', { field: 'Ctrl+Alt+M', er: w.busy, buttons: ['keys', w.x], focus: -1 });
    assert.deepEqual(await take(), { sent: ['hold Ctrl+Alt+M'], notes: [] }, `${lang}: nothing pops up`);
  }

  // ---- the keys, in one language
  const w = WORDS.en, field = async () => { const x = await row(); return [x.field, x.er]; };
  await start('en', { hotkey: 'Ctrl+Alt+M' });
  assert.deepEqual([await held(), (await take()).sent], ['Ctrl+Alt+M', ['hold Ctrl+Alt+M']], 'at the start the kept one is asked for');
  assert.deepEqual(await field(), ['Ctrl+Alt+M', '']);
  // not waiting, the screen takes no keys
  await type('KeyK', ['Ctrl', 'Alt']);
  assert.deepEqual([await held(), (await take()).sent], ['Ctrl+Alt+M', []], 'keys count only when they are asked for');
  // from the keyboard: Enter held down opens the row once and does not press the cross that takes the place
  await evaluate(`document.querySelector('.ex-hk button').focus()`);
  await enter(4);
  assert.deepEqual(await field(), [w.wait, ''], 'Enter held down');
  for (const [code, mods] of [['Tab', []], ['Tab', ['Shift']], ['CapsLock', []], ['KeyM', ['Win']], ['KeyM', ['Ctrl', 'Win']]]) {
    await type(code, mods);
    assert.deepEqual([await field(), (await row()).focus], [[w.wait, ''], 0], `${mods.join('+')} ${code} is not taken`);
  }
  for (const [code, mods, tried, er] of [['F5', [], '', w.mod], ['Space', ['Ctrl', 'Alt'], 'Ctrl+Alt+Space', w.need], ['KeyV', ['Ctrl'], 'Ctrl+V', w.need], ['Digit1', ['Ctrl'], 'Ctrl+1', w.need], ['KeyA', ['Shift'], 'Shift+A', w.need], ['F4', ['Alt'], 'Alt+F4', w.need], ['Home', ['Shift'], 'Shift+Home', w.need]]) {
    await type(code, mods);
    assert.deepEqual(await field(), [tried || w.wait, er], `${mods.join('+')} ${code}`);
  }
  await page(`altgr('KeyQ', '@')`); // AltGr: the layout types a character with these keys
  assert.deepEqual(await field(), ['Ctrl+Alt+Q', w.need], 'AltGr with a character');
  assert.deepEqual([await held(), await kept()], ['Ctrl+Alt+M', 'Ctrl+Alt+M'], 'the one before is held through all of this');
  // the one before does nothing meanwhile, and pressed here it is chosen again
  await take();
  await page('press()');
  assert.deepEqual([await field(), await take(), (await row()).focus], [['Ctrl+Alt+M', ''], { sent: [], notes: [] }, 0], 'the one before, while the row waits');
  await page('press()');
  assert.deepEqual((await take()).sent, ['connect auto u1'], 'and after it');
  // Escape, the cross, a press elsewhere, another section, a window that is hidden: the one before stays
  for (const [how, stop, focus] of [['Escape', () => type('Escape'), 0], ['Escape after a refusal', async () => { await type('KeyC', ['Ctrl']); await type('Escape'); }, 0], ['Space on the cross', space, 0], ['Enter on the cross', () => enter(), 0], ['the cross', () => click('.ex-hk .lsb.ico'), 0], ['the cross after a refusal', async () => { await type('KeyC', ['Ctrl']); await click('.ex-hk .lsb.ico'); }, 0],
    ['elsewhere', () => click('.sx-h h2'), -1], ['another section', async () => { await page('section(3)'); await page('section(0)'); }, -1], ['hidden', async () => { await evaluate(`Object.defineProperty(document, 'hidden', { value: true, configurable: true }); document.dispatchEvent(new Event('visibilitychange')); delete document.hidden`); await page('rest()'); }, null]]) {
    await click('.ex-hk .ex-f.ks');
    assert.equal((await field())[0], w.wait, `${how}: the keys are a button`);
    await stop();
    assert.deepEqual([await field(), await held(), await kept()], [['Ctrl+Alt+M', ''], 'Ctrl+Alt+M', 'Ctrl+Alt+M'], how);
    if (focus !== null) assert.equal((await row()).focus, focus, `${how}: the focus`);
    await take();
    await type('KeyK', ['Ctrl', 'Alt']);
    assert.deepEqual((await take()).sent, [], `${how}: the row waits no more`);
  }
  // while Windows is asked, other keys wait; keys held down ask once
  await click('.ex-hk .ex-f.ks');
  await take(); await set({ hold: 'set_hotkey' });
  await type('F9', ['Alt'], { times: 5 });
  await type('F8', ['Alt']);
  assert.equal(await evaluate('S.late.length'), 1, 'one question at a time');
  await page('answer()');
  assert.deepEqual([await field(), await held(), await kept(), (await take()).sent], [['Alt+F9', ''], 'Alt+F9', 'Alt+F9', ['hold Alt+F9']], 'changed');
  // the person went on before the answer: what Windows gave is what the row shows
  await click('.ex-hk .ex-f.ks');
  await set({ hold: 'set_hotkey' });
  await type('Digit7', ['Ctrl', 'Shift']);
  await click('.sx-h h2');
  await page('answer()');
  assert.deepEqual([await field(), await held(), await kept()], [['Ctrl+Shift+7', ''], 'Ctrl+Shift+7', 'Ctrl+Shift+7'], 'an answer after the row was left');
  // the cross takes it away
  await click('.ex-hk .lsb.ico');
  assert.deepEqual([await field(), await held(), await kept(), (await row()).focus], [[w.none, ''], '', '', 0], 'removed');
  await start('en');
  assert.deepEqual((await take()).sent, [], 'none is kept: Windows is not asked');
  // it was not free at the start, and is free now
  await start('en', { hotkey: 'Ctrl+Alt+M', taken: ['Ctrl+Alt+M'] });
  await click('.ex-hk .ex-f.ks');
  await type('KeyM', ['Ctrl', 'Alt']);
  assert.deepEqual(await field(), ['Ctrl+Alt+M', w.busy]);
  await evaluate(`localStorage.setItem('taken', '[]')`);
  await type('KeyM', ['Ctrl', 'Alt']);
  assert.deepEqual(await field(), ['Ctrl+Alt+M', ''], 'free now');

  // ---- a press, with Home open: what the panel's button does
  const ON = { state: 'connected', server: 'Narnia', server_id: 's1', protocol: 'hysteria2' }, PORTAL = { state: 'found', held: true, found_unix: 7 }, PAUSE = { until_unix: 9999999999, open: true };
  const does = async (status, sent, notes, at) => { await page(`now(${JSON.stringify(status)})`); await take(); await page('press()'); assert.deepEqual(await take(), { sent, notes }, at); };
  const [, OFF] = w.said, GO = 'connect s2 u1', home = (more = {}) => start('en', { hotkey: 'Alt+F9', more: { sub: 'u1', server: 's2', ...more } }, '');
  await home();
  await does(ON, ['disconnect'], [[OFF, '']], 'on');
  await does({ state: 'connecting', step: 'resolve' }, ['disconnect'], [[OFF, '']], 'connecting');
  await does({ state: 'reconnecting', error: 'timeout' }, ['disconnect'], [[OFF, '']], 'reconnecting');
  await does({ state: 'off' }, [GO], [], 'off: the server chosen last');
  await does({ state: 'error', error: 'no_server_answers' }, [GO], [], 'failed');
  await does({ state: 'blocked', error: 'kill_switch' }, [GO], [], 'closed by the kill switch');
  await does({ state: 'paused', pause: { state: 'on', ...PAUSE } }, ['pause.end'], [], 'a pause ends');
  await does({ state: 'reconnecting', pause: { state: 'ended', failed: true, until_unix: 5, open: true } }, [GO], [], 'a pause ended and the VPN did not come back');
  await does({ state: 'reconnecting', error: 'offline', portal: PORTAL }, [GO], [], 'a sign-in is wanted: as the panel');
  await does({ state: 'sign_in', portal: { ...PORTAL, state: 'open', until_unix: 9999999999 } }, [GO], [], 'the network is open for a sign-in');
  await does({ state: 'reconnecting', error: 'cert', clock_off_s: 90000 }, ['disconnect'], [[OFF, '']], 'the clock is wrong and it goes on trying');
  await silent('the presses');

  // ---- one press, one action: quick ones and one that the service has not answered
  await home();
  await set({ hold: 'connect' }); await take();
  await page('press(4)'); await page('press()');
  assert.deepEqual((await take()).sent, [GO], 'until the answer the next press is none');
  await page('answer()');
  await page('press()');
  assert.deepEqual(await take(), { sent: ['disconnect'], notes: [[OFF, '']] }, 'after it the next one counts');
  await page(`now(${JSON.stringify(ON)})`);
  assert.deepEqual((await take()).notes, [], 'the connect was called off: "on" is not said of it');

  // ---- "on" is said once, of this press only, and nothing else is said of the same
  const on = [w.said[0], ''];
  await home();
  await page('press()'); await take();
  for (const s of [{ state: 'connecting', step: 'tunnel' }, { state: 'reconnecting', error: 'timeout' }, ON, ON]) await page(`now(${JSON.stringify(s)})`);
  assert.deepEqual((await take()).notes, [on], 'once');
  await home();
  await page('press()');
  await page(`now({ state: 'error', error: 'no_server_answers' })`); await page(`now(${JSON.stringify(ON)})`);
  assert.deepEqual((await take()).notes, [], 'it failed; that it came up later is not this press');
  await home(); // meanwhile another connect is asked for, in the tray's window
  await page('press()');
  await evaluate(`localStorage.setItem('asks', String(Number(localStorage.getItem('asks')) + 1))`);
  await page(`now(${JSON.stringify(ON)})`);
  assert.deepEqual((await take()).notes, [], 'it is the later connect that came on');
  await home(); // by a press the session goes on, on another path
  await page(`now(${JSON.stringify(ON)})`);
  await page(`now(${JSON.stringify({ state: 'reconnecting', error: 'offline', portal: PORTAL })})`);
  await set({ quiet: true }); // `connect` retries at once in the session there is: no other state comes between
  await page('press()'); await take();
  await page(`now(${JSON.stringify({ ...ON, server: 'Oz', server_id: 's2', protocol: 'awg' })})`);
  assert.deepEqual((await take()).notes, [on], 'one notification, not "switched" too');
  await home({ nt: '0' });
  await page('press()'); await page(`now(${JSON.stringify(ON)})`); await page('press()');
  assert.deepEqual((await take()).notes, [], 'notifications are switched off');

  // ---- the service is away: Home, where "Fix it" is; a refusal says nothing here, and the next press works
  await home();
  await set({ refuse: 'status', code: 'service_down' }); await take();
  await page('press()');
  assert.deepEqual(await take(), { sent: ['open Main'], notes: [] }, 'no service');
  await set({ refuse: 'connect', code: 'bad_params' });
  await page('press()');
  assert.deepEqual(await take(), { sent: [GO], notes: [] }, 'refused');
  await set({ refuse: '' });
  await page('press()');
  assert.deepEqual((await take()).sent, [GO], 'and pressed again');
  await silent('the end');
}, `(${service})(); (${tools})();`);
console.log('hotkey: ok');
