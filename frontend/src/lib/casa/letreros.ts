// Letreros de los equipos sobre la casa: cada uno busca un lado libre. Si no cabe en ninguno, se calla (queda al tocar su marca).
export interface Marca { id: string; x: number; y: number; texto: string; icono: boolean; peso: number }
type Caja = [number, number, number, number];
const cruza = (a: Caja, b: Caja) => a[0] < b[2] && a[2] > b[0] && a[1] < b[3] && a[3] > b[1];

/** Desplazamiento (px) del centro del letrero respecto a su marca. `marcas`: todo lo que se ve; con letrero, las que pesan. */
export function letreros(marcas: Marca[], { radio, rem, dentro, ocupado = [] }: { radio: number; rem: number; dentro: Caja; ocupado?: Caja[] }): Map<string, [number, number]> {
  const alto = rem * 0.75 * 1.6 + 6, sitios: Caja[] = [...ocupado], r = new Map<string, [number, number]>();
  const iconos = marcas.map((m): Caja => [m.x - radio, m.y - radio, m.x + radio, m.y + radio]);
  for (const m of marcas.filter((x) => x.peso < 9).sort((a, b) => a.peso - b.peso)) {
    const w = m.texto.length * rem * 0.75 * 0.58 + rem + (m.icono ? 14 + rem * 0.35 : 0) + 4, v = radio + 2 + alto / 2, h = radio + 3 + w / 2;
    const lados: [number, number][] = [[0, -v], [0, v], [h, 0], [-h, 0], [h - radio, -v], [radio - h, -v], [h - radio, v], [radio - h, v], [0, -v - alto], [0, v + alto], [h - radio, -v - alto], [radio - h, -v - alto], [h - radio, v + alto], [radio - h, v + alto]];
    const cajas = lados.map(([dx, dy]): Caja => [m.x + dx - w / 2, m.y + dy - alto / 2, m.x + dx + w / 2, m.y + dy + alto / 2]);
    const cabe = (c: Caja) => c[0] >= dentro[0] && c[1] >= dentro[1] && c[2] <= dentro[2] && c[3] <= dentro[3] && !sitios.some((s) => cruza(s, c));
    let k = cajas.findIndex((c) => cabe(c) && !iconos.some((i) => cruza(i, c)));
    if (k < 0 && m.peso < 2) k = cajas.findIndex(cabe); // lo que pide atención puede tapar una marca, nunca otro letrero
    if (k < 0) continue;
    sitios.push(cajas[k]!);
    r.set(m.id, lados[k]!);
  }
  return r;
}
