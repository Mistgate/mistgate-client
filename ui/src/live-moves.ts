// "Server changes" on the real service: the third tab of Diagnostics (history.get), and the one line about the last move
// that Home and the notification say. moves.ts tells what a move was, the words are in live-i18n.ts; here are the names.
import { invoke } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import type { DCLogic } from './dc';
import { nodesOf, PROTO, sufOf, wlFlag, wlName, wlOf, type Server, type Sub, type Switched } from './live';
import { words } from './live-i18n';
import { daysOf, quietFor, stepOf, type End, type History, type MovePath, type Row, type Step } from './moves';

const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
const protoOf = (p: string) => PROTO[p]?.[2] ?? p;
type Place = Omit<End, 'was' | 'proto'>;

// ---- a server in a sentence: its city where that is enough to tell it, else as Home's list names it. Two that would still
// be called the same are numbered down the list, as Home numbers the servers of one country.
const long = (n: ReturnType<typeof nodesOf>[number]) => n.name + sufOf(n) + (n.via ? ' · ' + n.via : '');
const built = new WeakMap<Server[], { lang: string; places: Map<string, Place> }>(); // the list is the same array until the service sends another
export function placesOf(servers: Server[]): Map<string, Place> {
  const lang = document.documentElement.lang, had = built.get(servers);
  if (had?.lang === lang) return had.places;
  const nodes = nodesOf(servers), places = new Map<string, Place>(), seen = new Map<string, number>();
  const cityOf = (n: (typeof nodes)[number]) => (n.entries[0].s.node ? n.entries[0].s.city ?? '' : '');
  for (const n of nodes) {
    const city = cityOf(n), name = city && nodes.filter((x) => cityOf(x) === city).length === 1 ? city : long(n);
    const k = (seen.get(name) ?? 0) + 1;
    seen.set(name, k);
    for (const e of n.entries) places.set(e.s.id, { key: n.key, name: k > 1 ? `${name} ${k}` : name, flag: n.flag });
  }
  // the channel for allowlists may be of a country the list has too: its purpose tells it
  const kind = words().wl[0];
  for (const x of wlOf(servers)) places.set(x.id, { key: 'wl|' + x.id, name: `${wlName(x)} · ${kind.charAt(0).toLocaleLowerCase(words().locale) + kind.slice(1)}`, flag: wlFlag(x) });
  built.set(servers, { lang, places });
  return places;
}
// a name the history or the status has kept, cleaned as the list cleans it
const cleaned = (name: string, protocol: string) => { const [n] = nodesOf([{ id: '', name, protocol }]); return n ? long(n) : name; };
function endOf(p: Omit<MovePath, 'sub'> & { sub?: string }, servers: Server[]): End {
  const was = cleaned(p.name, p.protocol);
  return { ...(placesOf(servers).get(p.id) ?? { key: '', name: was, flag: '' }), was, proto: protoOf(p.protocol), sub: p.sub };
}

// ---- the words of a move. A line begins with a capital; a name stays as it is
const cap = (text: string) => text.charAt(0).toLocaleUpperCase(words().locale) + text.slice(1);
const whyOf = (s: Step, reason: string) => {
  const w = words().mv;
  return reason === 'upgrade' || reason === 'return' ? w[reason] : s.about ? (Object.hasOwn(w.why, reason) ? w.why[reason] : w.why.other)[s.proto ? 1 : 0] : '';
};
const put = (text: string, name: string) => text.replace('{n}', () => name);
const split = (text: string, name: string) => { const [a, b] = text.split('{n}'); return b === undefined ? [a, '', ''] : [a, name, b]; };

// The last move Auto made by itself (Status.switched), in one line, and its parts for the notification.
export function switchLine(s: { server: string; server_id?: string; protocol: string; switched?: Switched }, subs: Sub[]) {
  const w = words(), x = s.switched!, servers = subs.find((u) => u.servers.some((e) => e.id === s.server_id))?.servers ?? [];
  const to = endOf({ id: s.server_id ?? '', name: s.server, protocol: s.protocol }, servers);
  // the status names the path it left and does not give its id: when servers of several places have the name, the name is all there is
  const like = servers.filter((e) => e.name === x.from_server && e.protocol === x.from_protocol && e.id !== s.server_id);
  const one = new Set(like.map((e) => placesOf(servers).get(e.id)?.key)).size === 1;
  const step = stepOf({ reason: x.reason || 'other', by: 'service', auto: true }, endOf({ id: one ? like[0].id : '', name: x.from_server, protocol: x.from_protocol }, servers), to);
  const said = whyOf(step, x.reason), why = step.about ? said : said.charAt(0).toLocaleLowerCase(w.locale) + said.slice(1), day = (unix: number) => new Date(unix * 1000).toDateString(), now = new Date();
  const ago = day(x.unix) === now.toDateString() ? 0 : day(x.unix) === new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1).toDateString() ? 1 : 2;
  const when = w.mv.when[ago].replace('{t}', w.time(x.unix)).replace('{d}', w.date(x.unix).replace(/ /g, '\u00a0'));
  const line = w.mv.home[step.kind === 'proto' || step.kind === 'path' ? step.kind : 'to'];
  return { kind: step.kind, name: step.name, why: put(cap(why), step.about), text: line.replace(/\{[nwy]\}/g, (k) => ({ '{n}': step.name, '{w}': when, '{y}': put(why, step.about) })[k]!) };
}

// ---- the tab
type Status = { state: string; route?: string; server_id?: string; since_unix?: number };
const SLOW = 333; // ms: a shorter wait shows nothing, not a flash of a sketch
let has: boolean | undefined; // whether the service knows the method: an older one does not, and there is no tab then

export function liveMoves(Base: typeof DCLogic): typeof DCLogic {
  return class LiveMoves extends (Base as any) {
    book: { history: History; subs: Sub[] } | null = null; // the list of servers is asked for together with the history
    failed = false;
    slow = false;
    wait = 0;
    asked = 0;
    conn = '';
    fresh = ''; // the day the history on the screen was read; '' after a failure
    clock = 0;
    quiet = ''; // how the empty list on the screen says since when: it changes with the hours
    runs = new Map<number, string>(); // the name of the run a move was drawn in: it stays when the run grows, and when its oldest move is a week old and goes
    unfolded = new Set<number>(); // the moves of the runs that are open, by `n`: a run that grows stays open
    tab(): string { return this.state?.tab || this.props?.tab || 'res'; }

    mounted() {
      super.mounted();
      this.off.push(listen('mg://subs', () => this.read()), listen<{ up: boolean }>('mg://service', (e) => { if (e.payload.up) this.read(); }));
      // Home's line about a move led here
      try { if (sessionStorage.getItem('mg.tab') === 'mv') this.setState({ tab: 'mv' }); sessionStorage.removeItem('mg.tab'); } catch { /* the tab is there to press */ }
      this.clock = window.setInterval(() => { if (this.tab() === 'mv' && this.book && !this.wait && this.past(this.book.history)) this.read(); }, 60_000);
      this.read();
    }
    // what is on the screen may be old: "Today" is over, the oldest move is more than a week old, a week has passed without a
    // move, or the last reading failed
    past({ moves, since_unix }: History) {
      const now = Date.now() / 1000;
      return this.fresh !== new Date().toDateString() || (moves.length ? moves.some((m) => m.unix < now - 7 * 86400) : quietFor(since_unix, now) !== this.quiet);
    }
    componentWillUnmount() {
      this.asked++; // an answer that is still on its way finds nobody
      clearTimeout(this.wait);
      clearInterval(this.clock);
      held = false;
      super.componentWillUnmount();
    }
    // the service notes a move before it says "connected" with the new path
    status(s: Status) {
      super.status(s);
      const conn = s.state === 'connected' && s.route !== 'bypass' ? `${s.server_id} ${s.since_unix}` : '';
      if (conn && conn !== this.conn) this.read();
      this.conn = conn;
    }
    read() {
      const mine = ++this.asked, today = new Date().toDateString(); // only the answer to the last question counts, and it is of the day of the question
      this.wait ||= window.setTimeout(() => { this.slow = true; this.forceUpdate(); }, SLOW);
      const done = (then?: () => void) => { clearTimeout(this.wait); this.wait = 0; this.slow = false; this.forceUpdate(then); };
      Promise.all([rpc<History>('history.get'), rpc<{ subs: Sub[] }>('subs.list')]).then(([history, { subs }]) => {
        if (mine !== this.asked) return;
        has = true;
        const back = keepPlace();
        this.book = { history, subs };
        this.fresh = today;
        const here = new Set(history.moves.map((m) => m.n));
        for (const known of [this.runs, this.unfolded]) for (const n of known.keys()) if (!here.has(n)) known.delete(n);
        done(() => { back(); keepFocus(); });
      }, (err) => {
        if (mine !== this.asked) return;
        has = err?.code !== 'unknown_method';
        this.failed = true; // what is on the screen already stays there, and is asked for again in a minute
        this.fresh = '';
        if (!has && this.tab() === 'mv') this.setState({ tab: 'res' });
        done(keepFocus);
      });
    }
    renderVals() {
      const v = super.renderVals(), w = words(), W = w.mv, on = this.tab() === 'mv', book = this.book;
      const now = Date.now() / 1000, since = book?.history.since_unix ?? 0, any = !!book?.history.moves.length;
      const quiet = on && book && !any ? quietFor(since, now) : 'week';
      this.quiet = quiet;
      v.mv = {
        has: has ?? (on || this.slow), on, // not known yet: an older service refuses at once
        list: any, days: [], disk: book?.history.kept === 'disk', load: !book && this.slow, err: !book && this.failed && !this.slow, empty: !!book && !any,
        emptyT: quiet === 'week' ? W.week : quiet === 'day' ? W.since(w.date(since)) : W.sinceTime.replace('{t}', w.time(since)),
        retry: () => { held = true; this.read(); },
        // the check of this screen, with its results in view
        check: () => { held = true; if (this.state?.ck !== 'run') v.start(); this.setState({ tab: 'res' }, keepFocus); },
      };
      v.tPick.mv = () => { this.setState({ tab: 'mv' }); this.read(); };
      if (!on || !any) return v;

      const list = (p: MovePath) => book!.subs.find((u) => u.id === p.sub)?.servers ?? NONE;
      const row = (r: Row) => {
        const [t0, tn, t1] = split(W[r.kind], r.name), why = cap(whyOf(r, r.reason)), [w0, wn, w1] = split(why, r.about);
        return { one: true, many: false, n: r.n, at: w.time(r.unix), f: r.flag, nC: r.kind !== 'pick' && r.proto ? 'pr' : r.flag ? '' : 'gb', nowC: r.now ? '' : 'hide', t: t0 + tn + t1, t0, tn, t1, w: w0 + wn + w1, w0, wn, w1, wC: why ? '' : 'hide' };
      };
      v.mv.days = daysOf(book!.history.moves, (p) => endOf(p, list(p)), now, this.serverId).map((d) => ({
        t: d.when ? W[d.when] : w.date(d.unix),
        rows: d.rows.map((run) => {
          if (run.length === 1) return row(run[0]);
          const name = run.map((r) => this.runs.get(r.n)).find(Boolean) ?? `g${run[run.length - 1].n}`; // not the number of its last row: keepPlace finds each by its own
          for (const r of run) this.runs.set(r.n, name);
          const open = run.some((r) => this.unfolded.has(r.n)), times = run.map((r) => r.unix);
          return {
            one: false, many: true, n: name,
            whyC: run.some((r) => r.about) ? '' : 'hide', // a bad connection is said of moves away from what failed, not of moves to a quicker path
            k: run.length, open, c: open ? 'open' : '', x: open ? 'true' : 'false', sub: open ? run.map(row) : [],
            t: W.many(run.length, w.time(Math.min(...times)), w.time(Math.max(...times)), run.every((r) => !r.same)),
            tog: () => { for (const r of run) if (open) this.unfolded.delete(r.n); else this.unfolded.add(r.n); this.forceUpdate(); },
          };
        }),
      }));
      return v;
    }
  } as unknown as typeof DCLogic;
}
const NONE: Server[] = [];

// A row comes in above the ones that are being read: they stay where they are on the screen, and so does the focus. (The
// list's elements are used again for other rows, so the browser cannot do it.)
function keepPlace(): () => void {
  const box = document.querySelector('.mvs');
  if (!box) return () => {};
  const rows = () => [...box.querySelectorAll<HTMLElement>('[data-n]')], top = box.getBoundingClientRect().top;
  // the first row that begins in view; else the innermost one that is seen: a run of moves is a row with rows in it
  const first = box.scrollTop ? rows().find((r) => r.getBoundingClientRect().top >= top) ?? rows().filter((r) => r.getBoundingClientRect().bottom > top).pop() : undefined, was = first?.getBoundingClientRect().top ?? 0, n = first?.dataset.n;
  const button = document.activeElement?.closest<HTMLElement>('.mv-gr button'), its = button?.closest<HTMLElement>('.mv-gr')?.dataset.n, cls = button?.classList[0];
  return () => {
    const same = n && rows().find((r) => r.dataset.n === n);
    if (same) box.scrollTop += same.getBoundingClientRect().top - was;
    // a run that is a run no more has no button: the open tab has the focus then
    if (button) (rows().find((r) => r.dataset.n === its)?.querySelector<HTMLElement>('button.' + cls) ?? openTab())?.focus({ preventScroll: true });
  };
}
const openTab = () => document.querySelector<HTMLElement>('.dg-r [role=tab][aria-selected=true]');
// "Try again" and "Check network" go away when they are pressed: the focus goes to the open tab, not to the page
let held = false;
function keepFocus() {
  if (held && document.activeElement === document.body) openTab()?.focus({ preventScroll: true });
  held = false;
}
