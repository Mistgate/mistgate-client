// What this checks: the window shows nobody the subscription, servers, times and promises the drawings were made with.
// It runs the app's own screens (ui/src/live*.ts over the drawing's logic) in every language: before the service has
// answered, without the service, while connecting and while reconnecting.
// Run: node --experimental-strip-types tools/check-no-samples.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

// what Vite does for the app's sources: imports without an extension, JSON, styles, and the flags it collects (nothing
// is drawn here: dc.tsx, which draws, gives only the names)
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? 'export const FLAG = {};' : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
globalThis.document = { documentElement: { lang: 'en' } };
const { goalOf, liveHome } = await import('../src/live.ts');
const { liveTray } = await import('../src/live-tray.ts');
const { liveRoutes } = await import('../src/live-routes.ts');
const { liveSettings } = await import('../src/live-settings.ts');
const { liveDiag } = await import('../src/live-diag.ts');
const { words } = await import('../src/live-i18n.ts');

const now = Math.floor(Date.now() / 1000);
const sub = { id: 'u1', kind: 'url', name: 'Mine', host: 'my.test', updated_unix: now, expire_unix: 0, used_bytes: 0, total_bytes: 0, error: '', unsupported: 0,
  servers: [{ id: 's1', name: 'Narnia', protocol: 'hysteria2' }, { id: 's2', name: 'Utopia', protocol: 'hysteria2' }] };
const asked = { ...sub, debug: { intake: true, request: { id: 'q1', level: 'basic', expires_unix: now + 600 } } };
const status = (state, more) => ({ state, step: '', since_unix: now, server: 'auto', protocol: 'auto', error: '', ...more });

// A number written into a template by hand is a sample until a reason says otherwise: [how many places, why it may stay].
// A new one fails here: take it from the service, or add it with its reason.
const HIDDEN = 'shell.css hides the place', NEVER = 'the app never opens this state', REAL = 'the live code puts the real one in its place',
  NOMS = 'paintTg in live.ts hides the delay';
const NUMBERS = {
  Main: { '3 5': [2, NEVER], 443: [3, REAL], 39: [1, NOMS], 48: [1, NOMS], 52: [1, NOMS] }, // the Telegram rows
  Tray: { 6.2: [1, REAL], 1.3: [1, REAL], 39: [3, REAL + '; in the menu: ' + NEVER], 48: [1, NEVER], 12: [1, NEVER], 58: [1, NEVER], 2: [1, NEVER], 15: [1, NEVER], // the drawing's menu
    30: [1, NEVER], 3: [1, NEVER], 9: [1, NEVER], '9 11': [1, NEVER], '1.5.0': [1, NEVER], '14:02': [1, HIDDEN], '06.11.2026': [1, HIDDEN] }, // its notifications (the app's are Windows' own) and its taskbar
  Settings: { 2: [2, 'Hysteria2; "needed for 2 servers": ' + HIDDEN], '8 10.0.0.0': [1, 'an example of an address'], 5: [2, 'SOCKS5'],
    30: [3, 'the rule of the notification'], 3: [4, 'the rule of the notification; "started 3 h ago": ' + HIDDEN],
    '1.5.0': [1, REAL], '2 11 24': [1, HIDDEN] },
  Diag: { 2: [2, 'how long the check takes; "checked 2 min ago": ' + REAL], '2 5': [1, 'how long the check takes, Farsi'], 48: [1, HIDDEN], '3 7': [1, REAL], 7: [1, 'how long the service keeps the moves'] },
  Routes: { 88: [1, 'the search over the collections: not true, waits for the search itself'], 0: [1, 'mode "Everything" has no exceptions'] },
  Bypass: {}, RoutesBypass: { 3: [1, HIDDEN] },
  Setup: { '1.5.0': [1, REAL], 86: [1, REAL], 1603: [1, REAL] },
};
const byHand = (html) => {
  const text = html.replace(/<div (lang="en" )?class="dev[ "][\s\S]*/, '') // the drawing's own toolbar
    .replace(/<svg[\s\S]*?<\/svg>|\{\{[^}]*\}\}|<small>\d+<\/small>/g, ''); // <small>: the numbers of the hops
  const n = {};
  for (const [, a, b] of text.matchAll(/>([^<>]*)<|(?:title|aria-label|placeholder|alt)="([^"]*)"/g)) {
    const key = (a ?? b).replace(/[۰-۹]/g, (d) => '۰۱۲۳۴۵۶۷۸۹'.indexOf(d)).match(/\d+(?:[.,:]\d+)*/g)?.map((x) => x.replace(',', '.')).sort((x, y) => parseFloat(x) - parseFloat(y)).join(' ');
    if (key) n[key] = (n[key] ?? 0) + 1;
  }
  return n;
};

for (const lang of ['en', 'ru', 'tr', 'zh', 'fa']) {
  document.documentElement.lang = lang;
  const read = (file) => readFileSync(new URL(`../src/screens/${lang}/${file}`, import.meta.url), 'utf8');
  const drawing = async (name) => (await import('data:text/javascript;charset=utf-8,' + encodeURIComponent(read(name + '.logic.js').replace(/^import .*$/m, 'class DCLogic { props = {}; setState() {} }')))).default;
  const [Main, TrayBox, Routes, Settings] = await Promise.all(['Main', 'Tray', 'Routes', 'Settings'].map(drawing));
  const show = (Screen, more) => Object.assign(new Screen(), more).renderVals();
  const Home = liveHome(Main), Tray = liveTray(TrayBox);

  const was = show(Main), samples = [was.sub.name, was.sub.tV, was.sub.dV, was.updT, ...was.rows.map((r) => r.country)];
  const clean = (value, where) => { const text = JSON.stringify(value); for (const x of samples) assert.ok(!text.includes(x), `${lang}, ${where}: the drawing's "${x}" is shown`); };

  // the form for a mistgate:// link that came before the service has answered: its button is the app's, not the drawing's
  let sent = 0;
  const form = Object.assign(new Home(), { state: { si: 5 }, adding: true, addFromField: () => { sent++; } }).renderVals();
  form.addSub();
  assert.equal(sent, 1, `${lang}: the form's button adds the drawing's sample`);
  clean({ ...form, ad: 0, wl: 0, cur: 0 }, 'the form, no answer yet'); // cur: of the bar, which is not there with the form

  // Home and the tray before the service has answered, and without it. (The add sheet is closed, the channel for allowlists is not there.)
  for (const state of [undefined, { cs: 'svc' }]) {
    const v = show(Home, { state });
    clean({ ...v, ad: 0, wl: 0 }, 'Home, no answer yet');
    for (const flag of ['isOn', 'offOk', 'isNone', 'noSrvList', 'showBar', 'hasTg', 'noTg']) assert.equal(v[flag], false, `${lang}: Home says ${flag} before it knows`);
    assert.equal(v.wl.has, false);
  }
  const quiet = show(Tray);
  clean([quiet.subName, quiet.subMeta, quiet.H.t, quiet.H.s, quiet.rows], 'tray, no answer yet');
  assert.equal(quiet.H.t, show(TrayBox, { props: { state: 'off' } }).H.t, `${lang}: the tray says "connected" before it knows`);

  // connecting: the server of the attempt, or no name while Auto has not chosen
  const step = (server) => show(Home, { live: status('connecting', { server }), subsList: [sub], state: { phase: 'ing', cs: '', sw: false, cstep: 2, sel: 'auto' } });
  const to = step('s2'), auto = step('auto');
  for (const text of [to.stepTxt, to.cur.flagLabel, to.cur.title]) assert.ok(text.includes('Utopia'), `${lang}: "${text}" does not name the server`);
  clean([to.stepTxt, to.cur, auto.stepTxt, auto.cur], 'connecting');
  assert.equal(auto.stepTxt, show(Main, { state: { wlTry: true, phase: 'ing' } }).wl.tryT, `${lang}: Auto has not chosen a server, the step is not the plain "Connecting…"`);
  const tray = (server) => show(Tray, { live: status('connecting', { server }), subs: [sub], state: { ts: 'ing' } }).H.s;
  assert.ok(tray('s2').includes('Utopia') && tray('auto') === '', `${lang}: the tray names a server nobody chose`);
  // the same for a channel for allowlists, chosen by hand or by the service's rule
  const withWl = { ...sub, servers: [...sub.servers, { id: 'w1', name: 'dns-1', node_label: 'Erewhon', protocol: 'dnstunnel', purpose: 'whitelist' }] };
  for (const liveSel of ['w1', 'auto']) {
    const line = show(Tray, { live: status('connecting', { server: 'w1', purpose: 'whitelist' }), subs: [withWl], state: { ts: 'ing', liveSel } }).H.s;
    assert.ok(line.includes('Erewhon'), `${lang}: the tray connects to the channel "Erewhon" and says "${line}"`);
    clean(line, 'tray, connecting to the channel');
  }

  // after a lost connection the status has the server's name, not its id: Home and the tray name the same one
  const lost = status('reconnecting', { server: 'Utopia' });
  assert.equal(show(Home, { live: lost, subsList: [sub], state: { phase: 'ing', cs: 'rec', sel: 'auto' } }).cur.title, 'Utopia', `${lang}: Home names another server than the one it reconnects to`);
  assert.ok(show(Tray, { live: lost, subs: [sub], state: { ts: 'ing' } }).H.s.includes('Utopia'));
  // … and the one chosen since, when the person did not wait
  for (const server of ['Utopia', 's2', 'auto']) { // what the service may leave there: a name, an id, or Auto
    const live = status('reconnecting', { server });
    assert.equal(show(Home, { live, subsList: [sub], state: { phase: 'ing', cs: 'rec', sel: 's1' } }).cur.title, 'Narnia', `${lang}: Home names the lost server (${server}), not the chosen one`);
    assert.ok(show(Tray, { live, subs: [sub], state: { ts: 'ing', liveSel: 's1' } }).H.s.includes('Narnia'), `${lang}: the tray names the lost server (${server}), not the chosen one`);
  }
  // … unless the service went to the channel by itself; two servers of one name are told apart by the id
  const byRule = status('reconnecting', { server: 'dns-1', server_id: 'w1', purpose: 'whitelist', whitelist_by_rule: true });
  assert.ok(show(Tray, { live: byRule, subs: [withWl], state: { ts: 'ing', liveSel: 's1' } }).H.s.includes('Erewhon'), `${lang}: the tray does not name the channel the service went to`);
  const twins = { ...sub, servers: [{ ...sub.servers[0], name: 'Utopia', node_label: 'A' }, sub.servers[1]] };
  assert.equal(goalOf(status('reconnecting', { server: 'Utopia', server_id: 's2' }), twins.servers, 'auto').id, 's2');

  // Home opened again starts from the last answers, not from "nothing known" (that would play "just connected" each time)
  const open = (liveSub = 'u1', sel = 'auto') => Object.assign(new Home(), { state: { liveSub, sel }, setState(more) { Object.assign(this.state, more); }, pingNodes() {} });
  const first = open(); first.applySubs([sub]); first.apply(status('connected', { server: 'Utopia', server_id: 's2' }));
  const again2 = open(); again2.recall();
  const back = again2.renderVals();
  assert.deepEqual([back.isOn, back.cur.title, back.sub.name, !!again2.state.wave], [true, 'Utopia', 'Mine', false], `${lang}: Home opened again`);
  for (const pick of [['u2', 'auto'], ['u1', 's9']]) { // chosen on another screen: the old list must not drop it
    const other = open(...pick); other.recall();
    assert.deepEqual([other.state.liveSub, other.state.sel], pick, `${lang}: Home opened again forgets the choice`);
  }

  // a subscription that the panel has stopped: Home says the panel's reason, whatever its date is and also when the panel
  // could not be asked again; then the card and Settings say that too. One that is on and empty may be an update
  const home = (more) => { const h = open(); h.applySubs([{ ...sub, managed: true, servers: [], ...more }]); return h.renderVals(); };
  const drawn = (state) => { const v = show(Main, { state: { svN: 0, ...state } }); return [v.blkT, v.blkS, v.seS, v.isExpired, v.tgeT, v.tgeS]; };
  const said = (v) => [v.blkT, v.blkS, v.seS, v.isExpired, v.tgeT, v.tgeS], W = words();
  const REASONS = { disabled: { si: 0, subst: 'off' }, limited: { si: 0, subst: 'over' }, app_disabled: { si: 0, subst: 'noapp' }, expired: { si: 4, subst: 'ended' } };
  for (const [stopped, state] of Object.entries(REASONS)) for (const expire_unix of [0, now - 3600, now + 3600]) {
    const at = `${lang}, ${stopped}, the date ${expire_unix && expire_unix - now}`;
    const first = { error: stopped === 'app_disabled' ? stopped : 'inactive', stopped, expire_unix };
    assert.deepEqual(said(home(first)), drawn(state), `${at}: Home says something else`);
    if (stopped === 'expired') { // by the panel's word, also with no date or one that this PC's clock has not reached
      const date = expire_unix && expire_unix < now ? W.date(expire_unix) : '', { tV, tS, tInf } = home(first).sub, { S } = show(liveSettings(Settings), { subs: [{ ...sub, servers: [], ...first }], state: { sec: 'sub' } });
      assert.deepEqual([tV, tS, tInf, S.e, S.eS], [W.expired, date ? W.expiredOn(date) : '\u00a0', false, date || '—', W.expired], `${at}: its term still goes on`);
    }
    for (const error of ['offline', 'fetch_failed', 'server_error', 'unsupported_format']) {
      const v = home({ ...first, error }), reason = W.subErr[stopped], brief = reason.split(' · ')[0];
      assert.deepEqual(said(v), drawn(state), `${at}, then ${error}: the reason is forgotten`);
      assert.deepEqual([v.sub.meta, v.subs[0].say], [`${W.keep[error]} · ${reason}`, `${W.keep[error]} · ${brief}`], `${at}, then ${error}: the card, and the list`);
      const s = show(liveSettings(Settings), { subs: [{ ...sub, managed: true, servers: [], ...first, error }], state: { sec: 'sub' } });
      assert.deepEqual([s.S.st, s.syncT.startsWith(W.keep[error])], [brief, true], `${at}, then ${error}: Settings`);
    }
  }
  for (const error of ['', 'offline']) assert.deepEqual(said(home({ error })), drawn({}), `${lang}: an empty subscription that is on, ${error}`);
  assert.deepEqual(said(home({ expire_unix: now - 3600 })), drawn({ si: 4 }), `${lang}: the date has passed, and the panel has not said so`);

  // reconnecting promises nothing about the traffic, and leaves no gap
  const again = { live: status('reconnecting'), subsList: [sub], state: { phase: 'ing', cs: 'rec' } };
  for (const props of [{}, { why: 'sleep' }]) assert.equal(show(Home, { ...again, props }).csS, '', `${lang}: a promise is back under "Reconnecting…"`);
  assert.match(read('Main.html'), /<sc-if value="\{\{csS\}\}"[^>]*><p [^>]*>\{\{csS\}\}<\/p><\/sc-if>/, `${lang}: an empty line under the title`);

  // the dot at Diagnostics: support asks, or a session failed; the same on every screen
  const DOT = [[sub, null, 'hide'], [sub, status('connected'), 'hide'], [sub, status('error', { error: 'offline' }), 'hide'],
    [asked, status('connected'), ''], [sub, status('error', { error: 'no_server_answers' }), '']];
  for (const [u, s, dot] of DOT) {
    const got = [show(Home, { subsList: [u], live: s }), show(liveRoutes(Routes), { subs: [u], last: s }), show(liveSettings(Settings), { subs: [u], last: s })].map((v) => v.rdDiag);
    assert.deepEqual(got, [dot, dot, dot], `${lang}: the dot at Diagnostics (Home, Routes, Settings), ${s?.state} ${s?.error}`);
  }

  // the two refresh buttons: the real time or nothing
  const w = words(), time = w.synced(w.time(now));
  assert.equal(show(Home, { subsList: [sub] }).updT, time);
  assert.equal(show(liveRoutes(Routes), { lists: { lists: [{ id: 'a', entries: 1, updated_unix: now, error: '' }], unique: 1, duplicates: 0 } }).updT, time);
  assert.equal(show(liveRoutes(Routes)).updT, '');
  assert.match(read('Main.html'), /class="icb sync [^>]* aria-label="[^"]+" title="\{\{updT\}\}"/, `${lang}: the hint of "refresh the subscription"`);
  assert.match(read('Routes.html'), /onClick="\{\{updateNow\}\}" title="\{\{updT\}\}"/, `${lang}: the hint of "refresh the lists"`);

  // the log: the numbers at the filters are what the filters show, and nothing at zero; the list draws the last 200
  const log = [...Array(260).fill('info'), ...Array(230).fill('warn'), 'error', 'error', 'debug'].map((level, i) => ({ t_unix_ms: now * 1000 + i, level, msg: 'm' + i }));
  const Diag = liveDiag(await drawing('Diag')), tab = (lf, entries = log) => show(Diag, { log: entries, state: { tab: 'log', lf } });
  for (const [lf, n] of [['all', 493], ['warn', 232], ['error', 2]]) {
    const v = tab(lf);
    assert.deepEqual([v.logN, v.logRows.length, v.lfN], [n, Math.min(n, 200), { warn: 232, error: 2 }], `${lang}: the log, filter ${lf}`);
  }
  assert.deepEqual([tab('all', []).logN, tab('all', []).lfN], [0, { warn: 0, error: 0 }], `${lang}: an empty log`);
  for (const k of ['warn', 'error']) assert.ok(read('Diag.html').includes(`<sc-if value="{{lfN.${k}}}" hint-placeholder-val="{{true}}"><span class="k">{{lfN.${k}}}</span></sc-if></button>`), `${lang}: the number at the filter ${k}`);

  for (const [screen, may] of Object.entries(NUMBERS)) {
    for (const [key, n] of Object.entries(byHand(read(screen + '.html')))) assert.ok(n <= (may[key]?.[0] ?? 0), `${lang}/${screen}.html: the number ${key} is written by hand in ${n} places, ${may[key]?.[0] ?? 0} have a reason`);
  }

  // plain markup: no code of the app can put it right
  assert.doesNotMatch(read('Diag.html'), /\{\{tPick\.log\}\}"[^\n]*class="k"/, `${lang}: a count of new records at "Log"`);
  assert.doesNotMatch(read('Diag.html').match(/class="lgn">([^<]*)</)[1].replace('{{logN}}', ''), /\d/, `${lang}: the log says how many hours it holds`);
  assert.match(read('Settings.html'), /\{\{ver\}\}<\/span><span class="m">/, `${lang}: something after the version`);
}
// the route line is written into the page: it stays hidden until the mode is known
for (const file of ['live.ts', 'live-tray.ts']) assert.match(readFileSync(new URL('../src/' + file, import.meta.url), 'utf8'), /\.style\.visibility = r \? '' : 'hidden'/, file);
console.log('no samples: the checks of Home, the tray, Routes, Settings and Diagnostics passed in 5 languages');
