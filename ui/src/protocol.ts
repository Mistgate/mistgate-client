// The protocol saved in Settings against what the subscription has. Auto takes only the saved one, so where no server has
// it a connect ends at once with `no_subscription`: Home and the tray say why, and the list in Settings does not offer it.
import { invoke } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';

type Server = { protocol: string; purpose?: string };
type Status = { state: string; error?: string; server?: string; protocol?: string; route?: string };

// what Auto can take: never the path for allowlists
export const protocolsOf = (servers: Server[]) => new Set(servers.filter((x) => x.purpose !== 'whitelist').map((x) => x.protocol));

// The saved protocol, as the service told it last. An answer to settings.get that anything has overtaken (an event, a later
// question) is of before: it is left out.
let saved = '', told = 0, heard = false;
const draws = new Set<() => void>();
const take = (s: { protocol?: string }) => { told++; if ((s.protocol ?? '') !== saved) { saved = s.protocol ?? ''; drawProtocol(); } };
export function askProtocol() {
  const mine = ++told;
  void invoke<{ protocol?: string }>('rpc', { method: 'settings.get', params: {} }).then((s) => { if (mine === told) take(s); }, () => {});
}
// what is drawn from it is drawn again; also when the subscription or the server is chosen, which no event tells
export const drawProtocol = () => draws.forEach((draw) => draw());
// draw: on every change, until what this returns is called
export function watchProtocol(draw: () => void) {
  draws.add(draw);
  if (!heard) void listen<{ protocol?: string }>('mg://settings', (e) => take(e.payload)); // once for the window: its tray's icon listens as long as it lives
  heard = true;
  askProtocol();
  return () => { draws.delete(draw); };
}

// Whether this is why the VPN did not turn on. chosen: the server chosen in the window, or "auto". The status says "auto" too
// until a path was up; after that it names the path. Whether Auto chose it the status does not say: it is taken for Auto's
// when it was of the protocol saved now. So one changed during the session is not told of until the next connect.
export function noProtocol(s: Status | null, servers: Server[], chosen: string) {
  if (s?.state !== 'error' || s.route === 'bypass' || s.error !== 'no_subscription' || !saved || saved === 'auto') return false;
  if (s.server !== 'auto' && (chosen !== 'auto' || !!s.server && s.protocol !== saved)) return false;
  const has = protocolsOf(servers);
  return has.size > 0 && !has.has(saved);
}
