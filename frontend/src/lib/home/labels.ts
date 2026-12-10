// Letreros de los equipos sobre la casa: cada uno busca un lado libre. Si no cabe en ninguno, se calla (queda al tocar su marca).
export interface Brand { id: string; x: number; y: number; text: string; icon: boolean; weight: number }
type Box = [number, number, number, number];
const crosses = (a: Box, b: Box) => a[0] < b[2] && a[2] > b[0] && a[1] < b[3] && a[3] > b[1];

/** Desplazamiento (px) del centro del letrero respecto a su marca. `marcas`: todo lo que se ve; con letrero, las que pesan. */
export function labels(marks: Brand[], { radio, rem, inside, busy = [] }: { radio: number; rem: number; inside: Box; busy?: Box[] }): Map<string, [number, number]> {
  const height = rem * 0.75 * 1.6 + 6, sites: Box[] = [...busy], r = new Map<string, [number, number]>();
  const icons = marks.map((m): Box => [m.x - radio, m.y - radio, m.x + radio, m.y + radio]);
  for (const m of marks.filter((x) => x.weight < 9).sort((a, b) => a.weight - b.weight)) {
    const w = m.text.length * rem * 0.75 * 0.58 + rem + (m.icon ? 14 + rem * 0.35 : 0) + 4, v = radio + 2 + height / 2, h = radio + 3 + w / 2;
    const sides: [number, number][] = [[0, -v], [0, v], [h, 0], [-h, 0], [h - radio, -v], [radio - h, -v], [h - radio, v], [radio - h, v], [0, -v - height], [0, v + height], [h - radio, -v - height], [radio - h, -v - height], [h - radio, v + height], [radio - h, v + height]];
    const boxes = sides.map(([dx, dy]): Box => [m.x + dx - w / 2, m.y + dy - height / 2, m.x + dx + w / 2, m.y + dy + height / 2]);
    const fits = (c: Box) => c[0] >= inside[0] && c[1] >= inside[1] && c[2] <= inside[2] && c[3] <= inside[3] && !sites.some((s) => crosses(s, c));
    let k = boxes.findIndex((c) => fits(c) && !icons.some((i) => crosses(i, c)));
    if (k < 0 && m.weight < 2) k = boxes.findIndex(fits); // lo que pide atención puede tapar una marca, nunca otro letrero
    if (k < 0) continue;
    sites.push(boxes[k]!);
    r.set(m.id, sides[k]!);
  }
  return r;
}
