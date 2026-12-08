import type { E } from '#lib/api/cliente';

/** Tope «redondo» para el eje */
export function tope(max: number): number {
  if (max <= 0) return 1;
  const p = 10 ** Math.floor(Math.log10(max));
  return [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].map((k) => k * p).find((k) => k >= max)!;
}

/** Axis with no fixed range (audit F2): from zero to the top, or from the bottom when there are negatives (dBm), each side rounded. */
export function ejeAuto(valores: number[]): [number, number] {
  const max = Math.max(0, ...valores), min = Math.min(0, ...valores);
  return [min < 0 ? -tope(-min) : 0, max > 0 || min === 0 ? tope(max) : 0];
}

/** Trazos de una serie en una caja 1000×100; donde falta el dato, la línea se corta: no se inventa. */
export function trazos(puntos: E['Punto'][], desde: number, hasta: number, t: number): { linea: string; banda: string } {
  const x = (p: E['Punto']) => (((new Date(p.t).getTime() - desde) / Math.max(1, hasta - desde)) * 1000).toFixed(1);
  const y = (v: number) => (100 - Math.min(1, v / t) * 100).toFixed(2);
  let linea = '', abierto = false, tramo: E['Punto'][] = [], banda = '';
  const cierra = () => {
    if (tramo.length > 1) banda += `${tramo.map((p, i) => `${i ? 'L' : 'M'}${x(p)} ${y(p.max!)}`).join('')}${[...tramo].reverse().map((p) => `L${x(p)} ${y(p.min!)}`).join('')}Z`;
    tramo = [];
  };
  for (const p of puntos) {
    if (p.v === null) { abierto = false; cierra(); continue; }
    linea += `${abierto ? 'L' : 'M'}${x(p)} ${y(p.v)}`;
    abierto = true;
    if (p.min !== null && p.max !== null) tramo.push(p);
    else cierra();
  }
  cierra();
  return { linea, banda };
}
