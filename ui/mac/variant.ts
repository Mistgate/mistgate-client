// The Mac's variant of the window. The screens are the design's files, drawn for Windows, and nobody edits them by hand:
// where a Mac says something else, the change is a line in words.ts, and what it does not have is cut out by without.ts.
// Both are done while the Mac's build is made, and what is in the shell.css here is put at the end of the window's.
// A build for Windows does not come here.
import { cutOut, cutsOf } from './without.ts';
import { SWAPS } from './words.ts';

export const ADDED: Record<string, string> = { 'shell.css': 'shell.css' }; // vite.config.ts puts them there

export const changes = (file: string) => file in SWAPS || file in ADDED || cutsOf(file).length > 0;

// A change that finds nothing, or not as many places as it names, stops the build: a text that was reworded for
// Windows would otherwise stay in its Windows form on a Mac, and nobody would know.
export function macVariant(file: string, source: string, swaps = SWAPS) {
  let out = cutOut(file, source);
  for (const [find, put, times = 1] of swaps[file] ?? []) {
    const parts = out.split(find);
    if (parts.length - 1 !== times) throw new Error(`mac/words.ts: ${file} has "${find}" ${parts.length - 1} times, not ${times}`);
    out = parts.join(put);
  }
  return out;
}
