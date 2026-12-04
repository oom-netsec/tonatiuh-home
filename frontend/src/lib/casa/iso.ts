// La geometría llega con la sesión (maqueta.svelte.ts): antes de entrar no hay casa.
import { construir, type Casa, type Maqueta } from './maqueta';

export const COS = Math.sqrt(3) / 2;
export const SEP = 600; // separación entre pisos, en unidades del plano
export const Z_EQUIPO = 46;
export const MARGEN = 70;
export type Xy = [number, number];
export const iso = (x: number, y: number, z = 0): Xy => [(x - y) * COS, (x + y) * 0.5 - z];

/** Caja de toda la maqueta: los pisos de abajo quedan abajo. */
const cajaDe = (c: Casa) => { const n = Math.max(1, c.pisos.length); return { x: c.caja.x - MARGEN, y: -(n - 1) * SEP - 110, ancho: c.caja.ancho + MARGEN * 2, alto: c.caja.alto + (n - 1) * SEP + 110 + 60 }; };
export const VACIA: Maqueta = { terreno: [0, 0], pisos: [] };
export let casa: Casa = construir(VACIA);
export let CAJA = cajaDe(casa);
export let PISOS: { id: string; titulo: string }[] = [];
/** Antes de montar lo que la pinta; al salir, vacía. */
export function ponerCasa(m: Maqueta) { casa = construir(m); CAJA = cajaDe(casa); PISOS = casa.pisos.map((p) => ({ id: p.id, titulo: p.titulo })); }
export const nivelDe = (piso: string) => casa.pisos.findIndex((p) => p.id === piso);
export const subida = (piso: string) => -Math.max(0, nivelDe(piso)) * SEP;

/** Punto de la maqueta como fracción 0–1 de la caja */
export function fraccion(piso: string, x: number, y: number, z = Z_EQUIPO): Xy {
  const [a, b] = iso(x, y, z);
  return [(a - CAJA.x) / CAJA.ancho, (b + subida(piso) - CAJA.y) / CAJA.alto];
}

export interface Sitio { piso: string; x: number; y: number }
/** Camino de un equipo a otro, en fracciones: por cable dobla en escuadra y sube recto; por Wi-Fi va directo. */
export function camino(a: Sitio, b: Sitio, tipo: 'cable' | 'wifi' | 'logico'): Xy[] {
  if (tipo !== 'cable') return [fraccion(a.piso, a.x, a.y), fraccion(b.piso, b.x, b.y)];
  const p: Xy[] = [fraccion(a.piso, a.x, a.y), fraccion(a.piso, a.x, a.y, 4), fraccion(a.piso, b.x, a.y, 4), fraccion(a.piso, b.x, b.y, 4)];
  if (a.piso !== b.piso) p.push(fraccion(b.piso, b.x, b.y, 4));
  p.push(fraccion(b.piso, b.x, b.y));
  return p.filter((q, i) => i === 0 || Math.hypot(q[0] - p[i - 1]![0], q[1] - p[i - 1]![1]) > 1e-4);
}

export const largo = (p: Xy[], an: number, al: number) => p.slice(1).reduce((s, q, i) => s + Math.hypot((q[0] - p[i]![0]) * an, (q[1] - p[i]![1]) * al), 0);

/** Cuadros de animación (solo transform y opacity) para recorrer el camino a paso parejo. */
export function cuadros(p: Xy[], an: number, al: number): Keyframe[] {
  const total = largo(p, an, al) || 1;
  let va = 0;
  return p.map((q, i) => {
    if (i) va += largo([p[i - 1]!, q], an, al);
    const orilla = i === 0 || i === p.length - 1;
    return { offset: Math.min(1, va / total), transform: `translate(${(q[0] * an).toFixed(1)}px, ${(q[1] * al).toFixed(1)}px) scale(${orilla ? 0.5 : 1})`, opacity: orilla ? 0 : 1 };
  });
}

/** Lado que se puede tocar de un equipo, en px, más un pelo (Marcador.svelte). */
export const ladoMarca = () => Math.max(24, 1.5 * parseFloat(getComputedStyle(document.documentElement).fontSize)) + 1;

/** Aparta lo que se encima (en px) para que cada equipo se pueda tocar; mueve lo menos posible. */
export function separar(ps: Xy[], min: number): Xy[] {
  const r = ps.map((p): Xy => [...p]);
  for (let v = 0; v < 60; v++) {
    let junto = false;
    for (let i = 0; i < r.length; i++) for (let j = i + 1; j < r.length; j++) {
      const a = r[i]!, b = r[j]!, dx = b[0] - a[0], dy = b[1] - a[1], fx = min - Math.abs(dx), fy = min - Math.abs(dy);
      if (fx <= 0 || fy <= 0) continue;
      junto = true;
      const k = fx < fy ? 0 : 1, f = ((k ? fy : fx) / 2 + 0.2) * ((k ? dy : dx) < 0 ? -1 : 1);
      a[k] -= f;
      b[k] += f;
    }
    if (!junto) break;
  }
  return r;
}

