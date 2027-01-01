// What this checks: a window nobody works in (out of focus, or hidden) comes to rest, and what appears in it is there. No animation without
// an end runs in it, and the dots of Home are not drawn, whether it ran before or has begun since; one with an end comes to it, so nothing that appears stays blank. With the focus
// back the endless ones run on. On every screen, for Windows and for a Mac, and where less motion is asked for.
// In a browser, on the built pages (dist, and dist-mac built with MISTGATE_MAC=1): node tools/check-rest.mjs
import assert from 'node:assert/strict';
import { inBrowser } from './browser.mjs';

// ---- the shell and the service: VPN is on, or connects
const service = () => {
  if (location.protocol !== 'http:') return;
  const now = Math.floor(Date.now() / 1000), handlers = [], heard = {};
  const servers = [['s1', 'Germany', 'DE'], ['s2', 'France', 'FR'], ['s3', 'Finland', 'FI']].map(([id, name, country]) => ({ id, name, protocol: 'hysteria2', country }));
  const subs = [{ id: 'u1', kind: 'url', managed: true, name: 'Plan', host: 'panel.example.com', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers }], none = { collections: [], sites: [], apps: [] };
  const answers = {
    status: { state: 'connected', server: 'Germany', server_id: 's1', protocol: 'hysteria2', error: '', step: '', since_unix: now }, 'subs.list': { subs }, 'servers.ping': { rtt: { s1: 20, s2: 30, s3: 40 } },
    'settings.get': { kill_switch: 'off', protocol: 'auto', lan: false, game: false, autoconnect: false, mode: 'vpn' },
    'routes.get': { mode: 'smart', region: 'none', effective: 'none', available: false, entries: 0, updated_unix: 0, rules: { direct: none, vpn: none, block: none, bypass: none } }, 'routes.lists': { lists: [], unique: 0, duplicates: 0 }, 'apps.list': { apps: [] }, 'flows.now': { source: 'none', apps: [] },
    'diag.get': { state: 'idle', step: 0, pct: 0, error: '', result: null }, 'speed.get': { state: 'idle', limit_mb: 260 }, 'log.get': { entries: [] }, 'history.get': { kept: 'disk', since_unix: now, moves: [] },
    'bypass.get': { active: false, set: { seq: 1, date_unix: 86400 * 40 }, network: { kind: 'wifi', known: true, changed_unix: 0 }, allowlist: false, check: { running: false, first: false, done: 1, total: 1, last_unix: now }, sites: [],
      services: [{ id: 'youtube', on: true, parts: [{ id: 'yt', outcome: 'works', strategy: 1 }] }], catalog: { categories: ['popular'], services: [{ id: 'youtube', name: 'YouTube', icon: 'media-video', categories: ['popular'], ways: true }] } },
  };
  window.say = (event, method, more) => { answers[method] = { ...answers[method], ...more }; (heard[event] ?? []).forEach((i) => handlers[i]({ event, payload: structuredClone(answers[method]) })); };
  // how often the dots are drawn
  window.dots = 0; const clear = CanvasRenderingContext2D.prototype.clearRect; CanvasRenderingContext2D.prototype.clearRect = function (...a) { window.dots++; return clear.apply(this, a); };
  // the window is hidden: the browser of the check cannot hide its page
  window.hide = (yes) => { Object.defineProperty(document, 'hidden', { configurable: true, get: () => yes }); document.dispatchEvent(new Event('visibilitychange')); };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: 'main' }, currentWebview: { label: 'main' } }, transformCallback: (f) => handlers.push(f) - 1,
    invoke: async (cmd, a) => {
      if (cmd === 'plugin:event|listen') { (heard[a.event] ??= []).push(a.handler); return a.handler; }
      if (cmd === 'mac_service') return { reason: '' };
      if (cmd !== 'rpc') return cmd === 'plugin:window|is_visible' ? true : null;
      if (!answers[a.method]) throw { code: 'unknown_method' };
      return structuredClone(answers[a.method]);
    },
  };
};

const pause = (ms) => new Promise((r) => setTimeout(r, ms));
// by name: the endless animations that run, and those that are still; the ones with an end that have not come to it
const look = `(() => { const all = document.getAnimations().filter((a) => a instanceof CSSAnimation), endless = (a) => a.effect.getComputedTiming().endTime === Infinity, names = (x) => x.map((a) => a.animationName).sort();
  return { run: names(all.filter((a) => endless(a) && a.playState === 'running')), still: names(all.filter((a) => endless(a) && a.playState === 'paused')), stuck: names(all.filter((a) => !endless(a) && a.playState !== 'finished')) }; })()`;

async function check(system, pages) {
  const mac = system === 'Mac';
  await inBrowser({ width: 1000, height: 660 }, async ({ open, evaluate, send }) => {
    const until = async (what, ok) => { let x; for (let i = 0; i < 100; i++) { x = await evaluate(look); if (ok(x)) return x; await pause(50); } assert.fail(`${system}: ${what}: ${JSON.stringify(x)}`); };
    const focus = (yes) => send('Emulation.setFocusEmulationEnabled', { enabled: yes });
    const there = { Main: '.servers', Settings: '.sx-nav', Routes: '.lcard', Diag: '.ck', Bypass: '.stage.bp-st', RoutesBypass: '.bp-card' };
    const go = async (screen) => { await evaluate(`dispatchEvent(new CustomEvent('mg-nav', { detail: '${screen}' }))`); for (let i = 0; i < 100; i++) { if (await evaluate(`!!document.querySelector('${there[screen]}')`)) return; await pause(50); } assert.fail(`${system}: ${screen} does not open`); };
    const atRest = (x) => !x.run.length && !x.stuck.length;
    const dots = async () => { await evaluate('dots = 0'); await pause(300); return evaluate('dots'); };
    const less = (yes) => send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-motion', value: yes ? 'reduce' : 'no-preference' }] });
    const screens = ['Main', 'Settings', 'Routes', 'Diag', ...(mac ? [] : ['Bypass', 'RoutesBypass'])];

    // the two ways to rest: what ran is still, all that appears meanwhile comes to its end, and with the focus the endless ones run on
    const ways = { 'out of focus': [() => focus(false), () => focus(true)], hidden: [() => evaluate('hide(true)'), () => evaluate('hide(false)')] };
    await less(false); await focus(true); await open('');
    for (const [how, [leave, back]] of Object.entries(ways)) {
      await focus(true); await open(''); await until(`${how}: nothing moves on Home`, (x) => x.run.length && !x.stuck.length);
      await leave(); const was = await until(`${how}: Home is not at rest`, atRest); assert.ok(was.still.length, `${system}, ${how}: nothing was stopped`);
      assert.equal(await dots(), 0, `${system}, ${how}: the dots of Home are drawn`);
      for (const screen of [...screens, 'Main']) { await go(screen); await pause(100); await until(`${how}: ${screen} is opened, and is not at rest`, atRest); }
      // it connects: other endless motions begin while nobody looks
      await evaluate(`say('mg://status', 'status', { state: 'connecting', step: 'handshake' })`); await pause(100); await until(`${how}: it connects, and Home is not at rest`, atRest);
      await evaluate(`say('mg://status', 'status', { state: 'connected', step: '' })`); await pause(100); await until(`${how}: it is connected, and Home is not at rest`, atRest);
      await back(); await until(`${how}: the window is used again, and its motion is not back`, (x) => x.run.length && !x.still.length); assert.ok(await dots(), `${system}, ${how}: the dots of Home are not drawn any more`);
    }

    // the card of a check that ends while nobody looks is there, and so is every part of it, with less motion too
    const parts = `[...document.querySelectorAll('.ck-done > *')].map((e) => +getComputedStyle(e).opacity)`;
    const result = { at_unix: Math.floor(Date.now() / 1000), sub: 'u1', network: { kind: 'wifi' }, servers: [{ id: 's1', name: 'Germany', protocol: 'hysteria2', verdict: 'ok', reason: '', rtt_ms: 30 }], route: { verdict: 'ok', hop: 0, total: 9 }, udp: { verdict: 'ok' }, nat: { verdict: 'open' }, dns: { verdict: 'ok', checked: 11, replaced: 0 }, foreign: { verdict: 'ok', total: 10, open: 10 } };
    for (const calm of [false, true]) {
      await less(calm); await focus(true); await open(''); await go('Diag'); await pause(300);
      await evaluate(`say('mg://diag', 'diag.get', { state: 'running', step: 1, pct: 20 })`); await pause(200); await focus(false);
      await evaluate(`say('mg://diag', 'diag.get', ${JSON.stringify({ state: 'done', step: 4, pct: 100, result })})`); await pause(100); await until('the check has ended', atRest);
      const seen = await evaluate(parts); assert.ok(seen.length > 1 && seen.every((x) => x === 1), `${system}${calm ? ', less motion' : ''}: the card of the check is blank: ${seen}`);
    }
  }, `(${service})();`, pages);
  console.log(`a window at rest, ${system}: ok`);
}
await Promise.all([check('Windows', '../dist'), check('Mac', '../../dist-mac')]);
