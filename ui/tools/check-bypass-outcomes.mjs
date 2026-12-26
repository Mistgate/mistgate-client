// What this checks: every outcome of the bypass that docs/ipc.md names is drawn with words on the Bypass and its
// Routes; and a service that the check found closed (or whose download freezes: `stalls`) is not said to open, nor counted
// among those that do. The design goes by the first part of a service, so a part closed further down is told in its row
// only; a download that freezes in any part marks the whole service, in words of its own. While a check runs, the parts that
// are ready are counted and drawn as such wherever they stand. It runs the app's own code
// (ui/src/live-bypass.ts over the design's logic) against a stand-in of the service.
// Run: node --experimental-strip-types tools/check-bypass-outcomes.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';

// as in check-why.mjs: what Vite does for the app's sources
registerHooks({
  resolve: (name, from, next) => next(name.startsWith('.') && from.parentURL?.endsWith('.ts') && !/\.(ts|json|css)$/.test(name) ? name + (name === './dc' ? '.tsx' : '.ts') : name, from),
  load(url, from, next) {
    const source = url.endsWith('/src/flags.ts') ? 'export const FLAG = {};' : url.endsWith('/src/dc.tsx') ? 'export class DCLogic {} export const register = () => {};' : url.endsWith('.css') ? ''
      : url.endsWith('.json') ? `const j = ${readFileSync(new URL(url), 'utf8')}; export default j; export const version = j.version;` : null;
    return source === null ? next(url, from) : { format: 'module', source, shortCircuit: true };
  },
});
const none = () => {}, handlers = [], events = {};
let answer = {};
globalThis.document = { documentElement: { lang: 'en' }, hidden: false, addEventListener: none, removeEventListener: none, querySelector: () => null, querySelectorAll: () => [] };
globalThis.localStorage = { getItem: () => null, setItem: none };
globalThis.requestAnimationFrame = () => 0;
globalThis.window = { addEventListener: none, removeEventListener: none, dispatchEvent: none, setInterval: none, clearInterval: none, clearTimeout, setTimeout, __TAURI_EVENT_PLUGIN_INTERNALS__: { unregisterListener: none }, __TAURI_INTERNALS__: {
  transformCallback: (f) => handlers.push(f) - 1,
  invoke: async (cmd, a) => {
    if (cmd === 'plugin:event|listen') { (events[a.event] ??= []).push(handlers[a.handler]); return 0; }
    return answer[cmd === 'rpc' ? a.method : cmd] ?? {};
  },
} };
const { liveBypass, liveRoutesBypass } = await import('../src/live-bypass.ts');
const { words } = await import('../src/live-i18n.ts');
class DCLogic { constructor(props) { this.props = props; this.state = {}; } setState(s) { Object.assign(this.state, s); } forceUpdate() {} }
const screen = (lang, file) => {
  const code = readFileSync(new URL(`../src/screens/${lang}/${file}.logic.js`, import.meta.url), 'utf8').replace(/^\s*import .*$/gm, '').replace(/export default /, '');
  return new Function('DCLogic', `${code}\nreturn ${code.match(/class (\w+)/)[1]};`)(DCLogic);
};

const doc = readFileSync(new URL('../../docs/ipc.md', import.meta.url), 'utf8');
const listed = doc.split('- `outcome` is one of ')[1].split('Only the first')[0].replace(/\([^)]*\)/g, '');
const OUTCOMES = [...listed.matchAll(/`(\w+)`/g)].map((m) => m[1]).filter((o) => o !== 'unsupported'); // a part that is not drawn
const CLOSED = ['address_closed', 'allowlist', 'exhausted', 'stalls', 'no_address'];
for (const o of ['self', 'bypass', ...CLOSED]) assert.ok(OUTCOMES.includes(o), `docs/ipc.md does not name ${o}`);

const at_unix = Math.floor(Date.now() / 1000) - 200;
const state = (outcome) => {
  const result = { outcome, at_unix, ...(outcome === 'bypass' ? { strategy: 6 } : {}) };
  return { active: true, set: { seq: 3, date_unix: at_unix }, network: { kind: 'wifi', known: true, changed_unix: at_unix }, allowlist: false, check: { running: false, first: false, done: 2, total: 2, last_unix: at_unix },
    services: [{ id: 'wa', on: true, parts: [{ id: 'service', ...result }] }], sites: [{ site: 'example.com', ...(outcome === 'quic_off' ? { outcome: 'unchecked' } : result) }], // QUIC is a part of a service only
    catalog: { categories: ['popular'], services: [{ id: 'wa', name: 'WhatsApp', icon: 'chat-bubble', categories: ['popular'], ways: true }] } };
};
const rules = { bypass: { collections: ['service:wa'], sites: ['example.com'] }, direct: { collections: [], sites: [] } };
const WORDS = { // approved by the owner
  ru: ['загрузка обрывается', 'открывается, но загрузка обрывается', 'Интернет-провайдер обрывает загрузку после первых килобайт. Обход не помог, попробуйте VPN'],
  en: ['downloads freeze', 'opens, but downloads freeze', 'Your internet provider cuts downloads off after the first kilobytes. The bypass did not help, try the VPN'],
};
const part = (home) => home.svcs[0].parts[1].c; // the row of a part that is not the first
for (const lang of ['ru', 'en', 'tr', 'zh', 'fa']) {
  document.documentElement.lang = lang;
  assert.ok(words().stalls.length === 3 && words().stalls.every((w) => w.trim()), `${lang}: no words for stalls`);
}
for (const lang of ['ru', 'en']) {
  document.documentElement.lang = lang;
  const Home = liveBypass(screen(lang, 'Bypass')), Routes = liveRoutesBypass(screen(lang, 'RoutesBypass'));
  for (const outcome of OUTCOMES) {
    const b = state(outcome), of = `${outcome}, ${lang}`;
    answer = { 'bypass.get': b, status: { state: 'connected', route: 'bypass' }, 'settings.get': { mode: 'bypass' }, 'routes.get': { rules }, 'subs.list': { subs: [] } };
    const home = new Home({}), routes = new Routes({});
    home.componentDidMount();
    routes.componentDidMount();
    await new Promise(setImmediate);
    for (const f of events['mg://bypass']) f({ payload: b });
    const h = home.renderVals(), [s] = h.svcs, r = routes.renderVals();
    for (const [what, text] of [['the service', s.sub], ['its part', s.parts[0].o], ['its chip', s.chipT], ['the chip of the site', h.sites[0].chipT], ['its tile on Routes', r.tiles[0].way]])
      assert.ok(text && !/undefined/.test(text), `${of}: no words for ${what}`);
    if (!CLOSED.includes(outcome)) continue;
    assert.equal(s.chipC, 'bad', `${of}: the service is said to open`);
    assert.match(String(h.sumN), /^0\D/, `${of}: the service is counted as open`);
    assert.match(r.tiles[0].cls, /bp-t-bad/, `${of}: the tile on Routes says that it opens`);
    assert.match(r.sites[0].wayC, /bp-w-bad/, `${of}: the site on Routes is not said to be closed`);
    assert.ok(r.sites[0].way, `${of}: no words for the site on Routes`);
    assert.equal(h.sites[0].chipC, 'bad', `${of}: the site is said to open, or not to be checked`);
    assert.ok(h.sites[0].sub, `${of}: an empty line under the site`);
    b.services[0].parts = [{ id: 'service', outcome: 'self', at_unix }, { ...b.services[0].parts[0], id: 'other' }];
    assert.match(part(home.renderVals()), /p-bad/, `${of}: the second part of a service is not said to be closed`);
    if (outcome !== 'stalls') continue;
    const [mark, line, note] = WORDS[lang], capital = mark[0].toUpperCase() + mark.slice(1);
    assert.deepEqual([s.chipT, s.sub, s.noteT, s.hasNote, h.sites[0].chipT, h.sites[0].sub], [mark, line, note, true, mark, line], `${of}: the words of the Bypass`);
    assert.deepEqual([r.tiles[0].way, r.sites[0].way], [capital, capital], `${of}: the words of Routes`);
    assert.doesNotMatch(r.sites[0].meta, /адрес|address/i, `${of}: the line under the site on Routes is that of a closed address`);
    // the site of a service opens and its video freezes: the whole service is marked, its rows stay in their order
    routes.state.dt = 'wa';
    const both = () => { const x = home.renderVals(), y = routes.renderVals(); return { s: x.svcs[0], sumN: String(x.sumN), tile: y.tiles[0], dt: y.dt }; };
    let x = both();
    for (const [where, v] of [['the Bypass', x.s], ['Routes', x.dt]]) {
      assert.deepEqual([v.chipC, v.chipT, v.hasNote, v.noteT], ['bad', mark, true, note], `${of}: a service whose second part freezes, on ${where}`);
      assert.match(v.parts[0].c, /p-self/, `${of}: the rows of the parts have changed places on ${where}`);
      assert.deepEqual([/p-bad/.test(v.parts[1].c), v.parts[1].o], [true, mark], `${of}: the row of the frozen part on ${where}`);
    }
    assert.match(x.sumN, /^0\D/, `${of}: a service whose second part freezes is counted as open`);
    assert.equal(x.tile.way, capital, `${of}: the tile of a service whose second part freezes`);
    // a service that is closed says so, whatever its other part does
    b.services[0].parts[0].outcome = 'address_closed';
    x = both();
    for (const v of [x.s, x.dt]) assert.ok(v.chipC === 'bad' && v.chipT !== mark && v.noteT !== note, `${of}: a closed service is said to open`);
    // while it is being checked for the first time nothing is said of the freeze yet
    b.services[0].parts = [{ id: 'service', outcome: 'self', at_unix, checking: true }, { id: 'other', outcome: 'stalls', at_unix, checking: true }];
    b.check = { ...b.check, running: true, first: true };
    x = both();
    for (const v of [x.s, x.dt]) assert.ok(v.chipT !== mark && !v.hasNote && v.parts.every((p) => p.o !== mark), `${of}: a part that is being checked is said to freeze`);
    assert.notEqual(x.tile.way, capital, `${of}: the tile of a service that is being checked`);
    // the part that freezes is ready last: the services after its own are drawn as ready, in their places, and counted
    const svc = (id, ...parts) => ({ id, on: true, parts: parts.map(([name, o, checking]) => ({ id: name, outcome: o, at_unix, ...(checking ? { checking } : {}) })) });
    b.catalog.services = ['yt', 'dc', 'wa', 'tg'].map((id) => ({ id, name: id, icon: 'x', categories: ['popular'], ways: true }));
    for (const [first, old] of [[true, 'unchecked'], [false, 'self'], [false, 'stalls']]) {
      b.services = [svc('yt', ['site', 'self'], ['video', old, true]), svc('dc', ['chat', 'self'], ['voice', 'self']), svc('wa', ['service', 'address_closed']), { ...svc('tg', ['messages', 'self']), on: false }];
      b.check = { ...b.check, running: true, first };
      const all = { rules: { ...rules, bypass: { ...rules.bypass, collections: ['service:yt', 'service:dc', 'service:wa'] } } };
      for (const f of events['mg://routes']) f({ payload: all });
      await new Promise(setImmediate);
      for (const f of events['mg://bypass']) f({ payload: b });
      const y = home.renderVals(), z = routes.renderVals(), n = /(?<!\d)4\D+5(?!\d)/, at = `${of}, ${old} being checked`;
      assert.deepEqual(y.svcs.map((v) => v.name), ['yt', 'dc', 'wa'], `${at}: the services have changed places`);
      assert.deepEqual([y.segs.length, y.segs[2].c], [3, 'sg-bad'], `${at}: the segments have changed places`);
      for (const [what, text] of [['the head', y.headS], ['the step', y.stepN], ...(first ? [] : [['the button', y.reS]])]) assert.match(String(text), n, `${at}: the count in ${what}`);
      assert.ok(y.svcs.slice(1).every((v) => v.parts.every((p) => !/p-chk|re\b/.test(p.c))), `${at}: a service that is ready is drawn as being checked`);
      // a part that is ready is drawn with its result, also when others of its service, or the one before it, are not
      b.services = [svc('yt', ['site', 'self'], ['video', old, true]), svc('dc', ['chat', old, true], ['voice', 'address_closed']), svc('wa', ['service', 'address_closed'])];
      for (const f of events['mg://bypass']) f({ payload: b });
      routes.state.dt = 'dc';
      const u = home.renderVals();
      assert.match(String(u.headS), /(?<!\d)3\D+5(?!\d)/, `${at}: the count with two services that are not ready`);
      for (const [where, [chat, voice]] of [['the Bypass', u.svcs[1].parts], ['Routes', routes.renderVals().dt.parts]]) {
        assert.match(chat.c, first ? /p-chk/ : /p-re/, `${at}: a part that is not ready is drawn as ready on ${where}`);
        assert.match(voice.c, /^p-bad$/, `${at}: a part that is ready is drawn as being checked on ${where}`);
      }
      // the one that has just come keeps the motion of the design (one that froze before is walked first, so there is none)
      b.services = [svc('dc', ['chat', 'self'], ['voice', old, true])];
      for (const f of events['mg://bypass']) f({ payload: b });
      if (old !== 'stalls') for (const [where, [chat]] of [['the Bypass', home.renderVals().svcs[0].parts], ['Routes', routes.renderVals().dt.parts]]) assert.match(chat.c, /p-in/, `${at}: the motion of a part that has just come on ${where}`);
      // a download that freezes is told so in its row and under the name, while another part of the service is not ready
      for (const before of [[], [svc('yt', ['site', old, true])]]) {
        b.services = [...before, svc('dc', ['chat', 'stalls'], ['voice', old, true])];
        for (const f of events['mg://bypass']) f({ payload: b });
        const d = home.renderVals().svcs.at(-1);
        assert.equal(d.sub, line, `${at}: the line of a service that freezes, ${before.length} before it`);
        for (const [where, [chat]] of [['the Bypass', d.parts], ['Routes', routes.renderVals().dt.parts]]) assert.equal(chat.o, mark, `${at}: the row of a part that freezes on ${where}, ${before.length} before it`);
      }
      b.services = [svc('yt', ['site', old, true]), svc('dc', ['chat', 'address_closed'], ['voice', old, true])];
      for (const f of events['mg://bypass']) f({ payload: b });
      const closed = home.renderVals().svcs[1];
      assert.equal(closed.sub, closed.parts[0].o, `${at}: the line of a service whose first part is ready`);
      if (!first) continue;
      assert.equal(y.svcs[2].chipC, 'bad', `${at}: a closed service waits for the end of the check`);
      assert.match(z.tiles.find((v) => v.name === 'wa').cls, /bp-t-bad/, `${at}: the tile of a closed service waits for the end of the check`);
    }
  }
}
console.log(`ok: ${OUTCOMES.length} outcomes`);
process.exit(0);
