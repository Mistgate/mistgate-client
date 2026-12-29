// Support asks for diagnostics: the window that shows what goes out and sends it at the first press. The markup is the
// design's board (RuAskWin) with its words taken from live-i18n; Diagnostics opens it (screens/index.ts places it).
import { DCLogic, register } from './dc';
import { askDraft, askMark, type Ask } from './live';
import { DOT, DOTS, fill, hidden, how, invoke, mask, valueOf } from './live-hide';
import { words } from './live-i18n';
import './ask.css';

export type Line = { ts: number; lvl: string; src: string; msg: string; kv?: Record<string, string> };
// the lines the service made and keeps: exactly these are sent
export type Snap = { key: string; at: number; id: string; bytes: number; count: number; lines: Line[] };
export const SNAP_MS = 9 * 60_000; // the service keeps them for 10 minutes
// a line as it is sent; while personal things are hidden, only when it is of and how grave
export const asText = (lines: Line[]) => lines.map((l) =>
  `${new Date(l.ts).toTimeString().slice(0, 8)} ${l.lvl} ${hidden() ? DOTS : `${l.src} ${l.msg}${l.kv ? ' ' + Object.entries(l.kv).map(([k, x]) => `${k}=${x}`).join(' ') : ''}`}`).join('\n');
// why it was not sent, by the panel's or the service's code
export function whyNot(r: { code?: string; retry_s?: number }, other: string) {
  const w = words(), d = w.dbg;
  return r.retry_s ? d.wait(Math.max(1, Math.ceil(r.retry_s / 60))) : r.code === 'offline' ? d.offline : r.code === 'no_request' ? d.gone : r.code === 'debug_full' ? d.full
    : (r.code !== 'expired' && w.subErr[r.code ?? '']) || other; // a lasting reason (device removed, app off) in its own words
}

const rpc = <T>(method: string, params: object) => invoke<T>('rpc', { method, params });
const PARTS = [['system', 'cpu'], ['checks', 'shield-search'], ['log', 'journal-page']];

export type AskFor = { q: Ask; sub: string; host: string; ini: string };
type Sent = { ok: boolean; id?: string; code?: string; retry_s?: number };

class AskWin extends DCLogic<{ a: AskFor; close: () => void }> {
  state: { st: 'ask' | 'sending' | 'sent' | 'fail' | 'gone'; full: boolean; off: Record<number, boolean>; why: string; look: boolean; copied: boolean } = { st: 'ask', full: false, off: {}, why: '', look: false, copied: false };
  snap: Snap | null = null;
  line: Promise<unknown> = Promise.resolve();
  code = '';
  note = askDraft.get(this.props.a.q.id) ?? '';
  bad = ''; // why there are no lines to show
  behind: HTMLElement[] = [];
  soon = 0;

  sheet() { return document.querySelector<HTMLElement>('.sheet.aw'); }
  componentDidMount() {
    const sheet = this.sheet();
    // the keyboard and the screen reader stay in the window while it is open
    this.behind = [...(sheet?.parentElement?.children ?? [])].filter((x): x is HTMLElement => x instanceof HTMLElement && !x.inert && x !== sheet && !x.matches('.scrim'));
    for (const x of this.behind) x.inert = true;
    const box = sheet?.querySelector('textarea');
    if (box) fill(box, this.note);
    sheet?.focus();
    sheet?.addEventListener('input', this.typed);
    // the person's own words are one of the lines. Not with the lines open: they would change under the press of "Send"
    sheet?.addEventListener('change', () => { if (!this.state.full) this.fresh(); });
    document.addEventListener('keydown', this.onKey);
    this.fresh();
  }
  componentWillUnmount() {
    document.removeEventListener('keydown', this.onKey);
    clearTimeout(this.soon);
    for (const x of this.behind) x.inert = false;
    // back to what opened it; answered, that is gone: to the screen's own link
    setTimeout(() => (document.querySelector<HTMLElement>('.ak-m .addb') ?? document.querySelector<HTMLElement>('.rb.on'))?.focus());
  }
  componentDidUpdate(_: unknown, was: { st: string }) {
    const sheet = this.sheet();
    if (was.st !== this.state.st && !sheet?.contains(document.activeElement)) sheet?.focus(); // the pressed button is gone
  }
  typed = (e: Event) => {
    if (!(e.target instanceof HTMLTextAreaElement)) return;
    askDraft.set(this.props.a.q.id, this.note = valueOf(e.target));
    clearTimeout(this.soon);
    if (this.state.full) this.soon = window.setTimeout(this.fresh, 400); // the open lines keep up with the words
  };
  onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !e.isComposing) this.close(); };
  close = () => { if (this.state.st !== 'sending') this.props.close(); };

  want() {
    const { q, sub } = this.props.a;
    return { sub, parts: PARTS.filter((_, i) => !this.state.off[i]).map((p) => p[0]), note: this.note.trim().slice(0, 1000), request: q.id };
  }
  // The lines for what is ticked now. One at a time: the service keeps only the latest, and that one is sent.
  take() {
    const next = this.line.then(async () => {
      const want = this.want(), key = JSON.stringify(want);
      if (this.snap?.key === key && Date.now() - this.snap.at < SNAP_MS) return this.snap;
      if (!want.parts.length && !want.note) { // nothing to make lines of
        this.snap = null;
        this.bad = '';
        throw new Error('nothing');
      }
      try {
        const r = await rpc<Omit<Snap, 'key' | 'at'>>('debug.preview', want);
        this.bad = '';
        return (this.snap = { ...r, key, at: Date.now() });
      } catch (e) { // the old lines must not stay on the screen
        const code = (e as { code?: string } | null)?.code;
        this.snap = null;
        // "bad_params" is also the service's word for no line at all, and only the checks alone can come out empty
        this.bad = code === 'bad_params' && want.parts.join() === 'checks' && !want.note ? words().ask.unrun : whyNot({ code }, words().ask.soon);
        throw e;
      }
    });
    this.line = next.catch(() => {});
    return next;
  }
  fresh = () => void this.take().catch(() => {}).then(() => this.forceUpdate());

  send = async () => {
    if (this.state.st === 'sending') return;
    const { q } = this.props.a, { full } = this.state, seen = this.snap?.id;
    this.setState({ st: 'sending', why: '', look: false });
    let r: Sent = { ok: false };
    try {
      for (let again = false; ; again = true) {
        const { id } = await this.take();
        // with the lines open only what was on the screen goes out: others are shown first, and the next press sends them
        if (full && id !== seen) return this.setState({ st: 'ask', look: true });
        r = await rpc<Sent>('debug.send', { id });
        if (r.code !== 'expired' || again) break;
        this.snap = null; // another window's lines took their place: made once more
      }
    } catch (e) { r = { ok: false, code: (e as { code?: string } | null)?.code }; }
    if (r.ok || r.code === 'no_request') askMark('ask.done', q.id);
    this.code = r.id ?? '';
    this.setState(r.ok ? { st: 'sent' } : r.code === 'no_request' ? { st: 'gone' } : { st: 'fail', why: this.bad || whyNot(r, words().ask.soon) });
  };

  renderVals() {
    const w = words().ask, { st, full, off, copied, why, look } = this.state, { q, host, ini } = this.props.a;
    const form = st === 'ask' || st === 'sending' || st === 'fail', busy = st === 'sending', note = st === 'fail' ? '' : mask(q.note?.trim());
    const s = st === 'fail' ? why : look && full ? words().dbg.look : st === 'ask' || busy ? (note ? '' : w.why) : w.nil;
    const parts = w.parts.map(([n, sub], i) => ({
      g: PARTS[i][1], n, s: sub, c: off[i] ? '' : 'on', on: String(!off[i]),
      flip: () => { if (!busy) this.setState({ off: { ...off, [i]: !off[i] } }, this.fresh); },
    }));
    const going = parts.filter((_, i) => !off[i]);
    return {
      w, st, s, host: mask(host), ini: hidden() ? DOT : ini, form, full, busy, copied, note: form && note,
      t: st === 'sent' ? w.okT : st === 'fail' ? w.noT : st === 'gone' ? words().dbg.gone : w.title,
      brief: !full, fullX: String(full), flip: () => { if (!busy) this.setState({ full: !full }, this.fresh); },
      parts, going, none: !going.length, // nothing ticked: nothing to send
      size: this.snap ? w.size(Math.max(1, Math.round(this.snap.bytes / 1024))) : '', lines: this.snap ? asText(this.snap.lines) : this.bad, lnDir: this.snap ? 'ltr' : 'auto',
      hid: this.snap && hidden() ? how() : '', by: this.snap && hidden() ? 'aw-hf' : undefined, // the lines are dots: how to see what goes out
      ready: st === 'ask' || st === 'fail', sent: st === 'sent', gone: st === 'gone', goT: st === 'fail' ? w.again : w.send, goI: st === 'fail' ? 'refresh' : 'send-diagonal',
      send: this.send, close: this.close,
      // not now: Home does not show this request again, nobody is told, it stays on Diagnostics
      later: () => { askMark('ask.hid', q.id); this.close(); },
      code: this.code, cpC: copied ? 'done' : '', cpI: copied ? 'check-circle' : 'copy',
      copy: () => void navigator.clipboard?.writeText(this.code).then(() => this.setState({ copied: true }), () => {}),
    };
  }
}

const CHECK = '<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="m6 12.5 4 4 8-9"/></svg>';
// "mo" keeps the Persian digit pass off what is read out or sent as it is written
register('AskWin', AskWin as unknown as typeof DCLogic, `
<div class="scrim" onClick="{{close}}"></div>
<div class="sheet aw s-{{st}}" role="dialog" aria-modal="true" aria-label="{{t}}" tabindex="-1">
  <div class="aw-way">
    <span class="aw-e"><span class="aw-me" aria-hidden="true"><img src="/blob/54a817c60f33e9ba794d9eb0d9450640.svg" alt=""></span><span>{{w.you}}</span></span>
    <span class="aw-dots" aria-hidden="true">${[0, 1, 2, 3, 4, 5, 6, 7, 8].map((n) => `<i style="--n:${n}"></i>`).join('')}</span>
    <span class="aw-e"><span class="aw-to" aria-hidden="true"><span class="sav big lav">{{ini}}</span><i>${CHECK}</i></span><span class="mo" dir="ltr" title="{{host}}">{{host}}</span></span>
  </div>
  <div class="aw-h" aria-live="polite"><h2>{{t}}</h2><sc-if value="{{s}}"><p>{{s}}</p></sc-if></div>
  <sc-if value="{{note}}"><p class="aw-q" dir="auto" tabindex="0">{{note}}</p></sc-if>
  <sc-if value="{{form}}">
    <div class="aw-c">
      <sc-if value="{{brief}}"><div class="aw-g">
        <div><b class="aw-k">{{w.go}}</b><ul><sc-for list="{{going}}" as="p"><li><span class="gl g-{{p.g}}" aria-hidden="true"></span><span><b>{{p.n}}</b><small>{{p.s}}</small></span></li></sc-for></ul></div>
        <div class="no"><b class="aw-k">{{w.no}}</b><ul><sc-for list="{{w.never}}" as="n"><li><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg><span>{{n}}</span></li></sc-for></ul></div>
      </div></sc-if>
      <sc-if value="{{full}}"><div class="aw-f">
        <div class="aw-p"><sc-for list="{{parts}}" as="p"><button class="{{p.c}}" role="checkbox" aria-checked="{{p.on}}" onClick="{{p.flip}}"><span class="cb">${CHECK}</span>{{p.n}}</button></sc-for></div>
        <pre class="aw-ln mo" role="group" aria-label="{{w.inside}}" aria-describedby="{{by}}" tabindex="0" dir="{{lnDir}}">{{lines}}</pre>
        <sc-if value="{{hid}}"><small class="ln-hf" id="aw-hf">{{hid}}</small></sc-if>
      </div></sc-if>
      <button class="aw-in" aria-expanded="{{fullX}}" onClick="{{flip}}">{{w.inside}}<span>{{size}}</span><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg></button>
    </div>
    <label class="ta"><textarea rows="1" maxlength="1000" readonly="{{busy}}" placeholder="{{w.ph}}" aria-label="{{w.ph}}"></textarea></label>
    <sc-if value="{{ready}}"><div class="aw-a"><button class="lsb" onClick="{{later}}">{{w.later}}</button><button class="addb" disabled="{{none}}" onClick="{{send}}"><span class="gl g-{{goI}}" aria-hidden="true"></span>{{goT}}</button></div></sc-if>
    <sc-if value="{{busy}}"><div class="aw-a one"><button class="addb busy" aria-disabled="true"><span class="spin" aria-hidden="true"></span>{{w.sending}}</button></div></sc-if>
  </sc-if>
  <sc-if value="{{sent}}">
    <sc-if value="{{code}}"><div class="aw-code"><p>{{w.code}}</p><b class="mo" dir="ltr">{{code}}</b><button class="lsb {{cpC}}" onClick="{{copy}}" aria-label="{{w.copy}}" title="{{w.copy}}"><span class="gl g-{{cpI}}" aria-hidden="true"></span></button></div></sc-if>
    <div class="aw-a one"><button class="addb" onClick="{{close}}">{{w.done}}</button></div>
  </sc-if>
  <sc-if value="{{gone}}"><div class="aw-a one"><button class="lsb" onClick="{{close}}">{{w.close}}</button></div></sc-if>
</div>`);
