// What this checks: the background service on the screens of a Mac (src/mac-service.ts). Each reason and each step of its button has
// its title, line and buttons on Home, in five languages, and the removal has them in Settings; no rights given leads back to
// the same request; where macOS cannot be asked (turned off in its settings, newer than Mistgate) no button asks it; the data is
// erased only when that was ticked, and the line about it is there again whenever the damaged list leads to the question; a command that does not answer is "it did not come out"; a service that is silent after the
// account was let in, or after its update, is "it does not answer". The page and the shell (src-tauri/src/mac_service.rs) know the same
// reasons and the same work. And as long as the shell says nothing of the service nothing of this is there, and "Fix it" is the old one.
// In a browser, on the built pages (dist-mac, built with MISTGATE_MAC=1): node --experimental-strip-types tools/check-mac-service.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { SERVICE_WORDS } from '../mac/service-words.ts';
import { inBrowser } from './browser.mjs';

const LANGS = ['ru', 'en', 'zh', 'fa', 'tr'], { ru, en } = SERVICE_WORDS;

// ---- the words themselves
assert.deepEqual(Object.keys(SERVICE_WORDS).sort(), [...LANGS].sort());
for (const [lang, words] of Object.entries(SERVICE_WORDS)) {
  const flat = Object.entries(words).flatMap(([k, x]) => [x].flat().map((t, i) => [`${lang}.${k}.${i}`, t]));
  assert.deepEqual(flat.map(([k]) => k.slice(3)), Object.entries(ru).flatMap(([k, x]) => [x].flat().map((_, i) => `${k}.${i}`)), `${lang}: not the same list of words as in Russian`);
  for (const [k, t] of flat) {
    assert.ok(t.trim(), `${k} is empty`);
    assert.doesNotMatch(t, /(?<!\p{L})ПК(?!\p{L})|\bPCs?\b|Windows|подпис(?:ан|ью Apple)|\bsigned\b|signature|Developer ID/iu, `${k}: ${t}`);
    if (lang !== 'ru') assert.doesNotMatch(t, /\p{Script=Cyrillic}/u, `${k}: ${t}`);
    if (lang === 'fa') assert.match(t, /^(\u200f|\p{Script=Arabic}|Applications$)/u, `${k}: it would be written from the left: ${t}`);
    if (lang !== 'en' && !/^Applications$/.test(t)) assert.ok(![en[k.split('.')[1]]].flat().includes(t), `${k} is the English one: ${t}`);
  }
}

// ---- the page and the shell name the same things
const source = (file) => readFileSync(new URL(file, import.meta.url), 'utf8'), names = (text) => [...new Set([...text.matchAll(/['"]([a-z-]*)['"]/g)].map((m) => m[1]))].sort();
const between = (text, from, to) => { const at = text.indexOf(from); assert.ok(at >= 0, `no "${from}"`); return text.slice(at, text.indexOf(to, at)).replace(/\/\/.*/g, ''); };
const page = source('../src/mac-service.ts'), shell = source('../src-tauri/src/mac_service.rs');
const known = names(between(page, 'const WHYS', '] as const')), says = names(between(shell, 'fn reason(', '\n}\n') + between(shell, 'fn place(', '\n}\n') + between(shell, '    match said {', '=>'));
assert.deepEqual(says, known, 'the reasons of the page and of the shell');
assert.deepEqual(names(between(shell, 'let work = match', '};')), names(between(page, 'export type Act', ';')).filter((x) => x !== 'settings'), 'the work that the page asks for and the shell does');
assert.match(shell, /\(None, "settings"\)/);
for (const x of names(between(shell, 'fn answer(', '\n}\n'))) assert.ok(known.includes(x) || ['done', 'denied', 'failed', 'part', 'data'].includes(x), `the page does not know the answer "${x}"`);

// ---- the shell and the service. "reason" of sessionStorage: what the shell says at the start; without it, it does not know the command
const service = () => {
  if (location.protocol !== 'http:') return;
  const now = Math.floor(Date.now() / 1000), handlers = [], heard = {};
  const servers = [{ id: 's1', name: 'Germany', protocol: 'hysteria2', country: 'DE' }];
  const subs = [{ id: 'u1', kind: 'url', managed: true, name: 'Plan', host: 'panel.example.com', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers }];
  Object.assign(window, { down: sessionStorage.getItem('down') === '1', acts: [], called: [], says: 'hang', st: { state: 'off', server: '', server_id: '', protocol: '', error: '', step: '', since_unix: 0 } });
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  window.reason = (reason) => window.tell('mg://mac-service', { reason });
  window.gone = (is) => { window.down = is; window.tell('mg://service', { up: !is }); };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return a.handler; }
      if (cmd === 'mac_service') {
        const first = sessionStorage.getItem('reason');
        if (first === null) throw 'Command mac_service not found';
        if (a.act === 'state') return { reason: first };
        window.acts.push(a.act);
        if (a.act !== 'settings' && a.lang !== document.documentElement.lang) window.acts.push(`in ${a.lang}`); // the system's own request
        if (window.says === 'none') throw 'Command mac_service not found';
        return new Promise((yes) => { window.answer = yes; if (window.says !== 'hang') yes(window.says); });
      }
      if (cmd !== 'rpc') { window.called.push(cmd); return cmd === 'fix_service' ? 'failed' : cmd === 'plugin:window|is_visible' ? true : null; }
      if (window.hangs) throw { code: 'timeout' };
      if (window.down) throw { code: 'service_down' };
      const answer = { status: window.st, 'subs.list': { subs }, 'settings.get': { kill_switch: 'off', protocol: 'auto' }, 'servers.ping': { rtt: {} } }[a.method];
      if (!answer) throw { code: 'unknown_method' };
      return structuredClone(answer);
    },
  };
};
// what is on the screen: the title, the lines, the buttons and the note under them
const shown = () => {
  const box = document.querySelector('.mc-rs') ?? document.querySelector('.mc-fw, .mc-st') ?? document.querySelector('.mc-rm');
  if (!box) return null;
  // innerText: without what is hidden, its place kept
  const t = (s) => [...box.querySelectorAll(s)].map((e) => e.innerText.replace(/\s+/g, ' ').trim()).filter(Boolean);
  return { kind: box.className.match(/mc-(rs|fw|st|rm)/)[1], h: t('h2, .cf-t, .tx > b'), p: t('.fw-tx p, .cf-p, .tx > span'), b: t('button, a[href]'), n: t('.fw-note, .mc-sa small') };
};
// where the lower part of the card is: it stays there while macOS asks
const places = () => JSON.stringify([...document.querySelectorAll('.mc-fw .fw-b, .mc-fw .fw-note, .mc-st, .mc-st .mc-sa, .mc-st .cta')].map((e) => { const r = e.getBoundingClientRect(); return [e.className.split(' ')[0], r.top, r.height]; }));
const NEW = `document.querySelectorAll('.mc-fw, .mc-st, .mc-rm, .mc-rs').length`, GO = '.mc-fw button.cta, .mc-st button.cta', ACT = { account: 'allow', outdated: 'install', absent: 'install' };

await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
  const rest = (ms) => new Promise((r) => setTimeout(r, ms));
  const until = async (what, expression) => { for (let i = 0; i < 200; i++) { if (await evaluate(expression)) return; await rest(25); } assert.fail(`${what}: ${JSON.stringify(await evaluate(`(${shown})()`))}`); };
  const start = async (reason, { lang = 'en', down = false } = {}) => {
    await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('lang', '${lang}'); sessionStorage.setItem('down', '${down ? 1 : 0}'); ${reason === null ? '' : `sessionStorage.setItem('reason', '${reason}')`}`);
    await open('');
    await until('Home does not open', `!!document.querySelector('.mc-fw, .mc-st, .fw, button.pw')`);
  };
  const click = async (css, n = 0) => { await until(`no ${css}`, `!!document.querySelectorAll('${css}')[${n}]`); await evaluate(`document.querySelectorAll('${css}')[${n}].click()`); await rest(40); };
  const acts = (what, want) => evaluate('acts.splice(0)').then((got) => assert.deepEqual(got, want, `${what}: what the shell was asked for`));
  const see = async (what, kind, h, p, b, n = []) => {
    const flat = (x) => x.replace(/\s+/g, ' '), want = { kind, h: [h], p: [p].flat().map(flat), b, n };
    let got;
    for (let i = 0; i < 80; i++) { got = await evaluate(`(${shown})()`); if (JSON.stringify(got) === JSON.stringify(want)) break; await rest(25); }
    assert.deepEqual(got, want, what);
  };
  await open('');

  // ---- the shell says nothing of the service: the window is as it was
  await start(null);
  await until('no servers', `document.querySelectorAll('.list .r').length > 1`);
  assert.equal(await evaluate(NEW), 0, 'the shell has said nothing, and the service is on Home');
  await evaluate('gone(true)');
  await until('the old card is not there', `!!document.querySelector('.fw-map .g-wrench')`);
  assert.equal(await evaluate(NEW), 0, 'the shell has said nothing, and the new card is there');
  await click('.fw .cta');
  await until('"Fix it" is not the old one', `called.includes('fix_service')`);
  await evaluate(`gone(false); sessionStorage.setItem('mg.sec', 'about'); tell('mg://nav', 'Settings')`);
  await until('no Settings', `!!document.querySelector('.sx-ab')`);
  assert.equal(await evaluate(NEW), 0, 'the shell has said nothing, and the removal is in Settings');

  for (const lang of LANGS) {
    const w = SERVICE_WORDS[lang];
    // ---- Home. The reason; its words; then by the step of the button: what it asks for, and the words of "no rights" and "did not come out"
    const get = [w.again, w.get], note = [w.note], drop = w.note + (lang === 'zh' ? '。' : '. ') + w.accountDrop;
    const steps = [
      ['absent', 'fw', w.absent, note, 'install', w.absentDeny, [w.absentFail, w.retry], get],
      ['old', 'fw', w.old, note, 'remove', w.removeDeny, w.kept, [w.again]],
      ['down', 'fw', w.down, note, 'install', [w.down[0], w.downDeny], [w.downFail, w.retry], get],
      ['account', 'fw', w.account, [drop], 'allow', [w.account[0], w.accountDeny], [w.accountFail, w.retry], [w.again], [w.accountDrop]],
      ['outdated', 'st', w.outdated, note, 'install', w.outdatedDeny, [w.outdatedFail, w.retry], [w.again]],
    ];
    for (const [reason, kind, [h, p, b], n, act, deny, fail, after, left = []] of steps) {
      const at = `${lang}, ${reason}`;
      await start(reason, { lang, down: kind === 'fw' });
      await see(at, kind, h, p, [b], n);
      // macOS draws the window's three buttons in this corner, in every language: a click there would not be ours
      assert.ok(await evaluate(`[...document.querySelectorAll('.mc-st, .mc-fw .cta')].every((e) => { const r = e.getBoundingClientRect(); return r.left >= 72 || r.top >= 28; })`), `${at}: under the window's buttons`);
      const wait = () => see(`${at}, macOS asks`, kind, h, p, [w.ask], left), stood = await evaluate(`(${places})()`);
      await click(GO); await wait();
      assert.equal(await evaluate(`(${places})()`), stood, `${at}, macOS asks: the button or what is under it has moved`);
      await click(GO); await acts(`${at}, pressed twice`, [act]); // one request at a time
      await evaluate(`answer('denied')`);
      await see(`${at}, no rights`, kind, ...deny, [w.again]);
      // the same request again, and it does not come out
      await click(GO); await wait(); await acts(`${at}, after no rights`, [act]);
      await evaluate(`answer('failed')`);
      await see(`${at}, failed`, kind, ...fail, after);
      await evaluate(`says = 'none'`); await click(GO); // no such command
      await acts(`${at}, after a failure`, [act]);
      await see(`${at}, no answer to the command`, kind, ...fail, after);
      // and it comes out
      await evaluate(`says = 'done'`); await click(GO);
      if (act === 'remove') { await see(`${at}, removed: now the new one`, 'fw', w.absent[0], w.absent[1], [w.absent[2]], note); continue; }
      await wait();
      await evaluate(`gone(false); reason('')`);
      await until(`${at}: it works, and the card is still there`, `!${NEW} && !!document.querySelector('button.pw')`);
    }
    // ---- no button asks macOS here
    await start('off', { lang, down: true });
    await see(`${lang}, off`, 'fw', ...w.off, [w.settings]);
    await click(GO); await acts(`${lang}, off`, ['settings']);
    await see(`${lang}, off, after the button`, 'fw', ...w.off, [w.settings]);
    for (const [says, more] of [['failed', [w.offSelf]], ['done', []], ['none', [w.offSelf]]]) { // the page did not open; it did; no such command
      await evaluate(`says = '${says}'`); await click(GO); await see(`${lang}, off, the settings answer "${says}"`, 'fw', w.off[0], [w.off[1], ...more], [w.settings]);
    }
    await acts(`${lang}, off, pressed three times`, ['settings', 'settings', 'settings']);
    await start('macos', { lang, down: true });
    await see(`${lang}, newer macOS`, 'fw', ...w.macos, [w.get]);
    assert.ok(await evaluate(`!document.querySelector('${GO}')`), `${lang}, newer macOS: its button is no link`);
    await start('macos-on', { lang });
    const link = async (css, what) => assert.ok(await evaluate(`!!document.querySelector('${css}') && !document.querySelector('${GO}')`), `${lang}, newer macOS, ${what}: its button is no link`);
    await see(`${lang}, newer macOS, it works`, 'st', ...w.macosOn, [w.get]); await link('.mc-st a.cta[href^="https:"]', 'it works');
    // it falls silent: the card that offers to start it would ask for the rights
    await evaluate('gone(true)'); await see(`${lang}, newer macOS, it fell silent`, 'fw', w.down[0], w.macosDown, [w.get]);
    await evaluate('gone(false)'); await see(`${lang}, newer macOS, it works again`, 'st', ...w.macosOn, [w.get]);
    assert.ok(await evaluate(`!!document.querySelector('button.pw')`), `${lang}, newer macOS: the service works, and there is nothing to connect with`);
    await evaluate(`sessionStorage.setItem('mg.sec', 'about'); tell('mg://nav', 'Settings')`);
    await see(`${lang}, newer macOS, Settings`, 'rm', ...w.macosOn, [w.get]); await link('.mc-rm a.lsb[href^="https:"]', 'Settings');
    await acts(`${lang}, newer macOS`, []);
    await start('macos-down', { lang, down: true });
    await see(`${lang}, newer macOS, silent`, 'fw', w.down[0], w.macosDown, [w.get]); await link('.mc-fw a.cta[href^="https:"]', 'silent');
    await evaluate(`sessionStorage.setItem('mg.sec', 'about'); tell('mg://nav', 'Settings')`); await until('no Settings', `!!document.querySelector('.sx-ab')`);
    assert.equal(await evaluate(NEW), 0, `${lang}, newer macOS, silent: the removal is in Settings`);
    await acts(`${lang}, newer macOS, silent`, []);
    for (const [reason, more] of [['place', []], ['home', [w.home]]]) {
      await start(reason, { lang, down: true });
      await see(`${lang}, ${reason}`, 'fw', w.place[0], [w.place[1], ...more], [w.quit]);
      await click(GO); await until(`${lang}, ${reason}: it does not quit`, `called.includes('quit_now')`);
      await acts(`${lang}, ${reason}`, []);
    }

    // ---- the removal
    const box = [w.cancel, w.question[2]], ask = (what, ...hint) => see(what, 'rs', w.question[0], [w.question[1], ...hint], box), OK = '.mc-rs .cf-a button';
    await start('list', { lang, down: true });
    await see(`${lang}, list`, 'fw', w.list[0], w.list[1], [w.list[2]], note);
    await click(GO); await ask(`${lang}, list: its button leads to the question`, w.eraseHint); await acts(`${lang}, list`, []);
    assert.equal(await evaluate(`document.querySelector('.mc-rs input').checked`), false, `${lang}, list: erasing is ticked from the start`);
    await click(OK); await click('.mc-rm .lsb'); await ask(`${lang}, list, cancelled, and asked for from the row`);
    // not ticked. "Try again" asks the question again, with the line; removed, the list is damaged still: Home offers to install,
    // the installation finds the list damaged, and its button leads to the line once more
    const hinted = async (what) => { await ask(`${lang}, list, ${what}`, w.eraseHint); assert.equal(await evaluate(`document.querySelector('.mc-rs input').checked`), false, `${lang}, list, ${what}: ticked`); };
    await start('list', { lang, down: true }); await click(GO); await hinted('the question');
    for (const [says, words] of [['denied', w.removeDeny], ['failed', w.kept], ['part', w.part]]) {
      await evaluate(`says = '${says}'`); await click(OK, 1); await see(`${lang}, list, not ticked, ${says}`, 'rs', ...words, [w.cancel, w.again]);
      await click(OK, 1); await hinted(`again after "${says}"`);
    }
    await acts(`${lang}, list, not ticked`, ['remove', 'remove', 'remove']);
    await evaluate(`says = 'done'`); await click(OK, 1);
    await see(`${lang}, list, removed and not erased`, 'fw', w.absent[0], w.absent[1], [w.absent[2]], note);
    await evaluate(`says = 'list'`); await click(GO); await see(`${lang}, list, installed again`, 'fw', w.list[0], w.list[1], [w.list[2]], note);
    await click(GO); await hinted('installed again'); await acts(`${lang}, list, removed and installed`, ['remove', 'install']);
    // ticked: it is erased, also at the second attempt, and the window's button installs the service again
    await click('.mc-rs input'); await evaluate(`says = 'hang'`); await click(OK, 1);
    await see(`${lang}, list, erasing`, 'rs', w.question[0], w.questionErase[0], [w.ask]);
    await evaluate(`answer('denied')`); await see(`${lang}, list, erasing, no rights`, 'rs', ...w.removeDeny, [w.cancel, w.again]);
    await evaluate(`says = 'done'`); await click(OK, 1); await see(`${lang}, list, erased`, 'rs', w.removed[0], w.removedList, [w.absent[2]]);
    await acts(`${lang}, list, ticked`, ['erase', 'erase']);
    await evaluate(`says = 'hang'`); await click(OK); await see(`${lang}, list, erased, installing`, 'fw', w.absent[0], w.absent[1], [w.ask]);
    await acts(`${lang}, list, erased, its button`, ['install']); await evaluate(`answer('denied')`);
    await see(`${lang}, list, erased, installing, no rights`, 'fw', ...w.absentDeny, [w.again]);

    // ---- an old service is removed in part; an account is not let in, and the service was left stopped by that
    await start('old', { lang, down: true }); await evaluate(`says = 'part'`); await click(GO);
    await see(`${lang}, old, removed in part`, 'fw', ...w.part, [w.again]);
    // its program is gone by then, and the shell says so before it answers: there may be more of it all the same
    await start('old', { lang, down: true }); await click(GO); await evaluate(`reason('absent'); answer('part')`);
    await see(`${lang}, old, removed in part, its program is gone`, 'fw', ...w.part, [w.again]);
    // it takes calls and answers none: only the page can tell, and the way out is the installation, not the old "Fix it"
    for (const [reason, back] of [['', () => until(`${lang}: it hangs no more, and the card is still there`, `!${NEW} && !!document.querySelector('button.pw')`)],
      ['outdated', () => see(`${lang}, outdated, it hangs no more`, 'st', w.outdated[0], w.outdated[1], [w.outdated[2]], note)]]) {
      const hangs = (is) => evaluate(`hangs = ${is}; dispatchEvent(new Event('mg-portal'))`); // the icon asks
      await start(reason, { lang }); await hangs(true);
      await see(`${lang}, "${reason}", it hangs`, 'fw', w.down[0], w.down[1], [w.down[2]], note);
      await hangs(false); await back();
      await hangs(true); await see(`${lang}, "${reason}", it hangs again`, 'fw', w.down[0], w.down[1], [w.down[2]], note);
      // it answers again while macOS asks: with no rights given there is nothing left to say. It falls silent once more: there is
      await click(GO); await acts(`${lang}, "${reason}", it hangs`, ['install']);
      await hangs(false); await rest(60); await evaluate(`answer('denied')`); await back();
      await hangs(true); await see(`${lang}, "${reason}", it hangs once more`, 'fw', w.down[0], w.down[1], [w.down[2]], note);
      await click(GO); await hangs(false); await rest(60); await hangs(true); await rest(60); await evaluate(`answer('denied')`);
      await see(`${lang}, "${reason}", it answered for a moment`, 'fw', w.down[0], w.downDeny, [w.again]);
      await click(GO); await acts(`${lang}, "${reason}", it hangs, again`, ['install', 'install']);
      assert.ok(!(await evaluate(`called.includes('fix_service')`)), `${lang}: it hangs, and the old "Fix it" is called`);
      await evaluate(`hangs = false; answer('done')`); await rest(40); await evaluate(`tell('mg://status', st)`);
      await until(`${lang}, "${reason}": started anew, and the card is still there`, `!${NEW} && !!document.querySelector('button.pw')`);
    }
    for (const [what, says] of [['its answer', `says = 'down'`], ['its event', `says = 'hang'`]]) {
      await start('account', { lang, down: true }); await evaluate(says); await click(GO);
      if (what === 'its event') await evaluate(`reason('down'); answer('failed')`);
      await see(`${lang}, account, the shell finds the service stopped: ${what}`, 'fw', w.down[0], w.down[1], [w.down[2]], note);
    }

    await start('', { lang });
    assert.equal(await evaluate(NEW), 0, `${lang}: the service works, and Home speaks of it`);
    await evaluate(`sessionStorage.setItem('mg.sec', 'about'); tell('mg://nav', 'Settings')`);
    await see(`${lang}, the row`, 'rm', w.row[0], w.row[1], [w.row[2]]);
    await click('.mc-rm .lsb'); await ask(`${lang}, the question`);
    assert.equal(await evaluate(`document.querySelector('.mc-rs input').checked`), false, `${lang}: erasing is ticked from the start`);
    assert.equal(await evaluate(`document.querySelector('.mc-rs label').textContent.trim()`), w.erase.join(''), `${lang}: the words of the tick`);
    // from the keyboard the focus stays on the tick
    await evaluate(`document.querySelector('.mc-rs input').focus(); document.querySelector('.mc-rs input').click()`); await rest(40);
    assert.ok(await evaluate(`document.activeElement === document.querySelector('.mc-rs input')`), `${lang}: the first tick takes the focus away`);
    await click('.mc-rs input');
    // ticked and not ticked again: nothing is erased. Closed and opened again: not ticked either
    await click('.mc-rs input'); await see(`${lang}, ticked`, 'rs', w.question[0], w.questionErase[0], [w.cancel, w.questionErase[1]]);
    await click('.mc-rs input'); await ask(`${lang}, not ticked any more`);
    await click('.mc-rs input'); await click(OK); await until(`${lang}: "Cancel" does not close`, `!document.querySelector('.mc-rs')`);
    await acts(`${lang}, cancelled`, []);
    await click('.mc-rm .lsb'); await ask(`${lang}, opened again`);
    await click(OK, 1); await see(`${lang}, removing`, 'rs', w.question[0], w.question[1], [w.ask]);
    await evaluate(`document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))`);
    await see(`${lang}, removing, Esc`, 'rs', w.question[0], w.question[1], [w.ask]);
    await evaluate(`answer('denied')`); await see(`${lang}, removal, no rights`, 'rs', ...w.removeDeny, [w.cancel, w.again]);
    await click(OK, 1); await see(`${lang}, removing again`, 'rs', w.question[0], w.question[1], [w.ask]);
    await evaluate(`answer('part')`); await see(`${lang}, removed in part`, 'rs', ...w.part, [w.cancel, w.again]);
    await click(OK, 1); await evaluate(`answer('failed')`); await see(`${lang}, not removed`, 'rs', ...w.kept, [w.cancel, w.again]);
    await evaluate(`says = 'none'`); await click(OK, 1); await see(`${lang}, removal, no answer to the command`, 'rs', ...w.kept, [w.cancel, w.again]);
    await evaluate(`says = 'done'`); await click(OK, 1); await see(`${lang}, removed`, 'rs', ...w.removed, [w.quit]);
    await acts(`${lang}, never ticked`, ['remove', 'remove', 'remove', 'remove', 'remove']);
    await click(OK); await until(`${lang}, removed: it does not quit`, `called.includes('quit_now')`);

    await start('', { lang });
    await evaluate(`sessionStorage.setItem('mg.sec', 'about'); tell('mg://nav', 'Settings')`);
    await click('.mc-rm .lsb'); await click('.mc-rs input'); await click(OK, 1);
    await see(`${lang}, erasing`, 'rs', w.question[0], w.questionErase[0], [w.ask]); // not "they stay on this Mac"
    await evaluate(`answer('data')`);
    await see(`${lang}, the data is left`, 'rs', ...w.data, [w.cancel, w.again]);
    await evaluate(`says = 'done'`); await click(OK, 1); await see(`${lang}, erased`, 'rs', ...w.removed, [w.quit]);
    await acts(`${lang}, ticked`, ['erase', 'erase']);
  }

  // ---- whatever keeps the service from answering: the server in use is not named, and the pill in Settings does not say that VPN is off.
  // That it is an old one, or that macOS is newer than the known ones, takes nothing away: it answers
  const seen = (css) => `!!document.querySelector('${css}')?.checkVisibility({ visibilityProperty: true })`, NOW = '.list .r .now', PILL = '.tb .tbs';
  const on = `st = { ...st, state: 'connected', server: 'Germany', server_id: 's1', protocol: 'hysteria2', since_unix: 1 }; tell('mg://status', st)`;
  for (const [reason, silent] of [['down', true], ['account', true], ['off', true], ['list', true], ['macos-down', true], ['outdated', false], ['macos-on', false]]) {
    await start('', {}); await evaluate(on); await until(`${reason}: connected, and no server is named`, seen(NOW));
    await evaluate(`${silent ? 'gone(true); ' : ''}reason('${reason}')`); await until(`${reason}: no word of it`, `!!document.querySelector('.mc-fw, .mc-st')`); await rest(60);
    assert.equal(await evaluate(seen(NOW)), !silent, `${reason}: the server in use`);
    await evaluate(`tell('mg://nav', 'Settings')`); await until('no Settings', `!!document.querySelector('.sx-nav')`); await rest(60);
    assert.equal(await evaluate(seen(PILL)), !silent, `${reason}: the pill`);
    await evaluate(`gone(false); reason('')`); await until(`${reason}: it answers again, and the pill is not back`, seen(PILL));
    await evaluate(`tell('mg://nav', 'Main')`); await until(`${reason}: it answers again, and no server is named`, seen(NOW));
  }

  // ---- without a service nobody knows whether there is a subscription, and none can be added: the right side says nothing of it
  const right = `[...document.querySelectorAll('.servers *')].filter((e) => !e.children.length && e.checkVisibility()).map((e) => e.innerText ?? '').join(' ')`;
  for (const reason of ['absent', 'old', 'macos', 'place', 'home']) for (const before of [false, true]) {
    if (before) { // it was there, and its list is remembered
      await start('', { lang: 'ru' }); await until('no servers', `document.querySelectorAll('.list .r').length > 1`);
      await evaluate(`gone(true); reason('${reason}')`);
    } else await start(reason, { lang: 'ru', down: true });
    await until(`${reason}: no card`, `!!document.querySelector('.mc-fw')`); await rest(150);
    assert.doesNotMatch(await evaluate(right), /подписк|Серверов|Plan|Герман/i, `${reason}${before ? ', after it worked' : ''}: the right side speaks of subscriptions or servers`);
    assert.ok(await evaluate(`!!document.querySelector('.servers.dim')`), `${reason}: the right side is not the pale one`);
  }

  // ---- the work is done, and the service is silent: 15 s, which do not have to pass here. An account that was let in and a service
  // that was updated had it at work before; what was to be installed "was not installed"
  const quick = `{ const late = window.setTimeout; window.setTimeout = (f, ms, ...x) => late(f, ms >= 15000 ? 300 : ms, ...x); }`;
  for (const [reason, kind, heard, want] of [['account', 'fw', '', 'down'], ['account', 'fw', 'down', 'down'], ['account', 'fw', 'account', 'account'], ['outdated', 'st', 'down', 'down'], ['outdated', 'st', 'outdated', 'outdated'], ['absent', 'fw', 'down', 'absent']]) {
    const what = `${reason}, done, and the shell says "${heard}"`, fail = { account: ru.accountFail, outdated: ru.outdatedFail, absent: ru.absentFail };
    await start(reason, { lang: 'ru', down: kind === 'fw' }); await evaluate(quick); await click(GO); await acts(what, [ACT[reason]]);
    await evaluate(`gone(true); ${heard && `reason('${heard}');`} answer('done')`);
    await see(`${what}: it waits`, kind, ru[reason][0], ru[reason][1], [ru.ask], reason === 'account' ? [ru.accountDrop] : []);
    if (want === 'down') await see(what, 'fw', ru.down[0], ru.down[1], [ru.down[2]], [ru.note]);
    else await see(what, kind, fail[reason], ru.retry, want === 'absent' ? [ru.again, ru.get] : [ru.again]);
  }
  // an update that fails and leaves the service stopped
  await start('outdated', { lang: 'ru' }); await click(GO); await evaluate(`gone(true); reason('down'); answer('failed')`);
  await see('outdated, failed, and the service is stopped', 'fw', ru.down[0], ru.down[1], [ru.down[2]], [ru.note]);
}, `(${service})();`, '../../dist-mac');
console.log('the service of a Mac: every state has its words and its buttons');
