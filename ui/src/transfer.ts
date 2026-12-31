// The settings as a file for another PC: what goes in, what is taken out, what changes and how it is put back. The file is
// foreign data: it may come from anyone. Every value is checked by the service's own rules before anything is shown; one wrong
// value and the file is no file of ours, a newer one is not read at all, and what this version does not know is left out.
// Never in the file: subscriptions, keys, the server, the proxy with its password and ports, the home network, the starts.
// A Mac has no kill switch and no rules for programs yet. Its file says so, and a file that has them gives a Mac the rest: the
// other settings are put in place, and what one of the two does not have is changed on neither. mac: whether this is one.
export const GROUPS = ['sites', 'apps', 'dns', 'mode', 'look'] as const;
export type Group = (typeof GROUPS)[number];
type Lists = { collections: string[]; sites: string[] };
type Kill = 'off' | 'while' | 'always';
export type Parts = {
  sites: { direct: Lists; vpn: Lists; block: Lists };
  apps: { direct: string[]; vpn: string[] };
  dns: string;
  mode: { route_mode: string; route_region: string; kill_switch?: Kill }; // none: of a computer that has none
  look: { theme: string; lang: string };
};
type Selection = { collections?: string[] | null; sites?: string[] | null; apps?: string[] | null };
type Settings = { dns?: string; route_mode: string; route_region: string; kill_switch: Kill };
type Rules = { direct?: Selection; vpn?: Selection; block?: Selection };

const VERSION = 1;
export const MOST = 1 << 20; // the file's size in bytes; the window's shell reads no more
export const KILL: Kill[] = ['off', 'while', 'always'];
export const LANGS = ['en', 'ru', 'tr', 'zh', 'fa'], THEMES = ['dark', 'light'];

export function partsOf(s: Settings, r: Rules, look: { theme: string; lang: string }): Parts {
  const lists = (x?: Selection): Lists => ({ collections: x?.collections ?? [], sites: x?.sites ?? [] });
  return {
    sites: { direct: lists(r.direct), vpn: lists(r.vpn), block: lists(r.block) },
    apps: { direct: r.direct?.apps ?? [], vpn: r.vpn?.apps ?? [] },
    dns: s.dns ?? 'auto',
    mode: { route_mode: s.route_mode, route_region: s.route_region, kill_switch: s.kill_switch },
    look: { theme: look.theme || 'dark', lang: look.lang },
  };
}
// A version from before the Mac reads no file without a kill switch in its mode: a Mac's says "off", and beside it that there is none.
export const fileOf = ({ apps, ...parts }: Parts, mac = false) => JSON.stringify(mac
  ? { mistgate: 'settings', version: VERSION, ...parts, mode: { ...parts.mode, no_kill_switch: true } }
  : { mistgate: 'settings', version: VERSION, sites: parts.sites, apps, dns: parts.dns, mode: parts.mode, look: parts.look }, null, 2) + '\n';

const isObject = (x: unknown): x is Record<string, unknown> => typeof x === 'object' && x !== null && !Array.isArray(x);
const bytes = (x: string) => new TextEncoder().encode(x).length;
// The service gives names in their own letters, and those have more in them than letters and digits (ZWNJ in Farsi, a middle dot):
// its IDNA has the last word, and what it refuses is said as not applied. Here: the length on the wire, and what no name has.
const site = (x: string) => {
  let wire = x.toLowerCase();
  if (/[^\x00-\x7f]/.test(x)) try { wire = new URL(`https://${x}/`).hostname; } catch { /* the service will say */ }
  return wire.length <= 253 && !/[\p{Cc}\p{Z}/:\\?#@]/u.test(x) && x.split('.').every((label) => label && !label.startsWith('-') && !label.endsWith('-'))
    && wire.split('.').every((label) => label.length <= 63 && !/[^a-z0-9\x80-\u{10ffff}-]/u.test(label));
};
const collection = (x: string) => {
  if (/^geosite:[a-z0-9!@-]{1,48}$/.test(x)) return true;
  if (!x.startsWith('list:') || bytes(x) > 517 || !/^https:\/\/[^\s/]+(\/\S*)?$/.test(x.slice(5))) return false; // the field for a list's link wants a path, the service does not
  try { const u = new URL(x.slice(5)); return u.protocol === 'https:' && !u.username && !u.password; } catch { return false; }
};
const program = (x: string) => bytes(x) <= 512 && x.trim() === x && !/[\p{Cc}<>"|?*]/u.test(x) && /^[a-z]:[\\/]/i.test(x) && /[^\\/]\.exe$/i.test(x)
  && x.slice(3).split(/[\\/]/).every((part, i, all) => part && !part.includes(':') && !part.endsWith(' ') && (i === all.length - 1 || !part.endsWith('.')));
const address = (x: string) => {
  if (/^(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(?:\.(?!$)|$)){4}$/.test(x)) return !x.startsWith('127.') && x !== '0.0.0.0';
  if (!/^[0-9a-f:.]+$/i.test(x) || !x.includes(':')) return false;
  try {
    const host = new URL(`http://[${x}]/`).hostname.slice(1, -1), v4 = /^::ffff:([0-9a-f]+):[0-9a-f]+$/.exec(host);
    return host !== '::' && host !== '::1' && !(v4 && (parseInt(v4[1], 16) >> 8 === 127 || host === '::ffff:0:0'));
  } catch { return false; }
};
const dns = (x: string) => x === 'auto' || x.split(',').length <= 2 && x.split(',').every((a) => address(a.trim()));

export type Read = { is: 'bad' } | { is: 'newer' } | { is: 'ok'; parts: Partial<Parts> };
export function read(text: string, mac = false): Read {
  const wrong = () => { throw new Error(); };
  const all = (x: unknown, most: number, ok: (s: string) => boolean): string[] =>
    (Array.isArray(x) && x.length <= most && x.every((s) => typeof s === 'string' && ok(s)) ? [...new Set(x as string[])] : wrong() as never);
  const of = (x: unknown): Record<string, unknown> => (isObject(x) ? x : wrong() as never);
  const one = <T extends string>(x: unknown, ok: (s: string) => boolean): T => (typeof x === 'string' && ok(x) ? x as T : wrong() as never);
  const lists = (x: unknown): Lists => ({ collections: all(of(x).collections, 200, collection), sites: all(of(x).sites, 500, site) });
  try {
    const f = of(JSON.parse(text.replace(/^\uFEFF/, '')));
    if (f.mistgate !== 'settings' || !Number.isInteger(f.version) || (f.version as number) < 1) return { is: 'bad' };
    if ((f.version as number) > VERSION) return { is: 'newer' };
    const parts: Partial<Parts> = {};
    if ('sites' in f) { const x = of(f.sites); parts.sites = { direct: lists(x.direct), vpn: lists(x.vpn), block: lists(x.block) }; }
    if ('apps' in f) { const x = of(f.apps); parts.apps = { direct: all(x.direct, 200, program), vpn: all(x.vpn, 200, program) }; }
    if ('dns' in f) parts.dns = one(f.dns, dns);
    if ('mode' in f) {
      const x = of(f.mode), kill = one<Kill>(x.kill_switch, (s) => (KILL as string[]).includes(s));
      parts.mode = {
        route_mode: one(x.route_mode, (s) => ['all', 'smart', 'selected'].includes(s)), route_region: one(x.route_region, (s) => /^(auto|none|[a-z]{2})$/.test(s)),
        ...(mac || x.no_kill_switch === true ? {} : { kill_switch: kill }),
      };
    }
    if ('look' in f) { const x = of(f.look); parts.look = { theme: one(x.theme, (s) => THEMES.includes(s)), lang: one(x.lang, (s) => LANGS.includes(s)) }; }
    if (!Object.keys(parts).length) return { is: 'bad' };
    if (mac) delete parts.apps; // checked all the same: a file with a wrong value is no file of ours anywhere
    return { is: 'ok', parts };
  } catch { return { is: 'bad' }; }
}

// What a file, read already, has and a Mac does not take: the kill switch when it is on, and the rules for programs
export const leftOut = (text: string) => {
  const { mode, apps } = JSON.parse(text.replace(/^\uFEFF/, ''));
  return { kill: !!mode && mode.no_kill_switch !== true && mode.kill_switch !== 'off', apps: !!apps && apps.direct.length + apps.vpn.length > 0 };
};

// the order of a list is no difference, nor is the case of a letter, but for the link of a list
const plain = (x: unknown): unknown => (Array.isArray(x) ? [...x].map((s) => (String(s).startsWith('list:') ? s : String(s).toLowerCase())).sort() : isObject(x) ? Object.keys(x).sort().map((k) => [k, plain(x[k])]) : x);
const same = (a: unknown, b: unknown) => JSON.stringify([plain(a)]) === JSON.stringify([plain(b)]);
// what is here, as far as the file can change it: the kill switch is not a part of it when the file has none
export const inReach = (now: Parts, file: Partial<Parts>): Parts => {
  if (!file.mode || file.mode.kill_switch) return now;
  const { kill_switch: _, ...mode } = now.mode;
  return { ...now, mode };
};
// What a group is put back to: as it was before the first of the files. The kill switch comes with the first file that has one.
export const wasOf = (now: Parts, file: Partial<Parts>, g: Group, was: Partial<Parts>): Partial<Parts> => {
  const here = inReach(now, file);
  return { [g]: here[g], ...was, ...(g === 'mode' && was.mode ? { mode: { ...here.mode, ...was.mode } } : {}) };
};
export const changes = (now: Parts, file: Partial<Parts>): Group[] => GROUPS.filter((g) => file[g] !== undefined && !same(inReach(now, file)[g], file[g]));

// How many rules a group of the file has: they take the place of those that are here
export const count = (file: Partial<Parts>, g: Group) => {
  if (g === 'sites' && file.sites) return Object.values(file.sites).reduce((n, x) => n + x.collections.length + x.sites.length, 0);
  return g === 'apps' && file.apps ? file.apps.direct.length + file.apps.vpn.length : null;
};
// The kill switch that would be changed, for the sheet to say it: from the one that is on to the file's
export const killMove = ({ mode: { kill_switch: now } }: Parts, { mode }: Partial<Parts>): [Kill, Kill] | null =>
  (now && mode?.kill_switch && mode.kill_switch !== now ? [now, mode.kill_switch] : null);

export const weaker = (move: [Kill, Kill] | null) => !!move && KILL.indexOf(move[1]) < KILL.indexOf(move[0]);

type Call = (method: string, params: object) => Promise<unknown>;
// lost: those of failed whose answer did not come, or could not be read: the service may have done it all the same.
// down: nothing failed for another reason than its silence
export type Done = { done: Group[]; failed: Group[]; lost: Group[]; down: boolean; ask: boolean };
export const silent = (e: any) => e?.code === 'service_down' || e?.code === 'timeout';
// Puts the chosen groups in place, each by itself: one that is refused stops no other. "Always" is not switched on here: ask says
// that the person is to be asked (sure: they have been, or it is their own earlier choice that comes back). step: what becomes of a group, as it does.
export type Step = 'sent' | 'done' | 'lost' | 'refused';
export async function put(file: Partial<Parts>, groups: Group[], now: Kill | undefined, call: Call, look: (x: Parts['look']) => void, sure = false, step: (g: Group, is: Step) => void = () => {}): Promise<Done> {
  const out: Done = { done: [], failed: [], lost: [], down: true, ask: false };
  for (const g of GROUPS) {
    if (!groups.includes(g) || file[g] === undefined) continue;
    let ask = false;
    step(g, 'sent');
    try {
      if (g === 'sites') await call('routes.set', file.sites!);
      else if (g === 'apps') await call('routes.set', { direct: { apps: file.apps!.direct }, vpn: { apps: file.apps!.vpn } });
      else if (g === 'dns') await call('settings.set', { dns: file.dns });
      else if (g === 'mode') {
        const { kill_switch, ...rest } = file.mode!;
        ask = kill_switch === 'always' && now !== 'always' && !sure;
        await call('settings.set', ask || !kill_switch ? rest : { ...rest, kill_switch });
      } else look(file.look!);
      out.done.push(g);
      out.ask ||= ask;
      step(g, 'done');
    } catch (e: any) {
      out.failed.push(g);
      const lost = silent(e) || e?.code === 'protocol_error';
      if (lost) out.lost.push(g);
      step(g, lost ? 'lost' : 'refused');
      out.down &&= silent(e);
    }
  }
  out.down &&= out.failed.length > 0;
  return out;
}
