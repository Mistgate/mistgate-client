// A network that asks to sign in on its page (docs/ipc.md, "A network that asks to sign in"): which of the design's cards
// the service's status means, the time left while the network is open, and what the buttons ask for. Shared by Home, the
// strip on the other screens and the tray.
import { invoke } from '@tauri-apps/api/core';
import { pref } from './live-settings';

export type Portal = { state: string; held: boolean; found_unix: number; until_unix?: number };
type Status = { state: string; error?: string; route?: string; portal?: Portal };

const AWAY = 'portal.away'; // the finding the person has put aside, by its found_unix

// cpa: a sign-in is wanted and the network is held; cpe: wanted, and a browser gets to the page as things are; cpb: the
// network is open; cpf: open, and it does not close; cpc: signed in, connecting; cpd: closed again. '': no card.
// `mine`: the person's own connect runs, so its steps are shown and not the card.
export function portalCard(s?: Status | null, mine = false): string {
  const p = s?.portal;
  if (!p || s!.route === 'bypass') return '';
  if (p.state === 'open') return s!.error === 'cannot_close' ? 'cpf' : 'cpb';
  if (!['reconnecting', 'blocked', 'error'].includes(s!.state)) return '';
  if (p.state === 'passed') return 'cpc';
  if (mine || !['found', 'closed'].includes(p.state)) return '';
  if (p.state === 'closed' && p.held) return 'cpd'; // not held any more: portal.open would refuse, the page is there anyway
  return pref.get(AWAY) === String(p.found_unix) ? '' : p.held ? 'cpa' : 'cpe';
}
export const netOpen = (s?: Status | null) => ['cpb', 'cpf'].includes(portalCard(s));
export const secondsLeft = (s?: Status | null) => Math.max(0, Math.ceil((s?.portal?.until_unix ?? 0) - Date.now() / 1000));

// Draws on every full second while it is switched on: the count skips no number and stands on none.
export function ticker(draw: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const next = () => { timer = setTimeout(() => { next(); if (!document.hidden) draw(); }, 1000 - (Date.now() % 1000)); };
  return (on: boolean) => {
    if (on === (timer !== undefined)) return;
    clearTimeout(timer);
    timer = undefined;
    if (on) next();
  };
}

// The card changes under the pointer: the second half of a double click must not press the button that took the place.
export const once = (press: () => void) => (e?: { detail?: number }) => { if ((e?.detail ?? 0) < 2) press(); };

export const openPage = () => void invoke('open_sign_in').catch(() => {});
// The network first, then the browser. A press while the answer is awaited is the same press: one page.
let opening: Promise<unknown> | null = null;
export const openNet = <T>() => (opening ??= invoke('rpc', { method: 'portal.open', params: {} })
  .then((s) => { openPage(); return s; }).finally(() => { opening = null; })) as Promise<T>;
// without a sign-in; after one the window connects, and the service closes the network first
export const closeNet = <T>() => invoke<T>('rpc', { method: 'portal.close', params: {} });
export function putAway(s?: Status | null) {
  pref.set(AWAY, String(s?.portal?.found_unix ?? ''));
  window.dispatchEvent(new Event('mg-portal')); // the tray's hint says the same
}
