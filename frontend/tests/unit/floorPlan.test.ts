import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { build } from '../../src/lib/home/layout';
import { layout as fromYaml } from '../../simulator/home.mjs';
import { labels } from '../../src/lib/home/labels';
import { toFloorPlan, roomsOf, fromHome, names, heading } from '../../src/lib/home/floorPlan';
import { fraction } from '../../src/lib/home/iso';
import { address, addressText, ipUtil } from '../../src/lib/format';

const C = build(fromYaml(fileURLToPath(new URL('../../simulator/example-home.yaml', import.meta.url))));
/** Sign of the turn of three points: the same in the house and on the screen if there is no mirroring. */
const turn = (a: number[], b: number[], c: number[]) => Math.sign((b[0]! - a[0]!) * (c[1]! - a[1]!) - (b[1]! - a[1]!) * (c[0]! - a[0]!));

describe('orientación', () => {
  it('calle a la izquierda, fondo a la derecha, muro exterior arriba', () => { expect(toFloorPlan(0, 1000)).toEqual([0, 0]); expect(toFloorPlan(800, 0)).toEqual([1000, 800]); });
  it('la inversa regresa al mismo punto', () => { for (const [x, y] of [[0, 0], [123, 956], [800, 1000]] as const) expect(fromHome(...toFloorPlan(x, y))).toEqual({ x, y }); });
  it('el rumbo gira con el plano', () => { for (const g of [0, 30, 135, 270]) { const r = (g * Math.PI) / 180, [x0, y0] = toFloorPlan(200, 800), [x1, y1] = toFloorPlan(200 + 100 * Math.cos(r), 800 + 100 * Math.sin(r)); const a = (heading(g) * Math.PI) / 180; expect(x1 - x0).toBeCloseTo(100 * Math.cos(a)); expect(y1 - y0).toBeCloseTo(100 * Math.sin(a)); } });
  it('ni el plano ni la isométrica son un espejo de la casa', () => {
    const t = [[0, 0], [800, 0], [0, 1000]] as [number, number][], home = turn(t[0]!, t[1]!, t[2]!);
    expect(turn(...(t.map(([x, y]) => toFloorPlan(x, y)) as unknown as [number[], number[], number[]]))).toBe(home);
    expect(turn(...(t.map(([x, y]) => fraction('pb', x, y, 0)) as unknown as [number[], number[], number[]]))).toBe(home);
    const [cx, cy] = fraction('pb', 400, 1000, 0), [fx, fy] = fraction('pb', 400, 0, 0);
    expect(cx).toBeLessThan(fx); expect(cy).toBeGreaterThan(fy); // street at the bottom left
  });
  it('nadie más pasa de la casa al plano por su cuenta', () => { for (const f of ['home/FloorPlan', 'home/WifiFloorPlan', 'home/Rings', 'devices/LocationSelector']) expect(readFileSync(new URL(`../../src/lib/${f}.svelte`, import.meta.url), 'utf8'), f).not.toMatch(/(cx|x)=\{[^}]*lugar!?\.[xy]|\$\{y\},\$\{x\}/); });
});

describe('layout', () => {
  it('la de ejemplo no cambia (salvo a propósito)', () => {
    const layout = C.floors.map(({ allRooms: _s, stairs: _e, entrance: _n, ...p }) => ({ ...p, rooms: p.rooms.map(({ type: _t, ...c }) => c) }));
    expect(createHash('sha256').update(JSON.stringify(layout)).digest('hex').slice(0, 16)).toBe('c91caafe50e73b92');
  });
});

describe('names', () => {
  it('cada cuarto de cada piso tiene nombre, dentro de su cuarto', () => { for (const p of C.floors) { const n = names(roomsOf(p.id)); expect(n.map((x) => x.name)).toEqual(p.allRooms.map((c: { name: string }) => c.name)); for (const x of n) { expect(x.x).toBeGreaterThan(0); expect(x.x).toBeLessThan(1000); expect(x.box[1]).toBeGreaterThan(0); expect(x.box[3]).toBeLessThan(800); } } });
  it('etiqueta_acostado manda', () => { const r = names(roomsOf('p1')).find((x) => x.name === 'Recámara 2')!; expect([r.x, r.y]).toEqual([...toFloorPlan(100, 700)]); });
  it('se aparta de un equipo', () => { const q = toFloorPlan(200, 210), [n] = names(roomsOf('p1'), [[q[0] - 18, q[1] - 24, q[0] + 22, q[1] + 18]]); expect(n!.box[0]! >= q[0] + 22 || n!.box[2]! <= q[0] - 18 || n!.box[1]! >= q[1] + 18 || n!.box[3]! <= q[1] - 24).toBe(true); });
  it('dos cuartos que se llaman igual conservan cada uno su nota', () => { expect(names(roomsOf('p1')).filter((x) => x.name === 'Baño').map((x) => x.note)).toEqual(['compartido', 'de la recámara 2']); });
});

describe('labels', () => {
  const m = (id: string, x: number, y: number, weight = 0) => ({ id, x, y, text: id, icon: true, weight });
  it('los que se enciman buscan otro lado y lo que pide atención va primero', () => {
    const ms = [m('Tapo Patio', 100, 100), m('DVR', 112, 108), m('Router TP-Link', 300, 300), m('Tapo Sala', 310, 310, 1)];
    const r = labels(ms, { radio: 11, rem: 16, inside: [0, 0, 800, 800] });
    expect(r.size).toBe(4);
    const c = ms.map((x) => { const [dx, dy] = r.get(x.id)!, w = x.text.length * 12 * 0.58 + 16 + 14 + 5.6 + 4, h = 25.2; return [x.x + dx - w / 2, x.y + dy - h / 2, x.x + dx + w / 2, x.y + dy + h / 2]; });
    c.forEach((a, i) => c.slice(i + 1).forEach((b) => expect(a[0]! < b[2]! - 0.01 && a[2]! > b[0]! + 0.01 && a[1]! < b[3]! - 0.01 && a[3]! > b[1]! + 0.01).toBe(false)));
  });
  it('si no cabe en ningún lado se calla', () => { expect(labels([m('Un nombre muy largo', 20, 20)], { radio: 11, rem: 16, inside: [0, 0, 40, 40] }).size).toBe(0); });
});

describe('addresses', () => {
  const i = (ip: string | null, expectedIp: string | null, ipMode = 'fixed') => ({ ip, expectedIp, ipMode });
  it('la que le toca; si se ve en otra se dice; si no se ve, «fija» o «reserva»', () => {
    expect(address([i('192.0.2.9', null, 'dhcp')])).toEqual({ ip: '192.0.2.9', note: null, seenAt: null });
    expect(addressText([i('192.0.2.9', '192.0.2.4')])).toBe('192.0.2.4 se ve en 192.0.2.9');
    expect(addressText([i('192.0.2.4', '192.0.2.4')])).toBe('192.0.2.4');
    expect(addressText([i(null, '192.0.2.4')])).toBe('192.0.2.4 fija');
    expect(addressText([i('169.254.3.3', '192.0.2.5', 'reservation')])).toBe('192.0.2.5 reserva');
    expect(addressText([i('169.254.3.3', null, 'dhcp')])).toBe('sin IP');
    expect(addressText([])).toBe('sin IP');
  });
  it('con varias interfaces, primero la que se ve', () => { expect(addressText([i(null, '192.0.2.4'), i('192.0.2.60', null, 'dhcp')])).toBe('192.0.2.60'); });
  it('169.254 no sirve', () => { expect(ipUtil('169.254.0.1')).toBe(null); expect(ipUtil('192.0.2.1')).toBe('192.0.2.1'); });
});
