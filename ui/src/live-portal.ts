// A network that asks to sign in on its page (docs/ipc.md, "A network that asks to sign in"): which of the design's cards
// the service's status means, the time left while the network is open, and what the buttons ask for. Shared by Home, the
// strip on the other screens and the tray.
import { invoke } from '@tauri-apps/api/core';
import { endPause, paused, pauseEnded, pauseOf, toMidnight, type Pause } from './live-pause';
import { pref } from './live-settings';
import { unblock } from './unblock';

export type Portal = { state: string; held: boolean; found_unix: number; until_unix?: number };
type Status = { state: string; error?: string; route?: string; portal?: Portal; pause?: Pause; cannot_close?: boolean; perhaps_closed?: boolean; gone?: boolean };

const AWAY = 'portal.away'; // the finding the person has put aside, by its found_unix

// cpa: a sign-in is wanted and the network is held; cpe: wanted, and a browser gets to the page as things are; cpb: the
// network is open; cpf: open, and it does not close; cpc: signed in, connecting; cpd: closed again. '': no card, the
// status speaks for itself. Whether a reason of its own goes before the sign-in is the service's to say: it drops `portal`.
// `mine`: the person's own connect runs, so its steps are shown and not the card.
export function portalCard(s?: Status | null, mine = false): string {
  const p = s?.portal;
  if (!p || s!.route === 'bypass') return '';
  if (p.state === 'open') return s!.error === 'cannot_close' ? 'cpf' : 'cpb';
  if (!['reconnecting', 'blocked', 'error'].includes(s!.state)) return '';
  if (p.state === 'passed') return s!.state === 'reconnecting' ? 'cpc' : ''; // blocked, failed: no attempt runs
  if (mine || !['found', 'closed'].includes(p.state) || pref.get(AWAY) === String(p.found_unix)) return '';
  return !p.held ? 'cpe' : p.state === 'closed' ? 'cpd' : 'cpa'; // not held: portal.open would refuse, the page is there anyway
}
export const netOpen = (s?: Status | null) => ['cpb', 'cpf'].includes(portalCard(s));
// Whether the service says that traffic goes out beside the VPN now. Not what a kill switch setting would mean: the status
// of an attempt (connecting, reconnecting) does not say whether the attempt holds the network. Where the firewall refuses
// (`cannot_close`) it is open, unless the rules before may be there still (`perhaps_closed`). `gone`: the service does not answer.
// In a pause, and after it until the VPN is up, the service does say it (`pause.open`).
export const knownOpen = (s?: Status | null) => !!s && !s.gone && !s.perhaps_closed
  && (['off', 'error', 'sign_in'].includes(s.state) || (paused(s) || pauseEnded(s) && ['connecting', 'reconnecting'].includes(s.state)) && s.pause!.open || s.state === 'connected' && s.route === 'bypass');
// The strip in the title bar. open: for a sign-in; bad: for one, and it does not close; stuck: without one, though the kill
// switch wants it closed: nothing to press, the service goes on trying. maybe: the same, but the network may be closed all
// the same (docs/ipc.md, `perhaps_closed`), so there is "Unblock internet". pause: the VPN is paused. A sign-in goes first, since its
// minutes are few; the service never says it, or that the network does not close, in a pause. After the pause the others count.
export function stripOf(s?: Status | null): string {
  const card = portalCard(s);
  return card === 'cpf' ? 'bad' : card === 'cpb' ? 'open' : paused(s) ? 'pause' : !s?.cannot_close ? 'closed' : s.perhaps_closed ? 'maybe' : 'stuck';
}
export const secondsLeft = (s?: Status | null) => Math.max(0, Math.ceil((s?.portal?.until_unix ?? 0) - Date.now() / 1000));

// Draws on every full second while it is switched on: the count skips no number and stands on none.
export function ticker(draw: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const next = () => { timer = setTimeout(() => { next(); if (!document.hidden) draw(); }, 1000 - (Date.now() % 1000)); };
  return (on: boolean) => { clearTimeout(timer); if (on) next(); };
}

// Which status is the newest. An answer counts only when nothing was heard since it was asked for: no event, and no later
// question. The service tells each change by an event, so an answer left out loses nothing.
export function order() {
  let n = 0;
  return { heard: () => { n++; }, ask: () => { const mine = ++n; return () => mine === n; } };
}

// The card changes under the pointer: the second half of a double click must not press the button that took the place.
export const once = (press: () => void) => (e?: { detail?: number }) => { if ((e?.detail ?? 0) < 2) press(); };

export const openPage = () => void invoke('open_sign_in').catch(() => {});
// The network first, then the browser. A press while the answer is awaited is the same press: one page. It is about this
// network again: when it closes, that is told, whatever was put aside before.
let opening: Promise<unknown> | null = null;
export const openNet = <T>() => (opening ??= invoke('rpc', { method: 'portal.open', params: {} })
  .then((s) => { openPage(); pref.set(AWAY, ''); return s; }).finally(() => { opening = null; })) as Promise<T>;
// without a sign-in; after one the window connects, and the service closes the network first
export const closeNet = <T>() => invoke<T>('rpc', { method: 'portal.close', params: {} });
// The strip's button: "Unblock internet" in maybe, "Turn on now" in a pause, "Close now" with a sign-in. Its answer is the
// status afterwards.
export const pressStrip = <T>(s?: Status | null) => (stripOf(s) === 'pause' ? endPause<T>() : stripOf(s) === 'maybe'
  ? unblock({ error: '', ...s! }).then(() => invoke<T>('rpc', { method: 'status', params: {} })) : closeNet<T>());
export function putAway(s?: Status | null) {
  pref.set(AWAY, String(s?.portal?.found_unix ?? ''));
  window.dispatchEvent(new Event('mg-portal')); // the tray's hint says the same
}

// The strip on every screen but Home (which has the card, and its own strip where there is none): there while the network
// is open, and the time goes on in it.
export function withStrip(Base: any) {
  return class WithStrip extends Base {
    gone = false; // another screen is open: a late answer must not start the count again
    netNow: Status | null = null;
    seq = order();
    count = ticker(() => this.setState({ netLeft: secondsLeft(this.netNow) }));
    night: ReturnType<typeof setTimeout> | undefined; // the pause's words change at midnight
    componentWillUnmount() {
      super.componentWillUnmount?.();
      this.count(false);
      clearTimeout(this.night);
      this.gone = true;
    }
    status(s: Status | null) {
      this.seq.heard();
      this.netNow = s;
      this.setState({ strip: stripOf(s), netLeft: secondsLeft(s), pz: pauseOf(s) });
      this.count(netOpen(s) && !this.gone);
      this.midnight();
    }
    midnight() {
      clearTimeout(this.night);
      if (paused(this.netNow) && !this.gone) this.night = setTimeout(() => { this.setState({ pz: pauseOf(this.netNow) }); this.midnight(); }, toMidnight());
    }
    renderVals() {
      const v = super.renderVals(), s = this.netNow;
      const read = () => invoke<Status>('rpc', { method: 'status', params: {} });
      v.nb.close = once(() => { const newest = this.seq.ask(); void pressStrip<Status>(s).catch(read).then((x) => { if (newest()) this.status(x); }, () => {}); }); // refused: what is true
      return v;
    }
  };
}
