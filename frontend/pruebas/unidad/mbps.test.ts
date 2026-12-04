// 1.19: la velocidad de un cliente Wi-Fi llega con decimales; con un decimal si es menor que 10, sin decimales desde 10.
import { describe, expect, it } from 'vitest';
import { velocidad } from '../../src/lib/formato';

describe('velocidad', () => {
  it('un decimal debajo de 10, entero desde 10; sin dato, nada inventado', () => {
    expect([0.5, 6.5, 9.95, 10, 866.4].map(velocidad)).toEqual(['0.5 Mb/s', '6.5 Mb/s', '10 Mb/s', '10 Mb/s', '866 Mb/s']);
    expect(velocidad(null)).toBe(null);
  });
});
