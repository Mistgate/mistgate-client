// The background service of a Mac: what is wrong with it, and how far the way out of it has got. The one place that Home
// (the card, the strip) and Settings (its removal) draw from; a build for Windows has nothing of it.
//
// The shell (Rust) fills it, and does not yet: as long as it has said nothing, whyNow() is null and the window is as it was.
//   the event  mg://mac-service  { reason }        each time the reason changes; '' when the service is there and works
//   the command  mac_service  { act: 'state' }  the same { reason }, asked once at the start
//   the command  mac_service  { act }           a button. It answers when all is over, with one of
//     'done'; 'denied', the person did not give the rights; 'failed'; 'part' or 'data', the service, or only its data, is
//     still there after a removal; or a Why, when that is what it has found. No answer, or an unknown one, is 'failed'
import { onService } from './fix-service';
import { invoke, listen } from './live-hide';

const WHYS = [
  '', // it is there and works
  'absent', // it is not installed
  'old', // an old one that does not start is in the way: it is to be removed first (the code 14)
  'macos', // it is not installed, and nobody is asked for the rights: this macOS is newer than Mistgate
  'place', 'home', // the app is not in Applications; it is in the person's own Applications
  'down', // it is installed and does not answer
  'off', // it is turned off in the settings of macOS: only the person turns it on again
  'account', // it does not let this account in
  'list', // its list of accounts is damaged
  'outdated', // it works, and is older than the app
  'macos-on', // it works, and nobody is asked for the rights: this macOS is newer than Mistgate
] as const;
export type Why = (typeof WHYS)[number];
export type Act = 'install' | 'allow' | 'remove' | 'erase' | 'settings';
export type Step = '' | 'ask' | 'deny' | 'fail'; // '' before a press; ask, macOS asks; deny, no rights were given; fail, it did not come out
export type Removal = '' | 'question' | 'wait' | 'deny' | 'done' | 'part' | 'data';

// The button of a reason that asks macOS for the rights. The others have none, or theirs asks for nothing (live-mac-service.ts)
export const ACTS: Partial<Record<Why, Act>> = { absent: 'install', old: 'remove', down: 'install', account: 'allow', outdated: 'install' };
const WORKS: Why[] = ['', 'outdated', 'macos-on', 'place', 'home']; // an answer of the service says nothing against these
export const UP_WAIT = 15_000; // it was installed: how long until it must have answered

let why: Why | null = null, step: Step = '', removal: Removal = '', erase = false;
let busy = false; // one act at a time, of all the buttons
let waits = false, timer: ReturnType<typeof setTimeout> | undefined; // installed, and not answered yet
let heard: Why | undefined; // what the shell has said while an act was under way: the service is stopped and started in it
const watchers = new Set<() => void>();
const draw = () => watchers.forEach((f) => f());

export const whyNow = () => why;
export const stepNow = () => step;
export const removalNow = () => removal;
export const erases = () => erase;
export function onMacService(f: () => void) { watchers.add(f); return () => { watchers.delete(f); }; }

const isWhy = (x: unknown): x is Why => (WHYS as readonly unknown[]).includes(x);
function set(next: Why | null, at: Step = '') {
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
  if (waits) came();
  else if (!busy && why && !WORKS.includes(why)) set('');
}

export function startMacService() {
  void listen<{ reason?: unknown }>('mg://mac-service', (e) => hear(e.payload?.reason));
  void listen<{ up?: boolean }>('mg://service', (e) => { if (e.payload?.up) up(); });
  void listen('mg://status', up);
  onService((code) => { if (!code) up(); }); // it was there all the time, and answers again
  invoke<{ reason?: unknown } | null>('mac_service', { act: 'state' }).then((s) => hear(s?.reason), () => {}); // today's shell does not know it
}

async function order(act: Act): Promise<string> {
  busy = true;
  heard = undefined;
  const said = await invoke<unknown>('mac_service', { act }).catch(() => 'failed');
  busy = false;
  return typeof said === 'string' ? said : 'failed';
}
// It did not come out: what the shell has said meanwhile is newer than the reason before the press
function end(at: Step) {
  if (heard !== undefined && heard !== why && heard !== 'down') set(heard); else set(why, at);
}

// The button of the card and of the strip, and "Try again" on them
export async function press() {
  const act = why ? ACTS[why] : undefined;
  if (!act || busy || waits) return;
  set(why, 'ask');
  const said = await order(act);
  if (isWhy(said)) set(said);
  else if (said === 'denied') end(why === 'account' ? '' : 'deny'); // there are no words for that one yet: the same card asks again
  else if (said !== 'done') end('fail');
  else if (act === 'remove') set('absent'); // the old one is gone: the way to the new one is free
  else if (heard === '') set('');
  else {
    waits = true;
    timer = setTimeout(() => { waits = false; end('fail'); }, UP_WAIT);
  }
}
// The page of macOS where the person turns the service on again. Nothing here changes by it
export const openMacSettings = () => void invoke('mac_service', { act: 'settings' satisfies Act }).catch(() => {});

function to(next: Removal) { if (removal !== next) { removal = next; draw(); } }
export function askRemoval() { if (!busy && !waits) { erase = false; to('question'); } }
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
  to(said === 'done' ? 'done' : said === 'denied' ? 'deny' : said === 'data' && erase ? 'data' : 'part');
}
