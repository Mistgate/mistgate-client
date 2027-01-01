// The speed card of Diagnostics on the real service (docs/ipc.md, "Speed"): a press begins a measurement, leaving the screen or
// its results, or hiding the window ends it. The card itself and its words are the design's (spCard in RuDiag.dc.html); here is what it shows.
// The service gives a result only while it is of the server and the network in use, and no event tells that it is not any more:
// so it is asked for again wherever Diagnostics looks at the rest anew.
import type { DCLogic } from './dc';
import { onAway } from './live-away';
import { coverServer, flagOf, nodesOf, PROTO, sufOf, wlName, type Server } from './live';
import { hidden, invoke, listen } from './live-hide';
import { words } from './live-i18n';
import { once, order } from './live-portal';

type Result = { verdict: string; down_mbps: number; up_mbps: number; first_mbps: number; last_mbps: number };
type Speed = { state: string; error?: string; direct?: boolean; stage?: string; now_mbps?: number; via?: Result | null; direct_result?: Result | null; limit_mb?: number };
const rpc = (method: string, params: object = {}) => invoke<Speed>('rpc', { method, params });
const real = (x: unknown) => typeof x === 'number' && x >= 0 && x < 100_000; // anything else is no speed
const num = (x: unknown) => (real(x) ? x as number : null);
const result = (x: unknown) => (x && typeof x === 'object' ? x as Result : null);
const fell = (r: Result) => r.verdict === 'throttled' && real(r.first_mbps) && real(r.last_mbps) && r.first_mbps > r.last_mbps;
const limit = () => Math.round(num(S.limit_mb) ?? 0); // 0: the service has not told it yet, and nothing begins before the person can read it
// the speed there is in the end: after a drop it is not the average
const down = (r: Result | null) => r && (fell(r) ? r.last_mbps : num(r.down_mbps));

// Of the window, not of the screen, which is built again on every visit
let S: Speed = { state: 'idle' };
let of = ''; // the server it was heard with
let told = false; // that the test server sees the IP: said once
let top = 0; // the highest speed of this run: its scale does not shrink

export function liveSpeed(Base: typeof DCLogic): typeof DCLogic {
  return class LiveSpeed extends (Base as any) {
    spOrder = order();
    spWait = false; // speed.run is asked and not answered
    spAsk = false; // the question before the measurement without VPN
    spCut = false; // it is stopped, also before speed.run is answered
    spLeft = false;
    spOff?: () => void;

    mounted() {
      super.mounted();
      this.off.push(listen<Speed>('mg://speed', (e) => { this.spOrder.heard(); this.spTake(e.payload); }));
      this.spOff = onAway(() => this.spStop());
    }
    componentWillUnmount() {
      this.spOff?.();
      this.spLeft = true;
      this.spStop();
      if (S.state === 'running') S = { ...S, state: 'idle' };
      super.componentWillUnmount();
    }
    // another server has a result of its own
    status(s: unknown) {
      super.status(s);
      if (!this.serverId || this.serverId === of) return;
      if (of) { S = { ...S, via: null, direct_result: null }; this.spRead(); }
      of = this.serverId;
    }
    // the pressed button may be gone with what it did: the focus goes to the one in its place, not to the page
    getSnapshotBeforeUpdate() { return !!document.activeElement?.closest('.ex-b'); }
    componentDidUpdate(a: unknown, b: unknown, inside: boolean) {
      super.componentDidUpdate?.(a, b, inside);
      if (this.tab() !== 'res') this.spStop();
      if (inside && document.activeElement === document.body) document.querySelector<HTMLElement>('.ex-b button')?.focus({ preventScroll: true });
    }
    reread(back?: boolean) {
      super.reread(back);
      this.spRead();
    }
    spRead() { this.spCall('speed.get').catch(() => {}); }
    spCall(method: string) {
      const newest = this.spOrder.ask();
      return rpc(method).then((s) => { if (newest()) this.spTake(s); });
    }
    spTake(s: Speed) {
      if (this.spLeft || !s) return;
      top = s.state !== 'running' ? 0 : Math.max(S.state === 'running' ? top : 0, num(s.now_mbps) ?? 0);
      S = s;
      this.forceUpdate();
    }
    spBusy() { return this.spWait || S.state === 'running'; }
    spGo(direct: boolean) {
      if (!limit() || this.spBusy() || this.diag.state === 'running') return;
      this.spWait = true;
      this.spAsk = this.spCut = false;
      this.forceUpdate();
      const newest = this.spOrder.ask();
      rpc('speed.run', { direct }).then((s) => { this.spWait = false; if (newest()) this.spTake(s); }, () => { this.spWait = false; this.reread(); })
        .finally(() => { if (this.spCut) this.spCancel(); else this.forceUpdate(); });
    }
    spStop() {
      if (!this.spBusy() || this.spCut) return;
      this.spCut = true;
      this.spCancel();
    }
    spCancel() { this.spCall('speed.cancel').catch(() => { this.spCut = false; }); }
    // the server in use as Home's list names it
    spServer() {
      const list: Server[] = this.subs.find((u: { servers: Server[] }) => u.servers.some((x) => x.id === this.serverId))?.servers ?? [];
      const node = nodesOf(list).find((n) => n.entries.some((e) => e.s.id === this.serverId)), one = list.find((x) => x.id === this.serverId);
      return node ? node.name + sufOf(node) : one ? wlName(one) : hidden() ? coverServer(this.server, this.serverId) : flagOf(this.server).text;
    }
    // a measurement that was stopped leaves what was there before it
    spMode(on: boolean) {
      if (!on) return 'off';
      if (S.state === 'running') return 'run';
      if (this.spAsk) return 'ask';
      if (S.state === 'failed' && ['no_answer', 'offline'].includes(S.error ?? '')) return 'err';
      const via = result(S.via);
      return !via ? 'idle' : result(S.direct_result) ? 'cmp' : fell(via) ? 'drop' : 'ok';
    }

    // The check and the measurement take the line from each other: while one runs, the other's button does nothing.
    // Nor does it while the service does not answer, or has said nothing yet: the press would be lost
    ckOff() { return this.spBusy() || this.chipOff || !limit() && !this.known.diag; }
    check() { if (!this.ckOff()) super.check(); }
    wd(card: unknown, job: { phase: string; how: string } | null, now: unknown) {
      const W = super.wd(card, job, now), T = words().wd;
      const dis = this.ckOff() && (W.b === T.again || W.b === T.check || job?.phase === 'fail' && job.how === 'check');
      return { ...W, dis: String(dis || !!W.shut), ...(dis ? { go: () => {} } : {}) };
    }
    renderVals() {
      const mute = this.chipOff; // the service does not answer: whether VPN works is not known, and only Home can start it
      const v = super.renderVals(), vp = this.state?.vp, on = !mute && (!this.raw || vp === 'on'), via = result(S.via), busy = this.spBusy();
      if (v.mv && this.ckOff()) v.mv.check = () => {};
      const link = !!via && !this.always && !this.raw?.perhaps_closed; // nothing goes beside the VPN while the protection has the internet closed
      if (!link || !on) this.spAsk = false;
      const m = this.spMode(on), offline = m === 'err' && S.error === 'offline', shown = ['ok', 'drop', 'ask', 'cmp'].includes(m) ? via : null;
      const [, , name] = PROTO[this.proto] ?? [];
      v.sp = {
        ...this.spCard({
          m, direct: S.direct, stage: S.stage, n: m === 'run' ? num(S.now_mbps) : down(shown), top: m === 'run' ? top : 0,
          ghost: m === 'cmp' ? down(result(S.direct_result)) : shown && fell(shown) ? shown.first_mbps : null,
          up: num(shown?.up_mbps) || null, first: shown?.first_mbps, last: shown?.last_mbps, odd: shown?.verdict !== 'ok' || down(shown) == null,
          t: offline ? words().diagFail.offline[0] : '', srv: on ? this.spServer() : '', proto: name && name + (this.proto === 'vless' ? ' · TCP' : ''),
          mb: limit(), link: link && (m !== 'err' || S.direct),
        }),
        wait: String(!limit() || busy || this.diag.state === 'running'), busy: String(this.ckOff()), conn: String(vp === 'ing'),
        go: once(() => this.spGo(false)), stop: once(() => this.spStop()), back: once(() => { this.spAsk = false; this.forceUpdate(); }),
        ask: once(() => { if (told) this.spGo(true); else if (limit() && this.diag.state !== 'running') { this.spAsk = true; this.forceUpdate(); } }),
        direct: once(() => { told = true; this.spGo(true); }),
        connect: once(() => { if (vp === 'off') v.tbs.go(); }), home: once(() => this.context('Main')), homeT: v.tbs.w, isHome: mute,
      };
      if (m === 'idle' && !limit()) v.sp.s = '\u00a0'; // "Not measured yet": only the service knows, and it has not told. The line's place is kept
      if (mute) { const [t, s] = words().silent; Object.assign(v.sp, { t, s, isOff: false }); }
      return v;
    }
  } as unknown as typeof DCLogic;
}
