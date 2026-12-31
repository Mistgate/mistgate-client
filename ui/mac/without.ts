// What a Mac does not have is not in its screens: here are the pieces of the markup that are cut out, and the plain row or card
// that stands in place of two of them. The screens of the five languages differ in words only, so one line does for all.
// A piece is from the first text up to the second, which stays. Cut first; words.ts then changes what is left.
import { DOWNLOAD } from '../src/links.ts';

type Words = { ks: string; upd: string; byHand: string; page: string; ns: string; noKs: string; noApps: string };
const WORDS: Record<string, Words> = {
  en: {
    ks: 'Not in Mistgate for Mac yet. If VPN drops, apps go online without it',
    upd: 'New versions come out on Mistgate’s GitHub page', byHand: 'On Mac, update by hand: Mistgate doesn’t check for new versions itself', page: 'Open the download page',
    ns: 'What Mistgate on Mac works with',
    noKs: 'Blocking internet without VPN won’t be moved: Mistgate for Mac doesn’t have it yet', noApps: 'Program rules won’t be moved: they are for Windows',
  },
  ru: {
    ks: 'В Mistgate для Mac этого пока нет. Если VPN оборвётся, приложения выйдут в сеть без него',
    upd: 'Новые версии выходят на странице Mistgate в GitHub', byHand: 'На Mac обновляйте вручную: Mistgate сам не проверяет новые версии', page: 'Открыть страницу загрузки',
    ns: 'С чем работает Mistgate на Mac',
    noKs: 'Блокировка интернета без VPN не перенесётся: в Mistgate для Mac её пока нет', noApps: 'Правила программ не перенесутся: они для Windows',
  },
  zh: {
    ks: 'Mac 版 Mistgate 暂无此功能。如果 VPN 断开，应用会不经 VPN 联网',
    upd: '新版本发布在 Mistgate 的 GitHub 页面', byHand: '在 Mac 上请手动更新：Mistgate 不会自行检查新版本', page: '打开下载页面',
    ns: 'Mac 版 Mistgate 支持的协议',
    noKs: '“无 VPN 时阻断网络”不会迁移：Mac 版 Mistgate 暂无此功能', noApps: '程序规则不会迁移：它们只适用于 Windows',
  },
  fa: {
    ks: 'هنوز در Mistgate برای Mac نیست. اگر VPN قطع شود، برنامه‌ها بدون آن آنلاین می‌شوند',
    upd: 'نسخه‌های جدید در صفحه Mistgate در GitHub منتشر می‌شوند', byHand: 'در Mac دستی به‌روزرسانی کنید: Mistgate خودش نسخه‌های جدید را بررسی نمی‌کند', page: 'باز کردن صفحه دانلود',
    ns: 'پروتکل‌هایی که Mistgate در Mac با آن‌ها کار می‌کند',
    noKs: 'قطع اینترنت بدون VPN منتقل نمی‌شود: هنوز در Mistgate برای Mac نیست', noApps: 'قاعده‌های برنامه منتقل نمی‌شوند: آن‌ها برای Windows هستند',
  },
  tr: {
    ks: 'Mac için Mistgate’te henüz yok. VPN koparsa uygulamalar VPN’siz çevrimiçi olur',
    upd: 'Yeni sürümler Mistgate’in GitHub sayfasında yayımlanır', byHand: 'Mac’te elle güncelleyin: Mistgate yeni sürümleri kendisi denetlemez', page: 'İndirme sayfasını aç',
    ns: 'Mac’te Mistgate’in çalıştığı protokoller',
    noKs: 'VPN yokken interneti engelleme aktarılmaz: Mac için Mistgate’te henüz yok', noApps: 'Program kuralları aktarılmaz: bunlar Windows içindir',
  },
};

type Cut = [from: string, to: string, put?: (w: Words, was: string) => string];
const its = (was: string, tag: string) => was.match(new RegExp(`<${tag}>[^<]*</${tag}>`))![0]; // the name stays the translation's own

const TABS: Cut = ['<div class="bp-mode"', '<sc-if ']; // "VPN | Bypass"
// the window's own buttons: a Mac's are the system's
const CAP: Cut = ['<div class="cap">', '</header>'];
export const CUTS: Record<string, Cut[]> = {
  'Diag.html': [CAP],
  'Main.html': [
    TABS, CAP,
    // a subscription without servers: what a Mac works with, in place of "They may be updating it"
    ['<sc-if value="{{noSrvList}}"', '<sc-if value="{{hasSrv}}"',
      (w, was) => was.replace(/<div class="empty srv-e rise">[^]*<\/div>/, (empty) => `<sc-if value="{{noSrvElse}}" hint-placeholder-val="{{true}}">${empty}</sc-if>
        <sc-if value="{{noSrvMac}}" hint-placeholder-val="{{false}}"><div class="mc-ns rise"><p>${w.ns}</p><div class="mc-pr"><span><i class="mono sky"><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="M13 3 5 13.5h6L10 21l8-10.5h-6z"/></svg></i>Hysteria2</span><span><i class="mono mint"><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><circle cx="7.5" cy="15.5" r="4"/><path d="m10.4 12.6 9.1-9.1"/><path d="m16 6 3 3"/><path d="m13.8 8.2 2 2"/></svg></i>AmneziaWG</span><span><i class="mono lav"><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3c2.4 2.5 3.6 5.5 3.6 9s-1.2 6.5-3.6 9c-2.4-2.5-3.6-5.5-3.6-9S9.6 5.5 12 3z"/></svg></i>VLESS</span><span><i class="mono tt"><span class="gl g-lock" aria-hidden="true"></span></i>TrustTunnel</span></div></div></sc-if>`)],
    ['<span class="wlh-auto">', '\n      </div>\n      </sc-if>'], // the same switch as the one in Settings, on the card of the channel for allowlists
  ],
  'Routes.html': [
    TABS, CAP,
    ['<div class="ex-lbw">', '<div class="chk2">'], // "Active now"
    ['<button class="{{vCls.apps}}"', '<button class="{{vCls.sites}}"'], // the Programs tab and what is under it
    ['<sc-if value="{{isApps}}"', '<sc-if value="{{isSites}}"'],
    ['<sc-if value="{{fl.on}}"', '\n</div>\n  <div '], // the sheet of "Active now"
  ],
  'Settings.html': [
    CAP,
    // the settings file of a PC: what of it stays there. No program is looked for on a Mac
    ['<sc-if value="{{mv.apps}}"', '<div class="cf-a ex-a">',
      (w) => [['noKs', w.noKs], ['noApps', w.noApps]].map(([on, text]) => `<sc-if value="{{mv.${on}}}" hint-placeholder-val="{{false}}"><p class="ex-n"><span class="gl g-info-circle" aria-hidden="true"></span>${text}</p></sc-if>\n      `).join('')],
    ['<div class="sx-row col"><div class="sx-rt"><span class="mono rose"><span class="gl g-lock"', '</div></div><div class="sx-g "><p class="sx-gt">', // the kill switch and what it lets through
      (w, was) => `<div class="sx-row "><span class="mono rose"><span class="gl g-lock" aria-hidden="true"></span></span><span class="tx">${its(was, 'b')}<span>${w.ks}</span></span></div>`],
    ['<sc-if value="{{is.exc}}"', '<sc-if value="{{is.sub}}"'],
    ['<sc-if value="{{ksAsk}}"', '<sc-if value="{{qr.on}}"'],
    ['<div class="sx-row "><span class="mono lav"><span class="gl g-computer"', '<div class="sx-row "><span class="mono sky"><span class="gl g-shield-check"'], // the start with the system
    ['<div class="sx-row "><span class="mono lav"><span class="gl g-app-window"', '<div class="sx-row "><span class="mono neu"><span class="gl g-xmark"'], // "Start minimized" is of that start
    ['<div class="sx-row "><span class="mono wl">', '<div class="sx-row col"><div class="sx-rt"><span class="mono sand">'], // the channel for allowlists by itself
    ['<sc-if value="{{is.upd}}"', '<sc-if value="{{is.proxy}}"', // there is no updater: the page of the new versions
      (w, was) => `<sc-if value="{{is.upd}}" hint-placeholder-val="{{false}}"><div class="sx-pg rise"><div class="sx-h">${its(was, 'h2')}<p>${w.upd}</p></div><div class="sx-upd"><div class="up-top"><span class="up-ic"><img src="{{U.logo}}" alt="" width="40" height="40"></span><span class="tx"><b>Mistgate {{ver}}</b><span>${w.byHand}</span></span><span class="up-act"><a class="lsb" href="${DOWNLOAD}" target="_blank" rel="noopener">${w.page}<svg class="i ext" viewBox="0 0 24 24" aria-hidden="true"><path d="M8 16 16 8M9.5 8H16v6.5"/></svg></a></span></div></div></div></sc-if>\n      `],
  ],
};

export const cutsOf = (file: string): Cut[] => CUTS[file.match(/^screens\/\w+\/(\w+\.html)$/)?.[1] ?? ''] ?? [];

// As in variant.ts: a piece that is not there, or is there twice, stops the build.
export function cutOut(file: string, source: string, cuts = cutsOf(file)) {
  let out = source;
  for (const [from, to, put] of cuts) {
    const at = out.indexOf(from), end = out.indexOf(to, at);
    if (at < 0 || end < 0 || out.includes(from, at + 1)) throw new Error(`mac/without.ts: ${file} has no single piece from "${from}" to "${to}"`);
    out = out.slice(0, at) + (put?.(WORDS[file.split('/')[1]], out.slice(at, end)) ?? '') + out.slice(end);
  }
  return out;
}
