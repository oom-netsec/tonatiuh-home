// Routers and controllers (GET /network/controllers): one reading per connector. null is «not known», never 0.
import type { E } from '#lib/api/client';

export type Reading = E['ControllerReading'];
export type Data = NonNullable<Reading['data']>;

/** Brand names, the same in every language. */
export const CONNECTOR: Record<Reading['connector'], string> = { openwrt: 'OpenWrt', mikrotik: 'MikroTik RouterOS', unifi: 'UniFi', omada: 'Omada', opnsense: 'OPNsense', tr064: 'FRITZ!Box (TR-064)', netgear: 'Netgear' };

/** What a value says, or the text for «not known». */
export const known = <T>(v: T | null | undefined, f: (x: T) => string, unknown: string) => (v == null ? unknown : f(v));

/** Clients by how they connect; a DHCP lease alone is counted apart (it does not say the device is there now). */
export function clientCounts(l: Data['clients']) {
  const now = l.filter((x) => !x.leaseOnly);
  return { all: l.length, wired: now.filter((x) => x.wired === true).length, wifi: now.filter((x) => x.wired === false).length, unknown: now.filter((x) => x.wired === null).length, lease: l.length - now.length };
}
