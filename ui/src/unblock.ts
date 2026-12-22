// "Unblock internet", on Home and in the tray: one press opens the network, whatever holds it.
import { invoke } from '@tauri-apps/api/core';

type Status = { state: string; error: string };
const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
const idleHold = (s: Status | null) => s?.state === 'blocked' && s.error === 'kill_switch';

// A disconnect ends the session. Under the "always" kill switch the network stays closed after it (blocked, kill_switch),
// and stepping that down opens it. Where the status is that already there is no session to end, and a disconnect would
// also call off the return after a renewal (docs/ipc.md).
export async function unblock(now: Status | null) {
  if (idleHold(now) || idleHold(await rpc<Status>('disconnect'))) await rpc('settings.set', { kill_switch: 'while' });
}
