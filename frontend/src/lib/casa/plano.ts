// Los planos planos: de la casa (cm; y crece hacia la calle) a la pantalla y de regreso. Todo lo 2D pasa por aquí.
// Acostado como siempre lo ve el dueño: calle a la izquierda, fondo a la derecha, muro exterior (x = 0) arriba. Es un giro, no un espejo.
import { di } from '#lib/idioma/idioma.svelte';
import { casa, type Xy } from './iso';

export const aPlano = (x: number, y: number): Xy => [casa.fondo - y, x];
export const deCasa = (px: number, py: number) => ({ x: py, y: casa.fondo - px });
/** El rumbo se mide en la casa desde +x hacia +y, como en casa.yaml; en pantalla, desde la derecha y hacia abajo. */
export const rumbo = (angulo: number) => angulo + 90;
export const enPlano = <T extends { x: number; y: number }>(l: T) => { const [x, y] = aPlano(l.x, l.y); return { x, y }; };
export const puntos = (pol: number[][]) => pol.map(([x, y]) => aPlano(x!, y!).join(',')).join(' ');
/** Orilla del dibujo alrededor del terreno. */
export const ORILLA = { x: 64, y: 44 };

export interface Cuarto { nombre: string; tipo?: string; poligono: number[][]; estilo?: string | null; nota?: string | null; etiqueta?: number[] | null; acostado?: number[] | null }
type DeApi = { nombre: string; x: number; y: number; ancho: number; fondo: number; puntos?: number[][] };
/** Los cuartos los manda la API (con su contorno o, si no viene, su rectángulo); lo que no trae —estilo, nota, dónde va el nombre— sale de casa.yaml. */
export function cuartosDe(piso: string, api?: DeApi[]): Cuarto[] {
  const base: Cuarto[] = casa.pisos.find((p) => p.id === piso)?.salas ?? [];
  if (!api?.length) return base;
  return api.map((c, i) => ({
    ...(base[i]?.nombre === c.nombre ? base[i] : base.find((b) => b.nombre === c.nombre)), nombre: c.nombre,
    poligono: c.puntos && c.puntos.length > 2 ? c.puntos : [[c.x, c.y], [c.x + c.ancho, c.y], [c.x + c.ancho, c.y + c.fondo], [c.x, c.y + c.fondo]],
  }));
}

export const caja = (pol: number[][]) => { const xs = pol.map((p) => p[0]!), ys = pol.map((p) => p[1]!); return { x0: Math.min(...xs), y0: Math.min(...ys), x1: Math.max(...xs), y1: Math.max(...ys) }; };
export const m2 = (pol: number[][]) => Math.abs(pol.reduce((s, p, i) => { const q = pol[(i + 1) % pol.length]!; return s + p[0]! * q[1]! - q[0]! * p[1]!; }, 0)) / 2e4;

const dentro = (pol: number[][], x: number, y: number) => pol.reduce((d, a, i) => { const b = pol[(i + 1) % pol.length]!; return a[1]! > y !== b[1]! > y && x < a[0]! + ((y - a[1]!) / (b[1]! - a[1]!)) * (b[0]! - a[0]!) ? !d : d; }, false);
const cruza = (a: number[], b: number[]) => a[0]! < b[2]! && a[2]! > b[0]! && a[1]! < b[3]! && a[3]! > b[1]!;

/** Dónde va cada nombre, con su área y su nota si caben: su lugar de siempre (plano_svg.py) o, si ahí hay un equipo, el más cercano libre del cuarto. */
export function nombres(cuartos: Cuarto[], ocupado: number[][] = [], chica = false) {
  return cuartos.map((c) => {
    const { x0, y0, x1, y1 } = caja(c.poligono), w = y1 - y0, h = x1 - x0;
    const chico = w < 120 || h < 120, vertical = w < 120 && h > 200, e = c.acostado ?? c.etiqueta;
    const [X, Y] = aPlano(...((e ?? [(x0 + x1) / 2, (y0 + y1) / 2]) as Xy));
    const forma = (area: number | null, nota: string | null) => {
      const ancho = Math.max(c.nombre.length * (chico ? 10.5 : 14) * (chica ? (chico ? 1.35 : 1.2) : 1), (nota?.length ?? 0) * 8.6, area ? 90 : 0), abajo = nota ? 62 : area ? 34 : 8;
      const cajaEn = (x: number, y: number) => (vertical ? [x - 13, y - ancho / 2, x + 13, y + ancho / 2] : [x - ancho / 2, y - 26, x + ancho / 2, y + abajo]);
      return (x: number, y: number) => ({ nombre: c.nombre, x, y, chico, vertical, area, nota, caja: cajaEn(x, y) });
    };
    const area = chico || chica ? null : m2(c.poligono), nota = chico || chica ? null : (c.nota ?? null), y = chico || e ? Y : Y - (nota ? 22 : 10);
    const libre = (t: { caja: number[] }) => !ocupado.some((o) => cruza(o, t.caja));
    const cabe = (t: { caja: number[] }) => [[0, 1], [2, 1], [0, 3], [2, 3]].every(([a, b]) => { const q = deCasa(t.caja[a!]!, t.caja[b!]!); return dentro(c.poligono, q.x, q.y); });
    const primero = forma(area, nota)(X, y);
    if (libre(primero)) return primero;
    const pasos: [number, number][] = [];
    for (let dx = -600; dx <= 600; dx += 30) for (let dy = -240; dy <= 240; dy += 20) pasos.push([dx, dy]);
    pasos.sort((a, b) => Math.hypot(...a) - Math.hypot(...b));
    for (const f of [forma(area, nota), forma(area, null), forma(null, null)]) for (const [dx, dy] of pasos) { const t = f(X + dx, y + dy); if (libre(t) && cabe(t)) return t; }
    return primero;
  });
}

/** Dónde dice a dónde lleva la escalera: en su tramo largo. */
export function escaleraDe(piso: string, chica = false) {
  const e = casa.pisos.find((p) => p.id === piso)?.escalera;
  if (!e) return null;
  const c = caja(e.poligono), [x, y] = aPlano((e.poligono[0]![0]! + e.poligono[1]![0]!) / 2, (c.y0 + c.y1) / 2), texto = di('casa.escalera', { nombre: e.nombre }), w = texto.length * (chica ? 6.8 : 5.2);
  return { x, y, texto, poligono: e.poligono, caja: [x - w, y - 16, x + w, y + 16] };
}
