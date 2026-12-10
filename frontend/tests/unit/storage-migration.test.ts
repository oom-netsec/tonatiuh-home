// 0.4 (design §A, «wall screens already paired»): browsers keep what 0.3 saved under Spanish keys; it is read once and moved to the English ones.
import { describe, expect, it } from 'vitest';
import { migrateStorage, type Moves } from '../../src/lib/storage-migration';

class Memory implements Storage {
  m = new Map<string, string>();
  get length() { return this.m.size; }
  key(i: number) { return [...this.m.keys()][i] ?? null; }
  getItem(k: string) { return this.m.get(k) ?? null; }
  setItem(k: string, v: string) { this.m.set(k, v); }
  removeItem(k: string) { this.m.delete(k); }
  clear() { this.m.clear(); }
}
const of = (o: Record<string, string>) => { const s = new Memory(); for (const [k, v] of Object.entries(o)) s.setItem(k, v); return s; };
const MOVES: Moves = {
  'old.theme': { to: 'new.theme', value: (v) => ({ oro: 'gold', marfil: 'ivory' })[v] ?? v },
  'old.language': { to: 'new.language' },
  'old.sort.': { to: 'new.sort.' }, // a prefix: every key under it
};

describe('old storage keys', () => {
  it('move to the new key, with the value translated, and the old key goes', () => {
    const s = of({ 'old.theme': 'oro', 'old.language': 'es', other: 'x' });
    migrateStorage(s, MOVES);
    expect(Object.fromEntries(s.m)).toEqual({ 'new.theme': 'gold', 'new.language': 'es', other: 'x' });
  });
  it('a prefix moves every key under it, keeping the rest of the key', () => {
    const s = of({ 'old.sort.devices': '{"col":"name"}', 'old.sort.ports': '{}' });
    migrateStorage(s, MOVES);
    expect(Object.fromEntries(s.m)).toEqual({ 'new.sort.devices': '{"col":"name"}', 'new.sort.ports': '{}' });
  });
  it('a value already saved under the new key wins, and the old one is still dropped', () => {
    const s = of({ 'old.theme': 'oro', 'new.theme': 'ivory' });
    migrateStorage(s, MOVES);
    expect(Object.fromEntries(s.m)).toEqual({ 'new.theme': 'ivory' });
  });
  it('runs once: a second pass changes nothing', () => {
    const s = of({ 'old.theme': 'marfil' });
    migrateStorage(s, MOVES);
    s.setItem('new.theme', 'gold');
    migrateStorage(s, MOVES);
    expect(Object.fromEntries(s.m)).toEqual({ 'new.theme': 'gold' });
  });
  it('without storage (private mode, blocked) it does nothing and does not throw', () => {
    expect(() => migrateStorage(undefined, MOVES)).not.toThrow();
    const roto = of({ 'old.theme': 'oro' });
    roto.setItem = () => { throw new Error('quota'); };
    expect(() => migrateStorage(roto, MOVES)).not.toThrow();
  });
});
