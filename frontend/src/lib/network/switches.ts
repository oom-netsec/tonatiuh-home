// Varios switches: el elegido va en la dirección (?switch=). Sin ella, el principal, y todo se pide como hasta 1.11.

export const MAIN = 'switch';
/** La clave elegida; el principal no se escribe, para que lo de hoy quede igual. */
export const chosen = (u: { searchParams: { get(k: string): string | null } }) => { const s = u.searchParams.get('switch'); return s && s !== MAIN ? s : undefined; };
/** Lo que se agrega a la consulta o al cuerpo. */
export const fromSw = (sw: string | undefined) => (sw ? { switch: sw } : {});
/** Una dirección de la interfaz, con el switch si no es el principal. */
export const withSw = (path: string, q: Record<string, string>, sw: string | undefined) => { const s = new URLSearchParams(sw ? { ...q, switch: sw } : q).toString(); return s ? `${path}?${s}` : path; };
/** Un puerto dicho con su switch delante, si no es el principal («Sótano Gi0/9»). */
export const inPort = (port: string, swName: string | undefined) => (swName ? `${swName} ${port}` : port);
/** Clave de caché por switch: la del principal no cambia. */
export const key = (base: string, sw: string | undefined) => (sw ? `${base}@${sw}` : base);
