// Add device: the supported-device catalog (contract/devices.yaml, GET /connectors/devices) and its brand and model finder.
import type { E } from '#lib/api/client';
import { searchable } from '#lib/format';

export type Entry = E['SupportedDevice'];
export type Level = NonNullable<Entry['verified']>['level'];

export const GENERIC_GUIDE = 'docs/devices/other.md#anything-else';
/** The core gives the docs base (pinned to the running version's tag); the app never holds an outside address. */
export const guideUrl = (base: string, g: string) => new URL(g, base).href;

const flat = (s: string) => searchable(s).replace(/[^a-z0-9 ]/g, '');
const glob = (p: string) => new RegExp(`^${p.replace(/[.+^${}()|[\]\\]/g, '\\$&').replaceAll('*', '.*').replaceAll('?', '.')}$`, 'i');
const real = (p: string) => /[^*?\s]/.test(p);
/** Not one brand's: «any», or its translation, which keeps the text key. */
export const anyBrand = (e: Entry) => e.brand === 'any' || !!e.texts?.brand;

/** In catalog order: entries where every typed word is in the brand, family or a model, or whose model pattern takes what was typed. */
export function find(entries: Entry[], q: string): Entry[] {
  const words = flat(q).split(/\s+/).filter(Boolean), model = q.trim();
  if (!words.length) return entries;
  return entries.filter((e) => {
    const h = flat([anyBrand(e) ? '' : e.brand, e.family, ...e.models.filter(real)].join(' '));
    return words.every((w) => h.includes(w)) || e.models.some((p) => real(p) && glob(p).test(model));
  });
}
