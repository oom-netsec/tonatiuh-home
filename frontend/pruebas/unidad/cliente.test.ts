// Audit 0.3.1 F1: a 401 from the session check itself is not a lost session; a 401 from any other session call still is.
import { afterAll, describe, expect, it, vi } from 'vitest';

const R = globalThis.Request; // no page in node: the relative path needs a base
vi.stubGlobal('Request', class extends R { constructor(u: RequestInfo | URL, i?: RequestInit) { super(typeof u === 'string' ? new URL(u, 'http://tonatiuh.test').href : u, i); } });
vi.stubGlobal('fetch', async (q: Request) => {
  const r = new Response(JSON.stringify({ codigo: 'sin_sesion', mensaje: 'no' }), { status: 401, headers: { 'content-type': 'application/json' } });
  return Object.defineProperty(r, 'url', { value: q.url }); // a real fetch answers with the address it asked
});
vi.resetModules();
const { api, cuandoSePierda, pedir } = await import('../../src/lib/api/cliente');
afterAll(() => vi.unstubAllGlobals());

describe('a 401 and the session', () => {
  const perdidas = async (p: Promise<{ response: Response }>) => {
    let n = 0;
    cuandoSePierda(() => n++);
    await expect(pedir(p)).rejects.toMatchObject({ estado: 401 });
    return n;
  };
  it('GET /sesion answering 401 leaves it to whoever asked', async () => {
    expect(await perdidas(api.GET('/sesion'))).toBe(0);
  });
  it('/sesion/preferencias and /sesion/pared answering 401 mean the session is gone', async () => {
    expect(await perdidas(api.PUT('/sesion/preferencias', { body: { tema: 'oro', nivel: 'base', reducirMovimiento: false, idioma: 'en' } as never }))).toBe(1);
    expect(await perdidas(api.POST('/sesion/pared', { body: { llave: 'x' } }))).toBe(1);
    expect(await perdidas(api.GET('/casa/maqueta'))).toBe(1);
  });
});
