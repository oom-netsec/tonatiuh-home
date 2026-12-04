// Varios switches (contrato 1.12): nombres de puerto libres y la clave del switch donde hace falta.
import { describe, expect, it } from 'vitest';
import { metrica } from '../../src/lib/operacion/nombres';
import { ligaDe } from '../../src/lib/red/eventos';
import { rutaPlantilla } from '../../src/lib/red/plantillas';
import { rutaProgramar } from '../../src/lib/red/programados';
import { conSw, elegido, enPuerto } from '../../src/lib/red/switches';

const n = (k: string) => metrica(k, () => undefined);
const ev = (x: object) => ({ cuando: '2026-12-01T00:00:00Z', equipo: null, de: 'arriba', a: 'abajo', ...x }) as Parameters<typeof ligaDe>[0];

describe('varios switches', () => {
  it('métricas: el principal como antes; los demás, con su clave y cualquier nombre de puerto', () => {
    expect(['sw.Gi0/7.entrada', 'sw.cpu'].map(n)).toEqual(['Entra por Gi0/7', 'Procesador del switch']);
    expect(['sw-sotano.Te1/1/1.salida', 'sw-sotano.Po1.descartes', 'sw.eth3.entrada', 'sw-sotano.cpu', 'sw-sotano.temperatura', 'sw-sotano.poe_w'].map(n))
      .toEqual(['Sale por sotano Te1/1/1', 'Descartes por hora de sotano Po1', 'Entra por eth3', 'Procesador de sotano', 'Temperatura de sotano', 'PoE de sotano']);
  });
  it('eventos: un puerto lleva a su switch, se llame como se llame; lo demás, como antes', () => {
    expect(ligaDe(ev({ tipo: 'puerto', objeto: 'Gi0/7' }))).toBe('/red/switch?puerto=Gi0%2F7');
    expect(ligaDe(ev({ tipo: 'velocidad', objeto: 'Te1/1/1', switch: 'sotano' }))).toBe('/red/switch?puerto=Te1%2F1%2F1&switch=sotano');
    expect(ligaDe(ev({ tipo: 'conecta', objeto: '00:00:5e:00:53:01' }))).toBe('/red/expediente/00:00:5e:00:53:01');
    expect(ligaDe(ev({ tipo: 'roaming', objeto: 'iPad' }))).toBeNull();
  });
  it('rutas: sin switch elegido, iguales a las de 1.11', () => {
    expect(rutaPlantilla('Gi0/9', 'ap')).toBe('/red/switch/plantilla?puerto=Gi0%2F9&plantilla=ap');
    expect(rutaProgramar('Gi0/9')).toBe('/red/programados?puerto=Gi0%2F9');
    expect(rutaPlantilla('Fa0/2', 'pc', 'sotano')).toBe('/red/switch/plantilla?puerto=Fa0%2F2&plantilla=pc&switch=sotano');
    expect(rutaProgramar('Fa0/2', 'sotano')).toBe('/red/programados?puerto=Fa0%2F2&switch=sotano');
    expect(conSw('/red/switch', {}, undefined)).toBe('/red/switch');
  });
  it('la clave elegida: el principal no se escribe', () => {
    expect(elegido(new URL('http://x/red/switch'))).toBeUndefined();
    expect(elegido(new URL('http://x/red/switch?switch=switch'))).toBeUndefined();
    expect(elegido(new URL('http://x/red/switch?switch=sotano'))).toBe('sotano');
    expect(enPuerto('Gi0/9', undefined)).toBe('Gi0/9');
    expect(enPuerto('Fa0/1', 'sotano')).toBe('sotano Fa0/1');
  });
});
