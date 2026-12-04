// Lo que el editor calcula sin navegador: historial, pertenencia a grupos, choque de revisiones.
import type { E } from '#lib/api/cliente';

export interface Borrador { nodos: E['Nodo'][]; grupos: E['Grupo'][]; enlaces: E['Enlace'][] }
export const ANCHO = 200;
export const ALTO = 60;

export class Historial<T> {
  #antes: T[] = [];
  #despues: T[] = [];
  constructor(public actual: T, private tope = 80) {}
  get hayAntes() { return this.#antes.length > 0; }
  get hayDespues() { return this.#despues.length > 0; }
  poner(x: T) { this.#antes = [...this.#antes, this.actual].slice(-this.tope); this.actual = x; this.#despues = []; }
  deshacer(): T { const x = this.#antes.pop(); if (x !== undefined) { this.#despues.push(this.actual); this.actual = x; } return this.actual; }
  rehacer(): T { const x = this.#despues.pop(); if (x !== undefined) { this.#antes.push(this.actual); this.actual = x; } return this.actual; }
}

/** El grupo que contiene el centro del nodo (el más chico, si hay varios). */
export function grupoDe(x: number, y: number, grupos: E['Grupo'][]): string | null {
  const cx = x + ANCHO / 2, cy = y + ALTO / 2;
  return grupos.filter((g) => cx >= g.x && cx <= g.x + g.ancho && cy >= g.y && cy <= g.y + g.alto).sort((a, b) => a.ancho * a.alto - b.ancho * b.alto)[0]?.id ?? null;
}

export const igual = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

type Pieza = E['Nodo'] | E['Grupo'] | E['Enlace'];
export interface Cambio { tipo: 'nodo' | 'grupo' | 'enlace'; id: string; base: Pieza | null; mio: Pieza | null; suyo: Pieza | null; choca: boolean }
const LISTA = { nodo: 'nodos', grupo: 'grupos', enlace: 'enlaces' } as const;
const idDe = (tipo: Cambio['tipo'], x: Pieza) => (tipo === 'nodo' ? (x as E['Nodo']).equipo : (x as E['Grupo'] | E['Enlace']).id);

/** De un enlace cuenta lo que alguien escribe; `mbps` y `origen` cambian solos con las lecturas. */
const esencia = (tipo: Cambio['tipo'], x: Pieza | null) => (tipo === 'enlace' && x ? { a: (x as E['Enlace']).a, b: (x as E['Enlace']).b, tipo: (x as E['Enlace']).tipo } : x);

/** Qué cambió cada quien desde la misma base. Choca lo que los dos tocaron distinto. */
export function comparar(base: Borrador, mio: Borrador, suyo: Borrador): Cambio[] {
  return (['nodo', 'grupo', 'enlace'] as const).flatMap((tipo) => {
    const mapa = (b: Borrador) => new Map<string, Pieza>(b[LISTA[tipo]].map((x: Pieza) => [idDe(tipo, x), x]));
    const [B, M, S] = [mapa(base), mapa(mio), mapa(suyo)];
    return [...new Set([...B.keys(), ...M.keys(), ...S.keys()])].flatMap((k) => {
      const [x, y, z] = [B.get(k) ?? null, M.get(k) ?? null, S.get(k) ?? null];
      const eq = (p: Pieza | null, q: Pieza | null) => igual(esencia(tipo, p), esencia(tipo, q));
      const yo = !eq(x, y), otro = !eq(x, z);
      return yo || otro ? [{ tipo, id: k, base: x, mio: y, suyo: z, choca: yo && otro && !eq(y, z) }] : [];
    });
  });
}

/** Lo del servidor con lo mío encima, para revisarlo antes de volver a guardar. Lo que solo cambió el otro se queda como él lo dejó. */
export function juntar(base: Borrador, mio: Borrador, suyo: Borrador): Borrador {
  const r: Borrador = { nodos: [...suyo.nodos], grupos: [...suyo.grupos], enlaces: [...suyo.enlaces] };
  for (const c of comparar(base, mio, suyo)) {
    if (igual(esencia(c.tipo, c.base), esencia(c.tipo, c.mio))) continue;
    const k = LISTA[c.tipo], l = (r[k] as Pieza[]).filter((x) => idDe(c.tipo, x) !== c.id);
    (r as Record<typeof k, Pieza[]>)[k] = c.mio ? [...l, c.mio] : l;
  }
  const ids = new Set(r.grupos.map((g) => g.id));
  r.nodos = r.nodos.map((n) => (n.grupo && !ids.has(n.grupo) ? { ...n, grupo: null } : n));
  return r;
}

/** Id para lo que nace en el borrador. UUIDv7, como pide el contrato. */
export function uuid7(ahora = Date.now()): string {
  const b = crypto.getRandomValues(new Uint8Array(16));
  for (let i = 0; i < 6; i++) b[i] = Math.floor(ahora / 2 ** (8 * (5 - i))) & 255;
  b[6] = (b[6]! & 0x0f) | 0x70;
  b[8] = (b[8]! & 0x3f) | 0x80;
  const h = [...b].map((x) => x.toString(16).padStart(2, '0')).join('');
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/** El grupo automático «Dispositivos comunes» (1.20): lo llena el núcleo, no se guarda, no se mueve ni se renombra. */
export const AUTO = '00000000-0000-4000-8000-00000000c0e5';
const MARGEN = 34, CABEZA = 56, HUECO = 24;
/** Sus equipos en rejilla dentro del ancho que da el núcleo (al menos una columna), y el alto que les cabe. */
export function rejilla(g: Pick<E['Grupo'], 'x' | 'y' | 'ancho'> & { equipos?: string[] }): { posiciones: { equipo: string; x: number; y: number }[]; alto: number } {
  const l = g.equipos ?? [], cols = Math.max(1, Math.floor((g.ancho - 2 * MARGEN + HUECO) / (ANCHO + HUECO))), filas = Math.max(1, Math.ceil(l.length / cols));
  return {
    posiciones: l.map((equipo, i) => ({ equipo, x: g.x + MARGEN + (i % cols) * (ANCHO + HUECO), y: g.y + CABEZA + Math.floor(i / cols) * (ALTO + HUECO) })),
    alto: CABEZA + filas * (ALTO + HUECO) - HUECO + MARGEN,
  };
}
