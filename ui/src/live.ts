// The Home screen on the real service. The design's logic class stays as generated (it plays a mock connection and
// sample subscriptions); in the app window this subclass takes its place: the power button calls the service, and the
// phase, the step, the timer, the traffic, the subscriptions and their servers come from the service (docs/ipc.md).
// Where the design computes a text itself (titles, hints, button labels) its text is kept and only the data changes.
import type { DCLogic } from './dc';
import { answered, fixService, fixStep, onFixStep, onService, serviceDown, serviceSaid, serviceUp } from './fix-service';
import { FLAG } from './flags';
import { words } from './live-i18n';
import { askClock, askedClock, clockOff, clockSet, hearClock, realNow } from './live-clock';
import { damage } from './live-damaged';
import { DOT, DOTS, fill, hidden, how, invoke, lastSubs, listen, mask, openOwn, openSubPage, putText, spoken, valueOf, type UnlistenFn } from './live-hide';
import { switchLine } from './live-moves';
import { endPause, paused, pauseEnded, pauseError, pauseLost, withPause, type Pause } from './live-pause';
import { closeNet, netOpen, once, openNet, openPage, order, portalCard, pressStrip, putAway, secondsLeft, stripOf, ticker, type Portal } from './live-portal';
import { withQr } from './live-qr';
import { updateOf, withSubMenu } from './live-sub-menu';
import { disconnectVPN } from './asks';
import { connectVPN, pref } from './live-settings';
import { withCtrl } from './keys';
import { drawProtocol, noProtocol, watchProtocol } from './protocol';
import { unblock } from './unblock';
import { announced, stopped, whyBlocked, whyStopped } from './what';
import { downOf, holdOf, whyOf } from './why';

type Status = { state: string; step: string; since_unix: number; server: string; server_id?: string; protocol: string; error: string;
  purpose?: string; whitelist_by_rule?: boolean; whitelist_hint?: boolean; // the channel for allowlists: in use, chosen by the rule, worth offering
  resync?: string; resync_unix?: number; route?: string; other_vpn?: { engine: string; state: string };
  renewed_unix?: number; // the VPN came back by itself: the subscription was renewed
  portal?: Portal; // the network asks to sign in on its page
  pause?: Pause; // a pause, and after it until the VPN is up
  clock_off_s?: number; // this PC's clock against the real time, from an hour on; ahead: above zero
  perhaps_closed?: boolean; // the network is not known to be open, though it could not be closed
  switched?: Switched }; // the subscription asked for again after no server answered: running, changed, same, failed
// The path Auto left on its own in this session, and why (the service's code)
export type Switched = { from_protocol: string; from_server: string; reason: string; unix: number };
// The VPN came back by itself: worth saying for an hour, while the session may go on for days
export const renewedNow = (unix?: number) => !!unix && Date.now() / 1000 - unix < 3600;
// The design's states for that. "failed" has none: the ordinary state stays.
const RESYNC: Record<string, string> = { running: 'rf', changed: 'rfnew', same: 'rfsame' };
type Traffic = { rx_bps: number; tx_bps: number; rtt_ms: number };
// node, country, city, via (direct | relay | warp) and ipv6 come from a panel's client API only
export type Server = { id: string; name: string; protocol: string; node?: string; country?: string; city?: string; via?: string; ipv6?: boolean; load?: string; version?: string;
  label?: string; node_label?: string; via_country?: string; ipv6_egress?: boolean; insecure?: boolean; purpose?: string }; // the owner's names, where a relay enters, IPv6 out
export type Sub = {
  id: string; kind: 'url' | 'links' | 'awg'; managed?: boolean; name: string; host: string; updated_unix: number; expire_unix: number;
  used_bytes: number; total_bytes: number; error: string; notice?: string; stopped?: string; unsupported: number; servers: Server[];
  removed?: boolean; // the owner removed this device: only a person's press asks the panel for it again
  unsupported_kinds?: Record<string, number>; // what the servers that were not read are, by kind
  // a Mistgate panel only: MTProto proxies as links Telegram opens, and this person's devices
  telegram?: { node?: string; country?: string; city?: string; via?: string; via_country?: string; ipv6?: boolean; link: string }[];
  devices_used?: number; devices_limit?: number;
  debug?: { intake: boolean; unasked?: boolean; request?: Ask }; // diagnostics: the panel takes them, support asked for them
};
export type Ask = { id: string; level: string; note?: string; expires_unix: number };
// Support's open request for diagnostics, if this PC has not answered it yet. The panel says "answered" only at its
// next sync, so the answered ones are remembered here (and the ones a notification was shown for, once each, and the
// ones put off on Home).
const ids = (key: string) => pref.get(key).split(',').filter(Boolean);
type AskMark = 'ask.done' | 'ask.ntf' | 'ask.hid';
export const askSeen = (key: AskMark, id: string) => ids(key).includes(id);
// what the person wrote for a request and has not sent: kept while the app runs, never on the disk
export const askDraft = new Map<string, string>();
export const askMark = (key: AskMark, id: string) => {
  pref.set(key, [...ids(key).filter((x) => x !== id), id].slice(-20).join(','));
  if (key !== 'ask.ntf') askDraft.delete(id); // sent or put off
};
export function askOf(u?: Pick<Sub, 'debug'> | null) {
  const q = u?.debug?.intake ? u.debug.request : undefined;
  return q && !askSeen('ask.done', q.id) && q.expires_unix * 1000 > Date.now() ? q : undefined;
}
// The owner's announcements that were put away: by the id of the subscription a mark of the text, not the text. Another text shows again
const markOf = (text: string) => { let h = 0x811c9dc5; for (let i = 0; i < text.length; i++) h = Math.imul(h ^ text.charCodeAt(i), 0x01000193); return (h >>> 0).toString(36); };
let away: Record<string, string> | undefined; // kept here too: with no storage the press lasts this start
const newsAway = () => { try { return (away ??= Object(JSON.parse(pref.get('news.hid') || '{}')) as Record<string, string>); } catch { return (away = {}); } };
// list: the subscriptions there are; the marks of the others go
const putNews = (id: string, text: string, list: Sub[]) => {
  const was = newsAway();
  away = Object.fromEntries(list.map((u) => [u.id, u.id === id ? markOf(text) : was[u.id]]).filter(([, mark]) => mark));
  pref.set('news.hid', JSON.stringify(away));
};
// a panel that has answered with another text, or with none: the one that was put away shows again if it comes back
const newNews = (list: Sub[]) => {
  const was = newsAway(), old = list.filter((u) => was[u.id] && ['', 'inactive', 'app_disabled'].includes(u.error) && was[u.id] !== markOf(announced(u)));
  if (!old.length) return;
  for (const u of old) delete was[u.id];
  pref.set('news.hid', JSON.stringify(was));
};
// The dot at "Diagnostics" in the side menu, on every screen: support waits for diagnostics, or a session ended with a
// failure that Home sends to "Check network" with (no internet, no subscription, a refused key, a sign-in, a wrong clock are not that).
export const diagDot = (u?: Pick<Sub, 'debug'> | null, s?: { state: string; error?: string; since_unix?: number; portal?: Portal; clock_off_s?: number } | null) =>
  askOf(u) || (s?.state === 'error' && !portalCard(s) && !clockOff(s) && !clockSet(s) && !['offline', 'no_subscription'].includes(s.error ?? '') && ['error', 'addr', 'nodata'].includes(whyOf(s.error))) ? '' : 'hide';
// the message about it (its markup is in screens/index.ts): support's own words when there are some
export const askSay = (q: Ask) => { const { title, why, view, later } = words().ask; return { on: true, title, why: mask(q.note?.trim()) || why, view, later }; };

const rpc = <T = Status>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
// The design words four steps; its second ("UDP looks blocked") is a detector's line, not a step of ours.
const STEP: Record<string, number> = { resolve: 0, handshake: 2, tunnel: 3, verify: 3 };
export const PROTO: Record<string, [fam: string, label: string, full: string]> = {
  hysteria2: ['h2', 'HY2', 'Hysteria2'], awg: ['awg', 'AWG 3.1', 'AmneziaWG'], vless: ['vless', 'VLESS', 'VLESS'],
  // TrustTunnel has a family of its own where the design draws one (ttFamily, set by Home); in a language whose
  // screens are older it wears the VLESS colour and icon.
  trusttunnel: ['vless', 'TT', 'TrustTunnel'],
  mist: ['vless', 'Mist', 'Mist v1'],
};
Object.setPrototypeOf(PROTO, null); // a protocol of any name is looked up here: only our own words are found
// The servers a panel marks as its channel for allowlists: a slow last resort, never a row of the list.
export const wlOf = (servers: Server[]) => servers.filter((x) => x.purpose === 'whitelist');
export const wlName = (x: Server, covered = hidden()) => (covered ? numbered(landOf(x), wlAt(x)) || DOTS : countryName((x.country ?? '').toLowerCase()) || x.node_label || x.city || flagOf(x.name).text);
export const wlFlag = (x: Server) => FLAG[(x.country ?? '').toLowerCase()] ?? flagOf(x.name).flag;
// The server the running attempt goes to. The status names it by its id, or says "auto": then there is no name yet.
// While it reconnects, the status may still have the server before the last choice (its name after a lost connection, else
// its id): the choice says it, unless the service itself went to the channel for allowlists.
export function goalOf(s: { state: string; server: string; server_id?: string; whitelist_by_rule?: boolean } | null, servers: Server[], sel: string) {
  const chosen = s?.state === 'reconnecting' && !s.whitelist_by_rule ? servers.find((x) => x.id === sel) : undefined;
  if (chosen || !s?.server || s.server === 'auto') return chosen;
  return servers.find((x) => x.id === s.server) ?? servers.find((x) => (s.server_id ? x.id === s.server_id : x.name === s.server));
}
const mbps = (bps: number) => (bps / 1e6).toFixed(1);
const DAY = 86400;

// "🇩🇪 Germany" -> the design's flag for "de" and the name without the emoji. A name is shown as the subscription
// gives it; a flag appears only when the name carries one the design has.
export function flagOf(name: string) {
  const m = name.match(/[\u{1F1E6}-\u{1F1FF}]{2}/u);
  if (!m) return { flag: '', cc: '', text: name };
  const cc = [...m[0]].map((c) => String.fromCharCode(c.codePointAt(0)! - 0x1f1e6 + 97)).join('');
  return { flag: FLAG[cc] ?? '', cc, text: name.replace(m[0], '').trim() || name };
}

// One row per node, with its protocols in the menu. A plain subscription names its entries for people
// ("de · HY2 · WARP", "be · HY2 · через RU"), and the panel may word them differently.
// ponytail: grouped by the first part of the name; an entry that does not parse is a row of its own. The client
// API's servers[].paths (protocol, via, ipv6) replace this guess when the panel has it switched on.
type Entry = { s: Server; fam: string; label: string; full: string };
type Node = { key: string; name: string; flag: string; via: string; extra: string; entries: Entry[]; was?: Node }; // was: the real one of a covered one
const PROTO_WORD = /^(hy2|hysteria ?2?|awg( ?[\d.]+)?|amneziawg( ?[\d.]+)?)$/i;
const VIA_WORD = /^(через|via)\s+\S/i;
// The rows of one list of servers are built once: a screen asks several times a render, and the list is the same
// array until the service sends another. The result is only read.
const builtNodes = new WeakMap<Server[], { lang: string; tt: string; nodes: Node[]; covered?: Node[] }>();
export function nodesOf(servers: Server[], covered = hidden()): Node[] {
  const lang = document.documentElement.lang, tt = PROTO.trusttunnel[0];
  let had = builtNodes.get(servers);
  if (had?.lang !== lang || had.tt !== tt) builtNodes.set(servers, (had = { lang, tt, nodes: buildNodes(servers) }));
  return covered ? (had.covered ??= coverNodes(had.nodes)) : had.nodes;
}
// While personal things are hidden a server is its country, from the second of that country on with its number among them ("Germany",
// "Germany 2"); without a country it is dots. A name, a city and the owner's words stay out; how it is reached stays, but for the
// words after "via".
const numbered = (name: string, k: number) => (name && k > 1 ? name + ' ' + k : name);
const landOf = (s: Server) => countryName((s.country || flagOf(s.name).cc).toLowerCase());
const coverNodes = (nodes: Node[]) => {
  const seen = new Map<string, number>();
  return nodes.map((n) => {
    const name = landOf(n.entries[0].s), way = /^(через|via)\s+(.*)$/i.exec(n.via), k = (seen.get(name) ?? 0) + 1;
    seen.set(name, k);
    return {
      ...n, was: n, name: name || DOTS, extra: name && k > 1 ? String(k) : '', via: way ? `${way[1]} ${land(way[2], DOTS)}` : '',
      entries: n.entries.map((e) => ({ ...e, full: e.s.label ? e.full.slice(0, -(' · ' + e.s.label).length) : e.full })),
    };
  });
};
const wlAt = (x: Server) => {
  const u = lastSubs<Sub>().find((u) => u.servers.some((y) => y.id === x.id)), name = landOf(x);
  return u && name ? wlOf(u.servers).filter((y) => landOf(y) === name).findIndex((y) => y.id === x.id) + 1 : 0;
};
// A server the service calls by its name, as it is called while names are hidden. id: when it is known
export function coverServer(name: string, id?: string): string {
  const all = lastSubs<Sub>(), is = (s: Server) => (id ? s.id === id : s.name === name), list = (all.find((u) => u.servers.some(is)) ?? all.find((u) => u.servers.some((s) => s.name === name)))?.servers ?? [];
  const x = list.find(is) ?? list.find((s) => s.name === name), n = x && nodesOf(list, true).find((n) => n.entries.some((e) => e.s === x));
  return n ? n.name + sufOf(n) : x ? wlName(x, true) : countryName(flagOf(name).cc) || DOTS;
}
function buildNodes(servers: Server[]): Node[] {
  const out = new Map<string, Node>();
  for (const s of servers) {
    if (s.purpose === 'whitelist') continue; // the channel for allowlists has a card of its own
    if (s.node) {
      // the panel's own structure: one node, its paths as the protocol menu
      let [fam, label, full] = PROTO[s.protocol] ?? ['', s.protocol, s.protocol];
      // two AmneziaWG paths of one node differ by their generation
      if (s.protocol === 'awg' && s.version) [label, full] = ['AWG ' + s.version, full + ' ' + s.version];
      const cc = (s.country ?? '').toLowerCase();
      const tail = (s.via === 'warp' ? ' · WARP' : s.via && s.via !== 'direct' ? ' · ' + s.via : '') + (s.ipv6 ? ' · IPv6' : '');
      let node = out.get(s.node);
      if (!node) out.set(s.node, (node = { key: s.node, name: s.node_label || countryName(cc) || s.city || s.name, flag: FLAG[cc] ?? '', via: '', extra: countryName(cc) ? s.city ?? '' : '', entries: [] }));
      const entry = { s, fam, label: label + tail, full: full + tail + (s.label ? ' · ' + s.label : '') }; // the owner's name of the profile
      // the plain path first: it is what a press on the row connects to
      const plainPath = (x: Server) => (!x.via || x.via === 'direct') && !x.ipv6;
      if (tail) node.entries.push(entry); else node.entries.splice(node.entries.findIndex((e) => !plainPath(e.s)) >>> 0, 0, entry);
      continue;
    }
    const { flag, text } = flagOf(s.name);
    const [name, ...rest] = text.split(' · ').map((x) => x.trim());
    const [fam, label, full] = PROTO[s.protocol] ?? ['', s.protocol, s.protocol];
    let via = '', warp = false;
    const extra: string[] = [];
    for (const t of rest) {
      if (PROTO_WORD.test(t)) continue;
      if (/^warp$/i.test(t)) warp = true;
      else if (VIA_WORD.test(t)) via = t;
      else extra.push(t);
    }
    const key = [flag, name, via, ...extra].join('|');
    let node = out.get(key);
    if (!node) out.set(key, (node = { key, name, flag, via, extra: extra.join(' · '), entries: [] }));
    node.entries.push({ s, fam, label: warp ? label + ' · WARP' : label, full: warp ? full + ' · WARP' : full });
  }
  // nodes of one country with no city to tell them apart are numbered, as the design does ("Germany 2")
  const seen = new Map<string, number>();
  for (const n of out.values()) {
    if (n.extra || n.via) continue;
    const k = (seen.get(n.name) ?? 0) + 1;
    seen.set(n.name, k);
    if (k > 1) n.extra = String(k);
  }
  return [...out.values()];
}
// a number follows the name; a city comes after the design's dot
export const sufOf = (n: Node) => (!n.extra ? '' : /^\d+$/.test(n.extra) ? ' ' + n.extra : ' · ' + n.extra);
const land = (cc: string, other = mask(cc)) => (/^[a-z]{2}$/i.test(cc) ? cc : other); // a country's code, and nothing else, may be shown
// "DE" -> "Germany", in the window's language
const regionNames = new Map<string, string>(); // "locale|cc" -> name: one formatter call per country, not per render
function countryName(cc: string) {
  if (!/^[a-z]{2}$/.test(cc)) return '';
  const locale = words().locale, key = locale + '|' + cc;
  if (!regionNames.has(key)) {
    try { regionNames.set(key, new Intl.DisplayNames([locale], { type: 'region' }).of(cc.toUpperCase()) ?? ''); } catch { regionNames.set(key, ''); }
  }
  return regionNames.get(key)!;
}
const quality = (ms: number) => (ms <= 50 ? 'q3' : ms <= 90 ? 'q2' : 'q1'); // the design's three bars

// Latency numbers outlive the screen: Home is built again on every visit, the numbers stay until the window closes.
// How Telegram proxies are switched on, for the empty Telegram tab. The names in quotes are the panel's own.
const TG_HELP: Record<string, { head: string; steps: string[]; open: string }> = {
  en: { head: 'How to turn them on', open: 'Open subscription page', steps: [
    'Whoever runs your server opens the Mistgate panel: “Profiles” → “New profile” → “MTProto”, puts the profile on servers and adds it to your group',
    'In “Users”, on your card, they switch “Telegram Proxy” on',
    'The proxies appear here after the next update of the subscription' ] },
  ru: { head: 'Как их включить', open: 'Открыть страницу подписки', steps: [
    'Тот, кто держит ваш сервер, открывает панель Mistgate: «Profiles» → «New profile» → «MTProto», ставит профиль на серверы и добавляет его в вашу группу',
    'В «Users», в вашей карточке, включает «Telegram-прокси»',
    'Прокси появятся здесь после следующего обновления подписки' ] },
  zh: { head: '如何开启', open: '打开订阅页面', steps: [
    '由管理您服务器的人打开 Mistgate 面板：“Profiles” → “New profile” → “MTProto”，把配置放到服务器上并加入您的分组',
    '在“Users”中您的卡片里打开“Telegram Proxy”',
    '订阅下次更新后，代理会显示在这里' ] },
  fa: { head: 'چطور روشن می‌شوند', open: 'باز کردن صفحهٔ اشتراک', steps: [
    'کسی که سرور شما را اداره می‌کند پنل Mistgate را باز می‌کند: «Profiles» ← «New profile» ← «MTProto»، پروفایل را روی سرورها می‌گذارد و به گروه شما اضافه می‌کند',
    'در «Users»، در کارت شما، «Telegram Proxy» را روشن می‌کند',
    'پس از به‌روزرسانی بعدی اشتراک، پروکسی‌ها اینجا دیده می‌شوند' ] },
  tr: { head: 'Nasıl açılır', open: 'Abonelik sayfasını aç', steps: [
    'Sunucunuzu yöneten kişi Mistgate panelini açar: “Profiles” → “New profile” → “MTProto”, profili sunuculara koyar ve grubunuza ekler',
    '“Users” içinde, kartınızda “Telegram Proxy” anahtarını açar',
    'Vekiller, aboneliğin bir sonraki güncellemesinden sonra burada görünür' ] },
};
// "Where do I get a link?": the design links a sample address. The answer is short enough to give on the spot.
const WHERE: Record<string, string> = {
  en: 'From whoever runs your VPN server. Open the subscription page they gave you and copy the link there, or press “Add to Mistgate” on it.',
  ru: 'У того, кто держит ваш VPN-сервер. Откройте страницу подписки, которую вам дали, и скопируйте ссылку там — или нажмите на ней «Добавить в Mistgate».',
  zh: '向管理您 VPN 服务器的人索取。打开对方给您的订阅页面，在那里复制链接，或在页面上点击“添加到 Mistgate”。',
  fa: 'از کسی که سرور VPN شما را اداره می‌کند. صفحهٔ اشتراکی را که به شما داده‌اند باز کنید و لینک را از آنجا کپی کنید، یا در همان صفحه «افزودن به Mistgate» را بزنید.',
  tr: 'VPN sunucunuzu yöneten kişiden. Size verilen abonelik sayfasını açın ve bağlantıyı oradan kopyalayın ya da sayfadaki “Mistgate’e ekle” düğmesine basın.',
};
// The add sheet, when some servers of the subscription cannot be used: how many, and of which kinds.
const UNREAD: Record<string, (n: number, kinds: string) => string> = {
  en: (n, kinds) => `${n} more not added: the app can’t use ${kinds}`,
  ru: (n, kinds) => `Ещё ${n} не добавлено: приложение не умеет ${kinds}`,
  zh: (n, kinds) => `另有 ${n} 个未添加：应用不支持 ${kinds}`,
  fa: (n, kinds) => `${n} مورد دیگر اضافه نشد: برنامه از ${kinds} پشتیبانی نمی‌کند`,
  tr: (n, kinds) => `${n} tane daha eklenmedi: uygulama ${kinds} kullanamıyor`,
};
const KIND: Record<string, string> = { trojan: 'Trojan', ss: 'Shadowsocks', ssr: 'ShadowsocksR', vmess: 'VMess', tuic: 'TUIC', wireguard: 'WireGuard', hysteria: 'Hysteria 1', socks5: 'SOCKS5', http: 'HTTP', other: '…' };
const bare = (link: string) => link.trim().split('#')[0]; // without the name some app has added
const kindList = (kinds?: Record<string, number>) => Object.keys(kinds ?? {}).map((k) => KIND[k] ?? k.replace(/^vless/, 'VLESS')).join(', ');
const BACK: Record<string, string> = { en: 'Cancel', ru: 'Отмена', zh: '取消', fa: 'لغو', tr: 'İptal' };
const PINGS: Record<string, number> = {};
// The one path that is measured for a node's number: the row shows a round trip to the node, and every path of it
// would give the same. A path that reaches the node itself before one through a relay; VLESS first (one TCP connect),
// then Hysteria2, AmneziaWG last: its handshake is a burst of junk packets under the device's key, and one per path
// of every node on each start of the window looks like a flood from this address.
const PROBE_ORDER = ['vless', 'trusttunnel', 'mist', 'hysteria2', 'awg'];
const probe = (n: { entries: { s: Server }[] }): string[] => {
  const rank = (s: Server) => (!s.via || s.via === 'direct' ? 0 : 10) + (PROBE_ORDER.indexOf(s.protocol) + 1 || 9);
  const first = [...n.entries].sort((a, b) => rank(a.s) - rank(b.s))[0];
  return first ? [first.s.id] : [];
};
// where each server is (its name and addresses), for the hint on a row: two nodes of one country look the same
const HOSTS: Record<string, { host: string; ips: string[] }> = {};
let hostsFor = '';
// "via RU" for each relay path whose entry is a server of the list, as Home words it: Diagnostics names its rows
// the same way. ponytail: filled when Home draws (it is the first screen); empty before that, the row says "relay".
export const VIA: Record<string, string> = {};
// The route mode in the design's words; `sample` is its own line for Smart ("all except RU sites").
export function routeWords(r: { mode: string; effective: string }, sample: string) {
  const [only, all, smart] = words().modes;
  // Smart without a region has no "except … sites": the mode's own name
  const region = /^[a-z]{2}$/.test(r.effective) ? r.effective.toUpperCase() : '';
  return r.mode === 'smart' ? (region ? sample.replace('RU', region) : smart) : r.mode === 'selected' ? only : all;
}
// What the service said last. Home is made anew each time it is opened: it starts from this, not from "nothing known".
const seen: { status?: Status; subs?: Sub[]; route?: { mode: string; effective: string } } = {};
let pingedAtStart = false; // the first list of the session is measured without being asked

export function liveHome(Base: typeof DCLogic): typeof DCLogic {
  return class LiveHome extends (withPause(withSubMenu(withQr(Base))) as any) {
    off: Promise<UnlistenFn>[] = [];
    live: Status | null = null;
    traffic: Traffic | null = null;
    subsList: Sub[] | null = null; // null until the service has answered
    pending: { text: string; sub: Sub } | null = null; // the subscription on the confirm sheet
    lastText = '';
    noAnswer = ''; // the code of what gave no answer when a link was added
    refusal = ''; // why the add sheet's link failed, in words: the panel's own when it refuses (device limit, expired…), else ours
    refused = false; // they are the panel's
    offered = ''; // a link from a mistgate:// link, waiting to be put into the link field
    pasted = ''; // what was pasted into the link field, with its line breaks (the field itself drops them)
    onPaste = (e: ClipboardEvent) => {
      if ((e.target as Element | null)?.closest?.('.onb-in')) this.pasted = e.clipboardData?.getData('text') ?? '';
    };
    onEnter = (e: KeyboardEvent) => {
      if (e.key === 'Enter' && (e.target as Element | null)?.closest?.('.onb-in')) this.addFromField();
    };
    // Esc, or a click outside it, closes the subscription switcher
    onKeyDown = (e: KeyboardEvent) => {
      // Enter held down presses a button again and again, also the one that the focus was moved to: the next message
      // (live-damaged.ts), or the field, which would take the link from the clipboard
      if (e.repeat && e.key === 'Enter') { e.preventDefault(); return; }
      this.onEnter(e);
      if (e.key === 'Escape') { this.closeSubs(() => document.querySelector<HTMLElement>('.subsel')?.focus()); if (this.adding && this.st().add === 'none') this.addMode(false); }
      // the design's hint on the search field
      if (withCtrl(e, 'k')) { e.preventDefault(); document.querySelector<HTMLInputElement>('.servers input[type=search]')?.focus(); }
    };
    // the search field is plain markup in the design: what is typed narrows the list
    onSearch = (e: Event) => {
      const t = e.target as HTMLInputElement | null;
      if (t?.matches?.('.servers input[type=search]')) this.setState({ q: valueOf(t) });
    };
    onClickAway = (e: MouseEvent) => {
      // by the path: a press that redrew the list (a menu's item, "Cancel") has taken its own button away by now
      if (!e.composedPath().some((x) => (x as Element).matches?.('.subsel, .subpop'))) this.closeSubs();
    };
    closeSubs(then?: () => void) { if (this.st().subsPop) this.setState({ subsPop: false, mFor: undefined }, then); }
    tipLast: unknown = null; // the card keeps its last content while it fades out
    tipHid = false;
    route: { mode: string; effective: string } | null = seen.route ?? null; // the route mode, for the chip beside the state
    rmId = '';

    componentDidMount() {
      super.componentDidMount();
      this.off = [
        listen<Status>('mg://status', (e) => { serviceUp(); this.apply(e.payload); }),
        // a window hidden to the tray draws nothing: the numbers are there when it is shown again
        listen<Traffic>('mg://traffic', (e) => { this.traffic = e.payload; if (!document.hidden) this.forceUpdate(); }),
        listen<{ subs: Sub[] }>('mg://subs', (e) => { this.lists.heard(); this.applySubs(e.payload.subs); }),
        listen<{ up: boolean }>('mg://service', (e) => { if (e.payload.up) { serviceUp(); this.sync(); } else this.setState({ cs: 'svc', wave: false }); }),
        listen<{ mode: string; effective: string }>('mg://routes', (e) => { this.route = seen.route = e.payload; this.paint(); }),
        // a subscription link from a mistgate:// link: put into the form like a pasted one, never fetched or added by itself
        listen('mg://add', () => this.takeLink()),
        Promise.resolve(watchProtocol(() => this.forceUpdate())),
        Promise.resolve(onService(this.hear)),
        listen<{ whitelist_auto?: boolean }>('mg://settings', (e) => this.setState({ wlAuto: !!e.payload.whitelist_auto })),
      ];
      onFixStep(() => this.forceUpdate());
      rpc<{ whitelist_auto?: boolean }>('settings.get').then((r) => this.setState({ wlAuto: !!r.whitelist_auto }), () => {});
      this.takeLink();
      // Diagnostics' "Add a subscription" led here: the form is open
      try { if (sessionStorage.getItem('mg.add')) { sessionStorage.removeItem('mg.add'); this.addMode(true); } } catch { /* the button is in the list of subscriptions */ }
      document.addEventListener('paste', this.onPaste, true);
      document.addEventListener('click', this.onWhere, true);
      document.addEventListener('keydown', this.onKeyDown, true);
      document.addEventListener('input', this.onSearch, true);
      document.addEventListener('click', this.onClickAway);
      document.addEventListener('click', this.onTg);
      document.addEventListener('click', this.onNews);
      window.addEventListener('focus', this.onFocus);
      window.addEventListener('storage', this.onStore);
      // the choice made before the window went to another screen, or was closed
      this.setState({ sel: pref.get('server') || 'auto', liveSub: pref.get('sub') || undefined, pings: { ...PINGS } }, () => { this.recall(); if (serviceDown()) this.setState({ cs: 'svc', wave: false }); this.sync(); }); // the silence is known: its card does not wait for a question of our own
    }
    qrOpens = { subsPop: false, mFor: undefined };
    // the answer opens it only while the menu it was asked from is still there
    qrMay(id: string, open: boolean) {
      return open ? this.smSub(id)?.kind === 'url' : this.smOpen(id);
    }
    qrName(id: string) { return this.smSub(id)?.name ?? ''; }
    recall() {
      // only while it has what is chosen now: applySubs drops a choice that its list does not know (made on another screen)
      const { liveSub, sel } = this.st();
      if (seen.subs?.some((u) => u.id === liveSub && (sel === 'auto' || !u.servers.length || u.servers.some((x) => x.id === sel)))) this.applySubs(seen.subs);
      if (seen.status) this.apply(seen.status);
    }
    gone = false; // another screen is open: this Home hears nothing any more, and an answer it still gets must do nothing
    componentWillUnmount() {
      super.componentWillUnmount();
      this.gone = true;
      this.count(false);
      onFixStep(() => {});
      document.removeEventListener('paste', this.onPaste, true);
      document.removeEventListener('click', this.onWhere, true);
      document.removeEventListener('keydown', this.onKeyDown, true);
      document.removeEventListener('input', this.onSearch, true);
      document.removeEventListener('click', this.onClickAway);
      document.removeEventListener('click', this.onTg);
      document.removeEventListener('click', this.onNews);
      window.removeEventListener('focus', this.onFocus);
      window.removeEventListener('storage', this.onStore);
      this.off.forEach((p) => void p.then((un) => un()));
    }

    // back from the settings of Windows: the service tells by itself that the clock is set, and this asks at once
    onFocus = () => { if (this.st().cs === 'clock') this.ask('status'); };
    // the tray panel chose a server: this window is hidden, not gone, and must not put its old choice back
    onStore = (e: StorageEvent) => {
      if (e.key === 'server' && (e.newValue || 'auto') !== this.st().sel) this.setState({ sel: e.newValue || 'auto' });
    };

    // the message under the subscription's name (support's request, a damaged file) goes with the button that has the focus:
    // the focus goes to that name. The next message keeps the buttons and the focus. The same for the line in the title bar
    getSnapshotBeforeUpdate() { return ['.ak-m', '.bn'].find((x) => document.activeElement?.closest?.(x)) ?? null; }
    componentDidUpdate(a: unknown, was: unknown, onMsg?: string | null) {
      super.componentDidUpdate?.(a, was);
      this.paint();
      if (onMsg && !document.querySelector(onMsg)) document.querySelector<HTMLElement>('.subsel')?.focus();
      const field = this.offered ? document.querySelector<HTMLInputElement>('.onb-in input') : null;
      if (field) { fill(field, this.pasted = this.offered); this.offered = ''; field.focus(); }
    }
    // Words the design has as plain markup: the route chip (always "all except RU sites" there) and the link field's hint.
    paint() {
      const r = this.route;
      document.querySelectorAll<HTMLElement>('.rchip').forEach((a) => {
        const t = [...a.childNodes].find((n) => n.nodeType === Node.TEXT_NODE);
        if (!t) return;
        a.style.visibility = r ? '' : 'hidden'; // its place is kept, the design's sample mode is not shown
        if (!r) return;
        a.dataset.smart ??= t.nodeValue ?? '';
        const text = routeWords(r, a.dataset.smart);
        if (t.nodeValue !== text) t.nodeValue = text;
      });
      const det = document.querySelector<HTMLElement>('a.det');
      if (det) det.tabIndex = det.classList.contains('said') ? -1 : 0; // a line, not a link (shell.css takes the mouse away)
      this.paintTg(); this.paintTgHelp(); this.paintAddBack(); this.paintWhere(); this.paintUnread();
      const field = document.querySelector<HTMLInputElement>('.onb-in input');
      if (field?.placeholder.includes('vless://')) field.placeholder = field.placeholder.replace('vless://', 'hysteria2://');
    }

    // The Telegram tab with no proxies, on a Mistgate panel's subscription: under the design's empty state, how they
    // are switched on in the panel (the panel's own menu and control names, which it shows in English) and a button to
    // the person's page on that panel. The app cannot tell the server's owner from anyone else, nor a panel that has
    // none from one too old to send them, so the words fit all of them.
    // While the panel keeps the subscription stopped, the empty state gives the reason, and only the button is left here.
    // ponytail: the button opens the subscription page; the panel's admin address is not in what the panel sends.
    paintTgHelp() {
      const empty = document.querySelector('.empty.srv-e:has(> .e-ic path[d^="M21 3"])');
      const sub = this.sub();
      const old = empty?.querySelector('.mg-tg-help');
      if (!empty || !sub?.managed || (sub.telegram?.length ?? 0) > 0) return void old?.remove();
      if (old) return this.paintTgOpen(old);
      const w = TG_HELP[document.documentElement.lang] ?? TG_HELP.en;
      const box = document.createElement('div');
      box.className = 'mg-tg-help';
      const head = Object.assign(document.createElement('b'), { textContent: w.head });
      const list = document.createElement('ol');
      for (const step of w.steps) list.append(Object.assign(document.createElement('li'), { textContent: step }));
      const open = Object.assign(document.createElement('button'), { className: 'lsb', textContent: w.open });
      open.onclick = () => void openSubPage(this.sub()?.id).catch(() => {});
      const hid = Object.assign(document.createElement('small'), { id: 'tgp-hf', textContent: how() });
      open.setAttribute('aria-describedby', hid.id);
      box.append(head, list, open, hid);
      empty.append(box);
      this.paintTgOpen(box);
    }
    paintTgOpen(box: Element) {
      box.classList.toggle('stop', !!whyBlocked(this.sub()));
      box.querySelector('.lsb')?.setAttribute('aria-disabled', String(hidden()));
      box.querySelector('small')?.toggleAttribute('hidden', !hidden());
    }
    // The Telegram tab: the design draws three sample rows as plain markup. They are filled with the subscription's
    // proxies; more proxies than rows get copies of the first row, fewer hide the rest. No latency: nothing measures it yet.
    viaWord = 'via';
    paintTg() {
      const list = document.querySelector('.list.tg');
      const proxies = this.sub()?.telegram ?? [];
      if (!list) return;
      // copies made earlier are kept and filled again: a row replaced between press and release would lose the click
      const rows = [...list.querySelectorAll<HTMLElement>('.r.tgr')];
      if (!rows.length) return;
      rows.slice(Math.max(proxies.length, rows.filter((r) => !r.dataset.tgx).length)).forEach((r) => r.remove());
      proxies.forEach((p, i) => {
        let row = rows[i];
        if (!row) {
          row = rows[0].cloneNode(true) as HTMLElement;
          row.dataset.tgx = '1';
          list.appendChild(row);
        }
        if (row.style.display) row.style.display = '';
        row.dataset.tg = String(i);
        const cc = (p.country ?? '').toLowerCase(), img = row.querySelector('img'), name = row.querySelector('.nm b'), meta = row.querySelector('.mt');
        if (img) { if (FLAG[cc]) img.setAttribute('src', FLAG[cc]); else img.removeAttribute('src'); img.setAttribute('alt', ''); }
        const title = hidden() ? numbered(countryName(cc), proxies.filter((x) => (x.country ?? '').toLowerCase() === cc).indexOf(p) + 1) || DOTS
          : (countryName(cc) || p.city || 'Telegram') + (countryName(cc) && p.city ? ' · ' + p.city : '');
        if (name) putText(name, title);
        const add = row.querySelector('.tgo');
        add?.setAttribute('aria-disabled', String(hidden())); // a copy has it from the row it was made of
        add?.setAttribute('aria-label', spoken(words().tgAdd(title === 'Telegram' ? '' : title))); // the design's label names its sample place
        const note = 'MTProto' + (p.via === 'relay' && p.via_country ? ` · ${this.viaWord} ${land(p.via_country)}` : '') + (p.ipv6 ? ' · IPv6' : '');
        const text = meta && [...meta.childNodes].reverse().find((n) => n.nodeType === Node.TEXT_NODE);
        if (text && text.nodeValue !== note) text.nodeValue = note;
        const sig = row.querySelector<HTMLElement>('.sig');
        if (sig) sig.style.display = 'none';
      });
      rows.slice(proxies.length).forEach((row) => { if (row.isConnected && row.style.display !== 'none') row.style.display = 'none'; });
    }
    // a press on a proxy's button: Telegram's own "add this proxy" page, which hands the link to the app
    onTg = (e: MouseEvent) => {
      const row = (e.target as Element | null)?.closest?.('.tgo')?.closest<HTMLElement>('.r.tgr');
      const link = row && this.sub()?.telegram?.[Number(row.dataset.tg)]?.link;
      // only Telegram's own page, whatever a subscription put in the link
      const url = link?.replace(/^tg:\/\/proxy\?/, 'https://t.me/proxy?') ?? '';
      if (url.startsWith('https://t.me/proxy?')) openOwn(url).catch(() => {}); // hidden, the line under the proxies says where to show them
    };

    // the owner's announcement in the title bar: the whole of it is in Settings (the design's link there leads nowhere by itself)
    onNews = (e: MouseEvent) => {
      if (!(e.target as Element | null)?.closest?.('.bn.own .bn-m')) return;
      e.preventDefault();
      try { sessionStorage.setItem('mg.sec', 'sub'); } catch { /* it opens on its first section */ }
      this.context('Settings');
    };

    sync() {
      this.ask('status');
      rpc<{ mode: string; effective: string }>('routes.get').then((r) => { this.route = seen.route = r; this.paint(); }, () => {});
      this.askSubs();
      this.lost.read();
    }
    lists = order(); // an answer that an event or a later question has overtaken is of before
    askSubs() { const newest = this.lists.ask(); rpc<{ subs: Sub[] }>('subs.list').then((r) => { if (newest() && !this.gone) this.applySubs(r.subs); /* applied, it chooses for the tray too */ }, () => {}); }
    lost = damage(() => { if (!this.gone) this.forceUpdate(); });
    hear = (code: string) => { if (code) this.setState({ cs: 'svc', wave: false }); else this.sync(); }; // what the icon's question found
    ask(method: string, params?: object) {
      const own = method === 'connect';
      this.take(own ? (connectVPN(params as { server: string; sub: string }) as Promise<Status | null>) : method === 'disconnect' ? disconnectVPN<Status>() : rpc(method, params), method !== 'status', own);
    }
    take(answer: Promise<Status | null>, look = true, own = false) {
      const newest = this.seq.ask(), was = this.live, since = answered();
      // an event has overtaken the answer: what it said is drawn again, now as of our own connect
      answer.then((s) => { serviceUp(); serviceSaid('', this.hear); if (!s) { if (newest()) this.ask('status'); return; } /* something else was asked for since */ if (own) this.mine = true; if (newest()) this.apply(s, own); else if (own && this.live && this.live !== was) this.apply(this.live); }, (err) => {
        // a failed call still comes back as a status event when the service is up; without the service, say so
        if (downOf(err)) {
          if (!newest()) return;
          if (serviceSaid(err.code, this.hear, since)) this.setState({ cs: 'svc', wave: false }); else this.ask('status');
        } else if (look) this.ask('status'); // a refused call sends no event: show what is true
      });
    }
    mine = false; // the person's own connect runs: it is shown, though the network asks to sign in all the same
    count = ticker(() => this.setState({ cpLeft: secondsLeft(this.live) }));
    apply(s: Status, own = false) {
      // the bypass has its own screens: here the VPN is off, and its errors are not this card's
      if (s.route === 'bypass') s = { ...s, state: 'off', step: '', server: '', server_id: '', protocol: '', error: '', purpose: '', whitelist_hint: false, other_vpn: undefined };
      this.seq.heard();
      hearClock(s);
      const was = this.live?.state;
      this.live = seen.status = s;
      if (s.state !== 'connected') this.traffic = null;
      const next: Record<string, unknown> = { sw: false, cs: '', wave: false, strip: stripOf(s), ...this.pzNext(s) };
      if (s.state !== 'connecting') next.wlTry = false; // "Try" on the hint shows busy until the connect ends either way
      if (!s.whitelist_hint) next.wlHintOff = false; // "Not now" lasts as long as this hint does
      if (!s.other_vpn || (s.state === 'connecting' && was !== 'connecting')) next.ovOff = false; // the banner's close lasts until the next connect
      if (paused(s)) Object.assign(next, { phase: 'off', cs: 'pz' });
      else if (pauseEnded(s) && ['connecting', 'reconnecting'].includes(s.state)) {
        // It tries by itself. When it has not come back in its time, that is a failure with its reason, though it goes on
        // trying; held closed by "always" it stays an attempt (the line under it says that the internet is blocked).
        const error = pauseError(s);
        Object.assign(next, { phase: 'ing', cs: error === 'offline' ? 'offline' : error !== null && pauseLost(s) && s.pause!.open ? this.failed({ ...s, error, resync: s.resync === 'same' ? 'same' : '' }) : 'rec' });
      } else if (s.state === 'connected') {
        Object.assign(next, { phase: 'on', secs: Math.max(0, Math.floor(Date.now() / 1000) - s.since_unix), wave: was === 'connecting' });
        if (next.wave) { clearTimeout(this.t2); this.t2 = setTimeout(() => this.setState({ wave: false }), 1900); }
      } else if (s.state === 'connecting') Object.assign(next, { phase: 'ing', cstep: STEP[s.step] ?? 0, ...(s.resync === 'changed' ? { cs: 'rfnew' } : {}) }); // the attempt the new settings started
      else if (s.state === 'reconnecting') Object.assign(next, { phase: 'ing', cs: s.error === 'offline' ? 'offline' : RESYNC[s.resync ?? ''] ?? 'rec' });
      else if (s.state === 'blocked') Object.assign(next, { phase: 'off', cs: holdOf(s.error) });
      else if (s.state === 'error' && s.error === 'no_subscription') next.phase = 'off';
      else if (s.state === 'error') Object.assign(next, { phase: 'off', cs: s.error === 'offline' ? 'offline' : this.failed(s) });
      else next.phase = 'off';
      if (!s.step && !(s.state === 'reconnecting' && (own || !s.error))) this.mine = false; // no attempt runs. The answer to our connect, and an event with no failure yet, come before the first step
      const card = portalCard(s, this.mine);
      if (card) Object.assign(next, { cs: card, under: next.cs, phase: card === 'cpc' ? 'ing' : 'off', cpLeft: secondsLeft(s) });
      const off = clockOff(s, this.mine), set = !card && s.state === 'error' && clockSet(s);
      // the phase is what the big button does: it stops a session that goes on by itself
      if (off) Object.assign(next, { cs: 'clock', ck: { ahead: off > 0, t: words().long(Math.abs(off)) }, phase: s.state === 'error' || pauseLost(s) && s.pause!.open ? 'off' : 'ing' });
      else if (set) Object.assign(next, { cs: '', phase: 'off' }); // that failure was the clock's, and nothing else is known
      if (!off) this.ckLeft();
      this.count((netOpen(s) || paused(s)) && !this.gone);
      this.setState(next);
      if (this.subsList && this.ended() !== this.over) this.applySubs(this.subsList); // the clock's error is known now, or is no more
      if (set && !this.gone && !this.blk && askedClock()) this.retry();
    }
    // the clock's card goes with the button that has the focus: the focus goes to the power button
    // of the state that comes (.fw-pw is the card's own, and is still there for a moment). Another card keeps the buttons and the focus
    ckLeft() { if (this.st().cs === 'clock' && document.activeElement?.closest?.('.fw-b')) this.pzFocus('.pw'); }

    // How a session that ended in an error is shown. "New settings: connecting again" is said while that one new
    // attempt runs (connecting); here it has ended too.
    failed(s: Status): string { const why = whyOf(s.error); return s.resync === 'running' ? 'rf' : s.resync === 'same' && why === 'error' ? 'rfsame' : why; }

    // ---- subscriptions
    sub(): Sub | null {
      const list = this.subsList ?? [];
      return list.find((u) => u.id === this.st().liveSub) ?? list[0] ?? null;
    }
    over = false; // as the list was applied last
    // the panel's word comes before the date: it may have stopped the subscription for another reason, and its clock may be ahead of ours
    ended() { const u = this.sub(), why = whyBlocked(u); return !!u && (why ? why === 'ended' : u.expire_unix > 0 && u.expire_unix < realNow()); }
    applySubs(list: Sub[]) {
      this.subsList = seen.subs = list;
      newNews(list);
      this.lost.listed(list.length);
      const sub = this.sub();
      // the design's own switches: which sample plan it thinks is shown (5 none, 4 expired) and whether it has servers
      const expired = this.over = this.ended();
      // the server chosen, or Auto when the list has it no more. While the same subscription has no servers (ended,
      // blocked) nothing says it is gone: the choice stays for when they are back
      const keep = sub && (sub.servers.length ? sub.servers.some((s) => s.id === this.st().sel) : sub.id === pref.get('sub'));
      const sel = keep ? this.st().sel : 'auto';
      const other = pref.get('sub') !== (sub?.id ?? '');
      pref.set('sub', sub?.id ?? '');
      pref.set('server', sel);
      if (other) drawProtocol(); // the tray's icon goes by the choice too
      this.setState({ si: !sub || this.adding ? 5 : expired ? 4 : 0, svN: sub?.servers.length ? 8 : 0, subst: whyBlocked(sub) || 'ok', liveSub: sub?.id, sel });
      const ids = sub ? sub.id + ':' + sub.servers.map((n) => n.id).join(',') : '';
      if (sub && ids !== hostsFor) {
        hostsFor = ids;
        rpc<{ hosts: typeof HOSTS }>('servers.hosts', { sub: sub.id }).then((r) => { Object.assign(HOSTS, r.hosts); this.forceUpdate(); }, () => {});
      }
      if (sub?.servers.length && !pingedAtStart) {
        pingedAtStart = true;
        this.pingNodes(sub.servers);
      }
    }
    connect() {
      const sel = this.st().sel;
      this.mine = true;
      this.ask('connect', { server: sel && sel !== 'auto' ? sel : 'auto', sub: this.sub()?.id ?? '' });
    }
    // picked: the protocol was chosen in the protocol menu (the design words that "Picked by you"; its own switch
    // for it is `prof`, a protocol of its sample node)
    choose(id: string, picked = false) {
      pref.set('server', id);
      this.setState({ sel: id, pop: false, prof: picked ? 'h2' : 'auto' }, () => {
        if (this.live && ['connected', 'connecting', 'reconnecting', 'paused'].includes(this.live.state)) this.connect(); // a pause ends with it
      });
    }
    // node by node, as the design staggers it: the numbers arrive down the list
    pingNodes(servers: Server[]) {
      nodesOf(servers).forEach((n, i) => setTimeout(() => this.ping(probe(n)), i * 140));
    }
    // latency to the given servers, measured by the service outside the tunnel
    ping(ids: string[]) {
      const sub = this.sub();
      if (!sub || !ids.length) return;
      const mark = (on: boolean) => Object.fromEntries(ids.map((id) => [id, on]));
      this.setState((old: any) => ({ checking: { ...old?.checking, ...mark(true) } }));
      rpc<{ rtt: Record<string, number> }>('servers.ping', { sub: sub.id, servers: ids }).then((r) => r.rtt, () => ({} as Record<string, number>)).then((rtt) => {
        // a server that did not answer keeps no number
        Object.assign(PINGS, Object.fromEntries(ids.map((id) => [id, rtt[id] ?? 0])));
        pref.set('pings', JSON.stringify(PINGS)); // the quick panel is another window: it reads the numbers from here
        // from the state as it is then: two answers in one tick must not undo each other
        this.setState((old: any) => ({ pings: { ...PINGS }, checking: { ...old?.checking, ...mark(false) }, flash: { ...old?.flash, ...mark(true) } }));
        setTimeout(() => this.setState((old: any) => ({ flash: { ...old?.flash, ...mark(false) } })), 750); // the design's flash on a fresh number
      });
    }
    // A link the app already has is not added again (the panel would refuse this device's second enrolment, and the
    // sheet would call a good link a bad one): its subscription is simply chosen.
    takeLink() {
      void invoke<string>('take_link').then(async (url) => {
        if (!url) return;
        this.qrShut(); // the form for the link comes in its place
        // on a cold start the list may not be here yet
        const list = this.subsList ?? (await rpc<{ subs: Sub[] }>('subs.list').then((r) => r.subs, () => [] as Sub[]));
        let known = '';
        for (const u of list) {
          const have = await rpc<{ url: string }>('subs.link', { id: u.id }).then((r) => r.url, () => '');
          if (have && have.trim() === url.trim()) { known = u.id; break; } // the very same goes before one with another name
          if (have && bare(have) === bare(url)) known ||= u.id;
        }
        if (known) { this.adding = false; return this.setState({ liveSub: known, add: 'none', subsPop: false }, () => this.applySubs(this.subsList ?? list)); }
        // Nothing is fetched for a link that came from outside: it is put into the form, and the user's own press on
        // the button sends it. (A page could otherwise make the service call any address by getting one click.)
        this.offered = url;
        this.addMode(true);
      }, () => {});
    }
    // preview first: nothing is added until the user presses the button on the sheet
    addSeq = 0;
    startAdd(text: string) {
      text = text.trim();
      if (!text) return;
      this.lastText = text;
      this.pending = null;
      this.setState({ add: 'check', subsPop: false });
      // an answer counts only for the newest request, and only while its sheet is still open
      const seq = ++this.addSeq, stale = () => seq !== this.addSeq || this.st().add !== 'check';
      rpc<Sub>('subs.preview', { text }).then(
        (sub) => { if (stale()) return; this.pending = { text, sub }; this.setState({ add: 'basic' }); },
        (err) => {
          if (stale()) return;
          this.addFailed(err);
        },
      );
    }
    // The sheet for a link that failed. No answer from the service or the VPN owner's server, or an error of it, is not a bad link: it gets the
    // "try again" sheet. The words, when there are any, replace the design's text, which would only guess.
    addFailed(err: any) {
      const w = words(), code = String(err?.code ?? '');
      const kinds = kindList(err?.unsupported_kinds);
      this.noAnswer = code;
      this.refused = code === 'refused';
      this.refusal = this.refused ? String(err.message ?? '')
        : code === 'no_servers' ? (kinds && kinds !== KIND.other ? w.onlyKinds(kinds) : w.addErr.no_servers)
        : w.addErr[code] ?? w.subErr[code] ?? '';
      this.setState({ add: ['offline', 'fetch_failed', 'server_error', 'service_down', 'timeout'].includes(code) ? 'offline' : 'badlink' });
    }
    // One more subscription: the design's own first-subscription form, in place of the stage, with a way back.
    // (It used to read the clipboard at once and call whatever was there a bad link.)
    adding = false;
    addMode(on: boolean) {
      this.adding = on;
      // before the service has answered there is no list, which is not an empty one: that would forget the choice
      this.setState({ subsPop: false, add: 'none', ...(this.subsList ? {} : { si: 5 }) }, () => { if (this.subsList) this.applySubs(this.subsList); });
    }
    // a press on "Where do I get a link?" shows the answer under the form, a second press takes it away. Drawn again
    // after every update: the form is redrawn from the design's markup, which has no such line.
    whereOpen = false;
    onWhere = (e: MouseEvent) => {
      if (!(e.target as Element | null)?.closest?.('.onb .onb-alt a')) return;
      e.preventDefault();
      this.whereOpen = !this.whereOpen;
      this.paintWhere();
    };
    paintWhere() {
      const onb = document.querySelector('.onb'), old = onb?.querySelector('.mg-where');
      if (!onb || !this.whereOpen) return void old?.remove();
      if (!old) onb.append(Object.assign(document.createElement('p'), { className: 'mg-where', textContent: WHERE[document.documentElement.lang] ?? WHERE.en }));
    }
    paintUnread() {
      const facts = document.querySelector('.sheet .ad-f, .ad-f');
      const sub = this.st().add === 'basic' || this.st().add === 'confirm' ? this.pending?.sub : null;
      const old = facts?.parentElement?.querySelector('.mg-unread');
      if (!facts || !sub?.unsupported) return void old?.remove();
      const text = (UNREAD[document.documentElement.lang] ?? UNREAD.en)(sub.unsupported, kindList(sub.unsupported_kinds) || '…');
      if (old) { if (old.lastChild?.textContent !== text) old.lastChild!.textContent = text; return; }
      const note = Object.assign(document.createElement('p'), { className: 'ad-note mg-unread' });
      note.append(Object.assign(document.createElement('span'), { className: 'gl g-info-circle' }), text);
      facts.after(note);
    }
    paintAddBack() {
      const alt = document.querySelector('.onb .onb-alt');
      const old = alt?.querySelector('.mg-back');
      if (!alt || !this.adding || !this.subsList?.length) return void old?.remove();
      if (old) return;
      const back = Object.assign(document.createElement('button'), { className: 'mg-back', textContent: BACK[document.documentElement.lang] ?? BACK.en });
      back.onclick = () => this.addMode(false);
      alt.append(document.createElement('i'), back);
    }
    fromClipboard() {
      this.refusal = '';
      invoke<string>('clipboard_text').then((t) => (t.trim() ? this.startAdd(t) : this.setState({ add: 'badlink', subsPop: false })),
        () => this.setState({ add: 'badlink', subsPop: false }));
    }
    addFromField() {
      const typed = valueOf(document.querySelector<HTMLInputElement>('.onb-in input'));
      const same = (a: string, b: string) => a.replace(/\s/g, '') === b.replace(/\s/g, '');
      if (typed.trim()) this.startAdd(this.pasted && same(typed, this.pasted) ? this.pasted : typed);
      else this.fromClipboard();
    }
    addFromFile() {
      const input = Object.assign(document.createElement('input'), { type: 'file', accept: '.conf,.txt,text/plain' });
      // a subscription is small; anything else was picked by mistake
      input.onchange = () => { this.refusal = ''; const f = input.files?.[0]; if (f && f.size <= 1 << 20) void f.text().then((t) => this.startAdd(t)); else if (f) this.setState({ add: 'badlink', subsPop: false }); };
      input.click();
    }

    // the mock's own timers must not move the phase
    runSteps() {}
    switchTo(id: string) { this.choose(id); }
    setPhase(p: string) { if (p === 'off') this.ask('disconnect'); else this.connect(); }
    toggle() {
      if (this.blk || this.cs?.startsWith('svc')) return;
      if (paused(this.live)) {
        this.pzLeft();
        this.setState({ phase: 'ing', cs: '', cstep: 0, wave: false });
        return this.take(endPause<Status>(), true, true);
      }
      // off, failed, held closed after a retry that cannot succeed, or a sign-in is wanted: the button connects; otherwise it stops
      const idle = !this.live || pauseLost(this.live) && !!this.live.pause!.open && !['offline', 'rec'].includes(this.cs) || ['off', 'error', 'blocked', 'sign_in'].includes(this.live.state) || ['cpa', 'cpd', 'cpe'].includes(this.cs);
      if (!idle) return this.ask('disconnect');
      this.retry();
    }
    retry() {
      this.ckLeft();
      this.setState({ phase: 'ing', cs: '', cstep: 0, wave: false }); // the button answers at once; the service confirms
      this.connect();
    }

    // The channel for allowlists in the design's logic is its sample: `wl` (none, yes), `wlN` (how many) and the
    // choice 'wl'. Shown those switches for one render, it words the card, the bar and the hover card in the window's
    // language; the data is put in after.
    wls(): Server[] { return this.subsList ? wlOf(this.sub()?.servers ?? []) : []; }
    wlUsed(): boolean { const s: Status | null = this.live; return !!s && s.purpose === 'whitelist' && (['connected', 'connecting', 'reconnecting'].includes(s.state) || s.state === 'error' && !!s.whitelist_by_rule); } // the rule's pick stays marked once it has ended
    wlPicked(): boolean { const wls = this.wls(); return wls.length > 0 && (this.wlUsed() || wls.some((x) => x.id === this.st().sel)); }
    renderVals() {
      const wls = this.wls(), wlSel = this.wlPicked(), real = this.state;
      let v: any;
      // the chosen channel for allowlists that did not come up has a state of its own (the status names no purpose
      // once the session has ended: the choice says it)
      const wlErr = wlSel && (real?.cs === 'error' || real?.cs === 'rfsame');
      // asked at each drawing: the card goes by itself once the protocol, or the subscription, is another, and once a server is
      // chosen: its advice is about Auto. (The tray says why VPN is off, which is so until the next connect.)
      const noProto = !real?.cs && real?.phase === 'off' && (real?.sel || 'auto') === 'auto' && noProtocol(this.live, this.sub()?.servers ?? []);
      // before the first status the design's own default is "connected". Perhaps closed: the strip says it, not the line about the pause's end
      this.state = { ...real, ref: updateOf(this.sub()?.id)?.on, pz: { ...this.pz(), ...(this.live?.perhaps_closed ? { end: '' } : {}) }, phase: real?.phase ?? 'off', wl: wls.length ? 'yes' : 'none', wlN: wls.length > 1 ? 3 : 1, ...(wlSel ? { sel: 'wl' } : {}), ...(wlErr ? { cs: 'wlerr' } : real?.cs === 'svc' ? { cs: 'svc' + fixStep() } : noProto ? { cs: 'proto' } : {}) };
      try { v = super.renderVals(); } finally { this.state = real; }
      // under the subscription's name: what a damaged file cost, then support's request for diagnostics, until it is answered,
      // past its time or put off
      const q = askOf(this.sub());
      v.ask = this.lost.say(this.subsList?.length, (to) => this.context(to), () => document.querySelector<HTMLElement>('.onb-in input')?.focus());
      if (!v.ask && q && !askSeen('ask.hid', q.id)) v.ask = {
        ...askSay(q), hide: once(() => { askMark('ask.hid', q.id); this.forceUpdate(); }),
        // the window is on Diagnostics: it opens there at once
        open: once(() => { try { sessionStorage.setItem('mg.ask', '1'); } catch { /* the same button is there */ } this.context('Diag'); }),
      };
      PROTO.trusttunnel[0] = 'isTt' in (v.cur ?? {}) ? 'tt' : 'vless';
      const s: Status | null = this.live;
      const on = !!s && s.state === 'connected';
      if (on && this.traffic) {
        v.down = mbps(this.traffic.rx_bps);
        v.up = mbps(this.traffic.tx_bps);
        v.msTxt.cur = v.cur.ms = this.traffic.rtt_ms ? String(this.traffic.rtt_ms) : '—'; // 0: not measured yet
      } else if (on) v.down = v.up = '0.0';
      // which server is in use is not known: its label is not seen (shell.css), whatever card is there. Home may have been opened
      // just now, and its own question is not answered yet
      if (real?.cs === 'svc' || serviceDown()) v.svCls += ' quiet';
      this.pzVals(v);
      v.toggle = once(() => this.toggle()); // it stands where the pause's button was
      v.nb.close = once(() => this.take(pressStrip(s), true, paused(s))); // on the card "Close now" is one of csB
      v.csUnblock = () => void unblock(s).catch(() => this.ask('status')); // refused: show what is true
      // another VPN on this PC (the service looked when the connect began): a banner in the design's slot, unless it shows one
      if (s?.other_vpn && !this.st().ovOff && !v.bn?.on) {
        const o = words().otherVpn(s.other_vpn, mask);
        v.bn = { on: true, icon: 'warning-circle', t: o.title, s: o.text, sC: '', href: '#', act: '', hasAct: false, tone: s.other_vpn.state === 'default_route' ? 'warn' : '', close: once(() => this.setState({ ovOff: true })) };
      }
      // then what the VPN's owner announces. "mo" keeps the Persian digit pass off a text that is not ours
      const from = this.adding ? null : this.sub(), news = announced(from);
      if (from && news && !v.bn?.on && newsAway()[from.id] !== markOf(news)) {
        v.bn = { on: true, icon: 'megaphone', t: words().fromOwner, s: mask(news.replace(/\s*\n\s*/g, ' ')), sC: 'mo', href: '#', act: '', hasAct: false, tone: 'own', close: once(() => { putNews(from.id, news, this.subsList ?? []); this.forceUpdate(); }) };
      }
      // the detector's chip is the design's sample until the detectors exist; meanwhile it says that the VPN came back by itself, or a line of its own says
      // why Auto moved (live-moves.ts)
      const back = renewedNow(s?.renewed_unix) && s!.renewed_unix! >= (s?.switched?.unix ?? 0); // the newer of the two; good news leads nowhere: no arrow
      const moved = s?.switched ? switchLine(s, this.subsList ?? []).text : '';
      v.det = !on || wlSel || !(back || moved) ? { on: false } : back ? { on: true, c: 'said', t: words().renewed[0], a: '' }
        : { on: false, mv: true, t: moved, go: () => { try { sessionStorage.setItem('mg.tab', 'mv'); } catch { /* it opens on the results */ } this.context('Diag'); } }; // on "Server changes"
      if (v.pz.fail) v.det = { on: false }; // one line at a time
      if (this.cs === 'wlerr' && s?.error !== 'no_server_answers') v.csS = ''; // "no DNS server answers" is that code only
      if (!s) v.offOk = false; // nothing is known yet: neither "connected" nor "off" is said
      v.rdDiag = diagDot(this.sub(), s);
      const sample: string = v.cur.title;
      if (this.subsList || this.st().si === 5) this.subsVals(v, on ? s : null); else this.noVals(v);
      // "Connecting to …": the server of this attempt; while Auto has not chosen one, no name
      if (!wlSel && this.st().cstep === 2) v.stepTxt = this.goal() ? v.stepTxt.replace(sample, v.cur.title) : v.connT;
      if (wlSel) v.msTxt.cur = v.cur.ms = '—'; // the channel has no latency number
      if (v.fl.on) this.failVals(v);
      return v;
    }
    // The card of a failure is the design's; its buttons act on the service, and its path names the server that failed.
    failVals(v: any) {
      const again = () => (this.cs === 'clock' ? this.retry() : this.toggle()), show = v.csB.go, asked = this.sub()?.id;
      // whatever Windows said, the service may answer by now
      const fix = () => void fixService().then(() => { if (!this.gone) this.sync(); });
      const go: Record<string, () => void> = {
        // the card stays, and the focus on its button; the window asks again when it has the focus back
        time: once(() => { askClock(); void invoke('open_time_settings').catch(askedClock); }),
        settings: once(() => { try { sessionStorage.setItem('mg.sec', 'conn protocol'); } catch { /* it opens on that section */ } this.context('Settings'); }),
        again, connect: again, unblock: v.csUnblock, fix, retry: fix,
        // the list lights up; for the keyboard the focus goes there too
        other: () => { show(); setTimeout(() => document.querySelector<HTMLElement>('.servers .list button')?.focus({ preventScroll: true })); },
        // the new key is tried at once, unless the person or the service has moved on meanwhile
        refresh: () => void this.refresh().then((ok: boolean) => { if (ok && !this.gone && this.sub()?.id === asked && ['error', 'blocked'].includes(this.live?.state ?? '') && this.live?.error === 'auth_rejected') this.toggle(); }),
        signin: once(() => (this.cs === 'cpe' ? openPage() : this.take(openNet()))), more: once(() => this.take(openNet())),
        on: once(() => this.toggle()), keep: once(() => this.ask('disconnect')),
        done: once(() => this.connect()), // closes the network first, and goes to the server picked meanwhile
        shut: once(() => this.take(closeNet())),
        skip: once(() => { putAway(this.live); if (this.live) this.apply(this.live); }),
      };
      v.csB = { ...v.csB, go: go[v.csB.a] ?? v.csB.go, go2: go[v.csB.a2] ?? v.csB.go2 };
      v.cpPage = { ...v.cpPage, go: once(openPage) }; // the browser only: the network is open already
      const s: Status | null = this.live, servers = this.sub()?.servers ?? [];
      const id = s && s.server !== 'auto' ? s.server : '';
      const nodes = nodesOf(servers), hit = ['error', 'blocked'].includes(s?.state ?? '') && nodes.find((n) => n.entries.some((e) => e.s.id === id));
      // Auto names nobody: the server a press would connect to, as in the bar. No list: "Server" (the design's name is a sample)
      const { country = '', flag = '' } = v.cur.isWl ? v.cur : hit ? { country: hit.name, flag: hit.flag } : nodes.length ? v.cur : {};
      v.fl = { ...v.fl, ...(v.fl.named ? { svT: country || words().server } : {}), flag, sv: flag ? v.fl.sv : v.fl.sv + ' many', bar: v.fl.bar && !!country };
    }

    // the channel a press on the card connects to: the one in use, the one chosen, the one chosen last time, the first
    wlCur(wls: Server[]): Server {
      const s: Status | null = this.live;
      return (this.wlUsed() && wls.find((x) => x.id === s!.server_id)) || wls.find((x) => x.id === this.st().sel) || wls.find((x) => x.id === pref.get('wl')) || wls[0];
    }
    // The card under the list, the bar under the button and the hint, on the subscription's own channels. The words
    // are the design's (see renderVals); its sample country gives way to the channel's.
    wlVals(v: any, wls: Server[], wlSel: boolean, on: Status | null) {
      const has = wls.length > 0 && !!v.wl.has;
      if (!has) { Object.assign(v.wl, { has: false, hint: false, onNow: false }); return; }
      const c = this.wlCur(wls), sample: string = v.wl.country ?? '';
      const go = (id: string) => { pref.set('wl', id); this.choose(id); };
      const trying = !!this.st().wlTry && this.st().phase === 'ing';
      Object.assign(v.wl, {
        has, flag: wlFlag(c), country: wlName(c), multi: wls.length > 1,
        list: wls.map((x) => ({ n: wlName(x), flag: wlFlag(x), c: x.id === c.id ? 'on' : '', on: x.id === c.id ? 'true' : 'false', pick: () => go(x.id) })),
        rcls: wlSel ? 'on' : '', on: wlSel ? 'true' : 'false', now: !!on && on.purpose === 'whitelist', onNow: !!on && on.purpose === 'whitelist',
        sub: sample ? String(v.wl.sub).replace(' · ' + sample, ' · ' + wlName(c)) : v.wl.sub,
        pick: () => { if (!wlSel) go(c.id); },
        // the service says when the ordinary servers have failed for a reason of the network
        hint: !this.st().wlHintOff && (!!this.live?.whitelist_hint && !clockOff(this.live) && !clockSet(this.live) || trying), // with a wrong clock that is not why
        autoT: () => void rpc<{ whitelist_auto?: boolean }>('settings.set', { whitelist_auto: !this.st().wlAuto }).then((r) => this.setState({ wlAuto: !!r.whitelist_auto }), () => {}),
        // a failed session is not running: choosing alone would not connect
        tryGo: () => { if (trying) return; pref.set('wl', c.id); pref.set('server', c.id); this.setState({ sel: c.id, pop: false, wlTry: true, phase: 'ing', cs: '', cstep: 0, wave: false }, () => this.connect()); },
      });
      if (wlSel && v.cur?.isWl) Object.assign(v.cur, { flag: wlFlag(c), country: wlName(c), title: wlName(c), flagLabel: wlName(c) });
    }

    goal() {
      const s: Status | null = this.live;
      return s && ['connecting', 'reconnecting'].includes(s.state) ? goalOf(s, this.sub()?.servers ?? [], this.st().sel || 'auto') : undefined;
    }

    // Until the service has given the list: the same card, plan and list with nothing in them, so that nothing moves when
    // it comes. The subscription, its days and the servers of the design are a sample.
    noVals(v: any) {
      const none = () => {}, line = '\u00a0'; // an empty line keeps its height
      v.sub = { name: line, ini: '', tone: 'lav', meta: line, metaC: '', srcT: '', srcCls: 'hide' };
      for (const k of ['t', 'd', 'v']) Object.assign(v.sub, { [k + 'V']: '—', [k + 'S']: line, [k + 'P']: '0%', [k + 'G']: '', [k + 'N']: 1, [k + 'Inf']: false, [k + 'Fin']: true });
      v.sigCls.de = 'nov';
      v.msTxt.de = v.msTxt.cur = '—';
      Object.assign(v, {
        subs: [], subsOpen: false, toggleSubs: none, rows: [], rowsBad: [], badLbl: 'hide', srvN: '', tgN: '', noTg: false, hasTg: false,
        cur: {}, profs: [], showBar: false, tip: { pl: [] }, tipC: '', updT: '', refreshSub: none, pingAll: none,
        svCls: this.cs?.startsWith('svc') ? 'dim' : '', // no list to come while the service is not there
      });
    }

    subsVals(v: any, on: Status | null) {
      const w = words();
      const list = this.subsList ?? []; // none yet: the form for a link that came before the service answered
      const sub = this.sub();
      const sel: string = this.st().sel || 'auto';
      const now = realNow();

      // why the last update of it gave nothing: a stopped subscription says why,
      // and when it could not be asked again, that comes first: the reason is in the title too. In the list the reason is brief
      const trouble = (u: Sub, err: string, brief = false) => (err === 'inactive' || err === 'app_disabled' ? whyStopped({ ...u, error: err }, w.subErr, brief) : w.subErr[err])
        || (stopped(u) && w.keep[err] ? `${w.keep[err]} · ${whyStopped(u, w.subErr, brief)}` : w.stale(w.time(u.updated_unix), w.keep[err]));
      const card = (u: Sub) => {
        const daysLeft = Math.ceil((u.expire_unix - now) / DAY);
        const ended = stopped(u) === 'expired' || u.expire_unix > 0 && u.expire_unix <= now; // by the panel's word: it may give no date, or one that is still ahead
        const forever = u.expire_unix === 0 && !ended;
        const st = forever ? w.noEndCap : ended ? w.expired : w.left(w.days(daysLeft));
        const tone = ended ? 'bad' : !forever && daysLeft <= 3 ? 'warn' : '';
        const capped = u.total_bytes > 0;
        const left = Math.max(0, u.total_bytes - u.used_bytes);
        const file = u.kind === 'awg'; // pasted links are links; an AmneziaWG config is a file
        // Hidden, the card says neither the term nor the traffic, and its bars and tones give away neither. That it has ended is a state: it stays
        const covered = !hidden() ? {} : {
          name: DOTS, ini: DOT, host: mask(u.host), st: ended ? w.expired : DOTS, stCls: ended ? 'bad' : '', ...(u.error ? {} : { meta: `${w.servers(nodesOf(u.servers).length)} · ${ended ? w.expiredMeta(DOTS) : DOTS}` }),
          tV: ended ? w.expired : DOTS, tS: ended ? w.expiredOn(DOTS) : '\u00a0', tP: '0%', tG: ended ? 'bad' : '', tInf: false, tFin: true,
          dV: ended ? '—' : DOTS, dS: ended ? w.renew : '\u00a0', dP: '0%', dG: '', dInf: false, dFin: true,
        };
        return {
          name: u.name, ini: (u.name.trim()[0] ?? '?').toUpperCase(), tone: 'lav', host: u.host, st, stCls: tone,
          meta: u.error ? trouble(u, u.error) : `${w.servers(nodesOf(u.servers).length)} · ${forever ? w.noEnd : ended ? w.expiredMeta(w.date(u.expire_unix)) : w.left(w.days(daysLeft))}`,
          metaC: u.error ? 'stale' : '',
          tV: forever ? w.lifetime : ended ? w.expired : w.days(daysLeft), tS: forever ? w.noEnd : ended ? (u.expire_unix && u.expire_unix <= now ? w.expiredOn(w.date(u.expire_unix)) : '\u00a0') : w.until(w.date(u.expire_unix)),
          tP: forever ? '100%' : `${Math.max(0, Math.min(100, Math.round((daysLeft / 30) * 100)))}%`, tG: forever ? 'inf' : tone, tN: 1, tInf: forever, tFin: !forever,
          dV: ended ? '—' : capped ? w.size(left) : u.used_bytes ? w.size(u.used_bytes) : '—', dS: ended ? w.renew : capped ? w.leftOf(w.size(u.total_bytes)) : u.used_bytes ? w.used : '',
          dP: capped ? `${Math.round((left / u.total_bytes) * 100)}%` : '100%', dG: capped ? '' : 'inf', dN: 1, dInf: !capped, dFin: capped,
          // devices: only a Mistgate panel reports them
          vV: u.devices_limit ? `${u.devices_used ?? 0} / ${u.devices_limit}` : '—', vS: '', vP: u.devices_limit ? `${Math.min(100, Math.round(((u.devices_used ?? 0) / u.devices_limit) * 100))}%` : '0%',
          vG: u.devices_limit && (u.devices_used ?? 0) >= u.devices_limit ? 'warn' : '', vN: 1, vInf: false, vFin: true,
          src: file ? 'file' : 'link', srcT: file ? w.file : w.link, srcCls: file ? 'src-file' : 'src-link',
          ...covered,
        };
      };

      // ---- the subscription card and the switcher
      if (sub) v.sub = card(sub);
      const rmT = v.subs?.[1]?.rmT ?? 'Remove';
      v.subs = list.map((u) => ({
        ...card(u), ...this.smVals(u, (err: string) => trouble(u, err, true), w.synced(w.time(u.updated_unix))), dcKey: u.id, cls: u.id === sub?.id ? 'on' : '', on: u.id === sub?.id ? 'true' : 'false',
        // choosing a subscription also leaves the "add one more" form. (A row comes under the pointer when the name's field goes: see once)
        pick: once(() => { this.adding = false; this.whereOpen = false; this.setState({ liveSub: u.id, subsPop: false, mFor: undefined, sel: 'auto' }, () => this.applySubs(list)); }),
        // the design words the dialog from its own sample at this index: 1 is its "link" sample ("Remove", not "Sign out")
        ask: () => { this.rmId = u.id; this.setState({ rmAsk: 1, mFor: undefined }); }, rmT,
        qrCan: u.kind === 'url', qrGo: (e?: { currentTarget: HTMLElement }) => this.qrGo(u.id, e?.currentTarget ?? null),
      }));
      v.ren = this.renVals();
      if (v.rmOpen) {
        const name = mask(list.find((u) => u.id === this.rmId)?.name);
        v.rmTitle = v.rmTitle.replace(v.rmName, name);
        v.rmName = name;
        v.rmDo = () => { void rpc('subs.remove', { id: this.rmId }).catch(() => {}); this.setState({ rmAsk: null, subsPop: false }); };
      }
      const baseToggle = v.toggleSubs;
      v.toggleSubs = (e?: { currentTarget?: Element; detail?: number }) => {
        // the "Add subscription" row of the switcher shares the switcher's handler in the design
        if (e?.currentTarget?.classList.contains('add')) once(() => this.addMode(true))(e);
        else baseToggle();
      };
      v.addSub = () => this.addFromField();
      v.addFile = () => this.addFromFile();
      v.updT = sub?.updated_unix ? w.synced(w.time(sub.updated_unix)) : ''; // under "No servers yet": when the list was last taken
      v.refCls = updateOf(sub?.id)?.on ? 'busy' : '';
      v.refreshSub = () => void this.refresh();
      // Telegram proxies come from a Mistgate panel only; their rows are plain markup, filled in paintTg
      const tgN = sub?.telegram?.length ?? 0;
      Object.assign(v, { tgN, noTg: tgN === 0, hasTg: tgN > 0, tgOpen: () => {}, ...(hidden() && { tgFootCls: 'hide' }) }); // pressed, a hidden proxy does not open Telegram

      // ---- servers: one row per node
      const servers = sub?.servers ?? [];
      const nodes = nodesOf(servers);
      const wls = wlOf(servers), wlSel = this.wlPicked();
      const has = (n: Node, id: string) => n.entries.some((e) => e.s.id === id);
      // the numbers of the whole session, not this visit's copy: a ping that ends after the screen was left still shows
      const pings: Record<string, number> = PINGS, checking: Record<string, boolean> = this.st().checking ?? {}, flash: Record<string, boolean> = this.st().flash ?? {};
      // the card beside a row under the pointer: where the server is and what it offers (the design's own card;
      // its "straight to server" wording comes from the design's sample row)
      const direct: string = (v.rows as any[] | undefined)?.find((r) => !r.via)?.tipD?.route ?? '';
      // A relay is another server's address: when a path enters at the address of a server in this list, it goes
      // "via" that server's country, in the design's own wording of the mark ("via RU").
      const sample = (v.rows as any[] | undefined)?.find((r) => r.via && r.mark && !r.bare);
      const viaWord: string = sample ? String(sample.mark).replace(sample.via, '').trim() : 'via';
      const entryAt = new Map<string, string>(); // a directly reached address -> its country code
      for (const x of servers) {
        const h = HOSTS[x.id]?.host;
        if (h && x.country && (!x.via || x.via === 'direct')) entryAt.set(h, x.country.toUpperCase());
      }
      this.viaWord = viaWord;
      // the panel names the relay's country; an older panel does not, and the entry address tells
      const through = (x: Server) => { const cc = x.via === 'relay' ? x.via_country || entryAt.get(HOSTS[x.id]?.host ?? '') : ''; return cc ? `${viaWord} ${land(cc)}` : ''; };
      for (const x of servers) { const t = through(x); if (t) VIA[x.id] = t; else delete VIA[x.id]; }
      // a node reached only through relays says so on its row
      const viaOf = (n: Node) => n.via || (n.entries.every((e) => e.s.via === 'relay') ? through(n.entries[0].s) : '');
      // a server whose certificate the subscription asks not to check says so: the design's amber mark on the row
      // (over the relay mark, which the card still words), and in full in the protocol menu; the card's route line has no room for it
      const bareOf = (n: Node) => n.entries.some((e) => e.s.insecure);
      const LOAD: Record<string, number> = { low: 25, medium: 55, high: 85 };
      const tipOf = (n: Node, ms: string) => {
        const at = n.entries.map((e) => HOSTS[e.s.id]).find(Boolean);
        const kinds = [...new Set(n.entries.map((e) => e.s.via).filter((k) => k && k !== 'direct'))] as string[];
        const plain = n.entries.some((e) => !e.s.via || e.s.via === 'direct');
        const load = LOAD[n.entries[0].s.load ?? ''] ?? 0; // 0: the panel did not say, the line is hidden
        return {
          flag: n.flag, title: n.name + sufOf(n), city: n.entries[0].s.node ? mask(n.entries[0].s.city) : '',
          host: mask(at?.host) || '—', ip: at && hidden() ? DOTS : at ? (at.ips[0] ?? (/^[\d.:a-f]+$/i.test(at.host) ? at.host : '—')) + (at.ips.length > 1 ? ` +${at.ips.length - 1}` : '') : '—',
          route: viaOf(n) || (plain || !kinds.length ? direct : kinds.map((k) => (k === 'warp' ? 'WARP' : k)).join(' · ')),
          pl: [...new Map(n.entries.map((e) => [e.fam, { c: e.fam, t: PROTO[e.s.protocol]?.[2] ?? e.s.protocol }])).values()],
          load, loadC: load > 70 ? 'hi' : '', ms, msC: ms === '—' ? 'nov' : '', isWl: false, notWl: true, kc: '',
        };
      };
      // the server in use, by its id: names repeat (two servers of one country)
      const inUse = (e: Entry) => !!on && (on.server_id ? e.s.id === on.server_id : e.s.name === on.server);
      const row = (n: Node) => {
        const ids = n.entries.map((e) => e.s.id);
        const best = Math.min(...ids.map((id) => pings[id] || Infinity));
        const busy = ids.some((id) => checking[id]);
        const fams = new Set(n.entries.map((e) => e.fam));
        const ms = best === Infinity ? '—' : String(best);
        return {
          tipD: tipOf(n, ms), hout: () => this.setState({ tipId: '' }),
          // placed as the design places it: left of the list, level with the row, kept inside the list
          hin: (e: any) => {
            const el: HTMLElement = e.currentTarget, r = el.getBoundingClientRect(), sv = el.closest('.servers')!.getBoundingClientRect(), rtl = getComputedStyle(el).direction === 'rtl';
            const tall = (document.querySelector('.stip') as HTMLElement | null)?.offsetHeight || 250;
            this.setState({ tipId: n.key, tipX: Math.round(rtl ? sv.right + 10 : sv.left - 282), tipY: Math.round(Math.max(sv.top, Math.min(r.top - 10, sv.bottom - tall))) });
          },
          key: n.key, id: n.name, country: n.name, suf: sufOf(n), bare: bareOf(n), mark: bareOf(n) ? w.noCert : viaOf(n), mkc: bareOf(n) ? 'upd' : viaOf(n) ? '' : 'hide', flag: n.flag, via: viaOf(n), hasVia: !!viaOf(n),
          now: !!on && n.entries.some((e) => inUse(e)),
          h2: fams.has('h2'), vless: fams.has('vless'), awg: fams.has('awg'), tt: fams.has('tt'), label: [...new Set(n.entries.map((e) => e.full))].join(', '),
          rcls: has(n, sel) ? 'on' : '', on: has(n, sel) ? 'true' : 'false', pick: () => { if (!has(n, sel)) this.choose(ids[0]); },
          vd: '', vt: '', vi: 'check', vc: 'hide', vo: 0, vrow: '', pisC: '',
          sigX: best === Infinity ? 'nov' : '', sig: (best === Infinity ? '' : quality(best)) + (busy ? ' busy' : '') + (ids.some((id) => flash[id]) ? ' flash' : ''), ping: () => this.ping(probe(n)), ms: best === Infinity ? '—' : String(best),
        };
      };
      // the search: a server as the list calls it, a country, a city, the panel's own wording, or a piece of the address
      const q = String(this.st().q ?? '').trim().toLowerCase();
      const found = (r: Node) => { const n = r.was ?? r; return !q || [r.name + sufOf(r), n.name, n.extra, n.via, ...n.entries.flatMap((e) => [e.s.name, e.s.city, e.s.country, HOSTS[e.s.id]?.host])].some((x) => x?.toLowerCase().includes(q)); };
      const allIds = servers.map((n) => n.id);
      const bestAll = Math.min(Infinity, ...allIds.map((id) => pings[id] || Infinity));
      Object.assign(v, {
        rows: nodes.filter(found).map(row), rowsBad: [], badLbl: 'hide', srvN: nodes.length, hasSrv: nodes.length > 0, noSrvList: nodes.length === 0,
        isAuto: sel === 'auto' && !wlSel, autoCls: sel === 'auto' && !wlSel ? 'on' : '', pickAuto: () => this.choose('auto'),
        pingAll: () => this.pingNodes(servers), allBusy: allIds.some((id) => checking[id]) ? 'busy' : '',
      });
      if (this.tipHid !== hidden()) this.tipLast = null; // what it kept is of before
      this.tipHid = hidden();
      const tipRow = (v.rows as any[]).find((x) => x.key === this.st().tipId);
      const wlTip = this.st().tipId === 'wl' && wls.length > 0 && !!v.tip?.isWl; // the design's own card for the channel
      if (wlTip) {
        const c = this.wlCur(wls), at = HOSTS[c.id];
        // no UDP through the channel, on any panel so far: the card says what that means
        this.tipLast = { ...v.tip, flag: wlFlag(c), title: wlName(c), host: mask(at?.host) || '—', ip: mask(at?.ips[0]) || '—', noUdp: true };
      } else if (tipRow) this.tipLast = tipRow.tipD;
      // a row that went away under the pointer (its subscription removed, the list redrawn) never says "pointer left":
      // without this its card stayed on screen, empty
      else if (!wlTip) v.tipC = '';
      v.tip = this.tipLast ?? v.rows[0]?.tipD ?? { pl: [] };
      // the Auto row carries the best number of the list (the design keys it to its sample node "de")
      v.sigCls.de = bestAll === Infinity ? 'nov' : quality(bestAll);
      v.msTxt.de = bestAll === Infinity ? '—' : String(bestAll);
      // the bar under the button: the node and protocol in use, or the ones a press would connect to
      // Auto connects to the server that answers quickest: the bar shows the one the numbers point to
      const quick = (n: Node) => Math.min(...n.entries.map((e) => pings[e.s.id] || Infinity));
      const quickest = nodes.reduce<Node | undefined>((a, n) => (quick(n) < (a ? quick(a) : Infinity) ? n : a), undefined);
      const goal = this.goal();
      const node = (on && nodes.find((n) => n.entries.some((e) => inUse(e)))) || (goal && nodes.find((n) => has(n, goal.id))) || nodes.find((n) => has(n, sel)) || quickest || nodes[0];
      if (!node && !wlSel) v.showBar = false; // only channels for allowlists, none chosen: there is no server to name
      if (node && !wlSel) {
        // (the plain path first in the list: Auto does not choose a relay or a WARP exit when a plain path exists)
        const entry = (on && node.entries.find((e) => inUse(e))) || (goal && node.entries.find((e) => e.s.id === goal.id)) || node.entries.find((e) => e.s.id === sel) || node.entries[0];
        const picked = this.st().prof === 'h2' && sel !== 'auto';
        Object.assign(v.cur, {
          country: node.name, suf: sufOf(node), title: node.name, flag: node.flag, flagLabel: String(v.cur.flagLabel).replace(v.cur.country, node.name), fam: entry.fam, label: entry.label,
          isH2: entry.fam === 'h2', isAwg: entry.fam === 'awg', isVless: entry.fam === 'vless', isTt: entry.fam === 'tt',
          // the design says "direct" after the dot; a node reached through another says so in the subscription's words
          srvSub: viaOf(node) ? String(v.cur.srvSub).split(' · ')[0] + ' · ' + viaOf(node) : v.cur.srvSub,
        });
        if (!on || !this.traffic) v.msTxt.cur = v.cur.ms = '—';
        Object.assign(v, {
          profs: node.entries.map((e) => ({
            fam: e.fam, label: through(e.s) ? e.label.replace('relay', through(e.s)) : e.label, full: (through(e.s) ? e.full.replace('relay', through(e.s)) : e.full) + (e.s.insecure ? ' · ' + w.noCertFull : ''), isH2: e.fam === 'h2', isVless: e.fam === 'vless', isAwg: e.fam === 'awg', isTt: e.fam === 'tt',
            cls: picked && e.s.id === sel ? 'on' : '', on: picked && e.s.id === sel ? 'true' : 'false', pick: () => this.choose(e.s.id, true),
          })),
          profAuto: !picked, poAutoCls: picked ? '' : 'on',
          pickProfAuto: () => this.choose(sel === 'auto' ? 'auto' : node.entries[0].s.id),
        });
      }

      if (v.wl) this.wlVals(v, wls, wlSel, on);

      // ---- the add sheet: the design's "from a file" variant is the basic mode's confirm
      const p = this.pending;
      if (v.ad.isCheck) v.ad.host = /^https:\/\/[^\s]+$/.test(this.lastText) && URL.canParse(this.lastText) ? mask(new URL(this.lastText).host) : ''; // the host only: no user, password or query
      if (v.ad.isConfirm && p) {
        const link = p.sub.kind !== 'awg'; // the design's "file on this PC" wording is for a config file only
        Object.assign(v.ad, {
          name: mask(p.sub.name), host: link ? mask(p.sub.host) : v.ad.host, srcT: link ? w.link : v.ad.srcT, srcI: link ? 'link' : v.ad.srcI,
          f1: String(nodesOf(p.sub.servers).length), f2: String(new Set(p.sub.servers.map((n) => n.protocol)).size),
          goT: w.add(w.servers(nodesOf(p.sub.servers).length)),
          go: () => {
            this.setState({ add: 'check' });
            rpc<Sub>('subs.add', { text: p.text }).then(
              // the list may have arrived before this answer: re-derive the screen for the new choice
              (added) => {
                this.pending = null;
                this.adding = false;
                // with the list asked again: this answer can come before the list that has the new subscription
                this.setState({ add: 'none', liveSub: added.id, sel: 'auto' }, () => this.askSubs());
              },
              (err) => this.addFailed(err),
            );
          },
        });
        if (p.sub.expire_unix) Object.assign(v.ad, { f3: mask(w.date(p.sub.expire_unix)), f3s: w.validUntil });
      }
      if (v.ad.isErr) {
        if (this.refusal) v.ad.ep = this.refused ? mask(this.refusal) : this.refusal;
        const retry = this.st().add === 'offline';
        if (retry) v.ad.et = words().addTitle[this.noAnswer === 'timeout' ? 'service_down' : this.noAnswer] ?? v.ad.et; // the design's title blames the subscription's server; `timeout` is the service's own silence (bridge.rs)
        // "Paste another link" leads to the form, where a link can be typed, pasted or taken from a file
        v.ad.b1Go = () => (retry ? this.startAdd(this.lastText) : this.st().add === 'badlink' ? this.addMode(true) : this.setState({ add: 'none' }));
        v.ad.b2Go = () => this.setState({ add: 'none' });
      }
    }
  } as unknown as typeof DCLogic;
}
