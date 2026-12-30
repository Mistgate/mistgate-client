// A QR code (ISO/IEC 18004) of a text: bytes, error correction Q (a quarter may be lost, so a logo fits in the middle),
// versions 1 to 15. The rows of modules, true is dark; null when the text is longer than 292 bytes: a denser code is hard to
// read from a screen.
const EC = [13, 22, 18, 26, 18, 24, 18, 22, 20, 24, 28, 26, 24, 20, 30]; // error correction bytes of one block, by version
const BLOCKS = [1, 1, 2, 2, 4, 4, 6, 6, 8, 8, 8, 10, 12, 16, 12];

const EXP: number[] = [], LOG: number[] = []; // GF(256), x^8 + x^4 + x^3 + x^2 + 1
for (let i = 0, x = 1; i < 255; i++) { EXP[i] = x; LOG[x] = i; x = x << 1 ^ (x & 128 ? 0x11d : 0); }
const mul = (a: number, b: number) => (a && b ? EXP[(LOG[a] + LOG[b]) % 255] : 0);

function errorBytes(data: number[], count: number): number[] {
  let gen = [1]; // the highest power first
  for (let i = 0; i < count; i++) gen = [...gen, 0].map((c, j) => c ^ mul(gen[j - 1] ?? 0, EXP[i]));
  const rest = [...data, ...Array<number>(count).fill(0)];
  for (let i = 0; i < data.length; i++) { const lead = rest[i]; gen.forEach((c, j) => { rest[i + j] ^= mul(c, lead); }); }
  return rest.slice(data.length);
}

const aligned = (version: number) => { // the centres of the alignment patterns
  if (version === 1) return [];
  const count = Math.floor(version / 7) + 2, last = version * 4 + 10, step = Math.ceil((last - 6) / (count - 1) / 2) * 2;
  return [6, ...Array.from({ length: count - 1 }, (_, i) => last - step * (count - 2 - i))];
};
// the bytes that fit: all modules but the patterns and the words about the format and the version
const capacity = (version: number) => {
  const size = version * 4 + 17, n = aligned(version).length;
  const patterns = 3 * 64 + 2 * (size - 16) + 31 + (n ? (n * n - 3) * 25 - 2 * (n - 2) * 5 : 0) + (version > 6 ? 36 : 0);
  return Math.floor((size * size - patterns) / 8);
};
const bch = (value: number, poly: number, bits: number) => { let r = value << bits; for (let i = 31; i >= bits; i--) if (r >>> i & 1) r ^= poly << (i - bits); return value << bits | r; };
const MASKS: ((y: number, x: number) => boolean)[] = [
  (y, x) => (y + x) % 2 === 0, (y) => y % 2 === 0, (_, x) => x % 3 === 0, (y, x) => (y + x) % 3 === 0,
  (y, x) => (Math.floor(y / 2) + Math.floor(x / 3)) % 2 === 0, (y, x) => y * x % 2 + y * x % 3 === 0,
  (y, x) => (y * x % 2 + y * x % 3) % 2 === 0, (y, x) => ((y + x) % 2 + y * x % 3) % 2 === 0,
];

function penalty(m: boolean[][]): number {
  const size = m.length, lines = [...m, ...m.map((_, x) => m.map((row) => row[x]))].map((line) => line.map(Number).join(''));
  let score = 0, dark = 0;
  for (const line of lines) {
    for (const run of line.match(/0{5,}|1{5,}/g) ?? []) score += run.length - 2;
    score += 40 * (line.match(/(?=10111010000|00001011101)/g) ?? []).length;
  }
  m.forEach((row, y) => row.forEach((on, x) => { dark += +on; if (y && x && on === row[x - 1] && on === m[y - 1][x] && on === m[y - 1][x - 1]) score += 3; }));
  return score + 10 * Math.floor(Math.abs(dark * 20 / (size * size) - 10));
}

export function qr(text: string): boolean[][] | null {
  const bytes = [...new TextEncoder().encode(text)];
  const fits = (version: number) => capacity(version) - EC[version - 1] * BLOCKS[version - 1] >= bytes.length + (version > 9 ? 3 : 2);
  const version = EC.findIndex((_, i) => fits(i + 1)) + 1;
  if (!version) return null;
  const ec = EC[version - 1], blocks = BLOCKS[version - 1], total = capacity(version), room = total - ec * blocks;

  const bits = '0100' + bytes.length.toString(2).padStart(version > 9 ? 16 : 8, '0') + bytes.map((b) => b.toString(2).padStart(8, '0')).join('') + '0000';
  const data = bits.match(/.{8}/g)!.map((b) => parseInt(b, 2));
  for (let pad = 0xec; data.length < room; pad ^= 0xec ^ 0x11) data.push(pad);
  const short = Math.floor(room / blocks), long = room % blocks; // the last blocks are a byte longer
  const parts = Array.from({ length: blocks }, (_, i) => { const from = i * short + Math.max(0, i - (blocks - long)); return data.slice(from, from + short + (i >= blocks - long ? 1 : 0)); });
  const checks = parts.map((part) => errorBytes(part, ec)), stream: number[] = [];
  for (const [list, length] of [[parts, short + 1], [checks, ec]] as const) for (let i = 0; i < length; i++) for (const block of list) if (i < block.length) stream.push(block[i]);

  const size = version * 4 + 17, m = Array.from({ length: size }, () => Array<boolean>(size).fill(false)), own = m.map((row) => [...row]); // own: not for data
  const set = (y: number, x: number, on: boolean) => { if (m[y]?.[x] !== undefined) { m[y][x] = on; own[y][x] = true; } };
  for (let i = 0; i < size; i++) { set(6, i, i % 2 === 0); set(i, 6, i % 2 === 0); }
  const square = (cy: number, cx: number, r: number, light: number[]) => { for (let y = -r; y <= r; y++) for (let x = -r; x <= r; x++) set(cy + y, cx + x, !light.includes(Math.max(Math.abs(y), Math.abs(x)))); };
  for (const [y, x] of [[3, 3], [3, size - 4], [size - 4, 3]]) square(y, x, 4, [2, 4]);
  const at = aligned(version), end = at.length - 1;
  at.forEach((y, i) => at.forEach((x, j) => { if (!(i === 0 && j === 0 || i === 0 && j === end || i === end && j === 0)) square(y, x, 2, [1]); }));
  if (version > 6) { const word = bch(version, 0x1f25, 12); for (let i = 0; i < 18; i++) { const a = Math.floor(i / 3), b = size - 11 + i % 3, on = !!(word >>> i & 1); set(a, b, on); set(b, a, on); } }
  const format = (mask: number) => {
    const word = bch(3 << 3 | mask, 0x537, 10) ^ 0x5412; // 3: error correction Q
    for (let i = 0; i < 15; i++) {
      const on = !!(word >>> i & 1);
      if (i < 8) { set(i < 6 ? i : i + 1, 8, on); set(8, size - 1 - i, on); } else { set(8, i === 8 ? 7 : 14 - i, on); set(size - 15 + i, 8, on); }
    }
    set(size - 8, 8, true);
  };
  format(0);

  let n = 0;
  for (let right = size - 1; right > 0; right -= 2) {
    if (right === 6) right = 5; // the timing pattern's column
    for (let i = 0; i < size; i++) for (const x of [right, right - 1]) {
      const y = (right + 1 & 2) === 0 ? size - 1 - i : i;
      if (!own[y][x]) { m[y][x] = !!(stream[n >> 3] >>> (7 - (n & 7)) & 1); n++; }
    }
  }
  let best: boolean[][] | null = null, least = Infinity;
  MASKS.forEach((mask, i) => {
    format(i);
    const tried = m.map((row, y) => row.map((on, x) => on !== (!own[y][x] && mask(y, x)))), score = penalty(tried);
    if (score < least) { least = score; best = tried; }
  });
  return best;
}
