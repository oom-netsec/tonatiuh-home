// GET /casa compartido: dos que lo piden juntos van una vez; al perder la sesión se olvida (lo de otra cuenta no se reusa).
import { describe, expect, it, vi } from 'vitest';

describe('casaAhora', () => {
  it('junta a quien lo pide a la vez y olvida al perder la sesión', async () => {
    const f = vi.fn(async () => new Response(JSON.stringify({ estado: 'ok' }), { status: 200, headers: { 'content-type': 'application/json' } }));
    const R = globalThis.Request; // en node no hay página: la ruta relativa necesita una base
    vi.stubGlobal('fetch', f);
    vi.stubGlobal('Request', class extends R { constructor(u: RequestInfo | URL, i?: RequestInit) { super(typeof u === 'string' ? new URL(u, 'http://tonatiuh.test').href : u, i); } });
    vi.resetModules();
    const { casaAhora, olvidarCasa } = await import('../../src/lib/estado/lecturas'); // el cliente toma fetch al crearse
    await Promise.all([casaAhora(), casaAhora()]);
    expect(f).toHaveBeenCalledTimes(1);
    olvidarCasa();
    await casaAhora();
    expect(f).toHaveBeenCalledTimes(2);
    vi.unstubAllGlobals();
  });
});
