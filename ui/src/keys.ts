import { MAC } from './platform';

// A letter with Ctrl alone (Command on a Mac), in any layout: by what the key types; a layout that has no such letters (Russian, Farsi) types
// another one there, and then by the key's place. In Dvorak "K" is on another key, and what stands in its place is a letter
// of its own. AltGr types a letter, and a word that is still being typed (Chinese, Japanese) has its keys to itself.
export const withCtrl = (e: KeyboardEvent, letter: string) => (MAC ? e.metaKey : e.ctrlKey) && !e.shiftKey && !e.altKey && !(MAC ? e.ctrlKey : e.metaKey)
  && !e.getModifierState('AltGraph') && !e.isComposing && e.key !== 'Process'
  && (/^\p{Script=Latin}$/u.test(e.key) ? e.key.toLowerCase() === letter : e.code === 'Key' + letter.toUpperCase());
