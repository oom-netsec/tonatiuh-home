import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import type { E } from '../../src/lib/api/client';
import { separator, type Message } from '../../src/lib/api/sse';
import { autoAxis, limit, strokes } from '../../src/lib/components/chart';
import { path, frames, fraction, split, upload } from '../../src/lib/home/iso';
import { duration, ago, num, rate } from '../../src/lib/format';
import { blocks, nearby, mark, lines, type Row } from '../../src/lib/operations/compare';
import { touches, drawRoutes, type P } from '../../src/lib/network/routes';
import { AUTO, compare, groupOf, HistoryView, join, grid, uuid7, type Draft } from '../../src/lib/network/diagram';

describe('SSE', () => {
  const joins = (chunks: string[]) => { const r: Message[] = []; const c = separator((m) => r.push(m)); chunks.forEach(c); return r; };
  it('lee id, evento y datos aunque lleguen partidos', () => { expect(joins(['id: 7\nev', 'ent: heartbeat\nda', 'ta: {"a":1}\n', '\n'])).toEqual([{ id: '7', event: 'heartbeat', data: '{"a":1}' }]); });
  it('ignora comentarios y junta varias líneas de datos', () => { expect(joins([': hola\n\n', 'data: a\ndata: b\n\n'])).toEqual([{ id: null, event: 'message', data: 'a\nb' }]); });
  it('acepta CRLF y un mensaje a medias no sale', () => { expect(joins(['data: x\r\n\r\ndata: y'])).toHaveLength(1); });
});

describe('comparación', () => {
  const f = (t: Row['t'], a: string | null, b: string | null): Row => ({ t, a, b, na: 1, nb: 1 });
  const rows = [f('same', 'hostname X', 'hostname X'), f('same', '!', '!'), f('same', 'interface Gi0/1', 'interface Gi0/1'), f('same', ' a', ' a'), f('same', ' b', ' b'), f('same', ' c', ' c'), f('change', ' vlan 1', ' vlan 20'), f('add', null, ' z'), f('same', '!', '!'), f('same', 'end', 'end'), f('same', 'end', 'end')];
  it('marca solo lo distinto dentro de la línea', () => { expect(mark(' vlan 1', ' vlan 20')).toEqual([[' vlan ', '1', ''], [' vlan ', '20', '']]); expect(mark('aa', 'aaa')).toEqual([['aa', '', ''], ['aa', 'a', '']]); });
  it('solo diferencias deja contexto y el encabezado de su bloque', () => { const v = nearby(rows); expect([...v].sort((a, b) => a - b)).toEqual([2, 4, 5, 6, 7, 8, 9]); });
  it('junta diferencias seguidas en un salto', () => { expect(blocks(rows)).toEqual([{ since: 6, until: 7, t: 'change' }]); });
  it('los huecos dicen cuántas líneas esconden y lo buscado no se esconde', () => {
    const r = lines(rows, true, new Set());
    expect(r.filter((x) => x.type === 'gap').map((x) => (x.type === 'gap' ? x.n : 0))).toEqual([2, 1, 1]);
    expect(lines(rows, true, new Set([0])).some((x) => x.type === 'row' && x.i === 0)).toBe(true);
  });
});

describe('editor', () => {
  const n = (device: string, x: number, group: string | null = null): E['Node'] => ({ device, x, y: 0, group });
  const b = (...nodes: E['Node'][]): Draft => ({ nodes, groups: [], links: [] });
  it('deshace y rehace; un cambio nuevo borra lo rehecho', () => { const h = new HistoryView(1); h.set(2); h.set(3); expect(h.undo()).toBe(2); expect(h.redo()).toBe(3); h.undo(); h.set(9); expect(h.hasAfter).toBe(false); expect(h.undo()).toBe(2); expect(h.undo()).toBe(1); expect(h.undo()).toBe(1); });
  it('el nodo pertenece al grupo que contiene su centro', () => { const g = { id: 'g', title: '', color: '', x: 0, y: 0, width: 300, height: 200 }; expect(groupOf(50, 50, [g])).toBe('g'); expect(groupOf(250, 50, [g])).toBe(null); });
  it('choque: dice quién movió qué y qué tocaron los dos', () => {
    const c = compare(b(n('a', 0), n('b', 0), n('c', 0)), b(n('a', 1), n('b', 5), n('c', 0)), b(n('a', 2), n('b', 0), n('c', 9)));
    expect(c.map((x) => [x.id, x.collides])).toEqual([['a', true], ['b', false], ['c', false]]);
  });
  it('juntar conserva lo suyo y pone lo mío encima, sin grupos fantasma', () => {
    const base = { ...b(n('a', 0), n('b', 0)), groups: [{ id: 'g', title: '', color: '', x: 0, y: 0, width: 1, height: 1 }] };
    const r = join(base, { ...base, nodes: [n('a', 1, 'g'), n('b', 0)] }, { ...b(n('a', 0), n('b', 7)), groups: [] });
    expect(r.nodes).toEqual([n('b', 7), n('a', 1)]);
  });
  it('enlaces: los del otro se enseñan en el choque y juntar no los pisa (auditoría F8)', () => {
    const l = (id: string, type: E['Link']['type'] = 'cable'): E['Link'] => ({ id, a: { device: 'a', port: null }, b: { device: 'b', port: null }, type, origin: 'manual', mbps: null });
    const base = { ...b(n('a', 0), n('b', 0)), links: [l('1'), l('2')] };
    const mine = { ...base, nodes: [n('a', 4), n('b', 0)], links: [l('1', 'wifi'), l('2')] }; // muevo un nodo y cambio el enlace 1
    const own = { ...base, links: [l('2', 'logical'), l('3')] }; // quitó el 1, cambió el 2 y puso el 3
    const c = compare(base, mine, own).filter((x) => x.type === 'link');
    expect(c.map((x) => [x.id, x.collides])).toEqual([['1', true], ['2', false], ['3', false]]);
    expect(join(base, mine, own).links).toEqual([l('2', 'logical'), l('3'), l('1', 'wifi')]);
  });

  it('enlaces: lo que cambia solo (mbps, origen) no es un cambio de nadie', () => {
    const l = (mbps: number | null, origin: 'manual' | 'discovered' = 'manual'): E['Link'] => ({ id: '1', a: { device: 'a', port: null }, b: { device: 'b', port: null }, type: 'cable', origin, mbps });
    const base = { ...b(), links: [l(100)] };
    expect(compare(base, base, { ...b(), links: [l(1000, 'discovered')] })).toEqual([]);
    expect(compare(base, { ...b(), links: [l(10)] }, base)).toEqual([]);
  });
  it('«Dispositivos comunes»: sus equipos en rejilla dentro del ancho que da el núcleo, y el alto que les cabe', () => {
    const g = { id: AUTO, title: 'Dispositivos comunes', color: '', x: 100, y: 500, width: 700, height: 0, automatic: true, devices: ['a', 'b', 'c', 'd'] };
    const r = grid(g);
    expect(r.positions.map((p) => p.device)).toEqual(['a', 'b', 'c', 'd']);
    const cols = new Set(r.positions.map((p) => p.x)).size;
    expect(cols).toBe(2); // en 700, con sus márgenes de 34 y huecos de 24, caben 2 de 200
    for (const p of r.positions) { expect(p.x).toBeGreaterThanOrEqual(g.x); expect(p.x + 200).toBeLessThanOrEqual(g.x + g.width); expect(p.y + 60).toBeLessThanOrEqual(g.y + r.height); expect(p.y).toBeGreaterThan(g.y); }
    expect(grid({ ...g, devices: [] }).height).toBeGreaterThan(0); // vacío también se ve
    expect(grid({ ...g, width: 100, devices: ['a', 'b'] }).positions.map((p) => p.x)).toEqual([g.x + 34, g.x + 34]); // al menos una columna
  });
  it('uuid v7 válido y ordenado por tiempo', () => { expect(uuid7()).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/); expect(uuid7(1000) < uuid7(2000)).toBe(true); });
});

describe('home', () => {
  it('cada piso queda más arriba que el anterior y todo cae dentro de la caja', () => {
    expect(upload('p1')).toBeLessThan(upload('pb'));
    for (const p of ['pb', 'p1']) for (const [x, y] of [[0, 0], [800, 0], [800, 1000], [0, 1000]] as const) { const [a, c] = fraction(p, x, y, 0); expect(a).toBeGreaterThan(0); expect(a).toBeLessThan(1); expect(c).toBeGreaterThan(0); expect(c).toBeLessThan(1); }
    expect(readFileSync('src/lib/home/IsoHome.svelte', 'utf8')).toMatch(/style:--razon=\{BOX\.width \/ BOX\.height\}/); // la razón sale de la casa, no de un número fijo
  });
  it('las partículas solo animan transform y opacity, con tiempos crecientes', () => {
    const k = frames(path({ floor: 'pb', x: 0, y: 0 }, { floor: 'p1', x: 300, y: 900 }, 'cable'), 800, 900);
    expect(new Set(k.flatMap(Object.keys))).toEqual(new Set(['offset', 'transform', 'opacity']));
    const or = k.map((x) => x.offset as number);
    expect(or[0]).toBe(0); expect(or.at(-1)).toBeCloseTo(1); expect([...or].sort((a, b) => a - b)).toEqual(or);
  });
});

describe('gráfica y formato', () => {
  const p = (t: string, v: number | null): E['Point'] => ({ t, v, min: v, max: v });
  it('donde falta el dato la línea se corta', () => { const r = strokes([p('2026-01-01T00:00:00Z', 1), p('2026-01-01T00:01:00Z', null), p('2026-01-01T00:02:00Z', 2)], Date.parse('2026-01-01T00:00:00Z'), Date.parse('2026-01-01T00:02:00Z'), 2); expect(r.line.match(/M/g)).toHaveLength(2); expect(r.line).not.toContain('NaN'); });
  it('tope redondo', () => { expect(limit(37)).toBe(40); expect(limit(0)).toBe(1); expect(limit(1200)).toBe(1500); });
  it('tasas, duraciones y vacíos', () => {
    expect(rate(38e6)).toEqual({ v: 38, d: 0, u: 'Mb/s' }); expect(rate(4.1e6).d).toBe(1); expect(rate(5000).u).toBe('kb/s'); expect(rate(null).v).toBe(null);
    expect(num(null)).toBe('—'); expect(duration(1501)).toBe('1 d 1 h'); expect(duration(61)).toBe('1 h 1 min'); expect(ago(null)).toBe('nunca');
  });
});

describe('equipos que se enciman', () => {
  it('quedan a distancia de toque y casi en su lugar', () => {
    const r = split([[0, 0], [3, 2], [5, 1], [100, 100]], 25);
    for (let i = 0; i < r.length; i++) for (let j = i + 1; j < r.length; j++) expect(Math.max(Math.abs(r[i]![0] - r[j]![0]), Math.abs(r[i]![1] - r[j]![1]))).toBeGreaterThanOrEqual(24.9);
    expect(r[3]).toEqual([100, 100]);
  });
});

describe('rutas de los cables', () => {
  const n = (device: string, x: number, y: number): E['Node'] => ({ device, x, y, group: null });
  const l = (id: string, a: string, b: string): E['Link'] => ({ id, a: { device: a, port: null }, b: { device: b, port: null }, type: 'cable', origin: 'manual', mbps: null });
  const crosses = (ns: E['Node'][], r: Map<string, { points: P[] }>) => [...r].flatMap(([id, { points }]) => points.slice(1).flatMap((p, i) => ns.filter((m) => touches(points[i]!, p, { x0: m.x + 1, y0: m.y + 1, x1: m.x + 199, y1: m.y + 59 })).map((m) => `${id} cruza ${m.device}`)));
  it('rodea la tarjeta que está en medio', () => {
    const ns = [n('a', 0, 0), n('m', 260, 0), n('b', 520, 0)], r = drawRoutes(ns, [l('x', 'a', 'b')]);
    expect(crosses(ns, r)).toEqual([]);
    expect(r.get('x')!.points.length).toBeGreaterThan(2);
  });
  it('en línea recta si nada estorba, y solo en escuadra', () => {
    const r = drawRoutes([n('a', 0, 0), n('b', 400, 0)], [l('x', 'a', 'b')]).get('x')!;
    expect(r).toMatchObject({ from: 'right', to: 'left', points: [[200, 30], [400, 30]] });
  });
  it('pasa por pasillos de 20 px en una casa llena y no tarda', () => {
    const ns = Array.from({ length: 60 }, (_, i) => n(`n${i}`, (i % 10) * 220, Math.floor(i / 10) * 80)), ls = Array.from({ length: 59 }, (_, i) => l(`e${i}`, `n${i}`, `n${(i * 7 + 3) % 60}`)).filter((x) => x.a.device !== x.b.device);
    const t = performance.now(), r = drawRoutes(ns, ls);
    expect(crosses(ns, r)).toEqual([]);
    expect(r.size).toBe(ls.length);
    expect(performance.now() - t).toBeLessThan(1500);
    for (const { points } of r.values()) for (let i = 1; i < points.length; i++) expect(points[i]![0] === points[i - 1]![0] || points[i]![1] === points[i - 1]![1]).toBe(true);
  });
  it('con tarjetas encimadas igual da una ruta', () => { expect(drawRoutes([n('a', 0, 0), n('b', 20, 10)], [l('x', 'a', 'b')]).get('x')).toBeTruthy(); });
});

describe('automatic chart axis (audit F2)', () => {
  it('positive values: from zero to a round top, as before', () => { expect(autoAxis([3, 37])).toEqual([0, 40]); expect(autoAxis([])).toEqual([0, 1]); });
  it('only negatives (dBm): from a round bottom to zero, so the line is drawn', () => { expect(autoAxis([-52, -67, -81])).toEqual([-100, 0]); });
  it('both signs: round on each side', () => { expect(autoAxis([-3, 12])).toEqual([-3, 15]); });
});
