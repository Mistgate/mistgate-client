// Diagnostics on the real service: "Check network" runs the service's check, and its verdicts are shown in the
// design's rows. The design's logic stays as generated. Its wording is reused: the sample results it carries (in
// the window's language) are read once, by position, and real numbers are put into them. Only what this build
// really checks is shown; the design's other rows (route hops, speed limits, Wi-Fi) come with their detectors.
import { clock as hhmm, named as withName, reportOff, reportState, type ReportSub } from './report';
import type { DCLogic } from './dc';
import { askMark, askOf, askSay, coverServer, flagOf, nodesOf, PROTO, sufOf, VIA, wlFlag, wlName, wlOf, type Ask, type Server } from './live';
import { asText, SNAP_MS, whyNot, type AskFor, type Snap } from './live-ask';
import { hidden, how, invoke, listen, mask, openSubPage, putText, said, valueOf } from './live-hide';
import { words } from './live-i18n';
import { once, openNet, openPage, order, portalCard, type Portal } from './live-portal';
import { liveChip, pref } from './live-settings';
import { clockSet } from './live-clock';
import { MAC } from './platform';
import { ask as askLater, cancel as cancelWork, drop, hear, onResult, start as startWork, work, type Job } from './live-what';
import { isCause, subCause, what, type Card } from './what';
import './what.css';

type Verdict = 'ok' | 'blocked' | 'down' | 'config' | 'app' | 'slow';
type Result = {
  at_unix: number; sub: string; network: { kind: string };
  servers: { id: string; name: string; protocol: string; verdict: Verdict; reason: string; rtt_ms: number }[];
  route: { verdict: string; hop: number; total: number };
  udp: { verdict: string }; nat: { verdict: string };
  dns: { verdict: string; checked: number; replaced: number; spoofed?: boolean; spoofed_domains?: { name: string; signs: string[] }[] };
  vpn?: boolean;
  foreign: { verdict: string; total: number; open: number };
  path_mtu?: { verdict: string; mtu: number; need: number; reason: string };
  freeze?: { verdict: string; targets: { name: string; bytes: number; verdict: string }[] };
  neighbours?: { kind: string; name: string; up?: boolean }[];
  clock_off_s?: number; // this PC's clock against the real time, from an hour on; ahead: above zero
  clock?: string; // ok, off, unknown; a service from before it says nothing
  // measured through the tunnel, only when the VPN was up during the check
  speed?: { verdict: string; down_mbps: number; up_mbps: number; first_mbps: number; last_mbps: number; server: string };
};
type State = { state: 'idle' | 'running' | 'done' | 'failed'; step: number; pct: number; error: string; result: Result | null; other_network?: boolean; crashes?: { unix: number[]; often?: boolean } };
type Session = { state: string; error?: string; server: string; server_id?: string; since_unix?: number; route?: string; portal?: Portal; gone?: boolean; cannot_close?: boolean; perhaps_closed?: boolean; clock_off_s?: number };
type LogEntry = { t_unix_ms: number; level: string; src?: string; msg: string };
// what a Mistgate panel says about diagnostics: it takes them, the person may send unasked, support asked for them
type DSub = ReportSub & { host: string; kind: string; error: string; servers: Server[]; debug?: { intake: boolean; unasked?: boolean; request?: Ask } };
// the design's six parts by position; this build has data for three of them
// ponytail: Timeline, Paths and Network come with the data for them
const PART: Record<number, string> = { 0: 'system', 3: 'checks', 5: 'log' };

const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
const nums = (text: string, ...values: number[]) => { let i = 0; return text.replace(/\d+/g, (d) => (i < values.length ? String(values[i++]) : d)); };
const firstSentence = (text: string) => text.match(/^.*?[.。](\s|$)/)?.[0].trim() ?? text;

// The design's own sample results, rendered by its logic without mounting it: the source of every phrase below.
function samples(Base: typeof DCLogic) {
  const of = (check: string, more = {}) => { const l: any = new (Base as any)({ check, mode: 'mg', ...more }); l.state = {}; return l.renderVals(); };
  const I = of('issues'), G = of('good');
  // DNS spoofing as the design draws it: with the VPN up, without it, and together with stub answers
  const spoof = (dns: string, vpn: string) => of('good', { dns, vpn }).netRows.find((x: any) => x.dxc === '');
  const dns: Record<string, any> = { on: spoof('spoof', 'on'), off: spoof('spoof', 'off'), bothon: spoof('both', 'on'), bothoff: spoof('both', 'off') };
  // how a verdict looks (label, glyph, colour), as the design's rows show it
  const look: Record<string, { vt: string; vi: string; vc: string }> = {};
  for (const v of [I, G]) for (const row of [...v.srvRows, ...v.netRows]) {
    if (!row.alt) look[row.v] ??= { vt: row.vt, vi: row.vi, vc: row.vc };
    row.paths.forEach((p: any, k: number) => { look[p.v] ??= { vt: row['p' + k].vt, vi: row['p' + k].vi, vc: row['p' + k].vc }; });
  }
  for (const row of Object.values(dns)) if (row) look[row.v] ??= { vt: row.vt, vi: row.vi, vc: row.vc };
  // the rows of "What to do": what was found besides the check's verdicts, and what could not be checked
  look.hit = { vt: '', vi: 'warning-circle', vc: 'sand' };
  look.mute = { vt: '', vi: 'cloud-xmark', vc: 'warn' };
  look.skip = { vt: '', vi: 'clock', vc: 'neu' };
  return { I, G, look, dns, once: of('good', { crash: 'one' }), often: of('good', { crash: 'often' }) };
}

const REASONS = ['no_answer', 'udp_no_answer', 'not_found']; // of a server that is silent
// a finding: spoofing with the VPN up is a note, "can't check" is not a verdict
const isFound = (x: { v: string }) => !['ok', 'spoofc', 'skip'].includes(x.v);

const toPrivacy = (e: MouseEvent) => { if ((e.target as Element | null)?.closest?.('.anon-l')) try { sessionStorage.setItem('mg.sec', 'priv'); } catch { /* opens on its first section */ } };

export function liveDiag(Base: typeof DCLogic): typeof DCLogic {
  let S: ReturnType<typeof samples> | null = null;
  return class LiveDiag extends (liveChip(Base) as any) {
    diag: State = { state: 'idle', step: 0, pct: 0, error: '', result: null };
    log: LogEntry[] = [];
    logFrame = 0;
    bySub = new Map<string, Server[]>();
    servers: Server[] = []; // the subscriptions' servers, to name a result row as Home names the server
    subs: DSub[] = [];
    snap: Snap | null = null;
    busy = false;
    sentId = '';
    raw: Session | null = null; // the status as the service gives it: the chip keeps the VPN's half only
    known = { diag: false, subs: false }; // what the service has answered since this screen was opened
    other = false; // the result is of another network: only diag.get says it
    crashes: State['crashes']; // of the service, in 7 days: only diag.get says it too
    heard = 0;
    reading = false;
    again = false;
    bypass = false; // the service is set to the bypass
    always = true; // the kill switch is "Always", or not known yet
    every?: ReturnType<typeof setInterval>;
    held = false; // the focus was in the card at the last press
    draw = () => this.forceUpdate();

    mounted() {
      S ??= samples(Base);
      this.off.push(
        listen<State>('mg://diag', (e) => this.applyDiag(e.payload)),
        listen('mg://status', () => this.reread()), listen('mg://settings', () => this.reread()),
        // a burst of lines draws once a frame, not once a line
        listen<LogEntry>('mg://log', (e) => {
          this.log = [...this.log.slice(-499), e.payload];
          if (this.state?.paused || this.logFrame || (this.state?.tab || this.props?.tab) !== 'log') return; // only the Log tab shows them
          this.logFrame = requestAnimationFrame(() => { this.logFrame = 0; this.forceUpdate(); });
        }),
      );
      void hear();
      this.reread();
      this.every = setInterval(this.look, 15_000); // the network may be another one now, and no event says so
      work.draw = this.draw;
      document.addEventListener('keydown', this.onEsc);
      // Home's message led here: the request's window opens at once, or not at all once the person has left this screen
      let led = false;
      try { led = !!sessionStorage.getItem('mg.ask'); sessionStorage.removeItem('mg.ask'); } catch { /* the message with its button is on the screen */ }
      const subs = (list: DSub[]) => {
        this.known.subs = true;
        this.subs = list; this.bySub = new Map(list.map((u) => [u.id, u.servers])); this.servers = list.flatMap((u) => u.servers);
        // only a panel that takes diagnostics gets the design's full variant; a link subscription has nobody to send to
        // block reports: the design's states of the switch, from the subscription's own
        const rs = reportState(this.cur());
        this.setState({ md: this.cur()?.debug?.intake ? 'mg' : 'basic', anonK: !rs.can ? 'old' : !rs.on ? 'off' : rs.at ? 'on' : 'fresh' });
        if (led) { led = false; this.openAsk(); }
      };
      const lists = order(); // an answer that an event has overtaken is of before
      this.off.push(listen<{ subs: DSub[] }>('mg://subs', (e) => { lists.heard(); subs(e.payload.subs); }));
      const ask = () => {
        const newest = lists.ask();
        rpc<{ subs: DSub[] }>('subs.list').then((r) => { if (newest()) subs(r.subs); }, () => {});
        rpc<{ entries: LogEntry[] }>('log.get').then((r) => { this.log = r.entries; this.forceUpdate(); }, () => {});
      };
      this.comeback = () => { this.reread(true); ask(); }; // the service may have crashed: its check is gone, and no event says so
      ask();
      document.addEventListener('click', this.onShow);
      // "What's sent" leads to Settings: say which section it means (the design's link names the screen only)
      document.addEventListener('click', toPrivacy, true);
      // until the subscriptions are read: the design's "basic" variant, block reports not offered. Until the service has told of its
      // check: none, not the design's sample of one
      this.setState({ md: 'basic', anonK: 'old', rep: 'closed', ck: 'idle' });
    }
    // "Checked 2 min ago" is plain markup in the design: say when this result was made
    componentDidUpdate() {
      super.componentDidUpdate?.();
      const at = this.diag.result?.at_unix;
      const line = document.querySelector('.ck-meta > span');
      const text = line && [...line.childNodes].find((n) => n.nodeType === Node.TEXT_NODE);
      if (text && at && text.nodeValue !== words().time(at)) text.nodeValue = words().time(at);
      this.paintHelp();
      this.keepFocus();
    }
    status(s: Session) {
      // an error that comes while the screen is open: its time is now, whatever since_unix says
      if (this.raw && s.error && (s.error !== this.raw.error || s.state !== this.raw.state)) work.failed = Date.now() / 1000;
      this.raw = s; super.status(s);
    }
    look = () => { if (!document.hidden) this.reread(); };
    // the answer is older than an event that came while it was awaited: then the event is what is true, but for the crashes, which it does not tell
    reread(back = false) {
      if (this.diag.state === 'running' && !back) return;
      if (this.reading) { this.again = true; return; }
      this.reading = true;
      const heard = this.heard;
      rpc<{ mode?: string; kill_switch?: string }>('settings.get').then((s) => {
        const bypass = !MAC && s.mode === 'bypass', always = s.kill_switch === 'always';
        if (this.bypass !== bypass || this.always !== always) { Object.assign(this, { bypass, always }); this.forceUpdate(); }
      }, () => {});
      const done = () => { this.reading = false; if (this.again) { this.again = false; this.reread(true); } };
      rpc<State>('diag.get').then((s) => { if (heard === this.heard) this.applyDiag(s, true); else { this.crashes = s.crashes; this.forceUpdate(); } done(); }, done);
    }
    // Esc is the card's "Cancel" while it checks, unless a window is open over the screen
    onEsc = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || work.job?.phase !== 'checking' || document.querySelector('.sheet')) return;
      this.held = true;
      cancelWork();
    };
    // the pressed button is gone with its card: the focus goes to what took the place, and is not lost to the page
    keepFocus() {
      if (!this.held) return;
      const at = document.activeElement;
      if (at && at !== document.body) { this.held = !!at.closest('.ck'); return; }
      document.querySelector<HTMLElement>('.wd .wd-go, .wd .wd-f > button:not(.hide), .ck .cta, .ck button')?.focus({ preventScroll: true });
    }
    componentWillUnmount() {
      document.removeEventListener('click', this.onShow);
      document.removeEventListener('keydown', this.onEsc);
      clearInterval(this.every);
      if (work.draw === this.draw) work.draw = () => {};
      super.componentWillUnmount();
    }

    // ---- "Ask your admin for help": the service makes the lines, the person can read them, then they are sent
    cur() { return this.subs.find((u) => u.id === pref.get('sub')) ?? this.subs[0]; }
    // support's open request for this PC, if any
    ask() { return askOf(this.cur()); }
    openAsk = () => {
      const u = this.cur(), q = this.ask();
      if (u && q) this.setState({ askFor: { q, sub: u.id, host: u.host || u.name, ini: (u.name.trim()[0] ?? '?').toUpperCase() } satisfies AskFor });
      else this.forceUpdate(); // its time ran out while it was on the screen
    };
    want() {
      const poff = this.state?.poff ?? {};
      const note = valueOf(document.querySelector<HTMLTextAreaElement>('.sheet .ta textarea')).trim().slice(0, 1000);
      const q = this.ask();
      return { sub: this.cur()?.id ?? '', parts: Object.keys(PART).filter((i) => !poff[i]).map((i) => PART[Number(i)]), note, ...(q ? { request: q.id } : {}) };
    }
    // the lines for what is ticked now; made again only when the choice or the note changed (the service keeps them 10 min)
    async take() {
      const want = this.want(), key = JSON.stringify(want);
      if (this.snap?.key === key && Date.now() - this.snap.at < SNAP_MS) return this.snap;
      this.snap = null; // a preview that fails must not leave the old lines on the screen
      const r = await rpc<Omit<Snap, 'key' | 'at'>>('debug.preview', want);
      return (this.snap = { ...r, key, at: Date.now() });
    }
    resize = () => void this.take().then(() => this.forceUpdate(), () => this.forceUpdate());
    // the lines the person has on the screen right now, if they are still what is ticked
    seen() { return this.state?.showC && this.snap?.key === JSON.stringify(this.want()) && Date.now() - this.snap.at < SNAP_MS ? this.snap : null; }
    async send() {
      if (this.busy) return;
      this.busy = true;
      this.setState({ dbgErr: '' });
      const w = words().dbg;
      try {
        // Only what was shown goes out. Anything else (never opened, the note changed since) is shown first, and the
        // next press sends it.
        const snap = this.seen();
        if (!snap) {
          await this.take();
          this.setState({ showC: true, dbgErr: w.look });
          return;
        }
        const q: string | undefined = JSON.parse(snap.key).request; // the one these lines answer: another may come meanwhile
        const r = await rpc<{ ok: boolean; id?: string; code?: string; retry_s?: number }>('debug.send', { id: snap.id });
        if (r.ok) {
          if (q) askMark('ask.done', q);
          this.sentId = r.id ?? '';
          this.snap = null;
          this.setState({ rep: 'sent', copied: false, showC: false });
        } else {
          if (r.code === 'expired') this.snap = null;
          if (r.code === 'no_request' && q) askMark('ask.done', q);
          this.setState({ dbgErr: whyNot(r, w.fail) });
        }
      } catch {
        this.setState({ dbgErr: w.fail });
      } finally {
        this.busy = false;
      }
    }
    // "Show contents" is plain markup in the design
    onShow = (e: MouseEvent) => {
      if (!(e.target as Element | null)?.closest?.('.sheet .lnk2')) return;
      this.setState({ showC: !this.state?.showC });
      this.resize();
    };
    // What the design draws as samples or not at all: the lines to be sent, why a send failed, the
    // code of what was sent.
    paintHelp() {
      const set = (node: Element | null | undefined, text: string) => { if (node && text && node.textContent !== text) node.textContent = text; };
      const sheet = document.querySelector('.sheet');
      if (!sheet) return;
      const area = sheet.querySelector<HTMLTextAreaElement>('.ta textarea');
      if (area) area.maxLength = 1000; // as many as want() takes: more would be lost without a word
      const code = sheet.querySelector('.sent .code > span');
      code?.classList.add('mo'); // "mo" keeps the Persian digit pass off: the code is read out as it is written
      set(code, this.sentId);
      const warn = sheet.querySelector('.sh-warn');
      const text = warn && [...warn.childNodes].reverse().find((n) => n.nodeType === Node.TEXT_NODE);
      if (text && this.state?.dbgErr && text.nodeValue !== this.state.dbgErr) text.nodeValue = this.state.dbgErr;
      let box = sheet.querySelector<HTMLElement>('.mg-lines');
      const snap = this.state?.showC && this.state?.rep === 'open' ? this.snap : null;
      let hint = sheet.querySelector<HTMLElement>('#ln-hf');
      if (!snap || !hidden()) { hint?.remove(); box?.removeAttribute('aria-describedby'); }
      if (!snap) { box?.remove(); return; }
      if (!box) {
        box = document.createElement('pre');
        box.className = 'mg-lines mo'; // shown as sent: Latin digits, left to right
        box.dir = 'ltr';
        box.tabIndex = 0;
        sheet.querySelector('.sh-f')?.after(box);
      }
      putText(box, asText(snap.lines));
      if (hidden() && !hint) { // the lines are dots
        hint = Object.assign(document.createElement('small'), { id: 'ln-hf', className: 'ln-hf', textContent: said() });
        box.after(hint);
        box.setAttribute('aria-describedby', hint.id);
      }
    }
    applyDiag(s: State, asked = false) {
      this.known.diag = true;
      let again = false;
      if (!asked) this.heard++;
      if (asked) { this.other = !!s.other_network; this.crashes = s.crashes; }
      else if (s.state !== 'running') { this.other = false; again = true; } // the network may have changed during the check
      if (s.state === 'failed' && s.error === 'cancelled' && work.undone) s = { ...s, ...work.undone } as State; // the card's own check, cancelled: as before it
      onResult(s.result);
      this.diag = s;
      if (again) this.reread();
      const r = s.result;
      const clean = !!r && !this.findings(r).some(isFound);
      this.setState({ ck: s.state === 'running' ? 'run' : r ? (clean ? 'good' : 'issues') : 'idle', step: s.step });
    }

    // the result as the design's rows, before its look is applied
    findings(r: Result) {
      const { I, G } = S!;
      const w = words();
      const way = (protocol: string): string => {
        const tcp = I.srvRows[0].paths[0].n;
        if (protocol === 'mist') return tcp.replace(/^[^·]+/, 'Mist v1 ');
        if (protocol === 'trusttunnel') return tcp.replace(/^[^·]+/, 'TrustTunnel ');
        if (protocol === 'vless') return tcp;
        return protocol === 'awg' ? I.srvRows[1].paths[2].n : I.srvRows[0].paths[2].n;
      };
      const why: Record<string, string> = {
        udp_no_answer: I.srvRows[0].paths[2].m, no_answer: I.srvRows[3].paths[0].m, not_found: I.srvRows[3].paths[0].m,
        auth_rejected: I.srvRows[4].paths[0].m, bad_config: I.srvRows[4].paths[0].m, engine_error: I.srvRows[1].paths[2].m,
      };
      // "Mbps" as the design's samples write it in this language ("31 ms · 48.2 Mbps")
      const unit = String(G.srvRows[0].paths[0].m).split(' · ')[1]?.replace(/[\d.,\s]+/, '') ?? 'Mbps';
      const sp = r.speed && r.speed.verdict !== 'skipped' && r.speed.verdict !== 'failed' ? r.speed : null;
      // a result row is named as Home names the server: the country with its number, then what the path adds
      const named = new Map<string, { flag: string; text: string }>();
      // numbered as Home numbers them: within the subscription that was checked
      for (const node of nodesOf(this.bySub.get(r.sub) ?? this.servers)) for (const e of node.entries) {
        const tail = e.label.slice((PROTO[e.s.protocol]?.[1] ?? '').length).replace('relay', VIA[e.s.id] ?? 'relay');
        named.set(e.s.id, { flag: node.flag, text: node.name + sufOf(node) + tail });
      }
      // the channel for allowlists is not a row of Home's list: named as its card is, and it has one answer, not a latency
      const channels = new Map(wlOf(this.bySub.get(r.sub) ?? this.servers).map((x) => [x.id, x]));
      const servers = r.servers.map((n) => {
        const channel = channels.get(n.id);
        if (channel) {
          const m = n.verdict === 'ok' ? w.wl[1] : w.wl[2];
          return { id: n.id, kind: 'srv', flag: wlFlag(channel), name: `${w.wl[0]} · ${wlName(channel)}`, v: n.verdict, alt: '', meta: m, paths: [{ n: w.wl[0], v: n.verdict, m }], lines: [] as string[], hops: [] as any[], g: '', tone: '', term: '', act: [] as string[], hasFlag: true };
        }
        const { flag, text } = named.get(n.id) ?? { ...flagOf(n.name), ...(hidden() ? { text: coverServer(n.name, n.id) } : {}) };
        // (by id; the result names the server, and a name is shared by the servers of one country)
        const fast = sp && (sp.server === n.id || (this.serverId ? this.serverId === n.id : sp.server === n.name)) ? ` · ${sp.down_mbps.toFixed(1)} ${unit}` : ''; // the server the VPN is on
        const m = n.verdict === 'ok' ? `${n.rtt_ms} ms${fast}` : why[n.reason] ?? '';
        const meta = n.verdict === 'ok' ? `${way(n.protocol).split(' · ')[0]} · ${n.rtt_ms} ms${fast}` : n.verdict === 'down' ? I.srvRows[3].meta : n.verdict === 'config' ? I.srvRows[4].meta : m;
        return { id: n.id, kind: 'srv', flag, name: text, v: n.verdict, alt: '', meta, paths: [{ n: way(n.protocol), v: n.verdict, m }], lines: [] as string[], hops: [] as any[], g: '', tone: '', term: '', act: [] as string[], hasFlag: true };
      });
      const net: any[] = []; // `is`: which row, where "What to do" has to know it
      const row = (sample: any, over: object) => net.push({ kind: 'net', flag: '', paths: [], hasFlag: false, conf: '', hops: [], act: [], ...sample, dx: undefined, ...over }); // a sample's dx is the design's empty one
      // the design draws eleven hops: a longer path keeps its last cells for the end
      const cells = (bad: number) => Array.from({ length: 11 }, (_, i) => ({ n: String(i + 1), c: bad && i + 1 === Math.min(bad, 11) ? 'bad' : bad && i + 1 > Math.min(bad, 11) ? 'off' : 'ok' }));
      if (r.clock_off_s) row(I.netRows[3], { is: 'clock', name: w.wd.pc, v: 'hit', alt: (r.clock_off_s < 0 ? w.wd.pcBehind : w.wd.pcAhead).replace('{t}', w.long(Math.abs(r.clock_off_s))), meta: '', lines: [], g: 'clock', tone: 'sand' });
      else if (r.clock === 'ok' || r.clock === 'unknown') row(I.netRows[3], { is: 'clock', name: w.wd.pc, v: r.clock === 'ok' ? 'ok' : 'skip', alt: r.clock === 'ok' ? w.wd.pcOk : w.wd.fail, meta: '', lines: [], g: 'clock', tone: 'sand' });
      if (r.route?.verdict === 'ok') row(G.netRows[0], { is: 'route', lines: [nums(G.netRows[0].lines[0], r.route.total)], hops: cells(0) });
      else if (r.route?.verdict === 'blocked') row(I.netRows[0], { alt: nums(I.netRows[0].alt, r.route.hop), meta: firstSentence(I.netRows[0].meta), lines: [nums(I.netRows[0].lines[0], r.route.hop, r.route.total), I.netRows[0].lines[1]], hops: cells(r.route.hop) });
      if (r.udp.verdict === 'ok') row(G.netRows[1], { is: 'fast', lines: [] });
      else if (r.udp.verdict === 'blocked') row(I.netRows[1], { meta: firstSentence(I.netRows[1].meta), lines: [I.netRows[1].lines[0]], conf: '' });
      if (r.nat.verdict === 'open') row(G.netRows[2], {});
      else if (r.nat.verdict === 'limited' || r.udp.verdict === 'blocked') row(I.netRows[2], { conf: '' });
      // the DNS row as the design's "all good" sample has it: its "issues" sample is another case (DoH taken over)
      const sd = r.dns.spoofed ? r.dns.spoofed_domains ?? [] : [];
      const D = sd.length ? S!.dns[(r.dns.verdict === 'replaced' ? 'both' : '') + (r.vpn ? 'on' : 'off')] : null;
      if (D) {
        // the names as the design shows them: www. and a name under one already shown folded in, three, then "+N"
        const names = [...new Set(sd.map((d) => d.name.replace(/^www\./, '')))].filter((n, _, a) => !a.some((m) => m !== n && n.endsWith('.' + m))).sort();
        const chips: Record<string, string> = { cm: names.length > 3 ? '+' + (names.length - 3) : '', cmc: names.length > 3 ? '' : 'hide' };
        [0, 1, 2].forEach((k) => { chips['c' + k] = mask(names[k]); chips['c' + k + 'c'] = names[k] ? '' : 'hide'; });
        const has = (k: string) => sd.some((d) => d.signs.includes(k));
        // the service counts stub answers but does not name them: no chips for them, their count in the row's line
        row(G.netRows[3], { v: D.v, alt: D.alt, meta: r.dns.verdict === 'replaced' ? w.dnsReplaced : D.meta, lines: [], dx: {
          ...D.dx, ...chips, rpC: 'hide', whyP: nums(D.dx.whyP, r.dns.checked, sd.length), s1c: has('aa') ? '' : 'hide', s2c: has('nsid_ix_ru') ? '' : 'hide',
        } });
      } else if (r.dns.verdict === 'ok') row(G.netRows[3], { lines: [nums(G.netRows[3].lines[0], r.dns.checked)] });
      else if (r.dns.verdict === 'replaced') row(G.netRows[3], { v: 'blocked', alt: '', tone: 'sand', meta: w.dnsReplaced, lines: [w.dnsReplacedLine(r.dns.replaced, r.dns.checked)] });
      if (r.foreign.verdict === 'ok') row(I.netRows[6], { lines: [nums(I.netRows[6].lines[0], r.foreign.open, r.foreign.total)] });
      else if (r.foreign.verdict === 'cut') row(I.netRows[6], { v: 'blocked', alt: '', meta: w.foreignCut, lines: [nums(I.netRows[6].lines[0], r.foreign.open, r.foreign.total)] });
      // a download that stalls: the design words it for a server ("stops after 64 KB"); here it is the network's row
      const fz = r.freeze;
      const speedLine = sp ? [`↓ ${sp.down_mbps.toFixed(1)} · ↑ ${sp.up_mbps.toFixed(1)} ${unit}`] : [];
      if (sp?.verdict === 'throttled' && fz?.verdict !== 'freeze') row(I.netRows[5], { v: 'slow', alt: '', meta: w.throttled, lines: [`${sp.first_mbps.toFixed(1)} → ${sp.last_mbps.toFixed(1)} ${unit}`, ...speedLine] });
      else if (fz?.verdict === 'ok' || sp && fz?.verdict !== 'freeze') row(I.netRows[5], { meta: sp ? I.netRows[5].meta : '', lines: speedLine });
      else if (fz?.verdict === 'freeze') {
        const kb = String(Math.max(1, Math.round(Math.max(...fz.targets.filter((t) => t.verdict === 'freeze').map((t) => t.bytes)) / 1024)));
        row(I.netRows[5], { v: 'freeze', alt: '', meta: I.srvRows[2].meta.replace('64', kb), lines: [I.srvRows[2].paths[0].m.replace('64', kb)] });
      }
      // the largest packet that reaches the server whole: a warning is a finding, "can't measure" is not
      const pm = r.path_mtu;
      const pmRow = (over: object) => row(G.netRows[3], { name: w.pathMtu.name, g: I.netRows[6].g, lines: [], ...over });
      if (pm?.verdict === 'ok') pmRow({ meta: w.pathMtu.ok(pm.mtu) });
      else if (pm?.verdict === 'warn') pmRow({ v: 'slow', alt: '', meta: w.pathMtu.warn(pm.mtu) });
      else if (pm?.verdict === 'unknown' && pm.reason === 'no_reply') pmRow({ alt: '—', meta: w.pathMtu.unknown });
      if (r.neighbours?.length) row(I.netRows[3], { is: 'other', name: w.neighbours[0], v: 'slow', alt: w.neighbours[1], meta: w.neighbours[2], lines: [r.neighbours.map((n) => mask(n.name)).join(' · ')], g: I.netRows[6].g, tone: 'neu' });
      return [...servers, ...net];
    }

    // ---- "What to do": the reason (what.ts), what was done about it (live-what.ts), in words
    // a server in a sentence: its city where that is enough to tell it, else as Home names it; way: with the protocol
    nameOf(id: string, way = false, covered = hidden()) {
      const list = this.cur()?.servers ?? [], x = list.find((q) => q.id === id);
      if (!x) return covered ? coverServer(this.raw?.server ?? '', id) : flagOf(this.raw?.server ?? '').text;
      const nodes = nodesOf(list, covered), node = nodes.find((n) => n.entries.some((e) => e.s.id === id));
      const name = !node ? wlName(x, covered) : !covered && x.node && x.city && nodes.filter((n) => n.entries.some((e) => e.s.city === x.city)).length === 1 ? x.city : node.name + sufOf(node);
      return way ? `${name} · ${PROTO[x.protocol]?.[2] ?? x.protocol}` : name;
    }
    card(clean: boolean): Card {
      const cu = this.cur() ?? null, nodes = nodesOf(cu?.servers ?? []);
      return what(this.raw, cu as any, { ...this.diag, other_network: this.other }, Date.now() / 1000, {
        server: pref.get('server') || 'auto', portal: portalCard(this.raw), clean, tried: work.tried, failed: work.failed, gone: work.gone, clockSet: clockSet(this.raw), bypass: this.bypass,
        others: this.subs.filter((u) => u.id !== cu?.id).flatMap((u) => u.servers.map((x) => x.id)),
        node: (id) => nodes.find((n) => n.entries.some((e) => e.s.id === id))?.key ?? id,
      });
    }
    // what is left of the last press, now that the card is this: whether it helped is read off the service's own state
    job(card: Card): Job | null {
      const j = work.job, s = this.raw, at = this.diag.result?.at_unix ?? 0;
      if (!j || j.phase === 'checking' || !s || !this.known.diag || !this.known.subs) return j;
      const on = s.state === 'connected' && s.route !== 'bypass';
      const cu = this.cur();
      const helped = j.phase === 'ask' || j.phase === 'fail' ? false : j.how === 'connect' ? on
        : j.how === 'sub' ? !!cu && !cu.error && !subCause(cu as any, Date.now() / 1000)
        : on || card.answers && card.id !== j.from && !isCause(card.id) && !['silent', 'old'].includes(card.id);
      const elsewhere = on && j.helped === false && !j.on && j.how !== 'sub'; // it did not help, and then VPN was switched on some other way
      const over = Date.now() > j.until || elsewhere
        || (j.phase === 'ask' ? on || card.id !== j.from && !(j.from === 'clock' && card.id === 'old') // the clock was set: the check looks old by it
          : j.helped && !helped || j.how === 'check' && (at !== j.at || helped && s.state === 'blocked') // with the internet closed a check alone has not helped
            || !helped && card.id === 'ok' && j.phase === 'done' && !j.on || j.how === 'connect' && j.phase === 'done' && ['off', 'paused'].includes(s.state));
      if (over) { drop(); return null; }
      j.helped = helped;
      return j;
    }
    // the card's words and its button. `now`: the title and the line of the card as it was before there were reasons
    wd(card: Card, j: Job | null, now: { title: string; sub: string }) {
      const w = words(), T = w.wd, cu = this.cur(), r = this.diag.result, ago = (unix: number) => w.ago(Math.max(0, Date.now() / 1000 - unix));
      const put = (text: string, name: string) => text.replace(/\{[nt]\}/, () => name);
      const act = (how: Job['how'], more?: { to?: string; name?: string; refresh?: boolean; then?: boolean }) => () => void startWork({ how, from: card.id, card, at: r?.at_unix ?? 0, then: this.raw?.state === 'blocked', ...more }, this.raw, this.diag); // held closed: only VPN opens it
      const later = (how: Job['how']) => () => askLater({ how, from: card.id, card, at: r?.at_unix ?? 0 });
      const page = () => void openSubPage(cu?.id).then((is) => { if (is) later('sub')(); }, () => {});
      const signIn = () => {
        if (['cpa', 'cpd'].includes(portalCard(this.raw))) {
          const newest = this.seq.ask();
          void openNet<Session>().then((s) => { if (newest()) this.status(s); later('check')(); }, () => { const last = this.seq.ask(); void rpc<Session>('status').then((s) => { if (last()) this.status(s); }, () => {}); });
        }
        else { openPage(); later('check')(); }
      };
      const toHome = (key = '') => () => { if (key) try { sessionStorage.setItem(key, '1'); } catch { /* Home opens as it is */ } this.context('Main'); };
      const from = card.from ? this.nameOf(card.from, card.sameNode) : '', to = card.to ? this.nameOf(card.to, card.sameNode) : '';
      const paged = cu?.kind === 'url' ? T.page : ''; // pasted servers and a config have no page
      type Say = [icon: string, tone: string, title: string, line: string, button?: string, go?: () => void];
      const SAY: Record<Card['id'], () => Say> = {
        expired: () => ['calendar', 'warn', card.unix && !hidden() ? put(T.endedAt, ago(card.unix)) : T.ended, T.endedS, paged, page],
        traffic: () => ['hard-drive', 'warn', T.traffic, T.trafficS, paged, page],
        removed: () => ['laptop', 'warn', T.removed, T.removedS, T.add, toHome('mg.add')],
        portal: () => ['wifi', 'warn', T.portal, T.portalS, T.signIn, signIn],
        ks: () => ['lock', 'bad', T.ks, T.ksS, T.connect, act('connect')],
        offline: () => ['wifi-off', 'warn', T.offline, T.offlineS, T.again, act('check')],
        clock: () => ['clock', 'warn', put(card.off! < 0 ? T.behind : T.ahead, w.long(Math.abs(card.off!))), T.clockS, T.time, () => void invoke('open_time_settings').then(later('check'), () => {})],
        other: () => ['network', 'warn', card.name ? put(T.other, mask(card.name)) : T.otherAny, T.otherS, T.again, act('check', { then: true })],
        key: () => ['key', 'warn', T.key, T.keyS, T.refresh, act('connect', { refresh: true })],
        server: () => ['server', 'warn', put(T.server, from), put(T.serverS, to), put(T.to, to), act('connect', { to: card.to, name: card.to && this.nameOf(card.to, card.sameNode, false) })],
        start: () => ['warning-circle', 'warn', T.start, T.startS, T.retry, act('connect')],
        noflow: () => ['internet', 'warn', T.noflow, T.noflowS, T.pick, toHome()],
        cert: () => ['shield-xmark', 'warn', T.cert, T.certS, T.pick, toHome()],
        ipv6: () => ['network', 'warn', T.ipv6, from && put(T.ipv6S, from), T.pick, toHome()],
        silent: () => ['cloud-xmark', 'warn', T.silent, T.silentS, T.again, act('check')],
        nothing: () => this.raw?.state === 'blocked' ? ['shield-search', 'neu', T.nothing, '', T.connect, act('connect')] : ['shield-search', 'neu', T.nothing, T.nothingS, T.routes, () => this.context('Routes')],
        ok: () => (this.crashes?.often ? ['warning-circle', 'warn', S!.often.R.title, S!.often.R.sub] : ['check-circle', 'ok', T.ok, T.okS]),
        old: () => ['clock', 'neu', put(T.old, ago(r!.at_unix)), T.oldS, T.again, () => this.check()],
        '': () => ['warning-circle', 'neu', now.title, now.sub, T.again, act('check')], // only after a press that did not help
      };
      const phase = j?.phase, helped = !!j?.helped, wait = phase === 'checking';
      let [i, tone, t, s, b = '', go = () => {}] = SAY[card.id]();
      let note = '';
      if (wait) [i, tone, t, s, b, go] = ['refresh', 'neu wd-spin', T.checking, '', T.cancel, cancelWork];
      else if (helped) {
        const on = this.raw?.state === 'connected', line = j!.how === 'sub' ? T.subOk : on ? put(T.helpedS, this.nameOf(this.raw?.server_id ?? '')) : now.sub;
        [i, tone, t, s, b, go] = ['check-circle', 'ok', T.helped, line, T.done, () => { drop(); this.forceUpdate(); }];
      } else if (phase === 'ask') {
        [tone, t, s] = ['neu', j!.how === 'sub' ? T.renewed : j!.from === 'clock' ? T.fixed : T.signed, ''];
        [b, go] = [j!.how === 'sub' ? T.renewedB : T.check, act(j!.how, { then: j!.from === 'clock' })];
      } else if (phase === 'fail') {
        [i, tone, t, s, b] = ['warning-circle', 'warn', T.fail, '', T.retry];
        go = () => void startWork(j!, this.raw, this.diag);
      } else if (phase === 'done') note = j!.to && work.tried.includes(j!.to) && (isCause(card.id) || card.id === 'old') ? put(T.also, (hidden() ? this.nameOf(j!.to, j!.card.sameNode) : j!.name) ?? '') : isCause(card.id) || card.id === 'old' ? T.no : T.nomore;
      const shut = hidden() && !!b && go === page; // the page of the subscription is personal: the button says so, and where to show it
      const named = !!to && b === put(T.to, to), [b0, b1 = ''] = named ? T.to.split('{n}') : [b];
      return {
        on: true, i, tone, t, s, b, b0, bn: named ? to : '', b1, note, tip: card.id === 'silent' && (!phase || phase === 'done') && !helped ? T.tip : '', bC: wait ? 'ghost' : shut ? 'shut' : '', shut, hid: shut ? how() : '', by: shut ? 'wd-hf' : undefined, bT: named ? b : undefined,
        go: once(() => { this.held = true; go(); }), ftC: wait ? 'hide' : '', reC: b === T.again ? 'hide' : '', re: T.recheck, sumC: card.old && !helped ? 'was' : '', when: r ? w.time(r.at_unix) : '',
      };
    }
    // "Also found": the first of them, on the tab with the results
    toFinding(i: number) {
      this.setState({ tab: 'res' }, () => setTimeout(() => {
        const b = document.querySelectorAll('.dres .dlist')[1]?.querySelectorAll<HTMLElement>('.dr > button.dr-b')[i];
        b?.scrollIntoView({ block: 'center', behavior: matchMedia('(prefers-reduced-motion:reduce)').matches ? 'auto' : 'smooth' });
        b?.focus({ preventScroll: true });
      }));
    }
    // the whole check, as its own button starts it
    check() {
      drop();
      work.undone = null;
      void rpc<State>('diag.run', { sub: pref.get('sub') }).then((s) => this.applyDiag(s), () => {});
    }

    renderVals() {
      const v = super.renderVals();
      // "Help find blocks": the switch of the subscription on screen, the design's sentence for its state
      const cu = this.cur(), rs = reportState(cu);
      v.toggleAnon = () => { if (rs.can && cu) void rpc('report.set', { sub: cu.id, on: !rs.on }).catch(() => {}); };
      if (!rs.can) { if (cu?.probe) v.anonTxt = reportOff(); } else v.anonTxt = withName(rs.on && rs.at ? String(v.anonTxt).replace(/\d{1,2}[:.]\d{2}/, hhmm(rs.at)) : v.anonTxt, mask(cu!.name));
      // ---- the Log tab: the service's own log. One rule for the list, its number and the numbers at the filters; the
      // list draws the last 200 of them
      const inLog = (f: string) => this.log.filter((e) => f === 'all' || (f === 'warn' ? e.level !== 'info' && e.level !== 'debug' : e.level === 'error'));
      const LV: Record<string, string> = { info: 'INFO', warn: 'WARN', error: 'ERR' };
      const clock = (ms: number) => new Date(ms).toTimeString().slice(0, 8);
      const rows = inLog(this.state?.lf || 'all');
      v.logRows = rows.slice(-200).reverse()
        .map((e) => ({ t: clock(e.t_unix_ms), lv: LV[e.level] ? e.level : 'info', lvT: LV[e.level] ?? 'INFO', src: mask(e.src ?? 'service'), msg: mask(e.msg) }));
      v.logN = rows.length;
      v.lfN = { warn: inLog('warn').length, error: inLog('error').length };
      if (!S) return v;
      const { I, G, look } = S;
      const d = this.diag, r = d.result;
      const open = this.state?.open ?? {};
      const acted = this.state?.acted ?? {};

      v.ckC = this.known.diag ? '' : 'quiet'; // "Not checked on this network yet": only the service knows
      v.start = () => { this.held = true; this.check(); };
      v.cancel = () => void rpc<State>('diag.cancel').then((s) => this.applyDiag(s), () => {});
      // help from the admin: only where the panel takes diagnostics, and unasked only where it lets the person
      const u = this.cur(), q = this.ask(), rep = this.state?.rep ?? 'closed';
      const can = !!u?.debug?.intake && (!!q || !!u.debug.unasked);
      Object.assign(v, {
        showHelp: v.showHelp && can && !q, asked: false, bestCls: 'hide', // support's request has its own message and window
        ask: can && q ? { ...askSay(q), c: 'flat', open: this.openAsk } : undefined,
        askFor: this.state?.askFor, askClose: () => { this.snap = null; this.setState({ askFor: undefined }); }, // the service keeps the window's lines now, not the sheet's
        shSub: String(v.shSub).replace('vpn.example.com', mask(u?.host || u?.name)),
        parts: v.parts.filter((_: any, i: number) => PART[i]).map((p: any) => ({ ...p, flip: () => { p.flip(); setTimeout(this.resize); } })),
        repSize: this.snap ? nums(v.repSize, Math.max(1, Math.round(this.snap.bytes / 1024))) : '',
        openRep: () => { this.setState({ rep: 'open', dbgErr: '', showC: false }); setTimeout(this.resize); },
        sendRep: () => void this.send(),
        offWarn: rep === 'open' && !!this.state?.dbgErr,
        copy: () => { void navigator.clipboard?.writeText(this.sentId).catch(() => {}); this.setState({ copied: true }); },
      });

      // the service was started again after a crash: the first row of the network
      const fell = this.crashes?.unix.length ? this.crashes : null, often = !!fell?.often;
      v.cr = { ...(often ? S.often : S.once).cr, on: !!fell, help: often && can, go: q ? this.openAsk : v.openRep };
      if (fell && !often) v.cr.s = words().crash.line(fell.unix.length, words().when(fell.unix[0], words().crash.today));

      // a check that could not start (no subscription, no network) says so where the results would be
      const fail = d.state === 'failed' && !r && !(d.error === 'offline' && this.other) ? words().diagFail[d.error] : undefined;
      const emT = v.emT;
      if (fail) [v.emT, v.emS] = fail;
      const T = words().wd, all = r ? this.findings(r) : [];
      const card = this.card(!!r && !all.some(isFound)), job = this.job(card);
      const about = job?.phase === 'checking' ? job.card : card; // the facts stay while the press is looked into
      const shown = !!job || !!card.id && d.state !== 'running'; // a whole check has the screen's own progress
      const offline = about.id === 'offline';
      let more: number[] = [];
      if (d.state === 'running') {
        v.runPct = d.pct + '%';
        v.runTime = '';
        v.steps = v.steps.map((s: any, i: number) => ({ ...s, note: i < d.step ? '' : s.note, c: i === 1 ? 'sdone' : s.c }));
      }
      if (r && (d.state !== 'running' || shown)) {
        const dress = (x: any, id: string) => {
          const L = look[x.v] ?? look.ok;
          const o = open[id] ?? (!!x.dx && !this.state?.open); // the design opens the DNS row that has spoofing
          const hasD = !!(x.dx || x.lines.length || x.paths.length || x.hops.length);
          const wo = !!this.state?.why;
          const dx = x.dx && { ...x.dx, whyC: wo ? 'open' : '', whyOpen: wo, whyX: wo ? 'true' : 'false', whyTog: () => this.setState({ why: !wo }) };
          const ps = [0, 1, 2, 3].map((k) => { const q = x.paths[k]; const lq = q && (look[q.v] ?? look.ok); return q ? { c: '', n: q.n, m: q.m, vc: lq.vc, vi: lq.vi, vt: lq.vt } : { c: 'hide', n: '', m: '', vc: '', vi: '', vt: '' }; });
          const game = x.act.length > 0; // the one action this build has: "Turn on Game mode"
          return {
            ...x, vt: x.alt || L.vt, vi: L.vi, vc: L.vc, hc: x.hops.map((h: any) => h.c), hpc: x.hops.length ? '' : 'hide', ppc: x.paths.length ? '' : 'hide',
            p0: ps[0], p1: ps[1], p2: ps[2], p3: ps[3], l0: x.lines[0] ?? '', l1: x.lines[1] ?? '', l0c: x.lines[0] ? '' : 'hide', l1c: x.lines[1] ? '' : 'hide',
            cc: 'hide', ddc: hasD ? '' : 'hide', isOpen: o && hasD, oc: (o && hasD ? 'open' : '') + (hasD ? '' : ' nod') + (dx ? ' dx-row' : ''), ox: o ? 'true' : 'false',
            dx: dx || { whyOpen: false }, dxc: dx ? '' : 'hide',
            fc: x.hasFlag ? 'flag' : '', ic: x.hasFlag ? '' : 'hide', gc: x.hasFlag ? 'hide' : '', termC: x.term ? '' : 'hide',
            actC: game ? '' : 'hide', actT: x.act[0] ?? '', actDone: x.act[1] ?? '', actBtnC: acted[id] ? 'hide' : '', actOkC: acted[id] ? '' : 'hide',
            actGo: () => { void rpc('settings.set', { game: true }).catch(() => {}); this.setState({ acted: { ...acted, [id]: true } }); },
            tog: () => hasD && this.setState({ open: { ...open, [id]: !o } }),
          };
        };
        const srv = all.filter((x) => x.kind === 'srv');
        let net = all.filter((x) => x.kind === 'net');
        // every server is silent: neither "nothing blocks" nor "the fast protocols work" can be told
        const dead = srv.length > 0 && r.servers.every((x) => x.verdict !== 'ok' && REASONS.includes(x.reason)), cant = dead && r.route?.verdict !== 'blocked';
        if (dead) net = net.filter((x) => x.is !== 'fast' && x.is !== 'route');
        if (cant) net.unshift({ ...G.netRows[0], kind: 'net', flag: '', paths: [], hops: [], act: [], lines: [], dx: undefined, conf: '', v: 'skip', alt: T.cant, meta: T.cantS });
        const hit = ({ portal: ['wifi', 'sand'], ks: ['lock', 'rose'], offline: ['internet', 'sand'] } as Record<string, string[]>)[about.id];
        if (hit) {
          const [name, alt, meta] = T.rows[about.id as 'portal'];
          net.unshift({ kind: 'net', is: about.id, flag: '', name, v: 'hit', alt, meta, paths: [], hops: [], act: [], lines: [], conf: '', hasFlag: false, term: '', g: hit[0], tone: hit[1] });
        }
        // beside a reason a server's row says what happened and no more: whose fault it is, the card says or cannot tell
        // A server that did not answer a connect made after the check is silent too, whatever the check saw.
        const onNow = this.raw?.state === 'connected' ? this.raw.server_id : '';
        const quiet = (id: string) => id !== onNow && (work.tried.includes(id) || about.id === 'server' && id === about.from);
        if (shown) r.servers.forEach((x, i) => {
          if (x.verdict === 'ok' && quiet(x.id)) Object.assign(srv[i], { v: 'mute', alt: T.silentOne, meta: T.silentOneS, paths: srv[i].paths.map((q: any) => ({ ...q, v: 'mute', m: T.silentOne })) });
          if (x.reason === 'auth_rejected') Object.assign(srv[i], { alt: T.refused, meta: T.refusedS });
          else if (dead || x.verdict === 'down' && REASONS.includes(x.reason)) Object.assign(srv[i], { v: 'mute', alt: T.silentOne, meta: T.silentOneS });
        });
        const okSrv = srv.filter((x) => x.v === 'ok').length;
        // what the session knows of the chosen server and the check does not
        const mine = srv.find((x) => x.id === about.from);
        if (mine && about.id === 'cert') Object.assign(mine, { v: 'config', alt: T.badCert, meta: T.badCertS });
        if (mine && about.id === 'ipv6' && mine.v !== 'ok') mine.meta = T.needV6;
        v.srvRows = srv.map((x, i) => dress(x, 'srv' + i));
        v.netRows = net.map((x, i) => dress(x, 'net' + i));
        // the design keeps "All good" for a note
        const badNet = net.filter(isFound);
        const worst = all.find(isFound), fine = (often ? S.often : G).R; // the design's words when nothing is found
        const blocking = net.some((x) => x.v === 'blocked'); // the network's, not one server's
        const games = net.find((x) => x.term === 'NAT');
        const kind = r.network.kind === 'wifi' ? G.R.facts[0][2].split(' · ')[0] : r.network.kind === 'mobile' ? I.R.facts[0][2].split(' · ')[0] : r.network.kind === 'ethernet' ? 'Ethernet' : '—';
        const noKey = srv.length > 0 && r.servers.every((x) => x.reason === 'auth_rejected');
        const srvSum = noKey ? T.accepted.replace('{n}', nums(I.R.srvSum, 0, srv.length).match(/^\d+\D+\d+/)?.[0] ?? '0') : nums(I.R.srvSum, okSrv, srv.length);
        v.R = {
          ...v.R, title: worst ? `${worst.name}: ${worst.alt || (look[worst.v] ?? look.ok).vt}` : fine.title, sub: worst ? worst.meta : fine.sub, tone: worst ? v.R.tone : fine.tone,
          srvSum, netSum: badNet.length ? words().found(badNet.length) : fell ? '' : G.R.netSum, best: '',
        };
        v.netCls = badNet.length ? 'warn' : fell ? 'hide' : 'okc';
        v.facts = [
          { g: I.R.facts[0][0], k: I.R.facts[0][1], v: offline ? T.noNet : about.id === 'portal' ? `${kind} · ${T.waits}` : kind, c: offline || about.id === 'portal' ? 'warn' : '' },
          { g: I.R.facts[1][0], k: I.R.facts[1][1], v: srvSum, c: okSrv === srv.length ? 'ok' : okSrv ? 'warn' : 'bad' },
          { g: I.R.facts[2][0], k: I.R.facts[2][1], v: blocking ? I.R.facts[2][2] : cant ? T.cant : G.R.facts[2][2], c: blocking ? 'bad' : cant ? '' : 'ok' },
          ...(games ? [{ g: I.R.facts[3][0], k: I.R.facts[3][1], v: games.v === 'ok' ? G.R.facts[3][2] : I.R.facts[3][2], c: games.v === 'ok' ? 'ok' : 'warn' }] : []),
        ];
        v.ovTxt = words().time(r.at_unix);
        // findings of the network that are not the reason itself; with no internet all of them are its doing
        if (!about.old && isCause(about.id) && !['portal', 'ks', 'offline'].includes(about.id)) more = net.flatMap((x, i) => (isFound(x) && x.is !== about.id ? [i] : []));
      } else if (shown) {
        v.facts = I.R.facts.map((f: string[], i: number) => ({ g: i ? f[0] : offline ? 'wifi-off' : G.R.facts[0][0], k: f[1], v: i || !offline ? T.notRun : T.noNet, c: i || !offline ? '' : 'warn' }));
        if (about.id === 'portal') [v.emT, v.emS] = [emT, T.rows.portal[2]];
        else if (u && d.error === 'no_subscription') v.emS = ''; // there is one, and it gives no servers
      }
      if (offline && v.facts?.[0]) v.facts[0].g = 'wifi-off';
      if (shown) {
        const [title, sub] = r ? [v.R.title, job?.helped ? `${I.R.facts[1][1]}: ${v.R.srvSum}` : v.R.sub] : fail ?? [v.emT, ''];
        const W = this.wd(card, job, { title, sub }), quiet = job && (job.phase !== 'done' || job.helped);
        Object.assign(v, {
          W: { ...W, more: quiet || !more.length ? '' : T.more.replace('{n}', String(more.length)), moreGo: () => this.toFinding(more[0]) },
          isIdle: false, isRun: false, isDone: false, hasRes: !!r, noRes: !r,
          showHelp: can && !q && !job?.helped && job?.phase !== 'checking' && !['ok', 'old'].includes(card.id),
        });
        if (r) v.R = { ...v.R, title: W.t, sub: W.s };
        else { v.sumCls = 'hide'; if (W.reC) v.W.ftC = 'hide'; } // no result: nothing to copy
      } else v.W = { on: false };

      // the design's button only says "Copied". The row about crashes goes along, unless the summary is about them already
      v.copySum = () => {
        void navigator.clipboard?.writeText([v.R?.title, v.R?.sub, v.R?.srvSum, v.R?.netSum, ...(v.cr.on && v.R?.sub !== S!.often.R.sub ? [v.cr.t, v.cr.s] : [])].filter(Boolean).join('\n')).catch(() => {});
        this.setState({ sumCopied: true });
      };
      return v;
    }
  } as unknown as typeof DCLogic;
}
