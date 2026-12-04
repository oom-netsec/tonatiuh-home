import { describe, expect, it } from 'vitest';
import { Turnos } from '../../src/lib/camaras/turnos.svelte';

describe('turnos de video', () => {
  it('a la vez, hasta el tope; al soltar una entra la que esperaba; pedir dos veces no adelanta', () => {
    const t = new Turnos(2);
    const [a, b, c, d] = ['a', 'b', 'c', 'd'].map((n) => Symbol(n)) as [symbol, symbol, symbol, symbol];
    for (const x of [a, b, c, a]) t.pedir(x);
    expect([a, b, c, d].map((x) => t.puede(x))).toEqual([true, true, false, false]);
    expect([t.espera(c), t.espera(a), t.espera(d)]).toEqual([true, false, false]);
    t.soltar(a);
    expect(t.puede(c)).toBe(true);
    t.soltar(Symbol('zz'));
    t.pedir(a);
    expect([t.puede(a), t.espera(a)]).toEqual([false, true]);
  });

  it('la misma cámara dos veces son dos turnos; soltar una no quita el de la otra', () => {
    const t = new Turnos(2), [a, b, c] = ['cam', 'cam', 'cam'].map((n) => Symbol(n)) as [symbol, symbol, symbol];
    for (const x of [a, b, c]) t.pedir(x);
    expect([a, b, c].map((x) => t.puede(x))).toEqual([true, true, false]);
    t.soltar(a);
    expect([a, b, c].map((x) => t.puede(x))).toEqual([false, true, true]);
  });
});
