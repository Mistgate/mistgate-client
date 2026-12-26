// "What to do" on Diagnostics: the one reason why there is no VPN, out of the session's status, the subscription and the
// network check (docs/ipc.md). Pure: no window, no service. live-diag.ts words the card and live-what.ts does its button.
export type Cause = 'expired' | 'traffic' | 'removed' | 'portal' | 'ks' | 'offline' | 'clock' | 'other' | 'key' | 'server' | 'start' | 'noflow' | 'cert' | 'ipv6'
  | 'silent' | 'nothing' | 'ok' | 'old' | '';
export type Status = { state: string; error?: string; server?: string; since_unix?: number; route?: string; gone?: boolean; cannot_close?: boolean; perhaps_closed?: boolean; portal?: { found_unix: number } };
export type Sub = { id: string; error: string; notice?: string; expire_unix: number; used_bytes: number; total_bytes: number; servers: { id: string; purpose?: string }[] };
export type Result = {
  at_unix: number; sub: string; servers: { id: string; verdict: string; reason: string; rtt_ms: number }[]; foreign: { total: number; open: number };
  neighbours?: { kind: string; name: string; up?: boolean }[]; clock_off_s?: number;
};
export type Diag = { state: string; error: string; result: Result | null; other_network?: boolean };
export type Prefs = {
  server: string; // the chosen server, 'auto' or ''
  portal: string; // portalCard() of the status
  clean: boolean; // nothing among the check's rows is a finding
  node?: (id: string) => string; // which node a server is of
  tried?: string[]; // the servers that did not answer the person's own connect since the check
  failed?: number; // when that connect failed: the status keeps the time its reconnecting began
};
// old: the result is of another day, network or subscription. answers: the chosen server does (any, with Auto), by a check
// that is not old. from, to: the servers of the card's words and button; sameNode: they are two ways to one node.
export type Card = { id: Cause; old: boolean; answers: boolean; unix?: number; off?: number; name?: string; from?: string; to?: string; sameNode?: boolean };

const DAY = 86400;
const DEAD = ['no_answer', 'udp_no_answer', 'not_found']; // the check's reasons
const NO_ANSWER = ['no_server_answers', 'server_not_found']; // the session's
const REJECTED = 'auth_rejected'; // both
const OF_SERVER = [...NO_ANSWER, REJECTED, 'verify_failed', 'cert_rejected', 'no_ipv6'];
const LAST: Record<string, Cause> = { tunnel_failed: 'start', unsupported_os: 'start', verify_failed: 'noflow', cert_rejected: 'cert', no_ipv6: 'ipv6' }; // no check can disprove these
const DRIVERS = ['wintun', 'tap-windows', 'vpn adapter']; // not a program's name
const FOUND: Cause[] = ['expired', 'traffic', 'removed', 'portal', 'ks', 'offline', 'clock', 'other', 'key', 'server', 'start', 'noflow', 'cert', 'ipv6'];
export const isCause = (id: Cause) => FOUND.includes(id);

export function what(status: Status | null, sub: Sub | null, diag: Diag, now: number, prefs: Prefs): Card {
  const r = diag.result;
  const old = !!r && (now - r.at_unix > DAY || !!diag.other_network || !!sub && !!r.sub && r.sub !== sub.id);
  const fresh = r && !old ? r : null;
  const st = !status || status.gone || status.route === 'bypass' ? 'off' : status.state; // the bypass is no VPN: its errors are not ours
  const servers = sub?.servers ?? [], chosen = servers.some((x) => x.id === prefs.server) ? prefs.server : '';

  // the session's error: about the server chosen now, and not disproved by a later check
  const about = status?.server ?? '';
  const elsewhere = about === 'auto' ? !!chosen : about !== chosen && servers.some((x) => x.id === about);
  const newer = !fresh || Math.max(status?.since_unix ?? 0, prefs.failed ?? 0) >= fresh.at_unix;
  const bad = ['error', 'blocked', 'reconnecting'].includes(st);
  let error = bad ? status!.error ?? '' : '';
  if (OF_SERVER.includes(error) && (elsewhere || !newer && !LAST[error])) error = '';

  // the check's servers; the channel for allowlists is neither switched to nor counted on, but it does answer
  const channel = new Set(servers.filter((x) => x.purpose === 'whitelist').map((x) => x.id));
  const down = NO_ANSWER.includes(error), tried = prefs.tried ?? [];
  const silent = (x: Result['servers'][number]) => DEAD.includes(x.reason) && x.verdict !== 'ok' || tried.includes(x.id) || down && x.id === chosen;
  const ok = (x: Result['servers'][number]) => x.verdict === 'ok' && !silent(x);
  const all = fresh?.servers ?? [], list = all.filter((x) => !channel.has(x.id)), row = all.find((x) => x.id === chosen);
  const noneOk = all.length > 0 && !all.some(ok), allSilent = noneOk && all.every(silent);
  const chosenSilent = chosen ? (row ? silent(row) : down) : allSilent;
  const noKey = chosen ? row?.reason === REJECTED : noneOk && all.every((x) => x.reason === REJECTED);
  const answers = chosen ? !!row && ok(row) : list.some(ok);
  if (error === 'offline' && !newer && (all.some(ok) || fresh!.foreign.open > 0)) error = '';

  // a check made after the network was opened for the sign-in, and something answered: the sign-in is done
  const signIn = ['cpa', 'cpd', 'cpe'].includes(prefs.portal)
    || ['cpb', 'cpf'].includes(prefs.portal) && !(fresh && fresh.at_unix >= (status?.portal?.found_unix ?? 0) && (all.some(ok) || fresh.foreign.open > 0));
  const card = (id: Cause, more?: Partial<Card>): Card => ({ id, old, answers, ...more });
  const notRun = diag.state === 'failed' && ['offline', 'no_subscription'].includes(diag.error) && !!sub;
  if (!r && !notRun) return card(''); // not checked yet: the screen offers the check
  const trouble = st !== 'connected' && (bad && !(st === 'error' && elsewhere) || signIn || notRun || (chosen ? !!row && !ok(row) : noneOk));
  if (!trouble) return card(old ? 'old' : fresh && prefs.clean ? 'ok' : '');

  // known without the check: an old one does not take these away
  if (sub) {
    const past = sub.expire_unix > 0 && sub.expire_unix <= now;
    if (past || sub.error === 'inactive' && sub.notice === 'expired') return card('expired', { unix: past ? sub.expire_unix : 0 });
    if (sub.error === 'inactive' && sub.notice === 'limited' || sub.total_bytes > 0 && sub.used_bytes >= sub.total_bytes) return card('traffic');
    if (sub.error === 'device_removed') return card('removed');
  }
  if (signIn) return card('portal');
  if (st === 'blocked' && error === 'kill_switch' && !status!.cannot_close && !status!.perhaps_closed) return card('ks');
  // with a wrong clock no certificate looks valid: the time came from the internet, so there is internet
  if (error === 'offline' || diag.state === 'failed' && diag.error === 'offline' || noneOk && fresh!.foreign.total > 0 && fresh!.foreign.open === 0 && !fresh!.clock_off_s) return card('offline');
  if (fresh?.clock_off_s) return card('clock', { off: fresh.clock_off_s });
  const vpn = fresh?.neighbours?.find((x) => x.up);
  if (vpn) return card('other', { name: DRIVERS.includes(vpn.name.toLowerCase()) ? '' : vpn.name });
  if (error === REJECTED || noKey) return card('key');
  if (error === 'no_ipv6' && chosen) return card('ipv6', { from: chosen }); // its silence in the check has this same reason
  if (chosen && chosenSilent) {
    const node = prefs.node ?? ((id: string) => id);
    const best = list.filter((x) => ok(x) && x.id !== chosen).sort((a, b) => Number(node(a.id) === node(chosen)) - Number(node(b.id) === node(chosen)) || a.rtt_ms - b.rtt_ms)[0];
    if (best) return card('server', { from: chosen, to: best.id, sameNode: node(best.id) === node(chosen) });
  }
  if (LAST[error]) return card(LAST[error], { from: chosen });

  // no reason in sight
  if (old) return card('old');
  if (allSilent) return card('silent');
  if (down && all.some(ok)) return card('old'); // the servers stopped answering after the check: it says nothing about now
  return card(fresh && prefs.clean ? 'nothing' : '');
}
