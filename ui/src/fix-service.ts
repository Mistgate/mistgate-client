// "Fix it" on Home when the service does not answer: Windows asks for the administrator's rights and the service is
// started. Kept here, not on Home: the person may look at another screen meanwhile.
import { invoke } from '@tauri-apps/api/core';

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
