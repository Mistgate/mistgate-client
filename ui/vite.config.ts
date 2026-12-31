import { globSync, readFileSync } from 'node:fs';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { unknownHandlers } from './src/attrs.ts';
import { ADDED, changes, macVariant } from './mac/variant.ts';

// Templates are in the screens' files and in strings of the code.
const handlers = {
  name: 'known-handlers',
  buildStart() {
    const lost = globSync('src/**/*.{html,js,ts,tsx}', { cwd: import.meta.dirname }).flatMap((file) => unknownHandlers(readFileSync(new URL(file.replaceAll('\\', '/'), import.meta.url), 'utf8')).map((name) => `${file}: ${name}`));
    if (lost.length) throw new Error('React would drop these handlers, add them to NAMES in src/attrs.ts:\n' + lost.join('\n'));
  },
};

// The Mac's build: Tauri names the system it builds for; MISTGATE_MAC=1 makes the same window anywhere, to look at it.
const mac = process.env.MISTGATE_MAC === '1' || process.env.TAURI_ENV_PLATFORM === 'darwin';
const changed = new Set<string>();
const macWords = {
  name: 'mac-words',
  enforce: 'pre' as const,
  load(id: string) {
    const file = id.replaceAll('\\', '/').match(/\/ui\/src\/([^?]+)(\?raw)?$/);
    if (!file || !changes(file[1])) return;
    changed.add(file[1]);
    const text = macVariant(file[1], readFileSync(id.replace(/\?raw$/, ''), 'utf8')) + (file[1] in ADDED ? readFileSync(new URL(`mac/${ADDED[file[1]]}`, import.meta.url), 'utf8') : '');
    return file[2] ? `export default ${JSON.stringify(text)}` : text;
  },
  // a file that did not come by here is the one for Windows
  generateBundle() {
    const lost = globSync('**/*.*', { cwd: new URL('src/', import.meta.url) }).map((file) => file.replaceAll('\\', '/')).filter((file) => changes(file) && !changed.has(file));
    if (lost.length) throw new Error('the changes for a Mac did not reach these files:\n' + lost.join('\n'));
  },
};

export default defineConfig({
  plugins: [...(mac ? [macWords] : []), handlers, react()],
  define: { __MAC__: String(mac) },
  clearScreen: false,
  server: { host: '127.0.0.1', port: 5183, strictPort: true },
  build: {
    // The flags stay files: some 250 small pictures as data: addresses would only swell the script.
    assetsInlineLimit: (file) => (file.includes('country-flag-icons') ? false : undefined),
  },
});
