// Por dónde pasa cada cable sin cruzar tarjetas: camino en escuadra por los pasillos entre ellas (A* sobre una rejilla de sus orillas).
import type { E } from '#lib/api/cliente';
import { ALTO, ANCHO } from './diagrama';

export type P = [number, number];
export type Lado = 'top' | 'right' | 'bottom' | 'left';
export interface Ruta { puntos: P[]; de: Lado; a: Lado }
interface Caja { id: string; x0: number; y0: number; x1: number; y1: number }

const PASILLO = 10; // a cuánto de una tarjeta corre un cable
const HOLGURA = 3; // menos que esto ya es tocarla
const VUELTA = 45; // una esquina cuesta como este tramo: caminos derechos
const CARRILES = [10, 18, 26]; // varios carriles por pasillo: dos cables ajenos no van encimados
const ENCIMA = 4; // compartir tramo con un cable de otros equipos
const CRUZAR = 60; // sin pasillo posible (tarjetas encimadas), cruzar cuesta 60 veces
const LADOS: Lado[] = ['top', 'right', 'bottom', 'left'];

const ancla = (c: Caja, l: Lado): P => (l === 'top' ? [(c.x0 + c.x1) / 2, c.y0] : l === 'bottom' ? [(c.x0 + c.x1) / 2, c.y1] : l === 'left' ? [c.x0, (c.y0 + c.y1) / 2] : [c.x1, (c.y0 + c.y1) / 2]);
const fuera = ([x, y]: P, l: Lado): P => (l === 'top' ? [x, y - PASILLO] : l === 'bottom' ? [x, y + PASILLO] : l === 'left' ? [x - PASILLO, y] : [x + PASILLO, y]);

/** ¿El tramo (horizontal o vertical) toca por dentro la caja? */
export const toca = (a: P, b: P, c: { x0: number; y0: number; x1: number; y1: number }, h = 0) => Math.max(a[0], b[0]) > c.x0 - h && Math.min(a[0], b[0]) < c.x1 + h && Math.max(a[1], b[1]) > c.y0 - h && Math.min(a[1], b[1]) < c.y1 + h;

class Monton {
  #v: number[] = [];
  #k: number[] = [];
  get n() { return this.#v.length; }
  mete(v: number, k: number) {
    let i = this.#v.length;
    this.#v.push(v); this.#k.push(k);
    while (i) { const p = (i - 1) >> 1; if (this.#k[p]! <= k) break; this.#v[i] = this.#v[p]!; this.#k[i] = this.#k[p]!; i = p; }
    this.#v[i] = v; this.#k[i] = k;
  }
  saca(): number {
    const r = this.#v[0]!, v = this.#v.pop()!, k = this.#k.pop()!, n = this.#v.length;
    if (n) {
      let i = 0;
      for (;;) { let h = 2 * i + 1; if (h >= n) break; if (h + 1 < n && this.#k[h + 1]! < this.#k[h]!) h++; if (this.#k[h]! >= k) break; this.#v[i] = this.#v[h]!; this.#k[i] = this.#k[h]!; i = h; }
      this.#v[i] = v; this.#k[i] = k;
    }
    return r;
  }
}

export function trazarRutas(nodos: E['Nodo'][], enlaces: E['Enlace'][]): Map<string, Ruta> {
  const cajas = nodos.map((n): Caja => ({ id: n.equipo, x0: n.x, y0: n.y, x1: n.x + ANCHO, y1: n.y + ALTO }));
  const por = new Map(cajas.map((c) => [c.id, c])), r = new Map<string, Ruta>();
  const unicos = (l: number[]) => [...new Set(l)].sort((a, b) => a - b);
  const xs = unicos(cajas.flatMap((c) => [(c.x0 + c.x1) / 2, ...CARRILES.flatMap((k) => [c.x0 - k, c.x1 + k])])), ys = unicos(cajas.flatMap((c) => [(c.y0 + c.y1) / 2, ...CARRILES.flatMap((k) => [c.y0 - k, c.y1 + k])]));
  const X = xs.length, Y = ys.length, ix = new Map(xs.map((x, i) => [x, i])), iy = new Map(ys.map((y, i) => [y, i]));
  // Costo de cada tramo de la rejilla: su largo, multiplicado si pisa una tarjeta.
  const H = new Float64Array(X * Y), V = new Float64Array(X * Y); // de (i,j) a (i+1,j) y a (i,j+1)
  for (let j = 0; j < Y; j++) for (let i = 0; i < X; i++) {
    const a: P = [xs[i]!, ys[j]!];
    if (i + 1 < X) { const b: P = [xs[i + 1]!, ys[j]!]; H[j * X + i] = (b[0] - a[0]) * (cajas.some((c) => toca(a, b, c, HOLGURA)) ? CRUZAR : 1); }
    if (j + 1 < Y) { const b: P = [xs[i]!, ys[j + 1]!]; V[j * X + i] = (b[1] - a[1]) * (cajas.some((c) => toca(a, b, c, HOLGURA)) ? CRUZAR : 1); }
  }
  const usoH = new Map<number, E['Enlace'][]>(), usoV = new Map<number, E['Enlace'][]>();
  const g = new Float64Array(X * Y * 2), de = new Int32Array(X * Y * 2), hecho = new Uint8Array(X * Y * 2);

  for (const l of enlaces) {
    const A = por.get(l.a.equipo), B = por.get(l.b.equipo);
    if (!A || !B || A === B) continue;
    g.fill(Infinity); de.fill(-1); hecho.fill(0);
    const meta = new Map<number, Lado>(), salida = new Map<number, Lado>(), m = new Monton();
    const bx = (B.x0 + B.x1) / 2, by = (B.y0 + B.y1) / 2;
    const nodo = (p: P) => iy.get(p[1])! * X + ix.get(p[0])!;
    const h = (v: number) => Math.max(0, Math.abs(xs[v % X]! - bx) - ANCHO / 2 - PASILLO) + Math.max(0, Math.abs(ys[(v / X) | 0]! - by) - ALTO / 2 - PASILLO);
    // El tramo corto que sale de la tarjeta también puede pisar a otra vecina pegada.
    const corto = (c: Caja, lado: Lado) => { const p = ancla(c, lado), q = fuera(p, lado); return PASILLO * (cajas.some((o) => o !== c && toca(p, q, o, HOLGURA)) ? CRUZAR : 1); };
    for (const lado of LADOS) {
      meta.set(nodo(fuera(ancla(B, lado), lado)), lado);
      const v = nodo(fuera(ancla(A, lado), lado)), s = v * 2 + (lado === 'top' || lado === 'bottom' ? 1 : 0); // sale en su dirección
      salida.set(v, lado);
      const c = corto(A, lado);
      if (c < g[s]!) { g[s] = c; m.mete(s, c + h(v)); }
    }
    const ajeno = (o: E['Enlace']) => ![o.a.equipo, o.b.equipo].some((x) => x === l.a.equipo || x === l.b.equipo);
    const pesa = (m: Map<number, E['Enlace'][]>, t: number, costo: number) => (m.get(t)?.some(ajeno) ? costo * ENCIMA + 2 : costo);
    let fin = -1, mejor = Infinity;
    while (m.n) {
      const s = m.saca();
      if (hecho[s]) continue;
      hecho[s] = 1;
      const v = s >> 1, d = s & 1, gs = g[s]!;
      if (gs + h(v) >= mejor) break;
      const lado = meta.get(v);
      if (lado) { const t = gs + corto(B, lado) + (d === (lado === 'top' || lado === 'bottom' ? 1 : 0) ? 0 : VUELTA); if (t < mejor) { mejor = t; fin = s; } }
      const i = v % X, j = (v / X) | 0;
      const prueba = (w: number, dd: number, costo: number) => { const ss = w * 2 + dd, n = gs + costo + (dd === d ? 0 : VUELTA); if (n < g[ss]!) { g[ss] = n; de[ss] = s; m.mete(ss, n + h(w)); } };
      if (i + 1 < X) prueba(v + 1, 0, pesa(usoH, v, H[v]!));
      if (i) prueba(v - 1, 0, pesa(usoH, v - 1, H[v - 1]!));
      if (j + 1 < Y) prueba(v + X, 1, pesa(usoV, v, V[v]!));
      if (j) prueba(v - X, 1, pesa(usoV, v - X, V[v - X]!));
    }
    if (fin < 0) continue;
    const ps: P[] = [];
    let s = fin, v0 = fin >> 1;
    for (let w = -1; s >= 0; s = de[s]!) {
      v0 = s >> 1;
      if (w >= 0 && w !== v0) { const t = Math.min(w, v0), m2 = Math.abs(w - v0) === 1 ? usoH : usoV; m2.set(t, [...(m2.get(t) ?? []), l]); }
      w = v0;
      const p: P = [xs[v0 % X]!, ys[(v0 / X) | 0]!], u = ps[ps.length - 1]; if (!u || u[0] !== p[0] || u[1] !== p[1]) ps.push(p);
    }
    ps.reverse();
    const la = salida.get(v0)!, lb = meta.get(fin >> 1)!;
    r.set(l.id, { puntos: derechos([ancla(A, la), ...ps, ancla(B, lb)]), de: la, a: lb });
  }
  return r;
}

/** Quita los puntos que sobran en medio de un tramo recto. */
function derechos(ps: P[]): P[] {
  return ps.filter((p, i) => { const a = ps[i - 1], b = ps[i + 1]; return !a || !b || !((a[0] === p[0] && p[0] === b[0]) || (a[1] === p[1] && p[1] === b[1])); });
}

/** Trazo SVG con esquinas suaves, y el punto medio para el letrero. */
export function trazo(ps: P[], radio = 5): { d: string; medio: P } {
  const dist = (a: P, b: P) => Math.hypot(b[0] - a[0], b[1] - a[1]);
  let d = `M${ps[0]![0]} ${ps[0]![1]}`;
  for (let i = 1; i < ps.length - 1; i++) {
    const [a, p, b] = [ps[i - 1]!, ps[i]!, ps[i + 1]!], k = Math.min(radio, dist(a, p) / 2, dist(p, b) / 2);
    const hacia = (q: P): P => { const l = dist(p, q) || 1; return [p[0] + ((q[0] - p[0]) / l) * k, p[1] + ((q[1] - p[1]) / l) * k]; };
    const [u, w] = [hacia(a), hacia(b)];
    d += `L${u[0]} ${u[1]}Q${p[0]} ${p[1]} ${w[0]} ${w[1]}`;
  }
  const z = ps[ps.length - 1]!;
  d += `L${z[0]} ${z[1]}`;
  let falta = ps.slice(1).reduce((s, p, i) => s + dist(ps[i]!, p), 0) / 2, medio = ps[0]!;
  for (let i = 1; i < ps.length; i++) { const t = dist(ps[i - 1]!, ps[i]!); if (t >= falta) { const f = t ? falta / t : 0; medio = [ps[i - 1]![0] + (ps[i]![0] - ps[i - 1]![0]) * f, ps[i - 1]![1] + (ps[i]![1] - ps[i - 1]![1]) * f]; break; } falta -= t; }
  return { d, medio };
}
