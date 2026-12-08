// vivo: la conexión de eventos. No tenía prueba de unidad (auditoría): reintento que crece, el 429 una vez, y vuelve a la espera corta solo si la conexión duró.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const sse = vi.hoisted(() => ({ escuchar: vi.fn() }));
const avisos = vi.hoisted(() => ({ avisar: vi.fn() }));
vi.mock('#lib/api/sse', () => sse);
vi.mock('#lib/idioma/servidor', () => ({ listo: async () => {}, traducir: <T,>(x: T) => x }));
vi.mock('../../src/lib/estado/ui.svelte', () => ({ ui: avisos }));
vi.mock('../../src/lib/estado/lecturas', () => ({ casaAhora: async () => ({}) }));
vi.mock('../../src/lib/estado/sesion.svelte', () => ({ sesion: { perder: vi.fn() } }));

const { vivo } = await import('../../src/lib/estado/vivo.svelte');
const vueltas = async (ms: number) => { for (let t = 0; t < ms; t += 250) await vi.advanceTimersByTimeAsync(250); };

describe('vivo', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('document', { hidden: false, addEventListener: () => {}, removeEventListener: () => {} });
    sse.escuchar.mockReset(); avisos.avisar.mockReset();
  });
  afterEach(() => { vivo.parar(); vi.unstubAllGlobals(); vi.useRealTimers(); });

  it('una conexión que abre y se cierra en seguida espera 1, 2, 4… s, no 1 s cada vez', async () => {
    sse.escuchar.mockImplementation(async (_u: string, _id: unknown, _s: AbortSignal, alAbrir: () => void) => { alAbrir(); });
    vivo.empezar();
    await vueltas(7600); // 0, 1, 3 y 7 s
    expect(sse.escuchar).toHaveBeenCalledTimes(4);
  });

  it('el 429 se dice una vez, con su motivo, aunque reintente', async () => {
    sse.escuchar.mockRejectedValue(Object.assign(new Error('x'), { estado: 429, mensaje: 'Hay demasiadas pantallas abiertas' }));
    vivo.empezar();
    await vueltas(8000);
    expect(sse.escuchar.mock.calls.length).toBeGreaterThan(2);
    expect(avisos.avisar).toHaveBeenCalledTimes(1);
    expect(avisos.avisar).toHaveBeenCalledWith('Hay demasiadas pantallas abiertas', true);
  });

  it('una conexión que duró más de 30 s vuelve a la espera corta', async () => {
    let n = 0;
    sse.escuchar.mockImplementation(async (_u: string, _id: unknown, s: AbortSignal, alAbrir: () => void) => { alAbrir(); n++; if (n === 3) await new Promise((ok) => setTimeout(ok, 31_000)); });
    vivo.empezar();
    await vueltas(3500); // 0, 1 y 3 s: la tercera dura 31 s
    await vueltas(31_000);
    const antes = sse.escuchar.mock.calls.length;
    await vueltas(1200); // espera corta: 1 s, no 4
    expect(sse.escuchar.mock.calls.length).toBe(antes + 1);
  });
});

describe('since when (audit F1)', () => {
  const eq = (id: string, estado: 'ok' | 'caido', estadoDesde: string | null) => ({ id, estado, estadoDesde }) as never;
  it('a live change brings its own «since», not the old reading', () => {
    vivo.aplicar('estado', { equipo: 'cam-1', estado: 'caido', desde: '2026-12-08T10:00:00Z' });
    expect(vivo.desdeDe(eq('cam-1', 'ok', '2026-12-05T10:00:00Z'))).toBe('2026-12-08T10:00:00Z');
  });
  it('a state from the summary with no «since» is unknown, not the old one', () => {
    vivo.aplicar('resumen', { equipos: [{ id: 'cam-2', estado: 'caido' }], internet: null } as never);
    expect(vivo.desdeDe(eq('cam-2', 'ok', '2026-12-05T10:00:00Z'))).toBe(null);
  });
  it('with no live news, the reading stands', () => { expect(vivo.desdeDe(eq('cam-3', 'ok', '2026-12-05T10:00:00Z'))).toBe('2026-12-05T10:00:00Z'); });
});
