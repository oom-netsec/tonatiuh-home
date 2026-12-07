import { describe, expect, it } from 'vitest';
import { armarBloque, falla, otroDestino, valoresDe } from '../../src/lib/equipos/conectores';

describe('campos de un conector', () => {
  it('cada tipo dice si está mal, y lo opcional vacío está bien', () => {
    expect(falla('ip', '192.0.2.5', false)).toBe(null);
    expect(falla('ip', '192.0.2.500', false)).toBe('ip');
    expect(falla('ip', '', false)).toBe('falta');
    expect(falla('ip', '  ', true)).toBe(null);
    expect(falla('puerto', '161', false)).toBe(null);
    expect(falla('puerto', '70000', false)).toBe('puerto');
    expect(falla('puerto', 'Gi0/7', false)).toBe(null); // un puerto del switch, en tplink.puerto
    expect(falla('url', 'https://192.0.2.2/restconf/data/', false)).toBe(null);
    expect(falla('url', 'ftp://192.0.2.2', false)).toBe('url');
    expect(falla('url', 'http://yo:clave@192.0.2.2', false)).toBe('url'); // sin usuario ni contraseña en la URL
    expect(falla('huella', 'ab'.repeat(32), false)).toBe(null);
    expect(falla('huella', 'AB:'.repeat(31) + 'AB', false)).toBe(null);
    expect(falla('huella', 'abc', false)).toBe('huella');
    expect(falla('mac', '00:00:5E:00:53:01', false)).toBe(null);
    expect(falla('mac', '00:00:5e:00:53', false)).toBe('mac');
    expect(falla('direccion', '192.0.2.9:1883', false)).toBe(null);
    expect(falla('direccion', 'broker.local:1883', false)).toBe(null);
    expect(falla('direccion', '192.0.2.9', false)).toBe('direccion');
    expect(falla('lista', '[{"clave":"sotano","host":"192.0.2.3"}]', true)).toBe(null);
    expect(falla('lista', '{"a":1}', true)).toBe('json');
    expect(falla('mapa', '{"cam-1":"rtsp://192.0.2.4/s"}', true)).toBe(null);
    expect(falla('mapa', '[1]', true)).toBe('json');
    expect(falla('si', true, false)).toBe(null);
  });
});

describe('el bloque que se manda', () => {
  const tipo = {
    campos: [{ nombre: 'switch.host', tipo: 'ip', opcional: false }, { nombre: 'switch.puerto', tipo: 'puerto', opcional: true }, { nombre: 'switches', tipo: 'lista', opcional: true }, { nombre: 'sondas', tipo: 'si', opcional: true }],
    secretos: [{ nombre: 'SW_USUARIO', opcional: false }, { nombre: 'SW_AUTH', opcional: false }, { nombre: 'SW_PRIV', opcional: false }],
  } as const;
  it('limpia espacios, quita lo opcional vacío, convierte números y JSON', () => {
    const b = armarBloque(tipo as never, { 'switch.host': ' 192.0.2.5 ', 'switch.puerto': '1161', switches: '', sondas: false }, {});
    expect(b).toEqual({ campos: { 'switch.host': '192.0.2.5', 'switch.puerto': 1161, sondas: false }, secretos: {} });
    expect(armarBloque(tipo as never, { 'switch.host': '192.0.2.5', switches: '[{"clave":"b","host":"192.0.2.6"}]' }, {}).campos.switches).toEqual([{ clave: 'b', host: '192.0.2.6' }]);
  });
  it('un secreto solo viaja si se escribió o se quitó; el puesto que no se toca, no', () => {
    const b = armarBloque(tipo as never, { 'switch.host': '192.0.2.5' }, { SW_USUARIO: 'lector', SW_AUTH: null, SW_PRIV: undefined });
    expect(b.secretos).toEqual({ SW_USUARIO: 'lector', SW_AUTH: null });
    expect(Object.keys(b.secretos!)).not.toContain('SW_PRIV');
  });
  it('lo guardado vuelve a los campos para editarlo, sin secretos', () => {
    expect(valoresDe(tipo as never, { 'switch.host': '192.0.2.5', 'switch.puerto': 1161, switches: [{ clave: 'b' }], sondas: true })).toEqual({ 'switch.host': '192.0.2.5', 'switch.puerto': '1161', switches: '[{"clave":"b"}]', sondas: true });
    expect(valoresDe(tipo as never, undefined)).toEqual({ 'switch.host': '', 'switch.puerto': '', switches: '', sondas: false });
  });
});

describe('otro destino (auditoría 0.2)', () => {
  const tipo = { campos: [{ nombre: 'ewc.url', tipo: 'url', opcional: false }, { nombre: 'ewc.huella', tipo: 'huella', opcional: false }, { nombre: 'switches', tipo: 'lista', opcional: true }, { nombre: 'modem', tipo: 'ip', opcional: true }, { nombre: 'pc.broker', tipo: 'direccion', opcional: true }], secretos: [] } as const;
  const guardado = { 'ewc.url': 'https://192.0.2.2/restconf/data/', 'ewc.huella': 'ab'.repeat(32), switches: [{ clave: 'b' }] };
  const con = (x: Record<string, string>) => ({ 'ewc.url': 'https://192.0.2.2/restconf/data/', 'ewc.huella': 'ab'.repeat(32), switches: '[{"clave":"b"}]', modem: '', 'pc.broker': '', ...x });
  it('sin nada guardado no hay destino anterior', () => { expect(otroDestino(tipo as never, con({}), undefined)).toBe(false); });
  it('igual a lo guardado, aunque con espacios: el mismo', () => { expect(otroDestino(tipo as never, con({ 'ewc.url': ' https://192.0.2.2/restconf/data/ ' }), guardado)).toBe(false); });
  it('la huella no es destino', () => { expect(otroDestino(tipo as never, con({ 'ewc.huella': 'cd'.repeat(32) }), guardado)).toBe(false); });
  it('otra url, otra lista, una ip o una dirección nuevas: otro destino', () => {
    expect(otroDestino(tipo as never, con({ 'ewc.url': 'https://192.0.2.3/restconf/data/' }), guardado)).toBe(true);
    expect(otroDestino(tipo as never, con({ switches: '[{"clave":"c"}]' }), guardado)).toBe(true);
    expect(otroDestino(tipo as never, con({ modem: '192.0.2.1' }), guardado)).toBe(true);
    expect(otroDestino(tipo as never, con({ 'pc.broker': '192.0.2.9:1883' }), guardado)).toBe(true);
  });
});
