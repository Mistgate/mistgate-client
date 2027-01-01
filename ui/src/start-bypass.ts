// The one way to start the bypass: for its page, the tray's panel and the hotkey. They live in different webviews, so nothing is
// taken from what a screen remembers: the number of a press is that of asks.ts, which they share, and the state is asked of the service.
import { invoke } from '@tauri-apps/api/core';
import { asks, noteAsk } from './asks';
import { pref } from './live-settings';

type Status = { state: string; since_unix?: number; route?: string; error?: string };
type Rules = { rules?: { bypass?: { collections?: string[] } } };
type State = { catalog?: { services?: { id: string; ways?: boolean }[] } };
const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
const runs = (s?: Status | null) => ['connected', 'connecting', 'reconnecting'].includes(s?.state ?? '');

// whether the service has told anything new since
export const moment = (s?: Status | null) => [s?.state, s?.since_unix, s?.route, s?.error].join('|');

let going = 0; // the press that has no answer yet, by its number

// seen: the state the person pressed at. null: the same press again, nothing is sent. `done` gives the service's state; null when the
// press is over, for something else was asked for since, or a VPN has come on that was not on at the press; it throws when the service refuses.
export function startBypass<T extends Status>(seen: T | null): { n: number; done: Promise<T | null> } | null {
  if (going && going === asks()) return null;
  noteAsk(); // whatever was asked for before is not to be switched off now
  const n = going = asks();
  return { n, done: begin<T>(n, runs(seen)).finally(() => { if (going === n) going = 0; }) };
}

// The first time, the services that have ways are chosen for the person (an empty screen would show nothing to open), and the
// choice is theirs from then on. The setting `mode` stays `bypass` after switching off, so that the start with Windows brings
// the bypass up again. A VPN that was on at the press is taken down by the service itself.
async function begin<T extends Status>(n: number, ran: boolean): Promise<T | null> {
  const [routes, { catalog }, { mode }] = await Promise.all([rpc<Rules>('routes.get'), rpc<State>('bypass.get'), rpc<{ mode?: string }>('settings.get')]);
  let s: T | null = null;
  const over = async () => { s = await rpc<T>('status'); return asks() !== n || !ran && runs(s); }; // asked before each change
  if (await over()) return null;
  const have = routes.rules?.bypass?.collections ?? [];
  if (!have.some((c) => c.startsWith('service:')) && !pref.get('bp.seeded')) {
    const ids = (catalog?.services ?? []).filter((x) => x.ways).map((x) => 'service:' + x.id);
    if (ids.length) { await rpc('routes.set', { bypass: { collections: [...ids, ...have] } }); pref.set('bp.seeded', '1'); }
    if (await over()) return null;
  }
  if (mode !== 'bypass') {
    await rpc('settings.set', { mode: 'bypass' });
    if (await over()) return null;
  }
  return runs(s) ? s : rpc<T>('connect');
}
