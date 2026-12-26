// What this checks: Settings > Connection says when Mistgate's start is switched off in Windows itself while our own
// switch is on, and only then: not with our switch off, not without an answer, not from an answer that came late. It is
// asked again when the switch is turned on and when the window is looked at again, so the line goes by itself once the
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
// `blocked` and `auto` are what Windows and the service have; `answer` replaces the answer of one command
let blocked = true, auto = true, answer = {}, calls = [];
const events = {}, handlers = [];
globalThis.window = { ...listens, dispatchEvent: none, setInterval: none, clearInterval: none, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    const name = cmd === 'rpc' ? a.method : cmd;
    calls.push(name + (cmd === 'autostart' ? ' ' + a.enabled : ''));
    if (answer[name]) return answer[name]();
    if (name === 'autostart_blocked') return blocked;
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
  ({ blocked = true, auto = true, answer = {} } = has); calls = [];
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
for (const [why, has] of [['our switch is off', { auto: false }], ['not switched off in Windows', { blocked: false }], ['the command failed', { answer: refuse('no') }],
  ['an older window without the command', { answer: refuse('Command autostart_blocked not found') }], ['an answer that is no answer', { blocked: {} }], ['the service has not said its setting', { answer: { 'settings.get': () => { throw { code: 'service_down' }; } } }]]) {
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
  moved = 0; for (const autoconnect of [true, false]) { s.apply({ autoconnect }); assert.equal(moved, on && !autoconnect ? 1 : 0, `focus on the button: ${on}, and the service says: ${autoconnect}`); }
}
document.activeElement = null; leave(s);

// ---- our switch
s = await open({ auto: false }); calls = [];
const [starts, started] = later(); answer = { autostart: starts };
s.renderVals().tg.auto(); await settle();
assert.deepEqual([asked(), calls.includes('autostart true')], [0, true], 'asked before the command that switches it on has answered');
started(); await settle();
assert.deepEqual([asked(), shown(s)], [1, true], 'switched on here, off in Windows: no line');
answer = {}; calls = []; s.renderVals().tg.auto(); await settle();
assert.deepEqual([shown(s), calls.includes('autostart false'), asked()], [false, true, 0], 'our switch is off: the line stays, or Windows is asked for nothing');
// what Windows had before the switch was off here is not shown until it has said it again
{ s.renderVals().tg.auto(); await settle(); assert.equal(shown(s), true); s.renderVals().tg.auto(); await settle();
  const [w, give] = later(); answer = { autostart_blocked: w }; s.renderVals().tg.auto(); await settle(); assert.deepEqual([shown(s), s.state.on.auto], [false, true], 'an old answer is shown'); give(true); await settle(); assert.equal(shown(s), true);
  answer = {}; s.renderVals().tg.auto(); await settle(); }
// nor is an answer to a question from before the press
{ const [w, give] = later(), [run, ran] = later(); answer = { autostart_blocked: w, autostart: run }; back(); s.renderVals().tg.auto(); await settle(); give(true); await settle();
  assert.equal(shown(s), false, 'an answer to an older question is shown'); answer = {}; ran(); await settle(); assert.equal(shown(s), true); s.renderVals().tg.auto(); await settle(); }
blocked = false; answer = { autostart: () => { throw 'no'; } }; calls = []; s.renderVals().tg.auto(); await settle();
assert.deepEqual([asked(), shown(s)], [1, false], 'the command that switches it on failed: not asked, or an old answer is shown');
leave(s);

// switched off here, and the service refused: the line is still drawn, and goes when Windows has nothing to say any more
s = await open(); answer = { 'settings.set': () => { throw { code: 'service_down' }; } }; s.renderVals().tg.auto(); await settle();
blocked = false; { const drawn = s.drawn; back(); await settle(); assert.ok(!shown(s) && s.drawn > drawn, 'the line stays on the screen'); } leave(s);

// ---- answers out of order, and after the screen was left
s = await open({ blocked: false });
const [first, tellFirst] = later(); answer = { autostart_blocked: first }; back();
answer = {}; back(); await settle(); tellFirst(true); await settle();
assert.equal(shown(s), false, 'an older answer replaced the newer one');
const [slow, tell] = later(); answer = { autostart_blocked: slow }; back(); leave(s);
const drawn = s.drawn; tell(true); await settle();
assert.deepEqual([shown(s), s.drawn], [false, drawn], 'an answer after the screen was left has changed it');
s = await open({ auto: false }); const [turns, turned] = later(); answer = { autostart: turns }; s.renderVals().tg.auto(); leave(s); calls = []; turned(); await settle();
assert.equal(asked(), 0, 'the screen was left before the switch had answered, and Windows was asked');
assert.deepEqual([heard.focus.size, heard.visibilitychange.size], [0, 0], 'somebody still listens after the screen was left');

// ---- the button
s = await open(); calls = []; s.renderVals().openStartup(); await settle();
assert.deepEqual(calls, ['open_startup_settings'], 'the button does something else');
answer = { open_startup_settings: () => { throw 'no'; } }; s.renderVals().openStartup(); await settle(); leave(s);

// ---- the words, right under the switch, in the same card, said aloud when they come
const WORDS = {
  en: ['Startup is turned off for Mistgate in Windows. VPN may still connect, but the window won’t open', 'Open Windows settings'],
  ru: ['Автозапуск Mistgate отключён в Windows. VPN может подключиться, но окно не откроется', 'Открыть настройки Windows'],
  zh: ['已在 Windows 中关闭 Mistgate 的自动启动。VPN 仍可能连接，但窗口不会打开', '打开 Windows 设置'],
  fa: ['اجرای خودکار Mistgate در ویندوز خاموش است. ممکن است VPN وصل شود، اما پنجره باز نمی‌شود', 'باز کردن تنظیمات ویندوز'],
  tr: ['Mistgate’in otomatik başlatılması Windows’ta kapalı. VPN yine de bağlanabilir ama pencere açılmaz', 'Windows ayarlarını aç'],
};
for (const [lang, [text, button]] of Object.entries(WORDS)) {
  const html = readFileSync(new URL(`../src/screens/${lang}/Settings.html`, import.meta.url), 'utf8');
  const under = html.split('onClick="{{tg.auto}}"')[1].match(/^ aria-label="[^"]*"><\/button><\/div><div role="status"><sc-if value="\{\{startOff\}\}"[^>]*><div class="sx-wn">(.*?)<\/div><\/sc-if><\/div><div class="sx-row/)?.[1];
  assert.ok(under, `${lang}: the line is not under its switch, or a screen reader does not hear it come`);
  assert.equal(under.match(/<span class="tx">(.*?)<\/span>/)?.[1], text, `${lang}: the words`);
  assert.equal(under.match(/<button class="lsb" onClick="\{\{openStartup\}\}">([^<]*)<svg/)?.[1], button, `${lang}: the button`);
  assert.equal(new (await drawing(lang))().renderVals().startOff, false, `${lang}: the drawing shows the line by itself`);
}

// ---- the app's half, by its text: no test runs it, and a slip there would only leave the line out
const rust = readFileSync(new URL('../src-tauri/src/main.rs', import.meta.url), 'utf8').replaceAll('\r\n', '\n');
const command = (name) => rust.match(new RegExp(`#\\[tauri::command\\]\\nfn ${name}\\(\\)[^]*?\\n}\\n`))?.[0] ?? '';
const reads = command('autostart_blocked'), RUN = String.raw`Software\Microsoft\Windows\CurrentVersion\Run`;
assert.ok(rust.includes('r"HKCU\\' + RUN + '"') && reads.includes(`run = wide(r"${RUN}")`), 'the Run key is not the one that is written');
assert.ok(reads.includes(String.raw`(wide(r"Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run"), wide("Mistgate"))`), 'where Windows keeps the choice');
assert.match(reads, /RRF_RT_REG_SZ, .*\) } != 0 \{\n\s+return false;/, 'without a Run value there is nothing to switch on in Windows');
assert.ok(reads.includes('return read == 0 && size > 0 && value[0] & 1 == 1;'), 'an odd first byte is off');
assert.ok(command('open_startup_settings').includes('shell_open("ms-settings:startupapps")'), 'the page of the Windows settings');
for (const [key, type] of [['run', 'RRF_RT_REG_SZ'], ['key', 'RRF_RT_REG_BINARY']]) assert.ok(reads.includes(`RegGetValueW(HKEY_CURRENT_USER, ${key}.as_ptr(), name.as_ptr(), ${type}, `), `the read of ${key}`);
assert.ok(rust.includes('"add", KEY, "/v", "Mistgate", "/t", "REG_SZ"'), 'the value that is written');
for (const name of ['autostart_blocked', 'open_startup_settings']) assert.match(rust, new RegExp(`generate_handler!\\[[^\\]]*\\b${name}\\b`), `the window cannot ask for ${name}`);
assert.deepEqual(lost, [], 'a refusal that nobody took');
console.log('autostart: switched off in Windows is said under our switch, only while it is so, in 5 languages');
