// The tray: the icon (drawn from the design's glyphs for the current state) and the quick panel's window.
// As elsewhere, the design's logic stays as generated; the panel's subclass feeds it the service's state.
import { FLAG } from './flags';
import type { DCLogic } from './dc';
import GLYPHS from './design/tray-icons.json';
import { clockOff, clockSet, hearClock } from './live-clock';
import { hidden, invoke, listen, mask, onHide, putText, type UnlistenFn } from './live-hide';
import { words } from './live-i18n';
import { coverServer, goalOf, nodesOf, routeWords, sufOf, wlName, wlOf, type Server } from './live';
import { endPause, paused, pauseEnded, pauseLost, pauseOf, toMidnight, withPause, type Pause } from './live-pause';
import { netOpen, once, openNet, openPage, order, portalCard, secondsLeft, stripOf, ticker, type Portal } from './live-portal';
import { asks, disconnectVPN } from './asks';
import { answered, onService, serviceSaid } from './fix-service';
import { startHotkey } from './live-hotkey';
import { MAC_ICON, macIcon } from './mac-icon';
import { MAC } from './platform';
import { hotkeyAnswer, hotkeyOff, hotkeyOver, hotkeyPressed, hotkeySends } from './live-notify';
import { connectVPN, pref } from './live-settings';
import { askProtocol, noProtocol, watchProtocol } from './protocol';
import { unblock } from './unblock';
import { alive, moment, startBypass, state } from './start-bypass';
import { bypassFailed, bypassWhy, downOf, holdOf, whyOf } from './why';

type Status = { state: string; step: string; since_unix: number; server: string; server_id?: string; protocol: string; error: string; purpose?: string; route?: string; portal?: Portal; pause?: Pause; clock_off_s?: number };
type Traffic = { rx_bps: number; tx_bps: number; rtt_ms: number };
type Sub = { id: string; name: string; servers: Server[] };

const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });
// the service's state as the design names it
const view = (s: Status | null) =>
  !s ? 'off' : s.state === 'connected' ? 'on' : s.state === 'connecting' || s.state === 'reconnecting' ? 'ing'
    : s.state === 'blocked' ? 'ks' : s.state === 'error' ? (clockSet(s) && !bypassFailed(s) ? 'off' : 'error') : paused(s) ? 'pz' : 'off';
// what the panel and the hint show: the sign-in a network asks for goes before the state (signed in, it only connects).
// The icon stays the state's own; while the network is open that is "off"
const face = (s: Status | null, mine = false) => (netOpen(s) ? 'cpb' : ['cpa', 'cpd', 'cpe'].includes(portalCard(s, mine)) ? 'cpa' : pauseLost(s) || clockOff(s, mine) ? 'error' : view(s));
// the clock's words stand over a session that goes on trying: the button stops it, as without them
const runs = (s: Status | null, mine: boolean) => !!clockOff(s, mine) && s!.state === 'reconnecting' && !pauseLost(s);
// what a press does, of the panel's big button and of the hotkey
const pressOf = (s: Status | null, mine: boolean) => { const at = face(s, mine); return at === 'pz' ? 'resume' : at === 'on' || at === 'ing' || runs(s, mine) ? 'off' : 'on'; };
// no attempt of a connect pressed here runs any more, as on Home
const over = (s: Status) => !s.step && !(s.state === 'reconnecting' && !s.error);
const target = (subs: Sub[]) => ({ server: pref.get('server') || 'auto', sub: chosen(subs)?.id ?? '' });
const chosen = (subs: Sub[]) => subs.find((u) => u.id === pref.get('sub')) ?? subs[0] ?? null;
// the reason, worded as on Home
const reason = (s: Status | null, subs: Sub[], mine = false) => (noProtocol(s, chosen(subs)?.servers ?? []) ? 'proto' : clockOff(s, mine) ? 'clock' : s?.state === 'blocked' ? holdOf(s.error) : s?.state === 'error' ? (s.error === 'offline' ? 'offline' : whyOf(s.error)) : '');
const LABEL: Record<string, string> = { hysteria2: 'HY2', awg: 'AWG 3.1', vless: 'VLESS', trusttunnel: 'TT', mist: 'Mist' };

function flagOf(name: string) {
  const m = name.match(/[\u{1F1E6}-\u{1F1FF}]{2}/u);
  if (!m) return { flag: '', text: name };
  const cc = [...m[0]].map((c) => String.fromCharCode(c.codePointAt(0)! - 0x1f1e6 + 97)).join('');
  return { flag: FLAG[cc] ?? '', text: name.replace(m[0], '').trim() || name };
}

// ---- the icon: lives in the main window, which is always there (hidden when closed to the tray)
async function glyph(state: string, size: number) {
  // the glyphs take the text colour in the design; on the taskbar that is white, or dark on a light taskbar.
  // Connected is green, a failure red and the kill switch's hold amber (the owner's wish: the design's icon changes
  // its shape only, and at 16 px that is not seen at a glance); the darker ones are for a light taskbar. A pause has the
  // empty gate of "off", since nothing is protected, in the pause's own colour: it is not simply off.
  const light = matchMedia('(prefers-color-scheme: light)').matches;
  const ink = ({ on: ['#7dd3a0', '#178a4c'], error: ['#ff7a7a', '#c62f2f'], ks: ['#febc2e', '#a86a00'], pz: ['#b8acf2', '#6a57c2'] }[state] ?? ['#ffffff', '#1b1b22'])[light ? 1 : 0];
  const svg = MAC ? macIcon(state) : `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="${size}" height="${size}" fill="none" stroke="${ink}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><style>.f,.d{fill:${ink};stroke:none}.dash{stroke-dasharray:2.6 3.4}</style>${(GLYPHS as Record<string, string>)[state] ?? GLYPHS.off}</svg>`;
  const img = new Image();
  img.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
  await img.decode();
  const canvas = Object.assign(document.createElement('canvas'), { width: size, height: size });
  const ctx = canvas.getContext('2d')!;
  ctx.drawImage(img, 0, 0, size, size);
  return Array.from(ctx.getImageData(0, 0, size, size).data);
}

// The tooltip is the design's, in the window's language: asked from its Tray logic without mounting it.
function tooltip(Tray: typeof DCLogic, state: string, server: string, why: string, net: string, pz: object) {
  const logic: any = new (Tray as any)({ state, why: why === 'bypass' ? 'start' : why, net });
  logic.state = { pz };
  const v = logic.renderVals();
  if (why === 'bypass') return String(v.tipTxt).replace(v.H.t, () => words().bypassOff.t);
  const sample = v.rows?.[1]?.n; // the design's sample server in its texts
  return sample && server ? String(v.tipTxt).replace(sample, flagOf(server).text) : String(v.tipTxt);
}

const STARTS = 5000; // ms: Mistgate and its service may start together, and the first question comes before the shell has reached it

export function startTrayIcon(Tray: typeof DCLogic) {
  const [open, quit] = words().trayMenu;
  void invoke('tray_menu', { open, quit }).catch(() => {});
  let settled = asks(), pressing = false; // the last ask, by asks.ts, whose attempt is over; a press of the hotkey is not answered yet
  let last = '', seq = 0, night: ReturnType<typeof setTimeout> | undefined;
  let met = false, wait: ReturnType<typeof setTimeout> | undefined; // the service was there since the start, or did not come in time
  const meet = () => { met = true; clearTimeout(wait); wait = undefined; };
  const said = order(), lists = order();
  let subs: Sub[] = [], now: [Status | null, boolean] | null = null;
  const show = (s: Status | null, down = false) => {
    if (down && !met) { wait ??= setTimeout(() => { meet(); show(null, true); }, STARTS); return; } // nothing is known yet: the icon stays the shell's
    if (!down) meet();
    now = [s, down];
    clearTimeout(night);
    if (s) { hearClock(s); if (over(s)) settled = asks(); }
    if (paused(s)) night = setTimeout(() => show(s), toMidnight()); // "until tomorrow" is said until midnight
    const state = down || pauseLost(s) || clockOff(s) ? 'error' : view(s), pz = pauseOf(s);
    // until the design has the mode's own state, the mode's word stands where the server's name does
    const server = !MAC && s?.route === 'bypass' ? words().bypass : s?.server && hidden() ? coverServer(s.server, s.server_id) : s?.server ?? '';
    const why = down ? 'svc' : bypassFailed(s) ? 'bypass' : portalCard(s) || reason(s, subs), net = stripOf(s), key = [state, server, why, net, pz.u, pz.d, pz.end, pz.open].join('|');
    if (key === last) return;
    last = key;
    const n = ++seq; // a slower drawing of an older state must not land on top of a newer one
    void glyph(state, MAC ? MAC_ICON : 32).then((rgba) => n === seq && invoke('tray_state', { rgba, size: MAC ? MAC_ICON : 32, tooltip: tooltip(Tray, face(s), state === 'on' ? server : '', why, net, pz) }));
  };
  void listen<Status>('mg://status', (e) => { said.heard(); show(e.payload); serviceSaid('', hear); });
  let more: ReturnType<typeof setTimeout> | undefined;
  const lost = (code: string) => {
    clearTimeout(more);
    if (code === 'timeout') { meet(); more = setTimeout(ask, STARTS); } // it is there and silent: nothing tells when it answers again
    show(null, true);
  };
  const hear = (code: string) => { if (!code) return ask(); said.heard(); lost(code); }; // what Home's question found
  const ask = () => { const newest = said.ask(), since = answered(); void rpc<Status>('status').then((s) => { if (newest()) { show(s); serviceSaid('', hear); } }, (e) => {
    if (!newest()) return;
    if (!downOf(e)) { show(null); serviceSaid('', hear); } else if (serviceSaid(e.code, hear, since)) lost(e.code); else ask();
  }); };
  onService(hear);
  void listen<{ up: boolean }>('mg://service', (e) => { meet(); if (e.payload.up) { ask(); list(); askProtocol(); } else { said.heard(); show(null, true); serviceSaid('service_down', hear); } }); // a screen opened from now on knows it
  window.addEventListener('mg-portal', ask); // put aside on Home
  // what a reason may hang on besides the status: the servers of the subscription, the protocol, and which subscription is chosen
  const again = () => { if (now) show(...now); }, took = (list?: Sub[]) => { subs = list ?? []; again(); };
  const list = () => { const newest = lists.ask(); rpc<{ subs: Sub[] }>('subs.list').then((r) => { if (newest()) took(r.subs); }, () => {}); };
  void listen<{ subs: Sub[] }>('mg://subs', (e) => { lists.heard(); took(e.payload.subs); });
  watchProtocol(again);
  onHide(again); // its hint names the server
  list();
  ask();
  // The hotkey is the panel's big button, pressed without the panel. The next press counts once the service has answered this one.
  // An attempt that Home or the panel began is stopped by it as its own is.
  startHotkey(async () => {
    if (pressing) return;
    pressing = true;
    hotkeyPressed();
    const seen = now?.[0];
    try {
      const s = await state<Status>();
      if (bypassFailed(seen) && alive(s)) return hotkeyOver(); // what has come on since is not to be switched off by it
      const does = pressOf(s, asks() > settled);
      if (does === 'off') { if (hotkeySends('off')) hotkeyOff(await disconnectVPN<Status>()); return; }
      if (does === 'resume' && !bypassFailed(seen)) { if (hotkeySends('on')) hotkeyAnswer(await endPause<Status>()); return; }
      if (bypassFailed(seen) || bypassFailed(s)) {
        const press = hotkeySends('on', true) && startBypass(s);
        try { const is = press && await press.done; if (is) hotkeyAnswer(is); else hotkeyOver(); } catch {
          settled = asks();
          if (!now?.[0] || moment(now[0]) === moment(s)) hotkeyAnswer(null); else hotkeyOver(); // not over a newer state
        }
        return;
      }
      const { subs } = await rpc<{ subs: Sub[] }>('subs.list');
      if (hotkeySends('on')) hotkeyAnswer(await connectVPN(target(subs), (n) => hotkeySends('on', false, n)) as Status | null);
    } catch { settled = asks(); hotkeyAnswer(null); } finally { pressing = false; }
  });
}

// ---- the quick panel
export function liveTray(Base: typeof DCLogic): typeof DCLogic {
  return class LiveTray extends (withPause(Base) as any) {
    off: Promise<UnlistenFn>[] = [];
    live: Status | null = null;
    down = false; // the service is not there: the big button opens Home, where "Fix it" is
    traffic: Traffic | null = null;
    subs: Sub[] = [];
    lists = order();
    clock = 0;
    count = ticker(() => this.setState({ cpLeft: secondsLeft(this.live) })); // while the network is open for a sign-in, and in a pause
    mine = false; // a connect pressed here runs: shown before the sign-in the network asks for
    height = 0;
    route: { mode: string; effective: string } | null = null;
    pings: Record<string, number> = {}; // measured by the main window, kept where both windows read

    componentDidMount() {
      super.componentDidMount?.();
      this.off = [
        listen<Status>('mg://status', (e) => this.apply(e.payload)),
        listen<Traffic>('mg://traffic', (e) => { this.traffic = e.payload; this.paintSpeed(); }),
        listen<{ subs: Sub[] }>('mg://subs', (e) => { this.lists.heard(); this.subs = e.payload.subs; this.forceUpdate(); }),
        listen<{ up: boolean }>('mg://service', () => this.sync()),
        Promise.resolve(watchProtocol(() => this.forceUpdate())),
        listen<{ mode: string; effective: string }>('mg://routes', (e) => { this.route = e.payload; this.paintRoute(); }),
      ];
      // the panel's two plain buttons have no handler in the design
      document.addEventListener('click', this.onClick);
      // the panel is shown again and again without being loaded again: catch up each time
      window.addEventListener('focus', this.shown);
      this.clock = window.setInterval(() => this.live?.state === 'connected' && !document.hidden && this.forceUpdate(), 1000);
      this.sync();
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      this.off.forEach((p) => void p.then((un) => un()));
      document.removeEventListener('click', this.onClick);
      window.removeEventListener('focus', this.shown);
      clearInterval(this.clock);
      this.count(false);
    }
    componentDidUpdate() { this.paintSpeed(); this.paintRoute(); this.paintWl(); this.fit(); }
    // the channel's row names the design's sample country as plain text
    wlNow = '';
    paintWl() {
      const n = document.querySelector('.fy-r.wl .n');
      if (n && this.wlNow) putText(n, this.wlNow);
    }

    onClick = (e: MouseEvent) => {
      const t = e.target as Element;
      if (t.closest('.fy-f button')) this.open();
      else if (t.closest('.fy-ib')) void invoke('show_main', { screen: 'Settings' });
      else if (t.closest('.acts.err-go, .fy-strip .acts:not(.hide) .pri') && !bypassFailed(this.live) && (this.live?.state === 'error' || pauseLost(this.live) || clockOff(this.live, this.mine)) && !portalCard(this.live, this.mine)) void invoke('show_main', { screen: 'Diag' });
    };
    // as it was left; without the service on Home, whatever screen it was left on
    open() { void invoke('show_main', this.down ? { screen: 'Main' } : {}); }
    shown = () => { if (this.pzUi() !== 'busy') this.setState({ pzUi: 'none' }); this.sync(); }; // not with the list of last time
    sync = () => {
      const newest = this.seq.ask();
      rpc<Status>('status').then((s) => { if (newest()) this.apply(s); }, (e) => { if (newest()) this.apply({ state: 'off', step: '', since_unix: 0, server: '', protocol: '', error: '' }, downOf(e)); });
      const last = this.lists.ask();
      rpc<{ subs: Sub[] }>('subs.list').then((r) => { if (last()) { this.subs = r.subs; this.forceUpdate(); } }, () => {});
      askProtocol();
      rpc<{ mode: string; effective: string }>('routes.get').then((r) => { this.route = r; this.paintRoute(); }, () => {});
      try { this.pings = JSON.parse(pref.get('pings') || '{}'); } catch { this.pings = {}; }
      // the choice is kept beside the design's own "sel": its logic only knows its sample servers
      this.setState({ liveSel: pref.get('server') || 'auto', theme: pref.get('theme') || undefined });
    };
    apply(s: Status, down = false) {
      this.seq.heard();
      hearClock(s);
      this.live = s;
      this.down = down;
      if (s.state !== 'connected') this.traffic = null;
      if (over(s)) this.mine = false;
      this.count(netOpen(s) || paused(s));
      this.setState({ ts: face(s, this.mine), cpLeft: secondsLeft(s), sw: false, step: s.step === 'resolve' ? 0 : 3, ...this.pzNext(s) });
    }
    sub() { return chosen(this.subs); }
    pressed = 0;
    connect() {
      const n = ++this.pressed;
      this.mine = true;
      // refused, or something else was asked for since (null): show what is true
      void connectVPN(target(this.subs)).then((s) => { if (!s && n === this.pressed) { this.mine = false; this.sync(); } }, () => this.sync());
    }
    again() {
      const press = startBypass(this.live);
      if (press) this.take(press.done.then((s) => s ?? rpc<Status>('status')));
    }
    turnOn() { this.mine = true; this.take(endPause<Status>()); }
    take(answer: Promise<Status>) { const newest = this.seq.ask(); void answer.then((x) => { if (newest()) this.apply(x); }, () => this.sync()); } // refused: show what is true
    switchTo(id: string) { this.pick(id); }
    pick(id: string) {
      pref.set('server', id);
      this.setState({ liveSel: id });
      if (this.live && ['connected', 'connecting', 'reconnecting', 'paused'].includes(this.live.state)) this.connect(); // a pause ends with it
    }
    // the strip's numbers are plain text in the design: write the real ones into it
    paintSpeed() {
      const cells = document.querySelectorAll('.fy-strip .spd3 > span');
      const t = this.traffic;
      const put = (cell: Element | undefined, value: string) => {
        const text = cell && [...cell.childNodes].find((n) => n.nodeType === 3 && n.textContent!.trim());
        if (text) text.textContent = value + ' ';
      };
      put(cells[0], t ? (t.rx_bps / 1e6).toFixed(1) : '0.0');
      put(cells[1], t ? (t.tx_bps / 1e6).toFixed(1) : '0.0');
      put(cells[2], t ? String(t.rtt_ms) : '—');
    }
    // the route line is plain text in the design (always "all except RU sites"): the real mode is written into it
    paintRoute() {
      const line = document.querySelector<HTMLElement>('.fy-hint'), r = this.route;
      const text = line && [...line.childNodes].find((n) => n.nodeType === 3 && n.textContent!.trim());
      if (!line || !text) return;
      line.style.visibility = r ? '' : 'hidden'; // its place is kept, the design's sample mode is not shown
      if (!r) return;
      line.dataset.smart ??= text.textContent ?? '';
      const head = line.dataset.smart.split(':')[0]; // "Routes"
      const mode = routeWords(r, line.dataset.smart), say = mode.startsWith(head) ? mode : head + ': ' + mode.toLowerCase();
      if (text.textContent !== say) text.textContent = say;
    }
    fit() {
      const h = (document.querySelector('.ty-fly') as HTMLElement | null)?.offsetHeight ?? 0;
      if (h && h !== this.height) { this.height = h; void invoke('tray_fit', { height: h + 16 }); }
    }

    renderVals() {
      const s = this.live, card = portalCard(s, this.mine);
      const state = face(s, this.mine);
      const sub = this.sub();
      const servers = sub?.servers ?? [];
      // the channel for allowlists: the design words its row and the strip when shown its own switches (as on Home)
      const wls = wlOf(servers), picked: string = this.state?.liveSel || 'auto';
      const wlUsed = !!s && s.purpose === 'whitelist' && !['off', 'error'].includes(view(s));
      const wlSel = wls.length > 0 && (wlUsed || wls.some((x) => x.id === picked));
      const wlC = (wlUsed && wls.find((x) => x.id === s!.server_id)) || wls.find((x) => x.id === picked) || wls.find((x) => x.id === pref.get('wl')) || wls[0];
      const real = this.state;
      let v: any;
      // before the first status the design's own default is "connected"
      this.state = { ...real, pz: this.pz(), ts: real?.ts ?? 'off', why: this.down ? 'svc' : card || reason(s, this.subs, this.mine), ckRun: runs(s, this.mine), net: stripOf(s), wl: wls.length ? 'yes' : 'none', ...(wlSel && state !== 'ing' ? { sel: 'wl' } : {}) }; // connecting, its line is the servers' one
      try { v = super.renderVals(); } finally { this.state = real; }
      const nodes = nodesOf(servers); // one row per node, as in the main window's list
      const sel: string = this.state?.liveSel || 'auto';
      const sample: string = v.rows?.[1]?.n ?? ''; // the design's sample server inside its own texts
      const goal = goalOf(s, servers, sel);
      const name = hidden() ? (s?.state === 'connected' ? coverServer(s.server, s.server_id) : goal ? coverServer(goal.name, goal.id) : '')
        : s?.state === 'connected' ? flagOf(s.server).text : goal?.purpose === 'whitelist' ? wlName(goal) : flagOf(goal?.name ?? '').text;

      v.isFly = true; v.isMenu = v.isTip = v.isToast = false;
      v.subName = mask(sub?.name);
      v.subMeta = sub ? words().servers(servers.length) : '';
      v.H = { ...v.H };
      const said: string = v.H.s;
      const busy = this.pzUi() === 'busy', ended = pauseEnded(s);
      if (state === 'on' && s) {
        const secs = Math.max(0, Math.floor(Date.now() / 1000) - s.since_unix);
        if (!busy) v.H.t = Math.floor(secs / 3600) + ':' + String(Math.floor(secs / 60) % 60).padStart(2, '0') + ':' + String(secs % 60).padStart(2, '0');
        if (!MAC && s.route === 'bypass') v.H.s = words().bypass; // no server: the mode's word
        else if (!(wlSel && v.wl)) v.H.s = name + ' · ' + (LABEL[s.protocol] ?? s.protocol); // the channel keeps the design's line
      } else if (ended) { /* the design's line: whether the internet is open now */ } else if (state === 'ing') v.H.s = sample && name ? String(v.H.s).replace(sample, name) : '';
      else if (state === 'error') v.H.s = reason(s, this.subs, this.mine) === 'error' && s?.error !== 'no_subscription' && !wlSel ? v.H.menuS : ''; // the design counts tried servers, which the service does not report: its menu's line instead
      if (['stuck', 'maybe'].includes(stripOf(s))) v.H.s = said; // the network does not close: the design's line says that, whatever the state
      this.pzVals(v);
      // the bypass has no servers and no owner of a subscription: words and buttons of its own (BYPASS in screens/index.ts)
      const off = bypassFailed(s), why = bypassWhy(s?.error);
      if (off) { const w = words().bypassOff; Object.assign(v.H, { k: '', kC: 'hide', t: w.t, tC: '', s: why ? w[why] : '', again: w.again }); }
      v.S = { ...v.S, bp: off ? '' : 'hide', ...(off ? { err: 'hide' } : {}) };
      v.diag = once(() => void invoke('show_main', { screen: 'Diag' }));
      v.pz.now = once(() => this.turnOn());
      const does = pressOf(s, this.mine);
      v.toggle = once(() => {
        if (this.down) this.open(); else if (does === 'resume') this.turnOn(); else if (does === 'off') void disconnectVPN().catch(() => {}); else if (bypassFailed(s)) this.again(); else this.connect();
      });
      v.unblock = once(() => void unblock(s).then(this.sync, this.sync)); // refused or not: show what is true
      const then = (answer: Promise<Status>) => this.take(answer);
      v.cpOpen = once(() => (card === 'cpe' ? openPage() : then(openNet())));
      v.cpDone = once(() => this.connect());
      const auto = v.rows?.[0];
      v.rows = [
        ...(auto ? [{ ...auto, ms: '—', c: sel === 'auto' && !wlSel ? 'on' : '', on: sel === 'auto' && !wlSel ? 'true' : 'false', nowC: 'hide', go: () => this.pick('auto') }] : []),
        // ponytail: the first five nodes, as the design's panel has room for; the full list is one press away
        ...nodes.slice(0, (v.wl && wls.length ? 4 : 5) - (v.pz.ask ? 1 : 0)).map((n) => { // the channel's row takes one place, as in the design; so does the question about a pause
          const mine = n.entries.some((e) => e.s.id === sel);
          const best = Math.min(...n.entries.map((e) => this.pings[e.s.id] || Infinity));
          return {
            n: n.name, suf: sufOf(n), ms: best === Infinity ? '—' : String(best), flag: n.flag, c: mine ? 'on' : '', on: mine ? 'true' : 'false', fgC: '', imC: n.flag ? '' : 'hide', auC: 'hide', v: '', vC: 'hide',
            nowC: state === 'on' && n.entries.some((e) => (s!.server_id ? e.s.id === s!.server_id : e.s.name === s!.server)) ? '' : 'hide', go: () => this.pick(n.entries[0].s.id),
          };
        }),
      ];
      this.wlNow = wlC ? wlName(wlC) : '';
      if (v.wl) Object.assign(v.wl, { has: wls.length > 0, c: wlSel ? 'on' : '', on: wlSel ? 'true' : 'false', root: wlSel ? 'wl-on' : '',
        go: () => { if (wlC && !wlSel) { pref.set('wl', wlC.id); this.pick(wlC.id); } } });
      return v;
    }
  } as unknown as typeof DCLogic;
}
