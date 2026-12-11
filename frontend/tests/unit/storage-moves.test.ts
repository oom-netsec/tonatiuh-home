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
  it('a sort order keeps its column under the 0.4 id (audit 0.4 M23)', () => {
    const s = of({ 'tonatiuh.orden.switch': '{"col":"puerto","dir":"desc"}', 'tonatiuh.orden.usuarios': '{"col":"papel","dir":"asc"}', 'tonatiuh.orden.proveedor-mes': '{"col":"sin","dir":"desc"}', 'tonatiuh.orden.wifi': '{"col":"ap","dir":"asc"}', 'tonatiuh.orden.fuentes': 'not json' });
    migrateStorage(s, MOVES_0_3);
    expect(Object.fromEntries(s.m)).toEqual({ 'tonatiuh.order.switch': '{"col":"port","dir":"desc"}', 'tonatiuh.order.users': '{"col":"role","dir":"asc"}', 'tonatiuh.order.provider-month': '{"col":"no","dir":"desc"}', 'tonatiuh.order.wifi': '{"col":"ap","dir":"asc"}', 'tonatiuh.order.sources': 'not json' });
  });
});
