import { tr } from '#lib/language/language.svelte';
import { value } from '#lib/language/values';
import type { E } from '#lib/api/client';
import { withSw } from './switches';
/** What happened, in words. */
export const what = (e: E['NetworkEvent']): string => ({ new: tr('network.neverSeenBeforeJoined', { to: e.to }), connected: tr('network.entered', { to: e.to }), disconnected: tr('network.went', { from: e.from }), roaming: tr('network.jump', { from: e.from, to: e.to }), port: tr('network.step', { from: value(e.from) ?? '', to: value(e.to) ?? '' }), speed: tr('network.changedMbS', { from: e.from, to: e.to }), poe: tr('network.poe2', { from: e.from ?? '?', to: e.to }), new_mac: tr('network.appeared', { to: e.to }), mac_moved: tr('network.moved', { from: e.from, to: e.to }) })[e.type];
export const isMac = (t: string) => /^([0-9a-f]{2}:){5}[0-9a-f]{2}$/.test(t);
const PORT = new Set(['port', 'speed', 'poe']);
/** Where it links to: its device, its MAC's history or its port (on its switch, whatever it is called). */
export const linkOf = (e: E['NetworkEvent']) => (e.device ? `/devices/${e.device}` : isMac(e.object) ? `/network/record/${e.object}` : PORT.has(e.type) ? withSw('/network/switch', { port: e.object }, e.switch) : null);
