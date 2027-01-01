// "Active now" on Routes: the programs that are online and the way each goes, by the service (flows.now). It is asked while the
// sheet is open and the window is seen, and nothing of it is kept after. A rule set here is the rule of the Programs tab: it is
// for new connections, so the numbers and the way are only what the service has counted, never what the rule will do.
import { getCurrentWindow } from '@tauri-apps/api/window';
import { paintIcon } from './app-icon';
import { onAway } from './live-away';
import { invoke, mask } from './live-hide';
import { words } from './live-i18n';
import { once } from './live-portal';

type Flow = { path: string; name: string; vpn: number; direct: number; bypass: number }; // path '': the program is not known
type Flows = { source: 'tunnel' | 'system' | 'none'; apps: Flow[] };
type Row = Flow & { tone: string };

const EVERY = 2000;
const TOP = 110, EDGE = 24; // px: the sheet's top is no lower than this (the board's, with its six rows); the least room under the sheet
const TUNNELLED = new Set(['connecting', 'reconnecting', 'connected']);
const EXE = /^[a-z]:\\.*[^\\]\.exe$/; // what a rule can be set for (geo.normalizeAppPath)
const TONES = ['sky', 'mint', 'lav', 'sand', 'rose'];

// What a rule is compared by, as the service does it (geo.AppKey): the path without the version that an update changes.
const dotted = (s: string) => /^\d[\d.]*$/.test(s) && s.includes('.');
export function appKey(path: string): string {
  const p = path.split('\\'), dir = p.length - 2;
  if (dir >= 0 && p[dir].startsWith('app-') && dotted(p[dir].slice(4))) p[dir] = 'app-*';
  const at = p[1] === 'program files' ? 2 : 1;
  if (p.length >= 4 && /^.:$/.test(p[0]) && p[at] === 'windowsapps' && at + 2 < p.length) {
    const pkg = p[at + 1].split('_');
    if (pkg.length === 5 && pkg[0] && pkg[2] && pkg[4] && dotted(pkg[1])) { pkg[1] = '*'; p[at + 1] = pkg.join('_'); }
  }
  return p.join('\\');
}

// the window is told when it goes away (live-away.ts), not when it comes back: then it is asked
const seen = async () => {
  const win = getCurrentWindow();
  return !document.hidden && await win.isVisible() && !await win.isMinimized();
};

export function withFlows(Base: any): any {
  return class WithFlows extends Base {
    fwOn = false;
    fwRows: Row[] | null = null; // in the order they came; null: no answer yet
    fwSource: Flows['source'] = 'none';
    fwOpen: string | null = null; // the path of the open row
    fwState = '';
    fwSaid = false; // the line "VPN is off" was there when the service was last heard
    fwBypass = false; // the bypass is on: no VPN, whatever the route settings say
    fwAsk = 0; // an answer to a question before this one is late
    fwTimer = 0;
    fwAway = false;
    fwTone = 0;
    fwTop: number | null = null;
    fwFrom: HTMLElement | null = null;
    fwBehind: HTMLElement[] = [];
    fwOff: (() => void) | null = null;
    // of the screen itself: its rules as the service has them, and the Programs tab's switch
    fwRules(): { mode: string; direct: string[]; vpn: string[] } | null { return null; }
    fwFlip(_path: string, _on: boolean, _list: 'except' | 'only') {}
    fwFile(path: string) { return path; }

    status(s: { state: string; route?: string }) {
      if (this.fwOn && s.state !== this.fwState) void this.fwRound(); // the rows are of the state before
      this.fwState = s.state;
      this.fwBypass = s.route === 'bypass';
      super.status(s);
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      this.fwDrop();
    }
    componentDidUpdate(...a: unknown[]) {
      super.componentDidUpdate?.(...a);
      const sheet = this.fwOn ? document.querySelector<HTMLElement>('.sheet.ex-lv') : null;
      if (!sheet) return;
      this.fwPlace(sheet);
      this.fwPaint();
      // what had the focus is gone (a pressed button, a program that went offline): it goes to the open row, not to the page
      if (document.activeElement === document.body) (sheet.querySelector<HTMLElement>('.ex-ap.open .ex-r') ?? sheet).focus({ preventScroll: true });
    }
    // The sheet stands by its middle, so every row that comes or opens would move the others under the pointer. From the first
    // answer on its top stays, and the list scrolls when there is no room below.
    fwPlace(sheet: HTMLElement) {
      if (!this.fwRows) return;
      const room = sheet.parentElement!.clientHeight, list = sheet.querySelector<HTMLElement>('.ex-ls');
      const top = this.fwTop ??= Math.min((room - sheet.offsetHeight) / 2, TOP);
      if (list) list.style.maxHeight = `min(400px, ${room - EDGE - top - sheet.offsetHeight + list.offsetHeight}px)`;
      sheet.style.top = `${top + sheet.offsetHeight / 2}px`;
    }
    fwPaint = () => {
      if (!this.fwOn) return;
      document.querySelectorAll('.ex-ls .ex-ap').forEach((row, i) => {
        const path = this.fwRows?.[i]?.path, mono = row.querySelector('.mono');
        if (path && mono) paintIcon(mono, this.fwFile(path), this.fwPaint);
      });
    };

    fwGo(from: HTMLElement | null) {
      if (this.fwOn) return;
      this.fwOn = true;
      this.fwAway = false;
      this.fwFrom = from;
      this.fwOff = onAway(() => { this.fwAway = true; this.fwLater(); });
      document.addEventListener('keydown', this.fwKey, true);
      void this.fwRound();
      this.forceUpdate(() => {
        // the keyboard and the screen reader stay in the sheet while it is open
        const sheet = document.querySelector<HTMLElement>('.sheet.ex-lv');
        this.fwBehind = [...(sheet?.parentElement?.children ?? [])].filter((x): x is HTMLElement => x instanceof HTMLElement && !x.inert && x !== sheet && !x.matches('.scrim'));
        for (const x of this.fwBehind) x.inert = true;
        sheet?.focus();
      });
    }
    fwDrop() {
      this.fwOn = false;
      this.fwAsk++;
      window.clearTimeout(this.fwTimer);
      this.fwOff?.();
      this.fwOff = null;
      document.removeEventListener('keydown', this.fwKey, true);
      for (const x of this.fwBehind) x.inert = false;
      this.fwBehind = [];
      this.fwRows = this.fwOpen = this.fwTop = null;
      this.fwTone = 0;
    }
    fwShut = () => {
      if (!this.fwOn) return;
      this.fwDrop();
      this.forceUpdate(() => this.fwFrom?.focus());
    };
    fwKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.stopImmediatePropagation();
      this.fwShut();
    };

    fwLater() {
      this.fwAsk++;
      window.clearTimeout(this.fwTimer);
      this.fwTimer = window.setTimeout(this.fwRound, EVERY);
    }
    fwRound = async () => {
      const mine = ++this.fwAsk, still = () => mine === this.fwAsk;
      try {
        if (document.hidden || this.fwAway) {
          this.fwAway = !await seen();
          if (this.fwAway || !still()) return;
        }
        const x = await invoke<Flows>('rpc', { method: 'flows.now', params: {} });
        if (still()) this.fwTake(x);
      } catch { /* no answer: what is on the screen stays, as the rest of Routes does */ } finally { if (still()) this.fwLater(); }
    };
    // A row keeps its place while the sheet is open: the new ones go to the end.
    fwTake(x: Flows) {
      const now = new Map(x.apps.map((a) => [a.path, a])), had = this.fwRows ?? [], known = new Set(had.map((r) => r.path));
      this.fwSource = x.source;
      this.fwRows = [
        ...had.filter((r) => now.has(r.path)).map((r) => ({ ...now.get(r.path)!, tone: r.tone })),
        ...x.apps.filter((a) => !known.has(a.path)).map((a) => ({ ...a, tone: a.path ? TONES[this.fwTone++ % TONES.length] : 'neu' })),
      ];
      this.forceUpdate();
    }

    renderVals() {
      const v = super.renderVals(), { W, N, A, sys } = v.fl, rows = this.fwRows, off = this.fwSource === 'system';
      // Which of the two lists the service reads now: in the bypass the programs of "always direct", in whatever mode the VPN is
      // set to (docs/ipc.md, "mode"); in "Everything" neither.
      const rules = this.fwRules(), all = !this.fwBypass && rules?.mode === 'all';
      const to: 'V' | 'D' = !this.fwBypass && rules?.mode === 'selected' ? 'V' : 'D', list = to === 'V' ? 'only' : 'except';
      const ruled = new Set((!rules || all ? [] : to === 'V' ? rules.vpn : rules.direct).map(appKey));
      const some = !!rows?.length;
      // while the VPN connects the internet may be open, but it is not "off". While the service does not answer it is not known: the
      // line is not seen, and keeps the place it had
      const mute = this.chipOff, said = mute ? some && this.fwSaid : some && off && !TUNNELLED.has(this.fwState);
      this.fwSaid = said;
      v.fl = {
        on: this.fwOn, wait: this.fwOn && !rows, none: !!rows && !some, list: some,
        off: said, offC: mute ? 'quiet' : '',
        all: some && all && !off,
        go: (e: MouseEvent) => this.fwGo(e.currentTarget as HTMLElement), shut: once(this.fwShut),
        rows: (rows ?? []).map((r) => {
          const ways = [r.vpn && 'V', r.direct && 'D', r.bypass && 'B'].filter(Boolean), way = ways.length > 1 ? 'M' : ways[0] || 'D';
          const open = this.fwOpen === r.path, did = !!r.path && ruled.has(appKey(r.path));
          return {
            dcKey: r.path || '?', name: r.path ? mask(r.name || r.path.split('\\').pop()) : sys, g: r.path ? 'app-window' : 'settings', tone: r.tone,
            way: W[way], wc: 'w' + way, open, oc: open ? 'open' : '', ox: open ? 'true' : 'false', tog: () => { this.fwOpen = open ? null : r.path; this.forceUpdate(); },
            cnt: words().conns(r.vpn, r.direct, r.bypass), did, rc: did ? '' : 'hide', can: !!rules && EXE.test(r.path) && !all && !did && (off || way !== to),
            note: did ? N[to] : r.path ? '' : N.no, nc: did ? 'on' : r.path ? 'hide' : '', ruT: A[to],
            rule: once(() => this.fwFlip(r.path, true, list)), drop: once(() => this.fwFlip(r.path, false, list)),
          };
        }),
      };
      return v;
    }
  };
}
