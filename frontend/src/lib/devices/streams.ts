// A device's video, as the core validates it: Tapo is a single picture; Dahua, a recorder with channels 1 to 32 (up to 16).
import { tr } from '#lib/language/language.svelte';
import type { E } from '#lib/api/client';
type Stream = E['Stream'];
/** `onvif` and `rtsp`: when adding they are built from `Camera`; when editing, what they carry is left alone. */
export type Video = '' | 'tapo' | 'dahua' | 'onvif' | 'rtsp';
/** What is typed for an ONVIF or RTSP camera; empty = not sent. */
export type Camera = { port: string; path: string; profile: string };
const PATH = /^\/[A-Za-z0-9._~!$&'()*+,;=:@/%?-]{0,200}$/;
const KEYS = ['user', 'usuario', 'username', 'pass', 'pwd', 'password', 'passwd', 'contrasena', 'clave', 'secret'];
/** Like the core's PathWithKey: a username or password in the query goes in the secret, never in the inventory. */
const withKey = (path: string) => (path.split('?')[1] ?? '').split(/[&;]/).some((pair) => { try { return KEYS.includes(decodeURIComponent(pair.split('=')[0]!).toLowerCase()); } catch { return false; } });
export const videoOf = (l: Stream[]): Video => l[0]?.type ?? '';

/** [1,2,3,6] → «1-3, 6» */
export function write(l: Stream[]): string {
  const c = l.flatMap((f) => (f.channel === null ? [] : [f.channel])).sort((a, b) => a - b), r: string[] = [];
  for (let i = 0; i < c.length; i++) { let j = i; while (c[j + 1] === c[j]! + 1) j++; r.push(j > i ? `${c[i]}-${c[j]}` : `${c[i]}`); i = j; }
  return r.join(', ');
}

/** «1-3, 6» → [1,2,3,6]; null if unreadable or out of range */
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

/** The matching streams, or the error. The core sets the password: here it is always «missing». */
export function buildStreams(v: Video, t: string, cam?: Camera): Stream[] | string {
  if (v === '') return [];
  if (v === 'tapo') return [{ type: 'tapo', channel: null, secret: 'missing' }];
  if (v === 'onvif' || v === 'rtsp') {
    if (!cam) return tr('devices.onvifRtspVideoCannot'); // when editing: it can't be built without its port, path or profile
    const p = cam.port.trim();
    if (p && !(/^\d{1,5}$/.test(p) && +p >= 1 && +p <= 65535)) return tr('devices.portGoes165535');
    if (v === 'rtsp' && !PATH.test(cam.path)) return tr('devices.pathStartsExampleStream1');
    if (v === 'rtsp' && withKey(cam.path)) return tr('devices.pathCarriesUserPassword');
    return [{ type: v, channel: null, secret: 'missing', ...(p ? { port: +p } : {}), ...(v === 'rtsp' ? { path: cam.path } : cam.profile ? { profile: cam.profile } : {}) }];
  }
  return channels(t)?.map((channel) => ({ type: 'dahua', channel, secret: 'missing' })) ?? badStreams();
}
