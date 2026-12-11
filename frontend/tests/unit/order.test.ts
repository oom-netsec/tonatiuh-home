// 1.20: sortable tables. Numbers by number, IP and MAC by value, missing values always last; asc → desc → unsorted; remembered per table.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { compare, Order } from '../../src/lib/components/order.svelte';
import { language } from '../../src/lib/language/language.svelte';

describe('compare', () => {
  it('números por número, IP por octeto, MAC por valor, texto como lo lee una persona; lo que falta, al final', () => {
    const ord = (l: unknown[]) => [...l].sort((a, b) => compare(a as never, b as never));
    expect(ord([-70, -44, -100, 5])).toEqual([-100, -70, -44, 5]);
    expect(ord(['192.0.2.100', '192.0.2.9', '10.0.0.1'])).toEqual(['10.0.0.1', '192.0.2.9', '192.0.2.100']);
    expect(ord(['00:00:5e:00:53:1a', '00:00:5e:00:53:09', '00:00:5E:00:53:0b'])).toEqual(['00:00:5e:00:53:09', '00:00:5E:00:53:0b', '00:00:5e:00:53:1a']);
    expect(ord(['Gi0/10', 'Gi0/9', 'Gi0/1'])).toEqual(['Gi0/1', 'Gi0/9', 'Gi0/10']);
    expect(ord([null, 'b', undefined, 'a'])).toEqual(['a', 'b', null, undefined]);
  });
});

describe('comparar con el idioma activo', () => {
  afterEach(() => { language.current = 'es'; });
  it('en español la ñ va después de la n (nz antes que ña); en inglés no', () => {
    const ord = () => ['ña', 'nz'].sort((a, b) => compare(a, b));
    language.current = 'es'; expect(ord()).toEqual(['nz', 'ña']);
    language.current = 'en'; expect(ord()).toEqual(['ña', 'nz']);
  });
});

describe('Orden', () => {
  afterEach(() => vi.unstubAllGlobals());
  it('asc, desc y sin orden; lo que falta va al final en los dos sentidos; se recuerda por tabla', () => {
    const saved = new Map<string, string>();
    vi.stubGlobal('localStorage', { getItem: (k: string) => saved.get(k) ?? null, setItem: (k: string, v: string) => void saved.set(k, v), removeItem: (k: string) => void saved.delete(k) });
    const rows = [{ n: 'b', v: 2 }, { n: 'a', v: null }, { n: 'c', v: 1 }];
    const or = new Order<(typeof rows)[number]>('test', { n: (x) => x.n, v: (x) => x.v });
    expect(or.sort(rows).map((x) => x.n)).toEqual(['b', 'a', 'c']);
    or.toggle('v'); expect([or.aria('v'), or.aria('n')]).toEqual(['ascending', 'none']); expect(or.sort(rows).map((x) => x.n)).toEqual(['c', 'b', 'a']);
    or.toggle('v'); expect(or.aria('v')).toBe('descending'); expect(or.sort(rows).map((x) => x.n)).toEqual(['b', 'c', 'a']);
    expect(new Order<(typeof rows)[number]>('test', { n: (x) => x.n, v: (x) => x.v }).aria('v')).toBe('descending'); // it was remembered
    or.toggle('v'); expect(or.aria('v')).toBe('none'); expect(or.sort(rows)).toBe(rows);
  });
  it('una columna puede empezar de mayor a menor (lo más nuevo primero): desc → asc → sin orden', () => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {}, removeItem: () => {} });
    const or = new Order<{ v: number }>('prueba2', { v: (x) => x.v }, ['v']);
    or.toggle('v'); expect(or.aria('v')).toBe('descending');
    or.toggle('v'); expect(or.aria('v')).toBe('ascending');
    or.toggle('v'); expect(or.aria('v')).toBe('none');
  });
});
