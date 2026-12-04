// Comparación de configuraciones enteras. Portado de legado/app/web/js/comparar.js, sin tocar la página.
import type { E } from '#lib/api/cliente';
export type Fila = E['FilaDif'];
const CONTEXTO = 2;

/** Marca lo que difiere entre dos líneas: lo común al principio y al final queda sin marcar. */
export function marcar(a: string, b: string): [[string, string, string], [string, string, string]] {
  let i = 0, f = 0;
  while (i < a.length && i < b.length && a[i] === b[i]) i++;
  while (f < a.length - i && f < b.length - i && a[a.length - 1 - f] === b[b.length - 1 - f]) f++;
  const m = (s: string): [string, string, string] => [s.slice(0, i), s.slice(i, s.length - f), s.slice(s.length - f)];
  return [m(a), m(b)];
}

/** Qué fila encabeza a cada una: la anterior con menos sangría que diga algo (no una llave); -1 si ninguna. Una pasada. */
export function encabezan(filas: Fila[]): number[] {
  const pila: [number, number][] = []; // [fila, sangría], de afuera hacia adentro
  return filas.map((f, i) => {
    const t = f.a ?? f.b ?? '', s = t.search(/\S/);
    if (s < 0) return pila.at(-1)?.[0] ?? -1;
    while (pila.length && pila.at(-1)![1] >= s) pila.pop();
    const padre = pila.at(-1)?.[0] ?? -1;
    if (/[\p{L}\p{N}]/u.test(t)) pila.push([i, s]);
    return padre;
  });
}

/** Con «solo diferencias»: las distintas, su contexto y las líneas que encabezan su bloque. */
export function cercanas(filas: Fila[]): Set<number> {
  const v = new Set<number>(), padres = encabezan(filas);
  filas.forEach((f, i) => {
    if (f.t === 'igual') return;
    for (let k = Math.max(0, i - CONTEXTO); k <= Math.min(filas.length - 1, i + CONTEXTO); k++) v.add(k);
    for (let k = padres[i]!; k >= 0; k = padres[k]!) v.add(k);
  });
  return v;
}

/** Primera y última fila de cada grupo seguido de diferencias: es por donde se salta. */
export function bloques(filas: Fila[]): { desde: number; hasta: number; t: Fila['t'] }[] {
  const r: { desde: number; hasta: number; t: Fila['t'] }[] = [];
  filas.forEach((f, i) => {
    if (f.t === 'igual') return;
    const u = r[r.length - 1];
    if (u && u.hasta === i - 1) { u.hasta = i; if (u.t !== f.t) u.t = 'cambia'; } else r.push({ desde: i, hasta: i, t: f.t });
  });
  return r;
}

export type Renglon = { tipo: 'fila'; i: number; f: Fila } | { tipo: 'hueco'; n: number; i: number; iguales: boolean };
// El mismo renglón para la misma fila: al buscar solo se repinta lo que cambió.
const hechos = new WeakMap<Fila, Renglon>();
const deFila = (f: Fila, i: number): Renglon => { let x = hechos.get(f); if (!x) hechos.set(f, (x = { tipo: 'fila', i, f })); return x; };
/** `solo`: las diferencias, su contexto y lo hallado. `halla`: solo lo hallado y lo que lo encabeza. Los dos: lo hallado que además es distinto. */
export function renglones(filas: Fila[], solo: boolean, hallados: Set<number>, halla = false): Renglon[] {
  let visibles: Set<number> | null = null;
  if (halla) { visibles = new Set(); const padres = encabezan(filas); for (const i of hallados) if (!solo || filas[i]!.t !== 'igual') for (let k = i; k >= 0 && !visibles.has(k); k = padres[k]!) visibles.add(k); } else if (solo) { visibles = cercanas(filas); for (const i of hallados) visibles.add(i); }
  const r: Renglon[] = [];
  let n = 0, iguales = true;
  const cierra = (i: number) => { if (n) r.push({ tipo: 'hueco', n, i, iguales }); n = 0; iguales = true; };
  filas.forEach((f, i) => {
    if (visibles && !visibles.has(i)) { n++; iguales &&= f.t === 'igual'; return; }
    cierra(i);
    r.push(deFila(f, i));
  });
  cierra(filas.length);
  return r;
}
