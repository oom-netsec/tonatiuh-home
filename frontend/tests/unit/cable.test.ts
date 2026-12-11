// Audit F2: each pair's check mark comes from the contract's state, not from the translated text.
import { describe, expect, it } from 'vitest';
import { cableLines } from '../../src/lib/network/cable';

describe('prueba de cable', () => {
  it('1.21: cada par dice si la distancia es su largo o dónde está la falla (distanciaEs)', () => {
    const l = cableLines('par 1-2 bien (12 m) · par 4-5 abierto a 7 m · par 7-8 roto', { detail: { key: 'action.cable', data: { pairs: [{ pins: '1-2', state: 'ok', distance: 12, unit: 'm', isDistance: 'length' }, { pins: '4-5', state: 'open', distance: 7, unit: 'm', isDistance: 'failure' }, { pins: '7-8', state: 'broken', distance: null, unit: null, isDistance: null }] } } });
    expect(l).toEqual([{ text: 'par 1-2 bien, largo 12 m', ok: true }, { text: 'par 4-5 abierto, falla a 7 m', ok: false }, { text: 'par 7-8 roto', ok: false }]);
  });
  const pairs = [{ pins: '1-2', state: 'ok' }, { pins: '3-6', state: 'broken' }, { pins: '4-5', state: 'unknown' }];
  it('cada línea con su estado', () => {
    expect(cableLines('', { detail: { key: 'action.cable', data: { pairs } } }).map((x) => x.ok)).toEqual([true, false, false]);
  });
  it('un texto que dice «bien» sin el par en «bien» no lleva palomita; sin pares, ninguna', () => {
    expect(cableLines('par 1-2 bien · par 3-6 bien', { detail: { key: 'action.cable', data: { pairs: [pairs[0], pairs[1]] } } }).map((l) => l.ok)).toEqual([true, false]);
    expect(cableLines('par 1-2 bien', undefined)).toEqual([{ text: 'par 1-2 bien', ok: false }]);
  });
});
