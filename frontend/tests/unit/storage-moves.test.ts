// 0.4: what a browser saved under 0.3 (a wall's theme, the language, the level ceiling, sort orders) is moved once to the English keys.
import { describe, expect, it } from 'vitest';
import { migrateStorage } from '../../src/lib/storage-migration';
import { MOVES_0_3 } from '../../src/lib/storage-moves';

const of = (o: Record<string, string>) => { const m = new Map(Object.entries(o)); return { m, get length() { return m.size; }, key: (i: number) => [...m.keys()][i] ?? null, getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k), clear: () => m.clear() } as Storage & { m: Map<string, string> }; };

describe('0.3 storage', () => {
  it('moves every key with its value in 0.4 words', () => {
    const s = of({ 'tonatiuh.tema': 'marfil', 'tonatiuh.idioma': 'es', 'tonatiuh.techo': 'tresd', 'tonatiuh.camaras': '1', 'tonatiuh.orden.wifi': '{"col":"ap","dir":"desc"}', 'tonatiuh.energia.precio': '3.1' });
    migrateStorage(s, MOVES_0_3);
    expect(Object.fromEntries(s.m)).toEqual({ 'tonatiuh.theme': 'ivory', 'tonatiuh.language': 'es', 'tonatiuh.ceiling': '3d', 'tonatiuh.cameras': '1', 'tonatiuh.order.wifi': '{"col":"ap","dir":"desc"}', 'tonatiuh.power.price': '3.1' });
  });
  it('the gold theme and the other levels', () => {
    const s = of({ 'tonatiuh.tema': 'oro', 'tonatiuh.techo': 'plus' });
    migrateStorage(s, MOVES_0_3);
    expect(Object.fromEntries(s.m)).toEqual({ 'tonatiuh.theme': 'gold', 'tonatiuh.ceiling': 'plus' });
  });
});
