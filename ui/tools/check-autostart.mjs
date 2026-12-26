// What this checks: Settings > Connection has two switches. "Start with Windows" shows whether the Run value is there and
// writes it; "Connect at startup" is the service's setting; neither changes the other. It says when Mistgate's start is switched off in Windows itself while our own
// switch is on, and only then: not with our switch off, not without an answer, not from an answer that came late. It is
// asked again when the switch is pressed and when the window is looked at again, so the line goes by itself once the
// person has changed it in Windows; Mistgate writes nothing. It runs the app's own code (ui/src/live-settings.ts over the
// design's logic) against a stand-in of the service and of the app's commands.
// Run: node --experimental-strip-types tools/check-autostart.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

// as in check-why.mjs: what Vite does for the app's sources
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? 'export const FLAG = {};' : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
const none = () => {};
// who listens to the window and to the page
const heard = { focus: new Set(), visibilitychange: new Set() };
const listens = { addEventListener: (name, f) => heard[name]?.add(f), removeEventListener: (name, f) => heard[name]?.delete(f) };
globalThis.document = { ...listens, documentElement: { lang: 'en' }, hidden: false, activeElement: null, querySelector: () => null, querySelectorAll: () => [] };
const kept = {};
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = value; } };
// `blocked` and `run` (is there a Run value) are what Windows has, `auto` is what the service has; `answer` replaces the answer of one command
let blocked = true, run = true, auto = true, answer = {}, calls = [];
const events = {}, handlers = [];
globalThis.window = { ...listens, dispatchEvent: none, setInterval: none, clearInterval: none, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    const name = cmd === 'rpc' ? a.method : cmd;
    calls.push(name + (cmd === 'autostart' ? ` ${a.enabled} ${a.minimized}` : name === 'settings.set' ? ' ' + JSON.stringify(a.params) : ''));
    if (answer[name]) return answer[name]();
    if (name === 'autostart_blocked') return blocked;
    if (name === 'autostart_on') return run;
    if (name === 'autostart') run = a.enabled;
    if (name === 'settings.set') auto = a.params.autoconnect ?? auto;
    return /^settings\./.test(name) ? { kill_switch: 'while', lan: true, protocol: 'auto', game: false, autoconnect: auto } : name === 'subs.list' ? { subs: [] } : { password: '' };
  },
} };
const lost = []; // what was thrown and nobody took
process.on('unhandledRejection', (err) => lost.push(err));
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise(setImmediate); };
const back = (name = 'focus') => heard[name].forEach((f) => f({ type: name }));
const asked = () => calls.filter((c) => c === 'autostart_blocked').length;
const later = () => { let give; const wait = new Promise((yes) => { give = yes; }); return [() => wait, give]; };

const { liveSettings } = await import('../src/live-settings.ts');
const drawing = async (lang) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(readFileSync(new URL(`../src/screens/${lang}/Settings.logic.js`, import.meta.url), 'utf8')
  .replace(/^import .*$/m, 'class DCLogic { props = {}; state = {}; drawn = 0; setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); this.drawn++; then?.(); } forceUpdate() { this.drawn++; } }')))).default;
const Drawing = await drawing('en'), Settings = liveSettings(Drawing);
const open = async (has = {}) => {
  ({ blocked = true, run = true, auto = true, answer = {} } = has); calls = [];
  const s = new Settings(); s.componentDidMount(); await settle();
  return s;
};
const shown = (s) => s.renderVals().startOff;
const leave = (s) => { s.componentWillUnmount(); };

// ---- the line, and the reasons for none
let s = await open();
assert.deepEqual([shown(s), asked()], [true, 1], 'switched off in Windows, our switch is on: no line');
assert.ok(!calls.some((c) => /^(autostart |settings\.set)/.test(c)), `Mistgate has changed something by itself: ${calls}`);
leave(s);
const refuse = (what) => ({ autostart_blocked: () => { throw what; } });
for (const [why, has] of [['our switch is off', { run: false }], ['the window cannot read its Run value', { answer: { autostart_on: () => { throw 'no'; } } }], ['not switched off in Windows', { blocked: false }], ['the command failed', { answer: refuse('no') }],
  ['an older window without the command', { answer: refuse('Command autostart_blocked not found') }], ['an answer that is no answer', { blocked: {} }]]) {
  s = await open(has);
  assert.deepEqual([shown(s), asked()], [false, 1], `${why}: the line is shown, or nothing was asked`);
  leave(s);
}

// ---- the person comes back from the settings of Windows: the line goes, and comes, by itself
for (const how of ['focus', 'visibilitychange']) {
  s = await open(); blocked = false; back(how); await settle();
  assert.equal(shown(s), false, `${how}: switched on in Windows, the line stays`);
  blocked = true; const drawn = s.drawn; back(how); await settle();
  assert.ok(shown(s) && s.drawn > drawn, `${how}: switched off in Windows, no line, or the screen was not drawn again`);
  answer = refuse('no'); back(how); await settle();
  assert.equal(shown(s), false, `${how}: no answer any more, the line stays`);
  leave(s);
}
s = await open(); document.hidden = true; calls = []; back('visibilitychange'); await settle();
assert.equal(asked(), 0, 'asked while the window is being hidden'); document.hidden = false;
{ const drawn = s.drawn; back(); await settle(); assert.equal(s.drawn, drawn, 'nothing has changed, the screen is drawn again'); }

// the keyboard's place: on the line's button it moves to the switch above; anywhere else it stays
for (const [on, off, want] of [[true, false, 1], [false, false, 0], [true, true, 0]]) {
  let moved = 0;
  const sw = { focus: (o) => { assert.equal(o?.preventScroll, true, 'the page jumps to the switch'); moved++; } };
  document.activeElement = { closest: (q) => (on && q === '.sx-wn' ? { parentElement: { previousElementSibling: { querySelector: (x) => (x === '.sw' ? sw : null) } } } : null) };
  blocked = !off; back(); await settle(); blocked = off; back(); await settle();
  assert.equal(moved, want, `focus on the button: ${on}, still off in Windows: ${off}`);
  moved = 0; blocked = true; back(); await settle(); run = false; back(); await settle(); assert.equal(moved, on ? 1 : 0, `focus on the button: ${on}, and the Run value is gone`);
  run = true; blocked = false; back(); await settle();
}
document.activeElement = null; leave(s);

// ---- our two switches: neither touches the other
const press = (s, name) => { s.renderVals().tg[name](); };
const both = (s) => { const v = s.renderVals(); return [v.A.start, v.A.auto]; };
for (const [has, want] of [[{ run: true, auto: true }, ['true', 'true']], [{ run: true, auto: false }, ['true', 'false']], [{ run: false, auto: true }, ['false', 'true']], [{ run: false, auto: false }, ['false', 'false']], [{ answer: { autostart_on: () => { throw 'no'; } } }, ['false', 'true']]]) {
  s = await open(has); assert.deepEqual(both(s), want, `what is there is not what is shown: ${JSON.stringify(has)}`);
  assert.deepEqual([s.renderVals().T.start, calls.filter((c) => /^(autostart |settings\.set)/.test(c))], [want[0] === 'true' ? 'on' : '', []], 'the look of the switch, or something was written by itself');
  leave(s);
}
for (const connects of [false, true]) {
  s = await open({ run: false, auto: connects, blocked: false }); calls = []; press(s, 'start'); assert.equal(both(s)[0], 'true', 'the switch waits for the command'); await settle();
  assert.deepEqual([both(s), calls.filter((c) => !/^autostart_/.test(c)), run], [['true', String(connects)], ['autostart true true'], true], 'started with Windows, and something else has changed');
  calls = []; press(s, 'start'); await settle();
  assert.deepEqual([both(s), calls.filter((c) => !/^autostart_/.test(c)), run], [['false', String(connects)], ['autostart false true'], false], 'not started with Windows, and something else has changed');
  leave(s);
}
for (const starts of [false, true]) {
  s = await open({ run: starts, auto: false, blocked: false }); calls = []; press(s, 'auto'); await settle();
  assert.deepEqual([both(s), calls, auto], [[String(starts), 'true'], ['settings.set {"autoconnect":true}'], true], 'connects by itself, and something else has changed');
  calls = []; press(s, 'auto'); await settle();
  assert.deepEqual([both(s), calls, auto], [[String(starts), 'false'], ['settings.set {"autoconnect":false}'], false], 'does not connect by itself, and something else has changed');
  leave(s);
}
// "start minimized" is part of the Run value: it is written again where there is one, and never brings one back
for (const starts of [true, false]) {
  s = await open({ run: starts, blocked: false }); calls = []; press(s, 'min'); await settle();
  assert.deepEqual([calls.filter((c) => /^autostart /.test(c)), both(s)[0], run], [starts ? ['autostart true false'] : [], String(starts), starts], 'start minimized, with a Run value: ' + starts);
  calls = []; press(s, 'min'); await settle(); press(s, 'tray'); await settle();
  assert.deepEqual(calls.filter((c) => /^autostart |^shell/.test(c)), [...(starts ? ['autostart true true'] : []), 'shell_prefs'], 'start minimized again, and the tray'); press(s, 'tray'); leave(s);
}
// the Run value was removed while the window stayed in front: the switch still shows on, and "start minimized" brings nothing back
s = await open({ run: true, blocked: false }); run = false; calls = []; press(s, 'min'); await settle();
assert.deepEqual([calls.filter((c) => /^autostart /.test(c)), both(s)[0], run], [[], 'false', false], 'a Run value that was removed came back'); press(s, 'min'); await settle(); leave(s);
// "start minimized" and at once switched off: the off is written last. The answers come late, so a write out of its turn shows
s = await open({ run: true, blocked: false }); { const slow = () => new Promise((yes) => { setImmediate(() => yes(run)); }); calls = []; answer = { autostart_on: slow };
  press(s, 'min'); press(s, 'start'); await settle(); await settle(); await settle(); assert.deepEqual([calls.filter((c) => /^autostart /.test(c)), run], [['autostart true false', 'autostart false false'], false], 'switched off, and "start minimized" brought it back'); answer = {}; press(s, 'min'); await settle(); leave(s); }
// Windows gives no answer: that is no "yes", and the next press is written all the same
s = await open({ run: true, blocked: false }); { calls = []; answer = { autostart_on: () => { throw 'no'; } }; press(s, 'min'); await settle(); assert.deepEqual(calls.filter((c) => /^autostart /.test(c)), [], 'written without a "yes"');
  answer = {}; press(s, 'min'); await settle(); assert.deepEqual(calls.filter((c) => /^autostart /.test(c)), ['autostart true true'], 'a refusal stopped the writes'); leave(s); }
// a Run value the switch does not show yet is written too
s = await open({ run: false, blocked: false }); run = true; calls = []; press(s, 'min'); await settle(); assert.deepEqual([calls.filter((c) => /^autostart /.test(c)), both(s)[0]], [['autostart true false'], 'true']); press(s, 'min'); await settle(); leave(s);
// chosen while there was no Run value: the switch writes it as it was chosen
s = await open({ run: false, blocked: false }); press(s, 'min'); await settle(); calls = []; press(s, 'start'); await settle(); assert.deepEqual(calls.filter((c) => /^autostart /.test(c)), ['autostart true false']); press(s, 'min'); await settle(); leave(s);
// switched on and at once "start minimized": it waits for the write before it, and is written too
s = await open({ run: false, blocked: false }); calls = []; press(s, 'start'); press(s, 'min'); await settle(); assert.deepEqual([calls.filter((c) => /^autostart /.test(c)).length, run], [2, true], 'the change of "start minimized" was lost'); press(s, 'min'); await settle(); leave(s);

// one write at a time, and a question waits for them: the last press is what is written and shown
s = await open({ run: false, blocked: false }); { const [w1, end1] = later(), [w2, end2] = later(), turns = [w1, w2]; calls = [];
  answer = { autostart: () => turns.shift()?.() };
  press(s, 'start'); press(s, 'start'); back(); await settle();
  assert.deepEqual([calls, both(s)[0]], [['autostart true true'], 'false'], 'the second write, or a question, did not wait for the first');
  end1(); await settle(); assert.deepEqual([calls.filter((c) => !/^autostart_/.test(c)), asked(), both(s)[0]], [['autostart true true', 'autostart false true'], 0, 'false'], 'asked between the writes');
  end2(); await settle(); assert.ok(asked() > 0 && both(s)[0] === 'false'); }
leave(s);
// the service is not there when the screen is opened: nothing is shown as on, a press asks for what it shows, and the setting comes with the service
{ let up = false; s = await open({ auto: false, answer: { 'settings.get': () => { if (!up) throw { code: 'service_down' }; return { kill_switch: 'while', lan: true, protocol: 'auto', game: false, autoconnect: auto }; } } });
  assert.deepEqual([both(s)[1], s.renderVals().T.auto], ['false', ''], 'the service has not said its setting, and the switch says on');
  up = auto = true; events['mg://service'].forEach((f) => f({ payload: { up: false } })); await settle(); assert.equal(both(s)[1], 'false');
  events['mg://service'].forEach((f) => f({ payload: { up: true } })); await settle(); assert.deepEqual([both(s)[1], s.renderVals().T.auto], ['true', 'on'], 'the service is back, and its setting is not');
  for (const now of [false, true]) { auto = now; events['mg://service'].forEach((f) => f({ payload: { up: true } })); await settle(); assert.equal(both(s)[1], String(now), 'the service is back once more, with another setting'); }
  calls = []; press(s, 'auto'); assert.deepEqual(calls, ['settings.set {"autoconnect":false}']); await settle(); leave(s); }

// ---- our switch, and Windows has its own off
s = await open({ run: false }); calls = [];
const [starts, started] = later(); answer = { autostart: starts };
press(s, 'start'); await settle();
assert.deepEqual([asked(), calls.includes('autostart true true')], [0, true], 'asked before the command that switches it on has answered');
run = true; started(); await settle();
assert.deepEqual([asked(), shown(s)], [1, true], 'switched on here, off in Windows: no line');
answer = {}; press(s, 'start'); assert.equal(shown(s), false, 'our switch is off: the line stays'); await settle(); assert.equal(shown(s), false);
// what Windows had before the switch was off here is not shown until it has said it again
{ press(s, 'start'); await settle(); assert.equal(shown(s), true); press(s, 'start'); await settle();
  const [w, give] = later(); answer = { autostart_blocked: w }; press(s, 'start'); await settle(); assert.deepEqual([shown(s), both(s)[0]], [false, 'true'], 'an old answer is shown'); give(true); await settle(); assert.equal(shown(s), true);
  answer = {}; press(s, 'start'); await settle(); }
// nor is an answer to a question from before the press
{ const [w, give] = later(), [go, gone] = later(); answer = { autostart_blocked: w, autostart: go }; back(); press(s, 'start'); await settle(); give(true); await settle();
  assert.deepEqual([shown(s), both(s)[0]], [false, 'true'], 'an answer to an older question is shown'); answer = {}; run = true; gone(); await settle(); assert.equal(shown(s), true); press(s, 'start'); await settle(); }
// the command failed: what is there is shown, not what was pressed
for (const [there, said] of [[false, 'true'], [true, 'false']]) {
  run = there; blocked = false; answer = {}; back(); await settle(); answer = { autostart: () => { throw 'no'; } }; press(s, 'start'); assert.equal(both(s)[0], said); await settle();
  assert.deepEqual([both(s)[0], shown(s)], [String(there), false], 'the command failed, and the switch says it did not');
}
leave(s);
// the Run value is changed from outside
s = await open({ run: true, blocked: false }); run = false; { const drawn = s.drawn; back(); await settle(); assert.ok(both(s)[0] === 'false' && s.drawn > drawn, 'removed from outside, the switch stays on'); }
run = true; back(); await settle(); assert.equal(both(s)[0], 'true'); leave(s);

// ---- answers out of order, and after the screen was left
s = await open({ blocked: false });
const [first, tellFirst] = later(); answer = { autostart_blocked: first }; back();
answer = {}; back(); await settle(); tellFirst(true); await settle();
assert.equal(shown(s), false, 'an older answer replaced the newer one');
const [slow, tell] = later(); answer = { autostart_blocked: slow }; back(); leave(s);
const drawn = s.drawn; tell(true); await settle();
assert.deepEqual([shown(s), s.drawn], [false, drawn], 'an answer after the screen was left has changed it');
s = await open({ run: false }); const [turns, turned] = later(); answer = { autostart: turns }; press(s, 'start'); leave(s); calls = []; turned(); await settle();
assert.equal(asked(), 0, 'the screen was left before the switch had answered, and Windows was asked');
assert.deepEqual([heard.focus.size, heard.visibilitychange.size], [0, 0], 'somebody still listens after the screen was left');

{ const told = { kill_switch: 'while', lan: true, protocol: 'auto', game: false };
  for (const how of ['press', 'event']) {
    s = await open({ auto: false }); const [slowGet, tellGet] = later(); answer = { 'settings.get': slowGet }; events['mg://service'].forEach((f) => f({ payload: { up: true } }));
    if (how === 'press') press(s, 'auto'); else events['mg://settings'].forEach((f) => f({ payload: { ...told, autoconnect: true } }));
    await settle(); assert.equal(both(s)[1], 'true', how);
    tellGet({ ...told, autoconnect: false }); await settle(); assert.equal(both(s)[1], 'true', `${how}: an older answer of settings.get replaced the newer word`); leave(s);
  } }

// ---- the button
s = await open(); calls = []; s.renderVals().openStartup(); await settle();
assert.deepEqual(calls, ['open_startup_settings'], 'the button does something else');
answer = { open_startup_settings: () => { throw 'no'; } }; s.renderVals().openStartup(); await settle(); leave(s);

// ---- the words, right under the switch, in the same card, said aloud when they come
const NAMES = { en: ['Start with Windows', 'Connect at startup'], ru: ['Запускать вместе с Windows', 'Подключаться при запуске'], zh: ['随 Windows 启动', '启动时连接'], fa: ['اجرا همراه با ویندوز', 'اتصال هنگام شروع'], tr: ['Windows ile başlat', 'Başlangıçta bağlan'] };
const WORDS = {
  en: ['Startup is turned off for Mistgate in Windows. VPN may still connect, but the window won’t open', 'Open Windows settings'],
  ru: ['Автозапуск Mistgate отключён в Windows. VPN может подключиться, но окно не откроется', 'Открыть настройки Windows'],
  zh: ['已在 Windows 中关闭 Mistgate 的自动启动。VPN 仍可能连接，但窗口不会打开', '打开 Windows 设置'],
  fa: ['اجرای خودکار Mistgate در ویندوز خاموش است. ممکن است VPN وصل شود، اما پنجره باز نمی‌شود', 'باز کردن تنظیمات ویندوز'],
  tr: ['Mistgate’in otomatik başlatılması Windows’ta kapalı. VPN yine de bağlanabilir ama pencere açılmaz', 'Windows ayarlarını aç'],
};
for (const [lang, [text, button]] of Object.entries(WORDS)) {
  const html = readFileSync(new URL(`../src/screens/${lang}/Settings.html`, import.meta.url), 'utf8');
  const under = html.split('onClick="{{tg.start}}"')[1].match(/^ aria-label="[^"]*"><\/button><\/div><div role="status"><sc-if value="\{\{startOff\}\}"[^>]*><div class="sx-wn">(.*?)<\/div><\/sc-if><\/div><div class="sx-row (?=(?:(?!<button).)*<button class="sw \{\{T\.auto\}\}")/)?.[1];
  for (const [k, name] of [['start', NAMES[lang][0]], ['auto', NAMES[lang][1]]]) assert.match(html, new RegExp(`<b>${name}</b>(?:<span>[^<]*</span>)?</span><button class="sw \\{\\{T\\.${k}\\}\\}" role="switch" aria-checked="\\{\\{A\\.${k}\\}\\}" onClick="\\{\\{tg\\.${k}\\}\\}" aria-label="${name}">`), `${lang}: the switch "${name}"`);
  // the first is named as in the installer
  assert.ok(readFileSync(new URL(`../src/screens/${lang}/Setup.html`, import.meta.url), 'utf8').includes(`<b>${NAMES[lang][0]}</b>`), `${lang}: the installer names it otherwise`);
  assert.ok(under, `${lang}: the line is not between the two switches, or a screen reader does not hear it come`);
  assert.equal(under.match(/<span class="tx">(.*?)<\/span>/)?.[1], text, `${lang}: the words`);
  assert.equal(under.match(/<button class="lsb" onClick="\{\{openStartup\}\}">([^<]*)<svg/)?.[1], button, `${lang}: the button`);
  assert.equal(new (await drawing(lang))().renderVals().startOff, false, `${lang}: the drawing shows the line by itself`);
}

// ---- the app's half, by its text: no test runs it, and a slip there would leave the line out, or show the first switch off for good
const rust = readFileSync(new URL('../src-tauri/src/main.rs', import.meta.url), 'utf8').replaceAll('\r\n', '\n');
const command = (name) => rust.match(new RegExp(`#\\[tauri::command\\]\\nfn ${name}\\(\\)[^]*?\\n}\\n`))?.[0] ?? '';
const reads = command('autostart_blocked'), on = command('autostart_on'), RUN = String.raw`Software\Microsoft\Windows\CurrentVersion\Run`;
assert.ok(rust.includes('r"HKCU\\' + RUN + '"') && on.includes(`(wide(r"${RUN}"), wide("Mistgate"))`), 'the Run key is not the one that is written');
assert.ok(reads.includes(String.raw`(wide(r"Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run"), wide("Mistgate"))`), 'where Windows keeps the choice');
assert.match(on, /return unsafe \{ RegGetValueW\(HKEY_CURRENT_USER, run\.as_ptr\(\), name\.as_ptr\(\), RRF_RT_REG_SZ, .*\) \} == 0;/, 'the read of the Run value');
assert.match(reads, /if !autostart_on\(\) \{\n\s+return false;/, 'without a Run value there is nothing to switch on in Windows');
assert.ok(reads.includes('return read == 0 && size > 0 && value[0] & 1 == 1;'), 'an odd first byte is off');
assert.ok(command('open_startup_settings').includes('shell_open("ms-settings:startupapps")'), 'the page of the Windows settings');
assert.ok(reads.includes('RegGetValueW(HKEY_CURRENT_USER, key.as_ptr(), name.as_ptr(), RRF_RT_REG_BINARY, '), 'the read of the choice');
assert.ok(rust.includes('"add", KEY, "/v", "Mistgate", "/t", "REG_SZ"'), 'the value that is written');
for (const name of ['autostart_on', 'autostart_blocked', 'open_startup_settings']) assert.match(rust, new RegExp(`generate_handler!\\[[^\\]]*\\b${name}\\b`), `the window cannot ask for ${name}`);
assert.deepEqual(lost, [], 'a refusal that nobody took');
console.log('autostart: switched off in Windows is said under our switch, only while it is so, in 5 languages; it and "connect at startup" do not touch each other');
