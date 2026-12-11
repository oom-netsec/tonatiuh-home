// A panel's grid: by order, not by coordinates. Fits itself to 4, 2 or 1 columns (docs/propuestas/olas-3-5-interfaz.md).
export interface Measure { id: string; width: number; height: number }
export const WIDTH = 4, HEIGHT = 3;
const between = (v: number, a: number, b: number) => Math.min(b, Math.max(a, v));

/** The tile takes that place; the others shift. */
export function move<T extends Measure>(l: T[], id: string, location: number): T[] {
  const de = l.findIndex((x) => x.id === id), a = between(location, 0, l.length - 1);
  if (de < 0 || de === a) return l;
  const r = l.filter((x) => x.id !== id);
  r.splice(a, 0, l[de]!);
  return r;
}

export function measure<T extends Measure>(l: T[], id: string, width: number, height: number): T[] {
  const w = between(width, 1, WIDTH), h = between(height, 1, HEIGHT), x = l.find((y) => y.id === id);
  return !x || (x.width === w && x.height === h) ? l : l.map((y) => (y.id === id ? { ...y, width: w, height: h } : y));
}

/** How many columns fit, by the available width in px. */
export const columns = (px: number) => (px >= 900 ? 4 : px >= 560 ? 2 : 1);

/** Where each one lands, like `grid-auto-flow: dense`: the first gap it fits in. Used to know which one a drop lands on. */
export function arrange(l: Measure[], cols: number): { id: string; x: number; y: number; w: number; h: number }[] {
  const rows: boolean[][] = [];
  const free = (x: number, y: number, w: number, h: number) => { for (let j = y; j < y + h; j++) for (let i = x; i < x + w; i++) if (rows[j]?.[i]) return false; return true; };
  return l.map(({ id, width, height }) => {
    const w = Math.min(width, cols), h = height;
    for (let y = 0; ; y++) for (let x = 0; x + w <= cols; x++) if (free(x, y, w, h)) {
      for (let j = y; j < y + h; j++) { rows[j] ??= []; for (let i = x; i < x + w; i++) rows[j]![i] = true; }
      return { id, x, y, w, h };
    }
  });
}

/** The place in the order for whatever is dropped in that cell: that of the tile already there, or the end. */
export function locationIn(l: Measure[], cols: number, x: number, y: number): number {
  const i = arrange(l, cols).findIndex((p) => x >= p.x && x < p.x + p.w && y >= p.y && y < p.y + p.h);
  return i < 0 ? l.length - 1 : i;
}

/** Keyboard: arrows, the place; with Shift, the size. Null if that key isn't handled here. */
export function moveByKey<T extends Measure>(l: T[], id: string, k: string, caps: boolean): T[] | null {
  const i = l.findIndex((x) => x.id === id), x = l[i];
  if (!x) return null;
  const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[k];
  if (d) return caps ? measure(l, id, x.width + d[0]!, x.height + d[1]!) : move(l, id, i + (d[0]! || d[1]!));
  if (caps) return null;
  return k === 'Home' ? move(l, id, 0) : k === 'End' ? move(l, id, l.length - 1) : k === 'Delete' ? l.filter((y) => y.id !== id) : null;
}
