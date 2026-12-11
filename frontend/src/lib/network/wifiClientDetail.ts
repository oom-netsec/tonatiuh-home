// The Wi-Fi card's series: two points per saved span and an empty point where nothing was measured (between spans and in spans with no value).
import type { E } from '#lib/api/client';

const empty = (t: string): E['Point'] => ({ t, v: null, min: null, max: null });

export function signalSeries(h: E['WifiHistory'], k: 'rssi' | 'snr', unit: string): E['Series'] {
  const l = [...h.signal].sort((a, b) => Date.parse(a.since) - Date.parse(b.since)), points: E['Point'][] = [];
  l.forEach((x, i) => {
    const v = x[k] as number | null;
    if (v == null) points.push(empty(x.since));
    else points.push({ t: x.since, v, min: null, max: null }, { t: x.until, v, min: null, max: null });
    const sig = l[i + 1];
    if (sig && Date.parse(sig.since) - Date.parse(x.until) > 6e4) points.push(empty(x.until)); // what lies between was not measured: the line doesn't cross it
  });
  return { key: k, unit, perHour: false, points };
}

/** A device's MAC for its card, the same on the map and in Devices: the one in the Wi-Fi list (controller or TP-Link, by `via`); if none, the first. */
export const macDetail = (e: Pick<E['Device'], 'interfaces'>, wifi: Pick<E['WifiClient'], 'mac'>[]): string | null => {
  const macs = e.interfaces.flatMap((i) => (i.mac ? [i.mac] : []));
  return macs.find((m) => wifi.some((c) => c.mac === m)) ?? macs[0] ?? null;
};

/** 1.19: only what the controller sees is blocked from Tonatiuh. A MAC not in the list (offline) is offered: the controller decides. */
export const canBlock = (mac: string, wifi: Pick<E['WifiClient'], 'mac' | 'blockable'>[]) => wifi.find((c) => c.mac === mac)?.blockable !== false;
