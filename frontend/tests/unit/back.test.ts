// 1.20: the adaptive back link. Only known routes of the app and the same origin; the name is the view's, or its section's.
import { describe, expect, it } from 'vitest';
import { withSince, validSince, pathName } from '../../src/lib/back';

const O = `${'http'}://tonatiuh.ejemplo`; // the page's origin (in the browser, location.origin)

describe('regreso', () => {
  it('solo rutas conocidas del mismo origen; con su búsqueda', () => {
    expect(validSince('/network/wifi?q=iPad', O)).toBe('/network/wifi?q=iPad');
    expect(validSince('/operations', O)).toBe('/operations');
    expect(validSince('/devices/0197a000-0000-7000-8000-000000000024', O)).toBe('/devices/0197a000-0000-7000-8000-000000000024');
  });
  it('nada que salga a otro sitio ni ruta desconocida: tab, salto, retorno, //, \\\\, https: y javascript:', () => {
    for (const x of ['/\t/sitio.malo/x', '/\n/sitio.malo/x', '/\r/sitio.malo/x', '//sitio.malo/x', '/\\sitio.malo/x', '\\\\sitio.malo', `${'https'}://sitio.malo/x`, 'javascript:alert(1)', 'red/wifi', '/no/existe', '', null]) expect(validSince(x, O), JSON.stringify(x)).toBe(null);
  });
  it('el nombre: la vista exacta, si no su sección', () => {
    expect(pathName('/network/wifi?q=x')).toBe('Wi-Fi');
    expect(pathName('/operations')).toBe('Salud');
    expect(pathName('/network/record/00:00:5e:00:53:18')).toBe('Red');
    expect(pathName('/')).toBe('Casa');
  });
  it('a un equipo se le pone de dónde viene, solo eso; de equipo en equipo se guarda el origen primero', () => {
    const E1 = '/devices/0197a000-0000-7000-8000-000000000024', E2 = '/devices/0197a000-0000-7000-8000-000000000013';
    expect(withSince(E1, '/network/wifi?q=iPad', O)).toBe(`${E1}?since=%2Fnetwork%2Fwifi%3Fq%3DiPad`);
    expect(withSince(`${E1}?q=algo`, '/network', O)).toBe(`${E1}?since=%2Fnetwork`); // the search is not carried along
    expect(withSince(E2, `${E1}?since=%2Fnetwork%2Fwifi`, O)).toBe(`${E2}?since=%2Fnetwork%2Fwifi`); // it is not nested
    expect(withSince(E2, E1, O)).toBe(`${E2}?since=${encodeURIComponent(E1)}`);
    expect(withSince(`${E1}?since=%2F`, '/network', O)).toBe(null);
    expect(withSince('/devices/pending', '/network', O)).toBe(null);
    expect(withSince(E1, E1, O)).toBe(null);
  });
});
