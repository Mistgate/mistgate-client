// What this checks: on Home's sign-in cards and the clock's the words never touch the buttons under them, in every language and at the
// window's one size. The words are longer in one language than in another, so the gap is measured where it shows: in a
// browser, on the built pages (dist), between the last line of the text and the first button.
// Run after `pnpm build`: node tools/check-card-gap.mjs   (Chrome or Edge; MG_BROWSER names another one)
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { extname, join, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const LEAST = 28.5; // px: 29, as the design has it, less a rounding
const CARDS = ['cpa', 'cpd', 'cpe', 'clock'], LANGS = ['en', 'ru', 'tr', 'zh', 'fa'];
const ui = fileURLToPath(new URL('..', import.meta.url)), dist = resolve(ui, 'dist');
const [win] = JSON.parse(readFileSync(join(ui, 'src-tauri', 'tauri.conf.json'), 'utf8')).app.windows;
assert.equal(win.resizable, false, 'the window can be resized now: measure its smallest size as well');

const browser = [process.env.MG_BROWSER, ...['ProgramFiles', 'ProgramFiles(x86)'].flatMap((v) => [
  join(process.env[v] ?? '', 'Google/Chrome/Application/chrome.exe'), join(process.env[v] ?? '', 'Microsoft/Edge/Application/msedge.exe')])].find((f) => f && existsSync(f));
assert.ok(browser, 'no Chrome or Edge on this machine');

const TYPES = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' };
const server = createServer((req, res) => {
  const path = decodeURIComponent(new URL(req.url, 'http://x').pathname), file = resolve(dist, '.' + (path === '/' ? '/index.html' : path));
  if (!file.startsWith(dist + sep) || !existsSync(file)) return res.writeHead(404).end();
  res.writeHead(200, { 'content-type': TYPES[extname(file)] ?? 'application/octet-stream' }).end(readFileSync(file));
});
await new Promise((r) => server.listen(0, '127.0.0.1', r));

const profile = mkdtempSync(join(tmpdir(), 'mg-gap-'));
const child = spawn(browser, ['--headless=new', '--remote-debugging-port=0', `--user-data-dir=${profile}`, '--no-first-run', '--disable-background-networking', 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] });
const gone = new Promise((r) => { child.once('exit', r); child.once('error', r); });
try {
  const root = await new Promise((yes, no) => {
    let said = '';
    child.stderr.on('data', (d) => { said += d; const at = /ws:\/\/\S+/.exec(said); if (at) yes(at[0]); });
    child.once('error', no);
    void gone.then(() => no(new Error('the browser ended: ' + said)));
    setTimeout(() => no(new Error('the browser did not start in 60 s: ' + said)), 60_000).unref();
  });
  const pages = await (await fetch(`http://${new URL(root).host}/json/list`)).json();
  const ws = new WebSocket(pages.find((p) => p.type === 'page').webSocketDebuggerUrl);
  await new Promise((yes, no) => { ws.onopen = yes; ws.onerror = () => no(new Error('no connection to the page')); });
  let id = 0;
  const waits = new Map();
  const lost = (why) => { for (const [, tell] of waits) tell({ error: { message: why } }); waits.clear(); };
  ws.onclose = () => lost('the browser is gone');
  setTimeout(() => { lost('no end in 3 minutes'); ws.close(); }, 180_000).unref();
  ws.onmessage = (m) => { const d = JSON.parse(m.data); waits.get(d.id)?.(d); waits.delete(d.id); };
  const send = (method, params = {}) => new Promise((yes, no) => { if (ws.readyState !== 1) return no(new Error(method + ': the browser is gone')); waits.set(++id, (d) => (d.error ? no(new Error(method + ': ' + d.error.message)) : yes(d.result))); ws.send(JSON.stringify({ id, method, params })); });
  await send('Emulation.setDeviceMetricsOverride', { width: win.width, height: win.height, deviceScaleFactor: 1, mobile: false });

  // the card is measured once its fonts are in and its motion is over
  const measure = `(async () => {
    for (let i = 0; !document.querySelector('.fw-tx h2')?.textContent.trim(); i++) { if (i > 200) return { no: 'no card' }; await new Promise((r) => setTimeout(r, 50)); }
    await document.fonts.ready;
    const style = document.createElement('style'); style.textContent = '*,*::before,*::after{animation:none!important;transition:none!important}'; document.head.append(style);
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    const lines = (e) => { const g = document.createRange(); g.selectNodeContents(e); return new Set([...g.getClientRects()].map((x) => Math.round(x.top))).size; };
    const end = (e) => { const g = document.createRange(); g.selectNodeContents(e); return g.getBoundingClientRect().bottom; };
    const h = document.querySelector('.fw-tx h2'), p = document.querySelector('.fw-tx p'), b = document.querySelector('.fw-b .cta');
    if (!p?.textContent.trim() || !b) return { no: 'no text or no button' };
    const under = [...document.querySelectorAll('.fw-bar > *')][0];
    return { words: h.textContent + ' / ' + p.textContent, gap: b.getBoundingClientRect().top - Math.max(end(h), end(p)), h: lines(h), p: lines(p),
      fits: !under || document.querySelector('.fw-b').getBoundingClientRect().bottom <= under.getBoundingClientRect().top };
  })()`;
  const seen = [], bad = [], words = new Map();
  let longest = false;
  for (const lang of LANGS) for (const card of CARDS) {
    const old = (await send('Runtime.evaluate', { expression: 'performance.timeOrigin', returnByValue: true })).result.value;
    await send('Page.navigate', { url: `http://127.0.0.1:${server.address().port}/?screen=Main&shell&conn=${card}&lang=${lang}` });
    for (let i = 0; (await send('Runtime.evaluate', { expression: 'performance.timeOrigin', returnByValue: true })).result.value === old; i++) { assert.ok(i < 200, 'the page did not open'); await new Promise((r) => setTimeout(r, 50)); }
    const got = (await send('Runtime.evaluate', { expression: measure, awaitPromise: true, returnByValue: true })).result.value;
    const name = `${lang} ${card}`;
    assert.ok(got && !got.no, `${name}: ${got?.no ?? 'nothing was measured'}`);
    assert.ok(!words.has(got.words), `${name} shows the words of ${words.get(got.words)}: the page did not take the card or the language`);
    words.set(got.words, name);
    seen.push(`${name} ${got.gap.toFixed(1)}`);
    longest ||= got.h === 2 && got.p === 2;
    if (got.gap < LEAST) bad.push(`${name}: ${got.gap.toFixed(1)} px between the text and the buttons, ${LEAST} is the least`);
    if (!got.fits) bad.push(`${name}: the buttons run into the bar under them`);
  }
  assert.deepEqual(bad, [], bad.join('\n'));
  assert.ok(longest, 'no card has two lines of title and two of text any more: the check does not see the case it is for');
  console.log('gap over the buttons, px:', seen.join(', '));
  await send('Browser.close').catch(() => {});
} finally {
  child.kill();
  await gone;
  server.close();
  rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
}
process.exit(0); // the page's socket is still open
