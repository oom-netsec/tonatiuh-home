// Two entries at once (the first session check and a wall key) ask for the house once and keep it (found while taking the launch screenshots).
import { describe, expect, it, vi } from 'vitest';

const red = vi.hoisted(() => ({ pedidas: 0, abiertas: [] as ((m: unknown) => void)[] }));
vi.mock('#lib/api/cliente', () => ({ api: { GET: () => null }, pedir: () => { red.pedidas++; return new Promise((ok) => red.abiertas.push(ok)); } }));
const { laCasa } = await import('../../src/lib/casa/maqueta.svelte');
const { casa } = await import('../../src/lib/casa/iso');
const MAQUETA = { terreno: [800, 1000], pisos: [{ id: 'pb', titulo: 'Ground floor', cuartos: [], escalera: null, entrada: null }] };

describe('the house, asked twice at once', () => {
  it('one request, and both callers end with the house', async () => {
    const a = laCasa.traer(), b = laCasa.traer();
    expect(red.pedidas).toBe(1);
    red.abiertas[0]!(MAQUETA);
    await Promise.all([a, b]);
    const { casa: ahora } = await import('../../src/lib/casa/iso');
    expect(ahora.pisos.map((p) => p.id)).toEqual(['pb']);
    void casa;
  });
});
