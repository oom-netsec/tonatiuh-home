// Real suite 0.4: a good answer can carry an error text (the Wi-Fi blocks' «not configured on the executor»); it is said in the screen's
// language too, though the error catalog only downloads when something fails.
import { afterAll, describe, expect, it, vi } from 'vitest';

const R = globalThis.Request;
vi.stubGlobal('Request', class extends R { constructor(u: RequestInfo | URL, i?: RequestInit) { super(typeof u === 'string' ? new URL(u, 'http://tonatiuh.test').href : u, i); } });
const BODY = { configured: false, reason: 'Wi-Fi blocking is not configured on the executor', texts: { reason: { key: 'error.block.not_configured', data: {} } } };
vi.stubGlobal('fetch', async (q: Request) => Object.defineProperty(new Response(JSON.stringify(BODY), { status: 200, headers: { 'content-type': 'application/json' } }), 'url', { value: q.url }));
vi.resetModules();
const { language } = await import('../../src/lib/language/language.svelte');
const { api, request } = await import('../../src/lib/api/client');
afterAll(() => vi.unstubAllGlobals());

describe('an error text inside a good answer', () => {
  it('comes in Spanish on a Spanish screen', async () => {
    language.current = 'es';
    const d = (await request(api.GET('/network/wifi/blocks'))) as unknown as typeof BODY;
    expect(d.reason).toBe('Bloquear en el Wi-Fi no está configurado en el ejecutor');
  });
});

describe('what is not JSON', () => {
  it('a downloaded image comes back as the Blob it is (the 3D printer preview was lost)', async () => {
    const { translate } = await import('../../src/lib/language/serverTexts');
    const b = new Blob(['png']);
    expect(translate(b)).toBe(b);
    expect(translate({ a: [b] }).a[0]).toBe(b);
  });
});
