// What this checks: no screen, in any language, has a link to the design's sample addresses that the app does not lead
// elsewhere (src/links.ts): it would open a stranger's page. Run: node --experimental-strip-types tools/check-links.mjs
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { ABOUT, PAGE } from '../src/links.ts';

const root = new URL('../src/', import.meta.url), read = (path) => readFileSync(new URL(path, root), 'utf8');
const SAMPLE = /https?:\/\/[^\s"'<>]*\bexample\.(?:com|net|org)\b[^\s"'<>]*/;
// the setup program's "Get help" is not shown: there is no help page yet
const hidden = /\.shell \.su-f a\.su-lnk \{ display: none; \}/.test(read('shell.css'));
const bad = [];
let seen = 0;
for (const lang of readdirSync(new URL('screens/', root), { withFileTypes: true }).filter((d) => d.isDirectory())) {
  for (const file of readdirSync(new URL(`screens/${lang.name}/`, root))) {
    const path = `screens/${lang.name}/${file}`, text = read(path);
    if (file.endsWith('.logic.js') && SAMPLE.test(text)) bad.push(`${path}: ${text.match(SAMPLE)[0]}`);
    if (!file.endsWith('.html')) continue;
    for (const link of text.matchAll(/<a\b[^>]*>/g)) {
      if (!SAMPLE.test(link[0])) continue;
      seen++;
      if (link[0].includes(`href="${PAGE}"`) && !link[0].includes('su-lnk')) continue;
      if (file === 'Setup.html' && link[0].includes('class="su-lnk"') && hidden) continue;
      const row = text.slice(text.lastIndexOf('<div class="sx-row', link.index), link.index);
      if (file === 'Settings.html' && Object.keys(ABOUT).some((glyph) => row.includes(glyph + '"'))) continue;
      bad.push(`${path}:${text.slice(0, link.index).split('\n').length}: ${link[0]}`);
    }
  }
}
assert.ok(seen > 0, 'no sample link was found at all: this check no longer reads the screens');
assert.deepEqual(bad, [], 'links to a sample address');
console.log(`links: ${seen} sample links, each led elsewhere`);
