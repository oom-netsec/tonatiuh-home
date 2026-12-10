// 0.4: the routes are English; a 0.3 address (a bookmark, a wall paired at /pared#llave=…) still opens the same page.
import { describe, expect, it } from 'vitest';
import { newPath } from '../../src/lib/old-paths';

describe('0.3 addresses', () => {
  it('lead to the same page under its English route', () => {
    expect(newPath('/pared')).toBe('/wall');
    expect(newPath('/equipos')).toBe('/devices');
    expect(newPath('/equipos/0197a000-0000-7000-8000-000000000009')).toBe('/devices/0197a000-0000-7000-8000-000000000009');
    expect(newPath('/equipos/en-tu-red')).toBe('/devices/on-your-network');
    expect(newPath('/equipos/aparatos/agregar')).toBe('/devices/connectors/add');
    expect(newPath('/red/expediente/00:00:5e:00:53:01')).toBe('/network/record/00:00:5e:00:53:01');
    expect(newPath('/operacion/tiempo')).toBe('/operations/timeline');
    expect(newPath('/primer-arranque')).toBe('/first-run');
  });
  it('a 0.4 address, the home page or an unknown one is left alone', () => {
    for (const p of ['/', '/wall', '/devices', '/network/switch', '/nope', '/equiposx']) expect(newPath(p)).toBe(null);
  });
});
