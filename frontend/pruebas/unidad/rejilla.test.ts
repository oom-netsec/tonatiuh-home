import { describe, expect, it } from 'vitest';
import { acomodar, columnas, lugarEn, medir, mover, tecla, type Medida } from '../../src/lib/paneles/rejilla';

const p = (id: string, ancho = 1, alto = 1): Medida => ({ id, ancho, alto }), ids = (l: Medida[] | null) => l?.map((x) => x.id).join('');
const L = [p('a', 2, 2), p('b'), p('c'), p('d', 4), p('e')];

describe('rejilla de paneles', () => {
  it('mover: recorre a las demás, sin salirse, y no copia si nada cambia', () => {
    expect(ids(mover(L, 'a', 2))).toBe('bcade');
    expect(ids(mover(L, 'e', -5))).toBe('eabcd');
    expect(ids(mover(L, 'a', 99))).toBe('bcdea');
    expect(mover(L, 'b', 1)).toBe(L);
    expect(mover(L, 'zz', 1)).toBe(L);
  });
  it('medir: dentro de 4 × 3', () => {
    expect(medir(L, 'b', 9, 0).find((x) => x.id === 'b')).toEqual(p('b', 4, 1));
    expect(medir(L, 'a', 2, 2)).toBe(L);
    expect(L[1]).toEqual(p('b')); // lo de antes no se toca: hay «deshacer»
  });
  it('acomodar: llena huecos, cabe en 4, 2 y 1 columnas y nunca se enciman', () => {
    expect(acomodar(L, 4).map((x) => [x.id, x.x, x.y, x.w])).toEqual([['a', 0, 0, 2], ['b', 2, 0, 1], ['c', 3, 0, 1], ['d', 0, 2, 4], ['e', 2, 1, 1]]);
    for (const cols of [4, 2, 1]) {
      const vistas = new Set<string>(), muchas = Array.from({ length: 24 }, (_, i) => p(`n${i}`, 1 + (i % 4), 1 + (i % 3)));
      for (const x of acomodar(muchas, cols)) { expect(x.x + x.w).toBeLessThanOrEqual(cols); for (let j = x.y; j < x.y + x.h; j++) for (let i = x.x; i < x.x + x.w; i++) { const k = `${i},${j}`; expect(vistas.has(k), `${cols} ${k}`).toBe(false); vistas.add(k); } }
    }
    expect(acomodar(L, 1).map((x) => x.y)).toEqual([0, 2, 3, 4, 5]);
  });
  it('soltar: el lugar de la que está ahí; en vacío, al final', () => {
    expect(lugarEn(L, 4, 1, 1)).toBe(0);
    expect(lugarEn(L, 4, 3, 0)).toBe(2);
    expect(lugarEn(L, 4, 3, 9)).toBe(4);
  });
  it('teclado: flechas, Mayús para el tamaño, inicio, fin y quitar; lo demás no es de aquí', () => {
    expect(ids(tecla(L, 'b', 'ArrowRight', false))).toBe('acbde');
    expect(ids(tecla(L, 'b', 'ArrowUp', false))).toBe('bacde');
    expect(tecla(L, 'b', 'ArrowRight', true)!.find((x) => x.id === 'b')).toEqual(p('b', 2, 1));
    expect(tecla(L, 'b', 'ArrowDown', true)!.find((x) => x.id === 'b')).toEqual(p('b', 1, 2));
    expect(ids(tecla(L, 'e', 'Home', false))).toBe('eabcd');
    expect(ids(tecla(L, 'a', 'End', false))).toBe('bcdea');
    expect(ids(tecla(L, 'c', 'Delete', false))).toBe('abde');
    expect(tecla(L, 'c', 'x', false)).toBe(null);
    expect(tecla(L, 'c', 'Home', true)).toBe(null);
  });
  it('columnas por el ancho disponible', () => { expect([1200, 900, 899, 560, 559, 320].map(columnas)).toEqual([4, 4, 2, 2, 1, 1]); });
});
