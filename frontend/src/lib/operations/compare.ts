// Comparación de configuraciones enteras. Portado de legado/app/web/js/comparar.js, sin tocar la página.
import type { E } from '#lib/api/client';
export type Row = E['DiffRow'];
const CONTEXT = 2;

/** Marca lo que difiere entre dos líneas: lo común al principio y al final queda sin marcar. */
export function mark(a: string, b: string): [[string, string, string], [string, string, string]] {
  let i = 0, f = 0;
  while (i < a.length && i < b.length && a[i] === b[i]) i++;
  while (f < a.length - i && f < b.length - i && a[a.length - 1 - f] === b[b.length - 1 - f]) f++;
  const m = (s: string): [string, string, string] => [s.slice(0, i), s.slice(i, s.length - f), s.slice(s.length - f)];
  return [m(a), m(b)];
}

/** Qué fila encabeza a cada una: la anterior con menos sangría que diga algo (no una llave); -1 si ninguna. Una pasada. */
export function lead(rows: Row[]): number[] {
  const stack: [number, number][] = []; // [fila, sangría], de afuera hacia adentro
  return rows.map((f, i) => {
    const t = f.a ?? f.b ?? '', s = t.search(/\S/);
    if (s < 0) return stack.at(-1)?.[0] ?? -1;
    while (stack.length && stack.at(-1)![1] >= s) stack.pop();
    const parent = stack.at(-1)?.[0] ?? -1;
    if (/[\p{L}\p{N}]/u.test(t)) stack.push([i, s]);
    return parent;
  });
}

/** Con «solo diferencias»: las distintas, su contexto y las líneas que encabezan su bloque. */
export function nearby(rows: Row[]): Set<number> {
  const v = new Set<number>(), parents = lead(rows);
  rows.forEach((f, i) => {
    if (f.t === 'same') return;
    for (let k = Math.max(0, i - CONTEXT); k <= Math.min(rows.length - 1, i + CONTEXT); k++) v.add(k);
    for (let k = parents[i]!; k >= 0; k = parents[k]!) v.add(k);
  });
  return v;
}

/** Primera y última fila de cada grupo seguido de diferencias: es por donde se salta. */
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
// El mismo renglón para la misma fila: al buscar solo se repinta lo que cambió.
const done = new WeakMap<Row, DiffLine>();
const fromRow = (f: Row, i: number): DiffLine => { let x = done.get(f); if (!x) done.set(f, (x = { type: 'row', i, f })); return x; };
/** `solo`: las diferencias, su contexto y lo hallado. `halla`: solo lo hallado y lo que lo encabeza. Los dos: lo hallado que además es distinto. */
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
