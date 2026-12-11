// 0.4: the routes are English; a 0.3 address (a bookmark, a wall paired at /pared#llave=…) still opens the same page.
import { describe, expect, it } from 'vitest';
import { newAddress, newPath } from '../../src/lib/old-paths';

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
  it('their query parameters (and the values that were words) are renamed too (audit 0.4 M22)', () => {
    expect(newAddress('/operacion/metricas', '?clave=net.bajada', '')).toBe('/operations/metrics?key=net.bajada');
    expect(newAddress('/red/switch/plantilla', '?puerto=Gi0%2F7&plantilla=pc', '')).toBe('/network/switch/template?port=Gi0%2F7&template=pc');
    expect(newAddress('/operacion/energia', '?mes=2026-11', '')).toBe('/operations/power?month=2026-11');
    expect(newAddress('/equipos/aparatos/agregar', '?conector=snmp', '')).toBe('/devices/connectors/add?connector=snmp');
    expect(newAddress('/operacion/tiempo', '?desde=2026-11-29T12%3A00%3A00Z', '')).toBe('/operations/timeline?since=2026-11-29T12%3A00%3A00Z');
    expect(newAddress('/equipos', '?etiqueta=a&etiqueta=b&garantia=pronto&agrupa=etiqueta&q=x', '')).toBe('/devices?label=a&label=b&warranty=soon&groups=label&q=x');
    expect(newAddress('/equipos', '?garantia=vencida', '')).toBe('/devices?warranty=expired');
    expect(newAddress('/operacion/cambios', '?emisor=switch&severidad=3', '')).toBe('/operations/changes?sender=switch&severity=3');
    expect(newAddress('/operacion/respaldos', '?equipo=switch&a=1&b=2', '')).toBe('/operations/backups?device=switch&a=1&b=2');
    expect(newAddress('/operacion/respaldos', '?equipo=switch&a=arranque&b=ahora', '')).toBe('/operations/backups?device=switch&a=start&b=now');
    // The wall keeps its 0.3 fragment, which it still reads.
    expect(newAddress('/pared', '', '#llave=abc')).toBe('/wall#llave=abc');
    expect(newAddress('/devices', '?clave=x', '')).toBe(null);
  });
});
