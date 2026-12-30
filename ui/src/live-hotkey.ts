// The hotkey that turns the VPN on and off (Settings > Connection): the combination this window remembers, and the row where
// it is chosen. Windows holds it for the shell (hotkey.rs); what a press does is live-tray.ts's.
import { invoke, isHideKey, listen } from './live-hide';
import { once } from './live-portal';
import { pref } from './live-settings';
import { isMacOS } from './updates';

type Held = 'set' | 'need' | 'busy'; // need: other programs live by such keys, so we do not take them; busy: another program has them

let kept: Held = 'set'; // what came of the remembered one, the last time Windows was asked for it
let row: any = null; // the row on the screen
let turn: Promise<unknown> = Promise.resolve(); // the shell is asked one thing at a time

// fails when the shell or its thread does: that says nothing of the keys
const ask = (keys: string) => invoke<Held>('set_hotkey', { keys });
// Windows is to hold the remembered one, or none. Asked again when the shell fails: at the start the window may be ahead of it.
// free: others are held, which go whatever comes of the remembered one
async function restore(free = false) {
  for (let tries = 0; tries < 20; tries++) {
    try { if (free) await ask(''); kept = await ask(pref.get('hotkey')); return row?.forceUpdate(); } catch { await new Promise((r) => setTimeout(r, 250)); }
  }
}
// The chosen keys are remembered once Windows has given them. Called off meanwhile, they are given back, and the ones of before return.
function take(keys: string, wanted: () => boolean): Promise<Held | 'failed'> {
  const done = turn.then(async () => {
    const is = await ask(keys);
    if (is === 'set' && wanted()) { pref.set('hotkey', keys); kept = is; } else if (is === 'set') await restore(true);
    return is;
  }).catch(() => 'failed' as const);
  turn = done;
  return done;
}

// The main window, at its start: press() is called for each press, but not while the row waits for the keys
export function startHotkey(press: () => void) {
  void listen('mg://hotkey', () => {
    if (!row?.hkAt) { if (pref.get('hotkey')) press(); } else if (!row.hkAsked) row.hkStop(); // there it is the keys pressed: the same ones again
  });
  if (pref.get('hotkey')) turn = turn.then(() => restore());
}

export function withHotkey(Base: any): any {
  return class WithHotkey extends Base {
    hkAt: '' | 'wait' | 'mod' | 'need' | 'busy' | 'hide' = ''; // the row waits for the keys, and what it says of the last ones
    hkTried: string[] = []; // those keys, when they are not taken
    hkAsked: object | null = null; // the keys Windows is being asked for: others come after its answer. null: none, or they were called off
    componentDidMount() {
      super.componentDidMount?.();
      row = this;
      document.addEventListener('keydown', this.hkKey, true);
      document.addEventListener('click', this.hkAway, true);
      document.addEventListener('visibilitychange', this.hkHidden);
      window.addEventListener('blur', this.hkBlur);
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      row = null;
      this.hkAt = '';
      this.hkAsked = null;
      document.removeEventListener('keydown', this.hkKey, true);
      document.removeEventListener('click', this.hkAway, true);
      document.removeEventListener('visibilitychange', this.hkHidden);
      window.removeEventListener('blur', this.hkBlur);
    }
    // The buttons of the row change under the focus: it goes to the one that took the place
    hkShow(at: WithHotkey['hkAt'], focus = true) {
      this.hkAt = at;
      this.hkAsked = null;
      this.setState({}, () => { if (focus) document.querySelector<HTMLElement>(at ? '.ex-hk .lsb.ico' : '.ex-hk button')?.focus({ preventScroll: true }); });
    }
    hkStop(focus = true) { if (this.hkAt) this.hkShow('', focus); }
    hkHidden = () => { if (document.hidden) this.hkStop(false); };
    hkBlur = () => this.hkStop(false);
    hkAway = (e: Event) => { if (!(e.target as Element).closest('.ex-hk')) this.hkStop(false); };
    hkKey = async (e: KeyboardEvent) => {
      if (!this.hkAt) return;
      // Ctrl + Alt is AltGr: where the layout types a character with it, the engine says so and leaves the two out
      const { code } = e, types = e.getModifierState('AltGraph'), mods = [(e.ctrlKey || types) && 'Ctrl', (e.altKey || types) && 'Alt', e.shiftKey && 'Shift'].filter((x) => x !== false);
      // these two press the cross, which has the focus; not the one still held down since "Set"
      if (['Enter', ' '].includes(e.key) && !mods.length && !e.repeat && (e.target as Element).closest('.ex-hk button')) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (e.repeat) return;
      if (code === 'Escape') return this.hkStop();
      if (this.hkAsked || e.metaKey || /^(Control|Alt|Shift|Meta|CapsLock|Tab)/.test(code)) return;
      if (!mods.length) return this.hkShow('mod');
      // By Windows' own code of the key, which is what is registered: the letter the layout has there, the Latin one where it has
      // another script. While an input method has the key there is none (229), and its place tells. Only letters, digits and F1 to
      // F24: these are the same key in every layout and move no cursor
      const n = e.keyCode, key = n === 229 ? /^(?:Key|Digit)?([A-Z]|\d|F\d+)$/.exec(code)?.[1] : n >= 112 && n <= 135 ? 'F' + (n - 111) : /^[A-Z\d]$/.exec(String.fromCharCode(n))?.[0];
      this.hkTried = [...mods, key ?? (/^\S$/.test(e.key) ? e.key.toUpperCase() : code)];
      // "Hide personal info" has them, on or off: Windows would keep them from the window. In another layout its place has another letter
      if (isHideKey(e) || this.hkTried.join('+') === 'Ctrl+Shift+H') return this.hkShow('hide');
      if (!key || types) return this.hkShow('need');
      const asked = this.hkAsked = {}, wanted = () => this.hkAsked === asked;
      const is = await take(this.hkTried.join('+'), wanted);
      if (wanted()) this.hkShow(is === 'set' || is === 'failed' ? '' : is);
    };
    hkDrop() {
      if (this.hkAt) return this.hkStop();
      pref.set('hotkey', '');
      kept = 'set';
      turn = turn.then(() => restore());
      this.hkShow('');
    }
    renderVals() {
      const v = super.renderVals(), at = this.hkAt, keys = pref.get('hotkey');
      Object.assign(v.hk, v.hk.of(at || (keys ? kept : 'none'), at ? this.hkTried : keys.split('+'), !!at), { row: !isMacOS(), go: once(() => this.hkShow('wait')), drop: once(() => this.hkDrop()) });
      return v;
    }
  };
}
