// Flat floor plans: from the house (cm; y grows toward the street) to the screen and back. All 2D goes through here.
// Laid on its side as the owner always sees it: street on the left, back on the right, exterior wall (x = 0) on top. A rotation, not a mirror.
import { tr } from '#lib/language/language.svelte';
import { home, type Xy } from './iso';

export const toFloorPlan = (x: number, y: number): Xy => [home.depth - y, x];
export const fromHome = (px: number, py: number) => ({ x: py, y: home.depth - px });
/** In the house a bearing is measured from +x toward +y, as in casa.yaml; on screen, from the right and downward. */
export const heading = (angle: number) => angle + 90;
export const inFloorPlan = <T extends { x: number; y: number }>(l: T) => { const [x, y] = toFloorPlan(l.x, l.y); return { x, y }; };
export const points = (pol: number[][]) => pol.map(([x, y]) => toFloorPlan(x!, y!).join(',')).join(' ');
/** Drawing margin around the lot. */
export const EDGE = { x: 64, y: 44 };

export interface Room { name: string; type?: string; polygon: number[][]; style?: string | null; note?: string | null; label?: number[] | null; lying?: number[] | null }
type FromApi = { name: string; x: number; y: number; width: number; depth: number; points?: number[][] };
/** The API sends the rooms (with their outline or, if missing, their rectangle); what it doesn't carry (style, note, where the name goes) comes from casa.yaml. */
export function roomsOf(floor: string, api?: FromApi[]): Room[] {
  const base: Room[] = home.floors.find((p) => p.id === floor)?.allRooms ?? [];
  if (!api?.length) return base;
  return api.map((c, i) => ({
    ...(base[i]?.name === c.name ? base[i] : base.find((b) => b.name === c.name)), name: c.name,
    polygon: c.points && c.points.length > 2 ? c.points : [[c.x, c.y], [c.x + c.width, c.y], [c.x + c.width, c.y + c.depth], [c.x, c.y + c.depth]],
  }));
}

export const box = (pol: number[][]) => { const xs = pol.map((p) => p[0]!), ys = pol.map((p) => p[1]!); return { x0: Math.min(...xs), y0: Math.min(...ys), x1: Math.max(...xs), y1: Math.max(...ys) }; };
export const m2 = (pol: number[][]) => Math.abs(pol.reduce((s, p, i) => { const q = pol[(i + 1) % pol.length]!; return s + p[0]! * q[1]! - q[0]! * p[1]!; }, 0)) / 2e4;

const inside = (pol: number[][], x: number, y: number) => pol.reduce((d, a, i) => { const b = pol[(i + 1) % pol.length]!; return a[1]! > y !== b[1]! > y && x < a[0]! + ((y - a[1]!) / (b[1]! - a[1]!)) * (b[0]! - a[0]!) ? !d : d; }, false);
const crosses = (a: number[], b: number[]) => a[0]! < b[2]! && a[2]! > b[0]! && a[1]! < b[3]! && a[3]! > b[1]!;

/** Where each name goes, with its area and note if they fit: its usual spot (plano_svg.py) or, if a device is there, the closest free spot in the room. */
export function names(rooms: Room[], busy: number[][] = [], small = false) {
  return rooms.map((c) => {
    const { x0, y0, x1, y1 } = box(c.polygon), w = y1 - y0, h = x1 - x0;
    const smallRoom = w < 120 || h < 120, vertical = w < 120 && h > 200, e = c.lying ?? c.label;
    const [X, Y] = toFloorPlan(...((e ?? [(x0 + x1) / 2, (y0 + y1) / 2]) as Xy));
    const shape = (area: number | null, note: string | null) => {
      const width = Math.max(c.name.length * (smallRoom ? 10.5 : 14) * (small ? (smallRoom ? 1.35 : 1.2) : 1), (note?.length ?? 0) * 8.6, area ? 90 : 0), down = note ? 62 : area ? 34 : 8;
      const inBox = (x: number, y: number) => (vertical ? [x - 13, y - width / 2, x + 13, y + width / 2] : [x - width / 2, y - 26, x + width / 2, y + down]);
      return (x: number, y: number) => ({ name: c.name, x, y, small: smallRoom, vertical, area, note, box: inBox(x, y) });
    };
    const area = smallRoom || small ? null : m2(c.polygon), note = smallRoom || small ? null : (c.note ?? null), y = smallRoom || e ? Y : Y - (note ? 22 : 10);
    const free = (t: { box: number[] }) => !busy.some((or) => crosses(or, t.box));
    const fits = (t: { box: number[] }) => [[0, 1], [2, 1], [0, 3], [2, 3]].every(([a, b]) => { const q = fromHome(t.box[a!]!, t.box[b!]!); return inside(c.polygon, q.x, q.y); });
    const first = shape(area, note)(X, y);
    if (free(first)) return first;
    const steps: [number, number][] = [];
    for (let dx = -600; dx <= 600; dx += 30) for (let dy = -240; dy <= 240; dy += 20) steps.push([dx, dy]);
    steps.sort((a, b) => Math.hypot(...a) - Math.hypot(...b));
    for (const f of [shape(area, note), shape(area, null), shape(null, null)]) for (const [dx, dy] of steps) { const t = f(X + dx, y + dy); if (free(t) && fits(t)) return t; }
    return first;
  });
}

/** Where the stairs say where they lead: on their long run. */
export function stairsOf(floor: string, small = false) {
  const e = home.floors.find((p) => p.id === floor)?.stairs;
  if (!e) return null;
  const c = box(e.polygon), [x, y] = toFloorPlan((e.polygon[0]![0]! + e.polygon[1]![0]!) / 2, (c.y0 + c.y1) / 2), text = tr('home.stairs', { name: e.name }), w = text.length * (small ? 6.8 : 5.2);
  return { x, y, text, polygon: e.polygon, box: [x - w, y - 16, x + w, y + 16] };
}
