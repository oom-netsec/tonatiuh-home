// La serie de la ficha Wi-Fi: dos puntos por tramo guardado y un punto vacío donde no se midió (entre tramos y en los tramos sin valor).
import type { E } from '#lib/api/cliente';

const vacio = (t: string): E['Punto'] => ({ t, v: null, min: null, max: null });

export function serieSenal(h: E['HistoriaWifi'], k: 'rssi' | 'snr', unidad: string): E['Serie'] {
  const l = [...h.senal].sort((a, b) => Date.parse(a.desde) - Date.parse(b.desde)), puntos: E['Punto'][] = [];
  l.forEach((x, i) => {
    const v = x[k] as number | null;
    if (v == null) puntos.push(vacio(x.desde));
    else puntos.push({ t: x.desde, v, min: null, max: null }, { t: x.hasta, v, min: null, max: null });
    const sig = l[i + 1];
    if (sig && Date.parse(sig.desde) - Date.parse(x.hasta) > 6e4) puntos.push(vacio(x.hasta)); // lo de en medio no se midió: la línea no lo cruza
  });
  return { clave: k, unidad, porHora: false, puntos };
}

/** La MAC de un equipo para su ficha, la misma en el mapa y en Equipos: la que está en la lista del Wi-Fi (controlador o TP-Link, por `via`); si ninguna, la primera. */
export const macFicha = (e: Pick<E['Equipo'], 'interfaces'>, wifi: Pick<E['ClienteWifi'], 'mac'>[]): string | null => {
  const macs = e.interfaces.flatMap((i) => (i.mac ? [i.mac] : []));
  return macs.find((m) => wifi.some((c) => c.mac === m)) ?? macs[0] ?? null;
};

/** 1.19: solo lo que ve el controlador se bloquea desde Tonatiuh. Una MAC que no está en la lista (fuera de línea) se ofrece: decide el controlador. */
export const sePuedeBloquear = (mac: string, wifi: Pick<E['ClienteWifi'], 'mac' | 'bloqueable'>[]) => wifi.find((c) => c.mac === mac)?.bloqueable !== false;
