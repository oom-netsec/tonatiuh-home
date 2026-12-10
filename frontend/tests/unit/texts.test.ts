// Lo que el servidor real manda, leído por una persona. Salió del ensayo contra los servicios de verdad.
import { describe, expect, it } from 'vitest';
import { changes, auditEntryChanges } from '../../src/lib/changes';
import { ICONS } from '../../src/lib/components/icons';
import { channelBand, duration, sum, TYPES } from '../../src/lib/format';
import { TYPES as CATALOG } from '../../simulator/server.mjs';
import { metric } from '../../src/lib/operations/names';

describe('duración', () => {
  it('nunca dice 60 min ni 24 h', () => { expect(duration(1439.8)).toBe('1 d'); expect(duration(119.7)).toBe('2 h'); expect(duration(59.8)).toBe('1 h'); expect(duration(2 * 1440 - 10)).toBe('2 d'); expect(duration(73)).toBe('1 h 13 min'); });
});

describe('sin dato', () => {
  it('una suma de nada no es cero', () => { expect(sum([null, undefined])).toBe(null); expect(sum([])).toBe(null); expect(sum([0, null, 3])).toBe(3); expect(sum([0])).toBe(0); });
  it('banda y canal', () => { expect(channelBand({ band: null, channel: null })).toBe('sin dato'); expect(channelBand({ band: '6 GHz', channel: null })).toBe('6 GHz'); expect(channelBand({ band: '5 GHz', channel: 36 })).toBe('5 GHz, canal 36'); });
});

describe('changes', () => {
  const eq = { id: 'x', revision: 1, name: 'A', stage: 'in_use', location: null, interfaces: [{ id: 'i', mac: '00:00:5e:00:53:01', ipMode: 'dhcp', expectedIp: null }], networkRole: { presence: false, ap: null } };
  it('solo lo distinto, con nombre y sin claves internas', () => {
    expect(changes(eq, { ...eq, revision: 2, name: 'B', stage: 'retired', networkRole: { presence: true, ap: null }, location: { floor: 'pb', x: 1, y: 2 } })).toEqual([
      { k: 'Nombre', a: 'A', d: 'B' }, { k: 'Etapa', a: 'En uso', d: 'Retirado' }, { k: 'Papel en la red, presencia', a: 'no', d: 'sí' },
      { k: 'Lugar, piso', a: '—', d: 'pb' }, { k: 'Lugar, a lo ancho', a: '—', d: '1' }, { k: 'Lugar, a lo largo', a: '—', d: '2' }]);
  });
  it('las interfaces se siguen por su MAC aunque cambien de orden', () => {
    const other = { id: 'j', mac: '00:00:5e:00:53:02', ipMode: 'fixed', expectedIp: '192.0.2.9' };
    expect(changes(eq, { ...eq, interfaces: [other, eq.interfaces[0]] })).toEqual([{ k: 'Interfaz 00:00:5e:00:53:02', a: '—', d: 'está' }, { k: 'Interfaz 00:00:5e:00:53:02, modo de IP', a: '—', d: 'fija' }, { k: 'Interfaz 00:00:5e:00:53:02, iP esperada', a: '—', d: '192.0.2.9' }].map((x) => ({ ...x, k: x.k.replace('iP', 'IP') })));
  });
  it('un alta no se enlista; la bitácora acepta texto suelto, JSON y nada', () => {
    expect(changes(null, eq)).toEqual([]);
    expect(auditEntryChanges(null, JSON.stringify(eq))).toEqual([]);
    expect(auditEntryChanges('up', 'off')).toEqual([{ k: '', a: 'arriba', d: 'apagado' }]);
    expect(auditEntryChanges(null, null)).toEqual([]);
    expect(auditEntryChanges('{roto', null)).toEqual([{ k: '', a: '{roto', d: '—' }]);
  });
});

describe('métricas', () => {
  it('cada clave del servidor tiene nombre', () => {
    const n = (k: string) => metric(k, (id) => (id === 'abc-1' ? 'PC' : undefined));
    expect(['sw.Gi0/4.poe_used_w', 'ap.Norte.2.4.channel_utilization', 'ap.Norte.clients', 'pc.abc-1.cpu', 'eq.abc-2.loss', 'net.loss'].map(n)).toEqual(['PoE de Gi0/4', 'Uso del canal en Norte, 2.4 GHz', 'Clientes en Norte', 'Procesador de PC', 'Pérdida de un equipo retirado', 'Pérdida de internet']);
    expect(['net.gateway.latency', 'net.gateway.loss'].map(n)).toEqual(['Router: latencia', 'Router: pérdida']); // 0.2: la puerta de enlace, sin equipos que vigilar
  });
});

describe('icons', () => {
  it('los del catálogo, cada uno con su dibujo y su nombre, y ninguno más', () => {
    for (const t of CATALOG) { expect(ICONS[t], t).toBeTruthy(); expect(TYPES[t], t).toBeTruthy(); }
    expect(Object.keys(TYPES).sort()).toEqual([...CATALOG].sort());
    for (const t of ['grabador', 'sensor', 'nas', 'focus']) expect(ICONS[t], t).toBeUndefined();
    expect(new Set(CATALOG.map((t) => ICONS[t])).size).toBe(CATALOG.length);
  });
});
