// What this checks: on Home's sign-in cards, the clock's and the one of a protocol that the subscription has not the words never touch the buttons under them, in every language and at the
// window's one size. The words are longer in one language than in another, so the gap is measured where it shows: in a
// browser, on the built pages (dist), between the last line of the text and the first button.
// Run after `pnpm build`: node tools/check-card-gap.mjs   (Chrome or Edge; MG_BROWSER names another one)
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { inBrowser } from './browser.mjs';

const LEAST = 28.5; // px: 29, as the design has it, less a rounding
const CARDS = ['cpa', 'cpd', 'cpe', 'clock', 'proto'], LANGS = ['en', 'ru', 'tr', 'zh', 'fa'];
const [win] = JSON.parse(readFileSync(new URL('../src-tauri/tauri.conf.json', import.meta.url), 'utf8')).app.windows;
assert.equal(win.resizable, false, 'the window can be resized now: measure its smallest size as well');

await inBrowser(win, async ({ open, evaluate }) => {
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
    await open(`?screen=Main&shell&conn=${card}&lang=${lang}`);
    const got = await evaluate(measure);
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
});
process.exit(0); // the page's socket is still open
