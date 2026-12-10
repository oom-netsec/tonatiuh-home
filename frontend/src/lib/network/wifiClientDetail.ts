// La serie de la ficha Wi-Fi: dos puntos por tramo guardado y un punto vacío donde no se midió (entre tramos y en los tramos sin valor).
import type { E } from '#lib/api/client';

const empty = (t: string): E['Point'] => ({ t, v: null, min: null, max: null });

export function signalSeries(h: E['WifiHistory'], k: 'rssi' | 'snr', unit: string): E['Series'] {
  const l = [...h.signal].sort((a, b) => Date.parse(a.since) - Date.parse(b.since)), points: E['Point'][] = [];
  l.forEach((x, i) => {
    const v = x[k] as number | null;
    if (v == null) points.push(empty(x.since));
    else points.push({ t: x.since, v, min: null, max: null }, { t: x.until, v, min: null, max: null });
    const sig = l[i + 1];
    if (sig && Date.parse(sig.since) - Date.parse(x.until) > 6e4) points.push(empty(x.until)); // lo de en medio no se midió: la línea no lo cruza
  });
  return { key: k, unit, perHour: false, points };
}

/** La MAC de un equipo para su ficha, la misma en el mapa y en Equipos: la que está en la lista del Wi-Fi (controlador o TP-Link, por `via`); si ninguna, la primera. */
export const macDetail = (e: Pick<E['Device'], 'interfaces'>, wifi: Pick<E['WifiClient'], 'mac'>[]): string | null => {
  const macs = e.interfaces.flatMap((i) => (i.mac ? [i.mac] : []));
  return macs.find((m) => wifi.some((c) => c.mac === m)) ?? macs[0] ?? null;
};

/** 1.19: solo lo que ve el controlador se bloquea desde Tonatiuh. Una MAC que no está en la lista (fuera de línea) se ofrece: decide el controlador. */
export const canBlock = (mac: string, wifi: Pick<E['WifiClient'], 'mac' | 'blockable'>[]) => wifi.find((c) => c.mac === mac)?.blockable !== false;
