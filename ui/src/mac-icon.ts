// The Mac's menu bar icon, from the design: one colour, which macOS picks itself, so the state is told by the shape alone. A pause
// has a shape of its own here: on Windows it is the empty gate of "off" in another colour.
const SHAPES: Record<string, string> = {
  off: '<path d="M4 14V8a5 5 0 0 1 10 0v6"/><path d="M2 15h14"/>',
  ing: '<path class="ds" d="M4 14V8a5 5 0 0 1 10 0v6"/><path d="M2 15h14"/><g class="x2 f"><circle cx="6.8" cy="11" r=".9"/><circle cx="9" cy="11" r=".9"/><circle cx="11.2" cy="11" r=".9"/></g>',
  on: '<path class="f" fill-rule="evenodd" d="M3 15V8a6 6 0 0 1 12 0v7zM7 15h4v-4l.4-2.7L9.7 9.6H8.3L6.6 8.3 7 11z"/><path d="M2 15h14"/>',
  error: '<path d="M4 14V8a5 5 0 0 1 10 0v6"/><path d="M2 15h14"/><path class="f" d="M8 6h2v4H8zM8 11h2v2H8z"/>',
  pz: '<path d="M4 14V8a5 5 0 0 1 10 0v6"/><path d="M2 15h14"/><path class="f" d="M6 8h2v4H6zM10 8h2v4h-2z"/>',
  ks: '<path d="M4 14V8a5 5 0 0 1 10 0v6"/><path d="M2 15h14"/><path class="f" d="M7 4h1v10H7zM10 4h1v10h-1zM5 9h8v1H5z"/>',
};

export const MAC_ICON = 36; // pixels, for 18 points: macOS makes it smaller itself on a screen of the usual density
export const macIcon = (state: string) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 18 18" width="${MAC_ICON}" height="${MAC_ICON}" fill="none" stroke="#000" stroke-width="2"><style>.f{fill:#000;stroke:none}.ds{stroke-dasharray:3.2 2.927}</style>${SHAPES[state] ?? SHAPES.off}</svg>`;
