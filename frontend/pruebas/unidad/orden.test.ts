// 1.20: tablas ordenables. Números por número, IP y MAC por valor, lo que falta siempre al final; asc → desc → sin orden; se recuerda por tabla.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { comparar, Orden } from '../../src/lib/componentes/orden.svelte';
import { idioma } from '../../src/lib/idioma/idioma.svelte';

describe('comparar', () => {
  it('números por número, IP por octeto, MAC por valor, texto como lo lee una persona; lo que falta, al final', () => {
    const ord = (l: unknown[]) => [...l].sort((a, b) => comparar(a as never, b as never));
    expect(ord([-70, -44, -100, 5])).toEqual([-100, -70, -44, 5]);
    expect(ord(['192.0.2.100', '192.0.2.9', '10.0.0.1'])).toEqual(['10.0.0.1', '192.0.2.9', '192.0.2.100']);
    expect(ord(['00:00:5e:00:53:1a', '00:00:5e:00:53:09', '00:00:5E:00:53:0b'])).toEqual(['00:00:5e:00:53:09', '00:00:5E:00:53:0b', '00:00:5e:00:53:1a']);
    expect(ord(['Gi0/10', 'Gi0/9', 'Gi0/1'])).toEqual(['Gi0/1', 'Gi0/9', 'Gi0/10']);
    expect(ord([null, 'b', undefined, 'a'])).toEqual(['a', 'b', null, undefined]);
  });
});

describe('comparar con el idioma activo', () => {
  afterEach(() => { idioma.actual = 'es'; });
  it('en español la ñ va después de la n (nz antes que ña); en inglés no', () => {
    const ord = () => ['ña', 'nz'].sort((a, b) => comparar(a, b));
    idioma.actual = 'es'; expect(ord()).toEqual(['nz', 'ña']);
    idioma.actual = 'en'; expect(ord()).toEqual(['ña', 'nz']);
  });
});

describe('Orden', () => {
  afterEach(() => vi.unstubAllGlobals());
  it('asc, desc y sin orden; lo que falta va al final en los dos sentidos; se recuerda por tabla', () => {
    const guardado = new Map<string, string>();
    vi.stubGlobal('localStorage', { getItem: (k: string) => guardado.get(k) ?? null, setItem: (k: string, v: string) => void guardado.set(k, v), removeItem: (k: string) => void guardado.delete(k) });
    const filas = [{ n: 'b', v: 2 }, { n: 'a', v: null }, { n: 'c', v: 1 }];
    const o = new Orden<(typeof filas)[number]>('prueba', { n: (x) => x.n, v: (x) => x.v });
    expect(o.ordenar(filas).map((x) => x.n)).toEqual(['b', 'a', 'c']);
    o.alternar('v'); expect([o.aria('v'), o.aria('n')]).toEqual(['ascending', 'none']); expect(o.ordenar(filas).map((x) => x.n)).toEqual(['c', 'b', 'a']);
    o.alternar('v'); expect(o.aria('v')).toBe('descending'); expect(o.ordenar(filas).map((x) => x.n)).toEqual(['b', 'c', 'a']);
    expect(new Orden<(typeof filas)[number]>('prueba', { n: (x) => x.n, v: (x) => x.v }).aria('v')).toBe('descending'); // se recordó
    o.alternar('v'); expect(o.aria('v')).toBe('none'); expect(o.ordenar(filas)).toBe(filas);
  });
  it('una columna puede empezar de mayor a menor (lo más nuevo primero): desc → asc → sin orden', () => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {}, removeItem: () => {} });
    const o = new Orden<{ v: number }>('prueba2', { v: (x) => x.v }, ['v']);
    o.alternar('v'); expect(o.aria('v')).toBe('descending');
    o.alternar('v'); expect(o.aria('v')).toBe('ascending');
    o.alternar('v'); expect(o.aria('v')).toBe('none');
  });
});
