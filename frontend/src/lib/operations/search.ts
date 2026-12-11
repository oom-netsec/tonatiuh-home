// Search both columns of the comparison. Covered text is not searched: neither its mark nor what touches it.
import type { Row } from './compare';

export interface Options { regex: boolean; caps: boolean }
/** row → spans [from, to) on each side */
export interface SearchMatch { i: number; a: [number, number][]; b: [number, number][] }
export interface Result { rows: SearchMatch[]; a: number; b: number; cuts: boolean; error?: 'bad' | 'takes' }
export const LENGTH = 200, LIMIT = 5000; // of the expression; of matches per side
export const EMPTY: Result = { rows: [], a: 0, b: 0, cuts: false };

/** How the core marks a secret (backups/cap.go). */
const COVERED = /‹hidden [0-9a-f]{4}›/g;
const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
/** Null if not a valid expression. */
export function expression(q: string, or: Options): RegExp | null {
  try { return new RegExp(or.regex ? q : escape(q), or.caps ? 'gu' : 'giu'); } catch {
    if (!or.regex) return null;
    try { return new RegExp(q, or.caps ? 'g' : 'gi'); } catch { return null; } // no «u» in case it has an escape that is invalid there
  }
}

export function segments(text: string | null, e: RegExp, limit: number): [number, number][] {
  if (!text) return [];
  const hidden = [...text.matchAll(COVERED)].map((m): [number, number] => [m.index, m.index + m[0].length]);
  const clean = hidden.length ? text.replace(COVERED, (m) => '\n'.repeat(m.length)) : text; // same length, so nothing else shifts
  const r: [number, number][] = [];
  e.lastIndex = 0;
  for (let m = e.exec(clean); m && r.length < limit; m = e.exec(clean)) {
    if (!m[0].length) { e.lastIndex = m.index + (e.unicode && clean.codePointAt(m.index)! > 0xffff ? 2 : 1); continue; } // «a*» matches nothing: not a match; with «u», it would step back into the middle of a pair
    const d = m.index, h = d + m[0].length;
    if (!hidden.some(([x, y]) => d < y && h > x)) r.push([d, h]);
  }
  return r;
}

export function find(rows: Row[], q: string, or: Options): Result {
  if (!q) return EMPTY;
  const e = q.length <= LENGTH ? expression(q, or) : null;
  if (!e) return { ...EMPTY, error: 'bad' };
  const r: Result = { rows: [], a: 0, b: 0, cuts: false };
  for (const [i, f] of rows.entries()) {
    const a = segments(f.a, e, LIMIT - r.a), b = segments(f.b, e, LIMIT - r.b);
    if (a.length || b.length) r.rows.push({ i, a, b });
    r.a += a.length; r.b += b.length;
    if (r.a >= LIMIT || r.b >= LIMIT) { r.cuts = true; break; }
  }
  return r;
}

export interface Chunk { t: string; diff: boolean; h: boolean }
/** The line in pieces, with differences and matches at once: neither hides the other. */
export function chunks(text: string, diff: [number, number] | null, hs: [number, number][]): Chunk[] {
  const cuts = [...new Set([0, text.length, ...(diff ?? []), ...hs.flat()])].filter((x) => x >= 0 && x <= text.length).sort((x, y) => x - y);
  let j = 0; // they come in order and don't overlap
  return cuts.slice(0, -1).map((d, k) => { const h = cuts[k + 1]!; while (j < hs.length && hs[j]![1] <= d) j++; return { t: text.slice(d, h), diff: !!diff && d >= diff[0] && h <= diff[1], h: j < hs.length && hs[j]![0] <= d }; });
}
