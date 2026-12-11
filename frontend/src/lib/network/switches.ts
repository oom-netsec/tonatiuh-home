// Several switches: the chosen one goes in the URL (?switch=). Without it, the main one, and everything is requested as up to 1.11.

export const MAIN = 'switch';
/** The chosen key; the main one is not written, so today's URLs stay the same. */
export const chosen = (u: { searchParams: { get(k: string): string | null } }) => { const s = u.searchParams.get('switch'); return s && s !== MAIN ? s : undefined; };
/** What is added to the query or the body. */
export const fromSw = (sw: string | undefined) => (sw ? { switch: sw } : {});
/** An interface URL, with the switch if it is not the main one. */
export const withSw = (path: string, q: Record<string, string>, sw: string | undefined) => { const s = new URLSearchParams(sw ? { ...q, switch: sw } : q).toString(); return s ? `${path}?${s}` : path; };
/** A port named with its switch in front, if it is not the main one («Basement Gi0/9»). */
export const inPort = (port: string, swName: string | undefined) => (swName ? `${swName} ${port}` : port);
/** Cache key per switch: the main one's doesn't change. */
export const key = (base: string, sw: string | undefined) => (sw ? `${base}@${sw}` : base);
