import { describe, expect, it } from 'vitest';
import { expresion, hallar, LARGO, tramos, trozos } from '../../src/lib/operacion/buscar';
import { cercanas, encabezan, renglones, type Fila } from '../../src/lib/operacion/comparar';

const f = (t: Fila['t'], a: string | null, b: string | null): Fila => ({ t, a, b, na: 1, nb: 1 });
const filas = [f('igual', 'hostname SW', 'hostname SW'), f('igual', 'interface Gi0/1', 'interface Gi0/1'), f('cambia', ' vlan 1', ' vlan 20'), f('agrega', null, ' VLAN extra'), f('igual', '!', '!')];
const TXT = { regex: false, mayus: false };

describe('buscar en las dos columnas', () => {
  it('cuenta cada lado y dice dónde', () => { expect(hallar(filas, 'vlan', TXT)).toMatchObject({ a: 1, b: 2, filas: [{ i: 2, a: [[1, 5]], b: [[1, 5]] }, { i: 3, a: [], b: [[1, 5]] }] }); });
  it('mayúsculas sí o no; el texto no es expresión', () => {
    expect(hallar(filas, 'vlan', { regex: false, mayus: true })).toMatchObject({ a: 1, b: 1 });
    expect(hallar([f('igual', 'a.b (c) [d]', 'axb')], 'a.b (c)', TXT)).toMatchObject({ a: 1, b: 0 });
  });
  it('expresión: anclas por línea, inválida y demasiado larga', () => {
    expect(hallar(filas, '^\\s+vlan \\d{2}$', { regex: true, mayus: false })).toMatchObject({ a: 0, b: 1 });
    expect(hallar(filas, '(', { regex: true, mayus: false }).error).toBe('mala');
    expect(hallar(filas, '[a', { regex: true, mayus: false }).error).toBe('mala');
    expect(hallar(filas, 'a'.repeat(LARGO + 1), { regex: true, mayus: false }).error).toBe('mala');
    expect(hallar(filas, 'z*', { regex: true, mayus: false })).toMatchObject({ a: 0, b: 0 }); // coincide con nada
    expect(expresion('\\-', { regex: true, mayus: false })).not.toBe(null);
  });
  it('lo tapado no se busca: ni su marca, ni su huella, ni lo que la abarca; lo demás de la línea, sí', () => {
    const t = 'enable secret ‹oculto 3fa1› nivel 15', e = (q: string, regex = true) => tramos(t, expresion(q, { regex, mayus: false })!, 99);
    for (const q of ['oculto', '3fa1', '‹', '›', 'a1› n', 'secret .{3,}', '[0-9a-f]{4}›']) expect(e(q, !/[‹›]/.test(q) || q.startsWith('[')), q).toEqual([]);
    expect(e('secret', false)).toEqual([[7, 13]]);
    expect(e('nivel', false)).toEqual([[28, 33]]);
    expect(e('\\d+$')).toEqual([[34, 36]]);
    expect(tramos('a ‹oculto 3fa1› b ‹oculto 00ff›', expresion('[^x]', { regex: true, mayus: false })!, 99).length).toBe(5);
  });
  it('una expresión que coincide con nada avanza también entre emoji', () => {
    const e = (q: string, t: string) => hallar([f('igual', t, t)], q, { regex: true, mayus: false });
    expect(e('x*', '😀😀 a')).toMatchObject({ a: 0, b: 0 });
    expect(e('x*', '😀xx😀').filas[0]!.a).toEqual([[2, 4]]);
    expect(e('', '😀')).toEqual({ filas: [], a: 0, b: 0, corta: false });
  }, 2000);
  it('encabezados: los de su sangría, sin llaves, y en una pasada', () => {
    const l = ['{', '  "wlan": {', '    "ssid": "a",', '    "x": [', '      {', '        "y": 1', '      }', '    ]', '  }', '}'], fs = l.map((x) => f('igual', x, x));
    expect(encabezan(fs)).toEqual([-1, -1, 1, 1, 3, 3, 3, 1, -1, -1]);
    const muchas = Array.from({ length: 60_000 }, (_, k) => f('cambia', k ? `  "c${k}": 1,` : '{', k ? `  "c${k}": 2,` : '{')), t = Date.now();
    cercanas(muchas);
    renglones(muchas, false, new Set(muchas.keys()), true);
    expect(Date.now() - t).toBeLessThan(1500);
  }, 60_000);
  it('tope de coincidencias', () => { const r = hallar([f('igual', 'a'.repeat(9000), 'a')], 'a', TXT); expect(r.corta).toBe(true); expect(r.a).toBe(5000); });
  it('el resaltado no tapa la diferencia: los trozos llevan las dos marcas', () => {
    expect(trozos('vlan 20', [5, 7], [[0, 6]])).toEqual([{ t: 'vlan ', dif: false, h: true }, { t: '2', dif: true, h: true }, { t: '0', dif: true, h: false }]);
    expect(trozos('', null, [])).toEqual([]);
    expect(trozos('abc', null, []).map((x) => x.t).join('')).toBe('abc');
  });
  it('filtros: diferencias, lo que coincide, y los dos', () => {
    const ver = (solo: boolean, halla: boolean, hs: number[]): (number | string)[] => renglones(filas, solo, new Set(hs), halla).flatMap((x): (number | string)[] => (x.tipo === 'fila' ? [x.i] : [`…${x.n}${x.iguales ? '=' : ''}`]));
    expect(ver(false, false, [])).toEqual([0, 1, 2, 3, 4]);
    expect(ver(false, true, [2])).toEqual(['…1=', 1, 2, '…2']);
    expect(ver(false, true, [0])).toEqual([0, '…4']);
    expect(ver(true, true, [0, 3])).toEqual(['…1=', 1, '…1', 3, '…1=']);
  });
});
