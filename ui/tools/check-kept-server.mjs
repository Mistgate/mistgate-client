// What this checks: the server a person chose outlives a time without servers (the subscription ended and was renewed,
// the device was blocked and came back), and a mistgate:// link that comes before the service has answered. A server that is not in the list that came back gives Auto.
// Run: node --experimental-strip-types tools/check-kept-server.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

// what Vite does for the app's sources: imports without an extension, JSON, styles, and the flags it collects (nothing
// is drawn here: dc.tsx, which draws, gives only the names)
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? 'export const FLAG = {};' : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
globalThis.document = { documentElement: { lang: 'en' } };
const kept = {};
globalThis.localStorage = { getItem: (key) => kept[key] ?? null, setItem: (key, value) => { kept[key] = value; } };
let service, link; // what the service answers, by method, and the mistgate:// link the window was opened by
globalThis.window = { __TAURI_INTERNALS__: { invoke: async (command, { method, params } = {}) => command === 'take_link' ? link : service?.(method, params) ?? { hosts: {} } } };
const { diagDot, liveHome } = await import('../src/live.ts');
const { connectVPN } = await import('../src/live-settings.ts');

const now = Math.floor(Date.now() / 1000), server = (id) => ({ id, name: id, protocol: 'hysteria2' });
const mine = (id, servers, more) => ({ id, kind: 'url', name: id, host: 'my.test', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0, servers: servers.map(server), ...more });
// the window with s2 chosen
function opened() {
  Object.assign(kept, { server: 's2', sub: 'u1' });
  const home = new (liveHome(class { props = {}; state = {}; st() { return this.state; } setState(next, then) { Object.assign(this.state, next); then?.(); } forceUpdate() {} }))();
  Object.assign(home.state, { sel: 's2', liveSub: 'u1' });
  home.pingNodes = () => {};
  return home;
}
// the lists the service sends it one after another: what is chosen in the end
function after(...lists) {
  const home = opened();
  for (const list of lists) home.applySubs(list);
  assert.equal(kept.server, home.state.sel, 'the window and what it keeps for the next start differ');
  return home.state.sel;
}
const both = [mine('u1', ['s1', 's2'])];
const ended = [mine('u1', [], { expire_unix: now - 60 })], blocked = [mine('u1', [], { error: 'device_blocked' })];
assert.equal(after(both), 's2');
assert.equal(after(both, ended), 's2', 'the subscription ended: the choice is forgotten');
assert.equal(after(both, ended, both), 's2', 'ended and renewed: another server is chosen');
assert.equal(after(both, blocked, both), 's2', 'blocked and unblocked: another server is chosen');
assert.equal(after(both, ended, [mine('u1', ['s1', 's3'])]), 'auto', 'the server did not come back: not Auto');
assert.equal(after(both, [mine('u1', ['s1'])]), 'auto', 'the server left the list: not Auto');
assert.equal(after(both, []), 'auto', 'the subscription was deleted: not Auto');
assert.equal(after(both, [mine('u2', [])]), 'auto', 'another subscription without servers took the choice over');

const twice = [mine('u1', ['s1', 's2']), mine('u2', ['s3'])];
// opened by a link while the service does not answer yet: the form is shown, and the choice is there when the list comes
async function byLink(url, stored) {
  link = url;
  service = (method, params) => { if (method === 'subs.link' && stored) return { url: stored[params.id] }; throw { code: 'timeout' }; };
  const home = opened();
  if (stored) home.subsList = twice;
  home.takeLink();
  await new Promise((done) => setTimeout(done));
  return home;
}
const cold = await byLink('https://new.test/sub');
assert.deepEqual([cold.adding, cold.state.si, cold.subsList], [true, 5, null], 'the form for the link is not shown');
assert.deepEqual([kept.server, kept.sub], ['s2', 'u1'], 'a link before the first list: the choice is forgotten');
cold.addMode(false);
cold.applySubs(both);
assert.equal(cold.state.sel, 's2', 'the list came after the link: another server is chosen');
const have = { u1: 'https://my.test/sub#PC', u2: 'https://my.test/sub#Phone' };
const known = await byLink('https://my.test/sub#TV', have);
assert.deepEqual([known.adding, known.state.liveSub], [false, 'u1'], 'the same link with another name is offered as a new one');
assert.equal((await byLink('https://my.test/sub#Phone', have)).state.liveSub, 'u2', 'of two with one link, not the one with this name is chosen');

// what a press on "connect" sends, from any screen and the tray
async function sent(list) {
  let server;
  service = (method, params) => {
    if (method === 'subs.list') { if (!list) throw { code: 'timeout' }; return { subs: list }; }
    if (method === 'connect') server = params.server;
    return {};
  };
  await connectVPN({ server: 's2', sub: 'u1' });
  return server;
}
assert.equal(await sent(both), 's2');
assert.equal(await sent(blocked), 's2', 'the connect that brings the servers back does not go to the chosen one');
assert.equal(await sent(null), 's2', 'the list did not come: the choice is dropped');
assert.equal(await sent([mine('u1', ['s1']), mine('u2', ['s2'])]), 'auto', 'the server is gone: the connect asks for it all the same');

// The service crashed and the panel has removed the device meanwhile: what is left to say is that there are no servers, not
// that a connect has failed.
const back = opened();
back.applySubs([mine('u1', [], { error: 'device_removed' })]);
back.apply({ state: 'error', step: '', since_unix: now, server: 'auto', protocol: 'auto', error: 'no_subscription' });
assert.deepEqual([back.state.phase, back.state.cs, diagDot(null, back.live)], ['off', '', 'hide'], 'a start with nothing to connect to is shown as a failure');
console.log('chosen server: kept while there are no servers, Auto when it is gone');
