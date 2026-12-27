// The speed card of Diagnostics on the real service (docs/ipc.md, "Speed"): a press begins a measurement, leaving the screen or
// hiding the window ends it. The card itself and its words are the design's (spCard in RuDiag.dc.html); here is what it shows.
// The service gives a result only while it is of the server and the network in use, and no event tells that it is not any more:
// so it is asked for again wherever Diagnostics looks at the rest anew.
import { invoke } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import type { DCLogic } from './dc';
import { flagOf, nodesOf, PROTO, sufOf, wlName, type Server } from './live';
import { words } from './live-i18n';
import { once, order } from './live-portal';

type Result = { verdict: string; down_mbps: number; up_mbps: number; first_mbps: number; last_mbps: number };
type Speed = { state: string; error?: string; direct?: boolean; stage?: string; now_mbps?: number; via?: Result | null; direct_result?: Result | null; limit_mb?: number };
const rpc = (method: string, params: object = {}) => invoke<Speed>('rpc', { method, params });
const real = (x: unknown) => typeof x === 'number' && x >= 0 && x < 100_000; // anything else is no speed
const num = (x: unknown) => (real(x) ? x as number : 0);
const fell = (r: Result) => r.verdict === 'throttled' && real(r.first_mbps) && real(r.last_mbps) && r.first_mbps > r.last_mbps;
// the speed there is in the end: after a drop it is not the average
const down = (r?: Result | null) => (r ? (fell(r) && r.last_mbps) || num(r.down_mbps) : 0);

// Of the window, not of the screen, which is built again on every visit
let S: Speed = { state: 'idle' };
let has = true; // the service knows the method: an older one does not, and there is no card then
let told = false; // that the test server sees the IP: said once
let top = 0; // the highest speed of this run: its scale does not shrink

export function liveSpeed(Base: typeof DCLogic): typeof DCLogic {
  return class LiveSpeed extends (Base as any) {
    spOrder = order();
    spWait = false; // speed.run is asked and not answered
    spAsk = false; // the question before the measurement without VPN
    spLeft = false;

    mounted() {
      super.mounted();
      this.off.push(listen<Speed>('mg://speed', (e) => { this.spOrder.heard(); this.spTake(e.payload); }));
      document.addEventListener('visibilitychange', this.spHidden);
    }
    componentWillUnmount() {
      document.removeEventListener('visibilitychange', this.spHidden);
      this.spLeft = true;
      this.spStop();
      if (S.state === 'running') S = { ...S, state: 'idle' };
      super.componentWillUnmount();
    }
    // the pressed button may be gone with what it did: the focus goes to the one in its place, not to the page
    getSnapshotBeforeUpdate() { return !!document.activeElement?.closest('.ex-b'); }
    componentDidUpdate(a: unknown, b: unknown, inside: boolean) {
      super.componentDidUpdate?.(a, b, inside);
      if (inside && document.activeElement === document.body) document.querySelector<HTMLElement>('.ex-b button')?.focus({ preventScroll: true });
    }
    reread(back?: boolean) {
      super.reread(back);
      const newest = this.spOrder.ask();
      rpc('speed.get').then((s) => { if (newest()) this.spTake(s); }, (e) => { if (has && e?.code === 'unknown_method') { has = false; S = { state: 'idle' }; this.forceUpdate(); } });
    }
    spTake(s: Speed) {
      if (this.spLeft || !s) return;
      top = s.state !== 'running' ? 0 : Math.max(S.state === 'running' ? top : 0, num(s.now_mbps));
      S = s;
      has = true;
      this.forceUpdate();
    }
    spBusy() { return this.spWait || S.state === 'running'; }
    spGo(direct: boolean) {
      if (this.spBusy() || this.diag.state === 'running') return;
      this.spWait = true;
      this.spAsk = false;
      this.forceUpdate();
      const newest = this.spOrder.ask();
      rpc('speed.run', { direct }).then((s) => { this.spWait = false; if (newest()) this.spTake(s); }, () => { this.spWait = false; this.reread(); })
        .finally(() => { if (this.spLeft || document.hidden) void rpc('speed.cancel').catch(() => {}); else this.forceUpdate(); }); // left before the answer
    }
    spStop() {
      if (!this.spBusy()) return;
      const newest = this.spOrder.ask();
      rpc('speed.cancel').then((s) => { if (newest()) this.spTake(s); }, () => {});
    }
    spHidden = () => { if (document.hidden) this.spStop(); };
    // the server in use as Home's list names it
    spServer() {
      const list: Server[] = this.subs.find((u: { servers: Server[] }) => u.servers.some((x) => x.id === this.serverId))?.servers ?? [];
      const node = nodesOf(list).find((n) => n.entries.some((e) => e.s.id === this.serverId)), one = list.find((x) => x.id === this.serverId);
      return node ? node.name + sufOf(node) : one ? wlName(one) : flagOf(this.server).text;
    }
    // a measurement that was stopped leaves what was there before it
    spMode(on: boolean) {
      if (S.state === 'running' && (S.direct || on)) return 'run';
      if (!on) return 'off';
      if (this.spAsk) return 'ask';
      if (S.state === 'failed' && ['no_answer', 'offline'].includes(S.error ?? '')) return 'err';
      return !down(S.via) ? 'idle' : down(S.direct_result) ? 'cmp' : fell(S.via!) ? 'drop' : 'ok';
    }

    // The check and the measurement take the line from each other: while one runs, the other's button does nothing
    check() { if (!this.spBusy()) super.check(); }
    wd(card: unknown, job: { phase: string; how: string } | null, now: unknown) {
      const W = super.wd(card, job, now), T = words().wd;
      const dis = this.spBusy() && (W.b === T.again || W.b === T.check || job?.phase === 'fail' && job.how === 'check');
      return { ...W, dis: String(dis), ...(dis ? { go: () => {} } : {}) };
    }
    renderVals() {
      const v = super.renderVals(), vp = this.state?.vp, on = !this.raw || vp === 'on', via = S.via, busy = this.spBusy();
      const link = !!down(via) && !this.always && S.error !== 'blocked';
      if (!link || !on) this.spAsk = false;
      const m = this.spMode(on), offline = m === 'err' && S.error === 'offline', shown = ['ok', 'drop', 'ask', 'cmp'].includes(m) ? via : null;
      const [, , name] = PROTO[this.proto] ?? [];
      v.sp = {
        ...this.spCard({
          m, direct: S.direct, stage: S.stage, n: m === 'run' ? num(S.now_mbps) : down(shown), top: m === 'run' ? top : 0,
          ghost: m === 'cmp' ? down(S.direct_result) : shown && fell(shown) ? shown.first_mbps : 0,
          up: num(shown?.up_mbps), first: shown?.first_mbps, last: shown?.last_mbps, odd: shown?.verdict !== 'ok',
          t: offline ? words().diagFail.offline[0] : '', srv: on ? this.spServer() : '', proto: name && name + (this.proto === 'vless' ? ' · TCP' : ''),
          mb: Math.round(num(S.limit_mb)), link: link && (m !== 'err' || S.direct),
        }),
        on: has, wait: String(busy || this.diag.state === 'running'), busy: String(busy), conn: String(vp === 'ing'),
        go: once(() => this.spGo(false)), stop: once(() => this.spStop()), back: once(() => { this.spAsk = false; this.forceUpdate(); }),
        ask: once(() => { if (told) this.spGo(true); else if (this.diag.state !== 'running') { this.spAsk = true; this.forceUpdate(); } }),
        direct: once(() => { told = true; this.spGo(true); }),
        connect: once(() => { if (vp === 'off') v.tbs.go(); }),
      };
      if (busy) v.mv.check = () => {}; // it would go to the results, too
      return v;
    }
  } as unknown as typeof DCLogic;
}
