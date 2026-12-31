// What this checks: the file of settings for another PC. What is in it and what never is, that it comes back as it was, that a
// foreign, a damaged or a newer file changes nothing, what is said to change, and that the groups are put in place and back
// one by one, with "Always" only after a question. Run: node --experimental-strip-types tools/check-transfer.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { GROUPS, LANGS, weaker, changes, count, fileOf, killMove, partsOf, put, read, wasOf } from '../src/transfer.ts';

const settings = (more = {}) => ({
  kill_switch: 'while', route_mode: 'smart', route_region: 'ru', dns: '9.9.9.9,2620:fe::fe', lan: true, protocol: 'awg', proxy: true, proxy_lan: true, proxy_socks_port: 1080,
  autoconnect: true, last_server: 'SERVER', last_sub: 'SUB', mtu: 1300, mode: 'bypass', ...more,
});
const rules = {
  direct: { collections: ['geosite:vk'], sites: ['bank.example', 'xn--e1afmkfd.xn--p1ai'], apps: ['c:\\games\\game one.exe'] },
  vpn: { collections: ['list:https://lists.example/a.lst'], sites: ['video.example'], apps: [] },
  block: { collections: ['geosite:category-ads-all'], sites: [], apps: [] }, bypass: { collections: ['service:chat'], sites: [], apps: [] },
};
const now = partsOf(settings(), rules, { theme: 'light', lang: 'ru' });
const text = fileOf(now), ok = (t) => { const r = read(t); assert.equal(r.is, 'ok', t.slice(0, 200)); return r.parts; };

// ---- the file
assert.deepEqual(ok(text), now, 'the file comes back as it was');
assert.deepEqual(ok('\uFEFF' + text), now, 'an editor has put its mark before it');
assert.deepEqual(Object.keys(JSON.parse(text)).sort(), ['apps', 'dns', 'look', 'mistgate', 'mode', 'sites', 'version'], 'nothing else is in the file');
for (const never of ['SERVER', 'SUB', 'awg', 'proxy', '1080', 'lan"', 'autoconnect', '1300', 'bypass', 'service:']) assert.ok(!text.includes(never), `"${never}" is in the file`);
assert.deepEqual(changes(now, ok(text)), [], 'the same settings: nothing to change');
assert.deepEqual(ok(fileOf(partsOf({ kill_switch: 'off', route_mode: 'all', route_region: 'auto' }, {}, { theme: '', lang: 'en' }))).dns, 'auto', 'a service that says less');
const langs = /LANGS = (\[[^\]]*\])/.exec(readFileSync(new URL('../src/screens/index.ts', import.meta.url), 'utf8'))?.[1];
assert.deepEqual([...LANGS].sort(), JSON.parse(langs.replaceAll("'", '"')).sort(), 'the languages are those of the window');

// ---- a file of someone else
const edit = (f) => { const x = JSON.parse(text); return JSON.stringify(f(x) ?? x); };
for (const t of ['', 'x', '[]', 'null', '1', '{}', text.slice(0, -5), JSON.stringify({ mistgate: 'settings', version: 1 }), JSON.stringify(settings())]) assert.equal(read(t).is, 'bad', t.slice(0, 60));
for (const version of [0, -1, 1.5, '1', null]) assert.equal(read(edit((x) => { x.version = version; })).is, 'bad', `version ${version}`);
assert.equal(read(edit((x) => { x.version = 2; x.dns = {}; })).is, 'newer', 'a newer file is not read any further');
const WRONG = {
  dns: ['', '1.1.1', '1.1.1.256', '01.1.1.1', '127.0.0.1', '0.0.0.0', '::', '::1', '::ffff:127.0.0.1', '::ffff:0.0.0.0', 'fe80::1%5', 'dns.example', 'https://dns.example/q', '1.1.1.1,8.8.8.8,9.9.9.9', '1.1.1.1,', 'AUTO', 5, null, ['1.1.1.1']],
  site: ['', ' a.example', 'a b.example', 'https://a.example', '-a.example', 'a-.example', 'a..example', '*.example', 'a.example/x', 'a_b.example', 'x'.repeat(64) + '.example', 'я'.repeat(63) + '.example', 'пример рф', 'а/б.example', 'при\u0001мер.рф', '-пример.рф', 'пример..рф', 'при*мер.рф', ('x'.repeat(60) + '.').repeat(5) + 'example', 1, null],
  collection: ['', 'geosite:', 'geosite:A', 'geosite:../x', 'geosite:' + 'a'.repeat(49), 'service:chat', 'list:http://a.example/x', 'list:https://me:pw@a.example/x', 'list:file:///c:/x', 'list:https://a.example/' + 'x'.repeat(500), 'x', {}],
  app: ['', 'game.exe', '\\\\host\\share\\a.exe', '\\\\?\\c:\\a.exe', 'c:a.exe', 'c:\\a.bat', 'c:\\.exe', 'c:\\x\\..\\a.exe', 'c:\\x\\\\a.exe', 'c:\\x \\a.exe', 'c:\\x.\\a.exe', 'c:\\a.exe:b.exe', 'c:\\a?.exe', 'c:\\a\n.exe', ' c:\\a.exe', 'c:\\' + 'x'.repeat(520) + '.exe', 'c:\\' + 'я'.repeat(260) + '.exe', 7],
  route_mode: ['', 'bypass', null], route_region: ['', 'RU', 'rus', 1], kill_switch: ['', 'Always', true], theme: ['', 'blue', null], lang: ['', 'de', '../ru', 1],
};
const SET = {
  dns: (x, v) => { x.dns = v; }, site: (x, v) => { x.sites.block.sites = ['a.example', v]; }, collection: (x, v) => { x.sites.vpn.collections = [v]; }, app: (x, v) => { x.apps.vpn = [v]; },
  route_mode: (x, v) => { x.mode.route_mode = v; }, route_region: (x, v) => { x.mode.route_region = v; }, kill_switch: (x, v) => { x.mode.kill_switch = v; }, theme: (x, v) => { x.look.theme = v; }, lang: (x, v) => { x.look.lang = v; },
};
for (const [key, values] of Object.entries(WRONG)) for (const v of values) assert.equal(read(edit((x) => SET[key](x, v))).is, 'bad', `${key}: ${JSON.stringify(v)?.slice(0, 80)}`);
const RIGHT = { dns: ['auto', '1.1.1.1', '1.1.1.1, 8.8.8.8', '2001:db8::1', '192.168.1.1'], site: ['localhost', 'пример.рф', 'a-b.example', 'نامه‌ای.com', 'می‌خواهم.example', '۱۲۳.example', 'भारत१.example', 'paral·lel.cat', 'ポケット・モンスター.jp', 'קוֹל׳.example', 'i❤.ws', 'я'.repeat(50) + '.example'], collection: ['geosite:category-bank-ru', 'geosite:geolocation-!cn', 'list:https://lists.example', 'list:https://lists.example/'], app: ['C:/Program Files (x86)/A.B/a.EXE', 'd:\\игры\\игра.exe'], route_region: ['auto', 'none', 'ir'] };
for (const [key, values] of Object.entries(RIGHT)) for (const v of values) ok(edit((x) => SET[key](x, v)));
for (const [most, put] of [[500, (x, n) => { x.sites.vpn.sites = Array.from({ length: n }, (_, i) => `s${i}.example`); }], [200, (x, n) => { x.sites.vpn.collections = Array.from({ length: n }, (_, i) => `geosite:s${i}`); }], [200, (x, n) => { x.apps.vpn = Array.from({ length: n }, (_, i) => `c:\\a${i}.exe`); }]]) {
  ok(edit((x) => put(x, most))); assert.equal(read(edit((x) => put(x, most + 1))).is, 'bad', `more than ${most}`);
}
for (const cut of ['direct', 'vpn', 'block']) assert.equal(read(edit((x) => { delete x.sites[cut]; })).is, 'bad', `the rules without "${cut}"`);
const odd = ok(edit((x) => { x.proxy_lan = true; x.subscription = 'https://x.example/s'; x.mode.lan = true; x.apps.block = ['c:\\a.exe']; x.sites.vpn.apps = ['c:\\a.exe']; x.look.url = 'x'; }));
assert.deepEqual(odd, now, 'what this version does not know is left out');
assert.deepEqual(Object.keys(ok(edit((x) => ({ mistgate: x.mistgate, version: 1, dns: x.dns })))), ['dns'], 'a file with one group');

const later = () => ({ ...now, mode: { route_mode: 'all', route_region: 'auto', kill_switch: 'off' } });
// ---- a Mac: no kill switch and no rules for programs
const macNow = partsOf(settings({ kill_switch: 'off' }), rules, { theme: 'light', lang: 'ru' }), macText = fileOf(macNow, true);
const onMac = (t) => { const r = read(t, true); assert.equal(r.is, 'ok'); return r.parts; };
const { apps: _, ...noApps } = now, bare = { ...noApps, mode: { route_mode: 'smart', route_region: 'ru' } };
assert.deepEqual(onMac(macText), bare, 'from a Mac to a Mac: the file comes back as it was');
assert.deepEqual(ok(macText), bare, 'from a Mac to Windows: nothing about the kill switch or the programs');
assert.deepEqual(onMac(text), bare, 'from Windows to a Mac: the same two are left out');
assert.deepEqual(changes(now, ok(macText)), [], 'they are no difference on Windows');
assert.deepEqual(changes(macNow, onMac(text)), [], 'nor on a Mac');
assert.equal(killMove(now, ok(macText)), null, 'a file from a Mac offers to weaken the kill switch of Windows');
assert.equal(killMove(macNow, onMac(text)), null);
assert.equal(JSON.parse(macText).mode.kill_switch, 'off', 'a version from before the Mac would call the file foreign');
assert.ok(!('apps' in JSON.parse(macText)), 'a version from before the Mac would offer to clear the programs of Windows');
assert.equal(read(edit((x) => SET.app(x, 'game.exe')), true).is, 'bad', 'a wrong value makes the file foreign on a Mac too');
assert.equal(read(edit((x) => { x.mode.no_kill_switch = true; x.mode.kill_switch = 'no'; })).is, 'bad');
assert.deepEqual(onMac(edit((x) => ({ mistgate: x.mistgate, version: 1, apps: x.apps }))), {}, 'only programs in it: a file of ours with nothing for a Mac');
{
  const asked = [], call = async (_, params) => { asked.push(params); };
  const file = ok(edit.call(null, () => { const x = JSON.parse(macText); x.mode.route_mode = 'all'; return x; }));
  assert.deepEqual(changes(now, file), ['mode']);
  const here = { ...now, mode: { ...now.mode, kill_switch: 'always' } }, was = wasOf(here, file, 'mode', {});
  assert.deepEqual(wasOf(now, now, 'mode', was).mode, { route_mode: 'smart', route_region: 'ru', kill_switch: 'while' }, 'a file from Windows after one from a Mac: the kill switch is put back too');
  assert.deepEqual(wasOf(later(), now, 'mode', now), now, 'what was there before the first file stays');
  await put(file, ['mode'], 'always', call, () => {});
  await put(was, ['mode'], 'always', call, () => {}, true);
  const win = await put(onMac(edit((x) => { x.mode.kill_switch = 'always'; })), ['mode'], 'off', call, () => {});
  assert.deepEqual(asked, [{ route_mode: 'all', route_region: 'ru' }, { route_mode: 'smart', route_region: 'ru' }, { route_mode: 'smart', route_region: 'ru' }], 'the kill switch is sent neither there nor back');
  assert.ok(win.done.includes('mode') && !win.ask, 'a Mac asks about "Always", which it does not have');
}

// ---- what will change
const other = { ...structuredClone(now), dns: 'auto', mode: { ...now.mode, kill_switch: 'off' } };
assert.deepEqual(changes(now, other), ['dns', 'mode']);
assert.deepEqual(changes(now, { sites: { ...now.sites, direct: { ...now.sites.direct, sites: [...now.sites.direct.sites].reverse() } } }), [], 'the order is no difference');
{ const link = (at) => ({ sites: { ...now.sites, vpn: { ...now.sites.vpn, collections: ['list:https://lists.example/' + at] } } }); assert.deepEqual([changes({ ...now, ...link('A') }, link('a')), changes({ ...now, ...link('A') }, link('A'))], [['sites'], []], 'two links that differ in a letter'); }
assert.deepEqual([['always', 'while'], ['while', 'off'], ['off', 'while'], null].map(weaker), [true, true, false, false]);
assert.deepEqual([count(now, 'sites'), count(now, 'apps'), count(now, 'dns')], [6, 1, null]);
assert.deepEqual([killMove(now, other), killMove(now, now), killMove(now, { dns: 'auto' })], [['while', 'off'], null, null], 'a weaker kill switch is said');

// ---- in place, and back
const none = { lost: [], down: false }; // no answer that did not come
const rig = (refuse = () => false, code = 'service_error') => { const sent = []; return { sent, call: async (method, params) => { if (refuse(method, params)) throw { code }; sent.push([method, params]); }, look: (x) => sent.push(['look', x]) }; };
let r = rig();
assert.deepEqual(await put(now, [...GROUPS], 'off', r.call, r.look), { done: [...GROUPS], failed: [], ...none, ask: false });
assert.deepEqual(r.sent, [
  ['routes.set', now.sites], ['routes.set', { direct: { apps: now.apps.direct }, vpn: { apps: [] } }], ['settings.set', { dns: now.dns }],
  ['settings.set', { route_mode: 'smart', route_region: 'ru', kill_switch: 'while' }], ['look', now.look]]);
r = rig(); await put(now, ['dns'], 'off', r.call, r.look);
assert.deepEqual(r.sent, [['settings.set', { dns: now.dns }]], 'a group that is off is not touched');
const always = { ...now, mode: { ...now.mode, kill_switch: 'always' } };
r = rig();
assert.equal((await put(always, ['mode'], 'while', r.call, r.look)).ask, true);
assert.deepEqual(r.sent, [['settings.set', { route_mode: 'smart', route_region: 'ru' }]], '"Always" waits for the answer');
r = rig(); assert.equal((await put(always, ['mode'], 'always', r.call, r.look)).ask, false, 'it is on already');
r = rig(); assert.equal((await put(always, ['mode'], 'off', r.call, r.look, true)).ask, false);
assert.equal(r.sent[0][1].kill_switch, 'always', 'their own earlier choice comes back without a question');
r = rig((m, p) => 'dns' in p || m === 'routes.set' && 'block' in p);
assert.deepEqual(await put(now, [...GROUPS], 'off', r.call, r.look), { done: ['apps', 'mode', 'look'], failed: ['sites', 'dns'], ...none, ask: false }, 'what is refused stops no other');
r = rig(() => true);
assert.deepEqual(await put(always, ['sites', 'mode'], 'off', r.call, r.look), { done: [], failed: ['sites', 'mode'], ...none, ask: false }, 'no question about what was refused');
for (const [code, down] of [['service_down', true], ['timeout', true], ['protocol_error', false]]) {
  r = rig((m) => m === 'routes.set', code);
  assert.deepEqual(await put(now, ['sites', 'dns'], 'off', r.call, r.look), { done: ['dns'], failed: ['sites'], lost: ['sites'], down, ask: false }, `${code}: it may be done all the same`);
}
let n = 0; r = rig((m) => m === 'routes.set'); r.call = async () => { throw { code: n++ ? 'service_error' : 'timeout' }; };
assert.deepEqual(await put(now, ['sites', 'dns'], 'off', r.call, r.look), { done: [], failed: ['sites', 'dns'], lost: ['sites'], down: false, ask: false }, 'one was refused: the service is not silent');
console.log('the settings file: what is in it, foreign, damaged and newer ones, what changes, in place and back passed');
