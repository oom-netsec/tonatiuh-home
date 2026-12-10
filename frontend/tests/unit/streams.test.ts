// Flujos de video: ONVIF y RTSP se reconocen y nunca se vuelven Dahua.
import { describe, expect, it } from 'vitest';
import { buildStreams, videoOf } from '../../src/lib/devices/streams';

describe('flujos de video', () => {
  it('Tapo y Dahua como siempre', () => {
    expect(buildStreams('tapo', '')).toEqual([{ type: 'tapo', channel: null, secret: 'missing' }]);
    expect(buildStreams('dahua', '1-2')).toEqual([1, 2].map((channel) => ({ type: 'dahua', channel, secret: 'missing' })));
  });
  it('ONVIF y RTSP se reconocen; desde aquí no se arman: se quedan como están', () => {
    expect(videoOf([{ type: 'onvif', channel: null, secret: 'set', port: 8080, profile: 'p2' }])).toBe('onvif');
    expect(videoOf([{ type: 'rtsp', channel: null, secret: 'set', path: '/stream1' }])).toBe('rtsp');
    for (const v of ['onvif', 'rtsp'] as const) expect(typeof buildStreams(v, '1-4')).toBe('string');
  });
  it('alta: ONVIF con su puerto y perfil; RTSP con su ruta (que empieza con /) y su puerto; lo vacío no sale', () => {
    expect(buildStreams('onvif', '', { port: '8080', profile: 'perfil_1', path: '' })).toEqual([{ type: 'onvif', channel: null, secret: 'missing', port: 8080, profile: 'perfil_1' }]);
    expect(buildStreams('onvif', '', { port: '', profile: '', path: '' })).toEqual([{ type: 'onvif', channel: null, secret: 'missing' }]);
    expect(buildStreams('rtsp', '', { port: '', profile: '', path: '/stream1' })).toEqual([{ type: 'rtsp', channel: null, secret: 'missing', path: '/stream1' }]);
    expect(typeof buildStreams('rtsp', '', { port: '', profile: '', path: 'stream1' })).toBe('string');
    expect(typeof buildStreams('rtsp', '', { port: '', profile: '', path: '' })).toBe('string');
    expect(typeof buildStreams('onvif', '', { port: '70000', profile: '', path: '' })).toBe('string');
  });
  it('RTSP: usuario o contraseña en la consulta no pasan (van en el secreto), como RutaConClave del núcleo', () => {
    for (const path of ['/s?user=a', '/s?channel=1&PWD=x', '/s?x=1;password=y', '/s?contrase%6Ea=z']) expect(typeof buildStreams('rtsp', '', { port: '', profile: '', path }), path).toBe('string');
    expect(buildStreams('rtsp', '', { port: '', profile: '', path: '/s?channel=1&subtype=1' })).toEqual([{ type: 'rtsp', channel: null, secret: 'missing', path: '/s?channel=1&subtype=1' }]);
  });
});
