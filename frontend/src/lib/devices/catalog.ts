// Add device: the supported-device catalog (contract/devices.yaml, GET /connectors/devices) and its brand and model finder.
import type { E } from '#lib/api/client';
import { searchable } from '#lib/format';

export type Entry = E['SupportedDevice'];
export type Level = NonNullable<Entry['verified']>['level'];

export const GENERIC_GUIDE = 'docs/devices/other.md#anything-else';
/** The core gives the docs base (pinned to the running version's tag); the app never holds an outside address. The Spanish guides
 * live under docs/es/ with the same anchors. A bad base gives null, never a throw during render. */
export function guideUrl(base: string, g: string, lang: string): string | null {
  try { return new URL(lang === 'es' ? g.replace(/^docs\//, 'docs/es/') : g, base).href; } catch { return null; }
}
/** Only an http(s) address goes into a link (a hand-built core can carry anything). */
export const webUrl = (s: string | undefined) => { try { return s && /^https?:$/.test(new URL(s).protocol) ? s : null; } catch { return null; } };

const flat = (s: string) => searchable(s).replace(/[^a-z0-9 ]/g, '');
const compact = (s: string) => flat(s).replaceAll(' ', '');
/** A model pattern with Go's path.Match semantics, as the core's devices.Matches (both sides lower case): «*» and «?» stop at «/»,
 * «[...]» is a class («^» negates, «a-z» ranges), «\\» escapes, and every other character, punctuation included, is itself. */
export function glob(p: string): RegExp {
  const lit = (c: string) => c.replace(/[.+^${}()|[\]\\/*?-]/g, '\\$&');
  let r = '';
  for (let i = 0, q = p.toLowerCase(); i < q.length; i++) {
    const c = q[i]!;
    if (c === '*') r += '[^/]*';
    else if (c === '?') r += '[^/]';
    else if (c === '\\') r += lit(q[++i] ?? '');
    else if (c === '[') {
      let j = i + 1, k = '';
      if (q[j] === '^') { k = '^'; j++; }
      for (; j < q.length && q[j] !== ']'; j++) k += q[j] === '\\' ? lit(q[++j] ?? '') : q[j] === '-' ? '-' : lit(q[j]!);
      r += `[${k}]`; i = j;
    } else r += lit(c);
  }
  return new RegExp(`^${r}$`);
}
/** What a person typed as a model: lower case, trimmed, single spaces. Punctuation stays: «TL-SG108E» is not «TLSG108E». */
const typed = (s: string) => s.toLowerCase().trim().replace(/\s+/g, ' ');
const real = (p: string) => /[^*?\s]/.test(p);
/** Not one brand's: «any», or its translation, which keeps the text key. */
export const anyBrand = (e: Entry) => e.brand === 'any' || !!e.texts?.brand;
/** What was typed, as words; a query with no letters or digits is no query. */
export const words = (q: string) => q.split(/\s+/).filter((w) => compact(w));

/** In catalog order. Each word is in the brand, the family or a model's text; what is left is the model, and one of the entry's
 * patterns has to take it (alone, with the family words, or word by word). «*» takes any model, but only once the brand was typed. */
export function find(entries: Entry[], q: string): Entry[] {
  const ws = words(q);
  if (!ws.length) return entries;
  return entries.filter((e) => {
    const brand = anyBrand(e) ? '' : compact(e.brand), text = compact([e.family, ...e.models.filter(real)].join(' '));
    const byBrand = ws.some((w) => brand.includes(compact(w)));
    const model = ws.filter((w) => !brand.includes(compact(w))), rest = model.filter((w) => !text.includes(compact(w)));
    if (!rest.length) return true;
    const pats = e.models.filter((p) => real(p) || byBrand).map(glob);
    return pats.some((r) => r.test(typed(rest.join(' '))) || r.test(typed(model.join(' '))) || r.test(typed(ws.join(' ')))) || // the whole query too: «GL MT3000» is a model, «GL» included
       rest.every((w) => pats.some((r) => r.test(typed(w))));
  });
}
