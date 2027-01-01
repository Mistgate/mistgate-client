// The background service on the screens of a Mac: the design's boards (MacInstall, MacMove, MacSvc, MacSvcUpdate, MacRemove), put
// into Home and Settings as they are loaded (index.ts). What fills them is live-mac-service.ts; as long as the shell says
// nothing of the service, none of it is drawn.
const BUTTONS = '<sc-for list="{{mac.b}}" as="x"><sc-if value="{{x.to}}"><a class="cta {{x.c}}" href="{{x.to}}" target="_blank" rel="noopener">{{x.t}}</a></sc-if><sc-if value="{{x.go}}"><button class="cta {{x.c}}" aria-busy="{{x.busy}}" onClick="{{x.go}}"><span class="gl i g-refresh" aria-hidden="true"></span>{{x.t}}</button></sc-if></sc-for>';
// functions, all of them: a text that is put together at the top of the file would stay in a build for Windows
const far = (glyph: string, name: string) => `<span class="fw-l dim"><i></i></span><span class="fw-n dim"><i class="fw-t"><span class="gl g-${glyph}" aria-hidden="true"></span></i><small>{{mac.w.${name}}}</small></span>`;
const card = () => `<sc-if value="{{mac.card}}"><div class="fw mc-fw"><div class="fw-v">
<sc-if value="{{mac.logo}}"><div class="mc-pic"><span class="mc-tile"><img src="{{logo}}" alt="" width="54" height="54"><em class="{{mac.bdC}}"><span class="gl g-{{mac.bd}}" aria-hidden="true"></span></em></span></div></sc-if>
<sc-if value="{{mac.move}}"><div class="mc-pic mc-mv" role="img" aria-label="{{mac.h}}"><span class="mc-tile"><img src="{{logo}}" alt="" width="54" height="54"></span><span class="fw-l"><i></i></span><span class="mc-tile fo"><span class="gl g-folder" aria-hidden="true"></span></span><small>Mistgate</small><small>{{mac.w.apps}}</small></div></sc-if>
<sc-if value="{{mac.map}}"><div class="fw-map" role="img" aria-label="{{mac.h}}"><span class="fw-n bad"><i class="fw-t"><span class="gl g-laptop" aria-hidden="true"></span><em class="gl g-{{mac.bd}}"></em></i><small>{{mac.w.mac}}</small></span>${far('server', 'server')}${far('globe', 'sites')}</div></sc-if>
</div><div class="fw-tx" dir="auto" role="status"><h2>{{mac.h}}</h2><p>{{mac.p}}</p><sc-if value="{{mac.x}}"><p class="mc-x">{{mac.x}}</p></sc-if></div><div class="fw-b {{mac.bC}}">${BUTTONS}</div><p class="fw-note" dir="auto"><span class="{{mac.nC}}">{{mac.n}}</span>{{mac.n2}}</p></div></sc-if>`.replace(/\n/g, '');
const strip = () => `<sc-if value="{{mac.strip}}"><div class="mc-st {{mac.stC}}" role="status"><span class="mc-si"><span class="gl g-{{mac.bd}}" aria-hidden="true"></span></span><span class="tx" dir="auto"><b>{{mac.h}}</b><span>{{mac.p}}</span></span><sc-if value="{{mac.has}}"><span class="mc-sa">${BUTTONS}<sc-if value="{{mac.n}}"><small class="{{mac.nC}}">{{mac.n}}</small></sc-if></span></sc-if></div></sc-if>`;
const ROW = '<sc-if value="{{mac.row}}"><div class="sx-g"><div class="sx-card"><div class="sx-row mc-rm"><span class="mono neu"><span class="gl g-{{mac.rowI}}" aria-hidden="true"></span></span><span class="tx" dir="auto"><b>{{mac.rowT}}</b><span>{{mac.rowS}}</span></span><sc-if value="{{mac.rowB}}"><button class="lsb" onClick="{{mac.ask}}">{{mac.rowB}}</button></sc-if><sc-if value="{{mac.get}}"><a class="lsb" href="{{mac.get}}" target="_blank" rel="noopener">{{mac.w.get}}<svg class="i ext" viewBox="0 0 24 24" aria-hidden="true"><path d="M8 16 16 8M9.5 8H16v6.5"/></svg></a></sc-if></div></div></div></sc-if>';
const SHEET = '<sc-if value="{{mac.sheet}}"><dc-import name="MacRemoval"></dc-import></sc-if>';
// the window of the removal, a component of its own
export const removalWindow = () => `<div class="scrim"></div><div class="sheet conf ex-cf mc-rs" role="alertdialog" aria-modal="true" aria-labelledby="mc-rq" aria-describedby="mc-rp mc-hi" tabindex="-1"><span class="cf-ic {{icC}}"><span class="gl g-{{bd}}" aria-hidden="true"></span></span><b class="cf-t" id="mc-rq" aria-live="polite">{{h}}</b><p class="cf-p" id="mc-rp" aria-live="polite">{{p}}</p><sc-if value="{{hint}}"><p class="cf-p" id="mc-hi">{{w.eraseHint}}</p></sc-if>
<sc-if value="{{ask}}"><label class="mc-ck {{ckC}}"><input type="checkbox" checked="{{ck}}" onChange="{{tick}}"><i aria-hidden="true"><svg viewBox="0 0 24 24"><path d="m6 12.5 4 4 8-9"/></svg></i><span dir="auto"><b>{{w.erase.0}}</b><span>{{w.erase.1}}</span></span></label></sc-if>
<div class="cf-a {{bC}}"><sc-for list="{{b}}" as="x"><button class="{{x.c}}" aria-busy="{{x.busy}}" onClick="{{x.go}}"><span class="gl rf g-refresh" aria-hidden="true"></span>{{x.t}}</button></sc-for></div></div>`.replace(/\n/g, '');

const before = (markup: string, tag: string, add: string) => {
  if (markup.split(tag).length !== 2) throw new Error(`the service of a Mac: ${tag} is not there once`);
  return markup.replace(tag, () => add + tag);
};
export const withService = (name: string, markup: string) => (name === 'Main' ? before(before(markup, '</header>', strip()), '<sc-if value="{{isNone}}"', card())
  : name === 'Settings' ? before(before(markup, '<p class="sx-foot c">', ROW), '<sc-if value="{{qr.on}}"', SHEET) : markup);
