import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { construir } from '../../src/lib/casa/maqueta';
import { maqueta as deYaml } from '../../simulador/casa.mjs';
import { letreros } from '../../src/lib/casa/letreros';
import { aPlano, cuartosDe, deCasa, nombres, rumbo } from '../../src/lib/casa/plano';
import { fraccion } from '../../src/lib/casa/iso';
import { direccion, direccionTexto, ipUtil } from '../../src/lib/formato';

const C = construir(deYaml(fileURLToPath(new URL('../../simulador/casa-ejemplo.yaml', import.meta.url))));
/** Signo del giro de tres puntos: igual en la casa y en la pantalla si no hay espejo. */
const giro = (a: number[], b: number[], c: number[]) => Math.sign((b[0]! - a[0]!) * (c[1]! - a[1]!) - (b[1]! - a[1]!) * (c[0]! - a[0]!));

describe('orientación', () => {
  it('calle a la izquierda, fondo a la derecha, muro exterior arriba', () => { expect(aPlano(0, 1600)).toEqual([0, 0]); expect(aPlano(455, 0)).toEqual([1600, 455]); });
  it('la inversa regresa al mismo punto', () => { for (const [x, y] of [[0, 0], [123, 1456], [455, 1600]] as const) expect(deCasa(...aPlano(x, y))).toEqual({ x, y }); });
  it('el rumbo gira con el plano', () => { for (const g of [0, 30, 135, 270]) { const r = (g * Math.PI) / 180, [x0, y0] = aPlano(200, 800), [x1, y1] = aPlano(200 + 100 * Math.cos(r), 800 + 100 * Math.sin(r)); const a = (rumbo(g) * Math.PI) / 180; expect(x1 - x0).toBeCloseTo(100 * Math.cos(a)); expect(y1 - y0).toBeCloseTo(100 * Math.sin(a)); } });
  it('ni el plano ni la isométrica son un espejo de la casa', () => {
    const t = [[0, 0], [455, 0], [0, 1600]] as [number, number][], casa = giro(t[0]!, t[1]!, t[2]!);
    expect(giro(...(t.map(([x, y]) => aPlano(x, y)) as unknown as [number[], number[], number[]]))).toBe(casa);
    expect(giro(...(t.map(([x, y]) => fraccion('pb', x, y, 0)) as unknown as [number[], number[], number[]]))).toBe(casa);
    const [cx, cy] = fraccion('pb', 227, 1600, 0), [fx, fy] = fraccion('pb', 227, 0, 0);
    expect(cx).toBeLessThan(fx); expect(cy).toBeGreaterThan(fy); // calle abajo a la izquierda
  });
  it('nadie más pasa de la casa al plano por su cuenta', () => { for (const f of ['casa/Plano', 'casa/PlanoWifi', 'casa/Anillos', 'equipos/SelectorLugar']) expect(readFileSync(new URL(`../../src/lib/${f}.svelte`, import.meta.url), 'utf8'), f).not.toMatch(/(cx|x)=\{[^}]*lugar!?\.[xy]|\$\{y\},\$\{x\}/); });
});

describe('maqueta', () => {
  it('la de ejemplo no cambia (salvo a propósito)', () => {
    const maqueta = C.pisos.map(({ salas: _s, escalera: _e, entrada: _n, ...p }) => ({ ...p, cuartos: p.cuartos.map(({ tipo: _t, ...c }) => c) }));
    expect(createHash('sha256').update(JSON.stringify(maqueta)).digest('hex').slice(0, 16)).toBe('ab1f4d01c8928742');
  });
});

describe('nombres', () => {
  it('cada cuarto de los tres pisos tiene nombre, dentro de su cuarto', () => { for (const p of C.pisos) { const n = nombres(cuartosDe(p.id)); expect(n.map((x) => x.nombre)).toEqual(p.salas.map((c: { nombre: string }) => c.nombre)); for (const x of n) { expect(x.x).toBeGreaterThan(0); expect(x.x).toBeLessThan(1600); expect(x.caja[1]).toBeGreaterThan(0); expect(x.caja[3]).toBeLessThan(455); } } });
  it('etiqueta_acostado manda', () => { const r = nombres(cuartosDe('p1')).find((x) => x.nombre === 'Recámara 1')!; expect([r.x, r.y]).toEqual([...aPlano(120, 1220)]); });
  it('se aparta de un equipo', () => { const q = aPlano(147, 146), [n] = nombres(cuartosDe('p2'), [[q[0] - 18, q[1] - 24, q[0] + 22, q[1] + 18]]); expect(n!.caja[0]! >= q[0] + 22 || n!.caja[2]! <= q[0] - 18 || n!.caja[1]! >= q[1] + 18 || n!.caja[3]! <= q[1] - 24).toBe(true); });
  it('dos cuartos que se llaman igual conservan cada uno su nota', () => { expect(nombres(cuartosDe('p1')).filter((x) => x.nombre === 'Baño').map((x) => x.nota)).toEqual(['compartido', 'de la recámara 1']); });
});

describe('letreros', () => {
  const m = (id: string, x: number, y: number, peso = 0) => ({ id, x, y, texto: id, icono: true, peso });
  it('los que se enciman buscan otro lado y lo que pide atención va primero', () => {
    const ms = [m('Tapo Patio', 100, 100), m('DVR', 112, 108), m('Router estudio', 300, 300), m('Tapo Sala', 310, 310, 1)];
    const r = letreros(ms, { radio: 11, rem: 16, dentro: [0, 0, 800, 800] });
    expect(r.size).toBe(4);
    const c = ms.map((x) => { const [dx, dy] = r.get(x.id)!, w = x.texto.length * 12 * 0.58 + 16 + 14 + 5.6 + 4, h = 25.2; return [x.x + dx - w / 2, x.y + dy - h / 2, x.x + dx + w / 2, x.y + dy + h / 2]; });
    c.forEach((a, i) => c.slice(i + 1).forEach((b) => expect(a[0]! < b[2]! - 0.01 && a[2]! > b[0]! + 0.01 && a[1]! < b[3]! - 0.01 && a[3]! > b[1]! + 0.01).toBe(false)));
  });
  it('si no cabe en ningún lado se calla', () => { expect(letreros([m('Un nombre muy largo', 20, 20)], { radio: 11, rem: 16, dentro: [0, 0, 40, 40] }).size).toBe(0); });
});

describe('direcciones (contrato 1.4)', () => {
  const i = (ip: string | null, ipEsperada: string | null, modoIp = 'fija') => ({ ip, ipEsperada, modoIp });
  it('la que le toca; si se ve en otra se dice; si no se ve, «fija» o «reserva»', () => {
    expect(direccion([i('192.0.2.9', null, 'dhcp')])).toEqual({ ip: '192.0.2.9', nota: null, veEn: null });
    expect(direccionTexto([i('192.0.2.9', '192.0.2.4')])).toBe('192.0.2.4 se ve en 192.0.2.9');
    expect(direccionTexto([i('192.0.2.4', '192.0.2.4')])).toBe('192.0.2.4');
    expect(direccionTexto([i(null, '192.0.2.4')])).toBe('192.0.2.4 fija');
    expect(direccionTexto([i('169.254.3.3', '192.0.2.5', 'reserva')])).toBe('192.0.2.5 reserva');
    expect(direccionTexto([i('169.254.3.3', null, 'dhcp')])).toBe('sin IP');
    expect(direccionTexto([])).toBe('sin IP');
  });
  it('con varias interfaces, primero la que se ve', () => { expect(direccionTexto([i(null, '192.0.2.4'), i('192.0.2.60', null, 'dhcp')])).toBe('192.0.2.60'); });
  it('169.254 no sirve', () => { expect(ipUtil('169.254.0.1')).toBe(null); expect(ipUtil('192.0.2.1')).toBe('192.0.2.1'); });
});
