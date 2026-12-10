// De la geometría que manda el núcleo con sesión (cm reales) a la maqueta isométrica: se proyecta una vez, al entrar. Sin importar nada: también la usa el simulador.
export interface Layout { lot: number[]; floors: LayoutFloor[] }
export interface LayoutFloor { id: string; title: string; rooms: LayoutRoom[]; stairs: { name: string; polygon: number[][] } | null; entrance: number[][] | null }
export interface LayoutRoom { name: string; type: string; open: boolean; polygon: number[][]; style: string | null; note: string | null; label: number[] | null; lying: number[] | null }
interface WallSegment { axis: 'h' | 'v'; fixed: number; p: number; q: number; ext: boolean }

export const COS = Math.sqrt(3) / 2, SEN = 0.5;
export const EXT_HEIGHT = 95, ALTO_INT = 62, SLAB = 16;
const r1 = (n: number) => Math.round(n * 10) / 10;
/** cm de la casa → plano de la pantalla (cm isométricos); z hacia arriba */
export const iso = (x: number, y: number, z = 0): number[] => [r1((x - y) * COS), r1((x + y) * SEN - z)];
const d = (ps: number[][], closes = true) => ps.map((p, i) => `${i ? 'L' : 'M'}${p[0]} ${p[1]}`).join('') + (closes ? 'Z' : '');
const floorPlan = (pol: number[][], z = 0) => d(pol.map(([x, y]) => iso(x!, y!, z)));
const xy = (pol: number[][]) => { const xs = pol.map((q) => q[0]!), ys = pol.map((q) => q[1]!); return { x0: Math.min(...xs), x1: Math.max(...xs), y0: Math.min(...ys), y1: Math.max(...ys) }; };

/** Muros únicos: parte los lados que se enciman y cuenta de cuántos cuartos son (1 = exterior). */
export function wallSegments(rooms: { polygon: number[][] }[], entrance: number[][] | null): WallSegment[] {
  const lines = new Map<string, number[][]>(); // «h:y» o «v:x» → tramos
  for (const c of rooms) for (const [k, a] of c.polygon.entries()) {
    const b = c.polygon[(k + 1) % c.polygon.length]!, h = a[1] === b[1], l = h ? `h:${a[1]}` : `v:${a[0]}`, [i, f] = h ? [a[0]!, b[0]!] : [a[1]!, b[1]!];
    if (!lines.has(l)) lines.set(l, []);
    lines.get(l)!.push([Math.min(i, f), Math.max(i, f)]);
  }
  const out: WallSegment[] = [];
  for (const [k, ts] of lines) {
    const axis = k[0] as 'h' | 'v', fixed = Number(k.slice(2));
    const gap = entrance && axis === 'h' && entrance[0]![1] === fixed ? [entrance[0]![0]!, entrance[1]![0]!] : null;
    const cuts = [...new Set([...ts.flat(), ...(gap ?? [])])].sort((a, b) => a - b);
    let previous: WallSegment | null = null;
    for (let i = 0; i + 1 < cuts.length; i++) {
      const p = cuts[i]!, q = cuts[i + 1]!, n = ts.filter(([u, v]) => u! <= p && v! >= q).length;
      if (!n || (gap && p >= gap[0]! && q <= gap[1]!)) { previous = null; continue; }
      const ext = n === 1;
      if (previous && previous.ext === ext) previous.q = q; else out.push((previous = { axis, fixed, p, q, ext }));
    }
  }
  return out;
}

/** Hasta dónde llega un contorno en escuadra a esa altura, y si no, en su orilla. */
function until(pol: number[][], y: number): number {
  const xs = pol.flatMap((a, i) => { const b = pol[(i + 1) % pol.length]!; return a[0] === b[0] && Math.min(a[1]!, b[1]!) <= y && Math.max(a[1]!, b[1]!) > y ? [a[0]!] : []; });
  return xs.length ? Math.max(...xs) : xy(pol.filter((p) => p[1]! >= y - 0.01)).x1;
}

export function build({ lot, floors: raw }: Layout) {
  const width = lot[0] ?? 0, depth = lot[1] ?? 0;
  const floors = raw.map((f) => {
    const closed = f.rooms.filter((c) => !c.open && c.type !== 'stairs'), garages = f.rooms.filter((c) => c.open && c.type === 'garage');
    const ms = wallSegments([...closed, ...garages], f.entrance).map((m) => {
      const z = m.ext ? EXT_HEIGHT : ALTO_INT;
      const [a, b] = m.axis === 'h' ? [[m.p, m.fixed], [m.q, m.fixed]] as const : [[m.fixed, m.p], [m.fixed, m.q]] as const;
      const a0 = iso(a[0], a[1]), b0 = iso(b[0], b[1]), a1 = iso(a[0], a[1], z), b1 = iso(b[0], b[1], z);
      return { face: m.axis as string, ext: m.ext, d: d([a0, b0, b1, a1]), edge: d([a1, b1], false), z: (a[0] + a[1] + b[0] + b[1]) / 2, a: [...a], b: [...b], height: z };
    }).sort((a, b) => a.z - b.z);
    const steps = [f.rooms.find((c) => c.type === 'stairs')?.polygon, f.stairs?.polygon.slice(0, 6)].filter((p): p is number[][] => !!p?.length).flatMap((p) => {
      const { x0, x1, y0, y1 } = xy(p), n = Math.round((y1 - y0) / 28);
      return Array.from({ length: n + 1 }, (_, i) => { const y = y0 + ((y1 - y0) * i) / n, xf = p.length > 4 ? until(p, y) : x1; return d([iso(x0, y), iso(xf, y)], false); });
    });
    const beams = f.rooms.filter((c) => c.style === 'pergola').flatMap((c) => {
      const { x0, x1, y0, y1 } = xy(c.polygon), n = Math.round((y1 - y0) / 88);
      return Array.from({ length: n + 1 }, (_, i) => { const y = y0 + ((y1 - y0) * i) / n; return d([iso(x0, y, EXT_HEIGHT), iso(x1, y, EXT_HEIGHT)], false); })
        .concat([d([iso(x0, y0, EXT_HEIGHT), iso(x0, y1, EXT_HEIGHT)], false), d([iso(x1, y0, EXT_HEIGHT), iso(x1, y1, EXT_HEIGHT)], false)]);
    });
    return {
      id: f.id, title: f.title,
      slab: floorPlan([[0, 0], [width, 0], [width, depth], [0, depth]]),
      rim: [d([iso(width, 0), iso(width, depth), iso(width, depth, -SLAB), iso(width, 0, -SLAB)]), d([iso(0, depth), iso(width, depth), iso(width, depth, -SLAB), iso(0, depth, -SLAB)])],
      edge: d([iso(0, depth), iso(width, depth), iso(width, 0)], false), outline: d([iso(0, depth), iso(0, 0), iso(width, 0)], false),
      shadow: floorPlan([[-70, -20], [width + 60, 20], [width + 90, depth + 110], [-30, depth + 80]], -70),
      rooms: f.rooms.filter((c) => c.type !== 'stairs' && c.type !== 'hallway').map((c) => {
        const { x0, x1, y0, y1 } = xy(c.polygon), [cx, cy] = iso(c.label?.[0] ?? (x0 + x1) / 2, c.label?.[1] ?? (y0 + y1) / 2);
        return { name: c.name, type: c.type, cx: cx!, cy: cy!, open: c.open, d: floorPlan(c.polygon), polygon: c.polygon };
      }),
      wallSegments: ms.map(({ z: _z, ...m }) => m), steps, beams,
      // Para los planos planos (plano.ts): todos los cuartos. La maqueta no los usa.
      allRooms: f.rooms.map((c) => ({ name: c.name, type: c.type, polygon: c.polygon, style: c.style, note: c.note, label: c.label, lying: c.lying })),
      stairs: f.stairs, entrance: f.entrance,
    };
  });
  const left = iso(0, depth)[0]!, right = iso(width, 0)[0]!;
  return { width, depth, box: { x: left, width: r1(right - left), height: iso(width, depth)[1]! }, floors };
}
export type Home = ReturnType<typeof build>;
