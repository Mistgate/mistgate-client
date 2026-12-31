// What this checks: once it is known that the service is not there or does not answer, also when it is Home that has found it, the icon by the clock (in the menu bar of a Mac)
// is the one of a failure, not the one of "off"; while Mistgate has only started and nothing has answered yet, it draws none. And the middle
// square of the scheme on Home says "Server" as long as no server is known by name. For Windows and for a Mac, in five languages.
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
  Object.assign(window, { icons: [], mode: sessionStorage.getItem('mode') ?? 'up', st: { state: 'off', server: '', server_id: '', protocol: '', error: '', step: '', since_unix: 0 } });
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
      if (cmd !== 'rpc') return cmd === 'plugin:window|is_visible' ? true : null;
      if (window.mode === 'slow') await new Promise(() => {}); // no answer yet
      if (window.hold === a.method) await new Promise((_, no) => { window.hold = ''; window.lose = () => no({ code: 'timeout' }); }); // no answer until it is given up
      if (window.mode !== 'up') throw { code: window.mode };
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
