// The background service of a Mac: what is wrong with it, and how far the way out of it has got. The one place that Home
// (the card, the strip) and Settings (its removal) draw from; a build for Windows has nothing of it.
//
// The shell (src-tauri/src/mac_service.rs) fills it. As long as it has said nothing, whyNow() is null and the window is as it was:
// so it is for good in a build that may not ask for the rights.
//   the event  mg://mac-service  { reason }        each time the reason changes; '' when the service is there and works
//   the command  mac_service  { act: 'state' }  the same { reason }, asked once at the start
//   the command  mac_service  { act, lang }     a button, and the language of the system's request. It answers when all is over (Outcome of elevate_mac.rs; the codes are
//   of core/cmd/mistgate-clientd/commands_darwin.go and of elevate_mac.pl), with one of
//     'done'    Done
//     'denied'  Declined: the person did not give the rights
//     'part'    a removal, the code 12: it has begun and a step of it failed. Files of the service are gone, and it may still run
//     'data'    a removal with the data, the code 13: the service is gone, its data is not
//     'failed'  any other code (1, 11, 70 to 74), NotAsked and Unknown. Of a removal: it has not begun, the service is there. The code
//               1 does not say so by itself, the shell looks at the service's files: 'part' when not all are there
//     a Why     what was found instead: 'list' for the code 10, 'old' for 14, and 'down' when 'allow' has failed (the code 1) and the
//               service does not run. 'allow' stops it and starts it again (startJob of install_darwin.go), and may fail between
//               the two; mg://service does not tell that from an account that is not let in, so the shell has to look
//   No answer, or an unknown one, is 'failed'. 'settings' asks for no rights: 'done' is that the page of macOS has opened, anything
//   else that it has not. 'erase' has to work without the service too: its data may be there still
//
// The damaged list. Its button leads to the question of the removal, which says there that only erasing helps.
//   Erased: the service is to be installed again, and the window's button does that.
//   Removed without erasing: the service is gone and the list is as damaged as it was, so Home says what is so, 'absent'. An
//   installation then ends with the code 10, which is 'list' again, and its button leads to the question with that line
import { onService } from './fix-service';
import { invoke, listen } from './live-hide';

const WHYS = [
  '', // it is there and works
  'absent', // it is not installed
  'old', // an old one that does not start is in the way: it is to be removed first (the code 14)
  'macos', // it is not installed, and nobody is asked for the rights: this macOS is newer than Mistgate
  'place', 'home', // the app is not in Applications; it is in the person's own Applications
  'down', // it is installed and does not answer
  'macos-down', // the same, and nobody is asked for the rights: this macOS is newer than Mistgate
  'off', // it is turned off in the settings of macOS: only the person turns it on again
  'account', // it does not let this account in
  'list', // its list of accounts is damaged
  'outdated', // it works, and is older than the app
  'macos-on', // it works, and nobody is asked for the rights: this macOS is newer than Mistgate
] as const;
export type Why = (typeof WHYS)[number];
export type Act = 'install' | 'allow' | 'remove' | 'erase' | 'settings';
export type Step = '' | 'ask' | 'deny' | 'fail' | 'part'; // '' before a press; ask, macOS asks; deny, no rights were given; fail, it did not come out; part, an old service is removed in part
export type Removal = '' | 'question' | 'wait' | 'deny' | 'fail' | 'done' | 'part' | 'data';

// The button of a reason that asks macOS for the rights. The others have none, or theirs asks for nothing (live-mac-service.ts)
export const ACTS: Partial<Record<Why, Act>> = { absent: 'install', old: 'remove', down: 'install', account: 'allow', outdated: 'install' };
const WORKS: Why[] = ['', 'outdated', 'macos-on', 'place', 'home']; // an answer of the service says nothing against these
export const UP_WAIT = 15_000; // it was installed: how long until it must have answered

let why: Why | null = null, step: Step = '', removal: Removal = '', erase = false, hint = false;
let busy = false; // one act at a time, of all the buttons
let waits = false, timer: ReturnType<typeof setTimeout> | undefined; // installed, and not answered yet
let hung: '' | 'outdated' | null = null; // it takes calls and does not answer them, which the shell cannot tell: what was so before that
let heard: Why | undefined; // what the shell has said while an act was under way: the service is stopped and started in it
const watchers = new Set<() => void>();
const draw = () => watchers.forEach((f) => f());

export const whyNow = () => why;
export const stepNow = () => step;
export const removalNow = () => removal;
export const erases = () => erase;
export const hinted = () => hint; // the damaged list led to the question: only erasing helps there
export function onMacService(f: () => void) { watchers.add(f); return () => { watchers.delete(f); }; }

const isWhy = (x: unknown): x is Why => (WHYS as readonly unknown[]).includes(x);
function set(next: Why | null, at: Step = '') {
  if (next !== 'down') hung = null;
  if (next === why && at === step) return;
  why = next;
  step = at;
  draw();
}
function hear(next: unknown) {
  if (!isWhy(next)) return;
  if (waits && !next) return came();
  if (busy || waits) heard = next;
  else if (next !== why) set(next); // the same reason leaves what was said of the last press
}
// The service answers, whoever started it
function came() {
  clearTimeout(timer);
  waits = false;
  set('');
}
function up() {
  if (busy && hung !== null) heard = hung; // the shell has nothing to say of it: for it the service was there all the time
  if (waits) came();
  else if (!busy && why === 'macos-down') set('macos-on');
  else if (!busy && why && !WORKS.includes(why)) set(why === 'down' && hung || '');
}
// It has fallen silent. Said here only where the window would offer to start it, which takes the rights
function silent(code = '') {
  if (busy) { if (code && hung !== null && heard === hung) heard = undefined; return; } // it was there for a moment
  if (why === 'macos-on') set('macos-down');
  else if (code === 'timeout' && (why === '' || why === 'outdated')) { const was = why; set('down'); hung = was; }
}

export function startMacService() {
  void listen<{ reason?: unknown }>('mg://mac-service', (e) => hear(e.payload?.reason));
  void listen<{ up?: boolean }>('mg://service', (e) => { if (e.payload?.up) up(); else silent(); });
  void listen('mg://status', up);
  onService((code) => { if (code) silent(code); else up(); }); // it was there all the time, and answers again
  invoke<{ reason?: unknown } | null>('mac_service', { act: 'state' }).then((s) => hear(s?.reason), () => {}); // a shell that does not know it says nothing
}

async function order(act: Act): Promise<string> {
  busy = true;
  heard = undefined;
  const said = await invoke<unknown>('mac_service', { act, lang: document.documentElement.lang }).catch(() => 'failed');
  busy = false;
  return typeof said === 'string' ? said : 'failed';
}
// It did not come out: what the shell has said meanwhile is newer than the reason before the press.
// That it is down says nothing new, but where the service was there before the press
function end(at: Step) {
  if (at === 'part') return set(why, at); // that its program is gone does not say that all of it is
  if (heard !== undefined && heard !== why && (heard !== 'down' || why === 'account' || why === 'outdated')) set(heard); else set(why, at);
}

// The button of the card and of the strip, and "Try again" on them
export async function press() {
  const act = why ? ACTS[why] : undefined;
  if (!act || busy || waits) return;
  set(why, 'ask');
  const said = await order(act);
  if (isWhy(said)) set(said);
  else if (said === 'denied') end('deny');
  else if (said !== 'done') end(act === 'remove' && said === 'part' ? 'part' : 'fail');
  else if (act === 'remove') set('absent'); // the old one is gone: the way to the new one is free
  else if (heard === '') set('');
  else {
    waits = true;
    timer = setTimeout(() => {
      waits = false;
      if (why === 'account' && heard === undefined) set('down'); // it was let in, and the service is silent
      else end('fail');
    }, UP_WAIT);
  }
}

// The page of macOS where the person turns the service on again. 'fail': it did not open
export async function openMacSettings() {
  const said = await invoke<unknown>('mac_service', { act: 'settings' satisfies Act }).catch(() => 'failed');
  if (why === 'off') set(why, said === 'done' ? '' : 'fail');
}

function to(next: Removal) { if (removal !== next) { removal = next; draw(); } }
export function askRemoval(fromList = false) { if (!busy && !waits) { erase = false; hint = fromList; to('question'); } }
export function setErase(on: boolean) { if (removal === 'question') { erase = on; draw(); } }
export function closeRemoval() { if (removal !== 'wait') to(''); }
// The question's button, and "Try again" after it: the same as was asked for, with the data only when that was ticked
export async function remove() {
  if (busy || waits || !removal || removal === 'done') return;
  to('wait');
  const said = await order(erase ? 'erase' : 'remove');
  if (isWhy(said)) { set(said); to(''); return; }
  if (said === 'done') set('absent');
  else if (heard !== undefined) set(heard);
  to(said === 'done' ? (hint && !erase ? '' : 'done') : // the list is damaged still: Home says what there is to do
    said === 'denied' ? 'deny' : said === 'part' ? 'part' : said === 'data' && erase ? 'data' : 'fail');
}
// "Try again". Where only erasing helps and it was not ticked, the question comes again, with the line that says so
export const removeAgain = () => { if (hint && !erase) askRemoval(true); else void remove(); };
