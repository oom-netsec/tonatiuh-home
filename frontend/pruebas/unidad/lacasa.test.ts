// The house request is shared: two entries at once (the first session check and a wall key) ask once and keep it (found while taking the launch screenshots; audit 0.3.1 F3, F4).
import { beforeEach, describe, expect, it, vi } from 'vitest';

type Abierta = { ok: (m: unknown) => void; no: (f: unknown) => void };
const red = vi.hoisted(() => ({ abiertas: [] as Abierta[] }));
vi.mock('#lib/api/cliente', () => ({ api: { GET: () => null }, pedir: () => new Promise((ok, no) => red.abiertas.push({ ok, no })) }));
const { laCasa } = await import('../../src/lib/casa/maqueta.svelte');
const iso = await import('../../src/lib/casa/iso');
const maqueta = (id: string) => ({ terreno: [800, 1000], pisos: [{ id, titulo: id, cuartos: [], escalera: null, entrada: null }] });
const pisos = () => iso.casa.pisos.map((p) => p.id);
const salir = () => new Promise((ok) => setTimeout(ok, 0));

beforeEach(() => { laCasa.olvidar(); red.abiertas.length = 0; });

describe('the house request', () => {
  it('two callers at once: one request, and both end with the house', async () => {
    const a = laCasa.traer(), b = laCasa.traer();
    expect(red.abiertas).toHaveLength(1);
    red.abiertas[0]!.ok(maqueta('pb'));
    await Promise.all([a, b]);
    expect(pisos()).toEqual(['pb']);
  });

  it('a failed request frees the slot for the next caller', async () => {
    const a = laCasa.traer();
    red.abiertas[0]!.no({ estado: 401 }); // a 401 sets no retry timer
    await a;
    void laCasa.traer();
    expect(red.abiertas).toHaveLength(2);
  });

  it('olvidar() during a request: the old answer is dropped and its end does not free the newer slot', async () => {
    const a = laCasa.traer();
    laCasa.olvidar();
    const b = laCasa.traer();
    expect(red.abiertas).toHaveLength(2);
    red.abiertas[0]!.ok(maqueta('de-otra-cuenta'));
    await a;
    await salir();
    expect(pisos()).toEqual([]);
    const c = laCasa.traer(); // still shares the newer request
    expect(red.abiertas).toHaveLength(2);
    red.abiertas[1]!.ok(maqueta('pb'));
    await Promise.all([b, c]);
    expect(pisos()).toEqual(['pb']);
  });

  it('renovar() alongside traer(): the newer answer wins, whichever arrives first', async () => {
    const a = laCasa.traer(), r = laCasa.renovar();
    expect(red.abiertas).toHaveLength(2);
    red.abiertas[1]!.ok(maqueta('nueva'));
    await r;
    red.abiertas[0]!.ok(maqueta('vieja'));
    await a;
    expect(pisos()).toEqual(['nueva']);
  });
});
