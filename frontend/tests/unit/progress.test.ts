// curso: lo que se mandó a un equipo, de «en curso» a su final, en todas las pantallas. No tenía prueba de unidad (auditoría).
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { progress } from '../../src/lib/state/progress.svelte';

const T0 = Date.UTC(2026, 11, 3, 12);
const task = (id: string, x: object = {}) => ({ id, task: 'backup', device: 'switch', name: 'Switch', phase: 'in_progress', step: null, start: new Date(T0).toISOString(), end: null, detail: '', who: 'admin', ...x }) as never;
const action = (id: string, x: object = {}) => ({ id, action: 'bounce', port: 'Gi0/6', switch: null, value: null, phase: 'in_progress', step: 'turningOff', start: new Date(T0).toISOString(), end: null, detail: '', before: null, after: null, who: 'admin', durationS: 60, ...x }) as never;

describe('progress', () => {
  beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(T0); progress.clean(); progress.wall = false; });
  afterEach(() => { progress.clean(); vi.useRealTimers(); });

  it('una acción en curso ocupa el switch y dice por qué no se puede otra; su final se ve un rato y se va', () => {
    progress.arrives(action('a1'));
    expect(progress.current).toMatchObject({ id: 'a1' });
    expect(progress.reason).toBeTruthy();
    vi.advanceTimersByTime(3000);
    progress.arrives(action('a1', { phase: 'done', step: null, end: new Date(T0 + 3000).toISOString(), after: 'up', before: 'up' }));
    expect(progress.current).toBe(null);
    expect(progress.rows.find((f) => f.id === 'a1')?.thing).toMatchObject({ phase: 'done' });
    vi.advanceTimersByTime(6500);
    expect(progress.rows.some((f) => f.id === 'a1')).toBe(false);
  });

  it('alFin avisa aunque el final haya llegado antes de pedirlo', () => {
    progress.arrives(action('a2'));
    progress.arrives(action('a2', { phase: 'done', step: null, end: new Date(T0 + 1000).toISOString() }));
    const f = vi.fn();
    progress.onEnd('a2', f);
    expect(f).toHaveBeenCalledTimes(1);
    const g = vi.fn();
    progress.arrives(action('a3'));
    progress.onEnd('a3', g);
    expect(g).not.toHaveBeenCalled();
    progress.arrives(action('a3', { phase: 'failed', step: null, end: new Date(T0 + 2000).toISOString(), detail: 'no contestó' }));
    expect(g).toHaveBeenCalledTimes(1);
    expect(progress.alreadySaid('no contestó')).toBe(true);
  });

  it('una tarea que pasa del tope sin final queda perdida («sin final»), sin bloquear a nadie', () => {
    progress.arrives(task('t1'));
    expect(progress.current).toBe(null); // una tarea no ocupa el switch
    vi.advanceTimersByTime(302_000);
    const f = progress.rows.find((x) => x.id === 't1')!;
    expect(f.loss).toBe(true);
    expect(f.thing).toMatchObject({ phase: 'failed' });
    progress.arrives(task('t1', { phase: 'done', end: new Date(T0 + 303_000).toISOString() })); // si su final llega, manda
    vi.advanceTimersByTime(2000);
    expect(progress.rows.find((x) => x.id === 't1')?.thing).toMatchObject({ phase: 'done' });
  });

  it('un final viejo que llega al reanudar no es noticia; limpiar deja todo vacío', () => {
    progress.arrives(task('t2', { phase: 'done', start: new Date(T0 - 120_000).toISOString(), end: new Date(T0 - 90_000).toISOString() }));
    expect(progress.rows).toEqual([]);
    progress.arrives(task('t3'));
    progress.clean();
    expect([progress.rows, progress.run]).toEqual([[], []]);
  });
});
