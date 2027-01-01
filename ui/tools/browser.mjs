// The built pages (dist) in a real browser, for the checks that need one: Chrome or Edge, MG_BROWSER names another.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { existsSync, lstatSync, mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { extname, join, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

// The browser's profile, a folder of its own. A check that was cut off leaves its one behind: those older than a day go first (a check
// has 4 minutes). The name is one that nobody gives by hand, and only such a name goes. What cannot be read or removed fails no check
const PROFILE = 'mg-check-browser-profile-';
export function newProfile(dir) {
  let names = [];
  try { names = readdirSync(dir); } catch { /* none are taken away */ }
  for (const name of names) {
    if (!name.startsWith(PROFILE)) continue;
    try {
      const path = join(dir, name), was = lstatSync(path); // of the thing itself: a link is not a folder
      if (was.isDirectory() && Date.now() - was.mtimeMs > 24 * 3600_000) rmSync(path, { recursive: true, force: true });
    } catch { /* in use, or another check is removing the same */ }
  }
  return mkdtempSync(join(dir, PROFILE));
}

// work({ open, evaluate, send }): open(query) loads the page anew; send is the browser's own protocol (real keys and clicks); before is a script that runs ahead of the page's own; pages: the folder of the built pages, from here
export async function inBrowser({ width, height }, work, before = '', pages = '../dist') {
  const dist = fileURLToPath(new URL(pages, import.meta.url));
  const browser = [process.env.MG_BROWSER, ...['ProgramFiles', 'ProgramFiles(x86)'].flatMap((v) => [
    join(process.env[v] ?? '', 'Google/Chrome/Application/chrome.exe'), join(process.env[v] ?? '', 'Microsoft/Edge/Application/msedge.exe')])].find((f) => f && existsSync(f));
  assert.ok(browser, 'no Chrome or Edge on this machine');

  const TYPES = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' };
  const server = createServer((req, res) => {
    const path = decodeURIComponent(new URL(req.url, 'http://x').pathname), file = resolve(dist, '.' + (path === '/' ? '/index.html' : path));
    if (!file.startsWith(dist + sep) || !existsSync(file)) return res.writeHead(404).end();
    // a file of assets has its hash in the name: read once, however many times a page is opened
    res.writeHead(200, { 'content-type': TYPES[extname(file)] ?? 'application/octet-stream', 'cache-control': path.startsWith('/assets/') ? 'max-age=3600' : 'no-store' }).end(readFileSync(file));
  });
  await new Promise((r) => server.listen(0, '127.0.0.1', r));

  const profile = newProfile(tmpdir());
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
    const tabs = await (await fetch(`http://${new URL(root).host}/json/list`)).json();
    const ws = new WebSocket(tabs.find((p) => p.type === 'page').webSocketDebuggerUrl);
    await new Promise((yes, no) => { ws.onopen = yes; ws.onerror = () => no(new Error('no connection to the page')); });
    let id = 0;
    const waits = new Map();
    const lost = (why) => { for (const [, tell] of waits) tell({ error: { message: why } }); waits.clear(); };
    ws.onclose = () => lost('the browser is gone');
    setTimeout(() => { lost('no end in 4 minutes'); ws.close(); }, 240_000).unref();
    ws.onmessage = (m) => { const d = JSON.parse(m.data); waits.get(d.id)?.(d); waits.delete(d.id); };
    const send = (method, params = {}) => new Promise((yes, no) => { if (ws.readyState !== 1) return no(new Error(method + ': the browser is gone')); waits.set(++id, (d) => (d.error ? no(new Error(method + ': ' + d.error.message)) : yes(d.result))); ws.send(JSON.stringify({ id, method, params })); });
    await send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
    if (before) { await send('Page.enable'); await send('Page.addScriptToEvaluateOnNewDocument', { source: before }); }
    const evaluate = async (expression) => {
      const { result, exceptionDetails: wrong } = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
      if (wrong) throw new Error(wrong.exception?.description ?? wrong.text);
      return result.value;
    };
    const open = async (query) => {
      const old = await evaluate('performance.timeOrigin'), url = `http://127.0.0.1:${server.address().port}/${query}`;
      // now and then the first try is refused, and the browser then has a page of its own there, which looks like an opened one
      for (let tries = 1; ; tries++) {
        const { errorText } = await send('Page.navigate', { url });
        if (!errorText) break;
        assert.ok(tries < 4, `${url} did not open: ${errorText}`);
        console.log(`${url} again, after ${errorText}`);
        await new Promise((r) => setTimeout(r, 500));
      }
      for (let i = 0; await evaluate(`location.protocol !== 'http:' || performance.timeOrigin === ${old}`); i++) { assert.ok(i < 200, 'the page did not open'); await new Promise((r) => setTimeout(r, 50)); }
      // its files may take long on a machine that has just started: the time that a check gives the screen begins when there is one
      for (const from = Date.now(); !await evaluate(`!!document.getElementById('root')?.firstElementChild`);) {
        assert.ok(Date.now() - from < 60_000, `${url}: nothing was drawn in 60 s`);
        await new Promise((r) => setTimeout(r, 50));
      }
      // a text has another width until its font is in, and the browser fetches a font only when a text asks for it
      await evaluate(`Promise.all([...document.fonts].map((f) => f.load())).then(() => {})`);
    };
    await work({ open, evaluate, send });
    await send('Browser.close').catch(() => {});
  } finally {
    child.kill();
    await gone;
    server.close();
    rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  }
}
