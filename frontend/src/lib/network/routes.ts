// Where each cable runs without crossing cards: a right-angle path along the corridors between them (A* over a grid of their edges).
import type { E } from '#lib/api/client';
import { HEIGHT, WIDTH } from './diagram';

export type P = [number, number];
export type Side = 'top' | 'right' | 'bottom' | 'left';
export interface Path { points: P[]; from: Side; to: Side }
interface Box { id: string; x0: number; y0: number; x1: number; y1: number }

const HALLWAY = 10; // how far from a card a cable runs
const SLACK = 3; // less than this is touching it
const ROUND = 45; // a corner costs as much as this length: straight paths
const LANES = [10, 18, 26]; // several lanes per corridor: two unrelated cables don't overlap
const OVER = 4; // sharing a segment with a cable of other devices
const CROSS = 60; // with no corridor possible (overlapping cards), crossing costs 60 times
const SIDES: Side[] = ['top', 'right', 'bottom', 'left'];

const anchor = (c: Box, l: Side): P => (l === 'top' ? [(c.x0 + c.x1) / 2, c.y0] : l === 'bottom' ? [(c.x0 + c.x1) / 2, c.y1] : l === 'left' ? [c.x0, (c.y0 + c.y1) / 2] : [c.x1, (c.y0 + c.y1) / 2]);
const away = ([x, y]: P, l: Side): P => (l === 'top' ? [x, y - HALLWAY] : l === 'bottom' ? [x, y + HALLWAY] : l === 'left' ? [x - HALLWAY, y] : [x + HALLWAY, y]);

/** Does the (horizontal or vertical) segment touch the inside of the box? */
export const touches = (a: P, b: P, c: { x0: number; y0: number; x1: number; y1: number }, h = 0) => Math.max(a[0], b[0]) > c.x0 - h && Math.min(a[0], b[0]) < c.x1 + h && Math.max(a[1], b[1]) > c.y0 - h && Math.min(a[1], b[1]) < c.y1 + h;

class Pile {
  #v: number[] = [];
  #k: number[] = [];
  get n() { return this.#v.length; }
  puts(v: number, k: number) {
    let i = this.#v.length;
    this.#v.push(v); this.#k.push(k);
    while (i) { const p = (i - 1) >> 1; if (this.#k[p]! <= k) break; this.#v[i] = this.#v[p]!; this.#k[i] = this.#k[p]!; i = p; }
    this.#v[i] = v; this.#k[i] = k;
  }
  takes(): number {
    const r = this.#v[0]!, v = this.#v.pop()!, k = this.#k.pop()!, n = this.#v.length;
    if (n) {
      let i = 0;
      for (;;) { let h = 2 * i + 1; if (h >= n) break; if (h + 1 < n && this.#k[h + 1]! < this.#k[h]!) h++; if (this.#k[h]! >= k) break; this.#v[i] = this.#v[h]!; this.#k[i] = this.#k[h]!; i = h; }
      this.#v[i] = v; this.#k[i] = k;
    }
    return r;
  }
}

export function drawRoutes(nodes: E['Node'][], links: E['Link'][]): Map<string, Path> {
  const boxes = nodes.map((n): Box => ({ id: n.device, x0: n.x, y0: n.y, x1: n.x + WIDTH, y1: n.y + HEIGHT }));
  const via = new Map(boxes.map((c) => [c.id, c])), r = new Map<string, Path>();
  const unique = (l: number[]) => [...new Set(l)].sort((a, b) => a - b);
  const xs = unique(boxes.flatMap((c) => [(c.x0 + c.x1) / 2, ...LANES.flatMap((k) => [c.x0 - k, c.x1 + k])])), ys = unique(boxes.flatMap((c) => [(c.y0 + c.y1) / 2, ...LANES.flatMap((k) => [c.y0 - k, c.y1 + k])]));
  const X = xs.length, Y = ys.length, ix = new Map(xs.map((x, i) => [x, i])), iy = new Map(ys.map((y, i) => [y, i]));
  // Cost of each grid segment: its length, multiplied if it runs over a card.
  const H = new Float64Array(X * Y), V = new Float64Array(X * Y); // from (i,j) to (i+1,j) and to (i,j+1)
  for (let j = 0; j < Y; j++) for (let i = 0; i < X; i++) {
    const a: P = [xs[i]!, ys[j]!];
    if (i + 1 < X) { const b: P = [xs[i + 1]!, ys[j]!]; H[j * X + i] = (b[0] - a[0]) * (boxes.some((c) => touches(a, b, c, SLACK)) ? CROSS : 1); }
    if (j + 1 < Y) { const b: P = [xs[i]!, ys[j + 1]!]; V[j * X + i] = (b[1] - a[1]) * (boxes.some((c) => touches(a, b, c, SLACK)) ? CROSS : 1); }
  }
  const useH = new Map<number, E['Link'][]>(), vUse = new Map<number, E['Link'][]>();
  const g = new Float64Array(X * Y * 2), de = new Int32Array(X * Y * 2), done = new Uint8Array(X * Y * 2);

  for (const l of links) {
    const A = via.get(l.a.device), B = via.get(l.b.device);
    if (!A || !B || A === B) continue;
    g.fill(Infinity); de.fill(-1); done.fill(0);
    const meta = new Map<number, Side>(), out = new Map<number, Side>(), m = new Pile();
    const bx = (B.x0 + B.x1) / 2, by = (B.y0 + B.y1) / 2;
    const node = (p: P) => iy.get(p[1])! * X + ix.get(p[0])!;
    const h = (v: number) => Math.max(0, Math.abs(xs[v % X]! - bx) - WIDTH / 2 - HALLWAY) + Math.max(0, Math.abs(ys[(v / X) | 0]! - by) - HEIGHT / 2 - HALLWAY);
    // The short segment leaving the card can also run over an adjacent neighbour.
    const short = (c: Box, side: Side) => { const p = anchor(c, side), q = away(p, side); return HALLWAY * (boxes.some((or) => or !== c && touches(p, q, or, SLACK)) ? CROSS : 1); };
    for (const side of SIDES) {
      meta.set(node(away(anchor(B, side), side)), side);
      const v = node(away(anchor(A, side), side)), s = v * 2 + (side === 'top' || side === 'bottom' ? 1 : 0); // leaves in its direction
      out.set(v, side);
      const c = short(A, side);
      if (c < g[s]!) { g[s] = c; m.puts(s, c + h(v)); }
    }
    const foreign = (or: E['Link']) => ![or.a.device, or.b.device].some((x) => x === l.a.device || x === l.b.device);
    const weighs = (m: Map<number, E['Link'][]>, t: number, cost: number) => (m.get(t)?.some(foreign) ? cost * OVER + 2 : cost);
    let end = -1, best = Infinity;
    while (m.n) {
      const s = m.takes();
      if (done[s]) continue;
      done[s] = 1;
      const v = s >> 1, d = s & 1, gs = g[s]!;
      if (gs + h(v) >= best) break;
      const side = meta.get(v);
      if (side) { const t = gs + short(B, side) + (d === (side === 'top' || side === 'bottom' ? 1 : 0) ? 0 : ROUND); if (t < best) { best = t; end = s; } }
      const i = v % X, j = (v / X) | 0;
      const test = (w: number, dd: number, cost: number) => { const ss = w * 2 + dd, n = gs + cost + (dd === d ? 0 : ROUND); if (n < g[ss]!) { g[ss] = n; de[ss] = s; m.puts(ss, n + h(w)); } };
      if (i + 1 < X) test(v + 1, 0, weighs(useH, v, H[v]!));
      if (i) test(v - 1, 0, weighs(useH, v - 1, H[v - 1]!));
      if (j + 1 < Y) test(v + X, 1, weighs(vUse, v, V[v]!));
      if (j) test(v - X, 1, weighs(vUse, v - X, V[v - X]!));
    }
    if (end < 0) continue;
    const ps: P[] = [];
    let s = end, v0 = end >> 1;
    for (let w = -1; s >= 0; s = de[s]!) {
      v0 = s >> 1;
      if (w >= 0 && w !== v0) { const t = Math.min(w, v0), m2 = Math.abs(w - v0) === 1 ? useH : vUse; m2.set(t, [...(m2.get(t) ?? []), l]); }
      w = v0;
      const p: P = [xs[v0 % X]!, ys[(v0 / X) | 0]!], u = ps[ps.length - 1]; if (!u || u[0] !== p[0] || u[1] !== p[1]) ps.push(p);
    }
    ps.reverse();
    const la = out.get(v0)!, lb = meta.get(end >> 1)!;
    r.set(l.id, { points: rights([anchor(A, la), ...ps, anchor(B, lb)]), from: la, to: lb });
  }
  return r;
}

/** Removes the extra points in the middle of a straight segment. */
function rights(ps: P[]): P[] {
  return ps.filter((p, i) => { const a = ps[i - 1], b = ps[i + 1]; return !a || !b || !((a[0] === p[0] && p[0] === b[0]) || (a[1] === p[1] && p[1] === b[1])); });
}

/** SVG path with rounded corners, and the midpoint for the label. */
export function stroke(ps: P[], radio = 5): { d: string; middle: P } {
  const dist = (a: P, b: P) => Math.hypot(b[0] - a[0], b[1] - a[1]);
  let d = `M${ps[0]![0]} ${ps[0]![1]}`;
  for (let i = 1; i < ps.length - 1; i++) {
    const [a, p, b] = [ps[i - 1]!, ps[i]!, ps[i + 1]!], k = Math.min(radio, dist(a, p) / 2, dist(p, b) / 2);
    const toward = (q: P): P => { const l = dist(p, q) || 1; return [p[0] + ((q[0] - p[0]) / l) * k, p[1] + ((q[1] - p[1]) / l) * k]; };
    const [u, w] = [toward(a), toward(b)];
    d += `L${u[0]} ${u[1]}Q${p[0]} ${p[1]} ${w[0]} ${w[1]}`;
  }
  const z = ps[ps.length - 1]!;
  d += `L${z[0]} ${z[1]}`;
  let missing = ps.slice(1).reduce((s, p, i) => s + dist(ps[i]!, p), 0) / 2, middle = ps[0]!;
  for (let i = 1; i < ps.length; i++) { const t = dist(ps[i - 1]!, ps[i]!); if (t >= missing) { const f = t ? missing / t : 0; middle = [ps[i - 1]![0] + (ps[i]![0] - ps[i - 1]![0]) * f, ps[i - 1]![1] + (ps[i]![1] - ps[i - 1]![1]) * f]; break; } missing -= t; }
  return { d, middle };
}
