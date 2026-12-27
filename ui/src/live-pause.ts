// The pause (docs/ipc.md, "Pause"): what the service's status means for the design's cards, and the button with its list and
// its question. Shared by Home, the strip on the other screens, the tray and the notification.
import { invoke } from '@tauri-apps/api/core';
import { listen, type UnlistenFn } from '@tauri-apps/api/event';
import { noteAsk } from './asks';
import { clockSet } from './live-clock';
import { once, order } from './live-portal';
import { downOf } from './why';

export type Pause = { state: string; until_unix: number; open: boolean; failed?: boolean };
type Status = { state: string; error?: string; route?: string; pause?: Pause; clock_off_s?: number };

const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
const TERMS = ['15m', '1h', 'tomorrow'];

export const paused = (s?: Status | null) => s?.state === 'paused' && !!s.pause;
export const pauseEnded = (s?: Status | null) => s?.pause?.state === 'ended';
// The time is over and the VPN has not come back, but the service goes on trying: the window shows a failure, not an attempt.
export const pauseLost = (s?: Status | null) => pauseEnded(s) && !!s!.pause!.failed && ['connecting', 'reconnecting'].includes(s!.state);

// 15:40, 6:00: the same in every language, as the time of the words agreed on
const clock = (unix: number) => { const t = new Date(unix * 1000); return t.getHours() + ':' + String(t.getMinutes()).padStart(2, '0'); };
const dayOf = (unix: number) => new Date(unix * 1000).toDateString();
// tomorrow: by the date. night: the pause until the morning, after midnight. '': any other
const day = (unix: number) => (dayOf(unix) !== dayOf(Date.now() / 1000) && unix * 1000 > Date.now() ? 'tomorrow' : clock(unix) === '6:00' ? 'night' : '');
// What the service would answer to each of the three: the next 6:00, or the one after it when that is an hour away or less.
// It counts with today's offset from UTC, so in the two nights the clocks change it is 7:00 or 5:00, and that is said.
export function terms(now = Date.now()): number[] {
  const off = new Date(now).getTimezoneOffset() * 60_000, at = new Date(now - off); // the local time, as if it were UTC
  at.setUTCHours(6, 0, 0, 0);
  while (at.getTime() <= now - off + 3_600_000) at.setUTCDate(at.getUTCDate() + 1);
  return [now / 1000 + 900, now / 1000 + 3600, (at.getTime() + off) / 1000];
}
// The status does not tell how long the pause is in all: that is what was left when the app first saw it. Both windows read it.
function lengthOf(until: number, left: number): number {
  try {
    const [of, all] = (localStorage.getItem('pause.of') ?? '').split(' ').map(Number);
    if (of === until && all >= left) return all;
    localStorage.setItem('pause.of', `${until} ${left}`);
  } catch { /* the ring starts full */ }
  return left;
}

// The state that the design's logic words its cards from (`pz`). can, always: the service knows the pause; the kill switch is "always"
export function pauseOf(s?: Status | null, can = true, always = false) {
  const p = s?.pause, on = terms().map((t) => [clock(t), dayOf(t) === dayOf(Date.now() / 1000) ? '' : 'tomorrow']);
  if (!p) return { can, always, end: '', terms: on };
  const left = Math.max(0, Math.ceil(p.until_unix - Date.now() / 1000));
  return { can, always, terms: on, u: clock(p.until_unix), d: day(p.until_unix), left, of: Math.max(1, lengthOf(p.until_unix, left)), open: p.open, end: !pauseEnded(s) ? '' : p.failed ? 'yes' : 'wait' };
}
// The words change at midnight ("until tomorrow" is "until 6:00" then), and no status comes of it. A timer of the page stands
// still while the PC sleeps, so it looks once a minute.
export const toMidnight = () => Math.min(60_000, new Date().setHours(24, 0, 0, 50) - Date.now());

// Why the VPN does not come back. The code may be gone while the service tries again, and the card must not change with each
// attempt. "No internet" is said only while the service says so. null: it has named no reason that still holds.
let last = { until: 0, error: '' };
export function pauseError(s: Status): string | null {
  if (s.pause!.until_unix !== last.until) last = { until: s.pause!.until_unix, error: '' };
  if (s.error !== 'offline' && (s.clock_off_s || clockSet(s))) { last.error = ''; return null; } // the clock's doing, whatever the code says
  if (s.error) last.error = s.error;
  return s.error || (last.error === 'offline' ? null : last.error || null);
}

export const endPause = <T>() => { noteAsk(); return rpc<T>('pause.end'); };

let can = false, always = false; // as the last screen knew it: a new one starts from there
// Home and the tray's panel: the button "Pause", the list and the question. The screen has `live`, apply() and sync().
export function withPause(Base: any) {
  return class WithPause extends Base {
    seq = order(); // apply() says heard
    pzOff: Promise<UnlistenFn>[] = [];
    componentDidMount() {
      super.componentDidMount?.();
      this.pzOff = [
        listen<{ kill_switch?: string }>('mg://settings', (e) => this.pzSettings(e.payload)),
        listen<{ up: boolean }>('mg://service', (e) => { if (e.payload.up) void this.pzLook(); }), // another version of it, perhaps
      ];
      void this.pzLook();
      document.addEventListener('keydown', this.pzKey, true);
      document.addEventListener('click', this.pzAway);
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      clearTimeout(this.pzLate);
      clearTimeout(this.pzSaid);
      this.pzOff.forEach((p) => void p.then((un) => un()));
      document.removeEventListener('keydown', this.pzKey, true);
      document.removeEventListener('click', this.pzAway);
    }
    pzSettings(r: { kill_switch?: string }) { if (r.kill_switch) { always = r.kill_switch === 'always'; this.forceUpdate(); } }
    // A service from before the pause has no such method, and then there is no button. Asked without a length, a newer one refuses and does nothing.
    async pzLook() {
      const knows = await rpc('pause').then(() => true, (e) => (e?.code === 'bad_params' ? true : e?.code === 'unknown_method' ? false : null));
      if (knows !== null) { can = knows; this.forceUpdate(); }
      await rpc<{ kill_switch?: string }>('settings.get').then((r) => this.pzSettings(r), () => {});
    }
    pz() { return pauseOf(this.live, can && this.live?.route !== 'bypass', always); } // the bypass has nothing to pause
    pzUi(): string { return this.state?.pzUi ?? 'none'; }
    // what a new status leaves of the list, the question and the two lines
    pzNext(s: Status) {
      if (!paused(s)) this.pzLeft();
      const ui = this.pzUi();
      return ui === 'none' || ui === 'busy' || (ui === 'gone' ? s.state === 'off' : s.state === 'connected') ? {} : { pzUi: 'none' };
    }
    pzLate: ReturnType<typeof setTimeout> | undefined;
    pzSaid: ReturnType<typeof setTimeout> | undefined; // the two lines of a pause that was not made go by themselves
    // what has the focus next may be drawn a moment later, when it comes with the service's answer
    pzFocus(where: string, left = 5) {
      clearTimeout(this.pzLate);
      this.pzLate = setTimeout(() => {
        const it = document.querySelector<HTMLElement>(where);
        if (it) it.focus({ preventScroll: true }); else if (left) this.pzFocus(where, left - 1);
      }, left < 5 ? 40 : 0);
    }
    // the card of a pause goes with the button that was pressed on it, so the focus goes to the power button
    pzLeft() { if (document.activeElement?.closest?.('.pz-on .fw-b, .pz-orb, .pz-b2 .acts')) this.pzFocus('.pw, .fw-pw, .fy-orb'); }
    pzOpen() { if (this.pzUi() !== 'busy') { this.setState({ pzUi: 'open' }); this.pzFocus('.pz-op'); } }
    pzNo() { this.setState({ pzUi: 'none' }); this.pzFocus('.pz-b, .fy-pzb'); }
    pzAsk(k: number) { this.setState({ pzUi: 'ask', pzT: k }); this.pzFocus('.pz-ask .lsb, .fy-pzq button'); } // on "Cancel"
    pzPick(k: number) { if (always) this.pzAsk(k); else void this.pzSet(k, false); }
    async pzSet(k: number, confirmed: boolean) {
      if (this.pzUi() === 'busy') return;
      this.setState({ pzUi: 'busy', pzT: k });
      this.pzFocus('.pz-b');
      noteAsk();
      const newest = this.seq.ask();
      try {
        const s = await rpc<Status>('pause', { for: TERMS[k], confirmed });
        this.setState({ pzUi: 'none' });
        if (newest()) this.apply(s); else if (!paused(this.live)) return;
        this.pzFocus('.pz-on .fw-b .cta, .pz-b2 .acts:not(.hide) .pri');
      } catch (e: any) {
        if (e?.code === 'needs_confirm') { always = true; return this.live?.state === 'connected' ? this.pzAsk(k) : this.setState({ pzUi: 'none' }); }
        if (e?.code === 'unknown_method') can = false;
        // "VPN is still on" is said only when the service says so
        const last = this.seq.ask(), now = downOf(e) ? null : await rpc<Status>('status').catch(() => null);
        if (!now) this.sync(); else if (last()) this.apply(now);
        const s: Status | null = now && this.live;
        this.setState({ pzUi: !s || !can || s.route === 'bypass' ? 'none' : s.state === 'connected' ? 'fail' : s.state === 'off' && e?.code === 'not_on' ? 'gone' : 'none' });
        clearTimeout(this.pzSaid);
        this.pzSaid = setTimeout(() => { if (['fail', 'gone'].includes(this.pzUi())) this.setState({ pzUi: 'none' }); }, 15_000);
      }
    }
    // a click beside the list closes it (the tray's button is not there any more when its own click arrives)
    pzAway = (e: MouseEvent) => { if (this.pzUi() === 'open' && !(e.target as Element).closest('.pz, .fy-pz, .fy-pzb')) this.setState({ pzUi: 'none' }); };
    pzKey = (e: KeyboardEvent) => {
      // Enter held down presses again and again, and the focus moves on with each: it would pause, end the pause and switch the VPN off
      if (e.repeat && e.key === 'Enter') return e.preventDefault();
      const ui = this.pzUi();
      if (this.live?.state !== 'connected' || ui !== 'open' && ui !== 'ask') return;
      if (e.key === 'Escape') { e.preventDefault(); e.stopImmediatePropagation(); return this.pzNo(); }
      const all = [...document.querySelectorAll<HTMLElement>(ui === 'open' ? '.pz-op' : '.pz-ask .cf-a button, .fy-pzq button')], i = all.indexOf(document.activeElement as HTMLElement);
      const step = document.querySelector('[dir=rtl]') ? -1 : 1;
      let to: number | undefined;
      if (ui === 'ask') { if (e.key === 'Tab') to = i + (e.shiftKey ? -1 : 1); } // the question is answered before anything else
      else if (e.key === 'Tab' && !document.querySelector('.fy-pz')) this.setState({ pzUi: 'none' });
      else to = ({ ArrowRight: i + step, ArrowLeft: i - step, ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: all.length - 1 } as Record<string, number>)[e.key];
      if (to === undefined || !all.length) return;
      e.preventDefault();
      all[i < 0 && e.key !== 'End' ? 0 : (to + all.length) % all.length].focus(); // from elsewhere: to the first
    };
    // the design words the button, the list and the question; what they do is the service's
    pzVals(v: any) {
      const ui = this.pzUi(), k = this.state?.pzT ?? 0;
      v.pz = { ...v.pz, toggle: once(() => (ui === 'open' ? this.pzNo() : this.pzOpen())), go: once(() => this.pzOpen()), no: once(() => this.pzNo()), yes: once(() => void this.pzSet(k, true)),
        list: v.pz.list.map((x: object, i: number) => ({ ...x, go: once(() => this.pzPick(i)) })) };
    }
  };
}
