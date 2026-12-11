// Routers and controllers (0.4): what a reading says, never a zero for what was not read.
import { describe, expect, it } from 'vitest';
import { clientCounts, known } from '../../src/lib/network/controllers';

const c = (o: object) => ({ mac: '00:00:5e:00:53:01', ip: null, name: null, wired: null, ap: null, port: null, band: null, rssi: null, leaseOnly: false, ...o });

describe('controllers', () => {
  it('counts clients by cable, Wi-Fi, not known, and lease only apart', () => {
    expect(clientCounts([c({ wired: true }), c({ wired: false }), c({ wired: false }), c({}), c({ leaseOnly: true })])).toEqual({ all: 5, wired: 1, wifi: 2, unknown: 1, lease: 1 });
    expect(clientCounts([])).toEqual({ all: 0, wired: 0, wifi: 0, unknown: 0, lease: 0 });
  });
  it('null is «not known», and 0 is a real zero', () => {
    expect(known(null, String, 'not known')).toBe('not known');
    expect(known(undefined, String, 'not known')).toBe('not known');
    expect(known(0, String, 'not known')).toBe('0');
  });
});

describe('the http clear-text warning (verification 0.4 VK7)', async () => {
  const { unknownsOf } = await import('../../src/lib/network/controllers');
  const reading = (data: object | null) => ({ connector: 'tr064' as const, when: null, error: 'bad password', data: data as never });
  it('comes from the saved URL too: it shows before any read succeeded', () => {
    expect(unknownsOf(reading(null), { 'tr064.url': 'http://192.0.2.1:49000' })).toEqual(['http_clear_text']);
    expect(unknownsOf(reading(null), { 'tr064.url': 'HTTP://192.0.2.1' })).toEqual(['http_clear_text']);
    expect(unknownsOf(reading(null), { 'tr064.url': 'https://192.0.2.1' })).toEqual([]);
    expect(unknownsOf(reading(null), undefined)).toEqual([]); // not admin: no block to look at
  });
  it('and from the reading, once, whichever says it', () => {
    expect(unknownsOf(reading({ unknowns: ['http_clear_text'] }), { 'tr064.url': 'http://192.0.2.1' })).toEqual(['http_clear_text']);
    expect(unknownsOf(reading({ unknowns: ['http_clear_text'] }), undefined)).toEqual(['http_clear_text']);
  });
});
