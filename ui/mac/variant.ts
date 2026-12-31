// The Mac's variant of the window. The screens are the design's files, drawn for Windows, and nobody edits them by hand:
// where a Mac says or shows something else, the change is a line in words.ts, made while the Mac's build is made.
// A build for Windows does not come here.
import { SWAPS } from './words.ts';

// A change that finds nothing, or not as many places as it names, stops the build: a text that was reworded for
// Windows would otherwise stay in its Windows form on a Mac, and nobody would know.
export function macVariant(file: string, source: string, swaps = SWAPS) {
  let out = source;
  for (const [find, put, times = 1] of swaps[file] ?? []) {
    const parts = out.split(find);
    if (parts.length - 1 !== times) throw new Error(`mac/words.ts: ${file} has "${find}" ${parts.length - 1} times, not ${times}`);
    out = parts.join(put);
  }
  return out;
}
