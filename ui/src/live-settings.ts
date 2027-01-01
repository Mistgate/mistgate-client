// The other screens on the real service: the VPN chip in their title bar, and Settings itself.
// As on Home, the design's logic stays as generated; these subclasses feed it the service's state and send its
// choices to the service. What the service has no setting for yet stays the design's local switch.
import { clock as hhmm, named as withName, reportOff, reportState, type ReportSub } from './report';
import { updates } from './updates';
import type { DCLogic } from './dc';
import { version } from '../package.json';
import { coverServer, diagDot, type Sub } from './live';
import { onAway } from './live-away';
import { DOT, DOTS, hidden, invoke, listen, mask, onHide, Opened, openSubPage, type UnlistenFn } from './live-hide';
import { words } from './live-i18n';
import { answered, onService, serviceDown, serviceSaid } from './fix-service';
import { knownOpen, order, withStrip, type Portal } from './live-portal';
import { ABOUT, DOWNLOAD, PAGE } from './links';
import { MAC } from './platform';
import { notifyOn, setNotify, startNotify, type NotifyKey } from './live-notify';
import { asks, disconnectVPN, noteAsk } from './asks';
import { protocolsOf } from './protocol';
import { withHotkey } from './live-hotkey';
import { withQr } from './live-qr';
import { announced, stopped, whyStopped } from './what';
import { withTransfer } from './live-transfer';
import { downOf } from './why';

type Status = { state: string; error?: string; server: string; server_id?: string; protocol?: string; route?: string; purpose?: string; portal?: Portal; gone?: boolean };
// the local proxy as `proxy.get` reports it; the password goes to this window only and is never kept or logged here
type Proxy = { on: boolean; lan: boolean; local_login?: boolean; host: string; socks_port: number; http_port: number; user: string; password: string; socks_error: PortError; http_error: PortError; guess?: true }; // local_login: an older service has none; guess: not the service's answer, what is expected of it
type PortError = '' | 'port_busy' | 'port_reserved'; // each of the two proxies starts and fails on its own
// the two ports in the design's order: as proxy.free_port names it, its field in proxy.get, why it does not work, its setting, its input
const PORTS = [['socks', 'socks_port', 'socks_error', 'proxy_socks_port', 'px-s'], ['http', 'http_port', 'http_error', 'proxy_http_port', 'px-h']] as const;
type Settings = { kill_switch: 'off' | 'while' | 'always'; lan: boolean; protocol: 'auto' | 'hysteria2' | 'awg' | 'vless' | 'trusttunnel' | 'mist'; game: boolean; autoconnect: boolean; whitelist_auto?: boolean };

// The last press of "Save" or "Find a free one" for a port. port: the one to save, or the one that did not work, and why.
// lost: it was refused, or no answer came, or no port was found
type Asked = { find: boolean; port: number; error: PortError; lost: boolean };

const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });

// What this window remembers between screens and starts: the chosen subscription and server, the theme, the language.
export const pref = {
  get: (key: string) => { try { return localStorage.getItem(key) ?? ''; } catch { return ''; } },
  set: (key: string, value: string) => { try { localStorage.setItem(key, value); } catch { /* lasts this start */ } },
};
export function setTheme(theme: string) {
  pref.set('theme', theme);
  window.dispatchEvent(new CustomEvent('mg-theme', { detail: theme }));
}
// the screens of a language are loaded at start: changing it starts the window's page again
function setLang(lang: string) {
  pref.set('lang', lang);
  location.reload();
}

// What the shell (the Rust side) keeps for the window: whether the × hides to the tray. The window's start with Windows is
// not kept here: the Run key itself says it, as the installer or the switch left it.
const flag = (key: string, fallback: boolean) => (pref.get(key) ? pref.get(key) === '1' : fallback);
export const shellPrefs = () => ({ min: flag('min', true), tray: flag('tray', true) });
const applyShell = () => void invoke('shell_prefs', { closeToTray: shellPrefs().tray });
let written: Promise<unknown> = Promise.resolve(); // one write at a time: the last press is the last one written
const startWithWindows = (enabled: boolean) => (written = written.then(() => invoke('autostart', { enabled, minimized: shellPrefs().min })).catch(() => {}));
// "Start minimized" is a part of the Run value. Windows is asked for it first: something else may have removed it since the
// switch was drawn, and it must not come back by this
const rewriteStart = () => (written = written.then(() => invoke<boolean>('autostart_on')).then((on) => on === true && invoke('autostart', { enabled: true, minimized: shellPrefs().min })).catch(() => {}));
export function startShell() {
  applyShell();
  startNotify();
  void listen<string>('mg://nav', (e) => window.dispatchEvent(new CustomEvent('mg-nav', { detail: e.payload })));
  // "Subscription page" in the side bar, "Renew subscription", the plan's cards on Home, Settings > Subscription: the
  // design links its sample address. The page of the subscription shown is opened in the browser; a subscription
  // without a page (pasted servers, a config) has none. "Where do I get a link?" has its own answer (live.ts).
  const page = (e: MouseEvent) => {
    const a = (e.target as Element | null)?.closest?.(`a[href="${PAGE}"]:not(.onb-alt a)`);
    if (e.button > 1 || !a) return;
    e.preventDefault();
    openSubPage(pref.get('sub')).catch(() => {}); // not while personal things are hidden: the link says so, and where to show them
  };
  document.addEventListener('click', page, true);
  document.addEventListener('auxclick', page, true); // the middle button opens a link too
  const download = (e: MouseEvent) => {
    if (e.button > 1 || !(e.target as Element | null)?.closest?.(`a[href="${DOWNLOAD}"]`)) return;
    e.preventDefault();
    void invoke('open_url', { url: DOWNLOAD }).catch(() => {});
  };
  document.addEventListener('click', download, true);
  document.addEventListener('auxclick', download, true);
  // The window is shown or focused again: the subscription on screen is asked for now, not at its next sync. A panel's, so
  // that what support asks (diagnostics) is seen soon: at most once in 10 minutes, the panel limits the syncs of a device.
  // And any that gives no VPN, since it may have been renewed just now: at most once in 5; the service connects by itself.
  let asked = 0, failed = 0, looking = false;
  const fresh = async () => {
    const since = Date.now() - asked;
    if (document.hidden || looking || since < 5 * 60_000 || Date.now() - failed < 60_000) return;
    looking = true;
    try {
      const [{ subs }, s] = await Promise.all([rpc<{ subs: Sub[] }>('subs.list'), rpc<{ state: string; error: string; route?: string }>('status')]);
      const u = subs.find((x) => x.id === pref.get('sub')) ?? subs[0];
      if (s.state === 'sign_in') return; // the network is open for its page: nothing goes out beside the VPN on its own
      // this device's own trouble with the panel: a refresh by hand
      if (!u || u.kind !== 'url' || u.removed || ['device_removed', 'device_blocked', 'link_changed'].includes(u.error)) return;
      const ended = (s.route === 'bypass' || ['off', 'error', 'blocked', 'paused'].includes(s.state)) // the bypass is no VPN
        && (u.expire_unix > 0 && u.expire_unix * 1000 < Date.now() || !u.servers.length || s.error === 'auth_rejected');
      if (!ended && (!u.managed || since < 10 * 60_000)) return;
      await rpc('subs.refresh', { id: u.id, auto: true });
      asked = Date.now();
    } catch { failed = Date.now(); /* a look a minute later asks again */ } finally { looking = false; }
  };
  window.addEventListener('focus', fresh);
  document.addEventListener('visibilitychange', fresh);
  // Quit: "exit" is 'keep' (the VPN stays on, the default) or 'disconnect'.
  // ponytail: no control for it in the design yet, and no "ask" (that needs a designed dialog).
  void listen('mg://quit', async () => {
    if (pref.get('exit') === 'disconnect') await Promise.race([rpc('disconnect').catch(() => {}), new Promise((r) => setTimeout(r, 2000))]);
    void invoke('quit_now');
  });
}

// What a press on "connect" does on the VPN's screens. The service takes its mode from the setting, and the setting stays
// `bypass` after the bypass was switched off, so the VPN's own button puts it back first. A chosen server that the
// subscription has no more is Auto here too: only Home corrects the kept choice, and it may not be open.
// The last press holds: it is counted at once, so that a start of the bypass that waits sends nothing more, and the mode is read after that.
// n: the number of this press. may: asked at the last moment, for the person may have cancelled since, or asked for something else; false sends nothing.
export async function connectVPN(params: { server: string; sub: string }, may = (n: number) => asks() === n) {
  noteAsk();
  const n = asks();
  if (params.server !== 'auto') {
    const list = await rpc<{ subs: Sub[] }>('subs.list').then((r) => r.subs, () => [] as Sub[]);
    const servers = list.find((u) => u.id === params.sub)?.servers ?? [];
    if (servers.length && !servers.some((x) => x.id === params.server)) params = { ...params, server: 'auto' };
  }
  const s = await rpc<{ mode?: string }>('settings.get').catch(() => null);
  if (!may(n)) return null;
  if (s?.mode === 'bypass') await rpc('settings.set', { mode: 'vpn' });
  if (!may(n)) return null;
  noteAsk();
  return rpc('connect', params);
}

// All that the pill in the title bar says, and what a press of it does. Beside the bar "Personal info hidden" there may be no room for all of it
export const pillHint = (tbs: { t: string; m: string; n: string; w: string }) => `${tbs.t} · ${tbs.m}${tbs.n}`.replace(/\d+/g, (x) => (+x).toLocaleString(document.documentElement.lang)) + '\n' + tbs.w;

// The chip in the title bar of every screen but Home: connected or not, where to, and a button for it.
export function liveChip(Base: typeof DCLogic): typeof DCLogic {
  return class LiveChip extends (withStrip(Base) as any) {
    off: Promise<UnlistenFn>[] = [];
    server = '';
    proto = '';
    serverId = ''; // the server in use: names repeat, ids do not
    last: Status | null = null;
    open = false; // traffic goes out beside the VPN, and the service says so
    chipOff = serviceDown(); // the service does not answer: whether VPN is on is not known, and the chip is not seen
    unasked = serviceDown(); // it was so since this screen has asked for what it shows
    chipWas: object = {};
    nbWas: any = null; // the strip in the title bar, as last told
    subs: Sub[] = [];
    sub(): Sub | null { return this.subs.find((u) => u.id === pref.get('sub')) ?? this.subs[0] ?? null; }
    componentDidMount() {
      super.componentDidMount?.();
      const lost = (quiet = true) => { this.chipOff = this.unasked = quiet; this.status({ state: 'off', server: '', gone: true }); };
      const hear = (code: string) => { if (!code) return ask(); this.chipOff = this.unasked = true; this.forceUpdate(); }; // what the icon's question found: the chip's alone
      const ask = () => {
        const newest = this.seq.ask(), since = answered();
        rpc<Status>('status').then((s) => { if (newest()) { this.status(s); serviceSaid('', hear); } }, (e) => {
          if (!newest()) return;
          if (!downOf(e)) { lost(false); serviceSaid('', hear); } else if (serviceSaid(e.code, hear, since)) lost(); else ask();
        });
      };
      const unhear = onService(hear);
      this.off = [
        listen<Status>('mg://status', (e) => this.status(e.payload)),
        // the service went away or came back: no status event tells of it
        listen<{ up: boolean }>('mg://service', (e) => { if (!e.payload.up) return lost(); this.unasked = false; ask(); this.comeback(); }),
        Promise.resolve(unhear),
      ];
      ask();
      this.mounted();
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      this.off.forEach((p) => void p.then((un) => un()));
    }
    mounted() {}
    // The service answers again after it did not: what this screen has asked in vain is asked anew. After a hang no event tells of it
    comeback() {}
    status(s: Status) {
      const back = this.unasked && !s.gone;
      if (!s.gone) this.chipOff = this.unasked = false;
      this.open = knownOpen(s);
      if (s.route === 'bypass') s = { state: 'off', server: '' }; // the bypass has its own screens: this chip is the VPN's
      this.last = s;
      this.server = s.state === 'connected' ? s.server : '';
      this.proto = s.state === 'connected' ? s.protocol ?? '' : '';
      this.serverId = s.state === 'connected' ? s.server_id ?? '' : '';
      this.setState({ vp: s.state === 'connected' ? 'on' : s.state === 'connecting' || s.state === 'reconnecting' ? 'ing' : 'off' });
      super.status(s);
      if (back) this.comeback();
    }
    renderVals() {
      const v = super.renderVals();
      if (v.rdDiag === '') v.rdDiag = diagDot(this.sub(), this.last); // Diagnostics itself has none
      // "VPN is paused", "The internet is open": nor is that known then. Not seen, the strip keeps its place
      if (!this.chipOff) this.nbWas = v.nb; else if (this.nbWas?.on || this.nbWas?.pz) v.nb = { ...this.nbWas, c: 'quiet' };
      if (v.tbs) {
        const off = (this.state?.vp ?? 'on') === 'off';
        const name = this.server && hidden() ? coverServer(this.server, this.serverId) : this.server, n = (hidden() && / \p{Nd}+$/u.exec(name)?.[0]) || '';
        Object.assign(v.tbs, {
          m: name.slice(0, name.length - n.length), n, mc: this.server ? '' : 'hide', // the number is by itself: it is there even where the country is cut (app.css)
          go: () => void (off ? connectVPN({ server: pref.get('server') || 'auto', sub: pref.get('sub') }) : disconnectVPN()).catch(() => {}),
        });
        if (hidden() && this.server && !this.chipOff) v.tbs.w = pillHint(v.tbs);
        // not seen, also before the first answer, it keeps its width: what stands beside it does not move
        if (this.chipOff || !this.last) Object.assign(v.tbs, this.chipWas, { c: 'quiet' }); else { const { t, m, n, mc } = v.tbs; this.chipWas = { t, m, n, mc }; }
      }
      return v;
    }
  } as unknown as typeof DCLogic;
}

const PR: Record<string, Settings['protocol']> = { auto: 'auto', h2: 'hysteria2', awg: 'awg', vless: 'vless', tt: 'trusttunnel', mist: 'mist' };
const PR_BACK: Record<string, string> = { auto: 'auto', hysteria2: 'h2', awg: 'awg', vless: 'vless', trusttunnel: 'tt', mist: 'mist' };

// the design's own words for a switch it shows switched off, in the window's language
const repTexts = new Map<string, string>();
function repText(Base: typeof DCLogic, sub: 'old' | 'basic' | 'ok', what: 'repSub' | 'repLast' = 'repSub', on = false) {
  const key = document.documentElement.lang + '|' + sub + '|' + what + '|' + on;
  if (!repTexts.has(key)) { const l: any = new (Base as any)({ sub }); l.state = { on: { rep: on } }; repTexts.set(key, l.renderVals()[what]); }
  return repTexts.get(key)!;
}

// The design's words for each state of the update card, in the window's language. Its sample numbers are replaced
// by the real ones where the card is drawn.
const upTexts = new Map<string, any>();
function upText(Base: typeof DCLogic, up: string) {
  const key = document.documentElement.lang + '|' + up;
  if (!upTexts.has(key)) { const l: any = new (Base as any)({}); l.state = { up, upP: 0 }; upTexts.set(key, { ...l.renderVals().U }); }
  return upTexts.get(key);
}
const mb = (bytes: number) => (bytes / 2 ** 20).toFixed(1);

export function liveSettings(Base: typeof DCLogic): typeof DCLogic {
  return class LiveSettings extends (liveChip(withHotkey(withTransfer(withQr(Base)))) as any) {
    subs: Sub[] = [];
    proxy: Proxy | null = null;
    pwSeen = ''; // where its eye was pressed while personal info is hidden. Apart from the eye's own state, for neither opens the other's
    pwHere() { return `${this.state?.sec} ${this.sub()?.id} ${this.proxy?.on}`; } // off, its rows are only out of sight
    pwOpen() { return this.pwSeen === this.pwHere(); }
    pxAsk = 0; // an answer to proxy.get that was asked for before a newer one, or before a change, is old
    loadProxy = async () => {
      if (this.left) return; // a moment later another screen may be open
      const mine = ++this.pxAsk;
      await rpc<Proxy>('proxy.get').then((p) => { if (mine === this.pxAsk && !this.left) this.showProxy(p); }, () => {});
    };
    // The service may finish after its answer, and after we have stopped waiting for one: asked again a moment later
    readProxy = () => this.loadProxy().then(() => { setTimeout(this.loadProxy, 700); });
    // into the design's own state: the saved ports. What is typed and not saved yet (pVal) stays, unless it is what is saved now
    showProxy(p: Proxy, more: object = {}) {
      this.proxy = p;
      this.pxAsk++;
      const saved = PORTS.map(([, port]) => String(p[port]));
      this.setState((old: any) => ({
        px: !p.on ? 'off' : p.lan ? 'lan' : 'on', pHost: p.on && p.lan && p.host ? p.host : '127.0.0.1', pSaved: saved, pErr: PORTS.map(([, , error]) => p[error] ?? ''),
        pVal: saved.map((port, i) => (old?.pVal?.[i] === port ? null : old?.pVal?.[i] ?? null)), ...(p.guess ? {} : { pFail: this.failed(p) }), ...(this.pwAsked ? {} : { pw: !!p.local_login }), ...more,
      }));
    }
    asked: (Asked | null)[] = [null, null];
    // a new press: what is said of the one before it goes at once
    ask(i: number, asked: Asked) {
      this.asked[i] = asked;
      this.setState((old: any) => ({ pFail: PORTS.map((_, j) => (j === i ? '' : old?.pFail?.[j] ?? '')) }));
      return asked;
    }
    // "Couldn't save", "Couldn't find a free port": said only when the service has told what it has now, and that is not what was asked for. It
    // may do it later still: then the words go away by themselves.
    failed(p: Proxy) {
      return PORTS.map(([, port, error], i) => {
        const a = this.asked[i];
        if (!a?.lost) return '';
        if (a.find ? p[port] === a.port && p[error] === a.error : p[port] !== a.port) return a.find ? 'find' : 'save';
        this.asked[i] = null;
        return '';
      });
    }
    setProxy(patch: object, lost?: () => void) { this.changeProxy(async () => { await rpc('settings.set', patch); return rpc<Proxy>('proxy.get'); }, lost); }
    // The password on this PC too: the switch moves at the press, so a quick second press asks for the opposite. Until the last press is
    // answered the switch shows that press; after a refusal, what the service has.
    pwAsked: { on: boolean } | null = null;
    askLogin() {
      const asked = this.pwAsked = { on: !(this.pwAsked?.on ?? this.proxy!.local_login) };
      const over = () => { if (this.pwAsked === asked) { this.pwAsked = null; this.setState({ pw: !!this.proxy!.local_login }); } };
      this.setState({ pw: asked.on, ...(asked.on ? { pwNew: true } : {}) });
      this.setProxy({ proxy_local_login: asked.on }, over);
      void this.pxTurn.then(over);
    }
    // The switches, the ports and the password are changed one request after another: each starts from what the one before it left. A refusal changes nothing
    // on the screen: what was typed stays, and nothing says that it is saved.
    pxTurn: Promise<unknown> = Promise.resolve();
    changeProxy(change: () => Promise<Proxy | null>, lost?: () => void) {
      this.pxTurn = this.pxTurn.then(async () => {
        const was = this.proxy!, p = await change();
        if (!p) return;
        const noted: boolean[] = this.state?.pNote ?? [];
        // the other programs still have the old port: said while the proxy is on
        this.showProxy(p, { pNote: PORTS.map(([, port], i) => p.on && (p[port] !== was[port] || !!noted[i])) });
        setTimeout(this.loadProxy, 700);
      }).catch(() => { lost?.(); return this.readProxy(); }); // it may have been done all the same, and only the answer was late
    }
    savePorts(typed: (number | null)[]) {
      const asked = typed.map((n, i) => n && this.ask(i, { find: false, port: n, error: '', lost: false }));
      this.changeProxy(async () => {
        const patch: Record<string, number> = {}, now: Partial<Proxy> = {};
        PORTS.forEach(([, port, error, setting], i) => { const n = typed[i]; if (n && n !== this.proxy![port]) { patch[setting] = now[port] = n; now[error] = ''; } });
        if (!Object.keys(patch).length) return null; // pressed twice
        await rpc('settings.set', patch);
        return rpc<Proxy>('proxy.get').catch(() => ({ ...this.proxy!, ...now, guess: true as const })); // the service has tried the new port by now
      }, () => asked.forEach((a) => { if (a) a.lost = true; }));
    }
    // the service picks a free port for this one proxy and saves it
    freePort(i: number) {
      const [name, port, error] = PORTS[i], asked = this.ask(i, { find: true, port: 0, error: '', lost: false }), lost = () => { asked.lost = true; };
      this.changeProxy(async () => {
        if (!this.proxy![error]) return null; // pressed twice
        Object.assign(asked, { port: this.proxy![port], error: this.proxy![error] });
        const p = await rpc<Proxy>('proxy.free_port', { port: name });
        lost(); // when none is free the answer is what was before
        return p;
      }, lost);
    }
    // a button that was pressed from the keyboard goes away with its row: the keyboard's place moves to the port it was about
    toPort(e: { detail?: number } | undefined, i: number) { if (e?.detail === 0) document.getElementById(PORTS[i][4])?.focus({ preventScroll: true }); }
    // "Start with Windows" shows what the Run key says. Windows has its own switch for what starts with it: off there, our
    // window does not open whatever ours says. That choice is the person's and is only told. They may change it in Windows
    // and come back, so each return asks again. The window for a Mac has no such row.
    starts = false;
    startOff = false;
    startAsk = 0;
    left = false;
    // the line goes with its button: the keyboard's place moves to the switch above it
    keepFocus() { document.activeElement?.closest?.('.sx-wn')?.parentElement?.previousElementSibling?.querySelector<HTMLElement>('.sw')?.focus({ preventScroll: true }); }
    askStartup = () => {
      if (MAC || this.left || document.hidden) return;
      const mine = ++this.startAsk;
      const is = (command: string) => invoke<boolean>(command).then((yes) => yes === true, () => false);
      // a question waits for the writes under way: their answer is the one that counts
      void written.then(() => Promise.all([is('autostart_on'), is('autostart_blocked')])).then(([on, off]) => {
        if (this.left || mine !== this.startAsk || on === this.starts && off === this.startOff) return;
        if (!on || !off) this.keepFocus();
        this.starts = on;
        this.startOff = off;
        this.forceUpdate();
      });
    };
    chosen = () => this.forceUpdate(); // a server was chosen in the tray's panel
    mounted() {
      this.askStartup();
      // the password is hidden whenever the mode goes on or off, and while it is on, also when nobody sees the window
      this.off.push(Promise.resolve(onHide(() => { this.pwSeen = ''; this.setState({ pwdShow: false }); })), Promise.resolve(onAway(() => { this.pwSeen = ''; this.forceUpdate(); })));
      window.addEventListener('focus', this.askStartup);
      document.fonts?.addEventListener('loadingdone', this.foldNews); // the lines are others, and a folded text keeps its size
      document.addEventListener('visibilitychange', this.askStartup);
      window.addEventListener('storage', this.chosen);
      void this.loadProxy();
      const subs = (list: Sub[]) => { this.subs = list; this.forceUpdate(); };
      const lists = order(); // an answer that an event or a later question has overtaken is of before
      const list = () => { const newest = lists.ask(); rpc<{ subs: Sub[] }>('subs.list').then((r) => { if (newest()) subs(r.subs); }, () => {}); };
      this.off.push(listen<{ subs: Sub[] }>('mg://subs', (e) => { lists.heard(); subs(e.payload.subs); }));
      list();
      document.addEventListener('click', this.onPage, true);
      this.off.push(listen<Settings>('mg://settings', (e) => { this.apply(e.payload); void this.readProxy(); }));
      const settings = () => { const said = this.said; void rpc<Settings>('settings.get').then((s) => { if (said === this.said) this.apply(s); }, () => {}); };
      this.comeback = () => { settings(); list(); void this.readProxy(); };
      settings();
      // a link from another screen may name the section it leads to
      let sec = '', at = '';
      try { [sec, at = ''] = (sessionStorage.getItem('mg.sec') ?? '').split(' '); sessionStorage.removeItem('mg.sec'); } catch { /* the first section */ }
      // Until the service has said its settings: none of the three of the kill switch is chosen, and its switches are off, not what the drawing has.
      // The window's own need no answer
      this.setState({ lg: document.documentElement.lang || 'en', ks: 'none', on: { lan: false, auto: false, ...this.own() }, ...(sec ? { sec } : {}) }, () => {
        // "conn protocol": to the list of protocols, which is below the edge of the window
        const to = at === 'protocol' ? document.querySelector<HTMLElement>('.pr-sel') : null;
        to?.scrollIntoView({ block: 'center' });
        to?.focus({ preventScroll: true });
        // "about transfer": the page was loaded anew by the language of a file of settings
        if (at === 'transfer' && !this.mvOpen()) this.mvBack();
      });
      // the update card follows the app's one updater
      const up = () => this.setState({ up: updates.get().up, upP: updates.get().pct });
      this.off.push(Promise.resolve(updates.on(up)));
      up();
    }
    runUpd() { /* the design plays an update here; the real one is in updates.ts */ }
    componentWillUnmount() {
      super.componentWillUnmount();
      this.left = true;
      window.removeEventListener('focus', this.askStartup);
      document.fonts?.removeEventListener('loadingdone', this.foldNews);
      this.newsSize?.disconnect();
      document.removeEventListener('visibilitychange', this.askStartup);
      window.removeEventListener('storage', this.chosen);
      document.removeEventListener('click', this.onPage, true);
    }
    componentDidUpdate(...a: unknown[]) {
      super.componentDidUpdate?.(...a);
      this.foldNews();
      if (!this.pwOpen()) this.pwSeen = ''; // the person went on to another section, or subscription: coming back does not open it
      // About: the design names the MIT licence; the code is under AGPL-3.0
      const text = document.querySelector('.sx-row:has(.g-code-brackets) .tx > span');
      if (text?.textContent?.includes('MIT')) {
        if (document.documentElement.lang === 'fa') text.classList.add('mo'); // "mo" keeps the Persian digit pass off the licence's name
        text.textContent = text.textContent.replace('MIT', 'AGPL-3.0');
      }
      // Updates: "What's new" lists the design's sample lines; here it is the release's own notes
      const news = document.querySelector('.sx-upd .up-new');
      if (news) {
        const u = updates.get(), head = news.querySelector('p.h'), list = news.querySelector('ul');
        news.classList.toggle('hide', !u.notes.length || !(u.up === 'available' || u.up === 'ready'));
        // the heading keeps the design's sentence; its sample version gives way to the real one each time
        const title = head?.firstChild;
        if (head && title?.nodeType === 3) {
          if (!head.hasAttribute('data-t')) head.setAttribute('data-t', title.textContent ?? '');
          const text = (head.getAttribute('data-t') ?? '').replace('1.5.0', u.version);
          if (title.textContent !== text) title.textContent = text;
        }
        if (list && list.getAttribute('data-for') !== u.version + '|' + u.notes.length) {
          list.setAttribute('data-for', u.version + '|' + u.notes.length);
          list.replaceChildren(...u.notes.map((line) => Object.assign(document.createElement('li'), { textContent: line })));
        }
      }
    }
    onPage = (e: MouseEvent) => {
      const t = e.target as Element | null;
      // Local proxy: "Copy" and "New" are plain buttons in the design. A row's Copy takes what the row shows, or would show if it
      // were not hidden, the password's takes the password itself, shown or not. Hidden with the rest, it is first to be shown, and so is "New".
      const row = t?.closest?.('.sx-row.ad'), button = t?.closest?.('.sx-row.ad .lsb');
      if (row && button && this.proxy) {
        if (row.querySelector('.g-key') && hidden() && !this.pwOpen()) return;
        if (button.querySelector('.g-refresh')) this.changeProxy(() => rpc<Proxy>('proxy.password'));
        else if (button.querySelector('.g-copy')) {
          const at = row.querySelector('.g-server-connection') ? 0 : row.querySelector('.g-globe') ? 1 : -1;
          void navigator.clipboard?.writeText(row.querySelector('.g-key') ? this.proxy.password : this.addrs[at] ?? row.querySelector('.mo')?.textContent ?? '').catch(() => {});
        }
        return;
      }
      // About: the design links its sample address; the rows lead to the project's own pages
      for (const [glyph, url] of Object.entries(ABOUT)) {
        if (t?.closest?.(`.sx-row:has(.${glyph}) a`)) {
          e.preventDefault();
          void invoke('open_url', { url }).catch(() => {});
          return;
        }
      }
    };
    addrs: string[] = []; // of the two proxies, as they are
    // The owner's announcement is folded to three lines, by what is drawn: the button is there only when something is folded
    newsOpen = ''; // the text that is open
    newsLines = 0;
    newsCut = 3;
    newsAt: Element | null = null;
    newsSize?: ResizeObserver; // folding changes the size too: then the lines are the same, and it ends there
    foldNews = () => {
      const at = document.querySelector('.sx-ban.news:not(.hide) .tx > span'), text = at?.firstChild;
      if (at !== this.newsAt) {
        this.newsSize?.disconnect();
        this.newsAt = at;
        if (at) (this.newsSize ??= new ResizeObserver(() => this.foldNews())).observe(at);
      }
      const line = at ? parseFloat(getComputedStyle(at).lineHeight) : 1, lines = at ? Math.round(at.scrollHeight / line) : 0;
      let cut = 3;
      const gap = text?.nodeValue?.indexOf('\n\n') ?? -1;
      if (gap > 0) { // an empty third line would have only the "…"
        const two = document.createRange();
        two.setStart(text!, 0);
        two.setEnd(text!, gap);
        if (Math.round(two.getBoundingClientRect().height / line) === 2) cut = 2;
      }
      if (lines === this.newsLines && cut === this.newsCut) return;
      Object.assign(this, { newsLines: lines, newsCut: cut });
      if (lines <= 3) {
        this.newsOpen = '';
        // the button goes: the keyboard's place moves to the section's own
        if (document.activeElement?.closest('.sx-ban')) document.querySelector<HTMLElement>('.sx-ni[aria-current="page"]')?.focus({ preventScroll: true });
      }
      this.forceUpdate();
    };
    // The Subscription section: the subscription shown on Home, with the service's numbers.
    subVals(v: any, u: Sub) {
      const w = words(), now = Date.now() / 1000, DAY = 86400;
      const daysLeft = Math.ceil((u.expire_unix - now) / DAY), ended = stopped(u) === 'expired' || u.expire_unix > 0 && u.expire_unix <= now, forever = u.expire_unix === 0 && !ended;
      const capped = u.total_bytes > 0, left = Math.max(0, u.total_bytes - u.used_bytes);
      const why = stopped(u) ? whyStopped(u, w.subErr, true) : u.error && w.subErr[u.error] || '';
      const stale = u.error && (!why || !!w.keep[u.error]); // the last update failed: the saved copy is in use
      Object.assign(v.S, {
        name: u.name, ini: (u.name.trim()[0] ?? '?').toUpperCase(), logoC: 'hide', iniC: '', host: u.host,
        srcT: u.managed ? 'Mistgate' : u.kind === 'awg' ? w.file : w.link, srcCls: u.managed ? 'src-mg' : 'src-link',
        st: why || (ended ? w.expired : v.S.st), stC: why || ended ? 'bad' : stale ? 'warn' : 'ok', pageCls: u.kind === 'url' ? '' : 'hide',
        e: forever ? w.lifetime : u.expire_unix && (!ended || u.expire_unix <= now) ? w.date(u.expire_unix) : '—', eS: forever ? w.noEnd : ended ? w.expired : w.left(w.days(daysLeft)),
        eP: forever ? '100%' : `${Math.max(0, Math.min(100, Math.round((daysLeft / 30) * 100)))}%`, eC: ended ? 'bad' : !forever && daysLeft <= 3 ? 'warn' : '',
        d: capped ? w.size(left) : u.used_bytes ? w.size(u.used_bytes) : '—', dS: capped ? w.leftOf(w.size(u.total_bytes)) : u.used_bytes ? w.used : '',
        dP: capped ? `${Math.round((left / u.total_bytes) * 100)}%` : '100%', dC: capped && left / u.total_bytes < 0.1 ? 'warn' : '',
        // devices: only a panel that says
        v: u.devices_limit ? `${u.devices_used ?? 0} / ${u.devices_limit}` : '—', vS: '',
        vP: u.devices_limit ? `${Math.min(100, Math.round(((u.devices_used ?? 0) / u.devices_limit) * 100))}%` : '0%',
        vC: !u.devices_limit ? 'na' : (u.devices_used ?? 0) >= u.devices_limit ? 'warn' : '',
        // as on Home: no term and no traffic, only that it has ended
        ...(hidden() ? { name: DOTS, ini: DOT, host: mask(u.host), e: DOTS, eS: ended ? w.expired : '\u00a0', eP: '0%', eC: ended ? 'bad' : '', d: DOTS, dS: '\u00a0', dP: '0%', dC: '' } : {}),
      });
      // what the owner announces, whole, also once it was put away on Home; "mo" as there
      const news = announced(u), key = u.id + news;
      if (this.newsOpen !== key) this.newsOpen = ''; // another text is folded again
      v.B = {
        show: news ? '' : 'hide', c: `news bg-megaphone mo ${this.newsOpen ? '' : `cut${this.newsCut}`}`, tone: 'lav', t: w.fromOwner, s: mask(news), b: '', bc: 'hide',
        long: this.newsLines > 3, open: String(!!this.newsOpen), more: w.newsMore[this.newsOpen ? 1 : 0], tog: () => { this.newsOpen = this.newsOpen ? '' : key; this.forceUpdate(); },
      };
      const busy = !!this.state?.syncing;
      Object.assign(v, {
        subDim: '', devGrp: 'hide', renaming: false, basicGrp: u.managed ? 'hide' : '', syncGrp: u.kind === 'url' ? '' : 'hide',
        syncT: busy ? v.syncT : stale ? w.stale(w.time(u.updated_unix), w.keep[u.error]) : w.synced(w.time(u.updated_unix)), syncS: '', syncCls: stale ? 'warn' : '',
        syncNow: () => {
          if (busy) return;
          this.setState({ syncing: true });
          void Promise.all([rpc('subs.refresh', { id: u.id }).catch(() => {}), new Promise((done) => setTimeout(done, 800))]).then(() => this.setState({ syncing: false }));
        },
      });
    }
    qrMay(id: string) {
      const u: Sub | null = this.sub();
      return u?.id === id && u.kind === 'url' && (this.state?.sec || this.props.section) === 'sub';
    }
    qrName(id: string) { return this.subs.find((u) => u.id === id)?.name ?? ''; }
    mvLook() { return { theme: pref.get('theme') || 'dark', lang: document.documentElement.lang || 'en' }; }
    mvWear({ theme, lang }: { theme: string; lang: string }) {
      const now = this.mvLook();
      if (theme !== now.theme) setTheme(theme);
      if (lang === now.lang) return;
      try { sessionStorage.setItem('mg.screen', 'Settings'); sessionStorage.setItem('mg.sec', 'about transfer'); } catch { /* it opens on Home */ }
      setLang(lang);
    }
    // into the design's own switches, so its notes and summaries follow
    said = 0; // how many times the service has told its settings: a slow answer to settings.get is older than what came meanwhile
    apply(s: Settings) {
      this.said++;
      this.setState((old: any) => ({
        ks: s.kill_switch, ksAsk: false, pr: PR_BACK[s.protocol] ?? 'auto',
        on: Object.assign({}, old?.on, { lan: s.lan, game: s.game, auto: s.autoconnect, wl: !!s.whitelist_auto, ...this.own() }),
      }));
    }
    own() { return { ...shellPrefs(), ...Object.fromEntries((['nt', 'n0', 'n1', 'n2', 'n3', 'n4'] as NotifyKey[]).map((key) => [key, notifyOn(key)])) }; }
    save(patch: Partial<Settings>) {
      rpc<Settings>('settings.set', patch).then((s) => this.apply(s), () => {});
    }
    renderVals() {
      const v = super.renderVals();
      const on = Object.assign({ lan: false, game: false, wl: false }, this.state?.on);
      v.ksNote ||= '\u00a0'; // nothing chosen yet: the line's place is kept
      v.ksSet.off = () => this.save({ kill_switch: 'off' });
      v.ksSet.while = () => this.save({ kill_switch: 'while' });
      if (!v.mv.ask) v.ksYes = () => this.save({ kill_switch: 'always' }); // "always" goes through the design's confirmation first
      v.tg.lan = () => this.save({ lan: !on.lan });
      v.tg.game = () => this.save({ game: !on.game });
      v.tg.wl = () => this.save({ whitelist_auto: !on.wl }); // move to the channel for allowlists by itself
      // the window's own switches live with the window
      const shell = shellPrefs();
      const flip = (key: 'min' | 'tray') => {
        pref.set(key, shell[key] ? '0' : '1');
        if (key === 'tray') applyShell();
        else void rewriteStart().then(this.askStartup);
        this.setState((old: any) => ({ on: Object.assign({}, old?.on, { [key]: !shell[key] }) }));
      };
      // two switches that do not touch each other: the window starts with Windows, and the service connects when it starts
      v.T.start = this.starts ? 'on' : '';
      v.A.start = String(this.starts);
      v.tg.start = () => {
        this.starts = !this.starts;
        this.startOff = false;
        this.startAsk++; // an answer from before the press is not about it
        void startWithWindows(this.starts).then(this.askStartup);
        this.forceUpdate();
      };
      // until the service has said it, this one is off, not what the drawing has: a press must not do what the person did not see
      v.T.auto = on.auto ? 'on' : '';
      v.A.auto = String(!!on.auto);
      v.tg.auto = () => this.save({ autoconnect: !on.auto });
      v.startOff = this.starts && this.startOff;
      v.openStartup = () => void invoke('open_startup_settings').catch(() => {});
      // notifications: the window's own switches (live-notify reads them when something happens)
      for (const key of ['nt', 'n0', 'n1', 'n2', 'n3', 'n4'] as NotifyKey[]) {
        v.tg[key] = () => {
          setNotify(key, !notifyOn(key));
          this.setState((old: any) => ({ on: Object.assign({}, old?.on, { [key]: notifyOn(key) }) }));
        };
      }
      v.tg.min = () => flip('min');
      v.tg.tray = () => flip('tray');
      for (const k of Object.keys(PR)) v.prSet[k] = () => this.save({ protocol: PR[k] });
      // The list offers what the subscription has: with any other protocol the VPN would not turn on. The path for
      // allowlists does not count, Auto never takes it. A saved choice stays on the list, to be seen and changed. While no
      // servers are known (not read yet, ended) all are offered but Mist: not every service has it, and only one that has
      // it returns such servers.
      const mist = this.state?.pr === 'mist', had = (this.sub() as Sub | null)?.servers ?? [];
      const has = protocolsOf(had);
      v.prVal = PR[this.state?.pr] ? this.state.pr : ''; // the empty line of the list: the service has not said which
      if (!v.prVal) v.prNote = '\u00a0';
      v.prHide = Object.fromEntries(Object.entries(PR).map(([key, name]) => [key, key !== v.prVal && !has.has(name) && (had.length > 0 || key === 'mist')]));
      v.prPick = (e: { target: { value: string } }) => v.prSet[e.target.value]?.();
      if (mist) v.prNote = 'Mist v1';
      // The VPN is on over another protocol than the one saved. The next connect takes the saved one only when it is Auto's
      // to choose the server, and there is one of that protocol.
      const s = this.last, saved = PR[this.state?.pr] ?? 'auto';
      v.prNew = s?.state === 'connected' && !!s.protocol && s.purpose !== 'whitelist' && saved !== 'auto' && saved !== s.protocol && has.has(saved) && (pref.get('server') || 'auto') === 'auto';
      // Privacy. Block reports: the person's switch for the subscription on screen, there only when its panel takes
      // them. The log is the service's.
      const u = this.sub();
      const rs = reportState(u as ReportSub | null);
      Object.assign(v, {
        repCls: rs.can ? '' : 'dis', repLs: rs.can ? '' : 'hide',
        // a link subscription has no panel to send to; a panel that says nothing of reports is too old; one that says
        // "no" has them switched off by its owner
        repSub: rs.link ? repText(Base, 'basic') : rs.can ? withName(repText(Base, 'ok'), mask(u!.name)) : (u as ReportSub | null)?.probe ? reportOff() : repText(Base, 'old'),
        // "Last sent today at 13:58 · 4 times this week": the time is the real one, the week's count is not kept
        repLast: rs.on && rs.at ? repText(Base, 'ok', 'repLast', true).split(' · ')[0].replace(/\d{1,2}[:.]\d{2}/, hhmm(rs.at)) : repText(Base, 'ok', 'repLast', false),
        clearLog: () => void rpc('log.clear').then(() => this.setState({ logCleared: true }), () => {}),
      });
      v.T.rep = rs.on ? 'on' : '';
      v.A.rep = rs.on ? 'true' : 'false';
      v.tg.rep = () => { if (rs.can && u) void rpc('report.set', { sub: u.id, on: !rs.on }).catch(() => {}); };
      // Sections drawn for the finished product and not in this build (Updates; Local proxy on an older service;
      // Subscription while there is none): shown dimmed and closed, so that the design's samples are not taken for the real state.
      if (u) this.subVals(v, u);
      v.footC = u ? '' : 'quiet'; // About, whose the servers are: without a subscription the design's sample would be named
      Object.assign(v.qr, { row: u?.kind === 'url', go: (e?: { currentTarget: HTMLElement }) => { if (u) this.qrGo(u.id, e?.currentTarget ?? null); } });
      const p = this.proxy;
      v.pw.row = p?.local_login !== undefined;
      v.pw.tog = () => this.askLogin();
      if (p) {
        Object.assign(v, {
          pxTog: () => this.setProxy({ proxy: !p.on }), pxLanTog: () => this.setProxy({ proxy_lan: !p.lan }),
          pwd: this.state?.pwdShow ? p.password : '•'.repeat(p.password.length || 12), pwdHid: false, pwdNo: 'false',
          ...(hidden() ? { pwd: this.pwOpen() ? new Opened(p.password) : DOTS, pwdHid: !this.pwOpen(), pwdNo: String(!this.pwOpen()), pwdOn: String(this.pwOpen()), pwdTog: () => { this.pwSeen = this.pwOpen() ? '' : this.pwHere(); this.forceUpdate(); } } : {}),
        });
        // The ports: the design's fields, words and checks; what they do is the service's
        const pp = v.pp, fields = [pp.s, pp.h];
        this.addrs = fields.map((f) => f.addr);
        if (hidden()) for (const f of fields) f.addr = f.addr.replace(this.state?.pHost ?? '', DOTS); // where the address is; its words stay
        const typed = fields.map((f: { v: string }, i) => (f.v === String(p[PORTS[i][1]]) ? null : Number(f.v)));
        const first = Math.max(0, typed.findIndex((n) => n !== null)), { undo } = pp;
        pp.save = (e?: { detail?: number }) => { if (pp.ok) { this.toPort(e, first); this.savePorts(typed); } };
        pp.undo = (e?: { detail?: number }) => { this.toPort(e, first); undo(); };
        fields.forEach((f, i) => { const { set } = f; f.set = (e: unknown) => { this.asked[i] = null; set(e); }; f.find = (e?: { detail?: number }) => { this.toPort(e, i); this.freePort(i); }; });
      }
      const soon = new Set([...(u ? [] : [1]), ...(p ? [] : [6])]); // the design's order: conn, sub, priv, look, notif, upd, proxy, about
      v.nav = v.nav.map((n: any, i: number) => (soon.has(i) ? { ...n, c: 'soon', b: '', bc: 'hide', go: () => {} } : n));
      v.ver = version;
      // Updates: the design's card and words, the updater's state and numbers
      const us = updates.get(), U = { ...v.U, ...upText(Base, us.up) }, cut = (text: string) => text.split(' · ')[0];
      const named = (text: string) => String(text ?? '').replace('1.5.0', us.version).replace('1.4.2', version);
      U.t = named(U.t);
      U.s = named(U.s);
      if (us.up === 'latest') {
        const at = us.checked ? new Date(us.checked) : null;
        U.s = at ? U.s.replace(/\d{1,2}[:.]\d{2}/, String(at.getHours()).padStart(2, '0') + ':' + String(at.getMinutes()).padStart(2, '0')) : cut(U.s);
        U.do = () => void updates.check();
      } else if (us.up === 'available') {
        const day = us.date ? new Date(us.date).toLocaleDateString(document.documentElement.lang || 'en', { month: 'short', day: 'numeric' }) : '';
        U.s = [us.size ? cut(U.s).replace(/[\d.,]+/, mb(us.size)) : '', day].filter(Boolean).join(' · ');
        U.do = () => void updates.download();
      } else if (us.up === 'downloading') {
        // the design's line with its two sample sizes; its guess of the seconds left is not made here
        let n = 0;
        const sample = cut(String(v.U.s ?? ''));
        U.s = us.size ? sample.replace(/[\d.,]+/g, () => (n++ ? mb(us.size) : mb((us.size * us.pct) / 100))) : '';
        U.bc = 'lsb dis'; // the download cannot be stopped half-way
        U.do = () => {};
      } else if (us.up === 'ready') {
        U.do = () => void updates.install();
        U.do2 = () => {};
        U.b2 = ''; // "Later" is leaving the page: the button stays ready
      } else if (us.up === 'failed' || us.up === 'badsig') {
        U.do = () => void updates.download();
      } else U.do = () => {};
      U.p = us.pct + '%';
      U.barC = us.up === 'downloading' ? '' : 'hide';
      U.newC = (us.up === 'available' || us.up === 'ready') && us.notes.length ? '' : 'hide';
      U.b2c = U.b2 ? '' : 'hide';
      U.logo = v.U.logo;
      v.U = U;
      v.tg.au = () => { updates.setAuto(!updates.auto()); this.setState((old: any) => ({ on: Object.assign({}, old?.on, { au: updates.auto() }) })); };
      v.T.au = updates.auto() ? 'on' : '';
      v.A.au = updates.auto() ? 'true' : 'false';
      v.copyVer = () => { void navigator.clipboard?.writeText('Mistgate ' + version).catch(() => {}); this.setState({ verCopied: true }); };
      v.excCls = 'hide'; // "Allowed while blocked" lists the design's sample addresses; the service has the LAN switch only
      v.tmSet.dark = () => setTheme('dark');
      v.tmSet.light = () => setTheme('light');
      const lang = document.documentElement.lang || 'en';
      const order = ['en', 'ru', 'zh', 'fa', 'tr']; // the design's list, in its order
      v.langs = v.langs.map((l: any, i: number) => ({
        ...l, c: order[i] === lang ? 'on' : '', a: order[i] === lang ? 'true' : 'false',
        go: () => (order[i] === lang ? this.setState({ lo: false }) : setLang(order[i])),
      }));
      return v;
    }
  } as unknown as typeof DCLogic;
}
