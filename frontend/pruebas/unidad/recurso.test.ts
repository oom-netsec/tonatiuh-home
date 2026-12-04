// Auditoría: Recurso no tenía prueba de unidad. Una lectura vieja no pisa a la nueva; lo igual no se vuelve a pintar; la falla se guarda.
import { describe, expect, it } from 'vitest';
import { Recurso } from '../../src/lib/estado/recurso.svelte';

const despues = <T,>(v: T, ms: number) => new Promise<T>((ok) => setTimeout(() => ok(v), ms));

describe('Recurso', () => {
  it('una lectura que llega tarde no pisa la más nueva', async () => {
    let n = 0;
    const r = new Recurso('g', () => (++n === 1 ? despues('vieja', 30) : despues('nueva', 5)));
    const a = r.cargar(), b = r.cargar();
    await Promise.all([a, b]);
    expect(r.datos).toBe('nueva');
    expect(r.cargando).toBe(false);
  });
  it('lo mismo no cambia la referencia; la falla queda en error y no borra lo de antes', async () => {
    let paso = 0;
    const r = new Recurso('g', async () => { paso++; if (paso === 3) throw new Error('se cayó'); return { a: 1 }; });
    await r.cargar(); const antes = r.datos;
    await r.cargar(); expect(r.datos).toBe(antes);
    await r.cargar(); expect(r.datos).toBe(antes); expect(r.error?.message).toContain('se cayó');
  });
});
