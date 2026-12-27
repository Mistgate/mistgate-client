// "Show QR code" on Home (a subscription's menu) and in Settings > Subscription: its link as a code for another device. The
// link is personal. The service is asked for it by the press alone; it is kept here while the window is open, and nowhere
// else. It goes with the window, the screen and the subscription, and when the app is minimized or hidden.
import { invoke } from '@tauri-apps/api/core';
import { listen, type UnlistenFn } from '@tauri-apps/api/event';
import { qr } from './qr';

// One line of round dots and the three eyes, with the 4 empty modules a reader needs around. The eyes are square outside: OpenCV
// takes the corners of the code from them, and rounded there, as the board had them, it read none.
export function draw(text: string) {
  const m = qr(text), n = m?.length ?? 0, far = n - 7;
  if (!m) return null;
  const eye = (x: number, y: number) => (x < 7 || x >= far) && y < 7 || x < 7 && y >= far;
  const dots = m.map((row, y) => row.map((dark, x) => (dark && !eye(x, y) ? `M${x} ${y}.5a.5 .5 0 1 1 1 0a.5 .5 0 1 1-1 0` : '')).join('')).join('');
  const eyes = [[0, 0], [far, 0], [0, far]].map(([x, y]) => `M${x} ${y}h7v7h-7zm2.2 1a1.2 1.2 0 0 0-1.2 1.2v2.6a1.2 1.2 0 0 0 1.2 1.2h2.6a1.2 1.2 0 0 0 1.2-1.2v-2.6a1.2 1.2 0 0 0-1.2-1.2zm.5 1h1.6a.7 .7 0 0 1 .7 .7v1.6a.7 .7 0 0 1-.7 .7h-1.6a.7 .7 0 0 1-.7-.7v-1.6a.7 .7 0 0 1 .7-.7z`).join('');
  return { box: `-4 -4 ${n + 8} ${n + 8}`, d: dots + eyes };
}

export function withQr(Base: any): any {
  return class WithQr extends Base {
    qrOf = ''; // the subscription whose link is asked for or shown
    qrLink = '';
    qrCode: ReturnType<typeof draw> = null; // null with a link: it is too long for a code
    qrAsk = 0; // an answer to a question before this one is late
    qrFrom: HTMLElement | null = null;
    qrBehind: HTMLElement[] = [];
    qrOff: Promise<UnlistenFn>[] = [];
    // whether the window may open, or stay open, for this subscription
    qrMay(_id: string, _open: boolean): boolean { return true; }
    qrName(_id: string): string { return ''; }
    qrOpens = {}; // what else of the screen's state changes when it opens
    componentDidMount() {
      super.componentDidMount?.();
      // WebView2 is told neither that its window was minimized nor that it was hidden, so document.hidden may stay false. The
      // window has one size: what resizes it is being minimized, and it hides only when it is asked to close.
      this.qrOff = ['tauri://resize', 'tauri://close-requested'].map((name) => listen(name, this.qrShut, { target: { kind: 'Window', label: 'main' } }));
      document.addEventListener('visibilitychange', this.qrHidden);
      document.addEventListener('keydown', this.qrKey, true);
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      this.qrOff.forEach((p) => void p.then((un) => un()));
      document.removeEventListener('visibilitychange', this.qrHidden);
      document.removeEventListener('keydown', this.qrKey, true);
      this.qrDrop();
    }
    componentDidUpdate(...a: unknown[]) {
      super.componentDidUpdate?.(...a);
      if (this.qrOf && !this.qrMay(this.qrOf, !!this.qrLink)) this.qrShut();
    }
    qrHidden = () => { if (document.hidden) this.qrShut(); };
    qrKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.isComposing || !this.qrLink) return;
      e.stopImmediatePropagation();
      this.qrShut();
    };
    // no answer, or a refusal: nothing opens, and the button is there to press again
    qrGo(id: string, from: HTMLElement | null) {
      if (this.qrLink) return; // pressed again before the window was drawn over the button
      const mine = ++this.qrAsk;
      this.qrOf = id;
      invoke<{ url: string }>('rpc', { method: 'subs.link', params: { id } }).then(({ url }) => {
        if (mine !== this.qrAsk) return;
        if (!url || !this.qrMay(id, false)) return this.qrDrop();
        this.qrLink = url;
        this.qrCode = draw(url);
        this.qrFrom = from;
        this.setState({ qrCp: false, ...this.qrOpens }, () => {
          // the keyboard and the screen reader stay in the window while it is open
          const sheet = document.querySelector<HTMLElement>('.sheet.ex-qr');
          this.qrBehind = [...(sheet?.parentElement?.children ?? [])].filter((x): x is HTMLElement => x instanceof HTMLElement && !x.inert && x !== sheet && !x.matches('.scrim'));
          for (const x of this.qrBehind) x.inert = true;
          sheet?.focus();
        });
      }).catch(() => { if (mine === this.qrAsk) this.qrDrop(); });
    }
    qrDrop() {
      this.qrAsk++;
      this.qrOf = this.qrLink = '';
      this.qrCode = null;
      for (const x of this.qrBehind) x.inert = false;
      this.qrBehind = [];
    }
    qrShut = () => {
      const open = !!this.qrLink, from = this.qrFrom;
      this.qrDrop();
      this.qrFrom = null;
      // Home's menu is gone with its button: the focus goes to the subscription's name, which opens it
      if (open) this.setState({ qrCp: false }, () => (from?.isConnected ? from : document.querySelector<HTMLElement>('.subsel'))?.focus());
    };
    renderVals() {
      const v = super.renderVals();
      v.qr = { ...v.qr, name: this.qrName(this.qrOf).trim(), box: '', d: '', ...this.qrCode, on: !!this.qrLink, ok: !!this.qrCode, long: !!this.qrLink && !this.qrCode, shut: this.qrShut,
        copy: () => { const link = this.qrLink; void navigator.clipboard?.writeText(link).then(() => { if (link === this.qrLink) this.setState({ qrCp: true }); }, () => {}); } };
      return v;
    }
  };
}
