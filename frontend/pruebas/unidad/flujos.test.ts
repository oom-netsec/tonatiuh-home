// Flujos de video (contrato 1.13): ONVIF y RTSP se reconocen y nunca se vuelven Dahua.
import { describe, expect, it } from 'vitest';
import { armar, videoDe } from '../../src/lib/equipos/flujos';

describe('flujos de video', () => {
  it('Tapo y Dahua como siempre', () => {
    expect(armar('tapo', '')).toEqual([{ tipo: 'tapo', canal: null, secreto: 'falta' }]);
    expect(armar('dahua', '1-2')).toEqual([1, 2].map((canal) => ({ tipo: 'dahua', canal, secreto: 'falta' })));
  });
  it('ONVIF y RTSP se reconocen; desde aquí no se arman: se quedan como están', () => {
    expect(videoDe([{ tipo: 'onvif', canal: null, secreto: 'puesto', puerto: 8080, perfil: 'p2' }])).toBe('onvif');
    expect(videoDe([{ tipo: 'rtsp', canal: null, secreto: 'puesto', ruta: '/stream1' }])).toBe('rtsp');
    for (const v of ['onvif', 'rtsp'] as const) expect(typeof armar(v, '1-4')).toBe('string');
  });
  it('alta: ONVIF con su puerto y perfil; RTSP con su ruta (que empieza con /) y su puerto; lo vacío no sale', () => {
    expect(armar('onvif', '', { puerto: '8080', perfil: 'perfil_1', ruta: '' })).toEqual([{ tipo: 'onvif', canal: null, secreto: 'falta', puerto: 8080, perfil: 'perfil_1' }]);
    expect(armar('onvif', '', { puerto: '', perfil: '', ruta: '' })).toEqual([{ tipo: 'onvif', canal: null, secreto: 'falta' }]);
    expect(armar('rtsp', '', { puerto: '', perfil: '', ruta: '/stream1' })).toEqual([{ tipo: 'rtsp', canal: null, secreto: 'falta', ruta: '/stream1' }]);
    expect(typeof armar('rtsp', '', { puerto: '', perfil: '', ruta: 'stream1' })).toBe('string');
    expect(typeof armar('rtsp', '', { puerto: '', perfil: '', ruta: '' })).toBe('string');
    expect(typeof armar('onvif', '', { puerto: '70000', perfil: '', ruta: '' })).toBe('string');
  });
  it('RTSP: usuario o contraseña en la consulta no pasan (van en el secreto), como RutaConClave del núcleo', () => {
    for (const ruta of ['/s?user=a', '/s?canal=1&PWD=x', '/s?x=1;password=y', '/s?contrase%6Ea=z']) expect(typeof armar('rtsp', '', { puerto: '', perfil: '', ruta }), ruta).toBe('string');
    expect(armar('rtsp', '', { puerto: '', perfil: '', ruta: '/s?canal=1&subtype=1' })).toEqual([{ tipo: 'rtsp', canal: null, secreto: 'falta', ruta: '/s?canal=1&subtype=1' }]);
  });
});
