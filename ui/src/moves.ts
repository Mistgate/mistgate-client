// The moves between servers (history.get, docs/ipc.md) as the window tells of them: what kind of a move it was, whom its
// reason is about, and the days with their rows. No words and no names are made here: live-moves.ts has them. The order is
// the service's `n`, never the time: the clock may have been set meanwhile.
export type MovePath = { id: string; name: string; protocol: string; sub: string };
export type Move = { n: number; unix: number; reason: string; by: string; auto: boolean; from: MovePath; to: MovePath };
export type History = { kept: string; since_unix: number; moves: Move[] };

// One end of a move. key: the server it is a path of, '' when no list has the path any more; was: the name it had then
// sub: its subscription, where that is known: two may have a server of one name; say: how it is called while names are hidden
export type End = { key: string; name: string; was: string; flag: string; proto: string; sub?: string; say?: string };
// to: another server; proto, path: the same one, another protocol or only another path to it; back: a return; pick: the person's own choice
export type Kind = 'to' | 'proto' | 'path' | 'back' | 'pick';
// name: where it went (a server or a protocol); about: whom the reason names, '' for the reasons that name nobody; same: the server stayed
export type Step = { kind: Kind; name: string; about: string; same: boolean; proto: boolean };

export function stepOf(m: Pick<Move, 'reason' | 'by' | 'auto'>, from: End, to: End): Step {
  // a path that is in no list any more is told by its name alone
  const apart = !!from.sub && !!to.sub && from.sub !== to.sub;
  const same = !apart && (from.key && to.key ? from.key === to.key : from.was === to.was || from.name === to.name);
  const proto = same && from.proto !== to.proto;
  const pick = m.by === 'person' && !m.auto; // with `auto` it is a press on Connect that ended elsewhere
  const said = (e: End) => e.say ?? e.name; // what is compared above is the real names
  const kind = pick ? 'pick' : m.reason === 'return' ? 'back' : proto ? 'proto' : same ? 'path' : 'to';
  return {
    kind, same, proto,
    name: pick && same ? `${said(to)} · ${to.proto}` : proto ? to.proto : said(to),
    about: pick || !m.reason || m.reason === 'upgrade' || m.reason === 'return' ? '' : proto ? from.proto : said(from),
  };
}

// today (0), yesterday (1) or any other day (2), by the calendar: a day may have 23 or 25 hours
export function dayOf(unix: number, now: number): 0 | 1 | 2 {
  const day = (d: Date) => d.toDateString(), its = day(new Date(unix * 1000)), at = new Date(now * 1000);
  return its === day(at) ? 0 : its === day(new Date(at.getFullYear(), at.getMonth(), at.getDate() - 1)) ? 1 : 2;
}

// own: the service made it, so it may be folded; now: the VPN goes through this path at this moment
export type Row = Step & { n: number; unix: number; reason: string; own: boolean; now: boolean; flag: string };
// rows: one, or a run of moves that is folded into one line; when: '' is any other day
export type Day = { unix: number; when: 'today' | 'yesterday' | ''; rows: Row[][] };

const GAP = 30 * 60, MANY = 3;

// used: the id of the path the VPN is on, '' when it is on none
export function daysOf(moves: Move[], end: (p: MovePath) => End, now: number, used: string): Day[] {
  const days: Day[] = [];
  let last = '';
  [...moves].sort((a, b) => b.n - a.n).forEach((m, i) => {
    const to = end(m.to), row: Row = { ...stepOf(m, end(m.from), to), n: m.n, unix: m.unix, reason: m.reason, own: m.by === 'service', now: !i && !!used && m.to.id === used, flag: to.flag };
    const its = new Date(m.unix * 1000).toDateString();
    if (its !== last) days.push({ unix: m.unix, when: (['today', 'yesterday', ''] as const)[dayOf(m.unix, now)], rows: [] });
    last = its;
    const runs = days[days.length - 1].rows, run = runs[runs.length - 1], next = run?.[run.length - 1];
    if (next?.own && row.own && Math.abs(next.unix - row.unix) <= GAP) run.push(row); else runs.push([row]);
  });
  for (const d of days) d.rows = d.rows.flatMap((run) => (run.length >= MANY ? [run] : run.map((row) => [row])));
  return days;
}

// Nothing has moved: since when that is known. `since_unix` stops at 7 days ago; it is asked a moment before it is read
export const quietFor = (since: number, now: number): 'week' | 'day' | 'today' =>
  now - since >= 7 * 86400 - 60 ? 'week' : new Date(since * 1000).toDateString() === new Date(now * 1000).toDateString() ? 'today' : 'day';
