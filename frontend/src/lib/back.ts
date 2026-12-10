// Regreso adaptativo: la página de un equipo regresa a donde se entró. `desde` va en la dirección para que sobreviva a recargar.
import { SECTIONS } from './sections';

const DEVICE = /^\/devices\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/, MAC = /^\/network\/record\/[0-9a-f]{2}(:[0-9a-f]{2}){5}$/;
/** Una ruta de la app: una vista, una sección, la página de un equipo o la de una MAC. */
const known = (p: string) => DEVICE.test(p) || MAC.test(p) || SECTIONS.some((s) => s.path === p || s.views.some((v) => v.path === p));

/** Solo rutas conocidas del mismo origen; lo que el navegador leería distinto (tab, salto, //, \, otro esquema) no pasa. */
export function validSince(d: string | null | undefined, origin: string): string | null {
  if (!d?.startsWith('/')) return null; // una ruta, no algo relativo ni con esquema
  let u: URL;
  try { u = new URL(d, origin); } catch { return null; }
  if (u.origin !== new URL(origin).origin || !known(u.pathname)) return null;
  return `${u.pathname}${u.search}`;
}

/** El nombre de la vista exacta; si no tiene, el de su sección. Solo para rutas ya validadas. */
export function pathName(path: string): string {
  const p = path.split(/[?#]/)[0]!;
  for (const s of SECTIONS) { const v = s.views.find((x) => x.path === p); if (v) return v.name; }
  const s = SECTIONS.filter((x) => (x.path === '/' ? p === '/' : p === x.path || p.startsWith(`${x.path}/`))).sort((a, b) => b.path.length - a.path.length)[0];
  return (s ?? SECTIONS[0]!).name;
}

/** El enlace a un equipo con de dónde se viene, y nada más. De equipo en equipo se guarda el origen primero. null si no es a un equipo, ya lo trae o es la misma página. */
export function withSince(href: string, current: string, origin: string): string | null {
  const [path, searches = ''] = href.split('?');
  if (!DEVICE.test(path!) || new URLSearchParams(searches).has('since') || path === current.split('?')[0]) return null;
  const [here, own = ''] = current.split('?'), previous = DEVICE.test(here!) ? validSince(new URLSearchParams(own).get('since'), origin) : null;
  return `${path}?${new URLSearchParams({ since: previous ?? current })}`;
}
