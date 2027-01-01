// What this checks: once it is known that the service is not there or does not answer, also when it is Home that has found it, the icon by the clock (in the menu bar of a Mac)
// is the one of a failure, not the one of "off"; while Mistgate has only started and nothing has answered yet, it draws none. And the middle
// square of the scheme on Home says "Server" as long as no server is known by name. Whether VPN is on, and where, is not known then: the
// label "now" in the list and the pill of the other screens are not seen and keep their place, until it answers. Nor does "Active now" of Routes say then that VPN is off, and Diagnostics
// says, where the speed would be, what Home says of the service, with a button that leads there; its buttons that begin a check are pale and begin nothing. The scheme of Routes, "Everything", is pale and says what is set, and the strip in the title bar is not seen. For Windows and for a Mac, in five languages.
// In a browser, on the built pages (dist, and dist-mac built with MISTGATE_MAC=1): node tools/check-service-down.mjs
import assert from 'node:assert/strict';
import { SERVICE_WORDS } from '../mac/service-words.ts';
import { inBrowser } from './browser.mjs';

const SERVER = { en: 'Server', ru: 'Сервер', zh: '服务器', fa: 'سرور', tr: 'Sunucu' };
// ---- the shell and the service. "mode" of sessionStorage: how the service answers at the start
const service = () => {
  if (location.protocol !== 'http:') return;
  const now = Math.floor(Date.now() / 1000), handlers = [], heard = {};
  const servers = [{ id: 's1', name: 'Germany', protocol: 'hysteria2', country: 'DE' }];
  const subs = [{ id: 'u1', kind: 'url', managed: true, name: 'Plan', host: 'panel.example.com', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers }];
  Object.assign(window, { icons: [], fixed: null, mode: sessionStorage.getItem('mode') ?? 'up', st: { state: 'off', server: '', server_id: '', protocol: '', error: '', step: '', since_unix: 0 } });
  window.tell = (event, payload) => (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload }));
  window.now = (more) => { window.st = { ...window.st, ...more }; window.tell('mg://status', window.st); };
  window.turn = (mode) => { window.mode = mode; window.tell('mg://service', { up: mode !== 'service_down' }); };
  // it comes 2 s after Mistgate has started, by the page's own clock, and does not answer yet
  if (window.mode === 'late') { window.mode = 'service_down'; setTimeout(() => window.turn('slow'), 2000); }
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return a.handler; }
      if (cmd === 'tray_state') window.icons.push({ at: performance.now(), rgba: a.rgba.join(), tip: a.tooltip });
      if (cmd === 'mac_service') return { reason: sessionStorage.getItem('reason') ?? '' };
      if (cmd === 'fix_service' && window.fixing) return new Promise((yes) => { window.fixed = yes; });
      if (cmd !== 'rpc') return cmd === 'plugin:window|is_visible' ? true : null;
      if (a.method === 'diag.run') window.runs = (window.runs ?? 0) + 1;
      const late = window.keep === a.method; // its answer comes when it is let go, whatever the service does by then
      if (late) await new Promise((yes) => { window.keep = ''; window.give = yes; });
      else if (window.mode === 'slow') await new Promise(() => {}); // no answer yet
      if (window.hold === a.method && !late) await new Promise((_, no) => { window.hold = ''; window.lose = () => no({ code: 'timeout' }); }); // no answer until it is given up
      if (window.then === a.method) { window.then = ''; window.hold = a.method; } // this one has its answer, the next to ask has none
      if (window.mode !== 'up' && !late) throw { code: window.mode };
      if (a.method === 'settings.get') await window.held; // what is set is told later than the state
      const answer = { status: window.st, 'subs.list': { subs }, 'settings.get': { kill_switch: window.ks ?? 'off', protocol: 'auto' }, 'servers.ping': { rtt: {} }, 'flows.now': window.flows, 'routes.get': window.rt, 'bypass.get': window.bp, 'speed.get': { state: 'idle', limit_mb: 260 }, 'diag.get': window.dg, 'diag.run': window.dg, 'history.get': window.moves }[a.method];
      if (!answer) throw { code: 'unknown_method' };
      if (a.method === 'status') window.told = (window.told ?? 0) + 1;
      return structuredClone(answer);
    },
  };
};

const rest = (ms) => new Promise((r) => setTimeout(r, ms));
// what appears has come to its place: until then nothing is measured
const calmed = `document.getAnimations().every((x) => x.playState !== 'running' || x.effect.getComputedTiming().endTime === Infinity)`;
async function check(system, pages) {
  await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate }) => {
    const start = async (mode, lang = 'en') => {
      await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('lang', '${lang}'); sessionStorage.setItem('mode', '${mode}')`);
      await open('');
    };
    const until = async (what, expression) => { for (let i = 0; i < 200; i++) { const x = await evaluate(expression); if (x) return x; await rest(50); } assert.fail(`${system}: ${what}`); };
    const icon = 'window.icons.at(-1)?.rgba', becomes = (what, rgba) => until(what, `${icon} === ${JSON.stringify(rgba)}`);

    await open('');

    // the icons as the states themselves draw them
    await start('up');
    const off = await until('the icon of "off"', icon);
    await evaluate(`now({ state: 'error', error: 'no_server_answers' })`);
    const failed = await until('the icon of a failure', `${icon} !== ${JSON.stringify(off)} && ${icon}`);

    // it was there, and is gone; it is back; it is there and does not answer
    await evaluate(`now({ state: 'off', error: '' })`);
    await becomes('off again', off);
    await evaluate(`turn('service_down')`);
    await becomes('the service is gone, and the icon is not the one of a failure', failed);
    await evaluate(`turn('up')`);
    await becomes('the service is back, and the icon is still the one of a failure', off);
    await evaluate(`turn('timeout')`);
    await becomes('the service does not answer, and the icon is not the one of a failure', failed);
    await evaluate(`mode = 'up'`); // the connection was there all the time: no event says that it answers
    await becomes('the service answers again, and the icon is still the one of a failure', off);

    // it hangs, and its connection stays: no event. Home finds that at a press, the icon says the same; both see that it answers again
    const card = `!!document.querySelector('.fw-map .g-wrench')`;
    await until('Home is as it was', `!${card} && document.querySelectorAll('.list .r').length > 1`);
    await evaluate(`mode = 'timeout'; document.querySelector('button.pw').click()`);
    await until('Home does not say that the service is silent', card);
    await becomes('Home says that the service does not answer, and the icon does not', failed);
    await evaluate(`mode = 'up'`);
    await becomes('it answers again, and the icon does not know', off);
    await until('it answers again, and Home still says that it does not', `!${card}`);

    // a press gets no answer, the service answers the icon meanwhile, and only then the press is given up: that is no news any more,
    // whether Home is still open or not
    for (const left of [false, true]) {
      await until('Home can be pressed', `!!document.querySelector('button.pw') && document.querySelectorAll('.list .r').length > 1`);
      await evaluate(`lose = null; hold = 'connect'; document.querySelector('button.pw').click()`);
      await until('the press is not sent', '!!lose');
      if (left) { await evaluate(`dispatchEvent(new CustomEvent('mg-nav', { detail: 'Settings' }))`); await until('Home is not left', `!document.querySelector('button.pw')`); }
      await evaluate(`told = 0; dispatchEvent(new Event('mg-portal'))`); await until('the icon has no answer', 'told > 0');
      await evaluate('icons.length = 0; lose()'); await rest(500);
      assert.equal(await evaluate(`icons.some((i) => i.rgba === ${JSON.stringify(failed)}) || ${card}`), false, `${system}: a press given up late says that the service does not answer, though it does${left ? ', Home is left' : ''}`);
    }

    // Mistgate has started before its service: no icon is drawn, and none of a failure when the service then comes and is slow to answer
    await start('late');
    await until('the time goes', 'performance.now() > 7500');
    assert.equal(await evaluate('icons.length'), 0, `${system}: an icon is drawn while nothing has answered yet, or though the service came in time`);
    await evaluate(`turn('up')`);
    await becomes('the service has answered, and the icon is not its state', off);

    // it does not come: a failure, though nobody has asked again
    await start('service_down');
    await becomes('the service has never come, and the icon is not the one of a failure', failed);
    assert.ok(await evaluate('icons.length === 1 && icons[0].at > 4000'), `${system}: the failure is shown at once, or not alone`);

    // ---- the label "now" on Home and the pill in the title bar of the other screens
    // null: it is not drawn at all. Seen or not, where the label is, and where everything beside the pill is
    const label = `(() => { const e = document.querySelector('.list .r .now'), r = e?.getBoundingClientRect(); return e ? { seen: e.checkVisibility({ visibilityProperty: true }), at: [r.x, r.y, r.width, r.height].join() } : null; })()`;
    const pill = `(() => { const e = document.querySelector('.tb .tbs'); return e ? { seen: [e, ...e.querySelectorAll('a, button')].some((x) => x.checkVisibility({ visibilityProperty: true })), says: e.innerText.trim(), at: [...document.querySelectorAll('.tb > *')].map((x) => { const r = x.getBoundingClientRect(); return [x.className.split(' ')[0], r.x, r.y, r.width, r.height].join(); }).join(' ') } : null; })()`;
    const on = { state: 'connected', server: 'Germany', server_id: 's1', protocol: 'hysteria2', since_unix: 1 };
    const go = async (screen) => { await evaluate(`dispatchEvent(new CustomEvent('mg-nav', { detail: '${screen}' }))`); await until(`${screen} does not open`, `!!document.querySelector('${{ Main: '.servers', Settings: '.sx-nav', Routes: '.lcard', Diag: '.ck' }[screen]}')`); };
    const sees = async (what, thing, seen) => { await until(what, `${thing}?.seen === ${seen} && ${calmed}`); return evaluate(thing); };

    await start('up');
    await evaluate(`now(${JSON.stringify(on)})`);
    const now = await sees('connected, and the server has no label', label, true);
    for (const how of ['service_down', 'timeout']) {
      await evaluate(`turn('${how}')`);
      assert.equal((await sees(`${how}: the server in use is still named`, label, false)).at, now.at, `${system}, ${how}: the label has left its place`);
      if (how === 'service_down') { // the person presses "Fix it": the same while the service is being started, and when it does not come
        await evaluate(`fixing = true; document.querySelector('.fw .cta').click()`);
        await until('the start of the service is not awaited', `!!fixed`); await rest(100);
        assert.equal((await evaluate(label)).seen, false, `${system}: the label while the service is being started`);
        await evaluate(`fixed('failed')`); await rest(100);
        assert.equal((await evaluate(label)).seen, false, `${system}: the label when the service has not started`);
      }
      await evaluate(`turn('up')`);
      assert.equal((await sees(`${how}: it answers again, and the label is not back`, label, true)).at, now.at);
    }

    // the form for a new subscription takes the place of the card, and the list stays
    await evaluate(`turn('service_down')`); await sees('service_down: the server in use is named before the form', label, false);
    await evaluate(`document.querySelector('.subsel').click()`); await until('no list of subscriptions', `!!document.querySelector('button.so.add')`);
    await evaluate(`document.querySelector('button.so.add').click()`); await until('no form for a subscription', `!!document.querySelector('.onb-in input')`); await rest(100);
    assert.equal((await evaluate(label)).seen, false, `${system}: the label beside the form for a subscription`);
    await evaluate(`turn('up')`); await sees('beside the form: it answers again, and the label is not back', label, true);
    // it went away while another screen was open, and the question of the screen opened then has no answer yet
    await start('up'); await evaluate(`now(${JSON.stringify(on)})`); await sees('connected, and the server has no label', label, true);
    await go('Settings'); await evaluate(`turn('service_down')`); await sees('Settings: it is gone, and the pill is seen', pill, false);
    await evaluate(`mode = 'slow'`); await go('Main'); await until('Home has no list', `!!${label}`);
    assert.equal((await evaluate(label)).seen, false, `${system}: Home is opened while the service is gone, and names the server in use`);
    await go('Routes'); assert.equal((await evaluate(pill)).seen, false, `${system}: Routes is opened while the service is gone, and has the pill`);
    // the screen's own question is under way when the icon finds that the service hangs; then its answer comes. The service has
    // answered just now, so the pill is back, and the icon asks again at once: if it hangs all the same, the pill goes again
    for (const still of [false, true]) {
      await start('up'); await evaluate(`now(${JSON.stringify(on)})`); await sees('connected, and the server has no label', label, true);
      await evaluate(`keep = 'status'`); await go('Settings'); await until('Settings asks nothing', `keep === ''`);
      await evaluate(`mode = 'timeout'; dispatchEvent(new Event('mg-portal'))`); await sees('a question is under way: it hangs, and the pill is seen', pill, false);
      await evaluate(`lose = null; ${still ? `hold = 'status'` : `mode = 'up'`}; give()`); await sees('a late answer, and the pill is not back', pill, true);
      if (still) {
        await rest(300); assert.ok(await evaluate('!!lose'), `${system}: a late answer, and the icon does not ask again at once`); // it asks by itself only 5 s after a hang
        await evaluate('lose()');
        await sees('it hangs all the same after a late answer, and the pill is seen', pill, false);
      }
      await go('Main'); await until('Home has no list', `!!${label}`); await rest(60);
      assert.equal((await evaluate(label)).seen, !still, `${system}: a late answer, and Home`);
    }
    // it refuses the question with a code of its own: that is an answer too, for the whole window
    await start('up'); await evaluate(`now(${JSON.stringify(on)})`); await sees('connected, and the server has no label', label, true);
    await go('Settings'); await evaluate(`mode = 'timeout'; dispatchEvent(new Event('mg-portal'))`); await sees('Settings: it hangs, and the pill is seen', pill, false);
    await evaluate(`mode = 'internal'; dispatchEvent(new Event('mg-portal'))`); await sees('it answers with an error, and the pill is not back', pill, true);
    await go('Main'); await sees('it answers with an error, and the label is not back', label, true);
    // Home is opened when it is known already that the service hangs, and its own question has no answer yet
    await start('up'); await evaluate(`now(${JSON.stringify(on)})`); await sees('connected, and the server has no label', label, true);
    await go('Settings'); await evaluate(`mode = 'timeout'; dispatchEvent(new Event('mg-portal'))`); await sees('Settings: it hangs, and the pill is seen', pill, false);
    await evaluate(`mode = 'slow'`); await go('Main'); await until('Home has no list', `!!${label}`);
    assert.equal((await evaluate(label)).seen, false, `${system}: Home is opened while the service hangs, and names the server in use`);
    await start('up');

    for (const screen of ['Settings', 'Routes', 'Diag']) {
      for (const st of [on, { state: 'off', server: '', server_id: '', protocol: '' }]) {
        const what = `${screen}, ${st.state}`;
        await evaluate(`now(${JSON.stringify(st)})`); await go(screen);
        const before = await until(`${what}: the pill does not say it`, `(${pill})?.says.includes('Germany') === ${st === on} && ${pill}`);
        for (const how of ['service_down', 'timeout']) {
          await evaluate(`turn('${how}')`);
          assert.equal((await sees(`${what}, ${how}: the pill is seen`, pill, false)).at, before.at, `${system}, ${what}, ${how}: something in the title bar has moved`);
          await evaluate(`turn('up')`);
          assert.deepEqual(await sees(`${what}, ${how}: it answers again, and the pill is not back`, pill, true), before);
        }
        // it hangs and its connection stays: no event, the icon finds that, and that it answers again
        await evaluate(`mode = 'timeout'; dispatchEvent(new Event('mg-portal'))`);
        await sees(`${what}: the service hangs, and the pill is seen`, pill, false);
        await evaluate(`mode = 'up'`);
        assert.deepEqual(await sees(`${what}: it hangs no more, and the pill is not back`, pill, true), before);
        // the screen is opened while the service is not there
        await go('Main'); await evaluate(`turn('service_down')`); await go(screen);
        await sees(`${what}: opened without the service, the pill is seen`, pill, false);
        await evaluate(`turn('up')`);
        await sees(`${what}: opened without the service, which then came`, pill, true);
      }
    }

    for (const [lang, word] of Object.entries(SERVER)) {
      const square = `document.querySelector('.fw-n.sv small')?.textContent.trim()`;
      await start('service_down', lang);
      assert.equal(await until(`${lang}: the scheme`, square), word, `${system}, ${lang}: no server is known`);
      await start('up', lang);
      await until(`${lang}: the list`, `document.querySelectorAll('.list .r').length > 1`);
      await evaluate(`turn('service_down')`);
      const name = await until(`${lang}: the scheme`, square);
      assert.notEqual(name, word, `${system}, ${lang}: the server is known, and is not named`);
    }
  }, `(${service})();`, pages);
  console.log(`the service is down, ${system}: ok`);
}

const bp = { active: true, set: { seq: 1, date_unix: 1 }, network: { kind: 'wifi', known: true, changed_unix: 0 }, allowlist: false, check: { running: false, first: false, done: 1, total: 1, last_unix: 1 }, sites: [],
  services: [{ id: 'youtube', on: true, parts: [{ id: 'yt', outcome: 'works', strategy: 1 }] }], catalog: { categories: ['popular'], services: [{ id: 'youtube', name: 'YouTube', icon: 'media-video', categories: ['popular'], ways: true }] } };

// ---- the page of the bypass, in a browser of its own: it takes as long as all the other screens
// the page of the bypass: the same words, its button and the large one lead to Home, and nothing below the title moves. In the state
// "on" as well: then it did start. What is under the picture of it all: the words of the state, and the two buttons
async function bypassPage({ start, until, go, evaluate, ways, box, card, home, no }) {
  const page = `(() => { const q = (x) => document.querySelector('.stage ' + x), c = q('.blk-b .cta'), w = q('.blk-b .cta-sub'), o = q('.pw');
    return o && { t: q('p.ttl')?.textContent ?? q('.top')?.innerText.replace(/\\d+:\\d+(:\\d+)?/g, '').trim(), s: q('p.sub-t')?.textContent, b: c?.textContent ?? null, admin: !!w?.checkVisibility({ visibilityProperty: true }), o: [o.getAttribute('aria-label'), o.getAttribute('aria-pressed')].join(), at: ${box("q('.orb')")} }; })()`;
  const active = { ...no, state: 'connected', route: 'bypass' }, seen = `(() => { window.views = []; new MutationObserver(() => { const t = ${page}?.t; if (t && views.at(-1) !== t) views.push(t); }).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true }); })()`;
  const show = async (lang, st) => { await start('up', lang); await evaluate(`bp = ${JSON.stringify(bp)}`); await go('Bypass', '.stage .pw'); await evaluate(`now(${JSON.stringify(st)})`); await rest(400); await until('the page does not come to rest', calmed); return evaluate(page); };
  for (const lang of Object.keys(SERVER)) {
    await start('service_down', lang); await go('Diag', '.ex-sp'); await until(`${lang}: Diagnostics does not say it`, `document.querySelectorAll('.ex-b button').length === 1`); const said = await evaluate(card);
    for (const st of lang === 'en' ? [no, active] : [active]) for (const [how, [fall, back]] of Object.entries(ways).slice(0, lang === 'en' ? 2 : 1)) {
      const what = `the page of the bypass, ${lang}, ${st.state}, ${how}`, was = await show(lang, st);
      assert.equal(was.b, null, `${what}: a button to Home though the service answers`);
      for (const button of lang === 'en' ? ['.blk-b .cta', '.pw'] : ['.blk-b .cta']) {
        await evaluate(fall); await until(`${what}: it does not say that the service is silent`, `${page}?.b`); await rest(300); await until(what, calmed);
        const is = await evaluate(page); assert.deepEqual(is, { t: said.t, s: said.s, b: said.b[0], admin: false, o: `${said.b[0]},false`, at: was.at }, what);
        await evaluate(`document.querySelector('.stage ${button}').click()`);
        assert.deepEqual(await until(`${what}, ${button}: it does not lead to what Home says of the service`, `!!document.querySelector('.fw .cta') && ${home}`), { t: said.t, s: said.s }, `${what}, ${button}`);
        await go('Bypass', '.stage .pw'); assert.equal((await evaluate(page)).t, said.t, `${what}: opened without the service`);
        await evaluate(back); await until(`${what}: it answers again, and the page is not as it was`, `${page}?.b === null`); await rest(300); await until(what, calmed); assert.deepEqual(await evaluate(page), was, what);
      }
    }
  }
  // it was on, and is off when the service answers again: "on" is not shown even for a moment
  for (const [how, [fall, back]] of Object.entries(ways)) {
    const off = await show('en', no), on = await show('en', active); assert.notEqual(off.t, on.t);
    await evaluate(fall); await until(`${how}: the page`, `${page}?.b`); await evaluate(`st = { ...st, state: 'off', route: '' }; ${seen}`); await evaluate(back);
    await until(`${how}: it is off, and the page does not say it`, `${page}?.t === ${JSON.stringify(off.t)}`);
    assert.deepEqual((await evaluate('views')).slice(-1), [off.t]); assert.ok(!(await evaluate('views')).includes(on.t), `${how}: a state that is over was shown for a moment`);
  }
  // the silence is known already when the page is opened for the first time, and its own questions have no answer yet
  await start('up'); await evaluate(ways.hangs[0]); await until('the silence is not known', 'icons.length > 1'); await evaluate(`mode = 'slow'`); await go('Bypass', '.stage .pw'); await rest(300);
  assert.ok((await evaluate(page)).b, 'opened while the service hangs, the page does not say it');
  // (a real hang: no question has an answer for 10 s)
  await evaluate(`document.querySelector('.blk-b .cta').click()`); await rest(300); assert.ok(await evaluate(`!!document.querySelector('.fw .cta') && !!${home}`), 'Home does not say at once that the service is silent');
  await go('Bypass', '.stage .pw'); await evaluate(`lose = null; then = 'status'; mode = 'up'; dispatchEvent(new Event('mg-portal'))`); await until('the page does not ask for the state', '!!lose'); await rest(300);
  assert.ok((await evaluate(page)).b, 'the page was opened during the silence, and shows a state that nobody has told');
  // the icon has its answer first, and the page's own question of the state none: the state of before is not shown, and it asks again
  { const off = await show('en', no), on = await show('en', active); await evaluate(ways.hangs[0]); await until('the page, it hangs', `${page}?.b`);
    await evaluate(`st = { ...st, state: 'off', route: '' }; lose = null; then = 'status'; ${seen}; ${ways.hangs[1]}`); await until('the page does not ask for the state', '!!lose'); await rest(300);
    assert.ok((await evaluate(page)).b, 'the state is not known yet, and the page shows one');
    await evaluate(`told = 0; dispatchEvent(new Event('mg-portal'))`); await until('the icon does not ask', 'told > 0'); await evaluate('lose()'); // the service has answered since
    await until('the page does not ask again', `${page}?.t === ${JSON.stringify(off.t)}`); assert.ok(!(await evaluate('views')).includes(on.t), 'a state that is over was shown'); }
  // the VPN did not connect, and the service answers: that is not for this page (the bypass's own failure: check-bypass-failed.mjs)
  { const off = await show('en', no), failed = await show('en', { ...no, state: 'error', error: 'no_server_answers' }); assert.deepEqual(failed, off, 'the VPN did not connect, and the page of the bypass tells of it'); }
}

// ---- Routes with all traffic through VPN: its scheme says what is set, and nothing of whether it is so now, until the service answers. Nothing moves
const ALL = { en: 'All traffic through VPN', ru: 'Весь трафик через VPN', zh: '所有流量走 VPN', fa: 'همه ترافیک از VPN', tr: 'Tüm trafik VPN üzerinden' };
async function scheme({ send, open, start, until, go, evaluate, ways, box, card, no, on, system }) {
  const none = { collections: [], sites: [], apps: [] }, rt = { mode: 'all', region: 'none', effective: 'none', available: false, entries: 0, updated_unix: 0, rules: { direct: none, vpn: none, block: none, bypass: none } };
  const rect = `(e) => ${box('e')}`, sees = `(e) => !!e?.checkVisibility({ visibilityProperty: true })`;
  // the scheme has nothing that moves where the system asks for less motion, as the machines of GitHub do
  await send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-motion', value: 'no-preference' }] });
  // what is read, and where it all is. Hidden words take no place beside anything else: they are under their pictures
  const page = `(() => { const all = (x) => [...document.querySelectorAll(x)], text = (x) => all(x).filter(${sees}).map((e) => e.textContent.trim()).join(' | '), s = document.querySelector('.sch'), by = s?.getAttribute('aria-labelledby');
    return s && { title: text('.rh-t b'), label: text('.rh-n'), names: all('.sch .nl').map((e) => e.firstChild.textContent.trim()).slice(1).join(), notes: all('.sch .nl small').slice(1).concat(all('.st3:has(.g-lock) .tx > span')).filter(${sees}).length,
      moves: text('.bypl') || all('.sch .pk, .sch .pkd, .sch .byp').some((e) => getComputedStyle(e).display !== 'none'), pale: s.matches('.idle'), read: by ? by.split(' ').map((id) => document.getElementById(id).textContent.trim()).join() : s.getAttribute('aria-label'),
      at: ['.sch', '.sch .nd', '.stats3', '.st3', '.allnote', '.tb > *'].map((x) => all(x).map(${rect}).join(' ')).join(' ') }; })()`;
  const calm = async (what) => { await rest(100); await until(`${what}: no rest`, calmed); return evaluate(page); };
  for (const lang of Object.keys(ALL)) {
    await start('service_down', lang); await go('Diag', '.ex-sp'); await until(`${lang}: Diagnostics does not say it`, `document.querySelectorAll('.ex-b button').length === 1`); const { t } = await evaluate(card);
    for (const [how, [fall, back]] of Object.entries(ways).slice(0, lang === 'en' ? 2 : 1)) {
      const places = [];
      for (const st of [on, no]) {
        const what = `${system}, all through VPN, ${lang}, ${st.state}, ${how}`, silent = { title: ALL[lang], label: t, names: `Mistgate,${SERVER[lang]}`, notes: 0, moves: false, pale: true, read: `${ALL[lang]},${t}` };
        await start('up', lang); await evaluate(`rt = ${JSON.stringify(rt)}; now(${JSON.stringify(st)})`); await go('Routes', '.sch'); await until(`${what}: the state`, `document.querySelector('.sch').matches('.idle') === ${st === no}`);
        const was = await calm(what), { at, ...words } = was;
        assert.ok(words.notes === 3 && words.moves && words.title !== silent.title && words.label !== t && words.read !== silent.read, `${what}: the service answers, ${JSON.stringify(words)}`);
        if (st === no) assert.ok(words.read === words.title, `${what}: VPN is off, and the scheme is described as if it were on`);
        places.push(at.split(' ').slice(0, 3).join());
        await evaluate(fall); await until(`${what}: it does not say that the service is silent`, `${page}?.label === ${JSON.stringify(t)}`);
        const is = await calm(what); assert.deepEqual(is, { ...silent, at }, what);
        assert.ok(await evaluate(`(() => { const e = document.querySelector('.rh-t b'); return e.scrollWidth <= e.clientWidth; })()`), `${what}: the title is cut`);
        await evaluate(back); await until(`${what}: it answers again, and the scheme is not back`, `${page}?.label !== ${JSON.stringify(t)}`); assert.deepEqual(await calm(what), was, what);
        // opened without the service
        if (how === 'gone') { await go('Main', '.servers'); await evaluate(fall); await go('Routes', '.sch'); const { at: _, ...opened } = await calm(what); assert.deepEqual(opened, silent, `${what}: opened without the service`); await evaluate(back); await until(`${what}: it came, and the scheme is not its state`, `${page}?.label !== ${JSON.stringify(t)}`); assert.deepEqual(await calm(what), was, what); }
      }
      assert.equal(places[0], places[1], `${system}, ${lang}: the scheme stands in another place when VPN is on`);
    }
  }
  // the kill switch was switched off while the service was silent: that it is on is not said again, not even until the service tells. A Mac has none
  const lock = `[...document.querySelectorAll('.st3')].find((e) => e.querySelector('.g-lock'))?.querySelector('.tx > span').textContent.trim()`;
  if (system !== 'Mac') for (const [how, [fall, back]] of Object.entries(ways)) {
    const what = `the kill switch, ${how}`;
    await start('up'); await evaluate(`ks = 'while'; rt = ${JSON.stringify(rt)}; now(${JSON.stringify(on)})`); await go('Routes', '.sch'); await until(`${what}: nothing is said of it`, lock); await calm(what); const was = await evaluate(lock);
    await evaluate(fall); await until(`${what}: it does not say that the service is silent`, `document.querySelector('.sch').matches('.idle')`);
    await evaluate(`(() => { ks = 'off'; window.held = new Promise((yes) => { window.let = yes; }); })()`); await evaluate(back);
    await until(`${what}: it answers again, and the scheme is not back`, `!document.querySelector('.sch').matches('.idle')`); await calm(what); assert.equal(await evaluate(lock), '', `${what}: what is over is said of it`);
    await evaluate(`(() => { window.let(); })()`); const is = await until(`${what}: nothing is said of it again`, lock); assert.notEqual(is, was, what);
  }
  // the strip in the title bar, beside "Personal info hidden", which stands after it
  const strip = `(() => { const e = document.querySelector('.tb .nb'); return e && { seen: [e, ...e.querySelectorAll('a, button')].some(${sees}), at: [...document.querySelectorAll('.tb > *')].map(${rect}).join(' ') }; })()`;
  for (const screen of ['Routes', 'Diag', 'Settings']) for (const [how, [fall, back]] of Object.entries(ways)) for (const [name, st] of Object.entries({
    'a pause': { ...no, state: 'paused', pause: { state: 'on', until_unix: Math.floor(Date.now() / 1000) + 900, open: true } }, 'an open network': { ...no, state: 'error', error: 'refused', cannot_close: true } })) {
    const what = `${system}, ${screen}, ${name}, ${how}`;
    await start('up'); await evaluate(`sessionStorage.setItem('mg.hide', '1')`); await open(''); await evaluate(`rt = ${JSON.stringify(rt)}; now(${JSON.stringify(st)})`); await go(screen, '.tb .tbs');
    await until(`${what}: no strip`, `${strip}?.seen`); await calm(what); const was = await evaluate(strip);
    await evaluate(fall); await until(`${what}: the strip is seen though the service is silent`, `${strip}?.seen !== true`); await calm(what);
    assert.deepEqual(await evaluate(strip), { seen: false, at: was.at }, `${what}: something in the title bar has moved`);
    await evaluate(back); await until(`${what}: it answers again, and the strip is not back`, `${strip}?.seen`); await calm(what); assert.deepEqual(await evaluate(strip), was, what);
    // it is over by the time the service answers
    await evaluate(fall); await until(`${what}: the strip is seen though the service is silent`, `${strip}?.seen !== true`); await evaluate(`window.st = ${JSON.stringify({ ...no, error: '', pause: undefined })}`); await evaluate(back);
    await until(`${what}: it answers again, and the pill is not back`, `(${sees})(document.querySelector('.tb .tbs'))`); await calm(what); assert.ok(!(await evaluate(strip))?.seen, `${what}: the strip is back though it is over`);
  }
}

// ---- Diagnostics, "Active now" on Routes, and the pill of the bypass
async function screens(system, pages, alone) {
  const mac = system === 'Mac';
  await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate, send }) => {
    const start = async (mode, lang = 'en', reason = '') => {
      await evaluate(`localStorage.clear(); sessionStorage.clear(); localStorage.setItem('lang', '${lang}'); sessionStorage.setItem('mode', '${mode}'); sessionStorage.setItem('reason', '${reason}')`);
      await open('');
    };
    const until = async (what, expression) => { for (let i = 0; i < 200; i++) { const x = await evaluate(expression); if (x) return x; await rest(50); } assert.fail(`${system}: ${what}`); };
    const go = async (screen, there) => { await evaluate(`dispatchEvent(new CustomEvent('mg-nav', { detail: '${screen}' }))`); await until(`${screen} does not open`, `!!document.querySelector('${there}')`); };
    // what the service does, and how the window gets to know it: the connection is gone; it hangs, and only the icon's question finds that
    const ways = { gone: [`turn('service_down')`, `turn('up')`], hangs: [`mode = 'timeout'; dispatchEvent(new Event('mg-portal'))`, `mode = 'up'`] };
    const box = (e) => `(() => { const r = ${e}?.getBoundingClientRect(); return r && [r.x, r.y, r.width, r.height].join(); })()`;
    const at = (...of) => `[${of.map((x) => box(`document.querySelector('${x}')`)).join()}].join(' ')`;
    const on = { state: 'connected', server: 'Germany', server_id: 's1', protocol: 'hysteria2', since_unix: 1 }, no = { state: 'off', server: '', server_id: '', protocol: '' };

    await open('');
    const card = `(() => { const e = document.querySelector('.ex-sp'); return e && { t: e.querySelector('.ex-h b').textContent, s: e.querySelector('.ex-h span').textContent, b: [...e.querySelectorAll('.ex-b button')].map((x) => x.textContent), u: e.querySelector('.ex-g p').textContent }; })()`;
    const around = at('.ex-sp', '.ex-g', '.ck', '.tabs'), home = `(() => { const e = document.querySelector('.fw-tx'); return e && { t: e.querySelector('h2').textContent, s: e.querySelector('p').textContent }; })()`;
    if (alone) return alone({ send, start, until, go, evaluate, ways, box, card, home, no, on, system, open });
    const press = async (what) => { await evaluate(`document.querySelector('.ex-b button').click()`); return until(`${what}: the button does not lead to what Home says of the service`, home); };
    for (const lang of Object.keys(SERVER)) {
      await start('up', lang);
      for (const st of lang === 'en' ? [on, no] : [on]) for (const [how, [fall, back]] of Object.entries(ways)) {
        const what = `${lang}, ${st.state}, ${how}`;
        await evaluate(`now(${JSON.stringify(st)})`); await go('Diag', '.ex-sp');
        const was = await until(`${what}: the speed card`, `document.querySelector('.ex-sp.s-${st === on ? 'idle' : 'off'}') && ${card}`), place = await evaluate(around);
        await evaluate(fall);
        const said = await until(`${what}: Diagnostics says nothing of the service`, `${card}.t !== ${JSON.stringify(was.t)} && ${card}`);
        assert.equal(said.b.length, 1, `${system}, ${what}: the buttons`);
        assert.ok(!said.u.includes('Germany') && (st === no || was.u.includes('Germany')), `${system}, ${what}: the server in use is still named`);
        assert.equal(await evaluate(around), place, `${system}, ${what}: something on Diagnostics has moved`);
        await evaluate(back);
        await until(`${what}: it answers again, and Diagnostics is not as it was`, `JSON.stringify(${card}) === ${JSON.stringify(JSON.stringify(was))}`);
        if (how === 'hangs') { await go('Main', '.servers'); continue; }
        await evaluate(fall); await until(`${what}: the second time`, `${card}.t === ${JSON.stringify(said.t)}`);
        const there = await press(what);
        // Home of Windows says it in the same words; a Mac's has its own card
        if (!mac) assert.deepEqual({ t: said.t, s: said.s }, there, `${what}: Home says it in other words`);
        await go('Diag', '.ex-sp'); assert.deepEqual(await evaluate(card), said, `${system}, ${what}: opened without the service`);
        await go('Main', '.servers'); await evaluate(back); await until(`${what}: Home is not back`, `!${home}`);
      }
      if (mac) for (const [reason, [h, p]] of ['absent', 'account', 'down', 'off'].map((x) => [x, SERVICE_WORDS[lang][x]])) {
        await start('service_down', lang, reason); await go('Diag', '.ex-sp');
        await until(`${lang}, ${reason}: Diagnostics says nothing of the service`, `document.querySelectorAll('.ex-b button').length === 1 && !!${card}.s`);
        assert.deepEqual(await press(`${lang}, ${reason}`), { t: h, s: p }, `Mac, ${lang}: the card of "${reason}"`);
      }
    }

    // the buttons that begin a check: with no result, with one, with a failure whose one button it is, and in the history of the server
    const path = (name, protocol) => ({ id: name, name, protocol, sub: 'u1' }), move = (n, from, to) => ({ n, unix: Math.floor(Date.now() / 1000) - 3600 + n, reason: 'no_server_answers', by: 'service', auto: true, from, to });
    const one = path('Germany', 'hysteria2'), two = path('France', 'vless');
    const result = { at_unix: Math.floor(Date.now() / 1000) - 120, sub: 'u1', network: { kind: 'wifi' }, servers: [{ id: 's1', name: 'Germany', protocol: 'hysteria2', verdict: 'ok', reason: '', rtt_ms: 30 }], route: { verdict: 'ok', hop: 0, total: 9 }, udp: { verdict: 'ok' }, nat: { verdict: 'open' }, dns: { verdict: 'ok', checked: 11, replaced: 0 }, foreign: { verdict: 'ok', total: 10, open: 10 } };
    const idle = { state: 'idle', step: 0, pct: 0, error: '', result: null }, kept = { kept: 'disk', since_unix: 1, moves: [move(5, one, two), move(4, two, one), move(3, one, two), move(2, two, one), move(1, one, two)] };
    const begin = { 'no result': ['.ck .cta', idle], 'a result': ['.ck .ck-go, .ck .wd-f button[aria-disabled]', { ...idle, state: 'done', result }], 'a failure': ['.ck .cta', { ...idle, state: 'failed', error: 'offline' }], 'the history': ['.mv-gh .lsb', idle] };
    // (the card of a result is another one then, and has its button in another place)
    await send('Emulation.setFocusEmulationEnabled', { enabled: true }); // a window that is not in use keeps its motion still (main.tsx)
    for (const [name, [button, dg]] of Object.entries(begin)) for (const [how, [fall, back]] of Object.entries(ways)) {
      const what = `a check, ${name}, ${how}`, b = `document.querySelector('${button}')`;
      const look = `(() => { const e = ${b}, c = e && getComputedStyle(e); return e && { off: e.getAttribute('aria-disabled'), pale: c.opacity === '0.35', dead: c.pointerEvents === 'none', at: ${box('e')} }; })()`;
      await start('up'); await evaluate(`dg = ${JSON.stringify(dg)}; moves = ${JSON.stringify(kept)}; now(${JSON.stringify(name === 'a failure' ? { ...no, state: 'error', error: 'offline' } : on)})`);
      await go('Diag', '.ex-sp');
      if (name === 'the history') { await until(`${what}: no tab`, `document.querySelectorAll('[role=tab]').length === 3`); await evaluate(`[...document.querySelectorAll('[role=tab]')].at(-1).click()`); }
      const calm = () => until(`${what}: the motion does not end`, calmed);
      await until(`${what}: no button`, `${look}?.off === 'false' && ${b}.checkVisibility()`); await calm();
      const was = await evaluate(look), press = async () => { await evaluate(`runs = 0; ${b}.focus(); ${b}.click()`); await rest(150); return evaluate('runs'); };
      assert.deepEqual([was.pale, was.dead], [false, false], `${system}, ${what}: pale though the service answers`);
      await evaluate(fall);
      await until(`${what}: the button is as it was`, `${look}?.off === 'true'`); await calm();
      assert.deepEqual(await evaluate(look), { off: 'true', pale: true, dead: true, at: name === 'a result' ? (await evaluate(look)).at : was.at }, `${system}, ${what}: the button without the service`);
      assert.equal(await press(), 0, `${system}, ${what}: a press of the keyboard is sent, and lost`);
      assert.ok(await evaluate(`document.activeElement === ${b}`), `${system}, ${what}: the focus has left the button`);
      await evaluate(back);
      await until(`${what}: it answers again, and the button is still pale`, `${look}?.off === 'false'`); await calm();
      assert.deepEqual(await evaluate(look), was, `${system}, ${what}: the button is not as it was`);
      assert.equal(await press(), 1, `${system}, ${what}: it answers again, and the button begins nothing`);
    }
    // nothing has answered yet: as the button of the measurement
    await start('slow'); await go('Diag', '.ex-sp');
    assert.deepEqual(await evaluate(`[...document.querySelectorAll('.ck .cta, .ex-b button')].map((x) => x.getAttribute('aria-disabled'))`), ['true', 'true'], `${system}: a check can be begun before the service has answered`);
    await send('Emulation.setFocusEmulationEnabled', { enabled: false });

    if (mac) return; // it has neither of the two
    // "Active now": VPN is off, and the list is there
    const line = `(() => { const e = document.querySelector('.sheet .ex-of'); return e && { seen: e.checkVisibility({ visibilityProperty: true }), at: [${box('e')}, ...[...document.querySelectorAll('.sheet, .sheet .ex-ap')].map((x) => ${box('x')})].join(' ') }; })()`;
    const sheet = async (source, st) => {
      await start('up'); await evaluate(`flows = { source: '${source}', apps: [{ path: 'c:\\\\x\\\\one.exe', name: 'One', vpn: 0, direct: 2, bypass: 0 }, { path: '', name: '', vpn: 0, direct: 1, bypass: 0 }] }; now(${JSON.stringify(st)})`);
      await go('Routes', '.ex-lb'); await rest(100); await evaluate(`document.querySelector('.ex-lb').click()`); await until('the sheet has no list', `document.querySelectorAll('.sheet .ex-ap').length === 2`); await rest(400); await until('the sheet does not come to rest', calmed); // its motion
    };
    for (const [how, [fall, back]] of Object.entries(ways)) {
      await sheet('system', no);
      const was = await until('VPN is off, and the sheet does not say it', `${line}?.seen && ${line}`);
      await evaluate(fall);
      await until(`${how}: the sheet says that VPN is off`, `!${line}?.seen`);
      assert.equal((await evaluate(line))?.at, was.at, `${system}, ${how}: something in the sheet has moved`);
      await evaluate(back);
      assert.deepEqual(await until(`${how}: it answers again, and the line is not back`, `${line}?.seen && ${line}`), was);
      // it was not there: no place is made for it
      await sheet('system', { ...on, state: 'connecting' });
      const rows = await evaluate(at('.sheet', '.sheet .ex-ap'));
      await evaluate(fall); await until(`${how}: the pill is seen`, `getComputedStyle(document.querySelector('.tbs')).visibility === 'hidden'`);
      assert.equal(await evaluate(at('.sheet', '.sheet .ex-ap')), rows, `${system}, ${how}: a place is made for a line that was not there`);
    }

    const pill = `(() => { const e = document.querySelector('.tb .tbs'); return e && { seen: [e, ...e.querySelectorAll('a, button')].some((x) => x.checkVisibility({ visibilityProperty: true })), says: e.innerText.trim(), at: [...document.querySelectorAll('.tb > *')].map((x) => ${box('x')}).join(' ') }; })()`;
    for (const st of [no, { ...no, state: 'connected', route: 'bypass' }]) for (const [how, [fall, back]] of Object.entries(ways)) {
      const what = `the bypass, ${st.state}, ${how}`;
      await start('up'); await evaluate(`bp = ${JSON.stringify(bp)}`); await go('RoutesBypass', '.bp-card'); await evaluate(`now(${JSON.stringify(st)})`);
      await until(`${what}: no pill`, `${pill}?.seen && !!document.querySelector('.tbs.bp-on') === ${st !== no}`); await rest(100);
      const was = await evaluate(pill);
      await evaluate(fall);
      await until(`${what}: the pill is seen`, `!${pill}.seen`);
      assert.equal((await evaluate(pill)).at, was.at, `${what}: something in the title bar has moved`);
      await go('Main', '.servers'); await go('RoutesBypass', '.bp-card'); assert.equal((await evaluate(pill)).seen, false, `${what}: opened without the service, the pill is seen`);
      await evaluate(back);
      await until(`${what}: it answers again, and the pill is not back`, `JSON.stringify(${pill}) === ${JSON.stringify(JSON.stringify(was))}`);
    }
    // it hangs, and it is this screen's own question that finds it
    await start('up'); await evaluate(`bp = ${JSON.stringify(bp)}; mode = 'timeout'`); await go('RoutesBypass', '.bp-card');
    await until('the bypass has no answer, and the pill is seen', `${pill}?.seen === false`);
    await evaluate(`mode = 'up'`); await until('the bypass has its answers, and the pill is not back', `${pill}.seen`);
    // it answers, but for one question: that is no silence
    await start('up'); await evaluate(`bp = ${JSON.stringify(bp)}; told = 0; hold = 'bypass.get'`); await go('RoutesBypass', '.bp-card');
    await until('the bypass asks nothing', `told > 0 && !!window.lose`); await evaluate('lose()'); await rest(300);
    assert.equal((await evaluate(pill)).seen, true, 'one question of the bypass has no answer, and the pill is not seen though the service answers');
  }, `(${service})();`, pages);
  console.log(`the ${{ bypassPage: 'page of the bypass', scheme: 'scheme of Routes' }[alone?.name] ?? 'other screens'} while the service is down, ${system}: ok`);
}
await Promise.all([check('Windows', '../dist'), check('Mac', '../../dist-mac')]);
await Promise.all([screens('Windows', '../dist'), screens('Mac', '../../dist-mac'), screens('Windows', '../dist', bypassPage)]);
await Promise.all([screens('Windows', '../dist', scheme), screens('Mac', '../../dist-mac', scheme)]);
