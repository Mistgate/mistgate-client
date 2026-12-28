// What this checks: "Unblock internet" opens the network with one press, and changes the kill switch only where "always"
// holds the network. It runs the real ui/src/unblock.ts against a stand-in of the service. And that Home has the button on
// every screen a subscription takes over (ended, no servers, removed, adding one), only while the network is closed.
// Run: node --experimental-strip-types tools/check-unblock.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

registerHooks({ resolve: (name, from, next) => next(/^\.\/[\w-]+$/.test(name) ? name + '.ts' : name, from) }); // as Vite does

const idle = ['kill_switch', 'no_subscription']; // what "always" alone holds: stepping it down opens the network
let service, calls;
globalThis.window = { __TAURI_INTERNALS__: { invoke: async (cmd, { method, params }) => {
  assert.equal(cmd, 'rpc');
  calls.push(method + (params.kill_switch ? ' ' + params.kill_switch : ''));
  if (service.fails === method) throw { code: 'service_down' };
  if (method === 'disconnect') service.status = service.ks === 'always' ? (service.refuses ? { state: 'off', error: '', cannot_close: true } : { state: 'blocked', error: 'kill_switch' }) : { state: 'off', error: '' };
  if (method === 'settings.set') { service.ks = params.kill_switch; if (idle.includes(service.status.error) || service.refuses) service.status = { state: 'off', error: '' }; }
  return method === 'disconnect' ? service.status : {};
} } };
const { unblock } = await import('../src/unblock.ts');
const press = async (ks, error, fails, refuses) => {
  service = { ks, fails, refuses, status: { state: 'blocked', error } }; calls = [];
  await unblock(service.status).then(() => assert.ok(!fails, 'a failure is not told'), (err) => { if (!fails) throw err; });
  return service;
};

for (const error of ['auth_rejected', ...idle]) assert.equal((await press('always', error)).status.state, 'off', `always, ${error}: one press does not open the network`);
await press('always', 'auth_rejected');
assert.deepEqual(calls, ['disconnect', 'settings.set while'], 'the refused session was not ended first');
for (const error of idle) {
  await press('always', error);
  assert.deepEqual(calls, ['settings.set while'], `${error}: lifting the hold also ended the session that waits for a renewal`);
}
const refused = await press('always', 'auth_rejected', undefined, true);
assert.deepEqual([refused.ks, refused.status], ['while', { state: 'off', error: '' }], 'the firewall refuses: the kill switch goes on closing the network');
// "always" alone, refused: as with a hold, no disconnect
for (const status of [{ state: 'off', error: '', cannot_close: true }, { state: 'error', error: 'no_subscription', cannot_close: true }]) {
  service = { ks: 'always', refuses: true, status }; calls = [];
  await unblock(status);
  assert.deepEqual(calls, ['settings.set while'], `${status.state}, refused: not only the kill switch was changed`);
}
for (const error of ['auth_rejected', 'no_server_answers']) {
  const { ks, status } = await press('while', error);
  assert.equal(status.state, 'off', `while, ${error}: the network stays closed`);
  assert.deepEqual([ks, calls], ['while', ['disconnect']], `while, ${error}: the settings were written`);
}
await press('always', 'auth_rejected', 'disconnect');
assert.deepEqual(calls, ['disconnect'], 'the kill switch was changed after a disconnect that failed');
// an open network has nothing to unblock: the strip has the button only where the network may be closed (tools/check-portal.mjs
// has the button itself, on every screen and in the tray)
const portal = readFileSync(new URL('../src/live-portal.ts', import.meta.url), 'utf8');
const stripOf = new Function('portalCard', 'paused', 's', portal.match(/export function stripOf\(.*\{\n([^]*?)\n\}/)[1]);
for (const state of ['off', 'error', 'connecting', 'reconnecting']) for (const [perhaps_closed, want] of [[false, 'stuck'], [true, 'maybe']]) {
  assert.equal(stripOf(() => '', () => false, { state, error: '', cannot_close: true, perhaps_closed }), want, `${state}: ${perhaps_closed ? 'no button where the network may be closed' : 'a button to unblock an open network'}`);
}
// the drawing's own button only changes the picture: both windows put the real press in its place
for (const [file, name] of [['live.ts', 'csUnblock'], ['live-tray.ts', 'unblock']]) {
  assert.match(readFileSync(new URL('../src/' + file, import.meta.url), 'utf8'), new RegExp(`v\\.${name} = (once\\()?\\(\\) => void unblock\\(s\\)`), `${file}: the button is not connected`);
}

const SCREENS = { isExpired: { si: 4 }, isNoSrv: { svN: 0 }, isRemoved: { subst: 'removed' }, isNone: { si: 5 } };
for (const lang of ['en', 'ru', 'tr', 'zh', 'fa']) {
  const read = (ext) => readFileSync(new URL(`../src/screens/${lang}/Main.${ext}`, import.meta.url), 'utf8');
  const { default: Screen } = await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read('logic.js').replace(/^import .*$/m, 'class DCLogic { props = {}; setState() {} }')));
  for (const [flag, state] of Object.entries(SCREENS)) for (const cs of ['ks', 'kskey', '', 'error']) {
    const v = Object.assign(new Screen(), { state: { ...state, cs } }).renderVals();
    assert.deepEqual([v[flag], v.blkKs, v.blkOk], [true, cs.startsWith('ks'), !cs.startsWith('ks')], `${lang}, ${flag}, ${cs || 'open'}`);
  }
  // the screen's own part of the template, from its condition to the next one's
  const html = read('html'), at = (flag) => html.indexOf(`<sc-if value="{{${flag}}}"`);
  for (const [from, to] of [['isNone', 'fl.on'], ['isExpired', 'isRemoved'], ['isRemoved', 'isNoSrv'], ['isNoSrv', 'showBar']]) {
    const part = html.slice(at(from), at(to));
    assert.match(part, /<sc-if value="\{\{blkKs\}\}"[^>]*>(?:(?!<\/sc-if>).)*onClick="\{\{csUnblock\}\}"/, `${lang}: no button on ${from}`);
  }
}
console.log('unblock: one press opens the network, only "always" is stepped down, and four screens have the button');
