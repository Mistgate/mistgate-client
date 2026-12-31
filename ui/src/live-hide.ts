// "Hide personal info" (Settings > Appearance, Ctrl+Shift+H): a picture of the screen can then go to support or into a chat.
// Names, addresses and links give way to dots in what is about to be shown, and only there: what the service said is kept as it
// came, so that nothing with dots can go back to it. Each screen covers what it knows to be personal (mask). What nobody thought
// of is caught on its way to the page (seal, in dc.tsx): every text of the service is taken for personal, unless its field is
// on the list of the safe ones below.
import { invoke as call } from '@tauri-apps/api/core';
import { listen as hear, type EventCallback, type UnlistenFn } from '@tauri-apps/api/event';
import { MAC } from './platform';

export type { UnlistenFn };
export const DOT = '•', DOTS = DOT.repeat(8); // always as many: the length would tell something too

// ---- on or off
// The main window has it for as long as the app runs: its own storage outlives a reload of the page and not a restart. The
// quick panel is another window and is told through the storage they share.
const HERE = 'mg.hide', SHARED = 'hide';
const inTray = () => (globalThis as any).window?.__TAURI_INTERNALS__?.metadata?.currentWindow?.label === 'tray';
const read = () => { try { return (inTray() ? localStorage.getItem(SHARED) : sessionStorage.getItem(HERE)) === '1'; } catch { return false; } };
let on = read();
export const hidden = () => on;
const watchers = new Set<() => void>();
// f: draws anew. The dots are to be everywhere before the next picture of the window, so it is not put off
export function onHide(f: () => void) { watchers.add(f); return () => { watchers.delete(f); }; }

function put(to: boolean) {
  if (to === on) return;
  on = to;
  unseal();
  for (const field of document.querySelectorAll<Field>(SECRET)) if (on) cover(field); else uncover(field);
  for (const f of watchers) f();
}
const share = () => { try { sessionStorage.setItem(HERE, on ? '1' : ''); localStorage.setItem(SHARED, on ? '1' : ''); } catch { /* this window only */ } };
export function hide(to: boolean) {
  put(to);
  share();
}

// Ctrl+Shift+H (Command on a Mac), by the place of the key: "H" is another letter in another layout
export const isHideKey = (e: KeyboardEvent) => e.code === 'KeyH' && (MAC ? e.metaKey : e.ctrlKey) && e.shiftKey && !e.altKey && !(MAC ? e.ctrlKey : e.metaKey);

// The window's start, before anything is drawn
export function startHide() {
  if (inTray()) {
    window.addEventListener('storage', (e) => { if (e.key === SHARED || e.key === null) put(read()); });
    window.addEventListener('focus', () => put(read())); // it was opened: the word of the change may still be on its way
  } else {
    share(); // after a restart it is off, and the panel is to know
    // the row that waits for a hotkey stops the event before, and does not take these keys
    window.addEventListener('keydown', (e) => {
      if (!isHideKey(e) || e.isComposing) return;
      e.preventDefault();
      if (!e.repeat) hide(!on);
    });
  }
  guardFields();
}

// What the row in Settings and the bar in the header of every screen need
export function withHide(Base: any): any {
  return class WithHide extends Base {
    renderVals() {
      return { ...super.renderVals(), hd: { on, c: on ? 'on' : '', a: on ? 'true' : 'false', tog: () => hide(!on), show } };
    }
  };
}
// The bar goes with its button: the focus of the keyboard moves to the screen's own item in the side menu
function show(e?: { detail?: number }) {
  hide(false);
  if (e?.detail === 0) setTimeout(() => { if (document.activeElement === document.body) document.querySelector<HTMLElement>('.rail [aria-current]')?.focus({ preventScroll: true }); });
}

// ---- the dots
export const mask = (v?: string | null) => (on && v ? DOTS : v ?? '');
// The bar's word, in place of the dots, for a screen reader and for a hint: neither shows the real value
const SAID: Record<string, string> = { en: 'Personal info hidden', ru: 'Персональная информация скрыта', zh: '个人信息已隐藏', fa: 'اطلاعات شخصی پنهان است', tr: 'Kişisel bilgiler gizli' };
// Also what stands by something closed in a window that dims all the rest: "Show" at the top cannot be pressed from there
export const said = () => SAID[document.documentElement.lang] ?? SAID.en;
// Why something is closed while the mode is on, and what opens it: beside whatever is closed on a screen
const HOW: Record<string, string> = {
  en: 'Personal info is hidden. Press “Show” at the top', ru: 'Персональная информация скрыта. Нажмите «Показать» вверху', zh: '个人信息已隐藏。请点击顶部的“显示”',
  fa: 'اطلاعات شخصی پنهان است. «نمایش» را در بالا بزنید', tr: 'Kişisel bilgiler gizli. Üstteki “Göster” düğmesine basın',
};
export const how = () => HOW[document.documentElement.lang] ?? HOW.en;
export const spoken = (s: string) => (s.includes(DOTS) ? s.replaceAll(DOTS, said()) : s);
// The same for a text that a module puts into the page by itself
export function putText(at: Element, text: string) {
  const had = at.firstElementChild?.localName === 'mg-dots';
  if (!on || !text.includes(DOTS)) { if (had || at.textContent !== text) at.textContent = text; return; }
  if (had && at.textContent === text && at.childNodes.length === 1) return;
  const dots = document.createElement('mg-dots');
  dots.textContent = text;
  dots.setAttribute('role', 'img');
  dots.setAttribute('aria-label', spoken(text));
  at.replaceChildren(dots);
}

// A secret that the person has opened in its own place while the mode is on. The one text of the page that is given this shows it
// (dc.tsx). Used in any other way it is dots, and the same value that comes to another place by itself is hidden there as ever
export class Opened {
  readonly value: string;
  constructor(value: string) { this.value = value; }
  toString() { return DOTS; }
}

// ---- the net: the texts of the service, but for those that say nothing of the person
// States, reasons, countries, ids: safe as long as it is a code, like "ru-blocked", for the id of a person's own list is its address.
// A new field of the service is hidden until it is written here
const CODES = new Set(('state step stage error code reason by route mode route_mode effective protocol from_protocol purpose kind type level lvl verdict outcome kept source '
  + 'resync load event via country via_country signs parts categories kill_switch on_server_down bypass port http_error socks_error '
  + 'id sub server_id rule collections region route_region request dns notice stopped direct vpn').split(' '));
const VERSIONS = new Set(['version', 'service', 'client']);
// These say nothing in these words only: a field of the same name may come to hold something else
const WORDS = new Map([['routes', ['all', 'part']], ['clock', ['ok', 'off', 'unknown']]]);
const safe = (key: string, x: string) => VERSIONS.has(key) || (WORDS.get(key)?.includes(x) ?? (CODES.has(key) && /^[\w-]*$/.test(x)));
// Known to be personal, and covered by the screens. A name of one word is often a word of ours too ("Telegram"): in the middle of a text it is left alone
const NAMES = new Set('name label node node_label city server from_server engine host path message title user'.split(' '));
const OURS = new Set(['catalog', 'targets']); // the app's own lists: YouTube is no secret
const PLAIN = new Set(['auto', 'direct', 'system', 'mistgate', 'Mistgate', 'Servers', 'VPN', 'DNS', 'WARP', 'IPv4', 'IPv6', 'Windows', 'Telegram', 'Hysteria2', 'VLESS', 'AmneziaWG', 'TrustTunnel', 'expired', 'limited', 'disabled']);

const whole = new Set<string>(); // a text that is one of these is covered. The one that came last is the last
const inside = new Map<string, string[]>(); // and these are covered in a longer one too; by their first four characters, the longest first
const ours = new Set<string>();
let subs: unknown[] = [];
// The subscriptions as the service gave them last: a server is found there by the name it goes by elsewhere
export const lastSubs = <T>() => subs as T[];
const sealed = new Map<string, string>(); // what came of a text: the same ones are drawn again and again
const unseal = () => { if (sealed.size) sealed.clear(); }; // nothing to do while the mode is off

function remember(text: string, name: boolean) {
  const s = text.trim();
  if (!s) return; // the mark of trim() is not to be moved by an answer
  if (whole.delete(s)) whole.add(s); // here again
  // "Germany 2" is how a server is called while names are hidden, and may be a server's own name
  else if (s.length < (name ? 3 : 2) || PLAIN.has(s) || /^\d{1,5}$/.test(s) || country(s.replace(/ \p{Nd}{1,3}$/u, ''))) return;
  else {
    whole.add(s);
    unseal();
    if (s.length >= 4 && !(name && /^\p{L}+$/u.test(s))) {
      const at = s.slice(0, 4), list = inside.get(at) ?? [], shorter = list.findIndex((x) => x.length < s.length);
      list.splice(shorter < 0 ? list.length : shorter, 0, s);
      inside.set(at, list);
    }
  }
  // a link brings its host each time: it is no older than the link
  if (/^[a-z][\w+.-]*:\/\//i.test(s) && URL.canParse(s)) {
    const { hostname } = new URL(s);
    if (/[.:]/.test(hostname)) remember(hostname, false); // "tg://proxy" names no host, and "proxy" is a word of ours
  }
}
function forget(s: string) {
  whole.delete(s);
  const at = s.slice(0, 4), left = inside.get(at)?.filter((x) => x !== s) ?? [];
  if (left.length) inside.set(at, left); else inside.delete(at);
}
// The window may be open for weeks, and there is always another program or address. So the oldest texts are forgotten, but none
// that is in the last answer of each kind: those are on the screens now, and a list of servers may have come once, long ago
const MANY = 4000;
let most = MANY; // more than MANY when the last answers alone have that many
const latest = new Map<string, unknown>();
function trim() {
  if (whole.size <= most) return;
  whole.add(''); // before it is what the service does not say any more
  for (const x of latest.values()) learn(x);
  for (const s of whole) { if (!s || whole.size <= MANY / 2) break; forget(s); }
  whole.delete('');
  unseal();
  most = Math.max(MANY, whole.size * 2);
}
// Whatever the service, or a link from outside, brought in: also while the mode is off, for it can go on at any moment.
// The log is covered as a whole where it is shown: nothing of it is remembered, or it would push out all the rest. Nor of the
// part of it that is made for support. Lines of any other answer are texts like all the rest
export function take(what: string, x: unknown) {
  if (what === 'log.get' || what === 'mg://log') return;
  if (what === 'debug.preview') x = { ...(x as object), lines: undefined };
  latest.set(what, x);
  const list = (x as { subs?: unknown } | null)?.subs;
  if (Array.isArray(list)) subs = list;
  learn(x);
  trim();
}
function learn(x: unknown, key = ''): void {
  if (typeof x === 'string') {
    if (!safe(key, x)) remember(x, NAMES.has(key));
  } else if (Array.isArray(x)) for (const one of x) learn(one, key);
  else if (x && typeof x === 'object' && !(x instanceof ArrayBuffer)) {
    for (const [k, v] of Object.entries(x)) {
      if (!/^[\w-]*$/.test(k)) remember(k, false);
      if (OURS.has(k)) own(v); else learn(v, k);
    }
  }
}
// The names in a list of the app's own
export function own(x: unknown): void {
  if (typeof x === 'string') { if (!ours.has(x)) { ours.add(x); unseal(); } } else if (x && typeof x === 'object') for (const v of Object.values(x)) own(v);
}

// "Germany": a server's name that is only a country says no more than its flag
let lands: Set<string> | null = null;
function country(s: string) {
  if (!lands) {
    lands = new Set();
    for (const lang of new Set([document.documentElement.lang || 'en', 'en'])) {
      const names = new Intl.DisplayNames([lang], { type: 'region', fallback: 'none' });
      for (let i = 0; i < 676; i++) { const land = names.of(String.fromCharCode(65 + Math.floor(i / 26), 65 + (i % 26))); if (land) lands.add(land); }
    }
  }
  return lands.has(s);
}

const WORD = /[\p{L}\p{N}]/u, SOLID = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}]/u; // the latter are written without spaces
const LONG = 8; // a shorter one may be a piece of another word
const joined = (a = '', b = '') => WORD.test(a) && WORD.test(b) && !SOLID.test(a) && !SOLID.test(b);
// A text on its way to the page
export function seal(text: string): string {
  if (!on || !text) return text;
  let out = sealed.get(text);
  if (out !== undefined) return out;
  const s = text.trim();
  if (whole.has(s) && !ours.has(s)) out = text.replace(s, () => DOTS);
  else {
    out = '';
    for (let i = 0; i < text.length;) {
      const hit = inside.get(text.slice(i, i + 4))?.find((x) => text.startsWith(x, i) && !ours.has(x) && (x.length >= LONG || !joined(text[i - 1], x[0]) && !joined(x.at(-1), text[i + x.length])));
      out += hit ? DOTS : text[i];
      i += hit ? hit.length : 1;
    }
  }
  if (sealed.size > 5000) sealed.clear();
  sealed.set(text, out);
  return out;
}

// ---- the way to the service and back
// Dots never reach it. The note to support is the person's own text: whatever is in it, they typed it
const dotted = (x: unknown): boolean => typeof x === 'string' ? x.includes(DOTS) : !!x && typeof x === 'object' && Object.entries(x).some(([k, v]) => k !== 'note' && dotted(v));
export const invoke: typeof call = (cmd, args, options) => {
  if ((cmd === 'rpc' || cmd === 'save_settings_file') && dotted(args)) return Promise.reject({ code: 'hidden', message: '' });
  const answer = call<any>(cmd, args, options), what = cmd === 'rpc' ? String((args as { method?: string })?.method) : cmd;
  // before the one who asked sees it. An error is another kind: the answer before it is still on the screen
  if (cmd === 'rpc' || cmd === 'take_link') answer.then((x) => take(what, x), (e) => take(what + '!', e));
  return answer;
};
export const listen = <T>(event: string, heard: EventCallback<T>): Promise<UnlistenFn> =>
  hear<T>(event, (e) => { take(event, e.payload); heard(e); });

// ---- the links that are personal: the page of a subscription, a proxy of Telegram. All of them are opened here
// The mode may be put on while the service is still asked for the address: it is looked at once more right before the browser opens
export async function openOwn(url: string): Promise<boolean> {
  if (on) return false;
  await invoke('open_url', { url });
  return true;
}
export async function openSubPage(id: string | null | undefined): Promise<boolean> {
  return !on && openOwn((await invoke<{ url: string }>('rpc', { method: 'subs.link', params: { id } })).url);
}

// ---- the fields: for a link, a site, an address or a program, every search, and the notes to support
// The text is there while the person is in the field: a press, Tab or typing. Where the window put the cursor there by itself,
// and once the person has left, there are dots; what is sent is the text.
const SECRET = '.onb-in input, .search input, .sx-add input, .sheet .ta textarea';
type Field = HTMLInputElement | HTMLTextAreaElement;
const real = new WeakMap<Field, string>();
export const valueOf = (field?: Field | null) => (field ? real.get(field) ?? field.value : '');
export function fill(field: Field, text: string) {
  if (real.delete(field)) field.removeAttribute('aria-description'); // it had dots
  field.value = text;
  if (on) cover(field);
}
function cover(field: Field) {
  if (real.has(field) || !field.value) return;
  real.set(field, field.value);
  field.value = DOTS;
  field.setAttribute('aria-description', spoken(DOTS));
}
const marked = (field: Field) => field.selectionStart === 0 && field.selectionEnd === field.value.length; // the whole of it
function uncover(field: Field) {
  const text = real.get(field);
  if (text === undefined) return;
  const all = marked(field);
  real.delete(field);
  field.value = text;
  field.removeAttribute('aria-description');
  if (document.activeElement === field) field.setSelectionRange(all ? 0 : text.length, text.length); // what is typed next replaces it all, or goes on after it
}
function guardFields() {
  let tab = false;
  const secret = (e: Event) => { const at = e.target as Element | null; return on && at?.matches?.(SECRET) ? at as Field : null; };
  const open = (e: Event) => { const field = secret(e); if (field) uncover(field); };
  document.addEventListener('pointerdown', open, true);
  document.addEventListener('beforeinput', open, true); // typed, pasted, dropped
  // Copied or cut with the dots in it, by a key or from the menu: all of them are the text, a part of them is nothing. It does not come up for
  // that; what is cut the browser takes out by itself, so that it can be taken back
  const taken = (e: ClipboardEvent) => {
    const field = secret(e), text = field && real.get(field);
    if (!field || typeof text !== 'string') return;
    if (marked(field) && e.type === 'cut' && !field.readOnly) return uncover(field);
    if (marked(field) && e.type === 'copy') e.clipboardData?.setData('text/plain', text);
    e.preventDefault();
  };
  document.addEventListener('copy', taken, true);
  document.addEventListener('cut', taken, true);
  // put in without that (a password manager, voice control): it is the text now, and not the one from before
  document.addEventListener('input', (e) => { const field = secret(e); if (field && real.has(field) && field.value !== DOTS) { real.delete(field); field.removeAttribute('aria-description'); } }, true);
  document.addEventListener('keydown', (e) => {
    tab = e.key === 'Tab';
    // the cursor is moved: the person is in it. Enter sends it as it is, a combination is not typing, and Shift+Delete is "Cut"
    if (/^(Arrow|Home$|End$|Backspace$|Delete$)/.test(e.key) && !e.altKey && !(e.key === 'Delete' && e.shiftKey)) open(e);
  }, true);
  document.addEventListener('focusin', (e) => {
    const field = secret(e);
    if (field && tab) { uncover(field); if (field.localName === 'input') field.select(); } // as the browser does it: a note is not typed over
    tab = false;
  }, true);
  document.addEventListener('focusout', (e) => { const field = secret(e); if (field) cover(field); }, true);
}
