// The Bypass screens on the real service: Home of the mode ("Bypass") and its Routes ("RoutesBypass").
// As elsewhere, the design's logic stays as generated. These subclasses put the service's state (`bypass.get` and the
// event `bypass`, docs/ipc.md) into it: what the design computes from its sample (`mode()`, `data()`, `cat()`,
// `parts()`) is answered from the service, and its own code then words every row. The words are the design's: where a
// real number or time goes in, the design's sample text is read once (in the window's language) and the number is
// put in its place. What the service has no data for is not shown (shell.css), and what the design has no state
// for is the nearest one of its own, listed for the designer where it is used (D1-D8 of the plan).
import type { DCLogic } from './dc';
import { DOTS, fill, hidden, invoke, listen, mask, own, valueOf } from './live-hide';
import { words } from './live-i18n';
import { answered, onService, serviceDown, serviceSaid } from './fix-service';
import { once, order, withStrip, type Portal } from './live-portal';
import { siteNames } from './live-routes';
import { asks, disconnectVPN, noteAsk } from './asks';
import { pillHint, pref } from './live-settings';
import { bypassFailed, bypassWhy, downOf } from './why';

type Part = { id: string; outcome: string; strategy?: number; at_unix?: number; checking?: boolean };
type Svc = { id: string; on: boolean; parts: Part[] };
type SiteState = { site: string; outcome: string; strategy?: number; at_unix?: number; checking?: boolean };
type Catalog = { categories: string[]; services: { id: string; name: string; icon: string; categories: string[]; ways: boolean }[] };
export type BypassState = {
  active: boolean; set: { seq: number; date_unix: number }; network: { kind: string; known: boolean; changed_unix: number }; allowlist: boolean;
  check: { running: boolean; first: boolean; done: number; total: number; last_unix: number };
  services: Svc[]; sites: SiteState[]; catalog?: Catalog; // the catalogue comes with `bypass.get` only
};
type Sel = { collections: string[]; sites: string[] };
type Routes = { rules?: { bypass?: Sel; direct: Sel & { apps?: string[] } } };
type Status = { state: string; error?: string; route?: string; portal?: Portal };

const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });

// ---- what the service says: one copy for the window, the screens draw from it
const S = { b: null as BypassState | null, cat: null as Catalog | null, st: null as Status | null, mode: '', routes: null as Routes | null, subs: 0, down: false, refused: '' }; // refused: `moment` when the service did not take the last press
const watchers = new Set<() => void>();
const bump = () => watchers.forEach((f) => f());
// The window is told too, so the icon asks until the service answers again: no event may tell of it. That it has answered anybody
// since the call began is newer than a call that got no answer
const lost = (e: any, since?: number) => {
  if (downOf(e) && serviceSaid(e.code, hear, since)) { S.down = true; bump(); return true; }
};
const hear = (code: string) => { if (code) S.down = true; else loadAll(); bump(); };
const put = (b: BypassState) => { if (b.catalog) S.cat = b.catalog; S.b = b; bump(); }; // whether the bypass is on is for the status to say: until it does, the service is as silent as it was
const putRoutes = (r: Routes) => { S.routes = r; bump(); };
const load = <T>(method: string, took: (x: T) => void, fresh = () => true) => {
  const since = answered();
  return rpc<T>(method).then((x) => { if (fresh()) took(x); }, (e) => { if (fresh()) lost(e, since); });
};
const loadBypass = () => load<BypassState>('bypass.get', put);
const said = order();
const told = (s: Status) => { S.st = s; S.down = false; serviceSaid('', hear); bump(); }; // drawn last: not while the silence is still known
const askStatus = () => {
  const fresh = said.ask(), since = answered();
  rpc<Status>('status').then((s) => { if (fresh()) told(s); }, (e) => {
    if (fresh() && !lost(e, since) && downOf(e)) askStatus(); // the service has answered others meanwhile: this page would stay silent for good
  });
};
const loadAll = () => {
  void loadBypass();
  askStatus();
  void load<{ mode?: string }>('settings.get', (s) => { S.mode = s.mode ?? ''; bump(); });
  void load<Routes>('routes.get', putRoutes);
  void load<{ subs: unknown[] }>('subs.list', (r) => { S.subs = r.subs.length; bump(); });
};
let started = false;
function start() {
  if (started) return;
  started = true;
  S.down = serviceDown(); // and stays so until the state is told
  onService(hear);
  void listen<BypassState>('mg://bypass', (e) => put(e.payload));
  void listen<Status>('mg://status', (e) => { said.heard(); told(e.payload); });
  void listen<{ up: boolean }>('mg://service', (e) => { if (e.payload.up) loadAll(); else { said.heard(); S.down = true; bump(); } }); // an answer from before it stopped is old
  void listen<{ mode?: string }>('mg://settings', (e) => { S.mode = e.payload.mode ?? S.mode; bump(); });
  // the rules changed: which services are on is the service's to say
  void listen<Routes>('mg://routes', (e) => { putRoutes(e.payload); void loadBypass(); });
  void listen<{ subs: unknown[] }>('mg://subs', (e) => { S.subs = e.payload.subs.length; bump(); });
  loadAll();
}

const silent = () => S.down || serviceDown();

// The design's states of the mode. A failed start is `off` with words of its own (`failed`).
function phase(): 'off' | 'start' | 'probe' | 'on' | 're' | 'err' {
  const st = S.st?.state;
  if (silent()) return 'err'; // the service's silence, and only that: its words are not the design's (SILENT in screens/index.ts)
  if ((S.mode === 'bypass' || S.st?.route === 'bypass') && (st === 'connecting' || st === 'reconnecting')) return 'start';
  if (st === 'connected' && S.st?.route === 'bypass') return S.b?.check.running ? (S.b.check.first ? 'probe' : 're') : 'on';
  return 'off';
}
// it is another one once the service has another state to tell, or something else was asked for, here or in the tray
const stateNow = () => { const s = S.st as (Status & { since_unix?: number }) | null; return [s?.state, s?.since_unix, s?.route, s?.error].join('|'); };
const moment = () => asks() + '|' + stateNow();
let trying = false;
const refused = () => S.refused === moment();
const failed = () => phase() === 'off' && (refused() || bypassFailed(S.st));
const running = () => ['on', 'probe', 're'].includes(phase());

// The power button. The first time, the services that have ways are chosen for the person (an empty screen would
// show nothing to open), and the choice is theirs from then on. The setting `mode` stays `bypass` after switching off,
// so that the start with Windows brings the bypass up again. The tray's button and the hotkey do the same after a failure.
// may: as of connectVPN
export async function connectBypass(may = () => true) {
  const from = asks();
  const routes = S.routes ?? await rpc<Routes>('routes.get');
  const cat = S.cat ?? (await rpc<BypassState>('bypass.get')).catalog;
  if (asks() !== from) return null; // something else was asked for meanwhile, and that holds
  const have = routes.rules?.bypass?.collections ?? [];
  if (!have.some((c) => c.startsWith('service:')) && !pref.get('bp.seeded')) {
    const ids = (cat?.services ?? []).filter((s) => s.ways).map((s) => 'service:' + s.id);
    if (ids.length) { pref.set('bp.seeded', '1'); await rpc('routes.set', { bypass: { collections: [...ids, ...have] } }); }
  }
  if (asks() !== from || !may()) return null;
  noteAsk(); // whatever was asked for before is not to be switched off now
  const ours = asks();
  if (S.mode !== 'bypass') await rpc('settings.set', { mode: 'bypass' }); // a VPN that is on is taken down by the service itself
  if (asks() !== ours) return null;
  if (!['connected', 'connecting', 'reconnecting'].includes(S.st?.state ?? '')) return rpc<Status>('connect', {});
  return S.st;
}

// ---- the design's words, read from its own samples once per screen class
type P = { n: string; o: string; m: string; chk: boolean; froze: boolean; at: number }; // a part as the design's `data()` has it; whether it is still being checked, whether its download freezes, its place
type Sample = {
  parts: Record<string, { n: string }[]>; tone: Record<string, string>; cats: [string, string, string][];
  meta: string; old: string; now: string; // "method 4", "2 min ago", "just now"
  net: { home: any; mobile: any }; rows: Record<string, any>; // the rows of the sites, by the design's code
};
const samples = new WeakMap<object, Sample>();
function sampleOf(Base: any): Sample {
  let s = samples.get(Base);
  if (s) return s;
  const vals = (state: object) => { const l = new Base({}); l.state = state; return l.renderVals(); };
  const ctx = { net: () => 'home', tg: () => true };
  const home: any[] = Base.prototype.data ? Base.prototype.data.call(ctx) : [];
  const cat = Base.prototype.cat ? Base.prototype.cat.call(ctx) : null;
  const parts = Object.fromEntries(home.length ? home.map((d) => [d.id, d.parts]) : ['yt', 'dc', 'tg', 'wa'].map((id) => [id, Base.prototype.parts.call(ctx, id)]));
  const tone = Object.fromEntries(home.length ? home.map((d) => [d.id, d.tone]) : Object.entries(cat.S).map(([id, x]: [string, any]) => [id, x[2]]));
  // "2 min ago" and "just now" are the two tails of the design's line, the way the line is worded
  const a: string = vals({ mode: 'on' }).reS, b: string = vals({ mode: 'on', fresh: true }).reS;
  let i = 0;
  while (i < a.length && a[i] === b[i]) i++;
  const on = vals({ mode: 'on', net: 'home' }), mob = vals({ mode: 'on', net: 'mobile' }), off = vals({ mode: 'off' });
  s = {
    parts, tone, cats: cat?.C ?? [], meta: parts.yt[0].m, old: a.slice(i), now: b.slice(i), net: { home: on.net, mobile: mob.net },
    rows: { self: on.sites[0], by: on.sites[1], ip: on.sites[2], wl: mob.sites[0], none: off.sites[0] },
  };
  samples.set(Base, s);
  return s;
}

// "just now" as the design says it, or how long ago in the window's language
function since(sm: Sample, unix: number) {
  const mins = Math.floor((Date.now() / 1000 - unix) / 60);
  if (!unix || mins < 1) return sm.now;
  const f = new Intl.RelativeTimeFormat(words().locale, { style: 'short', numeric: 'auto' });
  return mins < 60 ? f.format(-mins, 'minute') : mins < 1440 ? f.format(-Math.floor(mins / 60), 'hour') : f.format(-Math.floor(mins / 1440), 'day');
}
// the newest time the service knows: this run's check, or else the newest result kept from before
const lastAt = (b: BypassState | null) => !b ? 0 : b.check.last_unix || Math.max(0, ...b.services.flatMap((s) => s.parts.map((p) => p.at_unix ?? 0)), ...b.sites.map((s) => s.at_unix ?? 0));
const dateOf = (unix: number) => new Date(unix * 1000).toLocaleDateString(words().locale, { day: 'numeric', month: 'short' });

// outcome → the design's code (`OT`/`OC` of its logic). `unsupported` has none: the part is not shown (D4). `stalls` (it opens
// and the download freezes) is drawn as "no options left" with words of its own (`stalls` of live-i18n.ts).
const CODE: Record<string, string> = { bypass: 'by', self: 'self', address_closed: 'ip', no_address: 'ip', allowlist: 'wl', exhausted: 'ex', stalls: 'ex', unchecked: 'none', quic_off: 'tcp' };
// the parts of the design's samples, in the order the design lists them (their names are its words)
const PART_AT: Record<string, string[]> = { yt: ['site', 'video', 'quic'], dc: ['chat', 'voice'], tg: ['messages', 'calls'], wa: ['service'] };

// The design judges a service by its first part. When that one is not closed and the download of another freezes, the frozen
// one goes first, so that the whole service is marked (YouTube opens, its video does not play); `drawn` puts the rows back.
function partsOf(sm: Sample, svc: Svc): P[] {
  const all = svc.parts.filter((p) => p.outcome !== 'unsupported').map((p, i) => {
    const at = PART_AT[svc.id]?.indexOf(p.id) ?? -1;
    return {
      n: (at >= 0 && sm.parts[svc.id]?.[at]?.n) || sm.parts.wa[0].n, // a part the design has no name for is its one "Service"
      o: CODE[p.outcome] ?? 'none', m: p.outcome === 'bypass' && p.strategy ? sm.meta.replace(/\d+/, String(p.strategy)) : '', chk: !!p.checking, froze: p.outcome === 'stalls', at: i,
    };
  });
  const first = all.length && ['ip', 'wl', 'ex'].includes(all[0].o) ? undefined : all.find((p) => p.froze);
  return first ? [first, ...all.filter((p) => p !== first)] : all;
}
// the rows of the parts in their own order, a frozen one in its words (`p-bad`: its result is what is shown, not "checking" or "off")
const drawn = (rows: any[], all: P[]) => rows.map((r, i) => ({ r: all[i]?.froze && /p-bad/.test(r.c) ? { ...r, o: words().stalls[0] } : r, at: all[i]?.at ?? i }))
  .sort((a, b) => a.at - b.at).map((x) => x.r);
const capital = (s: string) => s[0].toLocaleUpperCase(words().locale) + s.slice(1); // as the design words a tile of Routes
const frozenNote = () => ({ hasNote: true, noteC: '', noteI: 'prohibition', noteT: words().stalls[2] });
// the parts that are ready, counted from the first: the design walks its parts in order, the service checks several at once
const readyN = (all: P[]) => { const i = all.findIndex((p) => p.chk); return i < 0 ? all.length : i; };
// For that walk the services with nothing left to check go first: the service works on the parts that freeze last, wherever
// they stand, and all after such a part would be drawn as being checked until the end.
const readyFirst = <T>(all: T[], parts: (x: T) => P[]) => [...all.filter((x) => !parts(x).some((p) => p.chk)), ...all.filter((x) => parts(x).some((p) => p.chk))];
// A service that is not ready yet can have a part that is: where the design draws it as being checked, its row is taken from
// a drawing in which nothing is. The others stay, the one that has just come with its motion.
const readyRows = (rows: any[], ready: any[] | undefined, all: P[]) => rows.map((r, i) => (ready?.[i] && all[i] && !all[i].chk && /p-(chk|re)\b/.test(r.c) ? ready[i] : r));
// "3 of 6" with the number of all the parts that are ready, not only of those the walk has passed
const counted = (text: unknown, all: P[]) => { const n = readyN(all); return n === all.length ? String(text) : String(text).replace(new RegExp(`(?<!\\d)${n}(?!\\d)`), String(all.filter((p) => !p.chk).length)); };

// A site's row in the design's words: the row the design draws for its code, with the real name, number and time.
function siteRow(sm: Sample, s: SiteState, on: boolean, at: number) {
  // "no options left", "checking" and "not checked while the bypass is on" have no row of their own (D5): the nearest are used
  const code = !on ? 'none' : CODE[s.outcome] === 'ex' ? 'ip' : (CODE[s.outcome] ?? 'none'), when = since(sm, s.at_unix || at);
  const text = (x: string) => {
    let y = x.split(sm.old).join('\u0001'); // the time, out of the way of the number
    if (code === 'by' && s.strategy) y = y.replace(/\d+/, String(s.strategy));
    return y.split('\u0001').join(when);
  };
  const [mark, line] = words().stalls;
  const r = on && s.outcome === 'stalls' ? { ...sm.rows.ip, chipT: mark, sub: line, way: capital(mark), meta: sm.rows.self.meta } : sm.rows[code];
  return { r, text, none: on && code === 'none' }; // the row's "bypass is off" would be a lie while it is on
}

// Which services a person opens this way says something about them: while personal things are hidden one that is chosen has dots and the
// one icon of all such, as on Routes, and keeps its state. Its parts tell it too ("Video", "Voice"), and so do the notes of these two
const COVER = { g: 'app-window', ic: 'app-window', tone: 'neu', name: DOTS }, TOLD = ['tg', 'dc'];
const covered = (id: string, s: any) => {
  const quic = s.parts.find((p: any) => p.code === 'tcp')?.o; // "disabled, video goes over TCP": only YouTube has it
  const state = (o: unknown) => (quic && o === quic ? words().quicOff : o);
  return {
    ...s, ...COVER, parts: s.parts.map((p: any) => ({ ...p, n: DOTS, o: state(p.o) })), sub: state(s.sub),
    ...(TOLD.includes(id) && s.noteI === 'info-circle' ? { hasNote: false } : {}),
  };
};

// ---- what both screens have: the store, the states of the design from it, the power button, the check
function withStore(Base: any) {
  return class WithStore extends (withStrip(Base) as any) {
    tick = 0;
    componentDidMount() {
      super.componentDidMount?.();
      start();
      watchers.add(this.onStore);
      this.status(silent() ? null : S.st);
      this.tick = window.setInterval(() => !document.hidden && this.forceUpdate(), 30_000); // "2 min ago" ages
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      watchers.delete(this.onStore);
      window.clearInterval(this.tick);
    }
    onStore = () => { this.status(silent() ? null : S.st); this.storeChanged(); this.forceUpdate(); };
    storeChanged() {}
    sm() { return sampleOf(Base); }
    mode() { return phase(); }
    // "only the listed sites" is drawn as the mobile network, the one the design has for it (D2)
    net() { return S.b?.allowlist ? 'mobile' : 'home'; }
    tg() { return true; } // the design's "not linked" case is for a service the bypass does not point to the client
    hasSub() { return S.subs > 0; }
    st() { return { ...super.st(), done: this.doneN() }; }
    doneN() { return 0; }
    over = false; // `settled` is drawing
    // the screen as the design draws it with the check past every part (one more than all, so that none has just come)
    settled(): any {
      if (!S.b?.check.running) return null;
      this.over = true;
      try { return super.renderVals(); } finally { this.over = false; }
    }
    toggle() {
      const m = phase();
      if (m === 'err') return;
      if (m !== 'off') return void disconnectVPN().catch(() => {});
      if (trying) return; // a press that has no answer yet: another one is the same
      trying = true;
      const since = answered(), from = asks();
      void connectBypass().catch((e) => { if (!lost(e, since) && asks() <= from + 1) { S.refused = moment(); bump(); } }).finally(() => { trying = false; }); // no event tells of it: this page does
    }
    // "Check again": the service answers with the state of the check it began, or refuses one that is not for now
    runProbe() { const since = answered(); void rpc<BypassState>('bypass.check').then(put, (e) => { lost(e, since); void loadBypass(); }); }
  };
}

// ---- Home of the mode
export function liveBypass(Base: typeof DCLogic): typeof DCLogic {
  return class LiveBypass extends (withStore(Base) as any) {
    prev = '';
    seen = -1;
    wv = 0;
    rows: { id: string; name: string; cut: boolean; parts: P[] }[] = []; // in the order of `data()`
    componentDidMount() { super.componentDidMount(); this.prev = phase(); }
    componentWillUnmount() { super.componentWillUnmount(); window.clearTimeout(this.wv); }
    // the design's motion: a pulse for each part done, and the wave when the first search ends
    storeChanged() {
      const p = phase(), c = S.b?.check.done ?? 0;
      if ((p === 'probe' || p === 're') && c !== this.seen) this._mxPulse?.(.75);
      this.seen = c;
      if (this.prev === 'probe' && p === 'on' && !S.b?.allowlist) {
        this.setState({ wave: true });
        window.clearTimeout(this.wv);
        this.wv = window.setTimeout(() => this.setState({ wave: false }), 2100);
      }
      this.prev = p;
    }
    // the services that are on, with the parts the bypass can do (a part it cannot do yet is not drawn, D4)
    data() {
      const sm = this.sm(), out: any[] = [];
      this.rows = [];
      for (const s of S.b?.services ?? []) {
        const meta = S.cat?.services.find((x) => x.id === s.id), parts = partsOf(sm, s);
        if (!s.on || !meta || !parts.length) continue;
        out.push({ id: s.id, name: meta.name, ic: meta.icon, tone: sm.tone[s.id] ?? 'neu', parts });
        this.rows.push({ id: s.id, name: meta.name, cut: s.parts.some((p) => p.outcome === 'unsupported'), parts });
      }
      this.rows = readyFirst(this.rows, (r) => r.parts);
      return readyFirst(out, (d) => d.parts);
    }
    total() { return this.data().reduce((n: number, d: any) => n + d.parts.length, 0); }
    doneN() { return this.over ? this.total() + 1 : readyN(this.data().flatMap((d: any) => d.parts)); }

    renderVals() {
      const ready = this.settled(), v = super.renderVals(), sm = this.sm(), b = S.b, at = lastAt(b), n = this.rows.length;
      const when = (x: unknown) => String(x).split(sm.old).join(since(sm, at));
      // the network: the design's Wi-Fi and mobile tiles; wired and other kinds have no tile of their own (D1)
      const kind = b?.network.kind, was = v.net.t;
      const tile: any = { ...(kind === 'mobile' ? sm.net.mobile : sm.net.home) };
      if (kind === 'ethernet' || kind === 'other') tile.t = words().ethernet;
      if (b && !b.network.known) Object.assign(tile, { s: String(sm.net.mobile.s).split(sm.old).join(since(sm, b.network.changed_unix)), newC: 'new' });
      else Object.assign(tile, { s: sm.net.home.s, newC: '' });
      if (!b) Object.assign(tile, { t: '—', s: '\u00a0' }); // not told yet: as Home draws what it does not know
      v.net = tile;
      const all = this.rows.flatMap((r) => r.parts);
      v.headS = counted(when(v.headS).replace(was, () => tile.t), all);
      v.reS = phase() === 're' ? counted(when(v.reS), all) : when(v.reS);
      v.stepN = counted(v.stepN, all);
      v.allN = n;
      v.sumN = String(v.sumN).replace(/6(?=\D*$)/, String(n)); // "3 of 6": the design's sample count
      v.setV = b?.set.date_unix ? dateOf(b.set.date_unix) : '\u00a0'; // the line's place is kept
      if (!b) v.reS = '\u00a0'; // when it was last checked is not told either
      // the service does not answer: Home says it and can start it, and the large button leads there as well
      const [t, s] = words().silent;
      v.down = { t, s, home: words().home, go: once(() => this.context('Main')) };
      if (v.isErr) Object.assign(v, { toggle: v.down.go, pressed: 'false', pwLabel: v.down.home });
      if (failed()) { // all else is as when it is off
        const w = words().bypassOff, why = bypassFailed(S.st) ? bypassWhy(S.st?.error) : ''; // a refusal has no reason of its own
        v.down = { t: w.t, s: why ? w[why] : '\u00a0', home: w.again, go: once(() => this.toggle()) }; // the reason's place is kept
        Object.assign(v, { isOff: false, isErr: true, stCls: 'bp-err cs-err' });
      }
      // "Via VPN" and "Back" are the second stage of the bypass: no action on a row yet
      v.svcs = v.svcs.map((s: any, i: number) => ({
        ...s, when: when(s.when), hasAct: false,
        // "Voice is checked on your first call" is said of a part that is not drawn
        ...(this.rows[i]?.cut && s.noteI === 'info-circle' ? { hasNote: false } : {}),
        parts: drawn(readyRows(s.parts, ready?.svcs[i]?.parts, this.rows[i]?.parts ?? []), this.rows[i]?.parts ?? []),
        ...(this.rows[i]?.parts[0].froze && s.chipC === 'bad' ? { chipT: words().stalls[0], sub: words().stalls[1], ...frozenNote() } : {}),
      }));
      const back = (b?.services ?? []).map((s) => this.rows.findIndex((r) => r.id === s.id)).filter((i) => i >= 0); // in the order of the service
      v.svcs = back.map((i) => v.svcs[i]);
      v.segs = back.map((i) => v.segs[i]);
      if (hidden()) {
        v.svcs = v.svcs.map((s: any, k: number) => ({ ...covered(this.rows[back[k]].id, s), multi: false, single: true })); // under the name, the state in place of the parts
        if (this.rows.some((r) => String(v.stepT).startsWith(r.name))) v.stepT = DOTS; // what is being checked
      }
      v.sites = (b?.sites ?? []).map((s) => {
        const { r, text, none } = siteRow(sm, s, running(), at);
        return { ...r, host: mask(s.site), sub: none ? '' : text(String(r.sub)), noAct: true, hasAct: false, go: () => {} };
      });
      v.sitesN = v.sites.length;
      return v;
    }
  } as unknown as typeof DCLogic;
}

// ---- Routes of the mode
const selFrom = (cols: string[]) => Object.fromEntries(cols.filter((c) => c.startsWith('service:')).map((c) => [c.slice(8), 1]));

export function liveRoutesBypass(Base: typeof DCLogic): typeof DCLogic {
  return class LiveRoutesBypass extends (withStore(Base) as any) {
    sent = ''; // the rules as last heard from or sent to the service
    pending = 0; // routes.set calls not answered yet
    setSeq = 0;

    componentDidMount() {
      super.componentDidMount();
      this.apply();
      document.addEventListener('click', this.onClick);
      document.addEventListener('keydown', this.onKey);
      document.addEventListener('input', this.onInput);
    }
    componentWillUnmount() {
      super.componentWillUnmount();
      document.removeEventListener('click', this.onClick);
      document.removeEventListener('keydown', this.onKey);
      document.removeEventListener('input', this.onInput);
    }
    storeChanged() { if (!this.pending) this.apply(); }

    // the catalogue as the design's own: the services that have ways, in its categories (one it does not know is not shown, D8)
    cat() {
      const sm = this.sm(), svc: Record<string, [string, string, string]> = {}, list: Record<string, string[]> = { popular: [], social: [], media: [], ai: [], games: [] };
      for (const s of S.cat?.services ?? []) {
        if (!s.ways) continue;
        svc[s.id] = [s.name, s.icon, sm.tone[s.id] ?? 'neu'];
        for (const c of s.categories) (list[c] ??= []).push(s.id);
      }
      return { S: svc, L: list, C: (sm.cats as string[][]).filter((c) => list[c[0]]?.length) };
    }
    sel() { return this.state?.sel ?? selFrom(S.routes?.rules?.bypass?.collections ?? []); }
    st() { const s = super.st(); return { ...s, cat: s.cat || this.cat().C[0]?.[0] || 'popular' }; }
    parts(id: string) {
      const svc = S.b?.services.find((s) => s.id === id), sm = this.sm();
      const parts = svc ? partsOf(sm, svc) : [];
      return parts.length ? parts : [{ n: sm.parts.wa[0].n, o: 'none', m: '', chk: false, froze: false, at: 0 }];
    }
    ids() { return readyFirst(super.ids() as string[], (id) => this.parts(id)); }
    doneN() { return this.over ? this.total() + 1 : readyN(this.ids().flatMap((id) => this.parts(id))); }

    // ---- the rules: what the service has is put into the design's state, what the person changes there is sent
    apply() {
      const r = S.routes?.rules;
      if (!r) return;
      const next = { sel: selFrom(r.bypass?.collections ?? []), bs: [...(r.bypass?.sites ?? [])], ex: [...(r.direct?.sites ?? [])] };
      this.sent = JSON.stringify(this.wanted(next));
      this.setState(next);
    }
    // the exceptions are the direct sites (`rules.direct`), which are the VPN's too; programs there are left as they are
    wanted(s: any) {
      const cats = this.cat().S, ids = Object.keys(cats).filter((k) => s.sel?.[k]);
      const keep = (S.routes?.rules?.bypass?.collections ?? []).filter((c) => !c.startsWith('service:') || !cats[c.slice(8)]); // a list the window does not draw stays
      return { bypass: { collections: [...ids.map((k) => 'service:' + k), ...keep].sort(), sites: s.bs ?? [] }, direct: { sites: s.ex ?? [] } };
    }
    componentDidUpdate(...a: unknown[]) {
      super.componentDidUpdate?.(...a);
      if (!this.state?.sel || !S.routes?.rules) return;
      const want = this.wanted(this.state), key = JSON.stringify(want);
      if (key === this.sent) return;
      this.sent = key;
      this.pending++;
      // only the answer to the newest request is shown: an older one would flip the tiles back for a moment
      const seq = ++this.setSeq, newest = (r: Routes) => { if (seq === this.setSeq) { putRoutes(r); this.apply(); void loadBypass(); } };
      void rpc<Routes>('routes.set', want).then(newest, () => rpc<Routes>('routes.get').then(newest, () => {})).finally(() => { this.pending--; });
    }

    // the plain markup of the design: the search field, "add a site" and the cross of a site
    onInput = (e: Event) => {
      const find = (e.target as Element | null)?.closest?.('.lc-s input') as HTMLInputElement | null;
      if (find) this.setState({ q: valueOf(find).trim().toLowerCase() });
    };
    onClick = (e: MouseEvent) => {
      const t = e.target as Element, rm = t.closest('.slist .site .rm');
      if (rm) {
        const i = [...(rm.closest('.slist')?.querySelectorAll('.site') ?? [])].indexOf(rm.closest('.site')!);
        if (this.state?.tab === 'sites' && i >= 0) this.setState({ bs: (this.state.bs as string[]).filter((_, k) => k !== i) });
      } else if (t.closest('.addb')) this.add(t.closest('.addrow'));
    };
    onKey = (e: KeyboardEvent) => { if (e.key === 'Enter') this.add((e.target as Element | null)?.closest?.('.addrow') ?? null); };
    add(row: Element | null) {
      const input = row?.querySelector('input'), names = siteNames(valueOf(input));
      if (!input || !names.length) return;
      fill(input, '');
      const key = this.state?.tab === 'exc' ? 'ex' : 'bs', cur: string[] = this.state?.[key] ?? [];
      this.setState({ [key]: [...cur, ...[...new Set(names)].filter((x) => !cur.includes(x)).slice(0, Math.max(0, 500 - cur.length))] }); // the service's cap
    }

    renderVals() {
      const v = super.renderVals(), sm = this.sm(), b = S.b, at = lastAt(b);
      const when = (x: unknown) => String(x).split(sm.old).join(since(sm, at));
      v.setV = b?.set.date_unix ? dateOf(b.set.date_unix) : '';
      v.reS = b ? when(v.reS) : '\u00a0';
      const quiet = silent() || !S.st, { t, m, n, mc } = v.tbs; // as the pill of the other screens (live-settings.ts): not seen, and its width stays
      if (quiet) Object.assign(v.tbs, this.pillWas, { c: 'quiet' }); else this.pillWas = { t, m, n, mc };
      v.tbs = { ...v.tbs, go: () => this.toggle(), ...(!quiet && hidden() && mc !== 'hide' ? { w: pillHint(v.tbs) } : {}) };
      const q: string = this.state?.q ?? '';
      if (q) v.tiles = v.tiles.filter((t: any) => String(t.name).toLowerCase().includes(q));
      const ids = Object.fromEntries(Object.entries(this.cat().S as Record<string, string[]>).map(([id, x]) => [x[0], id]));
      v.tiles = v.tiles.map((t: any) => (/bp-t-bad/.test(t.cls) && this.parts(ids[t.name])[0].froze ? { ...t, way: capital(words().stalls[0]) } : t));
      if (v.dt.open) {
        const cut = b?.services.find((s) => s.id === this.state?.dt)?.parts.some((p) => p.outcome === 'unsupported');
        v.dt = { ...v.dt, when: when(v.dt.when), hasAct: false, ...(cut && v.dt.noteI === 'info-circle' ? { hasNote: false } : {}) };
        const parts: P[] = this.parts(this.state?.dt);
        v.dt = { ...v.dt, parts: drawn(readyRows(v.dt.parts, this.settled()?.dt.parts, parts), parts), ...(parts[0].froze && v.dt.chipC === 'bad' ? { chipT: words().stalls[0], ...frozenNote() } : {}) };
      }
      own(Object.keys(ids)); // our catalogue, even where a program of the person's goes by the same name
      if (hidden()) {
        v.tiles = v.tiles.map((t: any) => (t.on === 'true' ? { ...t, ...COVER } : t));
        if (v.dt.open) v.dt = covered(this.state?.dt, v.dt);
      }
      // the person's sites with what the service found; an exception has no row of its own yet (D6), only the count
      v.sites = ((this.state?.bs ?? []) as string[]).map((host) => {
        const s = b?.sites.find((x) => x.site === host) ?? { site: host, outcome: 'unchecked' };
        const { r, text, none } = siteRow(sm, s, running(), at);
        return { ...r, host: mask(host), meta: none ? '' : text(String(r.meta)), way: none ? '' : r.way, wayC: none ? 'hide' : r.wayC, hasAct: false, go: () => {} };
      });
      v.sitesN = v.sites.length;
      v.excN = ((this.state?.ex ?? []) as string[]).length + (S.routes?.rules?.direct.apps?.length ?? 0);
      return v;
    }
  } as unknown as typeof DCLogic;
}
