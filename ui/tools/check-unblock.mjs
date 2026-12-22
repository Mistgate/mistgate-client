// What this checks: "Unblock internet" opens the network with one press, and changes the kill switch only where "always"
// holds the network. It runs the real ui/src/unblock.ts against a stand-in of the service.
// Run: node --experimental-strip-types tools/check-unblock.mjs
import assert from 'node:assert/strict';

let service, calls;
globalThis.window = { __TAURI_INTERNALS__: { invoke: async (cmd, { method, params }) => {
  assert.equal(cmd, 'rpc');
  calls.push(method + (params.kill_switch ? ' ' + params.kill_switch : ''));
  if (service.fails === method) throw { code: 'service_down' };
  if (method === 'disconnect') service.status = service.ks === 'always' ? { state: 'blocked', error: 'kill_switch' } : { state: 'off', error: '' };
  if (method === 'settings.set') { service.ks = params.kill_switch; if (service.status.error === 'kill_switch') service.status = { state: 'off', error: '' }; }
  return method === 'disconnect' ? service.status : {};
} } };
const { unblock } = await import('../src/unblock.ts');
const press = async (ks, error, fails) => {
  service = { ks, fails, status: { state: 'blocked', error } }; calls = [];
  await unblock(service.status).then(() => assert.ok(!fails, 'a failure is not told'), (err) => { if (!fails) throw err; });
  return service;
};

for (const error of ['auth_rejected', 'kill_switch']) assert.equal((await press('always', error)).status.state, 'off', `always, ${error}: one press does not open the network`);
await press('always', 'auth_rejected');
assert.deepEqual(calls, ['disconnect', 'settings.set while'], 'the refused session was not ended first');
await press('always', 'kill_switch');
assert.deepEqual(calls, ['settings.set while'], 'lifting the hold also ended the session that waits for a renewal');
for (const error of ['auth_rejected', 'no_server_answers']) {
  const { ks, status } = await press('while', error);
  assert.equal(status.state, 'off', `while, ${error}: the network stays closed`);
  assert.deepEqual([ks, calls], ['while', ['disconnect']], `while, ${error}: the settings were written`);
}
await press('always', 'auth_rejected', 'disconnect');
assert.deepEqual(calls, ['disconnect'], 'the kill switch was changed after a disconnect that failed');
console.log('unblock: one press opens the network, and only "always" is stepped down');
