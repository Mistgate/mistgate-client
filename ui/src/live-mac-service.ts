// What a Mac's window shows of its background service (mac-service.ts): the card in the middle of Home, the strip in Home's
// title bar, and the removal in Settings > About with its window. The markup is in screens/mac.ts, the words in
// mac/service-words.ts, the looks in mac/shell.css. Nothing of it is in a build for Windows.
import { ENGLISH_FOR_NOW, SERVICE_WORDS, type ServiceWords } from '../mac/service-words';
import { DCLogic, register } from './dc';
import { DOWNLOAD } from './links';
import { invoke } from './live-hide';
import { once } from './live-portal';
import { askRemoval, closeRemoval, erases, hinted, onMacService, openMacSettings, press, remove, removeAgain, removalNow, setErase, stepNow, whyNow, type Why } from './mac-service';
export { startMacService } from './mac-service';
import type { Lang } from './screens';
import { removalWindow } from './screens/mac';

const speech = (): Lang => { const lang = document.documentElement.lang as Lang; return SERVICE_WORDS[lang] && !ENGLISH_FOR_NOW.includes(lang) ? lang : 'en'; };
const say = (): ServiceWords => SERVICE_WORDS[speech()]!;
// English words in a page of another language: read out in English, and written from the left
const tongue = () => ({ lg: speech() });

type Button = { t: string; c: string; busy: string; go?: () => void; to?: string };
const B = (t: string, go: () => void, c = ''): Button => ({ t, go: once(go), c, busy: 'false' });
const WAIT = (t: string, c = 'busy'): Button => ({ t, go: () => {}, c, busy: 'true' });
const quit = () => void invoke('quit_now').catch(() => {});

type Say = { bd: string; h: string; p: string; x?: string; b: Button[]; n?: string; n2?: string; bad?: boolean };
// what each reason says, by how far its button has got
function text(why: Why): Say & { kind: 'logo' | 'move' | 'map' | 'strip' } {
  const w = say(), step = stepNow(), again = () => B(w.again, press), get: Button = { t: w.get, to: DOWNLOAD, c: '', busy: 'false' };
  // a reason whose button asks macOS for the rights: before the press and while macOS asks, then what came of it
  const steps = ([h, p, go]: string[], glyph: string, asks: string, deny: string[], fail: Say, n2 = ''): Say => step === 'deny' ? { bd: 'lock', h: deny[0], p: deny[1], b: [again()], bad: true }
    : step === 'fail' ? { ...fail, bad: true }
      : { bd: step === 'ask' ? asks : glyph, h, p, b: [step === 'ask' ? WAIT(w.ask) : B(go, press)], n: w.note + (n2 && '.'), n2: n2 && ` ${n2}` };
  const failed: Say = { bd: 'xmark', h: w.downFail, p: w.retry, b: [again(), { ...get, c: 'ghost' }] };
  switch (why) {
    case 'absent': return { kind: 'logo', ...steps(w.absent, 'download', 'lock', w.absentDeny, { ...failed, h: w.absentFail }) };
    // its red mark is there from the start: this is what came of an installation
    case 'old': return { kind: 'logo', ...steps(w.old, 'xmark', 'lock', w.removeDeny, { bd: 'xmark', h: w.kept[0], p: w.kept[1], b: [again()] }), ...(step === 'part' ? { bd: 'warning-triangle', h: w.part[0], p: w.part[1], b: [again()], n: '' } : {}), ...(step === 'ask' ? {} : { bad: true }) };
    case 'macos': return { kind: 'logo', bd: 'cloud-download', h: w.macos[0], p: w.macos[1], b: [get] };
    case 'place': case 'home': return { kind: 'move', bd: '', h: w.place[0], p: w.place[1], x: why === 'home' ? w.home : '', b: [B(w.quit, quit)] };
    case 'off': return { kind: 'map', bd: 'prohibition', h: w.off[0], p: w.off[1], x: step === 'fail' ? w.offSelf : '', b: [B(w.settings, openMacSettings)] };
    case 'macos-down': return { kind: 'map', bd: 'cloud-download', h: w.down[0], p: w.macosDown, b: [get] };
    case 'account': return { kind: 'map', ...steps(w.account, 'user', 'shield-check', [w.account[0], w.accountDeny], { bd: 'xmark', h: w.accountFail, p: w.retry, b: [again()] }, w.accountDrop) };
    case 'list': return { kind: 'map', bd: 'list', h: w.list[0], p: w.list[1], b: [], n: w.note }; // its button leads to Settings: macVals
    case 'outdated': return { kind: 'strip', ...steps(w.outdated, 'cloud-download', 'lock', w.outdatedDeny, { bd: 'xmark', h: w.outdatedFail, p: w.retry, b: [again()] }) };
    case 'macos-on': return { kind: 'strip', bd: 'cloud-download', h: w.macosOn[0], p: w.macosOn[1], b: [get] };
    default: return { kind: 'map', ...steps(w.down, 'wrench', 'shield-check', [w.down[0], w.downDeny], failed) };
  }
}

const STRIPS: Why[] = ['outdated', 'macos-on'];
// the card is there: nothing on Home can be done before it is dealt with
const carded = (why: Why | null) => !!why && !STRIPS.includes(why);
const FIRST: Why[] = ['absent', 'macos', 'place', 'home']; // Mistgate was not set up yet, or is not in its place
// No service to ask. The window does not know then whether there are subscriptions (they stay after a removal), and cannot add
// one: both are the service's (subs.list, subs.add). The boards say "No subscription" here; the window says nothing of it
const UNKNOWN: Why[] = [...FIRST, 'old'];

// ---- Home, over the one of the service (live.ts)
export function macHome(Base: any): any {
  return class extends Base {
    macOff = () => {};
    componentDidMount() { super.componentDidMount?.(); this.macOff = onMacService(() => this.forceUpdate()); }
    componentWillUnmount() { super.componentWillUnmount?.(); this.macOff(); }
    toggle() { if (!carded(whyNow())) super.toggle(); }
    renderVals() {
      const why = whyNow(), real = this.state, list = this.subsList, blank = !!why && UNKNOWN.includes(why);
      // the card takes the place of whatever the last status said. The service is stopped and started by its update: that it does
      // not answer meanwhile is no failure
      const as = carded(why) ? { phase: 'off', cs: 'svc', ...(blank ? { si: 0 } : {}) }
        : why === 'outdated' && stepNow() === 'ask' && real?.cs === 'svc' ? { phase: 'off', cs: '' } : null;
      if (as) this.state = { ...real, ...as };
      let v: any;
      if (blank) this.subsList = null;
      try { v = super.renderVals(); } finally { this.state = real; this.subsList = list; }
      v.mac = {};
      if (why) this.macVals(v, why);
      return v;
    }
    macVals(v: any, why: Why) {
      const { kind, ...x } = text(why), strip = kind === 'strip';
      if (why === 'list') x.b = [B(say().list[2], () => { askRemoval(true); try { sessionStorage.setItem('mg.sec', 'about'); } catch { /* the window of the question opens over any section */ } this.context('Settings'); })];
      v.mac = {
        ...tongue(), w: say(), card: !strip, strip, logo: kind === 'logo', move: kind === 'move', map: kind === 'map',
        bd: x.bd, bdC: x.bad ? 'bad' : '', stC: x.bad ? 'bad' : '', h: x.h, p: x.p, x: x.x ?? '', b: x.b, has: x.b.length > 0, bC: x.b.length > 1 ? '' : 'one', n: x.n ?? '', n2: x.n2 ?? '',
        nC: stepNow() === 'ask' ? 'mc-no' : '', // macOS asks already: its place stays
      };
      if (strip) v.bn = { on: false }; // one at a time in the title bar
      else Object.assign(v, { isNone: false, notNone: false, fl: { ...v.fl, on: false, off: false, bar: false }, csCls: 's-blk' });
    }
  };
}

// ---- Settings > About
export function macSettings(Base: any): any {
  register('MacRemoval', removal(), removalWindow());
  return class extends Base {
    macOff = () => {};
    componentDidMount() { super.componentDidMount?.(); this.macOff = onMacService(() => this.forceUpdate()); }
    componentWillUnmount() { super.componentWillUnmount?.(); this.macOff(); closeRemoval(); }
    renderVals() {
      const v = super.renderVals(), why = whyNow(), w = say();
      const none = why === null || FIRST.includes(why) || why === 'macos-down'; // nothing is known of it, or nothing can be removed from here
      const newer = why === 'macos-on', [rowT, rowS, rowB] = newer ? [...w.macosOn, ''] : w.row;
      v.mac = { ...tongue(), row: !none, get: newer ? DOWNLOAD : '', w, rowI: newer ? 'cloud-download' : 'bin', rowT, rowS, rowB, ask: once(() => askRemoval()), sheet: !!removalNow() };
      return v;
    }
  };
}

// The window of the removal. It is made when it is wanted: a class at the top of the file would stay in a build for Windows
const removal = () => class MacRemoval extends DCLogic {
  off = () => {};
  behind: HTMLElement[] = [];
  was = '';
  sheet() { return document.querySelector<HTMLElement>('.sheet.mc-rs'); }
  componentDidMount() {
    this.off = onMacService(() => this.forceUpdate());
    // the keyboard and the screen reader stay in the window while it is open
    const sheet = this.sheet();
    this.behind = [...(sheet?.parentElement?.children ?? [])].filter((x): x is HTMLElement => x instanceof HTMLElement && !x.inert && x !== sheet && !x.matches('.scrim'));
    for (const x of this.behind) x.inert = true;
    sheet?.focus();
    document.addEventListener('keydown', this.onKey, true);
  }
  // the button that was pressed goes away with its row
  componentDidUpdate() { const now = removalNow(); if (now !== this.was) { this.was = now; if (now) this.sheet()?.focus(); } }
  componentWillUnmount() {
    this.off();
    document.removeEventListener('keydown', this.onKey, true);
    for (const x of this.behind) x.inert = false;
    setTimeout(() => (document.querySelector<HTMLElement>('.mc-rm .lsb') ?? document.querySelector<HTMLElement>('.sx-ni[aria-current="page"]'))?.focus({ preventScroll: true }));
  }
  // Esc is "Cancel", where that is there
  onKey = (e: KeyboardEvent) => {
    if (e.key !== 'Escape' || e.isComposing) return;
    e.stopImmediatePropagation();
    if (removalNow() !== 'done') closeRemoval();
  };
  // what is next is on Home: the card of the installation
  remove = async () => { await remove(); if (hinted() && !removalNow() && whyNow() === 'absent') this.context('Main'); };
  install = () => { closeRemoval(); this.context('Main'); void press(); };
  renderVals() {
    const w = say(), now = removalNow(), erase = erases(), asked: [string, string] = [w.question[0], erase ? w.questionErase[0] : w.question[1]];
    const cancel = B(w.cancel, closeRemoval, 'lsb'), again = [cancel, B(w.again, removeAgain, 'addb')];
    const all: Record<string, [glyph: string, tone: string, said: string[], buttons: Button[]]> = {
      wait: ['lock', '', asked, [WAIT(w.ask, 'lsb busy')]],
      deny: ['lock', 'ex-am', w.removeDeny, again],
      fail: ['xmark', 'ex-am', w.kept, again],
      done: ['check-circle', 'ex-ne', ...(hinted() ? [[w.removed[0], w.removedList], [B(w.absent[2], this.install, 'addb')]] : [w.removed, [B(w.quit, quit, 'addb')]]) as [string[], Button[]]],
      part: ['warning-triangle', 'ex-am', w.part, again],
      data: ['hard-drive', 'ex-am', w.data, again],
    };
    const [bd, icC, [h, p], b] = all[now] ?? ['bin', '', asked, [cancel, B(erase ? w.questionErase[1] : w.question[2], this.remove, 'addb danger')]];
    return { ...tongue(), w, bd, icC, h, p, b, bC: b.length > 1 ? '' : 'one', ask: now === 'question', hint: now === 'question' && hinted(), ck: erase, ckC: erase ? 'on' : '', tick: (e: { target: HTMLInputElement }) => setErase(e.target.checked) };
  }
};
