// Which computer this build is for. vite.config.ts writes the answer in while it builds, so a Windows build has none of
// the Mac's branches in it: what stands behind `MAC` is not in its files at all.
declare const __MAC__: boolean | undefined;
export const MAC = typeof __MAC__ !== 'undefined' && __MAC__;
