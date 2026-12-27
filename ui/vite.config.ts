import { globSync, readFileSync } from 'node:fs';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { unknownHandlers } from './src/attrs.ts';

// Templates are in the screens' files and in strings of the code.
const handlers = {
  name: 'known-handlers',
  buildStart() {
    const lost = globSync('src/**/*.{html,js,ts,tsx}', { cwd: import.meta.dirname }).flatMap((file) => unknownHandlers(readFileSync(new URL(file.replaceAll('\\', '/'), import.meta.url), 'utf8')).map((name) => `${file}: ${name}`));
    if (lost.length) throw new Error('React would drop these handlers, add them to NAMES in src/attrs.ts:\n' + lost.join('\n'));
  },
};

export default defineConfig({
  plugins: [handlers, react()],
  clearScreen: false,
  server: { host: '127.0.0.1', port: 5183, strictPort: true },
  build: {
    // The flags stay files: some 250 small pictures as data: addresses would only swell the script.
    assetsInlineLimit: (file) => (file.includes('country-flag-icons') ? false : undefined),
  },
});
