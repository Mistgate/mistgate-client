// What this checks: every outcome of the bypass that docs/ipc.md names is drawn with words on the Bypass and its
// Routes; and a service that the check found closed (or whose
// download freezes: `stalls`) is not said to open, nor counted among those that do. The design goes by the first part of a
// service, so that is what the check looks at: a freeze of another part is told in the row of that part only. It runs the app's own code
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
const part = (home) => home.svcs[0].parts[1].c; // the row of a part that is not the first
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
  }
}
console.log(`ok: ${OUTCOMES.length} outcomes`);
process.exit(0);
