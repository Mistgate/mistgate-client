// "What to do" on Diagnostics: the one reason why there is no VPN, out of the session's status, the subscription and the
// network check (docs/ipc.md). Pure: no window, no service. live-diag.ts words the card and live-what.ts does its button.
export type Cause = 'expired' | 'traffic' | 'removed' | 'portal' | 'ks' | 'offline' | 'clock' | 'other' | 'key' | 'server' | 'start' | 'noflow' | 'cert' | 'ipv6'
  | 'silent' | 'nothing' | 'ok' | 'old' | '';
export type Status = { state: string; error?: string; server?: string; since_unix?: number; route?: string; gone?: boolean; cannot_close?: boolean; perhaps_closed?: boolean; clock_off_s?: number; portal?: { found_unix: number } };
export type Sub = { id: string; error: string; notice?: string; stopped?: string; expire_unix: number; used_bytes: number; total_bytes: number; servers: { id: string; purpose?: string }[] };
export type Result = {
  at_unix: number; sub: string; servers: { id: string; verdict: string; reason: string; rtt_ms: number }[]; foreign: { total: number; open: number };
  neighbours?: { kind: string; name: string; up?: boolean }[]; clock_off_s?: number;
  freeze?: { verdict: string }; route?: { verdict: string }; nat?: { verdict: string };
};
export type Diag = { state: string; error: string; result: Result | null; other_network?: boolean };
export type Prefs = {
  server: string; // the chosen server, 'auto' or ''
  portal: string; // portalCard() of the status
  clean: boolean; // nothing among the check's rows is a finding
  node?: (id: string) => string; // which node a server is of
  tried?: string[]; // the servers that did not answer the person's own connect since the check
  failed?: number; // when the session's error came, seen by the window: the status keeps the time the attempt began
  bypass?: boolean; // the service is set to the bypass: its errors are not the VPN's
  others?: string[]; // the servers of the other subscriptions
  clockSet?: boolean; // the session failed with a wrong clock, the clock is right now, and nobody has tried since
  gone?: boolean; // the check before this one saw a wrong clock or another VPN, and this one does not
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

// Why the panel has stopped a subscription: "disabled", "expired", "limited", "app_disabled". The service keeps it while the
// panel cannot be asked again (`error` then says why not). An older one has it in the notice, and only when the owner has
// announced nothing: with an announcement there it is not known, "user_inactive"
const CODES = ['disabled', 'expired', 'limited', 'app_disabled'];
export const stopped = (sub: Pick<Sub, 'error' | 'notice' | 'stopped'>) => sub.stopped
  || (sub.error === 'inactive' ? (CODES.includes(sub.notice ?? '') ? sub.notice! : 'user_inactive') : sub.error === 'app_disabled' ? sub.error : '');
// The same in our words; brief: without what to do about it, which is after the " · ". What the owner has announced has its own place,
// the same as while the subscription works
export function whyStopped(sub: Pick<Sub, 'error' | 'notice' | 'stopped'>, words: Record<string, string>, brief = false): string {
  const why = words[CODES.find((code) => code === stopped(sub)) ?? 'user_inactive'];
  return brief ? why.split(' · ')[0] : why;
}

// What the owner announces, with its paragraphs. With no announcement the service may have the status in the notice, one that we do not know too, and the notice of a device that is
// blocked is of the time before. The text is of another server: the length is not left to the service alone, which cuts it the same way (shortNotice)
export function announced(sub: Pick<Sub, 'error' | 'notice' | 'stopped'> | null): string {
  const text = sub?.notice?.trim() ?? '';
  if (sub?.error === 'device_blocked' || CODES.includes(text) || text === sub?.stopped || !/[^\s\p{Cc}\p{Cf}\p{Default_Ignorable_Code_Point}\u2800]/u.test(text)) return ''; // the last: nothing to see in it
  const letters = [...text]; // whole characters, not halves
  return letters.length > 1000 ? letters.slice(0, 999).join('').trim() + '…' : text;
}

// Home's own state (Main.logic.js, `subst`) for a subscription without servers that the panel has stopped. `ended` words
// only the Telegram proxies, the rest goes by the design's sample 4. Any other empty list may be an update of it
export function whyBlocked(sub: Pick<Sub, 'error' | 'notice' | 'stopped' | 'servers'> | null): 'off' | 'over' | 'noapp' | 'ended' | '' {
  if (!sub || sub.servers.length) return '';
  const code = stopped(sub);
  return code === 'disabled' ? 'off' : code === 'limited' ? 'over' : code === 'expired' ? 'ended' : code === 'app_disabled' ? 'noapp' : '';
}

// stopped by the owner's hand, and without servers: with them (`app_disabled` of a link that is not managed) it still works
const shut = (sub: Sub | null) => ['off', 'noapp'].includes(whyBlocked(sub));

// why the subscription itself gives no VPN
export function subCause(sub: Sub, now: number): 'expired' | 'traffic' | 'removed' | '' {
  const code = stopped(sub);
  if (shut(sub)) return ''; // as Home: the panel's reason comes before the date and the traffic, and Diagnostics has no words for these two
  if (code !== 'limited' && sub.expire_unix > 0 && sub.expire_unix <= now || code === 'expired') return 'expired';
  if (code === 'limited' || sub.total_bytes > 0 && sub.used_bytes >= sub.total_bytes) return 'traffic';
  return sub.error === 'device_removed' ? 'removed' : '';
}

export function what(status: Status | null, sub: Sub | null, diag: Diag, now: number, prefs: Prefs): Card {
  const r = diag.result;
  const old = !!r && (now - r.at_unix > DAY || r.at_unix - now > 300 || // the clock was put back since
     !!diag.other_network || !!prefs.clockSet && !!r.clock_off_s || !!sub && !!r.sub && r.sub !== sub.id);
  const fresh = r && !old ? r : null;
  const bypass = !!prefs.bypass || status?.route === 'bypass';
  const st = !status || status.gone || bypass ? 'off' : status.state;
  const servers = sub?.servers ?? [], chosen = servers.some((x) => x.id === prefs.server) ? prefs.server : '';

  // the session's error: about the server chosen now, and not disproved by a later check
  const about = status?.server ?? '';
  const elsewhere = about === 'auto' ? !!chosen : about !== chosen && servers.some((x) => x.id === about) || !!prefs.others?.includes(about);
  const began = (status?.since_unix ?? 0) > now + 5 ? 0 : status?.since_unix ?? 0; // of the future: the clock was put back since
  const newer = !fresh || st === 'reconnecting' || // it tries again and again: its error is of now, though since_unix is not
    Math.max(began, prefs.failed ?? 0) >= fresh.at_unix;
  const bad = ['error', 'blocked', 'reconnecting'].includes(st);
  let error = bad ? status!.error ?? '' : '';
  if (prefs.clockSet && error !== 'offline') error = '';
  if (OF_SERVER.includes(error) && (elsewhere || !newer && !LAST[error])) error = '';
  if (prefs.gone && !newer && ['tunnel_failed', 'cert_rejected', 'verify_failed'].includes(error)) error = ''; // what may have caused it is gone, and nobody has tried since

  // the session's word is of now, the check's of when it was made
  const said = status?.clock_off_s ?? 0, off = said || (fresh?.clock_off_s ?? 0);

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
  const noNet = diag.state === 'failed' && diag.error === 'offline' && !diag.other_network; // it is over once there is a network
  // something answered besides the servers and the foreign sites: there is internet
  const online = !!fresh && (fresh.foreign.open > 0 || !!off || all.some((x) => x.verdict === 'ok' || x.reason === REJECTED) || !['', 'unknown'].includes(fresh.freeze?.verdict ?? '') || ['ok', 'blocked'].includes(fresh.route?.verdict ?? '') || ['open', 'limited'].includes(fresh.nat?.verdict ?? ''));
  const notRun = diag.state === 'failed' && ['offline', 'no_subscription'].includes(diag.error) && (diag.error !== 'offline' || noNet) && !!sub;
  if (!r && !notRun) return card(''); // not checked yet: the screen offers the check
  if (bypass) return card(''); // the screen as it was: a button here would turn the bypass into VPN
  const real = now - off, why = sub ? subCause(sub, real) : ''; // by a clock that is ahead every subscription has ended
  const trouble = st !== 'connected' && (!!said || bad && !(st === 'error' && elsewhere) || !!why || signIn || notRun || (chosen ? !!row && !ok(row) : noneOk));
  const before = !!fresh && prefs.clean && shut(sub); // a clean check of the time before the stop: without a card the screen itself says that everything works
  if (!trouble) return card(old || before ? 'old' : fresh && prefs.clean && !status?.gone ? 'ok' : '');

  // known without the check: an old one does not take these away
  if (why) return card(why, why === 'expired' ? { unix: sub!.expire_unix > 0 && sub!.expire_unix <= real ? sub!.expire_unix : 0 } : {});
  if (signIn) return card('portal');
  if (st === 'blocked' && error === 'kill_switch' && !status!.cannot_close && !status!.perhaps_closed) return card('ks');
  // with a wrong clock no certificate looks valid: the time came from the internet, so there is internet
  if (error === 'offline' || noNet || noneOk && fresh!.foreign.total > 0 && !online) return card('offline');
  if (off) return card('clock', { off });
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
  // the servers stopped answering after the check: it says nothing about now. `reconnecting` fails again after every check
  if (down && all.some(ok) && (began >= fresh!.at_unix || st !== 'reconnecting' && newer)) return card('old');
  return card(before ? 'old' : fresh && prefs.clean ? 'nothing' : '');
}
