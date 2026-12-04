// Cambiar de idioma mientras algo baja (revisión de 6b5036a, M2).
import { beforeEach, describe, expect, it } from 'vitest';
import { Idiomas } from '../../src/lib/idioma/idioma.svelte';

type Parte = 'base' | 'resto';
const pendientes = new Map<string, (() => void)[]>();
const baja = (i: string, p: Parte) => () => new Promise<{ default: object }>((listo) => { const k = `${i}.${p}`; pendientes.set(k, [...(pendientes.get(k) ?? []), () => listo({ default: { [p]: { hola: `${i} ${p}` } } })]); });
const partes = { es: { base: baja('es', 'base'), resto: baja('es', 'resto') }, en: { base: baja('en', 'base'), resto: baja('en', 'resto') } };
const llega = async (k: string) => { const l = pendientes.get(k) ?? []; expect(l.length, `nadie pidió ${k}`).toBeGreaterThan(0); pendientes.set(k, []); l.forEach((f) => f()); for (let n = 0; n < 20; n++) await Promise.resolve(); };

describe('carrera de idiomas', () => {
  let x: Idiomas;
  beforeEach(async () => { pendientes.clear(); x = new Idiomas(partes); x.actual = 'es'; const b = x.traer('base'); await llega('es.base'); await b; });

  it('el resto que acaba mientras se cambia también queda en el idioma nuevo', async () => {
    const c = x.cambiar('en'), r = x.traer('resto');
    await llega('es.resto'); // entra en español, a media bajada del inglés
    await llega('en.base');
    if (pendientes.get('en.base')?.length) await llega('en.base');
    await llega('en.resto');
    await Promise.all([c, r]);
    expect(x.actual).toBe('en');
    expect(x.mensaje('base.hola')).toBe('en base');
    expect(x.mensaje('resto.hola')).toBe('en resto');
  });
  it('el resto que acaba después de cambiar se vuelve a pedir en el nuevo', async () => {
    const r = x.traer('resto'), c = x.cambiar('en');
    await llega('en.base'); await c;
    await llega('es.resto'); await llega('en.resto'); await r;
    expect([x.mensaje('base.hola'), x.mensaje('resto.hola')]).toEqual(['en base', 'en resto']);
  });
  it('A→B→A queda en A, y B→A→B en B: manda lo último que se pidió', async () => {
    const b = x.cambiar('en'), a = x.cambiar('es');
    await llega('en.base');
    expect(await b).toBe(false);
    expect(await a).toBe(true);
    expect([x.actual, x.mensaje('base.hola')]).toEqual(['es', 'es base']);
    const b1 = x.cambiar('en'), a1 = x.cambiar('es'), b2 = x.cambiar('en');
    await llega('en.base');
    expect([await b1, await a1, await b2]).toEqual([false, false, true].map((v, k) => (k === 1 ? expect.any(Boolean) : v)));
    expect([x.actual, x.mensaje('base.hola')]).toEqual(['en', 'en base']);
  });
});
