// What this checks: the two ports of the local proxy (Settings, Local proxy) in every language. The words; which numbers may
// be saved; a port that is taken or reserved, for each of the two on its own; "Find a free one" asks for its own port only;
// only what was changed is sent; an answer of the service does not wipe what is being typed; a refusal does not look like
// success; the addresses, and what "Copy" takes, have the saved ports. It runs the app's own code (ui/src/live-settings.ts
// over the design's logic) against a stand-in of the service. Run: node --experimental-strip-types tools/check-proxy-ports.mjs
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
let answer = {}, calls = [], timers = [], copied = [], focused = [];
const store = () => ({ getItem: () => null, setItem: none, removeItem: none });
globalThis.document = { documentElement: { lang: 'en' }, hidden: true, activeElement: null, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [], getElementById: (id) => ({ focus: () => focused.push(id) }) };
globalThis.localStorage = store(); globalThis.sessionStorage = store();
Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { clipboard: { writeText: async (t) => { copied.push(t); } } } });
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: () => 0,
  invoke: async (cmd, a) => {
    if (cmd !== 'rpc') return cmd === 'plugin:event|listen' ? 0 : null;
    calls.push([a.method, a.params]);
    if (answer[a.method] === undefined) throw { code: 'unknown_method' };
    return answer[a.method](a.params);
  },
} };
const realTimeout = globalThis.setTimeout;
globalThis.setTimeout = (f) => { timers.push(f); return 0; }; // "ask again a moment later": when the check says so
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise(setImmediate); };
const moment = async () => { const due = timers; timers = []; due.forEach((f) => f()); await settle(); };
const later = () => { const waits = []; return [() => new Promise((yes, no) => { waits.push({ yes, no }); }), waits]; };

const { liveSettings } = await import('../src/live-settings.ts');

// ---- the words: ru and en as approved, tr, zh and fa written for the owner to see. n: the port
const SAY = {
  ru: { labels: ['Порты', 'Порт SOCKS5', 'Порт HTTP', 'Подобрать свободный', 'Сохранить', 'Отмена', 'Поменяйте порт и в программах, которые используют прокси'], range: 'От 1024 до 65535', same: 'Порты должны быть разными',
    port_busy: ['Порт n занят другой программой', 'Не работает, порт n занят'], port_reserved: ['Порт n зарезервирован Windows', 'Не работает, порт n зарезервирован'] },
  en: { labels: ['Ports', 'SOCKS5 port', 'HTTP port', 'Find a free one', 'Save', 'Cancel', 'Change the port in the programs that use the proxy too'], range: 'From 1024 to 65535', same: 'The ports must differ',
    port_busy: ['Port n is used by another program', 'Not working, port n is in use'], port_reserved: ['Port n is reserved by Windows', 'Not working, port n is reserved'] },
  tr: { labels: ['Portlar', 'SOCKS5 portu', 'HTTP portu', 'Boş port bul', 'Kaydet', 'İptal', 'Proxy’yi kullanan programlarda da portu değiştirin'], range: '1024 ile 65535 arasında', same: 'Portlar farklı olmalı',
    port_busy: ['n portunu başka bir program kullanıyor', 'Çalışmıyor, n portu kullanımda'], port_reserved: ['n portu Windows tarafından ayrılmış', 'Çalışmıyor, n portu ayrılmış'] },
  zh: { labels: ['端口', 'SOCKS5 端口', 'HTTP 端口', '查找可用端口', '保存', '取消', '请在使用代理的程序中也更改端口'], range: '1024 到 65535 之间', same: '两个端口不能相同',
    port_busy: ['端口 n 已被其他程序占用', '无法使用，端口 n 已被占用'], port_reserved: ['端口 n 已被 Windows 保留', '无法使用，端口 n 已被保留'] },
  fa: { labels: ['درگاه‌ها', 'درگاه SOCKS5', 'درگاه HTTP', 'یافتن درگاه آزاد', 'ذخیره', 'لغو', 'درگاه را در برنامه‌هایی که از پروکسی استفاده می‌کنند هم عوض کنید'], range: 'از 1024 تا 65535', same: 'درگاه‌ها باید متفاوت باشند',
    port_busy: ['درگاه n را برنامهٔ دیگری گرفته است', 'کار نمی‌کند، درگاه n گرفته شده است'], port_reserved: ['درگاه n را Windows رزرو کرده است', 'کار نمی‌کند، درگاه n رزرو شده است'] },
};

const read = (path) => readFileSync(new URL(path, import.meta.url), 'utf8');
const at = (v, path) => path.trim().split('.').reduce((x, key) => x?.[key], v);
const fill = (html, v) => html.replace(/\{\{([^}]*)\}\}/g, (_, path) => at(v, path) ?? '');
const text = (html) => html.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim();
const attr = (tag, name) => tag.match(new RegExp(` ${name}="([^"]*)"`))?.[1];
const drawing = async (lang) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(`../src/screens/${lang}/Settings.logic.js`)
  .replace(/^import .*$/m, 'class DCLogic { state = {}; constructor(props = {}) { this.props = props; } setState(next, then) { Object.assign(this.state, typeof next === "function" ? next(this.state) : next); then?.(); } forceUpdate() {} }')))).default;
// the field shows the value it is given (that React knows its handlers is the build's check)
assert.ok(read('../src/dc.tsx').includes('!props.onChange && !props.onInput'), 'dc.tsx: a field with onInput does not follow its value');
for (const css of ['app.css', 'app.fa.css', 'app.zh.css']) assert.match(read('../src/design/' + css), /\.sx-row\.ad\.px-dead \.lsb\{display:none\}/, `${css}: "Copy" beside a proxy that does not work`);
assert.doesNotMatch(read('../src/live-i18n.ts'), /proxyBusy/, 'one line for both proxies is back');

const ID = ['px-s', 'px-h'], NAME = ['socks', 'http'];
for (const [lang, say] of Object.entries(SAY)) {
  document.documentElement.lang = lang;
  const PAGE = read(`../src/screens/${lang}/Settings.html`).match(/<sc-if value="\{\{is\.proxy\}\}"[^>]*>([\s\S]*?)<\/sc-if>/)[1];
  const Settings = liveSettings(await drawing(lang));
  const px = (more) => ({ on: true, lan: false, host: '', socks_port: 1080, http_port: 8080, user: 'mistgate', password: 'pass-word', socks_error: '', http_error: '', clients: 0, ...more });
  let service;
  const open = async (more, answers = {}) => {
    calls = []; timers = []; copied = []; focused = []; service = px(more);
    answer = { status: () => ({ state: 'off', server: '' }), 'settings.get': () => ({ kill_switch: 'while' }), 'subs.list': () => ({ subs: [] }), 'proxy.get': () => ({ ...service }),
      'settings.set': (p) => { if ('proxy' in p) service.on = p.proxy; if (p.proxy_socks_port) service.socks_port = p.proxy_socks_port; if (p.proxy_http_port) service.http_port = p.proxy_http_port; return { kill_switch: 'while' }; },
      'proxy.free_port': ({ port }) => { service[port + '_port'] += 7; service[port + '_error'] = ''; return { ...service }; }, ...answers };
    const s = new Settings(); s.componentDidMount(); await settle(); return s;
  };
  // the section as a person sees it: the design's own markup with the values of the app
  const see = (s) => {
    const v = s.renderVals(), html = fill(PAGE.replace(/ on[A-Z]\w+="[^"]*"/g, ''), v), hidden = (cls) => /(^| )hide( |$)/.test(cls);
    const fields = html.split('<div class="px-i ').slice(1).map((part) => {
      const input = part.match(/<input[^>]*>/)[0], m = part.match(/<span class="(px-m[^"]*)" id="([^"]*)" role="status">([^<]*)</), b = part.match(/<button class="(lsb[^"]*)"[^>]*>([^<]*)</);
      assert.equal(attr(input, 'id'), part.match(/<label for="([^"]*)">/)[1], `${lang}: the label is not of its field`); assert.equal(attr(input, 'aria-describedby'), m[2], `${lang}: the message is not of its field`);
      assert.equal(attr(input, 'aria-invalid'), String(/^bad/.test(part)), `${lang}: aria-invalid and the look differ`);
      return { value: attr(input, 'value'), bad: /^bad/.test(part), says: hidden(m[1]) ? '' : m[3], find: !hidden(b[1]) };
    });
    const rows = html.split('<div class="sx-row ad ').slice(1, 3).map((part) => ({ dead: /^px-dead/.test(part), text: part.match(/<span class="mo">([^<]*)</)[1] }));
    return { v, pp: v.pp, fields, rows, buttons: !hidden(html.match(/<div class="(px-a[^"]*)"/)[1]), can: !v.pp.dis, note: !hidden(html.match(/<p class="(px-n[^"]*)"/)[1]), sub: v.pxSub };
  };
  const type = (s, i, value) => [s.renderVals().pp.s, s.renderVals().pp.h][i].set({ target: { value } });
  const save = async (s, e = { detail: 1 }) => { s.renderVals().pp.save(e); await settle(); };
  const find = async (s, i, e = { detail: 1 }) => { [s.renderVals().pp.s, s.renderVals().pp.h][i].find(e); await settle(); };
  const sent = () => calls.filter(([m]) => m === 'settings.set' || m === 'proxy.free_port');
  const values = (s) => see(s).fields.map((f) => f.value), says = (s) => see(s).fields.map((f) => f.says);
  const word = (code, port, which = 0) => say[code][which].replace(/\bn\b/, port);

  // ---- at rest, on and off: the two saved ports, nothing else; the words that are always there
  for (const on of [true, false]) {
    const s = await open({ on, socks_port: 2080, http_port: 3080 }), x = see(s);
    assert.deepEqual([x.fields.map((f) => [f.value, f.bad, f.says, f.find]), x.buttons, x.note], [[['2080', false, '', false], ['3080', false, '', false]], false, false], `${lang}: at rest, on: ${on}`);
  }
  const markup = text(PAGE.slice(PAGE.indexOf('px-c') - 60).replace(/\{\{[^}]*\}\}/g, '')); let place = 0;
  for (const w of [0, 1, 3, 2, 3, 4, 5, 6].map((i) => say.labels[i])) { place = markup.indexOf(w, place); assert.ok(place >= 0, `${lang}: "${w}" is not on its place`); place += w.length; }

  // ---- which numbers may be saved
  for (const i of [0, 1]) {
    for (const bad of ['', '0', '80', '1023', '65536', '99999', '01080', '08081', '8o81', '1e4', '-2000', '20.5', '+2000']) {
      const s = await open(); type(s, i, bad); const x = see(s);
      assert.deepEqual([x.fields[i].value, x.fields[i].bad, x.fields[i].says, x.fields[1 - i].bad, x.buttons, x.can], [bad, true, say.range, false, true, false], `${lang}: "${bad}" in ${NAME[i]}`);
      await save(s); s.renderVals().pp.key({ key: 'Enter', nativeEvent: {} }); await settle(); assert.deepEqual(sent(), [], `${lang}: "${bad}" was sent`);
    }
    for (const good of ['1024', '65535', '8081']) { const s = await open(); type(s, i, good); const x = see(s); assert.deepEqual([x.fields[i].bad, x.fields[i].says, x.buttons, x.can], [false, say.range, true, true], `${lang}: "${good}" in ${NAME[i]}`); }
    const s = await open(); type(s, i, i ? '1080' : '8080'); const x = see(s);
    assert.deepEqual([x.fields[1].says, x.fields[1].bad, x.can], [say.same, true, false], `${lang}: the same port in both`); await save(s); assert.deepEqual(sent(), [], `${lang}: the same port was sent`);
  }
  { const s = await open(); type(s, 0, ' ۲۰۸۰'); type(s, 1, '٣٠٨٠'); assert.deepEqual([values(s), see(s).can], [['2080', '3080'], true], `${lang}: digits of a Persian or an Arabic keyboard`); }

  // ---- only what was changed is sent, both at once when both are; back to the saved one is no change; Enter and Escape
  for (const [typed, patch] of [[['2080', null], { proxy_socks_port: 2080 }], [[null, '3080'], { proxy_http_port: 3080 }], [['8080', '1080'], { proxy_socks_port: 8080, proxy_http_port: 1080 }], [['2080', '8080'], { proxy_socks_port: 2080 }]]) {
    const s = await open(); typed.forEach((t, i) => t !== null && type(s, i, t)); s.renderVals().pp.key({ key: 'Enter', nativeEvent: {} }); await settle();
    assert.deepEqual(sent(), [['settings.set', patch]], `${lang}: what is sent for ${typed}`);
    const want = [String(patch.proxy_socks_port ?? 1080), String(patch.proxy_http_port ?? 8080)];
    for (const when of ['at once', 'a moment later']) { const x = see(s); assert.deepEqual([x.fields.map((f) => f.value), x.buttons, x.note, x.rows.map((r) => r.text)], [want, false, true, want.map((p) => '127.0.0.1:' + p)], `${lang}: saved ${typed}, ${when}`); await moment(); }
    type(s, 0, '4000'); assert.equal(see(s).note, false, `${lang}: the reminder stays over a new change`);
  }
  { const s = await open(); type(s, 0, '2080'); type(s, 0, '1080'); assert.equal(see(s).buttons, false, `${lang}: the saved port typed again is a change`); await save(s); assert.deepEqual(sent(), []);
    type(s, 0, '2080'); type(s, 1, '9'); s.renderVals().pp.key({ key: 'Escape', nativeEvent: {} }); assert.deepEqual([values(s), see(s).buttons], [['1080', '8080'], false], `${lang}: Escape`); assert.deepEqual(sent(), []); }
  { const s = await open(); type(s, 1, '3080'); const pp = s.renderVals().pp; pp.save({ detail: 1 }); pp.save({ detail: 1 }); await settle(); assert.equal(sent().length, 1, `${lang}: pressed twice, sent twice`); }
  { const s = await open({ on: false }); type(s, 1, '3080'); await save(s); assert.deepEqual([values(s), see(s).note], [['1080', '3080'], false], `${lang}: the reminder while the proxy is off`);
    service.on = true; await s.loadProxy(); assert.equal(see(s).note, false, `${lang}: switched on later, and reminds of a change of before`); }

  // ---- a refusal: what was typed stays, and nothing looks saved
  { const s = await open({}, { 'settings.set': () => { throw { code: 'bad_request' }; } }); type(s, 0, '2080'); await save(s); await moment(); const x = see(s);
    assert.deepEqual([x.fields[0].value, x.buttons, x.can, x.note, x.rows[0].text], ['2080', true, true, false, '127.0.0.1:1080'], `${lang}: refused, and looks saved`);
    answer['settings.set'] = () => { service.socks_port = 2080; return {}; }; await save(s); assert.deepEqual([see(s).buttons, see(s).note], [false, true], `${lang}: the second try after a refusal`); }

  // ---- taken or reserved: each of the two on its own
  for (const errors of [['port_busy', ''], ['', 'port_busy'], ['port_reserved', ''], ['', 'port_reserved'], ['port_busy', 'port_reserved'], ['port_reserved', 'port_busy']]) {
    const s = await open({ socks_error: errors[0], http_error: errors[1] }), x = see(s), ports = ['1080', '8080'];
    errors.forEach((e, i) => {
      assert.deepEqual(x.fields[i], { value: ports[i], bad: !!e, says: e ? word(e, ports[i]) : '', find: !!e }, `${lang}: ${NAME[i]} of ${errors}`);
      assert.deepEqual(x.rows[i], { dead: !!e, text: e ? word(e, ports[i], 1) : '127.0.0.1:' + ports[i] }, `${lang}: the address of ${NAME[i]}, ${errors}`);
    });
    assert.deepEqual([x.buttons, x.note, x.sub], [false, false, see(await open()).sub], `${lang}: ${errors}: the rest is as always`);
  }

  // ---- "Find a free one": its own port only; what is typed in the other field stays; pressed twice; refused
  for (const i of [0, 1]) {
    const both = { socks_error: 'port_busy', http_error: 'port_busy' }, was = [1080, 8080], s = await open(both); type(s, 1 - i, '2222'); await find(s, i);
    assert.deepEqual(sent(), [['proxy.free_port', { port: NAME[i] }]], `${lang}: the button of ${NAME[i]}`);
    for (const when of ['at once', 'a moment later']) { const x = see(s); assert.deepEqual([x.fields[i].value, x.fields[i].find, x.fields[1 - i].value, x.rows[i], x.rows[1 - i].dead, x.buttons, x.note], [String(was[i] + 7), false, '2222', { dead: false, text: '127.0.0.1:' + (was[i] + 7) }, true, true, true], `${lang}: a free port for ${NAME[i]}, ${when}`); await moment(); }
    s.renderVals().pp.undo(); assert.equal(see(s).fields[1 - i].says, word('port_busy', String(was[1 - i])), `${lang}: the other one is still taken`);
    const t = await open(both), f = [t.renderVals().pp.s, t.renderVals().pp.h][i]; f.find({ detail: 1 }); f.find({ detail: 1 }); await settle(); assert.equal(sent().length, 1, `${lang}: pressed twice, a second port was taken`);
    const no = await open(both, { 'proxy.free_port': () => { throw { code: 'service_error' }; } }); await find(no, i); assert.deepEqual([see(no).fields[i].find, see(no).note, values(no)], [true, false, ['1080', '8080']], `${lang}: no port was found`);
  }
  { // both pressed before the first answer, which knows nothing of the second: neither is lost
    const s = await open({ socks_error: 'port_busy', http_error: 'port_busy' }), { pp } = s.renderVals(); pp.s.find({ detail: 1 }); pp.h.find({ detail: 1 }); await settle(); assert.deepEqual([values(s), sent().length], [['1087', '8087'], 2], `${lang}: both buttons`); }
  { // the new port is taken too: said under the field, and no reminder to use it
    const s = await open({}, { 'settings.set': () => { service.http_port = 3080; service.http_error = 'port_busy'; return {}; } }); type(s, 1, '3080'); await save(s); const x = see(s);
    assert.deepEqual([x.fields[1].says, x.fields[1].find, x.note], [word('port_busy', '3080'), true, false], `${lang}: saved a port that is taken`); }

  // ---- an answer of the service does not touch what is being typed; an old one does not bring back the old port
  { const s = await open(); type(s, 0, '20'); type(s, 1, ''); service.http_error = 'port_busy'; await s.loadProxy(); assert.deepEqual(values(s), ['20', ''], `${lang}: an answer wiped what was typed`);
    service.http_port = 9090; service.lan = true; service.host = '10.0.0.5'; await s.loadProxy(); assert.deepEqual([values(s), see(s).rows[0].text], [['20', ''], '10.0.0.5:1080'], `${lang}: an answer wiped what was typed`); }
  { const s = await open(), [get, waits] = later(), old = { ...service }; answer['proxy.get'] = get; void s.loadProxy(); type(s, 1, '3080'); await save(s); waits[1].yes({ ...service }); await settle(); waits[0].yes(old); await settle(); assert.deepEqual([values(s), see(s).note], [['1080', '3080'], true], `${lang}: an answer of before the change is believed`); }
  { const s = await open(), [set, waits] = later(); answer['settings.set'] = set; type(s, 1, '3080'); await save(s); assert.equal(see(s).note, false, `${lang}: looks saved before the answer`); type(s, 1, '4080'); type(s, 0, '2080'); service.http_port = 3080; waits[0].yes({}); await settle();
    assert.deepEqual([values(s), see(s).rows[1].text], [['2080', '4080'], '127.0.0.1:3080'], `${lang}: typed while the save was on its way`); }

  { // saved, but the answer never came: the addresses are what the service has, and it is not said that all is well
    const s = await open({}, { 'settings.set': () => { service.http_port = 3080; throw { code: 'timeout' }; } }); type(s, 1, '3080'); await save(s); const x = see(s);
    assert.deepEqual([x.rows[1].text, x.buttons, x.note], ['127.0.0.1:3080', false, false], `${lang}: the answer was lost`); }

  { // the answer about a free port is late, and the switch is turned off meanwhile: off is the last word
    const s = await open({ http_error: 'port_busy' }), [get, waits] = later(), was = { ...service, http_port: 8087, http_error: '' }; answer['proxy.free_port'] = get; await find(s, 1); s.renderVals().pxTog(); await settle();
    waits[0].yes(was); await settle(); assert.deepEqual([sent().map(([method]) => method), s.state.px], [['proxy.free_port', 'settings.set'], 'off'], `${lang}: a late answer has turned the switch back`); }

  // ---- the addresses are the saved ports, and "Copy" takes what the row shows
  { const s = await open({ lan: true, host: '192.168.7.7', socks_port: 2081, http_port: 3081 }); type(s, 0, '5555'); type(s, 1, '6666'); const x = see(s); assert.deepEqual(x.rows, [{ dead: false, text: '192.168.7.7:2081' }, { dead: false, text: '192.168.7.7:3081' }], `${lang}: the addresses`);
    for (const { text: shown } of x.rows) { const row = { querySelector: (q) => (q === '.mo' ? { textContent: shown } : null) }, button = { querySelector: (q) => (q === '.g-copy' ? {} : null) }; s.onPage({ target: { closest: (q) => (q === '.sx-row.ad' ? row : q === '.sx-row.ad .lsb' ? button : null) } }); }
    assert.deepEqual(copied, ['192.168.7.7:2081', '192.168.7.7:3081'], `${lang}: "Copy"`); }

  // ---- the keyboard's place: a button pressed from it goes away, and the port it was about has the focus. A mouse moves nothing
  for (const [detail, to] of [[0, ['px-h']], [1, []]]) {
    let s = await open(); type(s, 1, '3080'); await save(s, { detail }); assert.deepEqual(focused, to, `${lang}: the focus after "${say.labels[4]}"`);
    s = await open(); type(s, 1, '3080'); s.renderVals().pp.undo({ detail }); assert.deepEqual([focused, values(s)], [to, ['1080', '8080']], `${lang}: the focus after "${say.labels[5]}"`);
    s = await open({ http_error: 'port_busy' }); await find(s, 1, { detail }); assert.deepEqual(focused, to, `${lang}: the focus after "${say.labels[3]}"`);
  }
}
globalThis.setTimeout = realTimeout;
console.log('the ports of the local proxy: the words, the numbers, taken and reserved, what is sent, late answers, a refusal and the addresses, in', Object.keys(SAY).length, 'languages');
