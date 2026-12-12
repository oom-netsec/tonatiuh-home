// «Help» (0.5): the docs site's page for the screen. The core gives the site's base, pinned to the running version (the app holds
// no outside addresses); the page is the doc under docs/ (English) or docs/es/ (Spanish), with GitHub's heading ids.
import { webUrl } from '#lib/devices/catalog';

/** [screen prefix, English doc, Spanish doc]; the longest prefix wins, «/» is home alone. */
export const HELP: [string, string, string][] = [
  ['/', 'user.md#3-home-and-on-your-network', 'usuario.md#3-la-portada-y-en-tu-red'],
  ['/first-run', 'user.md#1-first-start', 'usuario.md#1-el-primer-arranque'],
  ['/devices/on-your-network', 'user.md#3-home-and-on-your-network', 'usuario.md#3-la-portada-y-en-tu-red'],
  ['/devices', 'devices/README.md', 'devices/README.md'],
  ['/devices/connectors', 'devices/README.md', 'devices/README.md'],
  ['/network/controllers', 'tutorials/your-router.md', 'tutorials/your-router.md'],
  ['/network/switch', 'tutorials/managed-switch.md', 'tutorials/managed-switch.md'],
  ['/network/wifi', 'tutorials/aps-or-controller.md', 'tutorials/aps-or-controller.md'],
  ['/cameras', 'user.md#5-cameras', 'usuario.md#5-las-cámaras'],
  ['/operations/provider', 'user.md#4-internet-and-the-provider-report', 'usuario.md#4-internet-y-el-informe-del-proveedor'],
  ['/operations/backups', 'installation.md#restoring-a-backup', 'instalacion.md#restaurar-un-respaldo'],
  ['/settings/users', 'user.md#7-accounts-and-roles', 'usuario.md#7-cuentas-y-roles'],
  ['/settings/sessions', 'user.md#7-accounts-and-roles', 'usuario.md#7-cuentas-y-roles'],
  ['/settings/about', 'installation.md', 'instalacion.md'],
];

const under = (path: string, p: string) => (p === '/' ? path === '/' : path === p || path.startsWith(`${p}/`));
export function helpDoc(path: string, lang: string): string {
  const hit = HELP.filter(([p]) => under(path, p)).sort((a, b) => b[0].length - a[0].length)[0];
  return hit ? hit[lang === 'es' ? 2 : 1] : lang === 'es' ? 'usuario.md' : 'user.md';
}
/** A doc's page on the site: .md → .html, README → index, Spanish under es/. */
export const sitePage = (doc: string, lang: string) => (lang === 'es' ? 'es/' : '') + doc.replace(/(^|\/)README\.md/, '$1index.md').replace(/\.md(?=#|$)/, '.html');
export function helpUrl(base: string | undefined, path: string, lang: string): string | null {
  if (!webUrl(base)) return null;
  try { return new URL(sitePage(helpDoc(path, lang), lang), base).href; } catch { return null; }
}
