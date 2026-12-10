// La geometría llega con la sesión (maqueta.svelte.ts): antes de entrar no hay casa.
import { build, type Home, type Layout } from './layout';

export const COS = Math.sqrt(3) / 2;
export const SEP = 600; // separación entre pisos, en unidades del plano
export const DEVICE_Z = 46;
export const MARGIN = 70;
export type Xy = [number, number];
export const iso = (x: number, y: number, z = 0): Xy => [(x - y) * COS, (x + y) * 0.5 - z];

/** Caja de toda la maqueta: los pisos de abajo quedan abajo. */
const boxOf = (c: Home) => { const n = Math.max(1, c.floors.length); return { x: c.box.x - MARGIN, y: -(n - 1) * SEP - 110, width: c.box.width + MARGIN * 2, height: c.box.height + (n - 1) * SEP + 110 + 60 }; };
export const EMPTY: Layout = { lot: [0, 0], floors: [] };
export let home: Home = build(EMPTY);
export let BOX = boxOf(home);
export let FLOORS: { id: string; title: string }[] = [];
/** Antes de montar lo que la pinta; al salir, vacía. */
export function setHome(m: Layout) { home = build(m); BOX = boxOf(home); FLOORS = home.floors.map((p) => ({ id: p.id, title: p.title })); }
export const levelOf = (floor: string) => home.floors.findIndex((p) => p.id === floor);
export const upload = (floor: string) => -Math.max(0, levelOf(floor)) * SEP;

/** Punto de la maqueta como fracción 0–1 de la caja */
export function fraction(floor: string, x: number, y: number, z = DEVICE_Z): Xy {
  const [a, b] = iso(x, y, z);
  return [(a - BOX.x) / BOX.width, (b + upload(floor) - BOX.y) / BOX.height];
}

export interface Site { floor: string; x: number; y: number }
/** Camino de un equipo a otro, en fracciones: por cable dobla en escuadra y sube recto; por Wi-Fi va directo. */
export function path(a: Site, b: Site, type: 'cable' | 'wifi' | 'logical'): Xy[] {
  if (type !== 'cable') return [fraction(a.floor, a.x, a.y), fraction(b.floor, b.x, b.y)];
  const p: Xy[] = [fraction(a.floor, a.x, a.y), fraction(a.floor, a.x, a.y, 4), fraction(a.floor, b.x, a.y, 4), fraction(a.floor, b.x, b.y, 4)];
  if (a.floor !== b.floor) p.push(fraction(b.floor, b.x, b.y, 4));
  p.push(fraction(b.floor, b.x, b.y));
  return p.filter((q, i) => i === 0 || Math.hypot(q[0] - p[i - 1]![0], q[1] - p[i - 1]![1]) > 1e-4);
}

export const length = (p: Xy[], an: number, al: number) => p.slice(1).reduce((s, q, i) => s + Math.hypot((q[0] - p[i]![0]) * an, (q[1] - p[i]![1]) * al), 0);

/** Cuadros de animación (solo transform y opacity) para recorrer el camino a paso parejo. */
export function frames(p: Xy[], an: number, al: number): Keyframe[] {
  const total = length(p, an, al) || 1;
  let goes = 0;
  return p.map((q, i) => {
    if (i) goes += length([p[i - 1]!, q], an, al);
    const edge = i === 0 || i === p.length - 1;
    return { offset: Math.min(1, goes / total), transform: `translate(${(q[0] * an).toFixed(1)}px, ${(q[1] * al).toFixed(1)}px) scale(${edge ? 0.5 : 1})`, opacity: edge ? 0 : 1 };
  });
}

/** Lado que se puede tocar de un equipo, en px, más un pelo (Marcador.svelte). */
export const markSide = () => Math.max(24, 1.5 * parseFloat(getComputedStyle(document.documentElement).fontSize)) + 1;

/** Aparta lo que se encima (en px) para que cada equipo se pueda tocar; mueve lo menos posible. */
export function split(ps: Xy[], min: number): Xy[] {
  const r = ps.map((p): Xy => [...p]);
  for (let v = 0; v < 60; v++) {
    let together = false;
    for (let i = 0; i < r.length; i++) for (let j = i + 1; j < r.length; j++) {
      const a = r[i]!, b = r[j]!, dx = b[0] - a[0], dy = b[1] - a[1], fx = min - Math.abs(dx), fy = min - Math.abs(dy);
      if (fx <= 0 || fy <= 0) continue;
      together = true;
      const k = fx < fy ? 0 : 1, f = ((k ? fy : fx) / 2 + 0.2) * ((k ? dy : dx) < 0 ? -1 : 1);
      a[k] -= f;
      b[k] += f;
    }
    if (!together) break;
  }
  return r;
}

