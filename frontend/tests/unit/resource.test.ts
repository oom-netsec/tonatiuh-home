// Audit: Resource had no unit test. An old reading does not overwrite the new one; what is equal is not painted again; the failure is kept.
import { describe, expect, it } from 'vitest';
import { Resource } from '../../src/lib/state/resource.svelte';

const after = <T,>(v: T, ms: number) => new Promise<T>((ok) => setTimeout(() => ok(v), ms));

describe('Recurso', () => {
  it('una lectura que llega tarde no pisa la más nueva', async () => {
    let n = 0;
    const r = new Resource('g', () => (++n === 1 ? after('old', 30) : after('new', 5)));
    const a = r.load(), b = r.load();
    await Promise.all([a, b]);
    expect(r.data).toBe('new');
    expect(r.loading).toBe(false);
  });
  it('lo mismo no cambia la referencia; la falla queda en error y no borra lo de antes', async () => {
    let step = 0;
    const r = new Resource('g', async () => { step++; if (step === 3) throw new Error('se cayó'); return { a: 1 }; });
    await r.load(); const before = r.data;
    await r.load(); expect(r.data).toBe(before);
    await r.load(); expect(r.data).toBe(before); expect(r.error?.message).toContain('se cayó');
  });
});
