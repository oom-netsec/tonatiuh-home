// Ficha del equipo (contrato 1.10): fechas sin hora, garantía, etiquetas y enlaces.
import { di } from '#lib/idioma/idioma.svelte';
import { fechas } from '#lib/formato';
import type { E } from '#lib/api/cliente';

const DIA = fechas({ day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' });
/** Un día del calendario, sin hora: el mismo en cualquier aparato. */
export const dia = (d: string) => (Number.isNaN(Date.parse(`${d}T00:00:00Z`)) ? d : DIA.format(new Date(`${d}T00:00:00Z`)));
export const PRONTO = 60;
export type Vence = 'pronto' | 'vencida' | '';
/** Los días los cuenta el núcleo con el día de la casa. */
export const vence = (e: E['Equipo']): Vence => (e.garantiaDias == null ? '' : e.garantiaDias < 0 ? 'vencida' : e.garantiaDias <= PRONTO ? 'pronto' : '');
export const diceGarantia = (n: number) => (n < 0 ? di('equipos.vencioHace', { n: -n }) : n === 0 ? di('equipos.venceHoy') : di('equipos.venceEn', { n }));
/** Mayúsculas iguales, acentos distintos: como el núcleo. */
export const igual = (t: string) => t.trim().toLowerCase();
export const llevaTodas = (e: E['Equipo'], l: readonly string[]) => { const suyas = new Set((e.etiquetas ?? []).map(igual)); return l.every((t) => suyas.has(igual(t))); };
/** Las que hay, una vez cada una, con cuántos las llevan. */
export function etiquetasDe(l: readonly E['Equipo'][]): { etiqueta: string; n: number }[] {
  const m = new Map<string, { etiqueta: string; n: number }>();
  for (const e of l) for (const t of new Map((e.etiquetas ?? []).map((x) => [igual(x), x])).values()) { const x = m.get(igual(t)); if (x) x.n++; else m.set(igual(t), { etiqueta: t, n: 1 }); }
  return [...m.values()].sort((a, b) => a.etiqueta.localeCompare(b.etiqueta));
}
/** Agrega sin repetir; devuelve la misma lista si no cabe o ya está. */
export const agregar = (l: string[], t: string) => { const x = t.trim().slice(0, 24); return !x || l.length >= 12 || l.some((y) => igual(y) === igual(x)) ? l : [...l, x]; };
/** Solo http y https, sin usuario ni contraseña: lo demás no se enlaza. */
export const enlace = (v: string): URL | null => { try { const u = new URL(v); return ['http:', 'https:'].includes(u.protocol) && !u.username && !u.password ? u : null; } catch { return null; } };
