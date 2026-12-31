// What the window says and shows on a Mac in place of the Windows text: by the file under src/, each line is
// [the text there, the Mac's text, how many times it is there (1 when not said)]. They are made in this order.
export type Swap = [find: string, put: string, times?: number];

export const SWAPS: Record<string, Swap[]> = {
};
