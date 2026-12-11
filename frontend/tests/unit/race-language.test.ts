// Changing language while something downloads (review of 6b5036a, M2).
import { beforeEach, describe, expect, it } from 'vitest';
import { Languages } from '../../src/lib/language/language.svelte';

type Part = 'base' | 'rest';
const pending = new Map<string, (() => void)[]>();
const low = (i: string, p: Part) => () => new Promise<{ default: object }>((ready) => { const k = `${i}.${p}`; pending.set(k, [...(pending.get(k) ?? []), () => ready({ default: { [p]: { hello: `${i} ${p}` } } })]); });
const parts = { es: { base: low('es', 'base'), rest: low('es', 'rest') }, en: { base: low('en', 'base'), rest: low('en', 'rest') } };
const arrives = async (k: string) => { const l = pending.get(k) ?? []; expect(l.length, `nadie pidió ${k}`).toBeGreaterThan(0); pending.set(k, []); l.forEach((f) => f()); for (let n = 0; n < 20; n++) await Promise.resolve(); };

describe('carrera de idiomas', () => {
  let x: Languages;
  beforeEach(async () => { pending.clear(); x = new Languages(parts); x.current = 'es'; const b = x.fetch('base'); await arrives('es.base'); await b; });

  it('el resto que acaba mientras se cambia también queda en el idioma nuevo', async () => {
    const c = x.change('en'), r = x.fetch('rest');
    await arrives('es.rest'); // Spanish comes in halfway through the English download
    await arrives('en.base');
    if (pending.get('en.base')?.length) await arrives('en.base');
    await arrives('en.rest');
    await Promise.all([c, r]);
    expect(x.current).toBe('en');
    expect(x.message('base.hello')).toBe('en base');
    expect(x.message('rest.hello')).toBe('en rest');
  });
  it('el resto que acaba después de cambiar se vuelve a pedir en el nuevo', async () => {
    const r = x.fetch('rest'), c = x.change('en');
    await arrives('en.base'); await c;
    await arrives('es.rest'); await arrives('en.rest'); await r;
    expect([x.message('base.hello'), x.message('rest.hello')]).toEqual(['en base', 'en rest']);
  });
  it('A→B→A queda en A, y B→A→B en B: manda lo último que se pidió', async () => {
    const b = x.change('en'), a = x.change('es');
    await arrives('en.base');
    expect(await b).toBe(false);
    expect(await a).toBe(true);
    expect([x.current, x.message('base.hello')]).toEqual(['es', 'es base']);
    const b1 = x.change('en'), a1 = x.change('es'), b2 = x.change('en');
    await arrives('en.base');
    expect([await b1, await a1, await b2]).toEqual([false, false, true].map((v, k) => (k === 1 ? expect.any(Boolean) : v)));
    expect([x.current, x.message('base.hello')]).toEqual(['en', 'en base']);
  });
});
