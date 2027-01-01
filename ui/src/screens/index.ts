import { register } from '../dc';
import { MAC } from '../platform';
import { withService } from './mac';

export const LANGS = ['en', 'ru', 'fa', 'zh', 'tr'] as const;
export type Lang = (typeof LANGS)[number];

const html = import.meta.glob('./*/*.html', { query: '?raw', import: 'default' }) as Record<string, () => Promise<string>>;
const logic = import.meta.glob('./*/*.logic.js', { import: 'default' }) as Record<string, () => Promise<any>>;

// Support asks for diagnostics: the design's message (RuAskBanB) under the subscription's name on Home and above the
// check on Diagnostics, and its window (live-ask.ts). The canvas has them on boards of their own, so they are put into the
// screens here; the words come from the live logic, and the design's mock shows neither. On Home the same message also says
// what a damaged file cost (live-damaged.ts).
const ASK = `<sc-if value="{{ask.on}}"><section class="ak-m {{ask.c}}" role="status"><span class="tx"><b>{{ask.title}}</b><span dir="auto">{{ask.why}}</span></span><span class="ak-r"><button class="addb" onClick="{{ask.open}}">{{ask.view}}</button><sc-if value="{{ask.hide}}"><button class="ak-n" onClick="{{ask.hide}}">{{ask.later}}</button></sc-if></span></section></sc-if>`;
const ASK_WIN = '<sc-if value="{{askFor}}"><dc-import name="AskWin" a="{{askFor}}" close="{{askClose}}"></dc-import></sc-if>';
// "What to do" (live-diag.ts): one reason and its button, in the place of the check's summary (the design's RuDiag, block W).
const WHAT = `<sc-if value="{{W.on}}"><div class="ck-done wd rise">
<sc-if value="{{W.note}}"><p class="wd-n" role="status"><span class="gl g-xmark-circle" aria-hidden="true"></span><span>{{W.note}}</span></p></sc-if>
<div class="wd-h {{W.tone}}" role="status"><span class="wd-ic"><span class="gl g-{{W.i}}" aria-hidden="true"></span></span><span class="tx"><b title="{{W.t}}">{{W.t}}</b><span>{{W.s}}</span></span></div>
<sc-if value="{{W.b}}"><button class="cta wd-go {{W.bC}}" onClick="{{W.go}}" aria-disabled="{{W.dis}}" title="{{W.bT}}" aria-label="{{W.bT}}" aria-describedby="{{W.by}}"><span>{{W.b0}}<bdi>{{W.bn}}</bdi>{{W.b1}}</span></button></sc-if>
<sc-if value="{{W.hid}}"><small class="wd-hf" id="wd-hf">{{W.hid}}</small></sc-if>
<sc-if value="{{W.tip}}"><p class="wd-tip"><span class="gl g-smartphone-device" aria-hidden="true"></span><span>{{W.tip}}</span></p></sc-if>
<div class="sum {{W.sumC}}"><sc-for list="{{facts}}" as="f"><div class="sm-r"><span class="gl g-{{f.g}}" aria-hidden="true"></span><span class="k">{{f.k}}</span><span class="v {{f.c}}">{{f.v}}</span></div></sc-for></div>
<div class="wd-f {{W.ftC}}"><span>{{W.when}}</span><button class="{{W.reC}}" onClick="{{start}}" aria-disabled="{{sp.busy}}" aria-label="{{W.re}}" title="{{W.re}}"><span class="gl g-refresh" aria-hidden="true"></span></button><button class="{{sumCls}}" onClick="{{copySum}}" aria-label="{{copyTxt2}}" title="{{copyTxt2}}"><span class="gl g-copy" aria-hidden="true"></span></button><sc-if value="{{W.more}}"><button class="wd-m" onClick="{{W.moreGo}}">{{W.more}}<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="m9 6 6 6-6 6"/></svg></button></sc-if></div>
</div></sc-if>`.replace(/\n/g, '');
// the speed card of Diagnostics while the service does not answer: the way to Home, which can start it (live-speed.ts)
const HOME = '<sc-if value="{{sp.isHome}}"><button class="addb sm2" onClick="{{sp.home}}">{{sp.homeT}}</button></sc-if>';
// The Bypass page while the service does not answer: the words of Diagnostics and its way to Home, which can start the service;
// and after the bypass did not start: why, and "Try again" (live-bypass.ts). The place of the line about the administrator's rights is kept
const SILENT: [RegExp, string][] = [
  [/(<sc-if value="\{\{isErr\}\}"[^>]*>\s*<p class="ttl rise bad" role="status">)[^<]*(<\/p>\s*<p class="sub-t rise d1">)[^<]*/, '$1{{down.t}}$2{{down.s}}'],
  [/onClick="\{\{fix\}\}"><svg.*?<\/svg>[^<]*(<\/button>\s*<p class="cta-sub)"/, 'onClick="{{down.go}}">{{down.home}}$1 quiet"'],
];
// Routes, "Everything", while the service does not answer (live-routes.ts): a label of its own in the place of "Starts when you connect", and what
// depends on the service is not seen. The scheme's own description says that all goes through the tunnel: when it does not, the title describes it
const ROUTES: [RegExp, string][] = [
  [/<b>(?={{allT}}<)/, '<b id="rt-all">'],
  [/<span class="rh-n {{offN}}">/, '<sc-if value="{{quiet}}"><span class="rh-n" id="rt-down"><i aria-hidden="true"></i>{{quietT}}</span></sc-if>$&'],
  [/class="sch rise {{schCls}}"/, '$& aria-labelledby="{{schBy}}"'],
  [/<small>(?={{(tunSub|srvSub)}})/g, '<small class="{{quietC}}">'],
  [/<span>(?={{ksSub}})/, '<span class="{{quietC}}">'],
  [/(<sc-if value="{{fl\.off}}"[^>]*><p class="ex-of)"/, '$1 {{fl.offC}}"'],
];
// The tray after the bypass did not start: no line about connecting, and "Try again" beside the design's "Check network" (live-tray.ts)
const BYPASS: [RegExp, string][] = [
  [/<span class="k">/, '<span class="k {{H.kC}}">'],
  [/<div class="acts {{S\.err}}"><button class="pri">(<span.*?<\/span>[^<]*)<\/button>/, '<div class="acts {{S.bp}}"><button class="pri" onClick="{{toggle}}">{{H.again}}</button><button onClick="{{diag}}">$1</button></div>$&'],
];
// the button under a long announcement of the VPN's owner (live-settings.ts)
const MORE = '<sc-if value="{{B.long}}"><button class="lnk2" aria-expanded="{{B.open}}" onClick="{{B.tog}}">{{B.more}}</button></sc-if>';
const before = (markup: string, tag: string, add: string) => markup.replace(tag, () => add + tag);

// The screens of one language, with its stylesheet and fonts (Farsi is mirrored, Chinese has its own font stack).
export async function loadScreens(lang: Lang) {
  const css = lang === 'fa'
    ? Promise.all([import('../design/app.fa.css'), import('@fontsource-variable/vazirmatn')])
    : lang === 'zh'
      ? Promise.all([import('../design/app.zh.css'), import('@fontsource-variable/noto-sans-sc')])
      : import('../design/app.css');
  const files = Object.keys(html).filter((f) => f.startsWith(`./${lang}/`));
  const [, ...loaded] = await Promise.all([css, ...files.map(async (file) => {
    const name = file.slice(lang.length + 3, -5);
    let markup = await html[file]();
    if (name === 'Main') markup = before(markup, '<div class="sv-tabs">', ASK);
    if (name === 'Diag') markup = before(before(before(markup, '<div class="ck">', ASK), '<sc-if value="{{repShown}}"', ASK_WIN), '<sc-if value="{{isDone}}"', WHAT);
    if (name === 'Settings') {
      markup = markup.replace('<span>{{B.s}}</span>', (s) => s + MORE);
      // The protocol radio group becomes a list: six ways do not fit one row, and the design's sliding plate counts
      // at most five buttons. The words are the translation's own; what the subscription has not is hidden.
      markup = markup.replace(/<div class="pick" role="radiogroup" aria-label="([^"]*)">((?:(?!<\/div>).)*prSet\.auto(?:(?!<\/div>).)*)<\/div>/, (_, label: string, buttons: string) => {
        const options = [...buttons.matchAll(/onClick="\{\{prSet\.(\w+)\}\}">([^<]*)<\/button>/g)].map(([, key, word]) => `<option value="${key}"${key === 'auto' ? '' : ` hidden="{{prHide.${key}}}"`}>${word}</option>`);
        return `<select class="pr-sel" aria-label="${label}" value="{{prVal}}" onChange="{{prPick}}"><option value="" hidden="true"></option>${options.join('')}<option value="mist" hidden="{{prHide.mist}}">Mist</option></select>`;
      });
    }
    if (name === 'Diag') markup = before(markup, '<sc-if value="{{sp.isOff}}"', HOME).replace('class="ck-last"', 'class="ck-last {{ckC}}"').replace('onClick="{{mv.check}}"', 'onClick="{{mv.check}}" aria-disabled="{{sp.busy}}"');
    if (name === 'Bypass') markup = SILENT.reduce((m, [from, to]) => m.replace(from, to), markup);
    if (name === 'Tray') markup = BYPASS.reduce((m, [from, to]) => m.replace(from, to), markup);
    if (name === 'Routes') markup = ROUTES.reduce((m, [from, to]) => m.replace(from, to), markup);
    if (['Routes', 'Diag', 'Settings'].includes(name)) markup = markup.replace(/class="nb( pz-nb)?"/g, 'class="nb$1 {{nb.c}}"'); // the strip (live-settings.ts)
    if (MAC) markup = withService(name, markup);
    if (name === 'Settings') markup = markup.replace('class="sx-foot c"', 'class="sx-foot c {{footC}}"');
    return [name, register(name, await logic[`./${lang}/${name}.logic.js`](), markup)] as const;
  })]);
  return Object.fromEntries(loaded);
}
