// curso: lo que se mandó a un equipo, de «en curso» a su final, en todas las pantallas. No tenía prueba de unidad (auditoría).
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { curso } from '../../src/lib/estado/curso.svelte';

const T0 = Date.UTC(2026, 11, 3, 12);
const tarea = (id: string, x: object = {}) => ({ id, tarea: 'respaldo', equipo: 'switch', nombre: 'Switch', fase: 'en_curso', paso: null, inicio: new Date(T0).toISOString(), fin: null, detalle: '', quien: 'admin', ...x }) as never;
const accion = (id: string, x: object = {}) => ({ id, accion: 'bounce', puerto: 'Gi0/6', switch: null, valor: null, fase: 'en_curso', paso: 'apagando', inicio: new Date(T0).toISOString(), fin: null, detalle: '', antes: null, despues: null, quien: 'admin', duraS: 60, ...x }) as never;

describe('curso', () => {
  beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(T0); curso.limpiar(); curso.pared = false; });
  afterEach(() => { curso.limpiar(); vi.useRealTimers(); });

  it('una acción en curso ocupa el switch y dice por qué no se puede otra; su final se ve un rato y se va', () => {
    curso.llega(accion('a1'));
    expect(curso.actual).toMatchObject({ id: 'a1' });
    expect(curso.motivo).toBeTruthy();
    vi.advanceTimersByTime(3000);
    curso.llega(accion('a1', { fase: 'hecha', paso: null, fin: new Date(T0 + 3000).toISOString(), despues: 'arriba', antes: 'arriba' }));
    expect(curso.actual).toBe(null);
    expect(curso.filas.find((f) => f.id === 'a1')?.cosa).toMatchObject({ fase: 'hecha' });
    vi.advanceTimersByTime(6500);
    expect(curso.filas.some((f) => f.id === 'a1')).toBe(false);
  });

  it('alFin avisa aunque el final haya llegado antes de pedirlo', () => {
    curso.llega(accion('a2'));
    curso.llega(accion('a2', { fase: 'hecha', paso: null, fin: new Date(T0 + 1000).toISOString() }));
    const f = vi.fn();
    curso.alFin('a2', f);
    expect(f).toHaveBeenCalledTimes(1);
    const g = vi.fn();
    curso.llega(accion('a3'));
    curso.alFin('a3', g);
    expect(g).not.toHaveBeenCalled();
    curso.llega(accion('a3', { fase: 'fallo', paso: null, fin: new Date(T0 + 2000).toISOString(), detalle: 'no contestó' }));
    expect(g).toHaveBeenCalledTimes(1);
    expect(curso.yaDijo('no contestó')).toBe(true);
  });

  it('una tarea que pasa del tope sin final queda perdida («sin final»), sin bloquear a nadie', () => {
    curso.llega(tarea('t1'));
    expect(curso.actual).toBe(null); // una tarea no ocupa el switch
    vi.advanceTimersByTime(302_000);
    const f = curso.filas.find((x) => x.id === 't1')!;
    expect(f.perdida).toBe(true);
    expect(f.cosa).toMatchObject({ fase: 'fallo' });
    curso.llega(tarea('t1', { fase: 'hecha', fin: new Date(T0 + 303_000).toISOString() })); // si su final llega, manda
    vi.advanceTimersByTime(2000);
    expect(curso.filas.find((x) => x.id === 't1')?.cosa).toMatchObject({ fase: 'hecha' });
  });

  it('un final viejo que llega al reanudar no es noticia; limpiar deja todo vacío', () => {
    curso.llega(tarea('t2', { fase: 'hecha', inicio: new Date(T0 - 120_000).toISOString(), fin: new Date(T0 - 90_000).toISOString() }));
    expect(curso.filas).toEqual([]);
    curso.llega(tarea('t3'));
    curso.limpiar();
    expect([curso.filas, curso.corren]).toEqual([[], []]);
  });
});
