// The server's internal names (series/keys.go, reading.go), as people read them.
import { tr } from '#lib/language/language.svelte';
import { inPort } from '#lib/network/switches';
import { CONNECTOR } from '#lib/network/controllers';
export const SOURCE: Record<string, string> = {
  ...CONNECTOR, // routers and controllers (0.4): their brand names
  get switch() { return tr('operations.switch'); }, get tplink() { return tr('common.tpLink'); }, get ewc() { return tr('operations.wiFiController'); }, get neighbors() { return tr('operations.neighboringNetworks'); }, get probes() { return tr('operations.monitoring'); }, get internet() { return tr('operations.internet'); }, get speed() { return tr('operations.speedTest'); }, get usage() { return tr('operations.modemUsage'); }, get computer() { return tr('operations.computer'); },
  get printer() { return tr('operations.inkjetPrinter'); }, get host() { return tr('operations.server'); }, get discovery() { return tr('operations.discovery'); }, get cameras() { return tr('operations.cameras'); }, get syslog() { return tr('operations.syslog'); }, get bambu() { return tr('operations.n3dPrinter'); },
};
const FIXED: Record<string, string> = {
  get 'net.latency'() { return tr('operations.internetLatency'); }, get 'net.gateway.latency'() { return tr('operations.routerLatency'); }, get 'net.gateway.loss'() { return tr('operations.routerLoss'); }, get 'net.loss'() { return tr('operations.internetPacketLoss'); }, get 'net.internet'() { return tr('operations.internetReachable'); }, get 'net.modem'() { return tr('operations.modemResponds'); }, get 'net.provider_outage'() { return tr('operations.providerOutage'); }, get 'net.download'() { return tr('operations.downloadSpeed'); }, get 'net.upload'() { return tr('operations.uploadSpeed'); },
  get 'net.usage_download'() { return tr('operations.downloadNow'); }, get 'net.usage_upload'() { return tr('operations.uploadNow'); }, get 'sw.temperature'() { return tr('operations.switchTemperature'); }, get 'sw.cpu'() { return tr('operations.switchCpu'); }, get 'sw.poe_w'() { return tr('operations.switchPoe'); }, get 'host.temperature'() { return tr('operations.serverTemperature'); }, get 'host.undervoltage'() { return tr('operations.serverUndervoltage'); },
};
const DE: Record<string, string> = { get cpu() { return tr('operations.cpu'); }, get ram() { return tr('operations.memory'); }, get latency() { return tr('operations.latency'); }, get loss() { return tr('operations.packetLoss'); } };
export function metric(key: string, device: (id: string) => string | undefined, client?: (mac: string) => string | undefined): string {
  if (FIXED[key]) return FIXED[key];
  // `sw.` the main one, `sw-<key>.` the others; the port is named as the switch names it.
  let m = /^sw(?:-([a-z][a-z0-9-]{0,23}))?\.([A-Za-z0-9][A-Za-z0-9./:-]{0,31})\.(in|out|poe_used_w|discards)$/.exec(key);
  if (m) return tr(({ in: 'operations.enters', out: 'operations.exits', poe_used_w: 'operations.poe', discards: 'operations.hourlyDrops' } as const)[m[3] as 'in'], { port: inPort(m[2]!, m[1]) });
  if ((m = /^sw-([a-z][a-z0-9-]{0,23})\.(temperature|cpu|poe_w)$/.exec(key))) return tr('operations.metric', { metric: { temperature: tr('operations.temperature'), cpu: DE.cpu, poe_w: tr('operations.poe2') }[m[2]!], device: m[1] });
  if ((m = /^wifi\.([0-9a-f:]{17})\.rssi$/.exec(key))) return tr('operations.signal', { client: client?.(m[1]!) ?? m[1] });
  if ((m = /^ap\.([^.]+)\.clients$/.exec(key))) return tr('operations.inClients', { ap: m[1] });
  if ((m = /^ap\.([^.]+)\.([0-9.]+)\.channel_utilization$/.exec(key))) return tr('operations.channelUtilizationGhz', { ap: m[1], band: m[2] });
  if ((m = /^(?:pc|eq)\.([0-9a-f-]+)\.(cpu|ram|latency|loss)$/.exec(key))) return tr('operations.metric', { metric: DE[m[2]!], device: device(m[1]!) ?? tr('operations.retiredDevice') });
  return key;
}
