// A Mac build that was given a team (MISTGATE_MAC_TEAM_ID) asks people for an administrator's rights. A library that
// somebody puts into such a window through DYLD_INSERT_LIBRARIES works before our first line does and could use that
// question for a program of its own. The hardened runtime keeps it out, but not on a Mac with System Integrity Protection
// switched off; library validation, when the signature names it too, does so there as well. So a build with a team that
// lacks one of them (codesign --options runtime,library), or has an entitlement, is no build: tauri-bundle.mjs runs this
// on the app and fails with it.
// Run: node tools/check-mac-signature.mjs <Mistgate.app>, with MISTGATE_MAC_TEAM_ID and MISTGATE_MAC_SERVICE_CDHASH.
import { spawnSync } from 'node:child_process';
import { closeSync, existsSync, lstatSync, openSync, readdirSync, readSync, realpathSync } from 'node:fs';
import { join, relative } from 'node:path';
import { pathToFileURL } from 'node:url';

const RUNTIME = 0x10000, LIBRARIES = 0x2000; // CS_RUNTIME, CS_REQUIRE_LV
// The entitlements a program of ours may have. None is needed. Those that open the hardened runtime
// (com.apple.security.cs.*, get-task-allow) must never be here.
const ENTITLEMENTS = [];
const APP = 'Contents/MacOS/mistgate';
const SERVICE = 'Contents/Resources/mistgate-clientd';

function codesign(...args) {
  const { status, stdout, stderr } = spawnSync('/usr/bin/codesign', args, { encoding: 'utf8' });
  return { ok: status === 0, stdout: stdout ?? '', stderr: stderr ?? '' };
}

function isProgram(file) {
  const head = Buffer.alloc(4);
  const from = openSync(file, 'r');
  try { readSync(from, head, 0, 4, 0); } finally { closeSync(from); }
  // Mach-O of 64 and 32 bits in either order, and the file for several kinds of processors
  return ['cffaedfe', 'cefaedfe', 'feedfacf', 'feedface', 'cafebabe', 'cafebabf', 'bebafeca', 'bfbafeca'].includes(head.toString('hex'));
}

const files = (dir) => readdirSync(dir).flatMap((name) => {
  const path = join(dir, name), is = lstatSync(path);
  return is.isDirectory() ? files(path) : is.isFile() ? [path] : [];
});

/** What lets a stranger's code into this program: an empty list is good. */
export function weaknesses(file) {
  const about = codesign('-dvvv', file);
  const flags = [...about.stderr.matchAll(/^CodeDirectory .*\bflags=0x([0-9a-f]+)/gm)];
  if (!about.ok || flags.length !== 1) return ['no signature that can be read'];
  const found = [];
  if (!codesign('--verify', '--strict', file).ok) found.push('its signature is not whole');
  const kinds = spawnSync('/usr/bin/lipo', ['-archs', file], { encoding: 'utf8' });
  if (kinds.status !== 0 || kinds.stdout.trim().split(/\s+/).length !== 1) found.push('not for one kind of processor');
  const has = parseInt(flags[0][1], 16);
  if (!(has & RUNTIME)) found.push('no hardened runtime');
  if (!(has & LIBRARIES)) found.push('no library validation');
  const given = codesign('-d', '--entitlements', '-', '--xml', file);
  const names = [...given.stdout.matchAll(/<key>([^<]*)<\/key>/g)].map((key) => key[1]);
  if (!given.ok || (given.stdout.trim() && !names.length && !/<dict\s*\/>|<dict>\s*<\/dict>/.test(given.stdout))) found.push('entitlements that cannot be read');
  for (const name of names) if (!ENTITLEMENTS.includes(name)) found.push(`the entitlement ${name}`);
  return found;
}

/** Everything that is wrong with the app for this team and this service. */
export function problems(app, team, cdhash) {
  if (!/^[A-Z0-9]{10}$/.test(team ?? '')) return ['MISTGATE_MAC_TEAM_ID is not a team'];
  if (!/^[0-9a-f]{40}$/.test(cdhash ?? '')) return ['MISTGATE_MAC_SERVICE_CDHASH is not a code hash'];
  if (!existsSync(app)) return ['there is no app'];
  const found = [];
  // the same as the window and root ask (ui/src-tauri/src/elevate_mac.rs)
  const byTeam = 'anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists '
    + `and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "${team}"`;
  const signed = (name) => `identifier "${name}" and ${byTeam}`;
  const meets = (path, requirement) => codesign('--verify', '--strict', `-R=${requirement}`, path).ok;
  if (!codesign('--verify', '--strict', '--deep', app).ok) found.push('the app: its signature is not whole');
  if (!meets(app, signed('net.mistgate.client'))) found.push('the app: not signed by the team');
  if (!meets(join(app, SERVICE), `${signed('net.mistgate.clientd')} and cdhash H"${cdhash}"`)) found.push('the service: not the one the window was built for');
  const programs = files(app).filter(isProgram);
  for (const wanted of [APP, SERVICE]) if (!programs.includes(join(app, wanted))) found.push(`${wanted}: not there`);
  for (const file of programs) {
    const wrong = weaknesses(file);
    if (!meets(file, byTeam)) wrong.unshift('not signed by the team');
    found.push(...wrong.map((what) => `${relative(app, file)}: ${what}`));
  }
  return found;
}

if (process.argv[1] && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) { // it may be run through a link
  const found = problems(process.argv[2], process.env.MISTGATE_MAC_TEAM_ID, process.env.MISTGATE_MAC_SERVICE_CDHASH);
  for (const what of found) console.error('not to be given to people:', what);
  if (found.length) process.exit(1);
  console.log('the signature of the Mac app: ok');
}
