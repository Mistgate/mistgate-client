// "Unblock internet", on Home and in the tray: one press opens the network, whatever holds it.
import { invoke } from '@tauri-apps/api/core';

type Status = { state: string; error: string };
const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
// "always" alone holds the network: there is no session, or it found nothing to connect to
const idleHold = (s: Status | null) => s?.state === 'blocked' && (s.error === 'kill_switch' || s.error === 'no_subscription');

// A disconnect ends the session. Under the "always" kill switch the network stays closed after it (blocked, kill_switch),
// and stepping that down opens it. Where "always" alone holds it already, that is enough, and a disconnect would also
// call off the return after a renewal (docs/ipc.md).
export async function unblock(now: Status | null) {
  if (idleHold(now) || idleHold(await rpc<Status>('disconnect'))) await rpc('settings.set', { kill_switch: 'while' });
}
