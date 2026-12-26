// "Unblock internet", on Home and in the tray: one press opens the network, whatever holds it.
import { invoke } from '@tauri-apps/api/core';
import { disconnectVPN } from './asks';

type Status = { state: string; error: string; cannot_close?: boolean };
const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
// "always" alone holds the network, or goes on trying to where the firewall refuses (cannot_close; the rules before may be
// there still): there is no session, or it found nothing to connect to
const idleHold = (s: Status | null) => !!s && (s.state === 'blocked' && s.error === 'kill_switch' || s.error === 'no_subscription' && (s.state === 'blocked' || !!s.cannot_close) || s.state === 'off' && !!s.cannot_close);

// A disconnect ends the session. Under the "always" kill switch the network stays closed after it (blocked, kill_switch),
// and stepping that down opens it. Where "always" alone holds it already, that is enough, and a disconnect would also
// call off the return after a renewal (docs/ipc.md).
export async function unblock(now: Status | null) {
  if (idleHold(now) || idleHold(await disconnectVPN<Status>())) await rpc('settings.set', { kill_switch: 'while' });
}
