// Audit 0.3.1 F1: a 401 from the session check itself is not a lost session; a 401 from any other session call still is.
import { afterAll, describe, expect, it, vi } from 'vitest';

const R = globalThis.Request; // no page in node: the relative path needs a base
vi.stubGlobal('Request', class extends R { constructor(u: RequestInfo | URL, i?: RequestInit) { super(typeof u === 'string' ? new URL(u, 'http://tonatiuh.test').href : u, i); } });
vi.stubGlobal('fetch', async (q: Request) => {
  const r = new Response(JSON.stringify({ code: 'no_session', message: 'no' }), { status: 401, headers: { 'content-type': 'application/json' } });
  return Object.defineProperty(r, 'url', { value: q.url }); // a real fetch answers with the address it asked
});
vi.resetModules();
const { api, onSessionLost, request } = await import('../../src/lib/api/client');
afterAll(() => vi.unstubAllGlobals());

describe('a 401 and the session', () => {
  const lost = async (p: Promise<{ response: Response }>) => {
    let n = 0;
    onSessionLost(() => n++);
    await expect(request(p)).rejects.toMatchObject({ state: 401 });
    return n;
  };
  it('GET /sesion answering 401 leaves it to whoever asked', async () => {
    expect(await lost(api.GET('/session'))).toBe(0);
  });
  it('/session/preferencias and /session/pared answering 401 mean the session is gone', async () => {
    expect(await lost(api.PUT('/session/preferences', { body: { theme: 'gold', level: 'base', reduceMotion: false, language: 'en' } as never }))).toBe(1);
    expect(await lost(api.POST('/session/wall', { body: { key: 'x' } }))).toBe(1);
    expect(await lost(api.GET('/home/layout'))).toBe(1);
  });
});
