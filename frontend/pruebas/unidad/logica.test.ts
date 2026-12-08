import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import type { E } from '../../src/lib/api/cliente';
import { separador, type Mensaje } from '../../src/lib/api/sse';
import { ejeAuto, tope, trazos } from '../../src/lib/componentes/grafica';
import { camino, cuadros, fraccion, separar, subida } from '../../src/lib/casa/iso';
import { duracion, hace, num, tasa } from '../../src/lib/formato';
import { bloques, cercanas, marcar, renglones, type Fila } from '../../src/lib/operacion/comparar';
import { toca, trazarRutas, type P } from '../../src/lib/red/rutas';
import { AUTO, comparar, grupoDe, Historial, juntar, rejilla, uuid7, type Borrador } from '../../src/lib/red/diagrama';

describe('SSE', () => {
  const junta = (trozos: string[]) => { const r: Mensaje[] = []; const c = separador((m) => r.push(m)); trozos.forEach(c); return r; };
  it('lee id, evento y datos aunque lleguen partidos', () => { expect(junta(['id: 7\nev', 'ent: latido\nda', 'ta: {"a":1}\n', '\n'])).toEqual([{ id: '7', evento: 'latido', datos: '{"a":1}' }]); });
  it('ignora comentarios y junta varias líneas de datos', () => { expect(junta([': hola\n\n', 'data: a\ndata: b\n\n'])).toEqual([{ id: null, evento: 'message', datos: 'a\nb' }]); });
  it('acepta CRLF y un mensaje a medias no sale', () => { expect(junta(['data: x\r\n\r\ndata: y'])).toHaveLength(1); });
});

describe('comparación', () => {
  const f = (t: Fila['t'], a: string | null, b: string | null): Fila => ({ t, a, b, na: 1, nb: 1 });
  const filas = [f('igual', 'hostname X', 'hostname X'), f('igual', '!', '!'), f('igual', 'interface Gi0/1', 'interface Gi0/1'), f('igual', ' a', ' a'), f('igual', ' b', ' b'), f('igual', ' c', ' c'), f('cambia', ' vlan 1', ' vlan 20'), f('agrega', null, ' z'), f('igual', '!', '!'), f('igual', 'end', 'end'), f('igual', 'fin', 'fin')];
  it('marca solo lo distinto dentro de la línea', () => { expect(marcar(' vlan 1', ' vlan 20')).toEqual([[' vlan ', '1', ''], [' vlan ', '20', '']]); expect(marcar('aa', 'aaa')).toEqual([['aa', '', ''], ['aa', 'a', '']]); });
  it('solo diferencias deja contexto y el encabezado de su bloque', () => { const v = cercanas(filas); expect([...v].sort((a, b) => a - b)).toEqual([2, 4, 5, 6, 7, 8, 9]); });
  it('junta diferencias seguidas en un salto', () => { expect(bloques(filas)).toEqual([{ desde: 6, hasta: 7, t: 'cambia' }]); });
  it('los huecos dicen cuántas líneas esconden y lo buscado no se esconde', () => {
    const r = renglones(filas, true, new Set());
    expect(r.filter((x) => x.tipo === 'hueco').map((x) => (x.tipo === 'hueco' ? x.n : 0))).toEqual([2, 1, 1]);
    expect(renglones(filas, true, new Set([0])).some((x) => x.tipo === 'fila' && x.i === 0)).toBe(true);
  });
});

describe('editor', () => {
  const n = (equipo: string, x: number, grupo: string | null = null): E['Nodo'] => ({ equipo, x, y: 0, grupo });
  const b = (...nodos: E['Nodo'][]): Borrador => ({ nodos, grupos: [], enlaces: [] });
  it('deshace y rehace; un cambio nuevo borra lo rehecho', () => { const h = new Historial(1); h.poner(2); h.poner(3); expect(h.deshacer()).toBe(2); expect(h.rehacer()).toBe(3); h.deshacer(); h.poner(9); expect(h.hayDespues).toBe(false); expect(h.deshacer()).toBe(2); expect(h.deshacer()).toBe(1); expect(h.deshacer()).toBe(1); });
  it('el nodo pertenece al grupo que contiene su centro', () => { const g = { id: 'g', titulo: '', color: '', x: 0, y: 0, ancho: 300, alto: 200 }; expect(grupoDe(50, 50, [g])).toBe('g'); expect(grupoDe(250, 50, [g])).toBe(null); });
  it('choque: dice quién movió qué y qué tocaron los dos', () => {
    const c = comparar(b(n('a', 0), n('b', 0), n('c', 0)), b(n('a', 1), n('b', 5), n('c', 0)), b(n('a', 2), n('b', 0), n('c', 9)));
    expect(c.map((x) => [x.id, x.choca])).toEqual([['a', true], ['b', false], ['c', false]]);
  });
  it('juntar conserva lo suyo y pone lo mío encima, sin grupos fantasma', () => {
    const base = { ...b(n('a', 0), n('b', 0)), grupos: [{ id: 'g', titulo: '', color: '', x: 0, y: 0, ancho: 1, alto: 1 }] };
    const r = juntar(base, { ...base, nodos: [n('a', 1, 'g'), n('b', 0)] }, { ...b(n('a', 0), n('b', 7)), grupos: [] });
    expect(r.nodos).toEqual([n('b', 7), n('a', 1)]);
  });
  it('enlaces: los del otro se enseñan en el choque y juntar no los pisa (auditoría F8)', () => {
    const l = (id: string, tipo: E['Enlace']['tipo'] = 'cable'): E['Enlace'] => ({ id, a: { equipo: 'a', puerto: null }, b: { equipo: 'b', puerto: null }, tipo, origen: 'manual', mbps: null });
    const base = { ...b(n('a', 0), n('b', 0)), enlaces: [l('1'), l('2')] };
    const mio = { ...base, nodos: [n('a', 4), n('b', 0)], enlaces: [l('1', 'wifi'), l('2')] }; // muevo un nodo y cambio el enlace 1
    const suyo = { ...base, enlaces: [l('2', 'logico'), l('3')] }; // quitó el 1, cambió el 2 y puso el 3
    const c = comparar(base, mio, suyo).filter((x) => x.tipo === 'enlace');
    expect(c.map((x) => [x.id, x.choca])).toEqual([['1', true], ['2', false], ['3', false]]);
    expect(juntar(base, mio, suyo).enlaces).toEqual([l('2', 'logico'), l('3'), l('1', 'wifi')]);
  });

  it('enlaces: lo que cambia solo (mbps, origen) no es un cambio de nadie', () => {
    const l = (mbps: number | null, origen: 'manual' | 'descubierto' = 'manual'): E['Enlace'] => ({ id: '1', a: { equipo: 'a', puerto: null }, b: { equipo: 'b', puerto: null }, tipo: 'cable', origen, mbps });
    const base = { ...b(), enlaces: [l(100)] };
    expect(comparar(base, base, { ...b(), enlaces: [l(1000, 'descubierto')] })).toEqual([]);
    expect(comparar(base, { ...b(), enlaces: [l(10)] }, base)).toEqual([]);
  });
  it('«Dispositivos comunes»: sus equipos en rejilla dentro del ancho que da el núcleo, y el alto que les cabe', () => {
    const g = { id: AUTO, titulo: 'Dispositivos comunes', color: '', x: 100, y: 500, ancho: 700, alto: 0, automatico: true, equipos: ['a', 'b', 'c', 'd'] };
    const r = rejilla(g);
    expect(r.posiciones.map((p) => p.equipo)).toEqual(['a', 'b', 'c', 'd']);
    const cols = new Set(r.posiciones.map((p) => p.x)).size;
    expect(cols).toBe(2); // en 700, con sus márgenes de 34 y huecos de 24, caben 2 de 200
    for (const p of r.posiciones) { expect(p.x).toBeGreaterThanOrEqual(g.x); expect(p.x + 200).toBeLessThanOrEqual(g.x + g.ancho); expect(p.y + 60).toBeLessThanOrEqual(g.y + r.alto); expect(p.y).toBeGreaterThan(g.y); }
    expect(rejilla({ ...g, equipos: [] }).alto).toBeGreaterThan(0); // vacío también se ve
    expect(rejilla({ ...g, ancho: 100, equipos: ['a', 'b'] }).posiciones.map((p) => p.x)).toEqual([g.x + 34, g.x + 34]); // al menos una columna
  });
  it('uuid v7 válido y ordenado por tiempo', () => { expect(uuid7()).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/); expect(uuid7(1000) < uuid7(2000)).toBe(true); });
});

describe('casa', () => {
  it('cada piso queda más arriba que el anterior y todo cae dentro de la caja', () => {
    expect(subida('p1')).toBeLessThan(subida('pb'));
    for (const p of ['pb', 'p1']) for (const [x, y] of [[0, 0], [800, 0], [800, 1000], [0, 1000]] as const) { const [a, c] = fraccion(p, x, y, 0); expect(a).toBeGreaterThan(0); expect(a).toBeLessThan(1); expect(c).toBeGreaterThan(0); expect(c).toBeLessThan(1); }
    expect(readFileSync('src/lib/casa/CasaIso.svelte', 'utf8')).toMatch(/style:--razon=\{CAJA\.ancho \/ CAJA\.alto\}/); // la razón sale de la casa, no de un número fijo
  });
  it('las partículas solo animan transform y opacity, con tiempos crecientes', () => {
    const k = cuadros(camino({ piso: 'pb', x: 0, y: 0 }, { piso: 'p1', x: 300, y: 900 }, 'cable'), 800, 900);
    expect(new Set(k.flatMap(Object.keys))).toEqual(new Set(['offset', 'transform', 'opacity']));
    const o = k.map((x) => x.offset as number);
    expect(o[0]).toBe(0); expect(o.at(-1)).toBeCloseTo(1); expect([...o].sort((a, b) => a - b)).toEqual(o);
  });
});

describe('gráfica y formato', () => {
  const p = (t: string, v: number | null): E['Punto'] => ({ t, v, min: v, max: v });
  it('donde falta el dato la línea se corta', () => { const r = trazos([p('2026-01-01T00:00:00Z', 1), p('2026-01-01T00:01:00Z', null), p('2026-01-01T00:02:00Z', 2)], Date.parse('2026-01-01T00:00:00Z'), Date.parse('2026-01-01T00:02:00Z'), 2); expect(r.linea.match(/M/g)).toHaveLength(2); expect(r.linea).not.toContain('NaN'); });
  it('tope redondo', () => { expect(tope(37)).toBe(40); expect(tope(0)).toBe(1); expect(tope(1200)).toBe(1500); });
  it('tasas, duraciones y vacíos', () => {
    expect(tasa(38e6)).toEqual({ v: 38, d: 0, u: 'Mb/s' }); expect(tasa(4.1e6).d).toBe(1); expect(tasa(5000).u).toBe('kb/s'); expect(tasa(null).v).toBe(null);
    expect(num(null)).toBe('—'); expect(duracion(1501)).toBe('1 d 1 h'); expect(duracion(61)).toBe('1 h 1 min'); expect(hace(null)).toBe('nunca');
  });
});

describe('equipos que se enciman', () => {
  it('quedan a distancia de toque y casi en su lugar', () => {
    const r = separar([[0, 0], [3, 2], [5, 1], [100, 100]], 25);
    for (let i = 0; i < r.length; i++) for (let j = i + 1; j < r.length; j++) expect(Math.max(Math.abs(r[i]![0] - r[j]![0]), Math.abs(r[i]![1] - r[j]![1]))).toBeGreaterThanOrEqual(24.9);
    expect(r[3]).toEqual([100, 100]);
  });
});

describe('rutas de los cables', () => {
  const n = (equipo: string, x: number, y: number): E['Nodo'] => ({ equipo, x, y, grupo: null });
  const l = (id: string, a: string, b: string): E['Enlace'] => ({ id, a: { equipo: a, puerto: null }, b: { equipo: b, puerto: null }, tipo: 'cable', origen: 'manual', mbps: null });
  const cruza = (ns: E['Nodo'][], r: Map<string, { puntos: P[] }>) => [...r].flatMap(([id, { puntos }]) => puntos.slice(1).flatMap((p, i) => ns.filter((m) => toca(puntos[i]!, p, { x0: m.x + 1, y0: m.y + 1, x1: m.x + 199, y1: m.y + 59 })).map((m) => `${id} cruza ${m.equipo}`)));
  it('rodea la tarjeta que está en medio', () => {
    const ns = [n('a', 0, 0), n('m', 260, 0), n('b', 520, 0)], r = trazarRutas(ns, [l('x', 'a', 'b')]);
    expect(cruza(ns, r)).toEqual([]);
    expect(r.get('x')!.puntos.length).toBeGreaterThan(2);
  });
  it('en línea recta si nada estorba, y solo en escuadra', () => {
    const r = trazarRutas([n('a', 0, 0), n('b', 400, 0)], [l('x', 'a', 'b')]).get('x')!;
    expect(r).toMatchObject({ de: 'right', a: 'left', puntos: [[200, 30], [400, 30]] });
  });
  it('pasa por pasillos de 20 px en una casa llena y no tarda', () => {
    const ns = Array.from({ length: 60 }, (_, i) => n(`n${i}`, (i % 10) * 220, Math.floor(i / 10) * 80)), ls = Array.from({ length: 59 }, (_, i) => l(`e${i}`, `n${i}`, `n${(i * 7 + 3) % 60}`)).filter((x) => x.a.equipo !== x.b.equipo);
    const t = performance.now(), r = trazarRutas(ns, ls);
    expect(cruza(ns, r)).toEqual([]);
    expect(r.size).toBe(ls.length);
    expect(performance.now() - t).toBeLessThan(1500);
    for (const { puntos } of r.values()) for (let i = 1; i < puntos.length; i++) expect(puntos[i]![0] === puntos[i - 1]![0] || puntos[i]![1] === puntos[i - 1]![1]).toBe(true);
  });
  it('con tarjetas encimadas igual da una ruta', () => { expect(trazarRutas([n('a', 0, 0), n('b', 20, 10)], [l('x', 'a', 'b')]).get('x')).toBeTruthy(); });
});

describe('automatic chart axis (audit F2)', () => {
  it('positive values: from zero to a round top, as before', () => { expect(ejeAuto([3, 37])).toEqual([0, 40]); expect(ejeAuto([])).toEqual([0, 1]); });
  it('only negatives (dBm): from a round bottom to zero, so the line is drawn', () => { expect(ejeAuto([-52, -67, -81])).toEqual([-100, 0]); });
  it('both signs: round on each side', () => { expect(ejeAuto([-3, 12])).toEqual([-3, 15]); });
});
