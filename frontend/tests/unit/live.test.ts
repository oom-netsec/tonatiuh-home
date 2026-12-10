// vivo: la conexión de eventos. No tenía prueba de unidad (auditoría): reintento que crece, el 429 una vez, y vuelve a la espera corta solo si la conexión duró.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const sse = vi.hoisted(() => ({ listen: vi.fn() }));
const notices = vi.hoisted(() => ({ notify: vi.fn() }));
vi.mock('#lib/api/sse', () => sse);
vi.mock('#lib/language/serverTexts', () => ({ ready: async () => {}, translate: <T,>(x: T) => x }));
vi.mock('../../src/lib/state/ui.svelte', () => ({ ui: notices }));
vi.mock('../../src/lib/state/readings', () => ({ homeNow: async () => ({}) }));
vi.mock('../../src/lib/state/session.svelte', () => ({ session: { lose: vi.fn() } }));

const { live } = await import('../../src/lib/state/live.svelte');
const rounds = async (ms: number) => { for (let t = 0; t < ms; t += 250) await vi.advanceTimersByTimeAsync(250); };

describe('live', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('document', { hidden: false, addEventListener: () => {}, removeEventListener: () => {} });
    sse.listen.mockReset(); notices.notify.mockReset();
  });
  afterEach(() => { live.stop(); vi.unstubAllGlobals(); vi.useRealTimers(); });

  it('una conexión que abre y se cierra en seguida espera 1, 2, 4… s, no 1 s cada vez', async () => {
    sse.listen.mockImplementation(async (_u: string, _id: unknown, _s: AbortSignal, onOpen: () => void) => { onOpen(); });
    live.begin();
    await rounds(7600); // 0, 1, 3 y 7 s
    expect(sse.listen).toHaveBeenCalledTimes(4);
  });

  it('el 429 se dice una vez, con su motivo, aunque reintente', async () => {
    sse.listen.mockRejectedValue(Object.assign(new Error('x'), { state: 429, message: 'Hay demasiadas pantallas abiertas' }));
    live.begin();
    await rounds(8000);
    expect(sse.listen.mock.calls.length).toBeGreaterThan(2);
    expect(notices.notify).toHaveBeenCalledTimes(1);
    expect(notices.notify).toHaveBeenCalledWith('Hay demasiadas pantallas abiertas', true);
  });

  it('una conexión que duró más de 30 s vuelve a la espera corta', async () => {
    let n = 0;
    sse.listen.mockImplementation(async (_u: string, _id: unknown, s: AbortSignal, onOpen: () => void) => { onOpen(); n++; if (n === 3) await new Promise((ok) => setTimeout(ok, 31_000)); });
    live.begin();
    await rounds(3500); // 0, 1 y 3 s: la tercera dura 31 s
    await rounds(31_000);
    const before = sse.listen.mock.calls.length;
    await rounds(1200); // espera corta: 1 s, no 4
    expect(sse.listen.mock.calls.length).toBe(before + 1);
  });
});

describe('since when (audit F1)', () => {
  const eq = (id: string, state: 'ok' | 'down', stateSince: string | null) => ({ id, state, stateSince }) as never;
  it('a live change brings its own «since», not the old reading', () => {
    live.apply('state', { device: 'cam-1', state: 'down', since: '2026-12-08T10:00:00Z' });
    expect(live.sinceOf(eq('cam-1', 'ok', '2026-12-05T10:00:00Z'))).toBe('2026-12-08T10:00:00Z');
  });
  it('a state from the summary with no «since» is unknown, not the old one', () => {
    live.apply('summary', { devices: [{ id: 'cam-2', state: 'down' }], internet: null } as never);
    expect(live.sinceOf(eq('cam-2', 'ok', '2026-12-05T10:00:00Z'))).toBe(null);
  });
  it('with no live news, the reading stands', () => { expect(live.sinceOf(eq('cam-3', 'ok', '2026-12-05T10:00:00Z'))).toBe('2026-12-05T10:00:00Z'); });
});
