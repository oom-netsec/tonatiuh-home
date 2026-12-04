// El video de un equipo, como lo valida el núcleo: Tapo es una sola imagen; Dahua, un grabador con canales del 1 al 32 (hasta 16).
import { di } from '#lib/idioma/idioma.svelte';
import type { E } from '#lib/api/cliente';
type Flujo = E['Flujo'];
/** `onvif` y `rtsp` (contrato 1.13): en el alta se arman con `Camara`; al editar, lo que traen no se toca. */
export type Video = '' | 'tapo' | 'dahua' | 'onvif' | 'rtsp';
/** Lo que se escribe de una cámara ONVIF o RTSP; vacío = no se manda. */
export type Camara = { puerto: string; ruta: string; perfil: string };
const RUTA = /^\/[A-Za-z0-9._~!$&'()*+,;=:@/%?-]{0,200}$/;
const CLAVES = ['user', 'usuario', 'username', 'pass', 'pwd', 'password', 'passwd', 'contrasena', 'clave', 'secret'];
/** Como RutaConClave del núcleo: usuario o contraseña en la consulta van en el secreto, nunca en el inventario. */
const conClave = (ruta: string) => (ruta.split('?')[1] ?? '').split(/[&;]/).some((par) => { try { return CLAVES.includes(decodeURIComponent(par.split('=')[0]!).toLowerCase()); } catch { return false; } });
export const videoDe = (l: Flujo[]): Video => l[0]?.tipo ?? '';

/** [1,2,3,6] → «1-3, 6» */
export function escribir(l: Flujo[]): string {
  const c = l.flatMap((f) => (f.canal === null ? [] : [f.canal])).sort((a, b) => a - b), r: string[] = [];
  for (let i = 0; i < c.length; i++) { let j = i; while (c[j + 1] === c[j]! + 1) j++; r.push(j > i ? `${c[i]}-${c[j]}` : `${c[i]}`); i = j; }
  return r.join(', ');
}

/** «1-3, 6» → [1,2,3,6]; nulo si no se entiende o se sale del rango */
export function canales(t: string): number[] | null {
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
export const mal = () => di('equipos.canalesVan132');

/** Los flujos que corresponden, o el error. La contraseña la pone el núcleo: aquí siempre va «falta». */
export function armar(v: Video, t: string, cam?: Camara): Flujo[] | string {
  if (v === '') return [];
  if (v === 'tapo') return [{ tipo: 'tapo', canal: null, secreto: 'falta' }];
  if (v === 'onvif' || v === 'rtsp') {
    if (!cam) return di('equipos.videoSeQueda'); // al editar: sin su puerto, ruta o perfil no se puede armar
    const p = cam.puerto.trim();
    if (p && !(/^\d{1,5}$/.test(p) && +p >= 1 && +p <= 65535)) return di('equipos.puertoMal');
    if (v === 'rtsp' && !RUTA.test(cam.ruta)) return di('equipos.rutaMal');
    if (v === 'rtsp' && conClave(cam.ruta)) return di('equipos.rutaConClave');
    return [{ tipo: v, canal: null, secreto: 'falta', ...(p ? { puerto: +p } : {}), ...(v === 'rtsp' ? { ruta: cam.ruta } : cam.perfil ? { perfil: cam.perfil } : {}) }];
  }
  return canales(t)?.map((canal) => ({ tipo: 'dahua', canal, secreto: 'falta' })) ?? mal();
}
