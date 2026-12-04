// Tablas ordenables (1.20): clic en el encabezado ordena asc → desc → sin orden. Se ordenan los datos, no el texto pintado:
// números por número, IP por octeto, MAC por valor, y lo que falta siempre al final. El orden se recuerda por tabla en este navegador.
import { porIdioma } from '#lib/formato';

export type Valor = string | number | boolean | null | undefined;

const IP = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/, MAC = /^[0-9a-f]{2}([:-][0-9a-f]{2}){5}$/i;
const texto = porIdioma((r) => new Intl.Collator(r, { numeric: true, sensitivity: 'base' })); // el del idioma de quien mira

export function comparar(a: Valor, b: Valor): number {
  const fa = a == null || a === '', fb = b == null || b === '';
  if (fa || fb) return fa === fb ? 0 : fa ? 1 : -1;
  if (typeof a === 'number' && typeof b === 'number') return a - b;
  if (typeof a === 'boolean' || typeof b === 'boolean') return Number(a) - Number(b);
  const x = String(a), y = String(b), ix = IP.exec(x), iy = IP.exec(y);
  if (ix && iy) { for (let i = 1; i <= 4; i++) { const d = Number(ix[i]) - Number(iy[i]); if (d) return d; } return 0; }
  if (MAC.test(x) && MAC.test(y)) return x.toLowerCase().localeCompare(y.toLowerCase());
  return texto().compare(x, y);
}

export class Orden<T> {
  col = $state<string | null>(null);
  dir = $state<'asc' | 'desc'>('asc');
  #clave: string;
  /** `bajaPrimero`: columnas que empiezan de mayor a menor (lo más nuevo primero). */
  constructor(clave: string, private cols: Record<string, (x: T) => Valor>, private bajaPrimero: string[] = []) {
    this.#clave = `tonatiuh.orden.${clave}`;
    try { const g = JSON.parse(localStorage.getItem(this.#clave) ?? 'null') as { col: string; dir: 'asc' | 'desc' } | null; if (g && g.col in cols) { this.col = g.col; this.dir = g.dir === 'desc' ? 'desc' : 'asc'; } } catch { /* sin almacenamiento: sin orden guardado */ }
  }
  /** El nombre visible de cada columna, como lo pinta su encabezado: lo usa «Ordenar por» en las fichas del teléfono. */
  nombres = $state<Record<string, string>>({});
  alternar(k: string) {
    const primero = this.bajaPrimero.includes(k) ? 'desc' : 'asc';
    if (this.col !== k) this.poner(k, primero); else if (this.dir === primero) this.poner(k, primero === 'asc' ? 'desc' : 'asc'); else this.poner(null, 'asc');
  }
  poner(col: string | null, dir: 'asc' | 'desc') {
    this.col = col && col in this.cols ? col : null; this.dir = dir;
    try { if (this.col) localStorage.setItem(this.#clave, JSON.stringify({ col: this.col, dir: this.dir })); else localStorage.removeItem(this.#clave); } catch { /* solo dura esta visita */ }
  }
  aria(k: string): 'ascending' | 'descending' | 'none' { return this.col !== k ? 'none' : this.dir === 'asc' ? 'ascending' : 'descending'; }
  /** Estable; lo que falta va al final en los dos sentidos. Sin orden, la misma lista. */
  ordenar(l: T[]): T[] {
    const f = this.col ? this.cols[this.col] : undefined;
    if (!f) return l;
    const s = this.dir === 'asc' ? 1 : -1;
    return l.map((x, i) => ({ x, i, v: f(x) })).sort((a, b) => { const fa = a.v == null || a.v === '', fb = b.v == null || b.v === ''; if (fa || fb) return fa === fb ? a.i - b.i : fa ? 1 : -1; return s * comparar(a.v, b.v) || a.i - b.i; }).map((y) => y.x);
  }
}
