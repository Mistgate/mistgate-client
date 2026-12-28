// The hotkey that turns the VPN on and off (Settings > Connection): the combination this window remembers, and the row where
// it is chosen. Windows holds it for the shell (hotkey.rs); what a press does is live-tray.ts's.
import { invoke } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import { once } from './live-portal';
import { pref } from './live-settings';
import { isMacOS } from './updates';

type Held = 'set' | 'need' | 'busy'; // need: other programs live by such keys, so we do not take them; busy: another program has them

const hold = (keys: string) => invoke<Held>('set_hotkey', { keys }).then((is) => (is === 'set' || is === 'need' ? is : 'busy'), () => 'busy' as const);
let kept: Held = 'set'; // what came of the remembered one at the start
let row: any = null; // the row on the screen

// The main window, at its start: press() is called for each press, but not while the row waits for the keys
export function startHotkey(press: () => void) {
  void listen('mg://hotkey', () => { if (row?.hkAt) row.hkStop(); else press(); }); // there it is the keys pressed: the same ones again
  const keys = pref.get('hotkey');
  if (keys) void hold(keys).then((is) => { kept = is; row?.forceUpdate(); });
}

export function withHotkey(Base: any): any {
  return class WithHotkey extends Base {
    hkAt: '' | 'wait' | 'mod' | 'need' | 'busy' = ''; // the row waits for the keys, and what it says of the last ones
    hkTried: string[] = []; // those keys, when they are not taken
    hkAsks = false; // Windows is being asked: other keys come after its answer
    componentDidMount() {
      super.componentDidMount?.();
      row = this;
      document.addEventListener('keydown', this.hkKey, true);
      document.addEventListener('click', this.hkAway, true);
      document.addEventListener('visibilitychange', this.hkHidden);
    }
    componentWillUnmount() {
      super.componentWillUnmount?.();
      row = null;
      this.hkAt = '';
      document.removeEventListener('keydown', this.hkKey, true);
      document.removeEventListener('click', this.hkAway, true);
      document.removeEventListener('visibilitychange', this.hkHidden);
    }
    // The buttons of the row change under the focus: it goes to the one that took the place
    hkShow(at: WithHotkey['hkAt'], focus = true) {
      this.hkAt = at;
      this.setState({}, () => { if (focus) document.querySelector<HTMLElement>(at ? '.ex-hk .lsb.ico' : '.ex-hk button')?.focus({ preventScroll: true }); });
    }
    hkStop(focus = true) { if (this.hkAt) this.hkShow('', focus); }
    hkHidden = () => { if (document.hidden) this.hkStop(false); };
    hkAway = (e: Event) => { if (!(e.target as Element).closest('.ex-hk')) this.hkStop(false); };
    hkKey = async (e: KeyboardEvent) => {
      if (!this.hkAt) return;
      // Ctrl + Alt is AltGr: where the layout types a character with it, the engine says so and leaves the two out
      const { code } = e, types = e.getModifierState('AltGraph'), mods = [(e.ctrlKey || types) && 'Ctrl', (e.altKey || types) && 'Alt', e.shiftKey && 'Shift'].filter((x) => x !== false);
      // these two press the cross, which has the focus; not the one still held down since "Set"
      if (['Enter', ' '].includes(e.key) && !mods.length && !e.repeat && (e.target as Element).closest('.ex-hk button')) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (e.repeat || this.hkAsks) return;
      if (code === 'Escape') return this.hkStop();
      if (e.metaKey || /^(Control|Alt|Shift|Meta|CapsLock|Tab)/.test(code)) return;
      if (!mods.length) return this.hkShow('mod');
      // by the key's place, whatever the layout. Only what is the same key in every layout and moves no cursor
      const key = /^(?:Key|Digit)?([A-Z]|\d|F\d+)$/.exec(code)?.[1];
      this.hkTried = [...mods, key ?? (/^\S$/.test(e.key) ? e.key.toUpperCase() : code)];
      if (!key || types) return this.hkShow('need');
      this.hkAsks = true;
      const keys = this.hkTried.join('+'), is = await hold(keys);
      this.hkAsks = false;
      const waits = !!this.hkAt; // not when the person has gone on meanwhile
      if (is === 'set') { pref.set('hotkey', keys); kept = is; this.hkShow('', waits); } else if (waits) this.hkShow(is);
    };
    hkDrop() {
      if (this.hkAt) return this.hkStop();
      pref.set('hotkey', '');
      kept = 'set';
      void hold('');
      this.hkShow('');
    }
    renderVals() {
      const v = super.renderVals(), at = this.hkAt, keys = pref.get('hotkey');
      Object.assign(v.hk, v.hk.of(at || (keys ? kept : 'none'), at ? this.hkTried : keys.split('+'), !!at), { row: !isMacOS(), go: once(() => this.hkShow('wait')), drop: once(() => this.hkDrop()) });
      return v;
    }
  };
}
