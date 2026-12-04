// Ficha Wi-Fi (1.17): la gráfica no une lo no medido.
import { describe, expect, it } from 'vitest';
import { trazos } from '../../src/lib/componentes/grafica';
import { macFicha, sePuedeBloquear, serieSenal } from '../../src/lib/red/fichaWifi';

const H = 36e5, t = (h: number) => new Date(Date.UTC(2026, 11, 2) + h * H).toISOString();
const tramo = (a: number, b: number, rssi: number | null) => ({ desde: t(a), hasta: t(b), ap: 'AP Norte', rssi, snr: 20 });
const historia = (senal: ReturnType<typeof tramo>[]) => ({ desde: t(0), hasta: t(6), cambiosAp: [], desconexiones: [], huecos: [], senal });
const segmentos = (s: ReturnType<typeof serieSenal>) => (trazos(s.puntos, Date.parse(t(0)), Date.parse(t(6)), 100).linea.match(/M/g) ?? []).length;

describe('serieSenal', () => {
  it('el mismo valor a los dos lados de un hueco: la línea se corta', () => {
    expect(segmentos(serieSenal(historia([tramo(0, 2, -60), tramo(3, 6, -60)]) as never, 'rssi', 'dBm'))).toBe(2);
  });
  it('un tramo sin valor en medio también corta', () => {
    expect(segmentos(serieSenal(historia([tramo(0, 2, -60), tramo(2, 3, null), tramo(3, 6, -60)]) as never, 'rssi', 'dBm'))).toBe(2);
  });
  it('tramos seguidos no se cortan', () => {
    expect(segmentos(serieSenal(historia([tramo(0, 2, -60), tramo(2, 6, -62)]) as never, 'rssi', 'dBm'))).toBe(1);
  });
});

describe('macFicha', () => {
  const eq = (macs: (string | null)[]) => ({ interfaces: macs.map((mac) => ({ mac })) }) as never;
  it('la MAC que tiene Wi-Fi (la ve el controlador o el TP-Link); si ninguna, la primera; sin MAC, nada', () => {
    const wifi = [{ mac: 'b' }, { mac: 'z', via: 'tplink' }] as never;
    expect(macFicha(eq(['a', 'b']), wifi)).toBe('b');
    expect(macFicha(eq([null, 'z']), wifi)).toBe('z');
    expect(macFicha(eq(['a', 'c']), wifi)).toBe('a');
    expect(macFicha(eq([null]), wifi)).toBe(null);
  });
});

describe('sePuedeBloquear', () => {
  it('solo no la que está en la lista con bloqueable falso (del TP-Link); una que no está, sí (el controlador decide)', () => {
    const wifi = [{ mac: 'a', bloqueable: true }, { mac: 't', bloqueable: false }] as never;
    expect(['a', 't', 'x'].map((m) => sePuedeBloquear(m, wifi))).toEqual([true, false, true]);
  });
});
