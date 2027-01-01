// "Fix it" on Home when the service does not answer: Windows asks for the administrator's rights and the service is
// started. Kept here, not on Home: the person may look at another screen meanwhile.
import { invoke } from './live-hide';

export const START_WAIT = 15_000; // the service was started: how long until it must have answered
// '' before a press, then ask (Windows asks), deny (no rights were given), fail (it did not start)
export type FixStep = '' | 'ask' | 'deny' | 'fail';
let step: FixStep = '', run = 0, timer: ReturnType<typeof setTimeout> | undefined;
let changed = () => {};
export const fixStep = () => step;
export const onFixStep = (f: () => void) => { changed = f; };
const put = (next: FixStep) => { if (step !== next) { step = next; changed(); } };

export async function fixService() {
  if (step === 'ask') return;
  const mine = ++run;
  put('ask');
  const said = await invoke<string>('fix_service').catch(() => 'failed');
  if (mine !== run) return; // the service answered meanwhile
  if (said === 'started') timer = setTimeout(() => put('fail'), START_WAIT);
  else put(said === 'denied' ? 'deny' : 'fail');
}
// The service answers, whoever started it
export function serviceUp() {
  run++;
  clearTimeout(timer);
  put('');
}

// Whether the service answers, for Home and the icon alike: the one that has asked tells the other. '' is an answer, else the
// code of the call that got none. That one says nothing when the service has answered anybody since the call began
type Hear = (code: string) => void;
let known = '', answers = 0;
export function onService(hear: Hear) {
  const on = (e: Event) => { const { code, by } = (e as CustomEvent<{ code: string; by: Hear }>).detail; if (by !== hear) hear(code); };
  window.addEventListener('mg-service', on);
  return () => window.removeEventListener('mg-service', on);
}
export const serviceDown = () => !!known;
export const answered = () => answers; // to be kept when a call begins
export function serviceSaid(code: string, by: Hear, since = answers) { // false: it is not so any more
  if (code && since !== answers) return false;
  if (!code) answers++;
  if (code || known) { // else nothing new
    known = code;
    window.dispatchEvent(new CustomEvent('mg-service', { detail: { code, by } }));
  }
  return true;
}
