// «Help» (0.5): the docs site's page for the screen. The core gives the site's base, pinned to the running version (the app holds
// no outside addresses); the page is the doc under docs/ (English) or docs/es/ (Spanish), with GitHub's heading ids.
import { guideUrl, webUrl } from '#lib/devices/catalog';

/** What the core says where the docs live: the site (siteBase, a release with Pages) or, failing that, the repository (docsBase). */
export interface DocsBases { siteBase?: string; docsBase?: string }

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
  ['/cameras', 'user.md#5-cameras', 'usuario.md#5-las-c%C3%A1maras'], // the anchor percent-encoded: the same one, in ASCII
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
/** A doc (its path under docs/, or docs/es/ for Spanish) on the site if there is one, else in the repository; null with neither. */
function link(b: DocsBases, doc: string, repoDoc: string, lang: string): string | null {
  if (webUrl(b.siteBase)) try { return new URL(sitePage(doc, lang), b.siteBase).href; } catch { /* falls back to the repository */ }
  return webUrl(b.docsBase) ? guideUrl(b.docsBase!, repoDoc, lang) : null;
}
export const helpUrl = (b: DocsBases, path: string, lang: string) => { const d = helpDoc(path, lang); return link(b, d, `docs/${d}`, lang); };
/** A catalog guide (docs/devices/x.md#a; the Spanish one has the same name under docs/es/). */
export const guideLink = (b: DocsBases, g: string, lang: string) => link(b, g.replace(/^docs\//, ''), g, lang);
/** With a site, also the doc in the repository: the app cannot know whether a fork published its site (audit 0.5 W8). */
export const repoHelpUrl = (b: DocsBases, path: string, lang: string) => (webUrl(b.siteBase) && webUrl(b.docsBase) ? helpUrl({ docsBase: b.docsBase }, path, lang) : null);
/** Same for a catalog guide: with a site, also the guide in the repository (audit 0.5 W8). */
export const repoGuideLink = (b: DocsBases, g: string, lang: string) => (webUrl(b.siteBase) && webUrl(b.docsBase) ? guideLink({ docsBase: b.docsBase }, g, lang) : null);
