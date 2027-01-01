// What this checks: once it is known that the service is not there or does not answer, also when it is Home that has found it, the icon by the clock (in the menu bar of a Mac)
// is the one of a failure, not the one of "off"; while Mistgate has only started and nothing has answered yet, it draws none. And the middle
// square of the scheme on Home says "Server" as long as no server is known by name. Whether VPN is on, and where, is not known then: the
// label "now" in the list and the pill of the other screens are not seen and keep their place, until it answers. For Windows and for a Mac, in five languages.
// In a browser, on the built pages (dist, and dist-mac built with MISTGATE_MAC=1): node tools/check-service-down.mjs
import assert from 'node:assert/strict';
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
      if (cmd === 'fix_service' && window.fixing) return new Promise((yes) => { window.fixed = yes; });
      if (cmd !== 'rpc') return cmd === 'plugin:window|is_visible' ? true : null;
      const late = window.keep === a.method; // its answer comes when it is let go, whatever the service does by then
      if (late) await new Promise((yes) => { window.keep = ''; window.give = yes; });
      else if (window.mode === 'slow') await new Promise(() => {}); // no answer yet
      if (window.hold === a.method && !late) await new Promise((_, no) => { window.hold = ''; window.lose = () => no({ code: 'timeout' }); }); // no answer until it is given up
      if (window.mode !== 'up' && !late) throw { code: window.mode };
      const answer = { status: window.st, 'subs.list': { subs }, 'settings.get': { kill_switch: 'off', protocol: 'auto' }, 'servers.ping': { rtt: {} } }[a.method];
      if (!answer) throw { code: 'unknown_method' };
      if (a.method === 'status') window.told = (window.told ?? 0) + 1;
      return structuredClone(answer);
    },
  };
};

const rest = (ms) => new Promise((r) => setTimeout(r, ms));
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
    const sees = async (what, thing, seen) => { await until(what, `${thing}?.seen === ${seen}`); return evaluate(thing); };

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
await Promise.all([check('Windows', '../dist'), check('Mac', '../../dist-mac')]);
