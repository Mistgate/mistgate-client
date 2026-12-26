// What the button of "What to do" does (Diagnostics): the action, the wait for its end, and what is left of it when the
// person goes to another screen and comes back. what.ts says whether it helped; live-diag.ts draws it.
import { invoke } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import { connectVPN, pref } from './live-settings';
import type { Card, Cause, Diag, Result } from './what';

type Status = { state: string; error?: string; step?: string; server?: string; server_id?: string; cannot_close?: boolean; perhaps_closed?: boolean };
type How = 'connect' | 'check' | 'sub';
// ask: the person does something outside the window (a page, the clock); checking; done; fail: no answer to judge by
export type Job = {
  phase: 'ask' | 'checking' | 'done' | 'fail';
  how: How; from: Cause; card: Card; // the card the button was pressed on
  to?: string; name?: string; // the server gone over to
  refresh?: boolean; // connect: the subscription is asked for first
  at: number; // the check whose result the end belongs to
  until: number; // no longer than this on the screen
  helped?: boolean;
  on?: boolean; // connect: it has connected
  back?: string; // the server chosen before
  then?: boolean; // check: VPN did not come on, and if what hindered it is gone, it is tried again
};
const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
const LIMIT: Record<How, number> = { connect: 150_000, check: 180_000, sub: 45_000 }, KEEP = 30 * 60_000;
const NO_REPLY = ['', 'offline', 'fetch_failed', 'service_error', 'service_down', 'timeout']; // of subs.refresh: anything else is an answer

// One for the window: the screen is built again on every visit.
export const work = {
  job: null as Job | null,
  tried: [] as string[], failed: 0, at: 0, gone: false, // see Prefs in what.ts; `at`: the check they belong to
  undone: null as Pick<Diag, 'state' | 'error'> | null, // what our cancelled check took the place of
  draw: () => {},
};
let spoiled = false, latest: Status | null = null, before = ''; // the last check saw a wrong clock or another VPN; the status and its server at the press
let seq = 0, timer: ReturnType<typeof setTimeout> | undefined, moved = false, sent = false, foreign = false, was = '', undo: (() => void) | null = null;
const show = (job: Job | null) => { work.job = job; work.draw(); };
export function drop() { seq++; clearTimeout(timer); work.job = null; }
function end(phase: 'done' | 'fail', more?: Partial<Job>) {
  clearTimeout(timer);
  seq++;
  if (work.job) show({ ...work.job, ...more, phase, until: Date.now() + KEEP });
}
export function ask(job: Pick<Job, 'how' | 'from' | 'card' | 'at'>) { drop(); show({ ...job, phase: 'ask', until: Date.now() + KEEP }); }

let hears: Promise<unknown> | null = null;
const hear = () => (hears ??= Promise.all([
  listen<Status>('mg://status', (e) => onStatus(e.payload)),
  listen<Diag>('mg://diag', (e) => onDiag(e.payload)),
  listen<{ up: boolean }>('mg://service', (e) => { if (!e.payload.up && work.job?.phase === 'checking') end('fail'); }),
]).catch(() => { hears = null; }));

// The attempt is over: connected, or failed. `reconnecting` goes on by itself, so there a failure is an error with no step;
// it counts only after our own attempt was seen, for the error before it stays in the status until then.
function onStatus(s: Status) {
  latest = s;
  if (s.state === 'connected' && s.server_id) work.tried = work.tried.filter((id) => id !== s.server_id);
  const j = work.job;
  if (j?.phase !== 'checking' || j.how !== 'connect' || !sent) return;
  if (j.to && s.server && s.server === before && before !== j.to) return; // the attempt that ran before the press, about its own server
  if (s.state === 'connecting' || s.step) moved = true;
  else if (!moved) return;
  else if (s.state === 'off') show((drop(), null)); // switched off elsewhere
  else if (s.state !== 'reconnecting' || s.error) {
    if (s.state !== 'connected') {
      if (j.to && ['no_server_answers', 'server_not_found'].includes(s.error ?? '')) work.tried = [...work.tried, j.to];
    }
    end('done', { on: s.state === 'connected' });
  }
}
function onDiag(s: Diag) {
  const j = work.job;
  if (j?.phase !== 'checking' || j.how !== 'check' || !sent) return;
  if (s.state === 'running') moved = true;
  else if (!moved) return;
  else if (s.state === 'failed' && s.error === 'cancelled') show((drop(), null));
  else if (j.then && latest?.state === 'error' && s.state === 'done' && !s.result?.clock_off_s && !s.result?.neighbours?.some((x) => x.up)) {
    onResult(s.result);
    void start({ how: 'connect', from: j.from, card: j.card, at: s.result?.at_unix ?? 0 }, latest, s, true);
  } else { j.at = s.result?.at_unix ?? 0; end(s.state === 'failed' && !['offline', 'no_subscription'].includes(s.error) ? 'fail' : 'done'); }
}
export function onResult(r: Result | null) { 
  if (!r || r.at_unix === work.at) return;
  const spoils = !!r.clock_off_s || !!r.neighbours?.some((x) => x.up);
  Object.assign(work, { tried: [], failed: 0, at: r.at_unix, gone: !spoils && (spoiled || work.gone) });
  spoiled = spoils;
}

// status, diag: as they are at the press
export async function start(job: Pick<Job, 'how' | 'from' | 'card' | 'to' | 'name' | 'refresh' | 'at' | 'back' | 'then'>, status: Status | null, diag: Diag, goesOn = false) {
  if (work.job?.phase === 'checking' && !goesOn) return;
  drop();
  const mine = ++seq, alive = () => mine === seq;
  moved = sent = false;
  // An attempt that runs already, a network that is held closed or may be, or one that is open for a sign-in only:
  // cancelling ours must neither break nor open it.
  latest = status; before = status?.server ?? '';
  foreign = ['reconnecting', 'connecting', 'sign_in'].includes(status?.state ?? '') || status?.state === 'blocked' && status.error !== 'kill_switch' || !!status?.cannot_close || !!status?.perhaps_closed;
  was = job.back ?? pref.get('server');
  undo = null;
  work.undone = null;
  timer = setTimeout(() => { if (alive()) end('fail'); }, LIMIT[job.how]);
  show({ ...job, back: was, phase: 'checking', until: Date.now() + LIMIT[job.how] });
  const sub = pref.get('sub');
  try {
    await hear();
    if (!alive()) return;
    if (job.how === 'check') {
      sent = true;
      work.undone = { state: diag.state, error: diag.error };
      const s = await rpc<Diag>('diag.run', { sub });
      if (alive()) { moved = true; onDiag(s); }
      return;
    }
    if (job.how === 'sub' || job.refresh) {
      const id = sub || (await rpc<{ subs: { id: string }[] }>('subs.list')).subs[0]?.id;
      await rpc('subs.refresh', { id }).catch((e) => { if (NO_REPLY.includes(String(e?.code ?? ''))) throw e; });
      if (!alive()) return;
      if (job.how === 'sub') return end('done');
    }
    if (job.to) pref.set('server', job.to);
    sent = true;
    const back = was, theirs = foreign, to = job.to;
    const stop = () => void (!theirs ? rpc('disconnect') : to ? connectVPN({ server: back || 'auto', sub }) : Promise.resolve()).catch(() => {}); // the attempt that ran before goes on, to its own server
    const s = await connectVPN({ server: pref.get('server') || 'auto', sub }) as Status;
    if (alive()) { moved = true; undo = stop; if (s?.state !== 'reconnecting') onStatus(s); }
    else if (cancelled === mine && work.job?.phase !== 'checking') stop(); // cancelled while it was being asked for: only now is there something to stop
  } catch { if (alive()) end('fail'); }
}

let cancelled = 0;
export function cancel() {
  const j = work.job;
  if (j?.phase !== 'checking') return;
  cancelled = seq;
  const asked = sent, stop = undo;
  drop();
  if (j.how === 'check') { if (asked) void rpc('diag.cancel').catch(() => {}); } else { if (j.to) pref.set('server', was); stop?.(); }
  work.draw();
}
