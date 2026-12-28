// A program's own icon in its tinted square, in place of the design's symbol. Asked for one by one, the first time a program
// is on screen, and kept for the session.
import { hidden, invoke } from './live-hide';

const ICONS = new Map<string, string>(); // the icon as a picture address, by the program's path; '' while asked or when it has none

// mono: the square; came: called when the icon has come later
export function paintIcon(mono: Element, path: string, came: () => void) {
  const url = hidden() ? '' : ICONS.get(path); // a program is known by its picture as well as by its name
  let img = mono.querySelector<HTMLImageElement>('img.mg-appic');
  if (url) {
    if (!img) { img = document.createElement('img'); img.className = 'mg-appic'; img.alt = ''; mono.prepend(img); }
    if (img.src !== url) img.src = url;
  } else img?.remove();
  mono.classList.toggle('mg-has-ic', !!url);
  if (url !== undefined) return;
  ICONS.set(path, ''); // asked: not again
  void invoke<ArrayBuffer>('app_icon', { path }).then((raw) => {
    const b = new Uint8Array(raw);
    if (b.length < 8) return;
    const w = b[0] | (b[1] << 8), h = b[2] | (b[3] << 8);
    if (!w || !h || b.length !== 4 + w * h * 4) return;
    const c = document.createElement('canvas');
    c.width = w; c.height = h;
    c.getContext('2d')!.putImageData(new ImageData(new Uint8ClampedArray(b.buffer, b.byteOffset + 4, w * h * 4), w, h), 0, 0);
    ICONS.set(path, c.toDataURL());
    came();
  }, () => {});
}
