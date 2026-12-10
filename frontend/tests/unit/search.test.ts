import { describe, expect, it } from 'vitest';
import { expression, find, LENGTH, segments, chunks } from '../../src/lib/operations/search';
import { nearby, lead, lines, type Row } from '../../src/lib/operations/compare';

const f = (t: Row['t'], a: string | null, b: string | null): Row => ({ t, a, b, na: 1, nb: 1 });
const rows = [f('same', 'hostname SW', 'hostname SW'), f('same', 'interface Gi0/1', 'interface Gi0/1'), f('change', ' vlan 1', ' vlan 20'), f('add', null, ' VLAN extra'), f('same', '!', '!')];
const TXT = { regex: false, caps: false };

describe('buscar en las dos columnas', () => {
  it('cuenta cada lado y dice dónde', () => { expect(find(rows, 'vlan', TXT)).toMatchObject({ a: 1, b: 2, rows: [{ i: 2, a: [[1, 5]], b: [[1, 5]] }, { i: 3, a: [], b: [[1, 5]] }] }); });
  it('mayúsculas sí o no; el texto no es expresión', () => {
    expect(find(rows, 'vlan', { regex: false, caps: true })).toMatchObject({ a: 1, b: 1 });
    expect(find([f('same', 'a.b (c) [d]', 'axb')], 'a.b (c)', TXT)).toMatchObject({ a: 1, b: 0 });
  });
  it('expresión: anclas por línea, inválida y demasiado larga', () => {
    expect(find(rows, '^\\s+vlan \\d{2}$', { regex: true, caps: false })).toMatchObject({ a: 0, b: 1 });
    expect(find(rows, '(', { regex: true, caps: false }).error).toBe('bad');
    expect(find(rows, '[a', { regex: true, caps: false }).error).toBe('bad');
    expect(find(rows, 'a'.repeat(LENGTH + 1), { regex: true, caps: false }).error).toBe('bad');
    expect(find(rows, 'z*', { regex: true, caps: false })).toMatchObject({ a: 0, b: 0 }); // coincide con nada
    expect(expression('\\-', { regex: true, caps: false })).not.toBe(null);
  });
  it('lo tapado no se busca: ni su marca, ni su huella, ni lo que la abarca; lo demás de la línea, sí', () => {
    const t = 'enable secret ‹hidden 3fa1› nivel 15', e = (q: string, regex = true) => segments(t, expression(q, { regex, caps: false })!, 99);
    for (const q of ['hidden', '3fa1', '‹', '›', 'a1› n', 'secret .{3,}', '[0-9a-f]{4}›']) expect(e(q, !/[‹›]/.test(q) || q.startsWith('[')), q).toEqual([]);
    expect(e('secret', false)).toEqual([[7, 13]]);
    expect(e('nivel', false)).toEqual([[28, 33]]);
    expect(e('\\d+$')).toEqual([[34, 36]]);
    expect(segments('a ‹hidden 3fa1› b ‹hidden 00ff›', expression('[^x]', { regex: true, caps: false })!, 99).length).toBe(5);
  });
  it('una expresión que coincide con nada avanza también entre emoji', () => {
    const e = (q: string, t: string) => find([f('same', t, t)], q, { regex: true, caps: false });
    expect(e('x*', '😀😀 a')).toMatchObject({ a: 0, b: 0 });
    expect(e('x*', '😀xx😀').rows[0]!.a).toEqual([[2, 4]]);
    expect(e('', '😀')).toEqual({ rows: [], a: 0, b: 0, cuts: false });
  }, 2000);
  it('encabezados: los de su sangría, sin llaves, y en una pasada', () => {
    const l = ['{', '  "wlan": {', '    "ssid": "a",', '    "x": [', '      {', '        "y": 1', '      }', '    ]', '  }', '}'], fs = l.map((x) => f('same', x, x));
    expect(lead(fs)).toEqual([-1, -1, 1, 1, 3, 3, 3, 1, -1, -1]);
    const many = Array.from({ length: 60_000 }, (_, k) => f('change', k ? `  "c${k}": 1,` : '{', k ? `  "c${k}": 2,` : '{')), t = Date.now();
    nearby(many);
    lines(many, false, new Set(many.keys()), true);
    expect(Date.now() - t).toBeLessThan(1500);
  }, 60_000);
  it('tope de coincidencias', () => { const r = find([f('same', 'a'.repeat(9000), 'a')], 'a', TXT); expect(r.cuts).toBe(true); expect(r.a).toBe(5000); });
  it('el resaltado no tapa la diferencia: los trozos llevan las dos marcas', () => {
    expect(chunks('vlan 20', [5, 7], [[0, 6]])).toEqual([{ t: 'vlan ', diff: false, h: true }, { t: '2', diff: true, h: true }, { t: '0', diff: true, h: false }]);
    expect(chunks('', null, [])).toEqual([]);
    expect(chunks('abc', null, []).map((x) => x.t).join('')).toBe('abc');
  });
  it('filtros: diferencias, lo que coincide, y los dos', () => {
    const view = (only: boolean, finds: boolean, hs: number[]): (number | string)[] => lines(rows, only, new Set(hs), finds).flatMap((x): (number | string)[] => (x.type === 'row' ? [x.i] : [`…${x.n}${x.equal ? '=' : ''}`]));
    expect(view(false, false, [])).toEqual([0, 1, 2, 3, 4]);
    expect(view(false, true, [2])).toEqual(['…1=', 1, 2, '…2']);
    expect(view(false, true, [0])).toEqual([0, '…4']);
    expect(view(true, true, [0, 3])).toEqual(['…1=', 1, '…1', 3, '…1=']);
  });
});
