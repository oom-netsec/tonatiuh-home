// Buscar en las dos columnas de la comparación. Lo tapado no se busca: ni su marca ni lo que la toca.
import type { Fila } from './comparar';

export interface Opciones { regex: boolean; mayus: boolean }
/** fila → tramos [desde, hasta) en cada lado */
export interface Hallado { i: number; a: [number, number][]; b: [number, number][] }
export interface Resultado { filas: Hallado[]; a: number; b: number; corta: boolean; error?: 'mala' | 'tarda' }
export const LARGO = 200, TOPE = 5000; // de la expresión; de coincidencias por lado
export const VACIO: Resultado = { filas: [], a: 0, b: 0, corta: false };

/** Así marca el núcleo un secreto (respaldos/tapar.go). */
const TAPADO = /‹oculto [0-9a-f]{4}›/g;
const escapa = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
/** Nula si no es una expresión válida. */
export function expresion(q: string, o: Opciones): RegExp | null {
  try { return new RegExp(o.regex ? q : escapa(q), o.mayus ? 'gu' : 'giu'); } catch {
    if (!o.regex) return null;
    try { return new RegExp(q, o.mayus ? 'g' : 'gi'); } catch { return null; } // sin «u» por si trae un escape que ahí no vale
  }
}

export function tramos(texto: string | null, e: RegExp, tope: number): [number, number][] {
  if (!texto) return [];
  const ocultos = [...texto.matchAll(TAPADO)].map((m): [number, number] => [m.index, m.index + m[0].length]);
  const limpio = ocultos.length ? texto.replace(TAPADO, (m) => '\n'.repeat(m.length)) : texto; // del mismo largo, para no mover lo demás
  const r: [number, number][] = [];
  e.lastIndex = 0;
  for (let m = e.exec(limpio); m && r.length < tope; m = e.exec(limpio)) {
    if (!m[0].length) { e.lastIndex = m.index + (e.unicode && limpio.codePointAt(m.index)! > 0xffff ? 2 : 1); continue; } // «a*» coincide con nada: no es una coincidencia; con «u», a media pareja regresaría
    const d = m.index, h = d + m[0].length;
    if (!ocultos.some(([x, y]) => d < y && h > x)) r.push([d, h]);
  }
  return r;
}

export function hallar(filas: Fila[], q: string, o: Opciones): Resultado {
  if (!q) return VACIO;
  const e = q.length <= LARGO ? expresion(q, o) : null;
  if (!e) return { ...VACIO, error: 'mala' };
  const r: Resultado = { filas: [], a: 0, b: 0, corta: false };
  for (const [i, f] of filas.entries()) {
    const a = tramos(f.a, e, TOPE - r.a), b = tramos(f.b, e, TOPE - r.b);
    if (a.length || b.length) r.filas.push({ i, a, b });
    r.a += a.length; r.b += b.length;
    if (r.a >= TOPE || r.b >= TOPE) { r.corta = true; break; }
  }
  return r;
}

export interface Trozo { t: string; dif: boolean; h: boolean }
/** La línea en trozos, con lo distinto y lo hallado a la vez: ninguno tapa al otro. */
export function trozos(texto: string, dif: [number, number] | null, hs: [number, number][]): Trozo[] {
  const cortes = [...new Set([0, texto.length, ...(dif ?? []), ...hs.flat()])].filter((x) => x >= 0 && x <= texto.length).sort((x, y) => x - y);
  let j = 0; // van en orden y sin encimarse
  return cortes.slice(0, -1).map((d, k) => { const h = cortes[k + 1]!; while (j < hs.length && hs[j]![1] <= d) j++; return { t: texto.slice(d, h), dif: !!dif && d >= dif[0] && h <= dif[1], h: j < hs.length && hs[j]![0] <= d }; });
}
