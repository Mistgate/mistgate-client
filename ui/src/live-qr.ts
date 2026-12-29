// "Show QR code" on Home (a subscription's menu) and in Settings > Subscription: its link as a code for another device. The
// link is personal. The service is asked for it by the press alone; here it is kept while the window is open. It goes with the
// window, the screen and the subscription, and when the app is minimized or hidden. live-hide.ts remembers it longer, in memory
// alone, like every text of the service: to know it if it is about to be shown while personal info is hidden. Then the code is not on
// the page before "Show" in its place is pressed. That opens this code alone, for as long as the window is there.
import { onAway } from './live-away';
import { hidden, invoke, mask, onHide } from './live-hide';
import { qr } from './qr';

// One line of round dots and the three eyes, with the 4 empty modules a reader needs around. The eyes are square outside: OpenCV
// takes the corners of the code from them, and rounded there, as the board had them, it read none.
function paint(n: number, dark: (x: number, y: number) => boolean) {
  const far = n - 7, eye = (x: number, y: number) => (x < 7 || x >= far) && y < 7 || x < 7 && y >= far;
  let dots = '';
  for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) if (dark(x, y) && !eye(x, y)) dots += `M${x} ${y}.5a.5 .5 0 1 1 1 0a.5 .5 0 1 1-1 0`;
  const eyes = [[0, 0], [far, 0], [0, far]].map(([x, y]) => `M${x} ${y}h7v7h-7zm2.2 1a1.2 1.2 0 0 0-1.2 1.2v2.6a1.2 1.2 0 0 0 1.2 1.2h2.6a1.2 1.2 0 0 0 1.2-1.2v-2.6a1.2 1.2 0 0 0-1.2-1.2zm.5 1h1.6a.7 .7 0 0 1 .7 .7v1.6a.7 .7 0 0 1-.7 .7h-1.6a.7 .7 0 0 1-.7-.7v-1.6a.7 .7 0 0 1 .7-.7z`).join('');
  return { box: `-4 -4 ${n + 8} ${n + 8}`, d: dots + eyes };
}
export function draw(text: string) {
  const m = qr(text);
  return m && paint(m.length, (x, y) => m[y][x]);
}
// What stands in the place of a hidden code is like a code and means nothing: the same dots for every link, around a clear middle
const { d: LIKE } = paint(33, (x, y) => {
  if (y < 8 && (x < 8 || x > 24) || x < 8 && y > 24 || Math.abs(x - 16) <= 10 && Math.abs(y - 16) <= 11) return false;
  const v = ((x + 307) * 374761393 + y * 668265263) | 0, w = Math.imul(v ^ (v >>> 13), 1274126177); // any scatter would do: this one has neither blots nor stripes
  return ((w ^ (w >>> 16)) & 1) === 1;
});

export function withQr(Base: any): any {
  return class WithQr extends Base {
    qrOf = ''; // the subscription whose link is asked for or shown
    qrLink = '';
    qrCode: ReturnType<typeof draw> = null; // null with a link: it is too long for a code
    qrAsk = 0; // an answer to a question before this one is late
    qrFrom: HTMLElement | null = null;
    qrBehind: HTMLElement[] = [];
    qrOff?: () => void;
    qrSeen = false; // "Show" was pressed
    // whether the window may open, or stay open, for this subscription
    qrMay(_id: string, _open: boolean): boolean { return true; }
    qrName(_id: string): string { return ''; }
    qrOpens = {}; // what else of the screen's state changes when it opens
    componentDidMount() {
      super.componentDidMount?.();
      const away = onAway(() => this.qrShut()), mode = onHide(() => { this.qrSeen = false; });
      this.qrOff = () => { away(); mode(); };
      document.addEventListener('keydown', this.qrKey, true);
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      this.qrOff?.();
      document.removeEventListener('keydown', this.qrKey, true);
      this.qrDrop();
    }
    componentDidUpdate(...a: unknown[]) {
      super.componentDidUpdate?.(...a);
      if (this.qrOf && !this.qrMay(this.qrOf, !!this.qrLink)) this.qrShut();
      // "Show" goes when it is pressed, and the code goes when the mode is put on: the focus stays in the window. On the code a
      // screen reader says what has come
      else if (this.qrBehind.length && document.activeElement === document.body) {
        const sheet = document.querySelector<HTMLElement>('.sheet.ex-qr');
        (sheet?.querySelector<HTMLElement>('.ex-q, .ex-ql') ?? sheet)?.focus({ preventScroll: true });
      }
    }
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
      this.qrSeen = false;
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
      const v = super.renderVals(), hid = hidden() && !this.qrSeen, code = hid ? null : this.qrCode; // the code is the link: hidden, it is not on the page at all
      v.qr = { ...v.qr, name: mask(this.qrName(this.qrOf).trim()), box: '', d: '', hd: LIKE, ...code, on: !!this.qrLink, ok: !!code, hid, long: !!this.qrLink && !hid && !code, shut: this.qrShut, see: () => { this.qrSeen = true; this.forceUpdate(); },
        copy: () => { const link = this.qrLink; void navigator.clipboard?.writeText(link).then(() => { if (link === this.qrLink) this.setState({ qrCp: true }); }, () => {}); } };
      return v;
    }
  };
}
