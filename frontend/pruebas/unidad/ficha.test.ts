import { describe, expect, it } from 'vitest';
import { agregar, enlace, etiquetasDe, llevaTodas, vence } from '../../src/lib/equipos/ficha';

const eq = (etiquetas: string[], garantiaDias: number | null = null) => ({ etiquetas, garantiaDias }) as never;
describe('ficha', () => {
  it('garantía: de 0 a 60 días por vencer; antes, vencida; después o sin fecha, nada', () => {
    expect([-1, 0, 60, 61, null].map((n) => vence(eq([], n)))).toEqual(['vencida', 'pronto', 'pronto', '', '']);
  });
  it('etiquetas: mayúsculas iguales, acentos distintos, una vez por equipo, con tope', () => {
    expect(etiquetasDe([eq(['Sala']), eq(['SALA', 'sala', 'préstamo']), eq(['prestamo'])])).toEqual([{ etiqueta: 'prestamo', n: 1 }, { etiqueta: 'préstamo', n: 1 }, { etiqueta: 'Sala', n: 2 }]);
    expect([llevaTodas(eq(['Sala', 'x']), ['sala', 'X']), llevaTodas(eq(['Sala']), ['sala', 'x']), llevaTodas(eq([]), [])]).toEqual([true, false, true]);
    expect(agregar(['Sala'], ' sala ')).toEqual(['Sala']);
    expect(agregar([], '  ')).toEqual([]);
    expect(agregar([], 'a'.repeat(40))[0]).toHaveLength(24);
    expect(agregar(Array.from({ length: 12 }, (_, i) => `e${i}`), 'otra')).toHaveLength(12);
  });
  it('solo se enlaza http y https, sin usuario ni contraseña', () => {
    expect(['https://example.com/a', 'http://192.0.2.1/', 'javascript:alert(1)', 'data:text/html,x', 'https://a:b@example.com', 'nada'].map((x) => !!enlace(x))).toEqual([true, true, false, false, false, false]);
  });
});
