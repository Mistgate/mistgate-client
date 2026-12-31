// "Move settings" in Settings > About: the rules, the DNS, the mode and the look go to another PC as a file (transfer.ts has what
// is in it, its checks and how it is put in place). The file is foreign: nothing of it is shown but the names of the groups that
// would change, how many rules they have, the DNS address and the kill switch. It is not logged and not kept.
import { invoke, mask } from './live-hide';
import { once } from './live-portal';
import { MAC } from './platform';
import { GROUPS, KILL, changes, count, fileOf, killMove, leftOut, partsOf, put, read, silent, wasOf, weaker, type Done, type Group, type Parts } from './transfer';

const rpc = <T>(method: string, params: object = {}) => invoke<T>('rpc', { method, params });

// What came of the last file, and the way back: what was there, for every group that was sent and not refused, since the first
// file that is not put back yet. It outlives the page, for a new language loads it anew, but not the app. out: 'going' the groups
// are being put in place, 'lost' the service did not answer and may have done it, 'stuck' it could not be put back; done, failed:
// of the last file; tell: a window that the person has not closed yet; down: it says that the service is silent; ask: "Always"
// waits for their answer; undoing: they are being put back.
type Kept = { was: Partial<Parts>; groups: Group[]; out: '' | 'going' | 'done' | 'part' | 'lost' | 'stuck' | 'back'; done: Group[]; failed: Group[]; tell: '' | 'part' | 'none'; down: boolean; ask: boolean; undoing: boolean };
const NOTHING: Kept = { was: {}, groups: [], out: '', done: [], failed: [], tell: '', down: false, ask: false, undoing: false };
let kept: Kept = NOTHING;
try { kept = { ...NOTHING, ...JSON.parse(sessionStorage.getItem('mg.move') ?? '{}') }; } catch { /* nothing is kept */ }
// the page went away in the middle: what was there can still be put back, and what is back already is the person's
if (kept.undoing) kept = kept.groups.length ? { ...kept, out: 'stuck', tell: '', ask: false, undoing: false } : { ...NOTHING, out: 'back' };
if (kept.out === 'going') kept.out = 'part';
let going = false; // one change at a time, whatever screen is open
const seen = new Set<() => void>();
const draw = () => seen.forEach((f) => f());
function write(next: Partial<Kept>) {
  kept = { ...kept, ...next };
  try { sessionStorage.setItem('mg.move', JSON.stringify(kept)); } catch { /* it lasts as long as the page */ }
}
function keep(next: Partial<Kept>) {
  write(next);
  draw();
}
const only = (parts: Partial<Parts>, groups: Group[]): Partial<Parts> => Object.fromEntries(groups.map((g) => [g, parts[g]]));
const without = (g: Group) => { const groups = kept.groups.filter((x) => x !== g); return { groups, was: only(kept.was, groups) }; };

type Win = '' | 'pick' | 'bad' | 'newer' | 'same' | 'part' | 'none' | 'ask';

export function withTransfer(Base: any): any {
  return class WithTransfer extends Base {
    mvWin: Win = '';
    mvFile: Partial<Parts> = {};
    mvNow: Parts | null = null; // the settings that the sheet compares the file with
    mvGroups: Group[] = [];
    mvOff: Partial<Record<Group, boolean>> = {};
    mvGone = 0; // programs of the file that are not on this PC
    declare mvLeft?: ReturnType<typeof leftOut>; // on a Mac: what of the file is not moved
    mvErr: '' | 'file' | 'down' = ''; // why it was not saved
    mvBusy = false; // Windows' own dialog is open, or its answer is being read
    mvAsk = 0; // an answer to a press before this one is late
    mvSure = false;
    mvShown: Win = '';
    mvBehind: HTMLElement[] = [];
    mvLook(): Parts['look'] { return { theme: 'dark', lang: 'en' }; }
    mvWear(_look: Parts['look']) { /* a new language loads the page anew */ }
    mvDraw = () => this.setState({});
    async mvRead() {
      const [s, r] = await Promise.all([rpc<any>('settings.get'), rpc<any>('routes.get')]);
      return partsOf(s, r.rules, this.mvLook());
    }
    mvHere() { return (this.state?.sec || this.props.section) === 'about'; }
    mvOpen(): Win { return this.mvHere() ? this.mvWin || kept.tell || (kept.ask ? 'ask' : '') : ''; }
    componentDidMount() {
      super.componentDidMount?.();
      seen.add(this.mvDraw);
      document.addEventListener('keydown', this.mvKey, true);
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      seen.delete(this.mvDraw);
      document.removeEventListener('keydown', this.mvKey, true);
      this.mvLeave();
    }
    componentDidUpdate(...a: unknown[]) {
      super.componentDidUpdate?.(...a);
      if (!this.mvHere() && this.mvLeave()) return this.mvDraw();
      const open = this.mvOpen(), was = this.mvShown;
      if (open === was) return;
      this.mvShown = open;
      for (const x of this.mvBehind) x.inert = false;
      this.mvBehind = [];
      if (open) {
        // the keyboard and the screen reader stay in the window while it is open
        const sheet = document.querySelector<HTMLElement>('.sheet.ex-mv, .sheet.conf');
        this.mvBehind = [...(sheet?.parentElement?.children ?? [])].filter((x): x is HTMLElement => x instanceof HTMLElement && !x.inert && x !== sheet && !x.matches('.scrim'));
        for (const x of this.mvBehind) x.inert = true;
        sheet?.focus();
      } else this.mvBack();
    }
    // the focus goes to the button that opens the file; it is gone with its section when another one is opened
    mvBack() { (document.getElementById('mv-load') ?? document.querySelector<HTMLElement>('.sx-ni[aria-current="page"]'))?.focus({ preventScroll: true }); }
    // another section or screen: what was open is dropped, and what then comes opens nothing. Whether something was
    mvLeave() {
      this.mvAsk++;
      if (!going && kept.out === 'back') keep({ out: '' });
      const was = !!this.mvWin || !!this.mvErr;
      this.mvWin = '';
      this.mvErr = '';
      this.mvFile = {};
      return was;
    }
    mvKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.isComposing || !this.mvOpen()) return;
      e.stopImmediatePropagation();
      this.mvShut();
    };
    mvShut = () => {
      if (going || this.mvSure) return; // what is begun is not stopped half-way
      if (this.mvWin) { this.mvWin = ''; this.mvFile = {}; this.mvDraw(); } else if (kept.tell) keep({ tell: '' }); else keep({ ask: false });
    };
    mvPress() {
      if (going || this.mvBusy) return 0;
      this.mvBusy = true;
      this.mvErr = '';
      this.mvWin = '';
      this.mvDraw();
      return ++this.mvAsk;
    }
    mvSave = async () => {
      const mine = this.mvPress();
      if (!mine) return;
      try { await invoke('save_settings_file', { text: fileOf(await this.mvRead(), MAC) }); } catch (e) { if (mine === this.mvAsk) this.mvErr = silent(e) ? 'down' : 'file'; }
      this.mvBusy = false;
      this.mvDraw();
    };
    mvLoad = async () => {
      const mine = this.mvPress();
      if (!mine) return;
      try {
        const text = await invoke<string | null>('open_settings_file');
        if (text === null || mine !== this.mvAsk) return;
        const file = read(text, MAC);
        if (file.is !== 'ok') { this.mvWin = file.is; return; }
        const now = await this.mvRead(), groups = changes(now, file.parts);
        const gone = groups.includes('apps') ? await invoke<number>('missing_programs', { paths: [...file.parts.apps!.direct, ...file.parts.apps!.vpn] }).catch(() => 0) : 0;
        if (mine !== this.mvAsk) return;
        this.mvWin = groups.length ? 'pick' : 'same';
        if (MAC) {
          this.mvLeft = leftOut(text);
          // "the same as now" would not be true of them: the sheet says what is not moved, with nothing to apply
          if (this.mvLeft.kill || this.mvLeft.apps) this.mvWin = 'pick';
        }
        Object.assign(this, { mvFile: file.parts, mvNow: now, mvGroups: groups, mvOff: {}, mvGone: gone || 0 });
      } catch (e) { if (mine === this.mvAsk) keep({ tell: 'none', down: silent(e) }); } finally {
        this.mvBusy = false;
        this.mvDraw();
      }
    };
    // It ends whatever screen is open by then: the settings have changed, and that is said at the next look
    mvApply = async () => {
      const file = this.mvFile, groups = this.mvGroups.filter((g) => !this.mvOff[g]), before = kept;
      if (going || this.mvWin !== 'pick' || !groups.length) return;
      going = true;
      draw();
      let out: Done = { done: [], failed: groups, lost: [], down: false, ask: false }, look = null as Parts['look'] | null;
      try {
        const now = await this.mvRead(); // as it is at the press: it may have changed since the sheet was opened
        // the kill switch was made stronger meanwhile: the sheet has not said that the file makes it weaker, and says it first
        const move = groups.includes('mode') ? killMove(now, file) : null;
        if (weaker(move) && now.mode.kill_switch !== this.mvNow?.mode.kill_switch) {
          this.mvNow = now;
          going = false;
          return draw();
        }
        keep({ ...NOTHING, was: before.was, groups: before.groups, out: 'going' });
        // each is kept as it is about to be sent, and no more when it is refused: when the page goes away in the middle, the others are the person's
        out = await put(file, groups, now.mode.kill_switch, rpc, (x) => { look = x; }, false, (g, is) => {
          if (is === 'sent') keep({ was: wasOf(now, file, g, kept.was), groups: GROUPS.filter((x) => x === g || kept.groups.includes(x)) });
          else if (is === 'refused') keep(before.groups.includes(g) ? { was: { ...kept.was, [g]: before.was[g] } } : without(g));
        });
      } catch (e) { out.down = silent(e); /* the settings could not be read: nothing was changed */ }
      going = false;
      this.mvWin = '';
      this.mvFile = {};
      const part = out.failed.length > 0, sent = GROUPS.filter((g) => before.groups.includes(g) || out.done.includes(g) || out.lost.includes(g));
      const back = { was: only(kept.was, sent), groups: sent, done: out.done, failed: out.failed, down: out.down, ask: out.ask };
      if (out.done.length) keep({ ...back, out: part ? 'part' : 'done', tell: part ? 'part' : '' });
      else keep(out.lost.length ? { ...back, out: before.groups.length ? before.out : 'lost', tell: 'none' } : { ...before, tell: 'none', down: out.down });
      if (look) this.mvWear(look); // after all is kept: it may load the page anew
    };
    mvUndo = async () => {
      if (going || !kept.groups.length) return;
      going = true;
      let look = null as Parts['look'] | null;
      // written, and not shown until the end: when the page goes away in the middle, what is back is not put back again
      const { was, groups } = kept;
      write({ undoing: true });
      const { failed } = await put(was, groups, 'always', rpc, (x) => { look = x; }, true, (g, is) => { if (is === 'done') write(without(g)); });
      going = false;
      // the button stays for those that are not back yet: the others may be changed by the person since
      if (failed.length) keep({ out: 'stuck', tell: '', ask: false, undoing: false });
      else {
        const here = document.activeElement?.closest('.ex-ok');
        keep({ ...NOTHING, out: 'back' });
        if (here) this.setState({}, () => this.mvBack()); // the button is gone with the way back
      }
      if (look) this.mvWear(look);
    };
    // "Always" of the file, after its question. A refusal leaves the question on the screen
    mvYes = () => {
      if (this.mvSure) return;
      this.mvSure = true;
      void rpc('settings.set', { kill_switch: 'always' }).then((s) => { this.mvSure = false; this.apply?.(s); keep({ ask: false }); }, () => { this.mvSure = false; });
    };
    renderVals() {
      const v = super.renderVals(), { row, res, W } = v.mv, open = this.mvOpen(), file = this.mvFile;
      const kill = this.mvNow && killMove(this.mvNow, file), right = (g: Group) => (g === 'dns' ? (file.dns === 'auto' ? '' : mask((file.dns ?? '').split(',').map((x) => x.trim()).join('\n'))) : String(count(file, g) ?? ''));
      Object.assign(v.mv, {
        pick: open === 'pick', bad: open === 'bad', newer: open === 'newer', same: open === 'same', none: open === 'none', part: open === 'part', ask: open === 'ask',
        er: !!this.mvErr, erT: this.mvErr === 'down' ? W.erDown : W.er, down: kept.down, busy: going ? 'busy' : '', save: this.mvSave, load: this.mvLoad, apply: once(this.mvApply), undo: this.mvUndo, shut: this.mvShut,
        note: { '': '', going: '', done: W.done, part: W.part, lost: W.none, stuck: W.stuck, back: W.undone }[kept.out], noteC: ['part', 'lost', 'stuck'].includes(kept.out) ? 'some' : '', back: kept.groups.length > 0,
        groups: open === 'pick' ? this.mvGroups.map((g) => row(GROUPS.indexOf(g), !!this.mvOff[g], right(g), g === 'mode' && kill ? kill.map((k) => KILL.indexOf(k)) : null, () => { if (going) return; this.mvOff = { ...this.mvOff, [g]: !this.mvOff[g] }; this.mvDraw(); }))
          : open === 'part' ? GROUPS.filter((g) => kept.done.includes(g) || kept.failed.includes(g)).map((g) => res(GROUPS.indexOf(g), !kept.failed.includes(g))) : [],
        apps: open === 'pick' && this.mvGone > 0 && !this.mvOff.apps ? W.apps(this.mvGone) : '', dis: open === 'pick' && this.mvGroups.every((g) => this.mvOff[g]),
        upd: () => { this.mvWin = ''; this.setState({ sec: 'upd', lo: false }); }, // where "New" of the side list leads
      });
      if (MAC) Object.assign(v.mv, { noKs: open === 'pick' && this.mvLeft?.kill, noApps: open === 'pick' && this.mvLeft?.apps });
      if (open === 'ask') Object.assign(v, { ksAsk: true, ksNo: this.mvShut, ksYes: this.mvYes });
      return v;
    }
  };
}
