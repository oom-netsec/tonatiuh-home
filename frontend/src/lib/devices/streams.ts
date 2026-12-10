// El video de un equipo, como lo valida el núcleo: Tapo es una sola imagen; Dahua, un grabador con canales del 1 al 32 (hasta 16).
import { tr } from '#lib/language/language.svelte';
import type { E } from '#lib/api/client';
type Stream = E['Stream'];
/** `onvif` y `rtsp`: en el alta se arman con `Camara`; al editar, lo que traen no se toca. */
export type Video = '' | 'tapo' | 'dahua' | 'onvif' | 'rtsp';
/** Lo que se escribe de una cámara ONVIF o RTSP; vacío = no se manda. */
export type Camera = { port: string; path: string; profile: string };
const PATH = /^\/[A-Za-z0-9._~!$&'()*+,;=:@/%?-]{0,200}$/;
const KEYS = ['user', 'usuario', 'username', 'pass', 'pwd', 'password', 'passwd', 'contrasena', 'clave', 'secret'];
/** Como RutaConClave del núcleo: usuario o contraseña en la consulta van en el secreto, nunca en el inventario. */
const withKey = (path: string) => (path.split('?')[1] ?? '').split(/[&;]/).some((pair) => { try { return KEYS.includes(decodeURIComponent(pair.split('=')[0]!).toLowerCase()); } catch { return false; } });
export const videoOf = (l: Stream[]): Video => l[0]?.type ?? '';

/** [1,2,3,6] → «1-3, 6» */
export function write(l: Stream[]): string {
  const c = l.flatMap((f) => (f.channel === null ? [] : [f.channel])).sort((a, b) => a - b), r: string[] = [];
  for (let i = 0; i < c.length; i++) { let j = i; while (c[j + 1] === c[j]! + 1) j++; r.push(j > i ? `${c[i]}-${c[j]}` : `${c[i]}`); i = j; }
  return r.join(', ');
}

/** «1-3, 6» → [1,2,3,6]; nulo si no se entiende o se sale del rango */
export function channels(t: string): number[] | null {
  const r = new Set<number>();
  for (const x of t.split(',').map((y) => y.trim()).filter(Boolean)) {
    const m = /^(\d{1,2})(?:\s*-\s*(\d{1,2}))?$/.exec(x);
    if (!m) return null;
    const a = +m[1]!, z = +(m[2] ?? m[1]!);
    if (a < 1 || z > 32 || a > z) return null;
    for (let i = a; i <= z; i++) r.add(i);
  }
  return r.size && r.size <= 16 ? [...r].sort((a, b) => a - b) : null;
}
export const badStreams = () => tr('devices.channelsGo132');

/** Los flujos que corresponden, o el error. La contraseña la pone el núcleo: aquí siempre va «falta». */
export function buildStreams(v: Video, t: string, cam?: Camera): Stream[] | string {
  if (v === '') return [];
  if (v === 'tapo') return [{ type: 'tapo', channel: null, secret: 'missing' }];
  if (v === 'onvif' || v === 'rtsp') {
    if (!cam) return tr('devices.onvifRtspVideoCannot'); // al editar: sin su puerto, ruta o perfil no se puede armar
    const p = cam.port.trim();
    if (p && !(/^\d{1,5}$/.test(p) && +p >= 1 && +p <= 65535)) return tr('devices.portGoes165535');
    if (v === 'rtsp' && !PATH.test(cam.path)) return tr('devices.pathStartsExampleStream1');
    if (v === 'rtsp' && withKey(cam.path)) return tr('devices.pathCarriesUserPassword');
    return [{ type: v, channel: null, secret: 'missing', ...(p ? { port: +p } : {}), ...(v === 'rtsp' ? { path: cam.path } : cam.profile ? { profile: cam.profile } : {}) }];
  }
  return channels(t)?.map((channel) => ({ type: 'dahua', channel, secret: 'missing' })) ?? badStreams();
}
