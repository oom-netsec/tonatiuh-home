// Ficha del equipo: fechas sin hora, garantía, etiquetas y enlaces.
import { tr } from '#lib/language/language.svelte';
import { dates } from '#lib/format';
import type { E } from '#lib/api/client';

const DAY = dates({ day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' });
/** Un día del calendario, sin hora: el mismo en cualquier aparato. */
export const day = (d: string) => (Number.isNaN(Date.parse(`${d}T00:00:00Z`)) ? d : DAY.format(new Date(`${d}T00:00:00Z`)));
export const SOON = 60;
export type Expires = 'soon' | 'expired' | '';
/** Los días los cuenta el núcleo con el día de la casa. */
export const expires = (e: E['Device']): Expires => (e.warrantyDays == null ? '' : e.warrantyDays < 0 ? 'expired' : e.warrantyDays <= SOON ? 'soon' : '');
export const saysWarranty = (n: number) => (n < 0 ? tr('devices.expiredDaysAgo', { n: -n }) : n === 0 ? tr('devices.expiresToday') : tr('devices.expiresDays', { n }));
/** Mayúsculas iguales, acentos distintos: como el núcleo. */
export const same = (t: string) => t.trim().toLowerCase();
export const takesAll = (e: E['Device'], l: readonly string[]) => { const own = new Set((e.labels ?? []).map(same)); return l.every((t) => own.has(same(t))); };
/** Las que hay, una vez cada una, con cuántos las llevan. */
export function labelsOf(l: readonly E['Device'][]): { label: string; n: number }[] {
  const m = new Map<string, { label: string; n: number }>();
  for (const e of l) for (const t of new Map((e.labels ?? []).map((x) => [same(x), x])).values()) { const x = m.get(same(t)); if (x) x.n++; else m.set(same(t), { label: t, n: 1 }); }
  return [...m.values()].sort((a, b) => a.label.localeCompare(b.label));
}
/** Agrega sin repetir; devuelve la misma lista si no cabe o ya está. */
export const add = (l: string[], t: string) => { const x = t.trim().slice(0, 24); return !x || l.length >= 12 || l.some((y) => same(y) === same(x)) ? l : [...l, x]; };
/** Solo http y https, sin usuario ni contraseña: lo demás no se enlaza. */
export const link = (v: string): URL | null => { try { const u = new URL(v); return ['http:', 'https:'].includes(u.protocol) && !u.username && !u.password ? u : null; } catch { return null; } };
