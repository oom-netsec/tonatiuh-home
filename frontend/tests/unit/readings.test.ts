// Shared GET /casa: two callers asking together go once; losing the session forgets it (another account's data is not reused).
import { describe, expect, it, vi } from 'vitest';

describe('homeNow', () => {
  it('junta a quien lo pide a la vez y olvida al perder la sesión', async () => {
    const f = vi.fn(async () => new Response(JSON.stringify({ state: 'ok' }), { status: 200, headers: { 'content-type': 'application/json' } }));
    const R = globalThis.Request; // no page in node: the relative path needs a base
    vi.stubGlobal('fetch', f);
    vi.stubGlobal('Request', class extends R { constructor(u: RequestInfo | URL, i?: RequestInit) { super(typeof u === 'string' ? new URL(u, 'http://tonatiuh.test').href : u, i); } });
    vi.resetModules();
    const { homeNow, forgetHome } = await import('../../src/lib/state/readings'); // the client takes fetch when it is created
    await Promise.all([homeNow(), homeNow()]);
    expect(f).toHaveBeenCalledTimes(1);
    forgetHome();
    await homeNow();
    expect(f).toHaveBeenCalledTimes(2);
    vi.unstubAllGlobals();
  });
});
