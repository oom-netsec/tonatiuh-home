// Auditoría F2: la palomita de cada par sale del estado del contrato, no del texto traducido.
import { describe, expect, it } from 'vitest';
import { lineasCable } from '../../src/lib/red/cable';

describe('prueba de cable', () => {
  it('1.21: cada par dice si la distancia es su largo o dónde está la falla (distanciaEs)', () => {
    const l = lineasCable('par 1-2 bien (12 m) · par 4-5 abierto a 7 m · par 7-8 roto', { detalle: { clave: 'accion.cable', datos: { pares: [{ pines: '1-2', estado: 'bien', distancia: 12, unidad: 'm', distanciaEs: 'largo' }, { pines: '4-5', estado: 'abierto', distancia: 7, unidad: 'm', distanciaEs: 'falla' }, { pines: '7-8', estado: 'roto', distancia: null, unidad: null, distanciaEs: null }] } } });
    expect(l).toEqual([{ texto: 'par 1-2 bien, largo 12 m', ok: true }, { texto: 'par 4-5 abierto, falla a 7 m', ok: false }, { texto: 'par 7-8 roto', ok: false }]);
  });
  const pares = [{ pines: '1-2', estado: 'bien' }, { pines: '3-6', estado: 'roto' }, { pines: '4-5', estado: 'desconocido' }];
  it('cada línea con su estado', () => {
    expect(lineasCable('', { detalle: { clave: 'accion.cable', datos: { pares } } }).map((x) => x.ok)).toEqual([true, false, false]);
  });
  it('un texto que dice «bien» sin el par en «bien» no lleva palomita; sin pares, ninguna', () => {
    expect(lineasCable('par 1-2 bien · par 3-6 bien', { detalle: { clave: 'accion.cable', datos: { pares: [pares[0], pares[1]] } } }).map((l) => l.ok)).toEqual([true, false]);
    expect(lineasCable('par 1-2 bien', undefined)).toEqual([{ texto: 'par 1-2 bien', ok: false }]);
  });
});
