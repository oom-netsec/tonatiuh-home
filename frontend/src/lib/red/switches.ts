// Varios switches (contrato 1.12): el elegido va en la dirección (?switch=). Sin ella, el principal, y todo se pide como hasta 1.11.

export const PRINCIPAL = 'switch';
/** La clave elegida; el principal no se escribe, para que lo de hoy quede igual. */
export const elegido = (u: { searchParams: { get(k: string): string | null } }) => { const s = u.searchParams.get('switch'); return s && s !== PRINCIPAL ? s : undefined; };
/** Lo que se agrega a la consulta o al cuerpo. */
export const deSw = (sw: string | undefined) => (sw ? { switch: sw } : {});
/** Una dirección de la interfaz, con el switch si no es el principal. */
export const conSw = (ruta: string, q: Record<string, string>, sw: string | undefined) => { const s = new URLSearchParams(sw ? { ...q, switch: sw } : q).toString(); return s ? `${ruta}?${s}` : ruta; };
/** Un puerto dicho con su switch delante, si no es el principal («Sótano Gi0/9»). */
export const enPuerto = (puerto: string, nombreSw: string | undefined) => (nombreSw ? `${nombreSw} ${puerto}` : puerto);
/** Clave de caché por switch: la del principal no cambia. */
export const llave = (base: string, sw: string | undefined) => (sw ? `${base}@${sw}` : base);
