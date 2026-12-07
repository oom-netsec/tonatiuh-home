// Lo que el servidor real manda, leído por una persona. Salió del ensayo contra los servicios de verdad.
import { describe, expect, it } from 'vitest';
import { cambios, cambiosDeAsiento } from '../../src/lib/cambios';
import { ICONOS } from '../../src/lib/componentes/iconos';
import { bandaCanal, duracion, sumar, TIPOS } from '../../src/lib/formato';
import { TIPOS as CATALOGO } from '../../simulador/servidor.mjs';
import { metrica } from '../../src/lib/operacion/nombres';

describe('duración', () => {
  it('nunca dice 60 min ni 24 h', () => { expect(duracion(1439.8)).toBe('1 d'); expect(duracion(119.7)).toBe('2 h'); expect(duracion(59.8)).toBe('1 h'); expect(duracion(2 * 1440 - 10)).toBe('2 d'); expect(duracion(73)).toBe('1 h 13 min'); });
});

describe('sin dato', () => {
  it('una suma de nada no es cero', () => { expect(sumar([null, undefined])).toBe(null); expect(sumar([])).toBe(null); expect(sumar([0, null, 3])).toBe(3); expect(sumar([0])).toBe(0); });
  it('banda y canal', () => { expect(bandaCanal({ banda: null, canal: null })).toBe('sin dato'); expect(bandaCanal({ banda: '6 GHz', canal: null })).toBe('6 GHz'); expect(bandaCanal({ banda: '5 GHz', canal: 36 })).toBe('5 GHz, canal 36'); });
});

describe('cambios', () => {
  const eq = { id: 'x', revision: 1, nombre: 'A', etapa: 'en_uso', lugar: null, interfaces: [{ id: 'i', mac: '00:00:5e:00:53:01', modoIp: 'dhcp', ipEsperada: null }], rolRed: { presencia: false, ap: null } };
  it('solo lo distinto, con nombre y sin claves internas', () => {
    expect(cambios(eq, { ...eq, revision: 2, nombre: 'B', etapa: 'retirado', rolRed: { presencia: true, ap: null }, lugar: { piso: 'pb', x: 1, y: 2 } })).toEqual([
      { k: 'Nombre', a: 'A', d: 'B' }, { k: 'Etapa', a: 'En uso', d: 'Retirado' }, { k: 'Papel en la red, presencia', a: 'no', d: 'sí' },
      { k: 'Lugar, piso', a: '—', d: 'pb' }, { k: 'Lugar, a lo ancho', a: '—', d: '1' }, { k: 'Lugar, a lo largo', a: '—', d: '2' }]);
  });
  it('las interfaces se siguen por su MAC aunque cambien de orden', () => {
    const otra = { id: 'j', mac: '00:00:5e:00:53:02', modoIp: 'fija', ipEsperada: '192.0.2.9' };
    expect(cambios(eq, { ...eq, interfaces: [otra, eq.interfaces[0]] })).toEqual([{ k: 'Interfaz 00:00:5e:00:53:02', a: '—', d: 'está' }, { k: 'Interfaz 00:00:5e:00:53:02, modo de IP', a: '—', d: 'fija' }, { k: 'Interfaz 00:00:5e:00:53:02, iP esperada', a: '—', d: '192.0.2.9' }].map((x) => ({ ...x, k: x.k.replace('iP', 'IP') })));
  });
  it('un alta no se enlista; la bitácora acepta texto suelto, JSON y nada', () => {
    expect(cambios(null, eq)).toEqual([]);
    expect(cambiosDeAsiento(null, JSON.stringify(eq))).toEqual([]);
    expect(cambiosDeAsiento('arriba', 'apagado')).toEqual([{ k: '', a: 'arriba', d: 'apagado' }]);
    expect(cambiosDeAsiento(null, null)).toEqual([]);
    expect(cambiosDeAsiento('{roto', null)).toEqual([{ k: '', a: '{roto', d: '—' }]);
  });
});

describe('métricas', () => {
  it('cada clave del servidor tiene nombre', () => {
    const n = (k: string) => metrica(k, (id) => (id === 'abc-1' ? 'PC' : undefined));
    expect(['sw.Gi0/4.poe_uso_w', 'ap.Norte.2.4.uso_canal', 'ap.Norte.clientes', 'pc.abc-1.cpu', 'eq.abc-2.perdida', 'net.perdida'].map(n)).toEqual(['PoE de Gi0/4', 'Uso del canal en Norte, 2.4 GHz', 'Clientes en Norte', 'Procesador de PC', 'Pérdida de un equipo retirado', 'Pérdida de internet']);
    expect(['net.puerta.latencia', 'net.puerta.perdida'].map(n)).toEqual(['Router: latencia', 'Router: pérdida']); // 0.2: la puerta de enlace, sin equipos que vigilar
  });
});

describe('iconos', () => {
  it('los del catálogo, cada uno con su dibujo y su nombre, y ninguno más', () => {
    for (const t of CATALOGO) { expect(ICONOS[t], t).toBeTruthy(); expect(TIPOS[t], t).toBeTruthy(); }
    expect(Object.keys(TIPOS).sort()).toEqual([...CATALOGO].sort());
    for (const t of ['grabador', 'sensor', 'nas', 'foco']) expect(ICONOS[t], t).toBeUndefined();
    expect(new Set(CATALOGO.map((t) => ICONOS[t])).size).toBe(CATALOGO.length);
  });
});
