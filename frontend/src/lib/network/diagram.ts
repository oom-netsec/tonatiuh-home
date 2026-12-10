// Lo que el editor calcula sin navegador: historial, pertenencia a grupos, choque de revisiones.
import type { E } from '#lib/api/client';

export interface Draft { nodes: E['Node'][]; groups: E['Group'][]; links: E['Link'][] }
export const WIDTH = 200;
export const HEIGHT = 60;

export class HistoryView<T> {
  #before: T[] = [];
  #after: T[] = [];
  constructor(public current: T, private limit = 80) {}
  get hasBefore() { return this.#before.length > 0; }
  get hasAfter() { return this.#after.length > 0; }
  set(x: T) { this.#before = [...this.#before, this.current].slice(-this.limit); this.current = x; this.#after = []; }
  undo(): T { const x = this.#before.pop(); if (x !== undefined) { this.#after.push(this.current); this.current = x; } return this.current; }
  redo(): T { const x = this.#after.pop(); if (x !== undefined) { this.#before.push(this.current); this.current = x; } return this.current; }
}

/** El grupo que contiene el centro del nodo (el más chico, si hay varios). */
export function groupOf(x: number, y: number, groups: E['Group'][]): string | null {
  const cx = x + WIDTH / 2, cy = y + HEIGHT / 2;
  return groups.filter((g) => cx >= g.x && cx <= g.x + g.width && cy >= g.y && cy <= g.y + g.height).sort((a, b) => a.width * a.height - b.width * b.height)[0]?.id ?? null;
}

export const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

type Piece = E['Node'] | E['Group'] | E['Link'];
export interface Change { type: 'node' | 'group' | 'link'; id: string; base: Piece | null; mine: Piece | null; own: Piece | null; collides: boolean }
const LIST = { node: 'nodes', group: 'groups', link: 'links' } as const;
const idOf = (type: Change['type'], x: Piece) => (type === 'node' ? (x as E['Node']).device : (x as E['Group'] | E['Link']).id);

/** De un enlace cuenta lo que alguien escribe; `mbps` y `origen` cambian solos con las lecturas. */
const essence = (type: Change['type'], x: Piece | null) => (type === 'link' && x ? { a: (x as E['Link']).a, b: (x as E['Link']).b, type: (x as E['Link']).type } : x);

/** Qué cambió cada quien desde la misma base. Choca lo que los dos tocaron distinto. */
export function compare(base: Draft, mine: Draft, own: Draft): Change[] {
  return (['node', 'group', 'link'] as const).flatMap((type) => {
    const map = (b: Draft) => new Map<string, Piece>(b[LIST[type]].map((x: Piece) => [idOf(type, x), x]));
    const [B, M, S] = [map(base), map(mine), map(own)];
    return [...new Set([...B.keys(), ...M.keys(), ...S.keys()])].flatMap((k) => {
      const [x, y, z] = [B.get(k) ?? null, M.get(k) ?? null, S.get(k) ?? null];
      const eq = (p: Piece | null, q: Piece | null) => same(essence(type, p), essence(type, q));
      const me = !eq(x, y), other = !eq(x, z);
      return me || other ? [{ type, id: k, base: x, mine: y, own: z, collides: me && other && !eq(y, z) }] : [];
    });
  });
}

/** Lo del servidor con lo mío encima, para revisarlo antes de volver a guardar. Lo que solo cambió el otro se queda como él lo dejó. */
export function join(base: Draft, mine: Draft, own: Draft): Draft {
  const r: Draft = { nodes: [...own.nodes], groups: [...own.groups], links: [...own.links] };
  for (const c of compare(base, mine, own)) {
    if (same(essence(c.type, c.base), essence(c.type, c.mine))) continue;
    const k = LIST[c.type], l = (r[k] as Piece[]).filter((x) => idOf(c.type, x) !== c.id);
    (r as Record<typeof k, Piece[]>)[k] = c.mine ? [...l, c.mine] : l;
  }
  const ids = new Set(r.groups.map((g) => g.id));
  r.nodes = r.nodes.map((n) => (n.group && !ids.has(n.group) ? { ...n, group: null } : n));
  return r;
}

/** Id para lo que nace en el borrador. UUIDv7, como pide el contrato. */
export function uuid7(now = Date.now()): string {
  const b = crypto.getRandomValues(new Uint8Array(16));
  for (let i = 0; i < 6; i++) b[i] = Math.floor(now / 2 ** (8 * (5 - i))) & 255;
  b[6] = (b[6]! & 0x0f) | 0x70;
  b[8] = (b[8]! & 0x3f) | 0x80;
  const h = [...b].map((x) => x.toString(16).padStart(2, '0')).join('');
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/** El grupo automático «Dispositivos comunes»: lo llena el núcleo, no se guarda, no se mueve ni se renombra. */
export const AUTO = '00000000-0000-4000-8000-00000000c0e5';
const MARGIN = 34, HEAD = 56, GAP = 24;
/** Sus equipos en rejilla dentro del ancho que da el núcleo (al menos una columna), y el alto que les cabe. */
export function grid(g: Pick<E['Group'], 'x' | 'y' | 'width'> & { devices?: string[] }): { positions: { device: string; x: number; y: number }[]; height: number } {
  const l = g.devices ?? [], cols = Math.max(1, Math.floor((g.width - 2 * MARGIN + GAP) / (WIDTH + GAP))), rows = Math.max(1, Math.ceil(l.length / cols));
  return {
    positions: l.map((device, i) => ({ device, x: g.x + MARGIN + (i % cols) * (WIDTH + GAP), y: g.y + HEAD + Math.floor(i / cols) * (HEIGHT + GAP) })),
    height: HEAD + rows * (HEIGHT + GAP) - GAP + MARGIN,
  };
}
