// 0.3's Spanish addresses still open their page (bookmarks, walls already paired at /pared#llave=…); the layout then shows the 0.4 address.
import { newPath } from '#lib/old-paths';

export const reroute = ({ url }: { url: URL }): string | undefined => newPath(url.pathname) ?? undefined;
