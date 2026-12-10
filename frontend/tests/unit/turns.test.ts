import { describe, expect, it } from 'vitest';
import { Turns } from '../../src/lib/cameras/turns.svelte';

describe('turnos de video', () => {
  it('a la vez, hasta el tope; al soltar una entra la que esperaba; pedir dos veces no adelanta', () => {
    const t = new Turns(2);
    const [a, b, c, d] = ['a', 'b', 'c', 'd'].map((n) => Symbol(n)) as [symbol, symbol, symbol, symbol];
    for (const x of [a, b, c, a]) t.request(x);
    expect([a, b, c, d].map((x) => t.can(x))).toEqual([true, true, false, false]);
    expect([t.wait(c), t.wait(a), t.wait(d)]).toEqual([true, false, false]);
    t.release(a);
    expect(t.can(c)).toBe(true);
    t.release(Symbol('zz'));
    t.request(a);
    expect([t.can(a), t.wait(a)]).toEqual([false, true]);
  });

  it('la misma cámara dos veces son dos turnos; soltar una no quita el de la otra', () => {
    const t = new Turns(2), [a, b, c] = ['cam', 'cam', 'cam'].map((n) => Symbol(n)) as [symbol, symbol, symbol];
    for (const x of [a, b, c]) t.request(x);
    expect([a, b, c].map((x) => t.can(x))).toEqual([true, true, false]);
    t.release(a);
    expect([a, b, c].map((x) => t.can(x))).toEqual([false, true, true]);
  });
});
