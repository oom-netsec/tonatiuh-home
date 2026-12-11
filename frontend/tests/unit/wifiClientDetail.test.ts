// Wi-Fi detail: the chart does not join what was not measured.
import { describe, expect, it } from 'vitest';
import { strokes } from '../../src/lib/components/chart';
import { macDetail, canBlock, signalSeries } from '../../src/lib/network/wifiClientDetail';

const H = 36e5, t = (h: number) => new Date(Date.UTC(2026, 11, 2) + h * H).toISOString();
const segment = (a: number, b: number, rssi: number | null) => ({ since: t(a), until: t(b), ap: 'AP Norte', rssi, snr: 20 });
const history = (signal: ReturnType<typeof segment>[]) => ({ since: t(0), until: t(6), apChanges: [], disconnections: [], gaps: [], signal });
const segments = (s: ReturnType<typeof signalSeries>) => (strokes(s.points, Date.parse(t(0)), Date.parse(t(6)), 100).line.match(/M/g) ?? []).length;

describe('signalSeries', () => {
  it('el mismo valor a los dos lados de un hueco: la línea se corta', () => {
    expect(segments(signalSeries(history([segment(0, 2, -60), segment(3, 6, -60)]) as never, 'rssi', 'dBm'))).toBe(2);
  });
  it('un tramo sin valor en medio también corta', () => {
    expect(segments(signalSeries(history([segment(0, 2, -60), segment(2, 3, null), segment(3, 6, -60)]) as never, 'rssi', 'dBm'))).toBe(2);
  });
  it('tramos seguidos no se cortan', () => {
    expect(segments(signalSeries(history([segment(0, 2, -60), segment(2, 6, -62)]) as never, 'rssi', 'dBm'))).toBe(1);
  });
});

describe('macDetail', () => {
  const eq = (macs: (string | null)[]) => ({ interfaces: macs.map((mac) => ({ mac })) }) as never;
  it('la MAC que tiene Wi-Fi (la ve el controlador o el TP-Link); si ninguna, la primera; sin MAC, nada', () => {
    const wifi = [{ mac: 'b' }, { mac: 'z', via: 'tplink' }] as never;
    expect(macDetail(eq(['a', 'b']), wifi)).toBe('b');
    expect(macDetail(eq([null, 'z']), wifi)).toBe('z');
    expect(macDetail(eq(['a', 'c']), wifi)).toBe('a');
    expect(macDetail(eq([null]), wifi)).toBe(null);
  });
});

describe('canBlock', () => {
  it('solo no la que está en la lista con bloqueable falso (del TP-Link); una que no está, sí (el controlador decide)', () => {
    const wifi = [{ mac: 'a', blockable: true }, { mac: 't', blockable: false }] as never;
    expect(['a', 't', 'x'].map((m) => canBlock(m, wifi))).toEqual([true, false, true]);
  });
});
