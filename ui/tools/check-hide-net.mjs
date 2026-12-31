// What this checks: what "Hide personal info" remembers of the texts of the service (live-hide.ts). The window may be open for weeks:
// the memory has a limit, and what goes is the oldest and never what the service says now, however many programs and addresses come by.
// The log is not remembered at all. While the mode is off nothing is done again for a new text. The service's own words stay what they
// are, a field of the same name with anything else in it does not, and a server is not hidden twice.
// Run: node --experimental-strip-types tools/check-hide-net.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { transformWithOxc } from 'vite';

globalThis.document = { documentElement: { lang: 'en' }, querySelectorAll: () => [] };
let answer; // of the service, to the one method that is asked at the moment
globalThis.window = { __TAURI_INTERNALS__: { invoke: async () => answer() } };
registerHooks({ resolve: (name, from, next) => next(name === './platform' ? name + '.ts' : name, from) });
const { DOTS, hide, invoke, lastSubs, Opened, seal, take } = await import('../src/live-hide.ts');
const ask = (method, say) => { answer = say; return invoke('rpc', { method }).catch(() => {}); };
const hides = (text, why = text) => assert.equal(seal(text), DOTS, `is not hidden: ${why}`), stays = (text) => assert.equal(seal(text), text, `is hidden: ${text}`);
let cleared = 0;
const { clear } = Map.prototype;
Map.prototype.clear = function () { cleared++; clear.call(this); };

// ---- the mode is off: a new text costs no more than to remember it
for (let i = 0; i < 20_000; i++) take('flows.now', { apps: [{ name: `Early ${i} Co`, path: `c:\\early\\${i}.exe` }] });
assert.equal(cleared, 0, `with the mode off the texts of the screen are thrown away, ${cleared} times`);
hide(true);
hides('Early 19999 Co', 'what came while the mode was off');
cleared = 0;
take('apps.list', { apps: Array.from({ length: 500 }, (_, i) => ({ name: `Program ${i} Co` })) });
assert.ok(cleared <= 1, `one answer throws them away ${cleared} times`);

// ---- a list of servers that came once, and then a long stream of other texts
const list = (name) => ({ subs: [{ id: 'u1', name: name + ' family', servers: [{ id: 's1', name: name + ' Berlin 7' }] }] });
// the last answer of its kind has a link: its host is no older than it, though it is written nowhere by itself
take('subs.link', { url: 'https://zqlinkhost.example/s/one' });
take('subs.list', list('Before'));
take('mg://subs', list('Between'));
await ask('subs.list', () => list('Zq'));
await ask('subs.list', () => { throw { code: 'offline', message: 'No answer from zq.example.com' }; }); // what the screens show is still the answer before it
const stream = 60_000;
for (let i = 0; i < stream; i++) {
  take('flows.now', { apps: [{ name: `Flow ${i} Co`, path: `c:\\flow\\${i}.exe` }, ...(i % 300 ? [] : [{ name: 'Comes again Co' }])] });
  if (seal('Comes again Co') !== DOTS) assert.fail(`what keeps coming was forgotten, at ${i}`);
}
hides('Zq Berlin 7', 'a server of the list, after a long stream of programs');
assert.equal(seal('Connected to Zq Berlin 7'), `Connected to ${DOTS}`, 'a server of the list in the middle of a text');
hides('Program 499 Co', 'a program of the list that came once');
hides('No answer from zq.example.com', 'the last error');
hides(`Flow ${stream - 1} Co`, 'the last program');
hides('https://zqlinkhost.example/s/one', 'the link that came once');
hides('zqlinkhost.example', 'the host of the link that came once');
const kept = Array.from({ length: stream }, (_, i) => i).filter((i) => seal(`Flow ${i} Co`) === DOTS);
assert.ok(kept.length < 5000, `${kept.length} texts of the stream are still remembered: there is no limit`);
assert.ok(kept.length > 500 && kept.every((x, i) => x === stream - kept.length + i), 'those that are remembered are not the last ones');
assert.equal(lastSubs()[0].name, 'Zq family', 'the subscriptions are not the ones that came last');
// an answer larger than the limit is remembered whole, and the next one as well
for (const word of ['Large', 'Larger']) {
  take('apps.list', { apps: Array.from({ length: 9000 }, (_, i) => ({ name: `${word} ${i} Co` })) });
  for (const i of [0, 4500, 8999]) hides(`${word} ${i} Co`, 'an answer larger than the limit');
}
stays('Larger 9000 Co');
// a field with nothing in it is no text, wherever it is in the answer
for (const at of ['last', 'first']) {
  const apps = Array.from({ length: 25_000 }, (_, i) => ({ name: `Empty ${at} ${i} Co` }));
  take('apps.list', { apps: at === 'last' ? [...apps, { name: '' }] : [{ name: '' }, ...apps] });
  for (const i of [0, 12_500, 24_999]) hides(`Empty ${at} ${i} Co`, `an answer with an empty text, ${at}`);
}
hides('Zq Berlin 7', 'a server of the list, after a large answer');

// ---- the log: the screen covers it whole, and it does not push out the rest
take('flows.now', { apps: [{ name: 'Seen once Co' }] });
take('flows.now', { apps: [] });
for (let i = 0; i < 20_000; i++) take('mg://log', { level: 'info', src: 'engine', msg: `line ${i} of the log` });
await ask('log.get', () => ({ entries: Array.from({ length: 20_000 }, (_, i) => ({ level: 'info', src: 'engine', msg: `entry ${i} of the log` })) }));
await ask('debug.preview', () => ({ id: 'dbr_x', host: 'zqpreview.example', lines: Array.from({ length: 20_000 }, (_, i) => ({ ts: i, lvl: 'info', src: 'engine', msg: `sent ${i} of the log` })) }));
hides('Seen once Co', 'a text from before a long log');
hides('zqpreview.example', 'what else came with the lines for support');
for (const x of ['line 19999 of the log', 'entry 19999 of the log', 'sent 19999 of the log']) assert.equal(seal(x), x, 'the log is remembered');

// lines of another answer are no log
take('some.report', { lines: ['Zq wrote this', { msg: 'and Zq said that', kv: { to: 'zqsaid.example' } }] });
for (const x of ['Zq wrote this', 'and Zq said that', 'zqsaid.example']) hides(x, 'the lines of another answer');

// ---- a secret that is open in its own place: dots in any other use, and the net knows nothing of it
take('proxy.get', { password: 'zq-7Rf-29qd' });
const open = new Opened('zq-7Rf-29qd');
assert.deepEqual([open.value, `${open}`, seal(String(open))], ['zq-7Rf-29qd', DOTS, DOTS]);
hides('zq-7Rf-29qd', 'the same value in another place');
// and so it is in the templates of the screens (dc.tsx): it can be read where it is the whole of a text, and never in an attribute, in a
// field, or beside other words. There a screen reader hears words, not dots
const dcTsx = new URL('../src/dc.tsx', import.meta.url), { code } = await transformWithOxc(readFileSync(dcTsx, 'utf8'), 'dc.tsx');
registerHooks({
  resolve: (name, from, next) => next(name === './attrs' || name === './live-hide' ? name + '.ts' : name, from),
  load: (url, from, next) => (url === dcTsx.href ? { format: 'module', source: code, shortCircuit: true } : next(url, from)),
});
globalThis.Node = { ELEMENT_NODE: 1, TEXT_NODE: 3 };
const words = (nodeValue) => ({ nodeType: 3, nodeValue }), tag = (localName, attributes = {}, ...childNodes) => {
  const e = { nodeType: 1, localName, attributes: Object.entries(attributes).map(([name, value]) => ({ name, value })), childNodes, getAttribute: (name) => attributes[name] ?? null };
  for (const x of childNodes) x.parentElement = e;
  return e;
};
let drawn;
document.createElement = () => ({ content: { childNodes: [drawn] } });
const { compileTemplate } = await import(dcTsx.href), { renderToStaticMarkup } = await import('react-dom/server');
const html = (node) => { drawn = node; return renderToStaticMarkup(compileTemplate('')({ s: open })); };
assert.ok(html(tag('b', {}, words(' {{s}} '))).includes('zq-7Rf-29qd'), 'the opened value is not in its own place');
for (const hole of ['{{s}}', 'Password {{ s }}, open']) {
  for (const name of ['title', 'alt', 'placeholder', 'aria-label', 'aria-description', 'aria-valuetext', 'value', 'href', 'src', 'data-x', 'class', 'id', 'style']) for (const kind of ['input', 'a']) {
    const out = html(tag(kind, { [name]: name === 'style' ? '--x: ' + hole : hole }));
    assert.ok(!out.includes('7Rf'), `the opened value is in ${name}="${hole}": ${out}`);
    if (/^(title|alt|placeholder|aria-.*)$/.test(name)) assert.ok(out.includes('Personal info hidden') && !out.includes('••'), `${name}="${hole}" is read as ${out}`);
  }
}
for (const [what, out] of [['in the middle of a text', html(tag('b', {}, words('Password {{s}}, open')))], ['twice in a text', html(tag('b', {}, words('{{s}}{{s}}')))], ['put together with other words', html(tag('b', {}, words(open + '!')))]]) {
  assert.ok(!out.includes('7Rf') && out.includes(DOTS), `the opened value is seen ${what}: ${out}`);
}

// ---- words of the service that are words of the screens too, and the same fields with something else
take('damaged.get', { settings: false, routes: 'part', subs: false });
take('damaged.get', { settings: false, routes: 'all', subs: false });
for (const clock of ['ok', 'off', 'unknown']) take('mg://diag', { state: 'done', result: { clock } });
take('mg://subs', { subs: [{ id: 'u2', kind: 'links', name: 'Servers', servers: [] }] });
for (const x of ['part', 'all', 'ok', 'off', 'unknown', 'Servers']) stays(x);
take('some.new', { routes: 'myhome', clock: 'kitchen' });
take('some.other', { routes: ['work-vpn', 'cottage'] });
for (const x of ['myhome', 'kitchen', 'work-vpn', 'cottage']) hides(x);

// ---- "Germany 2" is how the screens call a server while names are hidden: that is not hidden once more
take('mg://subs', { subs: [{ id: 'u1', name: 'Zq', servers: [{ id: 's1', name: 'Germany 2' }, { id: 's2', name: 'Germany' }, { id: 's3', name: 'Germany 2 Zq' }, { id: 's4', name: 'Zqland 2' }] }] });
for (const x of ['Germany 2', 'Germany', 'Connected to Germany 2']) stays(x);
for (const x of ['Germany 2 Zq', 'Zqland 2']) hides(x);
// a name that begins with another one goes whole
take('some.names', { list: ['Zq Oslo', 'Zq Oslo East', 'Zq Oslo East 12'] });
assert.equal(seal('From Zq Oslo East 12 to Zq Oslo'), `From ${DOTS} to ${DOTS}`);
console.log('ok');
