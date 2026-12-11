import { describe, expect, it } from 'vitest';
import { buildBlock, failure, otherDestination, valuesOf } from '../../src/lib/devices/connectors';

describe('campos de un conector', () => {
  it('cada tipo dice si está mal, y lo opcional vacío está bien', () => {
    expect(failure('ip', '192.0.2.5', false)).toBe(null);
    expect(failure('ip', '192.0.2.500', false)).toBe('ip');
    expect(failure('ip', '', false)).toBe('missing');
    expect(failure('ip', '  ', true)).toBe(null);
    expect(failure('port', '161', false)).toBe(null);
    expect(failure('port', '70000', false)).toBe('port');
    expect(failure('port', 'Gi0/7', false)).toBe(null); // un puerto del switch, en tplink.puerto
    expect(failure('url', 'https://192.0.2.2/restconf/data/', false)).toBe(null);
    expect(failure('url', 'ftp://192.0.2.2', false)).toBe('url');
    expect(failure('url', 'http://yo:clave@192.0.2.2', false)).toBe('url'); // sin usuario ni contraseña en la URL
    expect(failure('fingerprint', 'ab'.repeat(32), false)).toBe(null);
    expect(failure('fingerprint', 'AB:'.repeat(31) + 'AB', false)).toBe(null);
    expect(failure('fingerprint', 'abc', false)).toBe('fingerprint');
    expect(failure('mac', '00:00:5E:00:53:01', false)).toBe(null);
    expect(failure('mac', '00:00:5e:00:53', false)).toBe('mac');
    expect(failure('address', '192.0.2.9:1883', false)).toBe(null);
    expect(failure('address', 'broker.local:1883', false)).toBe(null);
    expect(failure('address', '192.0.2.9', false)).toBe('address');
    expect(failure('list', '[{"key":"sotano","host":"192.0.2.3"}]', true)).toBe(null);
    expect(failure('list', '{"a":1}', true)).toBe('json');
    expect(failure('map', '{"cam-1":"rtsp://192.0.2.4/s"}', true)).toBe(null);
    expect(failure('map', '[1]', true)).toBe('json');
    expect(failure('yes', true, false)).toBe(null);
  });
});

describe('el bloque que se manda', () => {
  const type = {
    fields: [{ name: 'switch.host', type: 'ip', optional: false }, { name: 'switch.port', type: 'port', optional: true }, { name: 'switches', type: 'list', optional: true }, { name: 'probes', type: 'yes', optional: true }],
    secrets: [{ name: 'SW_USER', optional: false }, { name: 'SW_AUTH', optional: false }, { name: 'SW_PRIV', optional: false }],
  } as const;
  it('limpia espacios, quita lo opcional vacío, convierte números y JSON', () => {
    const b = buildBlock(type as never, { 'switch.host': ' 192.0.2.5 ', 'switch.port': '1161', switches: '', probes: false }, {});
    expect(b).toEqual({ fields: { 'switch.host': '192.0.2.5', 'switch.port': 1161, probes: false }, secrets: {} });
    expect(buildBlock(type as never, { 'switch.host': '192.0.2.5', switches: '[{"key":"b","host":"192.0.2.6"}]' }, {}).fields.switches).toEqual([{ key: 'b', host: '192.0.2.6' }]);
    // What `openssl x509 -fingerprint -sha256` prints, colons and all, goes out as the 64 hex the core takes (audit 0.4 C13).
    const fp = buildBlock({ fields: [{ name: 'ewc.fingerprint', type: 'fingerprint', optional: false }], secrets: [] } as never, { 'ewc.fingerprint': ' ' + 'AB:'.repeat(31) + 'AB ' }, {});
    expect(fp.fields['ewc.fingerprint']).toBe('ab'.repeat(32));
  });
  it('un secreto solo viaja si se escribió o se quitó; el puesto que no se toca, no', () => {
    const b = buildBlock(type as never, { 'switch.host': '192.0.2.5' }, { SW_USER: 'viewer', SW_AUTH: null, SW_PRIV: undefined });
    expect(b.secrets).toEqual({ SW_USER: 'viewer', SW_AUTH: null });
    expect(Object.keys(b.secrets!)).not.toContain('SW_PRIV');
  });
  it('lo guardado vuelve a los campos para editarlo, sin secretos', () => {
    expect(valuesOf(type as never, { 'switch.host': '192.0.2.5', 'switch.port': 1161, switches: [{ key: 'b' }], probes: true })).toEqual({ 'switch.host': '192.0.2.5', 'switch.port': '1161', switches: '[{"key":"b"}]', probes: true });
    expect(valuesOf(type as never, undefined)).toEqual({ 'switch.host': '', 'switch.port': '', switches: '', probes: false });
  });
});

describe('otro destino (auditoría 0.2)', () => {
  const type = { fields: [{ name: 'ewc.url', type: 'url', optional: false }, { name: 'ewc.fingerprint', type: 'fingerprint', optional: false }, { name: 'switches', type: 'list', optional: true }, { name: 'modem', type: 'ip', optional: true }, { name: 'pc.broker', type: 'address', optional: true }], secrets: [] } as const;
  const saved = { 'ewc.url': 'https://192.0.2.2/restconf/data/', 'ewc.fingerprint': 'ab'.repeat(32), switches: [{ key: 'b' }] };
  const withIt = (x: Record<string, string>) => ({ 'ewc.url': 'https://192.0.2.2/restconf/data/', 'ewc.fingerprint': 'ab'.repeat(32), switches: '[{"key":"b"}]', modem: '', 'pc.broker': '', ...x });
  it('sin nada guardado no hay destino anterior', () => { expect(otherDestination(type as never, withIt({}), undefined)).toBe(false); });
  it('igual a lo guardado, aunque con espacios: el mismo', () => { expect(otherDestination(type as never, withIt({ 'ewc.url': ' https://192.0.2.2/restconf/data/ ' }), saved)).toBe(false); });
  it('la huella no es destino', () => { expect(otherDestination(type as never, withIt({ 'ewc.fingerprint': 'cd'.repeat(32) }), saved)).toBe(false); });
  it('otra url, otra lista, una ip o una dirección nuevas: otro destino', () => {
    expect(otherDestination(type as never, withIt({ 'ewc.url': 'https://192.0.2.3/restconf/data/' }), saved)).toBe(true);
    expect(otherDestination(type as never, withIt({ switches: '[{"key":"c"}]' }), saved)).toBe(true);
    expect(otherDestination(type as never, withIt({ modem: '192.0.2.1' }), saved)).toBe(true);
    expect(otherDestination(type as never, withIt({ 'pc.broker': '192.0.2.9:1883' }), saved)).toBe(true);
  });
});
