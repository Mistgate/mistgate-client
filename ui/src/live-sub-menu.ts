// A subscription's menu on Home: "Update now", "Rename" and "Copy link". Each is for the subscription whose menu it is, by its id:
// names repeat, and the list may come anew at any moment. The link is personal: from here it goes to the clipboard alone, and
// live-hide.ts remembers it in memory, as in live-qr.ts.
import type { Sub } from './live';
import { hidden, invoke } from './live-hide';
import { once } from './live-portal';

// The updates of this session, by subscription: one that runs outlives the screen, as the latency numbers do. How it ended is
// the service's code, or '', and stays until the list is closed; at: the copy it had, for a refusal is over when a newer one comes.
type Update = { on: boolean; err: string; at?: number };
const UPDATES = new Map<string, Update>();
let redraw = () => {}, listed = () => false; // the list is open
export const updateOf = (id?: string) => UPDATES.get(id ?? '');

type Ren = { id: string; was: string; t: string; busy: boolean; bad: boolean };
const rpc = <T>(method: string, params: object) => invoke<T>('rpc', { method, params });
const focus = (el?: HTMLElement | null) => el?.focus();
const nameField = () => document.querySelector<HTMLInputElement>('.so-ren input');
const composing = (e: KeyboardEvent) => e.isComposing || e.keyCode === 229; // the key is the input method's

export function withSubMenu(Base: any): any {
  return class WithSubMenu extends Base {
    componentDidMount() {
      super.componentDidMount?.();
      redraw = () => this.forceUpdate();
      listed = () => !!this.st().subsPop;
      document.addEventListener('keydown', this.smKey, true);
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      document.removeEventListener('keydown', this.smKey, true);
      clearTimeout(this.cpLate);
      this.cpAsk++;
      listed = () => false;
    }
    componentDidUpdate(a: unknown, was?: { subsPop?: boolean; mFor?: string }, ...rest: unknown[]) {
      super.componentDidUpdate?.(a, was, ...rest);
      const { subsPop, mFor, ren } = this.st(), lost = (id?: string) => !!id && !this.smSub(id);
      if (was?.subsPop && (!subsPop || was.mFor !== mFor)) this.cpAsk++; // the menu was closed: a link that comes for it is late
      if (was?.subsPop && !subsPop) for (const [id, u] of UPDATES) if (!u.on) UPDATES.delete(id);
      // the list was closed, or came without the subscription: what was open for it goes, and the focus is not left nowhere
      // and a name is not typed while names are hidden
      if (ren && (!subsPop || hidden()) || lost(ren?.id) || lost(mFor)) this.setState({ mFor: undefined, ren: undefined }, () => { if (subsPop && document.activeElement === document.body) focus(document.querySelector<HTMLElement>('.subsel')); });
    }
    smSub(id: string) { return (this.subsList as Sub[] | null)?.find((u) => u.id === id); }
    // the menu of this subscription is open, and it has a link
    smOpen(id: string) { const { subsPop, mFor } = this.st(); return !!subsPop && mFor === id && this.smSub(id)?.kind === 'url'; }
    // back to the button that opens the menu of this subscription
    smBack(id: string) { focus(document.querySelectorAll<HTMLElement>('.subpop .so-more')[((this.subsList ?? []) as Sub[]).findIndex((u) => u.id === id)]); }

    // Whether the panel gave it. A refusal is said on the subscription's card, and in the list for the one whose menu asked.
    async refresh(asked?: string): Promise<boolean> {
      const id: string | undefined = asked ?? this.sub()?.id;
      if (!id || updateOf(id)?.on) return false;
      const at = this.smSub(id)?.updated_unix;
      UPDATES.set(id, { on: true, err: '' });
      redraw();
      // the button turns for a moment even when the panel answers at once
      const [err] = await Promise.all([rpc<Sub>('subs.refresh', { id }).then((u) => u.error, (e) => e?.code || 'error'), new Promise((done) => setTimeout(done, 800))]);
      if (asked && listed()) UPDATES.set(id, { on: false, err, at }); else UPDATES.delete(id);
      redraw();
      return !err;
    }

    cpAsk = 0; // an answer to a press before this one is late
    cpLate: ReturnType<typeof setTimeout> | undefined;
    async cpGo(id: string) {
      const mine = ++this.cpAsk, still = () => mine === this.cpAsk && this.smOpen(id);
      this.setState({ cp: undefined });
      try {
        const { url } = await rpc<{ url: string }>('subs.link', { id });
        if (!url || !still()) return; // the clipboard may have something else by now
        await navigator.clipboard.writeText(url);
        if (!still()) return;
        this.setState({ cp: id });
        clearTimeout(this.cpLate);
        this.cpLate = setTimeout(() => this.setState({ cp: undefined }), 2000);
      } catch { /* the item is there to press again */ }
    }

    rnGo(u: Sub) {
      if (hidden()) return; // the item says why
      this.setState({ mFor: undefined, ren: { id: u.id, was: u.name, t: u.name, busy: false, bad: false } }, () => { focus(nameField()); nameField()?.select(); });
    }
    rnShut() {
      const id = this.st().ren?.id;
      this.setState({ ren: undefined }, () => this.smBack(id));
    }
    rnSave() {
      const r: Ren | undefined = this.st().ren, name = r?.t.trim();
      if (!r || r.busy) return;
      if (name === r.was.trim()) return this.rnShut();
      const asked = { ...r, busy: true, bad: false }, had = this.smSub(r.id)?.name, still = () => this.st().ren === asked;
      this.setState({ ren: asked });
      rpc<Sub>('subs.rename', { id: r.id, name }).then((u) => {
        if (!still() || this.gone) return; // the event about the list has the name too
        this.applySubs(this.subsList.map((x: Sub) => (x.id === u.id && x.name === had ? { ...x, name: u.name } : x)));
        this.rnShut();
      }).catch(() => { if (still()) this.setState({ ren: { ...asked, busy: false, bad: true } }, () => focus(nameField())); });
    }

    smKey = (e: KeyboardEvent) => {
      const { subsPop, mFor, ren } = this.st();
      if (!subsPop || !mFor && !ren) return;
      if (e.key === 'Escape') {
        e.stopImmediatePropagation(); // the list stays
        if (composing(e)) return;
        if (ren) this.rnShut(); else this.setState({ mFor: undefined }, () => this.smBack(mFor));
      } else if (ren) {
        if (e.key !== 'Enter' || e.target !== nameField() || composing(e)) return;
        e.preventDefault(); // or the same press goes on to the button that gets the focus
        if (!e.repeat) this.rnSave();
      } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        const all = [...document.querySelectorAll<HTMLElement>('.somenu [role=menuitem]')], i = all.indexOf(document.activeElement as HTMLElement);
        focus(e.key === 'ArrowDown' ? all[(i + 1) % all.length] : all.at(Math.max(i, 0) - 1));
      }
    };

    // what the menu and the row of this subscription show; said: the words for a code
    smVals(u: Sub, said: (err: string) => string, done: string) {
      const { mFor, ren, cp } = this.st(), up = updateOf(u.id), err = u.error || (up?.at === u.updated_unix ? up.err : ''), rf = !!up?.on;
      const say = rf ? '' : err ? said(err) : up ? done : '';
      return {
        mOpen: mFor === u.id, menu: () => this.setState({ mFor: mFor === u.id ? undefined : u.id, ren: undefined, cp: undefined }),
        rf, rfC: rf ? 'busy' : '', rfGo: () => void this.refresh(u.id), say, sayC: !say ? '' : err ? 'say bad' : 'say', sayNo: !rf && !say,
        cp: cp === u.id, cpNo: cp !== u.id, cpC: cp === u.id ? 'done' : '', cpGo: () => void this.cpGo(u.id),
        rn: ren?.id === u.id && !hidden(), rnNo: ren?.id !== u.id || hidden(), rnGo: () => this.rnGo(u),
      };
    }
    renVals() {
      const r: Ren | undefined = this.st().ren;
      return { t: r?.t ?? '', busy: !!r?.busy, bad: !!r?.bad, c: r?.bad ? 'bad' : '', bc: r?.busy ? 'busy' : '', no: once(() => this.rnShut()), go: once(() => this.rnSave()),
        set: (e: { target: HTMLInputElement }) => this.setState({ ren: { ...r, t: e.target.value } }) };
    }
  };
}
