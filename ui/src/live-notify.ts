// Windows notifications, shown by the main window while it runs (in the tray too): only when something needs the
// user's attention. The switches are the window's own (Settings > Notifications); the service knows nothing of them.
import { asks } from './asks';
import { askMark, askOf, askSeen, renewedNow, type Sub, type Switched } from './live';
import { tellDamage } from './live-damaged';
import { invoke, listen, mask } from './live-hide';
import { words } from './live-i18n';
import { switchLine } from './live-moves';
import { pauseEnded, type Pause } from './live-pause';
import { order, type Portal } from './live-portal';
import { bypassFailed } from './why';
import { version } from '../package.json';

// "Update installed": the design's words, with the version this build is
const UPDATED: Record<string, [(v: string) => string, string]> = {
  en: [(v) => `Mistgate updated to ${v}`, 'The new version is installed and already running.'],
  ru: [(v) => `Mistgate обновлён до ${v}`, 'Новая версия установлена и уже работает.'],
  zh: [(v) => `Mistgate 已更新到 ${v}`, '新版本已安装并正在运行。'],
  fa: [(v) => `‏Mistgate به نسخه ${v} به‌روز شد`, 'نسخه جدید نصب شده و در حال اجراست.'],
  tr: [(v) => `Mistgate ${v} sürümüne güncellendi`, 'Yeni sürüm kuruldu ve çalışıyor.'],
};

type Status = { state: string; server: string; server_id?: string; protocol: string; reason?: string; switched?: Switched; renewed_unix?: number; portal?: Portal; pause?: Pause; route?: string; cannot_close?: boolean; perhaps_closed?: boolean };
export type NotifyKey = 'nt' | 'n0' | 'n1' | 'n2' | 'n3' | 'n4';

const get = (key: string) => { try { return localStorage.getItem(key) ?? ''; } catch { return ''; } };
const set = (key: string, value: string) => { try { localStorage.setItem(key, value); } catch { /* lasts this start */ } };
// every switch is on until the user turns it off
export const notifyOn = (key: NotifyKey) => get(key) !== '0';
export const setNotify = (key: NotifyKey, on: boolean) => set(key, on ? '1' : '0');

const put = async (key: NotifyKey, title: string, body: string) => { if (notifyOn('nt') && notifyOn(key)) await invoke('notify', { title, body }); };
const show = (key: NotifyKey, title: string, body: string) => void put(key, title, body).catch(() => {});

// The network asks to sign in: once for each finding, and only when the window is not on the screen (Home says it there).
// A press opens the window and nothing else. No switch of its own in Settings: the main one only.
function signIn({ portal }: Status) {
  if (portal?.state !== 'found' || get('ntf.portal') === String(portal.found_unix)) return;
  set('ntf.portal', String(portal.found_unix));
  if (document.hidden) show('nt', ...words().notify.portal);
}

// A pause is over and the VPN did not come back: once for each pause, also when the window starts later. The person counts on
// that VPN as on one that was lost, so the switch is that of "Connection lost". What the pause does by itself is no news:
// neither "lost" nor "switched to another path" comes of it.
function pauseFailed(s: Status) {
  if (!pauseEnded(s) || !s.pause!.failed || get('ntf.pause') === String(s.pause!.until_unix)) return;
  set('ntf.pause', String(s.pause!.until_unix));
  const { title, open, closed, maybe } = words().notify.pause;
  show('n0', title, s.perhaps_closed ? maybe : s.pause!.open ? open : closed);
}

// What came of a press of the hotkey, for nobody may be looking at the window. That the VPN is off is said once it is, that it is
// on once it has connected, by that press and no later one: the main switch only, as above. What failed has no words of its own:
// Home opens (the bypass's page for the bypass) and says why, once for a press, and not when the VPN was switched on or off elsewhere since.
let press: { from: number; sent: '' | 'on' | 'off'; runs: boolean; bypass: boolean } | null = null; // from: asks() at the press; runs: the service has begun on it; bypass: it was for the bypass, not the VPN
const ours = () => !!press && asks() <= press.from + (press.sent ? 1 : 0);
const alive = (s: Status) => ['connected', 'connecting', 'reconnecting'].includes(s.state);
export const hotkeyPressed = () => { press = { from: asks(), sent: '', runs: false, bypass: false }; };
// Right before its request goes out. false: somebody else has asked meanwhile, and the press is forgotten. from: the count so far, when the press itself has added to it
export function hotkeySends(what: 'on' | 'off', bypass = false, from = press?.from) {
  if (press && asks() === from) Object.assign(press, { sent: what, bypass, from }); else press = null;
  return !!press;
}
export function hotkeyAnswer(s: Status | null) { // null: refused, or not answered in time
  if (press && s && alive(s)) press.runs = true; else failed(s);
}
export const hotkeyOver = () => { press = null; }; // something newer holds: nothing to say of this press
export function hotkeyOff(s: Status) {
  const { off, closed } = words().notify.hotkey;
  if (ours() && ['off', 'blocked'].includes(s.state)) show('nt', s.state === 'blocked' && !s.cannot_close && !s.perhaps_closed ? closed : off, '');
  press = null;
}
function failed(s: Status | null) {
  if (ours() && (!s || ['error', 'blocked'].includes(s.state))) void invoke('show_main', { screen: press?.bypass || bypassFailed(s) ? 'Bypass' : 'Main' });
  press = null;
}
function cameOn(s: Status) {
  if (press?.sent !== 'on') return false;
  if (!ours()) press = null;
  else if (alive(s) && s.state !== 'connected') press.runs = true;
  else if (press.runs && !alive(s)) failed(s);
  if (!press?.runs || s.state !== 'connected') return false;
  const mine = press.bypass === (s.route === 'bypass');
  if (mine || press.bypass) press = null; // a VPN that is on is the end of a press for the bypass too
  return mine && s.route !== 'bypass'; // that the bypass is on has no words
}

const LOST_AFTER = 30_000;

export function startNotify() {
  // ---- the app itself: this start is the first of a new version
  const before = get('ver');
  set('ver', version);
  if (before && before !== version) { const [title, body] = UPDATED[document.documentElement.lang] ?? UPDATED.en; show('n4', title(version), body); }

  // ---- the connection: lost for over 30 s, and back on another way
  let was: Status | null = null; // the last connected state
  let list: Sub[] = []; // to name its server as the window does
  let lostTimer = 0;
  const status = (s: Status) => {
    signIn(s);
    pauseFailed(s);
    const ours = cameOn(s);
    if (s.state === 'connected') {
      window.clearTimeout(lostTimer);
      lostTimer = 0;
      if (ours) show('nt', words().notify.hotkey.on, ''); // and not that it is on another path as well
      // the same session came back on another server or protocol: the service moved it
      else if (was && (was.server_id !== s.server_id || was.protocol !== s.protocol) && was.server_id && s.server_id) {
        const { backup, moved } = words().notify;
        // the reason is said only when it is of this move: a note of an earlier one stays in the status, this one's is new and
        // says where the VPN has just been
        const x = s.switched, known = !!x && Date.now() / 1000 - x.unix < 60 && x.from_server === was.server && x.from_protocol === was.protocol;
        const { kind, name, why } = switchLine(known ? s : { ...s, switched: { from_server: was.server, from_protocol: was.protocol, reason: '', unix: 0 } }, list);
        show('n1', (known ? backup : moved)[0], kind === 'path' ? words().mv.pathNote(name, known ? why : '') : known ? backup[1](name, why) : moved[1](name));
      }
      // it came back by itself after a renewal: said once, the status comes again with every change
      if (renewedNow(s.renewed_unix) && get('ntf.renewed') !== String(s.renewed_unix)) {
        set('ntf.renewed', String(s.renewed_unix));
        const [, title, text] = words().renewed;
        show('n2', title, text);
      }
      was = s;
    } else if (s.state === 'reconnecting') {
      if (was && !lostTimer) lostTimer = window.setTimeout(() => { const [title, body] = words().notify.lost; show('n0', title, body); }, LOST_AFTER);
    } else {
      // off, a pause, an error the user sees in the window, or a new connect of their own: not "the same session"
      window.clearTimeout(lostTimer);
      lostTimer = 0;
      was = null;
    }
  };
  void listen<Status>('mg://status', (e) => { said.heard(); status(e.payload); });
  const said = order(), newest = said.ask();
  void invoke<Status>('rpc', { method: 'status', params: {} }).then((s) => { if (!newest()) return; signIn(s); pauseFailed(s); if (s.state === 'connected') was = s; }, () => {});

  // ---- a damaged file (docs/ipc.md, "Damaged files"): the service finds it at its start, before or after the window's. No
  // switch of its own in Settings: the main one only
  const damaged = tellDamage((title, why) => put('nt', title, why));
  // asked once the service's start can be heard: a start in between would be missed
  void listen<{ up: boolean }>('mg://service', (e) => { if (e.payload.up) damaged(); }).then(damaged, damaged);

  // ---- the subscriptions: about to end (once a day each), and this PC removed
  const removed = new Set<string>();
  let first = true;
  const subs = (all: Sub[]) => {
    list = all;
    const w = words(), now = Date.now() / 1000, today = new Date().toDateString();
    const shown = (list.find((u) => u.id === get('sub')) ?? list[0])?.id;
    for (const u of list) {
      const days = Math.ceil((u.expire_unix - now) / 86400);
      if (u.expire_unix > 0 && days >= 1 && days <= 3 && get('ntf.end.' + u.id) !== today) {
        set('ntf.end.' + u.id, today);
        // while personal things are hidden, neither whose it is nor how long it lasts: they are on the screen like the rest
        show('n2', w.notify.ends[0](mask(w.days(days)), mask(String(days))), w.notify.ends[1](mask(u.name), mask(w.date(u.expire_unix))));
      }
      const gone = u.error === 'device_removed';
      // not at start: the window already says so, and it happened while nobody watched
      if (gone && !removed.has(u.id) && !first) show('n3', w.notify.removed[0], w.notify.removed[1](mask(u.name)));
      if (gone) removed.add(u.id); else removed.delete(u.id);
      // support asked for diagnostics: once for each request, and only for the subscription on the screen, where the
      // message is. Never support's own words: anyone near the screen reads a notification. It has no switch of its own
      // in Settings: the main one only.
      const q = u.id === shown ? askOf(u) : undefined;
      if (q && !askSeen('ask.ntf', q.id)) { askMark('ask.ntf', q.id); show('nt', w.ask.title, w.ask.why); }
    }
    first = false;
  };
  let told = false; // the service has sent a list by itself: the answer to the first question may be an older one
  void listen<{ subs: Sub[] }>('mg://subs', (e) => { told = true; subs(e.payload.subs); });
  // the window may start before the service: then the list comes with it, for the names only
  void listen<{ up: boolean }>('mg://service', (e) => { if (e.payload.up && !list.length) void invoke<{ subs: Sub[] }>('rpc', { method: 'subs.list', params: {} }).then((r) => { if (!list.length) list = r.subs; }, () => {}); });
  void invoke<{ subs: Sub[] }>('rpc', { method: 'subs.list', params: {} }).then((r) => { if (!told) subs(r.subs); }, () => { first = false; });
}
