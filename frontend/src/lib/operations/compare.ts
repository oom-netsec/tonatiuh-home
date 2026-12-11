// Comparison of whole configurations. Ported from legado/app/web/js/comparar.js, without touching the page.
import type { E } from '#lib/api/client';
export type Row = E['DiffRow'];
const CONTEXT = 2;

/** Marks what differs between two lines: what they share at the start and end stays unmarked. */
export function mark(a: string, b: string): [[string, string, string], [string, string, string]] {
  let i = 0, f = 0;
  while (i < a.length && i < b.length && a[i] === b[i]) i++;
  while (f < a.length - i && f < b.length - i && a[a.length - 1 - f] === b[b.length - 1 - f]) f++;
  const m = (s: string): [string, string, string] => [s.slice(0, i), s.slice(i, s.length - f), s.slice(s.length - f)];
  return [m(a), m(b)];
}

/** Which row heads each one: the previous one with less indentation that says something (not a brace); -1 if none. One pass. */
export function lead(rows: Row[]): number[] {
  const stack: [number, number][] = []; // [row, indent], outside in
  return rows.map((f, i) => {
    const t = f.a ?? f.b ?? '', s = t.search(/\S/);
    if (s < 0) return stack.at(-1)?.[0] ?? -1;
    while (stack.length && stack.at(-1)![1] >= s) stack.pop();
    const parent = stack.at(-1)?.[0] ?? -1;
    if (/[\p{L}\p{N}]/u.test(t)) stack.push([i, s]);
    return parent;
  });
}

/** With «differences only»: the differing lines, their context and the lines heading their block. */
export function nearby(rows: Row[]): Set<number> {
  const v = new Set<number>(), parents = lead(rows);
  rows.forEach((f, i) => {
    if (f.t === 'same') return;
    for (let k = Math.max(0, i - CONTEXT); k <= Math.min(rows.length - 1, i + CONTEXT); k++) v.add(k);
    for (let k = parents[i]!; k >= 0; k = parents[k]!) v.add(k);
  });
  return v;
}

/** First and last row of each run of differences: that is where jumps land. */
export function blocks(rows: Row[]): { since: number; until: number; t: Row['t'] }[] {
  const r: { since: number; until: number; t: Row['t'] }[] = [];
  rows.forEach((f, i) => {
    if (f.t === 'same') return;
    const u = r[r.length - 1];
    if (u && u.until === i - 1) { u.until = i; if (u.t !== f.t) u.t = 'change'; } else r.push({ since: i, until: i, t: f.t });
  });
  return r;
}

export type DiffLine = { type: 'row'; i: number; f: Row } | { type: 'gap'; n: number; i: number; equal: boolean };
// The same line object for the same row: when searching only what changed is repainted.
const done = new WeakMap<Row, DiffLine>();
const fromRow = (f: Row, i: number): DiffLine => { let x = done.get(f); if (!x) done.set(f, (x = { type: 'row', i, f })); return x; };
/** `only`: the differences, their context and the matches. `finds`: only the matches and what heads them. Both: the matches that also differ. */
export function lines(rows: Row[], only: boolean, found: Set<number>, finds = false): DiffLine[] {
  let visible: Set<number> | null = null;
  if (finds) { visible = new Set(); const parents = lead(rows); for (const i of found) if (!only || rows[i]!.t !== 'same') for (let k = i; k >= 0 && !visible.has(k); k = parents[k]!) visible.add(k); } else if (only) { visible = nearby(rows); for (const i of found) visible.add(i); }
  const r: DiffLine[] = [];
  let n = 0, equal = true;
  const closes = (i: number) => { if (n) r.push({ type: 'gap', n, i, equal }); n = 0; equal = true; };
  rows.forEach((f, i) => {
    if (visible && !visible.has(i)) { n++; equal &&= f.t === 'same'; return; }
    closes(i);
    r.push(fromRow(f, i));
  });
  closes(rows.length);
  return r;
}
