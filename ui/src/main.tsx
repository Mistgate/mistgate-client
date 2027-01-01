import React from 'react';
import { flushSync } from 'react-dom';
import { createRoot } from 'react-dom/client';
import '@fontsource/onest/400.css';
import '@fontsource/onest/500.css';
import '@fontsource/onest/600.css';
import '@fontsource/onest/700.css';
import '@fontsource/onest/800.css';
import '@fontsource/jetbrains-mono/500.css';
import '@fontsource/jetbrains-mono/600.css';
import '@fontsource/jetbrains-mono/700.css';
import './shell.css';
import { NavContext } from './dc';
import { DOTS, hidden, listen, onHide, spoken, startHide, withHide } from './live-hide';
import { sayLook, sayMenu } from './mac-menu';
import { MAC } from './platform';
import { LANGS, loadScreens, type Lang } from './screens';

// ?screen=Tray&state=off… opens one screen with the props of the design: the mock mode the screenshots are taken from.
// ?lang=ru picks the language (kept for the next start); English is the default.
const query = Object.fromEntries(new URLSearchParams(location.search));
const { screen: first = 'Main', lang: asked, shell, ...props } = query;
// the screen to come back to when the page is loaded anew on purpose (a file of settings with another language)
const back = (() => { try { const s = sessionStorage.getItem('mg.screen'); sessionStorage.removeItem('mg.screen'); return s; } catch { return null; } })();
const stored = (() => { try { return localStorage.getItem('lang'); } catch { return null; } })();
const inApp = '__TAURI_INTERNALS__' in window;
const label = inApp ? (window as any).__TAURI_INTERNALS__.metadata?.currentWindow?.label : '';
// the setup program is this same page in its own window. It is the first thing a person sees: with no language
// chosen yet it takes Windows' one, and the app then starts in the same.
// On a Mac the app itself follows the system until a language is chosen in Settings.
const inSetup = label === 'setup';
const wanted = asked ?? stored ?? (MAC || inSetup ? navigator.language.slice(0, 2) : '');
const lang = (LANGS as readonly string[]).includes(wanted) ? (wanted as Lang) : 'en';
if (asked || (inSetup && !stored)) try { localStorage.setItem('lang', lang); } catch { /* a private window: the choice lasts this start */ }
// No dir on <html>: the Farsi screens set it on their own root, and their digit conversion walks the first [dir=rtl]
// element — on <html> it would rewrite the digits inside the stylesheets too.
document.documentElement.lang = lang;

if (inApp || shell !== undefined) document.documentElement.classList.add('shell');
// the quick panel is this same app in a second, small window
const inTray = label === 'tray';
if (inTray) document.documentElement.classList.add('shell-tray');
if (inApp && !inTray) void import('./shell').then((m) => m.attachWindow());
// the main window looks for a new version a little after the start, then four times a day; quietly. A Mac has no updater
if (!MAC && inApp && !inTray && !inSetup) void import('./updates').then(({ updates }) => { setTimeout(() => void updates.check(true), 15000); setInterval(() => void updates.check(true), 6 * 3600 * 1000); });
if (MAC && inApp && !inTray) { sayMenu(); sayLook(); window.addEventListener('mg-theme', sayLook); }
if (inApp && !inSetup) startHide(); // before anything is drawn: the mode may be on already, in a page loaded anew
// In the app window Home talks to the service; in a browser it stays the design's mock.
const live = inApp && !inSetup ? Promise.all([import('./live'), import('./live-settings'), import('./live-tray'), import('./live-diag'), import('./live-routes'), MAC ? null : import('./live-bypass'), import('./live-moves'), import('./live-speed')]) : null;
// The background service of a Mac, on Home and in Settings. By the name that vite.config.ts writes in: with MAC in its place
// a build for Windows would have the file of this import, though nobody opens it
declare const __MAC__: boolean;
let service: typeof import('./live-mac-service') | undefined;

// A window nobody works in comes to rest: the animations without an end stop while it is hidden or out of focus. The others
// end by themselves, and have to: what appears does it with a motion, and one paused at its start would leave it blank.
// (The quick panel is only on screen while it has the focus: it never rests. Nor does the setup window.)
let resting = false;
const still = (all: Animation[]) => {
  for (const a of all) if (a instanceof CSSAnimation && a.effect?.getComputedTiming().endTime === Infinity && (a.playState === 'paused') !== resting) a[resting ? 'pause' : 'play']();
};
const rest = () => {
  resting = !inTray && !inSetup && (document.hidden || !document.hasFocus());
  document.documentElement.classList.toggle('idle', resting); // the dots of Home look at it: they are drawn by a script of the design
  still(document.getAnimations());
};
for (const ev of ['focus', 'blur']) window.addEventListener(ev, rest);
document.addEventListener('visibilitychange', rest);
document.addEventListener('animationstart', (e) => { if (resting) still((e.target as Element).getAnimations({ subtree: true })); }); // begun in a window at rest
rest();

// The engine lets a fresh window pile up about a gigabyte of dropped styles before its first full collection, and
// on a 144 Hz screen the design's motion drops some 10 MB of them a second: a few connections after the start took
// the window past a gigabyte, once to its death. So the window collects by its own hand, 4 s after the first of a run of changes: after
// the start and after every change of the connection. (gc is there because the windows start with --expose-gc.)
let tidy = 0;
const collect = () => { tidy ||= window.setTimeout(() => { tidy = 0; (window as { gc?: () => void }).gc?.(); }, 4000); };
if (inApp && !inSetup) { collect(); void listen('mg://status', collect); }

void Promise.all([__MAC__ && live && !inTray ? Promise.all([loadScreens(lang), import('./live-mac-service')]).then(([screens, m]) => { service = m; return screens; }) : loadScreens(lang), live, inSetup ? import('./live-setup') : null]).then(([screens, l, setup]) => {
  if (setup) screens.Setup = setup.liveSetup(screens.Setup);
  if (l) {
    const [home, rest, tray, diag, routes, bypass, moves, speed] = l;
    if (inTray) screens.Tray = tray.liveTray(screens.Tray);
    else {
      tray.startTrayIcon(screens.Tray);
      rest.startShell();
    }
    screens.Main = home.liveHome(screens.Main);
    screens.Settings = rest.liveSettings(screens.Settings);
    screens.Routes = routes.liveRoutes(screens.Routes);
    if (!MAC) {
      screens.Bypass = bypass!.liveBypass(screens.Bypass);
      screens.RoutesBypass = bypass!.liveRoutesBypass(screens.RoutesBypass);
    }
    if (__MAC__ && service) {
      screens.Main = service.macHome(screens.Main);
      screens.Settings = service.macSettings(screens.Settings);
      service.startMacService();
    }
    screens.Diag = speed.liveSpeed(moves.liveMoves(diag.liveDiag(screens.Diag)));
    for (const name of MAC ? ['Main', 'Settings', 'Routes', 'Diag'] : ['Main', 'Settings', 'Routes', 'Bypass', 'RoutesBypass', 'Diag']) screens[name] = withHide(screens[name]);
  }
  function App() {
    const [screen, setScreen] = React.useState(back ?? first);
    // the theme is the window's, not one screen's: Settings changes it, every screen gets it
    const [theme, setTheme] = React.useState(() => { try { return localStorage.getItem('theme'); } catch { return null; } });
    React.useEffect(() => {
      const on = (e: Event) => setTheme((e as CustomEvent<string>).detail);
      window.addEventListener('mg-theme', on);
      // the tray's panel and menu open the window on a screen
      const nav = (e: Event) => setScreen((e as CustomEvent<string>).detail);
      window.addEventListener('mg-nav', nav);
      return () => { window.removeEventListener('mg-theme', on); window.removeEventListener('mg-nav', nav); };
    }, []);
    const [, redraw] = React.useReducer((n: number) => n + 1, 0);
    React.useEffect(() => onHide(() => flushSync(redraw)), []); // personal things go, or come back, all at once
    const Screen = screens[screen] ?? screens.Main;
    return <NavContext.Provider value={setScreen}><Screen key={screen} {...props} {...(theme ? { theme } : {})} />
      {/* a screen reader tells of a change in a place that was there before it: the bar comes and goes, and each screen has its own */}
      {inApp && !inTray && !inSetup && <p className="mg-said" role="status">{hidden() ? spoken(DOTS) : ''}</p>}
    </NavContext.Provider>;
  }
  createRoot(document.getElementById('root')!).render(<App />);
});
