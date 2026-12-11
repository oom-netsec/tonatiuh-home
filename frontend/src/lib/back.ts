// Adaptive back: a device page goes back to where it was entered from. `since` goes in the URL so it survives a reload.
import { SECTIONS } from './sections';

const DEVICE = /^\/devices\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/, MAC = /^\/network\/record\/[0-9a-f]{2}(:[0-9a-f]{2}){5}$/;
/** A path in the app: a view, a section, a device page or a MAC page. */
const known = (p: string) => DEVICE.test(p) || MAC.test(p) || SECTIONS.some((s) => s.path === p || s.views.some((v) => v.path === p));

/** Only known paths on the same origin; anything the browser would read differently (tab, newline, //, \, another scheme) is rejected. */
export function validSince(d: string | null | undefined, origin: string): string | null {
  if (!d?.startsWith('/')) return null; // a path, not something relative or with a scheme
  let u: URL;
  try { u = new URL(d, origin); } catch { return null; }
  if (u.origin !== new URL(origin).origin || !known(u.pathname)) return null;
  return `${u.pathname}${u.search}`;
}

/** The name of the exact view; if it has none, its section's. Only for paths already validated. */
export function pathName(path: string): string {
  const p = path.split(/[?#]/)[0]!;
  for (const s of SECTIONS) { const v = s.views.find((x) => x.path === p); if (v) return v.name; }
  const s = SECTIONS.filter((x) => (x.path === '/' ? p === '/' : p === x.path || p.startsWith(`${x.path}/`))).sort((a, b) => b.path.length - a.path.length)[0];
  return (s ?? SECTIONS[0]!).name;
}

/** The link to a device with where it comes from, and nothing else. From device to device the first origin is kept. null if it is not to a device, already carries it, or is the same page. */
export function withSince(href: string, current: string, origin: string): string | null {
  const [path, searches = ''] = href.split('?');
  if (!DEVICE.test(path!) || new URLSearchParams(searches).has('since') || path === current.split('?')[0]) return null;
  const [here, own = ''] = current.split('?'), previous = DEVICE.test(here!) ? validSince(new URLSearchParams(own).get('since'), origin) : null;
  return `${path}?${new URLSearchParams({ since: previous ?? current })}`;
}
