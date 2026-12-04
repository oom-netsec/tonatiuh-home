// 1.20: el regreso adaptativo. Solo rutas conocidas de la app y del mismo origen; el nombre es el de la vista, o el de su sección.
import { describe, expect, it } from 'vitest';
import { conDesde, desdeValido, nombreRuta } from '../../src/lib/regreso';

const O = `${'http'}://tonatiuh.ejemplo`; // el origen de la página (en el navegador, location.origin)

describe('regreso', () => {
  it('solo rutas conocidas del mismo origen; con su búsqueda', () => {
    expect(desdeValido('/red/wifi?q=iPad', O)).toBe('/red/wifi?q=iPad');
    expect(desdeValido('/operacion', O)).toBe('/operacion');
    expect(desdeValido('/equipos/0197a000-0000-7000-8000-000000000024', O)).toBe('/equipos/0197a000-0000-7000-8000-000000000024');
  });
  it('nada que salga a otro sitio ni ruta desconocida: tab, salto, retorno, //, \\\\, https: y javascript:', () => {
    for (const x of ['/\t/sitio.malo/x', '/\n/sitio.malo/x', '/\r/sitio.malo/x', '//sitio.malo/x', '/\\sitio.malo/x', '\\\\sitio.malo', `${'https'}://sitio.malo/x`, 'javascript:alert(1)', 'red/wifi', '/no/existe', '', null]) expect(desdeValido(x, O), JSON.stringify(x)).toBe(null);
  });
  it('el nombre: la vista exacta, si no su sección', () => {
    expect(nombreRuta('/red/wifi?q=x')).toBe('Wi-Fi');
    expect(nombreRuta('/operacion')).toBe('Salud');
    expect(nombreRuta('/red/expediente/00:00:5e:00:53:18')).toBe('Red');
    expect(nombreRuta('/')).toBe('Casa');
  });
  it('a un equipo se le pone de dónde viene, solo eso; de equipo en equipo se guarda el origen primero', () => {
    const E1 = '/equipos/0197a000-0000-7000-8000-000000000024', E2 = '/equipos/0197a000-0000-7000-8000-000000000013';
    expect(conDesde(E1, '/red/wifi?q=iPad', O)).toBe(`${E1}?desde=%2Fred%2Fwifi%3Fq%3DiPad`);
    expect(conDesde(`${E1}?q=algo`, '/red', O)).toBe(`${E1}?desde=%2Fred`); // no se lleva la búsqueda
    expect(conDesde(E2, `${E1}?desde=%2Fred%2Fwifi`, O)).toBe(`${E2}?desde=%2Fred%2Fwifi`); // no se anida
    expect(conDesde(E2, E1, O)).toBe(`${E2}?desde=${encodeURIComponent(E1)}`);
    expect(conDesde(`${E1}?desde=%2F`, '/red', O)).toBe(null);
    expect(conDesde('/equipos/por-aprobar', '/red', O)).toBe(null);
    expect(conDesde(E1, E1, O)).toBe(null);
  });
});
