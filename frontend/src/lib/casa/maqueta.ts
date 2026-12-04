// De la geometría que manda el núcleo con sesión (cm reales) a la maqueta isométrica: se proyecta una vez, al entrar. Sin importar nada: también la usa el simulador.
export interface Maqueta { terreno: number[]; pisos: PisoMaqueta[] }
export interface PisoMaqueta { id: string; titulo: string; cuartos: CuartoMaqueta[]; escalera: { nombre: string; poligono: number[][] } | null; entrada: number[][] | null }
export interface CuartoMaqueta { nombre: string; tipo: string; abierto: boolean; poligono: number[][]; estilo: string | null; nota: string | null; etiqueta: number[] | null; acostado: number[] | null }
interface Muro { eje: 'h' | 'v'; fijo: number; p: number; q: number; ext: boolean }

export const COS = Math.sqrt(3) / 2, SEN = 0.5;
export const ALTO_EXT = 95, ALTO_INT = 62, LOSA = 16;
const r1 = (n: number) => Math.round(n * 10) / 10;
/** cm de la casa → plano de la pantalla (cm isométricos); z hacia arriba */
export const iso = (x: number, y: number, z = 0): number[] => [r1((x - y) * COS), r1((x + y) * SEN - z)];
const d = (ps: number[][], cierra = true) => ps.map((p, i) => `${i ? 'L' : 'M'}${p[0]} ${p[1]}`).join('') + (cierra ? 'Z' : '');
const plano = (pol: number[][], z = 0) => d(pol.map(([x, y]) => iso(x!, y!, z)));
const xy = (pol: number[][]) => { const xs = pol.map((q) => q[0]!), ys = pol.map((q) => q[1]!); return { x0: Math.min(...xs), x1: Math.max(...xs), y0: Math.min(...ys), y1: Math.max(...ys) }; };

/** Muros únicos: parte los lados que se enciman y cuenta de cuántos cuartos son (1 = exterior). */
export function muros(cuartos: { poligono: number[][] }[], entrada: number[][] | null): Muro[] {
  const lineas = new Map<string, number[][]>(); // «h:y» o «v:x» → tramos
  for (const c of cuartos) for (const [k, a] of c.poligono.entries()) {
    const b = c.poligono[(k + 1) % c.poligono.length]!, h = a[1] === b[1], l = h ? `h:${a[1]}` : `v:${a[0]}`, [i, f] = h ? [a[0]!, b[0]!] : [a[1]!, b[1]!];
    if (!lineas.has(l)) lineas.set(l, []);
    lineas.get(l)!.push([Math.min(i, f), Math.max(i, f)]);
  }
  const out: Muro[] = [];
  for (const [k, ts] of lineas) {
    const eje = k[0] as 'h' | 'v', fijo = Number(k.slice(2));
    const hueco = entrada && eje === 'h' && entrada[0]![1] === fijo ? [entrada[0]![0]!, entrada[1]![0]!] : null;
    const cortes = [...new Set([...ts.flat(), ...(hueco ?? [])])].sort((a, b) => a - b);
    let previo: Muro | null = null;
    for (let i = 0; i + 1 < cortes.length; i++) {
      const p = cortes[i]!, q = cortes[i + 1]!, n = ts.filter(([u, v]) => u! <= p && v! >= q).length;
      if (!n || (hueco && p >= hueco[0]! && q <= hueco[1]!)) { previo = null; continue; }
      const ext = n === 1;
      if (previo && previo.ext === ext) previo.q = q; else out.push((previo = { eje, fijo, p, q, ext }));
    }
  }
  return out;
}

/** Hasta dónde llega un contorno en escuadra a esa altura, y si no, en su orilla. */
function hasta(pol: number[][], y: number): number {
  const xs = pol.flatMap((a, i) => { const b = pol[(i + 1) % pol.length]!; return a[0] === b[0] && Math.min(a[1]!, b[1]!) <= y && Math.max(a[1]!, b[1]!) > y ? [a[0]!] : []; });
  return xs.length ? Math.max(...xs) : xy(pol.filter((p) => p[1]! >= y - 0.01)).x1;
}

export function construir({ terreno, pisos: crudos }: Maqueta) {
  const ancho = terreno[0] ?? 0, fondo = terreno[1] ?? 0;
  const pisos = crudos.map((f) => {
    const cerrados = f.cuartos.filter((c) => !c.abierto && c.tipo !== 'escalera'), cocheras = f.cuartos.filter((c) => c.abierto && c.tipo === 'cochera');
    const ms = muros([...cerrados, ...cocheras], f.entrada).map((m) => {
      const z = m.ext ? ALTO_EXT : ALTO_INT;
      const [a, b] = m.eje === 'h' ? [[m.p, m.fijo], [m.q, m.fijo]] as const : [[m.fijo, m.p], [m.fijo, m.q]] as const;
      const a0 = iso(a[0], a[1]), b0 = iso(b[0], b[1]), a1 = iso(a[0], a[1], z), b1 = iso(b[0], b[1], z);
      return { cara: m.eje as string, ext: m.ext, d: d([a0, b0, b1, a1]), filo: d([a1, b1], false), z: (a[0] + a[1] + b[0] + b[1]) / 2, a: [...a], b: [...b], alto: z };
    }).sort((a, b) => a.z - b.z);
    const escalones = [f.cuartos.find((c) => c.tipo === 'escalera')?.poligono, f.escalera?.poligono.slice(0, 6)].filter((p): p is number[][] => !!p?.length).flatMap((p) => {
      const { x0, x1, y0, y1 } = xy(p), n = Math.round((y1 - y0) / 28);
      return Array.from({ length: n + 1 }, (_, i) => { const y = y0 + ((y1 - y0) * i) / n, xf = p.length > 4 ? hasta(p, y) : x1; return d([iso(x0, y), iso(xf, y)], false); });
    });
    const vigas = f.cuartos.filter((c) => c.estilo === 'pergola').flatMap((c) => {
      const { x0, x1, y0, y1 } = xy(c.poligono), n = Math.round((y1 - y0) / 88);
      return Array.from({ length: n + 1 }, (_, i) => { const y = y0 + ((y1 - y0) * i) / n; return d([iso(x0, y, ALTO_EXT), iso(x1, y, ALTO_EXT)], false); })
        .concat([d([iso(x0, y0, ALTO_EXT), iso(x0, y1, ALTO_EXT)], false), d([iso(x1, y0, ALTO_EXT), iso(x1, y1, ALTO_EXT)], false)]);
    });
    return {
      id: f.id, titulo: f.titulo,
      losa: plano([[0, 0], [ancho, 0], [ancho, fondo], [0, fondo]]),
      canto: [d([iso(ancho, 0), iso(ancho, fondo), iso(ancho, fondo, -LOSA), iso(ancho, 0, -LOSA)]), d([iso(0, fondo), iso(ancho, fondo), iso(ancho, fondo, -LOSA), iso(0, fondo, -LOSA)])],
      filo: d([iso(0, fondo), iso(ancho, fondo), iso(ancho, 0)], false), contorno: d([iso(0, fondo), iso(0, 0), iso(ancho, 0)], false),
      sombra: plano([[-70, -20], [ancho + 60, 20], [ancho + 90, fondo + 110], [-30, fondo + 80]], -70),
      cuartos: f.cuartos.filter((c) => c.tipo !== 'escalera' && c.tipo !== 'pasillo').map((c) => {
        const { x0, x1, y0, y1 } = xy(c.poligono), [cx, cy] = iso(c.etiqueta?.[0] ?? (x0 + x1) / 2, c.etiqueta?.[1] ?? (y0 + y1) / 2);
        return { nombre: c.nombre, tipo: c.tipo, cx: cx!, cy: cy!, abierto: c.abierto, d: plano(c.poligono), poligono: c.poligono };
      }),
      muros: ms.map(({ z: _z, ...m }) => m), escalones, vigas,
      // Para los planos planos (plano.ts): todos los cuartos. La maqueta no los usa.
      salas: f.cuartos.map((c) => ({ nombre: c.nombre, tipo: c.tipo, poligono: c.poligono, estilo: c.estilo, nota: c.nota, etiqueta: c.etiqueta, acostado: c.acostado })),
      escalera: f.escalera, entrada: f.entrada,
    };
  });
  const izq = iso(0, fondo)[0]!, der = iso(ancho, 0)[0]!;
  return { ancho, fondo, caja: { x: izq, ancho: r1(der - izq), alto: iso(ancho, fondo)[1]! }, pisos };
}
export type Casa = ReturnType<typeof construir>;
