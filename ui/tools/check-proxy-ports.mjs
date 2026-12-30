// What this checks: the local proxy (Settings, Local proxy) in every language: its two ports, and the password for programs on this PC. The words; which numbers may
// be saved; a port that is taken or reserved, for each of the two on its own; "Find a free one" asks for its own port only;
// only what was changed is sent; an answer of the service does not wipe what is being typed; a refusal does not look like
// success, and is told under its own port only while the service says that it is so; both ports that do not work are told at the top; the addresses, and what "Copy" takes, have the saved ports. The password on this PC: the row is there only while the proxy is on and the
// service knows the setting; quick presses, a refusal and late answers; when the warning is seen; the password itself gets into no log. It runs the app's own code (ui/src/live-settings.ts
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
let answer = {}, calls = [], timers = [], copied = [], focused = [], handlers = [], heard = {};
const tell = async (event, payload) => { (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload })); await settle(); };
let written = []; // what gets into the console, the storage and the shell: the password must not be there
for (const level of ['log', 'info', 'warn', 'error', 'debug']) { const say = console[level]; console[level] = (...a) => { written.push(a.map((x) => (x instanceof Error ? x.stack : JSON.stringify(x))).join(' ')); say(...a); }; }
const store = () => ({ getItem: () => null, setItem: (...a) => { written.push(a.join('=')); }, removeItem: none });
globalThis.document = { documentElement: { lang: 'en' }, hidden: true, activeElement: null, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [], getElementById: (id) => ({ focus: () => focused.push(id) }) };
globalThis.localStorage = store(); globalThis.sessionStorage = store();
Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { clipboard: { writeText: async (t) => { copied.push(t); } } } });
const onWindow = new Set();
globalThis.window = { addEventListener: (name, f) => { onWindow.add(f); }, removeEventListener: (name, f) => { onWindow.delete(f); }, dispatchEvent: none, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return 0; }
    written.push(JSON.stringify([cmd, a]));
    if (cmd !== 'rpc') return null;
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
  ru: { both: 'Не работает · смените порты', save: 'Не удалось сохранить. Попробуйте ещё раз', find: 'Не удалось подобрать порт. Попробуйте ещё раз', labels: ['Порты', 'Порт SOCKS5', 'Порт HTTP', 'Подобрать свободный', 'Сохранить', 'Отмена', 'Поменяйте порт и в программах, которые используют прокси'], range: 'От 1024 до 65535', same: 'Порты должны быть разными',
    port_busy: ['Порт n занят другой программой', 'Не работает, порт n занят'], port_reserved: ['Порт n зарезервирован Windows', 'Не работает, порт n зарезервирован'] },
  en: { both: 'Not working · change the ports', save: 'Couldn’t save. Try again', find: 'Couldn’t find a free port. Try again', labels: ['Ports', 'SOCKS5 port', 'HTTP port', 'Find a free one', 'Save', 'Cancel', 'Change the port in the programs that use the proxy too'], range: 'From 1024 to 65535', same: 'The ports must differ',
    port_busy: ['Port n is used by another program', 'Not working, port n is in use'], port_reserved: ['Port n is reserved by Windows', 'Not working, port n is reserved'] },
  tr: { both: 'Çalışmıyor · portları değiştirin', save: 'Kaydedilemedi. Tekrar deneyin', find: 'Boş port bulunamadı. Tekrar deneyin', labels: ['Portlar', 'SOCKS5 portu', 'HTTP portu', 'Boş port bul', 'Kaydet', 'İptal', 'Proxy’yi kullanan programlarda da portu değiştirin'], range: '1024 ile 65535 arasında', same: 'Portlar farklı olmalı',
    port_busy: ['n portunu başka bir program kullanıyor', 'Çalışmıyor, n portu kullanımda'], port_reserved: ['n portu Windows tarafından ayrılmış', 'Çalışmıyor, n portu ayrılmış'] },
  zh: { both: '无法使用 · 请更改端口', save: '保存失败，请重试', find: '未能找到可用端口，请重试', labels: ['端口', 'SOCKS5 端口', 'HTTP 端口', '查找可用端口', '保存', '取消', '请在使用代理的程序中也更改端口'], range: '1024 到 65535 之间', same: '两个端口不能相同',
    port_busy: ['端口 n 已被其他程序占用', '无法使用，端口 n 已被占用'], port_reserved: ['端口 n 已被 Windows 保留', '无法使用，端口 n 已被保留'] },
  fa: { both: 'کار نمی‌کند · درگاه‌ها را عوض کنید', save: 'ذخیره نشد. دوباره امتحان کنید', find: 'درگاه آزادی پیدا نشد. دوباره امتحان کنید', labels: ['درگاه‌ها', 'درگاه SOCKS5', 'درگاه HTTP', 'یافتن درگاه آزاد', 'ذخیره', 'لغو', 'درگاه را در برنامه‌هایی که از پروکسی استفاده می‌کنند هم عوض کنید'], range: 'از 1024 تا 65535', same: 'درگاه‌ها باید متفاوت باشند',
    port_busy: ['درگاه n را برنامهٔ دیگری گرفته است', 'کار نمی‌کند، درگاه n گرفته شده است'], port_reserved: ['درگاه n را Windows رزرو کرده است', 'کار نمی‌کند، درگاه n رزرو شده است'] },
};

// the password on this PC, as approved: the title, while it is off, while it is on, the warning
const LOGIN = {
  ru: ['Спрашивать пароль и на этом компьютере', 'Сейчас программы этого компьютера входят без пароля', 'Укажите имя и пароль в каждой программе, которая использует прокси', 'Программы без пароля потеряют связь'],
  en: ['Ask for the password on this PC too', 'Programs on this PC now connect without a password', 'Enter the name and password in every program that uses the proxy', 'Programs without the password will lose connection'],
  zh: ['这台电脑上也要求密码', '目前这台电脑上的程序无需密码', '请在每个使用代理的程序中填写用户名和密码', '未填写密码的程序将断开连接'],
  fa: ['در این رایانه هم رمز بخواهد', 'اکنون برنامه‌های این رایانه بدون رمز وارد می‌شوند', 'نام و رمز را در هر برنامه‌ای که از پروکسی استفاده می‌کند وارد کنید', 'برنامه‌های بدون رمز ارتباطشان قطع می‌شود'],
  tr: ['Bu bilgisayarda da parola sor', 'Şu an bu bilgisayardaki programlar parolasız girer', 'Proxy kullanan her programa adı ve parolayı girin', 'Parolasız programlar bağlantıyı kaybeder'],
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
for (const css of ['app.css', 'app.fa.css', 'app.zh.css']) assert.match(read('../src/design/' + css), /span\.ex-wn\{[^}]*color:var\(--warning-text\)[^}]*\}\n[^\n]*span\.ex-wn\.calm\{color:var\(--muted\)/, `${css}: the two looks of the warning`);
for (const css of ['app.css', 'app.fa.css', 'app.zh.css']) assert.match(read('../src/design/' + css), /\.sx-row\.ad\.px-dead \.lsb\{display:none\}/, `${css}: "Copy" beside a proxy that does not work`);
assert.doesNotMatch(read('../src/live-i18n.ts'), /proxyBusy/, 'one line for both proxies is back');

const ID = ['px-s', 'px-h'], NAME = ['socks', 'http'];
for (const [lang, say] of Object.entries(SAY)) {
  document.documentElement.lang = lang;
  const PAGE = read(`../src/screens/${lang}/Settings.html`).match(/<sc-if value="\{\{is\.proxy\}\}"[^>]*>(.*)<\/sc-if>$/m)[1];
  const Settings = liveSettings(await drawing(lang));
  const px = (more) => ({ on: true, lan: false, host: '', socks_port: 1080, http_port: 8080, user: 'mistgate', password: 'pass-word', socks_error: '', http_error: '', clients: 0, ...more });
  let service;
  const open = async (more, answers = {}) => {
    calls = []; timers = []; handlers = []; heard = {}; copied = []; focused = []; service = px(more);
    answer = { status: () => ({ state: 'off', server: '' }), 'settings.get': () => ({ kill_switch: 'while' }), 'subs.list': () => ({ subs: [] }), 'proxy.get': () => ({ ...service }),
      'settings.set': (p) => { if ('proxy' in p) service.on = p.proxy; if ('proxy_local_login' in p) service.local_login = p.proxy_local_login; if (p.proxy_socks_port) service.socks_port = p.proxy_socks_port; if (p.proxy_http_port) service.http_port = p.proxy_http_port; return { kill_switch: 'while' }; },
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
    assert.deepEqual([x.buttons, x.note, x.sub], [false, false, errors[0] && errors[1] ? say.both : see(await open()).sub], `${lang}: ${errors}: the rest is as always`);
    const lan = { lan: true, host: '10.0.0.5' }, y = see(await open({ ...lan, socks_error: errors[0], http_error: errors[1] }));
    assert.equal(y.sub, errors[0] && errors[1] ? say.both : see(await open(lan)).sub, `${lang}: ${errors}, open to the network: the line at the top`);
  }
  { const off = see(await open({ on: false })).sub; assert.notEqual(off, say.both); assert.equal(see(await open({ on: false, socks_error: 'port_busy', http_error: 'port_busy' })).sub, off, `${lang}: switched off, the line at the top`); }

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

  // ---- not saved: said under the port that was changed, once the service has told that it still has the old one
  const no = () => { throw { code: 'timeout' }; }, up = () => tell('mg://service', { up: true }), changed = () => tell('mg://settings', { kill_switch: 'while' });
  for (const [on, typed] of [[true, ['2080', null]], [true, [null, '3080']], [true, ['2080', '3080']], [false, [null, '3080']]]) {
    const s = await open({ on }, { 'settings.set': no }), want = typed.map((t) => (t ? say.save : say.range)), put = () => typed.forEach((t, i) => t && type(s, i, t)); put(); await save(s);
    for (const when of ['at once', 'a moment later']) { const x = see(s); assert.deepEqual([x.fields.map((f) => [f.value, f.bad, f.says, f.find]), x.buttons, x.can, x.note], [typed.map((t, i) => [t ?? ['1080', '8080'][i], !!t, want[i], false]), true, true, false], `${lang}: ${typed} not saved, on: ${on}, ${when}`); await moment(); }
    const [set, waits] = later(); answer['settings.set'] = set; s.renderVals().pp.save({ detail: 1 }); assert.deepEqual(says(s), [say.range, say.range], `${lang}: ${typed}: pressed again, and the words of the first time stay`); await settle();
    await s.loadProxy(); assert.deepEqual(says(s), [say.range, say.range], `${lang}: ${typed}: said before the second answer`);
    waits[0].no({ code: 'timeout' }); await settle(); assert.deepEqual(says(s), want, `${lang}: ${typed} not saved the second time`);
    answer['settings.set'] = (p) => { service.socks_port = p.proxy_socks_port ?? 1080; service.http_port = p.proxy_http_port ?? 8080; return {}; }; await save(s); await moment();
    assert.deepEqual([says(s), values(s), see(s).buttons], [['', ''], typed.map((t, i) => t ?? ['1080', '8080'][i]), false], `${lang}: ${typed} saved the third time`);
  }
  { // typing takes the words away, in that field only, and they do not come back
    const s = await open({}, { 'settings.set': no }); type(s, 0, '2080'); type(s, 1, '3080'); await save(s); type(s, 0, '2081'); assert.deepEqual(says(s), [say.range, say.save], `${lang}: typed after a failure`);
    type(s, 0, '2080'); await moment(); await changed(); assert.deepEqual([says(s), values(s)], [[say.range, say.save], ['2080', '3080']], `${lang}: the words are back under a field that was typed in`);
    type(s, 0, '3080'); assert.equal(says(s)[1], say.same, `${lang}: the same port, over a failure`); s.renderVals().pp.undo(); await moment(); assert.deepEqual(see(s).fields.map((f) => [f.says, f.bad]), [['', false], ['', false]], `${lang}: a failure after "${say.labels[5]}"`); }
  { // the number was changed, or the button pressed again, while the first save was on its way: its failure is not about what is there now
    const s = await open(), [set, waits] = later(); answer['settings.set'] = set; type(s, 1, '3080'); await save(s); type(s, 1, '4080'); waits[0].no({}); await settle(); assert.deepEqual([says(s), values(s)[1]], [[say.range, say.range], '4080'], `${lang}: a failure under another number`);
    await save(s); await save(s); waits[1].no({}); await settle(); assert.deepEqual([says(s)[1], waits.length], [say.range, 3], `${lang}: the first of two presses has failed, the second is on its way`); waits[2].no({}); await settle(); assert.equal(says(s)[1], say.save, `${lang}: both have failed`); }
  // saved all the same, only later than we waited: each way of hearing of it takes the words away
  for (const [how, hear] of [['the second question', moment], ['the event of the settings', changed], ['the service is back', up]]) {
    const s = await open({}, { 'settings.set': no }); type(s, 1, '3080'); await save(s); assert.equal(says(s)[1], say.save); service.http_port = 3080; await hear();
    assert.deepEqual([says(s), values(s), see(s).buttons, see(s).rows[1].text], [['', ''], ['1080', '3080'], false, '127.0.0.1:3080'], `${lang}: saved late, ${how}`);
    const t = await open({ http_error: 'port_busy' }, { 'proxy.free_port': no }); await find(t, 1); assert.equal(says(t)[1], say.find); service.http_port = 8087; service.http_error = ''; await hear();
    assert.deepEqual([says(t), values(t), see(t).fields[1].find], [['', ''], ['1080', '8087'], false], `${lang}: a free port found late, ${how}`);
  }
  { // an event comes with the new number, and why it does not work a moment later
    const s = await open({}, { 'settings.set': no }); type(s, 1, '3080'); await save(s); await moment(); service.http_port = 3080; await changed(); service.http_error = 'port_busy'; await moment(); assert.equal(says(s)[1], word('port_busy', '3080'), `${lang}: saved late, and taken`); }
  for (const saved of [false, true]) { // the service does not answer at all: nothing is claimed until it is back
    const s = await open(); answer['settings.set'] = answer['proxy.get'] = no; type(s, 1, '3080'); await save(s); await moment();
    assert.deepEqual([says(s), values(s)[1], see(s).buttons], [[say.range, say.range], '3080', true], `${lang}: the service is silent, and it is said that nothing was saved`);
    if (saved) service.http_port = 3080; answer['proxy.get'] = () => ({ ...service }); await up(); assert.deepEqual([says(s), values(s)[1]], [saved ? ['', ''] : [say.range, say.save], '3080'], `${lang}: the service is back, saved: ${saved}`);
    const t = await open({ http_error: 'port_busy' }); answer['proxy.free_port'] = answer['proxy.get'] = no; await find(t, 1); await moment(); assert.equal(says(t)[1], word('port_busy', '8080'), `${lang}: the service is silent, and it is said that no port was found`);
    type(t, 0, '2080'); await save(t); assert.deepEqual([says(t)[1], values(t)[0]], [word('port_busy', '8080'), '2080'], `${lang}: the other port is saved, and of this one nothing is known`);
    if (saved) service.http_port = 8087, service.http_error = ''; answer['proxy.get'] = () => ({ ...service }); await up(); assert.equal(says(t)[1], saved ? '' : say.find, `${lang}: the service is back, a free port found: ${saved}`);
  }

  // ---- no free port: said in the place of why the port does not work; the button and the reason beside the address stay
  for (const i of [0, 1]) for (const code of ['port_busy', 'port_reserved']) for (const how of ['refused', 'none is free']) {
    const was = ['1080', '8080'], s = await open({ [NAME[i] + '_error']: code }, { 'proxy.free_port': () => (how === 'refused' ? no() : { ...service }) }); await find(s, i);
    for (const when of ['at once', 'a moment later']) { const x = see(s); assert.deepEqual([x.fields[i], x.fields[1 - i].says, x.rows[i], x.note, x.buttons], [{ value: was[i], bad: true, says: say.find, find: true }, '', { dead: true, text: word(code, was[i], 1) }, false, false], `${lang}: ${NAME[i]}, ${code}, ${how}, ${when}`); await moment(); }
    const [get, waits] = later(); answer['proxy.free_port'] = get; [s.renderVals().pp.s, s.renderVals().pp.h][i].find({ detail: 1 }); assert.equal(says(s)[i], word(code, was[i]), `${lang}: pressed again, and the words of the first time stay`); await settle();
    service[NAME[i] + '_port'] += 7; service[NAME[i] + '_error'] = ''; waits[0].yes({ ...service }); await settle(); assert.deepEqual([says(s), see(s).fields[i].find, see(s).note], [['', ''], false, true], `${lang}: a free port the second time`);
    const t = await open({ [NAME[i] + '_error']: code }, { 'proxy.free_port': no }); await find(t, i); type(t, i, '9'); type(t, i, was[i]); await moment(); assert.equal(says(t)[i], word(code, was[i]), `${lang}: typed after no port was found`);
    await find(t, i); service[NAME[i] + '_error'] = code === 'port_busy' ? 'port_reserved' : 'port_busy'; await t.loadProxy(); assert.equal(says(t)[i], word(service[NAME[i] + '_error'], was[i]), `${lang}: another reason by now`);
    const u = await open({ [NAME[i] + '_error']: code }, { 'proxy.free_port': no }); await find(u, i); service[NAME[i] + '_port'] = 9090; await u.loadProxy(); assert.equal(says(u)[i], word(code, '9090'), `${lang}: moved late, to a port that is taken too`);
  }
  { // a press for one port leaves what is said of the other
    const s = await open({ http_error: 'port_busy' }, { 'proxy.free_port': no, 'settings.set': no }); await find(s, 1); type(s, 0, '2080'); s.renderVals().pp.save({ detail: 1 }); assert.equal(says(s)[1], say.find, `${lang}: one port is saved, and the words of the other are gone`);
    await settle(); assert.deepEqual(says(s), [say.save, say.find], `${lang}: each has its own words`); s.renderVals().pp.h.find({ detail: 1 }); assert.deepEqual(says(s), [say.save, word('port_busy', '8080')], `${lang}: the other way round`); await settle(); }

  // ---- a switch or a new password that was refused says none of it, and what is pressed next is done
  { const s = await open({ http_error: 'port_busy' }, { 'settings.set': no, 'proxy.password': no }), row = { querySelector: () => null }, renew = { querySelector: (q) => (q === '.g-refresh' ? {} : null) }; type(s, 0, '2080');
    s.renderVals().pxTog(); s.renderVals().pxLanTog(); s.onPage({ target: { closest: (q) => (q === '.sx-row.ad' ? row : q === '.sx-row.ad .lsb' ? renew : null) } }); await settle();
    for (const when of ['at once', 'a moment later']) { assert.deepEqual([calls.filter(([m]) => m === 'settings.set' || m === 'proxy.password').length, says(s), values(s)], [3, [say.range, word('port_busy', '8080')], ['2080', '8080']], `${lang}: a refused switch is told under a port, ${when}`); await moment(); }
    await save(s); answer['settings.set'] = (p) => { if ('proxy_lan' in p) service.lan = p.proxy_lan; return {}; }; s.renderVals().pxLanTog(); await find(s, 1); assert.deepEqual([s.state.px, says(s), values(s)], ['lan', [say.save, say.range], ['2080', '8087']], `${lang}: after a failure the next ones are not done`); }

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

  { // no port was found, it is free after all, and then taken again for the same reason: that is not the old press's failure
    const s = await open({ http_error: 'port_busy' }, { 'proxy.free_port': no }); await find(s, 1); await moment(); assert.equal(says(s)[1], say.find);
    for (const error of ['', 'port_busy']) { service.http_error = error; await s.loadProxy(); }
    assert.equal(says(s)[1], word('port_busy', '8080'), `${lang}: the words of an old press are back`); }
  { // Settings is left: nothing is asked for or drawn any more, and nothing of it stays at the window
    onWindow.clear(); const s = await open(), [get, waits] = later(); await changed(); assert.ok(onWindow.size && timers.length); answer['proxy.get'] = get; void s.loadProxy(); await settle();
    s.componentWillUnmount(); calls = []; const was = s.state.pSaved; await moment(); waits[0].yes({ ...service, http_port: 9999 }); await settle();
    assert.deepEqual([calls, s.state.pSaved, onWindow.size], [[], was, 0], `${lang}: Settings was left`); }

  // ---- the addresses are the saved ports, and "Copy" takes what the row shows
  { const s = await open({ lan: true, host: '192.168.7.7', socks_port: 2081, http_port: 3081 }); type(s, 0, '5555'); type(s, 1, '6666'); const x = see(s); assert.deepEqual(x.rows, [{ dead: false, text: '192.168.7.7:2081' }, { dead: false, text: '192.168.7.7:3081' }], `${lang}: the addresses`);
    for (const { text: shown } of x.rows) { const row = { querySelector: (q) => (q === '.mo' ? { textContent: shown } : null) }, button = { querySelector: (q) => (q === '.g-copy' ? {} : null) }; s.onPage({ target: { closest: (q) => (q === '.sx-row.ad' ? row : q === '.sx-row.ad .lsb' ? button : null) } }); }
    assert.deepEqual(copied, ['192.168.7.7:2081', '192.168.7.7:3081'], `${lang}: "Copy"`); }

  // ---- the password on this PC too. The row as a person sees it: null when it is not there
  const [title, isOff, isOn, warning] = LOGIN[lang];
  const login = (s) => {
    const v = s.renderVals(); let html = PAGE.replace(/ on[A-Z]\w+="[^"]*"/g, '');
    for (let was = ''; was !== html;) { was = html; html = html.replace(/<sc-if value="\{\{([^}]*)\}\}"[^>]*>((?:(?!<\/?sc-if)[\s\S])*)<\/sc-if>/g, (_, path, inside) => (at(v, path) ? inside : '')); }
    html = fill(html, v);
    if (!v.is.proxy || /<div class="sx-stack hide">/.test(html) || !html.includes('ex-pw')) return null;
    const [, row] = html.match(/<div class="sx-card"><div class="sx-row ex-pw">(.*?<\/button>)<\/div><div class="sx-row ad"><span class="mono neu"><span class="gl g-user"/), sw = row.match(/<button[^>]*>/)[0], [, tx] = row.match(/<span class="tx">(.*)<\/span><button/), warn = tx.match(/<span class="ex-wn ([^"]*)" id="px-pw" role="status">(.*?)<\/span>$/);
    assert.deepEqual([tx.match(/<b>([^<]*)/)[1], attr(sw, 'aria-label'), attr(sw, 'role'), attr(sw, 'aria-describedby')], [title, title, 'switch', 'px-ps px-pw'], `${lang}: the switch and its name`);
    const on = attr(sw, 'aria-checked') === 'true'; assert.equal(attr(sw, 'class').trim(), on ? 'sw on' : 'sw', `${lang}: the look of the switch`);
    assert.equal(tx.match(/<span id="px-ps">([^<]*)/)[1], on ? isOn : isOff, `${lang}: the line under the title`);
    if (warn) assert.equal(text(warn[2]), warning, `${lang}: the warning`);
    return [on, warn ? warn[1] || 'loud' : 'none'];
  };
  assert.match(PAGE, /<button class="sw \{\{pw\.c\}\}"[^>]* onClick="\{\{pw\.tog\}\}"/, `${lang}: the switch does nothing`);
  const OFF = [false, 'calm'], NEW = [true, 'loud'], ON = [true, 'none'], tap = (s) => s.renderVals().pw.tog(), go = (s, i) => s.renderVals().nav[i].go(); // 6: the proxy, 7: About
  const enter = async (more, answers) => { const s = await open({ local_login: false, ...more }, answers); go(s, 6); return s; };
  written = [];
  for (const lan of [{}, { lan: true, host: '10.0.0.5' }]) {
    const it = `${lang}, ${lan.lan ? 'open to the network' : 'this PC only'}`, s = await enter(lan); assert.deepEqual(login(s), OFF, `${it}: off`);
    type(s, 0, '2080'); tap(s); assert.deepEqual(login(s), NEW, `${it}: just pressed`); await settle(); assert.deepEqual(sent(), [['settings.set', { proxy_local_login: true }]], `${it}: what is sent`);
    for (const when of ['answered', 'a moment later']) { assert.deepEqual([login(s), values(s)[0]], [NEW, '2080'], `${it}: switched on, ${when}`); await moment(); }
    go(s, 7); assert.equal(login(s), null); go(s, 6); assert.deepEqual(login(s), ON, `${it}: the section is opened again`); await changed(); await moment(); assert.deepEqual(login(s), ON, `${it}: the warning is back by itself`);
    tap(s); await settle(); await moment(); assert.deepEqual([login(s), sent().at(-1)], [OFF, ['settings.set', { proxy_local_login: false }]], `${it}: switched off`);
    tap(s); await settle(); assert.deepEqual(login(s), NEW, `${it}: on for the second time`);
    s.renderVals().pxTog(); await settle(); assert.equal(login(s), null, `${it}: the proxy is off`);
    assert.deepEqual(login(await enter({ ...lan, local_login: true })), ON, `${it}: on already`);
    const by = await open({ ...lan, local_login: true }); by.setState({ sec: 'proxy' }); assert.deepEqual(login(by), ON, `${it}: on already, opened by a link to the section`);
    const old = await enter({ ...lan, local_login: undefined }); assert.equal(login(old), null, `${it}: a service that does not know the setting`);
  }
  assert.equal(login(await enter({ on: false, local_login: true })), null, `${lang}: the row while the proxy is off`);
  { const [get, waits] = later(), s = await enter({}, { 'proxy.get': get }); assert.equal(login(s), null, `${lang}: the row before the service has answered`); waits[0].yes({ ...service }); await settle(); go(s, 6); assert.deepEqual(login(s), OFF); }
  { const s = await enter(); service.local_login = true; await changed(); assert.deepEqual(login(s), ON, `${lang}: switched on elsewhere`); }
  { const s = await enter(); tap(s); await settle(); service.local_login = false; await changed(); assert.deepEqual(login(s), OFF, `${lang}: switched on here, then off elsewhere`); }
  // refused: the switch goes back, no warning is left that was not there, and the next press works
  for (const [was, shown] of [[false, OFF], [true, ON]]) for (const silent of [false, true]) {
    const s = await enter({ local_login: was }); answer['settings.set'] = no; if (silent) answer['proxy.get'] = no; tap(s); assert.equal(login(s)[0], !was); await settle(); const it = `${lang}: refused, on before: ${was}, silent: ${silent}`;
    for (let i = 0; i < 2; i++) { assert.deepEqual(login(s), shown, it); await moment(); }
    answer['settings.set'] = (p) => { service.local_login = p.proxy_local_login; return {}; }; answer['proxy.get'] = () => ({ ...service }); tap(s); await settle(); assert.deepEqual(login(s), was ? OFF : NEW, `${it}, the next press`);
  }
  { const s = await enter({}, { 'settings.set': no }); tap(s); await settle(); service.local_login = true; await moment(); assert.deepEqual(login(s), NEW, `${lang}: switched on after all, later than we waited`); }
  // quick presses, before a screen is drawn between them too: one request at a time, in their order, and the last one is what stays
  for (const [n, end] of [[2, OFF], [3, NEW]]) for (const failed of [-1, 0, n - 1]) {
    const s = await enter(), [set, waits] = later(), { tog } = s.renderVals().pw, it = `${lang}: ${n} quick presses, refused: ${failed}`; answer['settings.set'] = set;
    for (let i = 0; i < n; i++) tog(); await settle(); assert.deepEqual([sent().length, login(s)], [1, end], `${it}, at once`);
    for (let i = 0; i < n; i++) {
      assert.deepEqual([login(s), sent().at(-1)], [end, ['settings.set', { proxy_local_login: i % 2 === 0 }]], `${it}, before answer ${i + 1}`);
      if (i === failed) waits[i].no({ code: 'timeout' }); else { service.local_login = i % 2 === 0; waits[i].yes({}); }
      await settle(); if (i < n - 1) { await moment(); await changed(); }
    }
    for (const when of ['at once', 'a moment later']) { assert.deepEqual([login(s), sent().length], [failed === n - 1 ? (n === 2 ? NEW : OFF) : end, n], `${it}, answered, ${when}`); await moment(); }
  }
  { // an answer that was asked for before the press comes after it
    const s = await enter(), [get, waits] = later(), old = { ...service }; answer['proxy.get'] = get; void s.loadProxy(); tap(s); await settle(); waits[1].yes({ ...service }); await settle(); waits[0].yes(old); await settle(); assert.deepEqual(login(s), NEW, `${lang}: an old answer has turned the switch back`); }
  { // the password: shown and copied when asked for, renewed, refused; and in nothing that is written down
    const s = await enter({ password: 'SeCrEt-old' }, { 'proxy.password': () => { service.password = 'SeCrEt-new'; return { ...service }; } }), press = (glyph) => s.onPage({ target: { closest: (q) => (q === '.sx-row.ad' ? { querySelector: (x) => (x === '.g-key' ? {} : null) } : q === '.sx-row.ad .lsb' ? { querySelector: (x) => (x === glyph ? {} : null) } : null) } });
    assert.doesNotMatch(fill(PAGE, s.renderVals()), /SeCrEt/, `${lang}: the password is on the screen unasked`);
    tap(s); await settle(); press('.g-copy'); press('.g-refresh'); await settle(); press('.g-copy'); assert.deepEqual([copied, login(s)], [['SeCrEt-old', 'SeCrEt-new'], NEW], `${lang}: a new password`);
    s.renderVals().pwdTog(); assert.ok(fill(PAGE, s.renderVals()).includes('SeCrEt-new')); answer['settings.set'] = answer['proxy.password'] = no; tap(s); press('.g-refresh'); await settle(); await moment();
    assert.ok(written.some((x) => x.includes('proxy_local_login')) && !written.some((x) => /SeCrEt|pass-word/.test(x)), `${lang}: the password was written down`); }

  // ---- the keyboard's place: a button pressed from it goes away, and the port it was about has the focus. A mouse moves nothing
  for (const [detail, to] of [[0, ['px-h']], [1, []]]) {
    let s = await open(); type(s, 1, '3080'); await save(s, { detail }); assert.deepEqual(focused, to, `${lang}: the focus after "${say.labels[4]}"`);
    s = await open(); type(s, 1, '3080'); s.renderVals().pp.undo({ detail }); assert.deepEqual([focused, values(s)], [to, ['1080', '8080']], `${lang}: the focus after "${say.labels[5]}"`);
    s = await open({ http_error: 'port_busy' }); await find(s, 1, { detail }); assert.deepEqual(focused, to, `${lang}: the focus after "${say.labels[3]}"`);
  }
}
globalThis.setTimeout = realTimeout;
console.log('the local proxy: the password on this PC; the ports: the words, the numbers, taken and reserved, what is sent, late answers, what was not saved or not found, and the addresses, in', Object.keys(SAY).length, 'languages');
