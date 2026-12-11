import type { E } from '#lib/api/client';

/** A «round» top for the axis */
export function limit(max: number): number {
  if (max <= 0) return 1;
  const p = 10 ** Math.floor(Math.log10(max));
  return [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].map((k) => k * p).find((k) => k >= max)!;
}

/** Axis with no fixed range (audit F2): from zero to the top, or from the bottom when there are negatives (dBm), each side rounded. */
export function autoAxis(values: number[]): [number, number] {
  const max = Math.max(0, ...values), min = Math.min(0, ...values);
  return [min < 0 ? -limit(-min) : 0, max > 0 || min === 0 ? limit(max) : 0];
}

/** A series' strokes in a 1000×100 box; where a value is missing, the line breaks: nothing is made up. */
export function strokes(points: E['Point'][], since: number, until: number, t: number): { line: string; band: string } {
  const x = (p: E['Point']) => (((new Date(p.t).getTime() - since) / Math.max(1, until - since)) * 1000).toFixed(1);
  const y = (v: number) => (100 - Math.min(1, v / t) * 100).toFixed(2);
  let line = '', open = false, segment: E['Point'][] = [], band = '';
  const closes = () => {
    if (segment.length > 1) band += `${segment.map((p, i) => `${i ? 'L' : 'M'}${x(p)} ${y(p.max!)}`).join('')}${[...segment].reverse().map((p) => `L${x(p)} ${y(p.min!)}`).join('')}Z`;
    segment = [];
  };
  for (const p of points) {
    if (p.v === null) { open = false; closes(); continue; }
    line += `${open ? 'L' : 'M'}${x(p)} ${y(p.v)}`;
    open = true;
    if (p.min !== null && p.max !== null) segment.push(p);
    else closes();
  }
  closes();
  return { line, band };
}
