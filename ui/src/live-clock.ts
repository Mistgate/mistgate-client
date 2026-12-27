// This PC's clock is wrong (docs/ipc.md, `clock_off_s`): Home and the tray say so in place of the reason of a failure, for
// with a wrong clock no certificate looks valid and the service's code names the certificate. One copy for the window.
import { portalCard, type Portal } from './live-portal';

type Status = { state: string; error?: string; since_unix?: number; step?: string; route?: string; portal?: Portal; clock_off_s?: number };

// How far the clock is ahead (behind: negative) when that is what there is to say, else 0. A network that is not there, a
// sign-in it asks for and an ended subscription go first; `blocked` has its own card, with the button that opens the
// network. `mine`: the person's own connect runs, so its steps are shown.
export function clockOff(s?: Status | null, mine = false): number {
  if (!s?.clock_off_s || mine || s.route === 'bypass' || !['error', 'reconnecting'].includes(s.state)) return 0;
  return ['offline', 'no_subscription'].includes(s.error ?? '') || portalCard(s) ? 0 : s.clock_off_s;
}

// The clock is set, and nothing has been tried since: the reason the service still names is of before.
let bad = '', tried = false, off = 0;
const nameOf = (s: Status) => [s.state, s.since_unix ?? 0, s.error ?? ''].join(' ');
export const clockSet = (s?: Status | null) => !!s && !!bad && !s.clock_off_s && bad === nameOf(s);
// every status goes through here first; the same one twice changes nothing
export function hearClock(s: Status) {
  if (s.state !== 'connecting') off = s.clock_off_s ?? 0; // connecting, the status does not tell it
  if (s.clock_off_s && s.state !== 'connected') [bad, tried] = [nameOf(s), false]; // coming up, the service takes it back a moment later
  else if (s.step) tried = true;
  else if (tried) bad = ''; // that attempt has failed too: its reason is of now
  if (s.error && !s.step && !s.clock_off_s && !clockSet(s)) asked = false; // a failure of another kind came since
  if (!['error', 'reconnecting', 'connecting', 'blocked'].includes(s.state)) asked = false;
}
// the time as it is, in seconds: by a clock that is ahead every subscription has ended
export const realNow = () => Date.now() / 1000 - off;

// "Set the time" was pressed on Home: once the clock is right, a session that gave up is connected again, once
let asked = false;
export const askClock = () => { asked = true; };
export const askedClock = () => { const was = asked; asked = false; return was; };
