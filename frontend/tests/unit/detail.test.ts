import { describe, expect, it } from 'vitest';
import { add, link, labelsOf, takesAll, expires } from '../../src/lib/devices/detail';

const eq = (labels: string[], warrantyDays: number | null = null) => ({ labels, warrantyDays }) as never;
describe('token', () => {
  it('garantía: de 0 a 60 días por vencer; antes, vencida; después o sin fecha, nada', () => {
    expect([-1, 0, 60, 61, null].map((n) => expires(eq([], n)))).toEqual(['expired', 'soon', 'soon', '', '']);
  });
  it('etiquetas: mayúsculas iguales, acentos distintos, una vez por equipo, con tope', () => {
    expect(labelsOf([eq(['Sala']), eq(['SALA', 'sala', 'préstamo']), eq(['prestamo'])])).toEqual([{ label: 'prestamo', n: 1 }, { label: 'préstamo', n: 1 }, { label: 'Sala', n: 2 }]);
    expect([takesAll(eq(['Sala', 'x']), ['sala', 'X']), takesAll(eq(['Sala']), ['sala', 'x']), takesAll(eq([]), [])]).toEqual([true, false, true]);
    expect(add(['Sala'], ' sala ')).toEqual(['Sala']);
    expect(add([], '  ')).toEqual([]);
    expect(add([], 'a'.repeat(40))[0]).toHaveLength(24);
    expect(add(Array.from({ length: 12 }, (_, i) => `e${i}`), 'otra')).toHaveLength(12);
  });
  it('solo se enlaza http y https, sin usuario ni contraseña', () => {
    expect(['https://example.com/a', 'http://192.0.2.1/', 'javascript:alert(1)', 'data:text/html,x', 'https://a:b@example.com', 'nothing'].map((x) => !!link(x))).toEqual([true, true, false, false, false, false]);
  });
});
