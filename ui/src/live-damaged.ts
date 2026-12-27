// What a damaged file cost (docs/ipc.md, "Damaged files"). Home says it in the place of support's request (screens/index.ts),
// one file at a time and before that request. The service finds the losses before the window is there, so it has no event
// for them: it is asked, and an old service, which does not know the question, leaves Home as it is.
import { invoke } from '@tauri-apps/api/core';
import { words } from './live-i18n';
import { once, order } from './live-portal';

type Damage = { settings: boolean; routes: string; subs: boolean };
type Kept = keyof Damage;

// draw: something here is different. One for each Home: what the service could not note is told again on the next visit
export function damage(draw: () => void) {
  let now: Partial<Damage> = {};
  const put = new Set<Kept>(); // put away on this visit, whatever the service says
  const seq = order();
  const call = (method: string, params: object = {}) => invoke<Damage>('rpc', { method, params });
  let came = false; // a list with a subscription, since the question
  const read = () => {
    const newest = seq.ask();
    came = false;
    call('damaged.get').then((d) => { if (!newest()) return; now = d; if (d.subs && came) read(); draw(); }, () => {});
  };
  const seen = (file: Kept) => {
    if (put.has(file)) return;
    put.add(file);
    const newest = seq.ask();
    // noted: a later damage of the same file is worth telling, so the file is not held back any more
    call('damaged.seen', { file }).then((d) => { now = newest() ? d : { ...now, [file]: undefined }; put.delete(file); draw(); }, () => {});
    draw();
  };
  return {
    read,
    // the list came: a subscription that was added has ended the note, and the service says so when it is asked
    listed: (n: number) => { if (n && now.subs) read(); came ||= n > 0; },
    // the message to show. subs: how many subscriptions there are, unknown before the service has said
    say(subs: number | undefined, open: (screen: string) => void, field: () => void) {
      const is = (file: Kept) => !!now[file] && !put.has(file);
      if (is('subs') && subs === undefined) return; // it goes first, so nothing is said before it is known
      const file = is('subs') && !subs ? 'subs' : is('settings') ? 'settings' : is('routes') ? 'routes' : '';
      if (!file) return;
      const w = words(), [title, why, view] = w.lost[file !== 'routes' ? file : now.routes === 'part' ? 'part' : 'all'];
      return {
        on: true, c: 'lost', title, why, view, later: w.ask.later,
        hide: once(() => seen(file)),
        // the subscriptions are not back yet: that message stays
        open: once(() => { if (file === 'subs') return field(); seen(file); open(file === 'settings' ? 'Settings' : 'Routes'); }),
      };
    },
  };
}
