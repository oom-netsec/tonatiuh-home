// Rejilla de un panel: por orden, no por coordenadas. Se acomoda sola a 4, 2 o 1 columnas (docs/propuestas/olas-3-5-interfaz.md).
export interface Medida { id: string; ancho: number; alto: number }
export const ANCHO = 4, ALTO = 3;
const entre = (v: number, a: number, b: number) => Math.min(b, Math.max(a, v));

/** La pieza pasa a ser la de ese lugar; las demás se recorren. */
export function mover<T extends Medida>(l: T[], id: string, lugar: number): T[] {
  const de = l.findIndex((x) => x.id === id), a = entre(lugar, 0, l.length - 1);
  if (de < 0 || de === a) return l;
  const r = l.filter((x) => x.id !== id);
  r.splice(a, 0, l[de]!);
  return r;
}

export function medir<T extends Medida>(l: T[], id: string, ancho: number, alto: number): T[] {
  const w = entre(ancho, 1, ANCHO), h = entre(alto, 1, ALTO), x = l.find((y) => y.id === id);
  return !x || (x.ancho === w && x.alto === h) ? l : l.map((y) => (y.id === id ? { ...y, ancho: w, alto: h } : y));
}

/** Cuántas columnas caben, por el ancho disponible en px. */
export const columnas = (px: number) => (px >= 900 ? 4 : px >= 560 ? 2 : 1);

/** Dónde queda cada una, como `grid-auto-flow: dense`: el primer hueco en que cabe. Sirve para saber sobre cuál se suelta. */
export function acomodar(l: Medida[], cols: number): { id: string; x: number; y: number; w: number; h: number }[] {
  const filas: boolean[][] = [];
  const libre = (x: number, y: number, w: number, h: number) => { for (let j = y; j < y + h; j++) for (let i = x; i < x + w; i++) if (filas[j]?.[i]) return false; return true; };
  return l.map(({ id, ancho, alto }) => {
    const w = Math.min(ancho, cols), h = alto;
    for (let y = 0; ; y++) for (let x = 0; x + w <= cols; x++) if (libre(x, y, w, h)) {
      for (let j = y; j < y + h; j++) { filas[j] ??= []; for (let i = x; i < x + w; i++) filas[j]![i] = true; }
      return { id, x, y, w, h };
    }
  });
}

/** Lugar en el orden al que iría lo que se suelta en esa celda: el de la pieza que está ahí, o el final. */
export function lugarEn(l: Medida[], cols: number, x: number, y: number): number {
  const i = acomodar(l, cols).findIndex((p) => x >= p.x && x < p.x + p.w && y >= p.y && y < p.y + p.h);
  return i < 0 ? l.length - 1 : i;
}

/** Teclado: flechas, el lugar; con Mayús, el tamaño. Nulo si esa tecla no es de aquí. */
export function tecla<T extends Medida>(l: T[], id: string, k: string, mayus: boolean): T[] | null {
  const i = l.findIndex((x) => x.id === id), x = l[i];
  if (!x) return null;
  const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[k];
  if (d) return mayus ? medir(l, id, x.ancho + d[0]!, x.alto + d[1]!) : mover(l, id, i + (d[0]! || d[1]!));
  if (mayus) return null;
  return k === 'Home' ? mover(l, id, 0) : k === 'End' ? mover(l, id, l.length - 1) : k === 'Delete' ? l.filter((y) => y.id !== id) : null;
}
