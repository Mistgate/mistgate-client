// What this checks: "Move settings" in Settings > About. Saving gives the shell the settings as they are now, and says only a refusal. What
// a file opens: a window for one that is none, for a newer one, for one that changes nothing; else the sheet with the groups that would
// change and no other, their rules, DNS and kill switch from and to, a weaker one with a sign. A group that is off is not sent. After
// "Apply": what came of it, the way back, also over a reload by the file's language; "Always" only after its question; a refusal of some
// or of all. Words in five languages, the focus, Escape, a second press, an answer that comes too late, and nothing of the file in the console.
// In a browser, on the built pages (dist) over a stand-in of the service. Run after `pnpm build`:
// node --experimental-strip-types tools/check-transfer-screen.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';
import { fileOf, partsOf } from '../src/transfer.ts';

const WORDS = { // the board's, and the approved ones it has none of (none, er, ask)
  en: { row: ['Move settings', 'Rules, DNS, mode and appearance. No subscriptions, keys or passwords', 'Save to file', 'Load from file', 'The file shows the sites and programs from your rules'], pick: 'What will change', g: ['Site rules', 'Program rules', 'DNS', 'Mode and kill switch', 'Appearance and language'], ks: ['Off', 'While connected', 'Always'], apply: 'Apply', cancel: 'Cancel', done: 'Done', x: 'Close',
    bad: ['This is not a Mistgate settings file', 'Choose the file you saved in Mistgate on the other computer', 'Choose another'], newer: ['The file is from a newer Mistgate version', 'Update Mistgate on this PC and load the file again', 'Update Mistgate'], same: ['Nothing to change', 'The settings in the file match the current ones'], part: ['Some settings were not applied', 'Everything else already works', 'Applied', 'Not applied'],
    erDown: 'Could not save the file. The Mistgate service is not responding', down: 'The Mistgate service is not responding', stuck: 'Couldn’t restore the previous settings',
    ok: 'Settings loaded', undo: 'Restore previous', undone: 'Previous settings restored', two: '2 programs were not found here, their rules will work once installed', none: 'Settings were not applied', er: 'Could not save the file. Choose another folder', ask: 'If you cancel, the current mode stays. The other settings are already moved' },
  ru: { row: ['Перенос настроек', 'Правила, DNS, режим и вид. Без подписок, ключей и паролей', 'Сохранить в файл', 'Загрузить из файла', 'В файле видны сайты и программы из ваших правил'], pick: 'Что изменится', g: ['Правила сайтов', 'Правила программ', 'DNS', 'Режим и kill switch', 'Вид и язык'], ks: ['Выкл', 'Пока подключено', 'Всегда'], apply: 'Применить', cancel: 'Отмена', done: 'Готово', x: 'Закрыть',
    bad: ['Это не файл настроек Mistgate', 'Выберите файл, который сохранили в Mistgate на другом компьютере', 'Выбрать другой'], newer: ['Файл из более новой версии Mistgate', 'Обновите Mistgate на этом компьютере и загрузите файл снова', 'Обновить Mistgate'], same: ['Менять нечего', 'Настройки в файле такие же, как сейчас'], part: ['Часть настроек не применилась', 'Остальное уже работает', 'Применено', 'Не применилось'],
    erDown: 'Не удалось сохранить файл. Служба Mistgate не отвечает', down: 'Служба Mistgate не отвечает', stuck: 'Не удалось вернуть прежние настройки',
    ok: 'Настройки загружены', undo: 'Вернуть прежние', undone: 'Прежние настройки вернулись', two: '2 программы здесь не найдены, правила для них заработают после установки', none: 'Настройки не применились', er: 'Не удалось сохранить файл. Выберите другую папку', ask: 'Если отменить, режим останется прежним. Остальные настройки уже перенесены' },
  zh: { row: ['迁移设置', '规则、DNS、模式和外观。不含订阅、密钥和密码', '保存到文件', '从文件加载', '文件中会包含您规则里的网站和程序'], pick: '将更改的内容', g: ['网站规则', '程序规则', 'DNS', '模式和 Kill Switch', '外观和语言'], ks: ['关闭', '连接期间', '始终'], apply: '应用', cancel: '取消', done: '完成', x: '关闭',
    bad: ['这不是 Mistgate 设置文件', '请选择您在另一台电脑的 Mistgate 中保存的文件', '选择其他文件'], newer: ['文件来自更新版本的 Mistgate', '请更新这台电脑上的 Mistgate，然后重新加载文件', '更新 Mistgate'], same: ['没有需要更改的内容', '文件中的设置与当前相同'], part: ['部分设置未应用', '其余设置已生效', '已应用', '未应用'],
    erDown: '无法保存文件，Mistgate 服务没有响应', down: 'Mistgate 服务没有响应', stuck: '无法恢复之前的设置',
    ok: '设置已加载', undo: '恢复原设置', undone: '已恢复原设置', two: '此处未找到 2 个程序，安装后其规则即生效', none: '设置未应用', er: '无法保存文件，请选择其他文件夹', ask: '如果取消，将保留原模式。其他设置已转移' },
  fa: { row: ['انتقال تنظیمات', 'قاعده‌ها، DNS، حالت و ظاهر. بدون اشتراک، کلید و رمز', 'ذخیره در فایل', 'بارگذاری از فایل', 'سایت‌ها و برنامه‌های قاعده‌های شما در فایل دیده می‌شوند'], pick: 'چه چیزی تغییر می‌کند', g: ['قاعده‌های سایت', 'قاعده‌های برنامه', 'DNS', 'حالت و کلید قطع اضطراری', 'ظاهر و زبان'], ks: ['خاموش', 'هنگام اتصال', 'همیشه'], apply: 'اعمال', cancel: 'لغو', done: 'تمام', x: 'بستن',
    bad: ['این فایل تنظیمات Mistgate نیست', 'فایلی را انتخاب کنید که در Mistgate رایانه دیگر ذخیره کرده‌اید', 'انتخاب فایل دیگر'], newer: ['فایل از نسخه جدیدتر Mistgate است', '‏Mistgate را در این رایانه به‌روز کنید و فایل را دوباره بارگذاری کنید', 'به‌روزرسانی Mistgate'], same: ['چیزی برای تغییر نیست', 'تنظیمات فایل با تنظیمات فعلی یکی است'], part: ['بخشی از تنظیمات اعمال نشد', 'بقیه از همین حالا کار می‌کند', 'اعمال شد', 'اعمال نشد'],
    erDown: 'فایل ذخیره نشد. سرویس Mistgate پاسخ نمی‌دهد', down: 'سرویس Mistgate پاسخ نمی‌دهد', stuck: 'تنظیمات قبلی بازگردانده نشد',
    ok: 'تنظیمات بارگذاری شد', undo: 'بازگرداندن قبلی', undone: 'تنظیمات قبلی برگشت', two: '2 برنامه اینجا پیدا نشد؛ قاعده‌هایشان پس از نصب کار می‌کنند', none: 'تنظیمات اعمال نشد', er: 'فایل ذخیره نشد. پوشه دیگری انتخاب کنید', ask: 'اگر لغو کنید، حالت قبلی می‌ماند. بقیه تنظیمات منتقل شده‌اند' },
  tr: { row: ['Ayarları taşıma', 'Kurallar, DNS, mod ve görünüm. Abonelik, anahtar ve parola yok', 'Dosyaya kaydet', 'Dosyadan yükle', 'Dosyada kurallarınızdaki siteler ve programlar görünür'], pick: 'Neler değişecek', g: ['Site kuralları', 'Program kuralları', 'DNS', 'Mod ve kill switch', 'Görünüm ve dil'], ks: ['Kapalı', 'Bağlıyken', 'Her zaman'], apply: 'Uygula', cancel: 'İptal', done: 'Tamam', x: 'Kapat',
    bad: ['Bu bir Mistgate ayar dosyası değil', 'Diğer bilgisayarda Mistgate’te kaydettiğiniz dosyayı seçin', 'Başka dosya seç'], newer: ['Dosya daha yeni bir Mistgate sürümünden', 'Bu bilgisayarda Mistgate’i güncelleyip dosyayı yeniden yükleyin', 'Mistgate’i güncelle'], same: ['Değişecek bir şey yok', 'Dosyadaki ayarlar şu ankiyle aynı'], part: ['Bazı ayarlar uygulanmadı', 'Diğerleri çalışıyor', 'Uygulandı', 'Uygulanmadı'],
    erDown: 'Dosya kaydedilemedi. Mistgate hizmeti yanıt vermiyor', down: 'Mistgate hizmeti yanıt vermiyor', stuck: 'Önceki ayarlar geri yüklenemedi',
    ok: 'Ayarlar yüklendi', undo: 'Eskileri geri getir', undone: 'Eski ayarlar geri geldi', two: '2 program burada bulunamadı, kuralları kurulunca çalışır', none: 'Ayarlar uygulanmadı', er: 'Dosya kaydedilemedi. Başka bir klasör seçin', ask: 'İptal ederseniz önceki mod kalır. Diğer ayarlar taşındı' },
};
const LANGS = Object.keys(WORDS), ARROW = { fa: '←' };
const PROGRAMS = { // how many are not here, where the form of the words depends on it
  en: { 1: '1 program was not found here, its rule will work once installed', 5: '5 programs were not found here, their rules will work once installed' },
  ru: { 1: '1 программа здесь не найдена, правило для неё заработает после установки', 3: '3 программы здесь не найдены, правила для них заработают после установки', 5: '5 программ здесь не найдено, правила для них заработают после установки',
    11: '11 программ здесь не найдено, правила для них заработают после установки', 12: '12 программ здесь не найдено, правила для них заработают после установки', 21: '21 программа здесь не найдена, правило для неё заработает после установки', 24: '24 программы здесь не найдены, правила для них заработают после установки' },
};
const fa = (n) => String(n).replace(/\d/g, (d) => '۰۱۲۳۴۵۶۷۸۹'[d]);

// ---- the service and the shell, over a reload of the page too. In localStorage: the settings, the rules, what was asked for, what is refused
const service = (settings, rules) => { // of this PC, until the first start
  if (location.protocol !== 'http:') return;
  const get = (k, no) => JSON.parse(localStorage.getItem(k) ?? 'null') ?? no, set = (k, x) => localStorage.setItem(k, JSON.stringify(x));
  const handlers = [], heard = {}, said = [];
  Object.assign(window, { said, late: [], hold: '' });
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  for (const k of ['log', 'info', 'warn', 'error', 'debug']) console[k] = (...a) => said.push(a.map((x) => x?.stack ?? (typeof x === 'object' ? JSON.stringify(x) : String(x))).join(' '));
  addEventListener('unhandledrejection', (e) => said.push('unhandled ' + JSON.stringify(e.reason)));
  const note = (what, x) => set('sent', [...get('sent', []), [what, x]]);
  const no = (key) => { if (get('refuse', []).includes(key)) throw { code: get('code', 'service_error') }; };
  const lost = (keys) => { if (get('lost', []).some((k) => keys.includes(k))) throw { code: 'timeout' }; }; // it is done, and the answer does not come
  const rpc = {
    'settings.get': () => get('settings', settings), 'routes.get': () => ({ mode: 'smart', rules: get('rules', rules) }), 'subs.list': () => ({ subs: [] }), status: () => ({ state: 'off', server: 'auto', protocol: 'auto', error: '', step: '', since_unix: 1 }),
    'settings.set': (p) => { for (const k of Object.keys(p)) no(k); note('settings.set', p); const now = { ...get('settings'), ...p }; set('settings', now); setTimeout(() => window.tell('mg://settings', now)); lost(Object.keys(p)); return now; },
    'routes.set': (p) => { no(p.block ? 'sites' : 'apps'); note('routes.set', p); const now = get('rules'); for (const [k, x] of Object.entries(p)) now[k] = { ...now[k], ...x }; set('rules', now); lost([p.block ? 'sites' : 'apps']); return { rules: now }; },
  };
  const shell = {
    save_settings_file: ({ text }) => { note('save', text); if (get('refuse', []).includes('save')) throw 'disk full'; return !get('closed', false); },
    open_settings_file: () => { note('open'); return get('file', null); },
    missing_programs: ({ paths }) => { note('missing', paths); if (get('refuse', []).includes('missing')) throw 'no'; return get('gone', 0); },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return 0; }
      const key = cmd === 'rpc' ? a.method : cmd, does = cmd === 'rpc' ? rpc[a.method] : shell[cmd];
      if (cmd === 'rpc') no(key);
      if (!does) { if (cmd === 'rpc') throw { code: 'unknown_method' }; return null; }
      const x = cmd === 'rpc' ? a.params : a;
      if (window.hold === key) return new Promise((yes, wrong) => window.late.push(() => { try { yes(does(x)); } catch (e) { wrong(e); } }));
      return does(x);
    },
  };
};
// in the page
const tools = () => {
  const $ = (s) => document.querySelector(s), $$ = (s) => [...document.querySelectorAll(s)], rest = () => new Promise((r) => setTimeout(r, 40));
  const until = async (what, found) => { for (let i = 0; i < 150; i++) { const x = found(); if (x) return x; await new Promise((r) => setTimeout(r, 20)); } throw new Error('not on the screen: ' + what); };
  const text = (s, root = document) => root.querySelector(s)?.textContent.trim() ?? '', press = (b) => { b.focus(); b.click(); };
  const seen = (e) => !!e && e.checkVisibility() && e.offsetWidth > 0;
  // the words of a row begin beside its picture
  const near = (r) => { const at = document.createRange(), pic = r.querySelector('.mono').getBoundingClientRect(); at.selectNodeContents(r.querySelector('b')); const b = at.getBoundingClientRect(); return Math.min(Math.abs(b.left - pic.right), Math.abs(pic.left - b.right)) < 14; };
  const say = (b) => b.getAttribute('aria-label') ?? b.textContent.trim();
  const BUTTONS = { save: '.ex-mb .lsb', load: '#mv-load', undo: '.ex-ok .lsb', undoPart: '.sheet.ex-mv .cf-a .lsb', first: '.sheet .cf-a .lsb', main: '.sheet .cf-a .addb', x: '.sheet .back', beside: '.scrim' };
  window.t = {
    go: async (screen, sec) => { if (sec) sessionStorage.setItem('mg.sec', sec); dispatchEvent(new CustomEvent('mg-nav', { detail: screen })); await rest(); },
    ready: async () => { await until('the row', () => $('.ex-mr')); await rest(); },
    section: async (i) => { $$('.sx-ni')[i].click(); await rest(); },
    press: async (name) => { press(await until(name, () => $(BUTTONS[name]))); await rest(); return window.t.now(); },
    twice: async (name) => { const b = await until(name, () => $(BUTTONS[name])); press(b); b.click(); await rest(); return window.t.now(); },
    // a real double click: its second half says that it is one
    double: async (name) => { const b = await until(name, () => $(BUTTONS[name])); press(b); await rest(); (b.isConnected ? b : $(BUTTONS[name]))?.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 2 })); await rest(); return window.t.now(); },
    flip: async (i) => { press($$('.sheet .sw')[i]); await rest(); return window.t.now(); },
    key: async (key) => { document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })); await rest(); return window.t.now(); },
    answer: async () => { window.hold = ''; for (let i = 0; i < 8; i++) { window.late.splice(0).forEach((f) => f()); await rest(); } return window.t.now(); },
    row: () => [text('.ex-mr b'), text('.ex-mr .tx > span'), ...$$('.ex-mb .lsb').map((b) => b.textContent.trim()), $$('.ex-ml').at(-1).textContent.trim()],
    kill: async () => { await window.t.section(0); return $$('.pick [role=radio]').slice(0, 3).map((b) => b.textContent.trim()); },
    now: () => {
      const w = $('.sheet'), note = $('.ex-ok'), box = w?.getBoundingClientRect(), er = $('.ex-er');
      return {
        lang: document.documentElement.lang, light: !!$('.mg.t-light, .t-light'), sec: $('.sx-ni[aria-current="page"]')?.textContent.trim() && $$('.sx-ni').findIndex((x) => x.getAttribute('aria-current') === 'page'), screen: $('.sx-nav') ? 'Settings' : 'other',
        focus: document.activeElement === $('#mv-load') ? 'load' : w?.contains(document.activeElement) ? 'window' : document.activeElement?.matches('.sx-ni[aria-current]') ? 'section' : document.activeElement?.tagName, inert: $$('[inert]').length,
        note: note && { t: text('b', note), part: note.classList.contains('some'), clear: (note.getAnimations().forEach((a) => a.finish()), getComputedStyle(note).opacity === '1'), sign: seen(note.querySelector(':scope > .gl')), tick: seen(note.querySelector('.ex-ck')), undo: text('.lsb', note), told: note.parentElement.getAttribute('role'), of: $('#mv-load').getAttribute('aria-describedby') === note.querySelector('b').id },
        er: er && { t: er.textContent.trim(), told: er.parentElement.getAttribute('role') },
        win: w && {
          t: text('.sh-h b, .cf-t', w), s: text('.sh-h .tx > span', w), p: text('p.cf-p', w), name: w.getAttribute('aria-label'), role: w.getAttribute('role'), modal: w.getAttribute('aria-modal'), desc: document.getElementById(w.getAttribute('aria-describedby'))?.textContent ?? '', buttons: [...w.querySelectorAll('.cf-a button')].map(say), x: w.querySelector('.back')?.getAttribute('aria-label') ?? null,
          behind: [...w.parentElement.children].filter((x) => x !== w && !x.matches('.scrim')).every((x) => x.inert), whole: box.top >= 0 && box.bottom <= innerHeight && box.left >= 0 && box.right <= innerWidth && w.scrollWidth <= w.clientWidth
            && [...w.querySelectorAll('.ex-r')].every((r) => { if (!near(r)) return false; const at = [...r.children].map((x) => x.getBoundingClientRect()).sort((a, b) => a.left - b.left); return [r.querySelector('b'), ...r.children].every((x) => x.scrollWidth <= x.clientWidth + 1) && at.every((x, i) => !i || x.left >= at[i - 1].right); }), // nothing lies over its neighbour
          rows: [...w.querySelectorAll('.ex-r')].map((r) => { const sw = r.querySelector('.sw'), k = r.querySelector('.ex-ks'), c = r.querySelector('.ex-c'), v = r.querySelector('.vchip:not(.ex-ks)'); return { t: text('.tx', r), n: c ? c.textContent : '', ...(k ? { ks: k.textContent.trim(), weak: seen(k.querySelector('.gl')) && k.classList.contains('warn') } : {}), ...(v ? { v: v.textContent.trim() } : {}), ...(sw ? { on: sw.getAttribute('aria-checked'), said: sw.getAttribute('aria-label') + '|' + (document.getElementById(sw.getAttribute('aria-describedby'))?.textContent.trim() ?? '') } : {}) }; }),
          apps: text(':scope > .ex-n', w), dis: w.querySelector('.cf-a .addb')?.disabled, ask: text('.ex-kn', w),
        },
      };
    },
  };
};

const SETTINGS = { kill_switch: 'always', route_mode: 'smart', route_region: 'ru', dns: 'auto', lan: true, protocol: 'auto', game: false, autoconnect: false };
const RULES = { direct: { collections: [], sites: ['mine.example'], apps: ['c:\\mine\\mine.exe'] }, vpn: { collections: [], sites: [], apps: [] }, block: { collections: [], sites: [], apps: [] }, bypass: { collections: [], sites: [], apps: [] } };
const mine = (lang, s = {}) => partsOf({ ...SETTINGS, ...s }, RULES, { theme: 'dark', lang });
// the other PC: everything is another there
const THEIRS = (lang, more = {}) => ({
  sites: { direct: { collections: ['geosite:vk'], sites: ['foreign-a.example', 'foreign-b.example'] }, vpn: { collections: [], sites: ['foreign-c.example'] }, block: { collections: [], sites: [] } },
  apps: { direct: ['c:\\foreign\\one.exe'], vpn: ['c:\\foreign\\two.exe'] }, dns: '9.9.9.9, 2620:fe::fe', mode: { route_mode: 'selected', route_region: 'auto', kill_switch: 'off' }, look: { theme: 'light', lang }, ...more,
});
const sites = (p) => ['routes.set', p.sites], apps = (p) => ['routes.set', { direct: { apps: p.apps.direct }, vpn: { apps: p.apps.vpn } }], dns = (p) => ['settings.set', { dns: p.dns }];
const mode = (p, kill = true) => { const { kill_switch, ...way } = p.mode; return ['settings.set', kill ? { ...way, kill_switch } : way]; };

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
  const page = (call) => evaluate(`window.t.${call}`);
  const home = async () => { await open(''); for (let i = 0; !(await evaluate('!!document.querySelector(".mg")')); i++) { assert.ok(i < 100, 'no screen'); await new Promise((r) => setTimeout(r, 30)); } };
  const there = async () => { await page(`go('Settings', 'about')`); await page('ready()'); };
  const silent = async (at) => { const said = await evaluate('(window.said ?? []).join("\\n")'); assert.ok(!said.includes('foreign') && !said.includes('unhandled'), `${at}: in the console: ${said.slice(0, 300)}`); };
  // anew: this PC's settings, the file that will be chosen (null: Windows' dialog is closed)
  const start = async (lang, file, more = {}) => {
    const kept = { settings: { ...SETTINGS, ...more.settings }, rules: RULES, file: typeof file === 'string' || file === null ? file : fileOf(file), gone: more.gone ?? 0, refuse: more.refuse ?? [], code: more.code ?? 'service_error', lost: more.lost ?? [], closed: more.closed ?? false };
    await silent('before the next page'); // its console goes with it
    await evaluate(`sessionStorage.clear(); localStorage.clear(); localStorage.setItem('lang', ${JSON.stringify(lang)}); for (const [k, x] of Object.entries(${JSON.stringify(kept)})) localStorage.setItem(k, JSON.stringify(x))`);
    await home(); await there();
  };
  const put = (key, x) => evaluate(`localStorage.setItem(${JSON.stringify(key)}, ${JSON.stringify(JSON.stringify(x))})`);
  const sent = async () => { const x = JSON.parse(await evaluate(`localStorage.getItem('sent') ?? '[]'`)); await put('sent', []); return x; };
  const changed = async () => (await sent()).filter(([what]) => what.endsWith('.set'));
  // the page is loaded anew by a press
  const anew = async (press) => {
    await silent(press);
    const old = await evaluate('performance.timeOrigin');
    await evaluate(`void window.t.${press}`);
    for (let i = 0; ; i++) { assert.ok(i < 200, `${press}: the page was not loaded anew`); await new Promise((r) => setTimeout(r, 30)); if (await evaluate(`performance.timeOrigin !== ${old} && !!window.t && document.readyState === 'complete' && !!document.querySelector('.mg')`).catch(() => false)) break; }
    await page('ready()');
    return page('now()');
  };
  const quiet = async (at) => {
    await silent(at);
    assert.ok(!(await evaluate(`JSON.stringify({ ...sessionStorage })`)).includes('foreign'), `${at}: the file is kept`);
  };
  const shut = (x, at, focus = 'load') => assert.deepEqual([x.win, x.inert, x.focus], [null, 0, focus], `${at}: closed, and where the focus is`);
  const modal = (x, name, role, at) => { assert.ok(x.win, `${at}: no window`); assert.deepEqual([x.win.name, x.win.t, x.win.role, x.win.modal, x.win.behind, x.win.whole, x.focus], [name, name, role, 'true', true, true, 'window'], at); };
  await open('');

  // ---- five languages: the row, every window and line in the board's words
  for (const lang of LANGS) {
    const w = WORDS[lang], num = lang === 'fa' ? fa : String, theirs = THEIRS(lang), arrow = ARROW[lang] ?? '→', rows = (vals) => w.g.map((t, i) => ({ t, ...vals[i] }));
    await start(lang, theirs, { gone: 2 });
    assert.deepEqual(await page('row()'), w.row, lang);
    let x = await page(`press('load')`);
    modal(x, w.pick, 'dialog', `${lang}: the sheet`);
    const weak = `${w.ks[2]} ${arrow} ${w.ks[0]}`, address = '9.9.9.9\n2620:fe::fe', on = (n, more = {}) => ({ n, on: 'true', ...more });
    assert.deepEqual(x.win.rows, rows([on(num(4), { said: `${w.g[0]}|${num(4)}` }), on(num(2), { said: `${w.g[1]}|${num(2)}` }), on(address, { said: `${w.g[2]}|${address}` }), on('', { ks: weak, weak: true, said: `${w.g[3]}|${weak}` }), on('', { said: `${w.g[4]}|` })]), `${lang}: the groups`);
    assert.deepEqual([x.win.buttons, x.win.x, x.win.apps, x.win.dis], [[w.cancel, w.apply], w.x, w.two.replace('2', num(2)), false], lang);
    // the question about "Always" and the kill switch have the words of the switch itself
    assert.deepEqual(await page('kill()'), w.ks, `${lang}: the words of the kill switch`);
    for (const [from, to] of [[1, 2], [2, 1], [0, 1]]) { // and in the sheet, whichever way it goes
      await start(lang, mine(lang, { kill_switch: ['off', 'while', 'always'][to] }), { settings: { kill_switch: ['off', 'while', 'always'][from] } });
      const [r] = (await page(`press('load')`)).win.rows;
      assert.deepEqual([r.ks, r.weak], [`${w.ks[from]} ${arrow} ${w.ks[to]}`, to < from], `${lang}: the kill switch in the sheet`);
    }
    for (const [n, words] of Object.entries(PROGRAMS[lang] ?? {})) {
      await start(lang, theirs, { gone: Number(n) });
      assert.equal((await page(`press('load')`)).win.apps, words, `${lang}: ${n} programs`);
    }
    // done and back
    await start(lang, theirs);
    await page(`press('load')`);
    x = await page(`press('main')`);
    shut(x, `${lang}: applied`);
    assert.deepEqual(x.note, { t: w.ok, part: false, sign: false, tick: true, undo: w.undo, told: 'status', of: true, clear: true }, lang);
    x = await page(`press('undo')`);
    shut(x, `${lang}: back`);
    assert.deepEqual([x.note.t, x.note.undo, x.note.part], [w.undone, '', false], lang);
    // some are refused
    await start(lang, theirs, { refuse: ['dns'] });
    await page(`press('load')`);
    x = await page(`press('main')`);
    modal(x, w.part[0], 'dialog', `${lang}: some are refused`);
    assert.deepEqual([x.win.s, x.win.buttons, x.win.rows], [w.part[1], [w.undo, w.done], rows([2, 2, 3, 2, 2].map((i) => ({ n: '', v: w.part[i] })))], lang);
    x = await page(`press('main')`);
    shut(x, `${lang}: "Done"`);
    assert.deepEqual(x.note, { t: w.part[0], part: true, sign: true, tick: false, undo: w.undo, told: 'status', of: true, clear: true }, lang);
    // all are refused; the windows for a file that is not taken; the question; no place to save
    await start(lang, theirs, { refuse: ['dns', 'sites', 'apps', 'route_mode'] });
    await page(`press('load')`); await page('flip(4)');
    x = await page(`press('main')`);
    modal(x, w.none, 'alertdialog', `${lang}: all are refused`);
    assert.deepEqual([x.win.p, x.win.buttons, x.note], ['', [w.done], null], lang);
    shut(await page(`press('main')`), `${lang}: all are refused, closed`);
    for (const [file, [t, p, b]] of [['', w.bad], [JSON.stringify({ mistgate: 'settings', version: 2 }), w.newer], [mine(lang), w.same]]) {
      await start(lang, file);
      x = await page(`press('load')`);
      modal(x, t, 'alertdialog', lang);
      assert.deepEqual([x.win.p, x.win.desc, x.win.buttons], [p, p, b ? [w.cancel, b] : [w.done]], lang);
      shut(await page(`key('Escape')`), `${lang}, ${t}: Escape`);
    }
    await start(lang, mine(lang), { settings: { kill_switch: 'off' }, refuse: ['save'] });
    x = await page(`press('save')`);
    assert.deepEqual(x.er, { t: w.er, told: 'status' }, lang);
    await page(`press('load')`);
    x = await page(`press('main')`);
    assert.deepEqual([x.er, x.win?.ask, x.win?.behind, x.win?.whole, x.focus, x.note.t], [null, w.ask, true, true, 'window', w.ok], `${lang}: the question about "Always"`);
    await quiet(lang);
  }

  // ---- saving: the settings as they are at the press, and nothing said unless it was refused
  await start('en', null);
  await put('settings', { ...SETTINGS, dns: '1.1.1.1' });
  let x = await page(`press('save')`);
  assert.deepEqual(await sent(), [['save', fileOf(mine('en', { dns: '1.1.1.1' }))]], 'the file has what the service has now');
  assert.deepEqual([x.er, x.note, x.win], [null, null, null], 'saved: nothing is said');
  await put('closed', true); x = await page(`press('save')`); assert.deepEqual([x.er, x.win], [null, null], 'the dialog was closed: nothing is said');
  await sent(); await evaluate(`window.hold = 'save_settings_file'`); await page(`twice('save')`); await page('answer()'); assert.equal((await sent()).length, 1, 'saved twice by two presses');
  await put('refuse', ['save']); assert.ok((await page(`press('save')`)).er);
  await put('refuse', []); assert.equal((await page(`press('save')`)).er, null, 'the line goes with the next press');
  await put('refuse', ['routes.get']); assert.ok((await page(`press('save')`)).er, 'the service does not answer');
  assert.ok(!(await sent()).slice(2).some(([what]) => what === 'save'), 'a file without the rules');
  await page('section(0)'); await page('section(7)'); assert.equal((await page('now()')).er, null, 'the line is of this visit');

  // ---- what the sheet has: only what would change, one address or none, a stronger kill switch without the sign
  const only = async (parts, want, more = {}) => { await start('en', { ...mine('en', more.settings), ...parts }, more); const { win } = await page(`press('load')`); assert.deepEqual(win.rows.map((r) => [r.t, r.n, ...(r.ks ? [r.ks, r.weak] : [])]), want); return win; };
  const { g } = WORDS.en, theirs = THEIRS('en');
  await only({ dns: '1.1.1.1' }, [[g[2], '1.1.1.1']]);
  { const two = ['2001:db8:1234:5678:9abc:def0:1234:5678', '2001:db8:1234:5678:9abc:def0:1234:9999']; assert.equal((await only({ dns: two.join(', ') }, [[g[2], two.join('\n')]])).whole, true, 'two long addresses fit'); }
  await only({ dns: 'auto' }, [[g[2], '']], { settings: { dns: '1.1.1.1' } });
  await only({ mode: { ...mine('en').mode, route_mode: 'all' } }, [[g[3], '']]);
  await only({ mode: { ...mine('en').mode, kill_switch: 'while' } }, [[g[3], '', 'Always → While connected', true]]);
  await only({ mode: { ...mine('en').mode, kill_switch: 'while' } }, [[g[3], '', 'Off → While connected', false]], { settings: { kill_switch: 'off' } });
  await only({ mode: { ...mine('en').mode, kill_switch: 'always' } }, [[g[3], '', 'While connected → Always', false]], { settings: { kill_switch: 'while' } });
  assert.equal((await only({ sites: theirs.sites }, [[g[0], '4']], { gone: 2 })).apps, '', 'programs are not asked about without their group');
  assert.ok(!(await sent()).some(([what]) => what === 'missing'));
  assert.equal((await only({ apps: { direct: [], vpn: [] } }, [[g[1], '0']])).apps, '', 'no program is missing');
  assert.equal((await only({ apps: theirs.apps }, [[g[1], '2']], { gone: 2, refuse: ['missing'] })).apps, '', 'no answer about the programs');

  // ---- a group that is off: not sent, its line and its sign are gone; with all off there is nothing to apply
  await start('en', theirs, { gone: 2 });
  x = await page(`press('load')`);
  assert.deepEqual((await sent()).find(([what]) => what === 'missing'), ['missing', ['c:\\foreign\\one.exe', 'c:\\foreign\\two.exe']]);
  x = await page('flip(1)'); assert.deepEqual([x.win.rows[1].on, x.win.apps], ['false', ''], 'the programs are off');
  x = await page('flip(3)'); assert.deepEqual([x.win.rows[3].on, x.win.rows[3].weak], ['false', false], 'the kill switch is off the list');
  for (const i of [0, 2, 4]) x = await page(`flip(${i})`);
  assert.equal(x.win.dis, true, 'all are off');
  await evaluate(`document.querySelector('.sheet .addb').click()`);
  assert.deepEqual(await changed(), []);
  await page('flip(0)'); x = await page('flip(4)'); assert.equal(x.win.dis, false);
  x = await page(`press('main')`);
  assert.deepEqual(await changed(), [sites(theirs)], 'only what is on is sent');
  assert.deepEqual([x.light, x.note.t], [true, WORDS.en.ok], 'the look of the file');
  // and back: the rules that were here, nothing else, and the look
  x = await page(`press('undo')`);
  assert.deepEqual(await changed(), [sites(mine('en'))], 'only what was put in place comes back');
  assert.deepEqual([x.light, x.note.t], [false, WORDS.en.undone]);
  await page('section(0)'); await page('section(7)'); assert.equal((await page('now()')).note, null, '"restored" is of this visit');

  // ---- what was there is what was there at the press, not when the sheet was opened; the way back stays while the app runs
  await start('en', { ...mine('en'), dns: '9.9.9.9' });
  await page(`press('load')`); await put('settings', { ...SETTINGS, dns: '1.1.1.1' }); await page(`press('main')`);
  await page(`go('Routes')`); await there(); await changed();
  x = await page('now()'); assert.deepEqual([x.note?.undo, x.win], [WORDS.en.undo, null], 'after another screen');
  await home(); await there();
  // no answer, or a refusal: the button stays, and works by the next press
  await put('refuse', ['dns']); x = await page(`press('undo')`); assert.deepEqual([x.note?.t, x.note?.undo], [WORDS.en.stuck, WORDS.en.undo], 'it did not come back'); assert.equal(x.note.part, true);
  await put('refuse', []); await page(`press('undo')`); assert.deepEqual(await changed(), [['settings.set', { dns: '1.1.1.1' }]]);
  // the next file changes nothing at all: the way back from the one before it is still there
  await start('en', { ...mine('en'), dns: '9.9.9.9' });
  await page(`press('load')`); await page(`press('main')`); await put('refuse', ['dns']); await put('file', fileOf({ ...mine('en'), dns: '8.8.8.8' })); await page(`press('load')`);
  assert.equal((await page(`press('main')`)).win.t, WORDS.en.none);
  await put('refuse', []); await page(`press('main')`); await sent(); await page(`press('undo')`); assert.deepEqual(await changed(), [['settings.set', { dns: 'auto' }]]);
  // a second file before the first is put back: the way back is to what was before both
  await start('en', theirs, { refuse: ['dns'] }); await page(`press('load')`); await page(`press('main')`); await page(`press('main')`);
  await put('refuse', []); await page(`press('load')`); x = await page('now()'); assert.deepEqual(x.win.rows.map((r) => r.t), [g[2]], 'only what is left');
  x = await page(`press('main')`); assert.equal(x.note.t, WORDS.en.ok); await changed();
  x = await page(`press('undo')`); assert.deepEqual([await changed(), x.light, x.note.t], [[sites, apps, dns, mode].map((f) => f(mine('en'))), false, WORDS.en.undone], 'all that both have changed');
  // a second one of which a part is refused: its window has its own groups only
  await start('en', { ...mine('en'), sites: theirs.sites }); await page(`press('load')`); await page(`press('main')`); await put('refuse', ['dns']); await put('file', fileOf({ ...mine('en'), sites: theirs.sites, dns: '9.9.9.9', mode: theirs.mode }));
  await page(`press('load')`); x = await page(`press('main')`); assert.deepEqual(x.win.rows.map((r) => [r.t, r.v]), [[g[2], 'Not applied'], [g[3], 'Applied']], 'of the last file');
  // and when one group is in both
  await start('en', { ...mine('en'), dns: '9.9.9.9' }); await page(`press('load')`); await page(`press('main')`); await put('file', fileOf({ ...mine('en'), dns: '8.8.8.8' })); await page(`press('load')`); await page(`press('main')`);
  await changed(); await page(`press('undo')`); assert.deepEqual(await changed(), [['settings.set', { dns: 'auto' }]], 'what was before the first');
  // done, and the answer is lost: it is put back with the others, and alone
  await start('en', theirs, { lost: ['sites'] }); await page(`press('load')`); x = await page(`press('main')`); assert.deepEqual(x.win.rows.map((r) => r.v), ['Not applied', 'Applied', 'Applied', 'Applied', 'Applied']);
  await put('lost', []); await changed(); await page(`press('undoPart')`); assert.deepEqual(await changed(), [sites, apps, dns, mode].map((f) => f(mine('en'))), 'the group without an answer comes back too');
  await start('en', { ...mine('en'), sites: theirs.sites }, { lost: ['sites'] }); await page(`press('load')`); x = await page(`press('main')`); assert.deepEqual([x.win.t, x.win.p], [WORDS.en.none, WORDS.en.down]);
  await put('lost', []); await changed(); x = await page(`press('main')`); assert.deepEqual([x.note?.t, x.note?.undo, x.note?.part], [WORDS.en.none, WORDS.en.undo, true], 'there is a way back');
  x = await page(`press('undo')`); assert.deepEqual([await changed(), x.note.t], [[sites(mine('en'))], WORDS.en.undone]);
  // some are back and some are not: the next press is for the latter only
  await start('en', theirs); await page(`press('load')`); await page(`press('main')`); await put('refuse', ['dns']); x = await page(`press('undo')`); assert.deepEqual([x.note.t, x.light], [WORDS.en.stuck, false]); await changed();
  await put('refuse', []); x = await page(`press('undo')`); assert.deepEqual([await changed(), x.note.t], [[dns(mine('en'))], WORDS.en.undone], 'only what is left to put back');
  // the kill switch was made stronger while the sheet was open: it is said first, and done by the next press
  await start('en', { ...mine('en'), mode: { ...theirs.mode, kill_switch: 'off' } }, { settings: { kill_switch: 'off' } }); x = await page(`press('load')`); assert.equal(x.win.rows[0].ks, undefined);
  await put('settings', { ...SETTINGS, kill_switch: 'always' }); x = await page(`double('main')`); assert.deepEqual([x.win?.rows[0].ks, x.win?.rows[0].weak, await changed()], ['Always → Off', true, []], 'weaker by now');
  await page(`press('main')`); assert.deepEqual(await changed(), [mode({ mode: { ...theirs.mode, kill_switch: 'off' } })]);
  // a second file without an answer after a first that is in place: the line of the first stays
  await start('en', { ...mine('en'), dns: '9.9.9.9' }); await page(`press('load')`); await page(`press('main')`); await put('lost', ['sites']); await put('file', fileOf({ ...mine('en'), dns: '9.9.9.9', sites: theirs.sites }));
  await page(`press('load')`); await page(`press('main')`); x = await page(`press('main')`); assert.equal(x.note.t, WORDS.en.ok); await put('lost', []); await changed(); await page(`press('undo')`); assert.deepEqual(await changed(), [sites, dns].map((f) => f(mine('en'))));
  // "Always" waits behind the window about a part, and the way back is pressed there, in vain: it is not asked about any more
  await start('en', THEIRS('en', { mode: { ...theirs.mode, kill_switch: 'always' } }), { settings: { kill_switch: 'while' }, refuse: ['dns'] }); await page(`press('load')`); await page(`press('main')`); await put('refuse', ['route_mode']);
  x = await page(`press('undoPart')`); assert.deepEqual([x.win, x.note.t], [null, WORDS.en.stuck], 'no question after the way back');
  // the words of a silent service, and only of one
  for (const [lang, w] of Object.entries(WORDS)) for (const code of ['service_down', 'timeout', 'service_error']) {
    const quietly = code !== 'service_error';
    await start(lang, THEIRS(lang), { refuse: ['settings.get'], code });
    x = await page(`press('save')`); assert.equal(x.er.t, quietly ? w.erDown : w.er, `${lang}, ${code}: not saved`);
    x = await page(`press('load')`); assert.deepEqual([x.win.t, x.win.p], [w.none, quietly ? w.down : ''], `${lang}, ${code}: not loaded`);
    if (code === 'timeout') { await start(lang, { ...mine(lang), dns: '9.9.9.9' }); await page(`press('load')`); await page(`press('main')`); await put('refuse', ['dns']); x = await page(`press('undo')`); assert.deepEqual([x.note.t, x.note.undo, x.note.clear], [w.stuck, w.undo, true], `${lang}: not put back`); }
  }
  // the service is gone between the sheet and the press
  await start('en', theirs); await page(`press('load')`); await put('refuse', ['settings.get']);
  x = await page(`press('main')`); assert.deepEqual([x.win.t, x.note, await changed()], [WORDS.en.none, null, []], 'it does not know what is there now: nothing is touched');

  // ---- the file's language: the page is loaded anew, on the same place, with the same thing to say
  for (const [from, to] of [['en', 'ru'], ['ru', 'fa']]) {
    await start(from, THEIRS(to));
    await page(`press('load')`); await sent();
    x = await anew(`press('main')`);
    assert.deepEqual([x.lang, x.screen, x.sec, x.light, x.focus, x.win, x.note?.t, x.note?.undo], [to, 'Settings', 7, true, 'load', null, WORDS[to].ok, WORDS[to].undo], `${from} to ${to}`);
    assert.deepEqual(await changed(), [sites(theirs), apps(theirs), dns(theirs), mode(theirs)]);
    await quiet(`${from} to ${to}`);
    x = await anew(`press('undo')`);
    assert.deepEqual([x.lang, x.screen, x.sec, x.light, x.win, x.note?.t, x.note?.undo], [from, 'Settings', 7, false, null, WORDS[from].undone, ''], `${to} back to ${from}`);
    assert.deepEqual(await changed(), [sites, apps, dns, mode].map((f) => f(mine(from))), 'all of it comes back, "Always" without a question');
    await home(); assert.equal((await page('now()')).screen, 'other', 'the next start is on Home');
  }
  // some refused, "Always", and another language, all at once
  await start('en', THEIRS('tr', { mode: { ...theirs.mode, kill_switch: 'always' } }), { settings: { kill_switch: 'while' }, refuse: ['dns'] });
  await page(`press('load')`);
  x = await anew(`press('main')`); modal(x, WORDS.tr.part[0], 'dialog', 'after the reload');
  x = await page(`press('main')`); assert.deepEqual([x.win?.ask, x.focus, x.win?.behind], [WORDS.tr.ask, 'window', true], 'and then the question');
  shut(await page(`press('first')`), 'answered');

  // ---- some are refused: the others are in place, and all of those come back
  await start('en', theirs, { refuse: ['apps', 'dns'] });
  await page(`press('load')`); await page('flip(0)'); await sent();
  x = await page(`press('main')`);
  assert.deepEqual(x.win.rows.map((r) => [r.t, r.v]), [[g[1], 'Not applied'], [g[2], 'Not applied'], [g[3], 'Applied'], [g[4], 'Applied']], 'only what was asked for');
  assert.deepEqual(await changed(), [mode(theirs)]);
  x = await page(`press('undoPart')`); shut(x, 'back from the window');
  assert.deepEqual([await changed(), x.light, x.note.t], [[mode(mine('en'))], false, WORDS.en.undone]);
  for (const way of [`press('x')`, `press('beside')`, `key('Escape')`]) {
    await start('en', theirs, { refuse: ['dns'] }); await page(`press('load')`); await page(`press('main')`);
    x = await page(way); shut(x, way); assert.deepEqual([x.note.t, x.note.undo], [WORDS.en.part[0], WORDS.en.undo], `${way}: the way back stays`);
  }

  // ---- "Always" of a file: only after the question
  const always = { ...mine('en'), mode: { route_mode: 'all', route_region: 'ru', kill_switch: 'always' } }, ask = async (more = {}) => { await start('en', always, { settings: { kill_switch: 'while' }, ...more }); await page(`press('load')`); await sent(); return page(`press('main')`); };
  for (const no of [`press('first')`, `press('beside')`, `key('Escape')`]) {
    x = await ask(); assert.equal(x.win?.ask, WORDS.en.ask, 'the question');
    assert.deepEqual(await changed(), [mode(always, false)], 'before the answer: the rest is in place, the kill switch is not');
    x = await page(no); shut(x, no); assert.deepEqual([await changed(), x.note.t], [[], WORDS.en.ok], `${no}: the mode that was`);
  }
  await ask(); await sent(); await evaluate(`window.tell('mg://settings', ${JSON.stringify({ ...SETTINGS, kill_switch: 'while' })})`); assert.ok((await page('now()')).win, 'news of the settings does not answer for the person');
  x = await page(`twice('main')`); shut(x, '"Turn on"'); assert.deepEqual(await changed(), [['settings.set', { kill_switch: 'always' }]], 'once');
  await page(`press('undo')`); assert.deepEqual(await changed(), [['settings.set', { route_mode: 'smart', route_region: 'ru', kill_switch: 'while' }]]);
  await ask(); await sent(); await put('refuse', ['kill_switch']); assert.ok((await page(`press('main')`)).win, 'refused: the question stays');
  await put('refuse', []); shut(await page(`press('main')`), 'by the next press'); assert.deepEqual(await changed(), [['settings.set', { kill_switch: 'always' }]]);
  // the question of the switch itself is as it was
  await page('section(0)'); await put('settings', { ...SETTINGS, kill_switch: 'off' }); await evaluate(`window.tell('mg://settings', ${JSON.stringify({ ...SETTINGS, kill_switch: 'off' })})`);
  await evaluate(`window.t.rest = document.querySelectorAll('.pick [role=radio]')[2].click()`); await page(`go('Settings')`); x = await page('now()'); assert.deepEqual([x.win?.name, x.win?.ask], ['Turn on Always mode', ''], 'its own question has no word of a file');
  await page(`press('first')`); assert.equal((await page('now()')).win, null);

  // ---- a file that is not taken: where its buttons lead
  await start('en', 'no file of ours');
  await page(`press('load')`); await put('file', fileOf({ ...mine('en'), dns: '9.9.9.9' })); x = await page(`press('main')`);
  assert.deepEqual([x.win.t, x.focus, (await sent()).filter(([what]) => what === 'open').length], [WORDS.en.pick, 'window', 2], 'another one is chosen');
  await page(`key('Escape')`); await put('file', null); x = await page(`press('load')`); shut(x, 'Windows\' dialog was closed'); assert.equal(x.note, null);
  await start('en', JSON.stringify({ mistgate: 'settings', version: 2 }));
  await page(`press('load')`); x = await page(`press('main')`); assert.deepEqual([x.sec, x.win, x.inert, x.focus], [5, null, 0, 'section'], 'to the updates');
  await start('en', theirs, { refuse: ['settings.get'] }); x = await page(`press('load')`); modal(x, WORDS.en.none, 'alertdialog', 'the service does not answer'); assert.deepEqual(await changed(), []);

  // ---- two presses, and answers that come late
  await start('en', theirs); await evaluate(`window.hold = 'open_settings_file'`); await page(`twice('load')`); x = await page('answer()');
  assert.deepEqual([(await sent()).filter(([what]) => what === 'open').length, x.win?.t], [1, WORDS.en.pick], 'two presses on "Load"');
  await evaluate(`window.hold = 'routes.set'`); x = await page(`twice('main')`); assert.ok(x.win, 'the sheet waits');
  for (const early of [`key('Escape')`, `press('first')`, 'flip(0)']) { x = await page(early); assert.deepEqual([x.win?.t, x.win?.rows[0].on], [WORDS.en.pick, 'true'], `${early}: what is begun is not stopped half-way`); }
  await page('answer()'); assert.deepEqual(await changed(), [sites(theirs), apps(theirs), dns(theirs), mode(theirs)], 'two presses on "Apply"');
  await evaluate(`window.hold = 'routes.set'`); await page(`twice('undo')`); await page('answer()'); assert.deepEqual(await changed(), [sites, apps, dns, mode].map((f) => f(mine('en'))), 'two presses on "Restore"');
  for (const [away, home] of [['section(0)', 'section(7)'], [`go('Routes')`, `go('Settings', 'about')`]]) for (const key of ['open_settings_file', 'missing_programs']) {
    await start('en', theirs); await evaluate(`window.hold = '${key}'`); await page(`press('load')`); await page(away); await page('answer()'); await page(home); await page('ready()');
    x = await page('now()'); assert.deepEqual([x.win, x.note, x.inert], [null, null, 0], `${key}, ${away}: a late answer opens nothing`);
    assert.ok((await page(`press('load')`)).win, `${key}, ${away}: and the button works again`);
  }
  for (const refuse of [[], ['settings.get']]) { // away and back before the answer: it is still of the visit before
    await start('en', theirs, { refuse }); await evaluate(`window.hold = 'open_settings_file'`); await page(`press('load')`); await page('section(0)'); await page('section(7)'); x = await page('answer()');
    assert.deepEqual([x.win, x.note, x.inert], [null, null, 0], 'away and back: a late answer opens nothing');
  }
  // the groups are being put in place, and the person is on another screen: it goes on, and is said when they are back
  await start('en', { ...mine('en'), sites: theirs.sites }, {}); await page(`press('load')`); await evaluate(`window.hold = 'routes.set'`); await page(`press('main')`); await page(`go('Routes')`); await page('answer()');
  await there(); x = await page('now()'); assert.deepEqual([x.note?.t, x.win, await changed()], [WORDS.en.ok, null, [sites(theirs)]]);
  // the page went away in the middle: the way back is there
  await start('en', theirs); await page(`press('load')`); await evaluate(`window.hold = 'settings.set'`); await page(`press('main')`); await sent(); await home(); await there();
  x = await page('now()'); assert.deepEqual([x.note?.t, x.note?.undo], [WORDS.en.part[0], WORDS.en.undo]);
  await page(`press('undo')`); assert.deepEqual(await changed(), [sites, apps, dns].map((f) => f(mine('en'))), 'the mode was not sent: it is the person’s');
  // the same with a second file: the way back from the first is there too, and before anything was sent there is nothing to say
  await start('en', { ...mine('en'), sites: theirs.sites }); await page(`press('load')`); await page(`press('main')`); await put('file', fileOf({ ...theirs, sites: theirs.sites })); await page(`press('load')`); await evaluate(`window.hold = 'routes.set'`); await page(`press('main')`); await home(); await there();
  await changed(); await page(`press('undo')`); assert.deepEqual(await changed(), [sites, apps].map((f) => f(mine('en'))), 'the first file and what the second has begun');
  // refused before the page went away: it was not changed, and is the person's
  await start('en', theirs, { refuse: ['sites'] }); await page(`press('load')`); await evaluate(`window.hold = 'settings.set'`); await page(`press('main')`); await home(); await there();
  await put('refuse', []); await changed(); await page(`press('undo')`); assert.deepEqual(await changed(), [apps, dns].map((f) => f(mine('en'))), 'what was refused does not come back');
  // but when the first file has changed it, it does
  await start('en', { ...mine('en'), sites: theirs.sites }); await page(`press('load')`); await page(`press('main')`); await put('refuse', ['sites']); await put('file', fileOf({ ...theirs, sites: { ...theirs.sites, block: { collections: [], sites: ['other.example'] } } }));
  await page(`press('load')`); await evaluate(`window.hold = 'settings.set'`); await page(`press('main')`); await home(); await there(); await put('refuse', []); await changed(); await page(`press('undo')`); assert.deepEqual(await changed(), [sites, apps, dns].map((f) => f(mine('en'))));
  // the page went away while they were being put back: what is back is not put back again, and "Always" is not asked about
  await start('en', THEIRS('en', { mode: { ...theirs.mode, kill_switch: 'always' } }), { settings: { kill_switch: 'while' }, refuse: ['dns'] }); await page(`press('load')`); await page(`press('main')`); await put('refuse', []); await changed();
  await evaluate(`window.hold = 'settings.set'`); await page(`press('undoPart')`); assert.deepEqual(await changed(), [sites, apps].map((f) => f(mine('en')))); await home(); await there();
  x = await page('now()'); assert.deepEqual([x.win, x.note.t, x.note.undo], [null, WORDS.en.stuck, WORDS.en.undo]); await page(`press('undo')`); assert.deepEqual((await changed()).map(([m, p]) => [m, Object.keys(p).sort()]), [['settings.set', ['kill_switch', 'route_mode', 'route_region']]], 'only what was not back');
  await start('en', theirs); await page(`press('load')`); await evaluate(`window.hold = 'settings.get'`); await page(`press('main')`); await home(); await there(); assert.equal((await page('now()')).note, null, 'nothing was begun');
  // a file from a Mac, the page anew, then one from Windows: the kill switch goes back with the second, and not when the second was refused
  for (const refuse of [[], ['kill_switch']]) {
    await start('en', '', { settings: { kill_switch: 'while' } }); await put('file', fileOf({ ...mine('en'), mode: { route_mode: 'selected', route_region: 'auto', kill_switch: 'off' } }, true));
    x = await page(`press('load')`); assert.deepEqual(x.win.rows.map((r) => r.ks), [undefined], 'nothing is said of the kill switch'); await page(`press('main')`); await home(); await there();
    await put('refuse', refuse); await put('file', fileOf({ ...theirs, mode: { ...theirs.mode, route_mode: 'smart' } })); await page(`press('load')`); await page(`press('main')`); await page(`key('Escape')`);
    await put('refuse', []); await changed(); x = await page('now()'); await page(`press('${x.win ? 'undoPart' : 'undo'}')`);
    assert.deepEqual((await changed()).filter(([, p]) => p.route_mode), [mode(mine('en', { kill_switch: 'while' }), !refuse.length)], `the kill switch, ${refuse.length ? 'refused' : 'changed'}`);
  }
  await quiet('the end');
}, `(${service})(${JSON.stringify(SETTINGS)}, ${JSON.stringify(RULES)}); (${tools})();`);
console.log('moving the settings, on the screen: ok');
