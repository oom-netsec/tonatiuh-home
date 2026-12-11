// The active language and its texts (ADR 0011). Each language is downloaded in two parts: the base, before painting, and the rest, on entering another section.
import '#lib/storage-moves'; // before reading the saved language
import type { Data, Message, Section } from './types';
import type base from './es/base';
import type rest from './es/rest';

export type Language = 'es' | 'en';
type Catalog = typeof base & typeof rest;
export type Key = { [S in keyof Catalog & string]: `${S}.${keyof Catalog[S] & string}` }[keyof Catalog & string];
type MessageOf<K extends Key> = K extends `${infer S extends keyof Catalog & string}.${infer M}` ? (M extends keyof Catalog[S] ? Catalog[S][M] : never) : never;

const PARTS = {
  es: { base: () => import('./es/base'), rest: () => import('./es/rest') },
  en: { base: () => import('./en/base'), rest: () => import('./en/rest') },
};
export const REGION = { es: 'es-MX', en: 'en-US' } as const;
const KEY = 'tonatiuh.language';
/** English is the canonical language (0.3): a saved choice wins; without one, Spanish only if the browser asks for it. */
export const initialLanguage = (g: string | null, browser: string | undefined): Language => (g === 'es' || g === 'en' ? g : /^es\b/i.test(browser ?? '') ? 'es' : 'en');
const saved = (): Language => { let g: string | null = null; try { g = localStorage.getItem(KEY); } catch { /* no storage */ } return initialLanguage(g, typeof navigator !== 'undefined' ? navigator.language : undefined); };

export class Languages {
  current = $state<Language>(saved());
  constructor(private parts: Record<Language, Record<'base' | 'rest', () => Promise<{ default: object }>>> = PARTS) {}

  #texts = $state.raw<Record<string, Section>>({});
  #parts = new Set<'base' | 'rest'>();
  plural = $derived(new Intl.PluralRules(this.current));
  integer = $derived(new Intl.NumberFormat(REGION[this.current], { maximumFractionDigits: 0 }));

  async #download(i: Language, parts: Iterable<'base' | 'rest'>) { return Object.assign({}, ...(await Promise.all([...parts].map(async (p) => (await this.parts[i][p]()).default)))) as Record<string, Section>; }

  /** Awaited before painting what uses it (each section's `load`). */
  async fetch(part: 'base' | 'rest'): Promise<void> {
    if (this.#parts.has(part)) return;
    const i = this.current, more = await this.#download(i, [part]);
    if (i !== this.current) return this.fetch(part); // changed while downloading
    this.#parts.add(part);
    this.#texts = { ...this.#texts, ...more };
  }

  #turn = 0;
  /** Another language: downloads what was already loaded and switches everything at once. The last request wins; says whether it was this one. */
  async change(i: Language): Promise<boolean> {
    const mine = ++this.#turn;
    if (i !== this.current) {
      let texts: Record<string, Section>, parts: number;
      do { // if another part arrived meanwhile, the new language needs it too
        parts = this.#parts.size;
        texts = await this.#download(i, this.#parts);
        if (mine !== this.#turn) return false;
      } while (parts !== this.#parts.size);
      this.#texts = texts;
      this.current = i;
    }
    try { localStorage.setItem(KEY, i); } catch { /* lasts for this page load */ }
    return true;
  }

  /** For tests: downloads nothing. */
  set(i: Language, texts: Record<string, Section>) { this.#texts = texts; this.current = i; this.#parts = new Set(['base', 'rest']); }

  message(k: string): Message | undefined { const p = k.indexOf('.'); return this.#texts[k.slice(0, p)]?.[k.slice(p + 1)]; }
}
export const language = new Languages();

/** Text someone wrote right-to-left (or with direction marks) does not flip the sentence around it. */
export const isolate = (s: string) => (/[\u0590-\u08ff\ufb1d-\ufefc\u202a-\u202e\u2066-\u2069]/.test(s) ? `\u2068${s.replace(/[\u202a-\u202e\u2066-\u2069]/g, '')}\u2069` : s);

/** A key's text in the active language. Values arrive already formatted; only a plural's `n` is written as a number in the language. */
export function tr<K extends Key>(k: K, ...[d]: Data<MessageOf<K>>): string {
  const m = language.message(k), data = (d ?? {}) as Record<string, string | number | null | undefined>;
  if (m === undefined) return k;
  const text = typeof m === 'string' ? m : language.plural.select(Number(data.n)) === 'one' ? m.one : m.other;
  return text.replace(/\{(\w+)\}/g, (_, p: string) => (p === 'n' && typeof m !== 'string' && typeof data.n === 'number' ? language.integer.format(data.n) : isolate(String(data[p] ?? ''))));
}
