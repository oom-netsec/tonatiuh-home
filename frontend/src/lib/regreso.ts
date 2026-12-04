// Regreso adaptativo (1.20): la página de un equipo regresa a donde se entró. `desde` va en la dirección para que sobreviva a recargar.
import { SECCIONES } from './secciones';

const EQUIPO = /^\/equipos\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/, MAC = /^\/red\/expediente\/[0-9a-f]{2}(:[0-9a-f]{2}){5}$/;
/** Una ruta de la app: una vista, una sección, la página de un equipo o la de una MAC. */
const conocida = (p: string) => EQUIPO.test(p) || MAC.test(p) || SECCIONES.some((s) => s.ruta === p || s.vistas.some((v) => v.ruta === p));

/** Solo rutas conocidas del mismo origen; lo que el navegador leería distinto (tab, salto, //, \, otro esquema) no pasa. */
export function desdeValido(d: string | null | undefined, origen: string): string | null {
  if (!d?.startsWith('/')) return null; // una ruta, no algo relativo ni con esquema
  let u: URL;
  try { u = new URL(d, origen); } catch { return null; }
  if (u.origin !== new URL(origen).origin || !conocida(u.pathname)) return null;
  return `${u.pathname}${u.search}`;
}

/** El nombre de la vista exacta; si no tiene, el de su sección. Solo para rutas ya validadas. */
export function nombreRuta(ruta: string): string {
  const p = ruta.split(/[?#]/)[0]!;
  for (const s of SECCIONES) { const v = s.vistas.find((x) => x.ruta === p); if (v) return v.nombre; }
  const s = SECCIONES.filter((x) => (x.ruta === '/' ? p === '/' : p === x.ruta || p.startsWith(`${x.ruta}/`))).sort((a, b) => b.ruta.length - a.ruta.length)[0];
  return (s ?? SECCIONES[0]!).nombre;
}

/** El enlace a un equipo con de dónde se viene, y nada más. De equipo en equipo se guarda el origen primero. null si no es a un equipo, ya lo trae o es la misma página. */
export function conDesde(href: string, actual: string, origen: string): string | null {
  const [ruta, busca = ''] = href.split('?');
  if (!EQUIPO.test(ruta!) || new URLSearchParams(busca).has('desde') || ruta === actual.split('?')[0]) return null;
  const [aqui, suya = ''] = actual.split('?'), previo = EQUIPO.test(aqui!) ? desdeValido(new URLSearchParams(suya).get('desde'), origen) : null;
  return `${ruta}?${new URLSearchParams({ desde: previo ?? actual })}`;
}
